package vault

import (
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/ServerDeveloper9447/hushring/internal/config"
	"github.com/ServerDeveloper9447/hushring/internal/crypto"
	"github.com/ServerDeveloper9447/hushring/internal/unlock"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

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
			_ = os.Chmod(savedKeyfile, 0o600)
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
				_ = os.Chmod(kf, 0o600)
				os.Remove(kf)
				return nil, err
			}
			if err := f.Close(); err != nil {
				_ = os.Chmod(kf, 0o600)
				os.Remove(kf)
				return nil, err
			}
			savedKeyfile = kf
			cfg.KeyfilePath = kf
		}
	}

	var dek []byte
	var recKey string
	v, dek, recKey, created, err = initVault(cfg.VaultDir, proj, daily, wantDEK)
	if err != nil {
		return nil, err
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

func initVault(vaultDir, proj string, daily []byte, wantDEK bool) (*Vault, []byte, string, bool, error) {
	recKey, err := crypto.GenerateRecoveryKey()
	if err != nil {
		return nil, nil, "", false, err
	}
	recb := []byte(recKey)
	defer crypto.Zero(recb)

	v, dek, created, err := initVaultDb(vaultDir, proj, daily, recb, wantDEK)
	if err != nil {
		return nil, nil, "", false, err
	}
	if !created {
		v.Close()
		vaultPath, _ := config.VaultPath(vaultDir, proj)
		return nil, nil, "", false, fmt.Errorf("project %q already exists at %s", proj, vaultPath)
	}
	return v, dek, recKey, true, nil
}

func InitWithPassphrase(vaultDir, proj string, pass []byte) (*Vault, []byte, string, error) {
	if len(pass) == 0 {
		return nil, nil, "", errors.New("passphrase cannot be empty")
	}
	v, dek, recKey, created, err := initVault(vaultDir, proj, pass, true)
	if err != nil {
		if created {
			if p, perr := config.VaultPath(vaultDir, proj); perr == nil {
				_ = os.Remove(p)
			}
		}
		return nil, nil, "", err
	}
	return v, dek, recKey, nil
}

type StagedBackup struct {
	Dest     string
	TempDir  string
	tempPath string
	Exists   bool
	UpToDate bool
}

func (s *StagedBackup) Commit() error {
	return os.Rename(s.tempPath, s.Dest)
}

func (s *StagedBackup) Cleanup() {
	if s.TempDir != "" {
		_ = os.RemoveAll(s.TempDir)
		s.TempDir = ""
	}
}

func fileSHA256(path string) ([sha256.Size]byte, error) {
	var sum [sha256.Size]byte
	f, err := os.Open(path)
	if err != nil {
		return sum, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return sum, err
	}
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

// StageBackup snapshots v via VACUUM INTO a temp file beside the destination.
// Callers must call Cleanup when done (and Commit to move it into place).
func StageBackup(v *Vault, proj, expDir string) (*StagedBackup, error) {
	dir, err := os.Stat(expDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("cannot find export directory %s", expDir)
		}
		return nil, err
	}
	if !dir.IsDir() {
		return nil, errors.New("export path is not a directory")
	}
	dp := filepath.Join(expDir, proj+".bak")
	dst, err := os.Stat(dp)
	dstExists := err == nil
	if dstExists && !dst.Mode().IsRegular() {
		return nil, fmt.Errorf("backup path %s is not a regular file", dp)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	tmpDir, err := os.MkdirTemp(expDir, proj+".bak.*.tmp")
	if err != nil {
		return nil, fmt.Errorf("could not create temp file: %w", err)
	}
	s := &StagedBackup{
		Dest:     dp,
		TempDir:  tmpDir,
		tempPath: filepath.Join(tmpDir, proj+".bak"),
		Exists:   dstExists,
	}
	ok := false
	defer func() {
		if !ok {
			s.Cleanup()
		}
	}()

	if err := v.Backup(s.tempPath); err != nil {
		return nil, fmt.Errorf("cannot create backup: %w", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(s.tempPath, 0o600); err != nil {
			return nil, fmt.Errorf("could not set backup permissions: %w", err)
		}
	}
	if dstExists {
		srcf, err := os.Stat(s.tempPath)
		if err != nil {
			return nil, err
		}
		if srcf.Size() == dst.Size() {
			sHash, err := fileSHA256(s.tempPath)
			if err != nil {
				return nil, err
			}
			dHash, err := fileSHA256(dp)
			if err != nil {
				return nil, err
			}
			s.UpToDate = sHash == dHash
		}
	}
	ok = true
	return s, nil
}

func InspectBackup(bakPath string) (string, *Vault, []string, map[string][]SecretEntry, error) {
	info, err := os.Stat(bakPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil, nil, nil, fmt.Errorf("cannot find %s", bakPath)
		}
		return "", nil, nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return "", nil, nil, nil, errors.New("backup path is not a regular file")
	}
	proj, ok := strings.CutSuffix(strings.ToLower(filepath.Base(bakPath)), ".bak")
	if !ok {
		return "", nil, nil, nil, errors.New("backup file must end in .bak")
	}
	if err := config.ValidateName(proj); err != nil {
		return "", nil, nil, nil, fmt.Errorf("invalid project name %q: %w", proj, err)
	}
	bv, err := openPath(bakPath, true)
	if err != nil {
		return "", nil, nil, nil, err
	}
	envs, err := bv.ListEnvs()
	if err != nil {
		bv.Close()
		return "", nil, nil, nil, err
	}
	keysByEnv := make(map[string][]SecretEntry, len(envs))
	for _, e := range envs {
		keys, err := bv.ListKeys(e)
		if err != nil {
			bv.Close()
			return "", nil, nil, nil, err
		}
		if len(keys) > 0 {
			keysByEnv[e] = keys
		}
	}
	return proj, bv, envs, keysByEnv, nil
}

var ErrInvalidRecoveryKey = errors.New("invalid recovery key for backup")

func ImportBackup(cfg config.Config, src *Vault, proj string, exists bool, envs []string, recoveryKey []byte) (*ImportResult, error) {
	return importBackup(cfg, src, proj, exists, envs, recoveryKey, nil)
}

func ImportBackupWithPassphrase(cfg config.Config, src *Vault, proj string, exists bool, envs []string, recoveryKey, pass []byte) (*ImportResult, error) {
	if len(pass) == 0 {
		return nil, errors.New("passphrase cannot be empty")
	}
	return importBackup(cfg, src, proj, exists, envs, recoveryKey, pass)
}

func importBackup(cfg config.Config, src *Vault, proj string, exists bool, envs []string, recoveryKey, pass []byte) (*ImportResult, error) {
	recslot, err := src.GetSlot(crypto.RecoverySlot)
	if err != nil {
		return nil, err
	}
	srcdek, err := crypto.UnwrapDEK(recslot, recoveryKey)
	if err != nil {
		return nil, ErrInvalidRecoveryKey
	}
	defer crypto.Zero(srcdek)

	var (
		dv      *Vault
		dstdek  []byte
		created *CreateResult
		recKey  string
		rmPath  string
		done    bool
	)
	if exists {
		if len(pass) > 0 {
			dv, err = Open(cfg.VaultDir, proj)
			if err != nil {
				return nil, err
			}
			slot, err := dv.GetSlot(crypto.DailySlot)
			if err != nil {
				dv.Close()
				return nil, err
			}
			dstdek, err = crypto.UnwrapDEK(slot, pass)
			if err != nil {
				dv.Close()
				return nil, errors.New("invalid passphrase for existing project")
			}
		} else {
			dv, dstdek, err = Unlock(cfg, proj)
			if err != nil {
				return nil, err
			}
		}
	} else {
		if len(pass) > 0 {
			dv, dstdek, recKey, err = InitWithPassphrase(cfg.VaultDir, proj, pass)
			if err != nil {
				return nil, err
			}
			rmPath = dv.path
		} else {
			created, err = Create(cfg, proj, true)
			if err != nil {
				return nil, err
			}
			dv = created.Vault
			dstdek = created.DEK
		}
	}
	defer func() {
		crypto.Zero(dstdek)
		dv.Close()
		if !done {
			if created != nil && created.Rollback != nil {
				created.Rollback()
			}
			if rmPath != "" {
				_ = os.Remove(rmPath)
			}
		}
	}()

	count := 0
	err = dv.WithTx(func(tx *sql.Tx) error {
		for _, e := range envs {
			sec, err := src.GetEnv(srcdek, e)
			if err != nil {
				return err
			}
			for key, p := range sec {
				err := SetTx(tx, dstdek, e, key, p)
				crypto.Zero(p)
				if err != nil {
					for _, rem := range sec {
						crypto.Zero(rem)
					}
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
	} else if recKey != "" {
		res.Recovery = recKey
	}
	return res, nil
}
