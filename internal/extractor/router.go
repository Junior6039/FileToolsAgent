package extractor

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"file-agent/internal/config"
)

// Router 根据文件扩展名路由到对应的提取器
type Router struct {
	extractors map[string]Extractor // ext → extractor
}

// NewRouter 根据配置创建提取器路由
func NewRouter(cfg config.ExtractorConfig) *Router {
	r := &Router{
		extractors: make(map[string]Extractor),
	}

	// 注册各提取器
	extractorList := []Extractor{
		NewPDFExtractor(cfg.PDFToTextPath),
		NewOfficeExtractor(cfg.LibreOfficePath, cfg.TempDir),
		NewTextExtractor(),
	}

	for _, ext := range extractorList {
		for _, t := range ext.SupportedTypes() {
			r.extractors[strings.ToLower(t)] = ext
		}
	}

	return r
}

// Extract 根据文件类型自动路由到对应提取器
func (r *Router) Extract(ctx context.Context, filePath string) (*Result, error) {
	ext := strings.ToLower(filepath.Ext(filePath))
	extractor, ok := r.extractors[ext]
	if !ok {
		return nil, fmt.Errorf("不支持的文件类型: %s, 支持: %v", ext, r.SupportedTypes())
	}
	return extractor.Extract(ctx, filePath)
}

// SupportedTypes 返回所有支持的文件类型
func (r *Router) SupportedTypes() []string {
	types := make([]string, 0, len(r.extractors))
	seen := make(map[string]bool)
	for ext := range r.extractors {
		if !seen[ext] {
			types = append(types, ext)
			seen[ext] = true
		}
	}
	return types
}
