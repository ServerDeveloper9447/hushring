//go:build windows

package protocol

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const protocolKeyPath = `Software\Classes\` + Scheme

func Register(path string) error {
	if path == "" {
		return errors.New("path cannot be empty")
	}
	if strings.ContainsAny(path, "\r\n\"") {
		return errors.New("path contains invalid characters")
	}
	absp, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, protocolKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.SetStringValue("", "URL:HushRing Protocol"); err != nil {
		return err
	}
	if err := k.SetStringValue("URL Protocol", ""); err != nil {
		return err
	}
	cmd := protocolKeyPath + `\shell\open\command`
	cmdkey, _, err := registry.CreateKey(registry.CURRENT_USER, cmd, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer cmdkey.Close()
	comm := fmt.Sprintf(`"%s" open --pause-on-error "%%1"`, absp)
	return cmdkey.SetStringValue("", comm)
}

func Unregister() error {
	subkeys := []string{
		protocolKeyPath + `\shell\open\command`,
		protocolKeyPath + `\shell\open`,
		protocolKeyPath + `\shell`,
		protocolKeyPath,
	}
	for _, v := range subkeys {
		if err := registry.DeleteKey(registry.CURRENT_USER, v); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
	}
	return nil
}
