package apply

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseReader(t *testing.T) {
	input := strings.Join([]string{
		"# leading comment",
		"   # indented comment",
		"",
		`ADD   "API_KEY"  "sk_test_123" # inline comment`,
		"add\t\"TAB_KEY\"\t\"tab-val\"#tight-comment",
		`update "DB_URL" "postgres://a\"b\\c"`,
		`sEt "FLAG" "true"   `,
		`ADD "app.db-host_1" "p@ss#word $HOME 'single' a=b"`,
		`ADD "123_NUMERIC_START" "line1\nline2\tstill-literal"`,
		`ADD "HUSH_LOOKALIKE" "\hush://not/parsed/here"`,
		`ADD "UNICODE_VAL" "café-🚀-秘密"`,
		`ADD "SPACES_VAL" "  keep spaces  "`,
		`DELETE "OLD_1"`,
		`DELETE "OLD_2" "ignored"`,
		`delete "OLD_3" anything goes here # comment`,
	}, "\n")

	dirs, err := ParseReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("ParseReader: %v", err)
	}
	want := []Directive{
		{Command: ADD, Key: "API_KEY", Value: "sk_test_123"},
		{Command: ADD, Key: "TAB_KEY", Value: "tab-val"},
		{Command: UPDATE, Key: "DB_URL", Value: `postgres://a"b\c`},
		{Command: SET, Key: "FLAG", Value: "true"},
		{Command: ADD, Key: "app.db-host_1", Value: "p@ss#word $HOME 'single' a=b"},
		{Command: ADD, Key: "123_NUMERIC_START", Value: `line1\nline2\tstill-literal`},
		{Command: ADD, Key: "HUSH_LOOKALIKE", Value: "hush://not/parsed/here"},
		{Command: ADD, Key: "UNICODE_VAL", Value: "café-🚀-秘密"},
		{Command: ADD, Key: "SPACES_VAL", Value: "  keep spaces  "},
		{Command: DELETE, Key: "OLD_1"},
		{Command: DELETE, Key: "OLD_2"},
		{Command: DELETE, Key: "OLD_3"},
	}
	if len(dirs) != len(want) {
		t.Fatalf("expected %d directives, got %d: %+v", len(want), len(dirs), dirs)
	}
	for i, w := range want {
		if dirs[i] != w {
			t.Errorf("dir[%d] = %+v, want %+v", i, dirs[i], w)
		}
	}
}

func TestParseReaderLineNumbersAndErrors(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"line number after comments", "# c1\n\nBAD \"K\" \"V\"", "line 3:"},
		{"no args", "NO_ARGS", "line 1: invalid line"},
		{"unquoted key", `ADD UNQUOTED "x"`, "line 1: key: expected quoted string"},
		{"space in key", `ADD "BAD KEY" "x"`, "line 1: invalid key"},
		{"dotdot key", `ADD ".." "x"`, "line 1: invalid key"},
		{"single-quoted value", `ADD "K" 'single'`, "line 1: value: expected quoted string"},
		{"unclosed value quote", `ADD "K" "oops`, "line 1: value: unclosed quote"},
		{"invalid key", `ADD "../bad" "v"`, "line 1: invalid key"},
		{"empty key", `ADD "" "v"`, "line 1: invalid key"},
		{"missing value on add", `ADD "K"`, "line 1: value: expected quoted string"},
		{"empty value", `ADD "K" ""`, "line 1: empty secrets not allowed"},
		{"circular ref", `ADD "K" "hush://proj/env/KEY"`, "line 1: circular reference not allowed"},
		{"trailing garbage", `SET "K" "V" extra`, "line 1: unexpected trailing text"},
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

func TestParseFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "test.hrapply")
	if err := os.WriteFile(p, []byte("SET \"K\" \"V\"\n"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	dirs, err := ParseFile(p)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	if len(dirs) != 1 || dirs[0].Key != "K" || dirs[0].Value != "V" {
		t.Fatalf("unexpected dirs: %+v", dirs)
	}
}
