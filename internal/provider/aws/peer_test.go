package aws

import (
	"context"
	"strings"
	"testing"

	"github.com/gonfva/my-own-vpn/internal/provider"
)

// testClientPublicKey is a syntactically valid WireGuard public key.
const testClientPublicKey = "xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg="

// Without a [Peer] for the client the server silently drops every handshake.
func TestGenerateUserDataAddsClientPeer(t *testing.T) {
	userData := generateUserData(testClientPublicKey)

	want := "[Peer]\nPublicKey = " + testClientPublicKey + "\nAllowedIPs = " + provider.ClientTunnelAddress + "\n"
	if !strings.Contains(userData, want) {
		t.Errorf("user data does not configure the client as a peer; want it to contain:\n%s", want)
	}
	if strings.Contains(userData, "CLIENT_PUBLIC_KEY_PLACEHOLDER") || strings.Contains(userData, "CLIENT_ADDRESS_PLACEHOLDER") {
		t.Error("user data still contains an unreplaced client placeholder")
	}
}

func TestProvisionRejectsInvalidClientKey(t *testing.T) {
	p := newTestProviderForPeer(t)
	_, err := p.Provision(context.Background(), provider.ProvisionConfig{
		ClientPublicKey: "not-a-key; reboot",
	})
	if err == nil || !strings.Contains(err.Error(), "invalid WireGuard public key") {
		t.Fatalf("Provision() error = %v, want invalid key error", err)
	}
}

func newTestProviderForPeer(t *testing.T) *Provider {
	t.Helper()
	p, err := New(context.Background(), "test-access-key", "test-secret-key", "us-east-1")
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}
	return p
}
