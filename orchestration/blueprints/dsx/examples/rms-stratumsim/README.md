<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# RMS and StratumSIM alongside NICo

This workspace deploys StratumSIM and RMS on an existing NICo cluster. The four
tasks are implemented in Go and use Dante's SSH connection to run individual
Kubernetes and Helm operations. Dataset loading, listener discovery, ownership
checks, retry decisions and manifest generation are Go code.

To create the **entire lab from GitHub Actions**, use the
[NICo/RMS/StratumSIM runner profile](../../../../ci/dsx-nico-workspace/rms-stratumsim/README.md)
in **Dante DSX NICo**. It installs MicroK8s and NICo along with RMS and the
simulator, supports a fresh self-target runner, and tears down the full lab.
The local example below remains useful when adding services to an existing lab.

## Prepare and run

1. Copy this directory into a new Dante workspace. Keep your existing NICo
   workspace; these tasks can also be inserted into its workflows.
2. Provide a versioned StratumSIM image, an RMS image, and the authoritative
   `nv-rms/helm` chart checkout on the SSH target. This profile uses prebuilt
   images; `deploy-rms` can also build a pinned RMS source revision. Images
   must support the target node architecture.
   The StratumSIM image must expose the equipment API used by the reviewed
   branch: `/api/v1/config/load`, `/api/v1/deployments/current`, and
   `/api/v1/simulators` with per-device start and connection details. Images
   exposing only the newer Capsule API need a separate adapter; the task
   refuses unsupported responses.
3. Put the simulator equipment YAML at `equipment.yaml` inside the workspace.
   Use a dataset supported by that StratumSIM image; equipment YAML is separate
   from the simulator's built-in device model definitions. The default starts
   the first rack sorted by label; select specific racks with `racks`, or use
   `racks: ["*"]` for all racks. Rackless fixtures select all equipment.
4. Edit `dante.yaml`: SSH target, local SSH key, **remote** kubeconfig/chart
   paths, images and any registry Secret references. The SSH target must reach
   Kubernetes ClusterIPs. Network policy must allow NICo and RMS to reach the
   simulator namespace. No public ports or NodePorts are created.
5. Build and run from the Dante repository root:

   ```bash
   # A fresh source checkout also needs the existing frontend/docs prerequisites.
   just dante-enable-report-visualizer
   just dante-build
   .build/dsx/bin/dante deploy --workspace /absolute/path/to/workspace --config dante.yaml
   ```

The example explicitly enables insecure RMS transport and memory persistence
for a disposable lab. For TLS or external PostgreSQL, use a remote site values
file or inline `deploy-rms.values` and the options in the RMS task documentation.
For example, `values.apiServer.logLevel` configures RMS logging. Create registry
Secrets in the appropriate namespaces before deployment. When running Dante in a
container, publish the Visualizer with `-p 127.0.0.1:8888:8888`.

## What connects to what

```text
NICo ──gRPC──> RMS ──device protocol──> per-device Service ──> StratumSIM listener
  └────────────discovery────────────> per-device BMC Service
```

The simulator task loads the dataset, starts selected equipment, observes its
actual listener ports and creates stable Services. Each BMC gets its own
address on port 443. Switch operating-system endpoints have a separate address
with the supported observed ports, including NVUE 443, SSH/SFTP 22 and NMX-C
9370. Other supported protocols are listed in the task reference. Kubernetes
allocates these addresses; they are reported under `deploy-stratum-sim.devices`.

Services forward to distinct simulator listener ports. They do not depend on
NICo's shared `Forwarded`-header router or invented BMC addresses. The same
Service addresses must be used in NICo inventory and RMS device requests.
Service addresses stay stable during reconciliation; destroying and recreating
them can allocate different addresses.

## Connect NICo after deployment

The tasks deploy the two services and publish device endpoints. They do not
modify NICo's inventory, credentials, rack profiles or controller settings.
Complete these steps for the NICo revision and rack family you are testing:

1. Keep `NICO_SKIP_RMS: "true"` in the upstream NICo installer environment when
   Dante owns this separate RMS release. This prevents two installers from
   managing the same service.
2. Configure NICo to use the returned RMS endpoint. The example repositories
   use the following NICo TOML settings for an insecure lab; confirm the keys
   against your NICo revision and apply them through its existing values file:

   ```toml
   [rms]
   api_url = "http://rms-api-server.rack-manager.svc.cluster.local:8801"
   enforce_tls = false
   ```

3. Enroll devices using the reported BMC and NVOS IP addresses and the
   dataset's real MACs, serials and credentials. Keep BMC and NVOS addresses
   distinct. Some RMS switch APIs require literal IP addresses.
4. Enable RMS component backends only for device families you have validated.
   Start with one supported compute tray or switch, read its inventory, then
   run one NICo → RMS action and check the resulting simulated state.

### Compatibility still needs validation

Network reachability does not guarantee matching protocol behavior. The
`rms-sim-orchestrator` and `sim-pods` examples use compatibility proxies for
Redfish, NVUE, SSH/SFTP and NMX-C. These four tasks expose the simulator's native
listeners; they do not port those proxies or reproduce their synthetic device
responses. If your pinned simulator/RMS versions need a proxy, deploy a
compatible adapter before enabling the corresponding NICo controllers.

In particular, the reviewed RMS supports VR compute/switch paths but does not
provide a driver for the dataset's NVIDIA VR power shelves. Changing their
reported vendor to LiteOn would hide that gap. Full-rack onboarding also needs
NICo rack profiles and inventory enrollment; host boot/DHCP networking from
`sim-pods` is outside these four deployment tasks.

The current checks prove simulator API/listener readiness and RMS Deployment
rollout/TCP reachability. They do not prove `GetVersion`, firmware operations,
fabric configuration or a NICo → RMS → device action. Run the example
orchestrator's compatible smoke procedure, or an equivalent client test, before
calling the setup operational.

## Reruns, recovery and cleanup

- Rerunning deploy reconciles Dante-owned resources. It refuses unrelated
  resources and switching an existing simulator to a different dataset or rack
  selection. Use a separate instance, or explicitly destroy the old instance.
- StratumSIM runs in memory mode. After a Pod restart, rerun
  `deploy-stratum-sim` to reload/start equipment and refresh listener targets.
  This reconciliation is task-driven; there is no background controller.
- Treat image/config upgrades as maintenance: quiesce callers and finish known
  RMS jobs first. RMS tracks active jobs in process memory, even with external
  PostgreSQL. Helm owns the `Recreate` strategy and 330-second shutdown grace
  from the first deployment; the installer does not start a second rollout to
  add those protections afterward.
- For this add-on-only workspace, stop or detach NICo's RMS callers before
  destroy. It removes RMS, then StratumSIM, and retains namespaces, external
  databases, PVCs, image pull Secrets, and NICo. For a complete lab teardown,
  run `destroy-nico` with `phase: applications` first, remove RMS and StratumSIM,
  then run `destroy-nico` with `phase: infrastructure`. Set
  `best_effort: false` and `run_when: healthy` on that orchestrator so caller
  shutdown failures preserve the remaining services for recovery.

  ```bash
  .build/dsx/bin/dante destroy --workspace /absolute/path/to/workspace --config dante.yaml
  ```

The RMS task's NICo check is a guard for the standard `nico-api` Deployment;
the operator still owns stopping other callers. `clients_detached: true` is an
explicit acknowledgement after that work is done. The example keeps it false.

For a local dry run, make a validation copy of the YAML with
`global.exec_mode: dry-run` and `tofu.iac_directory` set to the absolute Dante
`iac` directory. Keep `block_on_exit: always` and the Visualizer enabled. Supply
the local dataset so it can be validated. Dry run reports planned work without
opening SSH connections or claiming actual cluster addresses/readiness.

## Troubleshooting

Task logs identify the current phase and affected instance or release. For a
failed run, keep the resources in place, correct the reported cause, and rerun
the deploy task. Useful checks on the SSH target, using the example names, are:

```bash
kubectl -n stratumsim get deployment,pods,services
kubectl -n stratumsim logs deployment/stratumsim --tail=100
helm -n rack-manager status rack-manager
kubectl -n rack-manager describe deployment/rms-api-server
kubectl -n rack-manager logs deployment/rms-api-server --tail=100
```

| Reported problem | Check |
| --- | --- |
| `ImagePullBackOff` | Image name, node architecture and namespace's registry Secret |
| Unsupported equipment API | Simulator image capabilities and version; a Capsule-only image needs an adapter |
| Dataset/ownership mismatch | Instance name, selected racks and dataset; use a separate instance for a different dataset |
| Device Service TCP probe fails | Native listener bind address/port, Pod state and host-to-Service routing |
| RMS is reachable but device actions fail | RMS device family, credentials, certificate trust and required compatibility proxies |

## Reference pages

| Task | Purpose |
| --- | --- |
| [deploy-stratum-sim](../../../pages/docs/Tasks/deploy-stratum-sim.md) | Deploy simulator, load/start equipment and publish observed endpoints |
| [destroy-stratum-sim](../../../pages/docs/Tasks/destroy-stratum-sim.md) | Remove only the selected Dante-owned simulator resources |
| [deploy-rms](../../../pages/docs/Tasks/deploy-rms.md) | Install or reconcile a dedicated RMS Helm release |
| [destroy-rms](../../../pages/docs/Tasks/destroy-rms.md) | Uninstall RMS without database deletion hooks |
