package unlock

import (
	"fmt"
	"os"

	"golang.org/x/term"
)

func PromptPass(prompt string) (b []byte, err error) {
	fmt.Fprint(os.Stderr, prompt)
	b, err = term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	return
}
