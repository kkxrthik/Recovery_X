package logger

import (
	"context"
	"log/slog"
	"testing"
)

func TestNew_Info(t *testing.T) {
	log := New("info")
	if log == nil {
		t.Fatal("expected non-nil logger")
	}

	ctx := context.Background()
	if !log.Handler().Enabled(ctx, slog.LevelInfo) {
		t.Errorf("expected LevelInfo to be enabled")
	}
	if log.Handler().Enabled(ctx, slog.LevelDebug) {
		t.Errorf("expected LevelDebug to be disabled for info logger")
	}
}

func TestNew_Debug(t *testing.T) {
	log := New("debug")
	if log == nil {
		t.Fatal("expected non-nil logger")
	}

	ctx := context.Background()
	if !log.Handler().Enabled(ctx, slog.LevelDebug) {
		t.Errorf("expected LevelDebug to be enabled for debug logger")
	}
	if !log.Handler().Enabled(ctx, slog.LevelInfo) {
		t.Errorf("expected LevelInfo to be enabled for debug logger")
	}
}

func TestNew_Default(t *testing.T) {
	log := New("invalid_or_empty")
	if log == nil {
		t.Fatal("expected non-nil logger")
	}

	ctx := context.Background()
	if !log.Handler().Enabled(ctx, slog.LevelInfo) {
		t.Errorf("expected default level to be LevelInfo")
	}
	if log.Handler().Enabled(ctx, slog.LevelDebug) {
		t.Errorf("expected LevelDebug to be disabled by default")
	}
}
