# Deploy NVCF Gateway Routes

## Overview

The `deploy-nvcf-gateway-routes` task deploys Envoy Gateway and configures Kubernetes Gateway API resources for NVCF traffic routing on self-managed Kubernetes clusters. This task:

- Installs Gateway API CRDs (standard and experimental for TCPRoute support)
- Deploys Envoy Gateway controller using Helm
- Creates a GatewayClass resource
- Creates a Gateway resource with AWS NLB annotations
- Verifies Gateway deployment and retrieves the NLB address

This task is designed for routing both HTTP and TCP traffic to NVCF functions running on self-managed Kubernetes environments.

## Configuration

The `deploy-nvcf-gateway-routes` task configuration is defined under the `tasks.deploy-nvcf-gateway-routes` section of your `dante.yaml` file.

```yaml
tasks:
  deploy-nvcf-gateway-routes:
    skip: false
    gateway_api_version: "v1.1.0"
    envoy_gateway_version: "v1.1.2"
    envoy_gateway_chart: "oci://docker.io/envoyproxy/gateway-helm"
    envoy_gateway_name: "eg"
    gateway_listener_http_port: 80
    gateway_listener_tcp_port: 10081
    chart_path: "/path/to/nvcf-routes-chart"
    domain: "example.com"
```

## Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the task is skipped |
| `gateway_api_version` | string | `v1.1.0` | No | Version of Gateway API CRDs to install |
| `envoy_gateway_version` | string | `v1.1.2` | No | Version of Envoy Gateway to install |
| `envoy_gateway_chart` | string | `oci://docker.io/envoyproxy/gateway-helm` | No | OCI registry path for Envoy Gateway Helm chart |
| `envoy_gateway_name` | string | `eg` | No | Name for the Envoy Gateway Helm release and GatewayClass |
| `gateway_listener_http_port` | integer | `80` | No | HTTP listener port for the Gateway |
| `gateway_listener_tcp_port` | integer | `10081` | No | TCP listener port for the Gateway |
| `chart_path` | string | - | No | Path to the NVCF Gateway Routes Helm chart (for HTTPRoute/TCPRoute configurations) |
| `domain` | string | - | No | Domain to use for routes. If empty, will auto-detect from Gateway NLB address |

## Prerequisites

- **Kubernetes Cluster**: A running Kubernetes cluster (EKS, AKS, or self-managed)
- **Kubeconfig**: Valid kubeconfig with cluster admin permissions
- **AWS Environment**: For NLB provisioning (if using AWS)

## Examples

### Basic Gateway Deployment

```yaml
global:
  environment: nvcf-byoc

tasks:
  deploy-k8s:
    cluster_name: "nvcf-cluster"
    gpu_nodes: 2
  
  deploy-nvcf-gateway-routes:
    domain: "nvcf.example.com"
    chart_path: "./charts/nvcf-routes"

workflows:
  deploy:
    - name: deploy-k8s
    - name: deploy-nvcf-gateway-routes
```

### Custom Gateway Version

```yaml
tasks:
  deploy-nvcf-gateway-routes:
    gateway_api_version: "v1.2.0"
    envoy_gateway_version: "v1.2.0"
    domain: "api.example.com"
```

### Custom Listener Ports

```yaml
tasks:
  deploy-nvcf-gateway-routes:
    gateway_listener_http_port: 8080
    gateway_listener_tcp_port: 9000
    domain: "functions.example.com"
```

### Skip Gateway Deployment

```yaml
tasks:
  deploy-nvcf-gateway-routes:
    skip: true
```

### Using Environment Variables

You can override configuration using environment variables:

```bash
export DANTE_TASKS_DEPLOYNVCFGATEWAYROUTES_DOMAIN="custom.example.com"
export DANTE_TASKS_DEPLOYNVCFGATEWAYROUTES_GATEWAYWAYAPIVERSION="v1.2.0"

./dante execute -w deploy
```

## Output

The `deploy-nvcf-gateway-routes` task returns a `Result` object:

| Field | Type | Description |
|-------|------|-------------|
| `gateway_address` | string | The NLB address assigned to the NVCF Gateway (e.g., `abc123.elb.us-west-2.amazonaws.com`) |

The gateway address can be used by downstream tasks for DNS configuration or routing setup.

## Behavior

1. **Install Gateway API CRDs**: Installs both standard and experimental Gateway API CRDs to support HTTP and TCP routing
2. **Create Envoy Gateway Namespace**: Creates `envoy-gateway-system` namespace for the controller
3. **Install Envoy Gateway**: Deploys Envoy Gateway controller using Helm
4. **Create GatewayClass**: Creates a GatewayClass resource named `eg` that references the Envoy Gateway controller
5. **Create Gateway Namespace**: Creates `envoy-gateway` namespace for gateway resources
6. **Create Gateway**: Creates the `nvcf-gateway` Gateway resource with:
   - AWS NLB annotations for internet-facing load balancer
   - HTTP listener on configured port (default: 80)
   - TCP listener on configured port (default: 10081)
7. **Verify Gateway**: Waits up to 5 minutes for the Gateway to be programmed and NLB to be provisioned
8. **Retrieve NLB Address**: Extracts the NLB DNS name for use by other tasks
9. **Idempotent**: Running the task multiple times is safe; existing resources are preserved

## Future Enhancements

The following features are planned for future releases:

- **Custom DNS Configuration**: Integration with AWS Route53 and external-dns for automatic DNS management
- **TLS/HTTPS Support**: HTTPS listener configuration with AWS ACM certificate integration

## Usage in Workflows

### Complete OV on SM Workflow

```yaml
global:
  environment: nvcf-byoc

ngc:
  org: "your-org-id"
  api_key: "nvapi-xxxx"

aws:
  region: "us-west-2"

tasks:
  deploy-k8s:
    cluster_name: "nvcf-byoc-cluster"
    gpu_nodes: 2
    compute_nodes: 2
    eks:
      availability_zones: ["us-west-2a", "us-west-2b"]
  
  deploy-nvcf-byoc:
    skip: false
  
  deploy-nvcf-gateway-routes:
    domain: "nvcf.example.com"

workflows:
  deploy:
    - name: deploy-k8s
    - name: deploy-nvcf-byoc
    - name: deploy-nvcf-gateway-routes
```

### Gateway-Only Deployment

If you already have a cluster and NVCF setup, you can deploy just the gateway:

```yaml
tasks:
  deploy-nvcf-gateway-routes:
    domain: "api.mycompany.com"

workflows:
  setup-gateway:
    - name: get-kube-config
    - name: deploy-nvcf-gateway-routes
```

## Related Tasks

- `deploy-k8s` - Deploys the Kubernetes cluster infrastructure
- `deploy-nvcf-byoc` - Deploys NVCF BYOC components
- `get-kube-config` - Retrieves Kubernetes cluster credentials
- `deploy-nvcf-function` - Deploys NVCF functions to the cluster

## Troubleshooting

### Gateway CRDs Not Found

If you see errors about Gateway API resources not being found:

- Ensure the Gateway API CRDs were installed successfully
- Check the `gateway_api_version` is compatible with your Kubernetes version
- Verify CRDs are present: `kubectl get crd gateways.gateway.networking.k8s.io`

### Envoy Gateway Installation Failed

If the Envoy Gateway Helm installation fails:

- Check that the `envoy_gateway_chart` OCI URL is accessible
- Verify the `envoy_gateway_version` exists in the registry
- Review Helm logs for specific errors

### Gateway Not Programmed

If the Gateway resource doesn't reach `Programmed=True` status:

- Check Envoy Gateway controller logs: `kubectl logs -n envoy-gateway-system -l control-plane=envoy-gateway`
- Verify the GatewayClass is accepted: `kubectl get gatewayclass eg -o yaml`
- Ensure AWS credentials are properly configured for NLB provisioning

### NLB Address Not Assigned

If the NLB address is not retrieved after 5 minutes:

- Check Gateway status: `kubectl get gateway nvcf-gateway -n envoy-gateway -o yaml`
- Verify AWS has capacity to provision NLBs in your region
- Check for any AWS service limits or quotas
- Review AWS CloudTrail for ELB API errors

### Idempotency Issues

If re-running the task causes errors:

- The task is designed to be idempotent using `kubectl apply`; Gateway API CRDs use `--server-side` to avoid the last-applied annotation size limit
- Namespace and resource creation should succeed even if they already exist
- If you see "AlreadyExists" errors, they can usually be safely ignored

## Command Line Usage

Run the task directly:

```bash
# Deploy gateway with default configuration
./dante execute -w deploy --workspace ./my-workspace

# Deploy with custom domain
export DANTE_TASKS_DEPLOYNVCFGATEWAYROUTES_DOMAIN="custom.example.com"
./dante execute -w deploy --workspace ./my-workspace

# Skip gateway deployment
export DANTE_TASKS_DEPLOYNVCFGATEWAYROUTES_SKIP=true
./dante execute -w deploy --workspace ./my-workspace
```

## Additional Resources

- [Envoy Gateway Documentation](https://gateway.envoyproxy.io/)
- [Kubernetes Gateway API](https://gateway-api.sigs.k8s.io/)
- [AWS Network Load Balancer](https://docs.aws.amazon.com/elasticloadbalancing/latest/network/)

