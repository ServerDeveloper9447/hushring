//go:build linux

package protocol

import "testing"

func TestEscDeskExec(t *testing.T) {
	got, err := escDeskExec(`/home/o'brien/bin/$app"1%` + "`x`")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := `"/home/o'brien/bin/\$app\"1%%\` + "`x\\" + "`\""
	if got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	if _, err := escDeskExec("/bad\npath"); err == nil {
		t.Fatal("expected newline error, got nil")
	}
}
