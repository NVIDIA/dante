# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# ARM64 manifest of the Kubernetes SIGs kind v1.34.0 node, used only
# as the source of the upstream worker programs, units and basic CNI binaries.
ARG WORKER_TOOLS=docker.io/kindest/node@sha256:3229b411042d457a44ea8807e90520e4b7da8700a8617ed20f0c4cb799bebe2b
FROM ${WORKER_TOOLS} AS worker-tools
FROM docker.io/kindest/node@sha256:3229b411042d457a44ea8807e90520e4b7da8700a8617ed20f0c4cb799bebe2b AS kubernetes
# DPF v26.4 distributes its host provisioning service in the BFB registry.
# A system container skips the BFB installer, so install that exact ARM64
# package here. DPF supplies each device's bootstrap configuration at runtime.
FROM nvcr.io/nvidia/doca/bfb-registry@sha256:958baaef67cd469a6c77f69e62ed17885dafd541b14c966a8d0474e811bf5130 AS dpf-registry
FROM ubuntu@sha256:261d8cb462e9e7dba34577fd5e443220b1d9cc650157958bbab4523a5c5124e2 AS dpu-os
ARG APT_SNAPSHOT=20261201T000000Z
COPY --from=kubernetes /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=dpf-registry /deb/dpu-agent_0.1.0_arm64.deb /tmp/dpu-agent.deb
RUN test "$(dpkg --print-architecture)" = arm64 && \
    sed -i "s|http://ports.ubuntu.com/ubuntu-ports|https://snapshot.ubuntu.com/ubuntu/${APT_SNAPSHOT}|g" /etc/apt/sources.list.d/ubuntu.sources && \
    apt-get -o Acquire::Check-Valid-Until=false update && \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends ca-certificates dbus systemd-sysv systemd iproute2 iptables ethtool conntrack kmod socat mount libseccomp2 python3 python3-yaml netplan.io openvswitch-switch lldpd containernetworking-plugins /tmp/dpu-agent.deb && \
    install -d /usr/share/mirage /etc/containerd /opt/cni/bin /etc/cni/net.d && \
    sha256sum /tmp/dpu-agent.deb | cut -d' ' -f1 > /usr/share/mirage/dpu-agent.sha256 && rm /tmp/dpu-agent.deb && \
    dpkg-query -W > /usr/share/mirage/packages.tsv && rm -rf /var/lib/apt/lists/* && \
    rm -f /var/lib/dbus/machine-id && truncate -s 0 /etc/machine-id
# The stock NICo LLDP sidecar uses the worker's lldpcli and lldpd socket.
# Its read-only host /run mount also contains the pod's service-account mount
# destination. Create the empty directory at each boot so runc can mount it.
RUN systemctl enable lldpd.service && \
    printf '%s\n' 'd /run/secrets/kubernetes.io/serviceaccount 0755 root root -' > /usr/lib/tmpfiles.d/mirage-nico-sidecar.conf
# The selected worker supplies two independent containerd NRI entrypoints.
# kube-proxy preserves the shared kernel's conntrack size. NICo discovery
# receives this tray's hardware view only in the stock agent's init container.
# The init uses NICo's case-sensitive BlueField vendor spelling (Nvidia).
# Its flint VPD uses the same B3240 part number as the Rust Wiwynn GB200
# BMC when Stratum omits the part. NICo selects its DPF deployment by FRU.
# Neither plugin advertises SFs or handles registration traffic.
ARG INSTALL_WORKER_TOOLS=false
RUN --mount=from=worker-tools,source=/,target=/worker,ro \
    if [ "$INSTALL_WORKER_TOOLS" = true ]; then \
      install -Dm0755 /worker/usr/local/lib/dsx/device-plugin /opt/nri/plugins/71-dsx-kube-proxy && \
      install -Dm0755 /worker/usr/local/lib/dsx/72-mirage-nico-discovery /opt/nri/plugins/72-mirage-nico-discovery && \
      install -Dm0755 /worker/opt/dsx/mirage/guestless_hardware.py /usr/local/lib/mirage/guestless_hardware.py && \
      install -d /var/lib/dsx && touch /var/lib/dsx/preserve-conntrack-size; fi
# The kernel module is supplied by the Incus host. Let the stock agent
# verify it is loaded without trying to insert a module from a guest tree.
RUN printf '%s\n' 'install br_netfilter /usr/bin/test -d /sys/module/br_netfilter' > /etc/modprobe.d/mirage-bridge.conf && \
    install -d /etc/systemd/system/dpu-agent.service.d && \
    printf '%s\n' '[Unit]' 'ConditionPathExists=/opt/dpf/dpuagent.conf' '[Service]' 'ExecStart=' 'ExecStart=/usr/local/lib/mirage/start-provisioner.py' > /etc/systemd/system/dpu-agent.service.d/bootstrap.conf
# Incus supplies networkd, DNS and the shared kernel. The tenant join supplies
# containerd and kubelet. Verify the NICo lease and use DPF's existing options
# for preconfigured systems. DPF still checks API connectivity and sysctls.
# The launcher passes DPF's --skip-sf-config because Incus has no BlueField
# E-Switch. NICo registration uses the modeled uplink and management network.
# SF creation and representor datapath qualification require BlueField hardware.
# The private smart_nic directory lets DPF enumerate the veth uplink's zero VFs.
# The launcher renders the verified GB200 flavor's OVS script for software
# ovs-vswitchd. Incus p0 is a kernel veth. DOCA and DPDK require BlueField
# hardware. Keep the flavor's secure bridges, port metadata and OVN settings.
# The stock DPF flavor restarts OVS while the agent is applying its script.
# Wants starts OVS at boot and lets that restart finish inside the running agent.
# The stock DPF SFC controller requires these OVSDB fields even on a kernel
# datapath. Their defaults report DOCA uninitialized and its version absent.
RUN python3 - <<'PYSCHEMA'
import json
from pathlib import Path
p = Path("/usr/share/openvswitch/vswitch.ovsschema")
schema = json.loads(p.read_bytes())
columns = schema["tables"]["Open_vSwitch"]["columns"]
columns.setdefault("doca_initialized", {"type": "boolean"})
columns.setdefault("doca_version", {"type": {"key": {"type": "string"}, "min": 0}})
schema.pop("cksum", None)
p.write_text(json.dumps(schema))
PYSCHEMA
RUN systemctl enable openvswitch-switch && \
    printf '%s\n' '[Unit]' 'Wants=openvswitch-switch.service' 'After=openvswitch-switch.service' > /etc/systemd/system/dpu-agent.service.d/ovs.conf
COPY --chmod=0755 start-provisioner.py /usr/local/lib/mirage/start-provisioner.py
# DPF v26.4 resolves virtual BlueField ports with devlink and sriovnet, then
# stages firmware settings with mlxconfig. Scope the PCI view and tools to
# its unit. /var/lib holds next-boot settings while /run holds discovery data.
COPY --chmod=0755 bluefield.py /usr/local/lib/mirage/bluefield.py
COPY --chmod=0644 mirage-bluefield.service /etc/systemd/system/mirage-bluefield.service
# Stratum supplies the tray identities, CPU topology and firmware overrides.
# The default for an unspecified NIC version is the BF3_NIC_FW component
# of this workshop BFB (sha256:823958b7fcf9f9354a640a88f0e3b06807204209fa9201c46b6e285202aee243).
# Regenerate the read-only init mounts each boot, after Incus supplies prov0.
COPY --chmod=0644 mirage-nico-discovery.service /etc/systemd/system/mirage-nico-discovery.service
RUN if [ "$INSTALL_WORKER_TOOLS" = true ]; then systemctl enable mirage-nico-discovery.service; fi
COPY --chmod=0644 bluefield.conf /etc/systemd/system/dpu-agent.service.d/bluefield.conf
RUN install -d /usr/local/lib/mirage/bluefield-bin && \
    for tool in devlink mlxconfig; do ln -s ../bluefield.py /usr/local/lib/mirage/bluefield-bin/$tool; done
# A replacement DPF DPU gets a new UID and BFB cloud-init. The Mirage worker
# bootstrap watcher installs that transferred payload and rejoins the tenant
# node. The guest's DPF service then authenticates with its new bootstrap identity.
# The launcher derives the agent's local flavor from the verified BFB file.
# Incus shares the Spark kernel and cannot apply BlueField bootloader settings.
# DPF schedules the stock DPU agent after the worker joins its tenant cluster.
# Install the worker runtime here so the OS can join before those pods exist.
COPY --from=kubernetes /usr/bin/kubelet /usr/bin/kubelet
COPY --from=kubernetes /usr/local/bin/containerd /usr/local/bin/containerd-shim-runc-v2 /usr/local/bin/ctr /usr/local/bin/crictl /usr/local/bin/
COPY --from=kubernetes /usr/local/sbin/runc /usr/local/sbin/runc
COPY --from=kubernetes /opt/cni/bin/ /opt/cni/bin/
# The kind image supplies host-local, loopback, portmap and ptp. Flannel and
# Multus also delegate to these upstream CNI plugins on each DPU worker.
RUN for plugin in bridge bandwidth firewall tuning host-device; do install -m0755 "/usr/lib/cni/$plugin" "/opt/cni/bin/$plugin"; done
COPY --from=kubernetes /etc/systemd/system/containerd.service /etc/systemd/system/kubelet.service /etc/systemd/system/
COPY --from=kubernetes /etc/systemd/system/kubelet.service.d/10-kubeadm.conf /etc/systemd/system/kubelet.service.d/10-kubeadm.conf
# The private build context can have mode 0600. networkd reads this file
# after dropping privileges, so install it with an explicit readable mode.
COPY --chmod=0644 eth0.network /etc/systemd/network/10-mirage-management.network
# Incus names the DPU management NIC oob_net0 before first boot. The same
# image can still be inspected standalone with Incus's default eth0 name.
RUN sed -i 's/^Name=eth0$/Name=eth0 oob_net0/' /etc/systemd/network/10-mirage-management.network
# Mirage mounts the per-DPU networkd file during Incus initialization. Its
# provision link obtains the equipment MAC's lease from NICo. The image's
# management link can then carry kubelet and registry traffic independently.
RUN printf '%s\n' 'version = 3' '[plugins."io.containerd.cri.v1.images".registry]' '  config_path = "/etc/containerd/certs.d"' '[plugins."io.containerd.cri.v1.runtime"]' '  restrict_oom_score_adj = true' '[plugins."io.containerd.cri.v1.runtime".containerd.runtimes.runc.options]' '  SystemdCgroup = true' > /etc/containerd/config.toml && \
    printf '%s\n' 'runtime-endpoint: unix:///run/containerd/containerd.sock' > /etc/crictl.yaml && \
    kubelet --version && runc --version && containerd --version && crictl --version && \
    systemctl enable systemd-networkd dbus.socket containerd kubelet && echo dpu-os > /usr/share/mirage/role
# The tenant kubelet watches this directory even on workers without static Pods.
RUN install -d -m 0755 /etc/kubernetes/manifests
CMD ["/sbin/init"]
