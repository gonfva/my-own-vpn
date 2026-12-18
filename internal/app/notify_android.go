//go:build android

package app

// Notifier provides no-op notification stubs on Android, where notifications
// are managed natively by MyOwnVpnService's Foreground Service notification.
type Notifier struct{}

// NewNotifier creates a new Notifier instance.
func NewNotifier() *Notifier {
	return &Notifier{}
}

// ShowIdleWarning is a no-op on Android.
func (n *Notifier) ShowIdleWarning(_ int) error {
	return nil
}

// ShowDisconnected is a no-op on Android.
func (n *Notifier) ShowDisconnected(_ string) error {
	return nil
}

// ShowConnected is a no-op on Android.
func (n *Notifier) ShowConnected(_ string) error {
	return nil
}

// ShowError is a no-op on Android.
func (n *Notifier) ShowError(_ string) error {
	return nil
}
