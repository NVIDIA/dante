# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# ARM64 manifest of the Kubernetes SIGs kind v1.34.0 node, used only
# as the source of the upstream worker programs, units and basic CNI binaries.
ARG WORKER_TOOLS=docker.io/kindest/node@sha256:3229b411042d457a44ea8807e90520e4b7da8700a8617ed20f0c4cb799bebe2b
FROM ${WORKER_TOOLS} AS worker-tools
FROM docker.io/kindest/node@sha256:3229b411042d457a44ea8807e90520e4b7da8700a8617ed20f0c4cb799bebe2b AS kubernetes
# Warm the apt archive cache with the pinned DPF package. The device's
# stock DPF cloud-init still selects and installs the agent at runtime.
FROM nvcr.io/nvidia/doca/bfb-registry@sha256:958baaef67cd469a6c77f69e62ed17885dafd541b14c966a8d0474e811bf5130 AS dpf-registry
FROM ubuntu@sha256:261d8cb462e9e7dba34577fd5e443220b1d9cc650157958bbab4523a5c5124e2 AS dpu-os
ARG APT_SNAPSHOT=20261201T000000Z
COPY --from=kubernetes /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=dpf-registry /deb/dpu-agent_0.1.0_arm64.deb /tmp/dpu-agent.deb
# Keep signed index and archive downloads across retries of the same snapshot.
RUN --mount=type=cache,id=devlab-dpu-arm64-lists-${APT_SNAPSHOT},target=/var/lib/apt/lists,sharing=locked \
    --mount=type=cache,id=devlab-dpu-arm64-archives-${APT_SNAPSHOT},target=/var/cache/apt/archives,sharing=locked \
    test "$(dpkg --print-architecture)" = arm64 && \
    sed -i "s|http://ports.ubuntu.com/ubuntu-ports|https://snapshot.ubuntu.com/ubuntu/${APT_SNAPSHOT}|g" /etc/apt/sources.list.d/ubuntu.sources && \
    rm -f /etc/apt/apt.conf.d/docker-clean && \
    set -- ca-certificates cloud-init openssh-client lsb-release dbus systemd-sysv systemd systemd-resolved iproute2 iptables ethtool conntrack kmod socat mount libseccomp2 python3 python3-yaml netplan.io openvswitch-switch lldpd containernetworking-plugins && \
    if ! { test -f /var/lib/apt/lists/.devlab-snapshot-complete && \
           LC_ALL=C apt-get --simulate install --no-install-recommends "$@" > /tmp/devlab-apt-plan; }; then \
      rm -f /var/lib/apt/lists/.devlab-snapshot-complete && \
      apt-get -o Acquire::Retries=10 -o APT::Update::Error-Mode=any -o Acquire::Check-Valid-Until=false update && \
      LC_ALL=C apt-get --simulate install --no-install-recommends "$@" > /tmp/devlab-apt-plan && \
      touch /var/lib/apt/lists/.devlab-snapshot-complete; \
    fi && \
    awk '/^Inst / {split($0, part, "("); split(part[2], version, " "); print $2 "=" version[1]}' /tmp/devlab-apt-plan > /tmp/devlab-apt-archives && \
    (cd /var/cache/apt/archives && xargs -r -P 8 -n 1 apt-get -o Acquire::Retries=10 download < /tmp/devlab-apt-archives) && \
    DEBIAN_FRONTEND=noninteractive apt-get --no-download install -y --no-install-recommends "$@" && \
    rm -f /tmp/devlab-apt-plan /tmp/devlab-apt-archives
RUN install -d /usr/share/devlab /etc/containerd /opt/cni/bin /etc/cni/net.d && \
    install -m 0644 /tmp/dpu-agent.deb /var/cache/apt/archives/dpu-agent_0.1.0_arm64.deb && rm /tmp/dpu-agent.deb && \
    systemctl mask cloud-init-main.service cloud-init-local.service cloud-init.service cloud-init-network.service cloud-config.service cloud-final.service && \
    printf '%s\n' 'datasource_list: [ NoCloud ]' > /etc/cloud/cloud.cfg.d/99-devlab-datasource.cfg && \
    dpkg-query -W > /usr/share/devlab/packages.tsv && \
    rm -f /var/lib/dbus/machine-id && truncate -s 0 /etc/machine-id
# The stock NICo LLDP sidecar uses the worker's lldpcli and lldpd socket.
# Its read-only host /run mount also contains the pod's service-account mount
# destination. Create the empty directory at each boot so runc can mount it.
RUN systemctl enable lldpd.service && \
    printf '%s\n' 'd /run/secrets/kubernetes.io/serviceaccount 0755 root root -' > /usr/lib/tmpfiles.d/devlab-nico-sidecar.conf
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
      install -Dm0755 /worker/usr/local/lib/dsx/72-devlab-nico-discovery /opt/nri/plugins/72-devlab-nico-discovery && \
      install -Dm0755 /worker/opt/dsx/devlab/guestless_hardware.py /usr/local/lib/devlab/guestless_hardware.py && \
      install -d /var/lib/dsx && touch /var/lib/dsx/preserve-conntrack-size; fi
# The kernel module is supplied by the Incus host. Let the stock agent
# verify it is loaded without trying to insert a module from a guest tree.
RUN printf '%s\n' 'install br_netfilter /usr/bin/test -d /sys/module/br_netfilter' > /etc/modprobe.d/devlab-bridge.conf && \
    install -d /etc/systemd/system/dpu-agent.service.d && \
    printf '%s\n' '[Unit]' 'ConditionPathExists=/opt/dpf/dpuagent.conf' '[Service]' 'ExecStart=' 'ExecStart=/usr/local/lib/devlab/start-provisioner.py' > /etc/systemd/system/dpu-agent.service.d/bootstrap.conf
# The stock agent configures DNS, networking, containerd and kubelet.
# BlueField E-Switch and shared host kernel settings remain hardware boundaries.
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
COPY --chmod=0755 start-provisioner.py /usr/local/lib/devlab/start-provisioner.py
COPY --chmod=0755 bootstrap-cloud-init.py /usr/local/lib/devlab/bootstrap-cloud-init.py
# DPF v26.4 resolves virtual BlueField ports with devlink and sriovnet, then
# stages firmware settings with mlxconfig. Scope the PCI view and tools to
# its unit. /var/lib holds next-boot settings while /run holds discovery data.
COPY --chmod=0755 bluefield.py /usr/local/lib/devlab/bluefield.py
COPY --chmod=0644 devlab-bluefield.service /etc/systemd/system/devlab-bluefield.service
# Stratum supplies the tray identities, CPU topology and firmware overrides.
# The default for an unspecified NIC version is the BF3_NIC_FW component
# of this workshop BFB (sha256:823958b7fcf9f9354a640a88f0e3b06807204209fa9201c46b6e285202aee243).
# Regenerate the read-only init mounts each boot, after Incus supplies prov0.
COPY --chmod=0644 devlab-nico-discovery.service /etc/systemd/system/devlab-nico-discovery.service
RUN if [ "$INSTALL_WORKER_TOOLS" = true ]; then systemctl enable devlab-nico-discovery.service; fi
COPY --chmod=0644 bluefield.conf /etc/systemd/system/dpu-agent.service.d/bluefield.conf
RUN install -d /usr/local/lib/devlab/bluefield-bin && \
    for tool in devlink mlxconfig; do ln -s ../bluefield.py /usr/local/lib/devlab/bluefield-bin/$tool; done
# A replacement DPF DPU gets a new UID and BFB cloud-init. The Devlab worker
# bootstrap watcher installs that transferred payload and rejoins the tenant
# node. The guest's DPF service then authenticates with its new bootstrap identity.
# The launcher derives the agent's local flavor from the verified BFB file.
# Incus shares the Spark kernel and cannot apply BlueField bootloader settings.
# DPF schedules the stock DPU agent after the worker joins its tenant cluster.
# Install the worker runtime here so the OS can join before those pods exist.
COPY --from=kubernetes /usr/bin/kubeadm /usr/bin/kubelet /usr/bin/
# BuildKit supplies its own resolv.conf while assembling the rootfs. At boot
# use resolved's real upstream servers, the same target DPF selects.
RUN printf '%s\n' 'L+! /etc/resolv.conf - - - - /var/run/systemd/resolve/resolv.conf' > /usr/lib/tmpfiles.d/devlab-resolver.conf && \
    touch /usr/share/devlab/stock-kubeadm && \
    printf '%s\n' 'KUBELET_EXTRA_ARGS="--node-ip=0.0.0.0 --feature-gates=KubeletInUserNamespace=true --fail-swap-on=false"' > /etc/default/kubelet && \
    install -d -m 0755 /etc/netplan && \
    printf '%s\n' 'network:' '  version: 2' '  ethernets:' '    p0:' '      optional: true' > /etc/netplan/99-devlab-virtual-uplink.yaml && \
    chmod 0600 /etc/netplan/99-devlab-virtual-uplink.yaml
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
COPY --chmod=0644 eth0.network /etc/systemd/network/10-devlab-management.network
# Incus names the DPU management NIC oob_net0 before first boot. The same
# image can still be inspected standalone with Incus's default eth0 name.
RUN sed -i 's/^Name=eth0$/Name=eth0 oob_net0/' /etc/systemd/network/10-devlab-management.network
# Devlab mounts the per-DPU networkd file during Incus initialization. Its
# provision link obtains the equipment MAC's lease from NICo. The image's
# management link can then carry kubelet and registry traffic independently.
RUN printf '%s\n' 'version = 3' '[plugins."io.containerd.cri.v1.images".registry]' '  config_path = "/etc/containerd/certs.d"' '[plugins."io.containerd.cri.v1.runtime"]' '  restrict_oom_score_adj = true' '[plugins."io.containerd.cri.v1.runtime".containerd.runtimes.runc.options]' '  SystemdCgroup = true' > /etc/containerd/config.toml && \
    printf '%s\n' 'runtime-endpoint: unix:///run/containerd/containerd.sock' > /etc/crictl.yaml && \
    kubelet --version && runc --version && containerd --version && crictl --version && \
    systemctl enable systemd-networkd dbus.socket containerd systemd-resolved && echo dpu-os > /usr/share/devlab/role
# The tenant kubelet watches this directory even on workers without static Pods.
RUN install -d -m 0755 /etc/kubernetes/manifests
CMD ["/sbin/init"]
