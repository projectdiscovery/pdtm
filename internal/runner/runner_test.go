package runner

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGetGoBinDir(t *testing.T) {
	// ignore the settings of the machine that were made with go env -w
	t.Setenv("GOENV", "off")
	first, second := t.TempDir(), t.TempDir()

	tests := []struct {
		name   string
		goBin  string
		goPath string
		want   string
	}{
		{name: "gobin", goBin: second, goPath: first, want: second},
		{name: "gopath", goPath: first, want: filepath.Join(first, "bin")},
		{name: "several gopath entries", goPath: first + string(os.PathListSeparator) + second, want: filepath.Join(first, "bin")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GOBIN", tt.goBin)
			t.Setenv("GOPATH", tt.goPath)
			if got := getGoBinDir(); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
