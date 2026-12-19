package chat

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	labstore "candle/lab/store"
)

func saved(t *testing.T, s *Store, id, title string, updated int64) *Thread {
	t.Helper()
	th := &Thread{ID: id, Title: title, Provider: "claude", Created: 1, Updated: updated,
		Messages: []Message{{ID: "m", Role: RoleUser, Parts: []Part{{Kind: PartText, Text: "hello  \nworld"}}}}}
	if err := s.Save(th); err != nil {
		t.Fatal(err)
	}
	return th
}

func TestSaveLoadRoundTrip(t *testing.T) {
	s := NewStore(t.TempDir())
	want := saved(t, s, "c_1", "T", 5)
	got, err := s.Load("c_1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != Version || got.Title != "T" || got.Messages[0].Parts[0].Text != "hello  \nworld" {
		t.Errorf("loaded %+v, saved %+v", got, want)
	}
	if p, _ := s.Path("c_1"); filepath.Base(filepath.Dir(p)) != "chats" || filepath.Base(p) != "c_1.json" {
		t.Errorf("path %q", p)
	}
	if _, err := s.Load("missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Load(missing) = %v", err)
	}
}

func TestSaveIsAtomicAndLeavesNoTemp(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	saved(t, s, "a", "one", 1)
	saved(t, s, "a", "two", 2) // overwrite
	if got, _ := s.Load("a"); got.Title != "two" {
		t.Errorf("title %q", got.Title)
	}
	// a rename that cannot happen (a directory is in the way) keeps the old state and leaves no temp file
	if err := os.Mkdir(filepath.Join(dir, "chats", "b.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(&Thread{ID: "b"}); err == nil {
		t.Error("Save over a directory succeeded")
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "chats"))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Errorf("temp file left: %s", e.Name())
		}
	}
}

func TestIDsCannotEscape(t *testing.T) {
	s := NewStore(t.TempDir())
	bad := []string{"", "..", "../x", "a/b", `a\b`, "a.b", "/etc/passwd", "con", "NUL", "Com1", "lpt9", "a b", "é", strings.Repeat("a", 129)}
	for _, id := range bad {
		if err := CheckID(id); !errors.Is(err, ErrBadID) {
			t.Errorf("CheckID(%q) = %v", id, err)
		}
		if err := s.Save(&Thread{ID: id}); !errors.Is(err, ErrBadID) {
			t.Errorf("Save(%q) = %v", id, err)
		}
		if _, err := s.Load(id); !errors.Is(err, ErrBadID) {
			t.Errorf("Load(%q) = %v", id, err)
		}
		if err := s.Delete(id); !errors.Is(err, ErrBadID) {
			t.Errorf("Delete(%q) = %v", id, err)
		}
		if err := s.Rename(id, "x"); !errors.Is(err, ErrBadID) {
			t.Errorf("Rename(%q) = %v", id, err)
		}
	}
	for _, id := range []string{"a", "c0123456789abcdef", "A_b-9", strings.Repeat("a", 128)} {
		if err := CheckID(id); err != nil {
			t.Errorf("CheckID(%q) = %v", id, err)
		}
	}
}

// The lab's snapshot store has the same rule; the two must not drift apart.
func TestCheckIDMatchesLabStore(t *testing.T) {
	for _, id := range []string{"", "a", "../a", "con", "COM9", "x.y", "ok-1_", strings.Repeat("z", 129), "a\x00b", "ü"} {
		if (CheckID(id) == nil) != (labstore.CheckID(id) == nil) {
			t.Errorf("CheckID(%q) disagrees with lab/store", id)
		}
	}
}

func TestListNewestFirstWithSnippets(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	if got, err := s.List(); got != nil || err != nil {
		t.Fatalf("empty List = %v, %v", got, err)
	}
	saved(t, s, "old", "Old", 1)
	b := saved(t, s, "new", "New", 9)
	b.Pinned = true
	b.Messages = append(b.Messages, Message{ID: "r", Role: RoleAssistant, Parts: []Part{{Kind: PartText, Text: strings.Repeat("w ", 100)}, {Kind: PartTool, Tool: &ToolCall{ID: "t"}}}})
	_ = s.Save(b)
	saved(t, s, "tie", "Tie", 9)
	os.WriteFile(filepath.Join(dir, "chats", "notes.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "chats", ".tmp-123"), []byte("x"), 0o644)
	got, err := s.List()
	if err != nil || len(got) != 3 {
		t.Fatalf("List = %+v, %v", got, err)
	}
	if got[0].ID != "new" || got[1].ID != "tie" || got[2].ID != "old" {
		t.Errorf("order = %s %s %s", got[0].ID, got[1].ID, got[2].ID)
	}
	if !got[0].Pinned || got[0].Provider != "claude" || !strings.HasSuffix(got[0].Snippet, "…") || len([]rune(got[0].Snippet)) != snippetRunes {
		t.Errorf("summary = %+v", got[0])
	}
	if got[2].Snippet != "hello world" {
		t.Errorf("snippet = %q", got[2].Snippet)
	}
}

func TestListReportsCorruptFilesAndKeepsTheRest(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	saved(t, s, "good", "Good", 1)
	os.WriteFile(filepath.Join(dir, "chats", "junk.json"), []byte("{not json"), 0o644)
	os.WriteFile(filepath.Join(dir, "chats", "liar.json"), []byte(`{"id":"other"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "chats", "future.json"), []byte(`{"id":"future","version":99}`), 0o644)
	got, err := s.List()
	if len(got) != 1 || got[0].ID != "good" {
		t.Errorf("List = %+v", got)
	}
	if !errors.Is(err, ErrCorrupt) || !errors.Is(err, ErrVersion) {
		t.Errorf("err = %v", err)
	}
}

func TestRenameAndDelete(t *testing.T) {
	s := NewStore(t.TempDir())
	saved(t, s, "a", "Old", 1)
	if err := s.Rename("a", "  New \n title  "); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Load("a"); got.Title != "New title" || got.Updated != 1 {
		t.Errorf("after rename %+v", got)
	}
	if err := s.Rename("a", " \n"); !errors.Is(err, ErrEmptyTitle) {
		t.Errorf("empty rename = %v", err)
	}
	if err := s.Rename("zz", "x"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("rename missing = %v", err)
	}
	if err := s.Delete("a"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("a"); err != nil {
		t.Errorf("second delete = %v", err)
	}
	if _, err := s.Load("a"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Load after delete = %v", err)
	}
}

func TestLoadSettlesATurnCutShortByACrash(t *testing.T) {
	s := NewStore(t.TempDir())
	th := NewThread("claude", "", "")
	th.BeginTurn("q", nil)
	th.Apply(Event{Kind: EvText, Text: "half an ans", Delta: true})
	th.Apply(Event{Kind: EvToolCall, Tool: "Read", ToolID: "a"})
	if err := s.Save(th); err != nil { // the process dies here
		t.Fatal(err)
	}
	got, err := s.Load(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	m := got.Messages[1]
	if m.Streaming || m.Err != "interrupted" || m.Parts[0].Text != "half an ans" || m.Parts[1].Tool.State != ToolError {
		t.Errorf("settled message = %+v", m)
	}
	if got.Messages[0].Parts[0].Text != "q" {
		t.Error("user message lost")
	}
}

func TestThreadJSONGolden(t *testing.T) {
	fixClock(t)
	th := NewThread("claude", "opus", "/w/indicators")
	th.BeginTurn("Why did price reject here?", []Attachment{{Kind: "symbol", Label: "BTCUSDT.P 5m", Data: map[string]any{"symbol": "BTCUSDT.P", "interval": "5m"}}})
	for _, e := range []Event{
		{Kind: EvSession, SessionID: "sess-1"},
		{Kind: EvText, Text: "Looking", Delta: true}, {Kind: EvText, Text: "Looking"},
		{Kind: EvToolCall, Tool: "mcp__flow__chart_state", ToolID: "t1", Args: `{"symbol":"BTCUSDT.P","api_key":"x"}`},
		{Kind: EvToolResult, ToolID: "t1", Result: `{"last":100}`},
		{Kind: EvText, Text: "It rejected the **POC**."},
		{Kind: EvDone, CostUSD: 0.0123},
	} {
		th.Apply(e)
	}
	got, err := json.MarshalIndent(th, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	golden := filepath.Join("testdata", "thread.golden.json")
	if *update {
		os.MkdirAll("testdata", 0o755)
		os.WriteFile(golden, got, 0o644)
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("thread JSON changed; rerun with -update if intended:\n%s", got)
	}
	var back Thread
	if err := json.Unmarshal(want, &back); err != nil {
		t.Fatal(err)
	}
	again, _ := json.MarshalIndent(&back, "", "  ")
	if !bytes.Equal(append(again, '\n'), want) {
		t.Error("golden does not survive a round trip")
	}
}
