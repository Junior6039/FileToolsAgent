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
		Name:        "compress_video",
		Description: "压缩视频文件",
		Scenes:      []string{"*"},
		Factory:     newCompressVideoTool,
	})
}

func newCompressVideoTool(cfg *config.Config, store *storage.TempFileStore) (tool.Tool, error) {
	svc := NewVideoCompressService(cfg.Binary, store)
	return function.NewFunctionTool(
		svc.CompressVideo,
		function.WithName("compress_video"),
		function.WithDescription("压缩视频文件。可以指定目标文件大小(MB)来精确控制输出大小，也可以不指定目标大小使用默认压缩(通常可减小50-70%)。支持同时转换格式(mp4/webm/mkv/mov)。压缩完成后返回下载链接。"),
	), nil
}

// CompressVideoArgs 视频压缩工具的输入参数（供 Agent Tool 使用）
type CompressVideoArgs struct {
	FilePath     string  `json:"file_path" jsonschema:"description=视频文件路径（服务器上的临时文件路径）"`
	TargetSizeMB float64 `json:"target_size_mb,omitempty" jsonschema:"description=目标文件大小(MB)。不指定则使用默认压缩(CRF模式，通常可减小50-70%)"`
	TargetFormat string  `json:"target_format,omitempty" jsonschema:"description=目标视频格式(mp4/webm/mkv/mov)。不指定则保持原格式或自动选择mp4"`
	Quality      string  `json:"quality,omitempty" jsonschema:"description=压缩质量偏好: high(画质优先，压缩慢), medium(平衡，推荐), low(体积优先，画质较差)。默认medium"`
}

// CompressVideoResult 视频压缩工具的输出结果
type CompressVideoResult struct {
	OutputPath    string  `json:"output_path"`
	OutputName    string  `json:"output_name"`
	OutputSize    string  `json:"output_size"`         // 人类可读格式，如 "49.8 MB"
	OriginalSize  string  `json:"original_size"`       // 人类可读格式
	CompressRatio string  `json:"compress_ratio"`      // 如 "80.6%"
	Duration      string  `json:"duration"`            // 如 "5分12秒"
	Resolution    string  `json:"resolution"`          // 如 "1920x1080"
	VideoCodec    string  `json:"video_codec"`
	AudioCodec    string  `json:"audio_codec"`
	DownloadID    string  `json:"download_id"`
	DownloadURL   string  `json:"download_url"`
	DownloadLink  string  `json:"download_link"`       // 预格式化的 Markdown 下载链接，直接输出即可
	Success       bool    `json:"success"`
	Warning       string  `json:"warning,omitempty"`   // 警告信息
	Error         string  `json:"error,omitempty"`
}

// VideoCompressService 视频压缩服务（封装 converter 层）
type VideoCompressService struct {
	cfg        config.ExtractorConfig
	compressor *converter.VideoCompressor
	store      *storage.TempFileStore
}

// NewVideoCompressService 创建视频压缩服务
func NewVideoCompressService(cfg config.ExtractorConfig, store *storage.TempFileStore) *VideoCompressService {
	return &VideoCompressService{
		cfg:        cfg,
		compressor: converter.NewVideoCompressor(cfg.FFmpegPath, cfg.TempDir),
		store:      store,
	}
}

// CompressVideo 执行视频压缩（供 Agent Tool 调用）
func (s *VideoCompressService) CompressVideo(ctx context.Context, args CompressVideoArgs) (CompressVideoResult, error) {
	log := logger.Named("tool.compress_video")
	log.Info("开始处理",
		zap.String("file", args.FilePath),
		zap.Float64("target_mb", args.TargetSizeMB),
		zap.String("format", args.TargetFormat),
		zap.String("quality", args.Quality),
	)

	// 验证文件存在
	fileInfo, err := os.Stat(args.FilePath)
	if os.IsNotExist(err) {
		return CompressVideoResult{
			Success: false,
			Error:   fmt.Sprintf("文件不存在: %s", args.FilePath),
		}, nil
	}

	// 探测视频信息
	videoInfo, err := converter.ProbeVideo(ctx, s.cfg.FFmpegPath, args.FilePath)
	if err != nil {
		return CompressVideoResult{
			Success: false,
			Error:   fmt.Sprintf("无法识别视频文件: %s", err.Error()),
		}, nil
	}

	// 检查是否需要压缩
	needsCompress, warning := converter.CheckVideoNeedsCompress(videoInfo, args.TargetSizeMB)
	if !needsCompress {
		return CompressVideoResult{
			Success:      true,
			OutputName:   fileInfo.Name(),
			OriginalSize: formatSizeBytes(fileInfo.Size()),
			OutputSize:   formatSizeBytes(fileInfo.Size()),
			Duration:     videoInfo.DurationStr(),
			Resolution:   videoInfo.Resolution(),
			Warning:      warning,
		}, nil
	}

	// 转换质量偏好为 CRF / preset
	crf, preset := qualityToParams(args.Quality)

	// 执行压缩
	compressArgs := converter.CompressVideoArgs{
		InputPath:    args.FilePath,
		TargetSizeMB: args.TargetSizeMB,
		TargetFormat: args.TargetFormat,
		CRF:          crf,
		Preset:       preset,
	}

	result, err := s.compressor.Compress(ctx, compressArgs)
	if err != nil {
		return CompressVideoResult{
			Success: false,
			Error:   fmt.Sprintf("视频压缩失败: %s", err.Error()),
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

	return CompressVideoResult{
		OutputPath:    result.OutputPath,
		OutputName:    result.OutputName,
		OutputSize:    formatSizeBytes(result.OutputSize),
		OriginalSize:  formatSizeBytes(result.OriginalSize),
		CompressRatio: fmt.Sprintf("%.1f%%", result.CompressRatio*100),
		Duration:      videoInfo.DurationStr(),
		Resolution:    result.Resolution,
		VideoCodec:    result.VideoCodec,
		AudioCodec:    result.AudioCodec,
		DownloadID:    downloadID,
		DownloadURL:   downloadURL,
		DownloadLink:  fmt.Sprintf("[📥 点击下载文件](%s)", downloadURL),
		Success:       true,
		Warning:       warning,
	}, nil
}

// qualityToParams 将用户友好的质量偏好转换为编码参数
func qualityToParams(quality string) (crf int, preset string) {
	switch strings.ToLower(quality) {
	case "high":
		return 18, "slow"
	case "low":
		return 28, "fast"
	default: // medium 或未指定
		return 23, "medium"
	}
}
