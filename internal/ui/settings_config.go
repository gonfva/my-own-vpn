package ui

import (
	"strings"

	"github.com/gonfva/my-own-vpn/internal/provider/aws"
)

// Provider constants
const (
	ProviderAWS     = "AWS"
	ProviderHetzner = "Hetzner"
)

// NormalizeProvider maps a provider name in any case (the config file stores
// "aws"/"hetzner") to the display value used by the settings form. Unknown or
// empty values fall back to ProviderAWS, the default provider.
func NormalizeProvider(provider string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "hetzner":
		return ProviderHetzner
	default:
		return ProviderAWS
	}
}

// AWSRegions contains available AWS regions for VPN deployment
var AWSRegions = []string{
	"us-east-1",
	"us-east-2",
	"us-west-1",
	"us-west-2",
	"eu-west-1",
	"eu-west-2",
	"eu-west-3",
	"eu-central-1",
	"eu-south-2",
	"ap-northeast-1",
	"ap-northeast-2",
	"ap-southeast-1",
	"ap-southeast-2",
	"sa-east-1",
}

// FormatAWSRegion formats an AWS region ID with its human-readable name in
// parentheses, e.g. "us-east-1 (US East (N. Virginia))".
func FormatAWSRegion(regionID string) string {
	return aws.FormatRegion(regionID)
}

// AWSRegionOptions returns display labels for all AWSRegions in the format
// "<region-id> (<Human Readable Name>)".
func AWSRegionOptions() []string {
	opts := make([]string, len(AWSRegions))
	for i, id := range AWSRegions {
		opts[i] = FormatAWSRegion(id)
	}
	return opts
}

// FormatRegionOption formats a region ID for display in the Settings dropdown
// according to the selected provider.
func FormatRegionOption(provider, regionID string) string {
	if NormalizeProvider(provider) == ProviderAWS {
		return FormatAWSRegion(regionID)
	}
	return regionID
}

// ParseRegionID extracts the raw region ID from a formatted region option such
// as "us-east-1 (US East (N. Virginia))". Raw region IDs are returned unchanged.
func ParseRegionID(option string) string {
	trimmed := strings.TrimSpace(option)
	if idx := strings.Index(trimmed, " ("); idx > 0 {
		return strings.TrimSpace(trimmed[:idx])
	}
	return trimmed
}

// HetznerRegions contains available Hetzner regions for VPN deployment
var HetznerRegions = []string{
	"nbg1",
	"fsn1",
	"hel1",
	"ash",
	"hil",
}

// AWSInstanceTypes contains available AWS instance types
var AWSInstanceTypes = []string{
	"t3.micro",
	"t3.small",
	"t3.medium",
}

// HetznerInstanceTypes contains available Hetzner instance types
var HetznerInstanceTypes = []string{
	"cx22",
	"cx32",
	"cx42",
}

// SettingsConfig holds all user-configurable settings
type SettingsConfig struct {
	Provider           string
	Region             string
	InstanceType       string
	AWSAccessKey       string
	AWSSecretKey       string
	HetznerToken       string
	IdleTimeoutEnabled bool
	IdleTimeoutMinutes int

	// StoredAWSAccessKey is the Access Key ID of the AWS credentials already
	// in the credential store, or "" if none are stored. Secrets are never
	// loaded into the form: a blank secret field means "keep the stored one".
	StoredAWSAccessKey string
	// HetznerTokenStored reports whether a Hetzner token is already stored.
	HetznerTokenStored bool
}

// KeepsStoredAWSSecret reports whether saving this config should keep the
// stored AWS secret: the secret field was left blank and the Access Key ID
// still matches the stored one, so the pair stays consistent.
func (c SettingsConfig) KeepsStoredAWSSecret() bool {
	return c.AWSSecretKey == "" &&
		c.StoredAWSAccessKey != "" &&
		c.AWSAccessKey == c.StoredAWSAccessKey
}

// KeepsStoredHetznerToken reports whether saving this config should keep the
// stored Hetzner token because the token field was left blank.
func (c SettingsConfig) KeepsStoredHetznerToken() bool {
	return c.HetznerToken == "" && c.HetznerTokenStored
}

// ValidateConfig validates the settings configuration
func ValidateConfig(config SettingsConfig) []string {
	var errors []string

	if config.Provider == "" {
		errors = append(errors, "Provider is required")
	}

	if config.Region == "" {
		errors = append(errors, "Region is required")
	}

	switch config.Provider {
	case ProviderAWS:
		if config.AWSAccessKey == "" {
			errors = append(errors, "AWS Access Key ID is required")
		}
		if config.AWSSecretKey == "" && !config.KeepsStoredAWSSecret() {
			if config.StoredAWSAccessKey != "" && config.AWSAccessKey != "" {
				errors = append(errors, "AWS Secret Access Key is required when changing the Access Key ID")
			} else {
				errors = append(errors, "AWS Secret Access Key is required")
			}
		}
	case ProviderHetzner:
		if config.HetznerToken == "" && !config.KeepsStoredHetznerToken() {
			errors = append(errors, "Hetzner API Token is required")
		}
	}

	if config.IdleTimeoutEnabled && config.IdleTimeoutMinutes <= 0 {
		errors = append(errors, "Idle timeout must be greater than 0 minutes")
	}

	return errors
}

// DefaultSettingsConfig returns the default settings configuration
func DefaultSettingsConfig() SettingsConfig {
	return SettingsConfig{
		Provider:           ProviderAWS,
		Region:             "us-east-1",
		InstanceType:       "t3.micro",
		IdleTimeoutMinutes: 30,
	}
}
