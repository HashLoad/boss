//nolint:testpackage // Testing internal implementation details
package setup

import (
	"strings"
	"testing"
)

// TestBuildPathMessage_WindowsReturnsWindowsAdvice verifies the Windows
// branch is actually returned: it used to be built into a strings.Builder
// that was discarded, so Windows users got the Unix bash advice instead.
func TestBuildPathMessage_WindowsReturnsWindowsAdvice(t *testing.T) {
	paths := []string{`C:\Users\vinic\.boss\modules\.bin`, `C:\Users\vinic\.boss\env\bpl`}

	msg := buildPathMessage("windows", "", paths)

	if !strings.Contains(msg, "sysdm.cpl") {
		t.Errorf("windows message = %q, want it to mention sysdm.cpl", msg)
	}
	if strings.Contains(msg, ".bashrc") || strings.Contains(msg, "export PATH") {
		t.Errorf("windows message = %q, want no bash advice on Windows", msg)
	}
	for _, p := range paths {
		if !strings.Contains(msg, p) {
			t.Errorf("windows message = %q, want it to list path %q", msg, p)
		}
	}
}

// TestBuildPathMessage_UnixReturnsShellAdvice verifies the Unix branch
// still returns the shell export advice for the detected shell.
func TestBuildPathMessage_UnixReturnsShellAdvice(t *testing.T) {
	paths := []string{"/home/user/.boss/bin"}

	bash := buildPathMessage("linux", "/bin/bash", paths)
	if !strings.Contains(bash, ".bashrc") || !strings.Contains(bash, "export PATH") {
		t.Errorf("linux/bash message = %q, want bash export advice", bash)
	}
	if strings.Contains(bash, "sysdm.cpl") {
		t.Errorf("linux/bash message = %q, want no Windows advice on Linux", bash)
	}

	zsh := buildPathMessage("darwin", "/bin/zsh", paths)
	if !strings.Contains(zsh, ".zshrc") {
		t.Errorf("darwin/zsh message = %q, want zsh config advice", zsh)
	}

	fish := buildPathMessage("linux", "/usr/bin/fish", paths)
	if !strings.Contains(fish, ".config/fish/config.fish") {
		t.Errorf("linux/fish message = %q, want fish config advice", fish)
	}
}
