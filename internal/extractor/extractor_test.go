package extractor

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"file-agent/internal/config"
)

func TestTextExtractor_SupportedTypes(t *testing.T) {
	ext := NewTextExtractor()
	types := ext.SupportedTypes()

	if len(types) == 0 {
		t.Fatal("TextExtractor 应返回至少一种支持的类型")
	}

	// 验证关键类型
	typeMap := make(map[string]bool)
	for _, tp := range types {
		typeMap[tp] = true
	}

	for _, expected := range []string{".txt", ".md", ".csv", ".json", ".xml", ".html"} {
		if !typeMap[expected] {
			t.Errorf("期望支持 %s 类型", expected)
		}
	}
}

func TestTextExtractor_Extract(t *testing.T) {
	ext := NewTextExtractor()

	// 创建临时测试文件
	tmpDir := t.TempDir()
	content := "Hello, 这是测试文本内容。\n包含多行数据。"
	testFile := filepath.Join(tmpDir, "test.txt")
	if err := os.WriteFile(testFile, []byte(content), 0644); err != nil {
		t.Fatalf("创建测试文件失败: %v", err)
	}

	result, err := ext.Extract(context.Background(), testFile)
	if err != nil {
		t.Fatalf("提取文本失败: %v", err)
	}

	if result.Text != content {
		t.Errorf("提取的文本不匹配\n期望: %s\n实际: %s", content, result.Text)
	}
	if result.FileType != "txt" {
		t.Errorf("期望文件类型 txt, 实际: %s", result.FileType)
	}
}

func TestTextExtractor_ExtractMarkdown(t *testing.T) {
	ext := NewTextExtractor()

	tmpDir := t.TempDir()
	content := "# 标题\n\n这是一段 Markdown 文本。"
	testFile := filepath.Join(tmpDir, "test.md")
	if err := os.WriteFile(testFile, []byte(content), 0644); err != nil {
		t.Fatalf("创建测试文件失败: %v", err)
	}

	result, err := ext.Extract(context.Background(), testFile)
	if err != nil {
		t.Fatalf("提取文本失败: %v", err)
	}

	if result.FileType != "md" {
		t.Errorf("期望文件类型 md, 实际: %s", result.FileType)
	}
}

func TestRouter_SupportedTypes(t *testing.T) {
	cfg := config.ExtractorConfig{
		PDFToTextPath:   "pdftotext",
		LibreOfficePath: "soffice",
		TempDir:         t.TempDir(),
	}

	router := NewRouter(cfg)
	types := router.SupportedTypes()

	if len(types) == 0 {
		t.Fatal("Router 应返回至少一种支持的类型")
	}

	t.Logf("支持的文件类型: %v", types)
}

func TestRouter_ExtractTXT(t *testing.T) {
	cfg := config.ExtractorConfig{
		PDFToTextPath:   "pdftotext",
		LibreOfficePath: "soffice",
		TempDir:         t.TempDir(),
	}

	router := NewRouter(cfg)

	// 创建测试文件
	tmpDir := t.TempDir()
	content := "路由器测试文本内容"
	testFile := filepath.Join(tmpDir, "test.txt")
	if err := os.WriteFile(testFile, []byte(content), 0644); err != nil {
		t.Fatalf("创建测试文件失败: %v", err)
	}

	result, err := router.Extract(context.Background(), testFile)
	if err != nil {
		t.Fatalf("Router 提取失败: %v", err)
	}

	if result.Text != content {
		t.Errorf("文本不匹配")
	}
}

func TestRouter_UnsupportedType(t *testing.T) {
	cfg := config.ExtractorConfig{
		PDFToTextPath:   "pdftotext",
		LibreOfficePath: "soffice",
		TempDir:         t.TempDir(),
	}

	router := NewRouter(cfg)

	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.exe")
	if err := os.WriteFile(testFile, []byte("binary"), 0644); err != nil {
		t.Fatalf("创建测试文件失败: %v", err)
	}

	_, err := router.Extract(context.Background(), testFile)
	if err == nil {
		t.Error("期望对不支持的文件类型返回错误")
	}
}
