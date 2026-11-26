---
name: destroy-kit-slim-aks
description: Use this skill when the user invokes /destroy-kit-slim-aks or asks to uninstall, tear down, or destroy the kit-slim AKS deployment.
disable-model-invocation: true
---

## Dante Skill Source

This bundled skill is maintained in Dante under `src/skills`. Keep the guidance here aligned with the Dante tasks and charts it references.

## Dante Kit Slim Alignment

Dante's `deploy-slim-kit-task` renders its embedded Kit Slim chart with a per-instance `ClusterIP` service and a per-instance `NodePort` service by default. The chart uses `ngc-secret` as the image pull secret, exposes media as UDP port 80 targeting 47998, signaling as TCP port 443 targeting 49200, and health as TCP port 8080. Public LoadBalancer workflows must preserve that streaming port layout when adapting the chart for EKS or AKS.

For mixed MIG, set Dante workflow fields such as `tasks.deploy-slim-kit-task.gpu_resource_name` or `tasks.deploy-okas.bootstrap.app_manifests.profile_gpu_resource_name` to Kubernetes allocatable resource names from node status, for example `nvidia.com/mig-1g.24gb` or `nvidia.com/mig-2g.48gb`. The `+gfx` suffix can appear in GPU Operator MIG profile configuration to indicate graphics support, but it is not part of the Kubernetes resource name requested by workloads.

For AKS workflows, explicitly ask for the Azure resource group and AKS cluster, run `az aks get-credentials --resource-group <resource-group> --name <aks-cluster> --overwrite-existing`, and verify available GPU or MIG resources from node allocatable output before selecting `gpu_resource_name`.

Uninstall the kit-slim-aks Helm release.

> **SHELL: ALWAYS use `bash`. NEVER use `sh`. NEVER use `/bin/sh`. NEVER use `sh -c`.**
>
> Every shell command, every fenced code block, and every Bash-tool / `run_shell` invocation in this skill MUST be executed under `bash`. Running these snippets with `sh` WILL fail — they rely on Bash-only features such as `set -euo pipefail`, `[[ ... ]]`, `$'...'`, arrays, `<(...)` process substitution, and `${var//x/y}` expansion. If a shell script file is written, its shebang MUST be `#!/usr/bin/env bash`. If a subshell is required, use `bash -c`, not `sh -c`. This rule is unconditional and applies even if a tool's default interpreter is `sh` — override it.

Assume the user already has an Azure resource group name and an AKS cluster running.

## Required behavior

1. Ask for AKS context:
   - `Azure resource group name?`
   - `AKS cluster name?`

2. Set AKS context and verify access:
   - `az aks get-credentials --resource-group <resource-group> --name <aks-cluster> --overwrite-existing`
   - `kubectl get nodes`

3. Ask for namespace:
   `Namespace to destroy from? (default: omniverse)`

4. Confirm the release exists:
   - `helm status <release> -n <namespace>`
   - If not found, return: `Release <release> not found in namespace <namespace>. Nothing to destroy.`
5. Uninstall the release:
   - `helm uninstall <release> -n <namespace> --wait`
6. Return:
   - release name
   - namespace
   - confirmation that uninstall succeeded

## Inputs

- `release` (default: `kit-slim-aks`)
- `namespace` (default: `omniverse`)
