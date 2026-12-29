package tui

import (
	"fmt"
	"github.com/ServerDeveloper9447/hushring/internal/config"
	"github.com/ServerDeveloper9447/hushring/internal/crypto"
	"github.com/ServerDeveloper9447/hushring/internal/protocol"
	"github.com/ServerDeveloper9447/hushring/internal/vault"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/zalando/go-keyring"
)

func TestStartupLastProjectAndTarget(t *testing.T) {
	cfg := testConfig(t)

	cfg.LastProject = "missing"
	m := newModel(cfg, nil)
	if m.screen != screenProjects {
		t.Fatalf("missing LastProject: got screen %v, want screenProjects", m.screen)
	}

	created, err := vault.Create(cfg, "demo", true)
	if err != nil {
		t.Fatalf("vault.Create: %v", err)
	}
	if err := created.Vault.Set(created.DEK, "dev", "DEV_KEY", []byte("1")); err != nil {
		t.Fatalf("set dev key: %v", err)
	}
	if err := created.Vault.Set(created.DEK, "prod", "PROD_KEY", []byte("2")); err != nil {
		t.Fatalf("set prod key: %v", err)
	}
	crypto.Zero(created.DEK)
	created.Vault.Close()

	cfg.LastProject = "demo"
	cfg.LastEnv = "prod"
	m = newModel(cfg, nil)
	defer m.lockVault()
	if m.screen != screenVault || m.proj != "demo" || m.currentEnv() != "prod" {
		t.Fatalf("LastProject/LastEnv: screen=%v proj=%q env=%q", m.screen, m.proj, m.currentEnv())
	}

	dekRef := m.dek
	m.lockVault()
	for _, b := range dekRef {
		if b != 0 {
			t.Fatal("lockVault did not zero DEK")
		}
	}
	if m.v != nil || m.dek != nil {
		t.Fatal("lockVault left vault or DEK non-nil")
	}

	tgt := &protocol.Target{Project: "demo", Env: "dev", Key: "DEV_KEY"}
	m = newModel(cfg, tgt)
	defer m.lockVault()
	if m.screen != screenVault || m.currentEnv() != "dev" {
		t.Fatalf("target override: screen=%v env=%q, want vault/dev", m.screen, m.currentEnv())
	}
}

func testConfig(t *testing.T) config.Config {
	t.Helper()
	dir := t.TempDir()
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("APPDATA", cfgDir)
	t.Setenv("HUSHRING_MASTER_KEY", "test-master-key")
	return config.Config{
		UnlockMode:   config.UnlockModeEnv,
		MasterKeyEnv: "HUSHRING_MASTER_KEY",
		DefaultEnv:   "dev",
		FailClosed:   true,
		VaultDir:     dir,
	}
}

func seedDemoVault(t *testing.T, cfg config.Config) {
	t.Helper()
	created, err := vault.Create(cfg, "demo", true)
	if err != nil {
		t.Fatalf("vault.Create: %v", err)
	}
	if err := created.Vault.Set(created.DEK, "dev", "DEV_KEY", []byte("1")); err != nil {
		t.Fatalf("set dev key: %v", err)
	}
	crypto.Zero(created.DEK)
	created.Vault.Close()
}

func TestApplyEditorKeepsDraftOnError(t *testing.T) {
	cfg := testConfig(t)
	seedDemoVault(t, cfg)
	cfg.LastProject = "demo"
	cfg.LastEnv = "dev"
	m := newModel(cfg, nil)
	defer m.lockVault()

	m.openApplyEditor("dev")
	const bad = "ADD \"OK_KEY\" \"1\"\nSET \"BAD_KEY\" \"unclosed"
	m.editor.SetValue(bad)
	m.updateApplyEditor(tea.KeyMsg{Type: tea.KeyCtrlS})
	if m.screen != screenApplyEditor || !m.statusErr {
		t.Fatalf("parse error: screen=%v statusErr=%v, want editor/error", m.screen, m.statusErr)
	}
	if m.editor.Value() != bad {
		t.Fatalf("parse error wiped editor buffer: got %q", m.editor.Value())
	}

	m.editor.SetValue("ADD \"NEW_KEY\" \"val\"")
	m.updateApplyEditor(tea.KeyMsg{Type: tea.KeyCtrlS})
	if m.screen != screenVault || m.statusErr {
		t.Fatalf("valid apply: screen=%v statusErr=%v status=%q", m.screen, m.statusErr, m.status)
	}
	if m.editor.Value() != "" {
		t.Fatalf("valid apply did not clear editor buffer: got %q", m.editor.Value())
	}

	m.openApplyEditor("dev")
	m.editor.SetValue("SET \"TMP\" \"secret\"")
	m.updateApplyEditor(tea.KeyMsg{Type: tea.KeyEsc})
	if m.screen != screenVault || m.editor.Value() != "" {
		t.Fatalf("cancel: screen=%v buffer=%q, want vault/empty", m.screen, m.editor.Value())
	}
}

func TestFormValidationKeepsNonSecretFields(t *testing.T) {
	cfg := testConfig(t)
	seedDemoVault(t, cfg)
	cfg.LastProject = "demo"
	cfg.LastEnv = "dev"
	m := newModel(cfg, nil)
	defer m.lockVault()

	m.openForm(formAddKey, "Add Key", "", []fieldSpec{
		{label: "Environment", initial: "dev"},
		{label: "Key name"},
		{label: "Secret value", secret: true},
	}, "")
	m.inputs[1].SetValue("bad key name")
	m.inputs[2].SetValue("top-secret")
	m.submitForm()

	if m.screen != screenForm || !m.statusErr {
		t.Fatalf("validation error: screen=%v statusErr=%v", m.screen, m.statusErr)
	}
	if m.inputs[0].Value() != "dev" || m.inputs[1].Value() != "bad key name" {
		t.Fatalf("non-secret fields not preserved: %q %q", m.inputs[0].Value(), m.inputs[1].Value())
	}
	if m.inputs[2].Value() != "" {
		t.Fatal("secret field was not cleared on validation error")
	}
}

func TestNewProjectKeyfilePersistsConfigPath(t *testing.T) {
	keyring.MockInitWithError(os.ErrNotExist)
	t.Cleanup(keyring.MockRestore)

	dir := t.TempDir()
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("APPDATA", cfgDir)
	t.Setenv("HUSHRING_MASTER_KEY", "")

	cfg := config.Config{
		UnlockMode: config.UnlockModeKeyfile,
		DefaultEnv: "dev",
		FailClosed: true,
		VaultDir:   dir,
	}
	m := newModel(cfg, nil)
	defer m.lockVault()

	m.openForm(formNewProject, "New Project", "", []fieldSpec{
		{label: "Project name"},
	}, "")
	m.inputs[0].SetValue("fresh")
	m.submitForm()

	if m.statusErr {
		t.Fatalf("unexpected error: %s", m.status)
	}
	loaded, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if loaded.KeyfilePath == "" || loaded.LastProject != "fresh" {
		t.Fatalf("config.json missing keyfile_path or last_project: %+v", loaded)
	}
}

func TestImportNewBackupKeyfileUpdatesConfig(t *testing.T) {
	keyring.MockInitWithError(os.ErrNotExist)
	t.Cleanup(keyring.MockRestore)

	srcCfg := testConfig(t)
	created, err := vault.Create(srcCfg, "src", true)
	if err != nil {
		t.Fatalf("vault.Create src: %v", err)
	}
	if err := created.Vault.Set(created.DEK, "dev", "DEV_KEY", []byte("1")); err != nil {
		created.Vault.Close()
		t.Fatalf("set dev key: %v", err)
	}
	recKey := created.Recovery
	crypto.Zero(created.DEK)
	bakPath := filepath.Join(t.TempDir(), "imported.bak")
	if err := created.Vault.Backup(bakPath); err != nil {
		created.Vault.Close()
		t.Fatalf("Backup: %v", err)
	}
	created.Vault.Close()

	cfgDir := t.TempDir()
	vaultDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("APPDATA", cfgDir)
	t.Setenv("HUSHRING_MASTER_KEY", "")

	dstCfg := config.Config{
		UnlockMode: config.UnlockModeKeyfile,
		DefaultEnv: "dev",
		FailClosed: true,
		VaultDir:   vaultDir,
	}
	m := newModel(dstCfg, nil)
	defer m.lockVault()

	m.openForm(formImportBak, "Import", "", []fieldSpec{
		{label: "Backup path", initial: bakPath},
		{label: "Recovery key", secret: true},
	}, "")
	if err := m.runImportBackup(bakPath, []byte(recKey)); err != nil {
		t.Fatalf("runImportBackup: %v", err)
	}
	if m.screen != screenRecovery || m.statusErr {
		t.Fatalf("after import: screen=%v statusErr=%v status=%q", m.screen, m.statusErr, m.status)
	}
	if m.cfg.KeyfilePath == "" {
		t.Fatal("m.cfg.KeyfilePath was not updated after fresh backup import")
	}
	loaded, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if loaded.KeyfilePath != m.cfg.KeyfilePath {
		t.Fatalf("config.json keyfile_path = %q, want %q", loaded.KeyfilePath, m.cfg.KeyfilePath)
	}
}

func TestExportAndImportBackupFlows(t *testing.T) {
	cfg := testConfig(t)
	seedDemoVault(t, cfg)
	cfg.LastProject = "demo"
	cfg.LastEnv = "dev"
	m := newModel(cfg, nil)
	defer m.lockVault()

	expDir := t.TempDir()
	m.openForm(formExportBak, "Export", "", []fieldSpec{{label: "Export directory", initial: expDir}}, "")
	if err := m.runExport(expDir); err != nil {
		t.Fatalf("initial export: %v", err)
	}
	bakPath := filepath.Join(expDir, "demo.bak")
	if _, err := os.Stat(bakPath); err != nil {
		t.Fatalf("expected backup at %s: %v", bakPath, err)
	}

	m.openForm(formExportBak, "Export", "", []fieldSpec{{label: "Export directory", initial: expDir}}, "")
	if err := m.runExport(expDir); err != nil {
		t.Fatalf("repeat export: %v", err)
	}
	if !strings.Contains(m.status, "up to date") {
		t.Fatalf("expected up-to-date status, got %q", m.status)
	}

	if err := m.v.Set(m.dek, "dev", "DEV_KEY", []byte("updated")); err != nil {
		t.Fatalf("update key: %v", err)
	}
	m.openForm(formExportBak, "Export", "", []fieldSpec{{label: "Export directory", initial: expDir}}, "")
	if err := m.runExport(expDir); err != nil {
		t.Fatalf("diff export: %v", err)
	}
	if m.screen != screenConfirm || m.stagedBak == nil {
		t.Fatalf("expected confirm with staged backup, screen=%v staged=%v", m.screen, m.stagedBak)
	}
	tmpDir := m.stagedBak.TempDir
	m.updateConfirm(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	if _, err := os.Stat(tmpDir); !os.IsNotExist(err) {
		t.Fatalf("cancel did not clean up staged temp dir %s", tmpDir)
	}

	m.openForm(formExportBak, "Export", "", []fieldSpec{{label: "Export directory", initial: expDir}}, "")
	if err := m.runExport(expDir); err != nil {
		t.Fatalf("diff export 2: %v", err)
	}
	m.updateConfirm(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	if m.statusErr || m.stagedBak != nil {
		t.Fatalf("confirm overwrite: statusErr=%v status=%q staged=%v", m.statusErr, m.status, m.stagedBak)
	}

	recv := []byte("wrong-recovery-key")
	m.lockVault()
	m.reloadProjects()
	m.screen = screenProjects
	m.openForm(formImportBak, "Import", "", []fieldSpec{
		{label: "Backup path", initial: bakPath},
		{label: "Recovery key", secret: true},
	}, "")
	if err := m.runImportBackup(bakPath, recv); err != nil {
		t.Fatalf("runImportBackup: %v", err)
	}
	if m.screen != screenConfirm {
		t.Fatalf("expected overwrite confirm for existing project, got screen=%v", m.screen)
	}
	m.updateConfirm(tea.KeyMsg{Type: tea.KeyEsc})
	for _, b := range recv {
		if b != 0 {
			t.Fatal("cancel import did not zero recovery key")
		}
	}
}

func TestDeleteEnvAndViewHelpers(t *testing.T) {
	cfg := testConfig(t)
	seedDemoVault(t, cfg)
	cfg.LastProject = "demo"
	cfg.LastEnv = "dev"
	m := newModel(cfg, nil)
	defer m.lockVault()

	if err := m.v.Set(m.dek, "dev", "SECOND", []byte("2")); err != nil {
		t.Fatalf("set SECOND: %v", err)
	}
	m.reloadKeys()
	m.updateVault(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'D'}})
	m.updateConfirm(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	if len(m.envs) != 0 {
		t.Fatalf("expected env deleted, remaining envs=%v", m.envs)
	}

	s, e := listWindow(0, 20, 5)
	if s != 0 || e != 5 {
		t.Fatalf("listWindow start: got [%d,%d), want [0,5)", s, e)
	}
	s, e = listWindow(19, 20, 5)
	if s != 15 || e != 20 {
		t.Fatalf("listWindow end: got [%d,%d), want [15,20)", s, e)
	}

	m.envs = []string{"development", "staging-europe", "integration-tests", "production"}
	m.envIdx = 1
	full := m.viewEnvTabs(120)
	if !strings.Contains(full, "staging-europe") || !strings.Contains(full, "integration-tests") {
		t.Fatalf("viewEnvTabs truncated env names: %q", full)
	}
	narrow := m.viewEnvTabs(28)
	if !strings.Contains(narrow, "staging-europe") || !strings.Contains(narrow, "›") {
		t.Fatalf("viewEnvTabs overflow missing selected env or indicator: %q", narrow)
	}
}

func TestFilePickerToggleHiddenResetsCursor(t *testing.T) {
	cfg := testConfig(t)
	m := newModel(cfg, nil)
	defer m.lockVault()

	dir := t.TempDir()
	for _, name := range []string{".a", ".b", ".c", "d", "e"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	m.openForm(formImportEnv, "Import .env", "", []fieldSpec{
		{label: "Environment", initial: "dev"},
		{label: ".env path", initial: dir},
	}, "")
	cmd := m.openFileTree(1)
	if cmd == nil {
		t.Fatal("openFileTree returned nil cmd")
	}
	m.Update(cmd())

	for range 4 {
		m.Update(tea.KeyMsg{Type: tea.KeyDown})
	}
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'.'}})
	if cmd == nil {
		t.Fatal("toggle hidden returned nil cmd")
	}
	m.Update(cmd())

	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.screen != screenForm {
		t.Fatalf("expected return to screenForm, got %v", m.screen)
	}
	if got := m.inputs[1].Value(); filepath.Base(got) != "d" {
		t.Fatalf("selected file: got %q, want d", got)
	}
}

func TestImportNewBackupBadKeyKeepsFormOpen(t *testing.T) {
	cfg := testConfig(t)
	seedDemoVault(t, cfg)
	v, err := vault.Open(cfg.VaultDir, "demo")
	if err != nil {
		t.Fatalf("vault.Open: %v", err)
	}
	expDir := t.TempDir()
	bakPath := filepath.Join(expDir, "restored.bak")
	if err := v.Backup(bakPath); err != nil {
		v.Close()
		t.Fatalf("Backup: %v", err)
	}
	v.Close()

	m := newModel(cfg, nil)
	defer m.lockVault()
	m.openForm(formImportBak, "Import", "", []fieldSpec{
		{label: "Backup path", initial: bakPath},
		{label: "Recovery key", secret: true},
	}, "")
	m.inputs[1].SetValue("wrong-key")
	m.submitForm()

	if m.screen != screenForm || !m.statusErr {
		t.Fatalf("bad recovery key: screen=%v statusErr=%v status=%q", m.screen, m.statusErr, m.status)
	}
	if m.inputs[0].Value() != bakPath {
		t.Fatalf("backup path lost: got %q, want %q", m.inputs[0].Value(), bakPath)
	}
	if m.inputs[1].Value() != "" {
		t.Fatal("recovery key input was not cleared")
	}
}

func TestViewHeightAndResponsiveLayout(t *testing.T) {
	cfg := testConfig(t)
	seedDemoVault(t, cfg)
	cfg.LastProject = "demo"
	cfg.LastEnv = "dev"
	m := newModel(cfg, nil)
	defer m.lockVault()

	for i := range 20 {
		if err := m.v.Set(m.dek, "dev", fmt.Sprintf("KEY_%02d", i), []byte("v")); err != nil {
			t.Fatalf("set key %d: %v", i, err)
		}
	}
	m.reloadEnvs("dev")
	m.keyIdx = 10
	m.setStatus("Opened demo")

	m.width = 80
	m.height = 24
	out := m.View()
	if got := lipgloss.Height(out); got != 24 {
		t.Fatalf("80x24 view height: got %d, want 24", got)
	}
	if !strings.Contains(out, "HushRing") || !strings.Contains(out, "quit") {
		t.Fatalf("80x24 view clipped header or hints:\n%s", out)
	}

	m.width = 100
	wide := m.viewVault(20)
	if !strings.Contains(wide, "CREATED") || !strings.Contains(wide, "UPDATED") || !strings.Contains(wide, "REFERENCE") {
		t.Fatalf("width=100 columns wrong:\n%s", wide)
	}

	m.width = 60
	med := m.viewVault(20)
	if !strings.Contains(med, "UPDATED") || strings.Contains(med, "CREATED") || strings.Contains(med, "REFERENCE") {
		t.Fatalf("width=60 columns wrong:\n%s", med)
	}

	m.width = 45
	small := m.viewVault(20)
	if !strings.Contains(small, "KEY") || strings.Contains(small, "UPDATED") || strings.Contains(small, "REFERENCE") {
		t.Fatalf("width=45 columns wrong:\n%s", small)
	}

	m.width = 0
	m.envs = []string{"development", "staging-europe", "production"}
	m.envIdx = 0
	unbounded := m.viewVault(0)
	if !strings.Contains(unbounded, "staging-europe") || !strings.Contains(unbounded, "production") {
		t.Fatalf("width=0 unexpectedly clipped env tabs:\n%s", unbounded)
	}

	m.envs = []string{"very-long-environment-name-here", "prod"}
	m.envIdx = 0
	single := m.viewEnvTabs(24)
	if !strings.Contains(single, "…") || lipgloss.Width(single) > 24 {
		t.Fatalf("single over-wide tab not truncated to 24 cols (width=%d): %q", lipgloss.Width(single), single)
	}
}

func TestImportBackupPassphraseMode(t *testing.T) {
	cfg := testConfig(t)
	cfg.RequirePassphrase = true
	cfg.UnlockMode = config.UnlockModePrompt

	srcPass := []byte("src-pass")
	srcV, srcDEK, recKey, err := vault.InitWithPassphrase(cfg.VaultDir, "passbak", srcPass)
	if err != nil {
		t.Fatalf("InitWithPassphrase: %v", err)
	}
	if err := srcV.Set(srcDEK, "prod", "SECRET", []byte("orig")); err != nil {
		t.Fatalf("Set: %v", err)
	}
	crypto.Zero(srcDEK)

	expDir := t.TempDir()
	staged, err := vault.StageBackup(srcV, "passbak", expDir)
	if err != nil {
		srcV.Close()
		t.Fatalf("StageBackup: %v", err)
	}
	if err := staged.Commit(); err != nil {
		staged.Cleanup()
		srcV.Close()
		t.Fatalf("Commit backup: %v", err)
	}
	staged.Cleanup()
	srcV.Close()
	bakPath := staged.Dest

	if err := os.Remove(filepath.Join(cfg.VaultDir, "passbak.db")); err != nil {
		t.Fatalf("Remove source db: %v", err)
	}

	// Import into a brand-new vault in passphrase mode.
	m := newModel(cfg, nil)
	defer m.lockVault()
	m.openForm(formImportBak, "Import", "", []fieldSpec{
		{label: "Backup path", initial: bakPath},
		{label: "Recovery key", secret: true},
	}, "")
	if err := m.runImportBackup(bakPath, []byte(recKey)); err != nil {
		t.Fatalf("runImportBackup new: %v", err)
	}
	if m.screen != screenForm || m.form != formImportBakPass || len(m.inputs) != 2 {
		t.Fatalf("expected 2-field formImportBakPass, got screen=%v form=%v inputs=%d", m.screen, m.form, len(m.inputs))
	}

	m.inputs[0].SetValue("new-pass")
	m.inputs[1].SetValue("mismatch")
	m.submitForm()
	if m.screen != screenForm || m.form != formImportBakPass || m.pendingImport == nil || !m.statusErr {
		t.Fatalf("mismatch should keep form open: screen=%v form=%v pending=%v statusErr=%v status=%q", m.screen, m.form, m.pendingImport, m.statusErr, m.status)
	}

	m.inputs[0].SetValue("new-pass")
	m.inputs[1].SetValue("new-pass")
	m.submitForm()
	if m.screen != screenRecovery || m.pendingImport != nil || m.recKey == "" {
		t.Fatalf("expected recovery screen after new passphrase import: screen=%v pending=%v status=%q", m.screen, m.pendingImport, m.status)
	}
	m.updateRecovery(tea.KeyMsg{Type: tea.KeyEnter})

	// Import into the existing vault: confirm -> wrong passphrase keeps form open -> right passphrase succeeds.
	m.reloadProjects()
	m.openForm(formImportBak, "Import", "", []fieldSpec{
		{label: "Backup path", initial: bakPath},
		{label: "Recovery key", secret: true},
	}, "")
	if err := m.runImportBackup(bakPath, []byte(recKey)); err != nil {
		t.Fatalf("runImportBackup existing: %v", err)
	}
	if m.screen != screenConfirm {
		t.Fatalf("expected confirm screen, got %v", m.screen)
	}
	m.updateConfirm(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	if m.screen != screenForm || m.form != formImportBakPass || len(m.inputs) != 1 {
		t.Fatalf("expected 1-field formImportBakPass, got screen=%v form=%v inputs=%d", m.screen, m.form, len(m.inputs))
	}

	m.inputs[0].SetValue("wrong-pass")
	m.submitForm()
	if m.screen != screenForm || m.form != formImportBakPass || m.pendingImport == nil || !m.statusErr {
		t.Fatalf("wrong passphrase should keep form open: screen=%v form=%v pending=%v status=%q", m.screen, m.form, m.pendingImport, m.status)
	}

	m.inputs[0].SetValue("new-pass")
	m.submitForm()
	if m.screen != screenProjects || m.pendingImport != nil || m.statusErr {
		t.Fatalf("existing passphrase import failed: screen=%v pending=%v statusErr=%v status=%q", m.screen, m.pendingImport, m.statusErr, m.status)
	}
}
