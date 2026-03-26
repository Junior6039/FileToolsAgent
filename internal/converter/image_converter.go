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

// 支持的图片格式
var supportedImageFormats = []string{
	".png", ".jpg", ".jpeg", ".webp", ".bmp",
	".tiff", ".tif", ".svg", ".heic",
}

// ImageConverter 使用 ImageMagick 进行图片格式互转
type ImageConverter struct {
	ImageMagickPath string // convert 命令路径
	TempDir         string
	targetType      string // 目标格式（如 ".png"）
}

// NewImageConverter 创建图片转换器
// targetExt 为目标格式，如 ".png"、".jpg" 等
func NewImageConverter(imageMagickPath, tempDir, targetExt string) *ImageConverter {
	if imageMagickPath == "" {
		imageMagickPath = "convert"
	}
	if tempDir == "" {
		tempDir = os.TempDir()
	}
	if !strings.HasPrefix(targetExt, ".") {
		targetExt = "." + targetExt
	}
	return &ImageConverter{
		ImageMagickPath: imageMagickPath,
		TempDir:         tempDir,
		targetType:      strings.ToLower(targetExt),
	}
}

func (c *ImageConverter) Name() string {
	return fmt.Sprintf("image-to-%s", strings.TrimPrefix(c.targetType, "."))
}

func (c *ImageConverter) SupportedFrom() []string {
	// 返回所有非目标格式的图片格式
	var from []string
	for _, ext := range supportedImageFormats {
		if normalizeImageExt(ext) != normalizeImageExt(c.targetType) {
			from = append(from, ext)
		}
	}
	return from
}

func (c *ImageConverter) TargetType() string {
	return c.targetType
}

func (c *ImageConverter) Convert(ctx context.Context, inputPath string) (*ConvertResult, error) {
	log := logger.Named("converter.image")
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
	outputExt := c.targetType
	outputPath := filepath.Join(outDir, baseName+outputExt)

	// 构建 ImageMagick 命令
	// convert input.png output.jpg
	// 对于某些格式需要额外参数
	args := c.buildConvertArgs(inputPath, outputPath)

	cmd := exec.CommandContext(ctx, c.ImageMagickPath, args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("ImageMagick 转换失败: %w, output: %s", err, string(output))
	}

	// 验证输出文件
	info, err := os.Stat(outputPath)
	if err != nil {
		return nil, fmt.Errorf("转换后的图片文件不存在: %s, ImageMagick output: %s", outputPath, string(output))
	}

	fromExt := strings.ToLower(filepath.Ext(inputPath))
	log.Info("转换完成",
		zap.String("input", inputPath),
		zap.String("output", outputPath),
		zap.Int64("size_bytes", info.Size()))

	return &ConvertResult{
		OutputPath: outputPath,
		OutputName: baseName + outputExt,
		OutputSize: info.Size(),
		FromType:   strings.TrimPrefix(fromExt, "."),
		ToType:     strings.TrimPrefix(outputExt, "."),
	}, nil
}

// buildConvertArgs 根据源和目标格式构建 ImageMagick 参数
func (c *ImageConverter) buildConvertArgs(inputPath, outputPath string) []string {
	fromExt := strings.ToLower(filepath.Ext(inputPath))
	toExt := c.targetType

	args := []string{}

	// SVG 输入时设置密度以获得更好质量
	if fromExt == ".svg" {
		args = append(args, "-density", "300")
	}

	args = append(args, inputPath)

	// JPEG 输出时设置质量
	if toExt == ".jpg" || toExt == ".jpeg" {
		args = append(args, "-quality", "95")
	}

	// WebP 输出时设置质量
	if toExt == ".webp" {
		args = append(args, "-quality", "90")
	}

	// 去除 Alpha 通道（当目标格式不支持透明时）
	if (toExt == ".jpg" || toExt == ".jpeg" || toExt == ".bmp") &&
		(fromExt == ".png" || fromExt == ".webp" || fromExt == ".svg") {
		args = append(args, "-background", "white", "-flatten")
	}

	args = append(args, outputPath)
	return args
}

// normalizeImageExt 统一图片扩展名（如 .jpg 和 .jpeg 视为同一格式）
func normalizeImageExt(ext string) string {
	ext = strings.ToLower(ext)
	switch ext {
	case ".jpeg":
		return ".jpg"
	case ".tif":
		return ".tiff"
	default:
		return ext
	}
}

// AllImageConverters 创建所有图片格式互转的转换器集合
func AllImageConverters(imageMagickPath, tempDir string) []*ImageConverter {
	// 去重后的目标格式列表
	targetFormats := []string{".png", ".jpg", ".webp", ".bmp", ".tiff", ".svg", ".heic"}

	var converters []*ImageConverter
	for _, target := range targetFormats {
		converters = append(converters, NewImageConverter(imageMagickPath, tempDir, target))
	}
	return converters
}
