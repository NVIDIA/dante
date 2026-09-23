#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -eu

export DEBIAN_FRONTEND=noninteractive
apt-get -o DPkg::Lock::Timeout=900 install -y --no-install-recommends \
  ca-certificates conntrack containerd curl gpg iptables lldpd
install -d -m 0755 /etc/apt/keyrings
curl --fail --silent --show-error --location --connect-timeout 10 --max-time 60 --retry 3 \
  https://pkgs.k8s.io/core:/stable:/v1.32/deb/Release.key |
  gpg --dearmor --yes -o /etc/apt/keyrings/kubernetes-apt-keyring.gpg
printf '%s\n' 'deb [signed-by=/etc/apt/keyrings/kubernetes-apt-keyring.gpg] https://pkgs.k8s.io/core:/stable:/v1.32/deb/ /' \
  >/etc/apt/sources.list.d/kubernetes.list
apt-get update
apt-get -o DPkg::Lock::Timeout=900 install -y --no-install-recommends kubelet cri-tools kubernetes-cni
apt-mark hold kubelet cri-tools kubernetes-cni
install -d -m 0755 /etc/containerd /etc/cni/net.d /etc/kubelet.d /etc/kubelet.d.tmp /var/lib/kubelet
containerd config default >/etc/containerd/config.toml
# Commit images to disk before NICo can power-cycle the DPU.
grep -q 'image_pull_with_sync_fs = false' /etc/containerd/config.toml
sed -i -e 's/image_pull_with_sync_fs = false/image_pull_with_sync_fs = true/' \
  -e 's/use_local_image_pull = false/use_local_image_pull = true/' \
  -e 's/SystemdCgroup = false/SystemdCgroup = true/' \
  -e 's|bin_dir = "/opt/cni/bin"|bin_dir = "/usr/lib/cni"|' /etc/containerd/config.toml
sed -i 's|registry.k8s.io/pause:[0-9.]*|registry.k8s.io/pause:3.10|g' /etc/containerd/config.toml
grep -q 'registry.k8s.io/pause:3.10' /etc/containerd/config.toml
test -x /usr/lib/cni/bridge
cat >/etc/crictl.yaml <<'EOF'
runtime-endpoint: unix:///run/containerd/containerd.sock
image-endpoint: unix:///run/containerd/containerd.sock
timeout: 10
EOF
cat >/etc/cni/net.d/10-nico-extension.conflist <<'EOF'
{"cniVersion":"1.0.0","name":"nico-extension","plugins":[
 {"type":"bridge","bridge":"ext0","isGateway":true,"ipMasq":true,
  "ipam":{"type":"host-local","ranges":[[{"subnet":"10.250.0.0/24"}]],"routes":[{"dst":"0.0.0.0/0"}]}},
 {"type":"portmap","capabilities":{"portMappings":true}}]}
EOF
cat >/var/lib/kubelet/config.yaml <<'EOF'
apiVersion: kubelet.config.k8s.io/v1beta1
kind: KubeletConfiguration
staticPodPath: /etc/kubelet.d
containerRuntimeEndpoint: unix:///run/containerd/containerd.sock
cgroupDriver: systemd
failSwapOn: false
enableServer: false
authentication:
  anonymous:
    enabled: false
  webhook:
    enabled: false
authorization:
  mode: AlwaysAllow
fileCheckFrequency: 5s
resolvConf: /run/systemd/resolve/resolv.conf
EOF
cat >/etc/systemd/system/containerd@mgmt.service <<'EOF'
[Unit]
Description=NICo DPU container runtime
After=network-online.target
[Service]
Type=notify
ExecStart=/usr/bin/containerd --config /etc/containerd/config.toml
Delegate=yes
KillMode=process
Restart=always
RestartSec=5
LimitNOFILE=1048576
LimitNPROC=infinity
TasksMax=infinity
[Install]
WantedBy=multi-user.target
EOF
cat >/etc/systemd/system/kubelet@mgmt.service <<'EOF'
[Unit]
Description=NICo DPU static pod kubelet
After=containerd@mgmt.service
Requires=containerd@mgmt.service
[Service]
Environment=KUBELET_CONFIG_ARGS=--config=/var/lib/kubelet/config.yaml
ExecStart=/usr/bin/kubelet --register-node=false $KUBELET_CONFIG_ARGS
Restart=always
RestartSec=5
[Install]
WantedBy=multi-user.target
EOF
systemctl disable --now containerd.service kubelet.service
systemctl enable containerd@mgmt.service kubelet@mgmt.service lldpd.service
install -d -m 0755 /etc/otelcol-contrib/config-fragments /etc/otelcol-contrib/certs \
  /var/lib/otelcol-contrib/cursors /run/otelcol-contrib
install -d -m 0700 /etc/otelcol-contrib/certs/private
install -m 0755 /tmp/dpu-runtime/otelcol-contrib /usr/bin/otelcol-contrib
for file in otelcol-wrapper otelcol-wrapper-imports otelcol-wrapper-validate; do
  install -m 0755 "/tmp/dpu-runtime/$file" "/etc/otelcol-contrib/$file"
done
install -m 0644 /tmp/dpu-runtime/otel_config.yaml /etc/otelcol-contrib/config.yaml
# Follow the real agent's certificate rotation instead of keeping stale copies.
ln -s /opt/forge/forge_root.pem /etc/otelcol-contrib/certs/ca.pem
ln -s /opt/forge/machine_cert.pem /etc/otelcol-contrib/certs/otel-cert.pem
ln -s /opt/forge/machine_cert.key /etc/otelcol-contrib/certs/private/otel-key.pem
cat >/etc/systemd/system/otelcol-contrib.service <<'EOF'
[Unit]
Description=NICo OpenTelemetry collector
After=vm-nico-dpu-agent.service
[Service]
Environment=NICO_DTS_METRICS_TARGET=127.0.0.1:9100
ExecStart=/etc/otelcol-contrib/otelcol-wrapper
Restart=always
RestartSec=5
[Install]
WantedBy=multi-user.target
EOF
printf '%s\n' 'd /run/otelcol-contrib 0755 root root -' >/usr/lib/tmpfiles.d/nico-otel.conf
systemctl daemon-reload
systemctl start containerd@mgmt.service
ctr --namespace k8s.io images import /tmp/dpu-runtime/doca_hbn.tar
crictl inspecti localhost/nico-sim/doca_hbn:local >/dev/null
crictl inspecti registry.k8s.io/pause:3.10 >/dev/null
sync -f /var/lib/containerd
# NICo installs this manifest into its static-pod directory during native startup.
install -d -m 0755 /opt/forge/doca_container_configs/configs /usr/local/libexec
install -m 0644 /tmp/doca_hbn.yaml /opt/forge/doca_container_configs/configs/doca_hbn.yaml
install -m 0755 /tmp/nico-shim-health /usr/local/libexec/nico-shim-health
rm -f /tmp/dpu-runtime/doca_hbn.tar
