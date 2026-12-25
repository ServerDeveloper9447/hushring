package unlock

import (
	"bytes"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestKeyringRoundTrip(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockRestore)

	raw := []byte{0x00, 0x01, 0xfe, 0xff, 'k', 'e', 'y'}
	if err := Set("default", raw); err != nil {
		t.Fatalf("Set: %v", err)
	}

	stored, err := keyring.Get(service, "default")
	if err != nil {
		t.Fatalf("keyring.Get: %v", err)
	}
	if _, err := base64.StdEncoding.DecodeString(stored); err != nil {
		t.Fatalf("expected base64-encoded value in keyring, got %q: %v", stored, err)
	}

	got, err := Get("default")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !bytes.Equal(got, raw) {
		t.Fatalf("got %x, want %x", got, raw)
	}

	updated := []byte("new-master-key")
	if err := Set("default", updated); err != nil {
		t.Fatalf("Set overwrite: %v", err)
	}
	got, err = Get("default")
	if err != nil {
		t.Fatalf("Get after overwrite: %v", err)
	}
	if !bytes.Equal(got, updated) {
		t.Fatalf("got %q, want %q", got, updated)
	}
}

func TestKeyringGetAndSetErrors(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockRestore)

	if _, err := Get("missing"); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatalf("Get missing: got %v, want ErrNotFound", err)
	}

	if err := keyring.Set(service, "corrupt", "!!!not-base64!!!"); err != nil {
		t.Fatalf("keyring.Set: %v", err)
	}
	if _, err := Get("corrupt"); err == nil {
		t.Fatal("Get corrupt base64: expected error, got nil")
	}

	backendErr := errors.New("backend unavailable")
	keyring.MockInitWithError(backendErr)

	if _, err := Get("default"); !errors.Is(err, backendErr) {
		t.Fatalf("Get backend error: got %v, want %v", err, backendErr)
	}
	if err := Set("default", []byte("key")); !errors.Is(err, backendErr) {
		t.Fatalf("Set backend error: got %v, want %v", err, backendErr)
	}
}

func TestKeyringDelete(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockRestore)

	if err := Set("proj", []byte("secret")); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := Delete("proj"); err != nil {
		t.Fatalf("Delete existing: %v", err)
	}
	if _, err := Get("proj"); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatalf("Get after Delete: got %v, want ErrNotFound", err)
	}

	if err := Delete("proj"); err != nil {
		t.Fatalf("Delete missing: expected nil, got %v", err)
	}

	backendErr := errors.New("delete failed")
	keyring.MockInitWithError(backendErr)

	if err := Delete("proj"); !errors.Is(err, backendErr) {
		t.Fatalf("Delete backend error: got %v, want %v", err, backendErr)
	}
}

func TestKeyringAvailable(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockRestore)

	if !Available() {
		t.Fatal("Available with empty mock store: got false, want true")
	}

	if err := keyring.Set(service, "__hushring_probe__", "ok"); err != nil {
		t.Fatalf("keyring.Set probe: %v", err)
	}
	if !Available() {
		t.Fatal("Available with probe entry present: got false, want true")
	}

	keyring.MockInitWithError(errors.New("dbus unavailable"))
	if Available() {
		t.Fatal("Available with backend error: got true, want false")
	}
}
