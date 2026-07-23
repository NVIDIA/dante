# UDP Router Helm Chart

This Helm chart deploys the UDP Router for NVCF Low Latency Streaming (LLS).

## Overview

The chart creates:
- A **Deployment** per public IP (for multi-AZ support)
- A **public NLB Service** per deployment (AWS Network Load Balancer with EIP)
- An **internal ClusterIP Service** (`nvcf-sbs`) for HTTP API access
- Optional **ExternalName Service** in another namespace

## Prerequisites

- Kubernetes cluster (AWS EKS recommended)
- Helm 3.x
- AWS Load Balancer Controller installed
- Elastic IP(s) allocated in AWS
- Notary service running in the cluster (for JWT validation)

## Quick Start

```yaml
# values.yaml
publicIPs:
  - ip: "44.236.54.121"
    aws:
      eipAllocationId: "eipalloc-055636676c84e9660"
      subnet: "subnet-abc123"
      az: "us-west-2a"

imagePullSecretName: nvcr-secret
```

```bash
helm install udprouter ./chart -n rproxy-system --create-namespace -f values.yaml
```

## Configuration

### Required Parameters

| Parameter | Description |
|-----------|-------------|
| `publicIPs` | List of public IP configurations |
| `publicIPs[].ip` | The public IP address |

### AWS-Specific Parameters (Optional)

If the `aws` block is present, AWS NLB annotations are added to the LoadBalancer service:

| Parameter | Description |
|-----------|-------------|
| `publicIPs[].aws.eipAllocationId` | AWS EIP Allocation ID |
| `publicIPs[].aws.subnet` | AWS Subnet ID |
| `publicIPs[].aws.az` | Availability Zone (optional, pins pod to AZ) |

### Optional Parameters

| Parameter | Description | Default |
|-----------|-------------|---------|
| `image.repository` | Container image | `nvcr.io/.../udprouter` |
| `image.tag` | Image tag | `latest` |
| `imagePullSecretName` | Image pull secret name | `""` |
| `env.lbPort` | UDP port for STUN/LLS | `5004` |
| `logging.level` | Log level | `debug` |
| `logging.format` | Log format | `json` |
| `service.name` | Internal service name | `nvcf-sbs` |
| `service.createExternalName` | Create ExternalName service | `false` |
| `notary.service` | Notary service name | `notary` |
| `notary.namespace` | Notary namespace | `nvcf` |
| `notary.port` | Notary port | `8080` |

## Services

### Public LoadBalancer (`<release>-public-<n>`)
- AWS NLB with static Elastic IP
- UDP port 5004 for STUN/LLS traffic
- Health checks on TCP port 8000

### Internal Service (`nvcf-sbs`)
- ClusterIP service for internal access
- HTTP API on port 8000
- Metrics on port 9090
- STUN on UDP port 5004

## Multi-AZ Deployment

Deploy across multiple AZs for high availability:

```yaml
publicIPs:
  - ip: "44.236.54.121"
    aws:
      eipAllocationId: "eipalloc-aaa"
      subnet: "subnet-aaa"
      az: "us-west-2a"
  - ip: "44.237.100.50"
    aws:
      eipAllocationId: "eipalloc-bbb"
      subnet: "subnet-bbb"
      az: "us-west-2b"
```

Each public IP creates a separate Deployment pinned to that AZ.

## Monitoring

```bash
# Check pod status
kubectl get pods -n rproxy-system -l app.kubernetes.io/name=rproxy

# View logs
kubectl logs -n rproxy-system -l app.kubernetes.io/name=rproxy -f

# Check metrics
kubectl port-forward -n rproxy-system svc/nvcf-sbs 9090:9090
curl http://localhost:9090/metrics
```

## Health Endpoints

- `GET /v1/health` - Liveness check
- `GET /v1/ready` - Readiness check
- `GET /metrics` - Prometheus metrics
- `GET /debug/stats` - Runtime statistics

## Uninstall

```bash
helm uninstall udprouter -n rproxy-system
```
