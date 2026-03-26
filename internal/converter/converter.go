package converter

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"file-agent/internal/config"
)

// ConvertResult 格式转换结果
type ConvertResult struct {
	OutputPath string `json:"output_path"` // 输出文件路径
	OutputName string `json:"output_name"` // 输出文件名
	OutputSize int64  `json:"output_size"` // 输出文件大小（字节）
	FromType   string `json:"from_type"`   // 源文件类型
	ToType     string `json:"to_type"`     // 目标文件类型
}

// Converter 格式转换器接口
type Converter interface {
	// Convert 执行格式转换
	Convert(ctx context.Context, inputPath string) (*ConvertResult, error)

	// SupportedFrom 返回支持的源文件扩展名
	SupportedFrom() []string

	// TargetType 返回目标格式扩展名（如 ".pdf"）
	TargetType() string

	// Name 返回转换器名称（如 "docx-to-pdf"）
	Name() string
}

// conversionKey 用于路由查找的 key: "from_ext -> to_ext"
type conversionKey struct {
	from string // 如 ".docx"
	to   string // 如 ".pdf"
}

// Router 根据源格式和目标格式路由到对应的转换器
type Router struct {
	converters map[conversionKey]Converter
}

// NewRouter 根据配置创建转换器路由
func NewRouter(cfg config.ExtractorConfig) *Router {
	r := &Router{
		converters: make(map[conversionKey]Converter),
	}

	// 注册转换器
	converterList := []Converter{
		NewDocxToPDFConverter(cfg.LibreOfficePath, cfg.TempDir),
		NewMarkdownToPDFConverter(cfg.PandocPath, cfg.TempDir),
		NewPPTToPDFConverter(cfg.LibreOfficePath, cfg.TempDir),
	}

	// 注册图片格式互转转换器（ImageMagick）
	for _, ic := range AllImageConverters(cfg.ImageMagickPath, cfg.TempDir) {
		converterList = append(converterList, ic)
	}

	// 注册视频→音频转换器（FFmpeg）
	for _, vc := range AllVideoToAudioConverters(cfg.FFmpegPath, cfg.TempDir) {
		converterList = append(converterList, vc)
	}

	for _, c := range converterList {
		target := c.TargetType()
		for _, from := range c.SupportedFrom() {
			key := conversionKey{from: strings.ToLower(from), to: strings.ToLower(target)}
			r.converters[key] = c
		}
	}

	return r
}

// Convert 根据文件类型和目标格式自动路由到对应转换器
func (r *Router) Convert(ctx context.Context, inputPath, targetFormat string) (*ConvertResult, error) {
	fromExt := strings.ToLower(filepath.Ext(inputPath))
	toExt := strings.ToLower(targetFormat)
	if !strings.HasPrefix(toExt, ".") {
		toExt = "." + toExt
	}

	key := conversionKey{from: fromExt, to: toExt}
	converter, ok := r.converters[key]
	if !ok {
		return nil, fmt.Errorf("不支持的转换: %s → %s, 支持: %v", fromExt, toExt, r.SupportedConversions())
	}

	return converter.Convert(ctx, inputPath)
}

// SupportedConversions 返回所有支持的转换路径
func (r *Router) SupportedConversions() []string {
	conversions := make([]string, 0, len(r.converters))
	for key := range r.converters {
		conversions = append(conversions, fmt.Sprintf("%s → %s", key.from, key.to))
	}
	return conversions
}
