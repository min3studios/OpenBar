package agentcli

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
)

// Claude drives Claude Code: `claude -p --output-format stream-json --verbose`.
//
// MCP: Flow's server is passed inline with --mcp-config for this run only, so
// ~/.claude.json is never touched. The prompt goes on stdin. Tools are limited
// with --allowedTools and --permission-mode; Bash is never allowed.
type Claude struct{ binary }

func (Claude) Name() string { return "claude" }

func (c Claude) Probe(ctx context.Context) (Info, error) { return probe(ctx, "claude", c.binary) }

func (Claude) NewParser() Parser { return &claudeParser{names: map[string]string{}} }

func (c Claude) Command(req Request) (*exec.Cmd, error) {
	path, err := c.resolve("claude")
	if err != nil {
		return nil, err
	}
	mode := "default"
	if req.Policy == PolicyEdit {
		mode = "acceptEdits"
	}
	args := []string{"-p", "--output-format", "stream-json", "--verbose", "--permission-mode", mode}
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
	if req.SessionID != "" {
		args = append(args, "--resume", req.SessionID)
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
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
	Type       string `json:"type"`
	Subtype    string `json:"subtype"`
	SessionID  string `json:"session_id"`
	IsError    bool   `json:"is_error"`
	Result     string `json:"result"`
	MCPServers []struct {
		Name   string `json:"name"`
		Status string `json:"status"`
	} `json:"mcp_servers"`
	Message struct {
		Content []claudeBlock `json:"content"`
	} `json:"message"`
	Usage struct {
		In  int `json:"input_tokens"`
		Out int `json:"output_tokens"`
	} `json:"usage"`
}

type claudeParser struct {
	session string
	names   map[string]string // tool_use id -> tool name
}

func (p *claudeParser) Feed(line []byte) []Event {
	var l claudeLine
	if json.Unmarshal(line, &l) != nil || l.Type == "" {
		return nil
	}
	var out []Event
	if l.SessionID != "" && l.SessionID != p.session {
		p.session = l.SessionID
		out = append(out, Event{Kind: KindSession, SessionID: l.SessionID})
	}
	switch l.Type {
	case "system":
		for _, s := range l.MCPServers {
			if s.Status != "connected" {
				out = append(out, Event{Kind: KindError, Err: "MCP server " + s.Name + ": " + s.Status})
			}
		}
	case "assistant", "user":
		for _, b := range l.Message.Content {
			out = append(out, p.block(b)...)
		}
	case "result":
		out = append(out, Event{Kind: KindUsage, InputTokens: l.Usage.In, OutputTokens: l.Usage.Out})
		if l.IsError {
			msg := l.Result
			if msg == "" {
				msg = l.Subtype
			}
			out = append(out, Event{Kind: KindError, Err: msg})
		}
	}
	return out
}

func (p *claudeParser) block(b claudeBlock) []Event {
	switch b.Type {
	case "text":
		if b.Text != "" {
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
