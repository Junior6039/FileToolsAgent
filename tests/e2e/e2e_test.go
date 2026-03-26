package e2e

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"file-agent/internal/config"
)

// ============================================================
// 一、健康检查
// ============================================================

func TestHealthCheck(t *testing.T) {
	ts := setupTestServer(t)

	resp, err := http.Get(ts.baseURL + "/health")
	if err != nil {
		t.Fatalf("健康检查请求失败: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("期望状态码 200, 实际: %d", resp.StatusCode)
	}

	var result map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("解析健康检查响应失败: %v", err)
	}

	status, ok := result["status"].(string)
	if !ok || status != "ok" {
		t.Fatalf("期望 status=ok, 实际: %v", result["status"])
	}

	t.Logf("✅ 健康检查通过: %v", result)
}

// ============================================================
// 二、Agent Chat 接口测试（非流式）
// ============================================================

// AgentChatTestResponse 对应 handler.AgentChatResponse
type AgentChatTestResponse struct {
	Success   bool   `json:"success"`
	Content   string `json:"content,omitempty"`
	SessionID string `json:"session_id"`
	Done      bool   `json:"done"`
	Error     string `json:"error,omitempty"`
}

func TestE2E_AgentChat_Basic(t *testing.T) {
	activeProvider := getActiveProvider(t)
	requireEnvKey(t, activeProvider)

	ts := setupTestServer(t)

	reqBody := `{"message":"你好，请简单介绍一下你的能力","user_id":"test-user"}`

	t.Logf("🤖 测试 Agent Chat 接口（非流式）")

	resp, err := http.Post(ts.baseURL+"/api/v1/chat", "application/json", strings.NewReader(reqBody))
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("期望 200, 实际 %d, body: %s", resp.StatusCode, string(body))
	}

	var result AgentChatTestResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}

	if !result.Success {
		t.Fatalf("期望成功, 错误: %s", result.Error)
	}
	if result.Content == "" {
		t.Error("响应内容不应为空")
	}
	if result.SessionID == "" {
		t.Error("SessionID 不应为空")
	}
	if !result.Done {
		t.Error("非流式响应 done 应为 true")
	}

	t.Logf("✅ Agent Chat 测试通过!")
	t.Logf("   📝 响应前 200 字: %s", truncate(result.Content, 200))
}

func TestE2E_AgentChat_EmptyMessage(t *testing.T) {
	ts := setupTestServer(t)

	reqBody := `{"message":"","user_id":"test-user"}`

	resp, err := http.Post(ts.baseURL+"/api/v1/chat", "application/json", strings.NewReader(reqBody))
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		var result AgentChatTestResponse
		json.NewDecoder(resp.Body).Decode(&result)
		if result.Success {
			t.Error("空消息不应返回成功")
		}
	}

	t.Logf("✅ 空消息测试通过! 状态码: %d", resp.StatusCode)
}

func TestE2E_AgentChat_MethodNotAllowed(t *testing.T) {
	ts := setupTestServer(t)

	resp, err := http.Get(ts.baseURL + "/api/v1/chat")
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer resp.Body.Close()

	// Agent Chat 只支持 POST
	if resp.StatusCode == http.StatusOK {
		var result AgentChatTestResponse
		json.NewDecoder(resp.Body).Decode(&result)
		if result.Success {
			t.Error("GET 方法不应成功")
		}
	}

	t.Logf("✅ Agent Chat 非 POST 测试通过! 状态码: %d", resp.StatusCode)
}

// ============================================================
// 三、Agent Stream 接口测试（SSE 流式）
// ============================================================

func TestE2E_AgentStream_Basic(t *testing.T) {
	activeProvider := getActiveProvider(t)
	requireEnvKey(t, activeProvider)

	ts := setupTestServer(t)

	reqBody := `{"message":"请用一句话回答：1+1等于几？","user_id":"test-user"}`

	t.Logf("🤖 测试 Agent Stream 接口（SSE 流式）")

	req, _ := http.NewRequest("POST", ts.baseURL+"/api/v1/stream", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("期望 200, 实际 %d, body: %s", resp.StatusCode, string(body))
	}

	// 验证 Content-Type
	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "text/event-stream") {
		t.Errorf("期望 Content-Type 包含 text/event-stream, 实际: %s", ct)
	}

	// 读取 SSE 事件
	var allContent strings.Builder
	eventCount := 0
	scanner := bufio.NewScanner(resp.Body)

	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}

		data := strings.TrimPrefix(line, "data: ")
		var event map[string]interface{}
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			continue
		}

		eventCount++
		if content, ok := event["content"].(string); ok {
			allContent.WriteString(content)
		}

		if done, ok := event["done"].(bool); ok && done {
			break
		}
	}

	if eventCount == 0 {
		t.Error("应收到至少一个 SSE 事件")
	}
	if allContent.Len() == 0 {
		t.Error("流式响应内容不应为空")
	}

	t.Logf("✅ Agent Stream 测试通过!")
	t.Logf("   📊 收到 %d 个事件", eventCount)
	t.Logf("   📝 完整响应前 200 字: %s", truncate(allContent.String(), 200))
}

// ============================================================
// 四、Agent 文件上传摘要测试（非流式）
// ============================================================

// AgentFileUploadTestResponse 对应 handler.FileUploadResponse
type AgentFileUploadTestResponse struct {
	Success   bool   `json:"success"`
	Content   string `json:"content,omitempty"`
	SessionID string `json:"session_id"`
	FileName  string `json:"file_name,omitempty"`
	FileSize  int64  `json:"file_size_bytes,omitempty"`
	Error     string `json:"error,omitempty"`
}

func TestE2E_AgentFileUpload_TXT(t *testing.T) {
	activeProvider := getActiveProvider(t)
	requireEnvKey(t, activeProvider)

	ts := setupTestServer(t)
	testdataDir := findTestdataPath(t)
	filePath := filepath.Join(testdataDir, "sample.txt")

	t.Logf("📄 通过 Agent 接口上传文件: %s", filePath)

	startTime := time.Now()
	resp, err := uploadFileToAgent(ts.baseURL, filePath, nil)
	if err != nil {
		t.Fatalf("上传文件失败: %v", err)
	}
	defer resp.Body.Close()
	elapsed := time.Since(startTime)

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("期望 200, 实际 %d, body: %s", resp.StatusCode, string(body))
	}

	var result AgentFileUploadTestResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}

	if !result.Success {
		t.Fatalf("期望成功, 错误: %s", result.Error)
	}
	if result.Content == "" {
		t.Error("摘要内容不应为空")
	}
	if result.FileName != "sample.txt" {
		t.Errorf("期望文件名 sample.txt, 实际: %s", result.FileName)
	}

	t.Logf("✅ Agent TXT 文件上传摘要测试通过!")
	t.Logf("   ⏱️  总耗时: %v", elapsed)
	t.Logf("   📝 摘要前 200 字: %s", truncate(result.Content, 200))
}

func TestE2E_AgentFileUpload_Markdown(t *testing.T) {
	activeProvider := getActiveProvider(t)
	requireEnvKey(t, activeProvider)

	ts := setupTestServer(t)
	testdataDir := findTestdataPath(t)
	filePath := filepath.Join(testdataDir, "sample.md")

	t.Logf("📄 通过 Agent 接口上传 Markdown 文件: %s", filePath)

	resp, err := uploadFileToAgent(ts.baseURL, filePath, nil)
	if err != nil {
		t.Fatalf("上传文件失败: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("期望 200, 实际 %d, body: %s", resp.StatusCode, string(body))
	}

	var result AgentFileUploadTestResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}

	if !result.Success {
		t.Fatalf("期望成功, 错误: %s", result.Error)
	}
	if result.Content == "" {
		t.Error("摘要内容不应为空")
	}

	t.Logf("✅ Agent Markdown 文件上传摘要测试通过!")
	t.Logf("   📝 摘要前 200 字: %s", truncate(result.Content, 200))
}

func TestE2E_AgentFileUpload_PDF(t *testing.T) {
	// 检查 pdftotext 是否可用
	if !isCommandAvailable("pdftotext") {
		t.Skip("跳过: pdftotext 未安装 (需要 poppler-utils)")
	}

	activeProvider := getActiveProvider(t)
	requireEnvKey(t, activeProvider)

	ts := setupTestServer(t)
	testdataDir := findTestdataPath(t)
	filePath := filepath.Join(testdataDir, "sample.pdf")

	// 检查 PDF 测试文件是否存在
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		filePath = generateTestPDF(t, testdataDir)
		if filePath == "" {
			t.Skip("跳过: 无法生成测试 PDF 文件，请手动放置 sample.pdf 到 testdata 目录")
		}
	}

	t.Logf("📄 通过 Agent 接口上传 PDF 文件: %s", filePath)

	resp, err := uploadFileToAgent(ts.baseURL, filePath, nil)
	if err != nil {
		t.Fatalf("上传文件失败: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("期望 200, 实际 %d, body: %s", resp.StatusCode, string(body))
	}

	var result AgentFileUploadTestResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}

	if !result.Success {
		t.Fatalf("期望成功, 错误: %s", result.Error)
	}

	t.Logf("✅ Agent PDF 文件上传摘要测试通过!")
	t.Logf("   📝 摘要前 200 字: %s", truncate(result.Content, 200))
}

func TestE2E_AgentFileUpload_DOCX(t *testing.T) {
	// 检查 LibreOffice 是否可用
	if !isCommandAvailable("soffice") {
		t.Skip("跳过: LibreOffice (soffice) 未安装")
	}

	activeProvider := getActiveProvider(t)
	requireEnvKey(t, activeProvider)

	ts := setupTestServer(t)
	testdataDir := findTestdataPath(t)
	filePath := filepath.Join(testdataDir, "sample.docx")

	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		t.Skip("跳过: testdata/sample.docx 不存在，请手动放置一个 Word 文档")
	}

	t.Logf("📄 通过 Agent 接口上传 DOCX 文件: %s", filePath)

	resp, err := uploadFileToAgent(ts.baseURL, filePath, nil)
	if err != nil {
		t.Fatalf("上传文件失败: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("期望 200, 实际 %d, body: %s", resp.StatusCode, string(body))
	}

	var result AgentFileUploadTestResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}

	if !result.Success {
		t.Fatalf("期望成功, 错误: %s", result.Error)
	}

	t.Logf("✅ Agent DOCX 文件上传摘要测试通过!")
	t.Logf("   📝 摘要前 200 字: %s", truncate(result.Content, 200))
}

func TestE2E_AgentFileUpload_WithLanguage(t *testing.T) {
	activeProvider := getActiveProvider(t)
	requireEnvKey(t, activeProvider)

	ts := setupTestServer(t)
	testdataDir := findTestdataPath(t)
	filePath := filepath.Join(testdataDir, "sample.txt")

	params := map[string]string{
		"language": "en",
	}

	t.Logf("📄 通过 Agent 接口上传文件 (language=en): %s", filePath)

	resp, err := uploadFileToAgent(ts.baseURL, filePath, params)
	if err != nil {
		t.Fatalf("上传文件失败: %v", err)
	}
	defer resp.Body.Close()

	var result AgentFileUploadTestResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}

	if !result.Success {
		t.Fatalf("期望成功, 错误: %s", result.Error)
	}

	t.Logf("✅ 指定语言测试通过!")
	t.Logf("   📝 摘要前 200 字: %s", truncate(result.Content, 200))
}

// ============================================================
// 五、错误场景测试
// ============================================================

func TestE2E_AgentChat_MethodNotAllowed_Summarize(t *testing.T) {
	ts := setupTestServer(t)

	resp, err := http.Get(ts.baseURL + "/api/v1/summarize")
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer resp.Body.Close()

	// Agent 版接口只支持 POST
	if resp.StatusCode == http.StatusOK {
		var result AgentFileUploadTestResponse
		json.NewDecoder(resp.Body).Decode(&result)
		if result.Success {
			t.Error("GET 方法不应成功")
		}
	}

	t.Logf("✅ 非 POST 方法测试通过! 状态码: %d", resp.StatusCode)
}

func TestE2E_AgentChat_NoFile(t *testing.T) {
	ts := setupTestServer(t)

	// 发送一个空的 POST 请求（非 multipart）
	resp, err := http.Post(ts.baseURL+"/api/v1/summarize", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		var result AgentFileUploadTestResponse
		json.NewDecoder(resp.Body).Decode(&result)
		if result.Success {
			t.Error("无文件上传不应返回成功")
		}
	}

	t.Logf("✅ 无文件上传测试通过! 状态码: %d", resp.StatusCode)
}

// ============================================================
// 辅助函数
// ============================================================

// getActiveProvider 从配置中获取当前激活的 provider
func getActiveProvider(t *testing.T) string {
	t.Helper()

	// 优先从环境变量获取（方便 CI 中切换）
	if provider := os.Getenv("TEST_LLM_PROVIDER"); provider != "" {
		return provider
	}

	// 从配置文件读取
	configPath := findConfigPath(t)
	cfg, err := config.Load(configPath)
	if err != nil {
		t.Fatalf("加载配置获取 provider 失败: %v", err)
	}
	return cfg.LLM.ActiveProvider
}

// isCommandAvailable 检查系统命令是否可用
func isCommandAvailable(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// generateTestPDF 使用系统工具生成简单的 PDF 测试文件
func generateTestPDF(t *testing.T, testdataDir string) string {
	t.Helper()

	// 尝试使用 LibreOffice 从 TXT 生成 PDF
	if isCommandAvailable("soffice") {
		txtPath := filepath.Join(testdataDir, "sample.txt")
		cmd := exec.Command("soffice", "--headless", "--convert-to", "pdf", "--outdir", testdataDir, txtPath)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Logf("⚠️ LibreOffice 生成 PDF 失败: %v, output: %s", err, string(output))
			return ""
		}
		pdfPath := filepath.Join(testdataDir, "sample.pdf")
		if _, err := os.Stat(pdfPath); err == nil {
			t.Logf("📝 已自动生成测试 PDF: %s", pdfPath)
			return pdfPath
		}
	}

	// 尝试使用 pandoc
	if isCommandAvailable("pandoc") {
		mdPath := filepath.Join(testdataDir, "sample.md")
		pdfPath := filepath.Join(testdataDir, "sample.pdf")
		cmd := exec.Command("pandoc", mdPath, "-o", pdfPath)
		if err := cmd.Run(); err == nil {
			t.Logf("📝 已使用 pandoc 生成测试 PDF: %s", pdfPath)
			return pdfPath
		}
	}

	return ""
}

// truncate 截断字符串
func truncate(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "..."
}
