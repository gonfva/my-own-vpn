package credentials

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTempFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("failed to write %s: %v", name, err)
	}
	return p
}

func TestLoadAWSProfilesFromFiles_ConfigAndCredentialsMerged(t *testing.T) {
	dir := t.TempDir()

	cfgPath := writeTempFile(t, dir, "config", `
# Global default profile
[default]
region = us-west-2
output = json

[profile work]
region = eu-west-1

[profile inline-creds]
region = eu-south-2
aws_access_key_id = AKIAINLINE1234567890
aws_secret_access_key = inline+secret/key=with=equals

[profile sso-only]
region = us-east-1
sso_start_url = https://example.awsapps.com/start

[sso-session my-sso]
sso_start_url = https://example.awsapps.com/start
sso_region = us-east-1
`)

	credsPath := writeTempFile(t, dir, "credentials", `
; Credentials file
[default]
aws_access_key_id = AKIADEFAULT123456789
aws_secret_access_key = defaultSecretKey1234567890

[work]
aws_access_key_id = AKIAWORK123456789012
aws_secret_access_key = workSecretKey1234567890123

[creds-only]
aws_access_key_id = AKIAREDSONLY12345678
aws_secret_access_key = credsOnlySecret12345678901

[incomplete]
aws_access_key_id = AKIAINCOMPLETE123456
`)

	profiles, err := LoadAWSProfilesFromFiles(cfgPath, credsPath)
	if err != nil {
		t.Fatalf("LoadAWSProfilesFromFiles() returned error: %v", err)
	}

	// Expected order: default first, then alphabetical (creds-only, inline-creds, work)
	// sso-only, my-sso, and incomplete should be excluded.
	want := []AWSProfile{
		{
			Name:            "default",
			AccessKeyID:     "AKIADEFAULT123456789",
			SecretAccessKey: "defaultSecretKey1234567890",
			Region:          "us-west-2",
		},
		{
			Name:            "creds-only",
			AccessKeyID:     "AKIAREDSONLY12345678",
			SecretAccessKey: "credsOnlySecret12345678901",
			Region:          "",
		},
		{
			Name:            "inline-creds",
			AccessKeyID:     "AKIAINLINE1234567890",
			SecretAccessKey: "inline+secret/key=with=equals",
			Region:          "eu-south-2",
		},
		{
			Name:            "work",
			AccessKeyID:     "AKIAWORK123456789012",
			SecretAccessKey: "workSecretKey1234567890123",
			Region:          "eu-west-1",
		},
	}

	if len(profiles) != len(want) {
		t.Fatalf("got %d profiles, want %d: %+v", len(profiles), len(want), profiles)
	}

	for i, w := range want {
		got := profiles[i]
		if got != w {
			t.Errorf("profiles[%d] = %+v, want %+v", i, got, w)
		}
	}
}

func TestLoadAWSProfilesFromFiles_CredentialsOverrideConfig(t *testing.T) {
	dir := t.TempDir()

	cfgPath := writeTempFile(t, dir, "config", `
[profile prod]
region = eu-central-1
aws_access_key_id = AKIAOLDKEY
aws_secret_access_key = oldsecret
`)

	credsPath := writeTempFile(t, dir, "credentials", `
[prod]
aws_access_key_id = AKIANEWKEY
aws_secret_access_key = newsecret
`)

	profiles, err := LoadAWSProfilesFromFiles(cfgPath, credsPath)
	if err != nil {
		t.Fatalf("LoadAWSProfilesFromFiles() returned error: %v", err)
	}
	if len(profiles) != 1 {
		t.Fatalf("expected 1 profile, got %d", len(profiles))
	}

	got := profiles[0]
	if got.AccessKeyID != "AKIANEWKEY" || got.SecretAccessKey != "newsecret" || got.Region != "eu-central-1" {
		t.Errorf("unexpected merged profile: %+v", got)
	}
}

func TestLoadAWSProfilesFromFiles_MissingFilesGraceful(t *testing.T) {
	dir := t.TempDir()
	missingCfg := filepath.Join(dir, "nonexistent-config")
	missingCreds := filepath.Join(dir, "nonexistent-credentials")

	profiles, err := LoadAWSProfilesFromFiles(missingCfg, missingCreds)
	if err != nil {
		t.Fatalf("expected nil error for missing files, got: %v", err)
	}
	if len(profiles) != 0 {
		t.Errorf("expected 0 profiles for missing files, got %d", len(profiles))
	}
}

func TestLoadAWSProfilesFromFiles_DirectoryReturnsError(t *testing.T) {
	dir := t.TempDir()
	_, err := LoadAWSProfilesFromFiles(dir, "")
	if err == nil {
		t.Fatal("expected error when config path is a directory")
	}
}

func TestDefaultAWSConfigPaths_EnvOverrides(t *testing.T) {
	dir := t.TempDir()
	cfgFile := filepath.Join(dir, "my-config")
	credsFile := filepath.Join(dir, "my-creds")

	t.Setenv("AWS_CONFIG_FILE", cfgFile)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", credsFile)

	gotCfg, gotCreds, err := DefaultAWSConfigPaths()
	if err != nil {
		t.Fatalf("DefaultAWSConfigPaths() returned error: %v", err)
	}
	if gotCfg != cfgFile {
		t.Errorf("configPath = %q, want %q", gotCfg, cfgFile)
	}
	if gotCreds != credsFile {
		t.Errorf("credentialsPath = %q, want %q", gotCreds, credsFile)
	}
}

func TestAWSProfile_HasCredentials(t *testing.T) {
	if (AWSProfile{Name: "a"}).HasCredentials() {
		t.Error("expected empty profile to have no credentials")
	}
	if (AWSProfile{Name: "a", AccessKeyID: "AKIA"}).HasCredentials() {
		t.Error("expected profile missing secret to have no credentials")
	}
	if (AWSProfile{Name: "a", SecretAccessKey: "secret"}).HasCredentials() {
		t.Error("expected profile missing access key to have no credentials")
	}
	if !(AWSProfile{Name: "a", AccessKeyID: "AKIA", SecretAccessKey: "secret"}).HasCredentials() {
		t.Error("expected complete profile to have credentials")
	}
}
