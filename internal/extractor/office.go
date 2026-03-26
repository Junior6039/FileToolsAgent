package extractor

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// OfficeExtractor 使用 LibreOffice 将 Office 文件转为文本
// 流程: Office → LibreOffice(转txt) → 读取文本
type OfficeExtractor struct {
	LibreOfficePath string
	TempDir         string
}

func NewOfficeExtractor(libreOfficePath, tempDir string) *OfficeExtractor {
	if libreOfficePath == "" {
		libreOfficePath = "soffice"
	}
	if tempDir == "" {
		tempDir = filepath.Join(os.TempDir(), "file-agent")
	}
	return &OfficeExtractor{
		LibreOfficePath: libreOfficePath,
		TempDir:         tempDir,
	}
}

func (e *OfficeExtractor) SupportedTypes() []string {
	return []string{".docx", ".doc", ".pptx", ".ppt", ".xlsx", ".xls", ".rtf"}
}

func (e *OfficeExtractor) Extract(ctx context.Context, filePath string) (*Result, error) {
	// 确保临时目录存在
	outDir := filepath.Join(e.TempDir, "office_extract")
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return nil, fmt.Errorf("创建临时目录失败: %w", err)
	}

	// LibreOffice 转换为 txt
	// soffice --headless --convert-to txt --outdir /tmp/xxx input.docx
	cmd := exec.CommandContext(ctx,
		e.LibreOfficePath,
		"--headless",
		"--convert-to", "txt:Text",
		"--outdir", outDir,
		filePath,
	)
	if output, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("LibreOffice 转换失败: %w, output: %s", err, string(output))
	}

	// 读取输出的 txt 文件
	baseName := strings.TrimSuffix(filepath.Base(filePath), filepath.Ext(filePath))
	txtPath := filepath.Join(outDir, baseName+".txt")
	defer os.Remove(txtPath) // 清理临时文件

	data, err := os.ReadFile(txtPath)
	if err != nil {
		return nil, fmt.Errorf("读取转换结果失败: %w", err)
	}

	ext := strings.ToLower(filepath.Ext(filePath))
	return &Result{
		Text:     strings.TrimSpace(string(data)),
		FileType: strings.TrimPrefix(ext, "."),
	}, nil
}
