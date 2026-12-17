package main

import (
	"sync"

	"github.com/gonfva/my-own-vpn/internal/app"
	"github.com/gonfva/my-own-vpn/internal/ui"
)

// progressPanel is the subset of *ui.ProgressWindow used by progressBridge.
type progressPanel interface {
	Start(op ui.OperationType)
	AppendMessage(msg string)
	Succeed()
	Fail(errMsg string)
}

// progressBridge translates controller lifecycle events into ProgressWindow
// updates, ensuring the panel auto-closes only on a clean Connect or Disconnect
// and stays open whenever an operation fails (including after error cleanup).
type progressBridge struct {
	mu          sync.Mutex
	panel       progressPanel
	activeOp    ui.OperationType
	hasActiveOp bool
	opFailed    bool
}

func newProgressBridge(panel progressPanel) *progressBridge {
	return &progressBridge{panel: panel}
}

// StartConnect opens the progress panel for a Connect operation.
func (b *progressBridge) StartConnect() {
	b.mu.Lock()
	b.activeOp = ui.OperationConnect
	b.hasActiveOp = true
	b.opFailed = false
	panel := b.panel
	b.mu.Unlock()

	if panel != nil {
		panel.Start(ui.OperationConnect)
	}
}

// StartDisconnect opens the progress panel for a Disconnect operation.
func (b *progressBridge) StartDisconnect() {
	b.mu.Lock()
	b.activeOp = ui.OperationDisconnect
	b.hasActiveOp = true
	b.opFailed = false
	panel := b.panel
	b.mu.Unlock()

	if panel != nil {
		panel.Start(ui.OperationDisconnect)
	}
}

// OnImmediateError handles a synchronous error returned by controller.Connect
// or controller.Disconnect.
func (b *progressBridge) OnImmediateError(err error) {
	if err == nil {
		return
	}
	b.mu.Lock()
	b.opFailed = true
	b.hasActiveOp = false
	panel := b.panel
	b.mu.Unlock()

	if panel != nil {
		panel.Fail(err.Error())
	}
}

// OnStateChange handles controller state transitions for the progress panel.
func (b *progressBridge) OnStateChange(state app.State, message string) {
	b.mu.Lock()
	panel := b.panel
	if panel == nil {
		b.mu.Unlock()
		return
	}

	var action func()
	switch state {
	case app.StateProvisioning, app.StateConnecting, app.StateDisconnecting, app.StateDeprovisioning:
		if message != "" {
			action = func() { panel.AppendMessage(message) }
		}

	case app.StateConnected:
		if b.hasActiveOp && b.activeOp == ui.OperationConnect && !b.opFailed {
			b.hasActiveOp = false
			action = panel.Succeed
		}

	case app.StateError:
		b.opFailed = true
		errMsg := message
		if errMsg == "" {
			errMsg = "Operation failed"
		}
		action = func() { panel.Fail(errMsg) }

	case app.StateDisconnected:
		if b.hasActiveOp && b.activeOp == ui.OperationDisconnect {
			failed := b.opFailed
			b.hasActiveOp = false
			if !failed {
				action = panel.Succeed
			}
		} else if b.hasActiveOp && b.activeOp == ui.OperationConnect {
			// Cleanup finished after a failed/cancelled Connect; keep panel open.
			b.hasActiveOp = false
			if message != "" {
				action = func() { panel.AppendMessage(message) }
			}
		}
	}
	b.mu.Unlock()

	if action != nil {
		action()
	}
}

// OnError handles asynchronous controller errors (including WireGuard or
// deprovisioning failures during Disconnect).
func (b *progressBridge) OnError(err error) {
	if err == nil {
		return
	}
	b.mu.Lock()
	panel := b.panel
	shouldFail := panel != nil && b.hasActiveOp && !b.opFailed
	if b.hasActiveOp {
		b.opFailed = true
	}
	b.mu.Unlock()

	if shouldFail {
		panel.Fail(err.Error())
	}
}
