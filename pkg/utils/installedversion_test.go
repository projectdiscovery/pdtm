package utils

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/logrusorgru/aurora/v4"
	"github.com/projectdiscovery/pdtm/pkg/types"
)

func writeVersionStub(t *testing.T, dir, name, reported string) {
	t.Helper()
	script := "#!/bin/sh\necho \"Current Version: " + reported + "\"\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestInstalledVersionComparesWholeVersions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stub")
	}
	au := aurora.New(aurora.WithColors(false))
	tests := []struct {
		name      string
		installed string
		latest    string
		outdated  bool
	}{
		{"same version", "v1.6.10", "1.6.10", false},
		{"patch is a prefix of the latest patch", "v1.6.1", "1.6.10", true},
		{"minor is a suffix of the latest", "v1.6.1", "11.6.1", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeVersionStub(t, dir, "faketool", tt.installed)
			tool := types.Tool{Name: "faketool", Repo: "faketool", Version: tt.latest}
			got := InstalledVersion(tool, dir, au)
			if tt.outdated != strings.Contains(got, "outdated") {
				t.Fatalf("installed %s, latest %s: got %q, outdated=%v expected", tt.installed, tt.latest, got, tt.outdated)
			}
		})
	}
}
