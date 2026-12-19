package main

import "testing"

// Every CLI has a mark, and a tool without one has the generic glyph.
func TestProviderMarks(t *testing.T) {
	for _, name := range []string{"claude", "codex", "opencode", ""} {
		if providerMarks[name] == nil {
			t.Errorf("no mark for %q", name)
		}
	}
	if !providerMarkColored["claude"] || providerMarkColored["codex"] {
		t.Error("Claude's mark keeps its colors; the others take the text color")
	}
}
