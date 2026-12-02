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

func add(path string) (bool, error) {
	pathVars := paths()
	if sliceutil.Contains(pathVars, path) {
		return false, nil
	}

	conf, err := lookupConfFromShell()
	if err != nil {
		return false, errorutil.NewWithErr(err).Msgf("add %s to $PATH env", path)
	}

	var script string
	if conf.shellName == "fish" {
		script = fmt.Sprintf("fish_add_path %s\n\n", path)
	} else {
		script = fmt.Sprintf("export PATH=$PATH:%s\n\n", path)
	}

	return exportToConfig(conf, path, script)
}

func remove(path string) (bool, error) {
	pathVars := paths()
	if !sliceutil.Contains(pathVars, path) {
		return false, nil
	}

	conf, err := lookupConfFromShell()
	if err != nil {
		return false, errorutil.NewWithErr(err).Msgf("remove %s from $PATH env", path)
	}

	var script string
	if conf.shellName == "fish" {
		// only erase when the path is present, so sourcing the config again is a no-op
		script = fmt.Sprintf("if contains %s $fish_user_paths; set --erase fish_user_paths[(contains --index %s $fish_user_paths)]; end\n\n", path, path)
	} else {
		pathVars = sliceutil.PruneEqual(pathVars, path)
		script = fmt.Sprintf("export PATH=%s\n\n", strings.Join(pathVars, ":"))
	}

	return exportToConfig(conf, path, script)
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

	script = fmt.Sprintf("\n\n# Generated for pdtm. Do not edit.\n%s", script)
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
