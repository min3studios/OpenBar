package agentcli

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// Claude drives the user's own, unmodified Claude Code binary in print mode:
// `claude -p --output-format stream-json --verbose --include-partial-messages`.
//
// The user signs in with Anthropic's own flow (see AuthStatus and
// SignInCommand); this package never reads, stores or sets a credential, and
// the environment is inherited unchanged.
//
// MCP: Flow's server is passed inline with --mcp-config for this run only, so
// ~/.claude.json is never touched, and --strict-mcp-config makes Claude load
// only that server, not the user's own servers or the folder's .mcp.json.
// Hooks in a project's .claude/settings.json still run (--bare would skip them
// but also ignores the user's claude.ai login, so it is not used); Flow runs in
// its own indicators folder, which it controls.
//
// The prompt goes on stdin. Permissions: PolicyReadOnly maps to
// --permission-mode default and PolicyEdit to acceptEdits; bypassPermissions
// is never used. In -p a call that needs approval is denied, so the allow-list
// below is what the agent can do. Read-only runs also remove Bash entirely.
type Claude struct{ binary }

func (Claude) Name() string { return "claude" }

func (c Claude) Probe(ctx context.Context) (Info, error) { return probe(ctx, "claude", c.binary) }

func (Claude) NewParser() Parser {
	return &claudeParser{names: map[string]string{}, streamed: map[int]string{}}
}

func (c Claude) Command(req Request) (*exec.Cmd, error) {
	path, err := c.resolve("claude")
	if err != nil {
		return nil, err
	}
	mode := "default"
	if req.Policy == PolicyEdit {
		mode = "acceptEdits"
	}
	args := []string{"-p", "--output-format", "stream-json", "--verbose", "--include-partial-messages",
		"--permission-mode", mode, "--strict-mcp-config"}
	allowed := []string{"Read", "Grep", "Glob"}
	if req.MCPURL != "" {
		if err := checkMCPURL(req.MCPURL); err != nil {
			return nil, err
		}
		cfg, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{mcpName: map[string]string{"type": "http", "url": req.MCPURL}}})
		args = append(args, "--mcp-config", string(cfg))
		allowed = append(allowed, "mcp__"+mcpName)
	}
	allowed = append(allowed, req.AllowedTools...)
	args = append(args, "--allowedTools", strings.Join(allowed, ","))
	if req.Policy == PolicyReadOnly {
		args = append(args, "--disallowedTools", "Bash")
	}
	if req.MaxTurns > 0 {
		args = append(args, "--max-turns", strconv.Itoa(req.MaxTurns))
	}
	if req.SessionID != "" {
		args = append(args, "--resume", req.SessionID)
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if req.Effort != "" {
		if err := checkEffort(req.Effort); err != nil {
			return nil, err
		}
		args = append(args, "--effort", req.Effort) // `claude --help`: --effort <level> (low, medium, high, xhigh, max)
	}
	if req.SystemPrompt != "" {
		args = append(args, "--append-system-prompt", req.SystemPrompt)
	}
	cmd := newCmd(path, args, req)
	cmd.Stdin = strings.NewReader(req.Prompt)
	return cmd, nil
}

type claudeBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"` // a string or [{type:"text",text}]
	IsError   bool            `json:"is_error"`
}

type claudeLine struct {
	Type      string  `json:"type"`
	Subtype   string  `json:"subtype"`
	SessionID string  `json:"session_id"`
	IsError   bool    `json:"is_error"`
	Result    string  `json:"result"`
	CostUSD   float64 `json:"total_cost_usd"`

	MCPServers []struct {
		Name   string `json:"name"`
		Status string `json:"status"`
	} `json:"mcp_servers"`
	MCPServerErrors []struct {
		Name    string `json:"name"`
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"mcp_server_errors"`

	// system/api_retry
	Attempt    float64 `json:"attempt"`
	MaxRetries float64 `json:"max_retries"`

	// permission_denied: the tool's name field is not documented, so a few
	// likely spellings are read.
	ToolName string `json:"tool_name"`
	Tool     string `json:"tool"`
	Name     string `json:"name"`

	Message struct {
		Content []claudeBlock `json:"content"`
	} `json:"message"`
	Usage struct {
		In  int `json:"input_tokens"`
		Out int `json:"output_tokens"`
	} `json:"usage"`

	// stream_event (--include-partial-messages): the raw API streaming event.
	Event struct {
		Type  string `json:"type"` // message_start, content_block_delta, ...
		Index int    `json:"index"`
		Delta struct {
			Type string `json:"type"` // text_delta
			Text string `json:"text"`
		} `json:"delta"`
	} `json:"event"`
}

type claudeParser struct {
	session string
	names   map[string]string // tool_use id -> tool name
	// streamed is the text delivered as deltas for the message being streamed,
	// by content-block index. The full assistant message that follows repeats
	// it, and that repeat is dropped.
	streamed map[int]string
}

func (p *claudeParser) Feed(line []byte) []Event {
	var l claudeLine
	if json.Unmarshal(line, &l) != nil || l.Type == "" {
		return nil
	}
	if l.Type == "system" && l.Subtype == "init" {
		return p.init(l)
	}
	var out []Event
	if l.SessionID != "" && l.SessionID != p.session {
		p.session = l.SessionID
		out = append(out, Event{Kind: KindSession, SessionID: l.SessionID})
	}
	switch l.Type {
	case "system":
		switch l.Subtype {
		case "api_retry":
			out = append(out, Event{Kind: KindStatus, Text: retryText(l.Attempt, l.MaxRetries)})
		case "permission_denied":
			out = append(out, deniedEvent(l))
		}
	case "permission_denied":
		out = append(out, deniedEvent(l))
	case "stream_event":
		out = append(out, p.stream(l)...)
	case "assistant", "user":
		for _, b := range l.Message.Content {
			out = append(out, p.block(b)...)
		}
	case "result":
		out = append(out, Event{Kind: KindUsage, InputTokens: l.Usage.In, OutputTokens: l.Usage.Out, CostUSD: l.CostUSD})
		// A failed sign-in or a rate limit arrives as is_error with subtype
		// "success", so is_error alone decides.
		if l.IsError {
			msg := l.Result
			if msg == "" {
				msg = l.Subtype
			}
			out = append(out, Event{Kind: KindError, Err: msg, Auth: looksLikeAuthError(msg)})
		}
	}
	return out
}

// init turns system/init into one session event. A server that is not
// "connected" cannot serve its tools, so Flow's own is also raised as an error.
func (p *claudeParser) init(l claudeLine) []Event {
	ev := Event{Kind: KindSession, SessionID: l.SessionID}
	if l.SessionID != "" {
		p.session = l.SessionID
	}
	var out []Event
	for _, s := range l.MCPServers {
		ev.MCP = append(ev.MCP, MCPStatus{Name: s.Name, Status: s.Status})
		if s.Name == mcpName && s.Status != "connected" {
			out = append(out, Event{Kind: KindError, Err: "MCP server " + s.Name + ": " + s.Status})
		}
	}
	for _, e := range l.MCPServerErrors {
		ev.MCPErrors = append(ev.MCPErrors, strings.TrimSpace(e.Name+": "+e.Message))
	}
	return append([]Event{ev}, out...)
}

// stream handles stream_event lines: text deltas become partial text events.
func (p *claudeParser) stream(l claudeLine) []Event {
	switch l.Event.Type {
	case "message_start":
		clear(p.streamed)
	case "content_block_delta":
		if l.Event.Delta.Type == "text_delta" && l.Event.Delta.Text != "" {
			p.streamed[l.Event.Index] += l.Event.Delta.Text
			return []Event{{Kind: KindText, Text: l.Event.Delta.Text, Delta: true}}
		}
	}
	return nil
}

func retryText(attempt, max float64) string {
	if max > 0 {
		return fmt.Sprintf("retrying (attempt %d of %d)", int(attempt), int(max))
	}
	return fmt.Sprintf("retrying (attempt %d)", int(attempt))
}

func deniedEvent(l claudeLine) Event {
	name := l.ToolName
	if name == "" {
		name = l.Tool
	}
	if name == "" {
		name = l.Name
	}
	return Event{Kind: KindPermissionDenied, Tool: name}
}

// looksLikeAuthError is a heuristic over the error text: it only decides
// whether the UI should offer sign-in. The authoritative check is
// `claude auth status` (Claude.AuthStatus).
func looksLikeAuthError(msg string) bool {
	m := strings.ToLower(msg)
	for _, s := range []string{"not logged in", "invalid api key", "authentication", "/login"} {
		if strings.Contains(m, s) {
			return true
		}
	}
	return false
}

func (p *claudeParser) block(b claudeBlock) []Event {
	switch b.Type {
	case "text":
		if b.Text != "" && !p.wasStreamed(b.Text) {
			return []Event{{Kind: KindText, Text: b.Text}}
		}
	case "thinking":
		if b.Thinking != "" {
			return []Event{{Kind: KindThinking, Text: b.Thinking}}
		}
	case "tool_use":
		p.names[b.ID] = b.Name
		return []Event{{Kind: KindToolCall, Tool: b.Name, ToolID: b.ID, Args: string(b.Input)}}
	case "tool_result":
		e := Event{Kind: KindToolResult, Tool: p.names[b.ToolUseID], ToolID: b.ToolUseID, Result: claudeContent(b.Content)}
		if b.IsError {
			e.Err = e.Result
		}
		return []Event{e}
	}
	return nil
}

// wasStreamed reports, once per block, that text already went out as deltas.
func (p *claudeParser) wasStreamed(text string) bool {
	for i, s := range p.streamed {
		if s == text {
			delete(p.streamed, i)
			return true
		}
	}
	return false
}

// claudeContent flattens a tool_result content, a string or a list of text parts.
func claudeContent(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var texts []string
	for _, p := range parts {
		texts = append(texts, p.Text)
	}
	return strings.Join(texts, "\n")
}
