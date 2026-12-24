package envfile

import (
	"errors"
	"strings"
	"testing"
)

func TestParseReaderAndGuard(t *testing.T) {
	input := strings.Join([]string{
		"# comment",
		"",
		`PLAIN=hello=world`,
		`INNER_SINGLE="'abc'"`,
		`DOUBLE_END="abc""`,
		`MISMATCH=abc"`,
		`EMPTY=""`,
		`REF="hush://coderride/prod/DB_URL"`,
		`ESC="\hush://coderride/prod/DB_URL"`,
	}, "\n")

	entries, err := ParseReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("ParseReader: %v", err)
	}
	if len(entries) != 7 {
		t.Fatalf("expected 7 entries, got %d: %+v", len(entries), entries)
	}

	if entries[0].Raw != "hello=world" {
		t.Errorf("PLAIN = %q, want hello=world", entries[0].Raw)
	}
	if entries[1].Raw != "'abc'" {
		t.Errorf("INNER_SINGLE = %q, want 'abc'", entries[1].Raw)
	}
	if entries[2].Raw != `abc"` {
		t.Errorf("DOUBLE_END = %q, want abc\"", entries[2].Raw)
	}
	if entries[3].Raw != `abc"` {
		t.Errorf("MISMATCH = %q, want abc\"", entries[3].Raw)
	}
	if entries[4].Raw != "" {
		t.Errorf("EMPTY = %q, want empty", entries[4].Raw)
	}
	if !entries[5].IsRef || entries[5].Ref.Project != "coderride" || entries[5].Ref.Env != "prod" || entries[5].Ref.Key != "DB_URL" {
		t.Errorf("REF parsed wrong: %+v", entries[5])
	}
	if !entries[6].IsEscaped || entries[6].IsRef || entries[6].Raw != "hush://coderride/prod/DB_URL" {
		t.Errorf("ESC parsed wrong: %+v", entries[6])
	}

	if err := CheckNoRefs(entries); !errors.Is(err, ErrCircularRef) {
		t.Fatalf("CheckNoRefs expected ErrCircularRef, got %v", err)
	}
	if err := CheckNoRefs(entries[6:]); err != nil {
		t.Fatalf("CheckNoRefs on escaped entry unexpected error: %v", err)
	}
}

func TestParseReaderErrors(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"missing equals", "NOEQUALS", "missing '='"},
		{"empty key", "=secret", "empty key"},
		{"short ref", "K=hush://proj/env", "expected hush://"},
		{"bad ref name", "K=hush://../env/key", "line 1:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseReader(strings.NewReader(tc.input))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}
