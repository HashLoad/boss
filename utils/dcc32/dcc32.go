// Package dcc32 provides utilities for locating the Delphi command-line compiler (dcc32.exe).
// It searches the system PATH for installed Delphi compilers.
package dcc32

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
)

// GetDcc32DirByCmd returns the directory of the dcc32 executable found in the system path.
func GetDcc32DirByCmd() []string {
	command := exec.CommandContext(context.Background(), "where", "dcc32")
	output, err := command.Output()

	if err != nil {
		return []string{}
	}

	installations := []string{}
	for _, exePath := range parseWhereOutput(string(output)) {
		installations = append(installations, filepath.Dir(exePath))
	}

	return installations
}

// parseWhereOutput returns the dcc32.exe paths listed in `where` output,
// splitting on any line break (\n, \r\n or bare \r). The old code deleted
// \r before splitting on \n, which fused \r-separated lines into one
// entry — and the fused entry became a stored Delphi path of two paths
// concatenated with no separator.
func parseWhereOutput(output string) []string {
	output = strings.ReplaceAll(output, "\t", "")
	// Normalize every line break to \n first: deleting \r outright
	// would fuse lines separated by a bare \r.
	output = strings.ReplaceAll(output, "\r\n", "\n")
	output = strings.ReplaceAll(output, "\r", "\n")

	if len(strings.ReplaceAll(output, "\n", "")) == 0 {
		return []string{}
	}

	paths := []string{}
	for value := range strings.SplitSeq(output, "\n") {
		if len(strings.TrimSpace(value)) > 0 {
			paths = append(paths, value)
		}
	}

	return paths
}
