package tools

import (
	"context"
	"fmt"

	"file-agent/internal/config"
	"file-agent/internal/logger"
	"file-agent/internal/registry"
	"file-agent/internal/storage"

	"go.uber.org/zap"

	"trpc.group/trpc-go/trpc-agent-go/tool"
	"trpc.group/trpc-go/trpc-agent-go/tool/function"
)

func init() {
	registry.Register(registry.ToolRegistration{
		Name:        "preprocess_text",
		Description: "预处理长文本：截断超长文本以适配 LLM 上下文窗口",
		Scenes:      []string{"*"},
		Factory:     newPreprocessTextTool,
	})
}

func newPreprocessTextTool(cfg *config.Config, store *storage.TempFileStore) (tool.Tool, error) {
	return function.NewFunctionTool(
		SummarizeTextHandler(cfg.LLM.Summary.MaxInputChars),
		function.WithName("preprocess_text"),
		function.WithDescription("预处理长文本：截断超长文本以适配 LLM 上下文窗口。当提取的文本过长时使用此工具。"),
	), nil
}

// SummarizeTextArgs 文本摘要工具的输入参数
type SummarizeTextArgs struct {
	Text     string `json:"text" jsonschema:"description=需要生成摘要的文本内容"`
	Language string `json:"language,omitempty" jsonschema:"description=摘要输出语言（zh=中文 en=English），默认中文"`
}

// SummarizeTextResult 文本摘要工具的输出结果
type SummarizeTextResult struct {
	Summary string `json:"summary"` // 摘要内容
	Success bool   `json:"success"` // 是否成功
	Error   string `json:"error,omitempty"`
}

// SummarizeTextHandler 文本摘要处理函数
// 注意：在 Agent 模式下，摘要生成由 LLM Agent 本身完成（通过 Instruction），
// 这个 Tool 用于当 Agent 需要对较长文本做预处理截断时使用
func SummarizeTextHandler(maxInputChars int) func(ctx context.Context, args SummarizeTextArgs) (SummarizeTextResult, error) {
	return func(ctx context.Context, args SummarizeTextArgs) (SummarizeTextResult, error) {
		log := logger.Named("tool.preprocess_text")
		log.Info("收到文本", zap.Int("text_len", len(args.Text)))

		if args.Text == "" {
			log.Warn("文本内容为空")
			return SummarizeTextResult{
				Success: false,
				Error:   "文本内容为空，无法进行预处理",
			}, nil // 返回 nil error，让 Agent 能继续循环并告知用户
		}

		// 截断过长文本
		text := args.Text
		if maxInputChars > 0 && len(text) > maxInputChars {
			text = text[:maxInputChars] + "\n\n...[文本已截断，原始长度: " + fmt.Sprintf("%d", len(args.Text)) + " 字符]"
			log.Info("文本已截断",
				zap.Int("max_chars", maxInputChars),
				zap.Int("original_len", len(args.Text)),
			)
		}

		return SummarizeTextResult{
			Summary: text,
			Success: true,
		}, nil
	}
}
