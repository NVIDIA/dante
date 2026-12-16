#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -eu
test "$(systemd-detect-virt --container)" = lxc
command -v python3 >/dev/null
for bridge in br-sfc br-hbn; do
    case "$(ovs-vsctl get Bridge "$bridge" datapath_type)" in
        netdev|system) ;;
        *) echo "Unsupported software datapath on $bridge" >&2; exit 1 ;;
    esac
done
# DPF's typed OVSDB client validates these columns even on a software switch.
# The DOCA flag defaults to false and optional hardware values remain unset.
python3 - <<'SCHEMA'
import json
from pathlib import Path
import subprocess as sp
import tempfile

socket = "unix:/run/openvswitch/db.sock"
schema = json.loads(sp.check_output(["ovsdb-client", "get-schema", socket, "Open_vSwitch"]))
def optional_int(low, high):
    return {"type": {"key": {"type": "integer", "minInteger": low, "maxInteger": high}, "min": 0}}
fields = {
    "Open_vSwitch": {"doca_initialized": {"type": "boolean"},
                     "doca_version": {"type": {"key": {"type": "string"}, "min": 0}}},
    "CT_Zone": {"limit": optional_int(0, 4294967295)},
    "Datapath": {"ct_zone_default_limit": optional_int(0, 4294967295)},
    "IPFIX": {name: optional_int(1, 3600) for name in ("stats_interval", "template_interval")},
}
changed = False
for table, extra in fields.items():
    columns = schema["tables"][table]["columns"]
    for key, declaration in extra.items():
        if key not in columns:
            columns[key] = declaration
            changed = True
if changed:
    schema.pop("cksum", None)
    with tempfile.TemporaryDirectory() as tmp:
        new = Path(tmp) / "guestless.ovsschema"
        new.write_text(json.dumps(schema))
        sp.run(["ovsdb-client", "convert", socket, str(new)], check=True)
SCHEMA
# The released LLDP sidecar mounts /run read-only, then mounts its Kubernetes
# token below it. runc requires the nested mount point to exist on the worker.
if ! command -v lldpcli >/dev/null; then
    apt-get -qq update
    DEBIAN_FRONTEND=noninteractive apt-get -qq install -y --no-install-recommends lldpd
fi
systemctl enable --now lldpd
printf 'd /run/secrets/kubernetes.io/serviceaccount 0755 root root -\n' > /etc/tmpfiles.d/dsx-worker-lldp.conf
systemd-tmpfiles --create /etc/tmpfiles.d/dsx-worker-lldp.conf
test -x /opt/cni/bin/host-device
# Select the software adapter only on this worker. Multus still resolves all
# other plugin names through its usual CNI_PATH.
python3 - <<'PY'
import json
from pathlib import Path
root = Path("/etc/cni/net.d")
stock = json.loads((root / "00-multus.conf").read_bytes())
if stock["type"] != "multus" or not stock["delegates"]:
    raise ValueError("expected Multus with the primary delegate")
stock["binDir"] = "/usr/local/lib/dsx/cni"
primary = stock["delegates"][0]["plugins"][0]
if primary["type"] != "flannel":
    raise ValueError("expected DPF's primary Flannel delegate")
primary.setdefault("delegate", {})["forceAddress"] = True
tmp = root / ".dsx-multus.tmp"
tmp.write_text(json.dumps(stock))
tmp.replace(root / "00-dsx-multus.conf")
PY
cat > /etc/systemd/system/dsx-guestless-sf.service <<'UNIT'
[Unit]
Description=Guestless DPU subfunctions
After=kubelet.service ovs-vswitchd.service
StartLimitIntervalSec=0
[Service]
ExecStartPre=/usr/bin/systemd-tmpfiles --create /etc/tmpfiles.d/dsx-worker-lldp.conf
ExecStartPre=/usr/local/lib/dsx/cni/ovs host-ports
ExecStartPre=/usr/local/lib/dsx/cni/ovs prepare
ExecStartPre=/usr/local/lib/dsx/cni/ovs restore-patches
ExecStart=/usr/local/lib/dsx/device-plugin
Restart=always
RestartSec=4
[Install]
WantedBy=multi-user.target
UNIT
cat > /etc/systemd/system/dsx-guestless-sf-reconcile.service <<'UNIT'
[Service]
Type=oneshot
ExecStart=/usr/local/lib/dsx/cni/ovs prepare
UNIT
cat > /etc/systemd/system/dsx-guestless-sf-reconcile.timer <<'UNIT'
[Timer]
OnBootSec=15s
OnUnitActiveSec=10s
AccuracySec=2s
[Install]
WantedBy=timers.target
UNIT
systemctl daemon-reload
systemctl enable --now dsx-guestless-sf-reconcile.timer
systemctl enable dsx-guestless-sf.service
systemctl restart dsx-guestless-sf.service
