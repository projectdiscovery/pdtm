package pkg

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

func TestDownloadTarTruncatedLeavesNoBinary(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	payload := make([]byte, 64*1024)
	_, _ = rand.New(rand.NewSource(1)).Read(payload)
	if err := tw.WriteHeader(&tar.Header{Name: "tool", Mode: 0755, Size: int64(len(payload))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(payload); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gz.Close()

	dir := t.TempDir()
	if err := downloadTar(bytes.NewReader(buf.Bytes()[:buf.Len()/2]), "tool", dir); err == nil {
		t.Fatal("expected an error for a truncated archive")
	}
	if _, err := os.Stat(filepath.Join(dir, "tool")); err == nil {
		t.Error("partial binary left behind")
	}
}

func TestDownloadTarTruncatedSecondEntryLeavesNoBinary(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	payload := make([]byte, 64*1024)
	_, _ = rand.New(rand.NewSource(1)).Read(payload)
	for i := 0; i < 2; i++ {
		if err := tw.WriteHeader(&tar.Header{Name: "tool", Mode: 0755, Size: int64(len(payload))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(payload); err != nil {
			t.Fatal(err)
		}
	}
	_ = tw.Close()
	_ = gz.Close()

	// cut inside the second entry so the first one is fully extracted
	dir := t.TempDir()
	if err := downloadTar(bytes.NewReader(buf.Bytes()[:buf.Len()*3/4]), "tool", dir); err == nil {
		t.Fatal("expected an error for a truncated archive")
	}
	if _, err := os.Stat(filepath.Join(dir, "tool")); err == nil {
		t.Error("partial binary left behind")
	}
}

func TestDownloadZipCorruptLeavesNoBinary(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.CreateHeader(&zip.FileHeader{Name: "tool", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte("x"), 4096)
	if _, err := w.Write(payload); err != nil {
		t.Fatal(err)
	}
	_ = zw.Close()
	data := buf.Bytes()
	data[100] ^= 0xff

	dir := t.TempDir()
	if err := downloadZip(bytes.NewReader(data), "tool", dir); err == nil {
		t.Fatal("expected a checksum error")
	}
	if _, err := os.Stat(filepath.Join(dir, "tool")); err == nil {
		t.Error("corrupt binary left behind")
	}
}
