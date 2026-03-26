package storage

import (
	"fmt"
	"os"
	"sync"
	"time"

	"file-agent/internal/logger"

	"github.com/google/uuid"
	"go.uber.org/zap"
)

// FileEntry 存储已注册临时文件的信息
type FileEntry struct {
	FilePath  string
	CreatedAt time.Time
}

// TempFileStore 统一的临时文件存储
// 管理所有工具产出的临时文件的注册、查询、删除和自动过期清理。
// 全局唯一实例，由 main 创建后注入到 registry/handler 各层。
type TempFileStore struct {
	mu              sync.RWMutex
	files           map[string]*FileEntry // downloadID → FileEntry
	ttl             time.Duration         // 文件过期时间
	cleanupInterval time.Duration         // 清理协程扫描间隔
	stopCh          chan struct{}         // 用于优雅关闭清理协程
	log             *zap.Logger
}

// NewTempFileStore 创建临时文件存储
// ttl: 文件过期时间（超过后自动清理）
// cleanupInterval: 清理协程的扫描间隔
func NewTempFileStore(ttl, cleanupInterval time.Duration) *TempFileStore {
	s := &TempFileStore{
		files:           make(map[string]*FileEntry),
		ttl:             ttl,
		cleanupInterval: cleanupInterval,
		stopCh:          make(chan struct{}),
		log:             logger.Named("storage.tempfile"),
	}
	go s.cleanupLoop()
	s.log.Info("临时文件存储已启动",
		zap.Duration("ttl", ttl),
		zap.Duration("cleanup_interval", cleanupInterval),
	)
	return s
}

// GenerateID 生成全局唯一的 downloadID（基于 UUID v4）
func GenerateID() string {
	return fmt.Sprintf("dl-%s", uuid.New().String())
}

// Register 注册一个临时文件，返回分配的 downloadID
func (s *TempFileStore) Register(filePath string) string {
	id := GenerateID()
	s.mu.Lock()
	s.files[id] = &FileEntry{
		FilePath:  filePath,
		CreatedAt: time.Now(),
	}
	s.mu.Unlock()
	s.log.Debug("已注册文件",
		zap.String("id", id),
		zap.String("path", filePath),
	)
	return id
}

// RegisterWithID 使用指定 downloadID 注册临时文件（用于外部已生成 ID 的场景）
func (s *TempFileStore) RegisterWithID(downloadID, filePath string) {
	s.mu.Lock()
	s.files[downloadID] = &FileEntry{
		FilePath:  filePath,
		CreatedAt: time.Now(),
	}
	s.mu.Unlock()
	s.log.Debug("已注册文件（指定ID）",
		zap.String("id", downloadID),
		zap.String("path", filePath),
	)
}

// Lookup 根据 downloadID 查询文件路径
func (s *TempFileStore) Lookup(downloadID string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	entry, ok := s.files[downloadID]
	if !ok {
		return "", false
	}
	return entry.FilePath, true
}

// Remove 移除下载记录并删除磁盘文件（下载完成后调用）
func (s *TempFileStore) Remove(downloadID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry, ok := s.files[downloadID]; ok {
		go func(path string) {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				s.log.Warn("删除文件失败",
					zap.String("path", path),
					zap.Error(err),
				)
			}
		}(entry.FilePath)
		delete(s.files, downloadID)
		s.log.Debug("已移除文件", zap.String("id", downloadID))
	}
}

// Count 返回当前存储的文件数量（用于监控/健康检查）
func (s *TempFileStore) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.files)
}

// Close 停止清理协程并清理所有残留文件
func (s *TempFileStore) Close() {
	close(s.stopCh)

	s.mu.Lock()
	defer s.mu.Unlock()
	for id, entry := range s.files {
		os.Remove(entry.FilePath)
		delete(s.files, id)
	}
	s.log.Info("临时文件存储已关闭，已清理全部残留文件")
}

// cleanupLoop 定期清理过期文件
func (s *TempFileStore) cleanupLoop() {
	ticker := time.NewTicker(s.cleanupInterval)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			s.cleanup()
		}
	}
}

// cleanup 扫描并清理过期文件
func (s *TempFileStore) cleanup() {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	for id, entry := range s.files {
		if now.Sub(entry.CreatedAt) > s.ttl {
			age := now.Sub(entry.CreatedAt)
			s.log.Info("清理过期文件",
				zap.String("id", id),
				zap.Duration("age", age),
			)
			go func(path string) {
				if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
					s.log.Warn("清理过期文件失败",
						zap.String("path", path),
						zap.Error(err),
					)
				}
			}(entry.FilePath)
			delete(s.files, id)
		}
	}
}
