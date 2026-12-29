//go:build !windows

package path

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// bashRC writes a .bashrc for a throwaway HOME and returns its path.
func bashRC(t *testing.T, body string) (string, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/bash")
	rc := filepath.Join(home, ".bashrc")
	if err := os.WriteFile(rc, []byte(body), 0o644); err != nil {
		t.Fatalf("write .bashrc: %s", err)
	}
	return home, rc
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %s", path, err)
	}
	return string(b)
}

// -ip edits the shell's config, so the config is what decides whether there is
// work to do. When the directory is already on $PATH in the running shell but
// absent from .bashrc, the old guard treated the job as done and wrote nothing:
// the next shell had no path to the binaries.
func TestAddWritesTheConfigWhenOnlyTheEnvironmentHasThePath(t *testing.T) {
	target := "/tmp/pdtm-path-test-bin"
	_, rc := bashRC(t, "# my rc\n")
	t.Setenv("PATH", target+":/usr/bin:/bin")

	changed, err := add(target)
	if err != nil {
		t.Fatalf("add() error: %v", err)
	}
	if !changed {
		t.Fatalf("add() reported no change with the path missing from .bashrc")
	}
	if !strings.Contains(readFile(t, rc), "export PATH=$PATH:"+target) {
		t.Fatalf(".bashrc does not add %s:\n%s", target, readFile(t, rc))
	}
}

// The mirror case: the line is already in the config, so a second run must not
// append it again.
func TestAddDoesNotDuplicateALineTheConfigAlreadyHas(t *testing.T) {
	target := "/tmp/pdtm-path-test-bin"
	body := "# my rc\nexport PATH=$PATH:" + target + "\n"
	_, rc := bashRC(t, body)
	t.Setenv("PATH", "/usr/bin:/bin")

	changed, err := add(target)
	if err != nil {
		t.Fatalf("add() error: %v", err)
	}
	if changed {
		t.Fatalf("add() reported a change for a line the config already had")
	}
	if got := strings.Count(readFile(t, rc), target); got != 1 {
		t.Fatalf("the path appears %d times in .bashrc:\n%s", got, readFile(t, rc))
	}
}

// -rp has to remove the line it added. The old writer appended
// `export PATH=<the current environment>` instead, which left the original line
// in place and froze the user's PATH to whatever that shell happened to have.
func TestRemoveDeletesTheGeneratedLineAndNothingElse(t *testing.T) {
	target := "/tmp/pdtm-path-test-bin"
	body := "# my rc\nalias ll=\"ls -l\"\n\n\n# Generated for pdtm. Do not edit.\nexport PATH=$PATH:" + target + "\n\n"
	_, rc := bashRC(t, body)
	t.Setenv("PATH", target+":/usr/local/bin:/usr/bin:/bin")

	changed, err := remove(target)
	if err != nil {
		t.Fatalf("remove() error: %v", err)
	}
	if !changed {
		t.Fatalf("remove() reported no change with the line in .bashrc")
	}
	got := readFile(t, rc)
	if strings.Contains(got, target) {
		t.Fatalf("the line adding %s survived:\n%s", target, got)
	}
	if !strings.Contains(got, `alias ll="ls -l"`) {
		t.Fatalf("the rest of the file was lost:\n%s", got)
	}
	if strings.Contains(got, "export PATH=/") {
		t.Fatalf("remove() wrote an absolute PATH snapshot:\n%s", got)
	}
}

// A config that never mentioned the path is left untouched, and remove says so.
func TestRemoveLeavesAConfigWithoutThePathAlone(t *testing.T) {
	target := "/tmp/pdtm-path-test-bin"
	body := "# my rc\nalias ll=\"ls -l\"\n"
	_, rc := bashRC(t, body)
	t.Setenv("PATH", "/usr/local/bin:/usr/bin:/bin")

	changed, err := remove(target)
	if err != nil {
		t.Fatalf("remove() error: %v", err)
	}
	if changed {
		t.Fatalf("remove() reported a change for a path the config never had")
	}
	if got := readFile(t, rc); got != body {
		t.Fatalf("the file changed:\n%s", got)
	}
}
