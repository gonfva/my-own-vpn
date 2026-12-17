// Package aws implements the cloud provider interface for Amazon Web Services.
package aws

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/gonfva/my-own-vpn/internal/provider"
)

// Common errors returned by the AWS provider
var (
	ErrInvalidCredentials = errors.New("invalid AWS credentials")
	ErrNotProvisioned     = errors.New("no infrastructure provisioned")
	ErrNotImplemented     = errors.New("not implemented")
)

// Provider implements the provider.Provider interface for AWS.
type Provider struct {
	cfg       aws.Config
	ec2Client *ec2.Client
	stsClient *sts.Client
	region    string

	// Session ID for tagging and identifying resources
	sessionID string

	// Track created resources for cleanup (will be populated by Provision)
	vpcID             string
	internetGatewayID string
	subnetID          string
	routeTableID      string
	securityGroupID   string
	instanceID        string
	keyPairName       string

	// Cached server info for GetStatus
	serverPublicKey string
	serverPublicIP  string
}

// New creates a new AWS provider with the given credentials and region.
// If region is empty, it defaults to "us-east-1".
func New(ctx context.Context, accessKey, secretKey, region string) (*Provider, error) {
	if region == "" {
		region = "us-east-1"
	}

	cfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion(region),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(
			accessKey,
			secretKey,
			"", // session token (empty for long-term credentials)
		)),
		// Disable shared config to avoid picking up local credentials
		awsconfig.WithSharedConfigProfile(""),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to load AWS config: %w", err)
	}

	return &Provider{
		cfg:       cfg,
		ec2Client: ec2.NewFromConfig(cfg),
		stsClient: sts.NewFromConfig(cfg),
		region:    region,
	}, nil
}

// ValidateCredentials verifies that the configured AWS credentials are valid
// by calling the STS GetCallerIdentity API.
func (p *Provider) ValidateCredentials(ctx context.Context) error {
	_, err := p.stsClient.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidCredentials, err)
	}
	return nil
}

// ListRegions returns the available AWS regions.
func (p *Provider) ListRegions(ctx context.Context) ([]provider.Region, error) {
	output, err := p.ec2Client.DescribeRegions(ctx, &ec2.DescribeRegionsInput{
		AllRegions: aws.Bool(false), // Only include opted-in regions
	})
	if err != nil {
		return nil, fmt.Errorf("failed to describe regions: %w", err)
	}

	regions := make([]provider.Region, 0, len(output.Regions))
	for _, r := range output.Regions {
		if r.RegionName != nil {
			regions = append(regions, provider.Region{
				ID:   *r.RegionName,
				Name: RegionDisplayName(*r.RegionName),
			})
		}
	}

	return regions, nil
}

// Provision creates all necessary AWS infrastructure for a VPN server.
// It creates networking resources, launches an EC2 instance with WireGuard,
// and waits for the server to be ready.
func (p *Provider) Provision(ctx context.Context, cfg provider.ProvisionConfig) (*provider.ServerInfo, error) {
	// Generate a unique session ID for this provisioning session
	sessionID, err := generateSessionID()
	if err != nil {
		return nil, fmt.Errorf("failed to generate session ID: %w", err)
	}
	p.sessionID = sessionID

	// Check the key before creating anything: it goes into the setup script.
	if err := provider.ValidateWireGuardPublicKey(cfg.ClientPublicKey); err != nil {
		return nil, err
	}

	instanceType := cfg.InstanceType
	if instanceType == "" {
		instanceType = defaultInstanceType
	}

	log.Printf("[aws] Starting provisioning (session=%s, region=%s, instanceType=%s)", p.sessionID, p.region, instanceType)

	// Step 1: Create networking infrastructure (VPC, IGW, Subnet, Route Table, Security Group).
	// The subnet goes in an Availability Zone that offers the instance type.
	log.Printf("[aws] Step 1/5: Creating networking infrastructure...")
	if err := p.createNetworking(ctx, instanceType); err != nil {
		// Attempt to clean up any partially created resources
		log.Printf("[aws] Networking creation failed, cleaning up: %v", err)
		_ = p.deleteNetworking(ctx)
		_ = clearState()
		return nil, fmt.Errorf("failed to create networking: %w", err)
	}

	// Save state after networking is created
	if err := p.saveState(); err != nil {
		// Log but don't fail - state persistence is for recovery
		log.Printf("[aws] Warning: failed to save state: %v", err)
	}

	// Step 2: Launch EC2 instance with WireGuard user-data
	log.Printf("[aws] Step 2/5: Launching EC2 instance...")
	if err := p.launchInstance(ctx, instanceType, cfg.ClientPublicKey); err != nil {
		// Clean up on failure
		log.Printf("[aws] Instance launch failed, cleaning up: %v", err)
		_ = p.deleteKeyPair(ctx)
		_ = p.deleteNetworking(ctx)
		_ = clearState()
		return nil, fmt.Errorf("failed to launch instance: %w", err)
	}

	// Save state after instance is launched
	if err := p.saveState(); err != nil {
		log.Printf("[aws] Warning: failed to save state: %v", err)
	}

	// Step 3: Wait for instance to be running
	log.Printf("[aws] Step 3/5: Waiting for instance %s to reach running state...", p.instanceID)
	if err := p.waitForInstanceRunning(ctx); err != nil {
		// Clean up on failure
		log.Printf("[aws] Instance failed to start, cleaning up: %v", err)
		_ = p.terminateInstance(ctx)
		_ = p.deleteKeyPair(ctx)
		_ = p.deleteNetworking(ctx)
		_ = clearState()
		return nil, fmt.Errorf("failed waiting for instance: %w", err)
	}

	// Step 4: Get the public IP
	log.Printf("[aws] Step 4/5: Fetching public IP for instance %s...", p.instanceID)
	publicIP, err := p.getInstancePublicIP(ctx)
	if err != nil {
		// Clean up on failure
		log.Printf("[aws] Failed to fetch public IP, cleaning up: %v", err)
		_ = p.terminateInstance(ctx)
		_ = p.deleteKeyPair(ctx)
		_ = p.deleteNetworking(ctx)
		_ = clearState()
		return nil, fmt.Errorf("failed to get public IP: %w", err)
	}
	p.serverPublicIP = publicIP
	log.Printf("[aws] Instance %s is running at %s", p.instanceID, publicIP)

	// Step 5: Wait for WireGuard to be ready and get the public key
	log.Printf("[aws] Step 5/5: Waiting for WireGuard setup on instance %s...", p.instanceID)
	pubKey, err := p.waitForWireGuardReady(ctx)
	if err != nil {
		// Clean up on failure
		log.Printf("[aws] WireGuard setup failed, cleaning up resources: %v", err)
		_ = p.terminateInstance(ctx)
		_ = p.deleteKeyPair(ctx)
		_ = p.deleteNetworking(ctx)
		_ = clearState()
		return nil, fmt.Errorf("failed waiting for WireGuard: %w", err)
	}
	p.serverPublicKey = pubKey
	log.Printf("[aws] Provisioning complete (instance=%s, ip=%s)", p.instanceID, publicIP)

	// Save final state
	if err := p.saveState(); err != nil {
		log.Printf("[aws] Warning: failed to save state: %v", err)
	}

	return &provider.ServerInfo{
		PublicIP:        publicIP,
		WireGuardPort:   wireGuardPort,
		ServerPublicKey: pubKey,
	}, nil
}

// Deprovision tears down all AWS infrastructure created by Provision.
// It terminates the EC2 instance, deletes the key pair, and cleans up all networking resources.
func (p *Provider) Deprovision(ctx context.Context) error {
	if p.instanceID == "" && p.vpcID == "" {
		return ErrNotProvisioned
	}

	log.Printf("[aws] Starting deprovisioning...")

	var errs []error

	// Step 1: Terminate EC2 instance (must be done before networking cleanup)
	log.Printf("[aws] Step 1/3: Terminating EC2 instance...")
	if err := p.terminateInstance(ctx); err != nil {
		errs = append(errs, fmt.Errorf("terminate instance: %w", err))
	}

	// Step 2: Delete key pair
	log.Printf("[aws] Step 2/3: Deleting key pair...")
	if err := p.deleteKeyPair(ctx); err != nil {
		errs = append(errs, fmt.Errorf("delete key pair: %w", err))
	}

	// Step 3: Delete networking resources
	log.Printf("[aws] Step 3/3: Cleaning up networking infrastructure...")
	if err := p.deleteNetworking(ctx); err != nil {
		errs = append(errs, fmt.Errorf("delete networking: %w", err))
	}

	// Clear cached server info
	p.serverPublicKey = ""
	p.serverPublicIP = ""
	p.sessionID = ""

	// Clear persisted state
	if err := clearState(); err != nil {
		errs = append(errs, fmt.Errorf("clear state: %w", err))
	}

	if len(errs) > 0 {
		return fmt.Errorf("failed to deprovision: %v", errs)
	}

	log.Printf("[aws] Deprovisioning complete")
	return nil
}

// GetStatus returns the current status of the provisioned infrastructure.
func (p *Provider) GetStatus(ctx context.Context) (*provider.InfraStatus, error) {
	if p.instanceID == "" {
		return &provider.InfraStatus{
			State:   provider.StateNotFound,
			Message: "No infrastructure provisioned",
		}, nil
	}

	// Get the instance state
	state, err := p.getInstanceState(ctx)
	if err != nil {
		return &provider.InfraStatus{
			State:   provider.StateError,
			Message: fmt.Sprintf("Failed to get instance state: %v", err),
		}, nil
	}

	// Map EC2 instance state to InfraStatus
	switch state {
	case "pending":
		return &provider.InfraStatus{
			State:   provider.StateProvisioning,
			Message: "Instance is starting",
		}, nil
	case "running":
		return &provider.InfraStatus{
			State:   provider.StateRunning,
			Message: fmt.Sprintf("Instance running at %s", p.serverPublicIP),
		}, nil
	case "stopping", "stopped":
		return &provider.InfraStatus{
			State:   provider.StateStopped,
			Message: "Instance is stopped",
		}, nil
	case "shutting-down", "terminated":
		return &provider.InfraStatus{
			State:   provider.StateNotFound,
			Message: "Instance has been terminated",
		}, nil
	default:
		return &provider.InfraStatus{
			State:   provider.StateError,
			Message: fmt.Sprintf("Unknown instance state: %s", state),
		}, nil
	}
}

// EstimateCost returns an estimate of the hourly cost for the given config.
func (p *Provider) EstimateCost(cfg provider.ProvisionConfig) provider.CostEstimate {
	// Approximate hourly costs for common instance types (USD, us-east-1)
	// These are estimates and may vary by region
	costs := map[string]float64{
		"t3.micro":  0.0104,
		"t3.small":  0.0208,
		"t3.medium": 0.0416,
		"t2.micro":  0.0116,
		"t2.small":  0.023,
		"t2.medium": 0.0464,
	}

	rate, ok := costs[cfg.InstanceType]
	if !ok {
		// Default to t3.micro cost if instance type is unknown
		rate = 0.0104
	}

	return provider.CostEstimate{
		HourlyRate: rate,
		Currency:   "USD",
	}
}

// RegionDisplayName returns a human-readable name for an AWS region.
// If the region ID is not recognized, it returns regionID unchanged.
func RegionDisplayName(regionID string) string {
	names := map[string]string{
		"us-east-1":      "US East (N. Virginia)",
		"us-east-2":      "US East (Ohio)",
		"us-west-1":      "US West (N. California)",
		"us-west-2":      "US West (Oregon)",
		"af-south-1":     "Africa (Cape Town)",
		"ap-east-1":      "Asia Pacific (Hong Kong)",
		"ap-south-1":     "Asia Pacific (Mumbai)",
		"ap-south-2":     "Asia Pacific (Hyderabad)",
		"ap-southeast-1": "Asia Pacific (Singapore)",
		"ap-southeast-2": "Asia Pacific (Sydney)",
		"ap-southeast-3": "Asia Pacific (Jakarta)",
		"ap-southeast-4": "Asia Pacific (Melbourne)",
		"ap-northeast-1": "Asia Pacific (Tokyo)",
		"ap-northeast-2": "Asia Pacific (Seoul)",
		"ap-northeast-3": "Asia Pacific (Osaka)",
		"ca-central-1":   "Canada (Central)",
		"ca-west-1":      "Canada (Calgary)",
		"eu-central-1":   "Europe (Frankfurt)",
		"eu-central-2":   "Europe (Zurich)",
		"eu-west-1":      "Europe (Ireland)",
		"eu-west-2":      "Europe (London)",
		"eu-west-3":      "Europe (Paris)",
		"eu-south-1":     "Europe (Milan)",
		"eu-south-2":     "Europe (Spain)",
		"eu-north-1":     "Europe (Stockholm)",
		"il-central-1":   "Israel (Tel Aviv)",
		"me-south-1":     "Middle East (Bahrain)",
		"me-central-1":   "Middle East (UAE)",
		"sa-east-1":      "South America (São Paulo)",
	}

	if name, ok := names[regionID]; ok {
		return name
	}
	return regionID
}

// FormatRegion formats an AWS region ID with its human-readable name in
// parentheses, e.g. "us-east-1 (US East (N. Virginia))". Unknown or empty
// region IDs are returned unchanged.
func FormatRegion(regionID string) string {
	if regionID == "" {
		return ""
	}
	name := RegionDisplayName(regionID)
	if name == regionID {
		return regionID
	}
	return fmt.Sprintf("%s (%s)", regionID, name)
}

// CleanupOrphaned finds and cleans up any orphaned resources that may have been
// left behind due to a crash or improper shutdown. It first checks for persisted
// state, then falls back to discovering resources by tags.
func (p *Provider) CleanupOrphaned(ctx context.Context) error {
	// First, try to load state from disk
	loaded, err := p.LoadExistingState()
	if err != nil {
		return fmt.Errorf("failed to load existing state: %w", err)
	}

	// If no state was loaded, try to find resources by tags
	if !loaded {
		if err := p.findResourcesByTag(ctx); err != nil {
			return fmt.Errorf("failed to find resources by tag: %w", err)
		}
	}

	// If no resources found, nothing to clean up
	if !p.HasProvisionedResources() {
		return nil
	}

	// Deprovision found resources
	return p.Deprovision(ctx)
}

// GetSessionID returns the current session ID.
func (p *Provider) GetSessionID() string {
	return p.sessionID
}

// Ensure Provider implements provider.Provider at compile time
var _ provider.Provider = (*Provider)(nil)
