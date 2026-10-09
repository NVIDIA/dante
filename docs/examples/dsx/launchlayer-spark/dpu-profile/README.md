# Modeled-DPU tenant profile corrections

This opt-in bundle preserves the verified tenant-network changes from the
DGX Spark lab. It is **not a DPU bootstrap installer or an automatic migration**.
Use it only with the existing paired host/DPU OVN profile, a 32-VF worker PF,
and an already configured guest uplink. DANTE's software-only SDN defaults stay
unchanged.

The original station snapshot was `nico-dpu-repair-20261002/`:
`tenant-manifests.yaml` contained the two Kyverno rules and tenant SR-IOV
ConfigMap; `host-values.yaml` selected two management devices. The October 7
investigation corrected the CUDN MTU, device pools and management count. The
historical MTU 1500 override is intentionally omitted from this bundle in favor
of upstream MTU handling; verify that the selected upstream version contains
the required fixes before deployment. The bundle retains desired configuration,
not captured UIDs, resource versions, node identities, credentials, certificates
or status.

## Settings preserved

| Setting | Profile value | Reason |
| --- | --- | --- |
| Guest CUDN `spec.network.layer3.mtu` | **Not overridden** | Leave the upstream-selected MTU unchanged; do not force the historical 1500 workaround or restore the old 1392 mutation. |
| Management VF selector | `ens19np0#0-1,12` | Three management devices, including the additional reserved management VF. |
| Workload VF selector | `ens19np0#2-3,5-11,14-31` | 27 devices, excluding management VFs and uplink VFs 4/13. Use one comma-separated selector for the PF, not repeated same-PF entries. |
| OVN management requests **and** limits | `3` `nvidia.com/asap2_mport_vf` | Match the management pool. Preserve the existing image, environment and rollout strategy. |
| Default pod-network MTU | **Unchanged** | `install-vmaas-tenant-sdn.pod_mtu` defaults to `1392` for the separate Geneve-overlay network. It is not the guest CUDN MTU. |

VF4 was reserved because its DPU/HBN wiring already existed; its host/DPU
addressing, gateway and second-VPC routing were **not completed**. Do not install
an unwired `vm-uplink` or claim that this bundle enables a second VPC. The earlier
VF14 reservation and temporary 26-device workload pool are superseded.

## Render offline

`render-profile.py` uses Python's standard library and writes one JSON document
to stdout. JSON is accepted by Kubernetes and Helm values readers. The renderer
does not invoke tools, contact a cluster, apply resources or restart workloads.

| Argument | Default | Description |
| --- | --- | --- |
| `artifact` | Required | One of `guest-policy`, `tenant-sriov`, `ovn-management-values`, `ovn-management-patch`. |
| `--vpc-id` | None | Required for `guest-policy`: exact LaunchLayer VPC UUID. Matches only `<UUID>-primary` and pods in namespace `<UUID>`; never a wildcard. |
| `--pf-name` | `ens19np0` | Worker PF for `tenant-sriov`. Must expose the profile's 32 VFs with the verified index assignments. |
| `--uplink` | `nico-guest-vpc` | Existing, configured guest uplink selected by `guest-policy`. Rendering a name does not create or validate that uplink. |

Run from this directory, supplying the actual existing VPC ID:

```bash
: "${VPC_ID:?Set VPC_ID to the existing LaunchLayer VPC UUID}"
out=$(mktemp -d)
python3 render-profile.py guest-policy --vpc-id "$VPC_ID" > "$out/guest-policy.json"
python3 render-profile.py tenant-sriov > "$out/tenant-sriov.json"
python3 render-profile.py ovn-management-values > "$out/ovn-management-values.json"
python3 render-profile.py ovn-management-patch > "$out/ovn-management-patch.json"
printf 'Review generated profile: %s\n' "$out"
```

### Kyverno policy ownership

The generated **`nico-guest-dpu-network`** is the original lab policy, not a
second policy intended to override it. It retains both CREATE-only rules:

- `guest-uplink-and-mtu`: retains its historical rule name, selects the exact
  CUDN and sets NoOverlay, unmanaged routing, outbound SNAT, the selected uplink
  and the `nvidia.com/asap2_vf` resource annotation. It no longer mutates MTU.
- `guest-default-dpu-nad`: for that VPC namespace only, rewrites an explicit
  `default/cluster-network` pod annotation to `default/cluster-network-dpu`.
  It leaves other annotations/networks alone.

Before using it, compare the existing policy's **spec**, including all rules
and matches. Do not copy a stale `kubectl.kubernetes.io/last-applied-configuration`
annotation: the saved investigation object still contained 1392 in that
annotation after its active spec was corrected. If the existing policy has
additional rules or covers additional VPCs, merge the correction in its owning
source; applying this single-VPC policy wholesale would discard that scope.
Do not run this renderer once per VPC and apply every output: they have the
same policy name and would replace each other. When updating an existing policy,
verify that its active spec no longer contains the old MTU mutation; rendering
this bundle alone does not update a deployed policy or existing CUDNs.

The policy must be Ready **before CUDN creation**. It neither edits existing
CUDNs nor restarts pods. The investigated CUDN MTU was immutable: repairing an
existing network required an explicitly approved maintenance procedure, stopped
guests, policy correction, CUDN/NAD deletion and recreation, and routing checks.
That procedure is not automated here. Never delete CUDNs, bypass finalizers or
recreate VMs merely to apply this bundle.

### Device pool and management count ownership

`tenant-sriov.json` owns the two resource pools in the lab's
`kube-system/nico-tenant-sriov` ConfigMap. It is not the DPU-side
`sriovdp-config`, which has separate DPF/Argo ownership. Compare the existing
`config.json` first; preserve any additional site resources/selectors rather
than replacing them with this two-pool example.

For an existing cluster, a ConfigMap edit does not release occupied VFs. Before
reassignment, inventory live and persisted allocations, exclude candidates from
the source pool, refresh device plugins serially, release only approved owners,
and verify zero remaining ownership before assigning the destination pool.
Do not edit kubelet checkpoints or replay the investigation's consumed deletion
receipts. Apply the final pool only after that migration, or during a separately
prepared clean installation.

For the **owning DPU-host Helm release**, layer `ovn-management-values.json`
after its existing complete values. It changes only `mgmtPortVFsCount` and the
resource name; it does not select the DPU chart profile or supply tenant API,
node selectors, DPU pairing, CNI admission, routes or credentials. Check the
selected chart's rendered DaemonSet to confirm requests and limits are both 3.
Do not use DANTE's software-only SDN task as the means to upgrade this paired
release. It refuses currently registered nodes labelled `k8s.ovn.org/dpu-host`,
but does not inspect installed releases or DaemonSets. It cannot protect a
paired deployment whose nodes are absent or unlabelled; passing this guard
does not establish that a software-profile upgrade is safe.

Where the existing profile owns raw manifests, `ovn-management-patch.json` is a
**strategic-merge patch**, not a standalone DaemonSet. Merge it into the full
`ovn-kubernetes/ovnkube-node-dpu-host` source. It touches only the `ovnkube-node`
container's management requests and limits; it does not retain the temporary
`OnDelete` rollout strategy used during the investigation.

## Verification

Offline regression tests:

```bash
python3 -B test_render_profile.py
```

They check exact policy scope and mutation fields, absence of an MTU override,
final nonoverlapping VF pools/counts, invalid input rejection, and both management
resource counts. They do not execute Kyverno or attest the deployed Helm chart.

When separately authorized to inspect the target cluster, use its explicit
tenant kubeconfig. These previews do not apply the resources:

```bash
: "${TENANT_KUBECONFIG:?Select the tenant kubeconfig explicitly}"
kubectl --kubeconfig "$TENANT_KUBECONFIG" apply --dry-run=server \
  -f "$out/guest-policy.json"
kubectl --kubeconfig "$TENANT_KUBECONFIG" apply --dry-run=server \
  -f "$out/tenant-sriov.json"
kubectl --kubeconfig "$TENANT_KUBECONFIG" -n ovn-kubernetes patch \
  daemonset ovnkube-node-dpu-host --type=strategic --dry-run=server \
  --patch-file "$out/ovn-management-patch.json"
```

After an approved deployment, require the policy Ready and a server-side
**CREATE** dry-run of the intended CUDN to verify the upstream-selected MTU after
all admission policies, rather than requiring 1500. A policy dry-run alone does
not exercise its mutation. Check that the generated NAD MTU matches the intended
network configuration, along with the actual CUDN network ID/VRF and existing
routes; do not assume IDs survive recreation. Check worker registrations and
allocations (3 management, 27 workload, VFs 4/13 excluded) and service readiness.
End-to-end validation needs guest HTTPS/large-packet tests; resource readiness
alone does not prove it.

## Other investigation findings

| Finding | Roll-up status |
| --- | --- |
| Software SDN installer could overwrite an already paired DPU tenant | Guard ported into `pkg/dsx/vmaas/sdn.go`, before namespace/secret/chart mutations; node-list failures also stop installation. |
| SR-IOV plugin `/run` devinfo hostPath used `Directory` | Station notes report changing it to `DirectoryOrCreate` for reboot recovery. The complete owning DaemonSet is not in the recovered profile snapshot; retain as a follow-up, not a fabricated manifest. |
| Multus used a service-IP API endpoint during CNI bootstrap | Station notes report selecting the direct tenant API VIP. Site-specific endpoint and owning chart/source must be reconciled before porting. |
| VF4 uplink addressing/routing; external vpc-shard FRR reconciliation | Unfinished, excluded. |
| Default-pod internet/NAT/MSS failure; daemon ownership recovery | Not established as completed fixes by this investigation, excluded. |
| Historical PF identity, idle-VF MTU, service routing and simulator workarounds | The station bundle contains older runtime-specific fixes. Do not transplant them to the current native-device runtime without checking source/version equivalence. |

The corrected profile is intended for review and integration into `dev`.
No live deployment, automatic guest migration, commit, push or merge is implied
by rendering or testing it.
