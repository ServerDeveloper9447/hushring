package envfile

import (
	"bufio"
	"fmt"
	"hushring/v1/internal/protocol"
	"io"
	"os"
	"strings"
)

type Entry struct {
	Name      string
	Raw       string
	IsRef     bool
	IsEscaped bool
	Ref       protocol.Target
	Line      int
}

func ParseFile(path string) ([]Entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseReader(f)
}

func unquoteOuter(s string) string {
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			return s[1 : len(s)-1]
		}
	}
	return s
}

func ParseReader(r io.Reader) ([]Entry, error) {
	scn := bufio.NewScanner(r)
	scn.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	lines := 0
	entries := []Entry{}
	for scn.Scan() {
		line := strings.TrimSpace(scn.Text())
		lines++
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("line %d missing '='", lines)
		}
		k = strings.TrimSpace(k)
		if k == "" {
			return nil, fmt.Errorf("line %d: empty key", lines)
		}
		v = unquoteOuter(strings.TrimSpace(v))
		entry := Entry{
			Name: k,
			Raw:  v,
			Line: lines,
		}
		if strings.HasPrefix(v, `\`+protocol.Scheme+"://") {
			entry.Raw = strings.TrimPrefix(v, `\`)
			entry.IsEscaped = true
		} else if strings.HasPrefix(v, protocol.Scheme+"://") {
			ref, err := protocol.ParseArg(v)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", lines, err)
			}
			if ref.Env == "" || ref.Key == "" {
				return nil, fmt.Errorf("line %d: expected hush://<project>/<env>/<key>, got %q", lines, v)
			}
			entry.IsRef = true
			entry.Ref = ref
		}
		entries = append(entries, entry)
	}
	if err := scn.Err(); err != nil {
		return nil, err
	}
	return entries, nil
}
