package unlock

import (
	"bytes"
	"errors"
	"fmt"
	"hushring/v1/internal/config"
	"io"
	"os"
	"runtime"

	"github.com/zalando/go-keyring"
	"golang.org/x/term"
)

const DefKeyring = "default"

var ErrNoKeySource = errors.New("no unlock key source available")

func PromptPass(prompt string) (b []byte, err error) {
	fmt.Fprint(os.Stderr, prompt)
	b, err = term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	return
}

func ReadKeyfile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	finfo, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if finfo.IsDir() {
		return nil, errors.New("keyfile path cannot be a directory")
	}
	if runtime.GOOS != "windows" {
		if finfo.Mode().Perm() != 0o400 {
			return nil, fmt.Errorf("keyfile %q has mode %04o; expected 0400", path, finfo.Mode().Perm())
		}
	}
	ib, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	key := bytes.TrimRight(ib, "\r\n")
	if len(key) == 0 {
		return nil, errors.New("keyfile is empty")
	}
	return key, nil
}

func passPrompt(proj string) ([]byte, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return nil, ErrNoKeySource
	}
	key, err := PromptPass("Passphrase for " + proj + ": ")
	if err != nil {
		return nil, err
	}
	if len(key) == 0 {
		return nil, errors.New("passphrase cannot be empty")
	}
	return key, nil
}

func ResolveAutoKey(cfg config.Config) ([]byte, error) {
	if Available() {
		k, err := Get(DefKeyring)
		if err == nil && len(k) > 0 {
			return k, nil
		}
		if err != nil && !errors.Is(err, keyring.ErrNotFound) {
			return nil, err
		}
	}
	keyfile := cfg.KeyfilePath
	if keyfile == "" {
		keyfile, _ = config.DefaultKeyfilePath()
	}
	if keyfile != "" {
		k, err := ReadKeyfile(keyfile)
		if err == nil {
			return k, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	envName := cfg.MasterKeyEnv
	if envName == "" {
		envName = "HUSHRING_MASTER_KEY"
	}
	if v := os.Getenv(envName); v != "" {
		return []byte(v), nil
	}
	return nil, ErrNoKeySource
}

// ResolveNonInteractiveKey resolves the daily key without prompting on stdin.
// Returns ErrNoKeySource when only an interactive passphrase could satisfy cfg.
func ResolveNonInteractiveKey(cfg config.Config) ([]byte, error) {
	if cfg.RequirePassphrase {
		return nil, ErrNoKeySource
	}

	keyfile := cfg.KeyfilePath
	if keyfile == "" {
		keyfile, _ = config.DefaultKeyfilePath()
	}
	envName := cfg.MasterKeyEnv
	if envName == "" {
		envName = "HUSHRING_MASTER_KEY"
	}

	switch cfg.UnlockMode {
	case config.UnlockModeAuto:
		return ResolveAutoKey(cfg)
	case config.UnlockModeKeyring:
		k, err := Get(DefKeyring)
		if err != nil {
			return nil, err
		}
		if len(k) == 0 {
			return nil, ErrNoKeySource
		}
		return k, nil
	case config.UnlockModeKeyfile:
		if keyfile == "" {
			return nil, ErrNoKeySource
		}
		return ReadKeyfile(keyfile)
	case config.UnlockModeEnv:
		v := os.Getenv(envName)
		if v == "" {
			return nil, fmt.Errorf("%s not set: %w", envName, ErrNoKeySource)
		}
		return []byte(v), nil
	case config.UnlockModePrompt:
		return nil, ErrNoKeySource
	default:
		return nil, fmt.Errorf("unknown unlock mode %q", cfg.UnlockMode)
	}
}

func ResolveKey(cfg config.Config, project string) ([]byte, error) {
	if err := config.ValidateName(project); err != nil {
		return nil, err
	}
	k, err := ResolveNonInteractiveKey(cfg)
	if errors.Is(err, ErrNoKeySource) &&
		(cfg.RequirePassphrase || cfg.UnlockMode == config.UnlockModeAuto || cfg.UnlockMode == config.UnlockModePrompt) {
		return passPrompt(project)
	}
	return k, err
}
