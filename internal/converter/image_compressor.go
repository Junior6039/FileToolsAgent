package converter

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"

	"file-agent/internal/logger"
)

// 图片压缩相关常量
const (
	ImageCompressTimeout = 2 * time.Minute // 图片压缩最长超时
	DefaultImageQuality  = 75             // 默认压缩质量
	MinImageQuality      = 10             // 最低压缩质量
	QualityStepDown      = 10             // 每次降低的质量步长
)

// ImageCompressor 图片压缩器
type ImageCompressor struct {
	ImageMagickPath string
	TempDir         string
}

// NewImageCompressor 创建图片压缩器
func NewImageCompressor(imageMagickPath, tempDir string) *ImageCompressor {
	if imageMagickPath == "" {
		imageMagickPath = "convert"
	}
	if tempDir == "" {
		tempDir = os.TempDir()
	}
	return &ImageCompressor{
		ImageMagickPath: imageMagickPath,
		TempDir:         tempDir,
	}
}

// ImageCompressArgs 图片压缩参数
type ImageCompressArgs struct {
	InputPath    string // 输入文件路径
	TargetSizeKB int64  // 目标大小 (KB)，0 表示使用质量百分比压缩
	TargetFormat string // 目标格式 (jpg/png/webp)，空表示保持原格式或智能选择
	Quality      int    // 质量百分比 (1-100)，TargetSizeKB 有值时作为初始值
	MaxWidth     int    // 最大宽度 (像素)，0 表示不限
	MaxHeight    int    // 最大高度 (像素)，0 表示不限
}

// CompressImageResult 图片压缩结果
type CompressImageResult struct {
	OutputPath    string  `json:"output_path"`
	OutputName    string  `json:"output_name"`
	OutputSize    int64   `json:"output_size_bytes"`
	OriginalSize  int64   `json:"original_size_bytes"`
	CompressRatio float64 `json:"compress_ratio"` // 压缩率
	Resolution    string  `json:"resolution"`     // 输出分辨率
	Format        string  `json:"format"`         // 输出格式
}

// ImageInfo 图片基本信息
type ImageInfo struct {
	Width    int
	Height   int
	FileSize int64
	Format   string
}

// Compress 执行图片压缩
func (c *ImageCompressor) Compress(ctx context.Context, args ImageCompressArgs) (*CompressImageResult, error) {
	log := logger.Named("converter.image_compressor")
	log.Info("开始压缩",
		zap.String("input", args.InputPath),
		zap.Int64("target_size_kb", args.TargetSizeKB),
		zap.String("target_format", args.TargetFormat),
		zap.Int("quality", args.Quality))

	// 设置超时
	compressCtx, cancel := context.WithTimeout(ctx, ImageCompressTimeout)
	defer cancel()

	// Step 1: 获取原始图片信息
	originalInfo, err := os.Stat(args.InputPath)
	if err != nil {
		return nil, fmt.Errorf("读取原始文件失败: %w", err)
	}

	// Step 2: 确定输出格式
	targetFormat := c.resolveTargetFormat(args.InputPath, args.TargetFormat)
	outputExt := "." + targetFormat

	// Step 3: 准备输出路径
	outDir := filepath.Join(c.TempDir, "compress_output")
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return nil, fmt.Errorf("创建输出目录失败: %w", err)
	}

	baseName := strings.TrimSuffix(filepath.Base(args.InputPath), filepath.Ext(args.InputPath))
	outputPath := filepath.Join(outDir, baseName+"_compressed"+outputExt)

	// Step 4: 选择压缩策略
	if args.TargetSizeKB > 0 {
		// 精确控制文件大小
		err = c.compressToTargetSize(compressCtx, args, outputPath, targetFormat)
	} else {
		// 使用质量参数压缩
		quality := args.Quality
		if quality <= 0 {
			quality = DefaultImageQuality
		}
		err = c.compressWithQuality(compressCtx, args, outputPath, targetFormat, quality)
	}

	if err != nil {
		return nil, fmt.Errorf("图片压缩失败: %w", err)
	}

	// Step 5: 验证输出文件
	outputInfo, err := os.Stat(outputPath)
	if err != nil {
		return nil, fmt.Errorf("压缩后的图片文件不存在: %w", err)
	}

	// 获取输出图片分辨率
	resolution := c.getImageResolution(compressCtx, outputPath)

	compressRatio := 1.0 - float64(outputInfo.Size())/float64(originalInfo.Size())
	log.Info("压缩完成",
		zap.Float64("original_kb", float64(originalInfo.Size())/1024),
		zap.Float64("output_kb", float64(outputInfo.Size())/1024),
		zap.Float64("compress_ratio_pct", compressRatio*100))

	return &CompressImageResult{
		OutputPath:    outputPath,
		OutputName:    filepath.Base(outputPath),
		OutputSize:    outputInfo.Size(),
		OriginalSize:  originalInfo.Size(),
		CompressRatio: compressRatio,
		Resolution:    resolution,
		Format:        targetFormat,
	}, nil
}

// compressToTargetSize 压缩到目标文件大小
func (c *ImageCompressor) compressToTargetSize(ctx context.Context, args ImageCompressArgs, outputPath, targetFormat string) error {
	// JPEG 格式可以使用 extent 参数直接指定目标大小
	if isJPEGFormat(targetFormat) {
		return c.compressJPEGWithExtent(ctx, args, outputPath)
	}

	// 其他格式使用渐进式质量调节
	return c.compressWithQualityLoop(ctx, args, outputPath, targetFormat)
}

// compressJPEGWithExtent 使用 ImageMagick jpeg:extent 精确控制 JPEG 大小
func (c *ImageCompressor) compressJPEGWithExtent(ctx context.Context, args ImageCompressArgs, outputPath string) error {
	cmdArgs := []string{}

	// 输入文件
	cmdArgs = append(cmdArgs, args.InputPath)

	// 去除 Alpha 通道（JPEG 不支持）
	fromExt := strings.ToLower(filepath.Ext(args.InputPath))
	if fromExt == ".png" || fromExt == ".webp" || fromExt == ".svg" {
		cmdArgs = append(cmdArgs, "-background", "white", "-flatten")
	}

	// 尺寸限制
	if args.MaxWidth > 0 || args.MaxHeight > 0 {
		resizeArg := buildResizeArg(args.MaxWidth, args.MaxHeight)
		cmdArgs = append(cmdArgs, "-resize", resizeArg)
	}

	// 去除元数据减少体积
	cmdArgs = append(cmdArgs, "-strip")

	// 指定目标大小
	cmdArgs = append(cmdArgs, "-define", fmt.Sprintf("jpeg:extent=%dKB", args.TargetSizeKB))

	cmdArgs = append(cmdArgs, outputPath)

	logger.Named("converter.image_compressor").Debug("JPEG extent 命令", zap.String("cmd", "convert "+strings.Join(cmdArgs, " ")))
	cmd := exec.CommandContext(ctx, c.ImageMagickPath, cmdArgs...)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ImageMagick JPEG 压缩失败: %w, output: %s", err, string(output))
	}

	return nil
}

// compressWithQualityLoop 渐进式质量压缩（适用于非 JPEG 格式）
func (c *ImageCompressor) compressWithQualityLoop(ctx context.Context, args ImageCompressArgs, outputPath, targetFormat string) error {
	startQuality := args.Quality
	if startQuality <= 0 {
		startQuality = 85
	}

	targetSizeBytes := args.TargetSizeKB * 1024

	for quality := startQuality; quality >= MinImageQuality; quality -= QualityStepDown {
		cmdArgs := c.buildQualityArgs(args, outputPath, quality)

		cmd := exec.CommandContext(ctx, c.ImageMagickPath, cmdArgs...)
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("ImageMagick 压缩失败 (quality=%d): %w, output: %s", quality, err, string(output))
		}

		info, err := os.Stat(outputPath)
		if err != nil {
			return fmt.Errorf("检查输出文件失败: %w", err)
		}

		logger.Named("converter.image_compressor").Debug("质量调节中",
			zap.Int("quality", quality),
			zap.Float64("current_kb", float64(info.Size())/1024),
			zap.Int64("target_kb", args.TargetSizeKB))

		if info.Size() <= targetSizeBytes {
			return nil // 达到目标
		}
	}

	// 最低质量仍不满足，尝试加入缩放
	logger.Named("converter.image_compressor").Warn("质量调节无法满足目标，尝试降低分辨率")
	return c.compressWithResizeAndQuality(ctx, args, outputPath, targetFormat)
}

// compressWithResizeAndQuality 降低分辨率 + 质量来达到目标大小
func (c *ImageCompressor) compressWithResizeAndQuality(ctx context.Context, args ImageCompressArgs, outputPath, _ string) error {
	targetSizeBytes := args.TargetSizeKB * 1024
	// 逐步缩小到 75%, 50%, 25%
	for _, scale := range []int{75, 50, 25} {
		cmdArgs := []string{args.InputPath}

		// 按比例缩放
		cmdArgs = append(cmdArgs, "-resize", fmt.Sprintf("%d%%", scale))
		cmdArgs = append(cmdArgs, "-quality", fmt.Sprintf("%d", MinImageQuality+10))
		cmdArgs = append(cmdArgs, "-strip")
		cmdArgs = append(cmdArgs, outputPath)

		cmd := exec.CommandContext(ctx, c.ImageMagickPath, cmdArgs...)
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("ImageMagick 缩放压缩失败 (scale=%d%%): %w, output: %s", scale, err, string(output))
		}

		info, err := os.Stat(outputPath)
		if err != nil {
			continue
		}

		logger.Named("converter.image_compressor").Debug("缩放压缩中",
			zap.Int("scale_pct", scale),
			zap.Float64("current_kb", float64(info.Size())/1024),
			zap.Int64("target_kb", args.TargetSizeKB))

		if info.Size() <= targetSizeBytes {
			return nil
		}
	}

	return fmt.Errorf("无法压缩到目标大小 %dKB，即使在最低质量和最小尺寸下仍然过大", args.TargetSizeKB)
}

// compressWithQuality 使用指定质量参数压缩
func (c *ImageCompressor) compressWithQuality(ctx context.Context, args ImageCompressArgs, outputPath, _ string, quality int) error {
	cmdArgs := c.buildQualityArgs(args, outputPath, quality)

	logger.Named("converter.image_compressor").Debug("质量压缩命令", zap.String("cmd", "convert "+strings.Join(cmdArgs, " ")))
	cmd := exec.CommandContext(ctx, c.ImageMagickPath, cmdArgs...)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ImageMagick 质量压缩失败: %w, output: %s", err, string(output))
	}

	return nil
}

// buildQualityArgs 构建质量压缩参数
func (c *ImageCompressor) buildQualityArgs(args ImageCompressArgs, outputPath string, quality int) []string {
	cmdArgs := []string{}

	fromExt := strings.ToLower(filepath.Ext(args.InputPath))
	toExt := strings.ToLower(filepath.Ext(outputPath))

	// SVG 输入时设置密度
	if fromExt == ".svg" {
		cmdArgs = append(cmdArgs, "-density", "300")
	}

	cmdArgs = append(cmdArgs, args.InputPath)

	// 去除 Alpha 通道（当目标格式不支持透明时）
	if (toExt == ".jpg" || toExt == ".jpeg" || toExt == ".bmp") &&
		(fromExt == ".png" || fromExt == ".webp" || fromExt == ".svg") {
		cmdArgs = append(cmdArgs, "-background", "white", "-flatten")
	}

	// 尺寸限制
	if args.MaxWidth > 0 || args.MaxHeight > 0 {
		resizeArg := buildResizeArg(args.MaxWidth, args.MaxHeight)
		cmdArgs = append(cmdArgs, "-resize", resizeArg)
	}

	// 质量参数
	cmdArgs = append(cmdArgs, "-quality", strconv.Itoa(quality))

	// 去除元数据
	cmdArgs = append(cmdArgs, "-strip")

	cmdArgs = append(cmdArgs, outputPath)

	return cmdArgs
}

// resolveTargetFormat 确定输出格式
func (c *ImageCompressor) resolveTargetFormat(inputPath, targetFormat string) string {
	if targetFormat != "" {
		f := strings.ToLower(strings.TrimPrefix(targetFormat, "."))
		// 标准化 jpeg → jpg
		if f == "jpeg" {
			return "jpg"
		}
		return f
	}
	// 默认保持原格式
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(inputPath), "."))
	if ext == "jpeg" {
		return "jpg"
	}
	return ext
}

// getImageResolution 获取图片分辨率
func (c *ImageCompressor) getImageResolution(ctx context.Context, imagePath string) string {
	// 使用 identify 命令获取分辨率
	identifyPath := deriveIdentifyPath(c.ImageMagickPath)
	cmd := exec.CommandContext(ctx, identifyPath, "-format", "%wx%h", imagePath)
	output, err := cmd.Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(output))
}

// CheckImageNeedsCompress 检查图片是否需要压缩
func CheckImageNeedsCompress(fileSize int64, targetSizeKB int64) (bool, string) {
	if targetSizeKB <= 0 {
		return true, "" // 未指定目标大小，使用默认质量压缩
	}

	currentSizeKB := fileSize / 1024
	if currentSizeKB <= targetSizeKB {
		return false, fmt.Sprintf("当前文件已经只有 %dKB，无需压缩到 %dKB", currentSizeKB, targetSizeKB)
	}

	if targetSizeKB < 10 {
		return true, fmt.Sprintf("目标大小 %dKB 极小，压缩后画质可能严重下降", targetSizeKB)
	}

	return true, ""
}

// --- 辅助函数 ---

// buildResizeArg 构建 ImageMagick 的 resize 参数
func buildResizeArg(maxWidth, maxHeight int) string {
	if maxWidth > 0 && maxHeight > 0 {
		return fmt.Sprintf("%dx%d>", maxWidth, maxHeight) // > 表示只缩小不放大
	}
	if maxWidth > 0 {
		return fmt.Sprintf("%dx>", maxWidth)
	}
	if maxHeight > 0 {
		return fmt.Sprintf("x%d>", maxHeight)
	}
	return ""
}

// isJPEGFormat 判断是否为 JPEG 格式
func isJPEGFormat(format string) bool {
	f := strings.ToLower(format)
	return f == "jpg" || f == "jpeg"
}

// deriveIdentifyPath 根据 convert 路径推导 identify 路径
func deriveIdentifyPath(convertPath string) string {
	if convertPath == "" || convertPath == "convert" {
		return "identify"
	}
	if strings.HasSuffix(convertPath, "convert") {
		return strings.TrimSuffix(convertPath, "convert") + "identify"
	}
	return "identify"
}
