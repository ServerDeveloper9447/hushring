package vault

import (
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"hushring/v1/internal/config"
	"hushring/v1/internal/crypto"
	"hushring/v1/internal/unlock"
	"os"
	"path/filepath"

	"github.com/zalando/go-keyring"
)

type CreateResult struct {
	Vault        *Vault
	DEK          []byte
	Recovery     string
	SavedKeyring bool
	SavedKeyfile string
	Commit       func() error
	Rollback     func()
}

type ImportResult struct {
	Count        int
	Recovery     string
	SavedKeyring bool
	SavedKeyfile string
	ConfigErr    error
}

func Unlock(cfg config.Config, proj string) (*Vault, []byte, error) {
	ok := false
	v, err := Open(cfg.VaultDir, proj)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		if !ok {
			v.Close()
		}
	}()
	daily, err := unlock.ResolveKey(cfg, proj)
	if err != nil {
		return nil, nil, err
	}
	defer crypto.Zero(daily)
	slot, err := v.GetSlot(crypto.DailySlot)
	if err != nil {
		return nil, nil, err
	}
	dek, err := crypto.UnwrapDEK(slot, daily)
	if err != nil {
		return nil, nil, err
	}
	ok = true
	return v, dek, nil
}

func Create(cfg config.Config, proj string, wantDEK bool) (*CreateResult, error) {
	vaultPath, err := config.VaultPath(cfg.VaultDir, proj)
	if err != nil {
		return nil, err
	}

	genDaily := false
	var (
		daily []byte
		xerr  error
	)
	if cfg.UnlockMode == config.UnlockModeAuto && !cfg.RequirePassphrase {
		daily, xerr = unlock.ResolveAutoKey(cfg)
	} else {
		daily, xerr = unlock.ResolveKey(cfg, proj)
	}
	if errors.Is(xerr, unlock.ErrNoKeySource) ||
		(cfg.UnlockMode == config.UnlockModeKeyring && errors.Is(xerr, keyring.ErrNotFound)) ||
		(cfg.UnlockMode == config.UnlockModeKeyfile && errors.Is(xerr, os.ErrNotExist)) {
		if cfg.RequirePassphrase || cfg.UnlockMode == config.UnlockModePrompt {
			return nil, xerr
		}
		if cfg.UnlockMode == config.UnlockModeEnv {
			envName := cfg.MasterKeyEnv
			if envName == "" {
				envName = "HUSHRING_MASTER_KEY"
			}
			return nil, fmt.Errorf("unlock_mode is %q but %s is not set; set it before running init", cfg.UnlockMode, envName)
		}
		raw, err := crypto.GenerateDEK()
		if err != nil {
			return nil, err
		}
		defer crypto.Zero(raw)
		daily = []byte(base64.StdEncoding.EncodeToString(raw))
		genDaily = true
	} else if xerr != nil {
		return nil, xerr
	}
	defer crypto.Zero(daily)

	var (
		savedKeyring bool
		savedKeyfile string
		created      bool
		v            *Vault
		ok           bool
	)
	rollback := func() {
		if created {
			_ = os.Remove(vaultPath)
		}
		if savedKeyring {
			_ = unlock.Delete(unlock.DefKeyring)
		}
		if savedKeyfile != "" {
			_ = os.Remove(savedKeyfile)
		}
	}
	defer func() {
		if ok {
			return
		}
		if v != nil {
			v.Close()
		}
		rollback()
	}()

	if genDaily {
		useKeyfile := cfg.UnlockMode == config.UnlockModeKeyfile
		if cfg.UnlockMode == config.UnlockModeKeyring || cfg.UnlockMode == config.UnlockModeAuto {
			if unlock.Available() {
				if err := unlock.Set(unlock.DefKeyring, daily); err == nil {
					savedKeyring = true
				} else if cfg.UnlockMode == config.UnlockModeKeyring {
					return nil, fmt.Errorf("save daily key to OS keyring: %w", err)
				}
			} else if cfg.UnlockMode == config.UnlockModeKeyring {
				return nil, errors.New("unlock_mode is keyring, but OS keyring is unavailable")
			}
			if !savedKeyring {
				useKeyfile = true
			}
		}
		if useKeyfile {
			kf := cfg.KeyfilePath
			if kf == "" {
				var err error
				kf, err = config.DefaultKeyfilePath()
				if err != nil {
					return nil, err
				}
			}
			if err := os.MkdirAll(filepath.Dir(kf), 0o700); err != nil {
				return nil, err
			}
			f, err := os.OpenFile(kf, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o400)
			if err != nil {
				return nil, fmt.Errorf("create keyfile %s: %w", kf, err)
			}
			if _, err := f.Write(daily); err != nil {
				f.Close()
				os.Remove(kf)
				return nil, err
			}
			if err := f.Close(); err != nil {
				os.Remove(kf)
				return nil, err
			}
			savedKeyfile = kf
			cfg.KeyfilePath = kf
		}
	}

	recKey, err := crypto.GenerateRecoveryKey()
	if err != nil {
		return nil, err
	}
	recb := []byte(recKey)
	defer crypto.Zero(recb)

	v, created, err = Init(cfg.VaultDir, proj, daily, recb)
	if err != nil {
		return nil, err
	}
	if !created {
		return nil, fmt.Errorf("project %q already exists at %s", proj, vaultPath)
	}
	var dek []byte
	if wantDEK {
		slot, err := v.GetSlot(crypto.DailySlot)
		if err != nil {
			return nil, err
		}
		dek, err = crypto.UnwrapDEK(slot, daily)
		if err != nil {
			return nil, err
		}
	}

	commit := func() error {
		if savedKeyfile != "" {
			return config.Save(cfg)
		}
		if cfgPath, err := config.ConfigPath(); err == nil {
			if _, err := os.Stat(cfgPath); errors.Is(err, os.ErrNotExist) {
				return config.Save(cfg)
			}
		}
		return nil
	}

	ok = true
	return &CreateResult{
		Vault:        v,
		DEK:          dek,
		Recovery:     recKey,
		SavedKeyring: savedKeyring,
		SavedKeyfile: savedKeyfile,
		Commit:       commit,
		Rollback:     rollback,
	}, nil
}

func ImportBackup(cfg config.Config, src *Vault, proj string, exists bool, envs []string, keysByEnv map[string][]SecretEntry, recoveryKey []byte) (*ImportResult, error) {
	recslot, err := src.GetSlot(crypto.RecoverySlot)
	if err != nil {
		return nil, err
	}
	srcdek, err := crypto.UnwrapDEK(recslot, recoveryKey)
	if err != nil {
		return nil, errors.New("invalid recovery key for backup")
	}
	defer crypto.Zero(srcdek)

	var (
		dv       *Vault
		dstdek   []byte
		created  *CreateResult
		done     bool
	)
	if exists {
		dv, dstdek, err = Unlock(cfg, proj)
		if err != nil {
			return nil, err
		}
	} else {
		created, err = Create(cfg, proj, true)
		if err != nil {
			return nil, err
		}
		dv = created.Vault
		dstdek = created.DEK
	}
	defer func() {
		crypto.Zero(dstdek)
		dv.Close()
		if !done && created != nil && created.Rollback != nil {
			created.Rollback()
		}
	}()

	count := 0
	err = dv.WithTx(func(tx *sql.Tx) error {
		for _, e := range envs {
			for _, k := range keysByEnv[e] {
				plain, err := src.Get(srcdek, e, k.Key)
				if err != nil {
					return err
				}
				err = SetTx(tx, dstdek, e, k.Key, plain)
				crypto.Zero(plain)
				if err != nil {
					return err
				}
				count++
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	done = true
	res := &ImportResult{Count: count}
	if created != nil {
		res.Recovery = created.Recovery
		res.SavedKeyring = created.SavedKeyring
		res.SavedKeyfile = created.SavedKeyfile
		res.ConfigErr = created.Commit()
	}
	return res, nil
}
