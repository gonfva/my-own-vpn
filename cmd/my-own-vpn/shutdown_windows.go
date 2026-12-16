//go:build windows

package main

import (
	"log"
	"syscall"
)

const (
	ctrlCEvent        = 0
	ctrlBreakEvent    = 1
	ctrlCloseEvent    = 2
	ctrlLogoffEvent   = 5
	ctrlShutdownEvent = 6
)

var (
	kernel32Shutdown          = syscall.NewLazyDLL("kernel32.dll")
	procSetConsoleCtrlHandler = kernel32Shutdown.NewProc("SetConsoleCtrlHandler")
)

// registerShutdownHandlers installs a Windows console control handler so that:
//   - Ctrl+C / Ctrl+Break prompt for confirmation before disconnecting and exiting.
//   - Console close / logoff / shutdown events immediately trigger best-effort
//     WireGuard disconnect and cloud cleanup before Windows terminates the process.
func registerShutdownHandlers(onConfirmQuit, onImmediateShutdown func()) {
	handler := syscall.NewCallback(func(ctrlType uint32) uintptr {
		switch ctrlType {
		case ctrlCEvent, ctrlBreakEvent:
			log.Printf("[shutdown] Received console interrupt (event=%d)", ctrlType)
			go onConfirmQuit()
			return 1
		case ctrlCloseEvent, ctrlLogoffEvent, ctrlShutdownEvent:
			log.Printf("[shutdown] Received console/system close (event=%d) - cleaning up", ctrlType)
			onImmediateShutdown()
			return 1
		default:
			return 0
		}
	})

	if ret, _, err := procSetConsoleCtrlHandler.Call(handler, 1); ret == 0 {
		log.Printf("[shutdown] Warning: SetConsoleCtrlHandler failed: %v", err)
	}
}
