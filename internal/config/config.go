package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config 顶层配置结构
type Config struct {
	Server ServerConfig `yaml:"server"`
	Binary BinaryConfig `yaml:"binary"` // 外部二进制工具路径（原 ExtractorConfig）
	Prompt PromptConfig `yaml:"prompt"` // Prompt 模板配置
	Log    LogConfig    `yaml:"log"`    // 日志配置
	LLM    LLMConfig    `yaml:"llm"`
}

// rawConfig 用于反序列化时支持新旧配置字段
type rawConfig struct {
	Server    ServerConfig `yaml:"server"`
	Binary    BinaryConfig `yaml:"binary"`
	Extractor BinaryConfig `yaml:"extractor"` // 向后兼容旧字段
	Prompt    PromptConfig `yaml:"prompt"`
	Log       rawLogConfig `yaml:"log"`
	LLM       LLMConfig    `yaml:"llm"`
}

// rawLogConfig 用于反序列化，使用 *bool 区分"未设置"和"显式设置为 false"
type rawLogConfig struct {
	Level      string `yaml:"level"`
	FilePath   string `yaml:"file_path"`
	MaxSizeMB  int    `yaml:"max_size_mb"`
	MaxBackups int    `yaml:"max_backups"`
	MaxAgeDays int    `yaml:"max_age_days"`
	Compress   *bool  `yaml:"compress"`
	Console    *bool  `yaml:"console"`
}

// LogConfig 日志配置
type LogConfig struct {
	Level      string `yaml:"level"`        // 日志级别: debug/info/warn/error，默认 info
	FilePath   string `yaml:"file_path"`    // 日志文件路径，默认 logs/file-agent.log
	MaxSizeMB  int    `yaml:"max_size_mb"`  // 单文件最大大小 (MB)，默认 100
	MaxBackups int    `yaml:"max_backups"`  // 保留旧文件数量，默认 5
	MaxAgeDays int    `yaml:"max_age_days"` // 保留天数，默认 30
	Compress   bool   `yaml:"compress"`     // 是否压缩旧文件，默认 true
	Console    bool   `yaml:"console"`      // 是否同时输出到控制台，默认 true
}

// ServerConfig 服务配置
type ServerConfig struct {
	Port            int `yaml:"port"`
	MaxUploadSizeMB int `yaml:"max_upload_size_mb"`
}

// BinaryConfig 外部二进制工具路径（原 ExtractorConfig）
type BinaryConfig struct {
	LibreOfficePath string `yaml:"libreoffice_path"`
	PandocPath      string `yaml:"pandoc_path"`
	PDFToTextPath   string `yaml:"pdftotext_path"`
	ImageMagickPath string `yaml:"imagemagick_path"`
	FFmpegPath      string `yaml:"ffmpeg_path"`
	TempDir         string `yaml:"temp_dir"`
}

// ExtractorConfig 是 BinaryConfig 的别名，保持向后兼容
type ExtractorConfig = BinaryConfig

// PromptConfig Prompt 模板配置
type PromptConfig struct {
	Dir string `yaml:"dir"`
}

// LLMConfig LLM代理层配置
type LLMConfig struct {
	ActiveProvider string                    `yaml:"active_provider"`
	Summary        SummaryConfig             `yaml:"summary"`
	Retry          RetryConfig               `yaml:"retry"`
	Providers      map[string]ProviderConfig `yaml:"providers"`
}

// RetryConfig LLM 调用重试配置
type RetryConfig struct {
	MaxRetries      int     `yaml:"max_retries"`       // 最大重试次数，默认 3
	InitialInterval float64 `yaml:"initial_interval_s"` // 初始等待秒数，默认 2
	MaxInterval     float64 `yaml:"max_interval_s"`     // 最大等待秒数，默认 30
	Multiplier      float64 `yaml:"multiplier"`         // 退避倍数，默认 2.0
}

// SummaryConfig 摘要相关配置
type SummaryConfig struct {
	MaxInputChars int    `yaml:"max_input_chars"`
	Language      string `yaml:"language"`
}

// ProviderConfig 单个 LLM Provider 配置（OpenAI 兼容格式）
type ProviderConfig struct {
	APIBase     string  `yaml:"api_base"`
	APIKey      string  `yaml:"api_key"`
	Model       string  `yaml:"model"`
	MaxTokens   int     `yaml:"max_tokens"`
	Temperature float64 `yaml:"temperature"`
}

// Load 从文件加载配置，支持环境变量替换
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取配置文件失败: %w", err)
	}

	// 环境变量替换: ${VAR_NAME} → os.Getenv("VAR_NAME")
	content := expandEnv(string(data))

	var raw rawConfig
	if err := yaml.Unmarshal([]byte(content), &raw); err != nil {
		return nil, fmt.Errorf("解析配置文件失败: %w", err)
	}

	cfg := &Config{
		Server: raw.Server,
		Binary: raw.Binary,
		Prompt: raw.Prompt,
		Log: LogConfig{
			Level:      raw.Log.Level,
			FilePath:   raw.Log.FilePath,
			MaxSizeMB:  raw.Log.MaxSizeMB,
			MaxBackups: raw.Log.MaxBackups,
			MaxAgeDays: raw.Log.MaxAgeDays,
			Compress:   true, // 默认 true
			Console:    true, // 默认 true
		},
		LLM: raw.LLM,
	}

	// 如果配置文件显式设置了 compress/console，使用配置值
	if raw.Log.Compress != nil {
		cfg.Log.Compress = *raw.Log.Compress
	}
	if raw.Log.Console != nil {
		cfg.Log.Console = *raw.Log.Console
	}

	// 向后兼容：如果旧配置使用 "extractor" 字段且 "binary" 字段为空
	if cfg.Binary == (BinaryConfig{}) && raw.Extractor != (BinaryConfig{}) {
		cfg.Binary = raw.Extractor
		fmt.Printf("[Config] 检测到旧的 'extractor' 配置字段，已自动迁移至 'binary'，建议将配置文件中的 'extractor:' 改为 'binary:'\n")
	}

	// 设置默认值
	if cfg.Server.Port == 0 {
		cfg.Server.Port = 8080
	}
	if cfg.Server.MaxUploadSizeMB == 0 {
		cfg.Server.MaxUploadSizeMB = 10
	}
	if cfg.Binary.TempDir == "" {
		cfg.Binary.TempDir = filepath.Join(os.TempDir(), "file-agent")
	}
	if cfg.Prompt.Dir == "" {
		cfg.Prompt.Dir = "prompts"
	}
	// 如果 Prompt.Dir 是相对路径，基于配置文件所在目录转为绝对路径
	if !filepath.IsAbs(cfg.Prompt.Dir) {
		configDir := filepath.Dir(path)
		cfg.Prompt.Dir = filepath.Join(configDir, cfg.Prompt.Dir)
	}
	// 日志配置默认值
	if cfg.Log.Level == "" {
		cfg.Log.Level = "info"
	}
	if cfg.Log.FilePath == "" {
		cfg.Log.FilePath = "logs/file-agent.log"
	}
	if cfg.Log.MaxSizeMB == 0 {
		cfg.Log.MaxSizeMB = 100
	}
	if cfg.Log.MaxBackups == 0 {
		cfg.Log.MaxBackups = 5
	}
	if cfg.Log.MaxAgeDays == 0 {
		cfg.Log.MaxAgeDays = 30
	}
	if cfg.LLM.Summary.MaxInputChars == 0 {
		cfg.LLM.Summary.MaxInputChars = 30000
	}
	// 重试配置默认值
	if cfg.LLM.Retry.MaxRetries == 0 {
		cfg.LLM.Retry.MaxRetries = 3
	}
	if cfg.LLM.Retry.InitialInterval == 0 {
		cfg.LLM.Retry.InitialInterval = 2.0
	}
	if cfg.LLM.Retry.MaxInterval == 0 {
		cfg.LLM.Retry.MaxInterval = 30.0
	}
	if cfg.LLM.Retry.Multiplier == 0 {
		cfg.LLM.Retry.Multiplier = 2.0
	}

	return cfg, nil
}

// Extractor 返回 Binary 配置（向后兼容快捷方法）
// Deprecated: 请直接使用 cfg.Binary
func (c *Config) Extractor() BinaryConfig {
	return c.Binary
}

// expandEnv 替换 ${VAR} 格式的环境变量
func expandEnv(s string) string {
	return os.Expand(s, func(key string) string {
		// 去掉可能的花括号
		key = strings.TrimPrefix(key, "{")
		key = strings.TrimSuffix(key, "}")
		if val := os.Getenv(key); val != "" {
			return val
		}
		return "${" + key + "}" // 未设置则保留原样
	})
}

// GetActiveProvider 获取当前激活的 Provider 配置
func (c *Config) GetActiveProvider() (*ProviderConfig, error) {
	provider, ok := c.LLM.Providers[c.LLM.ActiveProvider]
	if !ok {
		return nil, fmt.Errorf("未找到 LLM provider: %s, 可用: %v", c.LLM.ActiveProvider, availableProviders(c.LLM.Providers))
	}
	return &provider, nil
}

// ValidateActiveProviderAPIKey 检查当前激活的 Provider 是否具备可用 API Key。
// 对于无需 API Key 的本地 Provider（如 ollama）直接通过，避免备用 Provider 未配置时阻塞启动。
func (c *Config) ValidateActiveProviderAPIKey() ([]string, []string, error) {
	activeProvider := strings.TrimSpace(c.LLM.ActiveProvider)
	if activeProvider == "" {
		return nil, nil, fmt.Errorf("未配置 active_provider")
	}

	provider, ok := c.LLM.Providers[activeProvider]
	if !ok {
		return nil, []string{activeProvider}, fmt.Errorf("active provider %q 未配置，可用: %v", activeProvider, availableProviders(c.LLM.Providers))
	}

	if skipAPIKeyCheckProviders[activeProvider] {
		return nil, nil, nil
	}

	if isValidAPIKey(provider.APIKey) {
		return []string{activeProvider}, nil, nil
	}

	return nil, []string{activeProvider}, fmt.Errorf(
		"active provider %q 未配置有效的 API Key，请通过环境变量或配置文件设置",
		activeProvider,
	)
}

func availableProviders(providers map[string]ProviderConfig) []string {
	keys := make([]string, 0, len(providers))
	for k := range providers {
		keys = append(keys, k)
	}
	return keys
}

// skipAPIKeyCheckProviders 不需要检查 API Key 的 Provider 列表（本地部署等）
var skipAPIKeyCheckProviders = map[string]bool{
	"ollama": true,
}

// ValidateAPIKeys 检查所有配置的 Provider 的 API Key
// 排除不需要 API Key 的 Provider（如 ollama），如果剩余的 Provider 全部没有有效的 API Key，则返回错误
// 返回值：validProviders（有效 key 的 provider 名称列表）, invalidProviders（无效 key 的 provider 名称列表）, error
func (c *Config) ValidateAPIKeys() ([]string, []string, error) {
	var validProviders []string
	var invalidProviders []string

	for name, provider := range c.LLM.Providers {
		// 跳过不需要 API Key 的 Provider
		if skipAPIKeyCheckProviders[name] {
			continue
		}

		if isValidAPIKey(provider.APIKey) {
			validProviders = append(validProviders, name)
		} else {
			invalidProviders = append(invalidProviders, name)
		}
	}

	// 如果没有需要检查的 provider（全部都是 ollama 类的），视为通过
	if len(validProviders) == 0 && len(invalidProviders) == 0 {
		return validProviders, invalidProviders, nil
	}

	// 如果所有需要检查的 provider 都没有有效的 API Key
	if len(validProviders) == 0 {
		return validProviders, invalidProviders, fmt.Errorf(
			"所有 LLM Provider 均未配置有效的 API Key（需要检查的: %v）。请通过环境变量或配置文件设置至少一个 Provider 的 API Key",
			invalidProviders,
		)
	}

	return validProviders, invalidProviders, nil
}

// isValidAPIKey 判断 API Key 是否有效
// 无效的情况：空字符串、未替换的环境变量占位符 ${VAR_NAME}
func isValidAPIKey(key string) bool {
	key = strings.TrimSpace(key)
	if key == "" {
		return false
	}
	// 未替换的环境变量占位符，如 ${OPENAI_API_KEY}
	if strings.HasPrefix(key, "${") && strings.HasSuffix(key, "}") {
		return false
	}
	return true
}
