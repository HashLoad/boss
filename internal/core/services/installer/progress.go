// Package installer provides progress tracking for installations.
package installer

import (
	"fmt"
	"sync"
	"time"

	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/tracker"
	"github.com/pterm/pterm"
)

// DependencyStatus represents the installation status of a dependency.
type DependencyStatus int

const (
	// StatusWaiting indicates the dependency is waiting to be processed.
	StatusWaiting DependencyStatus = iota
	// StatusCloning indicates the dependency is being cloned.
	StatusCloning
	// StatusDownloading indicates the dependency is being downloaded.
	StatusDownloading
	// StatusUpdating indicates the dependency is being updated.
	StatusUpdating
	// StatusChecking indicates the dependency is being checked.
	StatusChecking
	// StatusInstalling indicates the dependency is being installed.
	StatusInstalling
	// StatusCompleted indicates the dependency installation is completed.
	StatusCompleted
	// StatusSkipped indicates the dependency was skipped.
	StatusSkipped
	// StatusFailed indicates the dependency installation failed.
	StatusFailed
	// StatusWarning indicates a warning occurred during installation.
	StatusWarning
)

// dependencyStatusConfig defines how each status should be displayed.
//
//nolint:gochecknoglobals // Dependency status configuration
var dependencyStatusConfig = tracker.StatusConfig[DependencyStatus]{
	StatusWaiting: {
		Icon:       pterm.LightYellow("⏳"),
		StatusText: pterm.Gray("Waiting..."),
	},
	StatusCloning: {
		Icon:       pterm.LightCyan("🧬"),
		StatusText: pterm.LightCyan("Cloning..."),
	},
	StatusDownloading: {
		Icon:       pterm.LightCyan("📥"),
		StatusText: pterm.LightCyan("Downloading..."),
	},
	StatusUpdating: {
		Icon:       pterm.LightCyan("🔁"),
		StatusText: pterm.LightCyan("Updating..."),
	},
	StatusChecking: {
		Icon:       pterm.LightBlue("🔎"),
		StatusText: pterm.LightBlue("Checking..."),
	},
	StatusInstalling: {
		Icon:       pterm.LightMagenta("🔥"),
		StatusText: pterm.LightMagenta("Installing..."),
	},
	StatusCompleted: {
		Icon:       pterm.LightGreen("📦"),
		StatusText: pterm.LightGreen("Installed"),
	},
	StatusSkipped: {
		Icon:       pterm.Gray("⏩"),
		StatusText: pterm.Gray("Skipped"),
	},
	StatusFailed: {
		Icon:       pterm.LightRed("⛓️‍💥"),
		StatusText: pterm.LightRed("Failed"),
	},
	StatusWarning: {
		Icon:       pterm.LightYellow("⚠️"),
		StatusText: pterm.LightYellow("Warning"),
	},
}

// ProgressTracker wraps the generic BaseTracker for dependency installation.
// It provides convenience methods with semantic names for installation operations.
type ProgressTracker struct {
	tracker.Tracker[DependencyStatus]

	mu sync.Mutex
	// updated records the dependencies that were already present in this
	// project before the run (per the pre-run lock) and completed now, so
	// the final summary can tell "updated" apart from "installed". It is
	// set by MarkUpdated at report time — not by SetUpdating, which only
	// changes the displayed phase for a cache fetch and says nothing
	// about whether the dependency was already in this project.
	updated map[string]bool
	// final records the last final status (completed, skipped, failed,
	// warning) of each dependency. It lives on the ProgressTracker rather
	// than on the wrapped tracker so the summary stays correct when the
	// wrapped tracker is a Null tracker (quiet or debug mode), which
	// records nothing.
	final map[string]DependencyStatus
}

// InstallSummary counts the final outcome of every tracked dependency.
type InstallSummary struct {
	// Installed counts dependencies added to this project in this run.
	Installed int
	// Updated counts dependencies that were already present in this project
	// and completed in this run.
	Updated int
	// UpToDate counts dependencies that were skipped because they were
	// already installed at the required version.
	UpToDate int
	// Failed counts dependencies whose installation failed.
	Failed int
	// Warnings counts dependencies that installed with a warning.
	Warnings int
}

// Summary counts the final outcome of every dependency that reached a
// final status.
func (pt *ProgressTracker) Summary() InstallSummary {
	var summary InstallSummary

	pt.mu.Lock()
	updated := make(map[string]bool, len(pt.updated))
	for name := range pt.updated {
		updated[name] = true
	}
	final := make(map[string]DependencyStatus, len(pt.final))
	for name, status := range pt.final {
		final[name] = status
	}
	pt.mu.Unlock()

	for name, status := range final {
		switch status {
		case StatusCompleted:
			if updated[name] {
				summary.Updated++
			} else {
				summary.Installed++
			}
		case StatusSkipped:
			summary.UpToDate++
		case StatusFailed:
			summary.Failed++
		case StatusWarning:
			summary.Warnings++
		case StatusWaiting, StatusCloning, StatusDownloading, StatusUpdating, StatusChecking, StatusInstalling:
			// Non-final statuses never reach the summary.
		}
	}
	return summary
}

// Format renders the summary as one npm-style line, e.g.
// "installed 2 · updated 1 · up to date 1 · failed 0 in 1.2s".
// The warnings segment is only shown when there is at least one warning.
func (s InstallSummary) Format(elapsed time.Duration) string {
	icon := "✅"
	if s.Failed > 0 {
		icon = "❌"
	}

	text := fmt.Sprintf("installed %d · updated %d · up to date %d · failed %d",
		s.Installed, s.Updated, s.UpToDate, s.Failed)
	if s.Warnings > 0 {
		text += fmt.Sprintf(" · warnings %d", s.Warnings)
	}
	return fmt.Sprintf("%s %s in %s", icon, text, elapsed.Round(100*time.Millisecond))
}

// FormatSummary renders the one-line npm-style summary for the current
// tracker state.
func (pt *ProgressTracker) FormatSummary(elapsed time.Duration) string {
	return pt.Summary().Format(elapsed)
}

// NewProgressTracker creates a new ProgressTracker for the given dependencies.
func NewProgressTracker(deps []domain.Dependency) *ProgressTracker {
	names := make([]string, 0, len(deps))
	seen := make(map[string]bool)

	for _, dep := range deps {
		name := dep.Name()
		if seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}

	if len(names) == 0 {
		return &ProgressTracker{
			Tracker: tracker.NewNull[DependencyStatus](),
			updated: make(map[string]bool),
			final:   make(map[string]DependencyStatus),
		}
	}

	return &ProgressTracker{
		Tracker: tracker.New(names, tracker.Config[DependencyStatus]{
			DefaultStatus: StatusWaiting,
			StatusConfig:  dependencyStatusConfig,
			IsFinal: func(s DependencyStatus) bool {
				switch s {
					case StatusCompleted, StatusSkipped, StatusFailed, StatusWarning:
					return true
				default:
					return false
			}
			},
		}),
		updated: make(map[string]bool),
		final:   make(map[string]DependencyStatus),
	}
}

// AddDependency adds a transitive dependency to the tracking list.
func (pt *ProgressTracker) AddDependency(depName string) {
	pt.AddItem(depName)
}

// SetWaiting sets the status to waiting.
func (pt *ProgressTracker) SetWaiting(depName string) {
	pt.UpdateStatus(depName, StatusWaiting, "")
}

// SetCloning sets the status to cloning.
func (pt *ProgressTracker) SetCloning(depName string) {
	pt.UpdateStatus(depName, StatusCloning, "")
}

// SetDownloading sets the status to downloading with a message.
func (pt *ProgressTracker) SetDownloading(depName string, message string) {
	pt.UpdateStatus(depName, StatusDownloading, message)
}

// SetUpdating sets the status to updating with a message. It only changes
// the displayed phase: whether the dependency counts as "updated" in the
// summary is decided at report time from the pre-run lock (see MarkUpdated),
// because a cache fetch says nothing about whether the dependency was
// already in this project.
func (pt *ProgressTracker) SetUpdating(depName string, message string) {
	pt.UpdateStatus(depName, StatusUpdating, message)
}

// MarkUpdated records that a dependency was already present in this project
// before the run and completed now, so the summary counts it as "updated"
// instead of "installed". It does not change the displayed status.
func (pt *ProgressTracker) MarkUpdated(depName string) {
	pt.mu.Lock()
	if pt.updated == nil {
		pt.updated = make(map[string]bool)
	}
	pt.updated[depName] = true
	pt.mu.Unlock()
}

// SetChecking sets the status to checking with a message.
func (pt *ProgressTracker) SetChecking(depName string, message string) {
	pt.UpdateStatus(depName, StatusChecking, message)
}

// SetInstalling sets the status to installing.
func (pt *ProgressTracker) SetInstalling(depName string) {
	pt.UpdateStatus(depName, StatusInstalling, "")
}

// markFinal records a final status for a dependency. It lazily
// initializes the tracking maps so ProgressTrackers built without
// NewProgressTracker (e.g. the Null-backed one in debug mode) work too.
func (pt *ProgressTracker) markFinal(depName string, status DependencyStatus) {
	pt.mu.Lock()
	defer pt.mu.Unlock()
	if pt.final == nil {
		pt.final = make(map[string]DependencyStatus)
	}
	pt.final[depName] = status
}

// SetCompleted sets the status to completed.
func (pt *ProgressTracker) SetCompleted(depName string) {
	pt.markFinal(depName, StatusCompleted)
	pt.UpdateStatus(depName, StatusCompleted, "")
}

// SetSkipped sets the status to skipped with a reason.
func (pt *ProgressTracker) SetSkipped(depName string, reason string) {
	pt.markFinal(depName, StatusSkipped)
	pt.UpdateStatus(depName, StatusSkipped, reason)
}

// SetFailed sets the status to failed with an error.
func (pt *ProgressTracker) SetFailed(depName string, err error) {
	pt.markFinal(depName, StatusFailed)
	pt.UpdateStatus(depName, StatusFailed, err.Error())
}

// SetWarning sets the status to warning with a message.
func (pt *ProgressTracker) SetWarning(depName string, message string) {
	pt.markFinal(depName, StatusWarning)
	pt.UpdateStatus(depName, StatusWarning, message)
}
