# Performance Testing NVCF Functions

This Dante example demonstrates how to run comprehensive performance tests against NVCF functions in a self-hosted environment. The workflow connects to an existing Kubernetes cluster, sets up port forwarding, creates and deploys NVCF functions, and executes performance tests with browser FPS monitoring, interaction latency measurement, and command macro execution.

## Prerequisites

- A locally built Dante binary or `dante:latest` container image
- An existing EKS cluster with NVCF control plane deployed
- NVCF services running and accessible
- Valid NGC credentials
- AWS credentials configured
- OpenTofu state backend configured if remote state is required

## Running the Workflow

First, export all required environment variables (see Configuration section below), then run:

```bash
# Export environment variables (see Complete Configuration section)
export NGC_CLI_API_KEY="nvapi-xxxxx"
export AWS_REGION="us-west-2"
export NGC_CI_CLUSTER_NAME="my-cluster"
# ... (export all other required variables)

# Run the workflow
export DANTE_GLOBAL_BLOCKONEXIT=never && \
./src/dante/dante execute -w perf --workspace /path/to/workspace
```

Alternatively, use the Docker image:

```bash
docker run --rm -it \
    --network host \
    -v $(pwd):/etc/dante \
    --env-file <(env | grep "^DANTE_.*") \
    --env-file <(env | grep "^NGC_.*") \
    --env-file <(env | grep "^AWS_.*") \
    dante:latest \
    execute -w perf
```

## Complete Configuration

### Environment Variables

Before running the workflow, export the required environment variables. Dante can be configured via environment variables, which is useful for CI/CD pipelines and for keeping sensitive data out of configuration files.

```bash
# Workspace directory (defaults to current directory)
WORKSPACE=${1:-.}

# NGC credentials
export NGC_CLI_API_KEY="${NGC_API_KEY}"

# AWS region
export AWS_REGION="us-west-2"

# Cluster name (used by multiple tasks)
export NGC_CI_CLUSTER_NAME="my-cluster"

# Task-specific configuration via environment variables
export DANTE_TASKS_GETKUBECONFIG_CLUSTERNAME=$NGC_CI_CLUSTER_NAME
export DANTE_TASKS_DEPLOYK8S_CLUSTERNAME=$NGC_CI_CLUSTER_NAME
export DANTE_TASKS_DEPLOYK8S_RESOURCEOWNEREMAIL="owner@example.com"
export DANTE_TASKS_DESTROYK8S_CLUSTERNAME=$NGC_CI_CLUSTER_NAME

# NVCF function configuration
export DANTE_TASKS_CREATENVCFFUNCTION_STREAMINGFUNCTIONNAME="dante-byoc-test"
export DANTE_TASKS_CREATENVCFFUNCTION_STREAMINGCONTAINERIMAGE="nvcr.io/your-org/your-app:latest"
export DANTE_TASKS_DESTROYNVCFFUNCTION_FUNCTIONNAME="dante-byoc-test"

# NVCF deployment configuration
export DANTE_TASKS_DEPLOYNVCFFUNCTION_DEPLOYMENTSPECIFICATION_CLUSTERS="${NGC_CI_CLUSTER_NAME}"

```

**Note**: Replace placeholder values with your own resource names and credentials.

### Configuration File

The `dante.yaml` file can be simplified when using environment variables. Values not specified in the YAML will be read from environment variables following the pattern `DANTE_<SECTION>_<KEY>`.

```yaml
global:
  environment: "nvcf-byoc"
  streamer:
    port: 18080
  proxy:
    port: 18888

kube:
  kubeconfig_path: "./kubeconfig.yaml"

ngc:
  org: "your-ngc-org"
  team: "your-ngc-team"
  # api_key is read from NGC_CLI_API_KEY environment variable

# IMPORTANT: NVCF configuration for local port forwarding
# This tells Dante how to connect to NVCF services running in the cluster
nvcf:
  mode: "direct"
  grpc_endpoint:
    scheme: "http://"
    host: "localhost"
    port: 10081
  api_endpoint:
    scheme: "http://"
    host: "localhost"
    port: 8080

# AWS region is read from AWS_REGION environment variable

tofu:
  iac_directory: "/home/user/projects/dante/iac"
  backend:
    strategy: "http"
    # http.address, http.username, and http.password are read from
    # TF_HTTP_ADDRESS, TF_HTTP_USERNAME, and TF_HTTP_PASSWORD environment variables

tasks:
  # Get kubeconfig from existing cluster
  # cluster_name is read from DANTE_TASKS_GETKUBECONFIG_CLUSTERNAME
  get-kube-config:
    run_when: "always"

  # Get or generate NVCF API key for function invocation
  get-nvcf-api-key:
    clear_before_generate: true

  # Launch port forwards to NVCF services
  launch-kube-port-forward:
    port_forwards:
      grpc:
        namespace: nvcf
        target: "service/grpc"
        service_port: 10081
        local_port: 10081
      api:
        namespace: nvcf
        target: "service/api"
        service_port: 8080
        local_port: 8080
      api_grpc:
        namespace: nvcf
        target: "service/api"
        service_port: 9090
        local_port: 9090

  # Clean up any existing function (run twice for thoroughness)
  # function_name is read from DANTE_TASKS_DESTROYNVCFFUNCTION_FUNCTIONNAME
  destroy-nvcf-function: {}

  # Create NVCF function with streaming configuration
  # streaming_function_name and streaming_container_image are read from environment variables:
  #   DANTE_TASKS_CREATENVCFFUNCTION_STREAMINGFUNCTIONNAME
  #   DANTE_TASKS_CREATENVCFFUNCTION_STREAMINGCONTAINERIMAGE
  create-nvcf-function:
    # Container environment configuration for Kit application
    container_environment:
      - key: "NVDA_KIT_NVCF"
        value: "true"
      - key: "OMNICLIENT_HTTP_VERBOSE"
        value: "1"
      - key: "NVDA_KIT_FULLSCREEN_VIEWPORT"
        value: "is-set"
      - key: "AWS_S3_BUCKET"
        value: "your-bucket"
      - key: "AWS_REGION"
        value: "us-west-2"
      - key: "AWS_ACCESS_KEY_ID"
        value: "<YOUR AWS ACCESS KEY>"
      - key: "AWS_SECRET_ACCESS_KEY"
        value: "<AWS AWS SECRET KEY>"
      - key: "NVDA_KIT_ARGS"
        value: |
          --/log/file=/home/ubuntu/kit.log
          --/exts/omni.dante/enable_log_smuggling=true
          --/exts/omni.dante/enable_fps_reporting=true
          --/exts/omni.dante/load_time_reporting_output_dir=/tmp
          --/persistent/app/useFabricSceneDelegate=true
          --enable omni.ujitso.client
          --/persistent/UJITSO/geometry=false
          --/UJITSO/enabled=true
          --/app/useFabricSceneDelegate=true
          --/plugins/carb.tasking.plugin/threadCount=16
          --/plugins/omni.tbb.globalcontrol/maxThreadCount=16
          --/UJITSO/textures=true
          --/UJITSO/materials=true
          --/UJITSO/datastore/GRPCDataStore/selfFile/enabled=true
          --/UJITSO/datastore/grpcDnsName=ddcs.ddcs.svc.cluster.local:3010
          --/UJITSO/datastore/GRPCDataStore/useTLS=false
          --/crashreporter/url=https://services.nvidia.com/submit
          --/crashreporter/devOnlyOverridePrivacyAndForceUpload=1
          --/crashreporter/compressDumpFiles=1
          --/exts/omni.services.livestream.session/resumeTimeoutSeconds=300
          --/exts/omni.services.transport.server.http/port=8011
          --/app/livestream/nvcf/sessionResumeTimeoutSeconds=300
          --/app/usdrt/population/utils/populateAllAuthoredAttributes=false

  # Deploy function to NVCF cluster
  # deployment_specification.clusters is read from DANTE_TASKS_DEPLOYNVCFFUNCTION_DEPLOYMENTSPECIFICATION_CLUSTERS
  deploy-nvcf-function:
    skip_deployment_spec_validation: true
    deployment_specification:
      instance_type: "NCP.GPU.L40S_1x"
      gpu: "L40S"
      min_instances: "2"
      max_instances: "2"

  # Validate streaming works with frame capture
  validate-kas:
    latency:
      measure: false
      samples: 10
    frame_capture:
      capture_frame: true
      capture_browsers:
        - "chromium"
      compare_to_golden: true
      compare_tolerance: 0.75
      golden_path: "golden.png"
      scene_url: "https://example.invalid/path/to/scene.usd"
      collect_scene_stats: false
      kit_log_file: ""

  # Run comprehensive performance tests
  performance-test:
    browser_fps:
      collection_duration: 30s
      delay_before_start: 5s
      enabled: true
    command_macro:
      command_macro_path: "command_macro.json"
      execute_command_macro: true
      wait_time: 20m
    interaction_latency:
      change_threshold: 0.9
      delay_before_key_press: "5s"
      detection_timeout: 3s
      enabled: true
      key_press: "F7"
      num_runs: 10
      save_debug_screenshots: true

workflows:
  # Performance testing workflow
  perf:
    - name: "get-kube-config"
    - name: "launch-kube-port-forward"
    - name: "get-nvcf-api-key"
    - name: "destroy-nvcf-function"
    - name: "create-nvcf-function"
    - name: "deploy-nvcf-function"
    - name: "validate-kas"
    - name: "performance-test"
    - name: "destroy-nvcf-function"
```

## Understanding the Workflow

### Environment Variable Configuration

Dante supports configuration via environment variables following the pattern:

```
DANTE_<SECTION>_<SUBSECTION>_<KEY>=value
```

For example:
- `DANTE_TASKS_GETKUBECONFIG_CLUSTERNAME` sets `tasks.get-kube-config.cluster_name`
- `DANTE_TASKS_CREATENVCFFUNCTION_STREAMINGFUNCTIONNAME` sets `tasks.create-nvcf-function.streaming_function_name`

Environment variables take precedence over values in the YAML file, making them ideal for:
- CI/CD pipelines where values change per build
- Keeping sensitive data (API keys, passwords) out of configuration files
- Overriding specific values without modifying the base configuration

Standard environment variables are also supported:
- `NGC_CLI_API_KEY` for `ngc.api_key`
- `AWS_REGION` for `aws.region`
- `TF_HTTP_ADDRESS`, `TF_HTTP_USERNAME`, `TF_HTTP_PASSWORD` for Terraform backend

### 1. Get Kubeconfig

The `get-kube-config` task retrieves the kubeconfig for your existing EKS cluster. The `run_when: "always"` setting ensures this runs even if it's already been executed in a previous workflow run.

### 2. Launch Port Forwarding

The `launch-kube-port-forward` task establishes local port forwards to NVCF services running in your cluster:

- **Port 10081**: GRPC service for function management
- **Port 8080**: API service for function invocation
- **Port 9090**: API GRPC service

These port forwards allow Dante to communicate with NVCF services as if they were running locally.

### 3. Get NVCF API Key

The `get-nvcf-api-key` task generates or retrieves an API key for invoking NVCF functions. The `clear_before_generate: true` setting ensures a fresh key is generated for each test run.

### 4. Clean Up Existing Functions

The `destroy-nvcf-function` task is run **twice** to ensure any previously deployed functions are completely removed before creating new ones. This prevents conflicts and ensures a clean test environment.

### 5. Create NVCF Function

The `create-nvcf-function` task creates a new NVCF function with:

- **Streaming Configuration**: Configured for Kit App Streaming
- **Container Image**: Omniverse Kit application with Dante extensions
- **Environment Variables**: AWS credentials, UJITSO configuration, and Kit settings
- **Function IDs**: Specific function and version IDs (or auto-generated if omitted)

### 6. Deploy NVCF Function

The `deploy-nvcf-function` task deploys the function to your NVCF cluster with:

- **Instance Type**: L40S GPU instances
- **Scaling**: 2 instances (min and max)
- **Skip Validation**: For testing purposes

### 7. Validate Streaming

The `validate-kas` task validates that streaming works correctly:

- **Frame Capture**: Captures a frame from the stream using Chromium
- **Golden Image Comparison**: Compares captured frame to a golden image
- **Scene Loading**: Loads a specific USD scene for testing
- **Tolerance**: 75% pixel match threshold

### 8. Performance Testing

The `performance-test` task runs comprehensive performance benchmarks:

- **Browser FPS**: Measures frame rate in the browser for 30 seconds
- **Command Macro**: Executes a custom performance test macro
- **Interaction Latency**: Measures end-to-end latency from key press to visual change
  - Presses F7 key 10 times
  - Measures time to detect screen change (>10% different)
  - Generates histogram distribution of latencies
  - Saves debug screenshots

## Key Configuration Details

### NVCF Configuration

The `nvcf` configuration block is crucial for this workflow:

```yaml
nvcf:
  mode: "direct"
  grpc_endpoint:
    scheme: "http://"
    host: "localhost"
    port: 10081
  api_endpoint:
    scheme: "http://"
    host: "localhost"
    port: 8080
```

- **mode: "direct"**: Connects directly to NVCF services (not through NGC cloud)
- **localhost endpoints**: Uses local port forwards established by `launch-kube-port-forward`
- **Port 10081**: GRPC endpoint for function management
- **Port 8080**: API endpoint for function invocation

This configuration allows Dante to interact with NVCF services running in your Kubernetes cluster as if they were local services.

### Environment Variable Patterns

Many task configurations are set via environment variables to keep sensitive data secure and enable CI/CD automation:

| Environment Variable | Maps To | Purpose |
|---------------------|---------|---------|
| `NGC_CLI_API_KEY` | `ngc.api_key` | NGC authentication |
| `AWS_REGION` | `aws.region` | AWS region for resources |
| `TF_HTTP_ADDRESS` | `tofu.backend.http.address` | Terraform state backend URL |
| `TF_HTTP_USERNAME` | `tofu.backend.http.username` | Terraform backend auth |
| `TF_HTTP_PASSWORD` | `tofu.backend.http.password` | Terraform backend auth |
| `DANTE_TASKS_GETKUBECONFIG_CLUSTERNAME` | `tasks.get-kube-config.cluster_name` | Cluster name |
| `DANTE_TASKS_CREATENVCFFUNCTION_STREAMINGFUNCTIONNAME` | `tasks.create-nvcf-function.streaming_function_name` | Function name |
| `DANTE_TASKS_CREATENVCFFUNCTION_STREAMINGCONTAINERIMAGE` | `tasks.create-nvcf-function.streaming_container_image` | Container image |
| `DANTE_TASKS_DESTROYNVCFFUNCTION_FUNCTIONNAME` | `tasks.destroy-nvcf-function.function_name` | Function to destroy |
| `DANTE_TASKS_DEPLOYNVCFFUNCTION_DEPLOYMENTSPECIFICATION_CLUSTERS` | `tasks.deploy-nvcf-function.deployment_specification.clusters` | Target clusters |

## Command Macro

The performance test executes a command macro (`command_macro.json`) that should be placed in your workspace directory. Example macro:

```json
[
  {
    "name": "WaitForSecs",
    "properties": {
      "wait_for": 5.0,
      "cmd_name": "WaitForSecs"
    },
    "children": []
  },
  {
    "name": "Measure",
    "properties": {
      "tag": "Scene Load Time",
      "cmd_name": "ScopedSampleAggregator"
    },
    "children": [
      {
        "name": "LoadStage",
        "properties": {
          "path": "path://to-your-scene",
          "wait_for_geo_event": false,
          "cmd_name": "LoadStage"
        },
        "children": []
      },
      {
        "name": "WaitForFrames",
        "properties": {
          "wait_for": 60,
          "cmd_name": "WaitForFrames"
        },
        "children": []
      }
    ]
  }
]
```

## Expected Output

The workflow will:

1. Connect to your cluster
2. Establish port forwards (remain active throughout)
3. Generate NVCF API key
4. Clean up any existing functions
5. Create and deploy new function
6. Wait for function to be active
7. Validate streaming with frame capture
8. Run performance tests and collect metrics
9. Output results including:
   - Browser FPS measurements
   - Command macro execution times
   - Interaction latency histogram
   - Debug screenshots (if enabled)

## Results

Performance test results are saved to the `reports/` directory (configurable via `output_dir`):

- `browser_fps.json` - FPS measurements over time
- `command_macro_results.json` - Macro execution metrics
- `interaction_latency.json` - Latency histogram and statistics
- `interaction_debug_run*.png` - Debug screenshots for each latency test run
- `frame_chromium.png` - Captured frame from validation

## Troubleshooting

### Port Forward Issues

If port forwards fail to establish:
- Check that services exist: `kubectl get svc -n nvcf`
- Verify pod status: `kubectl get pods -n nvcf`
- Check for port conflicts: `lsof -i :10081,8080,9090`

### Function Creation Fails

If function creation fails:
- Verify NGC credentials are valid
- Check NVCF API logs: `kubectl logs -n nvcf -l app=api`
- Ensure function IDs are unique or remove them for auto-generation

### Performance Test Hangs

If performance test hangs:
- Reduce `command_macro.wait_time` for faster timeout
- Check browser connection in logs
- Verify streaming URL is accessible
- Ensure command macro JSON is valid

### Golden Image Mismatch

If frame comparison fails:
- Capture a new golden image from a known-good run
- Adjust `compare_tolerance` threshold
- Check scene URL is accessible
- Verify rendering is stable before capture

## Related Documentation

- [validate-kas task](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/ovonsm/docs/tasks/validate-kas.md)
- [performance-test task](../tasks/performance-test.md)
- [create-nvcf-function task](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/infrastructure/docs/tasks/create-nvcf-function.md)
- [deploy-nvcf-function task](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/infrastructure/docs/tasks/deploy-nvcf-function.md)
- [launch-kube-port-forward task](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/infrastructure/docs/tasks/launch-kube-port-forward.md)
- [get-nvcf-api-key task](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/infrastructure/docs/tasks/get-nvcf-api-key.md)
