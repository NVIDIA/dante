# Local Kit App WebRTC Test

This Dante example connects to a Kit application that is already running locally (or on a remote machine you can reach directly), streams to it over WebRTC, and runs a `kitwebexerciser` test spec against it. No cloud deployment is needed -- just a Kit app with streaming enabled and a signaling address you can reach.

The example sends an `open_usda_literal` request to load a solid-color scene directly from a USDA string, then waits for the Kit app to confirm the scene was loaded.

## Prerequisites

- A Kit application running with WebRTC streaming enabled (the Kit Livestream extension)
- The Kit app must have the `omni.dante` extension loaded
- Network access to the Kit app's signaling server (IP + port)

## Running the Workflow

```bash
export DANTE_GLOBAL_BLOCKONEXIT=never && \
./src/dante/dante execute --workspace /path/to/workspace
```

Or with Docker:

```bash
docker run --rm -it \
    --network host \
    -v $(pwd):/etc/dante \
    --env-file <(env | grep "^DANTE_.*") \
    "dante:latest" \
    execute
```

## Configuration

The key difference from cloud-based examples is that you set the `signaling_server_override`, `signaling_port_override`, and `media_server_override` in the `global.streamer` block to point at your running Kit app, and you skip all NVCF deployment tasks.

### Minimal Configuration

Connect to a local Kit app, load a solid-red USDA scene, and verify the response:

```yaml
global:
  environment: "noop"
  streamer:
    signaling_server_override: "192.168.1.100"  # Your Kit app's IP address
    signaling_port_override: 49100              # Signaling port (Kit default is 49100)
    media_server_override: "192.168.1.100"      # Same IP for WebRTC media traffic

tasks:
  validate-kas:
    frame_capture:
      capture_frame: true
      capture_browsers:
        - "chromium"
    test_specs:
      - test_case:
          name: "Open USDA Literal Test"
          description: "Load a solid-color USDA scene and verify it loads successfully"
          steps:
            - id: "load_scene"
              name: "Send open_usda_literal request"
              action: "sendJson"
              payload:
                event_type: "open_usda_literal_request"
                payload:
                  id: 1
                  usda_literal: |
                    #usda 1.0
                    (
                        defaultPrim = "World"
                        upAxis = "Y"
                    )

                    def Xform "World"
                    {
                        def Mesh "ColorPlane"
                        {
                            int[] faceVertexCounts = [4]
                            int[] faceVertexIndices = [0, 1, 2, 3]
                            point3f[] points = [(-50, 0, -50), (50, 0, -50), (50, 0, 50), (-50, 0, 50)]
                            color3f[] primvars:displayColor = [(1, 0, 0)]
                        }
                    }

            - id: "wait_scene_loaded"
              name: "Wait for scene load confirmation"
              action: "waitForJson"
              timeout: 60000
              rules:
                - field: "event_type"
                  operator: "equals"
                  value: "open_usda_literal_response"
                - field: "payload.response"
                  operator: "equals"
                  value: true

workflows:
  deploy:
    - name: "validate-kas"
```

### Full Configuration

A more complete example that captures a frame from the stream, compares it to a golden image, and runs a `kitwebexerciser` test with before/after screenshots:

```yaml
global:
  environment: "noop"
  streamer:
    signaling_server_override: "192.168.1.100"  # Your Kit app's IP address
    signaling_port_override: 49100              # Signaling port (Kit default is 49100)
    media_server_override: "192.168.1.100"      # Same IP for WebRTC media traffic

tasks:
  validate-kas:
    # Frame capture with golden image comparison
    frame_capture:
      capture_frame: true
      capture_browsers:
        - "chromium"
      compare_to_golden: true
      compare_tolerance: 0.75       # 75% of pixels must match
      golden_path: "golden.png"     # Path to golden image in your workspace

    # WebRTC data channel tests
    test_specs:
      - test_case:
          name: "Open USDA Literal Test"
          description: "Load a solid-color USDA scene via the data channel and verify it renders"
          steps:
            # Step 1: Capture the viewport before loading the scene
            - id: "before_screenshot"
              name: "Capture viewport before scene load"
              action: "screenshot"
              filepath: "screenshots/before.png"
              description: "Viewport before USDA literal load"

            # Step 2: Send the USDA literal to load a solid red plane
            - id: "load_scene"
              name: "Send open_usda_literal request"
              action: "sendJson"
              payload:
                event_type: "open_usda_literal_request"
                payload:
                  id: 1
                  usda_literal: |
                    #usda 1.0
                    (
                        defaultPrim = "World"
                        upAxis = "Y"
                    )

                    def Xform "World"
                    {
                        def Mesh "ColorPlane"
                        {
                            int[] faceVertexCounts = [4]
                            int[] faceVertexIndices = [0, 1, 2, 3]
                            point3f[] points = [(-50, 0, -50), (50, 0, -50), (50, 0, 50), (-50, 0, 50)]
                            color3f[] primvars:displayColor = [(1, 0, 0)]
                        }
                    }

            # Step 3: Wait for the Kit app to confirm the scene was loaded
            - id: "wait_scene_loaded"
              name: "Wait for scene load confirmation"
              action: "waitForJson"
              timeout: 60000
              rules:
                - field: "event_type"
                  operator: "equals"
                  value: "open_usda_literal_response"
                - field: "payload.response"
                  operator: "equals"
                  value: true

            # Step 4: Let the scene settle before capturing
            - name: "Wait for scene to render"
              action: "sleep"
              duration: 3000

            # Step 5: Capture the viewport after loading the scene
            - id: "after_screenshot"
              name: "Capture viewport after scene load"
              action: "screenshot"
              filepath: "screenshots/after.png"
              description: "Viewport after USDA literal load"

workflows:
  deploy:
    - name: "validate-kas"
```

**Note**: To generate a golden image for the first time, run the workflow once with `compare_to_golden: false`, then copy the captured frame (`frames/frame_chromium.png`) to your workspace as `golden.png`.

## Kit App Requirements

The Kit app must have the `omni.dante` extension loaded. This extension handles the `open_usda_literal_request` message and loads the USDA content into the stage.

For log smuggling (streaming Kit logs back over WebRTC), add these Kit args:

```
--/exts/omni.dante/enable_log_smuggling=true
--/log/file=/path/to/kit.log
```

## Test Step Actions

The `kitwebexerciser` supports these test step actions:

| Action | Description | Key Fields |
|--------|-------------|------------|
| `sendJson` | Send a JSON payload over the WebRTC data channel | `payload` |
| `waitForJson` | Wait for a JSON event matching validation rules | `rules`, `timeout` |
| `sleep` | Pause execution for a duration | `duration` (ms) |
| `screenshot` | Capture and optionally compare a screenshot | `filepath`, `max_threshold` |

## Validation Rules

The `waitForJson` action supports these operators:

| Operator | Description | Example |
|----------|-------------|---------|
| `equals` | Field equals expected value | `field: "event_type", value: "open_usda_literal_response"` |
| `notNull` | Field exists and is not null | `field: "payload.response"` |
| `isArray` | Field is an array | `field: "payload.items"` |
| `greaterThan` | Field is greater than value | `field: "payload.count", value: 0` |
| `lessThan` | Field is less than value | `field: "payload.latency", value: 1000` |

Fields support dot notation for nested access (e.g., `payload.response`).

## Troubleshooting

### Connection Refused

If you see `ERR_CONNECTION_REFUSED`:

- Verify the Kit app is running and streaming is enabled
- Check the `signaling_server_override` and `signaling_port_override` values are correct
- Ensure no firewall is blocking the connection

### Scene Load Not Responding

If the `open_usda_literal_request` is sent but no response arrives:

- Verify the `omni.dante` extension is loaded in the Kit app
- Check Kit app logs for errors processing the message
- Ensure the USDA literal string is valid USD syntax

### Event Did Not Match Any Active Waiters

If you see events arriving but not matching:

- Check the `field` paths in your `rules` match the actual event structure
- Use the log output to inspect the exact payload structure
- Remember that DANTE bridge wraps events: the response is typically at `payload.response`, not `response`
