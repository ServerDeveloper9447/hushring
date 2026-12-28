package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateName(t *testing.T) {
	valid := []string{"coderride", "my-app_v1.2", "DB_URL", "a"}
	for _, name := range valid {
		if err := ValidateName(name); err != nil {
			t.Errorf("ValidateName(%q) unexpected error: %v", name, err)
		}
	}

	invalid := []string{"", ".", "..", "a/b", `a\b`, "has space", "bad:name"}
	for _, name := range invalid {
		if err := ValidateName(name); err == nil {
			t.Errorf("ValidateName(%q) expected error, got nil", name)
		}
	}
}

func TestVaultPath(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_DATA_HOME", tmp)

	dir, err := VaultDir()
	if err != nil {
		t.Fatalf("VaultDir: %v", err)
	}
	wantDir := filepath.Join(tmp, AppName, "vaults")
	if dir != wantDir {
		t.Fatalf("VaultDir: got %q, want %q", dir, wantDir)
	}

	p, err := VaultPath(tmp, "DeMo")
	if err != nil {
		t.Fatalf("VaultPath(DeMo): %v", err)
	}
	want := filepath.Join(tmp, "demo.db")
	if p != want {
		t.Fatalf("got %q, want %q", p, want)
	}

	if _, err := VaultPath(tmp, ".."); err == nil {
		t.Fatal("VaultPath(..) expected error, got nil")
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("APPDATA", tmp)

	cfg, err := Default()
	if err != nil {
		t.Fatalf("Default: %v", err)
	}
	cfg.UnlockMode = UnlockModeKeyfile
	cfg.KeyfilePath = "/tmp/master.key"
	cfg.DefaultEnv = "prod"

	if err := Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	path, err := ConfigPath()
	if err != nil {
		t.Fatalf("ConfigPath: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !strings.Contains(string(raw), `"unlock_mode": "keyfile"`) {
		t.Fatalf("expected string unlock_mode in JSON, got:\n%s", raw)
	}

	got, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got != cfg {
		t.Fatalf("got %+v, want %+v", got, cfg)
	}

	if err := os.WriteFile(path, []byte(`{"unlock_mode":"","default_env":""}`), 0o600); err != nil {
		t.Fatalf("write empty defaults: %v", err)
	}
	got, err = Load()
	if err != nil {
		t.Fatalf("Load empty defaults: %v", err)
	}
	if got.UnlockMode != UnlockModeAuto || got.DefaultEnv != "dev" {
		t.Fatalf("empty defaults: got unlock_mode=%q default_env=%q, want %q and %q", got.UnlockMode, got.DefaultEnv, UnlockModeAuto, "dev")
	}

	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("corrupt write: %v", err)
	}
	if _, err := Load(); err == nil {
		t.Fatal("Load on corrupt JSON expected error, got nil")
	}
}
