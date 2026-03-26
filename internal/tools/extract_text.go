package tools

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"file-agent/internal/config"
	"file-agent/internal/extractor"
	"file-agent/internal/logger"
	"file-agent/internal/registry"
	"file-agent/internal/storage"

	"go.uber.org/zap"

	"trpc.group/trpc-go/trpc-agent-go/tool"
	"trpc.group/trpc-go/trpc-agent-go/tool/function"
)

func init() {
	registry.Register(registry.ToolRegistration{
		Name:        "extract_text",
		Description: "从文件中提取文本内容",
		Scenes:      []string{"*"}, // 所有场景通用
		Factory:     newExtractTextTool,
	})
}

func newExtractTextTool(cfg *config.Config, store *storage.TempFileStore) (tool.Tool, error) {
	svc := NewFileExtractorService(cfg.Binary)
	return function.NewFunctionTool(
		svc.ExtractText,
		function.WithName("extract_text"),
		function.WithDescription(fmt.Sprintf(
			"从文件中提取文本内容。支持的文件类型: %s。输入文件在服务器上的路径，返回提取的文本。",
			strings.Join(svc.SupportedTypes(), ", "),
		)),
	), nil
}

// ExtractTextArgs 文件文本提取工具的输入参数
type ExtractTextArgs struct {
	FilePath string `json:"file_path" jsonschema:"description=要提取文本的文件路径（服务器上的临时文件路径）"`
}

// ExtractTextResult 文件文本提取工具的输出结果
type ExtractTextResult struct {
	Text       string `json:"text"`        // 提取的文本内容
	FileType   string `json:"file_type"`   // 文件类型
	Pages      int    `json:"pages"`       // 页数（如适用）
	TextLength int    `json:"text_length"` // 文本长度
	Success    bool   `json:"success"`     // 是否成功
	Error      string `json:"error,omitempty"`
}

// FileExtractorService 封装文件提取能力，供 Tool 使用
type FileExtractorService struct {
	router *extractor.Router
	cfg    config.ExtractorConfig
}

// NewFileExtractorService 创建文件提取服务
func NewFileExtractorService(cfg config.ExtractorConfig) *FileExtractorService {
	return &FileExtractorService{
		router: extractor.NewRouter(cfg),
		cfg:    cfg,
	}
}

// SupportedTypes 返回支持的文件类型
func (s *FileExtractorService) SupportedTypes() []string {
	return s.router.SupportedTypes()
}

// ExtractText 从文件中提取文本（供 Agent Tool 调用）
func (s *FileExtractorService) ExtractText(ctx context.Context, args ExtractTextArgs) (ExtractTextResult, error) {
	log := logger.Named("tool.extract_text")
	log.Info("开始提取文本", zap.String("file", args.FilePath))

	// 验证文件是否存在
	if _, err := os.Stat(args.FilePath); os.IsNotExist(err) {
		log.Warn("文件不存在", zap.String("file", args.FilePath))
		return ExtractTextResult{
			Success: false,
			Error:   fmt.Sprintf("文件不存在: %s", args.FilePath),
		}, nil // 返回 nil error，让 Agent 能继续循环并将失败信息告知用户
	}

	// 调用提取器
	result, err := s.router.Extract(ctx, args.FilePath)
	if err != nil {
		log.Error("文本提取失败", zap.Error(err))
		return ExtractTextResult{
			Success: false,
			Error:   fmt.Sprintf("文本提取失败: %s", err.Error()),
		}, nil // 返回 nil error，让 Agent 能继续循环并将失败原因告知用户
	}

	if strings.TrimSpace(result.Text) == "" {
		log.Warn("文件内容为空", zap.String("file", args.FilePath))
		return ExtractTextResult{
			Success: false,
			Error:   "文件内容为空，无法提取任何文本",
		}, nil // 返回 nil error，让 Agent 能继续循环并告知用户
	}

	log.Info("提取完成",
		zap.String("type", result.FileType),
		zap.Int("text_len", len(result.Text)),
	)

	return ExtractTextResult{
		Text:       result.Text,
		FileType:   result.FileType,
		Pages:      result.Pages,
		TextLength: len(result.Text),
		Success:    true,
	}, nil
}

// SaveUploadedFile 将上传的文件保存到临时目录，返回临时文件路径
func (s *FileExtractorService) SaveUploadedFile(file io.Reader, filename string) (string, error) {
	tempDir := filepath.Join(s.cfg.TempDir, "uploads")
	if err := os.MkdirAll(tempDir, 0755); err != nil {
		return "", fmt.Errorf("创建临时目录失败: %w", err)
	}

	ext := strings.ToLower(filepath.Ext(filename))
	tempFile, err := os.CreateTemp(tempDir, "upload-*"+ext)
	if err != nil {
		return "", fmt.Errorf("创建临时文件失败: %w", err)
	}

	if _, err := io.Copy(tempFile, file); err != nil {
		tempFile.Close()
		os.Remove(tempFile.Name())
		return "", fmt.Errorf("保存上传文件失败: %w", err)
	}

	tempFile.Close()
	return tempFile.Name(), nil
}
