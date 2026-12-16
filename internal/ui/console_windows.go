//go:build windows && cgo

package ui

import (
	"os"
	"sync"
	"syscall"
	"unsafe"
)

var (
	kernel32            = syscall.NewLazyDLL("kernel32.dll")
	procAllocConsole    = kernel32.NewProc("AllocConsole")
	procGetConsole      = kernel32.NewProc("GetConsoleWindow")
	procSetStdHandle    = kernel32.NewProc("SetStdHandle")
	procSetConsoleTitle = kernel32.NewProc("SetConsoleTitleW")

	user32              = syscall.NewLazyDLL("user32.dll")
	procShowWindow      = user32.NewProc("ShowWindow")
	procIsWindowVisible = user32.NewProc("IsWindowVisible")
	procGetSystemMenu   = user32.NewProc("GetSystemMenu")
	procDeleteMenu      = user32.NewProc("DeleteMenu")
)

const (
	stdOutputHandle = ^uintptr(0) - 10 + 1 // STD_OUTPUT_HANDLE = -11
	stdErrorHandle  = ^uintptr(0) - 11 + 1 // STD_ERROR_HANDLE = -12

	swHide      = 0
	swShow      = 5
	scClose     = 0xF060
	mfByCommand = 0x00000000

	consoleWindowTitle = "My Own VPN - Console (use tray menu to hide or quit)"
)

// windowsConsoleController implements ConsoleController for Windows.
type windowsConsoleController struct {
	mu      sync.Mutex
	visible bool
}

func newConsoleController() ConsoleController {
	return &windowsConsoleController{
		visible: false,
	}
}

// ProtectConsole disables the Close (X) button on an already-attached console
// window and syncs initial visibility (e.g., when launched as a console build).
func (c *windowsConsoleController) ProtectConsole() {
	c.mu.Lock()
	defer c.mu.Unlock()

	hwnd, _, _ := procGetConsole.Call()
	if hwnd == 0 {
		return
	}

	protectConsoleWindow(hwnd)
	vis, _, _ := procIsWindowVisible.Call(hwnd)
	c.visible = vis != 0
}

// ShowConsole shows the console window, allocating one and redirecting
// stdout/stderr if no console is attached yet.
func (c *windowsConsoleController) ShowConsole() bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.visible {
		return true
	}

	hwnd, _, _ := procGetConsole.Call()
	if hwnd == 0 {
		// Allocate a new console
		ret, _, _ := procAllocConsole.Call()
		if ret == 0 {
			return false
		}
		hwnd, _, _ = procGetConsole.Call()
		if hwnd == 0 {
			return false
		}

		// Redirect stdout and stderr to the newly allocated console
		if err := c.redirectStdHandles(); err != nil {
			return false
		}
	}

	protectConsoleWindow(hwnd)
	_, _, _ = procShowWindow.Call(hwnd, swShow)

	c.visible = true
	return true
}

// HideConsole hides the console window without destroying it, preserving log
// output and keeping stdout/stderr handles valid.
func (c *windowsConsoleController) HideConsole() bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.visible {
		return true
	}

	hwnd, _, _ := procGetConsole.Call()
	if hwnd != 0 {
		_, _, _ = procShowWindow.Call(hwnd, swHide)
	}

	c.visible = false
	return true
}

// IsConsoleVisible returns whether the console is currently visible.
func (c *windowsConsoleController) IsConsoleVisible() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.visible
}

// ToggleConsole toggles console visibility.
func (c *windowsConsoleController) ToggleConsole() bool {
	c.mu.Lock()
	visible := c.visible
	c.mu.Unlock()

	if visible {
		c.HideConsole()
		return false
	}
	c.ShowConsole()
	return true
}

// protectConsoleWindow disables the console's Close (X) button and sets a clear
// window title so closing the console cannot abruptly kill the process without
// disconnecting WireGuard and cleaning up cloud resources.
func protectConsoleWindow(hwnd uintptr) {
	if hMenu, _, _ := procGetSystemMenu.Call(hwnd, 0); hMenu != 0 {
		_, _, _ = procDeleteMenu.Call(hMenu, scClose, mfByCommand)
	}
	if titlePtr, err := syscall.UTF16PtrFromString(consoleWindowTitle); err == nil {
		_, _, _ = procSetConsoleTitle.Call(uintptr(unsafe.Pointer(titlePtr)))
	}
}

// redirectStdHandles redirects os.Stdout and os.Stderr to the console.
func (c *windowsConsoleController) redirectStdHandles() error {
	// Open CONOUT$ for writing
	conout, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0)
	if err != nil {
		return err
	}

	// Set the standard handles
	handle := conout.Fd()
	_, _, _ = procSetStdHandle.Call(stdOutputHandle, handle)
	_, _, _ = procSetStdHandle.Call(stdErrorHandle, handle)

	// Replace os.Stdout and os.Stderr
	os.Stdout = conout
	os.Stderr = conout

	return nil
}
