//nolint:testpackage // Testing internal functions
package upgrade

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestGetAssetFromFile_InvalidFile tests error handling for invalid file.
func TestGetAssetFromFile_InvalidFile(t *testing.T) {
	tempDir := t.TempDir()
	tempFile := filepath.Join(tempDir, "invalid.zip")

	// Create an empty file (not a valid zip)
	f, err := os.Create(tempFile)
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	f.Close()

	file, err := os.Open(tempFile)
	if err != nil {
		t.Fatalf("Failed to open temp file: %v", err)
	}
	defer file.Close()

	_, err = getAssetFromFile(file, "test.zip")
	if err == nil {
		t.Error("getAssetFromFile() should return error for invalid zip")
	}
}

// TestReadFileFromZip_ValidZip tests reading from a valid zip file.
func TestReadFileFromZip_ValidZip(t *testing.T) {
	tempDir := t.TempDir()
	zipPath := filepath.Join(tempDir, "test.zip")

	// Create a valid zip file with expected structure: the binary at the
	// archive root, as produced by GoReleaser
	expectedContent := []byte("test content")
	assetPath := binaryName()

	zipFile, err := os.Create(zipPath)
	if err != nil {
		t.Fatalf("Failed to create zip file: %v", err)
	}

	w := zip.NewWriter(zipFile)
	f, err := w.Create(assetPath)
	if err != nil {
		t.Fatalf("Failed to create file in zip: %v", err)
	}
	_, err = f.Write(expectedContent)
	if err != nil {
		t.Fatalf("Failed to write to zip: %v", err)
	}
	w.Close()
	zipFile.Close()

	// Now read from it
	file, err := os.Open(zipPath)
	if err != nil {
		t.Fatalf("Failed to open zip: %v", err)
	}
	defer file.Close()

	stat, err := file.Stat()
	if err != nil {
		t.Fatalf("Failed to stat file: %v", err)
	}

	content, err := readFileFromZip(file, "test.zip", stat)
	if err != nil {
		t.Fatalf("readFileFromZip() error: %v", err)
	}

	if string(content) != string(expectedContent) {
		t.Errorf("readFileFromZip() content mismatch: got %s, want %s", content, expectedContent)
	}
}

// TestReadFileFromZip_AssetNotFound tests error when asset is not in zip.
func TestReadFileFromZip_AssetNotFound(t *testing.T) {
	tempDir := t.TempDir()
	zipPath := filepath.Join(tempDir, "test.zip")

	// Create a zip without the expected asset
	zipFile, err := os.Create(zipPath)
	if err != nil {
		t.Fatalf("Failed to create zip file: %v", err)
	}

	w := zip.NewWriter(zipFile)
	f, err := w.Create("other-file.txt")
	if err != nil {
		t.Fatalf("Failed to create file in zip: %v", err)
	}
	_, _ = f.Write([]byte("other content"))
	w.Close()
	zipFile.Close()

	file, err := os.Open(zipPath)
	if err != nil {
		t.Fatalf("Failed to open zip: %v", err)
	}
	defer file.Close()

	stat, err := file.Stat()
	if err != nil {
		t.Fatalf("Failed to stat file: %v", err)
	}

	_, err = readFileFromZip(file, "test.zip", stat)
	if err == nil {
		t.Error("readFileFromZip() should return error when asset not found")
	}
}

// TestReadFileFromTargz_InvalidFile tests error handling for invalid targz.
func TestReadFileFromTargz_InvalidFile(t *testing.T) {
	tempDir := t.TempDir()
	tempFile := filepath.Join(tempDir, "invalid.tar.gz")

	// Create an empty file (not a valid tar.gz)
	f, err := os.Create(tempFile)
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	f.Close()

	file, err := os.Open(tempFile)
	if err != nil {
		t.Fatalf("Failed to open temp file: %v", err)
	}
	defer file.Close()

	_, err = readFileFromTargz(file, "test.tar.gz")
	if err == nil {
		t.Error("readFileFromTargz() should return error for invalid targz")
	}
}

// TestReadFileFromTargz_ValidTargz tests reading from a valid tar.gz file.
func TestReadFileFromTargz_ValidTargz(t *testing.T) {
	tempDir := t.TempDir()
	tarPath := filepath.Join(tempDir, "test.tar.gz")

	// Create a valid tar.gz file with the binary at the archive root,
	// as produced by GoReleaser
	expectedContent := []byte("test content")

	tarFile, err := os.Create(tarPath)
	if err != nil {
		t.Fatalf("Failed to create tar.gz file: %v", err)
	}

	gzipWriter := gzip.NewWriter(tarFile)
	tarWriter := tar.NewWriter(gzipWriter)
	err = tarWriter.WriteHeader(&tar.Header{
		Name: binaryName(),
		Mode: 0o755,
		Size: int64(len(expectedContent)),
	})
	if err != nil {
		t.Fatalf("Failed to write tar header: %v", err)
	}
	_, err = tarWriter.Write(expectedContent)
	if err != nil {
		t.Fatalf("Failed to write to tar.gz: %v", err)
	}
	tarWriter.Close()
	gzipWriter.Close()
	tarFile.Close()

	// Now read from it
	file, err := os.Open(tarPath)
	if err != nil {
		t.Fatalf("Failed to open tar.gz: %v", err)
	}
	defer file.Close()

	content, err := readFileFromTargz(file, "test.tar.gz")
	if err != nil {
		t.Fatalf("readFileFromTargz() error: %v", err)
	}

	if string(content) != string(expectedContent) {
		t.Errorf("readFileFromTargz() content mismatch: got %s, want %s", content, expectedContent)
	}
}

// errReader is a reader that always fails, used to test read error handling.
type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("read error") }

// TestReadLimited tests the size-limited read used against decompression bombs.
func TestReadLimited(t *testing.T) {
	content, err := readLimited(strings.NewReader("test content"), 100, "test data")
	if err != nil {
		t.Fatalf("readLimited() error: %v", err)
	}
	if string(content) != "test content" {
		t.Errorf("readLimited() content mismatch: got %s, want %s", content, "test content")
	}

	_, err = readLimited(strings.NewReader("test content"), 4, "test data")
	if err == nil {
		t.Error("readLimited() should return error when data exceeds the limit")
	}

	_, err = readLimited(errReader{}, 100, "test data")
	if err == nil {
		t.Error("readLimited() should return error when the read fails")
	}
}

// TestReadFileFromTargz_BinaryTooLarge tests that a tar.gz entry whose declared
// size exceeds the limit is rejected without reading its body.
func TestReadFileFromTargz_BinaryTooLarge(t *testing.T) {
	tempDir := t.TempDir()
	tarPath := filepath.Join(tempDir, "test.tar.gz")

	tarFile, err := os.Create(tarPath)
	if err != nil {
		t.Fatalf("Failed to create tar.gz file: %v", err)
	}

	gzipWriter := gzip.NewWriter(tarFile)
	tarWriter := tar.NewWriter(gzipWriter)
	err = tarWriter.WriteHeader(&tar.Header{
		Name: binaryName(),
		Mode: 0o755,
		Size: maxBinarySize + 1,
	})
	if err != nil {
		t.Fatalf("Failed to write tar header: %v", err)
	}
	_, err = tarWriter.Write([]byte("test content"))
	if err != nil {
		t.Fatalf("Failed to write to tar.gz: %v", err)
	}
	// Closing fails because the declared size was not fully written; the
	// header was already flushed, which is all this test needs.
	_ = tarWriter.Close()
	_ = gzipWriter.Close()
	tarFile.Close()

	file, err := os.Open(tarPath)
	if err != nil {
		t.Fatalf("Failed to open tar.gz: %v", err)
	}
	defer file.Close()

	_, err = readFileFromTargz(file, "test.tar.gz")
	if err == nil {
		t.Error("readFileFromTargz() should return error when binary exceeds maximum size")
	}
}
