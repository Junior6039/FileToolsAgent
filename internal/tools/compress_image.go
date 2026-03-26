package tools

import (
	"context"
	"fmt"
	"os"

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
		Name:        "compress_image",
		Description: "压缩图片文件",
		Scenes:      []string{"*"},
		Factory:     newCompressImageTool,
	})
}

func newCompressImageTool(cfg *config.Config, store *storage.TempFileStore) (tool.Tool, error) {
	svc := NewImageCompressService(cfg.Binary, store)
	return function.NewFunctionTool(
		svc.CompressImage,
		function.WithName("compress_image"),
		function.WithDescription("压缩图片文件。可以指定目标文件大小(KB)来精确控制输出大小，也可以通过质量参数(1-100)压缩。支持同时转换格式(jpg/png/webp)。对于JPEG格式可精确控制到指定KB大小。压缩完成后返回下载链接。"),
	), nil
}

// CompressImageArgs 图片压缩工具的输入参数（供 Agent Tool 使用）
type CompressImageArgs struct {
	FilePath     string `json:"file_path" jsonschema:"description=图片文件路径（服务器上的临时文件路径）"`
	TargetSizeKB int64  `json:"target_size_kb,omitempty" jsonschema:"description=目标文件大小(KB)。不指定则使用默认质量压缩(quality=75)"`
	TargetFormat string `json:"target_format,omitempty" jsonschema:"description=目标图片格式(jpg/png/webp)。不指定则保持原格式。建议使用jpg以获得最佳压缩效果"`
	Quality      int    `json:"quality,omitempty" jsonschema:"description=压缩质量(1-100)。默认75。数值越大质量越好但文件越大"`
	MaxWidth     int    `json:"max_width,omitempty" jsonschema:"description=最大宽度(像素)。超过此宽度会等比缩放。0表示不限"`
}

// CompressImageResult 图片压缩工具的输出结果
type CompressImageResult struct {
	OutputPath    string `json:"output_path"`
	OutputName    string `json:"output_name"`
	OutputSize    string `json:"output_size"`     // 人类可读格式，如 "498.2 KB"
	OriginalSize  string `json:"original_size"`   // 人类可读格式
	CompressRatio string `json:"compress_ratio"`  // 如 "65.3%"
	Resolution    string `json:"resolution"`      // 输出分辨率
	Format        string `json:"format"`          // 输出格式
	DownloadID    string `json:"download_id"`
	DownloadURL   string `json:"download_url"`
	DownloadLink  string `json:"download_link"`   // 预格式化的 Markdown 下载链接，直接输出即可
	Success       bool   `json:"success"`
	Warning       string `json:"warning,omitempty"`
	Error         string `json:"error,omitempty"`
}

// ImageCompressService 图片压缩服务（封装 converter 层）
type ImageCompressService struct {
	cfg        config.ExtractorConfig
	compressor *converter.ImageCompressor
	store      *storage.TempFileStore
}

// NewImageCompressService 创建图片压缩服务
func NewImageCompressService(cfg config.ExtractorConfig, store *storage.TempFileStore) *ImageCompressService {
	return &ImageCompressService{
		cfg:        cfg,
		compressor: converter.NewImageCompressor(cfg.ImageMagickPath, cfg.TempDir),
		store:      store,
	}
}

// CompressImage 执行图片压缩（供 Agent Tool 调用）
func (s *ImageCompressService) CompressImage(ctx context.Context, args CompressImageArgs) (CompressImageResult, error) {
	log := logger.Named("tool.compress_image")
	log.Info("开始处理",
		zap.String("file", args.FilePath),
		zap.Int64("target_kb", args.TargetSizeKB),
		zap.String("format", args.TargetFormat),
		zap.Int("quality", args.Quality),
	)

	// 验证文件存在
	fileInfo, err := os.Stat(args.FilePath)
	if os.IsNotExist(err) {
		return CompressImageResult{
			Success: false,
			Error:   fmt.Sprintf("文件不存在: %s", args.FilePath),
		}, nil
	}

	// 检查是否需要压缩
	needsCompress, warning := converter.CheckImageNeedsCompress(fileInfo.Size(), args.TargetSizeKB)
	if !needsCompress {
		return CompressImageResult{
			Success:      true,
			OutputName:   fileInfo.Name(),
			OriginalSize: formatSizeBytes(fileInfo.Size()),
			OutputSize:   formatSizeBytes(fileInfo.Size()),
			Warning:      warning,
		}, nil
	}

	// 执行压缩
	compressArgs := converter.ImageCompressArgs{
		InputPath:    args.FilePath,
		TargetSizeKB: args.TargetSizeKB,
		TargetFormat: args.TargetFormat,
		Quality:      args.Quality,
		MaxWidth:     args.MaxWidth,
	}

	result, err := s.compressor.Compress(ctx, compressArgs)
	if err != nil {
		return CompressImageResult{
			Success: false,
			Error:   fmt.Sprintf("图片压缩失败: %s", err.Error()),
		}, nil
	}

	// 注册到统一的 TempFileStore
	downloadID := s.store.Register(result.OutputPath)
	downloadURL := fmt.Sprintf("/api/v1/convert/download?id=%s", downloadID)

	log.Info("压缩完成",
		zap.String("file", args.FilePath),
		zap.String("output", result.OutputPath),
		zap.Float64("compress_ratio", result.CompressRatio*100),
	)

	return CompressImageResult{
		OutputPath:    result.OutputPath,
		OutputName:    result.OutputName,
		OutputSize:    formatSizeBytes(result.OutputSize),
		OriginalSize:  formatSizeBytes(result.OriginalSize),
		CompressRatio: fmt.Sprintf("%.1f%%", result.CompressRatio*100),
		Resolution:    result.Resolution,
		Format:        result.Format,
		DownloadID:    downloadID,
		DownloadURL:   downloadURL,
		DownloadLink:  fmt.Sprintf("[📥 点击下载文件](%s)", downloadURL),
		Success:       true,
		Warning:       warning,
	}, nil
}

// formatSizeBytes 格式化文件大小为人类可读格式
func formatSizeBytes(bytes int64) string {
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
	}
	if bytes < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(bytes)/1024)
	}
	if bytes < 1024*1024*1024 {
		return fmt.Sprintf("%.1f MB", float64(bytes)/(1024*1024))
	}
	return fmt.Sprintf("%.1f GB", float64(bytes)/(1024*1024*1024))
}
