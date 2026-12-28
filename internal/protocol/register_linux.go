//go:build linux

package protocol

import (
	"errors"
	"fmt"
	"hushring/v1/internal/config"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func appsDir() (string, error) {
	base, err := config.DataHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "applications"), nil
}

func desktopFilePath() (string, error) {
	base, err := appsDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, config.AppName+".desktop"), nil
}

func escDeskExec(path string) (string, error) {
	// this check took me about 3 nights to figure out
	// add 1 more night
	if strings.ContainsAny(path, "\r\n") {
		return "", errors.New("path must not contain newlines")
	}
	if !strings.ContainsAny(path, " \t\"'\\><~|&;$*?#()`") {
		return strings.ReplaceAll(path, "%", "%%"), nil
	}
	r := strings.NewReplacer(
		`\`, `\\`,
		`"`, `\"`,
		"`", "\\`",
		`$`, `\$`,
		`%`, `%%`,
	)
	return `"` + r.Replace(path) + `"`, nil
}

func runner(cmd string, args ...string) error {
	bin, err := exec.LookPath(cmd)
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil
		}
		return err
	}
	out, err := exec.Command(bin, args...).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return nil
}

func Register(path string) error {
	if path == "" {
		return errors.New("gui path cannot be empty")
	}
	// absp is absolute path. fight me on it.
	absp, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	execArgs, err := escDeskExec(absp)
	if err != nil {
		return err
	}
	p, err := desktopFilePath()
	if err != nil {
		return err
	}
	base := filepath.Dir(p)
	if err := os.MkdirAll(base, 0o755); err != nil {
		return err
	}
	resp := fmt.Sprintf(`[Desktop Entry]
Name=HushRing
Exec=%s open %%u
Type=Application
NoDisplay=true
Terminal=true
MimeType=x-scheme-handler/%s;
`, execArgs, Scheme)
	if err := os.WriteFile(p, []byte(resp), 0o644); err != nil {
		return err
	}
	if err := runner("update-desktop-database", base); err != nil {
		return err
	}
	if err := runner("xdg-mime", "default", config.AppName+".desktop", "x-scheme-handler/"+Scheme); err != nil {
		return err
	}
	return nil
}

func Unregister() error {
	path, err := desktopFilePath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := runner("update-desktop-database", filepath.Dir(path)); err != nil {
		return err
	}
	return nil
}
