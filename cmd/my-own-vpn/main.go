package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"github.com/gonfva/my-own-vpn/internal/app"
	"github.com/gonfva/my-own-vpn/internal/config"
	"github.com/gonfva/my-own-vpn/internal/credentials"
	"github.com/gonfva/my-own-vpn/internal/elevate"
	"github.com/gonfva/my-own-vpn/internal/provider"
	"github.com/gonfva/my-own-vpn/internal/provider/aws"
	"github.com/gonfva/my-own-vpn/internal/provider/hetzner"
	"github.com/gonfva/my-own-vpn/internal/ui"
	"github.com/gonfva/my-own-vpn/internal/wireguard"
)

// Version is set during build
var Version = "dev"

var (
	tray           *ui.TrayApp
	settingsWindow *ui.SettingsWindow
	progressWindow *ui.ProgressWindow
	progressCtrl   *progressBridge
	controller     *app.Controller
	appConfig      *config.Config // guarded by appConfigMu once the UI runs
	appConfigMu    sync.Mutex
	credsMgr       credentials.Manager
	shutdownCoord  *shutdownCoordinator
)

func main() {
	fmt.Printf("My Own VPN v%s\n", Version)

	// On Windows, WireGuard tunnels can only be installed by an elevated
	// process: relaunch through UAC if needed and let the elevated copy run.
	if exit, err := elevate.Ensure(); exit {
		if err != nil {
			fmt.Printf("Cannot run without administrator rights: %v\n", err)
		}
		return
	}

	// Load configuration
	var err error
	appConfig, err = config.Load()
	if err != nil {
		fmt.Printf("Failed to load config: %v\n", err)
		appConfig = config.DefaultConfig()
	}

	// Create credentials manager
	credsMgr, err = credentials.NewManager()
	if err != nil {
		fmt.Printf("Failed to create credentials manager: %v\n", err)
		return
	}

	// Create WireGuard client
	wgClient, err := wireguard.NewClient()
	if err != nil {
		fmt.Printf("Failed to create WireGuard client: %v\n", err)
		return
	}

	// Create the controller with dependencies
	controller = app.NewController(app.ControllerDeps{
		CredentialsManager: credsMgr,
		WireGuardClient:    wgClient,
		ProviderFactory:    createProvider,
	})
	controller.SetConfig(appConfig)
	controller.SetOnStateChange(onControllerStateChange)
	controller.SetOnError(onControllerError)

	// Create the progress panel and tee standard log output into it so
	// controller and cloud provider steps stream live into the UI.
	progressWindow = ui.NewProgressWindow()
	progressCtrl = newProgressBridge(progressWindow)
	log.SetOutput(io.MultiWriter(os.Stderr, ui.NewProgressLogWriter(progressWindow.AppendMessage)))

	// Create the settings window (Fyne app will be created in RunFyneLoop)
	settingsWindow = ui.NewSettingsWindow()

	// Load config into settings window
	settingsWindow.LoadConfig(configToSettingsConfig(appConfig))
	settingsWindow.SetOnSave(onSettingsSaved)

	// Create the system tray application
	tray = ui.NewTrayApp()

	// Set up callbacks
	tray.SetCallbacks(
		onConnect,
		onDisconnect,
		onSettings,
		onQuit,
	)

	// Coordinate quit confirmation and graceful WireGuard + cloud cleanup
	shutdownCoord = newShutdownCoordinator(controller, tray.Confirm, tray.Quit)
	registerShutdownHandlers(
		func() { shutdownCoord.RequestQuit(true) },
		func() { shutdownCoord.ShutdownNow() },
	)

	// Register the system tray menu right before Fyne starts its event loop.
	// Fyne calls trayStart() at the beginning of Run() (before Lifecycle
	// OnStarted), so SetSystemTrayMenu must be called before Run() — otherwise
	// the macOS menu bar icon is never created.
	settingsWindow.SetOnStarted(func(fyneApp fyne.App) {
		progressWindow.SetFyneApp(fyneApp)
		tray.SetFyneApp(fyneApp)
		tray.Setup()
	})

	// Run Fyne event loop on main goroutine (required by GLFW on Windows/macOS)
	// This blocks until Quit is called
	settingsWindow.RunFyneLoop()

	// Ensure resources are cleaned up even if the UI loop exited via an OS shortcut
	shutdownCoord.ShutdownNow()
}

func onConnect() {
	go func() {
		if progressCtrl != nil {
			progressCtrl.StartConnect()
		}
		ctx := context.Background()
		if err := controller.Connect(ctx); err != nil {
			if progressCtrl != nil {
				progressCtrl.OnImmediateError(err)
			}
			tray.SetError(err.Error())
		}
	}()
}

func onDisconnect() {
	go func() {
		if progressCtrl != nil {
			progressCtrl.StartDisconnect()
		}
		ctx := context.Background()
		if err := controller.Disconnect(ctx); err != nil {
			if progressCtrl != nil {
				progressCtrl.OnImmediateError(err)
			}
			tray.SetError(err.Error())
		}
	}()
}

// credentialLoadTimeout bounds how long opening Settings waits for the
// credential store (keychain prompts or a slow disk).
const credentialLoadTimeout = 10 * time.Second

// onSettings runs off the UI thread (the tray starts it in a goroutine), so it
// can read the credential store before showing the window.
func onSettings() {
	ctx, cancel := context.WithTimeout(context.Background(), credentialLoadTimeout)
	defer cancel()

	appConfigMu.Lock()
	cfg := configToSettingsConfig(appConfig)
	appConfigMu.Unlock()

	profiles, err := credentials.LoadAWSProfiles()
	if err != nil {
		fmt.Printf("Failed to load AWS profiles from ~/.aws/config: %v\n", err)
	}
	settingsWindow.SetAWSProfiles(profiles)

	settingsWindow.LoadConfig(withStoredCredentials(ctx, credsMgr, cfg))
	settingsWindow.Show()
}

func onSettingsSaved(settingsConfig ui.SettingsConfig) {
	fmt.Printf("Settings saved - Provider: %s, Region: %s\n", settingsConfig.Provider, settingsConfig.Region)

	// Extract non-sensitive config
	newConfig := settingsConfigToConfig(settingsConfig)

	// Save to disk
	if err := config.Save(newConfig); err != nil {
		fmt.Printf("Failed to save config: %v\n", err)
		tray.SetError(fmt.Sprintf("Failed to save settings: %v", err))
		return
	}

	appConfigMu.Lock()
	appConfig = newConfig
	appConfigMu.Unlock()

	// Store credentials in credential manager (blank secrets keep stored ones)
	if err := saveCredentials(context.Background(), credsMgr, settingsConfig); err != nil {
		fmt.Printf("%v\n", err)
		tray.SetError(err.Error())
		return
	}

	// Update controller config
	controller.SetConfig(newConfig)

	fmt.Println("Configuration saved successfully")
}

// createProvider creates a cloud provider based on the provider type and region.
// It loads the appropriate credentials from the credential manager.
func createProvider(ctx context.Context, providerType, region string) (provider.Provider, error) {
	providerType = strings.ToLower(providerType)
	switch providerType {
	case "aws":
		creds, err := credsMgr.LoadAWS(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to load AWS credentials: %w", err)
		}
		if creds == nil || creds.IsEmpty() {
			return nil, fmt.Errorf("AWS credentials not configured")
		}
		return aws.New(ctx, creds.AccessKeyID, creds.SecretAccessKey, region)
	case "hetzner":
		creds, err := credsMgr.LoadHetzner(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to load Hetzner credentials: %w", err)
		}
		if creds == nil || creds.IsEmpty() {
			return nil, fmt.Errorf("hetzner credentials not configured")
		}
		return hetzner.New(creds.APIToken)
	default:
		return nil, fmt.Errorf("unknown provider type: %s", providerType)
	}
}

func onQuit() {
	fmt.Println("Quit clicked")
	if shutdownCoord != nil {
		shutdownCoord.RequestQuit(true)
		return
	}
	tray.Quit()
}

func onControllerStateChange(state app.State, message string) {
	fmt.Printf("State changed: %s - %s\n", state, message)

	if progressCtrl != nil {
		progressCtrl.OnStateChange(state, message)
	}

	switch state {
	case app.StateDisconnected:
		tray.UpdateStatus("Disconnected", false)

	case app.StateProvisioning, app.StateConnecting:
		tray.SetConnecting()

	case app.StateConnected:
		tray.UpdateStatus("Connected", true)

	case app.StateDisconnecting, app.StateDeprovisioning:
		tray.SetDisconnecting()

	case app.StateError:
		tray.SetError(message)
	}
}

func onControllerError(err error) {
	fmt.Printf("Controller error: %v\n", err)
	if progressCtrl != nil {
		progressCtrl.OnError(err)
	}
}

// configToSettingsConfig converts Config to SettingsConfig (merge with empty credentials)
func configToSettingsConfig(cfg *config.Config) ui.SettingsConfig {
	return ui.SettingsConfig{
		Provider:           ui.NormalizeProvider(cfg.Provider),
		Region:             cfg.Region,
		InstanceType:       cfg.InstanceType,
		IdleTimeoutEnabled: cfg.IdleTimeoutEnabled,
		IdleTimeoutMinutes: cfg.IdleTimeoutMinutes,
		// Credentials are filled in by withStoredCredentials when Settings opens
	}
}

// settingsConfigToConfig extracts Config from SettingsConfig (strip credentials)
func settingsConfigToConfig(settings ui.SettingsConfig) *config.Config {
	return &config.Config{
		Provider:           strings.ToLower(settings.Provider),
		Region:             settings.Region,
		InstanceType:       settings.InstanceType,
		IdleTimeoutEnabled: settings.IdleTimeoutEnabled,
		IdleTimeoutMinutes: settings.IdleTimeoutMinutes,
	}
}
