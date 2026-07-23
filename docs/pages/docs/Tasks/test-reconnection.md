# Test Reconnection Task

## Overview

The `test-reconnection` task validates the reliability and performance of streaming applications after network disruptions. This task simulates network disconnections and automatic reconnections, measuring whether the stream maintains acceptable performance characteristics (latency and FPS) after recovering from network issues. This is critical for validating production readiness where network instability is expected.

## How It Works

The task performs reconnection testing through the following process:

1. **Initial Stream Connection**: Establishes a streaming connection with automatic reconnection enabled (up to 10 reconnection attempts)
2. **Baseline Performance Capture**: Measures initial latency and FPS to establish baseline performance metrics
3. **Reconnection Test Runs**: For each configured run:
   - Simulates a network disruption by disconnecting the stream
   - Waits for automatic reconnection to complete
   - Allows stabilization period after reconnection
   - Measures post-reconnection performance (latency and FPS)
   - Validates that performance degradation stays within configured tolerance thresholds
4. **Result Aggregation**: Tracks successful and failed runs, reporting detailed failure information

### Performance Validation

After each reconnection, the task validates three key metrics against baseline:

- **User Input Latency**: Ensures latency increase doesn't exceed the configured degradation percentage
- **Kit FPS**: Ensures Kit frame rate doesn't drop below the configured degradation percentage
- **RTC FPS**: Ensures WebRTC frame rate doesn't drop below the configured degradation percentage

### Retry Logic

The task includes robust retry logic for FPS measurements:

1. **Availability Check**: Before each FPS measurement, checks if FPS messages are available
2. **Retry on Failure**: If FPS measurement fails or no samples are collected, retries with configurable delay
3. **Configurable Attempts**: Number of retry attempts and wait duration are configurable
4. **Stabilization Wait**: Configurable delay after reconnection to allow stream to stabilize before measurement

### Multiple Runs

The task can perform multiple reconnection tests in a single execution, providing statistical confidence in reconnection reliability. Each run is independent and failures are tracked separately.

## Configuration

The `test-reconnection` task configuration is defined under the `tasks.test-reconnection` section of your `dante.yaml` file.

```yaml
tasks:
  test-reconnection:
    skip: false                    # Optional: Skip this task entirely
    kas:
      applications_url: "http://localhost:10556"        # KAS Applications API URL
      streaming_manager_url: "http://localhost:10555"   # KAS Streaming Manager URL
      runs: 100                                          # Number of reconnection tests to perform
      latency:
        threshold: "5s"              # Maximum acceptable baseline latency
        duration: "1s"               # How long to measure latency for
        samples: 1                     # Number of latency measurement samples
        degradation_percent: 15.0      # Acceptable latency increase after reconnection (%)
      fps:
        duration: "1s"               # How long to measure FPS for
        degradation_percent: 15.0      # Acceptable FPS decrease after reconnection (%)
        stabilization_wait: "5s"     # Wait time after reconnection before measuring
        measurement_retries: 3       # Number of retry attempts for FPS measurement
        measurement_retry_wait: "2s" # Wait time between retry attempts
      network_disruption:
        disconnect_duration: "5s"    # How long to simulate disconnection
        reconnect_timeout: "30s"     # Maximum time to wait for reconnection
```

### Task Parameters

| Parameter | Type    | Default | Required | Description                                    |
| --------- | ------- | ------- | -------- | ---------------------------------------------- |
| `skip`    | boolean | `false` | No       | When set to `true`, the entire task is skipped |

### KAS Configuration

| Parameter                   | Type    | Default                    | Required | Description                                                                                       |
| --------------------------- | ------- | -------------------------- | -------- | ------------------------------------------------------------------------------------------------- |
| `kas.applications_url`      | string  | `"http://localhost:10556"` | No       | Base URL for the KAS Applications API                                                            |
| `kas.streaming_manager_url` | string  | `"http://localhost:10555"` | No       | Base URL for the KAS Streaming Manager API                                                       |
| `kas.runs`                  | integer | `10`                       | No       | Number of times to run the reconnection test. Each run performs a full disconnect/reconnect cycle |

### Latency Configuration

| Parameter                         | Type     | Default | Required | Description                                                                                                       |
| --------------------------------- | -------- | ------- | -------- | ----------------------------------------------------------------------------------------------------------------- |
| `kas.latency.threshold`           | duration | `"5s"`  | No       | Maximum acceptable user input latency for baseline measurement. Test fails if baseline exceeds this               |
| `kas.latency.duration`            | duration | `"1s"`  | No       | Duration for each latency measurement samples                                                                     |
| `kas.latency.samples`             | integer  | `1`     | No       | Number of latency measurement samples to collect and average                                                      |
| `kas.latency.degradation_percent` | float    | `15.0`  | No       | Acceptable latency increase after reconnection as a percentage of baseline (e.g., 15.0 allows up to 15% increase) |

### FPS Configuration

| Parameter                        | Type     | Default | Required | Description                                                                                                   |
| -------------------------------- | -------- | ------- | -------- | ------------------------------------------------------------------------------------------------------------- |
| `kas.fps.duration`               | duration | `"1s"`  | No       | Duration for FPS measurement period                                                                           |
| `kas.fps.degradation_percent`    | float    | `15.0`  | No       | Acceptable FPS decrease after reconnection as a percentage of baseline (e.g., 15.0 allows up to 15% decrease) |
| `kas.fps.stabilization_wait`     | duration | `"5s"`  | No       | Time to wait after reconnection for stream to stabilize before measuring FPS. Allows rendering to recover     |
| `kas.fps.measurement_retries`    | integer  | `3`     | No       | Number of times to retry FPS measurement if no samples are collected or measurement fails                     |
| `kas.fps.measurement_retry_wait` | duration | `"2s"`  | No       | Time to wait between FPS measurement retry attempts                                                           |

### Network Disruption Configuration

| Parameter                                    | Type     | Default | Required | Description                                                                                          |
| -------------------------------------------- | -------- | ------- | -------- | ---------------------------------------------------------------------------------------------------- |
| `kas.network_disruption.disconnect_duration` | duration | `"5s"`  | No       | How long to simulate network disconnection. The stream will be unavailable for this duration         |
| `kas.network_disruption.reconnect_timeout`   | duration | `"30s"` | No       | Maximum time to wait for automatic reconnection to complete. Test fails if reconnection takes longer |

## Examples

### Basic Reconnection Testing

Minimal configuration for basic reconnection testing with default parameters:

```yaml
global:
  environment: eks

tasks:
  test-reconnection:
    kas:
      applications_url: "http://kas-apps.example.com:10556"
      streaming_manager_url: "http://kas-stream.example.com:10555"
      runs: 10
```

This configuration performs 10 reconnection tests with default tolerance levels and timeouts.

### Production Reliability Testing

Extended testing with tighter tolerances for production validation:

```yaml
global:
  environment: eks

tasks:
  test-reconnection:
    kas:
      applications_url: "http://kas-apps.prod.example.com:10556"
      streaming_manager_url: "http://kas-stream.prod.example.com:10555"
      runs: 100                      # 100 reconnection cycles
      latency:
        threshold: "3s"               # Stricter baseline requirement
        degradation_percent: 10.0       # Allow only 10% latency increase
      fps:
        degradation_percent: 10.0       # Allow only 10% FPS decrease
        stabilization_wait: "10s"     # Longer stabilization for consistency
        measurement_retries: 5        # More retries for reliable measurement
```

### Quick Validation Testing

Fast testing for development environments with relaxed tolerances:

```yaml
global:
  environment: microk8s

tasks:
  test-reconnection:
    kas:
      applications_url: "http://localhost:10556"
      streaming_manager_url: "http://localhost:10555"
      runs: 5                        # Quick 5-run test
      latency:
        threshold: "10s"              # Relaxed for dev environments
        degradation_percent: 25.0       # Allow 25% degradation
      fps:
        degradation_percent: 25.0       # Allow 25% FPS drop
        stabilization_wait: "3s"      # Faster stabilization
        measurement_retries: 2        # Fewer retries for speed
      network_disruption:
        disconnect_duration: "2s"     # Shorter disconnection
        reconnect_timeout: "15s"      # Shorter timeout
```

### Stress Testing with Long Disconnections

Testing recovery from extended network outages:

```yaml
global:
  environment: aks

tasks:
  test-reconnection:
    kas:
      applications_url: "http://kas-apps.aks.example.com:10556"
      streaming_manager_url: "http://kas-stream.aks.example.com:10555"
      runs: 50
      latency:
        threshold: "5s"
        degradation_percent: 20.0
      fps:
        degradation_percent: 20.0
        stabilization_wait: "15s"     # Longer recovery time expected
        measurement_retries: 5        # More retries after long outage
      network_disruption:
        disconnect_duration: "30s"    # Simulate 30-second outage
        reconnect_timeout: "60s"      # Allow up to 1 minute for reconnection
```

### Skip Reconnection Testing

Skip the task entirely (useful for specific environments or testing scenarios):

```yaml
global:
  environment: noop

tasks:
  test-reconnection:
    skip: true
```

## Output

The `test-reconnection` task provides detailed logging output and returns structured result data in `WorkflowResults.TestReconnection`.

### Result Structure

The task returns a structured result containing:

| Field                  | Type         | Description                                                     |
| ---------------------- | ------------ | --------------------------------------------------------------- |
| `total_runs`           | integer      | Total number of reconnection test runs performed                |
| `successful_runs`      | integer      | Number of runs that passed all validations                      |
| `failed_runs`          | integer      | Number of runs that failed one or more validations              |
| `baseline`             | BaselineData | Baseline performance metrics captured before reconnection tests |
| `runs`                 | []RunResult  | Detailed results for each reconnection test run                 |
| `failed_runs_messages` | []string     | Detailed failure messages for failed runs                       |

**BaselineData:**

| Field             | Type    | Description                                          |
| ----------------- | ------- | ---------------------------------------------------- |
| `avg_latency`     | string  | Average user input latency in baseline measurement   |
| `average_kit_fps` | float64 | Average Kit application FPS in baseline measurement  |
| `average_rtc_fps` | float64 | Average WebRTC streaming FPS in baseline measurement |

**RunResult:**

| Field             | Type            | Description                                           |
| ----------------- | --------------- | ----------------------------------------------------- |
| `run_number`      | integer         | The run number (1-indexed)                            |
| `success`         | boolean         | Whether this run passed all validations               |
| `avg_latency`     | string          | Average user input latency after reconnection         |
| `average_kit_fps` | float64         | Average Kit application FPS after reconnection        |
| `average_rtc_fps` | float64         | Average WebRTC streaming FPS after reconnection       |
| `validations`     | ValidationStats | Validation results for latency and FPS checks         |
| `failure_message` | string          | Detailed failure message if the run failed (optional) |

**ValidationStats:**

| Field            | Type    | Description                               |
| ---------------- | ------- | ----------------------------------------- |
| `latency_passed` | boolean | Whether latency remained within tolerance |
| `kit_fps_passed` | boolean | Whether Kit FPS remained within tolerance |
| `rtc_fps_passed` | boolean | Whether RTC FPS remained within tolerance |

### Example Result JSON

```json
{
	"total_runs": 10,
	"successful_runs": 10,
	"failed_runs": 0,
	"baseline": {
		"avg_latency": "8.559162475s",
		"average_kit_fps": 58.157985674497674,
		"average_rtc_fps": 26.19739115053604
	},
	"runs":
	[
		{
			"run_number": 1,
			"success": true,
			"avg_latency": "8.613796941s",
			"average_kit_fps": 58.27913390550037,
			"average_rtc_fps": 29.778259965975785,
			"validations": {
				"latency_passed": true,
				"kit_fps_passed": true,
				"rtc_fps_passed": true
			}
		},
		...,
		{
			"run_number": 10,
			"success": true,
			"avg_latency": "9.154042468s",
			"average_kit_fps": 58.49375224033726,
			"average_rtc_fps": 30.26830912407173,
			"validations": {
				"latency_passed": true,
				"kit_fps_passed": true,
				"rtc_fps_passed": true
			}
		}
	],
	"failed_runs_messages": null
}
```

### Success Output

When all reconnection tests pass:

```text
[NOTICE] Starting reconnection test run 1/10...
[NOTICE] Baseline: {AvgLatency:2s FPS:{AverageKitFPS:60.0 AverageRTCFPS:59.8}}
[NOTICE] Stream stats: {AvgLatency:2.1s FPS:{AverageKitFPS:58.5 AverageRTCFPS:58.2}}
[NOTICE] Run 1/10 PASSED: All checks within tolerance
...
[NOTICE] 10/10 Reconnection tests completed successfully
```

### Failure Output

When reconnection tests fail:

```text
[NOTICE] Starting reconnection test run 5/10...
[NOTICE] Baseline: {AvgLatency:2s FPS:{AverageKitFPS:60.0 AverageRTCFPS:59.8}}
[NOTICE] Stream stats: {AvgLatency:2.8s FPS:{AverageKitFPS:45.0 AverageRTCFPS:44.5}}
[ERROR] Run 5/10 FAILED: kit FPS decreased beyond tolerance: 45.0 < 51.0 (baseline: 60.0, tolerance: 15.0%)
...
[ERROR] 1/10 Reconnection tests failed
Error: 1/10 reconnection tests failed:
Run 5/10 FAILED: kit FPS decreased beyond tolerance: 45.0 < 51.0 (baseline: 60.0, tolerance: 15.0%)
...
```

### Validation Metrics

For each run, the following metrics are measured and validated:

- **Baseline Average Latency**: Initial user input latency measurement
- **Post-Reconnection Average Latency**: Latency after reconnection
- **Baseline Kit FPS**: Initial Kit application frame rate
- **Post-Reconnection Kit FPS**: Kit frame rate after reconnection
- **Baseline RTC FPS**: Initial WebRTC streaming frame rate
- **Post-Reconnection RTC FPS**: WebRTC frame rate after reconnection

Each metric is compared against baseline with the configured tolerance percentage.

### Metrics in stats.json

The `test-reconnection` task records detailed metrics to `stats.json` that can be used for analysis, monitoring, and visualization. These metrics are automatically collected during task execution.

#### Task-Level Counters

| Metric Name                   | Type    | Description                                     |
| ----------------------------- | ------- | ----------------------------------------------- |
| `test-reconnection_attempts`  | Counter | Number of times the task was attempted          |
| `test-reconnection_successes` | Counter | Number of times the task completed successfully |

#### Summary Metrics (Gauges)

| Metric Name                                     | Type  | Units   | Description                                         |
| ----------------------------------------------- | ----- | ------- | --------------------------------------------------- |
| `test_reconnection_total_runs`                  | Gauge | runs    | Total number of reconnection test runs performed    |
| `test_reconnection_successful_runs`             | Gauge | runs    | Number of runs that passed all validations          |
| `test_reconnection_failed_runs`                 | Gauge | runs    | Number of runs that failed one or more validations  |
| `test_reconnection_latency_degradation_percent` | Gauge | percent | Configured latency degradation tolerance percentage |
| `test_reconnection_fps_degradation_percent`     | Gauge | percent | Configured FPS degradation tolerance percentage     |

#### Aggregated Distribution Metrics (Histograms)

These histograms aggregate data across all reconnection test runs:

| Metric Name                              | Type      | Units | Description                                                                   |
| ---------------------------------------- | --------- | ----- | ----------------------------------------------------------------------------- |
| `test_reconnection_kit_fps_distribution` | Histogram | fps   | Distribution of Kit FPS values across all reconnection test runs              |
| `test_reconnection_rtc_fps_distribution` | Histogram | fps   | Distribution of RTC FPS values across all reconnection test runs              |
| `test_reconnection_latency_distribution` | Histogram | s     | Distribution of latency values (in seconds) across all reconnection test runs |

#### Per-Run Measurement Metrics (Histograms with Attributes)

These histograms contain the raw FPS samples from individual measurements. Each metric includes attributes (`descriptor`, `run`, `attempt`) to identify the specific measurement:

| Metric Name                                   | Type      | Attributes                           | Description                                         |
| --------------------------------------------- | --------- | ------------------------------------ | --------------------------------------------------- |
| `test-reconnection-baseline_kit_fps`          | Histogram | `descriptor`, `run=0`, `attempt`     | Kit FPS samples from baseline measurement           |
| `test-reconnection-baseline_rtc_fps`          | Histogram | `descriptor`, `run=0`, `attempt`     | RTC FPS samples from baseline measurement           |
| `test-reconnection-post_reconnection_kit_fps` | Histogram | `descriptor`, `run` (1-N), `attempt` | Kit FPS samples from post-reconnection measurements |
| `test-reconnection-post_reconnection_rtc_fps` | Histogram | `descriptor`, `run` (1-N), `attempt` | RTC FPS samples from post-reconnection measurements |

## Typical Workflow Integration

The `test-reconnection` task is typically run as part of a comprehensive validation workflow after deploying and validating KAS applications:

```yaml
workflow:
  - deploy-k8s                        # Deploy Kubernetes infrastructure
  - deploy-nvcf-function                # Deploy KAS application
  - deploy-infra # Validate control plane
  - validate-application              # Validate streaming works
  - test-reconnection                 # Test reconnection reliability
```

## Supported Environments

The task is designed for KAS deployments on Kubernetes-based platforms:

| Environment  | Status    | Notes                                                 |
| ------------ | --------- | ----------------------------------------------------- |
| **EKS**      | Supported | Amazon Elastic Kubernetes Service                     |
| **AKS**      | Supported | Azure Kubernetes Service                              |
| **MicroK8s** | Supported | Lightweight Kubernetes for local development          |
| **Other**    | Limited   | Requires KAS Applications and Streaming Manager APIs |

## Technical Details

### Stream Connection

The task creates a stream connection with automatic reconnection enabled:

- **Max Reconnection Attempts**: 10 automatic reconnection attempts
- **Browser**: Uses Chromium browser via Playwright for WebRTC connection
- **Connection URL**: Retrieved from KAS Streaming Manager with reconnection parameters

### Measurement Strategy

**Baseline Measurement:**

1. User input latency measured first (typically reliable)
2. FPS availability checked before measurement
3. FPS measured with retry logic if initially unavailable
4. Baseline must pass latency threshold check

**Post-Reconnection Measurement:**

1. Network disruption simulated (stream disconnected)
2. Automatic reconnection triggered (waits for WebRTC reconnection)
3. Stabilization wait period (allows rendering to recover)
4. FPS availability checked with retries
5. Performance metrics measured and compared to baseline

### Performance Calculation

For each run, tolerance thresholds are calculated as:

- **Max Latency** = Baseline Latency × (1 + degradation_percent / 100)
- **Min Kit FPS** = Baseline Kit FPS × (1 - degradation_percent / 100)
- **Min RTC FPS** = Baseline RTC FPS × (1 - degradation_percent / 100)

Example with 15% tolerance and baseline latency of 2s:
- Max acceptable latency = 2s × 1.15 = 2.3s
- Latency of 2.4s would fail the test

### Error Handling

- **Baseline Measurement Failure**: Task immediately fails if baseline cannot be established
- **Reconnection Timeout**: Task fails if stream doesn't reconnect within configured timeout
- **Individual Run Failures**: Tracked and reported at task completion, but testing continues
- **FPS Measurement Failures**: Retried with configurable attempts and delays
- **Final Failure Report**: If any runs fail, task returns error with detailed failure list

### FPS Availability Check

Before measuring FPS, the task checks for 3 seconds to ensure FPS messages are available from the stream. This prevents measurement failures when the stream has just reconnected and hasn't started reporting FPS yet.

## Troubleshooting

### Common Issues

#### Baseline Latency Exceeds Threshold

- Increase `kas.latency.threshold` for environments with higher baseline latency
- Check network latency between test client and KAS deployment
- Verify browser performance on test machine

#### FPS Measurement Failures

- Increase `kas.fps.stabilization_wait` to allow more recovery time
- Increase `kas.fps.measurement_retries` for more retry attempts
- Increase `kas.fps.measurement_retry_wait` for longer wait between retries
- Check KAS application is properly reporting FPS metrics

#### Reconnection Timeouts

- Increase `kas.network_disruption.reconnect_timeout` for slower networks
- Verify KAS Streaming Manager is accessible and responding
- Check WebRTC connectivity and signaling server health
- Review Kubernetes cluster network policies

#### High Failure Rate

- Increase tolerance percentages (`kas.latency.degradation_percent` and `kas.fps.degradation_percent`)
- Verify stable network connection during testing
- Check KAS application resource allocation (CPU/GPU/memory)
- Review KAS logs for errors during reconnection
- Reduce `kas.runs` to perform fewer tests

#### Inconsistent Results

- Increase `kas.fps.stabilization_wait` for more consistent post-reconnection measurements
- Increase measurement duration (`kas.latency.duration` and `kas.fps.duration`)
- Reduce concurrent load on the KAS deployment during testing
- Ensure test environment has dedicated resources

## Related Tasks

This task is typically used in conjunction with:

- **`deploy-k8s`** - Deploys Kubernetes infrastructure for KAS
- **`deploy-nvcf-function`** - Deploys KAS streaming application
- **`deploy-infra`** - Validates KAS control plane endpoints
- **`validate-application`** - Validates basic streaming functionality
- **`test-streaming-network`** - Tests WebRTC network connectivity
- **`get-kube-logs`** - Collects logs for troubleshooting failures

## Best Practices

1. **Start with Fewer Runs**: Begin with 5-10 runs for initial testing, then scale up to 50-100+ for production validation
2. **Adjust Tolerances**: Use relaxed tolerances (20-25%) for development, tighter tolerances (10-15%) for production
3. **Monitor Logs**: Watch for patterns in failures (e.g., every 5th run fails) which may indicate systematic issues
4. **Stabilization Time**: Increase stabilization wait for production testing to ensure consistent measurements
5. **Retry Configuration**: Configure more retries in production environments for robust measurement
6. **Resource Allocation**: Ensure KAS deployment has adequate resources before running extensive reconnection tests
7. **Network Conditions**: Run tests under various network conditions to validate reconnection behavior
8. **Baseline Quality**: Ensure baseline measurements are stable before starting reconnection tests
