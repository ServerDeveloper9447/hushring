package unlock

import (
	"io"
	"os"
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
