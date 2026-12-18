//go:build !linux && !android

package mobile

import "errors"

// embeddedWGDevice stub for non-Linux/Android platforms (e.g., macOS/Windows host builds).
type embeddedWGDevice struct{}

func newEmbeddedWGDevice() *embeddedWGDevice { return &embeddedWGDevice{} }

func (w *embeddedWGDevice) Up(_ int, _, _, _ string, _ []string) error {
	return errors.New("embedded wireguard-go TUN is only supported on Android/Linux")
}

func (w *embeddedWGDevice) Down() {}

func (w *embeddedWGDevice) IsUp() bool { return false }

func (w *embeddedWGDevice) Stats() (uint64, uint64) { return 0, 0 }
