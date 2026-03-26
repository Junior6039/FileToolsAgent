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

// MarkdownToPDFConverter 使用 Pandoc 将 Markdown 转换为 PDF
type MarkdownToPDFConverter struct {
	PandocPath string
	TempDir    string
}

// NewMarkdownToPDFConverter 创建 Markdown→PDF 转换器
func NewMarkdownToPDFConverter(pandocPath, tempDir string) *MarkdownToPDFConverter {
	if pandocPath == "" {
		pandocPath = "pandoc"
	}
	if tempDir == "" {
		tempDir = os.TempDir()
	}
	return &MarkdownToPDFConverter{
		PandocPath: pandocPath,
		TempDir:    tempDir,
	}
}

func (c *MarkdownToPDFConverter) Name() string {
	return "md-to-pdf"
}

func (c *MarkdownToPDFConverter) SupportedFrom() []string {
	return []string{".md", ".markdown"}
}

func (c *MarkdownToPDFConverter) TargetType() string {
	return ".pdf"
}

func (c *MarkdownToPDFConverter) Convert(ctx context.Context, inputPath string) (*ConvertResult, error) {
	log := logger.Named("converter.md_to_pdf")
	log.Info("开始转换", zap.String("input", inputPath))

	// 确保输出目录存在
	outDir := filepath.Join(c.TempDir, "convert_output")
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return nil, fmt.Errorf("创建输出目录失败: %w", err)
	}

	// 输出文件路径
	baseName := strings.TrimSuffix(filepath.Base(inputPath), filepath.Ext(inputPath))
	pdfPath := filepath.Join(outDir, baseName+".pdf")

	// 使用 Pandoc 转换
	// pandoc input.md -o output.pdf --pdf-engine=xelatex -V mainfont="PingFang SC"
	// 如果没有 LaTeX，尝试使用 wkhtmltopdf 或 weasyprint 作为 pdf-engine
	cmd := exec.CommandContext(ctx,
		c.PandocPath,
		inputPath,
		"-o", pdfPath,
		"--pdf-engine=xelatex",
		"-V", "CJKmainfont=PingFang SC",
		"-V", "geometry:margin=2.5cm",
		"-V", "fontsize=12pt",
		"--highlight-style=tango",
	)

	output, err := cmd.CombinedOutput()
	if err != nil {
		// 如果 xelatex 不可用，尝试 weasyprint 作为 fallback
		log.Warn("xelatex 转换失败，尝试 weasyprint", zap.Error(err))
		return c.convertWithWeasyprint(ctx, inputPath, pdfPath, baseName)
	}

	// 验证输出文件
	info, err := os.Stat(pdfPath)
	if err != nil {
		return nil, fmt.Errorf("转换后的 PDF 文件不存在: %s, Pandoc output: %s", pdfPath, string(output))
	}

	fromExt := strings.ToLower(filepath.Ext(inputPath))
	log.Info("转换完成 (xelatex)",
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

// convertWithWeasyprint 使用 Pandoc + weasyprint 作为 fallback
func (c *MarkdownToPDFConverter) convertWithWeasyprint(ctx context.Context, inputPath, pdfPath, baseName string) (*ConvertResult, error) {
	// pandoc input.md -o output.pdf --pdf-engine=weasyprint
	cmd := exec.CommandContext(ctx,
		c.PandocPath,
		inputPath,
		"-o", pdfPath,
		"--pdf-engine=weasyprint",
	)

	output, err := cmd.CombinedOutput()
	if err != nil {
		// 最后尝试: pandoc → html → wkhtmltopdf
		logger.Named("converter.md_to_pdf").Warn("weasyprint 也不可用，尝试 wkhtmltopdf", zap.Error(err))
		return c.convertWithWkhtmltopdf(ctx, inputPath, pdfPath, baseName)
	}

	info, err := os.Stat(pdfPath)
	if err != nil {
		return nil, fmt.Errorf("转换后的 PDF 文件不存在: %s, output: %s", pdfPath, string(output))
	}

	fromExt := strings.ToLower(filepath.Ext(inputPath))
	logger.Named("converter.md_to_pdf").Info("转换完成 (weasyprint)",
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

// convertWithWkhtmltopdf 使用 Pandoc → HTML，再用 wkhtmltopdf 转换
func (c *MarkdownToPDFConverter) convertWithWkhtmltopdf(ctx context.Context, inputPath, pdfPath, baseName string) (*ConvertResult, error) {
	// 先转为 HTML
	outDir := filepath.Dir(pdfPath)
	htmlPath := filepath.Join(outDir, baseName+".html")
	defer os.Remove(htmlPath) // 清理临时 HTML

	cmd := exec.CommandContext(ctx,
		c.PandocPath,
		inputPath,
		"-o", htmlPath,
		"--standalone",
		"--metadata", "title=Document",
	)

	if output, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("Pandoc 转换 HTML 失败: %w, output: %s。请确认已安装 pandoc，以及 xelatex / weasyprint / wkhtmltopdf 至少之一", err, string(output))
	}

	// HTML → PDF (wkhtmltopdf)
	cmd2 := exec.CommandContext(ctx,
		"wkhtmltopdf",
		"--encoding", "utf-8",
		"--page-size", "A4",
		"--margin-top", "25mm",
		"--margin-bottom", "25mm",
		"--margin-left", "25mm",
		"--margin-right", "25mm",
		htmlPath,
		pdfPath,
	)

	if output, err := cmd2.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("wkhtmltopdf 转换失败: %w, output: %s。请确认已安装 xelatex、weasyprint 或 wkhtmltopdf 至少之一", err, string(output))
	}

	info, err := os.Stat(pdfPath)
	if err != nil {
		return nil, fmt.Errorf("转换后的 PDF 文件不存在: %s", pdfPath)
	}

	fromExt := strings.ToLower(filepath.Ext(inputPath))
	logger.Named("converter.md_to_pdf").Info("转换完成 (wkhtmltopdf)",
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
