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
}

func Default() Config {
	return Config{
		UnlockMode:        UnlockModeAuto,
		DefaultEnv:        "dev",
		MasterKeyEnv:      "HUSHRING_MASTER_KEY",
		FailClosed:        true,
		RequirePassphrase: false,
	}
}

func Load() (Config, error) {
	path, err := ConfigPath()
	if err != nil {
		return Default(), err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Default(), nil
		}
		return Default(), err
	}

	cfg := Default()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Default(), err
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

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
