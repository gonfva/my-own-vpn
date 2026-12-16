package aws

import (
	"context"
	"encoding/base64"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/gonfva/my-own-vpn/internal/provider"
)

// Instance constants
const (
	// defaultInstanceType is the default EC2 instance type
	defaultInstanceType = "t3.micro"

	// instanceWaitTimeout is the maximum time to wait for instance operations
	instanceWaitTimeout = 10 * time.Minute

	// wireGuardReadyTimeout is the maximum time to wait for WireGuard to be ready
	wireGuardReadyTimeout = 5 * time.Minute

	// wireGuardPollInterval is how often to check if WireGuard is ready
	wireGuardPollInterval = 10 * time.Second

	// Console output markers emitted by the user-data script and cloud-init.
	wireGuardReadyMarker  = "WIREGUARD_READY=true"
	wireGuardFailedMarker = "WIREGUARD_FAILED=true"
	wireGuardErrorPrefix  = "WIREGUARD_ERROR="
	cloudInitFailedMarker = "Failed to run module scripts_user"
)

// generateUserData returns the cloud-init script to install and configure WireGuard.
// The script generates keys on the instance, adds the client as the server's
// only peer, and prints the server public key to the console.
// On failure, the ERR trap emits failure markers to the console so the client
// can abort early and clean up instead of waiting for the readiness timeout.
// clientPublicKey must have passed provider.ValidateWireGuardPublicKey.
func generateUserData(clientPublicKey string) string {
	script := `#!/bin/bash
set -eo pipefail

# Log output for debugging
exec > >(tee /var/log/wireguard-setup.log) 2>&1

on_error() {
    local exit_code=$?
    local line_no=$1
    echo "WIREGUARD_ERROR=Setup failed at line $line_no (exit code $exit_code)"
    echo "WIREGUARD_FAILED=true"
    exit "$exit_code"
}
trap 'on_error $LINENO' ERR

echo "Starting WireGuard setup..."

# Install WireGuard
apt-get update
apt-get install -y wireguard

# Generate server keys
wg genkey | tee /etc/wireguard/server_private.key | wg pubkey > /etc/wireguard/server_public.key
chmod 600 /etc/wireguard/server_private.key

# Get server private key and primary egress network interface
SERVER_PRIVATE=$(cat /etc/wireguard/server_private.key)
PRIMARY_IFACE=$(ip route show default | awk '{print $5; exit}')
echo "Using primary network interface: $PRIMARY_IFACE"

# Create WireGuard config
cat > /etc/wireguard/wg0.conf << 'WGEOF'
[Interface]
Address = SERVER_ADDRESS_PLACEHOLDER
ListenPort = 51820
PrivateKey = PRIVATE_KEY_PLACEHOLDER
PostUp = iptables -A FORWARD -i wg0 -j ACCEPT; iptables -A FORWARD -o wg0 -j ACCEPT; iptables -t nat -A POSTROUTING -o PRIMARY_IFACE_PLACEHOLDER -j MASQUERADE; iptables -t mangle -A FORWARD -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu
PostDown = iptables -D FORWARD -i wg0 -j ACCEPT; iptables -D FORWARD -o wg0 -j ACCEPT; iptables -t nat -D POSTROUTING -o PRIMARY_IFACE_PLACEHOLDER -j MASQUERADE; iptables -t mangle -D FORWARD -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu

[Peer]
PublicKey = CLIENT_PUBLIC_KEY_PLACEHOLDER
AllowedIPs = CLIENT_ADDRESS_PLACEHOLDER
WGEOF

# Replace placeholders with actual private key and egress interface
sed -i "s|PRIVATE_KEY_PLACEHOLDER|$SERVER_PRIVATE|g" /etc/wireguard/wg0.conf
sed -i "s|PRIMARY_IFACE_PLACEHOLDER|$PRIMARY_IFACE|g" /etc/wireguard/wg0.conf
chmod 600 /etc/wireguard/wg0.conf

# Enable IP forwarding
echo "net.ipv4.ip_forward=1" > /etc/sysctl.d/99-wireguard.conf
sysctl -w net.ipv4.ip_forward=1

# Start WireGuard
systemctl enable wg-quick@wg0
systemctl start wg-quick@wg0

# Print the public key and readiness marker to stdout. The exec/tee above
# sends stdout to both the log file and the instance console, which the
# client polls via GetConsoleOutput. Do not redirect these to a file only.
SERVER_PUBKEY=$(cat /etc/wireguard/server_public.key)
echo "WIREGUARD_PUBKEY=$SERVER_PUBKEY"
echo "WIREGUARD_READY=true"
echo "WireGuard setup complete!"
`
	return strings.NewReplacer(
		"SERVER_ADDRESS_PLACEHOLDER", provider.ServerTunnelAddress,
		"CLIENT_PUBLIC_KEY_PLACEHOLDER", clientPublicKey,
		"CLIENT_ADDRESS_PLACEHOLDER", provider.ClientTunnelAddress,
	).Replace(script)
}

// getLatestUbuntuAMI finds the latest Ubuntu 22.04 LTS AMI for the current region.
func (p *Provider) getLatestUbuntuAMI(ctx context.Context) (string, error) {
	// Search for official Ubuntu 22.04 LTS AMIs from Canonical
	// Canonical's AWS account ID: 099720109477
	result, err := p.ec2Client.DescribeImages(ctx, &ec2.DescribeImagesInput{
		Owners: []string{"099720109477"}, // Canonical
		Filters: []types.Filter{
			{
				Name:   aws.String("name"),
				Values: []string{"ubuntu/images/hvm-ssd/ubuntu-jammy-22.04-amd64-server-*"},
			},
			{
				Name:   aws.String("architecture"),
				Values: []string{"x86_64"},
			},
			{
				Name:   aws.String("virtualization-type"),
				Values: []string{"hvm"},
			},
			{
				Name:   aws.String("state"),
				Values: []string{"available"},
			},
		},
	})
	if err != nil {
		return "", fmt.Errorf("failed to describe images: %w", err)
	}

	if len(result.Images) == 0 {
		return "", fmt.Errorf("no Ubuntu 22.04 AMI found in region %s", p.region)
	}

	// Find the most recent image by creation date
	var latestImage *types.Image
	for i := range result.Images {
		img := &result.Images[i]
		if latestImage == nil || (img.CreationDate != nil && latestImage.CreationDate != nil &&
			*img.CreationDate > *latestImage.CreationDate) {
			latestImage = img
		}
	}

	if latestImage == nil || latestImage.ImageId == nil {
		return "", fmt.Errorf("no valid Ubuntu AMI found")
	}

	return *latestImage.ImageId, nil
}

// createKeyPair creates an EC2 key pair for SSH access to the instance.
// Returns the key pair name. The private key is not stored as we use
// user-data for configuration instead of SSH.
func (p *Provider) createKeyPair(ctx context.Context) (string, error) {
	keyName := fmt.Sprintf("my-own-vpn-%d", time.Now().Unix())

	_, err := p.ec2Client.CreateKeyPair(ctx, &ec2.CreateKeyPairInput{
		KeyName:           aws.String(keyName),
		TagSpecifications: p.getTagSpecifications(types.ResourceTypeKeyPair),
	})
	if err != nil {
		return "", fmt.Errorf("failed to create key pair: %w", err)
	}

	p.keyPairName = keyName
	return keyName, nil
}

// deleteKeyPair deletes the EC2 key pair if it exists.
func (p *Provider) deleteKeyPair(ctx context.Context) error {
	if p.keyPairName == "" {
		return nil
	}

	_, err := p.ec2Client.DeleteKeyPair(ctx, &ec2.DeleteKeyPairInput{
		KeyName: aws.String(p.keyPairName),
	})
	if err != nil {
		return fmt.Errorf("failed to delete key pair: %w", err)
	}

	p.keyPairName = ""
	return nil
}

// launchInstance launches an EC2 instance with WireGuard configured via user-data.
func (p *Provider) launchInstance(ctx context.Context, instanceType, clientPublicKey string) error {
	if p.subnetID == "" {
		return fmt.Errorf("subnet must be created before launching instance")
	}
	if p.securityGroupID == "" {
		return fmt.Errorf("security group must be created before launching instance")
	}

	// Get the latest Ubuntu AMI
	amiID, err := p.getLatestUbuntuAMI(ctx)
	if err != nil {
		return err
	}
	log.Printf("[aws] Using Ubuntu 22.04 AMI %s", amiID)

	// Create key pair
	keyName, err := p.createKeyPair(ctx)
	if err != nil {
		return err
	}
	log.Printf("[aws] Created key pair %s", keyName)

	// Use default instance type if not specified
	if instanceType == "" {
		instanceType = defaultInstanceType
	}

	// Generate and encode user data
	userData := base64.StdEncoding.EncodeToString([]byte(generateUserData(clientPublicKey)))

	// Launch the instance
	result, err := p.ec2Client.RunInstances(ctx, &ec2.RunInstancesInput{
		ImageId:      aws.String(amiID),
		InstanceType: types.InstanceType(instanceType),
		MinCount:     aws.Int32(1),
		MaxCount:     aws.Int32(1),
		KeyName:      aws.String(keyName),
		NetworkInterfaces: []types.InstanceNetworkInterfaceSpecification{
			{
				DeviceIndex:              aws.Int32(0),
				SubnetId:                 aws.String(p.subnetID),
				Groups:                   []string{p.securityGroupID},
				AssociatePublicIpAddress: aws.Bool(true),
			},
		},
		UserData:          aws.String(userData),
		MetadataOptions:   instanceMetadataOptions(),
		TagSpecifications: p.getTagSpecifications(types.ResourceTypeInstance),
	})
	if err != nil {
		return fmt.Errorf("failed to launch instance: %w", err)
	}

	if len(result.Instances) == 0 {
		return fmt.Errorf("no instance was created")
	}

	p.instanceID = *result.Instances[0].InstanceId
	log.Printf("[aws] Launched EC2 instance %s (%s)", p.instanceID, instanceType)

	return nil
}

// instanceMetadataOptions requires IMDSv2 (session tokens) for the instance
// metadata service, which protects against SSRF-style credential theft. A hop
// limit of 1 keeps the token from being obtainable from anything forwarded
// through the instance, such as VPN client traffic.
func instanceMetadataOptions() *types.InstanceMetadataOptionsRequest {
	return &types.InstanceMetadataOptionsRequest{
		HttpEndpoint:            types.InstanceMetadataEndpointStateEnabled,
		HttpTokens:              types.HttpTokensStateRequired,
		HttpPutResponseHopLimit: aws.Int32(1),
	}
}

// waitForInstanceRunning waits for the instance to reach the running state.
func (p *Provider) waitForInstanceRunning(ctx context.Context) error {
	if p.instanceID == "" {
		return fmt.Errorf("no instance to wait for")
	}

	waiter := ec2.NewInstanceRunningWaiter(p.ec2Client)
	err := waiter.Wait(ctx, &ec2.DescribeInstancesInput{
		InstanceIds: []string{p.instanceID},
	}, instanceWaitTimeout)
	if err != nil {
		return fmt.Errorf("failed waiting for instance to be running: %w", err)
	}

	return nil
}

// getInstancePublicIP retrieves the public IP address of the instance.
func (p *Provider) getInstancePublicIP(ctx context.Context) (string, error) {
	if p.instanceID == "" {
		return "", fmt.Errorf("no instance ID")
	}

	result, err := p.ec2Client.DescribeInstances(ctx, &ec2.DescribeInstancesInput{
		InstanceIds: []string{p.instanceID},
	})
	if err != nil {
		return "", fmt.Errorf("failed to describe instance: %w", err)
	}

	if len(result.Reservations) == 0 || len(result.Reservations[0].Instances) == 0 {
		return "", fmt.Errorf("instance not found")
	}

	instance := result.Reservations[0].Instances[0]
	if instance.PublicIpAddress == nil {
		return "", fmt.Errorf("instance has no public IP address")
	}

	return *instance.PublicIpAddress, nil
}

// waitForWireGuardReady polls the instance console output to check if WireGuard is ready.
// This approach avoids the need for SSH access. If the user-data script reports
// a failure (or cloud-init reports scripts_user failed), it aborts immediately
// instead of waiting for wireGuardReadyTimeout.
func (p *Provider) waitForWireGuardReady(ctx context.Context) (string, error) {
	if p.instanceID == "" {
		return "", fmt.Errorf("no instance ID")
	}

	deadline := time.Now().Add(wireGuardReadyTimeout)
	attempt := 0

	for time.Now().Before(deadline) {
		// Check if context is cancelled
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		default:
		}

		attempt++
		output, err := p.getConsoleOutput(ctx)
		if err != nil {
			// Console output may not be available immediately
			log.Printf("[aws] Poll %d: console output not available yet (%v)", attempt, err)
			if err := sleepWithContext(ctx, wireGuardPollInterval); err != nil {
				return "", err
			}
			continue
		}

		if output.Output == nil || *output.Output == "" {
			log.Printf("[aws] Poll %d: waiting for instance console output...", attempt)
			if err := sleepWithContext(ctx, wireGuardPollInterval); err != nil {
				return "", err
			}
			continue
		}

		// Decode the console output (it's base64 encoded)
		decoded, err := base64.StdEncoding.DecodeString(*output.Output)
		if err != nil {
			log.Printf("[aws] Poll %d: failed to decode console output (%v)", attempt, err)
			if err := sleepWithContext(ctx, wireGuardPollInterval); err != nil {
				return "", err
			}
			continue
		}

		consoleOutput := string(decoded)
		pubKey, ready, parseErr := parseWireGuardConsoleOutput(consoleOutput)
		if parseErr != nil {
			log.Printf("[aws] Poll %d: user-data failure detected: %v", attempt, parseErr)
			return "", parseErr
		}
		if ready {
			log.Printf("[aws] Poll %d: WireGuard is ready", attempt)
			return pubKey, nil
		}

		log.Printf("[aws] Poll %d: WireGuard setup still in progress (%d bytes of console output)", attempt, len(consoleOutput))
		if err := sleepWithContext(ctx, wireGuardPollInterval); err != nil {
			return "", err
		}
	}

	return "", fmt.Errorf("timeout waiting for WireGuard to be ready")
}

// sleepWithContext waits for d or until ctx is cancelled.
func sleepWithContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// parseWireGuardConsoleOutput inspects EC2 instance console output for
// WireGuard readiness or user-data failure markers.
func parseWireGuardConsoleOutput(consoleOutput string) (pubKey string, ready bool, err error) {
	if strings.Contains(consoleOutput, wireGuardReadyMarker) {
		pubKey = extractWireGuardPubKey(consoleOutput)
		if pubKey != "" {
			return pubKey, true, nil
		}
	}

	if strings.Contains(consoleOutput, wireGuardFailedMarker) {
		if detail := extractWireGuardError(consoleOutput); detail != "" {
			return "", false, fmt.Errorf("instance user-data setup failed: %s", detail)
		}
		return "", false, fmt.Errorf("instance user-data setup failed")
	}

	if strings.Contains(consoleOutput, cloudInitFailedMarker) {
		return "", false, fmt.Errorf("instance user-data script failed in cloud-init")
	}

	return "", false, nil
}

// extractWireGuardError extracts the error message emitted after WIREGUARD_ERROR=
// in the instance console output.
func extractWireGuardError(output string) string {
	for _, line := range strings.Split(output, "\n") {
		if idx := strings.Index(line, wireGuardErrorPrefix); idx >= 0 {
			msg := strings.TrimSpace(line[idx+len(wireGuardErrorPrefix):])
			if msg != "" {
				return msg
			}
		}
	}
	return ""
}

// getConsoleOutput fetches the instance console output. It first asks for the
// latest output (only supported on Nitro instances), because the default
// buffered output can lag by several minutes; it falls back to the buffered
// output if that request is rejected.
func (p *Provider) getConsoleOutput(ctx context.Context) (*ec2.GetConsoleOutputOutput, error) {
	output, err := p.ec2Client.GetConsoleOutput(ctx, &ec2.GetConsoleOutputInput{
		InstanceId: aws.String(p.instanceID),
		Latest:     aws.Bool(true),
	})
	if err == nil {
		return output, nil
	}
	return p.ec2Client.GetConsoleOutput(ctx, &ec2.GetConsoleOutputInput{
		InstanceId: aws.String(p.instanceID),
	})
}

// extractWireGuardPubKey extracts the WireGuard public key from console output.
func extractWireGuardPubKey(output string) string {
	// Look for the line containing the public key
	const prefix = "WIREGUARD_PUBKEY="
	lines := strings.Split(output, "\n")
	for _, line := range lines {
		if strings.Contains(line, prefix) {
			// Extract the key value
			idx := strings.Index(line, prefix)
			if idx >= 0 {
				key := strings.TrimSpace(line[idx+len(prefix):])
				// WireGuard public keys are 44 characters (base64 encoded 32 bytes)
				if len(key) >= 44 {
					return key[:44]
				}
			}
		}
	}
	return ""
}

// terminateInstance terminates the EC2 instance if it exists.
func (p *Provider) terminateInstance(ctx context.Context) error {
	if p.instanceID == "" {
		return nil
	}

	_, err := p.ec2Client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{
		InstanceIds: []string{p.instanceID},
	})
	if err != nil {
		return fmt.Errorf("failed to terminate instance: %w", err)
	}

	// Wait for the instance to be terminated
	waiter := ec2.NewInstanceTerminatedWaiter(p.ec2Client)
	err = waiter.Wait(ctx, &ec2.DescribeInstancesInput{
		InstanceIds: []string{p.instanceID},
	}, instanceWaitTimeout)
	if err != nil {
		return fmt.Errorf("failed waiting for instance to terminate: %w", err)
	}

	p.instanceID = ""
	return nil
}

// getInstanceState retrieves the current state of the EC2 instance.
func (p *Provider) getInstanceState(ctx context.Context) (types.InstanceStateName, error) {
	if p.instanceID == "" {
		return "", ErrNotProvisioned
	}

	result, err := p.ec2Client.DescribeInstances(ctx, &ec2.DescribeInstancesInput{
		InstanceIds: []string{p.instanceID},
	})
	if err != nil {
		return "", fmt.Errorf("failed to describe instance: %w", err)
	}

	if len(result.Reservations) == 0 || len(result.Reservations[0].Instances) == 0 {
		return "", fmt.Errorf("instance not found")
	}

	instance := result.Reservations[0].Instances[0]
	if instance.State == nil {
		return "", fmt.Errorf("instance state is nil")
	}

	return instance.State.Name, nil
}

// InstanceInfo contains information about the provisioned EC2 instance.
type InstanceInfo struct {
	InstanceID         string
	PublicIP           string
	State              types.InstanceStateName
	WireGuardPublicKey string
	KeyPairName        string
}

// GetInstanceInfo returns information about the provisioned EC2 instance.
func (p *Provider) GetInstanceInfo() InstanceInfo {
	return InstanceInfo{
		InstanceID:  p.instanceID,
		KeyPairName: p.keyPairName,
	}
}
