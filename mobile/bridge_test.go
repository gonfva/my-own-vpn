package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gonfva/my-own-vpn/internal/config"
	"github.com/gonfva/my-own-vpn/internal/provider"
	"github.com/gonfva/my-own-vpn/internal/wireguard"
)

type mockTunnel struct {
	mu            sync.Mutex
	openFD        int32
	openErr       error
	closeErr      error
	closed        bool
	lastAddress   string
	lastDNS       string
	lastAllowedIP string
	lastMTU       int32
}

func (m *mockTunnel) OpenTunnel(addressCIDR, dnsCSV, allowedIPsCSV string, mtu int32) (int32, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.openErr != nil {
		return -1, m.openErr
	}
	m.lastAddress = addressCIDR
	m.lastDNS = dnsCSV
	m.lastAllowedIP = allowedIPsCSV
	m.lastMTU = mtu
	if m.openFD == 0 {
		return 42, nil
	}
	return m.openFD, nil
}

func (m *mockTunnel) CloseTunnel() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	return m.closeErr
}

type mockWGDevice struct {
	mu           sync.Mutex
	up           bool
	lastFD       int
	lastEndpoint string
	sent         uint64
	recv         uint64
	upErr        error
}

func (m *mockWGDevice) Up(tunFD int, _, _, endpoint string, _ []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.upErr != nil {
		return m.upErr
	}
	m.up = true
	m.lastFD = tunFD
	m.lastEndpoint = endpoint
	return nil
}

func (m *mockWGDevice) Down() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.up = false
}

func (m *mockWGDevice) IsUp() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.up
}

func (m *mockWGDevice) Stats() (uint64, uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sent, m.recv
}

type mockCredStore struct {
	mu           sync.Mutex
	awsKeyID     string
	awsSecretKey string
	hetznerToken string
}

func (m *mockCredStore) SaveAWS(accessKeyID, secretAccessKey string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.awsKeyID = accessKeyID
	m.awsSecretKey = secretAccessKey
	return nil
}

func (m *mockCredStore) LoadAWSAccessKeyID() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.awsKeyID, nil
}

func (m *mockCredStore) LoadAWSSecretAccessKey() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.awsSecretKey, nil
}

func (m *mockCredStore) DeleteAWS() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.awsKeyID = ""
	m.awsSecretKey = ""
	return nil
}

func (m *mockCredStore) SaveHetzner(apiToken string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hetznerToken = apiToken
	return nil
}

func (m *mockCredStore) LoadHetzner() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hetznerToken, nil
}

func (m *mockCredStore) DeleteHetzner() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hetznerToken = ""
	return nil
}

func (m *mockCredStore) HasCredentials(providerName string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch providerName {
	case "aws":
		return m.awsKeyID != "" && m.awsSecretKey != ""
	case "hetzner":
		return m.hetznerToken != ""
	default:
		return false
	}
}

type mockListener struct {
	mu     sync.Mutex
	states []string
	logs   []string
	errs   []string
}

func (m *mockListener) OnStateChange(state, _ string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.states = append(m.states, state)
}

func (m *mockListener) OnLog(line string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logs = append(m.logs, line)
}

func (m *mockListener) OnError(errMsg string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.errs = append(m.errs, errMsg)
}

type mockProvider struct {
	deprovisionCalled bool
	deprovisionErr    error
}

func (m *mockProvider) ValidateCredentials(_ context.Context) error { return nil }
func (m *mockProvider) ListRegions(_ context.Context) ([]provider.Region, error) {
	return nil, nil
}
func (m *mockProvider) Provision(_ context.Context, _ provider.ProvisionConfig) (*provider.ServerInfo, error) {
	return &provider.ServerInfo{
		PublicIP:        "203.0.113.10",
		WireGuardPort:   51820,
		ServerPublicKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	}, nil
}
func (m *mockProvider) Deprovision(_ context.Context) error {
	m.deprovisionCalled = true
	return m.deprovisionErr
}
func (m *mockProvider) GetStatus(_ context.Context) (*provider.InfraStatus, error) {
	return &provider.InfraStatus{State: provider.StateRunning}, nil
}
func (m *mockProvider) EstimateCost(_ provider.ProvisionConfig) provider.CostEstimate {
	return provider.CostEstimate{HourlyRate: 0.0104, Currency: "USD"}
}

func TestEngineConfigPersistence(t *testing.T) {
	dir := t.TempDir()
	eng, err := NewEngine(dir, &mockTunnel{}, &mockCredStore{}, &mockListener{})
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}

	raw, err := eng.GetConfigJSON()
	if err != nil {
		t.Fatalf("GetConfigJSON failed: %v", err)
	}
	var cfg config.Config
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("invalid default config JSON: %v", err)
	}
	if cfg.Provider != "aws" {
		t.Fatalf("expected default provider aws, got %q", cfg.Provider)
	}

	updated := `{"provider":"hetzner","region":"fsn1","instance_type":"cx22","idle_timeout_enabled":true,"idle_timeout_minutes":15}`
	if err := eng.SaveConfigJSON(updated); err != nil {
		t.Fatalf("SaveConfigJSON failed: %v", err)
	}

	eng2, err := NewEngine(dir, &mockTunnel{}, &mockCredStore{}, &mockListener{})
	if err != nil {
		t.Fatalf("reloading engine failed: %v", err)
	}
	raw2, err := eng2.GetConfigJSON()
	if err != nil {
		t.Fatalf("GetConfigJSON after reload failed: %v", err)
	}
	var cfg2 config.Config
	if err := json.Unmarshal([]byte(raw2), &cfg2); err != nil {
		t.Fatalf("unmarshal reloaded config failed: %v", err)
	}
	if cfg2.Provider != "hetzner" || cfg2.Region != "fsn1" || cfg2.IdleTimeoutMinutes != 15 {
		t.Fatalf("unexpected reloaded config: %+v", cfg2)
	}
}

func TestEngineListRegionsAndInstances(t *testing.T) {
	eng, err := NewEngine(t.TempDir(), &mockTunnel{}, &mockCredStore{}, nil)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}

	for _, prov := range []string{"aws", "hetzner"} {
		regJSON, err := eng.ListRegionsJSON(prov)
		if err != nil {
			t.Fatalf("ListRegionsJSON(%s) failed: %v", prov, err)
		}
		var regions []RegionOption
		if err := json.Unmarshal([]byte(regJSON), &regions); err != nil {
			t.Fatalf("invalid regions JSON for %s: %v", prov, err)
		}
		if len(regions) == 0 {
			t.Fatalf("expected regions for %s", prov)
		}

		typesJSON, err := eng.ListInstanceTypesJSON(prov)
		if err != nil {
			t.Fatalf("ListInstanceTypesJSON(%s) failed: %v", prov, err)
		}
		var types []string
		if err := json.Unmarshal([]byte(typesJSON), &types); err != nil {
			t.Fatalf("invalid instance types JSON for %s: %v", prov, err)
		}
		if len(types) == 0 {
			t.Fatalf("expected instance types for %s", prov)
		}
	}

	if _, err := eng.ListRegionsJSON("unknown"); err == nil {
		t.Fatal("expected error for unknown provider")
	}
}

func TestOrphanedSessionDetectionAndCleanup(t *testing.T) {
	dir := t.TempDir()
	eng, err := NewEngine(dir, &mockTunnel{}, &mockCredStore{}, nil)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}

	if eng.HasOrphanedSession() {
		t.Fatal("expected no orphaned session initially")
	}

	if err := saveActiveSession(dir, activeSession{
		Provider:  "aws",
		Region:    "us-east-1",
		StartedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("saveActiveSession failed: %v", err)
	}

	if !eng.HasOrphanedSession() {
		t.Fatal("expected orphaned session to be detected")
	}

	mp := &mockProvider{}
	eng.providerFactory = func(_ context.Context, _, _ string) (provider.Provider, error) {
		return mp, nil
	}

	if err := eng.CleanupOrphanedSession(); err != nil {
		t.Fatalf("CleanupOrphanedSession failed: %v", err)
	}
	if !mp.deprovisionCalled {
		t.Fatal("expected provider Deprovision to be called")
	}
	if eng.HasOrphanedSession() {
		t.Fatal("expected orphaned session marker to be cleared after cleanup")
	}
}

func TestTunnelAdapterOpensTUNAndTracksStatus(t *testing.T) {
	mt := &mockTunnel{openFD: 77}
	wg := &mockWGDevice{sent: 1024, recv: 2048}
	adapter := newTunnelAdapter(mt)
	adapter.wgDev = wg

	serverInfo := &provider.ServerInfo{
		PublicIP:        "198.51.100.5",
		WireGuardPort:   51820,
		ServerPublicKey: "SERVERPUBKEYBASE64==",
	}
	kp, err := wireguard.GenerateKeyPair()
	if err != nil {
		t.Fatalf("key gen failed: %v", err)
	}

	if err := adapter.Connect(context.Background(), serverInfo, kp); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	if wg.lastFD != 77 || wg.lastEndpoint != "198.51.100.5:51820" {
		t.Fatalf("unexpected wgDev Up args: fd=%d endpoint=%q", wg.lastFD, wg.lastEndpoint)
	}
	if mt.lastAllowedIP != "0.0.0.0/0" || mt.lastMTU != defaultAndroidMTU {
		t.Fatalf("unexpected OpenTunnel args: allowedIP=%q mtu=%d", mt.lastAllowedIP, mt.lastMTU)
	}

	st := adapter.Status()
	if !st.Connected || st.ServerIP != "198.51.100.5" || st.BytesSent != 1024 || st.BytesReceived != 2048 {
		t.Fatalf("unexpected tunnel status: %+v", st)
	}

	if err := adapter.Disconnect(context.Background()); err != nil {
		t.Fatalf("Disconnect failed: %v", err)
	}
	if adapter.Status().Connected || !mt.closed {
		t.Fatal("expected tunnel to be disconnected and closed")
	}
}

func TestBuildUAPIConfigAndParseStats(t *testing.T) {
	clientKP, err := wireguard.GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate client key: %v", err)
	}
	serverKP, err := wireguard.GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate server key: %v", err)
	}

	cfg, err := buildUAPIConfig(
		clientKP.PrivateKey.String(),
		serverKP.PublicKey.String(),
		"203.0.113.10:51820",
		[]string{"0.0.0.0/0"},
	)
	if err != nil {
		t.Fatalf("buildUAPIConfig failed: %v", err)
	}
	for _, want := range []string{
		"private_key=",
		"replace_peers=true",
		"public_key=",
		"endpoint=203.0.113.10:51820",
		"allowed_ip=0.0.0.0/0",
		"persistent_keepalive_interval=25",
	} {
		if !strings.Contains(cfg, want) {
			t.Errorf("expected %q in UAPI config:\n%s", want, cfg)
		}
	}

	tx, rx := parseIpcStats("public_key=abc\ntx_bytes=12345\nrx_bytes=67890\n")
	if tx != 12345 || rx != 67890 {
		t.Fatalf("unexpected parsed stats: tx=%d rx=%d", tx, rx)
	}
}

func TestNewEngineRequiresDataDir(t *testing.T) {
	if _, err := NewEngine("", &mockTunnel{}, &mockCredStore{}, nil); err == nil {
		t.Fatal("expected error for empty dataDir")
	}
}

func TestLogForwarderSplitsLines(t *testing.T) {
	l := &mockListener{}
	fw := newLogForwarder(l)
	_, _ = fw.Write([]byte("line one\nline "))
	_, _ = fw.Write([]byte("two\n"))

	if len(l.logs) != 2 || l.logs[0] != "line one" || l.logs[1] != "line two" {
		t.Fatalf("unexpected forwarded logs: %v", l.logs)
	}
}

func TestOrphanCleanupPropagatesError(t *testing.T) {
	dir := t.TempDir()
	eng, err := NewEngine(dir, &mockTunnel{}, &mockCredStore{}, nil)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	_ = saveActiveSession(dir, activeSession{Provider: "aws", Region: "us-east-1"})
	mp := &mockProvider{deprovisionErr: errors.New("boom")}
	eng.providerFactory = func(_ context.Context, _, _ string) (provider.Provider, error) {
		return mp, nil
	}
	if err := eng.CleanupOrphanedSession(); err == nil {
		t.Fatal("expected error from failed deprovision")
	}
	if !eng.HasOrphanedSession() {
		t.Fatal("session marker should remain when cleanup fails")
	}
}

type mockOrphanCleanerProvider struct {
	mockProvider
	cleanupOrphanedCalled bool
}

func (m *mockOrphanCleanerProvider) CleanupOrphaned(_ context.Context) error {
	m.cleanupOrphanedCalled = true
	return nil
}

func TestOrphanCleanupPrefersCleanupOrphaned(t *testing.T) {
	dir := t.TempDir()
	eng, err := NewEngine(dir, &mockTunnel{}, &mockCredStore{}, nil)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	_ = saveActiveSession(dir, activeSession{Provider: "aws", Region: "us-east-1"})
	mp := &mockOrphanCleanerProvider{
		mockProvider: mockProvider{deprovisionErr: errors.New("should not call Deprovision directly")},
	}
	eng.providerFactory = func(_ context.Context, _, _ string) (provider.Provider, error) {
		return mp, nil
	}
	if err := eng.CleanupOrphanedSession(); err != nil {
		t.Fatalf("CleanupOrphanedSession failed: %v", err)
	}
	if !mp.cleanupOrphanedCalled {
		t.Fatal("expected CleanupOrphaned to be called")
	}
	if mp.deprovisionCalled {
		t.Fatal("expected Deprovision not to be called when CleanupOrphaned is supported")
	}
	if eng.HasOrphanedSession() {
		t.Fatal("expected session marker to be cleared after cleanup")
	}
}
