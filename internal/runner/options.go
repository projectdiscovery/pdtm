package runner

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/logrusorgru/aurora/v4"
	"github.com/projectdiscovery/goflags"
	"github.com/projectdiscovery/gologger"
	"github.com/projectdiscovery/gologger/formatter"
	"github.com/projectdiscovery/gologger/levels"
	fileutil "github.com/projectdiscovery/utils/file"
	updateutils "github.com/projectdiscovery/utils/update"
)

var (
	// retrieve home directory or fail
	homeDir = func() string {
		home, err := os.UserHomeDir()
		if err != nil {
			gologger.Fatal().Msgf("Failed to get user home directory: %s", err)
		}
		return home
	}()

	defaultConfigLocation = filepath.Join(homeDir, ".config/pdtm/config.yaml")
	cacheFile             = filepath.Join(homeDir, ".config/pdtm/cache.json")
	defaultPath           = filepath.Join(homeDir, ".pdtm/go/bin")
)

var au *aurora.Aurora

// Options contains the configuration options for tuning the enumeration process.
// The yaml tags are the flag names: a config file is written with the names
// `pdtm -h` prints, and a field without a tag only answers to its Go name, so
// `binary-path:` in a config file did nothing while `-bp` worked.
type Options struct {
	ConfigFile string `yaml:"config"`
	Path       string `yaml:"binary-path"`
	NoColor    bool   `yaml:"no-color"`
	SetPath    bool   `yaml:"install-path"`
	SetGoPath  bool   `yaml:"install-go-path"`
	UnSetPath  bool   `yaml:"remove-path"`

	Install goflags.StringSlice `yaml:"install"`
	Update  goflags.StringSlice `yaml:"update"`
	Remove  goflags.StringSlice `yaml:"remove"`

	InstallAll bool `yaml:"install-all"`
	UpdateAll  bool `yaml:"update-all"`
	RemoveAll  bool `yaml:"remove-all"`

	Verbose            bool `yaml:"verbose"`
	Silent             bool `yaml:"silent"`
	Version            bool `yaml:"version"`
	ShowPath           bool `yaml:"show-path"`
	DisableUpdateCheck bool `yaml:"disable-update-check"`
	DisableChangeLog   bool `yaml:"disable-changelog"`
}

// ParseOptions parses the command line flags provided by a user
func ParseOptions() *Options {
	options := &Options{}
	flagSet := goflags.NewFlagSet()

	flagSet.SetDescription(`pdtm is a simple and easy-to-use golang based tool for managing open source projects from ProjectDiscovery`)

	flagSet.CreateGroup("config", "Config",
		flagSet.StringVar(&options.ConfigFile, "config", defaultConfigLocation, "cli flag configuration file"),
		flagSet.StringVarP(&options.Path, "binary-path", "bp", defaultPath, "custom location to download project binary"),
	)

	flagSet.CreateGroup("install", "Install",
		flagSet.StringSliceVarP(&options.Install, "install", "i", nil, "install single or multiple project by name (comma separated)", goflags.NormalizedStringSliceOptions),
		flagSet.BoolVarP(&options.InstallAll, "install-all", "ia", false, "install all the projects"),
		flagSet.BoolVarP(&options.SetPath, "install-path", "ip", false, "append path to PATH environment variables"),
		flagSet.BoolVarP(&options.SetGoPath, "install-go-path", "igp", false, "append GOBIN/GOPATH to PATH environment variables"),
	)

	flagSet.CreateGroup("update", "Update",
		flagSet.StringSliceVarP(&options.Update, "update", "u", nil, "update single or multiple project by name (comma separated)", goflags.NormalizedStringSliceOptions),
		flagSet.BoolVarP(&options.UpdateAll, "update-all", "ua", false, "update all the projects"),
		flagSet.CallbackVarP(GetUpdateCallback(), "self-update", "up", "update pdtm to latest version"),
		flagSet.BoolVarP(&options.DisableUpdateCheck, "disable-update-check", "duc", false, "disable automatic pdtm update check"),
	)

	flagSet.CreateGroup("remove", "Remove",
		flagSet.StringSliceVarP(&options.Remove, "remove", "r", nil, "remove single or multiple project by name (comma separated)", goflags.NormalizedStringSliceOptions),
		flagSet.BoolVarP(&options.RemoveAll, "remove-all", "ra", false, "remove all the projects"),
		flagSet.BoolVarP(&options.UnSetPath, "remove-path", "rp", false, "remove path from PATH environment variables"),
	)

	flagSet.CreateGroup("debug", "Debug",
		flagSet.BoolVarP(&options.ShowPath, "show-path", "sp", false, "show the current binary path then exit"),
		flagSet.BoolVar(&options.Version, "version", false, "show version of the project"),
		flagSet.BoolVarP(&options.Verbose, "verbose", "v", false, "show verbose output"),
		flagSet.BoolVar(&options.Silent, "silent", false, "silence output"),
		flagSet.BoolVarP(&options.NoColor, "no-color", "nc", false, "disable output content coloring (ANSI escape codes)"),
		flagSet.BoolVarP(&options.DisableChangeLog, "dc", "disable-changelog", false, "disable release changelog in output"),
	)

	if err := flagSet.Parse(); err != nil {
		gologger.Fatal().Msgf("%s\n", err)
	}

	// Before anything reads an option: the banner, -version, -show-path, the
	// update check and the logger level all consume options inside ParseOptions,
	// and a file loaded at the end of it never reached them.
	if err := options.applyConfigFile(); err != nil {
		gologger.Fatal().Msgf("%s\n", err)
	}

	// configure aurora for logging
	au = aurora.New(aurora.WithColors(true))

	options.configureOutput()

	if !options.Silent {
		showBanner()
	}

	if options.Version {
		gologger.Info().Msgf("Current Version: %s\n", version)
		os.Exit(0)
	}

	if options.ShowPath {
		// prints default path if not modified
		gologger.Silent().Msg(options.Path)
		os.Exit(0)
	}

	if !options.DisableUpdateCheck {
		latestVersion, err := updateutils.GetToolVersionCallback("pdtm", version)()
		if err != nil {
			if options.Verbose {
				gologger.Error().Msgf("pdtm version check failed: %v", err.Error())
			}
		} else {
			gologger.Info().Msgf("Current pdtm version %v %v", version, updateutils.GetVersionDescription(version, latestVersion))
		}
	}

	return options
}

// configureOutput configures the output on the screen
func (options *Options) configureOutput() {
	// If the user desires verbose output, show verbose output
	if options.Verbose {
		gologger.DefaultLogger.SetMaxLevel(levels.LevelVerbose)
	}
	if options.NoColor {
		gologger.DefaultLogger.SetFormatter(formatter.NewCLI(true))
		au = aurora.New(aurora.WithColors(false))
	}
	if options.Silent {
		gologger.DefaultLogger.SetMaxLevel(levels.LevelSilent)
	}
}

func (options *Options) loadConfigFrom(location string) error {
	content, err := os.ReadFile(location)
	if err != nil {
		return err
	}
	return fileutil.UnmarshalFromReader(fileutil.YAML, bytes.NewReader(content), options)
}

// applyConfigFile applies the configuration file, from -config or from the
// default location, and reports a file it cannot use instead of running on
// defaults as if the user had not asked for it.
func (options *Options) applyConfigFile() error {
	if options.ConfigFile == "" {
		return nil
	}
	err := options.loadConfigFrom(options.ConfigFile)
	// An empty file is a file with no settings, not a broken one: the test
	// setups and anything that touches the path create one before running.
	if err == nil || errors.Is(err, io.EOF) {
		return nil
	}
	// A config file at the default location is optional: pdtm works without one.
	if errors.Is(err, fs.ErrNotExist) && options.ConfigFile == defaultConfigLocation {
		return nil
	}
	return fmt.Errorf("could not read config file %s: %w", options.ConfigFile, err)
}
