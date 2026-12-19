package chat

import (
	"bytes"
	"encoding/json"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"
)

const redacted = "[redacted]"

// secretKey is what makes a key or flag name hold a secret.
var secretKey = regexp.MustCompile(`(?i)(token|key|secret|password|authorization)`)

var (
	flagSecret   = regexp.MustCompile(`(?i)(--?[\w.-]*(?:token|key|secret|password|authorization)[\w.-]*)(\s+|=)("[^"]*"|'[^']*'|\S+)`)
	assignSecret = regexp.MustCompile(`(?i)\b([\w.-]*(?:token|key|secret|password|authorization)[\w.-]*)("?\s*[=:]\s*)(?:(?:Bearer|Basic)\s+)?("[^"]*"|'[^']*'|[^\s,;&"']+)`)
	skToken      = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{16,}`)
)

// RedactText hides the values that follow secret-looking names in free text:
// `--api-key v`, `token=v`, `Authorization: Bearer v`, and sk- style tokens.
func RedactText(s string) string {
	if !secretKey.MatchString(s) && !strings.Contains(s, "sk-") {
		return s
	}
	s = flagSecret.ReplaceAllString(s, "${1}${2}"+redacted)
	s = assignSecret.ReplaceAllString(s, "${1}${2}"+redacted)
	return skToken.ReplaceAllString(s, redacted)
}

// RedactArgs hides secrets in a tool's arguments. JSON is walked: the value
// under any key matching /(token|key|secret|password|authorization)/i is
// replaced whole and strings are scrubbed as text. Anything else (a command
// line) is scrubbed as text. Arguments with nothing secret-looking come back
// byte for byte.
func RedactArgs(args string) string {
	if !secretKey.MatchString(args) && !strings.Contains(args, "sk-") {
		return args
	}
	dec := json.NewDecoder(strings.NewReader(args))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil || dec.More() {
		return RedactText(args)
	}
	switch v.(type) {
	case map[string]any, []any:
	default:
		return RedactText(args)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(redactValue(v)) != nil {
		return RedactText(args)
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

func redactValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if secretKey.MatchString(k) {
				x[k] = redacted
			} else {
				x[k] = redactValue(e)
			}
		}
	case []any:
		for i, e := range x {
			x[i] = redactValue(e)
		}
	case string:
		return RedactText(x)
	}
	return v
}

// MaxResultBytes bounds a stored tool result, MaxArgsBytes a stored argument string.
const (
	MaxResultBytes = 8 << 10
	MaxArgsBytes   = 8 << 10
)

// cut shortens s to at most max bytes on a rune boundary.
func cut(s string, max int) (string, bool) {
	if len(s) <= max {
		return s, false
	}
	i := max
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i], true
}

// Summarize is the short human line for a tool call: the verb and its main
// target, e.g. `Read main.go`, `Grep "ema"`, `Read chart_state`. It reads
// only what RedactArgs leaves, so a secret never reaches it.
func Summarize(name, argsJSON string) string {
	mcp := false
	if rest, ok := strings.CutPrefix(name, "mcp__"); ok {
		if _, tool, ok := strings.Cut(rest, "__"); ok {
			name, mcp = tool, true
		}
	}
	sh := shapeOf(name, mcp)
	target := primaryArg(RedactArgs(argsJSON), sh.keys, sh.path)
	if target != "" && sh.quote {
		target = `"` + target + `"`
	}
	if sh.withName {
		target = name + " " + target
	}
	return strings.TrimSpace(sh.verb + " " + target)
}

type shape struct {
	verb     string
	keys     []string
	path     bool // the target is a file path: show its base name
	quote    bool
	withName bool // the tool's own name is part of the line
}

var genericKeys = []string{"file_path", "path", "pattern", "command", "query", "url", "symbol", "name", "id"}

var builtin = map[string]shape{
	"Read":         {verb: "Read", keys: []string{"file_path", "path"}, path: true},
	"Write":        {verb: "Write", keys: []string{"file_path", "path"}, path: true},
	"Edit":         {verb: "Edit", keys: []string{"file_path", "path"}, path: true},
	"MultiEdit":    {verb: "Edit", keys: []string{"file_path", "path"}, path: true},
	"NotebookEdit": {verb: "Edit", keys: []string{"notebook_path", "file_path"}, path: true},
	"Grep":         {verb: "Grep", keys: []string{"pattern"}, quote: true},
	"Glob":         {verb: "Glob", keys: []string{"pattern"}, quote: true},
	"Bash":         {verb: "Run", keys: []string{"command"}},
	"WebFetch":     {verb: "Fetch", keys: []string{"url"}},
	"WebSearch":    {verb: "Search", keys: []string{"query"}, quote: true},
}

var readPrefixes = []string{"get_", "list_", "read_", "chart_", "explain_", "capture_", "validate_", "scan_"}

// shapeOf says how to write a tool up. Flow's own (MCP) tools read as
// "Read <tool>" when their name says they only look, else "Call <tool>".
func shapeOf(name string, mcp bool) shape {
	if mcp {
		for _, p := range readPrefixes {
			if strings.HasPrefix(name, p) {
				return shape{verb: "Read", keys: genericKeys, withName: true}
			}
		}
		return shape{verb: "Call", keys: genericKeys, withName: true}
	}
	if b, ok := builtin[name]; ok {
		return b
	}
	lower := strings.ToLower(name)
	if strings.Contains(lower, "command") || strings.Contains(lower, "shell") || strings.Contains(lower, "bash") {
		return shape{verb: "Run", keys: []string{"command", "cmd"}}
	}
	return shape{keys: genericKeys, withName: true}
}

// primaryArg is the first of keys that args holds as a string, shortened to a
// line. Args that are not a JSON object are taken as the command line.
func primaryArg(args string, keys []string, isPath bool) string {
	args = strings.TrimSpace(args)
	if args == "" {
		return ""
	}
	var obj map[string]any
	if json.Unmarshal([]byte(args), &obj) != nil {
		return oneLine(RedactText(args), false)
	}
	for _, k := range keys {
		if s, ok := obj[k].(string); ok && s != "" && !secretKey.MatchString(k) {
			return oneLine(RedactText(s), isPath)
		}
	}
	return ""
}

const summaryRunes = 60

func oneLine(s string, isPath bool) string {
	s = strings.TrimSpace(s)
	if isPath {
		s = path.Base(strings.ReplaceAll(s, `\`, "/"))
	}
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > summaryRunes {
		s = string(r[:summaryRunes-1]) + "…"
	}
	return s
}
