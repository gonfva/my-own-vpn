//go:build windows && cgo

package ui

import (
	"syscall"
	"unsafe"
)

var procMessageBoxW = user32.NewProc("MessageBoxW")

const (
	mbYesNo         = 0x00000004
	mbIconQuestion  = 0x00000020
	mbDefButton2    = 0x00000100
	mbTopmost       = 0x00040000
	mbSetForeground = 0x00010000
	idYes           = 6
)

// Confirm displays a native Windows Yes/No confirmation dialog and returns true
// only if the user selects Yes.
func (t *TrayApp) Confirm(title, message string) bool {
	titlePtr, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return true
	}
	msgPtr, err := syscall.UTF16PtrFromString(message)
	if err != nil {
		return true
	}

	flags := uintptr(mbYesNo | mbIconQuestion | mbDefButton2 | mbTopmost | mbSetForeground)
	ret, _, _ := procMessageBoxW.Call(
		0,
		uintptr(unsafe.Pointer(msgPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		flags,
	)
	return ret == idYes
}
