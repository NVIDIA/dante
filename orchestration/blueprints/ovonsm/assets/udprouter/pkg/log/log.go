// SPDX-FileCopyrightText: Copyright (c) 2025 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package log provides structured logging for the UDP router.
package log

import (
	"context"
	"log/slog"
	"os"
)

// Level represents a log level.
type Level = slog.Level

const (
	LevelDebug = slog.LevelDebug
	LevelInfo  = slog.LevelInfo
	LevelWarn  = slog.LevelWarn
	LevelError = slog.LevelError
)

var (
	defaultLogger *slog.Logger
	logLevel      = new(slog.LevelVar)
)

func init() {
	// Default to info level with text output
	logLevel.Set(LevelInfo)
	defaultLogger = slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: logLevel,
	}))
}

// Config configures the logger.
type Config struct {
	Level  string `json:"level" helptext:"Log level: debug, info, warn, error"`
	Format string `json:"format" helptext:"Log format: text, json"`
}

// Init initializes the logger with the given configuration.
func Init(cfg Config) {
	switch cfg.Level {
	case "debug":
		logLevel.Set(LevelDebug)
	case "info":
		logLevel.Set(LevelInfo)
	case "warn":
		logLevel.Set(LevelWarn)
	case "error":
		logLevel.Set(LevelError)
	default:
		logLevel.Set(LevelInfo)
	}

	var handler slog.Handler
	opts := &slog.HandlerOptions{Level: logLevel}

	if cfg.Format == "json" {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		handler = slog.NewTextHandler(os.Stdout, opts)
	}

	defaultLogger = slog.New(handler)
}

// Logger returns a logger with optional key-value pairs.
func Logger(args ...any) *slog.Logger {
	if len(args) == 0 {
		return defaultLogger
	}
	return defaultLogger.With(args...)
}

// Debug logs at debug level.
func Debug(msg string, args ...any) {
	defaultLogger.Debug(msg, args...)
}

// Info logs at info level.
func Info(msg string, args ...any) {
	defaultLogger.Info(msg, args...)
}

// Warn logs at warn level.
func Warn(msg string, args ...any) {
	defaultLogger.Warn(msg, args...)
}

// Error logs at error level.
func Error(msg string, args ...any) {
	defaultLogger.Error(msg, args...)
}

// DebugContext logs at debug level with context.
func DebugContext(ctx context.Context, msg string, args ...any) {
	defaultLogger.DebugContext(ctx, msg, args...)
}

// InfoContext logs at info level with context.
func InfoContext(ctx context.Context, msg string, args ...any) {
	defaultLogger.InfoContext(ctx, msg, args...)
}

// WarnContext logs at warn level with context.
func WarnContext(ctx context.Context, msg string, args ...any) {
	defaultLogger.WarnContext(ctx, msg, args...)
}

// ErrorContext logs at error level with context.
func ErrorContext(ctx context.Context, msg string, args ...any) {
	defaultLogger.ErrorContext(ctx, msg, args...)
}

// With returns a new logger with the given key-value pairs.
func With(args ...any) *slog.Logger {
	return defaultLogger.With(args...)
}
