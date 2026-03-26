package converter

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"go.uber.org/zap"

	"file-agent/internal/logger"
)

// 视频压缩相关常量
const (
	VideoCompressTimeout = 30 * time.Minute // 视频压缩最长超时
	DefaultCRF           = 23              // 默认 CRF 值（质量与体积平衡）
	DefaultPreset        = "medium"        // 默认编码预设
	DefaultAudioBitrate  = 128             // 默认音频码率 (kbps)
	MinVideoBitrate      = 100             // 最低视频码率 (kbps)
	SizeTolerance        = 0.05            // 文件大小容差 5%
)

// VideoCompressor 视频压缩器
type VideoCompressor struct {
	FFmpegPath string
	TempDir    string
}

// NewVideoCompressor 创建视频压缩器
func NewVideoCompressor(ffmpegPath, tempDir string) *VideoCompressor {
	if ffmpegPath == "" {
		ffmpegPath = "ffmpeg"
	}
	if tempDir == "" {
		tempDir = os.TempDir()
	}
	return &VideoCompressor{
		FFmpegPath: ffmpegPath,
		TempDir:    tempDir,
	}
}

// CompressVideoArgs 视频压缩参数
type CompressVideoArgs struct {
	InputPath    string  // 输入文件路径
	TargetSizeMB float64 // 目标大小 (MB)，0 表示使用 CRF 默认压缩
	TargetFormat string  // 目标格式 (mp4/webm/mkv/mov)，空表示保持原格式
	CRF          int     // CRF 值 (0-51)，TargetSizeMB 有值时忽略
	Preset       string  // 编码预设 (ultrafast/fast/medium/slow/veryslow)
	AudioBitrate int     // 音频码率 (kbps)，0 表示使用默认 128
}

// CompressVideoResult 视频压缩结果
type CompressVideoResult struct {
	OutputPath    string  `json:"output_path"`
	OutputName    string  `json:"output_name"`
	OutputSize    int64   `json:"output_size_bytes"`
	OriginalSize  int64   `json:"original_size_bytes"`
	CompressRatio float64 `json:"compress_ratio"` // 压缩率，如 0.723 表示减小了 72.3%
	Duration      float64 `json:"duration_seconds"`
	Resolution    string  `json:"resolution"`
	VideoCodec    string  `json:"video_codec"`
	AudioCodec    string  `json:"audio_codec"`
	VideoBitrate  int     `json:"video_bitrate_kbps"`
	AudioBitrate  int     `json:"audio_bitrate_kbps"`
}

// Compress 执行视频压缩
func (c *VideoCompressor) Compress(ctx context.Context, args CompressVideoArgs) (*CompressVideoResult, error) {
	log := logger.Named("converter.video_compressor")
	log.Info("开始压缩",
		zap.String("input", args.InputPath),
		zap.Float64("target_size_mb", args.TargetSizeMB),
		zap.String("target_format", args.TargetFormat))

	// 设置超时
	compressCtx, cancel := context.WithTimeout(ctx, VideoCompressTimeout)
	defer cancel()

	// Step 1: 探测视频信息
	videoInfo, err := ProbeVideo(compressCtx, c.FFmpegPath, args.InputPath)
	if err != nil {
		return nil, fmt.Errorf("探测视频信息失败: %w", err)
	}
	log.Info("视频信息",
		zap.Float64("duration_sec", videoInfo.Duration),
		zap.Float64("size_mb", videoInfo.FileSizeMB()),
		zap.String("resolution", videoInfo.Resolution()),
		zap.String("codec", videoInfo.VideoCodec))

	// Step 2: 确定输出格式和编码器
	targetFormat := c.resolveTargetFormat(args.InputPath, args.TargetFormat)
	videoCodec, audioCodec := getVideoCodec(targetFormat)

	// Step 3: 确定编码参数
	preset := args.Preset
	if preset == "" {
		preset = DefaultPreset
	}
	audioBitrate := args.AudioBitrate
	if audioBitrate <= 0 {
		audioBitrate = DefaultAudioBitrate
	}

	// Step 4: 准备输出路径
	outDir := filepath.Join(c.TempDir, "compress_output")
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return nil, fmt.Errorf("创建输出目录失败: %w", err)
	}

	baseName := strings.TrimSuffix(filepath.Base(args.InputPath), filepath.Ext(args.InputPath))
	outputExt := "." + targetFormat
	outputPath := filepath.Join(outDir, baseName+"_compressed"+outputExt)

	// Step 5: 选择压缩策略
	var videoBitrateKbps int
	if args.TargetSizeMB > 0 {
		// 二次编码：精确控制目标大小
		videoBitrateKbps = calculateTargetBitrate(args.TargetSizeMB, videoInfo.Duration, audioBitrate)
		log.Info("二次编码模式",
			zap.Int("video_bitrate_kbps", videoBitrateKbps),
			zap.Int("audio_bitrate_kbps", audioBitrate))

		err = c.twoPassEncode(compressCtx, args.InputPath, outputPath, videoBitrateKbps, audioBitrate, videoCodec, audioCodec, preset, targetFormat)
	} else {
		// CRF 模式：默认压缩
		crf := args.CRF
		if crf <= 0 {
			crf = DefaultCRF
		}
		log.Info("CRF 模式", zap.Int("crf", crf), zap.String("preset", preset))

		err = c.crfEncode(compressCtx, args.InputPath, outputPath, crf, audioBitrate, videoCodec, audioCodec, preset, targetFormat)
	}

	if err != nil {
		return nil, fmt.Errorf("视频编码失败: %w", err)
	}

	// Step 6: 验证输出文件
	outputInfo, err := os.Stat(outputPath)
	if err != nil {
		return nil, fmt.Errorf("压缩后的视频文件不存在: %w", err)
	}

	compressRatio := 1.0 - float64(outputInfo.Size())/float64(videoInfo.FileSize)
	log.Info("压缩完成",
		zap.Float64("original_mb", videoInfo.FileSizeMB()),
		zap.Float64("output_mb", float64(outputInfo.Size())/(1024*1024)),
		zap.Float64("compress_ratio_pct", compressRatio*100))

	return &CompressVideoResult{
		OutputPath:    outputPath,
		OutputName:    filepath.Base(outputPath),
		OutputSize:    outputInfo.Size(),
		OriginalSize:  videoInfo.FileSize,
		CompressRatio: compressRatio,
		Duration:      videoInfo.Duration,
		Resolution:    videoInfo.Resolution(),
		VideoCodec:    videoCodec,
		AudioCodec:    audioCodec,
		VideoBitrate:  videoBitrateKbps,
		AudioBitrate:  audioBitrate,
	}, nil
}

// twoPassEncode 二次编码（精确控制文件大小）
func (c *VideoCompressor) twoPassEncode(ctx context.Context, inputPath, outputPath string, videoBitrateKbps, audioBitrateKbps int, videoCodec, audioCodec, preset, targetFormat string) error {
	// 二次编码的统计文件需放在同一目录
	passLogFile := filepath.Join(filepath.Dir(outputPath), "ffmpeg2pass")
	defer c.cleanupPassFiles(passLogFile)

	// Pass 1: 分析视频内容复杂度
	pass1Args := []string{
		"-y",
		"-i", inputPath,
		"-c:v", videoCodec,
		"-b:v", fmt.Sprintf("%dk", videoBitrateKbps),
		"-preset", preset,
		"-pass", "1",
		"-passlogfile", passLogFile,
		"-an", // 第一遍不处理音频
		"-f", "null",
	}
	// macOS/Linux null device
	pass1Args = append(pass1Args, os.DevNull)

	tpLog := logger.Named("converter.video_compressor")
	tpLog.Debug("Pass 1 命令", zap.String("cmd", "ffmpeg "+strings.Join(pass1Args, " ")))
	cmd1 := exec.CommandContext(ctx, c.FFmpegPath, pass1Args...)
	if output, err := cmd1.CombinedOutput(); err != nil {
		return fmt.Errorf("Pass 1 失败: %w, output: %s", err, string(output))
	}
	tpLog.Debug("Pass 1 完成")

	// Pass 2: 根据统计数据进行最优编码
	pass2Args := []string{
		"-y",
		"-i", inputPath,
		"-c:v", videoCodec,
		"-b:v", fmt.Sprintf("%dk", videoBitrateKbps),
		"-preset", preset,
		"-pass", "2",
		"-passlogfile", passLogFile,
		"-c:a", audioCodec,
		"-b:a", fmt.Sprintf("%dk", audioBitrateKbps),
	}

	// MP4 快速启播
	if targetFormat == "mp4" || targetFormat == "mov" {
		pass2Args = append(pass2Args, "-movflags", "+faststart")
	}

	pass2Args = append(pass2Args, outputPath)

	tpLog.Debug("Pass 2 命令", zap.String("cmd", "ffmpeg "+strings.Join(pass2Args, " ")))
	cmd2 := exec.CommandContext(ctx, c.FFmpegPath, pass2Args...)
	if output, err := cmd2.CombinedOutput(); err != nil {
		return fmt.Errorf("Pass 2 失败: %w, output: %s", err, string(output))
	}
	tpLog.Debug("Pass 2 完成")

	return nil
}

// crfEncode CRF 单遍编码（默认压缩）
func (c *VideoCompressor) crfEncode(ctx context.Context, inputPath, outputPath string, crf, audioBitrateKbps int, videoCodec, audioCodec, preset, targetFormat string) error {
	args := []string{
		"-y",
		"-i", inputPath,
		"-c:v", videoCodec,
		"-crf", fmt.Sprintf("%d", crf),
		"-preset", preset,
		"-c:a", audioCodec,
		"-b:a", fmt.Sprintf("%dk", audioBitrateKbps),
	}

	// MP4 快速启播
	if targetFormat == "mp4" || targetFormat == "mov" {
		args = append(args, "-movflags", "+faststart")
	}

	args = append(args, outputPath)

	logger.Named("converter.video_compressor").Debug("CRF 命令", zap.String("cmd", "ffmpeg "+strings.Join(args, " ")))
	cmd := exec.CommandContext(ctx, c.FFmpegPath, args...)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("CRF 编码失败: %w, output: %s", err, string(output))
	}

	return nil
}

// cleanupPassFiles 清理二次编码产生的统计文件
func (c *VideoCompressor) cleanupPassFiles(passLogFile string) {
	// FFmpeg 二次编码会生成 ffmpeg2pass-0.log 和 ffmpeg2pass-0.log.mbtree
	patterns := []string{
		passLogFile + "-0.log",
		passLogFile + "-0.log.mbtree",
		passLogFile + "-0.log.temp",
		passLogFile + "-0.log.mbtree.temp",
	}
	for _, p := range patterns {
		os.Remove(p)
	}
}

// resolveTargetFormat 确定输出格式
func (c *VideoCompressor) resolveTargetFormat(inputPath, targetFormat string) string {
	if targetFormat != "" {
		return strings.ToLower(strings.TrimPrefix(targetFormat, "."))
	}
	// 默认保持原格式，但某些格式建议转为 mp4
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(inputPath), "."))
	switch ext {
	case "mp4", "mkv", "webm", "mov":
		return ext
	default:
		// avi、flv、wmv 等老格式建议转为 mp4
		return "mp4"
	}
}

// calculateTargetBitrate 根据目标文件大小计算视频码率
// targetSizeMB: 目标大小 (MB)
// durationSec: 视频时长 (秒)
// audioBitrateKbps: 音频码率 (kbps)
// 返回值: 视频码率 (kbps)
func calculateTargetBitrate(targetSizeMB float64, durationSec float64, audioBitrateKbps int) int {
	targetSizeKB := targetSizeMB * 1024
	totalBitrateKbps := (targetSizeKB * 8) / durationSec
	videoBitrateKbps := int(math.Floor(totalBitrateKbps)) - audioBitrateKbps

	// 码率下限保护
	if videoBitrateKbps < MinVideoBitrate {
		return MinVideoBitrate
	}
	return videoBitrateKbps
}

// getVideoCodec 根据目标格式返回最优编码器
func getVideoCodec(targetFormat string) (videoCodec, audioCodec string) {
	switch strings.ToLower(targetFormat) {
	case "mp4":
		return "libx264", "aac"
	case "webm":
		return "libvpx-vp9", "libopus"
	case "mkv":
		return "libx264", "aac"
	case "mov":
		return "libx264", "aac"
	case "avi":
		return "libx264", "mp3"
	default:
		return "libx264", "aac"
	}
}

// CheckVideoNeedsCompress 检查视频是否需要压缩
// 返回: needsCompress, warningMessage
func CheckVideoNeedsCompress(videoInfo *VideoInfo, targetSizeMB float64) (bool, string) {
	if targetSizeMB <= 0 {
		return true, "" // 未指定目标大小，使用 CRF 默认压缩
	}

	currentSizeMB := videoInfo.FileSizeMB()

	// 当前大小已经小于目标大小
	if currentSizeMB <= targetSizeMB {
		return false, fmt.Sprintf("当前文件已经只有 %.1fMB，无需压缩到 %.1fMB", currentSizeMB, targetSizeMB)
	}

	// 检查目标码率是否过低
	targetBitrate := calculateTargetBitrate(targetSizeMB, videoInfo.Duration, DefaultAudioBitrate)
	if targetBitrate <= MinVideoBitrate {
		return true, fmt.Sprintf("压缩到 %.1fMB 会导致视频码率极低（约 %dkbps），画质会严重下降。建议目标大小不低于 %.0fMB",
			targetSizeMB, targetBitrate,
			math.Ceil((float64(MinVideoBitrate+DefaultAudioBitrate)*videoInfo.Duration)/(8*1024)))
	}

	return true, ""
}
