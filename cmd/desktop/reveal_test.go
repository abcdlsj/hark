package main

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestWindowRevealerReadyBeatsFallback(t *testing.T) {
	var calls atomic.Int32
	r := newWindowRevealer(func() { calls.Add(1) })
	r.scheduleFallback(120 * time.Millisecond)
	defer r.stop()

	if !r.reveal() {
		t.Fatal("expected first reveal call to succeed")
	}
	if r.reveal() {
		t.Fatal("expected second reveal call to be ignored")
	}
	time.Sleep(160 * time.Millisecond)
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected exactly one reveal callback, got %d", got)
	}
}

func TestWindowRevealerFallbackFiresWhenReadyMissing(t *testing.T) {
	done := make(chan struct{}, 1)
	r := newWindowRevealer(func() {
		select {
		case done <- struct{}{}:
		default:
		}
	})
	defer r.stop()

	r.scheduleFallback(25 * time.Millisecond)
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("expected fallback timer to reveal window")
	}
}

func TestWindowRevealerConcurrentRevealRunsOnce(t *testing.T) {
	var calls atomic.Int32
	r := newWindowRevealer(func() { calls.Add(1) })

	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.reveal()
		}()
	}
	wg.Wait()

	if got := calls.Load(); got != 1 {
		t.Fatalf("expected single reveal callback, got %d", got)
	}
}
