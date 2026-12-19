package lang

// The words of the AI chat screen.
func init() {
	for zh, enText := range map[string]string{
		"AI 助手":      "AI assistant",
		"关闭 AI 助手":   "Close AI assistant",
		"新对话":        "New chat",
		"还没有对话":      "No chats yet",
		"删除对话":       "Delete chat",
		"删除对话 %s":    "Delete chat %s",
		"对话名称":       "Chat name",
		"重命名对话":      "Rename chat",
		"对话内容":       "Conversation",
		"刚刚":         "Just now",
		"%d 分钟前":     "%d min ago",
		"%d 小时前":     "%d h ago",
		"%d 天前":      "%d d ago",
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
