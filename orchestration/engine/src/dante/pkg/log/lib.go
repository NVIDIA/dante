// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package log provides structured logging functionality for Dante.
// It wraps the standard library's slog package and adds custom log levels
// and action recording capabilities.
//
// Long task diagnostics, such as remote stdout/stderr and collected failure
// artifacts, are intentionally logged through DebugText. Splitting those
// payloads into bounded chunks keeps log.json parseable and makes the
// visualizer able to stream and render the diagnostic content reliably.
package log

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"runtime"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/secrets"
	"github.com/nvidia/dante/src/dante/tasks"
)

var (
	Logger                *slog.Logger
	LogLevel              = slog.LevelDebug
	LevelNotice           = slog.LevelInfo + 1
	streamCaptureMaxBytes = defaultStreamCaptureMaxBytes
)

const (
	defaultDebugTextChunkRunes    = 16000
	defaultStreamCaptureMaxBytes  = 1024 * 1024
	streamCaptureTruncatedMessage = "stream output capture limit reached; further streamed stdout/stderr omitted from log.json"
)

func getCallerInfo() string {
	pc, _, _, ok := runtime.Caller(2) // Skip 2 frames to get the actual caller
	if !ok {
		return "unknown"
	}

	fullName := runtime.FuncForPC(pc).Name()
	parts := strings.Split(fullName, ".")

	// Return just the last part (function name)
	return parts[len(parts)-1]
}

func init() {
	// These are values used if InitLogging is never called
	f := false
	InitLogging(tasks.LogConfig{
		Level:      "debug",
		Structured: &f,
	})
}

func InitLogging(conf tasks.LogConfig) {
	switch conf.Level {
	case "debug":
		LogLevel = slog.LevelDebug
	case "info":
		LogLevel = slog.LevelInfo
	case "notice":
		LogLevel = LevelNotice
	case "warn":
		LogLevel = slog.LevelWarn
	case "error":
		LogLevel = slog.LevelError
	}
	// Treat unset or invalid caps as the conservative default. This keeps older
	// workspaces that do not define the new setting protected from unbounded
	// stdout/stderr retention in log.json.
	streamCaptureMaxBytes = conf.StreamCaptureMaxBytes
	if streamCaptureMaxBytes <= 0 {
		streamCaptureMaxBytes = defaultStreamCaptureMaxBytes
	}

	var h slog.Handler
	if conf.Structured == nil {
		// TODO
		// We should detect if we're running in a remote cluster or a terminal
		// For now, use our un-structured logger
		h = slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
			Level: LogLevel,
		})
	} else if *conf.Structured {
		h = slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
			Level: LogLevel,
		})
	} else {
		h = slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
			Level: LogLevel,
		})
	}
	Logger = slog.New(h)
}

func prepArgs(args []any) []any {
	if len(args)%2 != 0 {
		args = append(args, "")
	}
	args = append(args, "attempt", currentAttempt)
	args = append(args, "task", currentTask)
	return args
}

// sanitizeArgs recognizes slog credential keys before rendering either the
// message or its values. Runtime errors and Stringers must be redacted after
// formatting because their private fields are not visible to reflection.
func sanitizeArgs(args []any) []any {
	values := make(map[string]any)
	for i := 0; i < len(args); i++ {
		if attr, ok := args[i].(slog.Attr); ok {
			values[attr.Key] = attr.Value.Resolve().Any()
			continue
		}
		if key, ok := args[i].(string); ok && i+1 < len(args) {
			values[key] = args[i+1]
			i++
		}
	}
	secrets.Collect(values)
	out := make([]any, 0, len(args))
	for i := 0; i < len(args); i++ {
		if attr, ok := args[i].(slog.Attr); ok {
			out = append(out, slog.Any(attr.Key, secrets.Copy(map[string]any{attr.Key: attr.Value.Resolve().Any()}).(map[string]any)[attr.Key]))
			continue
		}
		if key, ok := args[i].(string); ok && i+1 < len(args) {
			value := args[i+1]
			switch value.(type) {
			case error, fmt.Stringer:
				value = fmt.Sprint(value)
			}
			value = secrets.Copy(map[string]any{key: value}).(map[string]any)[key]
			out = append(out, key, value)
			i++
		} else {
			out = append(out, secrets.Copy(args[i]))
		}
	}
	return out
}

func Fatal(err error, args ...any) {
	args = sanitizeArgs(args)
	Logger.Error(secrets.Text(err.Error()), prepArgs(args)...)
	os.Exit(1)
}

func formatActionMessage(stmt string, args []any) string {
	if len(args) == 0 {
		return stmt
	}

	pairs := make([]string, 0, len(args)/2)
	for i := 0; i < len(args); i += 2 {
		if i+1 < len(args) {
			pairs = append(pairs, fmt.Sprintf("%v=%v", args[i], args[i+1]))
		}
	}
	return fmt.Sprintf("%s %s", stmt, strings.Join(pairs, " "))
}

// SetTaskContext selects the task that receives subsequent action logs. An
// empty state clears task attribution for workflow-level messages.
func SetTaskContext(state string, attempt int) {
	setActionTask(state, attempt)
}

// RegisterTask pre-creates a task entry in the action log without recording a
// message. The workflow engine uses this for skipped tasks and lifecycle-only
// updates; callers should not use it as a substitute for SetTaskContext.
func RegisterTask(state string) {
	registerActionTask(state)
}

func GetReport() string {
	return getActionLogs()
}

func Error(stmt string, args ...any) {
	args = sanitizeArgs(args)
	stmt = secrets.Text(stmt)
	args = prepArgs(args)
	Logger.Error(stmt, args...)
	recordAction(getCallerInfo(), "ERROR", formatActionMessage(stmt, args))
}

func Info(stmt string, args ...any) {
	args = sanitizeArgs(args)
	stmt = secrets.Text(stmt)
	recordAction(getCallerInfo(), "INFO", formatActionMessage(stmt, args))
	args = prepArgs(args)
	Logger.Info(stmt, args...)
}

func Notice(stmt string, args ...any) {
	args = sanitizeArgs(args)
	stmt = secrets.Text(stmt)
	recordAction(getCallerInfo(), "NOTICE", formatActionMessage(stmt, args))
	args = prepArgs(args)
	Logger.Log(context.Background(), LevelNotice, stmt, args...)
}

func Warn(stmt string, args ...any) {
	args = sanitizeArgs(args)
	stmt = secrets.Text(stmt)
	recordAction(getCallerInfo(), "WARN", formatActionMessage(stmt, args))
	args = prepArgs(args)
	Logger.Warn(stmt, args...)
}

func Debug(stmt string, args ...any) {
	args = sanitizeArgs(args)
	stmt = secrets.Text(stmt)
	recordAction(getCallerInfo(), "DEBUG", formatActionMessage(stmt, args))
	args = prepArgs(args)
	Logger.Debug(stmt, args...)
}

// DebugStream records stdout/stderr stream lines using the stream capture cap.
// It logs to the configured slog handler like Debug, but caps only the
// report.json/log.json action-log copy so terminal output and caller-owned
// output buffers are not truncated.
func DebugStream(stmt string, args ...any) {
	args = sanitizeArgs(args)
	stmt = secrets.Text(stmt)
	recordStreamAction(getCallerInfo(), "DEBUG", formatActionMessage(stmt, args))
	args = prepArgs(args)
	Logger.Debug(stmt, args...)
}

// DebugText records large diagnostic text as debug log chunks so log.json stays
// parseable while preserving the raw content for the report visualizer.
func DebugText(label, text string) {
	text = strings.ToValidUTF8(text, "")
	chunks := chunkStringByRunes(text, defaultDebugTextChunkRunes)
	for i, chunk := range chunks {
		Debug(label, "chunk", i+1, "chunks", len(chunks), "chars", len([]rune(chunk)), "content", chunk)
	}
}

func chunkStringByRunes(text string, chunkSize int) []string {
	if text == "" {
		return nil
	}
	if chunkSize <= 0 {
		chunkSize = defaultDebugTextChunkRunes
	}
	// Split on runes rather than bytes so UTF-8 diagnostic output copied from
	// remote hosts cannot be corrupted across chunk boundaries.
	runes := []rune(text)
	chunks := make([]string, 0, (len(runes)+chunkSize-1)/chunkSize)
	for start := 0; start < len(runes); start += chunkSize {
		end := start + chunkSize
		if end > len(runes) {
			end = len(runes)
		}
		chunks = append(chunks, string(runes[start:end]))
	}
	return chunks
}

func StdoutStream() (w io.Writer) {
	return stream(os.Stdout)
}

func StderrStream() (w io.Writer) {
	return stream(os.Stderr)
}

func stream(base io.Writer) (w io.Writer) {
	recorder := newActionLineRecorder()
	if LogLevel <= slog.LevelDebug {
		return io.MultiWriter(recorder, base)
	} else if LogLevel < slog.LevelInfo {
		// Verbose-but-not-debug output is still useful in the terminal, while
		// the action recorder keeps the report complete for visualizer users.
		return io.MultiWriter(recorder, base)
	} else {
		// At normal log levels suppress terminal streaming but continue writing
		// task stdout/stderr into the report. This preserves diagnostics without
		// changing the user's console verbosity setting.
		return recorder
	}
}

type actionLineRecorder struct {
	w *bytes.Buffer
	r *bufio.Reader
	b strings.Builder
}

func newActionLineRecorder() *actionLineRecorder {
	b := bytes.NewBuffer(make([]byte, 0))
	return &actionLineRecorder{
		w: b,
		r: bufio.NewReader(b),
	}
}

func (a *actionLineRecorder) Write(b []byte) (n int, err error) {
	n, err = a.w.Write(b)
	if err != nil {
		return n, err
	}
	for {
		l, isPrefix, err := a.r.ReadLine()
		if len(l) > 0 {
			if _, writeErr := a.b.Write(l); writeErr != nil {
				return n, writeErr
			}
		}
		if errors.Is(err, io.EOF) {
			a.flush()
			return n, nil
		}
		if err != nil {
			return n, err
		}
		if isPrefix {
			continue
		}
		a.flush()
	}
}

func (a *actionLineRecorder) flush() {
	if a.b.Len() == 0 {
		return
	}
	DebugStream(strings.ToValidUTF8(a.b.String(), ""))
	a.b.Reset()
}
