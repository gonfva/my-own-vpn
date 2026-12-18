# My Own VPN

A Go application that provides on-demand VPN infrastructure. The app runs in the system tray on Windows and macOS, and as a native Android app (APK), dynamically provisioning cloud VMs with WireGuard when you need a VPN connection.

## Core Concept

When connecting:
1. The app provisions a VM (AWS EC2 or Hetzner) in your chosen region
2. Sets up necessary networking (VPC, subnet, IGW, Security Groups, keypair for AWS)
3. Installs and configures WireGuard on the VM
4. Establishes a VPN connection from your machine to the VM

When disconnecting:
1. Tears down the VPN connection
2. Decommissions all cloud infrastructure to avoid ongoing costs

## Features

- **System Tray Application** - Runs in notification area (Windows & macOS)
- **Multi-Provider Support** - AWS EC2 or Hetzner (one active configuration at a time)
- **Region Selection** - Choose deployment region based on provider's available regions
- **Secure Credential Storage** - Uses OS keychain where available, encrypted local storage as fallback
- **Cost Visibility** - Shows estimated running costs and usage metrics
- **Idle Timeout** - Optional auto-disconnect after period of inactivity

## Prerequisites

WireGuard must be installed locally before connecting:

- **Windows**: Install [WireGuard for Windows](https://www.wireguard.com/install/).
- **macOS**: Install `wireguard-tools` via Homebrew (`brew install wireguard-tools`) or MacPorts (`sudo port install wireguard-tools`). The Mac App Store WireGuard app alone does not include `wg-quick`.

## AWS Permissions

Create a dedicated IAM user for the app and give it only the policy below rather
than broad EC2 or administrator access. The app needs no IAM permissions.

Every resource the app creates is tagged `Application=my-own-vpn`. Deleting and
terminating are allowed only on resources with that tag, so credentials that leak
cannot be used to delete your other EC2 resources.

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Sid": "ReadOnlyLookups",
      "Effect": "Allow",
      "Action": [
        "ec2:DescribeRegions",
        "ec2:DescribeInstanceTypeOfferings",
        "ec2:DescribeImages",
        "ec2:DescribeInstances",
        "ec2:DescribeVpcs",
        "ec2:DescribeSubnets",
        "ec2:DescribeInternetGateways",
        "ec2:DescribeRouteTables",
        "ec2:DescribeSecurityGroups",
        "ec2:DescribeKeyPairs",
        "ec2:GetConsoleOutput"
      ],
      "Resource": "*"
    },
    {
      "Sid": "CreateAndConfigure",
      "Effect": "Allow",
      "Action": [
        "ec2:CreateVpc",
        "ec2:ModifyVpcAttribute",
        "ec2:CreateInternetGateway",
        "ec2:AttachInternetGateway",
        "ec2:DetachInternetGateway",
        "ec2:CreateSubnet",
        "ec2:ModifySubnetAttribute",
        "ec2:CreateRouteTable",
        "ec2:CreateRoute",
        "ec2:AssociateRouteTable",
        "ec2:DisassociateRouteTable",
        "ec2:CreateSecurityGroup",
        "ec2:AuthorizeSecurityGroupIngress",
        "ec2:CreateKeyPair",
        "ec2:RunInstances"
      ],
      "Resource": "*"
    },
    {
      "Sid": "TagOnlyWhileCreating",
      "Effect": "Allow",
      "Action": "ec2:CreateTags",
      "Resource": "*",
      "Condition": {
        "StringEquals": {
          "ec2:CreateAction": [
            "CreateVpc", "CreateInternetGateway", "CreateSubnet",
            "CreateRouteTable", "CreateSecurityGroup", "CreateKeyPair",
            "RunInstances"
          ]
        }
      }
    },
    {
      "Sid": "DestroyOnlyAppResources",
      "Effect": "Allow",
      "Action": [
        "ec2:TerminateInstances",
        "ec2:DeleteVpc",
        "ec2:DeleteInternetGateway",
        "ec2:DeleteSubnet",
        "ec2:DeleteRouteTable",
        "ec2:DeleteSecurityGroup",
        "ec2:DeleteKeyPair"
      ],
      "Resource": "*",
      "Condition": {
        "StringEquals": { "ec2:ResourceTag/Application": "my-own-vpn" }
      }
    }
  ]
}
```

Notes:

- `sts:GetCallerIdentity`, which the app uses to check your credentials, is always
  allowed and does not need to be granted.
- To stop the credentials being used in regions you never pick, you can add
  `"Condition": {"StringEquals": {"aws:RequestedRegion": ["us-east-1"]}}` to the
  statements that create or delete resources. Do not add it to the read-only
  statement, because `ec2:DescribeRegions` fills the region list.
- If a connect or disconnect fails with `UnauthorizedOperation`, the console
  shows which action was denied.
- The VPN server requires IMDSv2. To manage it with AWS Systems Manager (for
  example, to get a shell through Session Manager), turn on **Default Host
  Management Configuration** in Systems Manager for each region you use. The
  app does not create IAM roles for its instances.

## Platform & Provider Support

| Platform | AWS | Hetzner |
| --- | --- | --- |
| Windows (amd64) | Tested | Not tested |
| macOS (Intel / amd64) | Tested | Not tested |
| macOS (Apple Silicon / arm64) | Tested | Not tested |
| Android (APK, API 26+) | Tested | Not tested |
| Linux | Not implemented | Not implemented |

For building and sideloading the Android app locally, see [docs/ANDROID_SETUP.md](docs/ANDROID_SETUP.md).

On Windows the app needs administrator rights, because only an elevated process
can install the WireGuard tunnel service. It asks for them through a UAC prompt
when it starts. Credentials and settings are stored for the account that
approves the prompt.

## Technology Stack

- **Language**: Go
- **System Tray**: github.com/getlantern/systray (or similar)
- **VPN Protocol**: WireGuard
- **Cloud Providers**: AWS, Hetzner

## Disclaimer

This software is provided "as is", without warranty of any kind, express or implied, including but not limited to the warranties of merchantability, fitness for a particular purpose, and noninfringement. You are solely responsible for any cloud infrastructure provisioned, associated provider costs, and network or security configurations resulting from your use of this software. See the [LICENSE](LICENSE) file for the full terms.

## License

This project is licensed under the MIT License — see the [LICENSE](LICENSE) file for details.
