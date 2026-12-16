//nolint:testpackage // Testing internal functions
package upgrade

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/go-github/v69/github"
)

// TestDownloadAsset_NonOKStatusReturnsError verifies downloadAsset returns an
// error instead of saving an error page as if it were the asset (issue #351).
func TestDownloadAsset_NonOKStatusReturnsError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("internal server error"))
	}))
	defer server.Close()

	asset := &github.ReleaseAsset{
		BrowserDownloadURL: github.Ptr(server.URL),
		Size:               github.Ptr(len("internal server error")),
	}

	file, err := downloadAsset(asset)
	if err == nil {
		if file != nil {
			_ = file.Close()
		}
		t.Fatal("downloadAsset() should return an error on HTTP 500, got nil")
	}
	if file != nil {
		_ = file.Close()
		t.Error("downloadAsset() should not return a file on HTTP 500")
	}
	if !strings.Contains(err.Error(), "500") {
		t.Errorf("downloadAsset() error = %q, want it to mention the HTTP status", err.Error())
	}
}

// TestDownloadAsset_Success verifies the happy path still works.
func TestDownloadAsset_Success(t *testing.T) {
	payload := "fake-asset-bytes"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(payload))
	}))
	defer server.Close()

	asset := &github.ReleaseAsset{
		BrowserDownloadURL: github.Ptr(server.URL),
		Size:               github.Ptr(len(payload)),
	}

	file, err := downloadAsset(asset)
	if err != nil {
		t.Fatalf("downloadAsset() error: %v", err)
	}
	defer func() { _ = file.Close() }()

	if _, seekErr := file.Seek(0, io.SeekStart); seekErr != nil {
		t.Fatalf("downloadAsset() file seek error: %v", seekErr)
	}

	content, err := io.ReadAll(file)
	if err != nil {
		t.Fatalf("downloadAsset() file read error: %v", err)
	}
	if string(content) != payload {
		t.Errorf("downloadAsset() content = %q, want %q", content, payload)
	}
}
