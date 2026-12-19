package lang

// The words of the AI chat screen.
func init() {
	for zh, enText := range map[string]string{
		"AI 助手":      "AI assistant",
		"关闭 AI 助手":   "Close AI assistant",
		"对话内容":       "Conversation",
		"对话保存失败：%v":  "Could not save the chat: %v",
		"无法打开对话：%v":  "Could not open the chat: %v",
		"无法删除对话：%v":  "Could not delete the chat: %v",
		"发送失败：%v":    "Could not send: %v",
		"正在思考…":      "Thinking…",
		"出错了：%s":     "Something went wrong: %s",
		"运行中…":       "Running…",
		"完成":         "Done",
		"还没有结果":      "No result yet",
		"没有输出":       "No output",
		"（输出过长，已截断）": "(Output was too long and has been cut.)",
	} {
		en[zh] = enText
	}
}
