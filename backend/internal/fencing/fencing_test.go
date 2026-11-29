package fencing

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
)

func TestFencingManager_CanProceedWithPromotion(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	fm := New(nil, logger, "recoverx-default").(*fencingManager)
	ctx := context.Background()

	// Case 1: Node has not been fenced
	if fm.CanProceedWithPromotion(ctx, "primary-1") {
		t.Fatalf("VIOLATION: CanProceedWithPromotion returned true for an unfenced node!")
	}

	// Case 2: Node fenced but unverified (e.g. status='unverified')
	fm.mu.Lock()
	fm.statuses["primary-1"] = &FenceStatus{
		NodeID:    "primary-1",
		IsFenced:  false,
		Verified:  false,
		Status:    "unverified",
		FencedAt:  time.Now().UTC(),
	}
	fm.mu.Unlock()

	if fm.CanProceedWithPromotion(ctx, "primary-1") {
		t.Fatalf("VIOLATION: CanProceedWithPromotion returned true for an unverified fencing status!")
	}

	// Case 3: Node fencing confirmed and verified
	fm.mu.Lock()
	fm.statuses["primary-1"] = &FenceStatus{
		NodeID:              "primary-1",
		IsFenced:            true,
		Verified:            true,
		Status:              "verified",
		VerificationDetails: "write rejected: cannot execute in read-only transaction",
		FencedAt:            time.Now().UTC(),
	}
	fm.mu.Unlock()

	if !fm.CanProceedWithPromotion(ctx, "primary-1") {
		t.Errorf("expected CanProceedWithPromotion to return true for verified fenced node")
	}
}

func TestFencingManager_StatusTracking(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	fm := New(nil, logger, "recoverx-default").(*fencingManager)
	ctx := context.Background()

	// Initial status
	stat, err := fm.IsFenced(ctx, "node-x")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if stat.IsFenced {
		t.Errorf("expected IsFenced=false initially")
	}

	// Unfence
	stat, err = fm.Unfence(ctx, "node-x")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if stat.IsFenced {
		t.Errorf("expected IsFenced=false after unfence")
	}
}
