package ui

import (
	"testing"
)

func TestValidateConfig_ValidAWS(t *testing.T) {
	config := SettingsConfig{
		Provider:           ProviderAWS,
		Region:             "us-east-1",
		InstanceType:       "t3.micro",
		AWSAccessKey:       "AKIAIOSFODNN7EXAMPLE",
		AWSSecretKey:       "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
		IdleTimeoutEnabled: false,
	}

	errors := ValidateConfig(config)

	if len(errors) > 0 {
		t.Errorf("expected no validation errors for valid AWS config, got: %v", errors)
	}
}

func TestValidateConfig_ValidHetzner(t *testing.T) {
	config := SettingsConfig{
		Provider:           ProviderHetzner,
		Region:             "nbg1",
		InstanceType:       "cx22",
		HetznerToken:       "abcdef123456",
		IdleTimeoutEnabled: false,
	}

	errors := ValidateConfig(config)

	if len(errors) > 0 {
		t.Errorf("expected no validation errors for valid Hetzner config, got: %v", errors)
	}
}

func TestValidateConfig_MissingProvider(t *testing.T) {
	config := SettingsConfig{
		Region: "us-east-1",
	}

	errors := ValidateConfig(config)

	found := false
	for _, err := range errors {
		if err == "Provider is required" {
			found = true
			break
		}
	}

	if !found {
		t.Error("expected 'Provider is required' error")
	}
}

func TestValidateConfig_MissingRegion(t *testing.T) {
	config := SettingsConfig{
		Provider: ProviderAWS,
	}

	errors := ValidateConfig(config)

	found := false
	for _, err := range errors {
		if err == "Region is required" {
			found = true
			break
		}
	}

	if !found {
		t.Error("expected 'Region is required' error")
	}
}

func TestValidateConfig_MissingAWSCredentials(t *testing.T) {
	config := SettingsConfig{
		Provider: ProviderAWS,
		Region:   "us-east-1",
	}

	errors := ValidateConfig(config)

	if len(errors) != 2 {
		t.Errorf("expected 2 validation errors, got %d: %v", len(errors), errors)
	}

	foundAccessKey := false
	foundSecretKey := false
	for _, err := range errors {
		if err == "AWS Access Key ID is required" {
			foundAccessKey = true
		}
		if err == "AWS Secret Access Key is required" {
			foundSecretKey = true
		}
	}

	if !foundAccessKey {
		t.Error("expected 'AWS Access Key ID is required' error")
	}
	if !foundSecretKey {
		t.Error("expected 'AWS Secret Access Key is required' error")
	}
}

func TestValidateConfig_MissingHetznerToken(t *testing.T) {
	config := SettingsConfig{
		Provider: ProviderHetzner,
		Region:   "nbg1",
	}

	errors := ValidateConfig(config)

	found := false
	for _, err := range errors {
		if err == "Hetzner API Token is required" {
			found = true
			break
		}
	}

	if !found {
		t.Error("expected 'Hetzner API Token is required' error")
	}
}

func TestValidateConfig_InvalidIdleTimeout(t *testing.T) {
	config := SettingsConfig{
		Provider:           ProviderAWS,
		Region:             "us-east-1",
		AWSAccessKey:       "AKIAIOSFODNN7EXAMPLE",
		AWSSecretKey:       "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
		IdleTimeoutEnabled: true,
		IdleTimeoutMinutes: 0,
	}

	errors := ValidateConfig(config)

	found := false
	for _, err := range errors {
		if err == "Idle timeout must be greater than 0 minutes" {
			found = true
			break
		}
	}

	if !found {
		t.Error("expected 'Idle timeout must be greater than 0 minutes' error")
	}
}

func TestValidateConfig_ValidIdleTimeout(t *testing.T) {
	config := SettingsConfig{
		Provider:           ProviderAWS,
		Region:             "us-east-1",
		AWSAccessKey:       "AKIAIOSFODNN7EXAMPLE",
		AWSSecretKey:       "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
		IdleTimeoutEnabled: true,
		IdleTimeoutMinutes: 30,
	}

	errors := ValidateConfig(config)

	if len(errors) > 0 {
		t.Errorf("expected no validation errors, got: %v", errors)
	}
}

func TestProviderConstants(t *testing.T) {
	if ProviderAWS != "AWS" {
		t.Errorf("expected ProviderAWS to be 'AWS', got %s", ProviderAWS)
	}

	if ProviderHetzner != "Hetzner" {
		t.Errorf("expected ProviderHetzner to be 'Hetzner', got %s", ProviderHetzner)
	}
}

func TestAWSRegions(t *testing.T) {
	if len(AWSRegions) == 0 {
		t.Error("AWSRegions should not be empty")
	}

	// Check that expected regions are included
	for _, want := range []string{"us-east-1", "eu-south-2"} {
		found := false
		for _, region := range AWSRegions {
			if region == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("AWSRegions should include %s", want)
		}
	}
}

func TestHetznerRegions(t *testing.T) {
	if len(HetznerRegions) == 0 {
		t.Error("HetznerRegions should not be empty")
	}

	// Check that nbg1 is included
	found := false
	for _, region := range HetznerRegions {
		if region == "nbg1" {
			found = true
			break
		}
	}
	if !found {
		t.Error("HetznerRegions should include nbg1")
	}
}

func TestAWSInstanceTypes(t *testing.T) {
	if len(AWSInstanceTypes) == 0 {
		t.Error("AWSInstanceTypes should not be empty")
	}

	// Check that t3.micro is included
	found := false
	for _, instanceType := range AWSInstanceTypes {
		if instanceType == "t3.micro" {
			found = true
			break
		}
	}
	if !found {
		t.Error("AWSInstanceTypes should include t3.micro")
	}
}

func TestHetznerInstanceTypes(t *testing.T) {
	if len(HetznerInstanceTypes) == 0 {
		t.Error("HetznerInstanceTypes should not be empty")
	}

	// Check that cx22 is included
	found := false
	for _, instanceType := range HetznerInstanceTypes {
		if instanceType == "cx22" {
			found = true
			break
		}
	}
	if !found {
		t.Error("HetznerInstanceTypes should include cx22")
	}
}

func TestSettingsConfigDefaults(t *testing.T) {
	// Test that zero-value config has expected defaults
	config := SettingsConfig{}

	if config.Provider != "" {
		t.Errorf("expected empty provider, got %s", config.Provider)
	}

	if config.IdleTimeoutEnabled != false {
		t.Error("expected idle timeout to be disabled by default")
	}

	if config.IdleTimeoutMinutes != 0 {
		t.Errorf("expected idle timeout minutes to be 0, got %d", config.IdleTimeoutMinutes)
	}
}

func TestDefaultSettingsConfig(t *testing.T) {
	config := DefaultSettingsConfig()

	if config.Provider != ProviderAWS {
		t.Errorf("expected default provider to be AWS, got %s", config.Provider)
	}

	if config.Region != "us-east-1" {
		t.Errorf("expected default region to be us-east-1, got %s", config.Region)
	}

	if config.InstanceType != "t3.micro" {
		t.Errorf("expected default instance type to be t3.micro, got %s", config.InstanceType)
	}

	if config.IdleTimeoutMinutes != 30 {
		t.Errorf("expected default idle timeout to be 30, got %d", config.IdleTimeoutMinutes)
	}
}

func TestNormalizeProvider(t *testing.T) {
	tests := map[string]string{
		"aws":       ProviderAWS,
		"AWS":       ProviderAWS,
		"hetzner":   ProviderHetzner,
		"Hetzner":   ProviderHetzner,
		" HETZNER ": ProviderHetzner,
		"":          ProviderAWS,
		"unknown":   ProviderAWS,
	}
	for in, want := range tests {
		if got := NormalizeProvider(in); got != want {
			t.Errorf("NormalizeProvider(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidateConfig_StoredCredentials(t *testing.T) {
	base := SettingsConfig{Region: "us-east-1"}

	tests := []struct {
		name    string
		mutate  func(c *SettingsConfig)
		wantErr string // "" means valid
	}{
		{
			name: "aws blank secret keeps stored secret for same key id",
			mutate: func(c *SettingsConfig) {
				c.Provider = ProviderAWS
				c.AWSAccessKey = "AKIASTORED"
				c.StoredAWSAccessKey = "AKIASTORED"
			},
		},
		{
			name: "aws blank secret with changed key id is rejected",
			mutate: func(c *SettingsConfig) {
				c.Provider = ProviderAWS
				c.AWSAccessKey = "AKIANEW"
				c.StoredAWSAccessKey = "AKIASTORED"
			},
			wantErr: "AWS Secret Access Key is required when changing the Access Key ID",
		},
		{
			name: "aws blank secret with nothing stored is rejected",
			mutate: func(c *SettingsConfig) {
				c.Provider = ProviderAWS
				c.AWSAccessKey = "AKIANEW"
			},
			wantErr: "AWS Secret Access Key is required",
		},
		{
			name: "aws new secret replaces stored one",
			mutate: func(c *SettingsConfig) {
				c.Provider = ProviderAWS
				c.AWSAccessKey = "AKIANEW"
				c.AWSSecretKey = "newsecret"
				c.StoredAWSAccessKey = "AKIASTORED"
			},
		},
		{
			name: "aws key id still required even if stored",
			mutate: func(c *SettingsConfig) {
				c.Provider = ProviderAWS
				c.StoredAWSAccessKey = "AKIASTORED"
			},
			wantErr: "AWS Access Key ID is required",
		},
		{
			name: "hetzner blank token keeps stored token",
			mutate: func(c *SettingsConfig) {
				c.Provider = ProviderHetzner
				c.HetznerTokenStored = true
			},
		},
		{
			name: "hetzner blank token with nothing stored is rejected",
			mutate: func(c *SettingsConfig) {
				c.Provider = ProviderHetzner
			},
			wantErr: "Hetzner API Token is required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := base
			tt.mutate(&cfg)
			errs := ValidateConfig(cfg)
			if tt.wantErr == "" {
				if len(errs) != 0 {
					t.Fatalf("expected no errors, got %v", errs)
				}
				return
			}
			for _, e := range errs {
				if e == tt.wantErr {
					return
				}
			}
			t.Fatalf("expected error %q, got %v", tt.wantErr, errs)
		})
	}
}

func TestKeepsStoredSecrets(t *testing.T) {
	c := SettingsConfig{AWSAccessKey: "AKIA1", StoredAWSAccessKey: "AKIA1"}
	if !c.KeepsStoredAWSSecret() {
		t.Error("expected blank secret with matching key id to keep stored secret")
	}
	c.AWSSecretKey = "typed"
	if c.KeepsStoredAWSSecret() {
		t.Error("expected a typed secret to replace the stored one")
	}
	if (SettingsConfig{}).KeepsStoredHetznerToken() {
		t.Error("expected no token to keep when nothing is stored")
	}
	if !(SettingsConfig{HetznerTokenStored: true}).KeepsStoredHetznerToken() {
		t.Error("expected blank token to keep stored token")
	}
}

func TestFormatAWSRegionAndParseRegionID(t *testing.T) {
	tests := []struct {
		raw       string
		formatted string
	}{
		{"us-east-1", "us-east-1 (US East (N. Virginia))"},
		{"eu-west-1", "eu-west-1 (Europe (Ireland))"},
		{"eu-south-2", "eu-south-2 (Europe (Spain))"},
		{"ap-northeast-1", "ap-northeast-1 (Asia Pacific (Tokyo))"},
		{"sa-east-1", "sa-east-1 (South America (São Paulo))"},
		{"unknown-region-1", "unknown-region-1"},
		{"", ""},
	}

	for _, tt := range tests {
		if got := FormatAWSRegion(tt.raw); got != tt.formatted {
			t.Errorf("FormatAWSRegion(%q) = %q, want %q", tt.raw, got, tt.formatted)
		}
		if got := ParseRegionID(tt.formatted); got != tt.raw {
			t.Errorf("ParseRegionID(%q) = %q, want %q", tt.formatted, got, tt.raw)
		}
		if got := ParseRegionID(tt.raw); got != tt.raw {
			t.Errorf("ParseRegionID(%q) = %q, want %q", tt.raw, got, tt.raw)
		}
	}

	if got := ParseRegionID("  eu-west-1 (Europe (Ireland))  "); got != "eu-west-1" {
		t.Errorf("ParseRegionID with whitespace = %q, want eu-west-1", got)
	}
	if got := FormatRegionOption(ProviderHetzner, "nbg1"); got != "nbg1" {
		t.Errorf("FormatRegionOption(Hetzner, nbg1) = %q, want nbg1", got)
	}
	if got := FormatRegionOption(ProviderAWS, "us-east-1"); got != "us-east-1 (US East (N. Virginia))" {
		t.Errorf("FormatRegionOption(AWS, us-east-1) = %q", got)
	}
}

func TestAWSRegionOptions(t *testing.T) {
	opts := AWSRegionOptions()
	if len(opts) != len(AWSRegions) {
		t.Fatalf("len(AWSRegionOptions()) = %d, want %d", len(opts), len(AWSRegions))
	}
	for i, id := range AWSRegions {
		if got := ParseRegionID(opts[i]); got != id {
			t.Errorf("ParseRegionID(%q) = %q, want %q", opts[i], got, id)
		}
		if opts[i] == id {
			t.Errorf("expected formatted label with name in parentheses for %q, got %q", id, opts[i])
		}
	}
}
