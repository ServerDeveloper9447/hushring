package crypto

import (
	"crypto/rand"
	"errors"
	"fmt"

	"golang.org/x/crypto/chacha20poly1305"
)

func Encrypt(dek, plaintext []byte) ([]byte, []byte, error) {
	chchpoly, err := chacha20poly1305.NewX(dek)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid DEK: %w", err)
	}
	nonce := make([]byte, chchpoly.NonceSize(), chchpoly.NonceSize()+len(plaintext)+chchpoly.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, fmt.Errorf("generate nonce: %w", err)
	}
	sealed := chchpoly.Seal(nil, nonce, plaintext, nil)
	return sealed, nonce, nil
}

func Decrypt(dek, ciphertext, nonce []byte) ([]byte, error) {
	// i swear to god this the first time im seeing this "AEAD"
	// tf is autheticated encryption with associated data
	aead, err := chacha20poly1305.NewX(dek)
	if err != nil {
		return nil, fmt.Errorf("invalid DEK: %w", err)
	}
	if len(nonce) != aead.NonceSize() {
		return nil, errors.New("invalid nonce length")
	}
	pt, err := aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, fmt.Errorf("decrypt failed: %w", err)
	}
	return pt, nil
}
