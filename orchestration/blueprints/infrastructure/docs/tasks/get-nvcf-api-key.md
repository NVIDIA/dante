# Get NVCF API Key Task

## Overview

The `get-nvcf-api-key` task generates authentication tokens for interacting with a self-hosted NVIDIA Cloud Functions (NVCF) control plane. It retrieves an admin JWT token from OpenBao and generates an API key from the API Keys service, which can then be used by other tasks or workflows to authenticate with NVCF services.

This task is typically called at the end of `deploy-nvcf-control-plane` but can also be run independently to regenerate tokens.

## Configuration

The `get-nvcf-api-key` task configuration is defined under the `tasks.get-nvcf-api-key` section of your `dante.yaml` file.

```yaml
tasks:
  get-nvcf-api-key:
    skip: false
    registry_host: "nvcr.io"
    registry_repository: "your-ngc-org/your-repository"
    secrets:
      create: true
      name: "ngc-registry"
      username: "$oauthtoken"
      password: "${NGC_API_KEY}"
    openbao_namespace: "vault-system"
    apikeys_namespace: "api-keys"
    scopes:
      - "invoke_function"
      - "list_functions"
      - "queue_details"
      - "list_functions_details"
    clear_before_generate: false
    duration: "168h"
```

### Configuration Parameters

| Parameter | Type | Default | Description |
|-----------|------|---------|-------------|
| `skip` | bool | `false` | If true, skip generating the API key |
| `registry_host` | string | `"nvcr.io"` | Container registry hostname for pulling utility images |
| `registry_repository` | string | `""` | Required user-supplied repository path for utility images |
| `secrets.create` | bool | `true` | Whether to create the image pull secret |
| `secrets.name` | string | `"ngc-registry"` | Name of the image pull secret |
| `secrets.username` | string | `"$oauthtoken"` | Registry username |
| `secrets.password` | string | | Registry password/token (required) |
| `openbao_namespace` | string | `"vault-system"` | Kubernetes namespace where OpenBao is deployed |
| `apikeys_namespace` | string | `"api-keys"` | Kubernetes namespace where API Keys service is deployed |
| `scopes` | []string | `["invoke_function", "list_functions", "queue_details", "list_functions_details"]` | List of scopes to include in the generated API key |
| `clear_before_generate` | bool | `false` | If true, delete all existing API keys before generating a new one |
| `duration` | string | `"168h"` | Duration for which the API key will be valid (Go duration format: 24h, 168h, 720h, etc.) |
| `skip_generate_key` | *bool | `nil` | If true, skip API key generation and use the NGC API key from workflow `NGC.APIKey` config instead |

## Results

The task outputs the following results to `WorkflowResults.GetNvcfApiKey`:

| Field | Type | Description |
|-------|------|-------------|
| `mode` | string | NVCF mode (always "direct" for self-hosted control plane) |
| `admin_token` | string | Generated admin JWT token for administrative operations |
| `api_token` | string | Generated API key for making NVCF API calls |

## Usage Examples

### Basic Usage

Generate API keys with explicit utility-image coordinates:

```yaml
tasks:
  get-nvcf-api-key:
    registry_repository: "your-ngc-org/your-repository"
    secrets:
      password: "${NGC_API_KEY}"
```

### Custom Scopes

Generate an API key with specific scopes:

```yaml
tasks:
  get-nvcf-api-key:
    scopes:
      - "invoke_function"
      - "list_functions"
    secrets:
      password: "${NGC_API_KEY}"
```

### Clear Existing Keys

Delete all existing keys before generating a new one (useful for CI/CD to prevent key accumulation):

```yaml
tasks:
  get-nvcf-api-key:
    clear_before_generate: true
    secrets:
      password: "${NGC_API_KEY}"
```

### Custom Duration

Specify how long the API key should remain valid:

```yaml
tasks:
  get-nvcf-api-key:
    duration: "720h"  # 30 days
    secrets:
      password: "${NGC_API_KEY}"
```

Duration accepts Go duration format strings:

- `24h` - 24 hours (1 day)
- `168h` - 168 hours (7 days) - default
- `720h` - 720 hours (30 days)
- `8760h` - 8760 hours (365 days)

### Custom Namespaces

Override the default namespace locations:

```yaml
tasks:
  get-nvcf-api-key:
    openbao_namespace: "custom-vault"
    apikeys_namespace: "custom-api-keys"
    secrets:
      password: "${NGC_API_KEY}"
```

### Use Existing NGC API Key

Skip API key generation and use your existing NGC API key instead:

```yaml
ngc:
  api_key: "${NGC_API_KEY}"

tasks:
  get-nvcf-api-key:
    skip_generate_key: true
```

**When to use this:**

- You already have an NGC API key and want to reuse it
- You don't have the API Keys service deployed
- You're testing against NGC's production/staging NVCF API rather than a self-hosted control plane

**Behavior:**

- Returns the NGC API key from workflow `NGC.APIKey` config as the `api_token` in results
- Still generates the `admin_token` from OpenBao (required)
- Does not interact with the API Keys service
- Requires `NGC.APIKey` to be set in workflow configuration

## Running the Task

To run the task using the Dante CLI:

```bash
export DANTE_GLOBAL_BLOCKONEXIT=never && \
./src/dante/dante execute -w get-nvcf-api-key --workspace /path/to/workspace
```

Or as part of a workflow:

```yaml
workflow:
  - deploy-k8s
  - deploy-nvcf-control-plane
  - get-nvcf-api-key
```

## Dependencies

This task requires:

- A running Kubernetes cluster with kubeconfig access
- OpenBao deployed and accessible in the specified namespace
- API Keys service deployed and accessible in the specified namespace
- Valid NGC API key for pulling utility images

## Integration with Other Tasks

The `get-nvcf-api-key` task is automatically called by `deploy-nvcf-control-plane` after deploying all control plane components. The generated tokens are stored in `WorkflowResults` and can be accessed by subsequent tasks.

Other tasks that use these results:

- `create-nvcf-function` - Uses the API token to authenticate with NVCF API
- `deploy-nvcf-function` - Uses the API token for function deployment
- `destroy-nvcf-function` - Uses the API token for function deletion

## Notes

- The task creates temporary pods in the API Keys namespace to interact with the service
- API keys have a 7-day (168h) expiration by default, configurable via the `duration` parameter
- The `clear_before_generate` option is useful for CI/CD workflows to prevent key accumulation
- Admin tokens are JWT tokens used for administrative operations in the NVCF control plane
- API tokens (keys) are used for standard API operations like function invocation
- Duration must be specified in Go duration format (e.g., 24h, 168h, 720h)

## Troubleshooting

### "Failed to get OpenBao root token"

Ensure OpenBao is deployed and the `openbao-server-root-token` secret exists in the OpenBao namespace.

### "Failed to list API keys"

Check that the API Keys service is running and accessible. Verify the service URL format: `http://api-keys.<namespace>.svc.cluster.local:8080`

### "Failed to create image pull secret"

Ensure the NGC API key is valid and has permissions to access the registry.
