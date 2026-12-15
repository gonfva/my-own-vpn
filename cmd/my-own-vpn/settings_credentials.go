package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gonfva/my-own-vpn/internal/credentials"
	"github.com/gonfva/my-own-vpn/internal/ui"
)

// withStoredCredentials marks in cfg which credentials are already in the
// credential store. Only the non-secret AWS Access Key ID is copied into the
// form; secrets stay in the store (see ui.SettingsConfig).
// A store that cannot be read is reported as holding nothing, so the user is
// asked to enter credentials again rather than being blocked.
func withStoredCredentials(ctx context.Context, mgr credentials.Manager, cfg ui.SettingsConfig) ui.SettingsConfig {
	cfg.StoredAWSAccessKey = ""
	cfg.HetznerTokenStored = false

	awsCreds, err := mgr.LoadAWS(ctx)
	switch {
	case err == nil && awsCreds != nil && awsCreds.AccessKeyID != "" && awsCreds.SecretAccessKey != "":
		cfg.AWSAccessKey = awsCreds.AccessKeyID
		cfg.StoredAWSAccessKey = awsCreds.AccessKeyID
	case err != nil && !errors.Is(err, credentials.ErrNotFound):
		fmt.Printf("Failed to load stored AWS credentials: %v\n", err)
	}

	hetznerCreds, err := mgr.LoadHetzner(ctx)
	switch {
	case err == nil && !hetznerCreds.IsEmpty():
		cfg.HetznerTokenStored = true
	case err != nil && !errors.Is(err, credentials.ErrNotFound):
		fmt.Printf("Failed to load stored Hetzner credentials: %v\n", err)
	}

	return cfg
}

// saveCredentials stores the credentials entered in the settings form for the
// selected provider. A secret left blank keeps the stored one; ValidateConfig
// has already ensured that is allowed.
func saveCredentials(ctx context.Context, mgr credentials.Manager, cfg ui.SettingsConfig) error {
	switch strings.ToLower(cfg.Provider) {
	case credentials.ProviderAWS:
		if cfg.KeepsStoredAWSSecret() || cfg.AWSSecretKey == "" {
			return nil
		}
		if err := mgr.SaveAWS(ctx, credentials.AWSCredentials{
			AccessKeyID:     cfg.AWSAccessKey,
			SecretAccessKey: cfg.AWSSecretKey,
		}); err != nil {
			return fmt.Errorf("failed to save AWS credentials: %w", err)
		}
	case credentials.ProviderHetzner:
		if cfg.HetznerToken == "" {
			return nil
		}
		if err := mgr.SaveHetzner(ctx, credentials.HetznerCredentials{
			APIToken: cfg.HetznerToken,
		}); err != nil {
			return fmt.Errorf("failed to save Hetzner credentials: %w", err)
		}
	}
	return nil
}
