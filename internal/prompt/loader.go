package prompt

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"text/template"
)

// Loader 从文件系统加载 .tmpl 模板
type Loader struct {
	promptDir string
	cache     map[string]*template.Template
	mu        sync.RWMutex
}

// NewLoader 创建 Prompt 加载器
func NewLoader(promptDir string) *Loader {
	return &Loader{
		promptDir: promptDir,
		cache:     make(map[string]*template.Template),
	}
}

// Load 加载指定名称的模板
func (l *Loader) Load(name string) (*template.Template, error) {
	l.mu.RLock()
	if tmpl, ok := l.cache[name]; ok {
		l.mu.RUnlock()
		return tmpl, nil
	}
	l.mu.RUnlock()

	// 加载文件
	path := filepath.Join(l.promptDir, name+".tmpl")
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("加载 Prompt 模板失败 [%s]: %w", name, err)
	}

	tmpl, err := template.New(name).Parse(string(content))
	if err != nil {
		return nil, fmt.Errorf("解析 Prompt 模板失败 [%s]: %w", name, err)
	}

	l.mu.Lock()
	l.cache[name] = tmpl
	l.mu.Unlock()

	return tmpl, nil
}

// Reload 强制重新加载所有模板（热更新用）
func (l *Loader) Reload() {
	l.mu.Lock()
	l.cache = make(map[string]*template.Template)
	l.mu.Unlock()
}
