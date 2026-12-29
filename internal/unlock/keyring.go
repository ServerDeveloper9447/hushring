package unlock

import (
	"encoding/base64"
	"errors"
	"github.com/ServerDeveloper9447/hushring/internal/config"

	"github.com/zalando/go-keyring"
)

var service = config.AppName

func Get(account string) ([]byte, error) {
	secret, err := keyring.Get(service, account)
	if err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(secret)
}

func Set(account string, key []byte) error {
	return keyring.Set(service, account, base64.StdEncoding.EncodeToString(key))
}

func Delete(account string) error {
	err := keyring.Delete(service, account)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}

func Available() bool {
	_, err := keyring.Get(service, "__hushring_probe__")
	return err == nil || errors.Is(err, keyring.ErrNotFound)
}
