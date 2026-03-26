package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	agentpkg "file-agent/internal/agent"
	"file-agent/internal/logger"
	"file-agent/internal/middleware"
	apimodel "file-agent/internal/model"

	"go.uber.org/zap"

	"trpc.group/trpc-go/trpc-agent-go/model"
)

// HandleChat 处理 Agent 对话请求（非流式）
func (svc *AgentService) HandleChat(w http.ResponseWriter, r *http.Request) error {
	if middleware.SetCORS(w, r) {
		return nil
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")

	if r.Method != http.MethodPost {
		return writeJSONError(w, http.StatusMethodNotAllowed, "仅支持 POST 方法")
	}

	var req apimodel.AgentChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return writeJSONError(w, http.StatusBadRequest, "无效的 JSON 请求")
	}

	if req.Message == "" {
		return writeJSONError(w, http.StatusBadRequest, "message 不能为空")
	}
	if req.UserID == "" {
		req.UserID = "anonymous"
	}
	if req.SessionID == "" {
		req.SessionID = fmt.Sprintf("session-%d", time.Now().UnixNano())
	}

	log := logger.Named("handler.chat")
	log.Info("收到对话请求",
		zap.String("user", req.UserID),
		zap.String("session", req.SessionID),
		zap.String("message", req.Message),
	)

	eventChan, err := svc.bundle.RunWithRetry(r.Context(), svc.retryConfig, req.UserID, req.SessionID, model.NewUserMessage(req.Message))
	if err != nil {
		log.Error("Agent 执行失败", zap.Error(err))
		return writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("Agent 执行失败: %v", err))
	}

	result, err := agentpkg.ConsumeEvents(eventChan)
	if err != nil {
		return writeJSONError(w, http.StatusInternalServerError, err.Error())
	}

	finalContent := result.Content
	if strings.TrimSpace(finalContent) == "" {
		finalContent = "抱歉，我暂时无法处理您的请求。请尝试提供更多细节，或者换一种方式描述您的需求。"
	}

	resp := apimodel.AgentChatResponse{
		Success:   true,
		Content:   finalContent,
		SessionID: req.SessionID,
		Done:      true,
		Usage:     result.Usage,
	}
	return json.NewEncoder(w).Encode(resp)
}

// HandleStream 处理 Agent 流式对话请求（SSE）
func (svc *AgentService) HandleStream(w http.ResponseWriter, r *http.Request) error {
	if middleware.SetCORS(w, r) {
		return nil
	}
	if r.Method != http.MethodPost {
		http.Error(w, "仅支持 POST 方法", http.StatusMethodNotAllowed)
		return fmt.Errorf("method not allowed")
	}

	var req apimodel.AgentChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "无效的 JSON 请求", http.StatusBadRequest)
		return err
	}

	if req.Message == "" {
		http.Error(w, "message 不能为空", http.StatusBadRequest)
		return fmt.Errorf("message is required")
	}
	if req.UserID == "" {
		req.UserID = "anonymous"
	}
	if req.SessionID == "" {
		req.SessionID = fmt.Sprintf("session-%d", time.Now().UnixNano())
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "不支持流式响应", http.StatusInternalServerError)
		return fmt.Errorf("streaming unsupported")
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	log := logger.Named("handler.stream")
	log.Info("收到流式对话请求",
		zap.String("user", req.UserID),
		zap.String("session", req.SessionID),
		zap.String("message", req.Message),
	)

	eventChan, err := svc.bundle.RunWithRetry(r.Context(), svc.retryConfig, req.UserID, req.SessionID, model.NewUserMessage(req.Message))
	if err != nil {
		agentpkg.SendSSEError(w, flusher, req.SessionID, fmt.Sprintf("Agent 执行失败: %v", err))
		return err
	}

	hasContent, err := agentpkg.StreamEvents(w, flusher, req.SessionID, eventChan)
	if err != nil {
		return err
	}

	if !hasContent {
		log.Warn("事件流结束但无内容输出，发送兜底提示")
		agentpkg.SendSSE(w, flusher, apimodel.StreamChatResponse{
			Type:      "content",
			Content:   "抱歉，我暂时无法处理您的请求。请尝试提供更多细节，或者换一种方式描述您的需求。",
			SessionID: req.SessionID,
			Done:      true,
		})
	}

	return nil
}
