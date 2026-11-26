---
name: use-ngc-bundle
description: Configure Dante workspaces to consume images, charts, and vmctl artifacts from a published NGC bundle when the user names a bundle tag, including requests such as use artifacts from NGC tag bundle-1.0.3.
---

# Use an NGC bundle

Use this skill to select an existing bundle for a deployment or workspace.
Publication is a separate workflow documented in the checkout's
`ci/dsx-publication/README.md`.

## Resolve the bundle

Keep the user's tag exactly as supplied, including case, periods, underscores,
and hyphens. It identifies `dsx-bundles:<tag>` in the selected NGC repository;
it is not the literal tag on every component. Infer the repository from the
user's existing workspace or explicit request. The publication default is
`nvcr.io/0494871591892252/devtech-core`.

In the engine/blueprint source layout, `ci/`, `src/` and `docs/examples/dsx/`
paths below refer to the assembled DSX distribution. Assemble each selected
checkout with its engine and blueprint sources at that Git revision and use its
`.build/dsx` directory;
keep the tooling distribution and the bundle's selected source distribution
separate. Historical source revisions retain their original layout.

Use the tooling distribution's `ci/dsx-publication/bundle.py fetch` to obtain the completed
manifest and verify component references against their recorded digests.
Use existing registry authentication; keep tokens out of command arguments,
generated YAML, reports, and conversation output. This tool needs Python and
ORAS; the configurator also needs PyYAML.

Run the helpers from the checkout containing the publication tooling, even
when the bundle's source commit is older. For example, from that checkout:

```bash
python3 build/assemble.py dsx
DANTE_TOOLS="$PWD/.build/dsx"
BUNDLE_REPOSITORY='nvcr.io/0494871591892252/devtech-core'
BUNDLE_TAG='bundle-1.0.3'
BUNDLE_MANIFEST='/absolute/path/bundle.json'
python3 "$DANTE_TOOLS/ci/dsx-publication/bundle.py" fetch \
  "$BUNDLE_REPOSITORY" "$BUNDLE_TAG" "$BUNDLE_MANIFEST"
```

A missing, incomplete, conflicting, or unverifiable manifest is a blocker to
selecting that bundle. Explain the failed reference or missing publication
result. Do not assemble a substitute by listing tags, matching substrings,
choosing the newest version, or inventing component suffixes. The manifest
records the exact references, including decorated versions and input hashes.

## Match source and deployment

Distinguish the tools checkout containing `ci/dsx-publication/` from the clean
Dante source used for the selected bundle. By default, use the manifest's
`publisher_commit` in a separate worktree. Preserve the user's current checkout
and work; do not switch or reset it. Run the generator script and use the
templates shipped by that selected source; a newer generator can require stages
absent from older templates. Select the runtime from the compatible source
rather than assuming an arbitrary Dante image implements the same configuration
and artifact recipes. Keep the fetch/configure helpers in the current tools
checkout.

Read the verified manifest's `publisher_commit`, then create the separate
checkout. If the commit is not available locally, fetch that exact commit from
the configured Dante remote first.

```bash
PUBLISHER_COMMIT=$(python3 -c \
  'import json, sys; print(json.load(open(sys.argv[1]))["publisher_commit"])' \
  "$BUNDLE_MANIFEST")
BUNDLE_SOURCE='/absolute/path/dante-bundle-source'
git -C "$DANTE_TOOLS" worktree add --detach "$BUNDLE_SOURCE" "$PUBLISHER_COMMIT"
```

If the user explicitly wants their current development revision, check whether
the supported consumer can verify compatibility. A different revision is not
made compatible by changing the reported commit or skipping source validation.
Explain the incompatible input and any build fallback; do not describe that
result as consumption of the exact published bundle.

Select the image profile from the manifest's exact `source_revisions` and the
deployment's NICo/RMS source pins. Honor an explicit profile choice. When those
inputs leave more than one viable profile, resolve that choice before writing
the workspace. Keep source revisions independent of the user-facing bundle
tag: the tag is never an infra-controller Git revision or build-input hash.

Select only top-level charts actually used by the deployment, by exact name
and original version from the manifest. Preserve source build metadata when
comparing versions. Existing explicit chart selections can establish the
choice. Reject ambiguous variants and dependency-only matches; do not override
every chart with a shared version or rewrite vendored dependency constraints.
The configurator accepts `--chart NAME` when exactly one variant matches the
selected profile's source inputs; use `--chart NAME=ORIGINAL_VERSION` to make
an explicit version choice. Repeat the option for each required top-level
chart rather than selecting the entire catalog.

## Configure the workspace

Use `ci/dsx-publication/configure-bundle.py` for the projection. Its validated
image registry map contains the exact raw selections expected by Dante's
resolvers; constructing tags by hand can change content-derived DPF identities.
The configurator sets `image_registry.artifact_tag` only when the matching
publisher source supports that field. This selects vmctl bundle aliases by
their exact build-input keys. For older publisher sources it warns and retains
canonical vmctl cache lookup; include that limitation in the handoff. Do not
silence the warning or add an unsupported field manually. Different host
toolchains or source inputs can still require artifact builds.

Schema 3 bundles contain AMD64 and ARM64 container images and separate six-disk
NICo VM/runtime host profiles. Supply `--architecture amd64` or
`--architecture arm64`, or use the verified `--vmctl-directory` receipt below.
Do not infer the deployment architecture from the controller. Both host
profiles retain ARM64 DPU guests; host, fabric and BMC disks match the host.
Preserve `image_registry.dpf_cni_source` and all exact registry selections.

For a matching NICo source profile, the configurator sets
`image_registry.vm_images` to six immutable OCI digest references and projects
the host's runtime cache selectors. Preserve these selections: guessed tags or
only `artifact_tag` can cause disk rebuilds because TCG and KVM recipes can
have different cache keys. Older schema 2 bundles contain only an ARM64 host
profile and must not be selected for an AMD64 deployment.

Schema 1 bundles have no provisioned VM catalog. A profile with a different
NICo source revision also cannot consume the published VM disks. Report the
configurator's compatibility notice and resulting local build requirement;
do not promise a complete prebuilt VM runtime in either case. TCG support in
the publication builder does not remove the deployment host's KVM/vsock
requirements.

For VM lifecycle deployments, select the bundle's vmctl CLI as well: Dante
otherwise uses its bundled executable. Workspaces without VM stages, such as
StratumSIM-only deployments, can omit this fetch and `--vmctl-directory`, but must supply `--architecture`
when configuring a schema 3 bundle.
Verify the deployment host's OS and architecture from known host
information or its `uname -sm` output. The target must be Linux; map `x86_64` to
`amd64` and `aarch64` to `arm64`. Do not infer this from the controller laptop.
Fetch the matching CLI without executing the downloaded files:

```bash
VMCTL_DIRECTORY='/absolute/path/bundle-vmctl'
python3 "$DANTE_TOOLS/ci/dsx-publication/fetch-vmctl.py" "$BUNDLE_MANIFEST" \
  --source "$BUNDLE_SOURCE" --architecture arm64 --output "$VMCTL_DIRECTORY"
```

That example requires a verified ARM64 Linux target. The output must be a new
directory outside the publisher checkout. It contains `vm`, `vm-library`, and
`selection.json`, with verified OCI, archive, and executable hashes. Pass the
directory to the configurator so it can recheck the receipt and files before
selecting the local vmctl binary. If Dante runs in Docker, bind-mount this
directory read-only at the same absolute path inside the controller container;
the binary path is controller-local even when Dante installs it on a remote
host. Include that mount in the workspace's launch commands.

For example, after confirming that `ci-nico` matches the deployment and Vault
is one of its required charts:

```bash
BUNDLE_WORKSPACE='/absolute/path/workspace'
python3 "$DANTE_TOOLS/ci/dsx-publication/configure-bundle.py" \
  "$BUNDLE_MANIFEST" "$BUNDLE_WORKSPACE/dante-deploy-nico-microk8s.yaml" \
  --source "$BUNDLE_SOURCE" --profile ci-nico \
  --vmctl-directory "$VMCTL_DIRECTORY" \
  --chart vault --output "$BUNDLE_WORKSPACE/.bundle-deploy.yaml.tmp"
```

That example selects Vault only. Add the deployment's other chart selections
and project its other workflow files before replacing the originals.

For full DSX workflow requests, use
[generate-dsx-workspace](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/SKILL.md) with the selected
compatible source, then apply the bundle to each requested configuration. Keep
the DSX workflow filenames and prompts. The `ci-nico` example above describes
the existing NICo component profile; select a bundle profile only after
verifying that it covers the requested deployment.

For an existing NICo component profile, use the
[component workspace skill](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-nico-microk8s-workspace/SKILL.md)
with the selected source, then apply the bundle to its generated configuration.
For an existing workspace, preserve hosts, topology, ports, SSH settings,
credentials, and unrelated task options. Keep output beside its input YAML so
relative paths retain their meaning. Apply the selection consistently to all
requested deploy, destroy, and combined configurations.

Render and validate new configurations before replacing existing files. For
the generator's three-file NICo family, retain its canonical filenames after
all projections pass; leave temporary outputs outside that canonical set.
Preserve `.env` and `reports/`. Load the selected workflows with Dante in
dry-run mode using validation copies and the repository's dry-run settings.

Report the exact tag, repository, verified manifest identity, source commit,
profile, chart choices, and configuration paths. Separate registry verification
and configuration validation from an actual deployment. Host-specific vmctl
inputs can still require builds, and bundle selection alone does not establish
an offline or no-build guarantee. Starting or changing a deployment follows
the user's requested scope.
