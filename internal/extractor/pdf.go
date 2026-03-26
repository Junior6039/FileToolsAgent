package extractor

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// PDFExtractor 使用 pdftotext (poppler-utils) 提取 PDF 文本
type PDFExtractor struct {
	PDFToTextPath string
}

func NewPDFExtractor(pdftotextPath string) *PDFExtractor {
	if pdftotextPath == "" {
		pdftotextPath = "pdftotext"
	}
	return &PDFExtractor{PDFToTextPath: pdftotextPath}
}

func (e *PDFExtractor) SupportedTypes() []string {
	return []string{".pdf"}
}

func (e *PDFExtractor) Extract(ctx context.Context, filePath string) (*Result, error) {
	// pdftotext -layout input.pdf -  (输出到 stdout)
	cmd := exec.CommandContext(ctx, e.PDFToTextPath, "-layout", filePath, "-")
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("pdftotext 执行失败: %w, 请确认已安装 poppler-utils", err)
	}

	text := strings.TrimSpace(string(output))
	return &Result{
		Text:     text,
		FileType: "pdf",
	}, nil
}
