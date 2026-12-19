package lang

// The words of the AI chat screen.
func init() {
	for zh, enText := range map[string]string{
		"对话保存失败：%v": "Could not save the chat: %v",
		"无法打开对话：%v": "Could not open the chat: %v",
		"无法删除对话：%v": "Could not delete the chat: %v",
		"发送失败：%v":   "Could not send: %v",
	} {
		en[zh] = enText
	}
}
