package handler

import (
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"time"

	agentpkg "file-agent/internal/agent"
	"file-agent/internal/logger"
	"file-agent/internal/middleware"
	apimodel "file-agent/internal/model"

	"go.uber.org/zap"

	"trpc.group/trpc-go/trpc-agent-go/model"
)

// fileUploadParams 文件上传解析后的公共参数
type fileUploadParams struct {
	Header        *multipart.FileHeader
	TempPath      string
	UserID        string
	SessionID     string
	Language      string
	CustomMessage string
	UserMessage   string
}

// parseFileUpload 解析文件上传请求并保存临时文件
func (svc *AgentService) parseFileUpload(r *http.Request) (*fileUploadParams, error) {
	maxSize := int64(svc.cfg.Server.MaxUploadSizeMB) << 20
	r.Body = http.MaxBytesReader(nil, r.Body, maxSize)

	if err := r.ParseMultipartForm(maxSize); err != nil {
		return nil, fmt.Errorf("文件超过大小限制 (%dMB)", svc.cfg.Server.MaxUploadSizeMB)
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		return nil, fmt.Errorf("请上传文件 (form field: file)")
	}
	defer file.Close()

	userID := r.FormValue("user_id")
	if userID == "" {
		userID = "anonymous"
	}
	sessionID := r.FormValue("session_id")
	if sessionID == "" {
		sessionID = fmt.Sprintf("session-%d", time.Now().UnixNano())
	}
	language := r.FormValue("language")
	if language == "" {
		language = svc.cfg.LLM.Summary.Language
	}
	customMessage := r.FormValue("message")

	tempPath, err := svc.extractorService.SaveUploadedFile(file, header.Filename)
	if err != nil {
		return nil, fmt.Errorf("保存文件失败: %v", err)
	}

	log := logger.Named("handler.upload")
	time.AfterFunc(30*time.Minute, func() {
		if err := os.Remove(tempPath); err != nil && !os.IsNotExist(err) {
			log.Warn("清理临时文件失败",
				zap.String("path", tempPath),
				zap.Error(err),
			)
		} else {
			log.Debug("已清理临时文件", zap.String("path", tempPath))
		}
	})

	userMessage := svc.buildFileUserMessage(customMessage, tempPath, header.Filename, language)

	return &fileUploadParams{
		Header:        header,
		TempPath:      tempPath,
		UserID:        userID,
		SessionID:     sessionID,
		Language:      language,
		CustomMessage: customMessage,
		UserMessage:   userMessage,
	}, nil
}

// HandleFileUpload 处理文件上传（非流式）
// 架构：统一 Agent Function Calling — 由 LLM 自动选择 Tool
func (svc *AgentService) HandleFileUpload(w http.ResponseWriter, r *http.Request) error {
	if middleware.SetCORS(w, r) {
		return nil
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")

	if r.Method != http.MethodPost {
		return writeJSONError(w, http.StatusMethodNotAllowed, "仅支持 POST 方法")
	}

	params, err := svc.parseFileUpload(r)
	if err != nil {
		return writeJSONError(w, http.StatusBadRequest, err.Error())
	}

	log := logger.Named("handler.upload")
	log.Info("收到文件上传",
		zap.String("filename", params.Header.Filename),
		zap.Int64("size", params.Header.Size),
		zap.String("user", params.UserID),
		zap.String("message", params.CustomMessage),
	)

	// ====== 统一走 Agent 主循环（Function Calling）======
	eventChan, agentErr := svc.bundle.RunWithRetry(r.Context(), svc.retryConfig, params.UserID, params.SessionID, model.NewUserMessage(params.UserMessage))
	if agentErr != nil {
		return writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("Agent 执行失败: %v", agentErr))
	}
	result, consumeErr := agentpkg.ConsumeEventsWithLog(eventChan, "FileUpload")
	if consumeErr != nil {
		return writeJSONError(w, http.StatusInternalServerError, consumeErr.Error())
	}
	finalContent := result.Content

	if strings.TrimSpace(finalContent) == "" {
		finalContent = fmt.Sprintf("抱歉，处理文件「%s」时未能生成有效回复。可能的原因：\n1. 当前不支持该文件格式的处理\n2. 文件内容无法识别或为空\n3. AI 模型暂时不可用\n\n请检查文件格式是否支持，或尝试重新上传。", params.Header.Filename)
	}

	resp := apimodel.FileUploadResponse{
		Success:   true,
		Content:   finalContent,
		SessionID: params.SessionID,
		FileName:  params.Header.Filename,
		FileSize:  params.Header.Size,
	}
	return json.NewEncoder(w).Encode(resp)
}

// HandleFileUploadStream 处理文件上传（流式 SSE）
// 架构：统一 Agent Function Calling — 由 LLM 自动选择 Tool
func (svc *AgentService) HandleFileUploadStream(w http.ResponseWriter, r *http.Request) error {
	if middleware.SetCORS(w, r) {
		return nil
	}

	if r.Method != http.MethodPost {
		http.Error(w, "仅支持 POST 方法", http.StatusMethodNotAllowed)
		return fmt.Errorf("method not allowed")
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "不支持流式响应", http.StatusInternalServerError)
		return fmt.Errorf("streaming unsupported")
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	params, err := svc.parseFileUpload(r)
	if err != nil {
		agentpkg.SendSSEError(w, flusher, "", err.Error())
		return err
	}

	log := logger.Named("handler.upload")
	log.Info("收到文件上传（流式）",
		zap.String("filename", params.Header.Filename),
		zap.Int64("size", params.Header.Size),
		zap.String("user", params.UserID),
		zap.String("message", params.CustomMessage),
	)

	agentpkg.SendSSE(w, flusher, apimodel.StreamChatResponse{
		Type:      "status",
		Content:   fmt.Sprintf("📤 文件上传成功: %s (%s)", params.Header.Filename, formatFileSize(params.Header.Size)),
		SessionID: params.SessionID,
	})

	// ====== 统一走 Agent 主循环（Function Calling）======
	agentpkg.SendSSE(w, flusher, apimodel.StreamChatResponse{
		Type:      "status",
		Content:   "🤖 正在分析文件，Agent 开始处理...",
		SessionID: params.SessionID,
	})

	eventChan, agentErr := svc.bundle.RunWithRetry(r.Context(), svc.retryConfig, params.UserID, params.SessionID, model.NewUserMessage(params.UserMessage))
	if agentErr != nil {
		agentpkg.SendSSEError(w, flusher, params.SessionID, fmt.Sprintf("Agent 执行失败: %v", agentErr))
		return agentErr
	}

	hasContent, streamErr := agentpkg.StreamEvents(w, flusher, params.SessionID, eventChan)
	if streamErr != nil {
		return streamErr
	}

	if !hasContent {
		log.Warn("事件流结束但无内容输出",
			zap.String("filename", params.Header.Filename),
		)
		agentpkg.SendSSE(w, flusher, apimodel.StreamChatResponse{
			Type:      "content",
			Content:   fmt.Sprintf("抱歉，处理文件「%s」时未能生成有效回复。", params.Header.Filename),
			SessionID: params.SessionID,
			Done:      true,
		})
	}

	return nil
}

// buildFileUserMessage 根据用户消息和文件信息构建发送给 Agent 的消息
func (svc *AgentService) buildFileUserMessage(customMessage, tempPath, filename, language string) string {
	userIntent := strings.TrimSpace(customMessage)
	if userIntent == "" {
		if language == "en" {
			userIntent = "Extract key information from this file."
		} else {
			userIntent = "提取关键信息"
		}
	}

	return fmt.Sprintf(`用户请求：%s

你正在处理一个已经上传到服务器的文件。下面这两个字段就是本次请求唯一有效的文件标识，请直接使用，不要省略、不要改写、不要重新猜测路径：
- file_path: %s
- file_name: %s

工具调用规则：
1. 如果需要读取文件内容，必须先调用 extract_text，并且参数必须是 {"file_path":"%s"}
2. 如果需要生成 Checklist，必须调用 generate_checklist，并且参数必须是 {"file_path":"%s","file_name":"%s"}
3. 如果需要做格式转换、压缩等文件操作，也必须复用同一个 file_path
4. 不要在没有 file_path 的情况下调用任何文件工具

请基于用户请求继续处理这个文件。`,
		userIntent,
		tempPath,
		filename,
		tempPath,
		tempPath,
		filename,
	)
}
