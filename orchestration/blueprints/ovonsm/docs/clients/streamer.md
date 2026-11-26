# Streamer Client

## Overview

The `streamer` client provides an embedded web-based streaming viewer for Kit applications. Dante includes a built-in web client that can connect to Kit application streams via WebRTC, making it easy to view, capture, and interact with streaming applications during validation workflows.

The streamer client is automatically started when Dante runs validation tasks that require streaming connections (such as `validate-application`). It serves a web interface that can connect to Kit applications deployed on NVCF, EKS, AKS, or other environments.

## Configuration

The `streamer` client configuration is defined under the `global.streamer` section of your `dante.yaml` file.

```yaml
global:
  streamer:
    enabled: true
    host: "127.0.0.1"
    port: 8080
    show_controls: false
    media_server_override: ""
    media_port_override: 0
    signaling_server_override: ""
    signaling_port_override: 0
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `enabled` | boolean | `true` | No | Enable/disable the embedded streaming web server |
| `host` | string | `"127.0.0.1"` | No | Host address to bind the streaming web server to |
| `port` | integer | `8080` | No | Port to bind the streaming web server to |
| `show_controls` | boolean | `false` | No | Show streaming controls in the web interface |
| `media_server_override` | string | `""` | No | Override the ICE candidate (media server address) passed from the Kit app. Used for advanced networking scenarios |
| `media_port_override` | integer | `0` | No | Override the media port for the ICE candidate. Must be used with `media_server_override` |
| `signaling_server_override` | string | `""` | No | Override the signaling server address for local streaming connections |
| `signaling_port_override` | integer | `0` | No | Override the signaling server port for local streaming connections |

## How It Works

The streamer client operates as follows:

1. **Web Server**: When enabled, Dante starts an embedded HTTP server on the specified `host:port`
2. **Web Client**: Serves a web-based streaming client that can connect to Kit application streams
3. **WebRTC Connection**: Establishes WebRTC connections to Kit applications for video/audio streaming
4. **Data Channel**: Provides a WebRTC data channel for custom messages, logs, and commands
5. **Frame Capture**: Supports automated frame capture via Playwright for validation tasks

### Connection Flow

For NVCF environments:
1. Client connects to the signaling server (defaults to proxy)
2. Exchanges WebRTC offer/answer via signaling server
3. Establishes peer-to-peer media connection using ICE candidates
4. Opens data channel for custom app messages

For Kubernetes environments (EKS/AKS):
1. Client connects directly to the KAS streaming manager
2. Retrieves streaming session information
3. Establishes WebRTC connection to the Kit application pod
4. Opens data channel for custom app messages

## Examples

### Basic Configuration

```yaml
global:
  streamer:
    enabled: true
    host: "127.0.0.1"
    port: 8080
```

This is the default configuration. The streamer will be available at `http://127.0.0.1:8080`.

### Accessible from Network

```yaml
global:
  streamer:
    enabled: true
    host: "0.0.0.0"
    port: 8080
```

Binds to all network interfaces, making the streaming client accessible from other machines on the network.

### Custom Port

```yaml
global:
  streamer:
    enabled: true
    host: "127.0.0.1"
    port: 9090
```

Uses port 9090 instead of the default 8080.

### With UI Controls

```yaml
global:
  streamer:
    enabled: true
    host: "127.0.0.1"
    port: 8080
    show_controls: true
```

Enables the streaming controls UI for manual interaction with the stream.

### Advanced Network Override (NVCF with Custom Media Server)

```yaml
global:
  streamer:
    enabled: true
    host: "127.0.0.1"
    port: 8080
    media_server_override: "192.168.1.100"
    media_port_override: 8844
```

Overrides the ICE candidate to use a specific media server address. Useful when:

- Working behind complex NAT configurations
- Testing with specific network topologies
- Routing through custom proxy servers

### Custom Signaling Server

```yaml
global:
  streamer:
    enabled: true
    host: "127.0.0.1"
    port: 8080
    signaling_server_override: "signaling.example.com"
    signaling_port_override: 443
```

Routes signaling traffic through a custom server instead of the default Dante proxy.

### Complete NVCF Streaming Configuration

```yaml
global:
  environment: nvcf
  streamer:
    enabled: true
    host: "0.0.0.0"
    port: 8080
    show_controls: true
  proxy:
    enabled: true
    host: "0.0.0.0"
    port: 8844

tasks:
  validate-application:
    application: "kas"
    kas:
      frame_capture:
        capture_frame: true
        output_dir: "frames/"
        capture_delay: "5m"
```

This configuration:

- Enables the streamer on all interfaces
- Shows streaming controls
- Enables the proxy for signaling
- Configures validation to capture frames

## Disabling the Streamer

```yaml
global:
  streamer:
    enabled: false
```

Disables the embedded streaming web server. The streamer is automatically disabled if no tasks require streaming connections.

## Use Cases

### Interactive Development

```yaml
global:
  streamer:
    enabled: true
    host: "127.0.0.1"
    port: 8080
    show_controls: true
  block_on_exit: "always"
```

Combined with `block_on_exit: "always"`, this keeps Dante running so you can manually interact with the stream via the web interface at `http://127.0.0.1:8080`.

### CI/CD Automated Testing

```yaml
global:
  streamer:
    enabled: true
    host: "127.0.0.1"
    port: 8080
    show_controls: false

tasks:
  validate-application:
    application: "kas"
    kas:
      frame_capture:
        capture_frame: true
        capture_browsers: ["chromium"]
```

In CI/CD, the streamer runs headlessly for automated frame capture without UI controls.

### Multi-Machine Testing

```yaml
global:
  streamer:
    enabled: true
    host: "0.0.0.0"
    port: 8080
    show_controls: true
```

Allows team members on the same network to access the streaming interface from their own machines.

## Accessing the Streamer

Once Dante is running with the streamer enabled, you can access it via:

```bash
http://<host>:<port>
```

For example, with default settings:

```bash
http://127.0.0.1:8080
```

The web interface will automatically attempt to connect to the Kit application stream based on the environment and configuration.

## URL Parameters

The streamer web client supports various URL parameters for advanced configuration:

- `maxReconnects` - Maximum number of reconnection attempts
- `showControls` - Enable/disable UI controls
- `mediaserver` - Override media server address
- `mediaport` - Override media port
- `signalingserver` - Override signaling server address
- `signalingport` - Override signaling port
- `useNVCF` - Enable NVCF-specific connection logic

These are typically set automatically by Dante when generating streaming URLs.

## Related Configuration

The streamer client works in conjunction with:

- **`global.proxy`** - Proxy server for NVCF signaling in NVCF environments
- **`global.visualizer`** - Report visualization server (different from streaming)
- **`tasks.validate-application.kas.frame_capture`** - Frame capture settings
- **`tasks.validate-application.kas.frame_capture`** - KAS frame capture settings

## Troubleshooting

### Streamer Not Accessible

**Issue:** Cannot access `http://127.0.0.1:8080`

**Solutions:**

- Verify `enabled: true`
- Check that port 8080 is not in use by another process
- Ensure Dante is still running (use `block_on_exit: "always"` if needed)
- Check firewall rules if accessing from another machine

### WebRTC Connection Fails

**Issue:** Web client loads but video stream doesn't appear

**Solutions:**

- Verify the Kit application is running and streaming
- Check proxy configuration for NVCF environments
- Review ICE candidate exchange in browser console
- Try `media_server_override` if behind complex NAT

### Frame Capture Fails

**Issue:** Automated frame capture times out or fails

**Solutions:**

- Increase `capture_delay` to allow more time for stream setup
- Verify `skip_install: false` to ensure Playwright is installed
- Check that the Kit application is sending video frames
- Review browser console logs in Dante output

## Security Considerations

- **Network Exposure**: Binding to `0.0.0.0` exposes the streamer to all network interfaces. Use caution on public networks.
- **No Authentication**: The embedded streamer does not provide authentication. Use network-level security if needed.
- **Local Development**: Default `127.0.0.1` binding is safe for local development only.

## Related Tasks

- [`validate-application`](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/ovonsm/docs/tasks/validate-application.md) - Uses the streamer for frame capture and validation
- [`test-streaming-network`](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/ovonsm/docs/tasks/test-streaming-network.md) - Tests network connectivity for streaming

## Related Clients

- See other Clients documentation for information on `k8s`, `aws`, and `tofu` clients used with streaming workflows

