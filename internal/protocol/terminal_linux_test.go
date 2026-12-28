//go:build linux

package protocol

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func makeFakeBin(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write fake %s: %v", name, err)
	}
	return p
}

func TestPPIDOf(t *testing.T) {
	ppid, err := ppidOf(os.Getpid())
	if err != nil {
		t.Fatalf("ppidOf: %v", err)
	}
	if ppid != os.Getppid() {
		t.Fatalf("got %d, want %d", ppid, os.Getppid())
	}
}

func TestParseTermAndResolve(t *testing.T) {
	dir := t.TempDir()
	kitty := makeFakeBin(t, dir, "kitty")
	wezterm := makeFakeBin(t, dir, "wezterm")
	xdgTerm := makeFakeBin(t, dir, "xdg-terminal-exec")
	t.Setenv("PATH", dir)

	cases := []struct {
		in   string
		ok   bool
		bin  string
		flag []string
	}{
		{in: "", ok: false},
		{in: "missing-term", ok: false},
		{in: "kitty", ok: true, bin: kitty, flag: []string{"-e"}},
		{in: "kitty --class hushring", ok: true, bin: kitty, flag: []string{"--class", "hushring", "-e"}},
		{in: "kitty --class hushring -e", ok: true, bin: kitty, flag: []string{"--class", "hushring", "-e"}},
		{in: "wezterm start", ok: true, bin: wezterm, flag: []string{"start", "--"}},
		{in: "wezterm start --class hr", ok: true, bin: wezterm, flag: []string{"start", "--class", "hr", "--"}},
		{in: "wezterm --config x=1", ok: true, bin: wezterm, flag: []string{"--config", "x=1", "start", "--"}},
		{in: "xdg-terminal-exec --app-id=hr", ok: true, bin: xdgTerm, flag: []string{"--app-id=hr"}},
	}
	for _, tc := range cases {
		got, ok := parseTerm(tc.in)
		if ok != tc.ok {
			t.Fatalf("parseTerm(%q): ok=%v, want %v", tc.in, ok, tc.ok)
		}
		if !ok {
			continue
		}
		if got.bin != tc.bin || !slices.Equal(got.flags, tc.flag) {
			t.Fatalf("parseTerm(%q): got (%q, %v), want (%q, %v)", tc.in, got.bin, got.flags, tc.bin, tc.flag)
		}
	}

	t.Setenv("TERMINAL", "kitty --class hushring")
	got, err := resolveTerm("")
	if err != nil || got.bin != kitty || !slices.Equal(got.flags, []string{"--class", "hushring", "-e"}) {
		t.Fatalf("resolveTerm: got (%+v, %v)", got, err)
	}
}
