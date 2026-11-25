# Generate NVCF API Key

This Dante example shows how to generate an NVCF API Key for an existing self-hosted NVCF control plane. This is useful when you need to refresh expired keys or create new keys for CI/CD pipelines.

## Prerequisites

Before running this example, you need:

1. **Kubeconfig**: A valid kubeconfig file with access to your Kubernetes cluster where NVCF control plane is deployed
2. **NGC API Key**: Required for pulling utility images from NGC registry
3. **AWS Credentials** (optional): Only required if your cluster uses IAM authentication

### Getting a Kubeconfig

If you deployed your cluster with Dante, you can retrieve the kubeconfig:

For EKS clusters:

```bash
export DANTE_GLOBAL_BLOCKONEXIT=never && \
./src/dante/dante execute -w get-kube-config --workspace /path/to/workspace
```

The kubeconfig will be written to the path specified in your `deploy-k8s` task configuration (typically `./kubeconfig.yaml`).

Alternatively, you can use `aws eks` CLI:

```bash
aws eks update-kubeconfig --name <cluster-name> --region <region> --kubeconfig ./kubeconfig.yaml
```

### AWS IAM Authentication

If your cluster uses IAM for authentication (common with EKS), you'll need AWS credentials available as environment variables:

```bash
export AWS_ACCESS_KEY_ID="your-access-key"
export AWS_SECRET_ACCESS_KEY="your-secret-key"
export AWS_REGION="us-west-2"
```

## Running the Example

### Using Dante Binary

```bash
export DANTE_GLOBAL_BLOCKONEXIT=never && \
./src/dante/dante execute -w get-nvcf-api-key --workspace /path/to/workspace
```

### Using Docker

```bash
docker run --rm -it \
    --network host \
    -v $(pwd):/etc/dante \
    --env-file <(env | grep "^DANTE_.*") \
    --env-file <(env | grep "^NGC_.*") \
    --env-file <(env | grep "^AWS_.*") \
    "dante:latest" \
    execute -w get-nvcf-api-key
```

## Minimal Configuration

Create a `dante.yaml` file with the minimal configuration:

```yaml
kube:
  kubeconfig_path: "./kubeconfig.yaml"

ngc:
  api_key: "${NGC_API_KEY}"

tasks:
  get-nvcf-api-key:
    secrets:
      password: "${NGC_API_KEY}"
```

## Full Configuration Example

For more control over the API key generation:

```yaml
kube:
  kubeconfig_path: "./kubeconfig.yaml"

ngc:
  api_key: "${NGC_API_KEY}"

tasks:
  get-nvcf-api-key:
    # Skip this task
    skip: false
    
    # Registry configuration for pulling utility images
    registry_host: "nvcr.io"
    registry_repository: "your-org/your-team"
    
    # Image pull secret configuration
    secrets:
      create: true
      name: "ngc-registry"
      username: "$oauthtoken"
      password: "${NGC_API_KEY}"
    
    # Override default namespaces if your control plane uses custom namespaces
    openbao_namespace: "vault-system"
    apikeys_namespace: "api-keys"
    
    # API key scopes - customize based on your needs
    scopes:
      - "invoke_function"
      - "list_functions"
      - "queue_details"
      - "list_functions_details"
    
    # Clear existing API keys before generating new one
    # Useful for CI/CD to prevent key accumulation
    clear_before_generate: true
    
    # How long the API key should be valid (duration format: 24h, 168h, 720h, etc.)
    # Default is 168h (7 days)
    duration: "168h"

workflows:
  default:
    - name: get-nvcf-api-key
```

## Configuration Options

### Duration Format

The `duration` parameter accepts Go duration strings:

- `24h` - 24 hours (1 day)
- `168h` - 168 hours (7 days) - **default**
- `720h` - 720 hours (30 days)
- `8760h` - 8760 hours (365 days)

Note: Longer durations may be restricted by your NVCF control plane policy.

### API Key Scopes

Available scopes for the API key:

| Scope | Description |
|-------|-------------|
| `invoke_function` | Allows invoking/calling NVCF functions |
| `list_functions` | Allows listing available functions |
| `queue_details` | Allows viewing queue details and status |
| `list_functions_details` | Allows viewing detailed function information |

You can customize the scopes based on your security requirements. For example, a read-only API key would only include `list_functions` and `list_functions_details`.

### Clear Before Generate

When `clear_before_generate: true`, all existing API keys will be deleted before creating a new one. This is particularly useful for:

- CI/CD pipelines to avoid accumulating keys
- Ensuring only one active key exists
- Cleaning up test/development keys

## Output

After successful execution, the task generates two types of tokens:

1. **Admin Token**: A JWT token for administrative operations
2. **API Key**: The token used for making NVCF API calls

These tokens are stored in the workflow results and can be accessed by subsequent tasks. You can also find them in the Dante output logs.

### Using the Generated API Key

The API key can be used with the NVCF API endpoints:

```bash
# Example: List functions
curl -H "Authorization: Bearer <api-key>" \
     http://localhost:8080/v2/nvcf/functions

# Example: Invoke a function
curl -H "Authorization: Bearer <api-key>" \
     -X POST http://localhost:8080/v2/nvcf/invocations \
     -d '{"function_id": "..."}'
```

## Integration with Other Tasks

The `get-nvcf-api-key` task is typically used in conjunction with other NVCF tasks:

```yaml
workflows:
  deploy:
    - name: deploy-k8s
    - name: deploy-nvcf-control-plane
    - name: get-nvcf-api-key
    - name: create-nvcf-function
    - name: deploy-nvcf-function
```

The generated tokens are automatically passed to subsequent tasks that need NVCF authentication.

## Troubleshooting

### "kubeconfig path does not exist"

This error means the specified kubeconfig file wasn't found. Verify:

- The path in `kube.kubeconfig_path` is correct
- The file exists at that location
- You have read permissions for the file

### "Failed to get OpenBao root token"

This indicates OpenBao is not accessible or not deployed. Ensure:

- OpenBao is deployed in the specified namespace (default: `vault-system`)
- The `openbao-server-root-token` secret exists
- Your kubeconfig has permissions to access the namespace

### "Failed to list API keys"

Check that:

- The API Keys service is running in the specified namespace (default: `api-keys`)
- The service is accessible at `http://api-keys.<namespace>.svc.cluster.local:8080`
- Your NGC API key is valid and can pull the utility images

### AWS IAM Authentication Issues

If you're getting authentication errors with EKS:

```bash
# Verify your AWS credentials
aws sts get-caller-identity

# Ensure credentials are exported
export AWS_ACCESS_KEY_ID="..."
export AWS_SECRET_ACCESS_KEY="..."
export AWS_REGION="us-west-2"

# Test cluster access
kubectl --kubeconfig ./kubeconfig.yaml get nodes
```

## Examples by Use Case

### CI/CD Pipeline

For automated key generation in CI/CD:

```yaml
tasks:
  get-nvcf-api-key:
    clear_before_generate: true  # Clean up old keys
    duration: "24h"              # Short-lived key for CI
    secrets:
      password: "${NGC_API_KEY}"
```

### Development Environment

For local development with longer-lived keys:

```yaml
tasks:
  get-nvcf-api-key:
    clear_before_generate: false  # Keep existing keys
    duration: "720h"              # 30-day key
    secrets:
      password: "${NGC_API_KEY}"
```

### Read-Only Access

For monitoring or auditing purposes:

```yaml
tasks:
  get-nvcf-api-key:
    scopes:
      - "list_functions"
      - "list_functions_details"
      - "queue_details"
    secrets:
      password: "${NGC_API_KEY}"
```

## Security Best Practices

1. **Rotate Keys Regularly**: Use shorter durations and regenerate keys periodically
2. **Limit Scopes**: Only grant the minimum required scopes for each use case
3. **Clean Up**: Use `clear_before_generate: true` in automated workflows
4. **Secure Storage**: Never commit API keys to version control
5. **Environment Variables**: Use environment variables for sensitive values like NGC API keys
