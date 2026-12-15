package main

import (
	"context"
	"errors"
	"testing"

	"github.com/gonfva/my-own-vpn/internal/credentials"
	"github.com/gonfva/my-own-vpn/internal/ui"
)

// fakeCredsManager is an in-memory credentials.Manager.
type fakeCredsManager struct {
	aws       *credentials.AWSCredentials
	hetzner   *credentials.HetznerCredentials
	loadErr   error
	saveErr   error
	saveCalls int
}

func (f *fakeCredsManager) SaveAWS(_ context.Context, c credentials.AWSCredentials) error {
	f.saveCalls++
	if f.saveErr != nil {
		return f.saveErr
	}
	f.aws = &c
	return nil
}

func (f *fakeCredsManager) LoadAWS(context.Context) (*credentials.AWSCredentials, error) {
	if f.loadErr != nil {
		return nil, f.loadErr
	}
	if f.aws == nil {
		return nil, credentials.ErrNotFound
	}
	return f.aws, nil
}

func (f *fakeCredsManager) DeleteAWS(context.Context) error { f.aws = nil; return nil }

func (f *fakeCredsManager) SaveHetzner(_ context.Context, c credentials.HetznerCredentials) error {
	f.saveCalls++
	if f.saveErr != nil {
		return f.saveErr
	}
	f.hetzner = &c
	return nil
}

func (f *fakeCredsManager) LoadHetzner(context.Context) (*credentials.HetznerCredentials, error) {
	if f.loadErr != nil {
		return nil, f.loadErr
	}
	if f.hetzner == nil {
		return nil, credentials.ErrNotFound
	}
	return f.hetzner, nil
}

func (f *fakeCredsManager) DeleteHetzner(context.Context) error { f.hetzner = nil; return nil }

func (f *fakeCredsManager) HasCredentials(_ context.Context, provider string) bool {
	switch provider {
	case credentials.ProviderAWS:
		return f.aws != nil
	case credentials.ProviderHetzner:
		return f.hetzner != nil
	}
	return false
}

func TestWithStoredCredentials_NothingStored(t *testing.T) {
	cfg := withStoredCredentials(context.Background(), &fakeCredsManager{}, ui.DefaultSettingsConfig())

	if cfg.StoredAWSAccessKey != "" || cfg.HetznerTokenStored || cfg.AWSAccessKey != "" {
		t.Errorf("expected nothing marked as stored, got %+v", cfg)
	}
}

func TestWithStoredCredentials_NeverCopiesSecrets(t *testing.T) {
	mgr := &fakeCredsManager{
		aws:     &credentials.AWSCredentials{AccessKeyID: "AKIASTORED", SecretAccessKey: "topsecret"},
		hetzner: &credentials.HetznerCredentials{APIToken: "hetznersecret"},
	}

	cfg := withStoredCredentials(context.Background(), mgr, ui.DefaultSettingsConfig())

	if cfg.AWSAccessKey != "AKIASTORED" || cfg.StoredAWSAccessKey != "AKIASTORED" {
		t.Errorf("expected access key id to be pre-filled, got %+v", cfg)
	}
	if !cfg.HetznerTokenStored {
		t.Error("expected Hetzner token to be marked as stored")
	}
	if cfg.AWSSecretKey != "" || cfg.HetznerToken != "" {
		t.Error("secrets must never be copied into the settings form")
	}
}

func TestWithStoredCredentials_LoadErrorMeansNotStored(t *testing.T) {
	mgr := &fakeCredsManager{loadErr: errors.New("keychain locked")}
	in := ui.DefaultSettingsConfig()
	in.StoredAWSAccessKey = "stale"
	in.HetznerTokenStored = true

	cfg := withStoredCredentials(context.Background(), mgr, in)

	if cfg.StoredAWSAccessKey != "" || cfg.HetznerTokenStored {
		t.Errorf("expected unreadable store to be reported as empty, got %+v", cfg)
	}
}

func TestSaveCredentials(t *testing.T) {
	stored := credentials.AWSCredentials{AccessKeyID: "AKIASTORED", SecretAccessKey: "oldsecret"}

	t.Run("aws blank secret keeps stored pair", func(t *testing.T) {
		mgr := &fakeCredsManager{aws: &stored}
		err := saveCredentials(context.Background(), mgr, ui.SettingsConfig{
			Provider: ui.ProviderAWS, AWSAccessKey: "AKIASTORED", StoredAWSAccessKey: "AKIASTORED",
		})
		if err != nil {
			t.Fatal(err)
		}
		if mgr.saveCalls != 0 || mgr.aws.SecretAccessKey != "oldsecret" {
			t.Errorf("expected stored credentials untouched, saves=%d creds=%+v", mgr.saveCalls, mgr.aws)
		}
	})

	t.Run("aws new secret replaces stored pair", func(t *testing.T) {
		mgr := &fakeCredsManager{aws: &stored}
		err := saveCredentials(context.Background(), mgr, ui.SettingsConfig{
			Provider: ui.ProviderAWS, AWSAccessKey: "AKIANEW", AWSSecretKey: "newsecret", StoredAWSAccessKey: "AKIASTORED",
		})
		if err != nil {
			t.Fatal(err)
		}
		if mgr.aws.AccessKeyID != "AKIANEW" || mgr.aws.SecretAccessKey != "newsecret" {
			t.Errorf("expected new credentials stored, got %+v", mgr.aws)
		}
	})

	t.Run("hetzner blank token keeps stored token", func(t *testing.T) {
		mgr := &fakeCredsManager{hetzner: &credentials.HetznerCredentials{APIToken: "old"}}
		err := saveCredentials(context.Background(), mgr, ui.SettingsConfig{
			Provider: ui.ProviderHetzner, HetznerTokenStored: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if mgr.saveCalls != 0 || mgr.hetzner.APIToken != "old" {
			t.Errorf("expected stored token untouched, saves=%d", mgr.saveCalls)
		}
	})

	t.Run("hetzner new token is saved", func(t *testing.T) {
		mgr := &fakeCredsManager{}
		err := saveCredentials(context.Background(), mgr, ui.SettingsConfig{
			Provider: ui.ProviderHetzner, HetznerToken: "new",
		})
		if err != nil {
			t.Fatal(err)
		}
		if mgr.hetzner == nil || mgr.hetzner.APIToken != "new" {
			t.Errorf("expected new token stored, got %+v", mgr.hetzner)
		}
	})

	t.Run("store error is returned", func(t *testing.T) {
		mgr := &fakeCredsManager{saveErr: errors.New("disk full")}
		err := saveCredentials(context.Background(), mgr, ui.SettingsConfig{
			Provider: ui.ProviderHetzner, HetznerToken: "new",
		})
		if err == nil {
			t.Fatal("expected error")
		}
	})
}
