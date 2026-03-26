package agent

import (
	"file-agent/internal/config"
	"file-agent/internal/logger"
	"file-agent/internal/prompt"
	"file-agent/internal/registry"
	"file-agent/internal/storage"

	"go.uber.org/zap"

	"trpc.group/trpc-go/trpc-agent-go/agent/llmagent"
	"trpc.group/trpc-go/trpc-agent-go/model"
	"trpc.group/trpc-go/trpc-agent-go/model/openai"
	"trpc.group/trpc-go/trpc-agent-go/runner"
	"trpc.group/trpc-go/trpc-agent-go/session/inmemory"
	"trpc.group/trpc-go/trpc-agent-go/tool"
)

// Bundle 一个完整的 Agent 运行时
type Bundle struct {
	Runner    runner.Runner
	AgentName string
	Tools     []tool.Tool
}

// Factory 创建 Agent 运行时
type Factory struct {
	cfg           *config.Config
	promptBuilder *prompt.Builder
}

// NewFactory 创建 Agent 工厂
func NewFactory(cfg *config.Config, promptBuilder *prompt.Builder) *Factory {
	return &Factory{
		cfg:           cfg,
		promptBuilder: promptBuilder,
	}
}

// Build 构建 Agent 运行时
// store: 共享的 TempFileStore，传递给 Tool 工厂
// scenes: 该 Agent 支持的场景列表，用于加载对应 Prompt 和 Tool
func (f *Factory) Build(name string, store *storage.TempFileStore, scenes ...string) (*Bundle, error) {
	log := logger.Named("agent.factory")

	// 1. 从注册表构建 Tool 列表（传入共享的 TempFileStore）
	// 当前所有 Tool 均标记为 "*"（所有场景通用），直接构建全部
	// 未来如果需要按场景过滤，可以使用 registry.BuildToolsForScene
	tools, err := registry.BuildTools(f.cfg, store)
	if err != nil {
		return nil, err
	}

	// 2. 构建 Prompt
	instruction, err := f.promptBuilder.Build(scenes...)
	if err != nil {
		return nil, err
	}

	// 3. 创建 LLM Model
	providerCfg, err := f.cfg.GetActiveProvider()
	if err != nil {
		return nil, err
	}
	modelInstance := openai.New(
		providerCfg.Model,
		openai.WithAPIKey(providerCfg.APIKey),
		openai.WithBaseURL(providerCfg.APIBase),
	)

	// 4. 创建 Agent
	agentInstance := llmagent.New(
		name,
		llmagent.WithModel(modelInstance),
		llmagent.WithDescription("智能文件处理 Agent - 支持文件文本提取、结构化摘要生成、文件格式转换"),
		llmagent.WithInstruction(instruction),
		llmagent.WithGenerationConfig(model.GenerationConfig{
			MaxTokens:   intPtr(providerCfg.MaxTokens),
			Temperature: floatPtr(providerCfg.Temperature),
			Stream:      true,
		}),
		llmagent.WithTools(tools),
	)

	// 5. 创建 Runner
	sessionService := inmemory.NewSessionService()
	agentRunner := runner.NewRunner(
		name+"-service",
		agentInstance,
		runner.WithSessionService(sessionService),
	)

	log.Info("Agent 构建完成",
		zap.String("name", name),
		zap.Int("tools", len(tools)),
		zap.Strings("scenes", scenes),
	)

	return &Bundle{
		Runner:    agentRunner,
		AgentName: name,
		Tools:     tools,
	}, nil
}

// Close 关闭 Agent Bundle
func (b *Bundle) Close() {
	b.Runner.Close()
}

func intPtr(i int) *int {
	return &i
}

func floatPtr(f float64) *float64 {
	return &f
}
