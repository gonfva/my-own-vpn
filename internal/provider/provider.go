// Package provider defines the cloud provider interface and common types
// for provisioning VPN infrastructure.
package provider

import (
	"context"
	"encoding/base64"
	"fmt"
)

// WireGuard tunnel addresses. Kept in 10.66.66.0/24 so they do not overlap with
// the AWS VPC CIDR (10.0.0.0/16) or the AWS VPC DNS resolver (10.0.0.2).
const (
	// ServerTunnelAddress is the address assigned to the server's wg0 interface.
	ServerTunnelAddress = "10.66.66.1/24"

	// ClientTunnelAddress is the address the client uses inside the tunnel. The
	// server only accepts packets from the client's peer with this source address.
	ClientTunnelAddress = "10.66.66.2/32"
)

// wireGuardKeyLen is the length of a decoded WireGuard (Curve25519) key.
const wireGuardKeyLen = 32

// Provider is the interface that all cloud providers must implement.
// It defines the operations needed to provision and manage VPN infrastructure.
type Provider interface {
	// ValidateCredentials verifies that the configured credentials are valid.
	ValidateCredentials(ctx context.Context) error

	// ListRegions returns the available regions for this provider.
	ListRegions(ctx context.Context) ([]Region, error)

	// Provision creates all necessary infrastructure for a VPN server.
	// This includes networking (VPC, subnet, etc.), security groups, and the VM.
	Provision(ctx context.Context, config ProvisionConfig) (*ServerInfo, error)

	// Deprovision tears down all infrastructure created by Provision.
	// It should clean up all resources to avoid ongoing costs.
	Deprovision(ctx context.Context) error

	// GetStatus returns the current status of the provisioned infrastructure.
	GetStatus(ctx context.Context) (*InfraStatus, error)

	// EstimateCost returns an estimate of the hourly cost for the given config.
	EstimateCost(config ProvisionConfig) CostEstimate
}

// Region represents a geographic region where infrastructure can be deployed.
type Region struct {
	// ID is the provider-specific region identifier (e.g., "us-east-1" for AWS)
	ID string
	// Name is a human-readable name for the region
	Name string
}

// ProvisionConfig contains the configuration for provisioning infrastructure.
type ProvisionConfig struct {
	// Region is the provider-specific region identifier
	Region string
	// InstanceType is the provider-specific instance type (e.g., "t3.micro" for AWS)
	InstanceType string
	// ClientPublicKey is the client's WireGuard public key (base64). The server
	// is configured with it as its only peer; without it the server drops
	// every handshake.
	ClientPublicKey string
}

// ValidateWireGuardPublicKey checks that key is a standard base64 encoding of
// a 32-byte WireGuard key. Providers call it before putting the key into the
// server's setup script, so it also rules out shell metacharacters.
func ValidateWireGuardPublicKey(key string) error {
	decoded, err := base64.StdEncoding.DecodeString(key)
	if err != nil {
		return fmt.Errorf("invalid WireGuard public key: %w", err)
	}
	if len(decoded) != wireGuardKeyLen {
		return fmt.Errorf("invalid WireGuard public key: got %d bytes, want %d", len(decoded), wireGuardKeyLen)
	}
	return nil
}

// ServerInfo contains information about a provisioned VPN server.
type ServerInfo struct {
	// PublicIP is the public IP address of the server
	PublicIP string
	// WireGuardPort is the port WireGuard is listening on
	WireGuardPort int
	// ServerPublicKey is the WireGuard public key of the server
	ServerPublicKey string
}

// InfraStatus represents the current state of the infrastructure.
type InfraStatus struct {
	// State is the current state (e.g., "provisioning", "running", "stopped", "error")
	State string
	// Message provides additional details about the state
	Message string
}

// InfraState constants for InfraStatus.State
const (
	StateProvisioning = "provisioning"
	StateRunning      = "running"
	StateStopped      = "stopped"
	StateError        = "error"
	StateNotFound     = "not_found"
)

// CostEstimate provides cost information for running infrastructure.
type CostEstimate struct {
	// HourlyRate is the estimated cost per hour
	HourlyRate float64
	// Currency is the currency code (e.g., "USD")
	Currency string
}
