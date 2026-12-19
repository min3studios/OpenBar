package main

import (
	"math"
	"slices"
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"candle/chat"
	"candle/lang"
)

// The transcript of a chat. chatThreadView takes only a theme, a palette and
// the chat state, so the dialog and, later, a tab of the chart's side panel
// mount the same component.

// chatMarkdown is how the assistant's text shows: a line break stays one.
var chatMarkdown = &markdown.Options{PreserveLineBreaks: true}

// chatShape says what rows a message is made of; its rows are made anew when
// it changes, and only their text follows the stream.
func chatShape(m chat.Message) string {
	var b strings.Builder
	for i, p := range m.Parts {
		switch p.Kind {
		case chat.PartText:
			b.WriteString("t")
		case chat.PartTool:
			b.WriteString("T" + p.Tool.ID + "#" + string(rune('0'+i%10)))
		default:
			continue // a status line is shown apart
		}
		b.WriteByte(',')
	}
	if m.Err != "" {
		b.WriteString("e")
	}
	if m.Stopped {
		b.WriteString("s")
	}
	return b.String()
}

// message is the message id, if it is in the shown thread.
func (cs *chatState) message(id string) (chat.Message, bool) {
	if cs.shown == nil {
		return chat.Message{}, false
	}
	i, ok := cs.byID[id]
	if !ok || i >= len(cs.shown.Messages) {
		return chat.Message{}, false
	}
	return cs.shown.Messages[i], true
}

// part is part i of the message id.
func (cs *chatState) part(id string, i int) chat.Part {
	if m, ok := cs.message(id); ok && i < len(m.Parts) {
		return m.Parts[i]
	}
	return chat.Part{}
}

// statusText is what the running turn says it is doing.
func (cs *chatState) statusText() string {
	if cs.shown != nil && len(cs.shown.Messages) > 0 {
		m := cs.shown.Messages[len(cs.shown.Messages)-1]
		for i := len(m.Parts) - 1; i >= 0; i-- {
			if p := m.Parts[i]; p.Kind == chat.PartStatus && p.Text != "" {
				return p.Text
			}
		}
	}
	return lang.T("正在思考…")
}

// chatThreadView is the messages of the shown thread, scrolled to the newest
// while a turn runs unless the user scrolled up.
func chatThreadView(t *ui.Theme, k palette, cs *chatState) {
	a := cs.a
	rev := modelValue(a, func() int { return cs.rev })
	idsRev := modelValue(a, func() int { return cs.idsRev })
	ids := ui.NewMemoFunc(func() []string { idsRev.Get(); return cs.ids }, slices.Equal)
	busy := modelValue(a, func() bool { return cs.busy })
	status := modelValue(a, cs.statusText)
	notice := modelValue(a, func() string { return cs.notice })
	scroll := ui.NewScrollState()
	ui.Watch(rev.Get, func(int, int) {
		if cs.stick || scroll.MaxY()-scroll.Y() < 48 {
			cs.stick = false
			scroll.ScrollTo(0, math.MaxFloat32)
		}
	})
	ui.ScrollView().Key("chat-transcript").TrackScroll(scroll).Style(mygostyle.Grow(1), mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(0)).Label(lang.T("对话内容")).Children(func() {
		ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(16, 24, 12, 24), mygostyle.Gap(14)).Children(func() {
			ui.For(ids.Get, func(id string) string { return id }, func(id string) { chatMessage(t, k, cs, id) })
			ui.Show(busy.Get, func() {
				ui.Text(func() string { return "● " + status.Get() }).Key("chat-status").Style(mygostyle.FontSize(12.5), mygostyle.TextColor(t.TextMuted))
			})
			ui.Show(func() bool { return notice.Get() != "" }, func() {
				chatErrorRow(t, k, notice.Get)
			})
		})
	})
}

// chatErrorRow is a muted red line.
func chatErrorRow(t *ui.Theme, k palette, text func() string) {
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(8, 12), mygostyle.Radius(8), mygostyle.Background(k.down.Alpha(0.1))).Children(func() {
		ui.Text(text).Style(mygostyle.FontSize(12.5), mygostyle.TextColor(k.down), mygostyle.Width(mygostyle.Fill)).Selectable()
	})
}

// chatMessage is one message: the user's as a bubble on the right, the
// assistant's as its parts one under another.
func chatMessage(t *ui.Theme, k palette, cs *chatState, id string) {
	a := cs.a
	ver := modelValue(a, func() int { return cs.ver[id] })
	shape := modelValue(a, func() string { return cs.shapes[id] })
	ui.DynamicOn(shape.Get, func(string) {
		m, ok := cs.message(id)
		if !ok {
			return
		}
		if m.Role == chat.RoleUser {
			text := func() string { ver.Get(); return userText(cs, id) }
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.End)).Children(func() {
				ui.Box().Key("chat-user-"+id).Style(mygostyle.MaxWidth(mygostyle.Percent(80)), mygostyle.Padding(8, 12), mygostyle.Radius(10), mygostyle.Background(k.chosen)).Children(func() {
					ui.Text(text).Style(mygostyle.FontSize(13.5), mygostyle.TextColor(t.Text)).Selectable()
				})
			})
			return
		}
		ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8)).Children(func() {
			for i, p := range m.Parts {
				switch p.Kind {
				case chat.PartText:
					src := func() string { ver.Get(); return cs.part(id, i).Text }
					done := func() bool {
						ver.Get()
						mm, _ := cs.message(id)
						return !mm.Streaming || i != len(mm.Parts)-1
					}
					markdown.Stream(src, done, chatMarkdown).Style(mygostyle.Width(mygostyle.Fill))
				case chat.PartTool:
					chatToolRow(t, k, cs, id, i, ver)
				}
			}
			if m.Err != "" {
				chatErrorRow(t, k, func() string { ver.Get(); mm, _ := cs.message(id); return lang.F("出错了：%s", mm.Err) })
			}
			if m.Stopped {
				ui.Text(lang.T("已停止")).Key("chat-stopped-"+id).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted))
			}
		})
	})
}

func userText(cs *chatState, id string) string {
	m, _ := cs.message(id)
	var parts []string
	for _, p := range m.Parts {
		if p.Kind == chat.PartText {
			parts = append(parts, p.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// fenced puts s in a code fence longer than any run of backticks in it.
func fenced(s string) string {
	fence, run := "```", 0
	for _, r := range s {
		if r == '`' {
			run++
			if run >= len(fence) {
				fence += "`"
			}
		} else {
			run = 0
		}
	}
	return fence + "\n" + s + "\n" + fence
}

// chatToolRow is a tool the agent used, on one line with a mark of how it
// went; a click shows what it returned.
func chatToolRow(t *ui.Theme, k palette, cs *chatState, id string, i int, ver *ui.Signal[int]) {
	now := func() chat.ToolCall {
		if tc := cs.part(id, i).Tool; tc != nil {
			return *tc
		}
		return chat.ToolCall{}
	}
	tool := func() chat.ToolCall { ver.Get(); return now() }
	first := now()
	open := ui.NewSignal(cs.tools[first.ID])
	ui.Watch(open.Get, func(v, _ bool) { cs.tools[first.ID] = v })
	mark := func() (string, mygostyle.Color) {
		switch tool().State {
		case chat.ToolRunning:
			return lang.T("运行中…"), t.TextMuted
		case chat.ToolError:
			return lang.T("失败"), k.down
		}
		return lang.T("完成"), k.up
	}
	ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Radius(8), mygostyle.Background(k.field), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line)).Children(func() {
		head := ui.ButtonBase().Key("chat-tool-"+id+"-"+string(rune('a'+i%26))).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(30), mygostyle.Padding(0, 10), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Cursor(mygostyle.CursorPointer)).
			Label(func() string { return tool().Summary })
		head.Expanded(open.Get)
		head.Group().Style(mygostyle.Hover(mygostyle.Background(k.hover)))
		head.Children(func() {
			ui.Icon(chevronIcon).Style(mygostyle.Width(9), mygostyle.Height(9), mygostyle.NoShrink(true), mygostyle.TextColor(t.TextMuted), mygostyle.Rotate(func() float32 {
				if open.Get() {
					return 90
				}
				return 0
			}))
			ui.Text(func() string { return tool().Summary }).Style(mygostyle.FontSize(12.5), mygostyle.TextColor(t.Text), mygostyle.SingleLine(true), mygostyle.Grow(1), mygostyle.MinWidth(0))
			ui.Text(func() string { s, _ := mark(); return s }).Style(mygostyle.FontSize(12), mygostyle.NoShrink(true), mygostyle.SingleLine(true), mygostyle.TextColor(func() mygostyle.Color { _, c := mark(); return c }))
		}).OnClick(func() { open.Set(!open.Peek()) })
		ui.Show(open.Get, func() {
			ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MaxHeight(260), mygostyle.Overflow(mygostyle.Scroll), mygostyle.Padding(0, 10, 8, 10)).Children(func() {
				body := func() string {
					tc := tool()
					switch {
					case tc.Result == "" && tc.State == chat.ToolRunning:
						return lang.T("还没有结果")
					case tc.Result == "":
						return lang.T("没有输出")
					case tc.Truncated:
						return fenced(tc.Result) + "\n\n" + lang.T("（输出过长，已截断）")
					}
					return fenced(tc.Result)
				}
				markdown.View(body, chatMarkdown).Style(mygostyle.Width(mygostyle.Fill))
			})
		})
	})
}
