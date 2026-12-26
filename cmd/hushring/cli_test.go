package main

import (
	"bytes"
	"encoding/json"
	"errors"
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
		if strings.HasPrefix(kv, "HR_TEST_") {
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

	cfgBytes, err := json.Marshal(map[string]any{
		"unlock_mode":    "env",
		"master_key_env": "HUSHRING_MASTER_KEY",
		"default_env":    "dev",
		"fail_closed":    true,
		"vault_dir":      vaultDir,
	})
	if err != nil {
		t.Fatalf("marshal cfg: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cfgHome, "hushring", "config.json"), cfgBytes, 0o600); err != nil {
		t.Fatalf("write config.json: %v", err)
	}

	env := append(os.Environ(),
		"XDG_CONFIG_HOME="+cfgHome,
		"APPDATA="+cfgHome,
		"XDG_DATA_HOME="+dataHome,
		"HUSHRING_MASTER_KEY=test-master-key",
	)

	// init creates the vault once and prints a recovery key only on creation.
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

	// add, duplicate add, update, set, list (never prints secret values).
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

	// apply from stdin and from file with --delete.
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

	// import rejects unescaped hush:// refs and imports clean .env files.
	badEnv := filepath.Join(tmp, "bad.env")
	if err := os.WriteFile(badEnv, []byte("A=hush://demo/prod/NEW\n"), 0o600); err != nil {
		t.Fatalf("write bad.env: %v", err)
	}
	if _, _, err := runCLI(t, bin, env, "y\n", "import", "demo", "dev", badEnv); err == nil {
		t.Fatal("import with hush:// ref: expected error, got nil")
	}
	goodEnv := filepath.Join(tmp, "good.env")
	if err := os.WriteFile(goodEnv, []byte("PLAIN=hello\nESC=\\hush://literal\n"), 0o600); err != nil {
		t.Fatalf("write good.env: %v", err)
	}
	if _, stderr, err := runCLI(t, bin, env, "y\n", "import", "demo", "dev", goodEnv); err != nil {
		t.Fatalf("import good.env: %v\nstderr: %s", err, stderr)
	}

	// delete removes an existing key and fails on the second attempt.
	if _, stderr, err := runCLI(t, bin, env, "", "delete", "demo", "prod", "NEW"); err != nil {
		t.Fatalf("delete: %v\nstderr: %s", err, stderr)
	}
	if _, _, err := runCLI(t, bin, env, "", "delete", "demo", "prod", "NEW"); err == nil {
		t.Fatal("second delete: expected error, got nil")
	}

	// run injects resolved secrets + unescaped literal values and forwards exit codes.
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

	// Exit code forwarding.
	exitEnv := append(slices.Clone(env), "HUSHRING_EXIT_CODE=42")
	_, _, err = runCLI(t, bin, exitEnv, "", "run", "--env", runEnvFile, "--", testBin, "-test.run=TestHelperProcess")
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 42 {
		t.Fatalf("run exit 42: got %v, want exit code 42", err)
	}

	// fail_closed rejects missing hush:// references.
	missingRefEnv := filepath.Join(tmp, "missing.env")
	if err := os.WriteFile(missingRefEnv, []byte("HR_TEST_NOPE=hush://demo/prod/NOPE\n"), 0o600); err != nil {
		t.Fatalf("write missing.env: %v", err)
	}
	if _, _, err := runCLI(t, bin, env, "", "run", "--env", missingRefEnv, "--", testBin, "-test.run=TestHelperProcess"); err == nil {
		t.Fatal("run with missing ref (fail_closed=true): expected error, got nil")
	}

	// @env placeholder uses --target when passed, cfg.DefaultEnv ("dev") otherwise,
	// and never alters pinned refs.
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

	// Passing --target when no entry uses @env prints a warning on stdout.
	out, stderr, err = runCLI(t, bin, env, "", "run", "--env", runEnvFile, "--target", "dev", "--", testBin, "-test.run=TestHelperProcess")
	if err != nil {
		t.Fatalf("run unused --target: %v\nstdout: %s\nstderr: %s", err, out, stderr)
	}
	if !strings.Contains(out, "no entry uses @env") {
		t.Fatalf("expected unused --target warning in stdout, got:\n%s", out)
	}

	// delete-env aborts on "n", removes only target env on "y", and preserves prod.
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
	out, stderr, err = runCLI(t, bin, env, "", "list", "demo")
	if err != nil {
		t.Fatalf("list after delete-env: %v\nstderr: %s", err, stderr)
	}
	if strings.Contains(out, "demo/dev") || !strings.Contains(out, "EXTRA") {
		t.Fatalf("expected dev removed and prod EXTRA preserved:\n%s", out)
	}

	// delete-project aborts on "n", deletes the vault file on "y", and errors when missing.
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
