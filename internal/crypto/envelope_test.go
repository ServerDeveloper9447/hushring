package crypto

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

var fastArgon = ArgonParams{
	Time:    1,
	Memory:  8 * 1024,
	Threads: 1,
	KeyLen:  32,
}

func TestGenerateDEK(t *testing.T) {
	a, err := GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK: %v", err)
	}
	b, err := GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK: %v", err)
	}
	if len(a) != 32 {
		t.Fatalf("DEK len = %d, want 32", len(a))
	}
	if bytes.Equal(a, b) {
		t.Fatal("expected distinct DEKs")
	}
}

func TestGenerateRecoveryKey(t *testing.T) {
	k1, err := GenerateRecoveryKey()
	if err != nil {
		t.Fatalf("GenerateRecoveryKey: %v", err)
	}
	k2, err := GenerateRecoveryKey()
	if err != nil {
		t.Fatalf("GenerateRecoveryKey: %v", err)
	}
	if k1 == k2 {
		t.Fatal("expected distinct recovery keys")
	}
	if strings.Contains(k1, "=") {
		t.Fatalf("unexpected padding in %q", k1)
	}
	parts := strings.Split(k1, "-")
	if len(parts) != 9 {
		t.Fatalf("got %d groups in %q, want 9", len(parts), k1)
	}
	for i := range 8 {
		if len(parts[i]) != 6 {
			t.Fatalf("group %d len = %d in %q, want 6", i, len(parts[i]), k1)
		}
	}
	if len(parts[8]) != 4 {
		t.Fatalf("last group len = %d in %q, want 4", len(parts[8]), k1)
	}
}

func TestWrapUnwrapDEK(t *testing.T) {
	dek, err := GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK: %v", err)
	}
	pass := []byte("daily-passphrase")

	slot, err := WrapDEK(DailySlot, dek, pass, fastArgon)
	if err != nil {
		t.Fatalf("WrapDEK: %v", err)
	}
	if slot.Name != DailySlot {
		t.Fatalf("slot name = %q, want %q", slot.Name, DailySlot)
	}
	if len(slot.Salt) != 16 {
		t.Fatalf("salt len = %d, want 16", len(slot.Salt))
	}
	if len(slot.Nonce) != 24 {
		t.Fatalf("nonce len = %d, want 24", len(slot.Nonce))
	}
	if slot.Params != fastArgon {
		t.Fatalf("params = %+v, want %+v", slot.Params, fastArgon)
	}

	got, err := UnwrapDEK(slot, pass)
	if err != nil {
		t.Fatalf("UnwrapDEK: %v", err)
	}
	if !bytes.Equal(got, dek) {
		t.Fatal("unwrapped DEK does not match original")
	}

	if _, err := UnwrapDEK(slot, []byte("wrong-pass")); err == nil {
		t.Fatal("expected error with wrong passphrase")
	}

	bad := slot
	bad.WrappedDEK = bytes.Clone(slot.WrappedDEK)
	bad.WrappedDEK[0] ^= 0xff
	if _, err := UnwrapDEK(bad, pass); err == nil {
		t.Fatal("expected error with tampered wrapped DEK")
	}

	badName := slot
	badName.Name = RecoverySlot
	if _, err := UnwrapDEK(badName, pass); err == nil {
		t.Fatal("expected error with mismatched slot name (AAD)")
	}

	for _, tc := range []struct {
		name   string
		mutate func(*KeySlot)
	}{
		{"zero time", func(s *KeySlot) { s.Params.Time = 0 }},
		{"huge memory", func(s *KeySlot) { s.Params.Memory = ^uint32(0) }},
		{"zero threads", func(s *KeySlot) { s.Params.Threads = 0 }},
		{"bad key len", func(s *KeySlot) { s.Params.KeyLen = 16 }},
		{"short salt", func(s *KeySlot) { s.Salt = s.Salt[:8] }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			badParams := slot
			tc.mutate(&badParams)
			if _, err := UnwrapDEK(badParams, pass); !errors.Is(err, ErrArgon2InvalidParams) {
				t.Fatalf("got %v, want ErrArgon2InvalidParams", err)
			}
		})
	}

	slot2, err := WrapDEK(DailySlot, dek, pass, fastArgon)
	if err != nil {
		t.Fatalf("second WrapDEK: %v", err)
	}
	if bytes.Equal(slot.Salt, slot2.Salt) || bytes.Equal(slot.Nonce, slot2.Nonce) {
		t.Fatal("expected fresh salt and nonce on each wrap")
	}
}

func TestDualSlots(t *testing.T) {
	dek, err := GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK: %v", err)
	}
	dailyPass := []byte("daily-key")
	recKey, err := GenerateRecoveryKey()
	if err != nil {
		t.Fatalf("GenerateRecoveryKey: %v", err)
	}

	dailySlot, err := WrapDEK(DailySlot, dek, dailyPass, fastArgon)
	if err != nil {
		t.Fatalf("wrap daily: %v", err)
	}
	recSlot, err := WrapDEK(RecoverySlot, dek, []byte(recKey), fastArgon)
	if err != nil {
		t.Fatalf("wrap recovery: %v", err)
	}

	d1, err := UnwrapDEK(dailySlot, dailyPass)
	if err != nil {
		t.Fatalf("unwrap daily: %v", err)
	}
	d2, err := UnwrapDEK(recSlot, []byte(recKey))
	if err != nil {
		t.Fatalf("unwrap recovery: %v", err)
	}
	if !bytes.Equal(d1, dek) || !bytes.Equal(d2, dek) {
		t.Fatal("both slots must recover the same DEK")
	}
	if _, err := UnwrapDEK(dailySlot, []byte(recKey)); err == nil {
		t.Fatal("recovery key should not open daily slot")
	}
	if _, err := UnwrapDEK(recSlot, dailyPass); err == nil {
		t.Fatal("daily key should not open recovery slot")
	}
}
