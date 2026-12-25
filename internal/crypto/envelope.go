package crypto

import (
	"crypto/rand"
	"encoding/base32"
	"strings"

	"golang.org/x/crypto/argon2"
)

type ArgonParams struct {
	Time    uint32
	Memory  uint32
	Threads uint8
	KeyLen  uint32
}

type SlotType string

const (
	DailySlot    SlotType = "daily"
	RecoverySlot SlotType = "recovery"
)

type KeySlot struct {
	Name       SlotType
	WrappedDEK []byte
	Nonce      []byte
	Salt       []byte
	Params     ArgonParams
}

var DefaultArgonParams = ArgonParams{
	Time:    4,
	Memory:  64 * 1024, // 64 mb
	Threads: 4,
	KeyLen:  32,
}

func GenerateDEK() ([]byte, error) {
	b := make([]byte, 32)
	_, err := rand.Read(b)
	if err != nil {
		return nil, err
	}
	return b, nil
}

func GenerateRecoveryKey() (string, error) {
	dek, err := GenerateDEK()
	if err != nil {
		return "", err
	}
	defer Zero(dek)
	b32 := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(dek)
	var out strings.Builder
	for i := 0; i < len(b32); i += 6 {
		if i > 0 {
			out.WriteByte('-')
		}
		out.WriteString(b32[i:min(i+6, len(b32))])
	}
	return out.String(), nil
}

func DeriveKEK(pass, salt []byte, p ArgonParams) []byte {
	return argon2.IDKey(pass, salt, p.Time, p.Memory, p.Threads, p.KeyLen)
}

func WrapDEK(dek, passphrase []byte, params ArgonParams) (KeySlot, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return KeySlot{}, err
	}
	kek := DeriveKEK(passphrase, salt, params)
	defer Zero(kek)

	w, nonce, err := Encrypt(kek, dek)
	if err != nil {
		return KeySlot{}, err
	}
	return KeySlot{
		WrappedDEK: w,
		Nonce:      nonce,
		Salt:       salt,
		Params:     params,
	}, nil
}

func UnwrapDEK(slot KeySlot, passphrase []byte) ([]byte, error) {
	kek := DeriveKEK(passphrase, slot.Salt, slot.Params)
	defer Zero(kek)
	return Decrypt(kek, slot.WrappedDEK, slot.Nonce)
}
