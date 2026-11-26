<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# DSX OS common services through NCPDK on an NVKE cluster

This workspace takes one arm64 host from bare to a DSX OS common-services
cluster (CSC) whose Argo CD Applications are all Synced and Healthy. It runs
in one DANTE workflow, with no scripts outside DANTE:

1. The DSX OS simulator site, with `csc-host` booting the NVKE node image
   (`validate-dsx-site-host`, `deploy-dsx-site`, `validate-dsx-site`; see
   [../dsx-os-sim](../dsx-os-sim/README.md)).
2. NCPDK's tools (`install-ncpdk-tools`): the collection, deployctl and the
   host commands it lacks. The cluster trust in step 4 uses the host's
   `kubectl` too.
3. An NVKE CSC on `csc-host`, made by `nvkectl bootstrap site`
   (`provision-nvke-csc`).
4. A lab secret store and identity provider, trusting the CSC's service
   accounts (`deploy-local-identity`).
5. The site render (`render-ncpdk-site`), and the store entries that the
   render's secrets-operator objects read (`deploy-local-identity` again,
   with `seed_cluster`).
6. deployctl's bring-up of the OSS common-services blueprint (`deploy-ncpdk`
   with `validate`, `enroll`, `apply` and `check`).

The `destroy-dsx-os-sim-ncpdk` workflow removes it all again, consumers
first.

## Prerequisites

- The host requirements of [../dsx-os-sim](../dsx-os-sim/README.md): arm64,
  passwordless `sudo` for the SSH user, nested KVM, Docker for the host
  container.
- The host can reach the registries and download sites below. Go 1.26,
  `uv`, `kubectl` and `helm` come from `install-ncpdk-tools.host_tools`, which
  links each one into `/usr/local/bin` unless the host already has a command
  there.
- An OCI registry that the host can reach, for the artifact catalog of
  `deploy-dsx-site` and `install-ncpdk-tools` (`registry`). The tasks pull an
  artifact from it, and build the ones it does not have.
  To build the InfraSim image that the site's racks run, set
  `stratum_repository` in the `dsx-site` settings; an empty registry needs it.
- Read access to NCPDK and deployctl at the pinned commits.
- Docker on the host, to build the SBOM materializer image from the NCPDK
  checkout's dsx-sbom Dockerfile. The build pulls the deployctl image that
  the Dockerfile names (`install-ncpdk-tools.deployctl_image` changes it).
- Read access, with the NGC API key, to the NGC repositories that the SBOM's
  applications pull their images and charts from.

## Files

| File | Used by |
| --- | --- |
| `dante.yaml` | The workflows and every task's settings. |
| `site-files/` | `render-ncpdk-site`: NICo's site files, written under `clusters/dsx-sim-csc/files` before the render. |
| `manifests/dnsendpoint-stub-crd.yaml` | `deploy-ncpdk`: the DNSEndpoint definition. The render turns external-dns off, and the event-bus and dsx-identity applications create DNSEndpoint objects. Nothing acts on them. |
| `manifests/site-issuer-policy.yaml` | `deploy-ncpdk`: the cert-manager approval policy for the site issuer. It is applied during `apply` as soon as its CRD exists. |

## Configure

1. Copy this directory into a new DANTE workspace.
2. Replace every `REPLACE_WITH_*` value and every `registry.example.com` and
   `git.example.com` location in `dante.yaml`.
3. Set the secrets in the environment of the DANTE process. None of them
   belongs in `dante.yaml`:

   | Variable | For |
   | --- | --- |
   | `DSX_SITE_REGISTRY_USER`, `DSX_SITE_REGISTRY_TOKEN` | The artifact registry of `deploy-dsx-site` and `install-ncpdk-tools`. |
   | `DSX_SITE_GIT_TOKEN` | Private `https://` sources of the dsx-site artifacts the registry does not have (vmctl and vmctl-library). |
   | `DSX_SITE_STRATUM_GIT_TOKEN` | `stratum_repository` and its private Cargo dependencies, when the registry does not have the InfraSim image. |
   | `NGC_CLI_API_KEY` | `ngc.api_key`: sealed into the generated inventory, written to the store entries whose kind is `ngc_api_key`, and used by the pull preflight of `render-ncpdk-site`. |
   | `NCPDK_GIT_TOKEN`, `DEPLOYCTL_GIT_TOKEN` | Private `https://` NCPDK and deployctl repositories. |

4. The seed plan comes from the render. A chart that Argo CD fetches from a
   Helm repository is not in the render: the second `deploy-local-identity`
   step lists it under `review`. To seed the entries such a chart reads, add
   a seed overrides file to that step (`seed_overrides_path`).


## Run

From the DANTE repository root:

```bash
just dante-build
src/dante/dante execute --workspace /absolute/path/to/workspace --workflow deploy-dsx-os-sim-ncpdk
src/dante/dante execute --workspace /absolute/path/to/workspace --workflow check-dsx-os-sim-ncpdk
src/dante/dante execute --workspace /absolute/path/to/workspace --workflow destroy-dsx-os-sim-ncpdk
```

| Workflow | Result |
| --- | --- |
| `deploy-dsx-os-sim-ncpdk` | The site, the CSC, the identity services, the render and the bring-up. `deploy-ncpdk check` passes when `bootstrapSecrets`, `argocd` and `argocdApps` succeed. `siteHealth` and `machineIngest` are off and reported as skipped. |
| `check-dsx-os-sim-ncpdk` | The site's health check, the CSC's state and `deploy-ncpdk check`, without changes. |
| `destroy-dsx-os-sim-ncpdk` | deployctl deletes `argocdApps`, `argocd` and `bootstrapSecrets`; then `destroy-ncpdk-site`, `destroy-ncpdk-tools`, `destroy-local-identity`, `destroy-nvke-csc` and `destroy-dsx-site` each remove what their deploy task recorded. |

Every deploy task is idempotent: rerunning the deploy workflow on a running
site changes nothing that is already in place. `provision-nvke-csc` only
collects a cluster it already bootstrapped.

The destroy workflow keeps data by default: `destroy-local-identity`,
`destroy-ncpdk-site` and `destroy-dsx-site` have `purge: false`. Set `purge:
true` on each to delete their state as well.

## Addresses

The site networks (`10.44.0.0/15`) live in the dsx-site host container, not in
the host's network namespace. The identity services and the site repository's
git server listen on the host's Docker bridge address, `172.17.0.1`, which the
guests reach through the container. `provision-nvke-csc.host_routes` adds the
route that lets host-side `kubectl` reach the CSC's API at `10.44.0.13`.

## Dry-run

To check the workspace without a host, copy `dante.yaml`, set
`global.exec_mode: dry-run` and `tofu.iac_directory: <repo_root>/iac` (the
absolute path of this repository's `iac` folder) in the copy and run each workflow with
`--config <copy>`. The tasks validate their settings and report what they would
do without connecting to the host.

## Reference

Task pages in `docs/pages/docs/Tasks/`: `provision-nvke-csc`,
`destroy-nvke-csc`, `deploy-local-identity`, `destroy-local-identity`,
`install-ncpdk-tools`, `render-ncpdk-site`, `deploy-ncpdk`,
`destroy-ncpdk-site` and `destroy-ncpdk-tools`.
