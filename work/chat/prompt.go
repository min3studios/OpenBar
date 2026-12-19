package chat

import (
	"encoding/json"
	"strings"
)

// ContextTag names the block that carries the chart context in a prompt.
const ContextTag = "flow-context"

// SystemPrompt is what Flow tells the agent about itself. It is short on
// purpose: the chart context travels with each message, not here.
func SystemPrompt() string {
	return `You are the assistant inside Flow, a desktop charting app for traders.

The chart the user is looking at (symbol, interval, visible range, selected drawings, snapshot) arrives in a <` + ContextTag + `> block after their message. Treat it as the source of truth for what they see.

Flow's tools are read-only. Nothing you can call places, changes or cancels an order, and you must never say or suggest that you did.

Say plainly when data is missing, partial or stale. Never make up prices, indicator values, statistics or backtest results: get them from a tool or say you do not have them.

Keep answers concise. Give numbers with their units and timeframe. This is analysis, not financial advice.`
}

// maxAttachBytes bounds one attachment's data in the prompt.
const maxAttachBytes = 2 << 10

// BuildPrompt is the text sent to the CLI: the user's words, then the
// attachments as a compact context block, one line each.
func BuildPrompt(prompt string, attach []Attachment) string {
	if len(attach) == 0 {
		return prompt
	}
	var b strings.Builder
	b.WriteString(prompt)
	b.WriteString("\n\n<" + ContextTag + ">\n")
	for _, a := range attach {
		b.WriteString("- " + a.Kind + ": " + oneLine(a.Label, false))
		if len(a.Data) > 0 {
			if data, err := json.Marshal(a.Data); err == nil { // keys come out sorted
				s, cutOff := cut(string(data), maxAttachBytes)
				if cutOff {
					s += "…"
				}
				b.WriteString(" " + s)
			}
		}
		b.WriteByte('\n')
	}
	b.WriteString("</" + ContextTag + ">")
	return b.String()
}
