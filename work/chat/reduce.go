package chat

import (
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"candle/agentcli"
)

// EventKind is the kind of a chat Event.
type EventKind string

const (
	EvText       EventKind = "text"
	EvStatus     EventKind = "status"
	EvToolCall   EventKind = "tool_call"
	EvToolResult EventKind = "tool_result"
	EvSession    EventKind = "session"
	EvError      EventKind = "error"
	EvCost       EventKind = "cost"
	EvDone       EventKind = "done"
)

// Event is what the reducer reads. It is agentcli.Event narrowed to what the
// thread needs, so the reducer does not move when the CLI layer grows.
type Event struct {
	Kind      EventKind
	Text      string // text, status
	Delta     bool   // text is a streamed fragment, to be confirmed by the full message later
	Tool      string // tool_call, tool_result
	ToolID    string
	Args      string
	Result    string
	SessionID string
	Err       string  // error; failure on tool_result and done
	CostUSD   float64 // cost, done
	Stopped   bool    // done: the user stopped the turn, Err is not a failure
}

// FromAgent converts a CLI event. It reports false for kinds that change
// nothing in a thread (usage without a cost, and any kind added later), so callers can ignore
// what they do not know.
func FromAgent(ev agentcli.Event) (Event, bool) {
	switch ev.Kind {
	case agentcli.KindText:
		return Event{Kind: EvText, Text: ev.Text, Delta: ev.Delta}, true
	case agentcli.KindThinking:
		return Event{Kind: EvStatus, Text: ev.Text}, true
	case agentcli.KindToolCall:
		return Event{Kind: EvToolCall, Tool: ev.Tool, ToolID: ev.ToolID, Args: ev.Args}, true
	case agentcli.KindToolResult:
		return Event{Kind: EvToolResult, Tool: ev.Tool, ToolID: ev.ToolID, Result: ev.Result, Err: ev.Err}, true
	case agentcli.KindStatus:
		return Event{Kind: EvStatus, Text: ev.Text}, true
	case agentcli.KindPermissionDenied:
		// Kept as a finished, failed tool row so the denial stays visible
		// after the turn ends (status lines are dropped on done).
		return Event{Kind: EvToolResult, Tool: ev.Tool, Err: "permission denied"}, true
	case agentcli.KindUsage:
		if ev.CostUSD > 0 {
			return Event{Kind: EvCost, CostUSD: ev.CostUSD}, true
		}
	case agentcli.KindSession:
		return Event{Kind: EvSession, SessionID: ev.SessionID}, true
	case agentcli.KindError:
		return Event{Kind: EvError, Err: ev.Err}, true
	case agentcli.KindDone:
		return Event{Kind: EvDone, Err: ev.Err, SessionID: ev.SessionID}, true
	}
	return Event{}, false
}

// Clock and ids are variables so tests can fix them.
var (
	now   = time.Now
	newID = func() string {
		var b [8]byte
		_, _ = rand.Read(b[:])
		return hex.EncodeToString(b[:])
	}
)

func nowMS() int64 { return now().UnixMilli() }

// NewThread is an empty thread for provider.
func NewThread(provider, model, dir string) *Thread {
	t := nowMS()
	return &Thread{Version: Version, ID: "c" + newID(), Provider: provider, Model: model, Dir: dir, Created: t, Updated: t}
}

// MaxTitleRunes bounds a derived title.
const MaxTitleRunes = 60

// DeriveTitle is the first non-empty line of text, spaces collapsed and cut to
// MaxTitleRunes with an ellipsis.
func DeriveTitle(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if line = strings.Join(strings.Fields(line), " "); line != "" {
			if r := []rune(line); len(r) > MaxTitleRunes {
				line = string(r[:MaxTitleRunes-1]) + "…"
			}
			return line
		}
	}
	return ""
}

// BeginTurn appends the user's message, with attach as chips after the text,
// and an empty assistant message that Apply fills. It names an untitled thread
// after the words.
func (t *Thread) BeginTurn(prompt string, attach []Attachment) {
	at := nowMS()
	parts := []Part{{Kind: PartText, Text: prompt}}
	for i := range attach {
		a := attach[i]
		a.Data = cloneMap(a.Data)
		parts = append(parts, Part{Kind: PartAttachment, Attach: &a})
	}
	t.Messages = append(t.Messages,
		Message{ID: newID(), Role: RoleUser, Parts: parts, At: at},
		Message{ID: newID(), Role: RoleAssistant, At: at, Streaming: true})
	if t.Title == "" {
		t.Title = DeriveTitle(prompt)
	}
	t.Updated = at
}

// current is the assistant message being streamed, started when create is set
// and there is none.
func (t *Thread) current(create bool) *Message {
	if n := len(t.Messages); n > 0 && t.Messages[n-1].Role == RoleAssistant && t.Messages[n-1].Streaming {
		return &t.Messages[n-1]
	}
	if !create {
		return nil
	}
	t.Messages = append(t.Messages, Message{ID: newID(), Role: RoleAssistant, At: nowMS(), Streaming: true})
	return &t.Messages[len(t.Messages)-1]
}

// Apply folds one event into the thread:
//
//   - text appends to the assistant message; a delta extends the open streamed
//     text part, a full message that repeats streamed text confirms it instead
//     of adding it twice, any other full message is a new paragraph;
//   - status replaces the trailing status line; it is dropped when the turn ends;
//   - tool_call adds a running tool, tool_result completes it by id (by name
//     when the CLI gives no id; an unmatched result is kept as a finished tool);
//   - session stores the CLI's session id; error sets the message's error;
//   - done settles the message: running tools end as errors, status lines go,
//     cost and session id are kept.
func (t *Thread) Apply(ev Event) {
	t.Updated = nowMS()
	if ev.Kind == EvSession {
		t.setSession(ev.SessionID)
		return
	}
	m := t.current(ev.Kind != EvDone)
	if m == nil {
		t.setSession(ev.SessionID)
		return
	}
	switch ev.Kind {
	case EvText:
		m.addText(ev)
	case EvStatus:
		if ev.Text == "" {
			return
		}
		if n := len(m.Parts); n > 0 && m.Parts[n-1].Kind == PartStatus {
			m.Parts[n-1].Text = ev.Text
		} else {
			m.Parts = append(m.Parts, Part{Kind: PartStatus, Text: ev.Text})
		}
	case EvToolCall:
		m.addTool(ev)
	case EvToolResult:
		m.endTool(ev)
	case EvError:
		m.addErr(ev.Err)
	case EvCost:
		m.Cost += ev.CostUSD
	case EvDone:
		t.setSession(ev.SessionID)
		m.finish(ev)
	}
}

func (t *Thread) setSession(id string) {
	if id != "" {
		t.CLISession = id
	}
}

func (m *Message) addErr(e string) {
	switch {
	case e == "" || strings.Contains(m.Err, e):
	case m.Err == "":
		m.Err = e
	default:
		m.Err += "\n" + e
	}
}

func (m *Message) addText(ev Event) {
	if ev.Text == "" {
		return
	}
	last := len(m.Parts) - 1
	if ev.Delta {
		if last >= 0 && m.Parts[last].Kind == PartText && m.Parts[last].streamed {
			m.Parts[last].Text += ev.Text
		} else {
			m.Parts = append(m.Parts, Part{Kind: PartText, Text: ev.Text, streamed: true})
		}
		return
	}
	full := strings.TrimSpace(ev.Text)
	for i := range m.Parts { // the full message for text already streamed
		p := &m.Parts[i]
		if p.Kind != PartText || !p.streamed {
			continue
		}
		if streamed := strings.TrimSpace(p.Text); streamed == full || strings.HasPrefix(full, streamed) {
			p.Text, p.streamed = ev.Text, false
			return
		}
	}
	if last >= 0 && m.Parts[last].Kind == PartText {
		m.Parts[last].Text += "\n\n" + ev.Text
		return
	}
	m.Parts = append(m.Parts, Part{Kind: PartText, Text: ev.Text})
}

func (m *Message) addTool(ev Event) {
	id := ev.ToolID
	if id == "" {
		id = m.ID + "-" + strconv.Itoa(len(m.Parts))
	}
	args, _ := cut(RedactArgs(ev.Args), MaxArgsBytes)
	m.Parts = append(m.Parts, Part{Kind: PartTool, Tool: &ToolCall{
		ID: id, Name: ev.Tool, Summary: Summarize(ev.Tool, ev.Args), ArgsJSON: args, State: ToolRunning}})
}

// endTool completes the running tool the result belongs to.
func (m *Message) endTool(ev Event) {
	var tc *ToolCall
	for i := len(m.Parts) - 1; i >= 0; i-- {
		c := m.Parts[i].Tool
		if c == nil || c.State != ToolRunning {
			continue
		}
		if ev.ToolID != "" && c.ID == ev.ToolID || ev.ToolID == "" && (ev.Tool == "" || c.Name == ev.Tool) {
			tc = c
			break
		}
	}
	if tc == nil { // a result for a call we never saw
		name := ev.Tool
		if name == "" {
			name = "tool"
		}
		tc = &ToolCall{ID: ev.ToolID, Name: name, Summary: Summarize(name, "")}
		m.Parts = append(m.Parts, Part{Kind: PartTool, Tool: tc})
	}
	tc.State = ToolOK
	if ev.Err != "" {
		tc.State = ToolError
	}
	res := ev.Result
	if res == "" {
		res = ev.Err
	}
	tc.Result, tc.Truncated = cut(res, MaxResultBytes)
}

func (m *Message) finish(ev Event) {
	m.Streaming = false
	m.Cost += ev.CostUSD
	switch {
	case ev.Stopped:
		m.Stopped = true
	default:
		m.addErr(ev.Err)
	}
	kept := m.Parts[:0]
	for _, p := range m.Parts {
		if p.Kind == PartStatus {
			continue
		}
		if p.Tool != nil && p.Tool.State == ToolRunning {
			p.Tool.State = ToolError
			if p.Tool.Result == "" {
				p.Tool.Result = "interrupted"
			}
		}
		p.streamed = false
		kept = append(kept, p)
	}
	m.Parts = kept
}
