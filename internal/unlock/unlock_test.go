package unlock

import (
	"bytes"
	"errors"
	"github.com/ServerDeveloper9447/hushring/internal/config"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestPromptPassWritesToStderrAndRejectsNonTTY(t *testing.T) {
	origStdin := os.Stdin
	origStdout := os.Stdout
	origStderr := os.Stderr

	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatalf("stdin pipe: %v", err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatalf("stderr pipe: %v", err)
	}

	os.Stdin = inR
	os.Stdout = outW
	os.Stderr = errW
	t.Cleanup(func() {
		os.Stdin = origStdin
		os.Stdout = origStdout
		os.Stderr = origStderr
		inR.Close()
		outR.Close()
		errR.Close()
	})

	inW.Close()

	const prompt = "Enter passphrase: "
	_, passErr := PromptPass(prompt)

	outW.Close()
	errW.Close()

	gotOut, err := io.ReadAll(outR)
	if err != nil {
		t.Fatalf("read stdout: %v", err)
	}
	gotErr, err := io.ReadAll(errR)
	if err != nil {
		t.Fatalf("read stderr: %v", err)
	}

	if passErr == nil {
		t.Fatal("PromptPass on non-TTY stdin: expected error, got nil")
	}
	if len(gotOut) != 0 {
		t.Fatalf("expected nothing on stdout, got %q", gotOut)
	}
	wantErr := prompt + "\n"
	if string(gotErr) != wantErr {
		t.Fatalf("stderr: got %q, want %q", gotErr, wantErr)
	}
}

func TestReadKeyfile(t *testing.T) {
	dir := t.TempDir()

	validPath := filepath.Join(dir, "master.key")
	if err := os.WriteFile(validPath, []byte("my secret key\r\n\n"), 0o400); err != nil {
		t.Fatalf("write valid keyfile: %v", err)
	}
	got, err := ReadKeyfile(validPath)
	if err != nil {
		t.Fatalf("ReadKeyfile valid: %v", err)
	}
	want := []byte("my secret key")
	if !bytes.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}

	emptyPath := filepath.Join(dir, "empty.key")
	if err := os.WriteFile(emptyPath, []byte("\r\n\n"), 0o400); err != nil {
		t.Fatalf("write empty keyfile: %v", err)
	}
	if _, err := ReadKeyfile(emptyPath); err == nil {
		t.Fatal("ReadKeyfile empty: expected error, got nil")
	}

	if _, err := ReadKeyfile(dir); err == nil {
		t.Fatal("ReadKeyfile directory: expected error, got nil")
	}

	if _, err := ReadKeyfile(filepath.Join(dir, "missing.key")); err == nil {
		t.Fatal("ReadKeyfile missing: expected error, got nil")
	}

	if runtime.GOOS != "windows" {
		for _, mode := range []os.FileMode{0o644, 0o600} {
			p := filepath.Join(dir, "bad-"+mode.String()+".key")
			if err := os.WriteFile(p, []byte("key"), mode); err != nil {
				t.Fatalf("write %04o keyfile: %v", mode, err)
			}
			_, err := ReadKeyfile(p)
			if err == nil {
				t.Fatalf("ReadKeyfile mode %04o: expected error, got nil", mode)
			}
			if !strings.Contains(err.Error(), "0400") {
				t.Fatalf("ReadKeyfile mode %04o: error %q does not mention 0400", mode, err)
			}
		}
	}
}

func TestResolveKey(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockRestore)

	origStdin := os.Stdin
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatalf("stdin pipe: %v", err)
	}
	inW.Close()
	os.Stdin = inR
	t.Cleanup(func() {
		os.Stdin = origStdin
		inR.Close()
	})

	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("APPDATA", dir)

	kf := filepath.Join(dir, "master.key")
	if err := os.WriteFile(kf, []byte("from-keyfile\n"), 0o400); err != nil {
		t.Fatalf("write keyfile: %v", err)
	}

	const envName = "HUSHRING_TEST_MASTER_KEY"
	t.Setenv(envName, "from-env")

	base := config.Config{
		UnlockMode:   config.UnlockModeAuto,
		KeyfilePath:  kf,
		MasterKeyEnv: envName,
	}

	if _, err := ResolveKey(base, ".."); err == nil {
		t.Fatal("invalid project: expected error, got nil")
	}
	badMode := base
	badMode.UnlockMode = "bogus"
	if _, err := ResolveKey(badMode, "demo"); err == nil {
		t.Fatal("unknown mode: expected error, got nil")
	}

	// Auto order: keyring -> keyfile -> env -> prompt (non-TTY => ErrNoKeySource).
	if err := Set(DefKeyring, []byte("from-keyring")); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, err := ResolveKey(base, "demo")
	if err != nil || string(got) != "from-keyring" {
		t.Fatalf("auto with all 3: got %q (%v), want from-keyring", got, err)
	}

	reqPass := base
	reqPass.RequirePassphrase = true
	if _, err := ResolveKey(reqPass, "demo"); !errors.Is(err, ErrNoKeySource) {
		t.Fatalf("RequirePassphrase non-TTY: got %v, want ErrNoKeySource", err)
	}

	// Corrupt base64 in keyring fails loudly in auto mode.
	if err := keyring.Set(service, DefKeyring, "!!!bad-base64!!!"); err != nil {
		t.Fatalf("keyring.Set corrupt: %v", err)
	}
	if _, err := ResolveKey(base, "demo"); err == nil {
		t.Fatal("auto corrupt keyring: expected error, got nil")
	}

	if err := Delete(DefKeyring); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	got, err = ResolveKey(base, "demo")
	if err != nil || string(got) != "from-keyfile" {
		t.Fatalf("auto without keyring: got %q (%v), want from-keyfile", got, err)
	}

	if runtime.GOOS != "windows" {
		badKF := filepath.Join(dir, "open.key")
		if err := os.WriteFile(badKF, []byte("k"), 0o644); err != nil {
			t.Fatalf("write bad keyfile: %v", err)
		}
		badCfg := base
		badCfg.KeyfilePath = badKF
		if _, err := ResolveKey(badCfg, "demo"); err == nil {
			t.Fatal("auto bad keyfile perms: expected error, got nil")
		}
	}

	noKF := base
	noKF.KeyfilePath = filepath.Join(dir, "missing.key")
	got, err = ResolveKey(noKF, "demo")
	if err != nil || string(got) != "from-env" {
		t.Fatalf("auto with missing keyfile: got %q (%v), want from-env", got, err)
	}

	// Unavailable keyring daemon falls through to env.
	keyring.MockInitWithError(errors.New("dbus unavailable"))
	got, err = ResolveKey(noKF, "demo")
	if err != nil || string(got) != "from-env" {
		t.Fatalf("auto with unavailable keyring: got %q (%v), want from-env", got, err)
	}
	keyring.MockInit()

	t.Setenv(envName, "")
	if _, err := ResolveKey(noKF, "demo"); !errors.Is(err, ErrNoKeySource) {
		t.Fatalf("auto with no sources non-TTY: got %v, want ErrNoKeySource", err)
	}

	// Explicit modes fail closed and do not fall through.
	if err := Set(DefKeyring, []byte("kr-only")); err != nil {
		t.Fatalf("Set kr-only: %v", err)
	}
	t.Setenv(envName, "env-only")

	krCfg := base
	krCfg.UnlockMode = config.UnlockModeKeyring
	if got, err := ResolveKey(krCfg, "demo"); err != nil || string(got) != "kr-only" {
		t.Fatalf("keyring mode: got %q (%v), want kr-only", got, err)
	}
	if err := Delete(DefKeyring); err != nil {
		t.Fatalf("Delete kr-only: %v", err)
	}
	if _, err := ResolveKey(krCfg, "demo"); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatalf("keyring mode missing: got %v, want ErrNotFound", err)
	}

	kfCfg := noKF
	kfCfg.UnlockMode = config.UnlockModeKeyfile
	if _, err := ResolveKey(kfCfg, "demo"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("keyfile mode missing: got %v, want ErrNotExist", err)
	}
	kfCfg.KeyfilePath = kf
	if got, err := ResolveKey(kfCfg, "demo"); err != nil || string(got) != "from-keyfile" {
		t.Fatalf("keyfile mode: got %q (%v), want from-keyfile", got, err)
	}

	envCfg := base
	envCfg.UnlockMode = config.UnlockModeEnv
	if got, err := ResolveKey(envCfg, "demo"); err != nil || string(got) != "env-only" {
		t.Fatalf("env mode: got %q (%v), want env-only", got, err)
	}
	t.Setenv(envName, "")
	if _, err := ResolveKey(envCfg, "demo"); !errors.Is(err, ErrNoKeySource) {
		t.Fatalf("env mode unset: got %v, want ErrNoKeySource", err)
	}

	promptCfg := base
	promptCfg.UnlockMode = config.UnlockModePrompt
	if _, err := ResolveKey(promptCfg, "demo"); !errors.Is(err, ErrNoKeySource) {
		t.Fatalf("prompt mode non-TTY: got %v, want ErrNoKeySource", err)
	}
}
