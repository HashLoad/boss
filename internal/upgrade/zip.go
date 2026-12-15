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

			return io.ReadAll(rc)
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
			return io.ReadAll(tarReader)
		}
	}

	return nil, fmt.Errorf("failed to find asset %s in tar.gz", assetName)
}
