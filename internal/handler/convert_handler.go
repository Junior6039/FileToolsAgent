package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"file-agent/internal/converter"
	"file-agent/internal/logger"
	"file-agent/internal/middleware"
	apimodel "file-agent/internal/model"

	"go.uber.org/zap"
)

// HandleConvert 处理文件格式转换请求
func (svc *AgentService) HandleConvert(w http.ResponseWriter, r *http.Request) error {
	if middleware.SetCORS(w, r) {
		return nil
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")

	if r.Method != http.MethodPost {
		return writeJSONError(w, http.StatusMethodNotAllowed, "仅支持 POST 方法")
	}

	maxSize := int64(svc.cfg.Server.MaxUploadSizeMB) << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxSize)

	if err := r.ParseMultipartForm(maxSize); err != nil {
		return writeJSONError(w, http.StatusBadRequest,
			fmt.Sprintf("文件超过大小限制 (%dMB)", svc.cfg.Server.MaxUploadSizeMB))
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		return writeJSONError(w, http.StatusBadRequest, "请上传文件 (form field: file)")
	}
	defer file.Close()

	targetFormat := r.FormValue("target_format")
	if targetFormat == "" {
		targetFormat = "pdf"
	}

	log := logger.Named("handler.convert")
	log.Info("收到转换请求",
		zap.String("filename", header.Filename),
		zap.Int64("size", header.Size),
		zap.String("target", targetFormat),
	)

	tempPath, err := svc.saveConvertFile(file, header.Filename)
	if err != nil {
		return writeJSONError(w, http.StatusInternalServerError, err.Error())
	}
	defer os.Remove(tempPath)

	// 直接调用 converter 层执行转换
	convertRouter := converter.NewRouter(svc.cfg.Binary)
	result, err := convertRouter.Convert(r.Context(), tempPath, targetFormat)
	if err != nil {
		log.Error("转换失败",
			zap.String("filename", header.Filename),
			zap.Error(err),
		)
		return writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("转换失败: %v", err))
	}

	// 注册到共享的 TempFileStore
	downloadID := svc.store.Register(result.OutputPath)

	log.Info("转换成功",
		zap.String("filename", header.Filename),
		zap.String("output", result.OutputName),
		zap.String("download_id", downloadID),
	)

	resp := apimodel.ConvertResponse{
		Success:    true,
		OutputName: result.OutputName,
		OutputSize: result.OutputSize,
		FromType:   result.FromType,
		ToType:     result.ToType,
		DownloadID: downloadID,
	}
	return json.NewEncoder(w).Encode(resp)
}

// HandleConvertDownload 处理转换/压缩结果下载（统一查询 TempFileStore）
func (svc *AgentService) HandleConvertDownload(w http.ResponseWriter, r *http.Request) error {
	if middleware.SetCORS(w, r) {
		return nil
	}

	if r.Method != http.MethodGet {
		http.Error(w, "仅支持 GET 方法", http.StatusMethodNotAllowed)
		return fmt.Errorf("method not allowed")
	}

	downloadID := r.URL.Query().Get("id")
	if downloadID == "" {
		http.Error(w, "缺少 id 参数", http.StatusBadRequest)
		return fmt.Errorf("missing id parameter")
	}

	// 统一查询 TempFileStore（一次查询，覆盖所有 Tool 类型）
	filePath, ok := svc.store.Lookup(downloadID)
	if !ok {
		http.Error(w, "文件不存在或已过期", http.StatusNotFound)
		return fmt.Errorf("file not found: %s", downloadID)
	}

	f, err := os.Open(filePath)
	if err != nil {
		http.Error(w, "文件读取失败", http.StatusInternalServerError)
		return fmt.Errorf("open file failed: %w", err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		http.Error(w, "获取文件信息失败", http.StatusInternalServerError)
		return fmt.Errorf("stat file failed: %w", err)
	}

	fileName := filepath.Base(filePath)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size()))

	if _, err := io.Copy(w, f); err != nil {
		return fmt.Errorf("write file failed: %w", err)
	}

	// 下载完成后移除记录并清理文件
	svc.store.Remove(downloadID)

	return nil
}

// saveConvertFile 保存待转换的上传文件
func (svc *AgentService) saveConvertFile(file io.Reader, filename string) (string, error) {
	tempDir := filepath.Join(svc.cfg.Binary.TempDir, "convert_input")
	if err := os.MkdirAll(tempDir, 0755); err != nil {
		return "", fmt.Errorf("创建临时目录失败: %w", err)
	}

	ext := strings.ToLower(filepath.Ext(filename))
	tempFile, err := os.CreateTemp(tempDir, fmt.Sprintf("convert-%d-*%s", time.Now().UnixNano(), ext))
	if err != nil {
		return "", fmt.Errorf("创建临时文件失败: %w", err)
	}

	if _, err := io.Copy(tempFile, file); err != nil {
		tempFile.Close()
		os.Remove(tempFile.Name())
		return "", fmt.Errorf("保存上传文件失败: %w", err)
	}

	tempFile.Close()
	return tempFile.Name(), nil
}
