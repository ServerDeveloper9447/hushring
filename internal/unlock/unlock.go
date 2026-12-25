package unlock

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"

	"golang.org/x/term"
)

func PromptPass(prompt string) (b []byte, err error) {
	fmt.Fprint(os.Stderr, prompt)
	b, err = term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	return
}

func ReadKeyfile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	finfo, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if finfo.IsDir() {
		return nil, errors.New("keyfile path cannot be a directory")
	}
	if runtime.GOOS != "windows" {
		if finfo.Mode().Perm() != 0o400 {
			return nil, fmt.Errorf("keyfile %q has mode %04o; expected 0400", path, finfo.Mode().Perm())
		}
	}
	ib, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	key := bytes.TrimRight(ib, "\r\n")
	if len(key) == 0 {
		return nil, errors.New("keyfile is empty")
	}
	return key, nil
}
