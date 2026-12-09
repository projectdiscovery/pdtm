package pkg

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/charmbracelet/glamour"
)

func TestDownloadZipLeavesNoFileForUnreadableEntry(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.CreateRaw(&zip.FileHeader{Name: "faketool", Method: 99})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("not a real stream"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	if err := downloadZip(&buf, "faketool", dir); err == nil {
		t.Fatal("expected an error for an entry with an unsupported compression method")
	}
	if _, err := os.Stat(filepath.Join(dir, "faketool")); !os.IsNotExist(err) {
		t.Fatalf("an empty binary was left behind: %v", err)
	}
}

func TestPrintReleaseBodyWithoutRenderer(t *testing.T) {
	old := newTermRenderer
	t.Cleanup(func() { newTermRenderer = old })
	newTermRenderer = func(...glamour.TermRendererOption) (*glamour.TermRenderer, error) {
		return nil, errors.New("no renderer")
	}
	printReleaseBody("# notes")
}
