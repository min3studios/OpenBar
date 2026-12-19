package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"candle/agentcli"
)

// fakeClaudeList is what Claude Code 2.1.346 answered (see agentcli's
// testdata), cut to a few models.
func fakeClaudeList() []agentcli.Model {
	all := []string{"low", "medium", "high", "xhigh", "max"}
	return []agentcli.Model{
		{ID: "", Name: "Default (recommended)", Description: "Opus 5.5 · For complex work and everyday tasks", Efforts: all},
		{ID: "opus", Name: "Opus 5.5", Description: "For complex work and everyday tasks", Efforts: all},
		{ID: "fable", Name: "Fable 5.2", Description: "For your toughest challenges", Efforts: all},
		{ID: "sonnet", Name: "Sonnet 5.5", Description: "Most efficient for simpler tasks", Efforts: all},
		{ID: "claude-opus-4-6", Name: "Opus 4.6", Description: "For complex work and everyday tasks", Efforts: []string{"low", "medium", "high", "max"}, Legacy: true},
		{ID: "claude-haiku-4-5-20251001", Name: "Haiku 4.5", Description: "Fastest for quick answers", Legacy: true},
	}
}

// fakeCodexList is what Codex 0.177.1 listed for the account (see agentcli's
// testdata).
func fakeCodexList() []agentcli.Model {
	efforts := []string{"low", "medium", "high", "xhigh", "max"}
	return []agentcli.Model{
		{ID: "gpt-6-luna", Name: "GPT-6-Luna", Description: "Fast and affordable model for easier tasks.", Efforts: efforts},
		{ID: "gpt-5.6-luna", Name: "GPT-5.6-Luna", Description: "Legacy fast model for simpler tasks.", Efforts: efforts, Legacy: true},
	}
}

// fakeOpenCodeList is a few of the 120 models `opencode models --verbose`
// listed for two providers.
func fakeOpenCodeList() []agentcli.Model {
	var out []agentcli.Model
	for i, name := range []string{"Big Pickle", "Claude Fable 5.2", "Claude Opus 5.5", "Claude Sonnet 5.5", "DeepSeek V4 Pro", "Gemini 3.8 Flash", "GLM-5.3", "GPT-5.5", "GPT-5.6 Sol", "GPT-6 Astra", "Qwen4 Coder", "Kimi K3"} {
		id := "opencode/" + strings.ToLower(strings.ReplaceAll(name, " ", "-"))
		m := agentcli.Model{ID: id, Name: name, Group: "opencode", Efforts: []string{"low", "medium", "high"}}
		if i == 0 {
			m.Efforts = nil
		}
		out = append(out, m)
	}
	for _, name := range []string{"Claude Haiku 5.5", "DeepSeek V4 Pro", "Kimi K3", "MiniMax M3"} {
		out = append(out, agentcli.Model{ID: "opencode-go/" + strings.ToLower(strings.ReplaceAll(name, " ", "-")), Name: name, Group: "opencode-go", Efforts: []string{"high", "max"}})
	}
	return out
}

// serve makes each CLI of the rig answer with its list in lists.
func (r *fakeRig) serve(lists map[string][]agentcli.Model) {
	r.cs.listModels = func(_ context.Context, name, _ string) ([]agentcli.Model, error) {
		if l := lists[name]; l != nil {
			return l, nil
		}
		return nil, errors.New("the CLI timed out")
	}
}

// listRig is a picker rig whose Claude Code answers with list; calls counts
// the requests.
func listRig(t *testing.T, list []agentcli.Model, scripts ...chatScript) (*fakeRig, *atomic.Int32) {
	r := pickerRig(t, scripts...)
	r.status["claude"] = providerStatus{Installed: true, AuthKnown: true, SignedIn: true, Version: "2.1.346"}
	var calls atomic.Int32
	r.cs.listModels = func(_ context.Context, name, dir string) ([]agentcli.Model, error) {
		calls.Add(1)
		if name != "claude" || filepath.Base(dir) != chatWorkspace {
			t.Errorf("asked %q in %q", name, dir)
		}
		if list == nil {
			return nil, errors.New("the CLI timed out")
		}
		return list, nil
	}
	return r, &calls
}

// The list a CLI gives is what the picker offers, with the names and the
// efforts it reports; the choice is checked against it.
func TestChatCatalogFromCLI(t *testing.T) {
	r, calls := listRig(t, fakeClaudeList())
	cs := r.cs
	cs.show()
	r.drain()
	if calls.Load() != 1 {
		t.Fatalf("asked %d times as the chat opened", calls.Load())
	}
	c := cs.catalog("claude")
	if c.state != catalogLive || len(c.models) != 6 {
		t.Fatalf("catalog %+v", c)
	}
	cs.setModel("opus")
	cs.setEffort("max")
	if got := cs.choice("claude", cs.model, cs.effort); got != "Claude Code · Opus 5.5 · 最高档" {
		t.Errorf("the button says %q", got)
	}
	cs.setModel("claude-haiku-4-5-20251001") // takes no effort
	if cs.effort != "" || cs.live.Effort != "" {
		t.Errorf("effort %q stayed on a model that takes none", cs.effort)
	}
	cs.setEffort("high")
	if cs.effort != "" {
		t.Error("an effort the model does not list was taken")
	}
	cs.setModel("claude-opus-4-6")
	cs.setEffort("xhigh") // 4.6 has low, medium, high and max
	if cs.effort != "" {
		t.Error("xhigh taken by a model that lacks it")
	}
	cs.setEffort("max")
	cs.setModel("sonnet") // all five
	if cs.effort != "max" {
		t.Errorf("effort %q lost on a model that takes it", cs.effort)
	}
}

// A list is kept with the CLI's version; a later run shows it at once, and
// still, labelled saved, when the CLI cannot be asked; with nothing saved the
// built-in defaults stand.
func TestChatCatalogSavedAndDefaults(t *testing.T) {
	r, _ := listRig(t, fakeClaudeList())
	r.cs.show()
	r.drain()
	var saved map[string]chatList
	b, err := os.ReadFile(filepath.Join(r.cs.dir, chatModelsFile))
	if err != nil || json.Unmarshal(b, &saved) != nil || saved["claude"].Version != "2.1.346" || len(saved["claude"].Models) != 6 {
		t.Fatalf("saved %s, %v", b, err)
	}

	// The next run: the CLI fails; the saved list is shown, and says so.
	r2, calls := listRig(t, nil)
	r2.cs.dir = r.cs.dir
	r2.cs.show()
	r2.drain()
	if calls.Load() != 1 {
		t.Errorf("asked %d times", calls.Load())
	}
	state, loading, failed := r2.cs.listStatus("claude")
	if state != catalogSaved || loading || !failed {
		t.Errorf("state %v loading %v failed %v", state, loading, failed)
	}
	if got := r2.cs.catalog("claude").modelName("opus"); got != "Opus 5.5" {
		t.Errorf("saved name %q", got)
	}

	// Nothing saved, nothing answered: the defaults.
	r3, _ := listRig(t, nil)
	r3.cs.show()
	r3.drain()
	state, _, failed = r3.cs.listStatus("claude")
	if c := r3.cs.catalog("claude"); state != catalogDefaults || !failed || len(c.models) != 3 || c.modelName("opus") != "Opus" {
		t.Errorf("defaults: %v %v %+v", state, failed, c)
	}
	// A damaged file is no list.
	r4, _ := listRig(t, nil)
	if err := os.WriteFile(filepath.Join(r4.cs.dir, chatModelsFile), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	r4.cs.show()
	r4.drain()
	if s, _, _ := r4.cs.listStatus("claude"); s != catalogDefaults {
		t.Errorf("state %v", s)
	}
}

// The request never runs on the main thread, a list got lately is not asked
// for again, a new version of the CLI is, and a CLI that is signed out or
// missing is not asked at all.
func TestChatCatalogRefresh(t *testing.T) {
	r, calls := listRig(t, fakeClaudeList())
	cs := r.cs
	var jobs []func()
	cs.async = func(f func()) { jobs = append(jobs, f) } // held, as a goroutine not yet run
	flush := func() {
		for len(jobs) > 0 {
			j := jobs
			jobs = nil
			for _, f := range j {
				f()
			}
			r.drain()
		}
	}
	cs.show()
	r.drain()
	if calls.Load() != 0 {
		t.Fatal("the CLI was asked on the main thread")
	}
	// The probe has run; its answer starts the request, which is held.
	held := jobs
	jobs = nil
	for _, f := range held {
		f()
	}
	r.drain()
	if _, loading, _ := cs.listStatus("claude"); !loading || calls.Load() != 0 {
		t.Errorf("loading %v, calls %d: want a request out and not yet run", loading, calls.Load())
	}
	cs.loadModels("claude") // one request at a time
	n := len(jobs)
	flush()
	if calls.Load() != 1 || n != 1 {
		t.Fatalf("calls %d, requests held %d", calls.Load(), n)
	}
	if _, loading, failed := cs.listStatus("claude"); loading || failed {
		t.Error("still loading")
	}
	cs.async = func(f func()) { f() }
	cs.loadModels("claude")
	if calls.Load() != 1 {
		t.Error("a list got a moment ago was asked for again")
	}
	st := r.status["claude"]
	st.Version = "2.2.0"
	cs.status["claude"] = st
	cs.loadModels("claude")
	r.drain()
	if calls.Load() != 2 || cs.lists["claude"].list.Version != "2.2.0" {
		t.Errorf("a new version was not asked for: %d calls", calls.Load())
	}
	cs.status["claude"] = providerStatus{Installed: true, AuthKnown: true, Version: "2.2.0"} // signed out
	cs.lists["claude"].gotAt = cs.lists["claude"].gotAt.Add(-chatModelsTTL * 2)
	cs.loadModels("claude")
	r.drain()
	if calls.Load() != 2 {
		t.Error("a signed-out CLI was asked")
	}
}

// A model saved before the lists, or one the CLI dropped, goes back to the
// CLI's own in a chat with no messages and stays in one that has some.
func TestChatCatalogDropsUnlistedModel(t *testing.T) {
	r, _ := listRig(t, fakeClaudeList())
	r.a.set.Chat = chatPrefs{"claude", "my-typed-model", "high"}
	r.cs.show()
	r.drain()
	if r.cs.model != "" || r.cs.effort != "high" || r.a.set.Chat != (chatPrefs{"claude", "", "high"}) {
		t.Errorf("chat %q %q, saved %+v", r.cs.model, r.cs.effort, r.a.set.Chat)
	}

	// A chat with a message keeps its model; the picker names it as saved.
	r, _ = listRig(t, nil, chatScript{events: []agentcli.Event{chatSay("ok")}})
	r.a.set.Chat = chatPrefs{"claude", "my-typed-model", ""}
	r.cs.show()
	r.drain()
	if !r.cs.send("hi") {
		t.Fatal("not sent")
	}
	r.settle(t, "the turn", func() bool { return !r.cs.busy })
	r.cs.listModels = func(context.Context, string, string) ([]agentcli.Model, error) { return fakeClaudeList(), nil }
	r.cs.loadModels("claude")
	r.drain()
	if state, _, _ := r.cs.listStatus("claude"); state != catalogLive || r.cs.model != "my-typed-model" {
		t.Errorf("state %v, model %q", state, r.cs.model)
	}
	if got := r.cs.catalog("claude").modelName("my-typed-model"); got != "my-typed-model" {
		t.Errorf("the unlisted model is called %q", got)
	}
}
