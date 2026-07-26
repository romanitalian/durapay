package telemetry

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"sync"
	"time"
)

type Logger struct {
	out   io.Writer
	level string
	mu    sync.Mutex
	base  map[string]any
}

func NewLogger(level string) *Logger {
	return &Logger{
		out:   os.Stdout,
		level: level,
		base:  map[string]any{},
	}
}

func (l *Logger) With(fields map[string]any) *Logger {
	next := &Logger{
		out:   l.out,
		level: l.level,
		base:  map[string]any{},
	}
	for k, v := range l.base {
		next.base[k] = v
	}
	for k, v := range fields {
		next.base[k] = v
	}
	return next
}

func (l *Logger) Info(msg string, fields map[string]any) {
	l.log("info", msg, fields)
}

func (l *Logger) Error(msg string, fields map[string]any) {
	l.log("error", msg, fields)
}

func (l *Logger) Warn(msg string, fields map[string]any) {
	l.log("warn", msg, fields)
}

func (l *Logger) Debug(msg string, fields map[string]any) {
	if l.level != "debug" {
		return
	}
	l.log("debug", msg, fields)
}

func (l *Logger) log(level, msg string, fields map[string]any) {
	payload := map[string]any{
		"ts":    time.Now().UTC().Format(time.RFC3339Nano),
		"level": level,
		"msg":   msg,
	}
	for k, v := range l.base {
		payload[k] = v
	}
	for k, v := range fields {
		payload[k] = v
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return
	}
	l.mu.Lock()
	_, _ = l.out.Write(b)
	_, _ = l.out.Write([]byte("\n"))
	l.mu.Unlock()
}

type ShutdownFunc func(context.Context) error

func NoopShutdown(_ context.Context) error {
	return nil
}
