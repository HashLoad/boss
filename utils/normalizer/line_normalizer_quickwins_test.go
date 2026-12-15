package normalizer_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/hashload/boss/utils/normalizer"
)

// TestNormalizeDirectoryLineEndings_QuickWins_NonexistentDir covers the
// WalkDir error branch: walking a directory that does not exist fails.
func TestNormalizeDirectoryLineEndings_QuickWins_NonexistentDir(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	if err := normalizer.NormalizeDirectoryLineEndings(missing); err == nil {
		t.Error("NormalizeDirectoryLineEndings() on a missing directory expected error, got nil")
	}
}

// TestNormalizeFileLineEndings_QuickWins_NonexistentFile covers the
// os.ReadFile error branch.
func TestNormalizeFileLineEndings_QuickWins_NonexistentFile(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.pas")
	if err := normalizer.NormalizeFileLineEndings(missing); err == nil {
		t.Error("NormalizeFileLineEndings() on a missing file expected error, got nil")
	}
}

// TestNormalizeFileLineEndings_QuickWins_AlreadyCRLF covers the no-op branch:
// a file that is already CRLF is left untouched.
func TestNormalizeFileLineEndings_QuickWins_AlreadyCRLF(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unit.pas")
	original := []byte("unit Sample;\r\ninterface\r\n\r\nimplementation\r\nend.\r\n")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatalf("failed to write fixture: %v", err)
	}

	if err := normalizer.NormalizeFileLineEndings(path); err != nil {
		t.Fatalf("NormalizeFileLineEndings() error = %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read back fixture: %v", err)
	}
	if !bytes.Equal(got, original) {
		t.Errorf("already-CRLF file was modified:\ngot  %q\nwant %q", got, original)
	}
}

// TestNormalizeFileLineEndings_QuickWins_LeadingLF covers a file whose very
// first byte is a bare LF (the i == 0 case of the raw-LF scan).
func TestNormalizeFileLineEndings_QuickWins_LeadingLF(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unit.pas")
	if err := os.WriteFile(path, []byte("\nunit Sample;\nend.\n"), 0600); err != nil {
		t.Fatalf("failed to write fixture: %v", err)
	}

	if err := normalizer.NormalizeFileLineEndings(path); err != nil {
		t.Fatalf("NormalizeFileLineEndings() error = %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read back fixture: %v", err)
	}
	if !bytes.Equal(got, []byte("\r\nunit Sample;\r\nend.\r\n")) {
		t.Errorf("got %q, want CRLF content", got)
	}
}

// TestNormalizeFileLineEndings_QuickWins_NoLineEndings covers a file with no
// line endings at all, which is also a no-op.
func TestNormalizeFileLineEndings_QuickWins_NoLineEndings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unit.pas")
	original := []byte("unit Sample;")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatalf("failed to write fixture: %v", err)
	}

	if err := normalizer.NormalizeFileLineEndings(path); err != nil {
		t.Fatalf("NormalizeFileLineEndings() error = %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read back fixture: %v", err)
	}
	if !bytes.Equal(got, original) {
		t.Errorf("file without line endings was modified: got %q", got)
	}
}
