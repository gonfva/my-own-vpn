//go:build !windows

package elevate

// Ensure is a no-op outside Windows: the macOS client runs its WireGuard
// commands through sudo instead.
func Ensure() (exit bool, err error) {
	return false, nil
}
