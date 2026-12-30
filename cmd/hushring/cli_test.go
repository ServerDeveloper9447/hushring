package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/ServerDeveloper9447/hushring/internal/config"
	"github.com/ServerDeveloper9447/hushring/internal/crypto"
	"github.com/ServerDeveloper9447/hushring/internal/vault"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestHelperProcess(t *testing.T) {
	if os.Getenv("HUSHRING_TEST_HELPER") != "1" {
		return
	}
	if codeStr := os.Getenv("HUSHRING_EXIT_CODE"); codeStr != "" {
		code, _ := strconv.Atoi(codeStr)
		os.Exit(code)
	}
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "HR_TEST_") || strings.HasPrefix(kv, "HUSHRING_MASTER_KEY=") {
			os.Stdout.WriteString(kv + "\n")
		}
	}
	os.Exit(0)
}

func runCLI(t *testing.T, bin string, env []string, stdin string, args ...string) (string, string, error) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = env
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func TestCLIEndToEnd(t *testing.T) {
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "hushring")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}

	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	cfgHome := filepath.Join(tmp, "cfg")
	dataHome := filepath.Join(tmp, "data")
	vaultDir := filepath.Join(tmp, "vaults")
	if err := os.MkdirAll(filepath.Join(cfgHome, "hushring"), 0o700); err != nil {
		t.Fatalf("mkdir cfg: %v", err)
	}

	cfgPath := filepath.Join(cfgHome, "hushring", "config.json")
	cfgBytes, err := json.Marshal(map[string]any{
		"unlock_mode":    "env",
		"master_key_env": "HUSHRING_MASTER_KEY",
		"default_env":    "dev",
		"fail_closed":    true,
		"vault_dir":      vaultDir,
		"last_project":   "demo",
		"last_env":       "dev",
	})
	if err != nil {
		t.Fatalf("marshal cfg: %v", err)
	}
	if err := os.WriteFile(cfgPath, cfgBytes, 0o600); err != nil {
		t.Fatalf("write config.json: %v", err)
	}

	env := append(os.Environ(),
		"XDG_CONFIG_HOME="+cfgHome,
		"APPDATA="+cfgHome,
		"XDG_DATA_HOME="+dataHome,
		"HUSHRING_MASTER_KEY=test-master-key",
	)

	out, stderr, err := runCLI(t, bin, env, "", "init", "demo")
	if err != nil {
		t.Fatalf("init: %v\nstdout: %s\nstderr: %s", err, out, stderr)
	}
	if !strings.Contains(out, "Recovery key") {
		t.Fatalf("init output missing recovery key notice:\n%s", out)
	}
	out, stderr, err = runCLI(t, bin, env, "", "init", "demo")
	if err != nil {
		t.Fatalf("second init: %v\nstdout: %s\nstderr: %s", err, out, stderr)
	}
	if !strings.Contains(out, "already exists") || strings.Contains(out, "Recovery key") {
		t.Fatalf("unexpected second init output:\n%s", out)
	}
	if _, stderr, err := runCLI(t, bin, env, "", "list", "demo"); err == nil || !strings.Contains(stderr, "nothing to show") {
		t.Fatalf("list empty demo: err=%v stderr=%q, want 'nothing to show'", err, stderr)
	}

	if _, stderr, err := runCLI(t, bin, env, "sk-123\n", "add", "demo", "prod", "API_KEY", "--stdin"); err != nil {
		t.Fatalf("add: %v\nstderr: %s", err, stderr)
	}
	if _, _, err := runCLI(t, bin, env, "dup\n", "add", "demo", "prod", "API_KEY", "--stdin"); err == nil {
		t.Fatal("duplicate add: expected error, got nil")
	}
	if _, stderr, err := runCLI(t, bin, env, "sk-456\n", "update", "demo", "prod", "API_KEY", "--stdin"); err != nil {
		t.Fatalf("update: %v\nstderr: %s", err, stderr)
	}
	if _, stderr, err := runCLI(t, bin, env, "true\n", "set", "demo", "prod", "FLAG", "--stdin"); err != nil {
		t.Fatalf("set: %v\nstderr: %s", err, stderr)
	}

	out, stderr, err = runCLI(t, bin, env, "", "list", "demo")
	if err != nil {
		t.Fatalf("list demo: %v\nstderr: %s", err, stderr)
	}
	if !strings.Contains(out, "API_KEY") || !strings.Contains(out, "FLAG") {
		t.Fatalf("list missing expected keys:\n%s", out)
	}
	if strings.Contains(out, "sk-456") {
		t.Fatalf("list leaked secret value:\n%s", out)
	}

	batch := "ADD \"NEW\" \"v1\"\nUPDATE \"FLAG\" \"false\"\nDELETE \"API_KEY\"\n"
	out, stderr, err = runCLI(t, bin, env, batch, "apply", "demo", "prod", "-")
	if err != nil {
		t.Fatalf("apply stdin: %v\nstdout: %s\nstderr: %s", err, out, stderr)
	}
	applyFile := filepath.Join(tmp, "changes.hrapply")
	if err := os.WriteFile(applyFile, []byte("SET \"EXTRA\" \"ok\"\n"), 0o600); err != nil {
		t.Fatalf("write hrapply: %v", err)
	}
	if _, stderr, err := runCLI(t, bin, env, "", "apply", "demo", "prod", applyFile, "--delete"); err != nil {
		t.Fatalf("apply --delete: %v\nstderr: %s", err, stderr)
	}
	if _, err := os.Stat(applyFile); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be deleted, stat err=%v", applyFile, err)
	}

	badEnv := filepath.Join(tmp, "bad.env")
	if err := os.WriteFile(badEnv, []byte("A=hush://demo/prod/NEW\n"), 0o600); err != nil {
		t.Fatalf("write bad.env: %v", err)
	}
	if _, _, err := runCLI(t, bin, env, "y\n", "import-env", "demo", "dev", badEnv); err == nil {
		t.Fatal("import-env with hush:// ref: expected error, got nil")
	}
	emptyValEnv := filepath.Join(tmp, "emptyval.env")
	if err := os.WriteFile(emptyValEnv, []byte("EMPTY=\n"), 0o600); err != nil {
		t.Fatalf("write emptyval.env: %v", err)
	}
	if _, stderr, err := runCLI(t, bin, env, "y\n", "import-env", "demo", "dev", emptyValEnv); err == nil || !strings.Contains(stderr, "EMPTY") {
		t.Fatalf("import-env empty value: err=%v stderr=%q, want error mentioning EMPTY", err, stderr)
	}
	goodEnv := filepath.Join(tmp, "good.env")
	if err := os.WriteFile(goodEnv, []byte("PLAIN=hello\nESC=\\hush://literal\n"), 0o600); err != nil {
		t.Fatalf("write good.env: %v", err)
	}
	if _, stderr, err := runCLI(t, bin, env, "y\n", "import-env", "demo", "dev", goodEnv); err != nil {
		t.Fatalf("import-env good.env: %v\nstderr: %s", err, stderr)
	}

	if _, stderr, err := runCLI(t, bin, env, "", "delete", "demo", "prod", "NEW"); err != nil {
		t.Fatalf("delete: %v\nstderr: %s", err, stderr)
	}
	if _, _, err := runCLI(t, bin, env, "", "delete", "demo", "prod", "NEW"); err == nil {
		t.Fatal("second delete: expected error, got nil")
	}

	testBin, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	runEnvFile := filepath.Join(tmp, "run.env")
	runEnvContent := strings.Join([]string{
		"HR_TEST_FLAG=hush://demo/prod/FLAG",
		"HR_TEST_EXTRA=hush://demo/prod/EXTRA",
		"HR_TEST_LIT=\\hush://not-a-secret",
		"HUSHRING_TEST_HELPER=1",
	}, "\n") + "\n"
	if err := os.WriteFile(runEnvFile, []byte(runEnvContent), 0o600); err != nil {
		t.Fatalf("write run.env: %v", err)
	}
	out, stderr, err = runCLI(t, bin, env, "", "run", "--env", runEnvFile, "--", testBin, "-test.run=TestHelperProcess")
	if err != nil {
		t.Fatalf("run: %v\nstdout: %s\nstderr: %s", err, out, stderr)
	}
	for _, want := range []string{"HR_TEST_FLAG=false", "HR_TEST_EXTRA=ok", "HR_TEST_LIT=hush://not-a-secret"} {
		if !strings.Contains(out, want) {
			t.Fatalf("run output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "HUSHRING_MASTER_KEY=") {
		t.Fatalf("run leaked HUSHRING_MASTER_KEY to child process:\n%s", out)
	}

	exitEnv := append(slices.Clone(env), "HUSHRING_EXIT_CODE=42")
	_, _, err = runCLI(t, bin, exitEnv, "", "run", "--env", runEnvFile, "--", testBin, "-test.run=TestHelperProcess")
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 42 {
		t.Fatalf("run exit 42: got %v, want exit code 42", err)
	}

	missingRefEnv := filepath.Join(tmp, "missing.env")
	if err := os.WriteFile(missingRefEnv, []byte("HR_TEST_NOPE=hush://demo/prod/NOPE\n"), 0o600); err != nil {
		t.Fatalf("write missing.env: %v", err)
	}
	if _, _, err := runCLI(t, bin, env, "", "run", "--env", missingRefEnv, "--", testBin, "-test.run=TestHelperProcess"); err == nil {
		t.Fatal("run with missing ref (fail_closed=true): expected error, got nil")
	}

	if _, stderr, err := runCLI(t, bin, env, "staging-val\n", "add", "demo", "staging", "PLAIN", "--stdin"); err != nil {
		t.Fatalf("add staging PLAIN: %v\nstderr: %s", err, stderr)
	}
	targetEnvFile := filepath.Join(tmp, "target.env")
	targetEnvContent := strings.Join([]string{
		"HR_TEST_PINNED=hush://demo/prod/EXTRA",
		"HR_TEST_DYN=hush://demo/@env/PLAIN",
		"HUSHRING_TEST_HELPER=1",
	}, "\n") + "\n"
	if err := os.WriteFile(targetEnvFile, []byte(targetEnvContent), 0o600); err != nil {
		t.Fatalf("write target.env: %v", err)
	}

	out, stderr, err = runCLI(t, bin, env, "", "run", "--env", targetEnvFile, "--target", "staging", "--", testBin, "-test.run=TestHelperProcess")
	if err != nil {
		t.Fatalf("run --target staging: %v\nstdout: %s\nstderr: %s", err, out, stderr)
	}
	for _, want := range []string{"HR_TEST_PINNED=ok", "HR_TEST_DYN=staging-val"} {
		if !strings.Contains(out, want) {
			t.Fatalf("run --target staging missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(stderr, "using default env") {
		t.Fatalf("unexpected default-env notice with --target:\n%s", stderr)
	}

	out, stderr, err = runCLI(t, bin, env, "", "run", "--env", targetEnvFile, "--", testBin, "-test.run=TestHelperProcess")
	if err != nil {
		t.Fatalf("run default @env: %v\nstdout: %s\nstderr: %s", err, out, stderr)
	}
	for _, want := range []string{"HR_TEST_PINNED=ok", "HR_TEST_DYN=hello"} {
		if !strings.Contains(out, want) {
			t.Fatalf("run default @env missing %q:\n%s", want, out)
		}
	}
	if !strings.Contains(stderr, `using default env "dev" for @env`) {
		t.Fatalf("expected default-env notice in stderr, got:\n%s", stderr)
	}

	if _, _, err := runCLI(t, bin, env, "", "run", "--env", targetEnvFile, "--target", "../bad", "--", testBin, "-test.run=TestHelperProcess"); err == nil {
		t.Fatal("run with invalid --target: expected error, got nil")
	}

	out, stderr, err = runCLI(t, bin, env, "", "run", "--env", runEnvFile, "--target", "dev", "--", testBin, "-test.run=TestHelperProcess")
	if err != nil {
		t.Fatalf("run unused --target: %v\nstdout: %s\nstderr: %s", err, out, stderr)
	}
	if !strings.Contains(out, "no entry uses @env") {
		t.Fatalf("expected unused --target warning in stdout, got:\n%s", out)
	}

	defaultExpDir := filepath.Join(tmp, "exp-default")
	if err := os.MkdirAll(defaultExpDir, 0o700); err != nil {
		t.Fatalf("mkdir exp-default: %v", err)
	}
	expCmd := exec.Command(bin, "export", "demo")
	expCmd.Env = env
	expCmd.Dir = defaultExpDir
	if expOut, err := expCmd.CombinedOutput(); err != nil {
		t.Fatalf("export default dir: %v\n%s", err, expOut)
	}
	defaultBak := filepath.Join(defaultExpDir, "demo.bak")
	bakInfo, err := os.Stat(defaultBak)
	if err != nil {
		t.Fatalf("expected %s to exist: %v", defaultBak, err)
	}
	if runtime.GOOS != "windows" && bakInfo.Mode().Perm() != 0o600 {
		t.Fatalf("backup mode = %04o, want 0600", bakInfo.Mode().Perm())
	}

	expDir := filepath.Join(tmp, "exp")
	if err := os.MkdirAll(expDir, 0o700); err != nil {
		t.Fatalf("mkdir exp: %v", err)
	}
	if _, stderr, err := runCLI(t, bin, env, "", "export", "demo", expDir); err != nil {
		t.Fatalf("export explicit dir: %v\nstderr: %s", err, stderr)
	}
	expBak := filepath.Join(expDir, "demo.bak")
	out, stderr, err = runCLI(t, bin, env, "", "export", "demo", expDir)
	if err != nil {
		t.Fatalf("repeat export: %v\nstdout: %s\nstderr: %s", err, out, stderr)
	}
	if !strings.Contains(out, "already up to date") {
		t.Fatalf("expected already up to date on repeat export, got:\n%s", out)
	}

	if _, _, err := runCLI(t, bin, env, "", "export", "missing-proj", expDir); err == nil {
		t.Fatal("export missing project: expected error, got nil")
	}
	if _, _, err := runCLI(t, bin, env, "", "export", "demo", goodEnv); err == nil {
		t.Fatal("export non-directory path: expected error, got nil")
	}

	if _, stderr, err := runCLI(t, bin, env, "changed\n", "set", "demo", "prod", "FLAG", "--stdin"); err != nil {
		t.Fatalf("set FLAG before re-export: %v\nstderr: %s", err, stderr)
	}
	if _, _, err := runCLI(t, bin, env, "", "export", "demo", expDir); err == nil {
		t.Fatal("export differing backup without --force: expected error, got nil")
	}
	if _, stderr, err := runCLI(t, bin, env, "", "export", "demo", expDir, "--force"); err != nil {
		t.Fatalf("export --force: %v\nstderr: %s", err, stderr)
	}

	// Post-confirmation prompt uses term.ReadPassword (requires a TTY); see TestRunImportBackupFlow.
	if _, stderr, err := runCLI(t, bin, env, "", "import", filepath.Join(tmp, "nope.bak")); err == nil || !strings.Contains(stderr, "cannot find") {
		t.Fatalf("import missing backup: err=%v stderr=%q", err, stderr)
	}
	if _, stderr, err := runCLI(t, bin, env, "", "import", expDir); err == nil || !strings.Contains(stderr, "backup path is not a regular file") {
		t.Fatalf("import directory: err=%v stderr=%q", err, stderr)
	}
	if _, stderr, err := runCLI(t, bin, env, "", "import", goodEnv); err == nil || !strings.Contains(stderr, "must end in .bak") {
		t.Fatalf("import non-.bak file: err=%v stderr=%q", err, stderr)
	}
	if _, stderr, err := runCLI(t, bin, env, "n\n", "import", expBak); err == nil || !strings.Contains(stderr, "already exists") {
		t.Fatalf("import existing project without --force: err=%v stderr=%q", err, stderr)
	}
	if out, stderr, err := runCLI(t, bin, env, "n\n", "import", expBak, "--force"); err == nil || !strings.Contains(stderr, "aborted") || !strings.Contains(out, "Keys for ") || !strings.Contains(out, "EXTRA") {
		t.Fatalf("import --force aborted with n: err=%v stdout=%q stderr=%q", err, out, stderr)
	}

	if _, _, err := runCLI(t, bin, env, "n\n", "delete-env", "demo", "dev"); err == nil {
		t.Fatal("delete-env with n: expected abort error, got nil")
	}
	if _, _, err := runCLI(t, bin, env, "y\n", "delete-env", "demo", "missing"); err == nil {
		t.Fatal("delete-env missing env: expected error, got nil")
	}
	out, stderr, err = runCLI(t, bin, env, "y\n", "delete-env", "demo", "dev")
	if err != nil {
		t.Fatalf("delete-env dev: %v\nstdout: %s\nstderr: %s", err, out, stderr)
	}
	if !strings.Contains(out, "Deleted env dev") {
		t.Fatalf("unexpected delete-env output:\n%s", out)
	}
	readCfg := func() config.Config {
		t.Helper()
		b, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatalf("read config.json: %v", err)
		}
		var c config.Config
		if err := json.Unmarshal(b, &c); err != nil {
			t.Fatalf("unmarshal config.json: %v", err)
		}
		return c
	}
	if c := readCfg(); c.LastProject != "demo" || c.LastEnv != "" {
		t.Fatalf("after delete-env: got last=(%q, %q), want (\"demo\", \"\")", c.LastProject, c.LastEnv)
	}
	out, stderr, err = runCLI(t, bin, env, "", "list", "demo")
	if err != nil {
		t.Fatalf("list after delete-env: %v\nstderr: %s", err, stderr)
	}
	if strings.Contains(out, "demo/dev") || !strings.Contains(out, "EXTRA") {
		t.Fatalf("expected dev removed and prod EXTRA preserved:\n%s", out)
	}

	demoDB := filepath.Join(vaultDir, "demo.db")
	if _, _, err := runCLI(t, bin, env, "n\n", "delete-project", "demo"); err == nil {
		t.Fatal("delete-project with n: expected abort error, got nil")
	}
	if _, err := os.Stat(demoDB); err != nil {
		t.Fatalf("demo.db should still exist after abort: %v", err)
	}
	out, stderr, err = runCLI(t, bin, env, "y\n", "delete-project", "demo")
	if err != nil {
		t.Fatalf("delete-project demo: %v\nstdout: %s\nstderr: %s", err, out, stderr)
	}
	if !strings.Contains(out, "Project demo removed") {
		t.Fatalf("unexpected delete-project output:\n%s", out)
	}
	if _, err := os.Stat(demoDB); !os.IsNotExist(err) {
		t.Fatalf("expected demo.db to be removed, stat err=%v", err)
	}
	if c := readCfg(); c.LastProject != "" || c.LastEnv != "" {
		t.Fatalf("after delete-project: got last=(%q, %q), want (\"\", \"\")", c.LastProject, c.LastEnv)
	}
	if _, _, err := runCLI(t, bin, env, "y\n", "delete-project", "demo"); err == nil {
		t.Fatal("delete-project missing: expected error, got nil")
	}
}

func TestCLIAutoInit(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses unreachable D-Bus address to avoid touching real OS keyring")
	}
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "hushring")
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	cfgHome := filepath.Join(tmp, "cfg")
	dataHome := filepath.Join(tmp, "data")
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + tmp,
		"XDG_CONFIG_HOME=" + cfgHome,
		"XDG_DATA_HOME=" + dataHome,
		"XDG_RUNTIME_DIR=" + filepath.Join(tmp, "runtime"),
		"DBUS_SESSION_BUS_ADDRESS=unix:path=" + filepath.Join(tmp, "no-dbus.sock"),
	}

	out, stderr, err := runCLI(t, bin, env, "", "init", "autoproj")
	if err != nil {
		t.Fatalf("auto init: %v\nstdout: %s\nstderr: %s", err, out, stderr)
	}
	kf := filepath.Join(cfgHome, "hushring", "master.key")
	info, err := os.Stat(kf)
	if err != nil {
		t.Fatalf("expected master.key to be created: %v", err)
	}
	if info.Mode().Perm() != 0o400 {
		t.Fatalf("master.key mode = %04o, want 0400", info.Mode().Perm())
	}
	if _, stderr, err := runCLI(t, bin, env, "val\n", "add", "autoproj", "dev", "K", "--stdin"); err != nil {
		t.Fatalf("add after auto init: %v\nstderr: %s", err, stderr)
	}
}

func TestImportBackup(t *testing.T) {
	tmp := t.TempDir()
	cfgHome := filepath.Join(tmp, "cfg")
	dataHome := filepath.Join(tmp, "data")
	vaultDir := filepath.Join(tmp, "vaults")

	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Setenv("APPDATA", cfgHome)
	t.Setenv("XDG_DATA_HOME", dataHome)
	t.Setenv("HUSHRING_MASTER_KEY", "test-master-key")

	cfg := config.Config{
		UnlockMode:   config.UnlockModeEnv,
		MasterKeyEnv: "HUSHRING_MASTER_KEY",
		DefaultEnv:   "dev",
		FailClosed:   true,
		VaultDir:     vaultDir,
	}

	created, err := vault.Create(cfg, "demo", true)
	if err != nil {
		t.Fatalf("vault.Create demo: %v", err)
	}
	if err := created.Commit(); err != nil {
		t.Fatalf("Commit demo: %v", err)
	}
	srcV, srcDEK, recKey := created.Vault, created.DEK, created.Recovery
	if err := srcV.Set(srcDEK, "prod", "API_KEY", []byte("orig-val")); err != nil {
		t.Fatalf("set prod/API_KEY: %v", err)
	}
	if err := srcV.Set(srcDEK, "dev", "DEBUG", []byte("true")); err != nil {
		t.Fatalf("set dev/DEBUG: %v", err)
	}
	crypto.Zero(srcDEK)
	srcV.Close()

	rawBak, err := os.ReadFile(filepath.Join(vaultDir, "demo.db"))
	if err != nil {
		t.Fatalf("read demo.db: %v", err)
	}
	bakPath := filepath.Join(tmp, "restored.bak")
	if err := os.WriteFile(bakPath, rawBak, 0o600); err != nil {
		t.Fatalf("write restored.bak: %v", err)
	}

	bakV, err := vault.OpenPath(bakPath)
	if err != nil {
		t.Fatalf("OpenPath: %v", err)
	}
	defer bakV.Close()

	envs, err := bakV.ListEnvs()
	if err != nil {
		t.Fatalf("ListEnvs: %v", err)
	}

	if _, err := vault.ImportBackup(cfg, bakV, "restored", false, envs, []byte("wrong-key")); err == nil {
		t.Fatal("vault.ImportBackup with wrong recovery key: expected error, got nil")
	}
	restoredDB := filepath.Join(vaultDir, "restored.db")
	if _, err := os.Stat(restoredDB); !os.IsNotExist(err) {
		t.Fatalf("restored.db should not exist after wrong key, stat err=%v", err)
	}

	res, err := vault.ImportBackup(cfg, bakV, "restored", false, envs, []byte(recKey))
	if err != nil {
		t.Fatalf("vault.ImportBackup fresh: %v", err)
	}
	if res.Count != 2 || res.Recovery == "" || res.Recovery == recKey {
		t.Fatalf("vault.ImportBackup fresh: count=%d newRec=%q", res.Count, res.Recovery)
	}
	dv, dstDEK, err := vault.Unlock(cfg, "restored")
	if err != nil {
		t.Fatalf("vault.Unlock restored: %v", err)
	}
	if got, err := dv.Get(dstDEK, "prod", "API_KEY"); err != nil || string(got) != "orig-val" {
		t.Fatalf("restored prod/API_KEY = %q (%v), want orig-val", got, err)
	}
	if got, err := dv.Get(dstDEK, "dev", "DEBUG"); err != nil || string(got) != "true" {
		t.Fatalf("restored dev/DEBUG = %q (%v), want true", got, err)
	}

	if err := dv.Set(dstDEK, "prod", "API_KEY", []byte("local-val")); err != nil {
		t.Fatalf("set local API_KEY: %v", err)
	}
	if err := dv.Set(dstDEK, "prod", "KEEP", []byte("keep-me")); err != nil {
		t.Fatalf("set local KEEP: %v", err)
	}
	crypto.Zero(dstDEK)
	dv.Close()

	res, err = vault.ImportBackup(cfg, bakV, "restored", true, envs, []byte(recKey))
	if err != nil {
		t.Fatalf("vault.ImportBackup overwrite: %v", err)
	}
	if res.Count != 2 {
		t.Fatalf("vault.ImportBackup overwrite: count=%d, want 2", res.Count)
	}
	dv, dstDEK, err = vault.Unlock(cfg, "restored")
	if err != nil {
		t.Fatalf("vault.Unlock after overwrite: %v", err)
	}
	defer func() {
		crypto.Zero(dstDEK)
		dv.Close()
	}()
	if got, err := dv.Get(dstDEK, "prod", "API_KEY"); err != nil || string(got) != "orig-val" {
		t.Fatalf("overwritten prod/API_KEY = %q (%v), want orig-val", got, err)
	}
	if got, err := dv.Get(dstDEK, "prod", "KEEP"); err != nil || string(got) != "keep-me" {
		t.Fatalf("preserved prod/KEEP = %q (%v), want keep-me", got, err)
	}

	if runtime.GOOS == "linux" {
		freshCfgHome := filepath.Join(tmp, "fresh-cfg")
		freshDataHome := filepath.Join(tmp, "fresh-data")
		freshVaultDir := filepath.Join(tmp, "fresh-vaults")
		t.Setenv("XDG_CONFIG_HOME", freshCfgHome)
		t.Setenv("XDG_DATA_HOME", freshDataHome)
		t.Setenv("XDG_RUNTIME_DIR", filepath.Join(tmp, "runtime"))
		t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+filepath.Join(tmp, "no-dbus.sock"))
		t.Setenv("HUSHRING_MASTER_KEY", "")

		badBak := filepath.Join(tmp, "corrupt.bak")
		if err := os.WriteFile(badBak, rawBak, 0o600); err != nil {
			t.Fatalf("write corrupt.bak: %v", err)
		}
		db, err := sql.Open("sqlite", badBak)
		if err != nil {
			t.Fatalf("sql.Open corrupt.bak: %v", err)
		}
		if _, err := db.Exec(`UPDATE secrets SET ciphertext = X'00010203' WHERE env = 'prod' AND key = 'API_KEY'`); err != nil {
			db.Close()
			t.Fatalf("corrupt ciphertext: %v", err)
		}
		db.Close()

		badV, err := vault.OpenPath(badBak)
		if err != nil {
			t.Fatalf("OpenPath corrupt.bak: %v", err)
		}
		defer badV.Close()

		autoCfg := config.Config{
			UnlockMode: config.UnlockModeAuto,
			DefaultEnv: "dev",
			FailClosed: true,
			VaultDir:   freshVaultDir,
		}
		if _, err := vault.ImportBackup(autoCfg, badV, "failproj", false, envs, []byte(recKey)); err == nil {
			t.Fatal("vault.ImportBackup with corrupt secret: expected error, got nil")
		}
		for _, p := range []string{
			filepath.Join(freshVaultDir, "failproj.db"),
			filepath.Join(freshCfgHome, "hushring", "master.key"),
			filepath.Join(freshCfgHome, "hushring", "config.json"),
		} {
			if _, err := os.Stat(p); !os.IsNotExist(err) {
				t.Fatalf("expected %s not to exist after rollback, stat err=%v", p, err)
			}
		}
	}
}

func TestRunImportBackupFlow(t *testing.T) {
	tmp := t.TempDir()
	cfgHome := filepath.Join(tmp, "cfg")
	dataHome := filepath.Join(tmp, "data")
	vaultDir := filepath.Join(tmp, "vaults")

	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Setenv("APPDATA", cfgHome)
	t.Setenv("XDG_DATA_HOME", dataHome)
	t.Setenv("HUSHRING_MASTER_KEY", "test-master-key")

	cfg := config.Config{
		UnlockMode:   config.UnlockModeEnv,
		MasterKeyEnv: "HUSHRING_MASTER_KEY",
		DefaultEnv:   "dev",
		FailClosed:   true,
		VaultDir:     vaultDir,
	}

	created, err := vault.Create(cfg, "src", true)
	if err != nil {
		t.Fatalf("vault.Create src: %v", err)
	}
	if err := created.Vault.Set(created.DEK, "prod", "API_KEY", []byte("orig-val")); err != nil {
		t.Fatalf("set prod/API_KEY: %v", err)
	}
	recKey := created.Recovery
	crypto.Zero(created.DEK)
	bakPath := filepath.Join(tmp, "cliimp.bak")
	if err := created.Vault.Backup(bakPath); err != nil {
		created.Vault.Close()
		t.Fatalf("Backup: %v", err)
	}
	created.Vault.Close()

	yes := func(string) (bool, error) { return true, nil }
	badPrompt := func(string) ([]byte, error) { return []byte("wrong-key"), nil }
	goodPrompt := func(string) ([]byte, error) { return []byte(recKey), nil }

	if err := runImportBackup(cfg, bakPath, false, yes, badPrompt); err == nil {
		t.Fatal("runImportBackup with wrong key: expected error, got nil")
	}
	if _, err := os.Stat(filepath.Join(vaultDir, "cliimp.db")); !os.IsNotExist(err) {
		t.Fatalf("cliimp.db should not exist after bad key, stat err=%v", err)
	}

	if err := runImportBackup(cfg, bakPath, false, yes, goodPrompt); err != nil {
		t.Fatalf("runImportBackup fresh: %v", err)
	}
	dv, dek, err := vault.Unlock(cfg, "cliimp")
	if err != nil {
		t.Fatalf("Unlock cliimp: %v", err)
	}
	if got, err := dv.Get(dek, "prod", "API_KEY"); err != nil || string(got) != "orig-val" {
		crypto.Zero(dek)
		dv.Close()
		t.Fatalf("imported prod/API_KEY = %q (%v), want orig-val", got, err)
	}
	if err := dv.Set(dek, "prod", "API_KEY", []byte("local")); err != nil {
		crypto.Zero(dek)
		dv.Close()
		t.Fatalf("set local API_KEY: %v", err)
	}
	if err := dv.Set(dek, "prod", "KEEP", []byte("keep-me")); err != nil {
		crypto.Zero(dek)
		dv.Close()
		t.Fatalf("set local KEEP: %v", err)
	}
	crypto.Zero(dek)
	dv.Close()

	if err := runImportBackup(cfg, bakPath, false, yes, goodPrompt); err == nil {
		t.Fatal("runImportBackup existing without force: expected error, got nil")
	}
	if err := runImportBackup(cfg, bakPath, true, yes, goodPrompt); err != nil {
		t.Fatalf("runImportBackup overwrite: %v", err)
	}
	dv, dek, err = vault.Unlock(cfg, "cliimp")
	if err != nil {
		t.Fatalf("Unlock cliimp after overwrite: %v", err)
	}
	defer func() {
		crypto.Zero(dek)
		dv.Close()
	}()
	if got, err := dv.Get(dek, "prod", "API_KEY"); err != nil || string(got) != "orig-val" {
		t.Fatalf("overwritten prod/API_KEY = %q (%v), want orig-val", got, err)
	}
	if got, err := dv.Get(dek, "prod", "KEEP"); err != nil || string(got) != "keep-me" {
		t.Fatalf("preserved prod/KEEP = %q (%v), want keep-me", got, err)
	}
}
