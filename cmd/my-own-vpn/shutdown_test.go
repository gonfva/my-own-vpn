package main

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gonfva/my-own-vpn/internal/app"
)

type fakeShutdownController struct {
	mu            sync.Mutex
	state         app.State
	shutdownCalls atomic.Int32
	shutdownErr   error
	shutdownHook  func(ctx context.Context) error
}

func (f *fakeShutdownController) State() app.State {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state
}

func (f *fakeShutdownController) IsActive() bool {
	return f.State() != app.StateDisconnected
}

func (f *fakeShutdownController) Shutdown(ctx context.Context) error {
	f.shutdownCalls.Add(1)
	if f.shutdownHook != nil {
		return f.shutdownHook(ctx)
	}
	f.mu.Lock()
	f.state = app.StateDisconnected
	f.mu.Unlock()
	return f.shutdownErr
}

func TestQuitConfirmMessage(t *testing.T) {
	tests := []struct {
		state    app.State
		contains string
	}{
		{app.StateDisconnected, "Are you sure you want to quit My Own VPN?"},
		{app.StateProvisioning, "disconnect WireGuard and clean up cloud resources"},
		{app.StateConnecting, "disconnect WireGuard and clean up cloud resources"},
		{app.StateConnected, "disconnect WireGuard and clean up cloud resources"},
		{app.StateDisconnecting, "currently in progress"},
		{app.StateDeprovisioning, "currently in progress"},
		{app.StateError, "currently in progress"},
	}

	for _, tt := range tests {
		msg := quitConfirmMessage(tt.state)
		if !strings.Contains(msg, tt.contains) {
			t.Errorf("quitConfirmMessage(%v) = %q, want substring %q", tt.state, msg, tt.contains)
		}
	}
}

func TestShutdownCoordinator_CancelledByUser(t *testing.T) {
	ctrl := &fakeShutdownController{state: app.StateConnected}
	var quitCalled atomic.Bool

	coord := newShutdownCoordinator(
		ctrl,
		func(_, _ string) bool { return false },
		func() { quitCalled.Store(true) },
	)

	coord.RequestQuit(true)

	if ctrl.shutdownCalls.Load() != 0 {
		t.Errorf("expected 0 Shutdown calls when user cancels, got %d", ctrl.shutdownCalls.Load())
	}
	if quitCalled.Load() {
		t.Error("expected quitApp not to be called when user cancels")
	}
}

func TestShutdownCoordinator_ConfirmedWhenActive(t *testing.T) {
	ctrl := &fakeShutdownController{state: app.StateConnected}
	var quitCalled atomic.Bool
	var capturedMsg string

	coord := newShutdownCoordinator(
		ctrl,
		func(_, msg string) bool {
			capturedMsg = msg
			return true
		},
		func() { quitCalled.Store(true) },
	)

	coord.RequestQuit(true)

	if !strings.Contains(capturedMsg, "disconnect WireGuard") {
		t.Errorf("expected active VPN warning in confirm message, got %q", capturedMsg)
	}
	if ctrl.shutdownCalls.Load() != 1 {
		t.Errorf("expected 1 Shutdown call, got %d", ctrl.shutdownCalls.Load())
	}
	if !quitCalled.Load() {
		t.Error("expected quitApp to be called after shutdown")
	}
}

func TestShutdownCoordinator_ConfirmedWhenDisconnected(t *testing.T) {
	ctrl := &fakeShutdownController{state: app.StateDisconnected}
	var quitCalled atomic.Bool

	coord := newShutdownCoordinator(
		ctrl,
		func(_, _ string) bool { return true },
		func() { quitCalled.Store(true) },
	)

	coord.RequestQuit(true)

	if ctrl.shutdownCalls.Load() != 0 {
		t.Errorf("expected 0 Shutdown calls when disconnected, got %d", ctrl.shutdownCalls.Load())
	}
	if !quitCalled.Load() {
		t.Error("expected quitApp to be called")
	}
}

func TestShutdownCoordinator_ShutdownNowIdempotent(t *testing.T) {
	ctrl := &fakeShutdownController{
		state: app.StateConnected,
		shutdownHook: func(_ context.Context) error {
			time.Sleep(20 * time.Millisecond)
			return nil
		},
	}
	var quitCalls atomic.Int32

	coord := newShutdownCoordinator(
		ctrl,
		func(_, _ string) bool { return true },
		func() { quitCalls.Add(1) },
	)

	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			coord.ShutdownNow()
		}()
	}
	wg.Wait()

	if ctrl.shutdownCalls.Load() != 1 {
		t.Errorf("expected exactly 1 Shutdown call across concurrent ShutdownNow, got %d", ctrl.shutdownCalls.Load())
	}
	if quitCalls.Load() != 1 {
		t.Errorf("expected exactly 1 quitApp call, got %d", quitCalls.Load())
	}
}

func TestShutdownCoordinator_DeduplicatesConcurrentPrompts(t *testing.T) {
	ctrl := &fakeShutdownController{state: app.StateConnected}
	inPrompt := make(chan struct{})
	releasePrompt := make(chan struct{})
	var promptCalls atomic.Int32

	coord := newShutdownCoordinator(
		ctrl,
		func(_, _ string) bool {
			if promptCalls.Add(1) == 1 {
				close(inPrompt)
				<-releasePrompt
			}
			return false
		},
		func() {},
	)

	done := make(chan struct{})
	go func() {
		defer close(done)
		coord.RequestQuit(true)
	}()

	<-inPrompt
	// Second concurrent RequestQuit should be ignored while the first prompt is open.
	coord.RequestQuit(true)
	close(releasePrompt)
	<-done

	if promptCalls.Load() != 1 {
		t.Errorf("expected 1 confirmation prompt, got %d", promptCalls.Load())
	}
}
