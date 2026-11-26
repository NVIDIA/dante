# Validate NVCF Cluster

This dante example deploys an nvcf function of a streaming kit app, connects to it, streams
performance information back to the Dante binary, and validates the network.

```sh
docker run --rm -it \
    --network host \
    -v $(pwd):/etc/dante \
    --env-file <(env | grep "^DANTE_.*") \
    --env-file <(env | grep "^NGC_.*") \
    --env-file <(env | grep "^AWS_.*") \
    "dante:latest" \
    deploy
```

Before you run this locally, you will need to set some fields in this `dante.yaml` file.

```yaml
global:
    environment: "nvcf"
# Populate this ngc block with info about what org you want to deploy to.
ngc:
    org: "your-ngc-org"
    api_key: "<API KEY>"    # Your API Key goes here
    team: "byoc"
tasks:
    create-nvcf-function:
        streaming_function_name: "byoc-test"
        streaming_container_image: "nvcr.io/nvidia/omniverse/omni-dante-app:107.3.4-v25.12.9.1"  # The Kit app you want to deploy.
        container_environment:
            - key: "NVDA_KIT_NVCF"
              value: "true"
            - key: "OMNICLIENT_HTTP_VERBOSE"
              value: "1"
            - key: "NVDA_KIT_USD_URL"
              value: "https://example.invalid/path/to/scene.usd"
            - key: "NVDA_KIT_FULLSCREEN_VIEWPORT"
              value: "is-set"
    deploy-nvcf-function:
        nvcf:
            # This block is configured to deploy to a BYOC cluster. Your cluster information may vary.
            deployment_specifications:
                instance_type: "AWS.GPU.L40S_1x"
                gpu: "L40S"
                min_instances: "2"
                max_instances: "2"
                clusters: ["lls-dev"]
    validate-application:
        kas:
            latency:
                measure: true
            frame_capture:
                capture_frame: true
                capture_browsers:
                    - "chromium"
                compare_to_golden: true
                compare_tolerance: 0.75
                golden_path: "golden.png"
                scene_url: "https://example.invalid/path/to/scene.usd"
                collect_scene_stats: true
    test-streaming-network:
        concurrent_clients: 1
        test_duration: "10s"
        num_executions: 1
workflows:
  deploy:
    - name: "create-nvcf-function"
    - name: "deploy-nvcf-function"
    - name: "validate-application"
    - name: "test-streaming-network"
```
