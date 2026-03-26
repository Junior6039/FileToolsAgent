package agent

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"file-agent/internal/logger"
	apimodel "file-agent/internal/model"

	"go.uber.org/zap"

	"trpc.group/trpc-go/trpc-agent-go/event"
	"trpc.group/trpc-go/trpc-agent-go/model"
)

// ConsumeResult 非流式事件消费结果
type ConsumeResult struct {
	Content string
	Usage   *apimodel.Usage
}

// ConsumeEvents 消费事件通道，返回完整内容（非流式场景）
func ConsumeEvents(eventChan <-chan *event.Event) (*ConsumeResult, error) {
	var content strings.Builder
	var usage *apimodel.Usage

	for ev := range eventChan {
		if ev.Error != nil {
			return nil, fmt.Errorf("%s", ev.Error.Message)
		}
		if delta := extractDeltaContent(ev); delta != "" {
			content.WriteString(delta)
		}
		if ev.Usage != nil {
			usage = &apimodel.Usage{
				PromptTokens:     ev.Usage.PromptTokens,
				CompletionTokens: ev.Usage.CompletionTokens,
				TotalTokens:      ev.Usage.TotalTokens,
			}
		}
	}

	return &ConsumeResult{
		Content: content.String(),
		Usage:   usage,
	}, nil
}

// StreamEvents 消费事件通道并以 SSE 流式输出（流式场景）
// 返回是否有内容输出
func StreamEvents(w http.ResponseWriter, flusher http.Flusher, sessionID string, eventChan <-chan *event.Event) (bool, error) {
	var hasContent bool

	for ev := range eventChan {
		if ev.Error != nil {
			SendSSEError(w, flusher, sessionID, ev.Error.Message)
			return hasContent, fmt.Errorf("agent error: %s", ev.Error.Message)
		}

		// 处理工具调用事件
		if ev.Response != nil && len(ev.Response.Choices) > 0 {
			ch := ev.Response.Choices[0]

			if len(ch.Message.ToolCalls) > 0 {
				for _, tc := range ch.Message.ToolCalls {
					resp := apimodel.StreamChatResponse{
						Type:      "tool_call",
						SessionID: sessionID,
						ToolName:  tc.Function.Name,
						ToolArgs:  string(tc.Function.Arguments),
						ToolCall: &apimodel.ToolCall{
							ID:        tc.ID,
							Name:      tc.Function.Name,
							Arguments: string(tc.Function.Arguments),
						},
					}
					SendSSE(w, flusher, resp)
				}
				continue
			}

			if ch.Message.Role == model.RoleTool && ch.Message.ToolID != "" {
				resp := apimodel.StreamChatResponse{
					Type:      "tool_response",
					Content:   strings.TrimSpace(ch.Message.Content),
					SessionID: sessionID,
					ToolName:  ch.Message.ToolID,
				}
				SendSSE(w, flusher, resp)
				continue
			}
		}

		// 处理文本增量
		delta := extractDeltaContent(ev)
		if delta == "" && ev.Usage == nil {
			continue
		}

		if delta != "" {
			hasContent = true
		}

		resp := apimodel.StreamChatResponse{
			Type:      "content",
			Content:   delta,
			SessionID: sessionID,
			Done:      ev.Done,
		}
		if ev.Usage != nil {
			resp.Usage = &apimodel.Usage{
				PromptTokens:     ev.Usage.PromptTokens,
				CompletionTokens: ev.Usage.CompletionTokens,
				TotalTokens:      ev.Usage.TotalTokens,
			}
		}
		SendSSE(w, flusher, resp)

		if ev.IsRunnerCompletion() {
			break
		}
	}

	return hasContent, nil
}

// ConsumeEventsWithLog 消费事件通道，带工具调用日志（用于文件上传非流式场景）
func ConsumeEventsWithLog(eventChan <-chan *event.Event, logPrefix string) (*ConsumeResult, error) {
	log := logger.Named("agent.events")
	var content strings.Builder
	var usage *apimodel.Usage
	eventCount := 0

	for ev := range eventChan {
		eventCount++
		if ev.Error != nil {
			log.Error("事件错误",
				zap.String("prefix", logPrefix),
				zap.Int("event_num", eventCount),
				zap.String("error", ev.Error.Message),
			)
			return nil, fmt.Errorf("%s", ev.Error.Message)
		}

		if ev.Response != nil && len(ev.Response.Choices) > 0 {
			ch := ev.Response.Choices[0]
			if len(ch.Message.ToolCalls) > 0 {
				for _, tc := range ch.Message.ToolCalls {
					log.Info("工具调用",
						zap.String("prefix", logPrefix),
						zap.Int("event_num", eventCount),
						zap.String("tool", tc.Function.Name),
						zap.String("args", string(tc.Function.Arguments)),
					)
				}
			}
			if ch.Message.Role == model.RoleTool && ch.Message.ToolID != "" {
				log.Info("工具响应",
					zap.String("prefix", logPrefix),
					zap.Int("event_num", eventCount),
					zap.String("tool_id", ch.Message.ToolID),
					zap.Int("content_len", len(ch.Message.Content)),
				)
			}
		}

		if delta := extractDeltaContent(ev); delta != "" {
			content.WriteString(delta)
		}
		if ev.Usage != nil {
			usage = &apimodel.Usage{
				PromptTokens:     ev.Usage.PromptTokens,
				CompletionTokens: ev.Usage.CompletionTokens,
				TotalTokens:      ev.Usage.TotalTokens,
			}
		}
		if ev.Done {
			log.Debug("事件完成",
				zap.String("prefix", logPrefix),
				zap.Int("event_num", eventCount),
			)
		}
	}
	log.Info("事件流结束",
		zap.String("prefix", logPrefix),
		zap.Int("total_events", eventCount),
		zap.Int("content_len", content.Len()),
	)

	return &ConsumeResult{
		Content: content.String(),
		Usage:   usage,
	}, nil
}

// extractDeltaContent 从事件中提取增量文本内容
func extractDeltaContent(ev *event.Event) string {
	if len(ev.Choices) == 0 {
		return ""
	}
	return ev.Choices[0].Delta.Content
}

// SendSSE 发送一条 SSE 事件
func SendSSE(w http.ResponseWriter, flusher http.Flusher, resp apimodel.StreamChatResponse) {
	data, _ := json.Marshal(resp)
	fmt.Fprintf(w, "data: %s\n\n", data)
	flusher.Flush()
}

// SendSSEError 发送一条 SSE 错误事件
func SendSSEError(w http.ResponseWriter, flusher http.Flusher, sessionID, message string) {
	resp := apimodel.StreamChatResponse{
		Type:      "error",
		Content:   message,
		SessionID: sessionID,
		Done:      true,
	}
	SendSSE(w, flusher, resp)
}
