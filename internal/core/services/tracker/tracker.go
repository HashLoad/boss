// Package tracker provides progress tracking functionality for long-running operations.
// It displays real-time status updates for dependency installations and builds.
package tracker

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mattn/go-isatty"
	"github.com/pterm/pterm"
)

// NamePadding is the standard padding for item names in the tracker display.
const NamePadding = 30

// DefaultMinRenderInterval is the minimum time between two live renders.
// Status changes that arrive faster than this are coalesced: the newest
// state is kept and drawn by the next render, or by Stop.
const DefaultMinRenderInterval = 100 * time.Millisecond

// ansiEscape matches the ANSI escape sequences pterm emits for colors and
// styles, so plain (non-TTY) output can be printed without them.
var ansiEscape = regexp.MustCompile("\x1b\\[[0-9;]*[a-zA-Z]")

// StatusFormatter defines how a status should be displayed.
type StatusFormatter struct {
	Icon       string
	StatusText string
}

// StatusConfig maps status values to their display format.
type StatusConfig[S comparable] map[S]StatusFormatter

// ItemProgress represents the progress state of a single tracked item.
type ItemProgress[S comparable] struct {
	Name    string
	Status  S
	Message string
}

// BaseTracker provides a generic, thread-safe progress tracking implementation.
// It uses generics to support different status types while sharing common logic.
//
// When stdout is a terminal, items are redrawn in place with an area printer.
// When stdout is not a terminal (pipe, file, CI log), the area printer is
// not started: every rewrite would otherwise become new lines in the log.
// Instead the tracker only records state and Stop prints one plain line per
// item with its final result — unless Config.IsFinal is set, in which case
// each item's final line is printed as soon as it reaches a final status,
// so plain-mode output still shows progress while the work runs.
type BaseTracker[S comparable] struct {
	items         map[string]*ItemProgress[S]
	area          *pterm.AreaPrinter
	mu            sync.Mutex
	enabled       bool
	stopped       bool
	started       bool
	order         []string
	defaultStatus S
	statusConfig  StatusConfig[S]

	out               io.Writer
	plain             bool
	minRenderInterval time.Duration
	isFinal           func(S) bool
	printed           map[string]bool
	lastRender        time.Time
	lastContent       string
	pendingRender     bool
	renderCount       int
	// ticker flushes throttled updates at most once per interval, so a
	// long-running phase (e.g. a download) is actually shown while it
	// runs instead of only when the next phase starts.
	ticker *time.Ticker
	done   chan struct{}
}

// Config holds configuration for creating a new BaseTracker.
type Config[S comparable] struct {
	DefaultStatus S
	StatusConfig  StatusConfig[S]
	// Output receives the final plain lines when stdout is not a terminal.
	// It defaults to os.Stdout.
	Output io.Writer
	// MinRenderInterval overrides DefaultMinRenderInterval. Values <= 0
	// select the default.
	MinRenderInterval time.Duration
	// IsFinal reports whether a status is final: the item will not change
	// again. In plain mode, an item's final line is printed as soon as it
	// reaches a final status instead of waiting for Stop. When nil, no
	// status is final and plain mode keeps its old behavior of printing
	// every final line at Stop.
	IsFinal func(S) bool
}

// New creates a new BaseTracker with the given items and configuration.
func New[S comparable](itemNames []string, config Config[S]) *BaseTracker[S] {
	if len(itemNames) == 0 {
		return &BaseTracker[S]{enabled: false}
	}

	out := config.Output
	if out == nil {
		out = os.Stdout
	}

	interval := config.MinRenderInterval
	if interval <= 0 {
		interval = DefaultMinRenderInterval
	}

	bt := &BaseTracker[S]{
		items:             make(map[string]*ItemProgress[S]),
		order:             make([]string, 0, len(itemNames)),
		enabled:           true,
		defaultStatus:     config.DefaultStatus,
		statusConfig:      config.StatusConfig,
		out:               out,
		plain:             shouldUsePlain(runtime.GOOS, isTerminal(out)),
		minRenderInterval: interval,
		isFinal:           config.IsFinal,
		printed:           make(map[string]bool),
	}

	for _, name := range itemNames {
		if _, exists := bt.items[name]; exists {
			continue
		}

		bt.items[name] = &ItemProgress[S]{
			Name:    name,
			Status:  config.DefaultStatus,
			Message: "",
		}
		bt.order = append(bt.order, name)
	}

	return bt
}

// isTerminal reports whether w is a terminal. Non-file writers (buffers,
// pipes) are never terminals.
func isTerminal(w io.Writer) bool {
	file, ok := w.(*os.File)
	if !ok {
		return false
	}
	return isatty.IsTerminal(file.Fd()) || isatty.IsCygwinTerminal(file.Fd())
}

// shouldUsePlain decides whether the tracker runs in plain mode, where it
// prints one final line per item instead of redrawing a live area. The area
// printer rewrites the whole list on every status change, and on Windows it
// drives the console through the Win32 API instead of ANSI escapes: lines
// that wrap to extra physical rows are never cleared, so stale copies of
// the list accumulate above the live area. Plain mode avoids the area
// entirely, so it is forced on Windows even on a terminal.
func shouldUsePlain(goos string, terminal bool) bool {
	if goos == "windows" {
		return true
	}
	return !terminal
}

// Start begins the progress tracking display.
func (bt *BaseTracker[S]) Start() error {
	if !bt.enabled {
		return nil
	}

	bt.mu.Lock()
	defer bt.mu.Unlock()

	if bt.started {
		return nil
	}
	bt.started = true

	if bt.plain {
		// No area printer: final lines are printed once by Stop.
		bt.render()
		return nil
	}

	area, err := pterm.DefaultArea.Start()
	if err != nil {
		return fmt.Errorf("starting area printer: %w", err)
	}
	bt.area = area
	bt.render()
	bt.done = make(chan struct{})
	bt.ticker = time.NewTicker(bt.minRenderInterval)
	go bt.renderLoop()

	return nil
}

// renderLoop flushes throttled updates once per interval while the tracker
// runs, so a phase that takes a while is displayed during the phase.
func (bt *BaseTracker[S]) renderLoop() {
	for {
		select {
		case <-bt.done:
			return
		case <-bt.ticker.C:
			bt.mu.Lock()
			if bt.pendingRender && !bt.stopped {
				bt.render()
			}
			bt.mu.Unlock()
		}
	}
}

// Stop ends the progress tracking display. In plain (non-TTY) mode it prints
// one line per item with its final status; in terminal mode it flushes the
// newest state so throttled updates are not lost.
func (bt *BaseTracker[S]) Stop() {
	if !bt.enabled {
		return
	}

	bt.mu.Lock()
	defer bt.mu.Unlock()

	if bt.stopped {
		return
	}
	bt.stopped = true

	if bt.ticker != nil {
		bt.ticker.Stop()
	}
	if bt.done != nil {
		close(bt.done)
	}

	if bt.plain {
		bt.printFinalLines()
		return
	}

	if bt.area != nil {
		if bt.pendingRender {
			if content := bt.buildContent(); content != bt.lastContent {
				bt.area.Clear()
				bt.area.Update(content)
			}
		}
		_ = bt.area.Stop()
	}
}

// UpdateStatus updates the status of an item.
func (bt *BaseTracker[S]) UpdateStatus(name string, status S, message string) {
	if !bt.enabled || bt.stopped {
		return
	}

	bt.mu.Lock()
	defer bt.mu.Unlock()

	progress, exists := bt.items[name]
	if !exists {
		return
	}

	progress.Status = status
	progress.Message = message

	bt.render()

	// In plain mode there is no live area, so a final line printed only
	// at Stop would leave the user staring at a frozen screen while the
	// work runs. Print it as soon as the item reaches a final status;
	// Stop prints only the items that never got there.
	if bt.plain && bt.isFinal != nil && bt.isFinal(status) && !bt.printed[name] {
		bt.printed[name] = true
		_, _ = fmt.Fprintln(bt.out, bt.formatStatusPlain(progress))
	}
}

// AddItem dynamically adds a new item to the tracker.
func (bt *BaseTracker[S]) AddItem(name string) {
	if !bt.enabled || bt.stopped {
		return
	}

	bt.mu.Lock()
	defer bt.mu.Unlock()

	if _, exists := bt.items[name]; exists {
		return
	}

	bt.items[name] = &ItemProgress[S]{
		Name:    name,
		Status:  bt.defaultStatus,
		Message: "",
	}

	if slices.Contains(bt.order, name) {
		return
	}
	bt.order = append(bt.order, name)

	bt.render()
}

// IsEnabled returns whether the tracker is enabled.
func (bt *BaseTracker[S]) IsEnabled() bool {
	return bt.enabled
}

// IsStopped returns whether the tracker has been stopped.
func (bt *BaseTracker[S]) IsStopped() bool {
	bt.mu.Lock()
	defer bt.mu.Unlock()
	return bt.stopped
}

// IsPlain reports whether the tracker runs in plain (non-TTY) mode, where
// output is one final line per item instead of a live in-place display.
func (bt *BaseTracker[S]) IsPlain() bool {
	return bt.plain
}

// RenderCount returns how many times the display was actually redrawn.
// It is mainly useful for tests that verify render throttling.
func (bt *BaseTracker[S]) RenderCount() int {
	bt.mu.Lock()
	defer bt.mu.Unlock()
	return bt.renderCount
}

// Snapshot returns a copy of the current progress of every tracked item,
// in display order.
func (bt *BaseTracker[S]) Snapshot() []ItemProgress[S] {
	bt.mu.Lock()
	defer bt.mu.Unlock()

	snapshot := make([]ItemProgress[S], 0, len(bt.order))
	for _, name := range bt.order {
		if progress, ok := bt.items[name]; ok && progress != nil {
			snapshot = append(snapshot, *progress)
		}
	}
	return snapshot
}

// render updates the terminal display, throttled to at most one redraw per
// MinRenderInterval and skipped entirely when nothing changed. Throttled
// updates are not lost: the newest content is drawn by the next render or
// by Stop. Must be called with mu held.
func (bt *BaseTracker[S]) render() {
	if bt.stopped {
		return
	}
	if !bt.plain && bt.area == nil {
		return
	}

	content := bt.buildContent()
	if content == bt.lastContent {
		return
	}

	if !bt.lastRender.IsZero() && time.Since(bt.lastRender) < bt.minRenderInterval {
		bt.pendingRender = true
		return
	}

	bt.lastRender = time.Now()
	bt.lastContent = content
	bt.renderCount++
	bt.pendingRender = false

	if bt.plain {
		return
	}

	bt.area.Clear()
	bt.area.Update(content)
}

// buildContent renders every item as one display line. Must be called with
// mu held.
func (bt *BaseTracker[S]) buildContent() string {
	lines := make([]string, 0, len(bt.order))
	seen := make(map[string]bool, len(bt.order))

	for _, name := range bt.order {
		if seen[name] {
			continue
		}
		seen[name] = true

		if progress := bt.items[name]; progress != nil {
			lines = append(lines, bt.formatStatus(progress))
		}
	}

	content := strings.Join(lines, "\n")
	if len(lines) > 0 {
		content += "\n"
	}
	return content
}

// printFinalLines prints one plain line per item with its final status.
// Must be called with mu held.
func (bt *BaseTracker[S]) printFinalLines() {
	for _, name := range bt.order {
		progress, ok := bt.items[name]
		if !ok || progress == nil {
			continue
		}
		// Items whose final line was already streamed when they
		// completed are not printed again.
		if bt.printed[name] {
			continue
		}
		// Best-effort final output: there is nowhere to report a write
		// error once the run is over.
		_, _ = fmt.Fprintln(bt.out, bt.formatStatusPlain(progress))
	}
}

// formatStatusPlain formats a single item's status without ANSI styling,
// so columns stay aligned when the output is not a terminal.
func (bt *BaseTracker[S]) formatStatusPlain(progress *ItemProgress[S]) string {
	formatter, ok := bt.statusConfig[progress.Status]
	if !ok {
		formatter = StatusFormatter{Icon: "?", StatusText: "Unknown"}
	}

	icon := stripANSI(formatter.Icon)
	statusText := stripANSI(formatter.StatusText)

	if progress.Message != "" {
		return fmt.Sprintf("%s %-*s %s %s",
			icon,
			NamePadding, progress.Name,
			statusText,
			progress.Message)
	}
	return fmt.Sprintf("%s %-*s %s", icon, NamePadding, progress.Name, statusText)
}

// stripANSI removes ANSI escape sequences from s.
func stripANSI(s string) string {
	return ansiEscape.ReplaceAllString(s, "")
}

// formatStatus formats a single item's status for display.
func (bt *BaseTracker[S]) formatStatus(progress *ItemProgress[S]) string {
	formatter, ok := bt.statusConfig[progress.Status]
	if !ok {
		formatter = StatusFormatter{
			Icon:       pterm.Gray("?"),
			StatusText: pterm.Gray("Unknown"),
		}
	}

	name := pterm.Bold.Sprint(progress.Name)

	if progress.Message != "" {
		return fmt.Sprintf("%s %-*s %s %s",
			formatter.Icon,
			NamePadding, name,
			formatter.StatusText,
			pterm.Gray(progress.Message))
	}
	return fmt.Sprintf("%s %-*s %s", formatter.Icon, NamePadding, name, formatter.StatusText)
}

// GetStatus returns the current status of an item.
func (bt *BaseTracker[S]) GetStatus(name string) (S, bool) {
	bt.mu.Lock()
	defer bt.mu.Unlock()

	if progress, exists := bt.items[name]; exists {
		return progress.Status, true
	}

	var zero S
	return zero, false
}

// Count returns the number of tracked items.
func (bt *BaseTracker[S]) Count() int {
	bt.mu.Lock()
	defer bt.mu.Unlock()
	return len(bt.items)
}
