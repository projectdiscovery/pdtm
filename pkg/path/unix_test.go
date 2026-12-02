//go:build !windows

package path

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoveFishAppendsWorkingErase(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/usr/bin/fish")
	target := filepath.Join(home, ".pdtm", "go", "bin")
	t.Setenv("PATH", "/usr/bin:"+target+":/bin")

	ok, err := remove(target)
	if err != nil {
		t.Fatalf("remove() error: %v", err)
	}
	if !ok {
		t.Fatal("remove() reported no change")
	}

	b, err := os.ReadFile(filepath.Join(home, ".config", "fish", "config.fish"))
	if err != nil {
		t.Fatalf("could not read fish config: %v", err)
	}
	// The erase line must resolve the index of the path inside
	// fish_user_paths: `contains --index <path> $fish_user_paths`. Without
	// --index contains prints nothing, and with the argument order reversed
	// it would look the path up in the wrong position - either way the
	// generated line erases nothing and the path stays in $PATH forever.
	// The erase is guarded so sourcing the config after the path is gone
	// does not fail on an empty index.
	want := "if contains " + target + " $fish_user_paths; set --erase fish_user_paths[(contains --index " + target + " $fish_user_paths)]; end"
	if !strings.Contains(string(b), want) {
		t.Fatalf("fish config missing working erase line\nwant: %s\ngot:\n%s", want, string(b))
	}
}
