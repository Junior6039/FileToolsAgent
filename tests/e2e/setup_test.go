package e2e

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"file-agent/internal/config"
	"file-agent/internal/handler"
	"file-agent/internal/storage"

	// 空白导入：触发 tools 包中所有 Tool 的 init() 自注册
	_ "file-agent/internal/tools"
)

// testServer 封装测试用的 HTTP 服务
type testServer struct {
	server  *http.Server
	baseURL string
	cfg     *config.Config
}

// setupTestServer 启动一个使用 AgentService 的 HTTP Server 用于端到端测试
// AgentService 的 handler 方法签名是 func(w, r) error，这里用适配器包装为标准 http.HandlerFunc
func setupTestServer(t *testing.T) *testServer {
	t.Helper()

	configPath := findConfigPath(t)

	cfg, err := config.Load(configPath)
	if err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}

	// 使用独立的测试临时目录
	testTempDir, err := os.MkdirTemp("", "file-agent-e2e-*")
	if err != nil {
		t.Fatalf("创建测试临时目录失败: %v", err)
	}
	cfg.Binary.TempDir = testTempDir
	t.Cleanup(func() {
		os.RemoveAll(testTempDir)
	})

	// 创建 AgentService
	tempStore := storage.NewTempFileStore(30*time.Minute, 5*time.Minute)
	agentService := handler.NewAgentService(cfg, tempStore)
	t.Cleanup(func() {
		agentService.Close()
		tempStore.Close()
	})

	// 注册路由 — 适配 handler 的 func(w, r) error 签名为标准 http.HandlerFunc
	mux := http.NewServeMux()

	mux.HandleFunc("/api/v1/chat", adaptHandler(agentService.HandleChat))
	mux.HandleFunc("/api/v1/stream", adaptHandler(agentService.HandleStream))
	mux.HandleFunc("/api/v1/summarize", adaptHandler(agentService.HandleFileUpload))
	mux.HandleFunc("/api/v1/summarize/stream", adaptHandler(agentService.HandleFileUploadStream))
	mux.HandleFunc("/api/v1/convert", adaptHandler(agentService.HandleConvert))
	mux.HandleFunc("/api/v1/convert/download", adaptHandler(agentService.HandleConvertDownload))
	mux.HandleFunc("/health", adaptHandler(agentService.HandleHealth))

	// 动态分配端口
	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatalf("监听端口失败: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port

	server := &http.Server{
		Handler: mux,
	}

	go func() {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			log.Printf("测试服务异常退出: %v", err)
		}
	}()

	baseURL := fmt.Sprintf("http://localhost:%d", port)

	// 等待服务就绪
	waitForServer(t, baseURL+"/health", 10*time.Second)

	ts := &testServer{
		server:  server,
		baseURL: baseURL,
		cfg:     cfg,
	}

	t.Cleanup(func() {
		ts.shutdown()
	})

	return ts
}

// adaptHandler 将 func(w, r) error 适配为标准 http.HandlerFunc
// AgentService 的 handler 方法返回 error，而标准 HTTP 需要 http.HandlerFunc
func adaptHandler(h func(http.ResponseWriter, *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			log.Printf("[Test] handler error: %v", err)
		}
	}
}

// shutdown 优雅关闭测试服务
func (ts *testServer) shutdown() {
	if ts.server != nil {
		ts.server.Close()
	}
}

// waitForServer 等待服务就绪
func waitForServer(t *testing.T, healthURL string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resp, err := http.Get(healthURL)
		if err == nil && resp.StatusCode == http.StatusOK {
			resp.Body.Close()
			return
		}
		if resp != nil {
			resp.Body.Close()
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("服务未能在 %v 内就绪: %s", timeout, healthURL)
}

// findConfigPath 查找项目根目录下的配置文件
func findConfigPath(t *testing.T) string {
	t.Helper()

	// 优先使用环境变量
	if envPath := os.Getenv("CONFIG_PATH"); envPath != "" {
		return envPath
	}

	// 从测试目录向上查找 configs/config.yaml
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("获取工作目录失败: %v", err)
	}

	for i := 0; i < 5; i++ {
		candidate := filepath.Join(dir, "configs", "config.yaml")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
		dir = filepath.Dir(dir)
	}

	t.Fatal("未找到 configs/config.yaml，请设置 CONFIG_PATH 环境变量")
	return ""
}

// findTestdataPath 查找 testdata 目录路径
func findTestdataPath(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("获取工作目录失败: %v", err)
	}
	return filepath.Join(dir, "testdata")
}

// ---- multipart 辅助函数 ----

// newMultipartWriter 创建 multipart form writer，添加文件和额外参数
func newMultipartWriter(body *bytes.Buffer, filename string, file io.Reader, params map[string]string) *multipart.Writer {
	writer := multipart.NewWriter(body)

	// 添加文件
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		panic(fmt.Sprintf("创建 form file 失败: %v", err))
	}
	if _, err := io.Copy(part, file); err != nil {
		panic(fmt.Sprintf("写入文件内容失败: %v", err))
	}

	// 添加额外参数
	for key, val := range params {
		if err := writer.WriteField(key, val); err != nil {
			panic(fmt.Sprintf("写入字段 %s 失败: %v", key, err))
		}
	}

	if err := writer.Close(); err != nil {
		panic(fmt.Sprintf("关闭 writer 失败: %v", err))
	}

	return writer
}

// ---- 请求辅助函数 ----

// uploadFileToAgent 上传文件到 Agent 接口
func uploadFileToAgent(baseURL, filePath string, params map[string]string) (*http.Response, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	body := &bytes.Buffer{}
	writer := newMultipartWriter(body, filepath.Base(filePath), file, params)

	url := baseURL + "/api/v1/summarize"
	req, err := http.NewRequest("POST", url, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())

	client := &http.Client{Timeout: 120 * time.Second}
	return client.Do(req)
}

// requireEnvKey 检查 LLM API Key 环境变量是否已设置
func requireEnvKey(t *testing.T, provider string) {
	t.Helper()
	envKeys := map[string]string{
		"deepseek": "DEEPSEEK_API_KEY",
		"openai":   "OPENAI_API_KEY",
		"hunyuan":  "HUNYUAN_API_KEY",
	}

	envKey, ok := envKeys[provider]
	if !ok {
		// ollama 等不需要检查
		return
	}

	if os.Getenv(envKey) == "" {
		t.Skipf("跳过: 环境变量 %s 未设置 (provider: %s)", envKey, provider)
	}
}
