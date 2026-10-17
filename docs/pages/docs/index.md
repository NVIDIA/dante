# Dante Documentation

## Workflow Architectures

### NemoClaw: End-to-End Operationalization

Dante orchestrates the full NemoClaw lifecycle across infrastructure provisioning, OpenShell isolation, OpenClaw or Hermes agents, local and remote inference, workload integrations, and observable run reports.

[![NemoClaw end-to-end operationalization workflow](assets/nemoclaw/nemoclaw_workflow.jpeg)](Tasks/nemoclaw/deploy-nemoclaw.md)

### Omniverse Streaming on NVCF

Dante validates the cloud, Kubernetes, GPU, networking, storage, security, and observability layers behind an Omniverse streaming deployment on NVIDIA Cloud Functions.

[![Omniverse Streaming on NVCF workflow](assets/ovs_on_nvcf_workflow.jpeg)](Dante%20by%20Example/validate-nvcf-cluster.md)

## Getting Started

- [Using Dante - Workflow Reference](Using%20Dante/workflow-reference.md) - Complete reference for Dante workflow files (dante.yaml)
- [Bundled Dante Skills](Using%20Dante/bundled-skills.md) - Discover, export, and maintain bundled AWS, Azure, and CSP skills

## NemoClaw and Local Inference

- [Provision NemoClaw VM](Tasks/nemoclaw/provision-nemoclaw-vm.md) - Create a GPU VM for NemoClaw through OpenTofu
- [Connect NemoClaw VM](Tasks/nemoclaw/connect-nemoclaw-vm.md) - Establish persistent SSH local forwards for OpenClaw and private inference endpoints
- [Deploy OpenShell](Tasks/nemoclaw/deploy-openshell.md) - Install OpenShell binaries where NemoClaw expects them
- [Deploy NemoClaw](Tasks/nemoclaw/deploy-nemoclaw.md) - Install NemoClaw on a DGX Spark or provisioned host over SSH
- [Deploy NemoHermes](Tasks/nemoclaw/deploy-nemohermes.md) - Install and onboard NemoHermes through the NemoClaw installer
- [Validate NemoClaw](Tasks/nemoclaw/validate-nemoclaw.md) - Run Dante post-install validation for OpenClaw or Hermes independently from raw deploy
- [Agent Eval](Tasks/nemoclaw/agent-eval.md) - Run deterministic task-efficacy scenarios and publish quality metrics
- [Validate Nemo Deep Code](Tasks/nemoclaw/validate-nemo-deep-code.md) - Validate NemoClaw's Deep Code Agent through the dcode CLI inside the OpenShell sandbox
- [AIPerf](Tasks/nemoclaw/aiperf.md) - Benchmark OpenAI-compatible inference endpoints and publish normalized metrics to the visualizer
- [Archive NemoClaw Run](Tasks/nemoclaw/archive-nemoclaw-run.md) - Create a self-contained evidence bundle for later benchmark analysis
- [Deploy Ollama](Tasks/nemoclaw/deploy-ollama.md) - Run Ollama as a Docker-hosted local inference provider with an API generation smoke test
- [Destroy Ollama](Tasks/nemoclaw/destroy-ollama.md) - Remove the Ollama container and optionally remove downloaded model data
- [Deploy vLLM](Tasks/nemoclaw/deploy-vllm.md) - Run vLLM as a Docker-hosted OpenAI-compatible local inference provider with a chat completion smoke test
- [Destroy vLLM](Tasks/nemoclaw/destroy-vllm.md) - Remove the vLLM container and optionally remove downloaded model data
- [Deploy NIM](Tasks/nemoclaw/deploy-nim.md) - Run NVIDIA NIM as a Docker-hosted OpenAI-compatible local inference provider with a warning-only chat completion smoke test
- [Destroy NIM](Tasks/nemoclaw/destroy-nim.md) - Remove the NIM container and optionally remove downloaded model data
- [Destroy NemoHermes](Tasks/nemoclaw/destroy-nemohermes.md) - Clean up NemoHermes through the NemoClaw destroy flow
- [Destroy NemoClaw](Tasks/nemoclaw/destroy-nemoclaw.md) - Remove a task-managed NemoClaw install and restore host state
- [Destroy OpenShell](Tasks/nemoclaw/destroy-openshell.md) - Remove OpenShell binaries installed by Dante
- [Deprovision NemoClaw VM](Tasks/nemoclaw/deprovision-nemoclaw-vm.md) - Remove the provisioned NemoClaw VM resources

## Developers

- [Struct Tags Reference](Developers/struct-tags.md) - Complete reference for all struct tags used in Dante configuration types
