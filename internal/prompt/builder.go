package prompt

import (
	"bytes"
	"fmt"

	"file-agent/internal/config"
)

// Builder 组装最终的 System Prompt
type Builder struct {
	loader *Loader
	cfg    *config.Config
}

// NewBuilder 创建 Prompt 构建器
func NewBuilder(loader *Loader, cfg *config.Config) *Builder {
	return &Builder{loader: loader, cfg: cfg}
}

// PromptData 模板渲染数据
type PromptData struct {
	Language      string // "zh" / "en"
	LanguageName  string // "中文" / "English"
	MaxInputChars int    // 文本截断阈值
}

// Build 构建指定场景的 Instruction
// 逻辑: base.tmpl + scene.tmpl 拼接
func (b *Builder) Build(scenes ...string) (string, error) {
	data := b.buildData()

	var buf bytes.Buffer

	// 1. 渲染 base 模板
	baseTmpl, err := b.loader.Load("base")
	if err != nil {
		return "", fmt.Errorf("加载 base 模板失败: %w", err)
	}
	if err := baseTmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("渲染 base 模板失败: %w", err)
	}

	// 2. 渲染各场景模板并追加
	for _, scene := range scenes {
		sceneTmpl, err := b.loader.Load(scene)
		if err != nil {
			return "", fmt.Errorf("加载场景模板失败 [%s]: %w", scene, err)
		}
		buf.WriteString("\n\n")
		if err := sceneTmpl.Execute(&buf, data); err != nil {
			return "", fmt.Errorf("渲染场景模板失败 [%s]: %w", scene, err)
		}
	}

	return buf.String(), nil
}

func (b *Builder) buildData() PromptData {
	lang := b.cfg.LLM.Summary.Language
	if lang == "" {
		lang = "zh"
	}
	langName := "中文"
	if lang == "en" {
		langName = "English"
	}
	return PromptData{
		Language:      lang,
		LanguageName:  langName,
		MaxInputChars: b.cfg.LLM.Summary.MaxInputChars,
	}
}
