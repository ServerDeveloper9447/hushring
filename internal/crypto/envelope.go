package crypto

import (
	"crypto/rand"
	"encoding/base32"
	"errors"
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

func WrapDEK(name SlotType, dek, passphrase []byte, params ArgonParams) (KeySlot, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return KeySlot{}, err
	}
	kek := DeriveKEK(passphrase, salt, params)
	defer Zero(kek)

	w, nonce, err := Encrypt(kek, dek, []byte(name))
	if err != nil {
		return KeySlot{}, err
	}
	return KeySlot{
		Name:       name,
		WrappedDEK: w,
		Nonce:      nonce,
		Salt:       salt,
		Params:     params,
	}, nil
}

var ErrArgon2InvalidParams = errors.New("invalid argon2 params")

func validateParams(p ArgonParams, salt []byte) error {
	if p.Time < 1 || p.Time > 4 {
		return ErrArgon2InvalidParams
	}
	if p.Memory < 8*1024 || p.Memory > 2097152 {
		return ErrArgon2InvalidParams
	}
	if p.Threads < 1 || p.Threads > 4 {
		return ErrArgon2InvalidParams
	}
	if p.KeyLen != 32 {
		return ErrArgon2InvalidParams
	}
	if len(salt) < 16 || len(salt) > 32 {
		return ErrArgon2InvalidParams
	}
	return nil
}

func UnwrapDEK(slot KeySlot, passphrase []byte) ([]byte, error) {
	if err := validateParams(slot.Params, slot.Salt); err != nil {
		return nil, err
	}
	kek := DeriveKEK(passphrase, slot.Salt, slot.Params)
	defer Zero(kek)
	return Decrypt(kek, slot.WrappedDEK, slot.Nonce, []byte(slot.Name))
}
