package main

import (
	"path/filepath"
	"slices"
	"testing"
	"unicode"

	"candle/lang"
)

// The built-in defaults are the ones the CLIs' own --help and bundled
// catalogs name; OpenCode's variants differ by model, so it has none.
func TestChatCatalogData(t *testing.T) {
	cs := &testApp().chat
	if got := cs.catalog("claude").effortsOf("claude", "opus"); !slices.Equal(got, []string{"low", "medium", "high", "xhigh", "max"}) {
		t.Errorf("claude efforts %v", got)
	}
	if got := cs.catalog("codex").effortsOf("codex", "gpt-6.2-sol"); !slices.Equal(got, []string{"low", "medium", "high", "xhigh"}) {
		t.Errorf("codex efforts %v", got)
	}
	if c := cs.catalog("opencode"); len(c.models) != 0 || c.takesEffort("opencode", "x/y", "high") {
		t.Error("opencode has no built-in models and takes no effort")
	}
	for _, p := range chatProviders {
		if _, ok := defaultCatalogs[p.name]; !ok || !knownProvider(p.name) {
			t.Errorf("no defaults for %s", p.name)
		}
	}
}

// Every word the defaults show has an English one.
func TestChatCatalogEnglish(t *testing.T) {
	lang.Set("en")
	t.Cleanup(func() { lang.Set("") })
	cs := &testApp().chat
	for name, models := range defaultCatalogs {
		var texts []string
		for _, m := range models {
			texts = append(texts, m.Name, lang.T(m.Description))
		}
		for id := range chatEffortLabels {
			texts = append(texts, chatEffortLabel(id))
		}
		texts = append(texts, cs.choice(name, "", ""), chatEffortLabel(""))
		for _, s := range texts {
			for _, r := range s {
				if unicode.Is(unicode.Han, r) {
					t.Errorf("%s: Chinese in the English catalog: %q", name, s)
					break
				}
			}
		}
	}
}

func TestChatChoiceLabel(t *testing.T) {
	cs := &testApp().chat
	for _, c := range []struct{ provider, model, effort, want string }{
		{"claude", "opus", "high", "Claude Code · Opus · 高档"},
		{"claude", "", "", "Claude Code · 默认"},
		{"claude", "my-model", "", "Claude Code · my-model"},          // saved by an older run, not in the list
		{"opencode", "anthropic/x", "high", "OpenCode · anthropic/x"}, // an effort it cannot take is not shown
	} {
		if got := cs.choice(c.provider, c.model, c.effort); got != c.want {
			t.Errorf("choice(%q, %q, %q) = %q, want %q", c.provider, c.model, c.effort, got, c.want)
		}
	}
}

// Settings written before the chat kept a choice load with none, and a
// choice survives a round trip and a save.
func TestChatPrefsPersist(t *testing.T) {
	old := parseSettings([]byte(`{"Watch":["BTCUSDT"],"Chart":{"Watchlist":"bottom"}}`))
	if old.Chat != (chatPrefs{}) {
		t.Errorf("an old file holds %+v", old.Chat)
	}
	r := newFakeRig(t)
	file := filepath.Join(t.TempDir(), "settings.json")
	r.a.file = file
	r.cs.show()
	r.drain()
	r.cs.setProvider("codex")
	r.cs.setModel("gpt-6.2-sol")
	r.cs.setEffort("high")
	got := loadSettings(file).Chat
	if want := (chatPrefs{"codex", "gpt-6.2-sol", "high"}); got != want {
		t.Fatalf("saved %+v, want %+v", got, want)
	}
	if machineOwn(settings{Chat: got}, settings{}).Chat != (chatPrefs{}) {
		t.Error("the choice goes into an exported bundle")
	}
}

// A new chat starts from the choice last made; changing the CLI drops the
// model and effort of the other one; an effort the CLI does not take is
// refused; and a chat opened later keeps its own.
func TestChatChoiceStartsNewChats(t *testing.T) {
	r := newFakeRig(t, chatScript{events: nil}, chatScript{events: nil})
	r.status = map[string]providerStatus{"claude": {Installed: true, AuthKnown: true, SignedIn: true}, "codex": {Installed: true}}
	cs := r.cs
	cs.show()
	r.drain()
	cs.setModel("opus")
	cs.setEffort("max")
	if cs.live.Model != "opus" || cs.live.Effort != "max" {
		t.Fatalf("the empty chat keeps %q %q", cs.live.Model, cs.live.Effort)
	}
	cs.setProvider("codex")
	if cs.model != "" || cs.effort != "" || cs.live.Provider != "codex" {
		t.Errorf("codex inherited %q %q", cs.model, cs.effort)
	}
	cs.setEffort("max") // claude's alone
	if cs.effort != "" {
		t.Error("codex took an effort it does not list")
	}
	cs.setProvider("claude")
	cs.setModel("sonnet")
	cs.setEffort("low")
	if !cs.send("hello") {
		t.Fatal("the message was not sent")
	}
	r.settle(t, "the turn", func() bool { return !cs.busy })
	req := r.ad.requests()[0]
	if req.Model != "sonnet" || req.Effort != "low" {
		t.Errorf("the CLI was asked for %q %q", req.Model, req.Effort)
	}
	first := cs.live.ID
	cs.setModel("opus") // allowed after a message: the next one uses it
	cs.setProvider("codex")
	if cs.provider != "claude" || cs.live.Model != "opus" {
		t.Errorf("provider %q model %q after a message", cs.provider, cs.live.Model)
	}
	cs.newChat()
	if cs.live.ID == first || cs.live.Provider != "claude" || cs.live.Model != "opus" || cs.live.Effort != "low" {
		t.Errorf("the new chat starts with %+v", cs.live)
	}
	if saved, _ := cs.store.Load(first); saved.Model != "sonnet" || saved.Effort != "low" {
		t.Errorf("the saved chat holds %q %q", saved.Model, saved.Effort)
	}
	cs.openThread(first)
	if cs.model != "opus" || cs.effort != "low" { // the model asked for next
		t.Errorf("reopening a chat shows %q %q", cs.model, cs.effort)
	}
}

// Providers are named as people write them.
func TestChatGroupName(t *testing.T) {
	for id, want := range map[string]string{"opencode-go": "OpenCode Go", "openai": "OpenAI", "moonshot-ai": "Moonshot Ai", "kimi_for_coding": "Kimi For Coding", "": ""} {
		if got := chatGroupName(id); got != want {
			t.Errorf("chatGroupName(%q) = %q, want %q", id, got, want)
		}
	}
}
