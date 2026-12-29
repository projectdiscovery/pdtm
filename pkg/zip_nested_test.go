package pkg

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// archiveWith builds a zip whose single entry is named entry and holds body.
func archiveWith(t *testing.T, entry string, body []byte) []byte {
	t.Helper()
	buf := &bytes.Buffer{}
	w := zip.NewWriter(buf)
	f, err := w.Create(entry)
	require.NoError(t, err)
	_, err = f.Write(body)
	require.NoError(t, err)
	require.NoError(t, w.Close())
	return buf.Bytes()
}

// A release archive may keep the binary inside a directory. The tar path takes
// the base name, so the zip path has to find it the same way instead of
// reporting that the binary is missing.
func TestDownloadZipFindsABinaryInsideADirectory(t *testing.T) {
	dir := t.TempDir()
	body := []byte("#!/bin/sh\necho dnsx\n")

	err := downloadZip(bytes.NewReader(archiveWith(t, "dnsx_1.3.1_linux_amd64/dnsx", body)), "dnsx", dir)
	require.NoError(t, err, "a binary inside a directory was reported as missing")

	got, err := os.ReadFile(filepath.Join(dir, "dnsx"))
	require.NoError(t, err, "the binary was not extracted next to the other tools")
	require.Equal(t, body, got)
}
