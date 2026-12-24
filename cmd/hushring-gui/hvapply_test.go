package main

import (
	"strings"
	"testing"

	"github.com/gogpu/ui/event"
	"github.com/gogpu/ui/geometry"
	"github.com/gogpu/ui/theme/devtools"
	"github.com/gogpu/ui/widget"
)

func concatTokens(toks []hvTok) string {
	var b strings.Builder
	for _, t := range toks {
		b.WriteString(t.text)
	}
	return b.String()
}

func TestParseHVLine(t *testing.T) {
	tests := []struct {
		name    string
		line    string
		wantOp  string
		wantKey string
		wantVal string
		wantErr string
		empty   bool
	}{
		{name: "blank line", line: "   \t  ", empty: true},
		{name: "add", line: `ADD "API_KEY" "secret123"`, wantOp: "ADD", wantKey: "API_KEY", wantVal: "secret123"},
		{name: "update escaped", line: `UPDATE "DB_URL" "postgres://a\"b\\c"`, wantOp: "UPDATE", wantKey: "DB_URL", wantVal: `postgres://a"b\c`},
		{name: "set empty value", line: `SET "EMPTY" ""`, wantOp: "SET", wantKey: "EMPTY", wantVal: ""},
		{name: "delete with quoted value", line: `DELETE "OLD" "whatever"`, wantOp: "DELETE", wantKey: "OLD"},
		{name: "delete with unquoted garbage", line: `DELETE "OLD" literally anything here!`, wantOp: "DELETE", wantKey: "OLD"},
		{name: "delete with no value", line: `DELETE "OLD"`, wantOp: "DELETE", wantKey: "OLD"},
		{name: "delete with unclosed value ignored", line: `DELETE "OLD" "unclosed`, wantOp: "DELETE", wantKey: "OLD"},
		{name: "unknown directive", line: `DROP "OLD" "x"`, wantErr: "unknown directive"},
		{name: "lowercase directive", line: `add "K" "V"`, wantErr: "unknown directive"},
		{name: "comment rejected", line: `# comment`, wantErr: "unknown directive"},
		{name: "missing key", line: `ADD`, wantErr: `expected "<key>"`},
		{name: "unquoted key", line: `SET FOO "bar"`, wantErr: "double quotes"},
		{name: "empty key", line: `SET "" "bar"`, wantErr: "cannot be empty"},
		{name: "unclosed key", line: `SET "FOO`, wantErr: "unclosed quote in <key>"},
		{name: "missing value on add", line: `ADD "FOO"`, wantErr: `expected "<value>"`},
		{name: "unquoted value on update", line: `UPDATE "FOO" bar`, wantErr: "double quotes"},
		{name: "unclosed value on set", line: `SET "FOO" "bar`, wantErr: "unclosed quote in <value>"},
		{name: "trailing text on add", line: `ADD "FOO" "bar" extra`, wantErr: "unexpected text"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := parseHVLine(tc.line, 1)
			if gotText := concatTokens(got.Tokens); gotText != tc.line {
				t.Fatalf("token round-trip mismatch: got %q, want %q", gotText, tc.line)
			}
			if tc.empty {
				if !got.Empty || got.Err != "" {
					t.Fatalf("expected empty valid line, got %+v", got)
				}
				return
			}
			if tc.wantErr != "" {
				if !strings.Contains(got.Err, tc.wantErr) {
					t.Fatalf("expected error containing %q, got %q", tc.wantErr, got.Err)
				}
				return
			}
			if got.Err != "" {
				t.Fatalf("unexpected error: %s", got.Err)
			}
			if got.Directive.Op != tc.wantOp || got.Directive.Key != tc.wantKey || got.Directive.Value != tc.wantVal {
				t.Fatalf("got directive %+v, want op=%q key=%q val=%q", got.Directive, tc.wantOp, tc.wantKey, tc.wantVal)
			}
		})
	}
}

func TestApplyHVToEnvAtomic(t *testing.T) {
	orig := []key{
		{Name: "DB_URL", UpdAt: "4d ago"},
		{Name: "JWT_SECRET", UpdAt: "3w ago"},
	}

	dirs := parseHVApply(defaultHVApplySample).Directives
	next, summary, err := applyHVToEnv(orig, dirs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if summary != "1 added, 1 updated, 1 set, 1 deleted" {
		t.Fatalf("unexpected summary: %q", summary)
	}
	if len(next) != 3 {
		t.Fatalf("expected 3 keys after apply, got %d: %+v", len(next), next)
	}
	if len(orig) != 2 || orig[0].UpdAt != "4d ago" {
		t.Fatalf("original slice was mutated: %+v", orig)
	}

	bad := parseHVApply("ADD \"TEMP\" \"1\"\nUPDATE \"NOPE\" \"2\"").Directives
	if _, _, err := applyHVToEnv(orig, bad); err == nil {
		t.Fatal("expected rollback error for missing UPDATE key")
	}
	if len(orig) != 2 {
		t.Fatalf("original slice mutated on rollback: %+v", orig)
	}
}

func TestCodeEditorEditingAndRender(t *testing.T) {
	dt := devtools.NewDarkTheme(devtools.WithAccentColor(widget.Hex(0x3B9B7E)))
	p := newPal(dt)
	cb := &stubClip{txt: `DELETE "OLD" ignored value`}

	var lastErr string
	ed := newCodeEditor(defaultHVApplySample, p, cb, func(_ string, res hvParseResult) {
		lastErr = res.FirstErr
	})
	if lastErr != "" {
		t.Fatalf("expected valid starter sample, got %q", lastErr)
	}

	ctx := widget.NewContext()
	ctx.SetThemeProvider(dt)
	ctx.SetWindowSize(geometry.Sz(600, 300))
	ctx.RequestFocus(ed)

	drawFrame(ed, dt, 580, 200)

	ed.Event(ctx, event.NewKeyEvent(event.KeyPress, event.KeyEnter, 0, event.ModNone))
	ed.Event(ctx, event.NewKeyEvent(event.KeyPress, event.KeyV, 0, event.ModCtrl))
	if !strings.HasSuffix(ed.Text(), "\n"+cb.txt) {
		t.Fatalf("expected pasted line at end, got:\n%s", ed.Text())
	}
	if lastErr != "" {
		t.Fatalf("DELETE with unquoted ignored value should be valid, got %q", lastErr)
	}

	ed.Event(ctx, event.NewKeyEvent(event.KeyPress, event.KeyA, 0, event.ModCtrl))
	ed.Event(ctx, event.NewKeyEvent(event.KeyPress, event.KeyBackspace, 0, event.ModNone))
	for _, r := range `NOPE "K" "V"` {
		ed.Event(ctx, event.NewKeyEvent(event.KeyPress, event.KeyUnknown, r, event.ModNone))
	}
	if lastErr == "" {
		t.Fatal("expected syntax error for invalid directive")
	}

	drawFrame(ed, dt, 580, 200)
}
