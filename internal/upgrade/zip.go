// Package upgrade handles ZIP and TAR.GZ archive extraction for Boss updates.
// This file provides utilities for reading files from compressed archives.
package upgrade

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
)

// maxBinarySize is the largest decompressed boss binary the updater accepts.
// It guards the self-update against decompression bombs (gosec G110 / CWE-409):
// a hostile release archive could otherwise expand to gigabytes in memory.
// The boss binary is around 20MB, so 100MiB leaves ample headroom. It is int64
// so the limit can be compared with tar header sizes and reader limits without
// integer conversions (gosec G115).
const maxBinarySize int64 = 100 << 20 // 100 MiB

// readLimited reads all of r, limiting the read to limit+1 bytes, and rejects
// the data if it exceeds limit instead of silently truncating it.
func readLimited(r io.Reader, limit int64, what string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", what, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s exceeds maximum size of %d bytes", what, limit)
	}
	return data, nil
}

// getAssetFromFile returns the asset from the file.
func getAssetFromFile(file *os.File, assetName string) ([]byte, error) {
	stat, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("failed to stat file: %w", err)
	}

	if strings.HasSuffix(assetName, ".zip") {
		return readFileFromZip(file, assetName, stat)
	}

	return readFileFromTargz(file, assetName)
}

// binaryName returns the name of the boss binary inside the release archive.
// GoReleaser places the binary at the archive root.
func binaryName() string {
	if runtime.GOOS == goosWindows {
		return "boss.exe"
	}
	return "boss"
}

// readFileFromZip reads the file from the zip.
func readFileFromZip(file *os.File, assetName string, stat os.FileInfo) ([]byte, error) {
	reader, err := zip.NewReader(file, stat.Size())
	if err != nil {
		return nil, fmt.Errorf("failed to create zip reader: %w", err)
	}

	for _, file := range reader.File {
		if file.Name == binaryName() {
			rc, err := file.Open()
			if err != nil {
				return nil, fmt.Errorf("failed to open file: %w", err)
			}
			defer func() { _ = rc.Close() }()

			return readLimited(rc, maxBinarySize, "binary in zip")
		}
	}

	return nil, fmt.Errorf("failed to find asset %s in zip", assetName)
}

// readFileFromTargz reads the file from the tar.gz.
func readFileFromTargz(file *os.File, assetName string) ([]byte, error) {
	gzipReader, err := gzip.NewReader(file)
	if err != nil {
		return nil, fmt.Errorf("failed to create gzip reader: %w", err)
	}
	defer func() { _ = gzipReader.Close() }()

	tarReader := tar.NewReader(gzipReader)

	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("failed to read tar header: %w", err)
		}

		if header.Name == binaryName() {
			if header.Size > maxBinarySize {
				return nil, fmt.Errorf("binary in tar.gz exceeds maximum size of %d bytes", maxBinarySize)
			}

			return readLimited(tarReader, maxBinarySize, "binary in tar.gz")
		}
	}

	return nil, fmt.Errorf("failed to find asset %s in tar.gz", assetName)
}
