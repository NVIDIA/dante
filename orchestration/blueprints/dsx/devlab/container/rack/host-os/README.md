# Upstream ARM64 Scout discovery filesystem

`Dockerfile.scout-package` builds the original Scout Debian package from an
immutable NICo commit. `build_rootfs.py` uses that verified package with the
same commit's original `scout-oss-aarch64` mkosi profile and postoutput hook.
It fetches the mkosi submodule at the commit recorded by NICo.
During the build, the wrapper removes the profile's site-local Forge PXE APT
source. Public Ubuntu and NVIDIA repositories supply the OS packages. At the
upstream driver-install step, the builder prefetches NVIDIA packages into the
fresh APT archive directory with four concurrent transfers. It checks the size
and SHA-256 from APT for each file before making it available to the installer.
APT handles any remaining downloads and installs the upstream package selection.

Run from `orchestration/` with an ARM64 Docker daemon. Keep build outputs outside
the checkout. First build the package with an otherwise empty Docker context:

```sh
mkdir /private/tmp/scout-package-context
cp blueprints/dsx/devlab/container/rack/host-os/Dockerfile.scout-package \
  /private/tmp/scout-package-context/Dockerfile
docker buildx build --platform linux/arm64 --no-cache \
  --build-arg NICO_REVISION=d7f1b5b675cbad7c7630389ea555d3e214b1ee1e \
  --metadata-file /private/tmp/scout-package-build.json \
  --output type=local,dest=/private/tmp/scout-package \
  /private/tmp/scout-package-context
```

Record the package build metadata and inspect `nico-revision` and `SHA256SUMS`.
Then supply the selected digest, using a new output directory:

```sh
python3 blueprints/dsx/devlab/container/rack/host-os/build_rootfs.py \
  --package /private/tmp/scout-package/forge-scout.deb \
  --package-sha256 SELECTED_PACKAGE_SHA256 \
  --nico-revision d7f1b5b675cbad7c7630389ea555d3e214b1ee1e \
  --output /private/tmp/scout-discovery
```

| Argument | Required value |
| --- | --- |
| `--package` | Regular file containing the source-built ARM64 Scout Debian package. |
| `--package-sha256` | Full SHA-256 digest verified against the selected package build. |
| `--nico-revision` | Full immutable NICo commit used for that package and the site. |
| `--output` | New absolute output directory; existing directories are refused. |

The script stages the Dockerfile, entrypoint, package fetch helper and selected Scout package. It
builds the builder without cache, then runs mkosi in a disposable privileged
container. The only host bind mount is the new output directory; no Docker
socket, host root, site credentials or existing build caches are mounted.
The upstream profile installs its own packages, including its kernel and
driver userspace. The output records the package, Scout executable, squashfs,
builder image, input hashes, upstream revisions and BuildKit provenance.
Build logs remain in the output directory when a step fails. The original
Scout executable must match the one in the resulting squashfs.

The source build produces `scout.squashfs`. The rack image builder packages the
verified filesystem as a Host OS container image. Select the `host-os` role
through the deployment image build and preserve its build receipt, rootfs hash
and image fingerprint. Building the filesystem does not establish successful
registration, physical hardware validation or completion of the rack demo.

Image packaging verifies the Scout executable, removes build-time SSH keys and
bootstrap trust, locks password accounts and resets machine identity. The
upstream Scout unit consumes per-instance PXE arguments from
`/etc/devlab/scout-cmdline`. Hardware discovery reads the modeled CPU, DMI, NIC
and NVMe records from `/etc/devlab/hardware.json`; the container memory limit
supplies the RAM reading.
