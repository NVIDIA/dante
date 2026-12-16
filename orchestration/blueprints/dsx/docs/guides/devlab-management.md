# Devlab management MicroK8s in containers

The default DSX Devlab management placement boots one privileged ARM64 Ubuntu system container on the ARM64 host’s container runtime. MicroK8s runs NICo, RMS, DPF and the Kamaji control plane there. The native NVL72 profile uses the bundled equipment inventory. StratumSIM runs only when selected. The rack's containers remain siblings. BlueField kubelets join the Kamaji tenant API. Docker, the registry, source trees, builds and ordinary Helm chart paths remain on the host.

## Workspace selection

Use this optional mapping to pin an existing deployment identity or override the generated settings. Choose one deployment UUID and keep it with both workspaces and their reports. On Ubuntu 24.04 ARM64 the first Devlab `deploy-nico` invocation checks for the container runtime before checking out source or building images. If missing, it installs the daemon and client from the signed Zabbly stable APT repository. It waits for the daemon, checks both restart capabilities and creates a directory-backed `default` pool if needed. Selecting a custom pool requires that pool to exist. An existing incompatible daemon requires an operator-managed upgrade. Warm destroy retains the host installation. Full destroy removes the packages, repository files and pool recorded by the deployment after checking for other users.

```yaml
management_cluster:
  devlab_mode: true
  deployment_id: 54dd1abe-2953-4285-a18a-469b712a17af
  storage_pool: default
  image_build:
    ubuntu_image: ubuntu@sha256:261d8cb462e9e7dba34577fd5e443220b1d9cc650157958bbab4523a5c5124e2
    apt_snapshot: "20261201T000000Z"
    base_snap: core20
    base_revision: "3018"
    microk8s_revision: "8707"
  delete_management_storage: true
```

The example selects deletion of both owned volumes during warm and full destroy. Full destroy always deletes the owned volumes. On warm destroy, a custom placement with `delete_management_storage` omitted or false retains the running cluster. Application-level cleanup can still delete the workshop inventory, the StratumSIM database PVC and other workload data.

The public deploy graph uses the existing `deploy-nico.deploy-nico-microk8s` stage. The generator sets its `devlab_mode` and `management` fields and binds remote clients to the deployment kubeconfig. Omitting `management_cluster` on a Devlab-only route selects the container with a UUID derived from the target hostname and remote root, the default storage pool, the example image build pins and storage deletion on warm and full destroy. Use `management_cluster: {devlab_mode: false}` for an existing host-installed Devlab deployment. Use the existing deploy report and its matching profile for destruction. An existing host-installed deployment and a new management-container deployment have different ownership records.

The container-managed workspace reaches the REST API through its Kubernetes Service forward. It disables the stock chart's optional REST NodePort with `deploy-nico.deploy-nico-rest.values.nico-rest-api.nodePort.enabled: false`, avoiding collisions with dynamically allocated LoadBalancer health-check ports.

## Image, startup and access

Use either `image_build` with immutable inputs or `image_fingerprint` with the full 64-character fingerprint of a previously imported DSX management image. The build runs on the ARM64 Docker host. It downloads the signed snapd system snap pinned in the image recipe and the selected base and MicroK8s revisions, checks the MicroK8s base, exports a stopped Docker container's filesystem and imports that rootfs plus architecture metadata into the container image store. The build alias includes the recipe and its inputs. A new deployment ID can select a new image after the previous installation is cleaned up. Ordinary deploy and resume reject changed inputs on an active deployment.

Before cluster setup, the client checks the target's container capabilities, cgroup mode, existing cluster installations, listeners, CNI interfaces, routes and Kubernetes firewall chains. The management instance must support automatic startup and bounded restart after an unexpected exit. Devlab checks and configures both capabilities before launch. Use the deployment lifecycle for intentional shutdown.

On a fresh host, run `sysctl vm.overcommit_memory kernel.panic kernel.panic_on_oops` before deploying the MicroK8s 1.32 management image. Its kubelet expects `1`, `10` and `1` respectively. The container runtime exposes these host-wide settings read-only inside the management container. If they differ, kubelite can repeatedly open the API port and exit with `Failed to start ContainerManager`. Inspect its journal with `journalctl -u snap.microk8s.daemon-kubelite -b` from the management component terminal. Record the existing values and agree on the host policy before changing them. The kubelet values allow memory overcommit and reboot the host ten seconds after a kernel panic, including one caused by a kernel oops.

The container runtime boots `default/dsx-management` with a private root disk, local systemd PID 1, nesting and `lxc.namespace.share.net = 1`. The client verifies the network namespace inode matches PID 1 on the host and the PID and mount namespaces differ before it runs snap initialization. The node uses the host kernel, its own snapd, a delegated cgroup, the kernel log device and the host’s resolver configuration and static hostname mappings. The instance also has a local entry for its own hostname. On each prepare, DevLab copies the running kernel’s config from `/boot/config-<release>` and its built-in module list from `/lib/modules/<release>/modules.builtin` when the host provides them. DPF’s Node Feature Discovery worker reads these copies through its existing read-only mounts. First boot acknowledges signed snap assertions, installs the local payloads and enables MicroK8s services. The existing MicroK8s stage then configures DNS, Multus, kube-proxy, storage and Calico.

The root-owned record on the host is `/var/lib/dsx-devlab-management/<deployment_id>/state.json`. It contains the host machine ID, runtime project, instance UUID, resolved image, owned volumes, cluster UID and selected API endpoint. The client copies the selected snap’s kubectl and Helm executables onto the host so chart files stay on their original filesystem. The SSH user reads the private remote `kubeconfig` beside it. The export stage writes a separate owner-only kubeconfig to the runner report. Treat both copies as admin credentials. The management node reads the configured HTTP registries and optionally imports root-owned containerd hosts files from `registry_hosts_directory` on the host. Keep private registry material there. Use the existing worker-reachable registry address for the DPU workers.

For an ordinary component change, rebuild that component on its existing builder, push a unique development tag or digest to the registry, update its owning Helm values or operator resource and check the rollout and each resulting Pod's imageID. Check the component's database migration contract when changing versions.

## Storage and removal

The custom volumes mount at `/var/snap/microk8s` (cluster credentials, dqlite, containerd and MicroK8s hostpath data) and `/opt/local-path-provisioner` (local-path PVC data). Check the selected StorageClass and provisioner path when deploying custom charts. A volume also retains any credentials stored in it. Retaining detached volumes is an offline recovery policy. Automated restoration over an initialized data directory is unsupported. Use an application-aware database backup or a supported MicroK8s backup before a destructive migration.

With storage deletion enabled, warm destroy removes the owned management instance, its two data volumes and the exported host kubeconfig after API-dependent cleanup. The registry and build caches survive for the next deploy. Full destroy also removes the configured deployment-owned registry, source checkouts and builders. An ordinary instance or host restart reuses the mounted volumes and preserves cluster and workload data. Full destroy selects storage deletion for standalone and paired workflows. Use separate workspaces and preserve the first phase's terminal report. Repeated cleanup checks instance UUID and volume ownership. A container access error fails the operation.

Warm destroy can retain build inputs and the root-owned lifecycle record. Full destroy purges that record after infrastructure cleanup and retires the management image, including a local image selected by fingerprint. For a subsequent deployment, use the management build recipe or reimport the exact pinned image. A first installation records the Incus packages, repository files and storage pool it creates. Full cleanup checks for other consumers before removing those prerequisites. Loaded kernel modules, host sysctls and shared-network state also need inspection. Management deletion checkpoints the MicroK8s reset and stops MicroK8s inside the owned instance before capturing the retiring Calico interface, pod routes and Kubernetes firewall chains and hooks across both IP families. The reset can initialize IPv6 chains during shutdown. After stopping the instance, cleanup compares the live host network against the recorded ownership evidence and rejects unexpected additions. If an older run stopped with a pre-reset snapshot, reconcile the remaining objects with the retired cluster and preserve the failure report before resuming that run’s exact final `destroy-nico` checkpoint. [Checkpoint resume procedure](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/references/full-resume.md) The client records `before.json` and `after.json` beside the ownership record. Review routes, addresses, listeners, forwarding and firewall rules before reusing the host. Sibling fleet removal belongs to `destroy-devlab`.

## Live qualification

When replacing a host-installed cluster, run its full destroy with the original host-mode workspace. On the tested ARM64 host, removing the MicroK8s snap left Calico blackhole routes and legacy iptables chains behind. Inspect both iptables backends and the IPv4 routing tables before starting a shared-network cluster. Remove only entries attributable to the retired installation.

Use a separately authorized disposable host, or an explicitly approved migration. Verify source pins, generator inputs, target hostname, API address and builder identities before starting teardown.

1. Generate separate workspaces with `--dsx-devlab-redeploy full --devlab-profile <profile>`, the original source/dataset arguments, `--full-destroy-root` and the existing builder names. On a fresh host, start with deploy to establish ownership. Follow the terminal resource checks in the generated plan.
2. Capture the instance UUID, management kube-system UID, node Ready condition, systemd unit state, DNS lookup, registry image pull, mounted test PVC contents and management/tenant node membership. Verify all modeled BMC endpoints from their intended clients. Check StratumSIM when the workspace includes it.
3. Exercise the live workshop Day 0 to Day 2 API sequence and log into the Infra UI. Verify a live site/rack and machine read in the Infra UI. Preserve task reports, HTTP results and returned resource IDs.
4. Roll a single component through its owning release. Compare the old/new imageIDs, management instance and cluster UUIDs, fleet identities, and PVC readback.
5. On the disposable host, exercise an intentional stop/start, an unexpected instance exit and host reboot separately. Check the two startup and restart policies, bounded autorestart behavior, cluster readiness, workload recovery and persisted data each time.
6. Generate `--dsx-devlab-redeploy warm` with the same profile, ports and identities. Capture both terminal reports, prove cache reuse and repeat both UIs. After full teardown compare host snapshots, inspect retained external resources and confirm the recorded management instance and selected volumes are absent.

## Management Ethernet

The management host connects to the workshop ToR through a standard Ethernet NIC. Each of the 18 NVL72 compute trays has two BlueField DPUs, giving DPF 36 workers across the rack. The NVL72 equipment file defines the rack wiring. [Rack inventory and source](devlab-rack-provenance.md)

| Endpoint | Link | Default IPv4 |
| --- | --- | --- |
| Management host | container bridge `tenant0`, visible in the management host’s shared network namespace | `198.19.65.1/29` |
| Workshop ToR | `swp-m0` joins `br-site` in `vrf-site` | `198.19.65.3/29` |
| Controller ConnectX | `connectx0` on the rack Ethernet fabric when equipment declares ConnectX addresses | Normally `198.19.64.1/24` |

The generator reserves an aligned IPv4 /28 using `management_cluster.ethernet_subnet`. The first /29 serves the direct link. Set this to an unused subnet for new deployments. The published Kubernetes endpoint uses the existing management route. The container runtime disables DHCP, NAT and routing on the direct link.

On existing installations Devlab checks ownership, moves the ToR port, verifies reachability and removes legacy controller DPU and BMC instances and their dedicated bridges. Teardown removes the owned management bridge with the management instance after the learner ToR has been destroyed. A warm profile retaining the running cluster keeps its management bridge.

Use the workshop rack view to inspect the selected fleet and role identities. Open the relevant component terminal for interface, route and service diagnostics.


### Vault and management network changes

On a single-node MicroK8s cluster, the stock API certificate watcher can regenerate the serving certificate when a virtual interface gains or loses an IP. When it reconfigures the API server, the bundled watcher also restarts containerd and recreates pods. A Shamir-sealed Vault then requires its unseal threshold before NICo Core can log in.

For the Devlab controller fabric, publication pins the rendered addresses in the management instance's `/var/snap/microk8s/current/certs/csr.conf.template`. Live fabric adoption applies the same check first. The operation waits for the active CSR and rendered request to match and preserves the original as `csr.conf.template.before-devlab`. The existing certificate, CA, certificate verification and stock watcher remain active. For a planned API endpoint change, update the SANs through the normal MicroK8s certificate maintenance procedure and verify the exported client endpoint.

An actual Vault process or host restart still requires Shamir unseal. For unattended recovery after genuine restarts, provision a Vault-supported external KMS, HSM or independent Transit seal and perform the seal migration with the original key holders. The Devlab controller service does not store or automatically submit unseal shares.
