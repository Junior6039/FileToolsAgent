package handler

import (
	"time"

	agentpkg "file-agent/internal/agent"
	"file-agent/internal/config"
	"file-agent/internal/logger"
	"file-agent/internal/prompt"
	"file-agent/internal/storage"
	"file-agent/internal/tools"

	"go.uber.org/zap"
)

// AgentService 基于 trpc-agent-go 的 Agent 服务
// 架构：统一 Agent Function Calling — 所有请求走 Agent 主循环，由 LLM 自动选择 Tool
type AgentService struct {
	bundle           *agentpkg.Bundle
	extractorService *tools.FileExtractorService
	store            *storage.TempFileStore
	cfg              *config.Config
	retryConfig      agentpkg.RetryConfig
}

// NewAgentService 创建 Agent 服务
func NewAgentService(cfg *config.Config, store *storage.TempFileStore) *AgentService {
	// 创建 Prompt 构建器
	promptLoader := prompt.NewLoader(cfg.Prompt.Dir)
	promptBuilder := prompt.NewBuilder(promptLoader, cfg)

	// 使用 Agent 工厂构建 Agent
	// 加载 file_analysis + checklist 两个场景的 Prompt 和 Tool
	factory := agentpkg.NewFactory(cfg, promptBuilder)
	bundle, err := factory.Build("file-agent", store, "file_analysis", "checklist")
	if err != nil {
		logger.L.Fatal("构建 Agent 失败", zap.Error(err))
	}

	// 只创建 handler 自身需要的 Service（Extractor 用于文件上传/保存，无状态）
	extractorSvc := tools.NewFileExtractorService(cfg.Binary)

	// 构建重试配置
	retryCfg := agentpkg.RetryConfig{
		MaxRetries:      cfg.LLM.Retry.MaxRetries,
		InitialInterval: time.Duration(cfg.LLM.Retry.InitialInterval * float64(time.Second)),
		MaxInterval:     time.Duration(cfg.LLM.Retry.MaxInterval * float64(time.Second)),
		Multiplier:      cfg.LLM.Retry.Multiplier,
	}

	logger.L.Info("AgentService 初始化完成",
		zap.String("architecture", "Unified Agent Function Calling"),
	)

	return &AgentService{
		bundle:           bundle,
		extractorService: extractorSvc,
		store:            store,
		cfg:              cfg,
		retryConfig:      retryCfg,
	}
}

// Close 关闭 Agent 服务
func (svc *AgentService) Close() {
	svc.bundle.Close()
}
