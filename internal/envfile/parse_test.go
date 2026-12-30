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

func TestParseReaderComments(t *testing.T) {
	input := strings.Join([]string{
		"   # indented comment",
		`REF_COMMENT=hush://hushring/@env/API_KEY # dynamic env`,
		`QUOTED_HASH="a # b" # trailing comment`,
		`NO_SPACE=abc#123`,
		`COLOR=#ff0000`,
		`EMPTY_COMMENT= # note`,
		`APOSTROPHE=it's fine # note`,
		`ESC_BS="C:\\dir\\" # win path`,
		`ESC_QUOTE="a\"#b" # escaped quote`,
		`SINGLE_BS='abc\' # single literal bs`,
	}, "\n")

	entries, err := ParseReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("ParseReader: %v", err)
	}
	if len(entries) != 9 {
		t.Fatalf("expected 9 entries, got %d: %+v", len(entries), entries)
	}

	if !entries[0].IsRef || entries[0].Ref.Project != "hushring" || entries[0].Ref.Env != "@env" || entries[0].Ref.Key != "API_KEY" {
		t.Errorf("REF_COMMENT parsed wrong: %+v", entries[0])
	}
	wants := []struct {
		idx  int
		name string
		raw  string
	}{
		{1, "QUOTED_HASH", "a # b"},
		{2, "NO_SPACE", "abc#123"},
		{3, "COLOR", "#ff0000"},
		{4, "EMPTY_COMMENT", ""},
		{5, "APOSTROPHE", "it's fine"},
		{6, "ESC_BS", `C:\\dir\\`},
		{7, "ESC_QUOTE", `a\"#b`},
		{8, "SINGLE_BS", `abc\`},
	}
	for _, w := range wants {
		if entries[w.idx].Name != w.name || entries[w.idx].Raw != w.raw {
			t.Errorf("%s = (%q, %q), want (%q, %q)", w.name, entries[w.idx].Name, entries[w.idx].Raw, w.name, w.raw)
		}
	}
}

func TestParseReaderExport(t *testing.T) {
	input := strings.Join([]string{
		"export FOO=bar",
		"export\tBAZ=qux",
		"export   MULTI=ok # note",
		"export=val",
		"export_mode=true",
	}, "\n")

	entries, err := ParseReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("ParseReader: %v", err)
	}
	wants := []struct {
		name string
		raw  string
	}{
		{"FOO", "bar"},
		{"BAZ", "qux"},
		{"MULTI", "ok"},
		{"export", "val"},
		{"export_mode", "true"},
	}
	if len(entries) != len(wants) {
		t.Fatalf("expected %d entries, got %d: %+v", len(wants), len(entries), entries)
	}
	for i, w := range wants {
		if entries[i].Name != w.name || entries[i].Raw != w.raw {
			t.Errorf("entry %d = (%q, %q), want (%q, %q)", i, entries[i].Name, entries[i].Raw, w.name, w.raw)
		}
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
		{"invalid key", "FOO BAR=baz", "invalid name"},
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

func TestCheckValue(t *testing.T) {
	if got, err := CheckValue([]byte("plain")); err != nil || string(got) != "plain" {
		t.Fatalf("plain: got %q (%v), want %q", got, err, "plain")
	}
	if got, err := CheckValue([]byte(`\hush://example/literal`)); err != nil || string(got) != "hush://example/literal" {
		t.Fatalf("escaped: got %q (%v), want %q", got, err, "hush://example/literal")
	}
	if _, err := CheckValue([]byte("hush://proj/prod/KEY")); !errors.Is(err, ErrCircularRef) {
		t.Fatalf("unescaped ref: got %v, want ErrCircularRef", err)
	}
}
