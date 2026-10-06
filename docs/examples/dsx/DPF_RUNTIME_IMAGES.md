# DPF runtime images from an explicit registry

`global.runtime_images` selects exact source-to-destination image mappings and
an existing registry pull secret. Chart locations alone do not select the
images created by DPF controllers. The NICo runtime adapter sets the supported
`DPFOperatorConfig` fields for NVIPAM, kube-state-metrics, the Kamaji cluster
manager, and propagated pull secrets. It also maps the DPF operator's rendered
Pod image. Unlisted image references retain their original behavior.

DPF v26.4.0 compiles two init-container images into its controllers: Alpine for
keepalived configuration and BusyBox for provisioning storage. Its cluster
manager also creates the tenant control plane with the default Kubernetes image
repository. These consumers need a derived controller image; changing live
Deployments does not provide a persistent configuration.

The maintained recipe at
`src/dante/pkg/dsx/nico/assets/dpf-runtime-image.py` accepts only DPF source
revision `8551df0d3ac4ed51a67d4a5148a7646493a30e10`. It prepares an isolated copy
from that Git tree and changes the two literals plus the initial tenant control
plane's supported registry settings and service-account selection. It retains
Kubernetes v1.34.0, all three original control-plane image names, replica counts,
owner references, and readiness behavior. The dedicated
`dante-dpf-control-plane` ServiceAccount is created with the selected pull secret
before the operator configuration is applied. Existing unrelated service-account
pull secrets are preserved; a foreign same-name account is not adopted.
NICo creates its DPUCluster in that same namespace. For additional DPUClusters
in other namespaces, provision the same dedicated service account and its
namespace-local pull secret before creating those clusters.

The recipe replaces only `/operator` and `/kamaji-cluster-manager` in a
digest-pinned, verified image of the same DPF release. All other release
binaries, defaults, firmware, and the upstream source archive remain in its
base layers. The derivative includes its input manifest and modified source
archive. Its cache key covers the source revision, exact base manifest,
architecture, Go toolchain, recipe contents, and the five embedded selections.
Changes to unrelated runtime mappings do not invalidate these binaries.

Prepare and build on a machine with Docker, Make, Python 3.12 or later, and Go:

```sh
python3 src/dante/pkg/dsx/nico/assets/dpf-runtime-image.py \
  --source /absolute/path/to/doca-platform \
  --runtime-config /absolute/path/to/runtime-images.json \
  --base-image nvcr.io/ORG/TEAM/dpf-system-base@sha256:VERIFIED_MANIFEST \
  --architecture arm64 \
  --output /absolute/path/to/new-build-directory
bash /absolute/path/to/new-build-directory/build.sh
```

The JSON file contains the `runtime_images` object, without credentials. Include
exact mappings for `docker.io/library/busybox:1.36`, the selected digest-qualified
Alpine 3.20.3 image, and `registry.k8s.io/{kube-apiserver,kube-controller-manager,
kube-scheduler}:v1.34.0`. The three control-plane destinations must retain their
names and tags under one repository prefix. The requested architecture must
match the runtime mapping. The recipe rejects unsupported source revisions,
missing mappings, mixed control-plane prefixes, changed Kubernetes versions,
and existing output directories.

Before using a base mirror, verify the upstream release version, architecture,
manifest and configuration digests, and source correspondence. Copy the exact
selected platform manifest with its layers unchanged; an unrelated image is not
a valid base. Publish the resulting derived image under a new input-keyed tag,
verify its manifest digest and input label, then add its immutable reference as
the mapping for `nvcr.io/nvidia/doca/dpf-system:v26.4.0`. Existing different tags
must not be overwritten. The preparation tool itself never publishes images or
changes a cluster.

This recipe currently supports the pinned DPF v26.4.0 release. A different DPF
revision or control-plane image layout requires an explicitly reviewed recipe
update and a new cache identity. Registry mappings and credentials must be
available before initial controller reconciliation; they do not repair an
already-running tenant control plane by themselves.
