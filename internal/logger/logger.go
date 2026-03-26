package logger

import (
	"os"
	"path/filepath"

	"file-agent/internal/config"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"gopkg.in/natefinch/lumberjack.v2"
)

// L 全局 Logger 实例（初始化前使用 zap.NewNop()）
var L *zap.Logger = zap.NewNop()

// S 全局 SugaredLogger（便于格式化输出）
var S *zap.SugaredLogger = zap.NewNop().Sugar()

// Init 初始化全局 Logger
func Init(cfg config.LogConfig) error {
	// 1. 解析日志级别
	level := parseLevel(cfg.Level)

	// 2. 编码器配置（JSON 写文件，Console 写终端）
	encoderCfg := zapcore.EncoderConfig{
		TimeKey:        "ts",
		LevelKey:       "level",
		NameKey:        "logger",
		CallerKey:      "caller",
		MessageKey:     "msg",
		StacktraceKey:  "stacktrace",
		LineEnding:     zapcore.DefaultLineEnding,
		EncodeLevel:    zapcore.LowercaseLevelEncoder,
		EncodeTime:     zapcore.ISO8601TimeEncoder,
		EncodeDuration: zapcore.MillisDurationEncoder,
		EncodeCaller:   zapcore.ShortCallerEncoder,
	}

	// Console 编码器使用彩色级别
	consoleEncoderCfg := encoderCfg
	consoleEncoderCfg.EncodeLevel = zapcore.CapitalColorLevelEncoder

	// 3. 构建 Core 列表
	var cores []zapcore.Core

	// 文件输出（JSON 格式，便于日志分析）
	if cfg.FilePath != "" {
		// 确保日志目录存在
		logDir := filepath.Dir(cfg.FilePath)
		if err := os.MkdirAll(logDir, 0755); err != nil {
			return err
		}

		fileWriter := &lumberjack.Logger{
			Filename:   cfg.FilePath,
			MaxSize:    cfg.MaxSizeMB,
			MaxBackups: cfg.MaxBackups,
			MaxAge:     cfg.MaxAgeDays,
			Compress:   cfg.Compress,
		}

		fileCore := zapcore.NewCore(
			zapcore.NewJSONEncoder(encoderCfg),
			zapcore.AddSync(fileWriter),
			level,
		)
		cores = append(cores, fileCore)
	}

	// 控制台输出（人类可读格式）
	if cfg.Console {
		consoleCore := zapcore.NewCore(
			zapcore.NewConsoleEncoder(consoleEncoderCfg),
			zapcore.AddSync(os.Stdout),
			level,
		)
		cores = append(cores, consoleCore)
	}

	// 4. 合并 Core 并创建 Logger
	core := zapcore.NewTee(cores...)
	L = zap.New(core,
		zap.AddCaller(),
		zap.AddCallerSkip(0),
		zap.AddStacktrace(zapcore.ErrorLevel), // Error 及以上自动附加堆栈
	)
	S = L.Sugar()

	return nil
}

// Sync 刷新缓冲区（在程序退出前调用）
func Sync() {
	if L != nil {
		_ = L.Sync()
	}
}

// Named 创建带模块名的子 Logger
func Named(name string) *zap.Logger {
	return L.Named(name)
}

// With 创建带固定字段的子 Logger
func With(fields ...zap.Field) *zap.Logger {
	return L.With(fields...)
}

// parseLevel 将配置字符串转换为 zap Level
func parseLevel(s string) zapcore.Level {
	switch s {
	case "debug":
		return zapcore.DebugLevel
	case "info":
		return zapcore.InfoLevel
	case "warn":
		return zapcore.WarnLevel
	case "error":
		return zapcore.ErrorLevel
	default:
		return zapcore.InfoLevel
	}
}
