# Validate KAS Task

## Overview

The `validate-kas` task validates Kit App Streaming (KAS) deployments by testing frame capture, latency measurements, and debug capabilities. This task is designed for testing NVCF, BYOC, and other KAS-based streaming deployments.

## Configuration

The `validate-kas` task configuration is defined under the `tasks.validate-kas` section of your `dante.yaml` file.

```yaml
tasks:
  validate-kas:
    frame_capture:
      capture_frame: boolean
      capture_delay: duration
      bake_delay: duration
      capture_browsers: []
      compare_to_golden: boolean
      compare_tolerance: float
      golden_path: string
      scene_url: string
      collect_scene_stats: boolean
      collect_scene_stats_timeout: duration
      kit_log_file: string
      output_dir: string
      skip_install: boolean
      client_id: integer
    latency:
      measure: boolean
      threshold: duration
      samples: integer
    debug:
      commands: []
    skip: false
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `frame_capture` | object | - | No | Configuration for capturing and validating frames from the stream |
| `latency` | object | - | No | Configuration for measuring user input latency |
| `debug` | object | - | No | Configuration for running debug commands |
| `skip` | boolean | `false` | No | When set to `true`, the task is skipped |

### Frame Capture Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `capture_frame` | boolean | - | No | Set to true to enable capturing a frame from the kit stream via the web viewer |
| `capture_delay` | duration | `5m` | No | The max time to wait before taking the screenshot after the page loads |
| `bake_delay` | duration | `60s` | No | How long to let the stream bake before taking the screenshot (useful for compression artifacts) |
| `capture_browsers` | list | `["chromium", "firefox"]` | No | List of browsers to capture screenshots with |
| `compare_to_golden` | boolean | - | No | Set to true to enable comparison to a golden image |
| `compare_tolerance` | float | `0.90` | No | The percentage of pixels that must match to have a successful comparison (0.0-1.0) |
| `golden_path` | string | `golden.png` | No | The image to compare to the screenshot |
| `scene_url` | string | - | No | If set, sends a message to the kit application to load a custom scene |
| `collect_scene_stats` | boolean | `false` | No | If true, waits for the kit app to push scene stats over the client data channel |
| `collect_scene_stats_timeout` | duration | `1200s` | No | How long to wait for the scene activity report |
| `kit_log_file` | string | - | No | If set, smuggles Kit application logs over WebRTC and writes them to this file |
| `output_dir` | string | `frames/` | No | The location to write captured screenshots |
| `skip_install` | boolean | - | No | If true, skips the playwright install step |
| `client_id` | integer | - | No | The ID to use in DANTE Debug app payloads |

### Latency Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `measure` | boolean | - | No | If true, enables click latency measurements (requires custom extensions on kit side) |
| `threshold` | duration | `60s` | No | Maximum acceptable user input latency |
| `samples` | integer | `100` | No | The number of samples to take when testing latency |

### Debug Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `commands` | list | `[]` | No | Commands to run on the remote kit application (requires custom extensions) |

## Prerequisites

- **Kit Application**: Must be running and accessible
- **Web Viewer**: Must be available for frame capture
- **Custom Extensions**: Some features require custom Kit extensions:
  - Latency measurement requires click latency extensions
  - Scene stats collection requires stats reporting extensions
  - Debug commands require command execution extensions

## Examples

### Basic Frame Capture

```yaml
tasks:
  validate-kas:
    frame_capture:
      capture_frame: true
      capture_browsers:
        - "chromium"
      scene_url: "https://omniverse-content-production.s3.us-west-2.amazonaws.com/Samples/Examples/2024_1/Rendering/Marbles/Marbles_Assets.usd"
```

### Frame Capture with Golden Image Comparison

```yaml
tasks:
  validate-kas:
    frame_capture:
      capture_frame: true
      capture_browsers:
        - "chromium"
        - "firefox"
      compare_to_golden: true
      compare_tolerance: 0.75
      golden_path: "golden.png"
      scene_url: "https://omniverse-content-production.s3.us-west-2.amazonaws.com/Samples/Examples/2024_1/Rendering/Marbles/Marbles_Assets.usd"
```

### Latency Measurement

```yaml
tasks:
  validate-kas:
    latency:
      measure: true
      samples: 10
      threshold: "30s"
    frame_capture:
      capture_frame: true
```

### Complete Validation

```yaml
tasks:
  validate-kas:
    latency:
      measure: true
      samples: 10
      threshold: "30s"
    frame_capture:
      capture_frame: true
      capture_browsers:
        - "chromium"
      compare_to_golden: true
      compare_tolerance: 0.75
      golden_path: "golden.png"
      scene_url: "https://omniverse-content-production.s3.us-west-2.amazonaws.com/Samples/Examples/2024_1/Rendering/Marbles/Marbles_Assets.usd"
      collect_scene_stats: true
      kit_log_file: "kit-app.log"
```

### Skip Validation

```yaml
tasks:
  validate-kas:
    skip: true
```

## Output

The `validate-kas` task returns an empty `Result` object. Validation results are logged and written to the reports directory.

## Behavior

1. **Frame Capture**: If enabled, connects to the web viewer and captures screenshots
2. **Scene Loading**: If a scene URL is provided, sends a message to load the specified scene
3. **Baking**: Waits for the stream to stabilize before capturing
4. **Multi-Browser**: Captures screenshots in all specified browsers
5. **Golden Comparison**: If enabled, compares captured frames to golden images
6. **Latency Testing**: If enabled, performs click latency measurements
7. **Scene Stats**: If enabled, collects and logs scene statistics
8. **Kit Logs**: If enabled, retrieves and saves Kit application logs

## Related Tasks

- `deploy-nvcf-function` - Deploys NVCF functions to be validated
- `validate-kas` - Validates KAS deployments
- `validate-ovonsm` - Validates OVONSM deployments
- `validate-application` - Legacy task that delegates to this task (deprecated)

## Migration from validate-application

If you are currently using `validate-application` with KAS configuration, migrate to this task:

**Before:**
```yaml
tasks:
  validate-application:
    application: "kas"
    kas:
      latency:
        measure: true
        samples: 10
      frame_capture:
        capture_frame: true
```

**After:**
```yaml
tasks:
  validate-kas:
    latency:
      measure: true
      samples: 10
    frame_capture:
      capture_frame: true
```

## Troubleshooting

### Playwright Install Failures

If playwright installation fails:
- Ensure you have internet connectivity
- Check system dependencies are installed
- Use `skip_install: true` if playwright is already installed

### Frame Capture Timeouts

If frame capture times out:
- Increase `capture_delay` to allow more time for scene loading
- Check that the kit application is running and accessible
- Verify the `scene_url` is accessible

### Golden Image Mismatch

If golden image comparison fails:
- Check that the golden image matches the current scene
- Adjust `compare_tolerance` if minor differences are acceptable
- Capture new golden images using `output_dir` screenshots

### Latency Measurement Failures

If latency measurement fails:
- Verify custom extensions are installed in the kit application
- Check that click events are being processed
- Review kit application logs for errors

### Scene Stats Not Collected

If scene stats collection times out:
- Verify the kit application has the stats reporting extension
- Increase `collect_scene_stats_timeout` if scene loading is slow
- Check that the data channel is properly established

