package main

import (
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

// The box a message is written in, and what the screen shows before the
// first one. Like chatThreadView they take (theme, palette, state) alone.

var chatSendIcon = svg("<path d='M8 13V3M3.5 7.5 8 3l4.5 4.5'/>")

// chatSuggestions are the prompts the empty chat offers; a click puts one in
// the composer.
var chatSuggestions = []string{"解释这个指标的作用", "写一个 Pine Script 的 RSI 背离指标", "检查我的策略是否过拟合"}

// chatComposer is the field under the transcript while the provider is
// ready, and what stands in for it while it is not.
func chatComposer(t *ui.Theme, k palette, cs *chatState) {
	a := cs.a
	gate := modelValue(a, func() chatGate {
		if cs.live == nil {
			return gateChecking
		}
		return cs.gate(cs.live.Provider)
	})
	notice := modelValue(a, func() string { return cs.notice })
	ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.NoShrink(true), mygostyle.Padding(0, 16, 14, 16), mygostyle.Gap(8)).Children(func() {
		ui.Show(func() bool { return notice.Get() != "" }, func() { chatErrorRow(t, k, notice.Get) })
		ui.DynamicOn(gate.Get, func(g chatGate) {
			if g == gateReady {
				chatInput(t, k, cs)
			}
		})
	})
}

// chatInput is the multi-line field, Enter sending and Shift+Enter a new
// line, with Send, which is Stop while a turn runs.
func chatInput(t *ui.Theme, k palette, cs *chatState) {
	a := cs.a
	draft := ui.NewSignal(cs.draft)
	ui.Watch(draft.Get, func(v, _ string) { cs.draft = v })
	busy := modelValue(a, func() bool { return cs.busy })
	fills := modelValue(a, func() int { return cs.fills })
	var field *ui.TextAreaElement
	send := func() {
		if cs.send(draft.Peek()) {
			draft.Set("")
		}
		a.publishUI()
	}
	field = ui.TextArea(draft).Lines(2, 8).Placeholder(lang.T("向 AI 提问…")).OnTextKey(func(key ui.TextKey) bool {
		if key.Key != ui.KeyEnter || key.Mods&(ui.Shift|ui.Alt) != 0 || field.Composing() {
			return false
		}
		send()
		return true
	})
	field.Key("chat-input").Style(mygostyle.Width(mygostyle.Fill), mygostyle.FontSize(13.5), mygostyle.MinHeight(0), mygostyle.Background(k.field)).Label(lang.T("消息"))
	field.Focus()
	ui.Watch(fills.Get, func(int, int) {
		draft.Set(cs.draft)
		field.Focus()
	})
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
		ui.Text(lang.T("Enter 发送，Shift+Enter 换行")).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(t.TextMuted), mygostyle.Grow(1), mygostyle.SingleLine(true))
		ui.DynamicOn(busy.Get, func(running bool) {
			if running {
				ui.Button(lang.T("停止")).Key("chat-stop").Label(lang.T("停止")).OnClick(func() { cs.stop(); a.publishUI() })
				return
			}
			ui.PrimaryButton(lang.T("发送")).Key("chat-send").Label(lang.T("发送")).Disabled(func() bool { return strings.TrimSpace(draft.Get()) == "" }).OnClick(send)
		})
	})
}

// chatEmptyState is what a chat with no messages shows: what the assistant
// is, and prompts to start from.
func chatEmptyState(t *ui.Theme, k palette, cs *chatState) {
	a := cs.a
	ready := modelValue(a, func() bool { return cs.live != nil && cs.gate(cs.live.Provider) == gateReady })
	ui.Column().Style(mygostyle.Grow(1), mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(0), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Padding(24), mygostyle.Gap(10)).Children(func() {
		ui.Text(lang.T("向 AI 助手提问")).Style(mygostyle.FontSize(18), mygostyle.FontWeight(600), mygostyle.TextColor(t.Text))
		ui.Text(lang.T("助手由你电脑上已登录的 AI 命令行提供。它在 Flow 专用的空文件夹里以只读方式运行，暂时看不到你的图表和账户。")).Style(mygostyle.FontSize(12.5), mygostyle.TextColor(t.TextMuted), mygostyle.TextAlign(mygostyle.Center), mygostyle.MaxWidth(460))
		ui.Show(ready.Get, func() {
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Margin(8, 0, 0, 0)).Children(func() {
				for _, s := range chatSuggestions {
					text := lang.T(s)
					b := ui.ButtonBase().Key("chat-suggest-"+s).Style(mygostyle.Height(30), mygostyle.Padding(0, 12), mygostyle.Radius(15), mygostyle.Align(mygostyle.Center), mygostyle.Background(k.field), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line), mygostyle.Cursor(mygostyle.CursorPointer)).Label(text)
					b.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
					b.Children(func() {
						ui.Text(text).Style(mygostyle.FontSize(12.5), mygostyle.TextColor(t.Text), mygostyle.SingleLine(true))
					}).OnClick(func() { cs.fill(text); a.publishUI() })
				}
			})
		})
	})
}
