// Package chat is the headless model under Flow's AI chat: threads of
// messages, a reducer that turns agentcli events into thread state, a file
// store and a controller that runs one turn at a time through the user's own
// CLI. It imports no UI and no network code; the screens are built on top.
package chat

// Version is the thread file format. A file with a higher version is refused.
const Version = 1

// Role is who wrote a message.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// PartKind says which field of a Part is set.
type PartKind string

const (
	PartText       PartKind = "text"       // Text, markdown for the assistant
	PartTool       PartKind = "tool"       // Tool
	PartStatus     PartKind = "status"     // Text, transient progress; dropped when the turn ends
	PartAttachment PartKind = "attachment" // Attach, a chart context chip on a user message
)

// ToolState is where a tool call is.
type ToolState string

const (
	ToolRunning ToolState = "running"
	ToolOK      ToolState = "ok"
	ToolError   ToolState = "error"
)

// Thread is one conversation. The JSON form is the file the store keeps.
type Thread struct {
	Version    int       `json:"version"`
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	Provider   string    `json:"provider"` // agentcli adapter name
	Model      string    `json:"model,omitempty"`
	Effort     string    `json:"effort,omitempty"`     // reasoning effort the CLI is asked for; empty is its default
	Dir        string    `json:"dir,omitempty"`        // the CLI's working directory
	CLISession string    `json:"cliSession,omitempty"` // the CLI's own session id, for resume
	Created    int64     `json:"created"`              // unix ms
	Updated    int64     `json:"updated"`              // unix ms
	Pinned     bool      `json:"pinned,omitempty"`
	Messages   []Message `json:"messages"`
}

// Message is one turn's side of the conversation.
type Message struct {
	ID      string  `json:"id"`
	Role    Role    `json:"role"`
	Parts   []Part  `json:"parts"`
	At      int64   `json:"at"`                // unix ms
	Cost    float64 `json:"cost,omitempty"`    // USD, when the CLI reports it
	Err     string  `json:"err,omitempty"`     // why the turn failed
	Stopped bool    `json:"stopped,omitempty"` // the user stopped the turn

	// Streaming is true from the start of an assistant turn until it is done.
	// A file loaded with it set was cut short by a crash; the store settles it.
	Streaming bool `json:"streaming,omitempty"`
}

// Part is one block of a message.
type Part struct {
	Kind   PartKind    `json:"kind"`
	Text   string      `json:"text,omitempty"`
	Tool   *ToolCall   `json:"tool,omitempty"`
	Attach *Attachment `json:"attach,omitempty"`

	streamed bool // text built from deltas, not yet confirmed by the full message
}

// ToolCall is one tool the agent used.
type ToolCall struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Summary   string    `json:"summary"`            // short human line, see Summarize
	ArgsJSON  string    `json:"argsJson,omitempty"` // arguments with secrets redacted
	State     ToolState `json:"state"`
	Result    string    `json:"result,omitempty"`    // output, cut to MaxResultBytes
	Truncated bool      `json:"truncated,omitempty"` // Result was cut
}

// Attachment is a chart context chip: what the user was looking at.
type Attachment struct {
	Kind  string         `json:"kind"` // symbol, range, snapshot, drawing or note
	Label string         `json:"label"`
	Data  map[string]any `json:"data,omitempty"`
}

// Clone is a deep copy that shares nothing mutable with t.
func (t *Thread) Clone() *Thread {
	c := *t
	c.Messages = make([]Message, len(t.Messages))
	for i, m := range t.Messages {
		m.Parts = make([]Part, len(t.Messages[i].Parts))
		for j, p := range t.Messages[i].Parts {
			if p.Tool != nil {
				tc := *p.Tool
				p.Tool = &tc
			}
			if p.Attach != nil {
				a := *p.Attach
				a.Data = cloneMap(a.Data)
				p.Attach = &a
			}
			m.Parts[j] = p
		}
		c.Messages[i] = m
	}
	return &c
}

func cloneMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	c := make(map[string]any, len(m))
	for k, v := range m {
		c[k] = v
	}
	return c
}
