package runner

import (
	"os"
	"path/filepath"
	"testing"
)

// A config file named with -config has to be read: the file's contents are the
// configuration, and its path is not.
func TestLoadConfigFromReadsTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("silent: true\nbinary-path: /tmp/pdtm-test-bin\n"), 0o600); err != nil {
		t.Fatalf("write config: %s", err)
	}
	options := &Options{}
	if err := options.loadConfigFrom(path); err != nil {
		t.Fatalf("loadConfigFrom: %s", err)
	}
	if !options.Silent {
		t.Fatalf("silent from the config file was not applied")
	}
	if options.Path != "/tmp/pdtm-test-bin" {
		t.Fatalf("binary-path from the config file was not applied: %q", options.Path)
	}
}

// A config file that is missing or malformed is an error the caller can report,
// not a silent no-op.
func TestLoadConfigFromReportsFailures(t *testing.T) {
	if err := (&Options{}).loadConfigFrom(filepath.Join(t.TempDir(), "absent.yaml")); err == nil {
		t.Fatalf("a missing config file was reported as success")
	}
	path := filepath.Join(t.TempDir(), "bad.yaml")
	if err := os.WriteFile(path, []byte("silent: [unclosed\n"), 0o600); err != nil {
		t.Fatalf("write config: %s", err)
	}
	if err := (&Options{}).loadConfigFrom(path); err == nil {
		t.Fatalf("a malformed config file was reported as success")
	}
}

// The default location is read too. It was skipped outright - the loader ran
// only when -config named something else - so a config file at the default path
// could not affect a run.
func TestApplyConfigFileReadsTheDefaultLocation(t *testing.T) {
	dir := t.TempDir()
	previous := defaultConfigLocation
	defaultConfigLocation = filepath.Join(dir, "config.yaml")
	defer func() { defaultConfigLocation = previous }()

	// Absent at the default location is not an error: pdtm runs without a config.
	if err := (&Options{ConfigFile: defaultConfigLocation}).applyConfigFile(); err != nil {
		t.Fatalf("a missing default config file was an error: %s", err)
	}

	if err := os.WriteFile(defaultConfigLocation, []byte("binary-path: /tmp/from-default\n"), 0o600); err != nil {
		t.Fatalf("write config: %s", err)
	}
	options := &Options{ConfigFile: defaultConfigLocation}
	if err := options.applyConfigFile(); err != nil {
		t.Fatalf("applyConfigFile: %s", err)
	}
	if options.Path != "/tmp/from-default" {
		t.Fatalf("the default config file was not applied: %q", options.Path)
	}
}

// A file the user named that cannot be read is an error, not a silent run on
// defaults.
func TestApplyConfigFileReportsAnUnusableFile(t *testing.T) {
	options := &Options{ConfigFile: filepath.Join(t.TempDir(), "absent.yaml")}
	if err := options.applyConfigFile(); err == nil {
		t.Fatalf("a missing file named with -config was reported as success")
	}
	bad := filepath.Join(t.TempDir(), "bad.yaml")
	if err := os.WriteFile(bad, []byte("silent: [unclosed\n"), 0o600); err != nil {
		t.Fatalf("write config: %s", err)
	}
	if err := (&Options{ConfigFile: bad}).applyConfigFile(); err == nil {
		t.Fatalf("a malformed config file was reported as success")
	}
}

// An empty config file is a file with no settings, not a broken one: the
// repository's own test setup creates one at the default location before it runs
// the binary, and treating it as an error stopped the run with
// "could not read config file ...: EOF".
func TestApplyConfigFileAcceptsAnEmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatalf("write config: %s", err)
	}
	if err := (&Options{ConfigFile: path}).applyConfigFile(); err != nil {
		t.Fatalf("an empty config file was an error: %s", err)
	}
}
