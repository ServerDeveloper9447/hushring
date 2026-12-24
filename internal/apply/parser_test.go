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
		"",
		`ADD   "API_KEY"  "sk_test_123"`,
		`update "DB_URL" "postgres://a\"b\\c"`,
		`SET "FLAG" "true"   `,
		`DELETE "OLD_1"`,
		`DELETE "OLD_2" "ignored"`,
		`DELETE "OLD_3" anything goes here`,
	}, "\n")

	dirs, err := ParseReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("ParseReader: %v", err)
	}
	if len(dirs) != 6 {
		t.Fatalf("expected 6 directives, got %d: %+v", len(dirs), dirs)
	}
	if dirs[0] != (Directive{Command: ADD, Key: "API_KEY", Value: "sk_test_123"}) {
		t.Errorf("dir[0] = %+v", dirs[0])
	}
	if dirs[1] != (Directive{Command: UPDATE, Key: "DB_URL", Value: `postgres://a"b\c`}) {
		t.Errorf("dir[1] = %+v", dirs[1])
	}
	if dirs[2] != (Directive{Command: SET, Key: "FLAG", Value: "true"}) {
		t.Errorf("dir[2] = %+v", dirs[2])
	}
	for i := 3; i < 6; i++ {
		if dirs[i].Command != DELETE || dirs[i].Value != "" {
			t.Errorf("dir[%d] = %+v, expected DELETE with empty ignored value", i, dirs[i])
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
		{"unclosed value quote", `ADD "K" "oops`, "line 1: value: unclosed quote"},
		{"invalid key", `ADD "../bad" "v"`, "line 1: invalid key"},
		{"empty key", `ADD "" "v"`, "line 1: invalid key"},
		{"missing value on add", `ADD "K"`, "line 1: value: expected quoted string"},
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
