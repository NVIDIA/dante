# create-vmaas-vm-image

Imports a pristine golden disk through Launch Layer's vm-images API and CDI,
then waits for the golden image and its backing storage to be ready. Existing
ready images retain the normal idempotent behavior. The task accepts either an
HTTP disk URL or an explicitly selected immutable vmctl directory artifact.

| Parameter | Default | Description |
| --- | --- | --- |
| `skip` | `false` | Skip the task |
| `name` | `ubuntu-24` | Golden image/PVC name used by the VM profile |
| `source` | `https://cloud-images.ubuntu.com/noble/current/noble-server-cloudimg-arm64.img` | Raw/qcow2 URL fetched by tenant workers; retained when no artifact key is configured |
| `capacity` | `6Gi` | Golden volume size; must cover the disk's virtual size |
| `storage_class` | `longhorn` | Tenant StorageClass |
| `volume_mode` | `Block` | `Block` or `Filesystem` |
| `timeout_minutes` | `30` | Deadline for the golden image to become ready |
| `artifact_source.repository` | inherit `global.image_registry.repository` | Registry and namespace containing the generic vmctl directory bundle |
| `artifact_source.kind` | `golden-image` | Exact artifact family |
| `artifact_source.key` | empty | Required exact SHA-256 input key for an artifact selection |
| `artifact_source.file` | `disk.qcow2` | Clean relative path to a regular disk file inside the bundle; symlinks are rejected |
| `artifact_source.sha256` | required with key | Expected SHA-256 of the pristine raw/qcow2 bytes |
| `artifact_source.vm_binary` | `vm` | Binary on the SSH admin host, or its absolute path |
| `artifact_source.registry_config_file` | empty | Explicit Docker auth JSON on the admin host; copied to private temporary credentials |
| `artifact_source.http_origin` | required with key | Existing PXE HTTP(S) origin reachable from tenant workers; no credentials, path, query or fragment |
| `artifact_source.pxe_namespace` | `nico-system` | Namespace of the existing PXE Deployment |
| `artifact_source.pxe_deployment` | `nico-pxe` | Existing Deployment; every selected active replica must be owned and ready |
| `artifact_source.pxe_container` | `nico-pxe` | Container with a writable `/forge-boot-artifacts` volume |
| `artifact_source.timeout_seconds` | `1800` | Overall artifact restore, staging and HTTP verification deadline |

When the artifact key is set, the task restores
`<repository>/vmctl-<kind>:inputs-<key>` using a private temporary state/config
with publication disabled. It uses the configured Dante NGC key or the explicit
`registry_config_file`; it does not read ambient remote Docker credentials.
Missing artifacts, denied access and integrity failures stop the task without
falling back to `source`.
An incomplete artifact selection also fails validation; leave the artifact
settings at their defaults to retain the ordinary HTTP source. In artifact
mode, an existing golden image must report the same checksum-addressed HTTP
source before it can be reused. A different or unknown source requires a new
image name or explicit removal of the old unused image.

The disk's SHA-256 is checked after restore, inside every owned ready PXE Pod,
and again through the configured HTTP origin. Files are installed atomically
under `/forge-boot-artifacts/blobs/internal/vmaas-images/<sha256>/disk.qcow2`.
Existing different bytes at that immutable path are rejected. A PXE rollout
during staging causes a retryable task failure. The task does not create an
HTTP server or replace any PXE boot artifacts. The disk remains on the existing
PXE volume; rerunning the task restores it if that volume was recreated.

Example, after publishing and verifying the referenced pristine artifact:

```yaml
tasks:
  create-vmaas-vm-image:
    name: ubuntu-24
    artifact_source:
      repository: nvcr.io/your-org/your-team
      kind: golden-image
      key: <64-character-artifact-input-sha256>
      file: disk.qcow2
      sha256: <64-character-pristine-disk-sha256>
      vm_binary: /home/ubuntu/dsx-e2e/bin/vm
      http_origin: http://192.168.49.201:8080
```

The result records `artifact_reference` and `artifact_sha256` alongside the
ordinary HTTP source and golden-image status. Dry-run records the restore and
staging plan without contacting the registry, Kubernetes or the HTTP origin.

## Prepare a pristine bundle

Seed with the original upstream cloud image at a dated, checksum-verified URL.
Do not substitute a provisioned NICo/vmctl guest disk, a layered image bundle,
or the `build-artifacts` container, which holds NICo executables.

Prepare a private directory containing the unchanged disk as `disk.qcow2` and a
`provenance.json` descriptor containing its immutable upstream URL, SHA-256,
architecture and format. Verify the disk against the upstream checksum before
publication. On a host matching the intended artifact platform, create an
isolated seed state with `.vm.cfg` containing:

```yaml
artifact-registry: nvcr.io/your-org/your-team
artifact-publish: true
```

With the existing scoped registry credentials, derive the key from the
provenance descriptor and publish the directory:

```sh
key=$(vm --state-dir "$seed_state" artifacts key \
  --input "$bundle_directory/provenance.json" \
  --arg purpose=pristine-vmaas-golden-image)
vm --state-dir "$seed_state" artifacts push \
  --kind golden-image --key "$key" --directory "$bundle_directory"
```

Put that key and the independently verified disk SHA-256 into the task config.
The generic bundle verifies its manifest, content and producer platform during
restore; the additional disk SHA ties CDI's input to the intended pristine
upstream bytes. Preserve the descriptor and publication digest in deployment
evidence. The deployment task itself always restores with publication disabled.
