package main

import (
	"path/filepath"
	"slices"
	"testing"
	"unicode"

	"candle/lang"
)

// The efforts and models offered are the ones the CLIs' own --help and
// catalogs name; OpenCode's variants differ by model, so it offers none.
func TestChatCatalogData(t *testing.T) {
	ids := func(c chatCatalog) (out []string) {
		for _, e := range c.efforts {
			out = append(out, e.id)
		}
		return
	}
	if got := ids(chatCatalogOf("claude")); !slices.Equal(got, []string{"low", "medium", "high", "xhigh", "max"}) {
		t.Errorf("claude efforts %v", got)
	}
	if got := ids(chatCatalogOf("codex")); !slices.Equal(got, []string{"low", "medium", "high", "xhigh"}) {
		t.Errorf("codex efforts %v", got)
	}
	if len(chatCatalogOf("opencode").efforts) != 0 || chatCatalogOf("opencode").takesEffort("high") {
		t.Error("opencode takes no effort in the picker")
	}
	for _, p := range chatProviders {
		if _, ok := chatCatalogs[p.name]; !ok {
			t.Errorf("no catalog for %s", p.name)
		}
	}
}

// Every word the catalog shows has an English one.
func TestChatCatalogEnglish(t *testing.T) {
	lang.Set("en")
	t.Cleanup(func() { lang.Set("") })
	for name, c := range chatCatalogs {
		var texts []string
		for _, m := range c.models {
			texts = append(texts, m.name, lang.T(m.note))
		}
		for _, e := range c.efforts {
			texts = append(texts, lang.T(e.label))
		}
		texts = append(texts, chatChoice(name, "", ""), c.effortLabel(""))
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
	for _, c := range []struct{ provider, model, effort, want string }{
		{"claude", "opus", "high", "Claude Code · Opus · 高强度"},
		{"claude", "", "", "Claude Code · 默认"},
		{"claude", "my-model", "", "Claude Code · my-model"},
		{"opencode", "anthropic/x", "high", "OpenCode · anthropic/x"}, // an effort it cannot take is not shown
	} {
		if got := chatChoice(c.provider, c.model, c.effort); got != c.want {
			t.Errorf("chatChoice(%q, %q, %q) = %q, want %q", c.provider, c.model, c.effort, got, c.want)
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
