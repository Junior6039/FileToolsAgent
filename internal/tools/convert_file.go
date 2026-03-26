package tools

import (
	"context"
	"fmt"
	"os"
	"strings"

	"file-agent/internal/config"
	"file-agent/internal/converter"
	"file-agent/internal/logger"
	"file-agent/internal/registry"
	"file-agent/internal/storage"

	"go.uber.org/zap"

	"trpc.group/trpc-go/trpc-agent-go/tool"
	"trpc.group/trpc-go/trpc-agent-go/tool/function"
)

func init() {
	registry.Register(registry.ToolRegistration{
		Name:        "convert_file",
		Description: "将文件转换为指定格式",
		Scenes:      []string{"*"},
		Factory:     newConvertFileTool,
	})
}

func newConvertFileTool(cfg *config.Config, store *storage.TempFileStore) (tool.Tool, error) {
	svc := NewFileConvertService(cfg.Binary, store)
	return function.NewFunctionTool(
		svc.ConvertFile,
		function.WithName("convert_file"),
		function.WithDescription(fmt.Sprintf(
			"将文件转换为指定格式。支持的转换路径: %s。转换成功后返回下载链接。",
			strings.Join(svc.SupportedConversions(), ", "),
		)),
	), nil
}

// ConvertFileArgs 文件格式转换工具的输入参数
type ConvertFileArgs struct {
	FilePath     string `json:"file_path" jsonschema:"description=要转换的源文件路径（服务器上的临时文件路径）"`
	TargetFormat string `json:"target_format" jsonschema:"description=目标格式扩展名。支持: 文档→PDF(pdf)、图片互转(png/jpg/webp/bmp/tiff/svg/heic)、视频→音频(mp3/aac/wav/flac/ogg，默认mp3)"`
}

// ConvertFileResult 文件格式转换工具的输出结果
type ConvertFileResult struct {
	OutputPath   string `json:"output_path"`             // 转换后文件路径
	OutputName   string `json:"output_name"`             // 输出文件名
	OutputSize   int64  `json:"output_size"`             // 输出文件大小（字节）
	FromType     string `json:"from_type"`               // 源文件类型
	ToType       string `json:"to_type"`                 // 目标文件类型
	DownloadID   string `json:"download_id"`             // 下载标识
	DownloadURL  string `json:"download_url"`            // 下载链接
	DownloadLink string `json:"download_link"`           // 预格式化的 Markdown 下载链接，直接输出即可
	Success      bool   `json:"success"`                 // 是否成功
	Error        string `json:"error,omitempty"`         // 错误信息
}

// FileConvertService 封装文件格式转换能力，供 Agent Tool 使用
type FileConvertService struct {
	cfg   config.ExtractorConfig
	store *storage.TempFileStore
}

// NewFileConvertService 创建文件格式转换服务
func NewFileConvertService(cfg config.ExtractorConfig, store *storage.TempFileStore) *FileConvertService {
	return &FileConvertService{
		cfg:   cfg,
		store: store,
	}
}

// ConvertFile 执行文件格式转换（供 Agent Tool 调用）
func (s *FileConvertService) ConvertFile(ctx context.Context, args ConvertFileArgs) (ConvertFileResult, error) {
	log := logger.Named("tool.convert_file")
	log.Info("开始转换",
		zap.String("file", args.FilePath),
		zap.String("target", args.TargetFormat),
	)

	// 验证文件是否存在
	if _, err := os.Stat(args.FilePath); os.IsNotExist(err) {
		log.Warn("文件不存在", zap.String("file", args.FilePath))
		return ConvertFileResult{
			Success: false,
			Error:   fmt.Sprintf("文件不存在: %s", args.FilePath),
		}, nil // 返回 nil error，让 Agent 能继续循环并将失败信息告知用户
	}

	// 默认目标格式为 PDF
	targetFormat := strings.TrimSpace(args.TargetFormat)
	if targetFormat == "" {
		targetFormat = "pdf"
	}

	// 创建转换器路由并执行转换
	convertRouter := converter.NewRouter(s.cfg)
	result, err := convertRouter.Convert(ctx, args.FilePath, targetFormat)
	if err != nil {
		log.Error("转换失败", zap.Error(err))
		return ConvertFileResult{
			Success: false,
			Error:   fmt.Sprintf("格式转换失败: %s", err.Error()),
		}, nil // 返回 nil error，让 Agent 能继续循环并将失败原因告知用户
	}

	// 注册到统一的 TempFileStore
	downloadID := s.store.Register(result.OutputPath)
	downloadURL := fmt.Sprintf("/api/v1/convert/download?id=%s", downloadID)

	log.Info("转换成功",
		zap.String("file", args.FilePath),
		zap.String("output", result.OutputName),
		zap.String("download_id", downloadID),
	)

	return ConvertFileResult{
		OutputPath:  result.OutputPath,
		OutputName:  result.OutputName,
		OutputSize:  result.OutputSize,
		FromType:    result.FromType,
		ToType:      result.ToType,
		DownloadID:   downloadID,
		DownloadURL:  downloadURL,
		DownloadLink: fmt.Sprintf("[📥 点击下载文件](%s)", downloadURL),
		Success:      true,
	}, nil
}

// SupportedConversions 返回支持的转换路径
func (s *FileConvertService) SupportedConversions() []string {
	convertRouter := converter.NewRouter(s.cfg)
	return convertRouter.SupportedConversions()
}
