package main

import (
	"errors"
	"sync"
	"testing"

	"github.com/gonfva/my-own-vpn/internal/app"
	"github.com/gonfva/my-own-vpn/internal/ui"
)

type recordingPanel struct {
	mu           sync.Mutex
	startedOps   []ui.OperationType
	messages     []string
	succeedCount int
	failErrors   []string
}

func (r *recordingPanel) Start(op ui.OperationType) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.startedOps = append(r.startedOps, op)
}

func (r *recordingPanel) AppendMessage(msg string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.messages = append(r.messages, msg)
}

func (r *recordingPanel) Succeed() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.succeedCount++
}

func (r *recordingPanel) Fail(errMsg string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failErrors = append(r.failErrors, errMsg)
}

func TestProgressBridge_ConnectSuccess(t *testing.T) {
	panel := &recordingPanel{}
	b := newProgressBridge(panel)

	b.StartConnect()
	b.OnStateChange(app.StateProvisioning, "Starting provisioning...")
	b.OnStateChange(app.StateConnecting, "Establishing VPN connection...")
	b.OnStateChange(app.StateConnected, "Connected successfully")

	if len(panel.startedOps) != 1 || panel.startedOps[0] != ui.OperationConnect {
		t.Fatalf("startedOps = %v, want [Connect]", panel.startedOps)
	}
	if len(panel.messages) != 2 {
		t.Errorf("messages = %v, want 2 progress messages", panel.messages)
	}
	if panel.succeedCount != 1 {
		t.Errorf("succeedCount = %d, want 1", panel.succeedCount)
	}
	if len(panel.failErrors) != 0 {
		t.Errorf("failErrors = %v, want empty", panel.failErrors)
	}
}

func TestProgressBridge_ConnectFailureAndCleanupStaysOpen(t *testing.T) {
	panel := &recordingPanel{}
	b := newProgressBridge(panel)

	b.StartConnect()
	b.OnStateChange(app.StateProvisioning, "Starting provisioning...")
	b.OnStateChange(app.StateError, "Failed to provision infrastructure: quota exceeded")
	b.OnError(errors.New("quota exceeded"))
	// Cleanup after error transitions to Disconnected — must NOT auto-close!
	b.OnStateChange(app.StateDisconnected, "Cleanup completed")

	if panel.succeedCount != 0 {
		t.Errorf("succeedCount = %d, want 0 (panel must stay open after error + cleanup)", panel.succeedCount)
	}
	if len(panel.failErrors) != 1 || panel.failErrors[0] != "Failed to provision infrastructure: quota exceeded" {
		t.Errorf("failErrors = %v, want single provisioning error", panel.failErrors)
	}
}

func TestProgressBridge_ConnectFailureOutOfOrderCleanupStillFails(t *testing.T) {
	panel := &recordingPanel{}
	b := newProgressBridge(panel)

	b.StartConnect()
	// Simulate async callback race where cleanup's StateDisconnected runs before StateError
	b.OnStateChange(app.StateDisconnected, "Cleanup completed")
	b.OnStateChange(app.StateError, "Invalid credentials")

	if panel.succeedCount != 0 {
		t.Errorf("succeedCount = %d, want 0", panel.succeedCount)
	}
	if len(panel.failErrors) != 1 || panel.failErrors[0] != "Invalid credentials" {
		t.Errorf("failErrors = %v, want [Invalid credentials]", panel.failErrors)
	}
}

func TestProgressBridge_DisconnectSuccess(t *testing.T) {
	panel := &recordingPanel{}
	b := newProgressBridge(panel)

	b.StartDisconnect()
	b.OnStateChange(app.StateDisconnecting, "Disconnecting...")
	b.OnStateChange(app.StateDeprovisioning, "Cleaning up resources...")
	b.OnStateChange(app.StateDisconnected, "Disconnected")

	if len(panel.startedOps) != 1 || panel.startedOps[0] != ui.OperationDisconnect {
		t.Fatalf("startedOps = %v, want [Disconnect]", panel.startedOps)
	}
	if panel.succeedCount != 1 {
		t.Errorf("succeedCount = %d, want 1", panel.succeedCount)
	}
	if len(panel.failErrors) != 0 {
		t.Errorf("failErrors = %v, want empty", panel.failErrors)
	}
}

func TestProgressBridge_DisconnectFailureStaysOpen(t *testing.T) {
	panel := &recordingPanel{}
	b := newProgressBridge(panel)

	b.StartDisconnect()
	b.OnStateChange(app.StateDisconnecting, "Disconnecting...")
	b.OnStateChange(app.StateDeprovisioning, "Cleaning up resources...")
	b.OnError(errors.New("disconnect completed with errors: deprovision infrastructure: timeout"))
	b.OnStateChange(app.StateDisconnected, "Disconnected")

	if panel.succeedCount != 0 {
		t.Errorf("succeedCount = %d, want 0 (disconnect failure must keep panel open)", panel.succeedCount)
	}
	if len(panel.failErrors) != 1 {
		t.Fatalf("failErrors = %v, want 1 error", panel.failErrors)
	}
}

func TestProgressBridge_ImmediateErrors(t *testing.T) {
	panel := &recordingPanel{}
	b := newProgressBridge(panel)

	b.StartConnect()
	b.OnImmediateError(errors.New("cannot connect: already connected"))

	if panel.succeedCount != 0 {
		t.Errorf("succeedCount = %d, want 0", panel.succeedCount)
	}
	if len(panel.failErrors) != 1 || panel.failErrors[0] != "cannot connect: already connected" {
		t.Errorf("failErrors = %v, want immediate error", panel.failErrors)
	}
}
