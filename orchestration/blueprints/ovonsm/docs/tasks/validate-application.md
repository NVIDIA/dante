# Validate Application Task

## Overview

The `validate-application` task is a compatibility wrapper for KAS validation. It delegates to `validate-kas` and accepts only `application: "kas"`.

Prefer using [`validate-kas`](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/ovonsm/docs/tasks/validate-kas.md) directly in new workflows.

## Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | Skip the task when set to `true`. |
| `application` | string | `"kas"` | No | Application type to validate. Only `"kas"` is supported. |
| `kas.frame_capture.skip_install` | boolean | `true` | No | Skip Playwright installation before capturing frames. |
| `kas.frame_capture.client_id` | integer | - | No | Client ID used in DANTE Debug app payloads. |
| `kas.frame_capture.output_dir` | string | `"frames/"` | No | Directory for captured screenshots. |
| `kas.frame_capture.capture_frame` | boolean | `false` | No | Capture a frame from the Kit stream. |
| `kas.frame_capture.capture_delay` | duration | `"5m"` | No | Maximum wait before taking the screenshot. |
| `kas.frame_capture.bake_delay` | duration | `"60s"` | No | Time to let the stream settle before capture. |
| `kas.frame_capture.capture_browsers` | list | `["chromium", "firefox"]` | No | Browsers used for capture. |
| `kas.frame_capture.compare_to_golden` | boolean | `true` | No | Compare captured frames against the golden image. |
| `kas.frame_capture.compare_tolerance` | float | `0.90` | No | Minimum pixel similarity score. |
| `kas.frame_capture.freq_compare_tolerance` | float | `0.95` | No | Minimum frequency-domain similarity score. |
| `kas.frame_capture.golden_path` | string | `"golden.png"` | No | Golden image path. |
| `kas.frame_capture.scene_url` | string | `""` | No | Scene URL to load through the web client. |
| `kas.frame_capture.collect_scene_stats` | boolean | `false` | No | Wait for scene stats over the client data channel. |
| `kas.frame_capture.collect_scene_stats_timeout` | duration | `"1200s"` | No | Timeout for scene stats collection. |
| `kas.frame_capture.kit_log_file` | string | `""` | No | Kit log file path relative to the report directory. |
| `kas.latency.measure` | boolean | `false` | No | Measure user input latency. |
| `kas.latency.threshold` | duration | `"30s"` | No | Maximum acceptable input latency. |
| `kas.latency.samples` | integer | `100` | No | Number of latency samples to collect. |
| `kas.debug.commands` | list | `[]` | No | Commands to run on the remote Kit application. |

## Examples

### Basic KAS Validation

```yaml
tasks:
  validate-application:
    application: "kas"
    kas:
      frame_capture:
        capture_frame: true
        compare_to_golden: true
        golden_path: "golden.png"

workflows:
  validate:
    - name: validate-application
```

### Recommended Direct Task

```yaml
tasks:
  validate-kas:
    frame_capture:
      capture_frame: true
      compare_to_golden: true
      golden_path: "golden.png"

workflows:
  validate:
    - name: validate-kas
```
