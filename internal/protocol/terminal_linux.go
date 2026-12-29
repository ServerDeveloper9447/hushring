//go:build linux

package protocol

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

var ErrNoTerminal = errors.New("no supported terminal found (set $TERMINAL)")

type termF struct {
	bin   string
	flags []string
}

var terms = []termF{
	{bin: "xdg-terminal-exec", flags: nil},
	{bin: "x-terminal-emulator", flags: []string{"-e"}},
	{bin: "kitty", flags: []string{"-e"}},
	{bin: "ghostty", flags: []string{"-e"}},
	{bin: "wezterm", flags: []string{"start", "--"}},
	{bin: "alacritty", flags: []string{"-e"}},
	{bin: "foot", flags: []string{"-e"}},
	{bin: "konsole", flags: []string{"-e"}},
	{bin: "xfce4-terminal", flags: []string{"-x"}},
	{bin: "gnome-terminal", flags: []string{"--"}},
	{bin: "tilix", flags: []string{"-e"}},
	{bin: "terminator", flags: []string{"-e"}},
	{bin: "mate-terminal", flags: []string{"-e"}},
	{bin: "lxterminal", flags: []string{"-e"}},
	{bin: "urxvt", flags: []string{"-e"}},
	{bin: "rxvt", flags: []string{"-e"}},
	{bin: "st", flags: []string{"-e"}},
	{bin: "xterm", flags: []string{"-e"}},
}

func termFlag(bin string) []string {
	b := filepath.Base(bin)
	for _, t := range terms {
		if t.bin == b {
			return t.flags
		}
	}
	return []string{"-e"}
}

func parseTerm(s string) (termF, bool) {
	fs := strings.Fields(s)
	if len(fs) == 0 {
		return termF{}, false
	}
	p, err := exec.LookPath(fs[0])
	if err != nil {
		return termF{}, false
	}
	f := fs[1:]
	tf := termFlag(p)
	if len(f) == 0 {
		f = tf
	} else if len(tf) > 0 {
		last := f[len(f)-1]
		if last != "-e" && last != "-x" && last != "--" {
			if len(tf) > 1 && slices.Contains(f, tf[0]) {
				f = append(f, tf[len(tf)-1])
			} else {
				f = append(f, tf...)
			}
		}
	}
	return termF{bin: p, flags: f}, true
}

func ppidOf(pid int) (int, error) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0, err
	}
	// fields after last ')' are: state ppid ...
	i := strings.LastIndexByte(string(b), ')')
	if i == -1 {
		return 0, errors.New("bad /proc stat")
	}
	fs := strings.Fields(string(b[i+1:]))
	if len(fs) < 2 {
		return 0, errors.New("bad /proc stat")
	}
	return strconv.Atoi(fs[1])
}

func parentTerm() (termF, bool) {
	pid := os.Getppid()
	for range 16 {
		if pid <= 1 {
			return termF{}, false
		}
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
		if err == nil {
			n := strings.TrimSpace(string(b))
			for _, t := range terms {
				if t.bin[:min(len(t.bin), 15)] == n {
					if p, err := exec.LookPath(t.bin); err == nil {
						return termF{bin: p, flags: t.flags}, true
					}
				}
			}
		}
		ppid, err := ppidOf(pid)
		if err != nil || ppid == pid {
			return termF{}, false
		}
		pid = ppid
	}
	return termF{}, false
}

func resolveTerm(cfgTerm string) (termF, error) {
	for _, s := range []string{cfgTerm, os.Getenv("TERMINAL")} {
		if t, ok := parseTerm(s); ok {
			return t, nil
		}
	}
	if t, ok := parentTerm(); ok {
		return t, nil
	}
	for _, t := range terms {
		if p, err := exec.LookPath(t.bin); err == nil {
			return termF{bin: p, flags: t.flags}, nil
		}
	}
	return termF{}, ErrNoTerminal
}

func LaunchInTerminal(cfgTerm string, args ...string) (bool, error) {
	if os.Getenv("HUSHRING_IN_TERM") == "1" {
		return false, errors.New("no terminal available")
	}
	exe, err := os.Executable()
	if err != nil {
		return false, err
	}
	t, err := resolveTerm(cfgTerm)
	if err != nil {
		if ns, err := exec.LookPath("notify-send"); err == nil {
			_ = exec.Command(ns, "HushRing", "No terminal found. Set $TERMINAL or run from a terminal.").Start()
		}
		return false, err
	}
	a := make([]string, 0, len(t.flags)+1+len(args))
	a = append(a, t.flags...)
	a = append(a, exe)
	a = append(a, args...)
	cmd := exec.Command(t.bin, a...)
	cmd.Env = append(os.Environ(), "HUSHRING_IN_TERM=1")
	if err := cmd.Start(); err != nil {
		return false, err
	}
	return true, nil
}
