package agentcli

import (
	"context"
	"encoding/json"
	"os/exec"
	"strconv"
	"strings"
)

// Codex drives `codex exec --json` (OpenAI Codex CLI).
//
// MCP: Flow's server is added for this one invocation with -c
// mcp_servers.flow.url=..., so ~/.codex/config.toml is never touched.
type Codex struct{ binary }

func (Codex) Name() string { return "codex" }

func (c Codex) Probe(ctx context.Context) (Info, error) { return probe(ctx, "codex", c.binary) }

func (Codex) NewParser() Parser { return &codexParser{open: map[string]bool{}} }

func (c Codex) Command(req Request) (*exec.Cmd, error) {
	path, err := c.resolve("codex")
	if err != nil {
		return nil, err
	}
	sandbox := "read-only"
	if req.Policy == PolicyEdit {
		sandbox = "workspace-write"
	}
	args := []string{"exec"}
	if req.SessionID != "" {
		// `exec resume` has no -s; the same setting goes through -c.
		args = append(args, "resume", "--json", "--skip-git-repo-check", "-c", "sandbox_mode="+strconv.Quote(sandbox))
	} else {
		args = append(args, "--json", "--skip-git-repo-check", "-s", sandbox)
	}
	if req.Model != "" {
		args = append(args, "-m", req.Model)
	}
	if req.Effort != "" {
		if err := checkEffort(req.Effort); err != nil {
			return nil, err
		}
		// `codex exec --help` names this key in --remote: "-c model_reasoning_effort".
		args = append(args, "-c", "model_reasoning_effort="+strconv.Quote(req.Effort))
	}
	if req.MCPURL != "" {
		if err := checkMCPURL(req.MCPURL); err != nil {
			return nil, err
		}
		args = append(args,
			"-c", "mcp_servers."+mcpName+".url="+strconv.Quote(req.MCPURL),
			"-c", "mcp_servers."+mcpName+".default_tools_approval_mode=\"approve\"")
	}
	prompt := req.Prompt
	if req.SessionID != "" {
		args = append(args, req.SessionID, "-")
	} else {
		args = append(args, "-")
		if req.SystemPrompt != "" { // codex exec has no system-prompt flag
			prompt = req.SystemPrompt + "\n\n" + prompt
		}
	}
	cmd := newCmd(path, args, req)
	cmd.Stdin = strings.NewReader(prompt)
	return cmd, nil
}

type codexItem struct {
	ID               string          `json:"id"`
	Type             string          `json:"type"`
	Text             string          `json:"text"`
	Command          string          `json:"command"`
	AggregatedOutput string          `json:"aggregated_output"`
	ExitCode         *int            `json:"exit_code"`
	Server           string          `json:"server"`
	Tool             string          `json:"tool"`
	Arguments        json.RawMessage `json:"arguments"`
	Result           *struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	} `json:"result"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	Message string          `json:"message"`
	Query   string          `json:"query"`
	Changes json.RawMessage `json:"changes"`
	Status  string          `json:"status"`
}

type codexLine struct {
	Type     string    `json:"type"`
	ThreadID string    `json:"thread_id"`
	Item     codexItem `json:"item"`
	Usage    struct {
		In  int `json:"input_tokens"`
		Out int `json:"output_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	Message string `json:"message"`
}

type codexParser struct{ open map[string]bool } // tool items already announced

func (p *codexParser) Feed(line []byte) []Event {
	var l codexLine
	if json.Unmarshal(line, &l) != nil {
		return nil
	}
	switch l.Type {
	case "thread.started":
		return []Event{{Kind: KindSession, SessionID: l.ThreadID}}
	case "turn.completed":
		return []Event{{Kind: KindUsage, InputTokens: l.Usage.In, OutputTokens: l.Usage.Out}}
	case "turn.failed":
		if l.Error != nil {
			return []Event{{Kind: KindError, Err: l.Error.Message}}
		}
		return []Event{{Kind: KindError, Err: "turn failed"}}
	case "error":
		return []Event{{Kind: KindError, Err: l.Message}}
	case "item.started", "item.updated", "item.completed":
		return p.item(l.Type == "item.completed", l.Item)
	}
	return nil
}

func (p *codexParser) item(done bool, it codexItem) []Event {
	switch it.Type {
	case "agent_message":
		if done && it.Text != "" {
			return []Event{{Kind: KindText, Text: it.Text}}
		}
	case "reasoning":
		if done && it.Text != "" {
			return []Event{{Kind: KindThinking, Text: it.Text}}
		}
	case "error":
		if done {
			return []Event{{Kind: KindError, Err: it.Message}}
		}
	case "command_execution", "mcp_tool_call", "web_search", "file_change":
		return p.tool(done, it)
	}
	return nil
}

func (p *codexParser) tool(done bool, it codexItem) []Event {
	call := Event{Kind: KindToolCall, ToolID: it.ID, Tool: it.Type}
	switch it.Type {
	case "command_execution":
		call.Tool, call.Args = "shell", it.Command
	case "mcp_tool_call":
		call.Tool, call.Args = it.Server+"."+it.Tool, string(it.Arguments)
	case "web_search":
		call.Args = it.Query
	case "file_change":
		call.Args = string(it.Changes)
	}
	var out []Event
	if !p.open[it.ID] {
		p.open[it.ID] = true
		out = append(out, call)
	}
	if !done {
		return out
	}
	delete(p.open, it.ID)
	res := Event{Kind: KindToolResult, ToolID: it.ID, Tool: call.Tool, Result: it.AggregatedOutput}
	if it.Result != nil {
		var parts []string
		for _, c := range it.Result.Content {
			parts = append(parts, c.Text)
		}
		res.Result = strings.Join(parts, "\n")
	}
	switch {
	case it.Error != nil:
		res.Err = it.Error.Message
	case it.ExitCode != nil && *it.ExitCode != 0:
		res.Err = "exit code " + strconv.Itoa(*it.ExitCode)
	case it.Status == "failed":
		res.Err = "failed"
	}
	return append(out, res)
}
