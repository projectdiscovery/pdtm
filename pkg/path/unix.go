//go:build !windows

package path

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/projectdiscovery/gologger"
	errorutil "github.com/projectdiscovery/utils/errors"
	fileutil "github.com/projectdiscovery/utils/file"
	sliceutil "github.com/projectdiscovery/utils/slice"
)

var confList = []*Config{
	{
		shellName: "bash",
		rcFile:    ".bashrc",
	},
	{
		shellName: "zsh",
		rcFile:    ".zshrc",
	},
	{
		shellName: "fish",
		rcFile:    ".config/fish/config.fish",
	},
}

func (c *Config) GetRCFilePath() (string, error) {
	home, err := os.UserHomeDir()
	if nil != err {
		return "", err
	}
	rcFilePath := filepath.Join(home, c.rcFile)

	// For fish, ensure the directory exists
	if c.shellName == "fish" {
		configDir := filepath.Dir(rcFilePath)
		if !fileutil.FolderExists(configDir) {
			if err := os.MkdirAll(configDir, os.ModePerm); err != nil {
				return "", fmt.Errorf("failed to create fish config directory %v got %v", configDir, err)
			}
		}
	}

	if fileutil.FileExists(rcFilePath) {
		return rcFilePath, nil
	}
	// if file doesn't exist create empty file
	if err := os.WriteFile(rcFilePath, []byte("#\n"), 0644); err != nil {
		return "", fmt.Errorf("failed to create rcFile %v got %v", rcFilePath, err)
	}
	return rcFilePath, nil
}

func lookupConfFromShell() (*Config, error) {
	shell := filepath.Base(os.Getenv("SHELL"))
	for _, conf := range confList {
		if conf.shellName == shell {
			if _, err := conf.GetRCFilePath(); err != nil {
				return nil, err
			}
			return conf, nil
		}
	}
	// assume bash as default shell if variable is empty in unix distros
	if shell == "." && len(confList) > 1 {
		conf := confList[0]
		if _, err := conf.GetRCFilePath(); err != nil {
			return nil, err
		}
		return conf, nil
	}
	return nil, errors.New("shell not supported")
}

func isSet(path string) (bool, error) {
	pathVars := paths()
	return sliceutil.Contains(pathVars, path), nil
}

// add puts the path on $PATH for future shells. The shell's config file is what
// decides whether there is work to do: $PATH in the running process says nothing
// about the next shell, so a directory already exported in this session but
// missing from .bashrc was never written to the config, and a line the config
// already had was appended a second time.
func add(path string) (bool, error) {
	conf, err := lookupConfFromShell()
	if err != nil {
		return false, errorutil.NewWithErr(err).Msgf("add %s to $PATH env", path)
	}

	var script string
	if conf.shellName == "fish" {
		if set, _ := isSet(path); set {
			return false, nil
		}
		script = fmt.Sprintf("fish_add_path %s\n\n", path)
	} else {
		rcFilePath, err := conf.GetRCFilePath()
		if err != nil {
			return false, err
		}
		content, err := os.ReadFile(rcFilePath)
		if err != nil {
			return false, err
		}
		if configAddsPath(string(content), path) {
			gologger.Info().Msgf("%s is already added to $PATH in %s", path, conf.rcFile)
			return false, nil
		}
		script = fmt.Sprintf("export PATH=$PATH:%s\n\n", path)
	}

	return exportToConfig(conf, path, script)
}

func remove(path string) (bool, error) {
	conf, err := lookupConfFromShell()
	if err != nil {
		return false, errorutil.NewWithErr(err).Msgf("remove %s from $PATH env", path)
	}

	if conf.shellName == "fish" {
		if set, _ := isSet(path); !set {
			return false, nil
		}
		// only erase when the path is present, so sourcing the config again is a no-op
		script := fmt.Sprintf("if contains %s $fish_user_paths; set --erase fish_user_paths[(contains --index %s $fish_user_paths)]; end\n\n", path, path)
		return exportToConfig(conf, path, script)
	}

	return removeFromConfig(conf, path)
}

// removeFromConfig deletes the lines that put path on $PATH and leaves the rest
// of the file alone. The old writer appended `export PATH=<the environment of
// the shell that ran pdtm>` instead, so the line it was asked to remove stayed
// and the user's PATH was frozen to whatever that shell happened to have.
func removeFromConfig(config *Config, path string) (bool, error) {
	rcFilePath, err := config.GetRCFilePath()
	if err != nil {
		return false, err
	}
	content, err := os.ReadFile(rcFilePath)
	if err != nil {
		return false, err
	}

	lines := strings.Split(string(content), "\n")
	kept := make([]string, 0, len(lines))
	removed := 0
	for _, line := range lines {
		if !configLineAddsPath(line, path) {
			kept = append(kept, line)
			continue
		}
		removed++
		// The line pdtm wrote sits under a marker of its own; a marker left
		// behind introduces nothing.
		for j := len(kept) - 1; j >= 0; j-- {
			trimmed := strings.TrimSpace(kept[j])
			if trimmed == "" {
				continue
			}
			if trimmed == pdtmConfigMarker {
				kept = kept[:j]
			}
			break
		}
	}
	if removed == 0 {
		return false, nil
	}
	if err := os.WriteFile(rcFilePath, []byte(strings.Join(kept, "\n")), 0644); err != nil {
		return false, err
	}
	gologger.Info().Msgf("Run `source ~/%s` to remove %s from $PATH", config.rcFile, path)
	return true, nil
}

// pdtmConfigMarker introduces the block pdtm writes into a shell config.
const pdtmConfigMarker = "# Generated for pdtm. Do not edit."

// configAddsPath reports whether the config already puts path on $PATH, in any
// of the forms a shell config uses for it.
func configAddsPath(content, path string) bool {
	for _, line := range strings.Split(content, "\n") {
		if configLineAddsPath(line, path) {
			return true
		}
	}
	return false
}

func configLineAddsPath(line, path string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return false
	}
	trimmed = strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "export ")), `"'`)
	trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "PATH="))
	want := strings.TrimSuffix(strings.Trim(path, `"'`), "/")
	for _, entry := range strings.Split(trimmed, ":") {
		if strings.TrimSpace(strings.Trim(entry, `"'`)) == want {
			return true
		}
	}
	return false
}

func paths() []string {
	return strings.Split(os.Getenv("PATH"), ":")
}

func exportToConfig(config *Config, path, script string) (bool, error) {
	rcFilePath, err := config.GetRCFilePath()
	if err != nil {
		return false, err
	}
	b, err := os.ReadFile(rcFilePath)
	if err != nil {
		return false, err
	}

	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	for _, line := range lines {
		if strings.EqualFold(line, strings.TrimSpace(script)) {
			if config.shellName == "fish" {
				gologger.Info().Msgf("Run `source %s` to add %s to $PATH ", rcFilePath, path)
			} else {
				gologger.Info().Msgf("Run `source ~/%s` to add %s to $PATH ", config.rcFile, path)
			}
			return true, nil
		}
	}
	f, err := os.OpenFile(rcFilePath, os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return false, err
	}

	script = fmt.Sprintf("\n\n%s\n%s", pdtmConfigMarker, script)
	if _, err := f.Write([]byte(script)); err != nil {
		return false, err
	}
	if err := f.Close(); err != nil {
		return false, err
	}

	if config.shellName == "fish" {
		gologger.Info().Label("WRN").Msgf("Run `source %s` to add $PATH (%s)", rcFilePath, path)
	} else {
		gologger.Info().Label("WRN").Msgf("Run `source ~/%s` to add $PATH (%s)", config.rcFile, path)
	}
	return true, nil
}
