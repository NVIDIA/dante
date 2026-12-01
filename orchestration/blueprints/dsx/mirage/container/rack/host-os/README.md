# Upstream ARM64 Scout discovery filesystem

`Dockerfile.scout-package` builds the original Scout Debian package from an
immutable NICo commit. `build_rootfs.py` uses that verified package with the
same commit's original `scout-oss-aarch64` mkosi profile and postoutput hook.
It fetches the mkosi submodule at the commit recorded by NICo.

Run from `orchestration/` with an ARM64 Docker daemon. Keep build outputs outside
the checkout. First build the package with an otherwise empty Docker context:

```sh
mkdir /private/tmp/scout-package-context
cp blueprints/dsx/mirage/container/rack/host-os/Dockerfile.scout-package \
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
python3 blueprints/dsx/mirage/container/rack/host-os/build_rootfs.py \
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

The script stages only the Dockerfile, entrypoint and selected package. It
builds the builder without cache, then runs mkosi in a disposable privileged
container. The only host bind mount is the new output directory; no Docker
socket, host root, site credentials or existing build caches are mounted.
The upstream profile installs its own packages, including its kernel and
driver userspace. The output records the package, Scout executable, squashfs,
builder image, input hashes, upstream revisions and BuildKit provenance.
Build logs remain in the output directory when a step fails. The original
Scout executable must match the one in the resulting squashfs.

The source build produces `scout.squashfs`. The conversion below packages it for Incus. Building the
filesystem does not establish successful registration, physical hardware
validation, a clean orchestration runner or completion of the rack demo.

To convert a verified discovery build for Incus, run `package-incus` in its
recorded ARM64 builder. Mount the directory containing the squashfs and receipt
read-only at `/input`, the Host OS recipe directory read-only at
`/scout-hardware`, and a new empty output directory at `/output`. Invoke
`/bin/bash /scout-hardware/package-incus` with
networking disabled. The output contains Incus metadata, a rootfs archive and
the combined image fingerprint. The conversion verifies the Scout executable,
removes build-time SSH keys and bootstrap trust, locks password accounts, and
resets machine identity. It keeps the upstream Scout unit and pre-start script.
The unit consumes per-instance PXE arguments from `/etc/mirage/scout-cmdline`
through a service-private bind mount. Its hardware discovery reads the host CPU,
DMI, NIC and NVMe records from the inventory bound in `/etc/mirage/hardware.json`.
The worker’s Incus memory limit supplies the RAM reading.

Import the resulting Host OS image with the same verifier used for the other
roles, using the fingerprint from its build receipt:

```sh
python3 blueprints/dsx/mirage/container/rack/import_image.py /path/to/scout-incus \
  --project default --role host-os --fingerprint "$SCOUT_INCUS_FINGERPRINT"
```
