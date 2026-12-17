//go:build cgo

package ui

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"
)

func newTestProgressWindow(t *testing.T) *ProgressWindow {
	t.Helper()
	p := NewProgressWindow()
	p.SetFyneApp(test.NewTempApp(t))
	return p
}

func TestProgressWindow_ConnectSuccessAutoCloses(t *testing.T) {
	p := newTestProgressWindow(t)

	p.mu.Lock()
	p.state.start(OperationConnect)
	p.needsFocus = true
	p.mu.Unlock()
	runWithTimeout(t, "start connect", p.syncOnMain)

	if !p.IsVisible() {
		t.Fatal("expected progress window to be visible after Start")
	}
	if p.Status() != ProgressRunning {
		t.Fatalf("status = %v, want ProgressRunning", p.Status())
	}
	if p.headerLabel.Text != OperationConnect.RunningHeader() {
		t.Errorf("header = %q, want %q", p.headerLabel.Text, OperationConnect.RunningHeader())
	}
	if !p.errorSection.Hidden {
		t.Error("expected error section to be hidden while running")
	}
	if !p.closeButton.Hidden {
		t.Error("expected close button to be hidden while running")
	}

	// Stream progress messages
	p.mu.Lock()
	p.state.appendMessage("[controller] Validating credentials...")
	p.state.appendMessage("[aws] Step 1/5: Creating networking infrastructure...")
	p.mu.Unlock()
	runWithTimeout(t, "append messages", p.syncOnMain)

	if !strings.Contains(p.logLabel.Text, "Creating networking infrastructure...") {
		t.Errorf("log label text = %q, expected appended message", p.logLabel.Text)
	}

	// Complete successfully -> automatically closes
	p.mu.Lock()
	p.state.succeed()
	p.mu.Unlock()
	runWithTimeout(t, "succeed connect", p.syncOnMain)

	if p.IsVisible() {
		t.Error("expected progress window to auto-close on success")
	}
	if p.Status() != ProgressSucceeded {
		t.Errorf("status = %v, want ProgressSucceeded", p.Status())
	}
}

func TestProgressWindow_ConnectFailureStaysOpenWithCloseButton(t *testing.T) {
	p := newTestProgressWindow(t)

	p.mu.Lock()
	p.state.start(OperationConnect)
	p.state.appendMessage("[controller] Validating AWS credentials...")
	p.mu.Unlock()
	runWithTimeout(t, "start connect", p.syncOnMain)

	p.mu.Lock()
	p.state.fail("Invalid credentials: access denied")
	p.needsFocus = true
	p.mu.Unlock()
	runWithTimeout(t, "fail connect", p.syncOnMain)

	if !p.IsVisible() {
		t.Fatal("expected progress window to stay visible on failure")
	}
	if p.Status() != ProgressFailed {
		t.Fatalf("status = %v, want ProgressFailed", p.Status())
	}
	if p.headerLabel.Text != OperationConnect.FailedHeader() {
		t.Errorf("header = %q, want %q", p.headerLabel.Text, OperationConnect.FailedHeader())
	}
	if p.errorSection.Hidden {
		t.Error("expected error section to be visible on failure")
	}
	if p.errorLabel.Text != "Invalid credentials: access denied" {
		t.Errorf("errorLabel = %q, want %q", p.errorLabel.Text, "Invalid credentials: access denied")
	}
	if p.closeButton.Hidden {
		t.Error("expected close button to be visible on failure")
	}
	if !strings.Contains(p.logLabel.Text, "Validating AWS credentials...") {
		t.Errorf("expected previous log messages to remain visible, got %q", p.logLabel.Text)
	}

	// Dismissing via Close button hides the panel
	runWithTimeout(t, "close button", p.hideOnMain)
	if p.IsVisible() {
		t.Error("expected progress window to hide after Close button")
	}
}

func TestProgressWindow_DisconnectAndRepeatedCycles(t *testing.T) {
	p := newTestProgressWindow(t)

	// Cycle 1: Disconnect succeeds
	p.mu.Lock()
	p.state.start(OperationDisconnect)
	p.state.appendMessage("[controller] Disconnecting WireGuard tunnel...")
	p.mu.Unlock()
	runWithTimeout(t, "start disconnect", p.syncOnMain)

	if p.headerLabel.Text != OperationDisconnect.RunningHeader() {
		t.Errorf("header = %q, want %q", p.headerLabel.Text, OperationDisconnect.RunningHeader())
	}
	firstWindow := p.window

	p.mu.Lock()
	p.state.succeed()
	p.mu.Unlock()
	runWithTimeout(t, "succeed disconnect", p.syncOnMain)

	if p.IsVisible() {
		t.Error("expected panel to auto-close on disconnect success")
	}

	// Cycle 2: Disconnect fails -> reuses same window and clears old logs
	p.mu.Lock()
	p.state.start(OperationDisconnect)
	p.state.appendMessage("[aws] Step 1/3: Terminating EC2 instance...")
	p.mu.Unlock()
	runWithTimeout(t, "second disconnect", p.syncOnMain)

	if p.window != firstWindow {
		t.Error("expected progress window instance to be reused across cycles")
	}
	if strings.Contains(p.logLabel.Text, "Disconnecting WireGuard tunnel...") {
		t.Error("expected old messages to be cleared on new operation start")
	}

	p.mu.Lock()
	p.state.fail("disconnect completed with errors: deprovision failed")
	p.mu.Unlock()
	runWithTimeout(t, "fail disconnect", p.syncOnMain)

	if !p.IsVisible() {
		t.Error("expected panel to stay visible on disconnect failure")
	}
	if p.headerLabel.Text != OperationDisconnect.FailedHeader() {
		t.Errorf("header = %q, want %q", p.headerLabel.Text, OperationDisconnect.FailedHeader())
	}
	if p.closeButton.Hidden {
		t.Error("expected close button to be visible on disconnect failure")
	}
}

func TestProgressWindow_ManualCloseMidOperationReopensOnFail(t *testing.T) {
	p := newTestProgressWindow(t)

	p.mu.Lock()
	p.state.start(OperationConnect)
	p.state.appendMessage("Step 1")
	p.mu.Unlock()
	runWithTimeout(t, "start", p.syncOnMain)

	// User manually closes window while connect is still running
	runWithTimeout(t, "manual hide", p.hideOnMain)
	if p.IsVisible() {
		t.Fatal("expected window to be hidden after manual close")
	}

	// More progress messages still buffer while hidden
	p.mu.Lock()
	p.state.appendMessage("Step 2 while hidden")
	p.mu.Unlock()

	// Operation fails -> panel reopens with all buffered messages and error
	p.mu.Lock()
	p.state.fail("provision timeout")
	p.needsFocus = true
	p.mu.Unlock()
	runWithTimeout(t, "reopen on fail", p.syncOnMain)

	if !p.IsVisible() {
		t.Fatal("expected window to reopen on failure")
	}
	if !strings.Contains(p.logLabel.Text, "Step 2 while hidden") {
		t.Errorf("expected messages buffered while hidden to be displayed, got %q", p.logLabel.Text)
	}
	if p.errorLabel.Text != "provision timeout" {
		t.Errorf("errorLabel = %q, want %q", p.errorLabel.Text, "provision timeout")
	}
}

func TestProgressWindow_WithoutFyneAppDoesNotPanic(t *testing.T) {
	p := NewProgressWindow()

	p.Start(OperationConnect)
	p.AppendMessage("step 1")
	if len(p.Messages()) != 1 {
		t.Fatalf("len(Messages()) = %d, want 1", len(p.Messages()))
	}
	p.Fail("boom")
	if p.ErrorMessage() != "boom" {
		t.Errorf("ErrorMessage() = %q, want %q", p.ErrorMessage(), "boom")
	}
	p.Hide()
	if p.IsVisible() {
		t.Error("expected hidden after Hide()")
	}
	p.Succeed()
	if p.Status() != ProgressSucceeded {
		t.Errorf("Status() = %v, want ProgressSucceeded", p.Status())
	}
}
