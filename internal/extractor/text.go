package extractor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// TextExtractor 处理纯文本文件（txt, md, csv 等）
type TextExtractor struct{}

func NewTextExtractor() *TextExtractor {
	return &TextExtractor{}
}

func (e *TextExtractor) SupportedTypes() []string {
	return []string{".txt", ".md", ".csv", ".log", ".json", ".xml", ".html", ".htm"}
}

func (e *TextExtractor) Extract(ctx context.Context, filePath string) (*Result, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("读取文件失败: %w", err)
	}

	ext := strings.ToLower(filepath.Ext(filePath))
	return &Result{
		Text:     strings.TrimSpace(string(data)),
		FileType: strings.TrimPrefix(ext, "."),
	}, nil
}
