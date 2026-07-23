# Deploy to AKS

This dante example deploys an application to AKS.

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
  environment: "aks"
  logging:
    level: debug
    structured: false
  visualizer:
    enabled: true
  defaults:
    environment: "aks"
    version: "1.10.1"
    aks:
      location: "eastus"
      resource_group_name: "rg-aksdante"
    tls:
      enabled: false

tofu:
  state_file: "./tmp/mnt/aks-test.tfstate"

# Populate this block with your NGC information.
ngc:
  org: "nvidian"
  api_key: ""
  team: ""

# YPopulate this block with your Azure auth information.
aks:
  location: "eastus"
  resource_group_name: ""
  subscription_id: ""
  tenant_id: ""
  client_id: ""
  client_secret: ""

tasks:
  quota-check:
    skip: false
  deploy-k8s:
    skip_apply: false
    environment: "aks"
    cluster_name: "aksdante"
    gpu_nodes: 1
    output_kubeconfig: "./tmp/kubeconfig.yaml"
    aks:
      base_domain: "nvidia.com"
  deploy-nvcf-function: {}
  remove-infra:
    environment: "generic"
  destroy-k8s: {}
  validate-k8s:
    skip: true
  report_generator:
    file:
      path: "/tmp/aks.json"
```
