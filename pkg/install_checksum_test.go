package pkg

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strings"
	"testing"

	"github.com/google/go-github/github"
	"github.com/projectdiscovery/pdtm/pkg/types"
)

// assetNameFor is the release asset install() looks for on this platform.
func assetNameFor(tool, version string) string {
	goos := runtime.GOOS
	if strings.EqualFold(goos, "darwin") {
		goos = "macOS"
	}
	return fmt.Sprintf("%s_%s_%s_%s", tool, strings.TrimPrefix(version, "v"), goos, runtime.GOARCH)
}

// archive builds a release archive holding a single executable named tool.
func archive(t *testing.T, tool string, asZip bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	if asZip {
		zw := zip.NewWriter(&buf)
		w, err := zw.Create(tool)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("binary"))
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	body := []byte("binary")
	if err := tw.WriteHeader(&tar.Header{Name: tool, Mode: 0o755, Size: int64(len(body))}); err != nil {
		t.Fatal(err)
	}
	_, _ = tw.Write(body)
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

// installServer serves the archive under one asset id and the checksums file
// under another, so install() can be driven without the network.
func installServer(t *testing.T, archiveBody, checksums []byte) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/asset/1", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(archiveBody)
	})
	mux.HandleFunc("/asset/2", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(checksums)
	})
	// DownloadReleaseAsset asks for the asset by id and follows the redirect.
	mux.HandleFunc("/repos/", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/assets/1"):
			http.Redirect(w, r, "/asset/1", http.StatusFound)
		case strings.HasSuffix(r.URL.Path, "/assets/2"):
			http.Redirect(w, r, "/asset/2", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	})
	return httptest.NewServer(mux)
}

func withTestGithub(t *testing.T, server *httptest.Server) {
	t.Helper()
	previous := GithubClient
	GithubClient = func() *github.Client {
		client := github.NewClient(nil)
		base, _ := url.Parse(server.URL + "/")
		client.BaseURL = base
		return client
	}
	t.Cleanup(func() { GithubClient = previous })
}

// The archive is verified against the release's checksums file, and a digest
// that does not match installs nothing.
func TestInstallRejectsAnArchiveThatDoesNotMatchItsChecksum(t *testing.T) {
	tool := "pdtmtest"
	version := "v9.9.9"
	zipAsset := assetNameFor(tool, version) + ".zip"
	body := archive(t, tool, true)
	other := sha256.Sum256([]byte("a different archive"))
	checksums := []byte(fmt.Sprintf("%s  %s\n", hex.EncodeToString(other[:]), zipAsset))

	server := installServer(t, body, checksums)
	t.Cleanup(server.Close)
	withTestGithub(t, server)

	dir := t.TempDir()
	_, err := install(types.Tool{
		Name: tool, Repo: "pdtmtest", Version: version,
		Assets: map[string]string{zipAsset: "1", tool + "_" + strings.TrimPrefix(version, "v") + "_checksums.txt": "2"},
	}, dir)
	if err == nil {
		t.Fatal("an archive whose digest does not match was installed")
	}
	if !strings.Contains(err.Error(), "does not match its checksum") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// A matching digest installs the binary, so the check is not a blanket refusal.
func TestInstallAcceptsAnArchiveThatMatchesItsChecksum(t *testing.T) {
	tool := "pdtmtest"
	version := "v9.9.9"
	zipAsset := assetNameFor(tool, version) + ".zip"
	body := archive(t, tool, true)
	sum := sha256.Sum256(body)
	checksums := []byte(fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), zipAsset))

	server := installServer(t, body, checksums)
	t.Cleanup(server.Close)
	withTestGithub(t, server)

	dir := t.TempDir()
	installed, err := install(types.Tool{
		Name: tool, Repo: "pdtmtest", Version: version,
		Assets: map[string]string{zipAsset: "1", tool + "_" + strings.TrimPrefix(version, "v") + "_checksums.txt": "2"},
	}, dir)
	if err != nil {
		t.Fatalf("a verified archive was not installed: %v", err)
	}
	if installed != version {
		t.Fatalf("installed version %q, want %q", installed, version)
	}
}
