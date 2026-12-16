# Devlab host preflight

Run these checks over the selected workspace's pinned SSH connection to the **outer simulation host**. Confirm the hostname matches the intended target. For a paired destroy/deploy, check before teardown. Repeat after a host reboot or before resuming an interrupted deployment.

## Spark NVL72 kernel key quota

On the Spark NVL72 profile, 36 unprivileged DPU workers can share a mapped host UID. Each tenant pod needs Linux session keys. At the default limit of 2,000, kubelet can join the cluster and report a Ready node while runc fails to start pods with `unable to join session keyring` and `disk quota exceeded`.

```sh
hostname -s
sysctl kernel.keys.maxkeys kernel.keys.maxbytes
cat /proc/key-users
```

For a Spark NVL72 rack using the shared UID, use **12,000 keys per non-root UID** as the lab sizing value. If the current limit is lower and the operator has authorized the host-wide runtime change on this target, apply it and verify the readback. Preserve a higher existing limit. This setting lasts until reboot.

```sh
if [ "$(sysctl -n kernel.keys.maxkeys)" -lt 12000 ]; then
    sudo -n sysctl -w kernel.keys.maxkeys=12000
fi
sysctl -n kernel.keys.maxkeys
```

For a running rack, use a worker from this deployment to identify the outer UID for container root and read its actual key usage. In `/proc/key-users`, the fourth field shows charged keys and their quota, and the fifth shows charged bytes and their quota. For a different rack size or UID layout, size the limit for its workload.

Open a running DPU OS terminal from the workshop rack and read `cat /proc/self/uid_map`. Match the outer UID for container root to its row in `/proc/key-users` on the simulation host.

Substitute the project and fleet from the selected workspace. After recovering an existing rack, observe fresh pod events, DaemonSet readiness in the DPU tenant cluster, and the DPU phase and `OperationalReady` conditions in the management cluster. Preserve the existing DPU UIDs and Day 0 declaration IDs during checkpoint recovery.

## Shared kernel modules for the native rack

The management container needs `br_netfilter`, `squashfs`, and `overlay`. The native DPU OS uses `openvswitch` for its kernel datapath. The host OS trays use `tpm_vtpm_proxy` to attach their virtual TPMs. On a deployment host, check that the running kernel provides the modules. A dry-run of modprobe checks availability without loading a module.

```sh
for module in br_netfilter squashfs overlay openvswitch tpm_vtpm_proxy; do
    modprobe -n "$module" || exit 1
done
```

During deployment, Devlab's management and native DPU setup reconciles the required container kernel-module settings. Tray setup loads the TPM proxy if its device is missing. On recovery, verify the module settings on the existing instances, check `/sys/module/br_netfilter` and `/sys/module/openvswitch` on the outer host, and check `test -c /dev/vtpmx` before retrying a failed TPM attachment. Keep the existing per-tray TPM state and use the matching runner build.

For the Spark NVL72 workshop using the stock DOCA HBN 3.5 software datapath, prepare its legacy firewall tables on the outer host before the first NVUE apply. The pinned `cl-acltool` uses the bridge filter table and the IPv4 and IPv6 filter, mangle and NAT tables. A host reboot can unload their drivers. With runtime module setup authorized, run this on the verified target:

```sh
for module in ebtable_filter iptable_filter iptable_mangle iptable_nat ip6table_filter ip6table_mangle ip6table_nat; do
    sudo -n modprobe "$module" || exit 1
done
```

If HBN has already started, verify `ebtables -t filter -L`, `iptables -t filter -S` and `ip6tables -t filter -S` inside one fleet-owned HBN container. An NVUE `apply_fail` on `install_acls.sh` can roll the API listener back to localhost. Inspect that container's revision and failure reason before retrying the stock configuration. Check the actual service socket with `ss -lnt 'sport = :8765'` inside HBN. A recovered HBN has a listener on its service address or IPv4 wildcard. Then inspect `vtysh -c 'show bgp summary json'` on HBN and its assigned rack switches. Full NVL72 rack qualification requires both uplinks on each of 36 DPUs to reach Established (72 sessions). If sessions stay Idle, match the DPU uplink to the exact switch port through the container network attachments and check IPv6 router advertisements in both directions, including forwarding on the outer host.

After a host reboot, verify Vault is unsealed, the NICo API pod is Ready, and the configured DANTE Kubernetes status proxy answers its loopback `/version` request before resuming a dependent task. Use the deployment's Vault recovery procedure and existing proxy configuration. Keep unseal shares out of logs and reports.
