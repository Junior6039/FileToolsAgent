package middleware

import (
	"net/http"
	"time"

	"file-agent/internal/logger"

	"go.uber.org/zap"
)

// responseRecorder 包装 ResponseWriter 以捕获状态码和响应大小
type responseRecorder struct {
	http.ResponseWriter
	statusCode int
	written    int64
}

func newResponseRecorder(w http.ResponseWriter) *responseRecorder {
	return &responseRecorder{
		ResponseWriter: w,
		statusCode:     http.StatusOK, // 默认 200
	}
}

func (r *responseRecorder) WriteHeader(statusCode int) {
	r.statusCode = statusCode
	r.ResponseWriter.WriteHeader(statusCode)
}

func (r *responseRecorder) Write(b []byte) (int, error) {
	n, err := r.ResponseWriter.Write(b)
	r.written += int64(n)
	return n, err
}

// Flush 实现 http.Flusher 接口（SSE 场景需要）
func (r *responseRecorder) Flush() {
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// RequestLogger 返回 HTTP 请求日志中间件处理函数
// 包装 tRPC HTTP Handler，记录每个请求的方法、路径、状态码、耗时
func RequestLogger(next func(http.ResponseWriter, *http.Request) error) func(http.ResponseWriter, *http.Request) error {
	log := logger.Named("http")

	return func(w http.ResponseWriter, r *http.Request) error {
		start := time.Now()

		// 包装 ResponseWriter 以捕获状态码
		rec := newResponseRecorder(w)

		// 执行实际 Handler
		err := next(rec, r)

		// 记录请求日志
		duration := time.Since(start)
		fields := []zap.Field{
			zap.String("method", r.Method),
			zap.String("path", r.URL.Path),
			zap.Int("status", rec.statusCode),
			zap.Duration("duration", duration),
			zap.Int64("resp_bytes", rec.written),
			zap.String("remote", r.RemoteAddr),
		}

		if r.URL.RawQuery != "" {
			fields = append(fields, zap.String("query", r.URL.RawQuery))
		}

		if err != nil {
			fields = append(fields, zap.Error(err))
			log.Warn("request completed with error", fields...)
		} else if rec.statusCode >= 400 {
			log.Warn("request completed", fields...)
		} else {
			log.Info("request completed", fields...)
		}

		return err
	}
}
