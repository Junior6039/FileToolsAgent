package model

// AgentChatRequest Agent 对话请求
type AgentChatRequest struct {
	Message   string `json:"message"`              // 用户输入消息
	UserID    string `json:"user_id"`              // 用户ID
	SessionID string `json:"session_id,omitempty"` // 会话ID（可选）
}
