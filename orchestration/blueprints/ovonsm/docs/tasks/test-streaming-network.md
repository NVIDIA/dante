# Test Streaming Network Task

## Overview

The `test-streaming-network` task validates WebRTC connectivity for streaming applications by testing connections to signaling servers and media servers. This task ensures proper network configuration and WebRTC streaming capabilities for NVIDIA Omniverse streaming deployments.

## How It Works

The task performs WebRTC connectivity tests through the following process:

1. **Server Discovery**: Determines which signaling and media servers to test using a priority-based approach (see Server Discovery below)
2. **Concurrent Client Spawning**: Launches multiple test clients in parallel as goroutines, each performing independent WebRTC connectivity tests
3. **Staggered Launch**: Clients are staggered with a **10-second delay** between launches to avoid overwhelming servers
4. **WebRTC Testing**: Each client establishes WebSocket connections to signaling servers and tests WebRTC connectivity to media servers
5. **Result Collection**: Results from all clients are aggregated and returned

### Client Spawning Behavior

When spawning multiple concurrent clients, the task staggers their launch with a **10-second delay** between each client. This prevents overwhelming the signaling and media servers during load testing scenarios.

**Example timing:**
- 3 concurrent clients: ~20 seconds total spawn time (0s, 10s, 20s)
- 10 concurrent clients: ~90 seconds total spawn time
- 32 concurrent clients: ~310 seconds (~5 minutes) total spawn time

This stagger delay is hardcoded and helps ensure stability during concurrent load testing.

### Server Discovery

The task uses a **priority-based discovery system** to determine which servers to test. If explicit server configurations are not provided, the task will automatically discover endpoints from previous workflow tasks:

**Signaling Server Priority:**
1. **Explicit Configuration**: Use `signaling_servers` from task config (if provided)
2. **Proxy Discovery**: Use proxy address/port from `deploy-infra` task results
3. **Endpoint Discovery**: Use endpoints from `deploy-infra` task results
4. **TLS Detection**: When using endpoint discovery, TLS/secure connections are enabled if `deploy-nvcf-function` has TLS enabled

**Media Server Priority:**
1. **Explicit Configuration**: Use `media_servers` from task config (if provided)
2. **Endpoint Discovery**: Use endpoints from `deploy-infra` task results

This auto-discovery feature allows the task to work seamlessly in workflows without requiring manual server configuration.

### Environment-Specific Behavior

The task adjusts its behavior based on the deployment environment:

- **NVCF**: Maximum 1 WebSocket connection attempt (fail fast)
- **EKS, AKS, MicroK8s, Generic K8s**: Maximum 10 WebSocket connection attempts (retry logic)
- **Other environments**: Task is automatically skipped

### Error Handling

The task has different error handling behavior for different test types:

- **Signaling Test Failures**: Fatal errors that cause the entire task to fail immediately and return an error
- **Media Test Failures**: Non-fatal warnings that are logged but do not stop task execution (this is expected in some configurations)

If any concurrent client encounters a signaling test failure, the entire task will fail after all clients complete.

## Configuration

The `test-streaming-network` task configuration is defined under the `tasks.test-streaming-network` section of your `dante.yaml` file.

```yaml
tasks:
  test-streaming-network:
    skip: false                    # Optional: Skip this task entirely
    signaling_servers:             # Optional: Explicit signaling servers to test
      - address: "signaling.example.com"
        port: 443
        secure: true
      - address: "backup-signaling.example.com"
        port: 443
        secure: true
    media_servers:                 # Optional: Explicit media servers to test
      - address: "media.example.com"
        port: 8080
    concurrent_clients: 1          # Number of concurrent test clients
    test_duration: 10s             # Duration for each WebRTC connection test
```

### Task Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |
| `signaling_servers` | array | `[]` | No | List of signaling servers to test. If empty, servers are auto-discovered from previous tasks |
| `media_servers` | array | `[]` | No | List of media servers to test. If empty, servers are auto-discovered from previous tasks |
| `concurrent_clients` | integer | `1` | No | Number of concurrent test clients to spawn. Each client performs independent tests |
| `test_duration` | duration | `10s` | No | Duration to maintain each WebRTC connection during testing |

### Signaling Server Configuration

When explicitly configuring signaling servers (optional):

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `address` | string | - | Yes | IP address or DNS name of the signaling server |
| `port` | integer | - | Yes | Port number for the signaling server |
| `secure` | boolean | `false` | No | Whether to use secure WebSocket (wss://) instead of ws:// |

### Media Server Configuration

When explicitly configuring media servers (optional):

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `address` | string | - | Yes | IP address or DNS name of the media server |
| `port` | integer | - | Yes | Port number for the media server |

**Note:** The `secure` parameter is not used for media servers in the current implementation.

## Examples

### Auto-Discovery (Recommended)

The simplest configuration relies on auto-discovery from previous workflow tasks. This is the recommended approach when running full deployment workflows:

```yaml
global:
  environment: eks

workflow:
  - deploy-infra             # Provisions infrastructure and exposes endpoints
  - deploy-nvcf-function     # Deploys the NVCF function
  - test-streaming-network  # Automatically discovers endpoints

tasks:
  test-streaming-network:
    concurrent_clients: 1
    test_duration: 10s
```

In this configuration:

- Signaling servers are discovered from `deploy-infra` results
- Media servers are discovered from `deploy-infra` results
- TLS/secure connections are automatically configured based on `deploy-nvcf-function` settings

### Explicit Server Configuration

For standalone testing or custom configurations, explicitly specify servers:

```yaml
global:
  environment: eks

tasks:
  test-streaming-network:
    signaling_servers:
      - address: "signaling.example.com"
        port: 443
        secure: true
    media_servers:
      - address: "media.example.com"
        port: 8080
    concurrent_clients: 1
    test_duration: 10s
```

### Multi-Server Load Testing

Test multiple servers with concurrent clients:

```yaml
global:
  environment: aks

tasks:
  test-streaming-network:
    signaling_servers:
      - address: "primary-signaling.example.com"
        port: 443
        secure: true
      - address: "backup-signaling.example.com"
        port: 443
        secure: true
    media_servers:
      - address: "primary-media.example.com"
        port: 8080
      - address: "backup-media.example.com"
        port: 8080
    concurrent_clients: 5
    test_duration: 30s
```

**Note:** With 5 concurrent clients and a 10-second stagger delay, all clients will be launched within 40 seconds. Each client will then maintain connections for 30 seconds.

### High Concurrency Testing

For load testing scenarios with many concurrent connections:

```yaml
global:
  environment: eks

tasks:
  test-streaming-network:
    signaling_servers:
      - address: "signaling.prod.example.com"
        port: 443
        secure: true
    media_servers:
      - address: "media.prod.example.com"
        port: 8080
    concurrent_clients: 32
    test_duration: 60s
```

**Warning:** 32 concurrent clients will take ~310 seconds (~5 minutes) to fully spawn due to the 10-second stagger delay. Plan your test duration accordingly.

### Skip Network Testing

Skip the task entirely (useful for specific environments or testing scenarios):

```yaml
global:
  environment: noop

tasks:
  test-streaming-network:
    skip: true
```

## Output

The `test-streaming-network` task returns a `Result` object containing aggregated test results from all concurrent clients.

### Result Structure

The task result is stored in `WorkflowResults.TestStreamingNetwork` and contains:

```json
{
  "signaling_tests": [
    {
      "host": "signaling.example.com",
      "resolved_ip": "192.168.1.100",
      "port": 443,
      "success": true,
      "error": "",
      "media_tests": [
        {
          "host": "media.example.com",
          "resolved_ip": "192.168.1.101",
          "port": 8080,
          "success": true,
          "error": ""
        }
      ]
    }
  ]
}
```

### Field Descriptions

**Signaling Test Fields:**

| Field | Type | Description |
|-------|------|-------------|
| `host` | string | Original hostname or IP address of the signaling server |
| `resolved_ip` | string | DNS-resolved IP address used for the test |
| `port` | integer | Port number tested |
| `success` | boolean | Whether the signaling connection succeeded |
| `error` | string | Error message if the test failed (empty string on success) |
| `media_tests` | array | List of media tests performed through this signaling connection |

**Media Test Fields (nested under each signaling test):**

| Field | Type | Description |
|-------|------|-------------|
| `host` | string | Original hostname or IP address of the media server |
| `resolved_ip` | string | DNS-resolved IP address used for the test |
| `port` | integer | Port number tested |
| `success` | boolean | Whether the media connection succeeded |
| `error` | string | Error message if the test failed (empty string on success) |

### Important Notes

1. **Nested Structure**: Media tests are nested under their corresponding signaling test. Each signaling connection can test multiple media servers.

2. **Aggregated Results**: When using multiple concurrent clients, results from all clients are aggregated into a single `signaling_tests` array.

3. **Error Behavior**: 
   - If any signaling test has `success: false`, the task will return an error
   - Media test failures do not cause task failure but are logged as warnings

4. **Multiple Endpoints**: If testing multiple signaling servers or using multiple concurrent clients, the `signaling_tests` array will contain multiple entries.

## Supported Environments

The task behavior varies by environment:

| Environment | Status | WebSocket Attempts | Notes |
|-------------|--------|-------------------|-------|
| **NVCF** | Supported | 1 (fail fast) | NVIDIA Cloud Functions environment with strict retry policy |
| **EKS** | Supported | 10 (with retries) | Amazon Elastic Kubernetes Service |
| **AKS** | Supported | 10 (with retries) | Azure Kubernetes Service |
| **MicroK8s** | Supported | 10 (with retries) | Lightweight Kubernetes for local development |
| **Generic K8s** | Supported | 10 (with retries) | Any standard Kubernetes cluster |
| **Other** | Auto-skipped | N/A | Task automatically skips with a notice log |

## Technical Details

### WebRTC Connectivity Testing

The task uses the `webrtc_connectivity_test` package to perform actual WebRTC protocol testing, not just simple network connectivity checks. The test process includes:

1. **DNS Resolution**: Resolves hostnames to IP addresses
2. **WebSocket Connection**: Establishes WebSocket connection to signaling server (ws:// or wss://)
3. **Signaling Exchange**: Performs WebRTC signaling handshake
4. **Media Connection**: Tests WebRTC media server connectivity through established signaling channel
5. **Connection Duration**: Maintains connection for the configured `test_duration`

### Retry Logic

- **WebSocket Connection Retries**: The task will retry WebSocket connections up to `maxWebsocketAttempts` times
- **Environment-based Retries**: NVCF uses 1 attempt (fail immediately), all other environments use 10 attempts
- **No Retry on Signaling Failure**: If signaling fails after all retry attempts, the test fails immediately

### Concurrency Model

The task uses Go goroutines for concurrent client execution:

```go
// Simplified conceptual flow
for i := 0; i < concurrent_clients; i++ {
    go runClient(i)
    sleep(10 seconds)  // Stagger client launches
}
waitForAll()
aggregateResults()
```

Each client:
- Runs independently in its own goroutine
- Has its own error channel and result channel
- Logs with a unique client ID for traceability
- Any client's signaling failure will fail the entire task

## Related Tasks

This task often runs as part of a workflow with these related tasks:

- **`deploy-infra`** - Provisions infrastructure and provides endpoints for auto-discovery
- **`deploy-nvcf-function`** - Sets TLS configuration that affects secure connection settings

### Typical Workflow Order

```yaml
workflow:
  - deploy-infra             # Provisions infrastructure and exposes endpoints
  - deploy-nvcf-function     # Deploys streaming application
  - test-streaming-network                # Tests WebRTC connectivity (this task)
```

## Troubleshooting

### Common Issues

**Signaling Test Failures**
- Verify signaling server is accessible and accepting WebSocket connections
- Check firewall rules allow WebSocket connections (ws:// on configured port)
- For secure connections, verify TLS/SSL certificates are valid
- Review DNS resolution of hostnames

**Media Test Failures**
- Media test failures are often expected and non-fatal
- Verify media server is accessible from test environment
- Check that WebRTC-required ports are open (typically UDP ports for RTP)
- Media connectivity may fail in certain network configurations (NAT, firewalls)

**Timeout Issues**
- Increase `test_duration` for slow network environments
- Reduce `concurrent_clients` to avoid overwhelming servers
- Check for network latency or connectivity issues

**Environment Not Supported**
- Task automatically skips for unsupported environments
- Check logs for "TestStreamingNetwork not implemented for environment" message
- Manually set `skip: true` to suppress the notice
