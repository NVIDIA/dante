# Build the containerized BMC images on Spark

Run the packager on the ARM64 Spark builder. It accepts a published
inventory-enabled infra-controller `bmc-mock` image containing `/usr/local/bin/bmc-mock`.
The two BMC roles share its binary. Each gets a systemd unit and its own
image fingerprint. This build runs independently of the DANTE workflow.

From the DANTE checkout's `orchestration/` directory on Spark2, select the
builder and the upstream image from the site's build receipt. The example
parent digest is the inventory-enabled image published by `deploy-devlab`.

```sh
export BUILDX_BUILDER=dante-nico-nico-full-spark2-20261112
registry=spark-devtech2:5000/nico
upstream="$registry/devlab-bmc-mock"
: "${BMC_PARENT_DIGEST:?set to the inventory-enabled parent digest}"
out=$(mktemp -d)
tag="registration-$(date -u +%Y%m%d%H%M%S)"
for role in host-bmc dpu-bmc; do
  python3 blueprints/dsx/devlab/container/rack/build.py "$role" "$out/$role" \
    --bmc-image "$upstream@$BMC_PARENT_DIGEST" --publish "$registry/devlab-$role:$tag" || exit 1
done
```

The image stage resolves the stock BMC runtime by digest and builds the
inventory-enabled binary against the same infra-controller commit and Cargo
lockfile. The parent tag includes the stock digest, source revision and
inventory binding recipe. Both role Dockerfiles copy this binary. Their
receipts record the parent digest, published role image and image fingerprint.

At initialization Devlab supplies the modeled tray, its one attached BlueField,
their BMC MACs and serials, the DPU OOB and host PF MACs, and the configured
factory account. The service reads these values from its root-only
`/etc/devlab/bmc-inventory.json` and uses the per-instance TLS certificate.
The Rust BMC library serves Redfish directly in both containers.

The DPU OS builder accepts its own `--publish` tag. Build the Host OS through
the deployment's rack image stage using the pinned Scout input. Both OS images
build independently of the BMC image; preserve their published digests and role
image receipts.

## Spark2 compute tray qualification

The Spark2 workspace enables the pinned NICo Helm chart value
`nico-api.dpf.rbacCreate=true` under `deploy-nico-core.values`.
The chart gives the NICo API service account its upstream, namespaced
permissions to read DPF reboot requests and acknowledge completed power cycles.

Two adaptations stand in for physical BlueField hardware during registration.

- The [DPU OS Dockerfile](../dpu-os/Dockerfile) installs the provisioning
  service's private PCI view and stateful firmware tools. Its launcher derives
  a local flavor from the verified BFB payload, omitting the GB200 bootloader
  options that the shared Spark kernel cannot apply. Staged settings take
  effect when the DPU OS boots.
- The [host BMC image](Dockerfile) publishes its Rust backend's power-state
  transitions. The Spark chassis helper reads that observation and starts
  only the paired, stopped DPU OS after a transition to On. Initial BMC
  startup is silent. NICo sends Redfish directly to the host BMC and owns
  the DPF reboot acknowledgement.

A physical BlueField tray consumes its full flavor and receives power from
its chassis. Both Spark2 adaptations are specific to the containerized rack.
