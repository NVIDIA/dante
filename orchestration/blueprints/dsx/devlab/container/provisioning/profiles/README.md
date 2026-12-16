# Spark2 DPU registration

Enable the registration profile in the selected Spark2 workspace.

```yaml
tasks:
  deploy-devlab:
    fleet:
      dpf_service_profile: spark2-registration
```

During fleet enrollment, Devlab waits for the hardware serials from the loaded Stratum inventory to appear in DPF. It follows their Kubernetes controller references through DPUSet to the GB200 DPUDeployment, checks that the deployment owns only the selected fleet, then applies the agent configuration and the services merge patch. An omitted profile leaves NICo in charge of the service selection.

NICo can restore its stock DPUDeployment at API startup. Running the same configured `deploy-devlab` task again reapplies the registration profile, including when resuming a workflow checkpoint at that task.

The profile exercises NICo registration on 2 GiB container workers with no advertised subfunctions. The stock HBN pod alone requests 6 GiB. On two 10 GiB workers, DPF ran the GB200 `doca-hbn`, `carbide-dhcp-server`, `carbide-fmds` and `carbide-dpu-agent` services. The stock agent passed its HTTP readiness probe and each HBN pod established BGP sessions on both rack uplinks.

That test used the vendor OVS userspace build with the kernel datapath, the container socket-buffer adapter and 33 software subfunctions per worker. Stock HBN requested an OpenFlow field that Ubuntu OVS rejected. The software subfunctions supplied the interfaces for the DPF service chain. The canary used a separate DPUDeployment and software DPUFlavor scoped to one tray. The fleet-wide registration profile retains its original resource budget.

The optional per-tray software harness runs the stock DHCP and FMDS images on Spark. The DPU agent reaches them through node-local service bindings. [Network service setup and verification](network-services/README.md)

## Interpreting Spark2 readiness

### Measured Host OS launches

With `fleet.attest_host_scouts: true`, chassis provisioning installs the reviewed launch policy before starting each Host OS. The policy belongs to the exact container image fingerprint. On Spark, stage its reviewed `reference.json` in `/var/lib/swtpm/devlab/boot/approved/<fingerprint>/`. Keep that directory and its parents under `/var/lib/swtpm/devlab` root-owned with mode 0700. If the approved release includes separate Devlab overlay files, place them under `overlay/` there, preserving their paths relative to the container root. The policy is the output of `host_boot.py reference <fingerprint> <reviewed-overlay-digests.json>`. A new fingerprint or a change to the measured inputs requires review of its PCR values for the NICo site.

On first setup Devlab checks the instance's role, fleet and base image, verifies the staged overlay digests, and binds the policy to its UUID and vTPM. On every container start the host hook verifies the selected files before guest init and measures them into the vTPM. This qualifies Spark2's userspace boot inputs. Physical UEFI, the shared kernel and tenant OS boot have separate qualification requirements.

| Observation | What it verifies |
| --- | --- |
| DPU registration probe passes | The stock agent has a site-issued certificate for this DPU and its counter for successful network status reports to NICo has increased recently. |
| DPF reports the current DPU resource `Ready` | The replacement DPU completed the DPF lifecycle with the selected service profile. Check its UID after a managed-host reset. |
| Host Scout registration succeeds | NICo selected ARM64 Scout over PXE for the host interface. The host's stock Scout obtained a client certificate for its machine identity from the site CA. |
| Infra UI shows a machine as `Ready` | NICo completed host onboarding and the site published the machine through the REST inventory. |
| Infra UI shows a machine as `Allocated` | REST reports a tenant or instance assignment for that machine. A capacity reservation alone does not assign a particular host. |

The production DPU agent exposes its own HTTP readiness probe for the dataplane services. NICo also checks the applied network configuration version and DPU health before advancing to host initialization. A successful registration heartbeat can carry an empty applied version. Inspect the reported version and health alerts when NICo is waiting for network configuration.

## Connecting the stock software services

The service names in `spark2-registration-agent.yaml` resolve in the **DPF tenant cluster**. Each tray has its own stock service processes and configuration. Once a backing process responds on the tray's private service link, run `bind-network-service.py` with the tenant kubeconfig, the fleet label, and the modeled DPU's node name and serial. For example, to connect the DHCP control service on Spark2's canary:

```sh
python3 bind-network-service.py --kubeconfig "$TENANT_KUBECONFIG" \
  --cluster carbide-dpf-cluster --namespace dpf-operator-system \
  --fleet workshop-fleet --node "$DPU_NODE" --serial "$DPU_SERIAL" \
  --component carbide-dhcp-server --address "$DHCP_SERVICE_IP"
```

The same command supports `carbide-fmds` on TCP 50052 and `doca-hbn` on TCP 8765. Each Kubernetes Service uses `internalTrafficPolicy: Local`. Its EndpointSlice binds the backing address to the tenant node for that tray. After a service address changes, rerun the binding with its verified new address. Check connectivity from the corresponding agent pod and verify the resulting configuration version and health report in NICo.
