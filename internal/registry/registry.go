package registry

import (
	"fmt"
	"sort"
	"sync"

	"file-agent/internal/config"
	"file-agent/internal/logger"
	"file-agent/internal/storage"

	"go.uber.org/zap"

	"trpc.group/trpc-go/trpc-agent-go/tool"
)

// ToolFactory 是 Tool 的工厂函数
// 接收配置和共享的 TempFileStore，返回 tool.Tool 实例
// 每个 Tool 在 init() 中注册自己的工厂函数
type ToolFactory func(cfg *config.Config, store *storage.TempFileStore) (tool.Tool, error)

// ToolRegistration 描述一个已注册的 Tool
type ToolRegistration struct {
	Name        string      // Tool 名称（如 "extract_text"）
	Description string      // Tool 功能描述
	Factory     ToolFactory // 工厂函数
	Scenes      []string    // 该 Tool 适用的场景（如 ["file_analysis", "checklist"]），"*" 表示所有场景
}

var (
	mu            sync.RWMutex
	registrations []ToolRegistration
)

// Register 注册一个 Tool（在 init() 中调用）
func Register(reg ToolRegistration) {
	mu.Lock()
	defer mu.Unlock()

	// 检查名称唯一性
	for _, r := range registrations {
		if r.Name == reg.Name {
			// init() 阶段 logger 可能还没初始化，使用 panic
			panic(fmt.Sprintf("[Registry] Tool 名称冲突: %s", reg.Name))
		}
	}
	registrations = append(registrations, reg)
	// init() 阶段只能用标准输出，logger 此时尚未初始化
	fmt.Printf("[Registry] 已注册 Tool: %s (场景: %v)\n", reg.Name, reg.Scenes)
}

// BuildTools 根据配置构建所有 Tool 实例
func BuildTools(cfg *config.Config, store *storage.TempFileStore) ([]tool.Tool, error) {
	mu.RLock()
	defer mu.RUnlock()

	log := logger.Named("registry")

	// 按名称排序，确保确定性顺序
	sorted := make([]ToolRegistration, len(registrations))
	copy(sorted, registrations)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Name < sorted[j].Name
	})

	var tools []tool.Tool
	for _, reg := range sorted {
		t, err := reg.Factory(cfg, store)
		if err != nil {
			return nil, fmt.Errorf("构建 Tool [%s] 失败: %w", reg.Name, err)
		}
		tools = append(tools, t)
		log.Info("已构建 Tool", zap.String("name", reg.Name))
	}
	return tools, nil
}

// BuildToolsForScene 只构建某个场景需要的 Tool
func BuildToolsForScene(cfg *config.Config, store *storage.TempFileStore, scene string) ([]tool.Tool, error) {
	mu.RLock()
	defer mu.RUnlock()

	var tools []tool.Tool
	for _, reg := range registrations {
		for _, s := range reg.Scenes {
			if s == scene || s == "*" {
				t, err := reg.Factory(cfg, store)
				if err != nil {
					return nil, fmt.Errorf("构建 Tool [%s] 失败: %w", reg.Name, err)
				}
				tools = append(tools, t)
				break
			}
		}
	}
	return tools, nil
}

// GetRegistrations 获取所有注册信息（用于调试/健康检查）
func GetRegistrations() []ToolRegistration {
	mu.RLock()
	defer mu.RUnlock()
	result := make([]ToolRegistration, len(registrations))
	copy(result, registrations)
	return result
}

// Reset 清除所有注册（仅用于测试）
func Reset() {
	mu.Lock()
	defer mu.Unlock()
	registrations = nil
}
