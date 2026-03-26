package converter

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"go.uber.org/zap"

	"file-agent/internal/logger"
)

// DocxToPDFConverter 使用 LibreOffice 将 Word 文档转换为 PDF
type DocxToPDFConverter struct {
	LibreOfficePath string
	TempDir         string
}

// NewDocxToPDFConverter 创建 Word→PDF 转换器
func NewDocxToPDFConverter(libreOfficePath, tempDir string) *DocxToPDFConverter {
	if libreOfficePath == "" {
		libreOfficePath = "soffice"
	}
	if tempDir == "" {
		tempDir = os.TempDir()
	}
	return &DocxToPDFConverter{
		LibreOfficePath: libreOfficePath,
		TempDir:         tempDir,
	}
}

func (c *DocxToPDFConverter) Name() string {
	return "docx-to-pdf"
}

func (c *DocxToPDFConverter) SupportedFrom() []string {
	return []string{".docx", ".doc"}
}

func (c *DocxToPDFConverter) TargetType() string {
	return ".pdf"
}

func (c *DocxToPDFConverter) Convert(ctx context.Context, inputPath string) (*ConvertResult, error) {
	log := logger.Named("converter.docx_to_pdf")
	log.Info("开始转换", zap.String("input", inputPath))

	// 确保输出目录存在
	outDir := filepath.Join(c.TempDir, "convert_output")
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return nil, fmt.Errorf("创建输出目录失败: %w", err)
	}

	// 使用 LibreOffice headless 转换
	// soffice --headless --convert-to pdf --outdir /tmp/xxx input.docx
	cmd := exec.CommandContext(ctx,
		c.LibreOfficePath,
		"--headless",
		"--convert-to", "pdf",
		"--outdir", outDir,
		inputPath,
	)

	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("LibreOffice 转换失败: %w, output: %s", err, string(output))
	}

	// 查找输出的 PDF 文件
	baseName := strings.TrimSuffix(filepath.Base(inputPath), filepath.Ext(inputPath))
	pdfPath := filepath.Join(outDir, baseName+".pdf")

	// 验证输出文件是否存在
	info, err := os.Stat(pdfPath)
	if err != nil {
		return nil, fmt.Errorf("转换后的 PDF 文件不存在: %s, LibreOffice output: %s", pdfPath, string(output))
	}

	fromExt := strings.ToLower(filepath.Ext(inputPath))
	log.Info("转换完成",
		zap.String("input", inputPath),
		zap.String("output", pdfPath),
		zap.Int64("size_bytes", info.Size()))

	return &ConvertResult{
		OutputPath: pdfPath,
		OutputName: baseName + ".pdf",
		OutputSize: info.Size(),
		FromType:   strings.TrimPrefix(fromExt, "."),
		ToType:     "pdf",
	}, nil
}
