//go:build !windows && cgo

package ui

import (
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

// Confirm displays a modal confirmation dialog using Fyne and blocks until the
// user chooses Quit or Cancel. Safe to call from any non-UI goroutine.
func (t *TrayApp) Confirm(title, message string) bool {
	t.mu.RLock()
	app := t.fyneApp
	t.mu.RUnlock()

	if app == nil {
		return true
	}

	result := make(chan bool, 1)
	var once sync.Once
	respond := func(v bool) {
		once.Do(func() {
			result <- v
		})
	}

	fyne.Do(func() {
		win := app.NewWindow(title)
		win.SetFixedSize(true)
		win.CenterOnScreen()

		label := widget.NewLabel(message)
		label.Wrapping = fyne.TextWrapWord

		cancelBtn := widget.NewButton("Cancel", func() {
			respond(false)
			win.Close()
		})
		confirmBtn := widget.NewButton("Quit", func() {
			respond(true)
			win.Close()
		})
		confirmBtn.Importance = widget.DangerImportance

		buttons := container.NewHBox(layout.NewSpacer(), cancelBtn, confirmBtn)
		content := container.NewVBox(label, layout.NewSpacer(), buttons)

		win.SetContent(container.NewPadded(content))
		win.Resize(fyne.NewSize(380, 150))
		win.SetOnClosed(func() {
			respond(false)
		})
		win.Show()
		win.RequestFocus()
	})

	return <-result
}
