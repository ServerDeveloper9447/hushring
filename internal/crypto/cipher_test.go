package crypto

import (
	"bytes"
	"testing"

	"golang.org/x/crypto/chacha20poly1305"
)

func testDEK(fill byte) []byte {
	k := make([]byte, chacha20poly1305.KeySize)
	for i := range k {
		k[i] = fill + byte(i)
	}
	return k
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	dek := testDEK(1)
	for _, pt := range [][]byte{
		[]byte("super-secret-value"),
		[]byte(""),
	} {
		ct, nonce, err := Encrypt(dek, pt)
		if err != nil {
			t.Fatalf("Encrypt: %v", err)
		}
		if len(nonce) != chacha20poly1305.NonceSizeX {
			t.Fatalf("nonce len = %d, want %d", len(nonce), chacha20poly1305.NonceSizeX)
		}
		got, err := Decrypt(dek, ct, nonce)
		if err != nil {
			t.Fatalf("Decrypt: %v", err)
		}
		if !bytes.Equal(got, pt) {
			t.Fatalf("got %q, want %q", got, pt)
		}
	}
}

func TestEncryptUsesFreshNonce(t *testing.T) {
	dek := testDEK(2)
	pt := []byte("same-input")

	ct1, n1, err := Encrypt(dek, pt)
	if err != nil {
		t.Fatalf("first Encrypt: %v", err)
	}
	ct2, n2, err := Encrypt(dek, pt)
	if err != nil {
		t.Fatalf("second Encrypt: %v", err)
	}
	if bytes.Equal(n1, n2) {
		t.Fatal("expected distinct nonces")
	}
	if bytes.Equal(ct1, ct2) {
		t.Fatal("expected distinct ciphertexts")
	}
}

func TestEncryptDecryptRejectsBadInputs(t *testing.T) {
	dek := testDEK(3)
	ct, nonce, err := Encrypt(dek, []byte("secret"))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	if _, _, err := Encrypt([]byte("short"), []byte("secret")); err == nil {
		t.Fatal("Encrypt accepted short DEK")
	}
	if _, err := Decrypt([]byte("short"), ct, nonce); err == nil {
		t.Fatal("Decrypt accepted short DEK")
	}
	if _, err := Decrypt(dek, ct, nonce[:10]); err == nil {
		t.Fatal("Decrypt accepted short nonce")
	}
	if _, err := Decrypt(testDEK(9), ct, nonce); err == nil {
		t.Fatal("Decrypt succeeded with wrong DEK")
	}

	badCT := bytes.Clone(ct)
	badCT[0] ^= 0xff
	if _, err := Decrypt(dek, badCT, nonce); err == nil {
		t.Fatal("Decrypt succeeded with tampered ciphertext")
	}

	badNonce := bytes.Clone(nonce)
	badNonce[0] ^= 0xff
	if _, err := Decrypt(dek, ct, badNonce); err == nil {
		t.Fatal("Decrypt succeeded with tampered nonce")
	}
}
