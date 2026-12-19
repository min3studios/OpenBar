package main

import (
	"embed"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The marks of the CLIs in the picker: small, only where the user picks the
// tool they already have installed. They are the property of their owners
// (Anthropic, OpenAI, the OpenCode project), are used to say which tool a row
// means and nothing more, and are not part of Flow's own branding; Flow's
// own logo, title and name never carry one. See assets/providers.
//
//go:embed assets/providers/*.svg
var providerMarkFiles embed.FS

// providerMarkFile is the file of each CLI's mark; "" is the one for a tool
// without a mark of its own.
var providerMarkFile = map[string]string{"claude": "claude", "codex": "openai", "opencode": "opencode", "": "generic"}

// providerMarkColored are the marks that keep their own colors; the others
// are drawn in the text color.
var providerMarkColored = map[string]bool{"claude": true}

var providerMarks = func() map[string]*ui.SVG {
	out := map[string]*ui.SVG{}
	for name, file := range providerMarkFile {
		b, err := providerMarkFiles.ReadFile("assets/providers/" + file + ".svg")
		if err != nil {
			panic(err)
		}
		out[name] = ui.MustParseSVG(b)
	}
	return out
}()

// chatMark is a CLI's mark, size DIPs square. dim draws it grey, for a CLI
// that is not here.
func chatMark(t *ui.Theme, provider string, size float32, dim bool) {
	svg, ok := providerMarks[provider]
	if !ok {
		provider, svg = "", providerMarks[""]
	}
	if providerMarkColored[provider] {
		ui.Image(svg).Grayscale(dim).Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.NoShrink(true))
		return
	}
	ink := t.Text
	if dim {
		ink = t.TextMuted
	}
	ui.Icon(svg).Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.NoShrink(true), mygostyle.TextColor(ink))
}
