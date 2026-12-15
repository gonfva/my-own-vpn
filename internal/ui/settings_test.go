//go:build cgo

package ui

import (
	"testing"
	"time"

	"fyne.io/fyne/v2/test"
)

// runWithTimeout fails the test if fn does not return in time. Settings code
// that deadlocks on its own mutex would otherwise hang the test binary.
func runWithTimeout(t *testing.T, name string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s did not return: settings window deadlocked", name)
	}
}

func newTestSettingsWindow(t *testing.T, cfg SettingsConfig) *SettingsWindow {
	t.Helper()
	s := NewSettingsWindow()
	s.SetFyneApp(test.NewTempApp(t))
	s.LoadConfig(cfg)
	return s
}

// Regression test: opening Settings froze the Fyne event loop (and the tray
// menu with it) because Select.SetSelected fired onProviderChanged, which
// tried to take s.mu while showOnMain already held it.
func TestSettingsWindow_ShowDoesNotDeadlock(t *testing.T) {
	s := newTestSettingsWindow(t, DefaultSettingsConfig())

	runWithTimeout(t, "first show", s.showOnMain)
	if !s.IsVisible() {
		t.Fatal("expected window to be visible after show")
	}

	runWithTimeout(t, "hide", s.hideOnMain)
	if s.IsVisible() {
		t.Fatal("expected window to be hidden")
	}

	// Showing again reuses the window and reloads the form.
	runWithTimeout(t, "second show", s.showOnMain)
	if !s.IsVisible() {
		t.Fatal("expected window to be visible after second show")
	}
}

func TestSettingsWindow_LoadsLowercaseProviderFromConfigFile(t *testing.T) {
	s := newTestSettingsWindow(t, SettingsConfig{
		Provider:     "hetzner", // as stored in the config file
		Region:       "fsn1",
		InstanceType: "cx32",
	})

	runWithTimeout(t, "show", s.showOnMain)

	if got := s.providerSelect.Selected; got != ProviderHetzner {
		t.Errorf("provider = %q, want %q", got, ProviderHetzner)
	}
	if got := s.regionSelect.Selected; got != "fsn1" {
		t.Errorf("region = %q, want fsn1", got)
	}
	if got := s.instanceTypeSelect.Selected; got != "cx32" {
		t.Errorf("instance type = %q, want cx32", got)
	}
	if !s.awsContainer.Hidden || s.hetznerContainer.Hidden {
		t.Error("expected only the Hetzner credentials section to be visible")
	}
}

func TestSettingsWindow_ProviderChangeUpdatesForm(t *testing.T) {
	s := newTestSettingsWindow(t, DefaultSettingsConfig())
	runWithTimeout(t, "show", s.showOnMain)

	runWithTimeout(t, "provider change", func() {
		s.providerSelect.SetSelected(ProviderHetzner)
	})

	if got := s.regionSelect.Selected; got != "nbg1" {
		t.Errorf("region = %q, want default Hetzner region nbg1", got)
	}
	if s.hetznerContainer.Hidden {
		t.Error("expected Hetzner credentials section to be visible")
	}
}

func TestSettingsWindow_SaveCallsCallbackAndHides(t *testing.T) {
	s := newTestSettingsWindow(t, DefaultSettingsConfig())

	var saved *SettingsConfig
	s.SetOnSave(func(cfg SettingsConfig) { saved = &cfg })

	runWithTimeout(t, "show", s.showOnMain)
	s.awsAccessKeyEntry.SetText("AKIAEXAMPLE")
	s.awsSecretKeyEntry.SetText("secret")
	runWithTimeout(t, "save", s.onSaveClicked)

	if saved == nil {
		t.Fatal("expected onSave callback to be called")
	}
	if saved.Provider != ProviderAWS || saved.AWSAccessKey != "AKIAEXAMPLE" {
		t.Errorf("unexpected saved config: provider=%q accessKey=%q", saved.Provider, saved.AWSAccessKey)
	}
	if s.IsVisible() {
		t.Error("expected window to be hidden after save")
	}
}

func TestSettingsWindow_StoredSecretsAreNotShownAndAreDroppedAfterSave(t *testing.T) {
	cfg := DefaultSettingsConfig()
	cfg.AWSAccessKey = "AKIASTORED"
	cfg.StoredAWSAccessKey = "AKIASTORED"
	cfg.HetznerTokenStored = true
	s := newTestSettingsWindow(t, cfg)

	var saved *SettingsConfig
	s.SetOnSave(func(c SettingsConfig) { saved = &c })

	runWithTimeout(t, "show", s.showOnMain)

	if s.awsAccessKeyEntry.Text != "AKIASTORED" {
		t.Errorf("access key id = %q, want pre-filled AKIASTORED", s.awsAccessKeyEntry.Text)
	}
	if s.awsSecretKeyEntry.Text != "" || s.hetznerTokenEntry.Text != "" {
		t.Error("secret fields must be empty")
	}
	if s.awsSecretKeyEntry.PlaceHolder != storedSecretPlaceholder ||
		s.hetznerTokenEntry.PlaceHolder != storedSecretPlaceholder {
		t.Error("expected placeholders to say a secret is stored")
	}

	// Save without re-entering the secret: allowed, and the callback learns
	// that the stored secret should be kept.
	runWithTimeout(t, "save", s.onSaveClicked)
	if saved == nil {
		t.Fatal("expected save to succeed with a stored secret")
	}
	if !saved.KeepsStoredAWSSecret() {
		t.Error("expected saved config to keep the stored AWS secret")
	}

	// Enter a new secret and save: the window must not keep it afterwards.
	runWithTimeout(t, "show again", s.showOnMain)
	s.awsSecretKeyEntry.SetText("newsecret")
	runWithTimeout(t, "save again", s.onSaveClicked)
	if saved.AWSSecretKey != "newsecret" {
		t.Errorf("callback secret = %q, want newsecret", saved.AWSSecretKey)
	}
	if got := s.GetConfig(); got.AWSSecretKey != "" || got.HetznerToken != "" {
		t.Error("secrets must not be kept in the settings window after save")
	}
}
