//go:build windows

package elevate

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// Ensure checks whether the current process is elevated. If it is, Ensure
// returns (false, nil) and the caller carries on. Otherwise it relaunches the
// executable with the same arguments through a UAC prompt and returns
// exit=true: the caller must then exit, because the elevated copy takes over
// (or, if err is not nil, because the app cannot work without elevation).
func Ensure() (exit bool, err error) {
	if windows.GetCurrentProcessToken().IsElevated() {
		return false, nil
	}

	if err := relaunchElevated(); err != nil {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			err = ErrDeclined
		}
		showError(requiredMessage)
		return true, err
	}
	return true, nil
}

// relaunchElevated starts this executable again with the "runas" verb, which
// shows the UAC prompt. It returns once the prompt is answered.
func relaunchElevated() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("failed to find executable: %w", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		cwd = ""
	}

	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	args, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(os.Args[1:]))
	if err != nil {
		return err
	}
	var dir *uint16
	if cwd != "" {
		if dir, err = windows.UTF16PtrFromString(cwd); err != nil {
			return err
		}
	}

	return windows.ShellExecute(0, verb, file, args, dir, windows.SW_SHOWNORMAL)
}

// showError shows a message box; the app is built with -H windowsgui, so
// there is no console to print to.
func showError(message string) {
	text, err := windows.UTF16PtrFromString(message)
	if err != nil {
		return
	}
	caption, err := windows.UTF16PtrFromString("My Own VPN")
	if err != nil {
		return
	}
	_, _ = windows.MessageBox(0, text, caption, windows.MB_OK|windows.MB_ICONERROR)
}
