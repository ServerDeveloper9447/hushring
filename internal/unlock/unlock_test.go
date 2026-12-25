package unlock

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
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
