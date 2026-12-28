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
	plain, err := escDeskExec("/home/duck/.local/bin/hushring")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if plain != "/home/duck/.local/bin/hushring" {
		t.Fatalf("plain path: got %s, want unquoted path", plain)
	}
	if got, err := escDeskExec("/home/duck/bin/app%1"); err != nil || got != "/home/duck/bin/app%%1" {
		t.Fatalf("plain path with %%: got %q (%v), want /home/duck/bin/app%%%%1", got, err)
	}
	if _, err := escDeskExec("/bad\npath"); err == nil {
		t.Fatal("expected newline error, got nil")
	}
}
