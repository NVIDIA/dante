# Performance Test Task

## Overview

The `performance-test` task is responsible for executing performance tests on deployed NVIDIA Omniverse applications. This task leverages command macros to run performance benchmarks and collect metrics from Kit applications running on NVIDIA Cloud Functions (NVCF).

## Configuration

The `performance-test` task configuration is defined under the `tasks.performance-test` section of your `dante.yaml` file.

```yaml
tasks:
  performance-test:
    skip: false                         # Optional: Skip this task entirely
    skip_install: false                 # Skip Playwright installation
    client_id: 1                        # Client ID for debug app payloads
    capture_delay: "1m"                 # Wait time before starting performance test
    capture_browsers: ["chromium"]      # Browsers to use for testing
    output_dir: "reports/performance/"  # Directory to save performance results
    command_macro:                      # Command macro configuration
      execute_command_macro: true       # Enable command macro execution
      command_macro_name: "PERFORMANCE_TEST"  # Name of predefined macro
      # OR use a custom macro JSON file:
      # command_macro_path: "ci/workspaces/my-app/custom_macro.json"
      wait_time: "10m"                  # Maximum time to wait for macro completion
```

## Configuration Parameters

### Global Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |
| `skip_install` | boolean | `false` | No | Skip Playwright installation step |
| `client_id` | integer | `1` | No | The ID to use in DANTE Debug app payloads |
| `capture_delay` | duration | `"1m"` | No | Wait time before starting the performance test |
| `capture_browsers` | list | `["chromium"]` | No | Browsers to use for testing |
| `output_dir` | string | `"reports/"` | No | Directory to save performance test results |

### Command Macro Configuration

The command macro configuration allows you to execute custom performance test macros on the Kit application. You can either reference a predefined macro by name or provide a custom macro via a JSON file.

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `command_macro.execute_command_macro` | boolean | `false` | No | Set to true to enable command macro execution |
| `command_macro.command_macro_name` | string | `"none"` | No | Name of the command macro to execute. If empty, the first available command macro is used |
| `command_macro.command_macro_path` | string | `""` | No | Path to a local command macro JSON file. If set, this takes precedence over `command_macro_name` |
| `command_macro.wait_time` | duration | `"10m"` | No | Maximum time to wait for the command macro to finish |

### Interaction Latency Configuration

The interaction latency configuration enables end-to-end latency measurement by simulating user interactions and detecting screen changes.

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `interaction_latency.enabled` | boolean | `false` | No | Enable interaction latency measurement |
| `interaction_latency.num_runs` | integer | `10` | No | Number of times to run the interaction latency test for histogram distribution |
| `interaction_latency.key_press` | string | `"F7"` | No | Key combination to press for interaction test (e.g., "F7", "Control+n", "F", "Shift+a") |
| `interaction_latency.delay_before_key_press` | duration | `"5s"` | No | Wait time before pressing key |
| `interaction_latency.change_threshold` | float | `0.90` | No | Image similarity threshold to detect change (lower = more sensitive, 0.90 = 10% difference) |
| `interaction_latency.detection_timeout` | duration | `"10s"` | No | Maximum time to wait for screen change detection |
| `interaction_latency.save_debug_screenshots` | boolean | `false` | No | Save first and last screenshots from each run for debugging (e.g., interaction_debug_run1_baseline.png, interaction_debug_run1_0.png, interaction_debug_run1_20.png) |

## Examples

### Basic Performance Test with Command Macro

```yaml
global:
  environment: nvcf

tasks:
  performance-test:
    command_macro:
      execute_command_macro: true
      command_macro_name: "PERFORMANCE_BENCHMARK"
      wait_time: "15m"
    capture_delay: "2m"
    output_dir: "reports/"
```

### Performance Test with Custom Macro JSON File

You can provide a custom command macro definition via a local JSON file instead of using a predefined macro name.

```yaml
global:
  environment: nvcf

tasks:
  performance-test:
    command_macro:
      execute_command_macro: true
      command_macro_path: "ci/workspaces/my-app/custom_macro.json"
      wait_time: "15m"
    capture_delay: "2m"
    output_dir: "reports/"
```

Example `custom_macro.json`:
```json
[
  {"name": "WaitForSecs", "properties": {"wait_for": 5.0, "cmd_name": "WaitForSecs"}, "children": []},
  {
    "name": "WaitForStable",
    "properties": {
      "wait_for": 5.0,
      "check_type": "FPS",
      "check_count": 3,
      "tick_period": 1.0,
      "cmd_name": "WaitForStable"
    },
    "children": []
  },
  {
    "name": "Measure",
    "properties": {"tag": "Cold - Loading time", "cmd_name": "ScopedSampleAggregator"},
    "children": [
      {
        "name": "LoadStage",
        "properties": {
          "path": "path://to/your/stage",
          "wait_for_geo_event": false,
          "cmd_name": "LoadStage"
        },
        "children": []
      },
      {"name": "WaitForFrames", "properties": {"wait_for": 3, "cmd_name": "WaitForFrames"}, "children": []}
    ]
  },
  {"name": "SaveScreenshot", "properties": {"screenshot_path": "", "cmd_name": "SaveScreenshot"}, "children": []},
  {
    "name": "Measure",
    "properties": {"tag": "Scene closing time", "cmd_name": "ScopedSampleAggregator"},
    "children": [
      {"name": "NewStage", "properties": {"cmd_name": "NewStage"}, "children": []},
      {"name": "WaitForFrames", "properties": {"wait_for": 3, "cmd_name": "WaitForFrames"}, "children": []}
    ]
  }
]
```

This example demonstrates:
- **WaitForSecs**: Wait for a specified duration before continuing
- **WaitForStable**: Wait until FPS stabilizes (checks FPS consistency)
- **Measure**: Create a performance sample with a tag (wraps child commands)
- **LoadStage**: Load a USD scene from a path
- **WaitForFrames**: Wait for a specific number of frames to render
- **SaveScreenshot**: Capture a screenshot during the test
- **NewStage**: Create a new empty stage (closing the previous one)

> **Note**: A complete working example can be found at `ci/workspaces/az27-kit-107.3-perf-test/example_macro.json` in the Dante repository.

### Skip Performance Test

```yaml
global:
  environment: noop

tasks:
  performance-test:
    skip: true
```

### Multiple Browser Performance Test

```yaml
global:
  environment: nvcf

tasks:
  performance-test:
    command_macro:
      execute_command_macro: true
      command_macro_name: "STRESS_TEST"
      wait_time: "30m"
    capture_browsers: ["chromium", "firefox", "webkit"]
    capture_delay: "3m"
    output_dir: "reports/"
```

### Performance Test with Interaction Latency Measurement

```yaml
global:
  environment: nvcf

tasks:
  performance-test:
    command_macro:
      execute_command_macro: true
      command_macro_name: "PERFORMANCE_BENCHMARK"
      wait_time: "15m"
    interaction_latency:
      enabled: true
      num_runs: 5                       # Run test 5 times for histogram distribution
      key_press: "F7"                   # Press F7 key to trigger interaction
      delay_before_key_press: "5s"      # Wait 5s before pressing key
      change_threshold: 0.90            # Detect changes >10% different
      detection_timeout: "10s"          # Wait up to 10s for change detection
      save_debug_screenshots: true      # Save first/last screenshots from each run
    capture_delay: "2m"
    output_dir: "reports/"
```

This example measures end-to-end interaction latency by:
1. Running the test 5 times to collect histogram distribution data
2. For each run:
   - Waiting 5 seconds after establishing connection
   - Capturing a baseline screenshot
   - Pressing the F7 key
   - Continuously capturing screenshots until a visual change is detected (>10% difference)
3. Recording all timing metrics as histograms (min, max, avg, percentiles)
4. Recording successful run count and total run count
5. Failed runs are excluded from histogram data but counted in success rate metrics

### Complete Workflow Example

```yaml
global:
  environment: nvcf
  
tasks:
  setup-infra:
    # ... infrastructure setup config ...
  
  deploy-nvcf-function:
    # ... deployment config ...
  
  performance-test:
    skip_install: false
    command_macro:
      execute_command_macro: true
      command_macro_name: "COMPREHENSIVE_PERF_TEST"
      wait_time: "25m"
    capture_delay: "2m"
    output_dir: "reports/"

workflows:
  perf-test:
    - name: setup-infra
    - name: deploy-nvcf-function
    - name: performance-test
```

```bash
# Run the performance test workflow
dante execute -w perf-test --workspace workspace/my-app
```

## How It Works

The `performance-test` task performs the following operations:

1. **Validation**: Checks if the current environment supports performance testing
2. **Stream Connection**: Connects to the Kit application stream via web viewer
3. **Browser Setup**: Sets up the specified browser(s) for testing
4. **Wait Period**: Waits for the configured `capture_delay` to allow the application to stabilize
5. **Command Macro Execution**: Executes the specified command macro on the Kit application
6. **Result Collection**: Collects the macro results and processes benchmark data
7. **Result Reporting**: Saves results to the specified output directory and logs execution metrics

### Command Macro Execution Flow

When `execute_command_macro` is enabled:

1. The task establishes a WebRTC connection to the streaming application
2. It loads the macro definition:
   - If `command_macro_path` is specified, it reads the JSON file from the local filesystem
   - Otherwise, it references a predefined macro by `command_macro_name`
3. It sends the macro to the Kit application for execution
4. The macro runs on the Kit application side, performing performance tests
5. The macro streams back benchmark data including sample metrics and event histograms
6. The task processes and records the performance data locally
7. Execution duration and other metrics are logged and included in the task result

**Note:** When using `command_macro_path`, the JSON file is read locally and sent to the Kit application. This allows you to create custom macros without modifying the Kit application code. The macro JSON format follows the Kit Command Macro specification.

## Output

The `performance-test` task returns a `Result` object with the following fields:

| Field | Type | Description |
|-------|------|-------------|
| `MacroResult` | string | Raw result string from the command macro execution |
| `ProcessedSamples` | int | Number of benchmark samples successfully processed |
| `ExecutionDuration` | duration | Total time taken to execute the performance test |

The task result is available to subsequent tasks via `WorkflowResults.PerformanceTest`.

## Supported Environments

- **NVCF** - NVIDIA Cloud Functions (currently the only supported environment)

## Dependencies

- **Deployed Application**: Requires a running Kit application (deployed via `deploy-nvcf-function` task)
- **Command Macro**: Requires a command macro to be implemented in the Kit application
- **Playwright**: Requires Playwright for browser automation (automatically installed unless `skip_install` is true)

## Command Macro Requirements

### Using Custom Macro JSON Files (Recommended)

When using `command_macro_path`, the JSON file defines a tree of commands to execute. Each command has:

- **name**: The command type (e.g., "WaitForSecs", "LoadStage", "Measure")
- **properties**: Configuration for the command (must include `cmd_name`)
- **children**: Array of nested commands to execute within this command's scope

**Common Command Types:**

| Command | Description | Key Properties |
|---------|-------------|----------------|
| `WaitForSecs` | Wait for a specified duration | `wait_for` (seconds) |
| `WaitForFrames` | Wait for N frames to render | `wait_for` (frame count) |
| `WaitForStable` | Wait for FPS to stabilize | `wait_for`, `check_type`, `check_count`, `tick_period` |
| `LoadStage` | Load a USD scene | `path` (USD file path), `wait_for_geo_event` |
| `NewStage` | Create a new empty stage | None required |
| `SaveScreenshot` | Capture a screenshot | `screenshot_path` (optional) |
| `Measure` | Create a performance sample | `tag` (sample name) |

**Macro JSON Structure:**
```json
[
  {
    "name": "CommandName",
    "properties": {
      "property_key": "property_value",
      "cmd_name": "CommandName"
    },
    "children": []
  }
]
```

The `Measure` command with `ScopedSampleAggregator` wraps child commands and creates a performance sample with the specified tag. Metrics from the child commands are aggregated and reported back to Dante.

### Using Predefined Macros (Alternative)

Alternatively, the Kit application can register predefined macros with unique names. This requires:

1. **Macro Registration**: Register the macro with a unique name (e.g., "PERFORMANCE_BENCHMARK")
2. **Execution Logic**: Implement the performance test logic (e.g., frame timing, memory usage, load tests)
3. **Result Generation**: Generate and stream benchmark samples with metrics and event histograms
4. **Result Reporting**: Return the final result status to the calling task


## Related Tasks

- `deploy-nvcf-function` - Deploy the application before running performance tests
- `validate-application` - Validate application functionality
- `validate-system` - System-level validation
- `test-streaming-network` - Network performance testing
- `get-kube-logs` - Collect logs for troubleshooting

## Troubleshooting

### Common Issues

1. **Macro Not Found**: Ensure the command macro is registered in the Kit application
2. **Timeout**: Increase `wait_time` if the macro takes longer to execute
3. **Browser Connection Issues**: Check network connectivity and firewall settings
4. **Playwright Installation Fails**: Try running with `skip_install: false` explicitly or install Playwright manually
5. **No Samples Processed**: Check that the macro is streaming benchmark data in the expected format

### Debug Tips

- Check the logs for detailed execution traces
- Verify the application is running and accessible via the streaming URL
- Test the command macro manually via the Kit application UI
- Ensure sufficient resources (CPU, memory, GPU) are available for performance testing
- Review the `output_dir` for partial results or error logs

