//go:build cgo

package ui

import (
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

// ProgressWindow displays a non-console Fyne status/progress panel during
// Connect and Disconnect operations. It streams progress messages in real time,
// automatically hides on success, and remains open with a Close button on error.
//
// Locking rules: p.mu guards only the plain Go fields (fyneApp, window, state,
// needsFocus). Widgets are only created and mutated on the Fyne main thread via
// fyne.Do, and never while p.mu is held.
type ProgressWindow struct {
	mu sync.Mutex

	fyneApp    fyne.App
	window     fyne.Window
	state      progressState
	needsFocus bool

	// Widgets (main thread only)
	headerLabel  *widget.Label
	progressBar  *widget.ProgressBarInfinite
	logLabel     *widget.Label
	logScroll    *container.Scroll
	errorLabel   *widget.Label
	errorSection *fyne.Container
	closeButton  *widget.Button
}

// NewProgressWindow creates a new ProgressWindow instance.
func NewProgressWindow() *ProgressWindow {
	return &ProgressWindow{}
}

// SetFyneApp sets the Fyne application instance used to create the window.
func (p *ProgressWindow) SetFyneApp(fyneApp fyne.App) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fyneApp = fyneApp
}

// Start resets the panel for a new Connect or Disconnect operation and opens
// the progress window. Safe to call from any goroutine.
func (p *ProgressWindow) Start(op OperationType) {
	p.mu.Lock()
	p.state.start(op)
	p.needsFocus = true
	hasApp := p.fyneApp != nil
	p.mu.Unlock()

	if hasApp {
		fyne.Do(p.syncOnMain)
	}
}

// AppendMessage appends a progress message line and updates the panel if open.
// Safe to call from any goroutine.
func (p *ProgressWindow) AppendMessage(msg string) {
	p.mu.Lock()
	added := p.state.appendMessage(msg)
	hasApp := p.fyneApp != nil && p.state.visible
	p.mu.Unlock()

	if added && hasApp {
		fyne.Do(p.syncOnMain)
	}
}

// Succeed marks the active operation as succeeded and automatically closes the
// progress panel. Safe to call from any goroutine.
func (p *ProgressWindow) Succeed() {
	p.mu.Lock()
	p.state.succeed()
	p.needsFocus = false
	hasApp := p.fyneApp != nil
	p.mu.Unlock()

	if hasApp {
		fyne.Do(p.syncOnMain)
	}
}

// Fail marks the active operation as failed, displays the error message, shows
// the Close button, and keeps the panel open (re-showing it if the user hid it
// while the operation was running). Safe to call from any goroutine.
func (p *ProgressWindow) Fail(errMsg string) {
	p.mu.Lock()
	p.state.fail(errMsg)
	p.needsFocus = true
	hasApp := p.fyneApp != nil
	p.mu.Unlock()

	if hasApp {
		fyne.Do(p.syncOnMain)
	}
}

// Hide hides the progress window. Safe to call from any goroutine.
func (p *ProgressWindow) Hide() {
	p.mu.Lock()
	p.state.hide()
	p.needsFocus = false
	hasApp := p.fyneApp != nil
	p.mu.Unlock()

	if hasApp {
		fyne.Do(p.syncOnMain)
	}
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

// hideOnMain hides the window from the Fyne main thread (used by Close button
// and window close intercept).
func (p *ProgressWindow) hideOnMain() {
	p.mu.Lock()
	p.state.hide()
	p.needsFocus = false
	w := p.window
	p.mu.Unlock()

	if p.progressBar != nil {
		p.progressBar.Stop()
	}
	if w != nil {
		w.Hide()
	}
}

// syncOnMain reconciles the Fyne widgets and window visibility with the latest
// state snapshot. It must run on the Fyne main thread without p.mu held.
func (p *ProgressWindow) syncOnMain() {
	p.mu.Lock()
	fyneApp := p.fyneApp
	w := p.window
	op := p.state.operation
	status := p.state.status
	logText := p.state.formattedMessages()
	errMsg := p.state.errorMessage
	visible := p.state.visible
	focus := p.needsFocus
	p.needsFocus = false
	p.mu.Unlock()

	if fyneApp == nil {
		return
	}

	if !visible {
		if p.progressBar != nil {
			p.progressBar.Stop()
		}
		if w != nil {
			w.Hide()
		}
		return
	}

	if w == nil {
		w = p.createWindow(fyneApp)
		p.mu.Lock()
		p.window = w
		p.mu.Unlock()
	}

	w.SetTitle(op.WindowTitle())

	p.logLabel.SetText(logText)
	p.logScroll.ScrollToBottom()

	switch status {
	case ProgressFailed:
		p.headerLabel.SetText(op.FailedHeader())
		p.headerLabel.Importance = widget.DangerImportance
		p.headerLabel.Refresh()

		p.progressBar.Stop()
		p.progressBar.Hide()

		if errMsg != "" {
			p.errorLabel.SetText(errMsg)
		} else {
			p.errorLabel.SetText("An unknown error occurred.")
		}
		p.errorSection.Show()
		p.closeButton.Show()

	default:
		p.headerLabel.SetText(op.RunningHeader())
		p.headerLabel.Importance = widget.MediumImportance
		p.headerLabel.Refresh()

		p.errorSection.Hide()
		p.closeButton.Hide()

		p.progressBar.Show()
		p.progressBar.Start()
	}

	w.Show()
	if focus {
		w.RequestFocus()
	}
}

// createWindow creates the progress window and all its widgets.
// It must run on the Fyne main thread without p.mu held.
func (p *ProgressWindow) createWindow(fyneApp fyne.App) fyne.Window {
	w := fyneApp.NewWindow("My Own VPN - Progress")
	w.Resize(fyne.NewSize(520, 340))
	w.CenterOnScreen()

	// Hide instead of destroying so repeated Connect/Disconnect cycles reuse
	// the window safely without crashing.
	w.SetCloseIntercept(p.hideOnMain)

	p.headerLabel = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	p.progressBar = widget.NewProgressBarInfinite()

	topSection := container.NewVBox(
		p.headerLabel,
		p.progressBar,
		widget.NewSeparator(),
	)

	p.logLabel = widget.NewLabel("")
	p.logLabel.Wrapping = fyne.TextWrapWord
	p.logScroll = container.NewVScroll(p.logLabel)

	p.errorLabel = widget.NewLabel("")
	p.errorLabel.Wrapping = fyne.TextWrapWord
	p.errorLabel.Importance = widget.DangerImportance
	p.errorSection = container.NewVBox(
		widget.NewSeparator(),
		widget.NewLabelWithStyle("Error", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		p.errorLabel,
	)
	p.errorSection.Hide()

	p.closeButton = widget.NewButton("Close", func() {
		p.hideOnMain()
	})
	p.closeButton.Importance = widget.HighImportance
	p.closeButton.Hide()

	buttonBar := container.NewHBox(
		layout.NewSpacer(),
		p.closeButton,
	)

	bottomSection := container.NewVBox(
		p.errorSection,
		buttonBar,
	)

	content := container.NewBorder(
		topSection,
		bottomSection,
		nil,
		nil,
		p.logScroll,
	)

	w.SetContent(container.NewPadded(content))
	return w
}
