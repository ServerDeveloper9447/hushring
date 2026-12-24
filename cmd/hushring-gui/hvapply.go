package main

import (
	"fmt"
	"slices"
	"strings"
)

type tokKind uint8

const (
	tokSpace tokKind = iota
	tokAdd
	tokUpdate
	tokSet
	tokDelete
	tokKey
	tokValue
	tokIgnored
	tokError
)

type hvTok struct {
	kind tokKind
	text string
}

type hvDirective struct {
	Op    string
	Key   string
	Value string
	Line  int
}

type hvLineResult struct {
	Line      int
	Empty     bool
	Tokens    []hvTok
	Directive hvDirective
	Err       string
}

type hvParseResult struct {
	Lines      []hvLineResult
	Directives []hvDirective
	Counts     map[string]int
	FirstErr   string
}

func scanQuoted(s string, start int) (end int, val string, closed bool) {
	var b strings.Builder
	i := start + 1
	for i < len(s) {
		ch := s[i]
		if ch == '\\' && i+1 < len(s) {
			next := s[i+1]
			if next == '"' || next == '\\' {
				b.WriteByte(next)
				i += 2
				continue
			}
		}
		if ch == '"' {
			return i + 1, b.String(), true
		}
		b.WriteByte(ch)
		i++
	}
	return len(s), b.String(), false
}

func skipWS(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

// Tokens always concatenate back to line.
func parseHVLine(line string, lineNum int) hvLineResult {
	res := hvLineResult{Line: lineNum}
	n := len(line)
	i := skipWS(line, 0)
	if i > 0 {
		res.Tokens = append(res.Tokens, hvTok{kind: tokSpace, text: line[:i]})
	}
	if i == n {
		res.Empty = true
		return res
	}

	dirStart := i
	for i < n && line[i] != ' ' && line[i] != '\t' && line[i] != '"' {
		i++
	}
	op := line[dirStart:i]
	var opKind tokKind
	switch op {
	case "ADD":
		opKind = tokAdd
	case "UPDATE":
		opKind = tokUpdate
	case "SET":
		opKind = tokSet
	case "DELETE":
		opKind = tokDelete
	default:
		res.Tokens = append(res.Tokens, hvTok{kind: tokError, text: line[dirStart:]})
		res.Err = fmt.Sprintf("unknown directive %q (allowed: ADD, UPDATE, SET, DELETE)", op)
		return res
	}
	res.Tokens = append(res.Tokens, hvTok{kind: opKind, text: op})

	wsStart := i
	i = skipWS(line, i)
	if i > wsStart {
		res.Tokens = append(res.Tokens, hvTok{kind: tokSpace, text: line[wsStart:i]})
	}
	if i == n {
		res.Err = fmt.Sprintf("expected \"<key>\" after %s", op)
		return res
	}
	if i == wsStart || line[i] != '"' {
		res.Tokens = append(res.Tokens, hvTok{kind: tokError, text: line[i:]})
		res.Err = fmt.Sprintf("%s expects \"<key>\" in double quotes", op)
		return res
	}

	keyEnd, keyVal, closed := scanQuoted(line, i)
	if !closed {
		res.Tokens = append(res.Tokens, hvTok{kind: tokError, text: line[i:]})
		res.Err = "unclosed quote in <key>"
		return res
	}
	if keyVal == "" {
		res.Tokens = append(res.Tokens, hvTok{kind: tokError, text: line[i:keyEnd]})
		if keyEnd < n {
			res.Tokens = append(res.Tokens, hvTok{kind: tokError, text: line[keyEnd:]})
		}
		res.Err = "<key> cannot be empty"
		return res
	}
	res.Tokens = append(res.Tokens, hvTok{kind: tokKey, text: line[i:keyEnd]})
	i = keyEnd

	wsStart = i
	i = skipWS(line, i)
	if i > wsStart {
		res.Tokens = append(res.Tokens, hvTok{kind: tokSpace, text: line[wsStart:i]})
	}

	if op == "DELETE" {
		if i < n {
			res.Tokens = append(res.Tokens, hvTok{kind: tokIgnored, text: line[i:]})
		}
		res.Directive = hvDirective{Op: op, Key: keyVal, Line: lineNum}
		return res
	}

	if i == n {
		res.Err = fmt.Sprintf("expected \"<value>\" after %q", keyVal)
		return res
	}
	if i == wsStart || line[i] != '"' {
		res.Tokens = append(res.Tokens, hvTok{kind: tokError, text: line[i:]})
		res.Err = fmt.Sprintf("%s expects \"<value>\" in double quotes", op)
		return res
	}

	valEnd, valStr, closed := scanQuoted(line, i)
	if !closed {
		res.Tokens = append(res.Tokens, hvTok{kind: tokError, text: line[i:]})
		res.Err = "unclosed quote in <value>"
		return res
	}
	res.Tokens = append(res.Tokens, hvTok{kind: tokValue, text: line[i:valEnd]})
	i = valEnd

	wsStart = i
	i = skipWS(line, i)
	if i > wsStart {
		res.Tokens = append(res.Tokens, hvTok{kind: tokSpace, text: line[wsStart:i]})
	}
	if i < n {
		res.Tokens = append(res.Tokens, hvTok{kind: tokError, text: line[i:]})
		res.Err = "unexpected text after \"<value>\""
		return res
	}

	res.Directive = hvDirective{Op: op, Key: keyVal, Value: valStr, Line: lineNum}
	return res
}

func parseHVApply(text string) hvParseResult {
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")
	rawLines := strings.Split(norm, "\n")

	out := hvParseResult{
		Lines:  make([]hvLineResult, len(rawLines)),
		Counts: make(map[string]int, 4),
	}
	for idx, line := range rawLines {
		lr := parseHVLine(line, idx+1)
		out.Lines[idx] = lr
		if lr.Err != "" {
			if out.FirstErr == "" {
				out.FirstErr = fmt.Sprintf("Line %d: %s", lr.Line, lr.Err)
			}
			continue
		}
		if !lr.Empty {
			out.Directives = append(out.Directives, lr.Directive)
			out.Counts[lr.Directive.Op]++
		}
	}
	return out
}

func hvCountsSummary(counts map[string]int) string {
	var parts []string
	for _, op := range []string{"ADD", "UPDATE", "SET", "DELETE"} {
		if n := counts[op]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, op))
		}
	}
	return strings.Join(parts, ", ")
}

func applyHVToEnv(keys []key, dirs []hvDirective) ([]key, string, error) {
	next := slices.Clone(keys)
	find := func(name string) int {
		for i := range next {
			if next[i].Name == name {
				return i
			}
		}
		return -1
	}

	var added, updated, setCnt, deleted int
	for _, d := range dirs {
		idx := find(d.Key)
		switch d.Op {
		case "ADD":
			if idx != -1 {
				return nil, "", fmt.Errorf("line %d: ADD %q failed (key already exists)", d.Line, d.Key)
			}
			next = append(next, key{Name: d.Key, UpdAt: "just now"})
			added++
		case "UPDATE":
			if idx == -1 {
				return nil, "", fmt.Errorf("line %d: UPDATE %q failed (key not found)", d.Line, d.Key)
			}
			next[idx].UpdAt = "just now"
			updated++
		case "SET":
			if idx == -1 {
				next = append(next, key{Name: d.Key, UpdAt: "just now"})
			} else {
				next[idx].UpdAt = "just now"
			}
			setCnt++
		case "DELETE":
			if idx == -1 {
				return nil, "", fmt.Errorf("line %d: DELETE %q failed (key not found)", d.Line, d.Key)
			}
			next = slices.Delete(next, idx, idx+1)
			deleted++
		}
	}

	var parts []string
	if added > 0 {
		parts = append(parts, fmt.Sprintf("%d added", added))
	}
	if updated > 0 {
		parts = append(parts, fmt.Sprintf("%d updated", updated))
	}
	if setCnt > 0 {
		parts = append(parts, fmt.Sprintf("%d set", setCnt))
	}
	if deleted > 0 {
		parts = append(parts, fmt.Sprintf("%d deleted", deleted))
	}
	return next, strings.Join(parts, ", "), nil
}
