//go:build !cgo

package ui

import (
	"sync"

	"fyne.io/fyne/v2"
)

// ProgressWindow manages the progress/status panel (stub for non-CGO builds).
type ProgressWindow struct {
	mu    sync.Mutex
	state progressState
}

// NewProgressWindow creates a new ProgressWindow instance.
func NewProgressWindow() *ProgressWindow {
	return &ProgressWindow{}
}

// SetFyneApp sets the Fyne application instance (stub - no-op without CGO).
func (p *ProgressWindow) SetFyneApp(_ fyne.App) {
	// No-op in stub implementation
}

// Start resets the panel for a new operation and marks it visible.
func (p *ProgressWindow) Start(op OperationType) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state.start(op)
}

// AppendMessage appends a progress message line if an operation is active.
func (p *ProgressWindow) AppendMessage(msg string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state.appendMessage(msg)
}

// Succeed marks the active operation as succeeded and hides the panel.
func (p *ProgressWindow) Succeed() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state.succeed()
}

// Fail marks the active operation as failed and keeps the panel visible.
func (p *ProgressWindow) Fail(errMsg string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state.fail(errMsg)
}

// Hide hides the progress window.
func (p *ProgressWindow) Hide() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state.hide()
}

// IsVisible returns whether the progress window is currently visible.
func (p *ProgressWindow) IsVisible() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state.visible
}

// Status returns the current progress lifecycle status.
func (p *ProgressWindow) Status() ProgressStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state.status
}

// Messages returns a snapshot copy of the buffered progress messages.
func (p *ProgressWindow) Messages() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state.snapshotMessages()
}

// ErrorMessage returns the last failure message, or empty string if none.
func (p *ProgressWindow) ErrorMessage() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state.errorMessage
}
