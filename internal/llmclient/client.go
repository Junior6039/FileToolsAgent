package llmclient

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"file-agent/internal/config"
	"file-agent/internal/logger"

	"go.uber.org/zap"

	"trpc.group/trpc-go/trpc-agent-go/model"
	"trpc.group/trpc-go/trpc-agent-go/model/openai"
)

// Client 封装 LLM 调用能力，供各子服务（Workflow）使用
// 内置重试机制（指数退避），脱离 Agent 框架直接调用 Chat Completion
type Client struct {
	model       model.Model
	retryConfig RetryConfig
	log         *zap.Logger
}

// RetryConfig LLM Client 重试配置
type RetryConfig struct {
	MaxRetries      int           // 最大重试次数
	InitialInterval time.Duration // 初始等待时间
	MaxInterval     time.Duration // 最大等待时间
	Multiplier      float64       // 退避倍数
}

// DefaultRetryConfig 返回默认重试配置
func DefaultRetryConfig() RetryConfig {
	return RetryConfig{
		MaxRetries:      3,
		InitialInterval: 2 * time.Second,
		MaxInterval:     30 * time.Second,
		Multiplier:      2.0,
	}
}

// RetryConfigFromConfig 从应用配置构建重试配置
func RetryConfigFromConfig(cfg config.RetryConfig) RetryConfig {
	return RetryConfig{
		MaxRetries:      cfg.MaxRetries,
		InitialInterval: time.Duration(cfg.InitialInterval * float64(time.Second)),
		MaxInterval:     time.Duration(cfg.MaxInterval * float64(time.Second)),
		Multiplier:      cfg.Multiplier,
	}
}

// New 创建 LLM Client
func New(providerCfg *config.ProviderConfig, retryCfg RetryConfig) *Client {
	modelInstance := openai.New(
		providerCfg.Model,
		openai.WithAPIKey(providerCfg.APIKey),
		openai.WithBaseURL(providerCfg.APIBase),
	)

	return &Client{
		model:       modelInstance,
		retryConfig: retryCfg,
		log:         logger.Named("llmclient"),
	}
}

// ChatRequest 聊天请求参数
type ChatRequest struct {
	SystemPrompt string  // System Prompt
	UserMessage  string  // 用户消息
	MaxTokens    int     // 最大输出 token 数
	Temperature  float64 // 温度
}

// ChatResponse 聊天响应
type ChatResponse struct {
	Content string // 生成的文本内容
}

// Chat 发送 Chat Completion 请求（非流式），内置重试
func (c *Client) Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error) {
	request := c.buildRequest(req, false)

	var lastErr error
	for attempt := 0; attempt <= c.retryConfig.MaxRetries; attempt++ {
		if attempt > 0 {
			backoff := c.calcBackoff(attempt)
			c.log.Info("LLM 调用重试",
				zap.Int("attempt", attempt),
				zap.Int("max_retries", c.retryConfig.MaxRetries),
				zap.Duration("backoff", backoff),
			)
			select {
			case <-ctx.Done():
				return nil, fmt.Errorf("LLM 调用被取消: %w", ctx.Err())
			case <-time.After(backoff):
			}
		}

		respChan, err := c.model.GenerateContent(ctx, request)
		if err != nil {
			lastErr = err
			if isRetryable(err) && attempt < c.retryConfig.MaxRetries {
				c.log.Warn("LLM 调用失败（可重试）",
					zap.Int("attempt", attempt+1),
					zap.Error(err),
				)
				continue
			}
			return nil, fmt.Errorf("LLM 调用失败: %w", err)
		}

		// 从 response channel 收集完整内容
		content, respErr := collectResponses(respChan)
		if respErr != nil {
			lastErr = respErr
			if isRetryable(respErr) && attempt < c.retryConfig.MaxRetries {
				c.log.Warn("LLM 响应错误（可重试）",
					zap.Int("attempt", attempt+1),
					zap.Error(respErr),
				)
				continue
			}
			return nil, fmt.Errorf("LLM 响应错误: %w", respErr)
		}

		if content == "" {
			c.log.Warn("LLM 返回空内容", zap.Int("attempt", attempt+1))
			if attempt < c.retryConfig.MaxRetries {
				lastErr = fmt.Errorf("LLM 返回空内容")
				continue
			}
			return nil, fmt.Errorf("LLM 返回空内容")
		}

		return &ChatResponse{Content: content}, nil
	}

	return nil, fmt.Errorf("LLM 调用在 %d 次重试后仍然失败: %w", c.retryConfig.MaxRetries, lastErr)
}

// StreamDelta 流式输出的增量
type StreamDelta struct {
	Content string // 增量文本
	Done    bool   // 是否结束
	Error   error  // 错误（仅最后一条）
}

// ChatStream 发送 Chat Completion 请求（流式），内置重试
// 返回一个 channel，逐步输出 delta content
func (c *Client) ChatStream(ctx context.Context, req ChatRequest) (<-chan StreamDelta, error) {
	request := c.buildRequest(req, true)

	var lastErr error
	for attempt := 0; attempt <= c.retryConfig.MaxRetries; attempt++ {
		if attempt > 0 {
			backoff := c.calcBackoff(attempt)
			c.log.Info("LLM 流式调用重试",
				zap.Int("attempt", attempt),
				zap.Duration("backoff", backoff),
			)
			select {
			case <-ctx.Done():
				return nil, fmt.Errorf("LLM 调用被取消: %w", ctx.Err())
			case <-time.After(backoff):
			}
		}

		respChan, err := c.model.GenerateContent(ctx, request)
		if err != nil {
			lastErr = err
			if isRetryable(err) && attempt < c.retryConfig.MaxRetries {
				c.log.Warn("LLM 流式调用失败（可重试）",
					zap.Int("attempt", attempt+1),
					zap.Error(err),
				)
				continue
			}
			return nil, fmt.Errorf("LLM 流式调用失败: %w", err)
		}

		// 检查第一个 response 是否有错误（探测）
		firstResp, ok := <-respChan
		if !ok {
			out := make(chan StreamDelta, 1)
			out <- StreamDelta{Done: true}
			close(out)
			return out, nil
		}

		if firstResp.Error != nil {
			errMsg := firstResp.Error.Message
			if isRetryable(fmt.Errorf("%s", errMsg)) && attempt < c.retryConfig.MaxRetries {
				c.log.Warn("LLM 流式响应错误（可重试）",
					zap.Int("attempt", attempt+1),
					zap.String("error", errMsg),
				)
				// 排空 channel
				go func() { for range respChan {} }()
				lastErr = fmt.Errorf("%s", errMsg)
				continue
			}
			// 排空 channel
			go func() { for range respChan {} }()
			return nil, fmt.Errorf("LLM 流式响应错误: %s", errMsg)
		}

		// 成功，创建 delta channel 并转发
		out := make(chan StreamDelta, 64)
		go func() {
			defer close(out)
			// 先处理第一个 response
			if delta := extractDelta(firstResp); delta != "" {
				out <- StreamDelta{Content: delta}
			}
			if firstResp.Done {
				out <- StreamDelta{Done: true}
				return
			}
			// 继续处理后续 response
			for resp := range respChan {
				if resp.Error != nil {
					out <- StreamDelta{Error: fmt.Errorf("%s", resp.Error.Message)}
					return
				}
				if delta := extractDelta(resp); delta != "" {
					out <- StreamDelta{Content: delta}
				}
				if resp.Done {
					out <- StreamDelta{Done: true}
					return
				}
			}
			out <- StreamDelta{Done: true}
		}()
		return out, nil
	}

	return nil, fmt.Errorf("LLM 流式调用在 %d 次重试后仍然失败: %w", c.retryConfig.MaxRetries, lastErr)
}

// buildRequest 构建 LLM 请求
func (c *Client) buildRequest(req ChatRequest, stream bool) *model.Request {
	messages := []model.Message{
		model.NewSystemMessage(req.SystemPrompt),
		model.NewUserMessage(req.UserMessage),
	}

	genConfig := model.GenerationConfig{
		Stream: stream,
	}
	if req.MaxTokens > 0 {
		genConfig.MaxTokens = intPtr(req.MaxTokens)
	}
	if req.Temperature > 0 {
		genConfig.Temperature = floatPtr(req.Temperature)
	}

	return &model.Request{
		Messages:         messages,
		GenerationConfig: genConfig,
	}
}

// collectResponses 从 response channel 收集完整文本内容（非流式）
func collectResponses(respChan <-chan *model.Response) (string, error) {
	var builder strings.Builder

	for resp := range respChan {
		if resp.Error != nil {
			return "", fmt.Errorf("%s", resp.Error.Message)
		}
		for _, choice := range resp.Choices {
			// 非流式：从 Message.Content 取
			if choice.Message.Content != "" {
				builder.WriteString(choice.Message.Content)
			}
			// 流式兼容：从 Delta.Content 取
			if choice.Delta.Content != "" {
				builder.WriteString(choice.Delta.Content)
			}
		}
	}

	return builder.String(), nil
}

// extractDelta 从单个 Response 中提取增量内容
func extractDelta(resp *model.Response) string {
	if resp == nil || len(resp.Choices) == 0 {
		return ""
	}
	var builder strings.Builder
	for _, choice := range resp.Choices {
		if choice.Delta.Content != "" {
			builder.WriteString(choice.Delta.Content)
		}
		if choice.Message.Content != "" {
			builder.WriteString(choice.Message.Content)
		}
	}
	return builder.String()
}

// calcBackoff 计算退避时间
func (c *Client) calcBackoff(attempt int) time.Duration {
	backoff := time.Duration(float64(c.retryConfig.InitialInterval) * math.Pow(c.retryConfig.Multiplier, float64(attempt-1)))
	if backoff > c.retryConfig.MaxInterval {
		backoff = c.retryConfig.MaxInterval
	}
	return backoff
}

// isRetryable 判断错误是否可重试
func isRetryable(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()

	// 429 限速
	if strings.Contains(msg, "429") || strings.Contains(msg, "Too Many Requests") || strings.Contains(msg, "rate") {
		return true
	}
	// 5xx 服务端错误
	for _, code := range []string{"500", "502", "503", "504"} {
		if strings.Contains(msg, "StatusCode: "+code) || strings.Contains(msg, "code:"+code) {
			return true
		}
	}
	// 网络错误
	if strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "timeout") ||
		strings.Contains(msg, "temporarily unavailable") ||
		strings.Contains(msg, "temporarily rate-limited") {
		return true
	}
	return false
}

func intPtr(i int) *int         { return &i }
func floatPtr(f float64) *float64 { return &f }
