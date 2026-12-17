package credentials

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// maxAWSConfigFileSize bounds reads of ~/.aws/config and ~/.aws/credentials to
// prevent excessive memory usage on unexpectedly large files.
const maxAWSConfigFileSize = 1 << 20 // 1 MiB

// AWSProfile represents a profile parsed from AWS shared configuration
// (~/.aws/config) and/or shared credentials (~/.aws/credentials) files.
type AWSProfile struct {
	Name            string
	AccessKeyID     string
	SecretAccessKey string
	Region          string
}

// HasCredentials reports whether the profile has both an Access Key ID and a
// Secret Access Key.
func (p AWSProfile) HasCredentials() bool {
	return p.AccessKeyID != "" && p.SecretAccessKey != ""
}

// DefaultAWSConfigPaths returns the paths to the AWS shared config and
// credentials files, honoring AWS_CONFIG_FILE and AWS_SHARED_CREDENTIALS_FILE
// when set and falling back to ~/.aws/config and ~/.aws/credentials.
func DefaultAWSConfigPaths() (configPath, credentialsPath string, err error) {
	configPath = strings.TrimSpace(os.Getenv("AWS_CONFIG_FILE"))
	credentialsPath = strings.TrimSpace(os.Getenv("AWS_SHARED_CREDENTIALS_FILE"))

	if configPath == "" || credentialsPath == "" {
		homeDir, homeErr := os.UserHomeDir()
		if homeErr != nil {
			return "", "", fmt.Errorf("failed to resolve home directory: %w", homeErr)
		}
		if configPath == "" {
			configPath = filepath.Join(homeDir, ".aws", "config")
		}
		if credentialsPath == "" {
			credentialsPath = filepath.Join(homeDir, ".aws", "credentials")
		}
	}

	return filepath.Clean(configPath), filepath.Clean(credentialsPath), nil
}

// LoadAWSProfiles loads AWS profiles that have static credentials from the
// default ~/.aws/config and ~/.aws/credentials files. Missing files are
// ignored and result in an empty slice without error.
func LoadAWSProfiles() ([]AWSProfile, error) {
	configPath, credentialsPath, err := DefaultAWSConfigPaths()
	if err != nil {
		return nil, err
	}
	return LoadAWSProfilesFromFiles(configPath, credentialsPath)
}

// LoadAWSProfilesFromFiles parses AWS profiles from the given config and
// credentials files, merging entries by profile name. Missing files are
// skipped gracefully. Only profiles with both an Access Key ID and a Secret
// Access Key are returned, sorted with "default" first and remaining profiles
// alphabetically.
func LoadAWSProfilesFromFiles(configPath, credentialsPath string) ([]AWSProfile, error) {
	merged := make(map[string]*AWSProfile)

	if configPath != "" {
		if err := parseAWSINIFile(filepath.Clean(configPath), true, merged); err != nil {
			return nil, err
		}
	}
	if credentialsPath != "" {
		if err := parseAWSINIFile(filepath.Clean(credentialsPath), false, merged); err != nil {
			return nil, err
		}
	}

	profiles := make([]AWSProfile, 0, len(merged))
	for _, p := range merged {
		if p.HasCredentials() {
			profiles = append(profiles, *p)
		}
	}

	sort.Slice(profiles, func(i, j int) bool {
		if profiles[i].Name == "default" {
			return true
		}
		if profiles[j].Name == "default" {
			return false
		}
		return profiles[i].Name < profiles[j].Name
	})

	return profiles, nil
}

func parseAWSINIFile(path string, isConfigFile bool, profiles map[string]*AWSProfile) error {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("failed to stat AWS file %s: %w", filepath.Base(path), err)
	}
	if info.IsDir() {
		return fmt.Errorf("AWS file %s is a directory", filepath.Base(path))
	}

	// #nosec G304 -- Path is resolved from DefaultAWSConfigPaths or explicit caller path and cleaned.
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("failed to open AWS file %s: %w", filepath.Base(path), err)
	}
	defer f.Close()

	return parseAWSINI(io.LimitReader(f, maxAWSConfigFileSize), isConfigFile, profiles)
}

func parseAWSINI(r io.Reader, isConfigFile bool, profiles map[string]*AWSProfile) error {
	scanner := bufio.NewScanner(r)
	var current *AWSProfile

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}

		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section := strings.TrimSpace(line[1 : len(line)-1])
			name, ok := parseProfileSectionName(section, isConfigFile)
			if !ok {
				current = nil
				continue
			}
			p, exists := profiles[name]
			if !exists {
				p = &AWSProfile{Name: name}
				profiles[name] = p
			}
			current = p
			continue
		}

		if current == nil {
			continue
		}

		key, val, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		val = strings.TrimSpace(val)
		if val == "" {
			continue
		}

		switch key {
		case "aws_access_key_id":
			current.AccessKeyID = val
		case "aws_secret_access_key":
			current.SecretAccessKey = val
		case "region":
			current.Region = val
		}
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("failed to read AWS config: %w", err)
	}
	return nil
}

// parseProfileSectionName extracts the profile name from an INI section header.
// In ~/.aws/config, profiles are "[default]" or "[profile <name>]"; non-profile
// sections such as "[sso-session ...]" or "[services ...]" are ignored.
// In ~/.aws/credentials, every non-empty section "[<name>]" is a profile name.
func parseProfileSectionName(section string, isConfigFile bool) (string, bool) {
	if section == "" {
		return "", false
	}
	if !isConfigFile {
		return section, true
	}
	if section == "default" {
		return "default", true
	}
	fields := strings.Fields(section)
	if len(fields) >= 2 && fields[0] == "profile" {
		// Rejoin in case profile name contained spaces after "profile"
		name := strings.TrimSpace(strings.TrimPrefix(section, "profile"))
		if name != "" {
			return name, true
		}
	}
	return "", false
}
