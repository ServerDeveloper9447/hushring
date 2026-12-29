package config

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
)

type UnlockModeFlag string

const (
	UnlockModeAuto    UnlockModeFlag = "auto"
	UnlockModeKeyring UnlockModeFlag = "keyring"
	UnlockModeKeyfile UnlockModeFlag = "keyfile"
	UnlockModeEnv     UnlockModeFlag = "env"
	UnlockModePrompt  UnlockModeFlag = "prompt"
)

type Config struct {
	UnlockMode        UnlockModeFlag `json:"unlock_mode"`
	KeyfilePath       string         `json:"keyfile_path"`
	MasterKeyEnv      string         `json:"master_key_env"`
	RequirePassphrase bool           `json:"require_passphrase"`
	DefaultEnv        string         `json:"default_env"`
	FailClosed        bool           `json:"fail_closed"`
	VaultDir          string         `json:"vault_dir"`
	LastProject       string         `json:"last_project,omitempty"`
	LastEnv           string         `json:"last_env,omitempty"`
}

func Default() (Config, error) {
	dir, err := VaultDir()
	if err != nil {
		return Config{}, err
	}
	return Config{
		UnlockMode:        UnlockModeAuto,
		DefaultEnv:        "dev",
		MasterKeyEnv:      "HUSHRING_MASTER_KEY",
		FailClosed:        true,
		RequirePassphrase: false,
		VaultDir:          dir,
	}, nil
}

func Load() (Config, error) {
	cfg, err := Default()
	if err != nil {
		return Config{}, err
	}

	path, err := ConfigPath()
	if err != nil {
		return Config{}, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return Config{}, err
	}
	defDir := cfg.VaultDir

	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, err
	}
	if cfg.VaultDir == "" {
		cfg.VaultDir = defDir
	}
	if cfg.UnlockMode == "" {
		cfg.UnlockMode = UnlockModeAuto
	}
	if cfg.DefaultEnv == "" {
		cfg.DefaultEnv = "dev"
	}
	if cfg.MasterKeyEnv == "" {
		cfg.MasterKeyEnv = "HUSHRING_MASTER_KEY"
	}

	return cfg, nil
}

func Save(cfg Config) error {
	path, err := ConfigPath()
	if err != nil {
		return err
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	data, err := json.Marshal(cfg, jsontext.WithIndent(" "))
	if err != nil {
		return err
	}

	f, err := os.CreateTemp(dir, "config.json.*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
