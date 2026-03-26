package tools

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"file-agent/internal/config"
)

func TestFileExtractorService_SupportedTypes(t *testing.T) {
	cfg := config.ExtractorConfig{
		PDFToTextPath:   "pdftotext",
		LibreOfficePath: "soffice",
		TempDir:         t.TempDir(),
	}

	svc := NewFileExtractorService(cfg)
	types := svc.SupportedTypes()

	if len(types) == 0 {
		t.Fatal("应返回支持的文件类型")
	}

	t.Logf("支持的文件类型: %v", types)
}

func TestFileExtractorService_ExtractText(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := config.ExtractorConfig{
		PDFToTextPath:   "pdftotext",
		LibreOfficePath: "soffice",
		TempDir:         tmpDir,
	}

	svc := NewFileExtractorService(cfg)

	// 创建测试文件
	content := "这是测试文件的内容\n用于测试文本提取功能"
	testFile := filepath.Join(tmpDir, "test.txt")
	if err := os.WriteFile(testFile, []byte(content), 0644); err != nil {
		t.Fatalf("创建测试文件失败: %v", err)
	}

	result, err := svc.ExtractText(context.Background(), ExtractTextArgs{
		FilePath: testFile,
	})
	if err != nil {
		t.Fatalf("提取文本失败: %v", err)
	}

	if !result.Success {
		t.Fatalf("提取应成功, 错误: %s", result.Error)
	}
	if result.Text != content {
		t.Errorf("文本不匹配")
	}
	if result.FileType != "txt" {
		t.Errorf("期望文件类型 txt, 实际: %s", result.FileType)
	}
	if result.TextLength != len(content) {
		t.Errorf("期望文本长度 %d, 实际: %d", len(content), result.TextLength)
	}
}

func TestFileExtractorService_ExtractText_FileNotFound(t *testing.T) {
	cfg := config.ExtractorConfig{
		TempDir: t.TempDir(),
	}

	svc := NewFileExtractorService(cfg)

	result, err := svc.ExtractText(context.Background(), ExtractTextArgs{
		FilePath: "/nonexistent/file.txt",
	})

	// 工具失败时 error 应为 nil（让 Agent 循环继续），通过 result.Success 标记失败
	if err != nil {
		t.Errorf("工具失败时不应返回 Go error（应在 Result 中标记失败），实际: %v", err)
	}
	if result.Success {
		t.Error("文件不存在应返回 success=false")
	}
	if result.Error == "" {
		t.Error("失败时应包含错误信息")
	}
}

func TestFileExtractorService_ExtractText_EmptyFile(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := config.ExtractorConfig{
		TempDir: tmpDir,
	}

	svc := NewFileExtractorService(cfg)

	// 创建空白文件（只有空格和换行）
	testFile := filepath.Join(tmpDir, "empty.txt")
	if err := os.WriteFile(testFile, []byte("   \n  "), 0644); err != nil {
		t.Fatalf("创建测试文件失败: %v", err)
	}

	result, err := svc.ExtractText(context.Background(), ExtractTextArgs{
		FilePath: testFile,
	})

	// 工具失败时 error 应为 nil（让 Agent 循环继续），通过 result.Success 标记失败
	if err != nil {
		t.Errorf("工具失败时不应返回 Go error（应在 Result 中标记失败），实际: %v", err)
	}
	if result.Success {
		t.Error("空文件应返回 success=false")
	}
	if result.Error == "" {
		t.Error("失败时应包含错误信息")
	}
}

func TestFileExtractorService_SaveUploadedFile(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := config.ExtractorConfig{
		TempDir: tmpDir,
	}

	svc := NewFileExtractorService(cfg)

	// 模拟上传文件
	content := "上传的文件内容"
	reader := bytes.NewReader([]byte(content))

	savedPath, err := svc.SaveUploadedFile(reader, "test_document.txt")
	if err != nil {
		t.Fatalf("保存上传文件失败: %v", err)
	}
	defer os.Remove(savedPath)

	// 验证文件已保存
	if _, err := os.Stat(savedPath); os.IsNotExist(err) {
		t.Fatal("文件未保存")
	}

	// 验证文件内容
	savedContent, err := os.ReadFile(savedPath)
	if err != nil {
		t.Fatalf("读取保存的文件失败: %v", err)
	}
	if string(savedContent) != content {
		t.Errorf("文件内容不匹配")
	}

	// 验证文件扩展名
	if !strings.HasSuffix(savedPath, ".txt") {
		t.Errorf("期望 .txt 扩展名, 文件路径: %s", savedPath)
	}
}

func TestSummarizeTextHandler_Normal(t *testing.T) {
	handler := SummarizeTextHandler(1000)

	result, err := handler(context.Background(), SummarizeTextArgs{
		Text: "这是一段正常长度的文本",
	})

	if err != nil {
		t.Fatalf("处理失败: %v", err)
	}
	if !result.Success {
		t.Fatalf("应返回成功")
	}
	if result.Summary != "这是一段正常长度的文本" {
		t.Errorf("未截断的文本应原样返回")
	}
}

func TestSummarizeTextHandler_Truncate(t *testing.T) {
	handler := SummarizeTextHandler(10)

	longText := "这是一段很长很长的文本内容，需要被截断处理以适配LLM上下文窗口"
	result, err := handler(context.Background(), SummarizeTextArgs{
		Text: longText,
	})

	if err != nil {
		t.Fatalf("处理失败: %v", err)
	}
	if !result.Success {
		t.Fatalf("应返回成功")
	}
	if !strings.Contains(result.Summary, "文本已截断") {
		t.Error("超长文本应被截断并包含截断提示")
	}
	if len(result.Summary) >= len(longText) {
		t.Error("截断后的文本不应比原文更长（或一样长）")
	}
}

func TestSummarizeTextHandler_EmptyText(t *testing.T) {
	handler := SummarizeTextHandler(1000)

	result, err := handler(context.Background(), SummarizeTextArgs{
		Text: "",
	})

	// 工具失败时 error 应为 nil（让 Agent 循环继续），通过 result.Success 标记失败
	if err != nil {
		t.Errorf("工具失败时不应返回 Go error（应在 Result 中标记失败），实际: %v", err)
	}
	if result.Success {
		t.Error("空文本应返回 success=false")
	}
	if result.Error == "" {
		t.Error("失败时应包含错误信息")
	}
}
