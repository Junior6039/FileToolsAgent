package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad_BasicConfig(t *testing.T) {
	tmpDir := t.TempDir()
	configContent := `
server:
  port: 9090
  max_upload_size_mb: 20

extractor:
  libreoffice_path: "/usr/bin/soffice"
  pdftotext_path: "pdftotext"
  temp_dir: "/tmp/test"

llm:
  active_provider: "deepseek"
  summary:
    max_input_chars: 50000
    language: "en"
  providers:
    deepseek:
      api_base: "https://api.deepseek.com/v1"
      api_key: "test-key"
      model: "deepseek-chat"
      max_tokens: 3000
      temperature: 0.5
`
	configPath := filepath.Join(tmpDir, "config.yaml")
	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatalf("创建配置文件失败: %v", err)
	}

	cfg, err := Load(configPath)
	if err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}

	// 验证 Server 配置
	if cfg.Server.Port != 9090 {
		t.Errorf("期望端口 9090, 实际: %d", cfg.Server.Port)
	}
	if cfg.Server.MaxUploadSizeMB != 20 {
		t.Errorf("期望上传限制 20MB, 实际: %d", cfg.Server.MaxUploadSizeMB)
	}

	// 验证 Binary 配置
	if cfg.Binary.LibreOfficePath != "/usr/bin/soffice" {
		t.Errorf("LibreOffice 路径不匹配")
	}

	// 验证 LLM 配置
	if cfg.LLM.ActiveProvider != "deepseek" {
		t.Errorf("期望 active_provider=deepseek, 实际: %s", cfg.LLM.ActiveProvider)
	}
	if cfg.LLM.Summary.MaxInputChars != 50000 {
		t.Errorf("期望 max_input_chars=50000, 实际: %d", cfg.LLM.Summary.MaxInputChars)
	}
	if cfg.LLM.Summary.Language != "en" {
		t.Errorf("期望 language=en, 实际: %s", cfg.LLM.Summary.Language)
	}

	// 验证 Provider 配置
	deepseek, ok := cfg.LLM.Providers["deepseek"]
	if !ok {
		t.Fatal("deepseek provider 未找到")
	}
	if deepseek.Model != "deepseek-chat" {
		t.Errorf("期望 model=deepseek-chat, 实际: %s", deepseek.Model)
	}
	if deepseek.MaxTokens != 3000 {
		t.Errorf("期望 max_tokens=3000, 实际: %d", deepseek.MaxTokens)
	}
}

func TestLoad_DefaultValues(t *testing.T) {
	tmpDir := t.TempDir()
	configContent := `
llm:
  active_provider: "test"
  providers:
    test:
      api_base: "http://localhost"
      api_key: "key"
      model: "model"
`
	configPath := filepath.Join(tmpDir, "config.yaml")
	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatalf("创建配置文件失败: %v", err)
	}

	cfg, err := Load(configPath)
	if err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}

	// 验证默认值
	if cfg.Server.Port != 8080 {
		t.Errorf("默认端口应为 8080, 实际: %d", cfg.Server.Port)
	}
	if cfg.Server.MaxUploadSizeMB != 10 {
		t.Errorf("默认上传限制应为 10MB, 实际: %d", cfg.Server.MaxUploadSizeMB)
	}
	expectedTempDir := filepath.Join(os.TempDir(), "file-agent")
	if cfg.Binary.TempDir != expectedTempDir {
		t.Errorf("默认临时目录应为 %s, 实际: %s", expectedTempDir, cfg.Binary.TempDir)
	}
	// 验证 Prompt 目录默认值（相对于配置文件所在目录）
	expectedPromptDir := filepath.Join(tmpDir, "prompts")
	if cfg.Prompt.Dir != expectedPromptDir {
		t.Errorf("默认 Prompt 目录应为 %s, 实际: %s", expectedPromptDir, cfg.Prompt.Dir)
	}
	if cfg.LLM.Summary.MaxInputChars != 30000 {
		t.Errorf("默认 max_input_chars 应为 30000, 实际: %d", cfg.LLM.Summary.MaxInputChars)
	}
}

func TestLoad_EnvVarReplacement(t *testing.T) {
	tmpDir := t.TempDir()
	configContent := `
llm:
  active_provider: "test"
  providers:
    test:
      api_base: "http://localhost"
      api_key: "${TEST_API_KEY}"
      model: "model"
`
	configPath := filepath.Join(tmpDir, "config.yaml")
	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatalf("创建配置文件失败: %v", err)
	}

	// 设置环境变量
	os.Setenv("TEST_API_KEY", "my-secret-key")
	defer os.Unsetenv("TEST_API_KEY")

	cfg, err := Load(configPath)
	if err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}

	provider := cfg.LLM.Providers["test"]
	if provider.APIKey != "my-secret-key" {
		t.Errorf("环境变量替换失败, 期望 my-secret-key, 实际: %s", provider.APIKey)
	}
}

func TestLoad_FileNotFound(t *testing.T) {
	_, err := Load("/nonexistent/config.yaml")
	if err == nil {
		t.Error("加载不存在的文件应返回错误")
	}
}

func TestGetActiveProvider(t *testing.T) {
	cfg := &Config{
		LLM: LLMConfig{
			ActiveProvider: "deepseek",
			Providers: map[string]ProviderConfig{
				"deepseek": {
					APIBase: "https://api.deepseek.com/v1",
					APIKey:  "key",
					Model:   "deepseek-chat",
				},
			},
		},
	}

	provider, err := cfg.GetActiveProvider()
	if err != nil {
		t.Fatalf("获取 active provider 失败: %v", err)
	}
	if provider.Model != "deepseek-chat" {
		t.Errorf("期望 model=deepseek-chat, 实际: %s", provider.Model)
	}
}

func TestGetActiveProvider_NotFound(t *testing.T) {
	cfg := &Config{
		LLM: LLMConfig{
			ActiveProvider: "nonexistent",
			Providers: map[string]ProviderConfig{
				"deepseek": {},
			},
		},
	}

	_, err := cfg.GetActiveProvider()
	if err == nil {
		t.Error("获取不存在的 provider 应返回错误")
	}
}

func TestValidateActiveProviderAPIKey_CloudProvider(t *testing.T) {
	cfg := &Config{
		LLM: LLMConfig{
			ActiveProvider: "deepseek",
			Providers: map[string]ProviderConfig{
				"deepseek": {APIKey: "sk-valid-key"},
				"openai":   {APIKey: "${OPENAI_API_KEY}"},
				"ollama":   {APIKey: "ollama"},
			},
		},
	}

	valid, invalid, err := cfg.ValidateActiveProviderAPIKey()
	if err != nil {
		t.Fatalf("当前 provider 有有效 key，不应返回错误: %v", err)
	}
	if len(valid) != 1 || valid[0] != "deepseek" {
		t.Errorf("期望仅 deepseek 通过检查，实际: %v", valid)
	}
	if len(invalid) != 0 {
		t.Errorf("期望 0 个无效 provider, 实际: %d (%v)", len(invalid), invalid)
	}
}

func TestValidateActiveProviderAPIKey_Ollama(t *testing.T) {
	cfg := &Config{
		LLM: LLMConfig{
			ActiveProvider: "ollama",
			Providers: map[string]ProviderConfig{
				"deepseek": {APIKey: "${DEEPSEEK_API_KEY}"},
				"ollama":   {APIKey: "ollama"},
			},
		},
	}

	valid, invalid, err := cfg.ValidateActiveProviderAPIKey()
	if err != nil {
		t.Fatalf("ollama 作为当前 provider 时不应报错: %v", err)
	}
	if len(valid) != 0 {
		t.Errorf("期望 0 个有效 provider（ollama 跳过检查）, 实际: %d", len(valid))
	}
	if len(invalid) != 0 {
		t.Errorf("期望 0 个无效 provider, 实际: %d (%v)", len(invalid), invalid)
	}
}

func TestValidateAPIKeys_AllValid(t *testing.T) {
	cfg := &Config{
		LLM: LLMConfig{
			Providers: map[string]ProviderConfig{
				"deepseek": {APIKey: "sk-valid-key"},
				"openai":   {APIKey: "sk-openai-key"},
				"ollama":   {APIKey: "ollama"},
			},
		},
	}

	valid, invalid, err := cfg.ValidateAPIKeys()
	if err != nil {
		t.Fatalf("不应返回错误: %v", err)
	}
	if len(valid) != 2 {
		t.Errorf("期望 2 个有效 provider, 实际: %d (%v)", len(valid), valid)
	}
	if len(invalid) != 0 {
		t.Errorf("期望 0 个无效 provider, 实际: %d (%v)", len(invalid), invalid)
	}
}

func TestValidateAPIKeys_SomeInvalid(t *testing.T) {
	cfg := &Config{
		LLM: LLMConfig{
			Providers: map[string]ProviderConfig{
				"deepseek": {APIKey: "sk-valid-key"},
				"openai":   {APIKey: "${OPENAI_API_KEY}"}, // 未替换的占位符
				"ollama":   {APIKey: "ollama"},            // 排除检查
			},
		},
	}

	valid, invalid, err := cfg.ValidateAPIKeys()
	if err != nil {
		t.Fatalf("有一个有效 key，不应返回错误: %v", err)
	}
	if len(valid) != 1 {
		t.Errorf("期望 1 个有效 provider, 实际: %d (%v)", len(valid), valid)
	}
	if len(invalid) != 1 {
		t.Errorf("期望 1 个无效 provider, 实际: %d (%v)", len(invalid), invalid)
	}
}

func TestValidateAPIKeys_AllInvalid(t *testing.T) {
	cfg := &Config{
		LLM: LLMConfig{
			Providers: map[string]ProviderConfig{
				"deepseek":   {APIKey: "${DEEPSEEK_API_KEY}"},   // 未替换
				"openai":     {APIKey: "${OPENAI_API_KEY}"},     // 未替换
				"openrouter": {APIKey: ""},                       // 空
				"ollama":     {APIKey: "ollama"},                 // 排除检查
			},
		},
	}

	_, _, err := cfg.ValidateAPIKeys()
	if err == nil {
		t.Error("所有 provider 均无有效 key，应返回错误")
	}
}

func TestValidateAPIKeys_OnlyOllama(t *testing.T) {
	cfg := &Config{
		LLM: LLMConfig{
			Providers: map[string]ProviderConfig{
				"ollama": {APIKey: "ollama"},
			},
		},
	}

	valid, invalid, err := cfg.ValidateAPIKeys()
	if err != nil {
		t.Fatalf("只有 ollama 时不应报错: %v", err)
	}
	if len(valid) != 0 {
		t.Errorf("期望 0 个有效 provider（ollama 被排除）, 实际: %d", len(valid))
	}
	if len(invalid) != 0 {
		t.Errorf("期望 0 个无效 provider（ollama 被排除）, 实际: %d", len(invalid))
	}
}

func TestValidateAPIKeys_EmptyProviders(t *testing.T) {
	cfg := &Config{
		LLM: LLMConfig{
			Providers: map[string]ProviderConfig{},
		},
	}

	valid, invalid, err := cfg.ValidateAPIKeys()
	if err != nil {
		t.Fatalf("空 providers 不应报错: %v", err)
	}
	if len(valid) != 0 || len(invalid) != 0 {
		t.Errorf("空 providers 应返回空列表")
	}
}

func TestIsValidAPIKey(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		valid bool
	}{
		{"有效 key", "sk-abc123", true},
		{"空字符串", "", false},
		{"空白字符串", "   ", false},
		{"未替换的环境变量", "${OPENAI_API_KEY}", false},
		{"未替换的环境变量2", "${DEEPSEEK_API_KEY}", false},
		{"ollama 固定 key", "ollama", true},
		{"正常 key 带空格", "  sk-valid  ", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isValidAPIKey(tt.key)
			if got != tt.valid {
				t.Errorf("isValidAPIKey(%q) = %v, 期望 %v", tt.key, got, tt.valid)
			}
		})
	}
}
