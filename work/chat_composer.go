package main

import (
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

// The box a message is written in, and what the screen shows before the
// first one. Like chatThreadView they take (theme, palette, state) alone.

var chatIcon = svg("<path d='M3 3h10a1 1 0 0 1 1 1v6a1 1 0 0 1-1 1H7.5L4.5 13.5V11H3a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1z'/>")

var (
	sendIcon = svg("<path d='M8 13V3.5M4 7.5l4-4 4 4'/>")
	stopIcon = svg("<rect x='4.5' y='4.5' width='7' height='7' rx='1.2' fill='currentColor'/>")
)

// chatSuggestions are the prompts the empty chat offers; a click puts one in
// the composer.
var chatSuggestions = []string{"解释这个指标的作用", "写一个 Pine Script 的 RSI 背离指标", "检查我的策略是否过拟合"}

// chatGateKey is what the composer is made of: it is made anew when the
// provider's readiness or the provider changes.
type chatGateKey struct {
	gate     chatGate
	provider string
}

// chatComposer is the field under the transcript while the provider is
// ready, and what stands in for it while it is not.
func chatComposer(t *ui.Theme, k palette, cs *chatState, focus bool) {
	a := cs.a
	gate := modelValue(a, func() chatGateKey {
		if cs.live == nil {
			return chatGateKey{}
		}
		return chatGateKey{cs.gate(cs.live.Provider), cs.live.Provider}
	})
	notice := modelValue(a, func() string { return cs.notice })
	ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.NoShrink(true), mygostyle.Padding(0, 16, 14, 16), mygostyle.Gap(8)).Children(func() {
		ui.Show(func() bool { return notice.Get() != "" }, func() { chatErrorRow(t, k, notice.Get) })
		ui.DynamicOn(gate.Get, func(g chatGateKey) {
			switch g.gate {
			case gateReady:
				chatInput(t, k, cs, focus)
			case gateChecking:
				ui.Text(lang.T("正在检查这台电脑上的 AI 命令行…")).Key("chat-checking").Style(mygostyle.FontSize(12.5), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(8, 0))
			case gateNotInstalled:
				chatInstallCard(t, k, cs)
			case gateSignedOut:
				chatSignInCard(t, k, cs)
			}
			if g.gate != gateReady { // another CLI can still be picked
				ui.Row().Style(mygostyle.Width(mygostyle.Fill)).Children(func() { chatPicker(t, k, cs) })
			}
		})
	})
}

// chatInput is the multi-line field in a rounded card with its footer: the
// picker of the model, and Send, which is Stop while a turn runs. Enter
// sends and Shift+Enter is a new line.
func chatInput(t *ui.Theme, k palette, cs *chatState, focus bool) {
	a := cs.a
	draft := ui.NewSignal(cs.draft)
	ui.Watch(draft.Get, func(v, _ string) { cs.draft = v })
	busy := modelValue(a, func() bool { return cs.busy })
	fills := modelValue(a, func() int { return cs.fills })
	asks := modelValue(a, func() int { return cs.asks })
	var field *ui.TextAreaElement
	send := func() {
		if cs.send(draft.Peek()) {
			draft.Set("")
		}
		a.publishUI()
	}
	ui.Column().Key("chat-card").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(8, 8, 8, 12), mygostyle.Gap(4), mygostyle.Radius(14), mygostyle.Background(k.field), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line)).Children(func() {
		field = ui.TextArea(draft).Lines(2, 8).Placeholder(lang.T("向 AI 提问…")).OnTextKey(func(key ui.TextKey) bool {
			if key.Key != ui.KeyEnter || key.Mods&(ui.Shift|ui.Alt) != 0 || field.Composing() {
				return false
			}
			send()
			return true
		})
		field.Key("chat-input").Style(mygostyle.Width(mygostyle.Fill), mygostyle.FontSize(13.5), mygostyle.MinHeight(0), mygostyle.Background(mygostyle.RGBA(0, 0, 0, 0)), mygostyle.BorderWidth(0)).Label(lang.T("消息"))
		// The chart's keys stay quiet while the cursor is here.
		field.OnFocus(func(on bool) { cs.focused = on; a.publishUI() })
		ui.OnCleanup(func() { cs.focused = false })
		if focus {
			field.Focus()
		}
		// The cursor goes to the composer when a prompt is put in it or Alt+C
		// asks for it, not as the panel is made.
		made := false
		ui.Watch(func() [2]int { return [2]int{fills.Get(), asks.Get()} }, func(_, _ [2]int) {
			if made {
				draft.Set(cs.draft)
				field.Focus()
			}
			made = true
		})
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
			chatPicker(t, k, cs)
			ui.Box().Style(mygostyle.Grow(1))
			ui.DynamicOn(busy.Get, func(running bool) {
				round := func(key, label string, icon *ui.SVG, do func()) *ui.Element {
					b := ui.ButtonBase().Key(key).Style(mygostyle.Width(30), mygostyle.Height(30), mygostyle.NoShrink(true), mygostyle.Radius(15), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Background(k.accent)).Label(label).Tooltip(label)
					b.Children(func() {
						ui.Icon(icon).Style(mygostyle.Width(15), mygostyle.Height(15), mygostyle.TextColor(k.onLabel))
					}).OnClick(do)
					return &b
				}
				if running {
					round("chat-stop", lang.T("停止"), stopIcon, func() { cs.stop(); a.publishUI() })
					return
				}
				b := round("chat-send", lang.T("发送"), sendIcon, send)
				b.Disabled(func() bool { return strings.TrimSpace(draft.Get()) == "" })
				b.Style(mygostyle.Disabled(mygostyle.Background(k.chip)))
			})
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
			// A short list of prompts to start from, as plain rows: they fit the
			// side panel as they do the window.
			ui.Column().Key("chat-suggestions").Style(mygostyle.Width(mygostyle.Fill), mygostyle.MaxWidth(420), mygostyle.Margin(8, 0, 0, 0), mygostyle.Gap(2)).Children(func() {
				for _, s := range chatSuggestions {
					text := lang.T(s)
					b := ui.ButtonBase().Key("chat-suggest-"+s).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(8, 10), mygostyle.Radius(8), mygostyle.Cursor(mygostyle.CursorPointer)).Label(text)
					b.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
					b.Children(func() {
						ui.Text(text).Style(mygostyle.FontSize(13), mygostyle.TextColor(t.TextMuted), mygostyle.Width(mygostyle.Fill))
					}).OnClick(func() { cs.fill(text); a.publishUI() })
				}
			})
		})
	})
}

// chatCard is a notice that stands in for the composer: the mark of the CLI
// it is about, a title, what to do, and its buttons.
func chatCard(t *ui.Theme, k palette, key, provider, title, body string, extra, buttons func()) {
	ui.Column().Key(key).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(14, 16), mygostyle.Gap(8), mygostyle.Radius(10), mygostyle.Background(k.field), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line)).Children(func() {
		ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
			chatMark(t, provider, 18, false)
			ui.Text(title).Style(mygostyle.FontSize(14), mygostyle.FontWeight(600), mygostyle.TextColor(t.Text))
		})
		ui.Text(body).Style(mygostyle.FontSize(12.5), mygostyle.TextColor(t.TextMuted), mygostyle.Width(mygostyle.Fill))
		if extra != nil {
			extra()
		}
		ui.Row().Style(mygostyle.Gap(8), mygostyle.Margin(4, 0, 0, 0)).Children(buttons)
	})
}

// chatRecheck is the button that probes the CLIs again; it is the way out of
// every card, once the user has done what the card says. While it runs the
// button is off and says so.
func chatRecheck(cs *chatState, primary bool) {
	checking := modelValue(cs.a, func() bool { return cs.checking })
	label := func() string {
		if checking.Get() {
			return lang.T("正在检查…")
		}
		return lang.T("重新检查")
	}
	var b ui.Element
	if primary {
		b = ui.PrimaryButton(label)
	} else {
		b = ui.Button(label)
	}
	b.Key("chat-recheck").Label(lang.T("重新检查")).Disabled(checking.Get).OnClick(func() { cs.checkProviders(); cs.a.publishUI() })
}

// chatInstallCard says the CLI is not on this machine and how to install it.
func chatInstallCard(t *ui.Theme, k palette, cs *chatState) {
	p := chatProviderOf(cs.live.Provider)
	chatCard(t, k, "chat-card-install", p.name, lang.F("没有找到 %s", p.label),
		lang.T("安装后点“重新检查”。Flow 只会用你自己安装的命令行工具，不会替你安装。"),
		func() {
			if p.install != "" {
				ui.Text(p.install).Style(mygostyle.FontSize(12.5), mygostyle.Padding(6, 10), mygostyle.Radius(6), mygostyle.Background(k.bg), mygostyle.TextColor(t.Text), mygostyle.Width(mygostyle.Fill)).Selectable()
			}
		},
		func() { chatRecheck(cs, true) })
}

// chatSignInCard sends the user to Claude Code's own sign-in, in their own
// terminal window: Flow never asks for or sees a credential.
func chatSignInCard(t *ui.Theme, k palette, cs *chatState) {
	a := cs.a
	chatCard(t, k, "chat-card-signin", "claude", lang.T("登录你的 Claude 账户"),
		lang.T("登录在 Claude Code 自己的终端窗口里完成，Flow 不会看到你的账号凭据。登录好后点“重新检查”。"), nil,
		func() {
			ui.PrimaryButton(lang.T("打开终端登录")).Key("chat-signin").Label(lang.T("打开终端登录")).OnClick(func() { cs.signIn(); a.publishUI() })
			chatRecheck(cs, false)
		})
}
