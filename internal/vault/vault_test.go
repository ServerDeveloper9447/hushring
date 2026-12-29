package vault

import (
	"bytes"
	"database/sql"
	"errors"
	"github.com/ServerDeveloper9447/hushring/internal/crypto"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func newTestVault(t *testing.T, dir, project string) (*Vault, []byte) {
	t.Helper()
	daily := []byte("daily-test-key")
	recovery := []byte("recovery-test-key")
	v, _, err := Init(dir, project, daily, recovery)
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	t.Cleanup(func() { v.Close() })

	slot, err := v.GetSlot(crypto.DailySlot)
	if err != nil {
		t.Fatalf("GetSlot(daily): %v", err)
	}
	dek, err := crypto.UnwrapDEK(slot, daily)
	if err != nil {
		t.Fatalf("UnwrapDEK(daily): %v", err)
	}
	t.Cleanup(func() { crypto.Zero(dek) })
	return v, dek
}

func TestInitOpenGetSlot(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "custom", "vaults")
	daily := []byte("daily-key")
	recovery := []byte("recovery-key")

	if _, _, err := Init(dir, "bad", nil, recovery); err == nil {
		t.Fatal("Init empty dailyKey: expected error, got nil")
	}
	if _, _, err := Init(dir, "bad", daily, nil); err == nil {
		t.Fatal("Init empty recoveryKey: expected error, got nil")
	}
	if _, _, err := Init(dir, "..", daily, recovery); err == nil {
		t.Fatal("Init invalid project: expected error, got nil")
	}

	v, _, err := Init(dir, "demo", daily, recovery)
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer v.Close()

	dbPath := filepath.Join(dir, "demo.db")
	info, err := os.Stat(dbPath)
	if err != nil {
		t.Fatalf("Stat vault db: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("vault mode = %04o, want 0600", info.Mode().Perm())
	}

	dSlot, err := v.GetSlot(crypto.DailySlot)
	if err != nil {
		t.Fatalf("GetSlot(daily): %v", err)
	}
	rSlot, err := v.GetSlot(crypto.RecoverySlot)
	if err != nil {
		t.Fatalf("GetSlot(recovery): %v", err)
	}
	if dSlot.Name != crypto.DailySlot || rSlot.Name != crypto.RecoverySlot {
		t.Fatalf("slot names = (%q, %q), want (%q, %q)", dSlot.Name, rSlot.Name, crypto.DailySlot, crypto.RecoverySlot)
	}

	dek1, err := crypto.UnwrapDEK(dSlot, daily)
	if err != nil {
		t.Fatalf("UnwrapDEK(daily): %v", err)
	}
	dek2, err := crypto.UnwrapDEK(rSlot, recovery)
	if err != nil {
		t.Fatalf("UnwrapDEK(recovery): %v", err)
	}
	if !bytes.Equal(dek1, dek2) {
		t.Fatal("daily and recovery slots unwrapped different DEKs")
	}
	if _, err := crypto.UnwrapDEK(dSlot, recovery); err == nil {
		t.Fatal("recovery key should not unwrap daily slot")
	}

	// Re-calling Init opens the existing vault without replacing slots.
	v2, _, err := Init(dir, "demo", []byte("other-daily"), []byte("other-recovery"))
	if err != nil {
		t.Fatalf("Init existing: %v", err)
	}
	v2.Close()

	v3, err := Open(dir, "demo")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	dSlotAfter, err := v3.GetSlot(crypto.DailySlot)
	if err != nil {
		t.Fatalf("GetSlot after re-Init: %v", err)
	}
	if _, err := crypto.UnwrapDEK(dSlotAfter, daily); err != nil {
		t.Fatalf("original daily key should still open vault after re-Init: %v", err)
	}
	if _, err := v3.db.Exec(`UPDATE meta SET value = '999' WHERE key = 'format_version'`); err != nil {
		t.Fatalf("tamper format_version: %v", err)
	}
	v3.Close()

	if _, err := Open(dir, "demo"); err == nil {
		t.Fatal("Open unsupported format_version: expected error, got nil")
	}
	if _, err := Open(dir, "missing"); err == nil {
		t.Fatal("Open missing: expected error, got nil")
	}
}

func TestOpenPath(t *testing.T) {
	dir := t.TempDir()
	v, dek := newTestVault(t, dir, "src")
	v.Close()

	bakPath := filepath.Join(t.TempDir(), "src.bak")
	data, err := os.ReadFile(filepath.Join(dir, "src.db"))
	if err != nil {
		t.Fatalf("read src.db: %v", err)
	}
	if err := os.WriteFile(bakPath, data, 0o600); err != nil {
		t.Fatalf("write src.bak: %v", err)
	}

	bv, err := OpenPath(bakPath)
	if err != nil {
		t.Fatalf("OpenPath valid backup: %v", err)
	}
	bv.Close()

	_, rbv, _, _, err := InspectBackup(bakPath)
	if err != nil {
		t.Fatalf("InspectBackup valid backup: %v", err)
	}
	if err := rbv.Set(dek, "prod", "RO_CHECK", []byte("x")); err == nil {
		rbv.Close()
		t.Fatal("InspectBackup opened backup read-write; expected write error")
	}
	rbv.Close()

	if _, err := OpenPath(filepath.Join(dir, "nope.bak")); err == nil {
		t.Fatal("OpenPath missing: expected error, got nil")
	}
	if _, err := OpenPath(dir); err == nil {
		t.Fatal("OpenPath directory: expected error, got nil")
	}
	notDB := filepath.Join(t.TempDir(), "bad.bak")
	if err := os.WriteFile(notDB, []byte("not a sqlite database"), 0o600); err != nil {
		t.Fatalf("write bad.bak: %v", err)
	}
	if _, err := OpenPath(notDB); err == nil {
		t.Fatal("OpenPath non-sqlite: expected error, got nil")
	}
}

func TestListProjects(t *testing.T) {
	missingDir := filepath.Join(t.TempDir(), "does-not-exist")
	got, err := ListProjects(missingDir)
	if err != nil {
		t.Fatalf("ListProjects missing dir: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected empty slice, got %v", got)
	}

	dir := t.TempDir()
	files := []string{"a.db", "a.1.db", "Cap.db", "Mixed.DB", "zeta.db", ".db", "notes.txt", "a.db-journal"}
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "folder.db"), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	got, err = ListProjects(dir)
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	want := []string{"a", "a.1", "zeta"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestCRUD(t *testing.T) {
	v, dek := newTestVault(t, t.TempDir(), "app")

	raw := []byte{0x00, 'h', 'i', 0xff}
	if err := v.Add(dek, "prod", "DB_URL", raw); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if err := v.Add(dek, "prod", "DB_URL", []byte("dup")); !errors.Is(err, ErrKeyExists) {
		t.Fatalf("duplicate Add: got %v, want ErrKeyExists", err)
	}

	got, err := v.Get(dek, "prod", "DB_URL")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !bytes.Equal(got, raw) {
		t.Fatalf("Get: got %x, want %x", got, raw)
	}
	if _, err := v.Get(make([]byte, 32), "prod", "DB_URL"); err == nil {
		t.Fatal("Get with wrong DEK: expected error, got nil")
	}
	if _, err := v.Get(dek, "prod", "NOPE"); !errors.Is(err, ErrKeyNotFound) {
		t.Fatalf("Get missing: got %v, want ErrKeyNotFound", err)
	}

	if err := v.Update(dek, "prod", "NOPE", []byte("x")); !errors.Is(err, ErrKeyNotFound) {
		t.Fatalf("Update missing: got %v, want ErrKeyNotFound", err)
	}
	if err := v.Update(dek, "prod", "DB_URL", []byte("v2")); err != nil {
		t.Fatalf("Update: %v", err)
	}
	got, err = v.Get(dek, "prod", "DB_URL")
	if err != nil || string(got) != "v2" {
		t.Fatalf("Get after Update: got %q (%v), want %q", got, err, "v2")
	}

	entriesBefore, err := v.ListKeys("prod")
	if err != nil || len(entriesBefore) != 1 {
		t.Fatalf("ListKeys before Set: got %+v (%v)", entriesBefore, err)
	}
	if err := v.Set(dek, "prod", "DB_URL", []byte("v3")); err != nil {
		t.Fatalf("Set existing: %v", err)
	}
	if err := v.Set(dek, "prod", "API_KEY", []byte("k1")); err != nil {
		t.Fatalf("Set new: %v", err)
	}
	if err := v.Set(dek, "dev", "DEBUG", []byte("1")); err != nil {
		t.Fatalf("Set dev: %v", err)
	}

	envs, err := v.ListEnvs()
	if err != nil {
		t.Fatalf("ListEnvs: %v", err)
	}
	if !slices.Equal(envs, []string{"dev", "prod"}) {
		t.Fatalf("ListEnvs: got %v, want [dev prod]", envs)
	}

	prodKeys, err := v.ListKeys("prod")
	if err != nil {
		t.Fatalf("ListKeys(prod): %v", err)
	}
	if len(prodKeys) != 2 || prodKeys[0].Key != "API_KEY" || prodKeys[1].Key != "DB_URL" {
		t.Fatalf("ListKeys(prod): got %+v", prodKeys)
	}
	if prodKeys[1].CreatedAt != entriesBefore[0].CreatedAt {
		t.Fatalf("Set overwrote created_at: got %d, want %d", prodKeys[1].CreatedAt, entriesBefore[0].CreatedAt)
	}

	if err := v.Add(dek, "prod", "EMPTY", nil); !errors.Is(err, ErrEmptySecret) {
		t.Fatalf("Add empty: got %v, want ErrEmptySecret", err)
	}
	if err := v.Update(dek, "prod", "DB_URL", nil); !errors.Is(err, ErrEmptySecret) {
		t.Fatalf("Update empty: got %v, want ErrEmptySecret", err)
	}
	if err := v.Set(dek, "prod", "DB_URL", nil); !errors.Is(err, ErrEmptySecret) {
		t.Fatalf("Set empty: got %v, want ErrEmptySecret", err)
	}

	envSecrets, err := v.GetEnv(dek, "prod")
	if err != nil {
		t.Fatalf("GetEnv(prod): %v", err)
	}
	if string(envSecrets["DB_URL"]) != "v3" || string(envSecrets["API_KEY"]) != "k1" || len(envSecrets) != 2 {
		t.Fatalf("GetEnv(prod) = %q, want DB_URL=v3 API_KEY=k1", envSecrets)
	}
	for _, val := range envSecrets {
		crypto.Zero(val)
	}

	if err := v.Delete("prod", "API_KEY"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := v.Delete("prod", "API_KEY"); !errors.Is(err, ErrKeyNotFound) {
		t.Fatalf("second Delete: got %v, want ErrKeyNotFound", err)
	}
}

func TestWithTxRollbackAndCommit(t *testing.T) {
	v, dek := newTestVault(t, t.TempDir(), "txapp")

	if err := v.Add(dek, "prod", "KEEP", []byte("old")); err != nil {
		t.Fatalf("seed Add: %v", err)
	}

	sentinel := errors.New("boom")
	err := v.WithTx(func(tx *sql.Tx) error {
		if err := AddTx(tx, dek, "prod", "TEMP", []byte("1")); err != nil {
			return err
		}
		if err := UpdateTx(tx, dek, "prod", "KEEP", []byte("new")); err != nil {
			return err
		}
		if err := SetTx(tx, dek, "prod", "UPSERT", []byte("2")); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("WithTx error: got %v, want %v", err, sentinel)
	}

	if _, err := v.Get(dek, "prod", "TEMP"); !errors.Is(err, ErrKeyNotFound) {
		t.Fatalf("TEMP should be rolled back, got err=%v", err)
	}
	if _, err := v.Get(dek, "prod", "UPSERT"); !errors.Is(err, ErrKeyNotFound) {
		t.Fatalf("UPSERT should be rolled back, got err=%v", err)
	}
	got, err := v.Get(dek, "prod", "KEEP")
	if err != nil || string(got) != "old" {
		t.Fatalf("KEEP should remain %q after rollback, got %q (%v)", "old", got, err)
	}

	func() {
		defer func() { _ = recover() }()
		_ = v.WithTx(func(tx *sql.Tx) error {
			if err := DeleteTx(tx, "prod", "KEEP"); err != nil {
				t.Fatalf("DeleteTx in panic test: %v", err)
			}
			panic("kaboom")
		})
	}()
	if got, err := v.Get(dek, "prod", "KEEP"); err != nil || string(got) != "old" {
		t.Fatalf("KEEP should survive panic rollback, got %q (%v)", got, err)
	}

	if err := v.WithTx(func(tx *sql.Tx) error {
		if err := AddTx(tx, dek, "prod", "COMMITTED", []byte("yes")); err != nil {
			return err
		}
		return DeleteTx(tx, "prod", "KEEP")
	}); err != nil {
		t.Fatalf("WithTx commit: %v", err)
	}
	if _, err := v.Get(dek, "prod", "KEEP"); !errors.Is(err, ErrKeyNotFound) {
		t.Fatalf("KEEP should be deleted after commit, got %v", err)
	}
	if got, err := v.Get(dek, "prod", "COMMITTED"); err != nil || string(got) != "yes" {
		t.Fatalf("COMMITTED: got %q (%v), want %q", got, err, "yes")
	}
}

func TestInitWithPassphrase(t *testing.T) {
	dir := t.TempDir()
	if _, _, _, err := InitWithPassphrase(dir, "passapp", nil); err == nil {
		t.Fatal("empty passphrase: expected error, got nil")
	}

	v, dek, rec, err := InitWithPassphrase(dir, "passapp", []byte("hunter2"))
	if err != nil {
		t.Fatalf("InitWithPassphrase: %v", err)
	}
	defer func() {
		crypto.Zero(dek)
		v.Close()
	}()
	if len(dek) == 0 || rec == "" {
		t.Fatalf("expected non-empty DEK and recovery key, got len(dek)=%d rec=%q", len(dek), rec)
	}
	if err := v.Set(dek, "dev", "K", []byte("val")); err != nil {
		t.Fatalf("Set: %v", err)
	}

	if _, _, _, err := InitWithPassphrase(dir, "passapp", []byte("other")); err == nil {
		t.Fatal("duplicate project: expected error, got nil")
	}
}
