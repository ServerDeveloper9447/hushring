package apply

import (
	"errors"
	"github.com/ServerDeveloper9447/hushring/internal/crypto"
	"github.com/ServerDeveloper9447/hushring/internal/vault"
	"strings"
	"testing"
)

func newApplyTestVault(t *testing.T) (*vault.Vault, []byte) {
	t.Helper()
	daily := []byte("daily-key")
	recovery := []byte("recovery-key")
	v, _, err := vault.Init(t.TempDir(), "applytest", daily, recovery)
	if err != nil {
		t.Fatalf("vault.Init: %v", err)
	}
	t.Cleanup(func() { v.Close() })

	slot, err := v.GetSlot(crypto.DailySlot)
	if err != nil {
		t.Fatalf("GetSlot: %v", err)
	}
	dek, err := crypto.UnwrapDEK(slot, daily)
	if err != nil {
		t.Fatalf("UnwrapDEK: %v", err)
	}
	t.Cleanup(func() { crypto.Zero(dek) })
	return v, dek
}

func TestExecute(t *testing.T) {
	v, dek := newApplyTestVault(t)

	if err := v.Add(dek, "prod", "UPD", []byte("old")); err != nil {
		t.Fatalf("seed UPD: %v", err)
	}
	if err := v.Add(dek, "prod", "DEL", []byte("gone")); err != nil {
		t.Fatalf("seed DEL: %v", err)
	}

	if _, err := Execute(v, dek, "../prod", nil); err == nil {
		t.Fatal("invalid env: expected error, got nil")
	}
	res, err := Execute(v, dek, "prod", nil)
	if err != nil || res != (Result{}) {
		t.Fatalf("empty directives: got (%+v, %v), want zero Result and nil", res, err)
	}
	if _, err := Execute(v, dek, "prod", []Directive{{Command: ADD, Key: "../bad", Value: "x"}}); err == nil {
		t.Fatal("invalid key: expected error, got nil")
	}
	if _, err := Execute(v, dek, "prod", []Directive{{Command: HvCommand(99), Key: "K", Value: "x"}}); err == nil {
		t.Fatal("unknown command: expected error, got nil")
	}

	dirs := []Directive{
		{Command: ADD, Key: "NEW", Value: "1"},
		{Command: UPDATE, Key: "UPD", Value: "new"},
		{Command: SET, Key: "FLAG", Value: "true"},
		{Command: DELETE, Key: "DEL"},
	}
	res, err = Execute(v, dek, "prod", dirs)
	if err != nil {
		t.Fatalf("Execute batch: %v", err)
	}
	want := Result{Added: 1, Updated: 1, Set: 1, Deleted: 1}
	if res != want {
		t.Fatalf("Result = %+v, want %+v", res, want)
	}

	if got, err := v.Get(dek, "prod", "NEW"); err != nil || string(got) != "1" {
		t.Fatalf("NEW = %q (%v), want %q", got, err, "1")
	}
	if got, err := v.Get(dek, "prod", "UPD"); err != nil || string(got) != "new" {
		t.Fatalf("UPD = %q (%v), want %q", got, err, "new")
	}
	if got, err := v.Get(dek, "prod", "FLAG"); err != nil || string(got) != "true" {
		t.Fatalf("FLAG = %q (%v), want %q", got, err, "true")
	}
	if _, err := v.Get(dek, "prod", "DEL"); !errors.Is(err, vault.ErrKeyNotFound) {
		t.Fatalf("DEL should be deleted, got %v", err)
	}

	// Failing second directive must roll back the first.
	res, err = Execute(v, dek, "prod", []Directive{
		{Command: ADD, Key: "TEMP", Value: "x"},
		{Command: ADD, Key: "NEW", Value: "dup"},
	})
	if !errors.Is(err, vault.ErrKeyExists) || !strings.Contains(err.Error(), "directive 2 (NEW)") {
		t.Fatalf("rollback error = %v, want directive 2 (NEW) wrapping ErrKeyExists", err)
	}
	if res != (Result{}) {
		t.Fatalf("expected zero Result on error, got %+v", res)
	}
	if _, err := v.Get(dek, "prod", "TEMP"); !errors.Is(err, vault.ErrKeyNotFound) {
		t.Fatalf("TEMP should be rolled back, got %v", err)
	}
}
