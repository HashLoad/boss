// Package config provides cache management commands.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/hashload/boss/internal/core/services/gc"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/msg"
	"github.com/mattn/go-isatty"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

// RegisterCmd registers the cache command.
func RegisterCmd(cmd *cobra.Command) {
	purgeCacheCmd := &cobra.Command{
		Use:   "cache",
		Short: "Configure cache",
	}

	rmCacheCmd := &cobra.Command{
		Use:     "rm",
		Short:   "Remove cache",
		Aliases: []string{"purge", "clean"},
		Long:    "Remove all cached modules. This will free up disk space but modules will need to be re-downloaded.",
		RunE: func(_ *cobra.Command, _ []string) error {
			return removeCacheWithConfirmation()
		},
	}

	purgeCacheCmd.AddCommand(rmCacheCmd)

	cmd.AddCommand(purgeCacheCmd)
}

// removeCacheWithConfirmation removes the cache with confirmation.
func removeCacheWithConfirmation() error {
	modulesDir := env.GetModulesDir()

	var totalSize int64
	err := filepath.Walk(modulesDir, func(_ string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			totalSize += info.Size()
		}
		return nil
	})

	if err != nil {
		msg.Warn("Could not calculate cache size: %s", err)
	}

	sizeStr := formatBytes(totalSize)

	entries, _ := os.ReadDir(modulesDir)
	moduleCount := 0
	for _, entry := range entries {
		if entry.IsDir() {
			moduleCount++
		}
	}

	msg.Warn("This will remove ALL cached modules")
	msg.Info("  Modules: %d", moduleCount)
	msg.Info("  Size: %s", sizeStr)
	msg.Info("  Path: %s\n", modulesDir)

	// The interactive confirmation reads key presses from the terminal.
	// Without a TTY its keyboard listener spins on empty reads instead of
	// returning, so the command would hang forever in scripts and CI.
	// Refuse to prompt when stdin is not a terminal.
	if !isatty.IsTerminal(os.Stdin.Fd()) && !isatty.IsCygwinTerminal(os.Stdin.Fd()) {
		return errors.New("cannot ask for confirmation: stdin is not a terminal; " +
			"run 'boss config cache rm' in an interactive terminal")
	}

	result, _ := pterm.DefaultInteractiveConfirm.
		WithDefaultValue(false).
		WithDefaultText("Are you sure you want to continue?").
		Show()

	if !result {
		msg.Info("Cache purge cancelled")
		return nil
	}

	return gc.RunGC(true)
}

// formatBytes formats bytes to string.
func formatBytes(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}
