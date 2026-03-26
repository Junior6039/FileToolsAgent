package extractor

import "context"

// Result 文本提取结果
type Result struct {
	Text     string `json:"text"`      // 提取的文本内容
	Pages    int    `json:"pages"`     // 页数（如适用）
	FileType string `json:"file_type"` // 原始文件类型
}

// Extractor 文本提取器接口
type Extractor interface {
	// Extract 从文件中提取文本
	Extract(ctx context.Context, filePath string) (*Result, error)

	// SupportedTypes 返回支持的文件扩展名列表
	SupportedTypes() []string
}
