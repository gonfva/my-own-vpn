package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gonfva/my-own-vpn/internal/app"
	"github.com/gonfva/my-own-vpn/internal/config"
	"github.com/gonfva/my-own-vpn/internal/cost"
	"github.com/gonfva/my-own-vpn/internal/credentials"
	"github.com/gonfva/my-own-vpn/internal/provider"
	"github.com/gonfva/my-own-vpn/internal/provider/aws"
	"github.com/gonfva/my-own-vpn/internal/provider/hetzner"
)

// RegionOption is serialized to JSON for mobile UI region dropdowns.
type RegionOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SessionStats is serialized to JSON for the mobile UI status card and notification.
type SessionStats struct {
	State          string  `json:"state"`
	Provider       string  `json:"provider"`
	Region         string  `json:"region"`
	InstanceType   string  `json:"instance_type"`
	ServerIP       string  `json:"server_ip"`
	ElapsedSeconds int64   `json:"elapsed_seconds"`
	FormattedTime  string  `json:"formatted_time"`
	EstimatedCost  float64 `json:"estimated_cost"`
	FormattedCost  string  `json:"formatted_cost"`
	HourlyRate     string  `json:"hourly_rate"`
	Currency       string  `json:"currency"`
	BytesSent      int64   `json:"bytes_sent"`
	BytesReceived  int64   `json:"bytes_received"`
	HasOrphanedVM  bool    `json:"has_orphaned_vm"`
}

// Engine is the primary gomobile entrypoint shared by Android (and future iOS).
type Engine struct {
	mu              sync.RWMutex
	dataDir         string
	cfg             *config.Config
	controller      *app.Controller
	tunnel          *tunnelAdapter
	creds           *credentialAdapter
	costTracker     *cost.Tracker
	listener        EventListener
	providerFactory app.ProviderFactory
}

// NewEngine initializes the shared VPN engine using the app's private dataDir
// and native platform callbacks for WireGuard, Keystore credentials, and UI events.
func NewEngine(dataDir string, tunnel TunnelBackend, creds CredentialStore, listener EventListener) (*Engine, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("dataDir is required")
	}

	// On Android, os.UserConfigDir() fails unless XDG_CONFIG_HOME or HOME is set.
	// Point XDG_CONFIG_HOME to the app's private dataDir so cloud providers can
	// persist and reload their ProvisionState files for orphan recovery.
	if os.Getenv("XDG_CONFIG_HOME") == "" {
		_ = os.Setenv("XDG_CONFIG_HOME", dataDir)
	}

	cfg, err := config.LoadFromDir(dataDir)
	if err != nil {
		cfg = config.DefaultConfig()
	}

	tAdapter := newTunnelAdapter(tunnel)
	cAdapter := newCredentialAdapter(creds)

	e := &Engine{
		dataDir:     dataDir,
		cfg:         cfg,
		tunnel:      tAdapter,
		creds:       cAdapter,
		costTracker: cost.NewTracker(),
		listener:    listener,
	}
	e.providerFactory = e.createProvider

	e.controller = app.NewController(app.ControllerDeps{
		CredentialsManager: cAdapter,
		WireGuardClient:    tAdapter,
		ProviderFactory:    e.providerFactory,
	})
	e.controller.SetConfig(cfg)
	e.controller.SetOnStateChange(e.onStateChange)
	e.controller.SetOnError(e.onError)

	if listener != nil {
		log.SetOutput(io.MultiWriter(os.Stderr, newLogForwarder(listener)))
	}

	return e, nil
}

// Connect starts provisioning and establishing the VPN tunnel asynchronously.
func (e *Engine) Connect() error {
	e.mu.RLock()
	cfg := e.cfg
	e.mu.RUnlock()

	if cfg != nil {
		_ = saveActiveSession(e.dataDir, activeSession{
			Provider:  cfg.Provider,
			Region:    cfg.Region,
			StartedAt: time.Now().UTC(),
		})
	}

	if err := e.controller.Connect(context.Background()); err != nil {
		_ = clearActiveSession(e.dataDir)
		return err
	}
	return nil
}

// Disconnect tears down the active tunnel and deprovisions cloud infrastructure.
func (e *Engine) Disconnect() error {
	return e.controller.Disconnect(context.Background())
}

// Shutdown cancels any in-flight connect, disconnects the tunnel, and waits for
// cloud deprovisioning up to timeoutSeconds. Intended for VpnService.onRevoke().
func (e *Engine) Shutdown(timeoutSeconds int) error {
	if timeoutSeconds <= 0 {
		timeoutSeconds = 60
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutSeconds)*time.Second)
	defer cancel()
	err := e.controller.Shutdown(ctx)
	if err == nil {
		_ = clearActiveSession(e.dataDir)
	}
	return err
}

// GetState returns the current controller state string (e.g., "Disconnected", "Connected").
func (e *Engine) GetState() string {
	return e.controller.State().String()
}

// GetConfigJSON returns the current non-sensitive configuration serialized as JSON.
func (e *Engine) GetConfigJSON() (string, error) {
	e.mu.RLock()
	cfg := e.cfg
	e.mu.RUnlock()

	data, err := json.Marshal(cfg)
	if err != nil {
		return "", fmt.Errorf("failed to marshal config: %w", err)
	}
	return string(data), nil
}

// SaveConfigJSON validates and persists a JSON-encoded config.Config.
func (e *Engine) SaveConfigJSON(cfgJSON string) error {
	var cfg config.Config
	if err := json.Unmarshal([]byte(cfgJSON), &cfg); err != nil {
		return fmt.Errorf("invalid config JSON: %w", err)
	}
	cfg.Provider = strings.ToLower(strings.TrimSpace(cfg.Provider))
	if err := config.SaveToDir(&cfg, e.dataDir); err != nil {
		return err
	}

	e.mu.Lock()
	e.cfg = &cfg
	e.mu.Unlock()
	e.controller.SetConfig(&cfg)
	return nil
}

// ValidateCredentials tests the stored credentials for the given provider ("aws" or "hetzner").
func (e *Engine) ValidateCredentials(providerName string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	validator := credentials.NewValidator()
	switch strings.ToLower(strings.TrimSpace(providerName)) {
	case credentials.ProviderAWS:
		creds, err := e.creds.LoadAWS(ctx)
		if err != nil {
			return fmt.Errorf("failed to load AWS credentials: %w", err)
		}
		if creds == nil || creds.IsEmpty() {
			return errors.New("AWS credentials are not configured")
		}
		return validator.ValidateAWS(ctx, *creds)

	case credentials.ProviderHetzner:
		creds, err := e.creds.LoadHetzner(ctx)
		if err != nil {
			return fmt.Errorf("failed to load Hetzner credentials: %w", err)
		}
		if creds == nil || creds.IsEmpty() {
			return errors.New("hetzner credentials are not configured")
		}
		return validator.ValidateHetzner(ctx, *creds)

	default:
		return fmt.Errorf("unknown provider: %s", providerName)
	}
}

// ListRegionsJSON returns a JSON array of RegionOption for the given provider.
func (e *Engine) ListRegionsJSON(providerName string) (string, error) {
	var regions []RegionOption
	switch strings.ToLower(strings.TrimSpace(providerName)) {
	case credentials.ProviderAWS:
		ids := []string{
			"us-east-1", "us-east-2", "us-west-1", "us-west-2",
			"eu-west-1", "eu-west-2", "eu-west-3", "eu-central-1", "eu-south-2",
			"ap-northeast-1", "ap-northeast-2", "ap-southeast-1", "ap-southeast-2",
			"sa-east-1",
		}
		regions = make([]RegionOption, 0, len(ids))
		for _, id := range ids {
			regions = append(regions, RegionOption{
				ID:   id,
				Name: aws.FormatRegion(id),
			})
		}
	case credentials.ProviderHetzner:
		regions = []RegionOption{
			{ID: "nbg1", Name: "nbg1 (Nuremberg, DE)"},
			{ID: "fsn1", Name: "fsn1 (Falkenstein, DE)"},
			{ID: "hel1", Name: "hel1 (Helsinki, FI)"},
			{ID: "ash", Name: "ash (Ashburn, US)"},
			{ID: "hil", Name: "hil (Hillsboro, US)"},
		}
	default:
		return "", fmt.Errorf("unknown provider: %s", providerName)
	}

	data, err := json.Marshal(regions)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// ListInstanceTypesJSON returns a JSON array of instance type strings for the given provider.
func (e *Engine) ListInstanceTypesJSON(providerName string) (string, error) {
	var types []string
	switch strings.ToLower(strings.TrimSpace(providerName)) {
	case credentials.ProviderAWS:
		types = []string{"t3.micro", "t3.small", "t3.medium"}
	case credentials.ProviderHetzner:
		types = []string{"cx22", "cx32", "cx42"}
	default:
		return "", fmt.Errorf("unknown provider: %s", providerName)
	}
	data, err := json.Marshal(types)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// GetSessionStatsJSON returns a JSON-encoded SessionStats snapshot for UI display.
func (e *Engine) GetSessionStatsJSON() (string, error) {
	e.mu.RLock()
	cfg := e.cfg
	e.mu.RUnlock()

	st := e.tunnel.Status()
	curCost, currency := e.costTracker.CurrentCost()
	dur := e.controller.SessionDuration()

	stats := SessionStats{
		State:          e.controller.State().String(),
		ServerIP:       st.ServerIP,
		ElapsedSeconds: int64(dur.Seconds()),
		FormattedTime:  cost.FormatDurationValue(dur),
		EstimatedCost:  curCost,
		FormattedCost:  e.costTracker.FormatCost(),
		HourlyRate:     e.costTracker.FormatHourlyRate(),
		Currency:       currency,
		BytesSent:      int64(st.BytesSent),     // #nosec G115 -- non-negative traffic counter
		BytesReceived:  int64(st.BytesReceived), // #nosec G115 -- non-negative traffic counter
		HasOrphanedVM:  e.HasOrphanedSession(),
	}
	if cfg != nil {
		stats.Provider = cfg.Provider
		stats.Region = cfg.Region
		stats.InstanceType = cfg.InstanceType
	}

	data, err := json.Marshal(stats)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// HasOrphanedSession returns true if an active_session.json file exists on disk
// while the controller is currently Disconnected (indicating a previous crash or kill).
func (e *Engine) HasOrphanedSession() bool {
	if e.controller.IsActive() {
		return false
	}
	sess, err := loadActiveSession(e.dataDir)
	return err == nil && sess != nil
}

// CleanupOrphanedSession attempts to deprovision any cloud resources recorded in
// active_session.json and removes the session marker file on success.
func (e *Engine) CleanupOrphanedSession() error {
	if e.controller.IsActive() {
		return errors.New("cannot clean up orphaned session while VPN is active")
	}

	sess, err := loadActiveSession(e.dataDir)
	if err != nil {
		return err
	}
	if sess == nil {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	prov, err := e.providerFactory(ctx, sess.Provider, sess.Region)
	if err != nil {
		return fmt.Errorf("failed to initialize %s provider for cleanup: %w", sess.Provider, err)
	}

	type orphanCleaner interface {
		CleanupOrphaned(ctx context.Context) error
	}
	if cleaner, ok := prov.(orphanCleaner); ok {
		if err := cleaner.CleanupOrphaned(ctx); err != nil {
			return fmt.Errorf("failed to clean up orphaned resources: %w", err)
		}
	} else if err := prov.Deprovision(ctx); err != nil {
		return fmt.Errorf("failed to deprovision orphaned resources: %w", err)
	}
	return clearActiveSession(e.dataDir)
}

func (e *Engine) createProvider(ctx context.Context, providerType, region string) (provider.Provider, error) {
	switch strings.ToLower(strings.TrimSpace(providerType)) {
	case credentials.ProviderAWS:
		creds, err := e.creds.LoadAWS(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to load AWS credentials: %w", err)
		}
		if creds == nil || creds.IsEmpty() {
			return nil, errors.New("AWS credentials not configured")
		}
		return aws.New(ctx, creds.AccessKeyID, creds.SecretAccessKey, region)

	case credentials.ProviderHetzner:
		creds, err := e.creds.LoadHetzner(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to load Hetzner credentials: %w", err)
		}
		if creds == nil || creds.IsEmpty() {
			return nil, errors.New("hetzner credentials not configured")
		}
		return hetzner.New(creds.APIToken)

	default:
		return nil, fmt.Errorf("unknown provider type: %s", providerType)
	}
}

func (e *Engine) onStateChange(state app.State, message string) {
	switch state {
	case app.StateConnected:
		e.mu.RLock()
		cfg := e.cfg
		e.mu.RUnlock()
		if cfg != nil {
			rate, currency := cost.GetHourlyRate(cfg.Provider, cfg.InstanceType, cfg.Region)
			e.costTracker.Start(rate, currency)
		}
	case app.StateDisconnected:
		e.costTracker.Stop()
		_ = clearActiveSession(e.dataDir)
	}

	if e.listener != nil {
		e.listener.OnStateChange(state.String(), message)
	}
}

func (e *Engine) onError(err error) {
	if e.listener != nil && err != nil {
		e.listener.OnError(err.Error())
	}
}
