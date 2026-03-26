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

// 支持的视频输入格式
var supportedVideoFormats = []string{
	".mp4", ".avi", ".mkv", ".mov", ".flv", ".wmv", ".webm",
	".m4v", ".3gp", ".ts", ".mts",
}

// 支持的音频输出格式
var supportedAudioOutputFormats = []string{
	".mp3", ".aac", ".wav", ".flac", ".ogg",
}

// VideoToAudioConverter 使用 FFmpeg 从视频中提取音频
type VideoToAudioConverter struct {
	FFmpegPath string
	TempDir    string
	targetType string // 目标音频格式（如 ".mp3"）
}

// NewVideoToAudioConverter 创建视频→音频转换器
// targetExt 为目标格式，如 ".mp3"、".aac"、".wav" 等
func NewVideoToAudioConverter(ffmpegPath, tempDir, targetExt string) *VideoToAudioConverter {
	if ffmpegPath == "" {
		ffmpegPath = "ffmpeg"
	}
	if tempDir == "" {
		tempDir = os.TempDir()
	}
	if !strings.HasPrefix(targetExt, ".") {
		targetExt = "." + targetExt
	}
	return &VideoToAudioConverter{
		FFmpegPath: ffmpegPath,
		TempDir:    tempDir,
		targetType: strings.ToLower(targetExt),
	}
}

func (c *VideoToAudioConverter) Name() string {
	return fmt.Sprintf("video-to-%s", strings.TrimPrefix(c.targetType, "."))
}

func (c *VideoToAudioConverter) SupportedFrom() []string {
	return supportedVideoFormats
}

func (c *VideoToAudioConverter) TargetType() string {
	return c.targetType
}

func (c *VideoToAudioConverter) Convert(ctx context.Context, inputPath string) (*ConvertResult, error) {
	log := logger.Named("converter.video_to_audio")
	log.Info("开始转换",
		zap.String("input", inputPath),
		zap.String("target_type", c.targetType))

	// 确保输出目录存在
	outDir := filepath.Join(c.TempDir, "convert_output")
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return nil, fmt.Errorf("创建输出目录失败: %w", err)
	}

	// 输出文件路径
	baseName := strings.TrimSuffix(filepath.Base(inputPath), filepath.Ext(inputPath))
	outputPath := filepath.Join(outDir, baseName+c.targetType)

	// 构建 FFmpeg 命令
	args := c.buildFFmpegArgs(inputPath, outputPath)

	cmd := exec.CommandContext(ctx, c.FFmpegPath, args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("FFmpeg 提取音频失败: %w, output: %s", err, string(output))
	}

	// 验证输出文件
	info, err := os.Stat(outputPath)
	if err != nil {
		return nil, fmt.Errorf("转换后的音频文件不存在: %s, FFmpeg output: %s", outputPath, string(output))
	}

	fromExt := strings.ToLower(filepath.Ext(inputPath))
	log.Info("转换完成",
		zap.String("input", inputPath),
		zap.String("output", outputPath),
		zap.Int64("size_bytes", info.Size()))

	return &ConvertResult{
		OutputPath: outputPath,
		OutputName: baseName + c.targetType,
		OutputSize: info.Size(),
		FromType:   strings.TrimPrefix(fromExt, "."),
		ToType:     strings.TrimPrefix(c.targetType, "."),
	}, nil
}

// buildFFmpegArgs 根据目标音频格式构建 FFmpeg 参数
func (c *VideoToAudioConverter) buildFFmpegArgs(inputPath, outputPath string) []string {
	// 基础参数：-i 输入文件 -vn 不处理视频 -y 覆盖输出
	args := []string{
		"-i", inputPath,
		"-vn", // 不包含视频流
		"-y",  // 覆盖已有输出文件
	}

	switch c.targetType {
	case ".mp3":
		// MP3: 使用 libmp3lame 编码器，192kbps 比特率
		args = append(args, "-acodec", "libmp3lame", "-ab", "192k", "-ar", "44100")
	case ".aac":
		// AAC: 使用 aac 编码器，192kbps 比特率
		args = append(args, "-acodec", "aac", "-ab", "192k", "-ar", "44100")
	case ".wav":
		// WAV: PCM 无损格式
		args = append(args, "-acodec", "pcm_s16le", "-ar", "44100")
	case ".flac":
		// FLAC: 无损压缩
		args = append(args, "-acodec", "flac", "-ar", "44100")
	case ".ogg":
		// OGG: 使用 libvorbis 编码器
		args = append(args, "-acodec", "libvorbis", "-ab", "192k", "-ar", "44100")
	default:
		// 默认使用 MP3
		args = append(args, "-acodec", "libmp3lame", "-ab", "192k", "-ar", "44100")
	}

	args = append(args, outputPath)
	return args
}

// AllVideoToAudioConverters 创建所有视频→音频的转换器
func AllVideoToAudioConverters(ffmpegPath, tempDir string) []*VideoToAudioConverter {
	var converters []*VideoToAudioConverter
	for _, target := range supportedAudioOutputFormats {
		converters = append(converters, NewVideoToAudioConverter(ffmpegPath, tempDir, target))
	}
	return converters
}
