# SSH Client

## Overview

The `ssh` client is responsible for managing SSH connections to remote hosts. This client provides secure shell access for remote system administration, log collection, and system validation.

## Configuration

The `ssh` client configuration is defined under the `ssh` section of your `dante.yaml` file.

```yaml
ssh:
  ssh_key_path: "~/.ssh/id_rsa"    # Path to SSH private key
  ip_address: "192.168.1.100"      # Remote host IP address
  port: 22                          # SSH TCP port
  fingerprint: "./known_hosts"     # OpenSSH known-hosts entry
  user: "horde"                     # SSH username
  password: "password"              # SSH password (optional)
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `ssh_key_path` | string | - | No | Path to SSH private key file |
| `ip_address` | string | - | No | IP address of the remote host |
| `port` | integer | `22` | No | SSH TCP port; a port embedded in `ip_address` takes precedence |
| `fingerprint` | string | - | No | Path to an OpenSSH known-hosts entry used for host-key verification |
| `user` | string | `"horde"` | No | SSH username for authentication |
| `password` | string | - | No | SSH password for authentication (alternative to key) |

## Examples

### Basic SSH Configuration

```yaml
ssh:
  ssh_key_path: "~/.ssh/id_rsa"
  ip_address: "192.168.1.100"
  user: "horde"
```

### Password Authentication

```yaml
ssh:
  ip_address: "192.168.1.100"
  user: "admin"
  password: "secure-password"
```

### Custom SSH Key

```yaml
ssh:
  ssh_key_path: "./keys/custom_key"
  ip_address: "10.0.0.50"
  fingerprint: "./keys/known_hosts"
  user: "dante"
```

### Multiple Hosts

```yaml
ssh:
  ssh_key_path: "~/.ssh/id_rsa"
  ip_address: "cluster-node-1.example.com"
  user: "horde"
```

## Environment Variables

The `ssh` client can be configured using SSH environment variables:

- `SSH_USER` - SSH username
- `SSH_PASSWORD` - SSH password

Configure `ssh_key_path`, `ip_address`, `port`, and `fingerprint` in workspace
YAML. NICo workspace generation can set and mount a key with
`--ssh-key-path`; the key path is not read from an environment variable.

## Authentication Methods

The `ssh` client supports multiple authentication methods:

1. **SSH Key** - Use SSH private key for authentication
2. **Password** - Use password for authentication
3. **Environment Variables** - Use SSH environment variables

Private keys must be unencrypted. The current client does not prompt for a key
passphrase or use an SSH agent. NICo tasks try the configured key first, then
workspace keys under `.dante/ssh`, and finally the configured password.

## SSH Key Setup

To set up SSH key authentication:

1. Generate SSH key pair:
   ```bash
   ssh-keygen -t rsa -b 4096 -f ~/.ssh/id_rsa
   ```

2. Copy public key to remote host:
   ```bash
   ssh-copy-id -i ~/.ssh/id_rsa.pub user@host
   ```

3. Test connection:
   ```bash
   ssh user@host
   ```

## Usage

The `ssh` client is used by tasks that require remote system access:

- **validate-system** - Remote system validation
- **get-kube-logs** - Remote log collection
- **deploy-infra** - Remote infrastructure deployment
- **test-streaming-network** - Remote network testing
- **deploy-nico** / **destroy-nico** - Remote NICo lab deployment and teardown

## Long-Lived Connections

The `ssh` package exposes connections through a client interface. Every
successful `Connect` returns a logical client that owns one authenticated
transport generation, detects when it closes, and reconnects with bounded
exponential backoff. Existing callers continue using ordinary client methods;
each new command or tunnel connection transparently uses the current
generation.

The `deploy-nico-rest` stage of [`deploy-nico`](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/docs/tasks/deploy-nico.md#deploy-nico-rest)
(configured under `deploy-nico.deploy-nico-rest`) uses this mode for both its
remote endpoint supervisors and its local HTTP forwards. An operation already in flight when the transport
ends can still return an error; DANTE does not replay remote commands whose
completion state is unknown.

## Security Considerations

- **Key Management** - Store SSH keys securely
- **Host Verification** - Verify SSH host fingerprints
- **Password Security** - Use strong passwords
- **Access Control** - Limit SSH access to necessary users

## Related Tasks

- `validate-system` - Remote system validation
- `get-kube-logs` - Remote log collection
- `deploy-infra` - Remote infrastructure deployment
- `test-streaming-network` - Remote network testing
