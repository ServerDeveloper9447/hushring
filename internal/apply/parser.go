package apply

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/ServerDeveloper9447/hushring/internal/config"
	"github.com/ServerDeveloper9447/hushring/internal/envfile"
)

type HvCommand int

const (
	ADD HvCommand = iota
	UPDATE
	SET
	DELETE
)

type Directive struct {
	Command HvCommand
	Key     string
	Value   string
}

func ParseFile(path string) ([]Directive, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseReader(f)
}

func ParseReader(r io.Reader) ([]Directive, error) {
	scn := bufio.NewScanner(r)
	scn.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var dirs []Directive
	for lineNum := 1; scn.Scan(); lineNum++ {
		line := strings.TrimSpace(scn.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		dir, err := parseLine(line)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNum, err)
		}
		dirs = append(dirs, dir)
	}
	return dirs, scn.Err()
}

func parseLine(line string) (Directive, error) {
	i := strings.IndexAny(line, " \t")
	if i == -1 {
		return Directive{}, fmt.Errorf("invalid line %q", line)
	}
	op, rest := strings.ToUpper(line[:i]), strings.TrimLeft(line[i:], " \t")

	var cmd HvCommand
	switch op {
	case "ADD":
		cmd = ADD
	case "UPDATE":
		cmd = UPDATE
	case "SET":
		cmd = SET
	case "DELETE":
		cmd = DELETE
	default:
		return Directive{}, fmt.Errorf("invalid directive %q", line[:i])
	}

	key, rest, err := cutQuoted(rest)
	if err != nil {
		return Directive{}, fmt.Errorf("key: %w", err)
	}
	if err := config.ValidateName(key); err != nil {
		return Directive{}, fmt.Errorf("invalid key %q: %w", key, err)
	}
	if cmd == DELETE {
		return Directive{Command: cmd, Key: key}, nil
	}

	rest = strings.TrimLeft(rest, " \t")
	val, rest, err := cutQuoted(rest)
	if err != nil {
		return Directive{}, fmt.Errorf("value: %w", err)
	}
	rest = strings.TrimSpace(rest)
	if rest != "" && rest[0] != '#' {
		return Directive{}, fmt.Errorf("unexpected trailing text %q", rest)
	}
	if len(val) == 0 {
		return Directive{}, errors.New("empty secrets not allowed")
	}
	clean, err := envfile.CheckValue([]byte(val))
	if err != nil {
		return Directive{}, err
	}
	return Directive{Command: cmd, Key: key, Value: string(clean)}, nil
}

func cutQuoted(s string) (val, rest string, err error) {
	if s == "" || s[0] != '"' {
		return "", "", fmt.Errorf("expected quoted string")
	}
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && (s[i+1] == '"' || s[i+1] == '\\') {
			i++
			b.WriteByte(s[i])
			continue
		}
		if s[i] == '"' {
			return b.String(), s[i+1:], nil
		}
		b.WriteByte(s[i])
	}
	return "", "", fmt.Errorf("unclosed quote")
}
