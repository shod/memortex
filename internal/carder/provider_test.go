package carder

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestNotReadyIsErrNotReady(t *testing.T) {
	err := NotReady("ANTHROPIC_API_KEY is not set")
	if !errors.Is(err, ErrNotReady) {
		t.Fatalf("errors.Is(err, ErrNotReady) = false for %v", err)
	}
	want := "provider not ready: ANTHROPIC_API_KEY is not set"
	if err.Error() != want {
		t.Errorf("Error() = %q, want %q", err.Error(), want)
	}
	wrapped := fmt.Errorf("check: %w", err)
	if !errors.Is(wrapped, ErrNotReady) {
		t.Error("wrapped NotReady lost ErrNotReady")
	}
}

func TestLimitErrorAs(t *testing.T) {
	at := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	err := fmt.Errorf("call: %w", &LimitError{RetryAt: at})
	var le *LimitError
	if !errors.As(err, &le) {
		t.Fatal("errors.As LimitError = false")
	}
	if !le.RetryAt.Equal(at) {
		t.Errorf("RetryAt = %v, want %v", le.RetryAt, at)
	}
	if errors.Is(err, ErrNotReady) {
		t.Error("LimitError must not match ErrNotReady")
	}
	if (&LimitError{}).Error() == "" {
		t.Error("zero LimitError has an empty message")
	}
}

func TestCallErrorAs(t *testing.T) {
	err := fmt.Errorf("call: %w", &CallError{Kind: "http_500", SafeMsg: "server error"})
	var ce *CallError
	if !errors.As(err, &ce) {
		t.Fatal("errors.As CallError = false")
	}
	if ce.Kind != "http_500" || ce.SafeMsg != "server error" {
		t.Errorf("got %+v", ce)
	}
	if got, want := ce.Error(), "http_500: server error"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	var le *LimitError
	if errors.As(err, &le) {
		t.Error("CallError must not match LimitError")
	}
}

func TestFakeProviderScript(t *testing.T) {
	f := newFakeProvider()
	f.push(Response{Text: "one", TokensIn: 3}).pushErr(&CallError{Kind: "network", SafeMsg: "down"})

	req := Request{System: "s", Input: "i", Schema: []byte("{}"), Model: "m", Timeout: time.Second}
	got, err := f.Call(context.Background(), req)
	if err != nil || got.Text != "one" {
		t.Fatalf("first call = %+v, %v", got, err)
	}
	_, err = f.Call(context.Background(), req)
	var ce *CallError
	if !errors.As(err, &ce) || ce.Kind != "network" {
		t.Fatalf("second call err = %v", err)
	}
	_, err = f.Call(context.Background(), req)
	if !errors.As(err, &ce) || ce.Kind != "fake" {
		t.Fatalf("empty script err = %v", err)
	}
	if f.callCount() != 3 {
		t.Errorf("callCount = %d, want 3", f.callCount())
	}
	rec := f.recorded()
	if len(rec) != 3 || rec[0].Input != "i" || rec[0].Model != "m" {
		t.Errorf("recorded = %+v", rec)
	}
	if f.Name() != "fake" {
		t.Errorf("Name = %q", f.Name())
	}
	if err := f.Ready(context.Background()); err != nil {
		t.Errorf("Ready = %v", err)
	}
	f.readyErr = NotReady("no key")
	if err := f.Ready(context.Background()); !errors.Is(err, ErrNotReady) {
		t.Errorf("Ready = %v, want ErrNotReady", err)
	}
}

func TestFakeProviderBlock(t *testing.T) {
	f := newFakeProvider()
	f.block = make(chan struct{})
	f.push(Response{Text: "late"})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := f.Call(ctx, Request{})
		done <- err
	}()
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("blocked call err = %v, want context.Canceled", err)
	}

	close(f.block)
	got, err := f.Call(context.Background(), Request{})
	if err != nil || got.Text != "late" {
		t.Fatalf("released call = %+v, %v", got, err)
	}
}
