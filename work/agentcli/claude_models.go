package agentcli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

// ListModels asks Claude Code which models it offers, the way the Agent SDK's
// query.supportedModels() does: a control request on the CLI's stream-json
// protocol. A user message is never sent, so no model runs and no usage is
// spent; the CLI answers from its own settings, and it may read its own
// account to do it.
//
//	claude -p --output-format stream-json --verbose --input-format stream-json \
//	       --strict-mcp-config --no-session-persistence
//	stdin  {"type":"control_request","request_id":"flow-models-1","request":{"subtype":"initialize"}}
//	stdout {"type":"control_response","response":{"subtype":"success","request_id":"flow-models-1",
//	         "response":{"models":[...],"commands":[...],"account":{...},"claude_code_version":"2.1.346",...}}}
//
// Observed against Claude Code 2.1.346 (about 1 s, 55 KB with the user's
// skills in "commands", so the response is one long line). Each entry of
// models:
//
//	{"value":"opus","resolvedModel":"claude-opus-5-5","displayName":"Opus 5.5",
//	 "description":"For complex work and everyday tasks",
//	 "supportsEffort":true,"supportedEffortLevels":["low","medium","high","xhigh","max"],
//	 "supportsAdaptiveThinking":true,"supportsFastMode":true,"supportsAutoMode":true,
//	 "supportsThinkingOff":false}
//
// "overflow":true marks the older models behind the SDK's "more" row, and a
// model that takes no effort has neither supportsEffort nor levels. The first
// entry is {"value":"default","displayName":"Default (recommended)",
// "description":"Opus 5.5 · For complex work and everyday tasks"}, the model
// the CLI picks itself. The account object (email, organization) is never read.
//
// The process is Flow's usual one: inherited environment, its own process
// group, and it is killed as soon as the answer is read.
func (c Claude) ListModels(ctx context.Context, dir string) ([]Model, error) {
	path, err := c.resolve("claude")
	if err != nil {
		return nil, err
	}
	cmd := newCmd(path, claudeControlArgs, Request{Dir: dir})
	raw, err := controlExchange(ctx, cmd, "flow-models-1", `{"subtype":"initialize"}`)
	if err != nil {
		return nil, fmt.Errorf("agentcli: claude models: %w", err)
	}
	return parseClaudeModels(raw)
}

// claudeControlArgs run Claude Code with the stream-json protocol and nothing
// that loads the user's MCP servers or writes a session.
var claudeControlArgs = []string{"-p", "--output-format", "stream-json", "--verbose", "--input-format", "stream-json",
	"--strict-mcp-config", "--no-session-persistence"}

// claudeModelInfo is one entry of the initialize response's models.
type claudeModelInfo struct {
	Value         string   `json:"value"`
	ResolvedModel string   `json:"resolvedModel"`
	DisplayName   string   `json:"displayName"`
	Description   string   `json:"description"`
	SupportsEff   bool     `json:"supportsEffort"`
	Levels        []string `json:"supportedEffortLevels"`
	Overflow      bool     `json:"overflow"`
}

// parseClaudeModels reads the initialize response's body.
func parseClaudeModels(body json.RawMessage) ([]Model, error) {
	var resp struct {
		Models []claudeModelInfo `json:"models"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("agentcli: claude models: %w", err)
	}
	var out []Model
	for _, m := range resp.Models {
		m := Model{ID: m.Value, Name: m.DisplayName, Description: m.Description, Legacy: m.Overflow, Efforts: claudeEfforts(m)}
		if m.ID == "default" {
			m.ID = ""
		}
		if m.Name == "" {
			m.Name = ModelNameFromID(firstNonEmpty(m.ID, "default"))
		}
		out = append(out, m)
	}
	if len(out) == 0 {
		return nil, errors.New("agentcli: claude listed no models")
	}
	return out, nil
}

func claudeEfforts(m claudeModelInfo) []string {
	if !m.SupportsEff {
		return nil
	}
	return m.Levels
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// controlExchange starts cmd, writes one control request line on its stdin
// and returns the "response" body of the control_response with the same id,
// then ends the process: stdin is closed and the process group stopped.
// Nothing else is ever written to the CLI.
func controlExchange(ctx context.Context, cmd *exec.Cmd, id, request string) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, modelsTimeout)
	defer cancel()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr := &tailBuffer{max: stderrCap}
	cmd.Stderr = stderr
	cmd.WaitDelay = killGrace
	setProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	type result struct {
		body json.RawMessage
		err  error
	}
	done := make(chan result, 1)
	go func() {
		r := bufio.NewReaderSize(stdout, 64<<10)
		for {
			line, err := readLine(r)
			if err != nil {
				done <- result{err: errors.New("the CLI ended without answering: " + strings.TrimSpace(stderr.String()))}
				return
			}
			var l struct {
				Type     string `json:"type"`
				Response struct {
					Subtype   string          `json:"subtype"`
					RequestID string          `json:"request_id"`
					Error     string          `json:"error"`
					Response  json.RawMessage `json:"response"`
				} `json:"response"`
			}
			if json.Unmarshal(line, &l) != nil || l.Type != "control_response" || l.Response.RequestID != id {
				continue
			}
			if l.Response.Subtype != "success" {
				done <- result{err: errors.New("the CLI refused: " + l.Response.Error)}
			} else {
				done <- result{body: l.Response.Response}
			}
			return
		}
	}()
	if _, err := io.WriteString(stdin, `{"type":"control_request","request_id":"`+id+`","request":`+request+"}\n"); err != nil {
		killGroup(cmd)
		_ = cmd.Wait()
		return nil, err
	}
	var res result
	select {
	case res = <-done:
	case <-ctx.Done():
		res.err = ctx.Err()
	}
	_ = stdin.Close()
	terminateGroup(cmd)
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	select {
	case <-exited:
	case <-time.After(killGrace):
		killGroup(cmd)
		<-exited
	}
	return res.body, res.err
}

// readLine reads one line of any length up to maxLine.
func readLine(r *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		chunk, more, err := r.ReadLine()
		if err != nil {
			return nil, err
		}
		if len(line)+len(chunk) <= maxLine {
			line = append(line, chunk...)
		}
		if !more {
			return line, nil
		}
	}
}
