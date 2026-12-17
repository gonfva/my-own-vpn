//go:build cgo

package ui

import (
	"strconv"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
	"github.com/gonfva/my-own-vpn/internal/credentials"
)

// Placeholders for the secret fields. Stored secrets are never put back into
// the form (a password entry can be revealed); the placeholder says one is
// stored, and a blank field on Save keeps it.
//
//nolint:gosec // G101: UI placeholder text (AWS's documented example key), not credentials
const (
	awsSecretPlaceholder    = "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
	hetznerTokenPlaceholder = "Enter your Hetzner API token"
	storedSecretPlaceholder = "Stored. Leave blank to keep it"
)

// SettingsWindow manages the settings window UI
type SettingsWindow struct {
	mu sync.Mutex

	fyneApp fyne.App
	window  fyne.Window
	visible bool

	// Callbacks
	onSave    func(config SettingsConfig)
	onStarted func(fyne.App) // Callback to be executed when the app has started

	// Provider selection
	providerSelect *widget.Select

	// Region and instance type
	regionSelect       *widget.Select
	instanceTypeSelect *widget.Select

	// AWS credential fields
	awsProfileSelect  *widget.Select
	awsProfileLoadBtn *widget.Button
	awsAccessKeyEntry *widget.Entry
	awsSecretKeyEntry *widget.Entry
	awsContainer      *fyne.Container

	// Hetzner credential fields
	hetznerTokenEntry *widget.Entry
	hetznerContainer  *fyne.Container

	// Preferences
	idleTimeoutCheck *widget.Check
	idleTimeoutEntry *widget.Entry

	// Current config and available AWS profiles (guarded by mu)
	currentConfig SettingsConfig
	awsProfiles   []credentials.AWSProfile
}

// NewSettingsWindow creates a new SettingsWindow instance
func NewSettingsWindow() *SettingsWindow {
	s := &SettingsWindow{
		currentConfig: SettingsConfig{
			Provider:           ProviderAWS,
			Region:             "us-east-1",
			InstanceType:       "t3.micro",
			IdleTimeoutMinutes: 30,
		},
	}
	return s
}

// SetFyneApp sets the Fyne application instance
func (s *SettingsWindow) SetFyneApp(fyneApp fyne.App) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fyneApp = fyneApp
}

// GetFyneApp returns the Fyne application instance, creating one if needed
func (s *SettingsWindow) GetFyneApp() fyne.App {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fyneApp == nil {
		s.fyneApp = app.New()
	}
	return s.fyneApp
}

// SetOnStarted registers a callback to be called right after the Fyne app is
// created and before its event loop starts. System tray menus must be
// registered before fyneApp.Run() so Fyne invokes trayStart() when the loop
// starts (especially on macOS, where trayStart creates the menu bar item).
func (s *SettingsWindow) SetOnStarted(callback func(fyne.App)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onStarted = callback
}

// Locking rules: s.mu guards the plain fields (fyneApp, window, visible,
// onSave, onStarted, currentConfig). Widgets are only touched on the Fyne
// main thread, and never while s.mu is held: widget setters such as
// Select.SetSelected and Check.SetChecked call their OnChanged callbacks
// synchronously, so holding s.mu there would deadlock the Fyne event loop
// (and with it the system tray menu) as soon as a callback takes the lock.

// Show displays the settings window.
// This method is safe to call from any goroutine - it schedules UI operations
// on the main Fyne thread to avoid thread safety issues.
func (s *SettingsWindow) Show() {
	fyne.Do(s.showOnMain)
}

// showOnMain creates (if needed), populates and shows the window.
// It must run on the Fyne main thread.
func (s *SettingsWindow) showOnMain() {
	s.mu.Lock()
	fyneApp := s.fyneApp
	cfg := s.currentConfig
	profiles := append([]credentials.AWSProfile(nil), s.awsProfiles...)
	w := s.window
	s.mu.Unlock()

	if fyneApp == nil {
		// This shouldn't happen if RunFyneLoop was called, but handle it gracefully
		return
	}

	if w == nil {
		w = s.createWindow(fyneApp)
		s.mu.Lock()
		s.window = w
		s.mu.Unlock()
	}

	s.refreshAWSProfilesUI(profiles)
	s.loadConfigToForm(cfg)
	w.Show()
	w.RequestFocus()

	s.mu.Lock()
	s.visible = true
	s.mu.Unlock()
}

// Hide hides the settings window.
// This method is safe to call from any goroutine.
func (s *SettingsWindow) Hide() {
	fyne.Do(s.hideOnMain)
}

// hideOnMain hides the window. It must run on the Fyne main thread.
func (s *SettingsWindow) hideOnMain() {
	s.mu.Lock()
	w := s.window
	s.visible = false
	s.mu.Unlock()

	if w != nil {
		w.Hide()
	}
}

// SetOnSave sets the callback function called when settings are saved
func (s *SettingsWindow) SetOnSave(callback func(config SettingsConfig)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onSave = callback
}

// LoadConfig loads configuration into the settings window
func (s *SettingsWindow) LoadConfig(config SettingsConfig) {
	s.mu.Lock()
	s.currentConfig = config
	w := s.window
	s.mu.Unlock()

	if w != nil {
		fyne.Do(func() { s.loadConfigToForm(config) })
	}
}

// SetAWSProfiles updates the AWS profiles available to import in the settings
// window. Safe to call from any goroutine.
func (s *SettingsWindow) SetAWSProfiles(profiles []credentials.AWSProfile) {
	copied := append([]credentials.AWSProfile(nil), profiles...)
	s.mu.Lock()
	s.awsProfiles = copied
	w := s.window
	s.mu.Unlock()

	if w != nil {
		fyne.Do(func() { s.refreshAWSProfilesUI(copied) })
	}
}

// GetConfig returns the current configuration
func (s *SettingsWindow) GetConfig() SettingsConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.currentConfig
}

// IsVisible returns whether the settings window is currently visible
func (s *SettingsWindow) IsVisible() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.visible
}

// createWindow creates the settings window and all its widgets.
// It must run on the Fyne main thread without s.mu held.
func (s *SettingsWindow) createWindow(fyneApp fyne.App) fyne.Window {
	w := fyneApp.NewWindow("My Own VPN - Settings")
	w.Resize(fyne.NewSize(540, 500))
	w.SetFixedSize(true)
	w.CenterOnScreen()

	// Set close handler to hide instead of destroying
	w.SetCloseIntercept(s.hideOnMain)

	// Create all sections
	providerSection := s.createProviderSection()
	awsSection := s.createAWSCredentialsSection()
	hetznerSection := s.createHetznerCredentialsSection()
	prefsSection := s.createPreferencesSection()
	buttons := s.createButtons()

	// Main content container
	content := container.NewVBox(
		providerSection,
		widget.NewSeparator(),
		awsSection,
		hetznerSection,
		widget.NewSeparator(),
		prefsSection,
		widget.NewSeparator(),
		buttons,
	)

	// Wrap in padding
	paddedContent := container.NewPadded(content)
	w.SetContent(paddedContent)

	// Wire the provider callback only now that every widget it touches exists.
	s.providerSelect.OnChanged = s.onProviderChanged

	return w
}

// createProviderSection creates the provider selection section
func (s *SettingsWindow) createProviderSection() *fyne.Container {
	providerLabel := widget.NewLabel("Cloud Provider")
	// OnChanged is wired in createWindow; values are set by loadConfigToForm.
	s.providerSelect = widget.NewSelect([]string{ProviderAWS, ProviderHetzner}, nil)

	regionLabel := widget.NewLabel("Region")
	s.regionSelect = widget.NewSelect(AWSRegionOptions(), nil)

	instanceLabel := widget.NewLabel("Instance Type")
	s.instanceTypeSelect = widget.NewSelect(AWSInstanceTypes, nil)

	return container.NewVBox(
		widget.NewLabelWithStyle("Provider Configuration", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		container.New(layout.NewFormLayout(),
			providerLabel, s.providerSelect,
			regionLabel, s.regionSelect,
			instanceLabel, s.instanceTypeSelect,
		),
	)
}

// createAWSCredentialsSection creates the AWS credentials section
func (s *SettingsWindow) createAWSCredentialsSection() *fyne.Container {
	s.awsProfileSelect = widget.NewSelect(nil, func(selected string) {
		if s.awsProfileLoadBtn == nil {
			return
		}
		if selected != "" {
			s.awsProfileLoadBtn.Enable()
		} else {
			s.awsProfileLoadBtn.Disable()
		}
	})
	s.awsProfileSelect.PlaceHolder = "No profiles in ~/.aws/config"
	s.awsProfileSelect.Disable()

	s.awsProfileLoadBtn = widget.NewButton("Load", func() {
		s.onLoadAWSProfileClicked()
	})
	s.awsProfileLoadBtn.Disable()

	s.awsAccessKeyEntry = widget.NewEntry()
	s.awsAccessKeyEntry.SetPlaceHolder("AKIAIOSFODNN7EXAMPLE")

	s.awsSecretKeyEntry = widget.NewPasswordEntry()
	s.awsSecretKeyEntry.SetPlaceHolder(awsSecretPlaceholder)

	profileLabel := widget.NewLabel("AWS Profile")
	profileRow := container.NewBorder(nil, nil, nil, s.awsProfileLoadBtn, s.awsProfileSelect)
	accessKeyLabel := widget.NewLabel("Access Key ID")
	secretKeyLabel := widget.NewLabel("Secret Access Key")

	s.awsContainer = container.NewVBox(
		widget.NewLabelWithStyle("AWS Credentials", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		container.New(layout.NewFormLayout(),
			profileLabel, profileRow,
			accessKeyLabel, s.awsAccessKeyEntry,
			secretKeyLabel, s.awsSecretKeyEntry,
		),
	)

	return s.awsContainer
}

// createHetznerCredentialsSection creates the Hetzner credentials section
func (s *SettingsWindow) createHetznerCredentialsSection() *fyne.Container {
	s.hetznerTokenEntry = widget.NewPasswordEntry()
	s.hetznerTokenEntry.SetPlaceHolder(hetznerTokenPlaceholder)

	tokenLabel := widget.NewLabel("API Token")

	s.hetznerContainer = container.NewVBox(
		widget.NewLabelWithStyle("Hetzner Credentials", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		container.New(layout.NewFormLayout(),
			tokenLabel, s.hetznerTokenEntry,
		),
	)

	return s.hetznerContainer
}

// createPreferencesSection creates the preferences section
func (s *SettingsWindow) createPreferencesSection() *fyne.Container {
	s.idleTimeoutCheck = widget.NewCheck("Enable idle timeout", func(enabled bool) {
		s.idleTimeoutEntry.Hidden = !enabled
		if enabled {
			s.idleTimeoutEntry.Show()
		} else {
			s.idleTimeoutEntry.Hide()
		}
	})

	s.idleTimeoutEntry = widget.NewEntry()
	s.idleTimeoutEntry.SetPlaceHolder("30")
	s.idleTimeoutEntry.SetText("30")
	s.idleTimeoutEntry.Hide()

	timeoutLabel := widget.NewLabel("Timeout (minutes)")
	timeoutLabel.Hide()

	return container.NewVBox(
		widget.NewLabelWithStyle("Preferences", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		s.idleTimeoutCheck,
		container.NewHBox(
			widget.NewLabel("Timeout (minutes):"),
			s.idleTimeoutEntry,
		),
	)
}

// createButtons creates the Save and Cancel buttons
func (s *SettingsWindow) createButtons() *fyne.Container {
	saveBtn := widget.NewButton("Save", func() {
		s.onSaveClicked()
	})
	saveBtn.Importance = widget.HighImportance

	cancelBtn := widget.NewButton("Cancel", func() {
		s.onCancelClicked()
	})

	return container.NewHBox(
		layout.NewSpacer(),
		cancelBtn,
		saveBtn,
	)
}

// onProviderChanged handles provider selection changes. It runs on the Fyne
// main thread from inside Select.SetSelected, so it must not take s.mu. The
// saved config is only updated on Save, from the form contents.
func (s *SettingsWindow) onProviderChanged(provider string) {
	s.updateProviderVisibility()
	s.updateRegionsForProvider(provider)
	s.updateInstanceTypesForProvider(provider)
}

// updateProviderVisibility shows/hides credential sections based on provider
func (s *SettingsWindow) updateProviderVisibility() {
	provider := s.providerSelect.Selected

	if provider == ProviderAWS {
		s.awsContainer.Show()
		s.hetznerContainer.Hide()
	} else {
		s.awsContainer.Hide()
		s.hetznerContainer.Show()
	}
}

// updateRegionsForProvider updates the region dropdown for the selected provider
func (s *SettingsWindow) updateRegionsForProvider(provider string) {
	var regions []string
	var defaultRegion string

	if provider == ProviderAWS {
		regions = AWSRegionOptions()
		defaultRegion = FormatAWSRegion("us-east-1")
	} else {
		regions = HetznerRegions
		defaultRegion = "nbg1"
	}

	s.regionSelect.Options = regions
	s.regionSelect.SetSelected(defaultRegion)
	s.regionSelect.Refresh()
}

// selectRegion selects regionID (formatted for display when AWS is active) in
// regionSelect, adding it to the options list if not already present.
func (s *SettingsWindow) selectRegion(provider, regionID string) {
	regionID = ParseRegionID(regionID)
	if regionID == "" {
		return
	}
	option := FormatRegionOption(provider, regionID)
	found := false
	for _, opt := range s.regionSelect.Options {
		if opt == option {
			found = true
			break
		}
	}
	if !found {
		s.regionSelect.Options = append(s.regionSelect.Options, option)
	}
	s.regionSelect.SetSelected(option)
	s.regionSelect.Refresh()
}

// refreshAWSProfilesUI updates the AWS profile dropdown options.
// It must run on the Fyne main thread without s.mu held.
func (s *SettingsWindow) refreshAWSProfilesUI(profiles []credentials.AWSProfile) {
	if s.awsProfileSelect == nil || s.awsProfileLoadBtn == nil {
		return
	}
	names := make([]string, len(profiles))
	for i, p := range profiles {
		names[i] = p.Name
	}
	s.awsProfileSelect.Options = names
	s.awsProfileSelect.ClearSelected()
	if len(names) == 0 {
		s.awsProfileSelect.PlaceHolder = "No profiles in ~/.aws/config"
		s.awsProfileSelect.Disable()
		s.awsProfileLoadBtn.Disable()
	} else {
		s.awsProfileSelect.PlaceHolder = "Select from ~/.aws/config..."
		s.awsProfileSelect.Enable()
		s.awsProfileLoadBtn.Disable()
	}
	s.awsProfileSelect.Refresh()
}

// onLoadAWSProfileClicked populates the AWS credential fields (and region if
// specified) from the selected ~/.aws/config profile.
// It must run on the Fyne main thread without s.mu held.
func (s *SettingsWindow) onLoadAWSProfileClicked() {
	if s.awsProfileSelect == nil {
		return
	}
	selected := s.awsProfileSelect.Selected
	if selected == "" {
		return
	}

	s.mu.Lock()
	var matched *credentials.AWSProfile
	for i := range s.awsProfiles {
		if s.awsProfiles[i].Name == selected {
			p := s.awsProfiles[i]
			matched = &p
			break
		}
	}
	s.mu.Unlock()

	if matched == nil {
		return
	}

	if s.awsAccessKeyEntry != nil {
		s.awsAccessKeyEntry.SetText(matched.AccessKeyID)
	}
	if s.awsSecretKeyEntry != nil {
		s.awsSecretKeyEntry.SetText(matched.SecretAccessKey)
	}
	if matched.Region != "" && s.regionSelect != nil && s.providerSelect != nil && s.providerSelect.Selected == ProviderAWS {
		s.selectRegion(ProviderAWS, matched.Region)
	}
}

// updateInstanceTypesForProvider updates the instance type dropdown for the selected provider
func (s *SettingsWindow) updateInstanceTypesForProvider(provider string) {
	var types []string
	var defaultType string

	if provider == ProviderAWS {
		types = AWSInstanceTypes
		defaultType = "t3.micro"
	} else {
		types = HetznerInstanceTypes
		defaultType = "cx22"
	}

	s.instanceTypeSelect.Options = types
	s.instanceTypeSelect.SetSelected(defaultType)
	s.instanceTypeSelect.Refresh()
}

// loadConfigToForm populates form fields from cfg.
// It must run on the Fyne main thread without s.mu held.
func (s *SettingsWindow) loadConfigToForm(cfg SettingsConfig) {
	provider := NormalizeProvider(cfg.Provider)
	if s.providerSelect != nil {
		s.providerSelect.SetSelected(provider)
	}
	if s.regionSelect != nil {
		s.updateRegionsForProvider(provider)
		s.selectRegion(provider, cfg.Region)
	}
	if s.instanceTypeSelect != nil {
		s.updateInstanceTypesForProvider(provider)
		s.instanceTypeSelect.SetSelected(cfg.InstanceType)
	}
	if s.awsAccessKeyEntry != nil {
		s.awsAccessKeyEntry.SetText(cfg.AWSAccessKey)
	}
	if s.awsSecretKeyEntry != nil {
		s.awsSecretKeyEntry.SetText(cfg.AWSSecretKey)
		s.awsSecretKeyEntry.SetPlaceHolder(placeholderFor(cfg.StoredAWSAccessKey != "", awsSecretPlaceholder))
	}
	if s.hetznerTokenEntry != nil {
		s.hetznerTokenEntry.SetText(cfg.HetznerToken)
		s.hetznerTokenEntry.SetPlaceHolder(placeholderFor(cfg.HetznerTokenStored, hetznerTokenPlaceholder))
	}
	if s.idleTimeoutCheck != nil {
		s.idleTimeoutCheck.SetChecked(cfg.IdleTimeoutEnabled)
	}
	if s.idleTimeoutEntry != nil {
		if cfg.IdleTimeoutMinutes > 0 {
			s.idleTimeoutEntry.SetText(strconv.Itoa(cfg.IdleTimeoutMinutes))
		}
		if cfg.IdleTimeoutEnabled {
			s.idleTimeoutEntry.Show()
		} else {
			s.idleTimeoutEntry.Hide()
		}
	}

	s.updateProviderVisibility()
}

// placeholderFor returns the placeholder for a secret field.
func placeholderFor(stored bool, emptyPlaceholder string) string {
	if stored {
		return storedSecretPlaceholder
	}
	return emptyPlaceholder
}

// collectConfigFromForm collects form data into a SettingsConfig.
// It must run on the Fyne main thread without s.mu held.
func (s *SettingsWindow) collectConfigFromForm() SettingsConfig {
	s.mu.Lock()
	storedAWSAccessKey := s.currentConfig.StoredAWSAccessKey
	hetznerTokenStored := s.currentConfig.HetznerTokenStored
	s.mu.Unlock()

	config := SettingsConfig{
		StoredAWSAccessKey: storedAWSAccessKey,
		HetznerTokenStored: hetznerTokenStored,
		Provider:           s.providerSelect.Selected,
		Region:             ParseRegionID(s.regionSelect.Selected),
		InstanceType:       s.instanceTypeSelect.Selected,
		AWSAccessKey:       s.awsAccessKeyEntry.Text,
		AWSSecretKey:       s.awsSecretKeyEntry.Text,
		HetznerToken:       s.hetznerTokenEntry.Text,
		IdleTimeoutEnabled: s.idleTimeoutCheck.Checked,
	}

	if timeout, err := strconv.Atoi(s.idleTimeoutEntry.Text); err == nil && timeout > 0 {
		config.IdleTimeoutMinutes = timeout
	} else {
		config.IdleTimeoutMinutes = 30
	}

	return config
}

// onSaveClicked handles the Save button click
func (s *SettingsWindow) onSaveClicked() {
	config := s.collectConfigFromForm()
	errors := ValidateConfig(config)

	if len(errors) > 0 {
		// Show validation error dialog
		errDialog := widget.NewLabel("Please fix the following errors:\n\n" + joinErrors(errors))
		s.mu.Lock()
		fyneApp := s.fyneApp
		s.mu.Unlock()
		dialog := fyneApp.NewWindow("Validation Error")
		dialog.SetContent(container.NewPadded(container.NewVBox(
			errDialog,
			widget.NewButton("OK", func() {
				dialog.Close()
			}),
		)))
		dialog.Resize(fyne.NewSize(300, 150))
		dialog.CenterOnScreen()
		dialog.Show()
		return
	}

	s.mu.Lock()
	s.currentConfig = withoutSecrets(config)
	callback := s.onSave
	s.mu.Unlock()

	if callback != nil {
		callback(config)
	}

	s.hideOnMain()
}

// withoutSecrets returns the config to keep in the window after a save: the
// secrets are dropped (they now live only in the credential store) and the
// stored-credential markers reflect what was just saved.
func withoutSecrets(config SettingsConfig) SettingsConfig {
	if config.AWSSecretKey != "" {
		config.StoredAWSAccessKey = config.AWSAccessKey
	}
	if config.HetznerToken != "" {
		config.HetznerTokenStored = true
	}
	config.AWSSecretKey = ""
	config.HetznerToken = ""
	return config
}

// onCancelClicked handles the Cancel button click
func (s *SettingsWindow) onCancelClicked() {
	s.hideOnMain()
}

// joinErrors joins error strings with newlines
func joinErrors(errors []string) string {
	result := ""
	for i, err := range errors {
		if i > 0 {
			result += "\n"
		}
		result += "• " + err
	}
	return result
}

// RunFyneLoop starts the Fyne event loop.
// This must be called from the main goroutine.
// The Fyne app is created here, immediately before starting the event loop,
// to avoid "tray not ready" errors that occur when there's a gap between
// app creation and event loop start.
func (s *SettingsWindow) RunFyneLoop() {
	s.mu.Lock()
	// Create the Fyne app right before running to minimize the gap
	// between app creation and event loop start
	if s.fyneApp == nil {
		s.fyneApp = app.New()
	}
	fyneApp := s.fyneApp
	onStartedCallback := s.onStarted
	s.mu.Unlock()

	// Run the setup callback right before fyneApp.Run() so desk.SetSystemTrayMenu
	// registers trayStart before Fyne's runGL() checks it.
	if onStartedCallback != nil {
		onStartedCallback(fyneApp)
	}

	// Run the Fyne event loop (blocks until Quit is called)
	fyneApp.Run()
}

// StopFyneLoop stops the Fyne event loop
func (s *SettingsWindow) StopFyneLoop() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.fyneApp != nil {
		s.fyneApp.Quit()
	}
}
