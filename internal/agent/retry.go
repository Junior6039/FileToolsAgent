package agent

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"file-agent/internal/logger"

	"go.uber.org/zap"

	"trpc.group/trpc-go/trpc-agent-go/event"
	"trpc.group/trpc-go/trpc-agent-go/model"
)

// RetryConfig 重试配置
type RetryConfig struct {
	MaxRetries      int           // 最大重试次数，默认 3
	InitialInterval time.Duration // 初始等待时间，默认 2s
	MaxInterval     time.Duration // 最大等待时间，默认 30s
	Multiplier      float64       // 退避倍数，默认 2.0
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

// isRetryableError 判断错误是否可重试
// 识别 429 (Too Many Requests)、5xx 服务端错误、临时网络错误
func isRetryableError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()

	// 429 Too Many Requests — 速率限制
	if strings.Contains(msg, "429") || strings.Contains(msg, "Too Many Requests") || strings.Contains(msg, "rate") {
		return true
	}

	// 5xx 服务端错误
	for _, code := range []string{"500", "502", "503", "504"} {
		if strings.Contains(msg, "StatusCode: "+code) || strings.Contains(msg, "code:"+code) {
			return true
		}
	}

	// 临时网络错误
	if strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "timeout") ||
		strings.Contains(msg, "temporarily unavailable") ||
		strings.Contains(msg, "temporarily rate-limited") {
		return true
	}

	return false
}

// isRetryableEventError 判断事件流中的错误是否可重试
func isRetryableEventError(ev *event.Event) bool {
	if ev == nil || ev.Error == nil {
		return false
	}
	msg := ev.Error.Message

	if strings.Contains(msg, "429") || strings.Contains(msg, "Too Many Requests") || strings.Contains(msg, "rate") {
		return true
	}
	for _, code := range []string{"500", "502", "503", "504"} {
		if strings.Contains(msg, code) {
			return true
		}
	}
	if strings.Contains(msg, "temporarily") || strings.Contains(msg, "timeout") {
		return true
	}
	return false
}

// RunWithRetry 带重试机制的 Runner.Run 调用
// 当遇到 429/5xx 等可重试错误时，自动指数退避重试
// 返回的 eventChan 保证要么是成功的事件流，要么返回不可重试的 error
func (b *Bundle) RunWithRetry(ctx context.Context, cfg RetryConfig, userID, sessionID string, msg model.Message) (<-chan *event.Event, error) {
	log := logger.Named("agent.retry")

	for attempt := 0; attempt <= cfg.MaxRetries; attempt++ {
		if attempt > 0 {
			// 计算退避时间
			backoff := time.Duration(float64(cfg.InitialInterval) * math.Pow(cfg.Multiplier, float64(attempt-1)))
			if backoff > cfg.MaxInterval {
				backoff = cfg.MaxInterval
			}

			log.Info("LLM 调用重试",
				zap.Int("attempt", attempt),
				zap.Int("max_retries", cfg.MaxRetries),
				zap.Duration("backoff", backoff),
			)

			// 等待退避时间或上下文取消
			select {
			case <-ctx.Done():
				return nil, fmt.Errorf("重试被取消: %w", ctx.Err())
			case <-time.After(backoff):
			}
		}

		eventChan, err := b.Runner.Run(ctx, userID, sessionID, msg)
		if err != nil {
			if isRetryableError(err) && attempt < cfg.MaxRetries {
				log.Warn("LLM 调用失败（可重试）",
					zap.Int("attempt", attempt+1),
					zap.Error(err),
				)
				continue
			}
			// 不可重试或已用完重试次数
			if attempt > 0 {
				return nil, fmt.Errorf("LLM 调用在 %d 次重试后仍然失败: %w", attempt, err)
			}
			return nil, err
		}

		// Runner.Run 成功，但事件流中可能还会出现 429 错误
		// 用代理 channel 包装，在事件流首个错误处进行重试判断
		if attempt < cfg.MaxRetries {
			proxyChan, retryNeeded := probeEventStream(ctx, eventChan, log, attempt)
			if retryNeeded {
				// 事件流中遇到可重试错误，继续循环
				continue
			}
			return proxyChan, nil
		}

		return eventChan, nil
	}

	return nil, fmt.Errorf("LLM 调用在 %d 次重试后仍然失败", cfg.MaxRetries)
}

// probeEventStream 探测事件流的第一个事件
// 如果第一个事件就是可重试错误，返回 retryNeeded=true
// 否则返回一个代理 channel，先发送第一个事件，再转发后续事件
func probeEventStream(ctx context.Context, source <-chan *event.Event, log *zap.Logger, attempt int) (<-chan *event.Event, bool) {
	// 读取第一个事件进行探测
	firstEvent, ok := <-source
	if !ok {
		// channel 已关闭，返回空 channel
		ch := make(chan *event.Event)
		close(ch)
		return ch, false
	}

	// 检查第一个事件是否是可重试错误
	if firstEvent.Error != nil && isRetryableEventError(firstEvent) {
		log.Warn("事件流中检测到可重试错误",
			zap.Int("attempt", attempt+1),
			zap.String("error", firstEvent.Error.Message),
		)
		// 消耗掉剩余事件
		go func() {
			for range source {
			}
		}()
		return nil, true
	}

	// 第一个事件正常，创建代理 channel 继续转发
	proxy := make(chan *event.Event, 64)
	go func() {
		defer close(proxy)
		// 先发送第一个事件
		select {
		case proxy <- firstEvent:
		case <-ctx.Done():
			return
		}
		// 转发后续事件
		for ev := range source {
			select {
			case proxy <- ev:
			case <-ctx.Done():
				return
			}
		}
	}()

	return proxy, false
}
