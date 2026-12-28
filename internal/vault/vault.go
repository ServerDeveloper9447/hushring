package vault

import (
	"database/sql"
	"errors"
	"fmt"
	"hushring/v1/internal/config"
	"hushring/v1/internal/crypto"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	_ "modernc.org/sqlite"
)

type Vault struct {
	db   *sql.DB
	proj string
	path string
}

func Init(dir, project string, dailyKey, recoveryKey []byte) (*Vault, bool, error) {
	if len(dailyKey) == 0 {
		return nil, false, errors.New("empty daily key")
	}
	if len(recoveryKey) == 0 {
		return nil, false, errors.New("empty recovery key")
	}
	path, err := config.VaultPath(dir, project)
	if err != nil {
		return nil, false, err
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, false, err
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			v, err := Open(dir, project)
			return v, false, err
		}
		return nil, false, err
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		return nil, false, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		os.Remove(path)
		return nil, false, err
	}
	flag := true
	defer func() {
		if flag {
			db.Close()
			os.Remove(path)
		}
	}()
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		return nil, false, err
	}

	dek, err := crypto.GenerateDEK()
	if err != nil {
		return nil, false, err
	}
	defer crypto.Zero(dek)
	d, err := crypto.WrapDEK(dek, dailyKey, crypto.DefaultArgonParams)
	if err != nil {
		return nil, false, err
	}

	rec, err := crypto.WrapDEK(dek, recoveryKey, crypto.DefaultArgonParams)
	if err != nil {
		return nil, false, err
	}

	tx, err := db.Begin()
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(SchemaSQL); err != nil {
		return nil, false, err
	}

	if _, err := tx.Exec(
		`INSERT INTO meta (key, value) VALUES (?, ?)`,
		"format_version", FormatVersion,
	); err != nil {
		return nil, false, err
	}

	for name, slot := range map[crypto.SlotType]crypto.KeySlot{
		crypto.DailySlot:    d,
		crypto.RecoverySlot: rec,
	} {
		if _, err := tx.Exec(
			`INSERT INTO key_slots (name, salt, nonce, wrapped_dek, argon_time, argon_memory, argon_threads, argon_key_len) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			name,
			slot.Salt,
			slot.Nonce,
			slot.WrappedDEK,
			slot.Params.Time,
			slot.Params.Memory,
			slot.Params.Threads,
			slot.Params.KeyLen,
		); err != nil {
			return nil, false, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	flag = false
	return &Vault{
		db:   db,
		proj: strings.ToLower(project),
		path: path,
	}, true, nil
}

func Open(dir, project string) (*Vault, error) {
	path, err := config.VaultPath(dir, project)
	if err != nil {
		return nil, err
	}
	v, err := OpenPath(path)
	if err != nil {
		return nil, err
	}
	v.proj = strings.ToLower(project)
	return v, nil
}

func OpenPath(path string) (*Vault, error) {
	return openPath(path, false)
}

func openPath(path string, readOnly bool) (*Vault, error) {
	f, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if f.IsDir() {
		return nil, errors.New("path is a directory")
	}

	dsn := path
	if readOnly {
		absPath, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		slashPath := filepath.ToSlash(absPath)
		if !strings.HasPrefix(slashPath, "/") {
			slashPath = "/" + slashPath
		}
		dsn = (&url.URL{Scheme: "file", Path: slashPath, RawQuery: "mode=ro"}).String()
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}

	var version string
	if err := db.QueryRow(`SELECT value FROM meta WHERE key = ?`, "format_version").Scan(&version); err != nil {
		db.Close()
		return nil, err
	}
	if version != FormatVersion {
		db.Close()
		return nil, fmt.Errorf("unsupported vault format version: %s", version)
	}

	return &Vault{
		db:   db,
		proj: strings.ToLower(filepath.Base(path)),
		path: path,
	}, nil
}

func (v *Vault) Close() error {
	return v.db.Close()
}

func (v *Vault) GetSlot(name crypto.SlotType) (crypto.KeySlot, error) {
	var slot crypto.KeySlot
	slot.Name = name
	err := v.db.QueryRow(
		`SELECT salt, nonce, wrapped_dek, argon_time, argon_memory, argon_threads, argon_key_len
		FROM key_slots
		WHERE name = ?`,
		name,
	).Scan(
		&slot.Salt,
		&slot.Nonce,
		&slot.WrappedDEK,
		&slot.Params.Time,
		&slot.Params.Memory,
		&slot.Params.Threads,
		&slot.Params.KeyLen,
	)
	if err != nil {
		return crypto.KeySlot{}, err
	}
	return slot, nil
}

func (v *Vault) Backup(dest string) error {
	_, err := v.db.Exec("VACUUM INTO ?", dest)
	return err
}

func (v *Vault) DeleteEnv(env string) (int64, error) {
	res, err := v.db.Exec("DELETE FROM secrets WHERE env = ?", env)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func ListProjects(dir string) ([]string, error) {
	ets, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []string{}, nil
		}
		return []string{}, err
	}
	var projs []string
	for _, e := range ets {
		if !e.IsDir() {
			n, ok := strings.CutSuffix(e.Name(), ".db")
			if !ok || n == "" || n != strings.ToLower(n) {
				continue
			}
			if !slices.Contains(projs, n) {
				projs = append(projs, n)
			}
		}
	}
	slices.Sort(projs)
	return projs, nil
}
