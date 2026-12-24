package config

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
)

var (
	AppName        = "hushring"
	ValidNameRegex = regexp.MustCompile("^[a-zA-Z0-9._-]+$")
)

func ConfigDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, AppName), nil
}

func ConfigPath() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

func DataHome() (string, error) {
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return d, nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share"), nil
}

func DataDir() (string, error) {
	if runtime.GOOS == "windows" {
		return ConfigDir()
	}

	base, err := DataHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, AppName), nil
}

func VaultDir() (string, error) {
	base, err := DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "vaults"), nil
}

func VaultPath(proj string) (string, error) {
	if err := ValidateName(proj); err != nil {
		return "", err
	}
	base, err := VaultDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, proj+".db"), nil
}

func DefaultKeyfilePath() (string, error) {
	base, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "master.key"), nil
}

func ValidateName(name string) error {
	if name == "" {
		return errors.New("name cannot be empty")
	}
	if name == "." || name == ".." {
		return errors.New("invalid name: '.' and '..' are not allowed")
	}
	if !ValidNameRegex.MatchString(name) {
		return errors.New("invalid name: name must only contain letters, numbers, '.', '-' and '_'")
	}
	return nil
}
