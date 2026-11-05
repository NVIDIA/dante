#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# The DPF DPU BMC proxy (dpu-bmc-proxy/, run as the operator's system service). Routed traffic to each DPF-managed DPU
# BMC's port 443 (DPF and NICo, from the CSC or data hall cluster) is DNATed to its listener on the gateway of the BMC's
# OOB network (site-oob or dh-oob); the outer host's own Redfish calls (health checks, ~/dsx-redfish-curl.sh) still
# reach the BMC directly.
set -Eeuo pipefail

readonly root=${DSX_SITE_ROOT:?DSX_SITE_ROOT is required}
readonly assets=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
readonly binary="$root/bin/dsx-dpu-bmc-proxy"
readonly config="$root/state/dpu-bmc-proxy.json"
readonly state="$root/state/dpu-bmc-proxy"
readonly gateway=10.45.1.1 site_gateway=10.44.1.1
readonly media_port=18600
# The DPF-managed BMCs, one per DPF unit: name, bootstrap address, the proxy's listener and MAC (the follower checks
# addresses against it). The DHS DPU's BMC is on site-oob.
readonly bmcs=(
  "dh-dpu-bmc 10.45.1.31 $gateway:18443 02:00:00:03:00:01"
  "dh2-dpu-bmc 10.45.1.41 $gateway:18444 02:00:00:04:00:01"
  "dhs-dpu-bmc 10.44.1.21 $site_gateway:18445 02:00:00:02:00:01"
  "dh3-dpu-bmc 10.45.1.51 $gateway:18446 02:00:00:05:00:01"
)

fail() { echo "configure-dsx-dpu-bmc-proxy: $*" >&2; exit 1; }
command -v genisoimage >/dev/null || fail "genisoimage is unavailable (cloud-image-utils)"

(cd "$assets/dpu-bmc-proxy" && CGO_ENABLED=0 go build -trimpath -o "$binary.pending" .)
mv -f -- "$binary.pending" "$binary"
install -d -m 0700 "$state"

entries=()
for entry in "${bmcs[@]}"; do
  read -r name address listen mac <<<"$entry"
  [[ -s $root/certificates/$name.pem ]] || fail "no captured certificate for $name"
  entries+=("$name" "$address" "$listen" "$root/certificates/$name.pem" "$mac")
done
python3 - "$config" "$state" "$gateway:$media_port" "${entries[@]}" <<'PY'
import json, os, sys

path, state, media, *fields = sys.argv[1:]
bmcs = [{"name": name, "address": address, "listen": listen, "upstreamCA": ca, "upstreamServerName": "library-bmc",
         "mac": mac} for name, address, listen, ca, mac in zip(*[iter(fields)] * 5)]
document = {"stateDir": state, "mediaListen": media, "mediaClients": ["10.45.1.0/24", "10.44.1.0/24"], "bmcs": bmcs}
pending = path + ".pending"
with open(pending, "w", encoding="utf-8") as handle:
    json.dump(document, handle, indent=2)
os.chmod(pending, 0o600)
os.replace(pending, path)
PY

sudo tee /etc/systemd/system/dsx-dpu-bmc-proxy.service >/dev/null <<EOF
[Unit]
Description=DSX site DPF DPU BMC proxy (DPF's Redfish install, certificates and mTLS)
After=network-online.target

[Service]
User=$(id -un)
ExecStart=$binary $config
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF
# A BMC leases a new address from its area's NICo at ingest; the follower moves the proxy and its DNAT with it.
sudo tee /etc/systemd/system/dsx-dpu-bmc-proxy-follow.service >/dev/null <<EOF
[Unit]
Description=Keep the DSX site DPU BMC proxy on each BMC's current address

[Service]
Type=oneshot
User=$(id -un)
Environment=XDG_RUNTIME_DIR=/run/user/$(id -u)
ExecStart=/usr/bin/env bash $assets/dpu-bmc-proxy-follow.sh $config
EOF
sudo tee /etc/systemd/system/dsx-dpu-bmc-proxy-follow.timer >/dev/null <<'EOF'
[Unit]
Description=Keep the DSX site DPU BMC proxy on each BMC's current address

[Timer]
OnActiveSec=30s
OnUnitInactiveSec=20s

[Install]
WantedBy=timers.target
EOF
sudo systemctl daemon-reload
sudo systemctl enable dsx-dpu-bmc-proxy.service >/dev/null
sudo systemctl restart dsx-dpu-bmc-proxy.service
sudo systemctl enable --now dsx-dpu-bmc-proxy-follow.timer >/dev/null

for entry in "${bmcs[@]}"; do
  read -r name address listen mac <<<"$entry"
  rule=(-d "$address/32" -p tcp --dport 443 -j DNAT --to-destination "$listen")
  sudo iptables -t nat -C PREROUTING "${rule[@]}" 2>/dev/null || sudo iptables -t nat -A PREROUTING "${rule[@]}"
  # The service root is unauthenticated; it answers once the proxy reaches the BMC.
  curl --silent --fail --insecure --output /dev/null --retry 30 --retry-delay 2 --retry-all-errors "https://$listen/redfish/v1" ||
    fail "the proxy for $name does not answer on $listen"
done
echo PASS
