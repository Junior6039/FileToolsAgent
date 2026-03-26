package model

// AgentChatResponse Agent 对话响应（非流式）
type AgentChatResponse struct {
	Success   bool   `json:"success"`
	Content   string `json:"content,omitempty"`
	SessionID string `json:"session_id"`
	Done      bool   `json:"done"`
	Usage     *Usage `json:"usage,omitempty"`
	Error     string `json:"error,omitempty"`
}

// StreamChatResponse Agent 流式响应
type StreamChatResponse struct {
	Type      string    `json:"type,omitempty"`      // content / tool_call / tool_response / error
	Content   string    `json:"content,omitempty"`   // 增量文本
	SessionID string    `json:"session_id"`          // 会话ID
	Done      bool      `json:"done"`                // 是否结束
	Usage     *Usage    `json:"usage,omitempty"`     // Token 用量
	ToolName  string    `json:"tool_name,omitempty"` // 工具名称
	ToolArgs  string    `json:"tool_args,omitempty"` // 工具参数
	ToolCall  *ToolCall `json:"tool_call,omitempty"` // 结构化工具调用信息
}

// ToolCall 工具调用信息
type ToolCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments,omitempty"`
}

// Usage token 用量
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// FileUploadResponse 文件上传后 Agent 处理请求的响应
type FileUploadResponse struct {
	Success   bool   `json:"success"`
	Content   string `json:"content,omitempty"`
	SessionID string `json:"session_id"`
	FileName  string `json:"file_name,omitempty"`
	FileType  string `json:"file_type,omitempty"`
	FileSize  int64  `json:"file_size_bytes,omitempty"`
	Usage     *Usage `json:"usage,omitempty"`
	Error     string `json:"error,omitempty"`
}

// ConvertResponse 格式转换响应
type ConvertResponse struct {
	Success    bool   `json:"success"`
	OutputName string `json:"output_name,omitempty"`  // 输出文件名
	OutputSize int64  `json:"output_size,omitempty"`  // 输出文件大小（字节）
	FromType   string `json:"from_type,omitempty"`    // 源文件类型
	ToType     string `json:"to_type,omitempty"`      // 目标文件类型
	DownloadID string `json:"download_id,omitempty"`  // 下载标识（用于 /api/v1/convert/download）
	Error      string `json:"error,omitempty"`
}
