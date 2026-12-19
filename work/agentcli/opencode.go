package agentcli

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
)

// maxArgPrompt keeps the single argv prompt under the smallest OS limit we target.
const maxArgPrompt = 24 << 10

// OpenCode drives `opencode run --format json`.
//
// MCP and permissions: both go in OPENCODE_CONFIG_CONTENT, an inline config
// OpenCode merges for this process only, so ~/.config/opencode is never touched.
// The prompt is one argv element (a leading "-" is shielded so it cannot be
// read as a flag), never a shell string.
type OpenCode struct{ binary }

func (OpenCode) Name() string { return "opencode" }

func (o OpenCode) Probe(ctx context.Context) (Info, error) { return probe(ctx, "opencode", o.binary) }

func (OpenCode) NewParser() Parser { return &opencodeParser{} }

func (o OpenCode) Command(req Request) (*exec.Cmd, error) {
	path, err := o.resolve("opencode")
	if err != nil {
		return nil, err
	}
	prompt := req.Prompt
	if req.SessionID == "" && req.SystemPrompt != "" { // no system-prompt flag
		prompt = req.SystemPrompt + "\n\n" + prompt
	}
	if len(prompt) > maxArgPrompt {
		return nil, errors.New("agentcli: prompt too long for opencode's argument-only input")
	}
	if strings.HasPrefix(prompt, "-") {
		prompt = "\n" + prompt
	}
	edit := "deny"
	if req.Policy == PolicyEdit {
		edit = "allow"
	}
	cfg := map[string]any{"permission": map[string]string{"edit": edit, "bash": "deny"}}
	if req.MCPURL != "" {
		if err := checkMCPURL(req.MCPURL); err != nil {
			return nil, err
		}
		cfg["mcp"] = map[string]any{mcpName: map[string]any{"type": "remote", "url": req.MCPURL, "enabled": true}}
	}
	inline, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	args := []string{"run", "--format", "json"}
	if req.SessionID != "" {
		args = append(args, "-s", req.SessionID)
	}
	if req.Model != "" {
		args = append(args, "-m", req.Model)
	}
	if req.Effort != "" {
		if err := checkEffort(req.Effort); err != nil {
			return nil, err
		}
		// `opencode run --help`: --variant, "provider-specific reasoning effort".
		args = append(args, "--variant", req.Effort)
	}
	args = append(args, prompt)
	return newCmd(path, args, req, "OPENCODE_CONFIG_CONTENT="+string(inline)), nil
}

type opencodeLine struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionID"`
	Part      struct {
		Text   string `json:"text"`
		Tool   string `json:"tool"`
		CallID string `json:"callID"`
		State  struct {
			Status string          `json:"status"`
			Input  json.RawMessage `json:"input"`
			Output string          `json:"output"`
			Error  string          `json:"error"`
		} `json:"state"`
		Tokens struct {
			Input  int `json:"input"`
			Output int `json:"output"`
		} `json:"tokens"`
	} `json:"part"`
	Error struct {
		Name string `json:"name"`
		Data struct {
			Message string `json:"message"`
		} `json:"data"`
	} `json:"error"`
}

type opencodeParser struct{ session string }

func (p *opencodeParser) Feed(line []byte) []Event {
	var l opencodeLine
	if json.Unmarshal(line, &l) != nil || l.Type == "" {
		return nil
	}
	var out []Event
	if l.SessionID != "" && l.SessionID != p.session {
		p.session = l.SessionID
		out = append(out, Event{Kind: KindSession, SessionID: l.SessionID})
	}
	part := l.Part
	switch l.Type {
	case "text":
		if part.Text != "" {
			out = append(out, Event{Kind: KindText, Text: part.Text})
		}
	case "reasoning":
		if part.Text != "" {
			out = append(out, Event{Kind: KindThinking, Text: part.Text})
		}
	case "tool_use": // emitted once, when the tool has finished or failed
		out = append(out, Event{Kind: KindToolCall, Tool: part.Tool, ToolID: part.CallID, Args: string(part.State.Input)},
			Event{Kind: KindToolResult, Tool: part.Tool, ToolID: part.CallID, Result: part.State.Output, Err: part.State.Error})
	case "step_finish":
		out = append(out, Event{Kind: KindUsage, InputTokens: part.Tokens.Input, OutputTokens: part.Tokens.Output})
	case "error":
		msg := l.Error.Data.Message
		if msg == "" {
			msg = l.Error.Name
		}
		out = append(out, Event{Kind: KindError, Err: msg})
	}
	return out
}
