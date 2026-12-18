// Package agentcli drives the user's own coding-agent CLI (Codex, OpenCode,
// Claude Code) as a subprocess in its non-interactive JSON streaming mode and
// turns its output into normalized events.
//
// Flow holds no model keys and calls no model API. Each CLI keeps using its own
// login: this package never reads, copies or rewrites a CLI's credentials or
// config directories, and it points the CLI at Flow's loopback MCP server with
// per-invocation flags or environment only.
//
// The package is headless: no UI imports, safe to use from tests and tools.
package agentcli

import (
	"context"
	"errors"
	"os/exec"
	"time"
)

// Kind is the type of a normalized Event.
type Kind string

const (
	KindText       Kind = "text"        // assistant message text
	KindThinking   Kind = "thinking"    // reasoning summary
	KindToolCall   Kind = "tool_call"   // the agent started a tool
	KindToolResult Kind = "tool_result" // a tool finished
	KindSession    Kind = "session"     // the CLI's session id, for resume
	KindUsage      Kind = "usage"       // token counts
	KindError      Kind = "error"       // CLI, model or process error
	KindDone       Kind = "done"        // emitted once by the Runner when the process ends
)

// Event is one normalized item from a CLI's output stream.
type Event struct {
	Kind      Kind
	Text      string // text, thinking
	Tool      string // tool name, for tool_call and tool_result
	ToolID    string // correlates a tool_call with its tool_result when the CLI gives an id
	Args      string // tool arguments as JSON or the command line
	Result    string // tool output
	SessionID string // session
	Err       string // error; also set on a failed tool_result and on a done that ended in failure

	InputTokens  int // usage
	OutputTokens int // usage

	Raw []byte // the source line, kept for debugging
}

// Policy is what the agent may do in the working directory. Flow never asks a
// CLI to bypass its sandbox or approvals.
type Policy int

const (
	// PolicyReadOnly lets the agent read files and call Flow's MCP tools.
	PolicyReadOnly Policy = iota
	// PolicyEdit also lets it edit files under Request.Dir (the indicators folder).
	PolicyEdit
)

// Request is one prompt to one CLI.
type Request struct {
	Prompt       string
	Dir          string   // working directory, the indicators folder
	MCPURL       string   // Flow's loopback MCP endpoint, e.g. http://127.0.0.1:19836/mcp
	SessionID    string   // resume this session when set
	Model        string   // CLI-specific model name; empty means the CLI's default
	SystemPrompt string   // extra instructions, where the CLI supports them
	Policy       Policy   // zero value is read-only
	AllowedTools []string // extra tool allow-list entries, where the CLI supports them (Claude Code)
	Env          []string // extra KEY=VALUE entries appended to the inherited environment
	Timeout      time.Duration
}

// Info describes an installed CLI.
type Info struct {
	Name      string
	Path      string
	Version   string
	Installed bool
}

// Parser turns one line of a CLI's stdout into events. It may keep state, so
// use one parser per run. Lines that are not understood yield no events.
type Parser interface {
	Feed(line []byte) []Event
}

// Adapter knows how to run one CLI.
type Adapter interface {
	Name() string
	// Probe runs only `<cli> --version` and reports what it found.
	Probe(ctx context.Context) (Info, error)
	// Command builds the process for req without starting it. The prompt is
	// passed on stdin or as a single argv element, never through a shell.
	Command(req Request) (*exec.Cmd, error)
	NewParser() Parser
}

var (
	// ErrUnsupported is returned by adapters for CLIs Flow cannot drive yet.
	ErrUnsupported = errors.New("agentcli: this CLI is not supported yet")
	// ErrNotInstalled is returned when the CLI binary cannot be found.
	ErrNotInstalled = errors.New("agentcli: CLI not installed")
)
