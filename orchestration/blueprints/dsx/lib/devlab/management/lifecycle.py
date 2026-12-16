# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Run on the outer host as root. Only JSON result data goes to stdout."""

import base64
import fcntl
import ipaddress
import shlex
import hashlib
import json
import os
from pathlib import Path
import platform
import secrets
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import uuid
import urllib.request

MACHINE_ID = Path("/etc/machine-id")
ROOT = Path("/var/lib/dsx-devlab-management")
NAME = "dsx-management"
POLICY = {"boot.autostart": "true", "boot.autorestart": "true"}
RAW = "lxc.namespace.share.net = 1"
OWNER = "user.dsx.management"
INCUS = ["incus", "--project", "default"]


def run(*args, timeout=120, data=None):
    return subprocess.check_output(args, input=data if data is not None else "", text=True, timeout=timeout).strip()


def cli(*args, timeout=120):
    if args[0] == "query":
        endpoint = args[1]
        if endpoint.startswith("/1.0/images/"):
            endpoint += "?project=default"
        return run("incus", "query", endpoint)
    return run(*INCUS, *args, timeout=timeout)


def node(*args, timeout=120):
    return run(
        *INCUS, "exec", NAME, "--mode", "non-interactive", "--", *args, timeout=timeout
    )


def kernel_metadata(release, root=Path("/")):
    # The management instance runs the outer kernel. NFD reads these files
    # through its read-only mounts of the management node's /boot and /lib.
    for relative in (f"boot/config-{release}", f"lib/modules/{release}/modules.builtin"):
        source = root / relative
        if source.is_file():
            yield "/" + relative, source.read_text()


def atomic(path, data, owner=0, mode=0o600):
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as out:
        try:
            out.write(data.encode())
            out.flush()
            os.fchown(out.fileno(), owner, -1)
            os.fchmod(out.fileno(), mode)
            os.fsync(out.fileno())
            os.replace(out.name, path)
            fd = os.open(path.parent, os.O_RDONLY)
            try:
                os.fsync(fd)
            finally:
                os.close(fd)
        finally:
            Path(out.name).unlink(missing_ok=True)


def snapshot():
    return {
        k: run(*cmd)
        for k, cmd in {
            "addresses": ["ip", "-j", "address"],
            "routes": ["ip", "-j", "route", "show", "table", "all"],
            "links": ["ip", "-j", "link"],
            "listeners": ["ss", "-Hlnut"],
            "modules": ["lsmod"],
            "forwarding": ["sysctl", "-n", "net.ipv4.ip_forward"],
            "firewall": ["iptables-save"],
        }.items()
    }


def pod_network(links, routes):
    interfaces = {item["ifname"]: [item["ifindex"], item["address"]] for item in links
                  if item["ifname"] == "vxlan.calico"}
    pod_cidr = ipaddress.IPv4Network("10.1.0.0/16")
    blocks = sorted({r["dst"] for r in routes if r.get("type") == "blackhole"
                     and str(r.get("protocol")) == "80" and r.get("table", "main") == "main"
                     and ipaddress.ip_network(r["dst"]).subnet_of(pod_cidr)})
    return {"interfaces": interfaces, "blocks": blocks}


def cluster_firewall(raw):
    tables = {}
    for line in raw.splitlines():
        if line.startswith("*"):
            table = tables.setdefault(line[1:], {"chains": [], "hooks": []})
        elif line.startswith((":KUBE-", ":cali-")):
            table["chains"].append(line.split()[0][1:])
        elif line.startswith("-A "):
            args = shlex.split(line)
            if args[1] not in table["chains"] and any(
                    opt in ("-j", "-g") and dest in table["chains"] for opt, dest in zip(args, args[1:])):
                table["hooks"].append(args)
    return {k: v for k, v in tables.items() if v["chains"]}


def cluster_network():
    # ip omits the protocol field when a protocol filter is supplied.
    net = pod_network(json.loads(run("ip", "-j", "link")),
                      json.loads(run("ip", "-4", "-j", "route", "show", "table", "all")))
    net["firewall"] = {}
    for family in ("iptables", "ip6tables"):
        variants = [family + "-" + b for b in ("legacy", "nft") if shutil.which(family + "-" + b + "-save")]
        for tool in variants or [family]:
            if shutil.which(tool + "-save"):
                net["firewall"][tool] = cluster_firewall(run(tool + "-save"))
    return net


def clear_cluster_network(retiring, before):
    # Incus shares only the network namespace. Compare the kernel objects left
    # after stop with the snapshot of the owned, retiring management instance.
    current = cluster_network()
    baseline = pod_network(json.loads(before["links"]), json.loads(before["routes"]))
    for name, identity in current["interfaces"].items():
        if name in baseline["interfaces"] or retiring["interfaces"].get(name) != identity:
            raise ValueError("unexpected Calico interface identity: " + name)
    if set(current["blocks"]) - set(retiring["blocks"]) or set(current["blocks"]) & set(baseline["blocks"]):
        raise ValueError("unexpected host pod routes during management cleanup")
    for tool, tables in current["firewall"].items():
        for table, rules in tables.items():
            saved = retiring["firewall"].get(tool, {}).get(table, {})
            if (set(rules["chains"]) - set(saved.get("chains", []))
                    or any(h not in saved.get("hooks", []) for h in rules["hooks"])):
                raise ValueError("changed Kubernetes firewall state in " + tool + "/" + table)
    for name in current["interfaces"]:
        run("ip", "link", "delete", "dev", name)
    for dst in current["blocks"]:
        run("ip", "-4", "route", "del", "blackhole", dst, "proto", "80")
    for tool, tables in current["firewall"].items():
        for table, rules in tables.items():
            cmd = [tool, "-w", "5", "-t", table]
            for hook in rules["hooks"]:
                run(*cmd, "-D", *hook[1:])
            for op in ("-F", "-X"):
                for chain in rules["chains"]:
                    run(*cmd, op, chain)


def retire_instance(inst, record, action, removal):
    if removal.exists():
        saved = json.loads(removal.read_bytes())
        if saved["instance_id"] != record["instance_id"]:
            raise ValueError("management network removal belongs to another instance")
    elif inst:
        saved = {"instance_id": record["instance_id"]}
    else:
        return None

    if inst:
        running = inst["status"] == "Running"
        if saved.get("phase") != "captured":
            if running and record.get("cluster_uid") and action == "delete":
                if saved.get("phase") != "reset-complete":
                    if not removal.exists():
                        saved["phase"] = "reset-pending"
                        atomic(removal, json.dumps(saved))
                    node("timeout", "480", "/snap/bin/microk8s", "reset", "--destroy-storage", timeout=500)
                    saved["phase"] = "reset-complete"
                    atomic(removal, json.dumps(saved))
                # Reset can restart kube-proxy and populate a previously empty
                # firewall family. Stop its writers before taking the snapshot.
                node("/usr/bin/snap", "stop", "microk8s", timeout=200)
            if "network" not in saved:
                if saved.get("phase") in ("reset-pending", "reset-complete") and not running:
                    raise ValueError("management instance stopped before network capture")
                saved["network"] = cluster_network()
            # Keep legacy snapshots intact on resume, including their original
            # boundary for rejecting previously unseen rules after host shutdown.
            saved["phase"] = "captured"
            atomic(removal, json.dumps(saved))
        if running:
            cli("stop", NAME, "--timeout", "180", timeout=200)
        cli("delete", NAME)
    if "network" not in saved:
        raise ValueError("management instance disappeared before network capture")
    return saved["network"]


def install_incus(track=None):
    release = platform.freedesktop_os_release()
    if release.get("ID") != "ubuntu" or release.get("VERSION_CODENAME") != "noble":
        raise ValueError("automatic Incus installation requires Ubuntu 24.04")
    repo = "https://pkgs.zabbly.com/incus/stable"
    key = Path("/etc/apt/keyrings/dsx-devlab-zabbly.asc")
    source = Path("/etc/apt/sources.list.d/zabbly-incus-stable.sources")
    entry = (f"Types: deb\nURIs: {repo}\nSuites: noble\nComponents: main\n"
             f"Architectures: arm64\nSigned-By: {key}\n")
    if source.exists() and source.read_text() != entry:
        raise ValueError(f"existing APT source differs from the Devlab source: {source}")
    with urllib.request.urlopen("https://pkgs.zabbly.com/key.asc", timeout=30) as response:
        signing_key = response.read(65536)
    if hashlib.sha256(signing_key).hexdigest() != "f1adb44fdf82083f983a392b5b406d34e473dce3d66a51de3118cdc1f51d3f87":
        raise ValueError("unexpected Zabbly archive signing key")
    key.parent.mkdir(mode=0o755, exist_ok=True)
    if track:
        added = {str(p): hashlib.sha256(data).hexdigest() for p, data in
                 [(key, signing_key), (source, entry.encode())] if not p.exists()}
        track("apt_files", added)
    if key.exists() and key.read_bytes() != signing_key:
        raise ValueError("existing signing key differs from the DevLab key")
    atomic(key, signing_key.decode("ascii"), mode=0o644)
    atomic(source, entry, mode=0o644)
    apt = ["env", "DEBIAN_FRONTEND=noninteractive", "apt-get", "-o", "DPkg::Lock::Timeout=120"]
    run(*apt, "update", timeout=600)
    # Ubuntu Pro can give its older build a higher priority than Zabbly.
    for line in run("apt-cache", "madison", "incus").splitlines():
        fields = [field.strip() for field in line.split("|")]
        if len(fields) == 3 and fields[2].split()[:2] == [repo, "noble/main"]:
            version = fields[1]
            if track:
                plan = run(*apt, "--simulate", "--no-remove", "install", f"incus={version}", f"incus-client={version}")
                # APT prints the previous version in brackets for upgrades.
                track("packages", [row.split()[1] for row in plan.splitlines()
                                   if row.startswith("Inst ") and row.split()[2].startswith("(")])
            run(*apt, "--yes", "--no-remove", "install", f"incus={version}",
                f"incus-client={version}", timeout=900)
            return
    raise ValueError("signed Zabbly package index has no ARM64 Incus candidate")


def bootstrap_incus(pool, track=None):
    if not shutil.which("incus"):
        check_host_platform()
        check_host_network(False)
        install_incus(track)
    cli("admin", "waitready", "--timeout=60", timeout=70)
    capabilities()
    pools = cli("storage", "list", "-c", "n", "--format=csv").splitlines()
    if pool in pools:
        return
    if pool != "default":
        raise ValueError("configured Incus storage pool is missing: " + pool)
    check_host_network(False)
    if track:
        track("pool", pool)
    cli("storage", "create", pool, "dir")


def purge_bootstrap(path):
    if not path.is_file():
        return
    receipt = json.loads(path.read_bytes())
    if receipt["host_id"] != MACHINE_ID.read_text().strip():
        raise ValueError("foreign Incus bootstrap receipt")
    packages = receipt.get("packages", [])
    if shutil.which("incus") and (packages or receipt.get("pool")):
        pools = json.loads(cli("storage", "list", "--format=json"))
        selected = next((p for p in pools if p["name"] == receipt.get("pool")), None)
        if selected:
            if selected["driver"] != "dir" or selected["used_by"]:
                raise ValueError("bootstrapped Incus storage pool is still in use")
            cli("storage", "delete", selected["name"])
        if packages:
            if (json.loads(cli("image", "list", "--format=json"))
                    or json.loads(run("incus", "list", "--all-projects", "--format=json"))
                    or any(p["name"] != "default" for p in json.loads(cli("project", "list", "--format=json")))
                    or cli("storage", "list", "-c", "n", "--format=csv")
                    or any(n["managed"]
                        for n in json.loads(cli("network", "list", "--format=json")))):
                raise ValueError("other Incus resources depend on bootstrapped packages")
    if packages:
        apt = ["env", "DEBIAN_FRONTEND=noninteractive", "apt-get", "-o", "DPkg::Lock::Timeout=120"]
        planned = run(*apt, "--simulate", "purge", *packages)
        removals = {line.split()[1] for line in planned.splitlines() if line.startswith(("Purg ", "Remv "))}
        if removals - set(packages):
            raise ValueError("another package depends on the DevLab host prerequisites")
        if removals:
            run(*apt, "--yes", "purge", *sorted(removals), timeout=900)
    for name, checksum in receipt.get("apt_files", {}).items():
        target = Path(name)
        if target.exists():
            if target.is_symlink() or hashlib.sha256(target.read_bytes()).hexdigest() != checksum:
                raise ValueError("bootstrap APT configuration changed")
            target.unlink()


def capabilities():
    boot = json.loads(cli("query", "/1.0/metadata/configuration"))["configs"][
        "instance"
    ]["boot"]["keys"]
    missing = POLICY.keys() - {key for item in boot for key in item}
    if missing:
        raise ValueError(
            "Incus lacks mandatory instance option(s): " + ", ".join(sorted(missing))
        )
    check_host_platform()


def check_host_platform():
    if (
        platform.machine() not in ("aarch64", "arm64")
        or not Path("/sys/fs/cgroup/cgroup.controllers").exists()
    ):
        raise ValueError("management node requires ARM64 and unified cgroups")


def preflight(own_running):
    capabilities()
    check_host_network(own_running)


def check_host_network(own_running):
    if any(
        Path(p).exists()
        for p in (
            "/snap/microk8s/current",
            "/var/snap/microk8s/current",
            "/etc/kubernetes/manifests/kube-apiserver.yaml",
        )
    ):
        raise ValueError(
            "existing host Kubernetes installation conflicts with shared networking"
        )
    if own_running:
        return
    ports = {16443, 10250, 10255, 10256, 10257, 10259, 19001, 25000, 12379, 4789, 179}
    for row in run("ss", "-Hlnut").splitlines():
        local = row.split()[4]
        if (
            local.rsplit(":", 1)[-1].isdigit()
            and int(local.rsplit(":", 1)[-1]) in ports
        ):
            raise ValueError(
                "existing listener conflicts with management node: " + local
            )
    links = json.loads(run("ip", "-j", "link"))
    if any(
        n["ifname"].startswith(
            ("cali", "cni0", "vxlan.calico", "flannel.", "kube-ipvs", "tunl0")
        )
        for n in links
    ):
        raise ValueError("existing CNI interface in shared network namespace")
    networks = [ipaddress.ip_network(c) for c in ("10.1.0.0/16", "10.152.183.0/24")]
    for r in json.loads(run("ip", "-4", "-j", "route", "show", "table", "all")):
        if r.get("dst", "default") != "default" and any(
            ipaddress.ip_network(r["dst"], strict=False).overlaps(n) for n in networks
        ):
            raise ValueError("host route overlaps MicroK8s addressing: " + r["dst"])
    # Hosts can retain rules in the legacy backend after switching to nftables.
    for tool in ("iptables-save", "ip6tables-save", "iptables-legacy-save", "ip6tables-legacy-save",
                 "iptables-nft-save", "ip6tables-nft-save"):
        if shutil.which(tool) and any(line.startswith((":KUBE-", ":cali-"))
                                      for line in run(tool).splitlines()):
            raise ValueError("existing Kubernetes firewall state on host: " + tool)


def inventory(cfg):
    nodes = {i["name"]: i for i in json.loads(cli("list", "--format=json"))}
    volumes = {
        v["name"]: v
        for v in json.loads(
            cli("storage", "volume", "list", cfg["pool"], "--format=json")
        )
        if v["type"] == "custom"
    }
    return nodes.get(NAME), volumes


def assert_owned(record, instance, volumes):
    for obj in [instance, *(volumes.get(n) for n in record["volumes"])]:
        if obj and obj["config"].get(OWNER) != record["token"]:
            raise ValueError("foreign management object: " + obj["name"])
    if (
        instance
        and record.get("instance_id")
        and instance["config"].get("volatile.uuid") != record["instance_id"]
    ):
        raise ValueError("management instance UUID changed")


def validate_runtime():
    if node("readlink", "/proc/1/ns/net") != os.readlink("/proc/1/ns/net"):
        raise ValueError("management instance did not join the Spark network namespace")
    for kind in ("pid", "mnt"):
        if node("readlink", "/proc/1/ns/" + kind) == os.readlink("/proc/1/ns/" + kind):
            raise ValueError(
                "management instance shares the host " + kind + " namespace"
            )
    if node("cat", "/proc/1/comm") != "systemd":
        raise ValueError("management instance PID 1 must be systemd")
    node("test", "-w", "/sys/fs/cgroup/cgroup.subtree_control")


def pin_api_addresses():
    # Freeze only MicroK8s' dynamic #MOREIPS expansion. Changes to a virtual
    # rack must not regenerate the serving certificate and evict every pod.
    # Keep the certificate watcher, CA checks and operator-supplied SANs.
    node("python3", "-c", PIN_API_ADDRESSES)


PIN_API_ADDRESSES = r"""
import os
from pathlib import Path
import re
import tempfile
import time

certs = Path("/var/snap/microk8s/current/certs")
template = certs / "csr.conf.template"
original = template.read_bytes()
marker = b"#MOREIPS"
if marker not in original:
    raise SystemExit(0)
if original.count(marker) != 1 or marker not in original.splitlines():
    raise ValueError("unexpected MicroK8s CSR template marker")
before, after = original.split(marker)
for attempt in range(20):
    active = (certs / "csr.conf").read_bytes()
    rendered = (certs / "csr.conf.rendered").read_bytes()
    if (active == rendered and active.startswith(before) and active.endswith(after)
            and re.fullmatch(rb"(?:IP[.][0-9]+ = [a-fA-F0-9:.]+(?:\n|$))+", active[len(before):len(active)-len(after) if after else None])):
        break
    time.sleep(1)
else:
    raise ValueError("MicroK8s has not converged on its published certificate addresses")
backup = certs / "csr.conf.template.before-devlab"
if not backup.exists():
    with backup.open("xb") as f:
        f.write(original)
elif backup.read_bytes() != original:
    raise ValueError("original MicroK8s CSR template differs from backup")
with tempfile.NamedTemporaryFile(dir=certs, delete=False) as f:
    try:
        f.write(active)
        f.flush()
        os.fchmod(f.fileno(), template.stat().st_mode & 0o777)
        os.fchown(f.fileno(), template.stat().st_uid, template.stat().st_gid)
        if template.read_bytes() != original:
            raise ValueError("MicroK8s CSR template changed concurrently")
        os.replace(f.name, template)
    finally:
        Path(f.name).unlink(missing_ok=True)
"""


def publish_tools(folder):
    # The registry and Helm chart files belong to Spark. Only node subcommands
    # enter the instance. Commands spawned by upstream installers inherit PATH.
    tools = folder / "bin"
    tools.mkdir(mode=0o755, exist_ok=True)
    for tool, source in {"kubectl": "kubectl", "helm": "bin/helm"}.items():
        with tempfile.NamedTemporaryFile(dir=tools, delete=False) as f:
            try:
                subprocess.run(
                    [
                        *INCUS,
                        "exec",
                        NAME,
                        "--mode",
                        "non-interactive",
                        "--",
                        "cat",
                        "/snap/microk8s/current/" + source,
                    ],
                    stdout=f,
                    check=True,
                    timeout=90,
                )
                os.fchmod(f.fileno(), 0o755)
                os.replace(f.name, tools / tool)
            finally:
                Path(f.name).unlink(missing_ok=True)
    # Absolute paths also work in long-lived port-forward and proxy supervisors.
    atomic(
        tools / "microk8s",
        """#!/bin/sh
set -eu
case "$1" in
kubectl) shift; exec "$(dirname "$0")/kubectl" --kubeconfig "$(dirname "$0")/../kubeconfig" "$@" ;;
helm3) shift; exec "$(dirname "$0")/helm" --kubeconfig "$(dirname "$0")/../kubeconfig" "$@" ;;
status|inspect|version) exec sudo -n incus --project default exec --disable-stdin dsx-management -- /snap/bin/microk8s "$@" ;;
enable|disable|ctr) exec sudo -n incus --project default exec dsx-management -- /snap/bin/microk8s "$@" ;;
*) echo "Unsupported management-node operation" >&2; exit 2 ;;
esac
""",
        mode=0o755,
    )


def lifecycle(action, cfg):
    bootstrap = action == "bootstrap"
    if bootstrap:
        action = "preflight"
    files = cfg.pop("files", {})
    bf_image = cfg.pop("bluefield_image", "")
    bf_subnet = cfg.pop("bluefield_subnet", "")
    ethernet_subnet = cfg.pop("ethernet_subnet", "") or bf_subnet
    if action == "configure":
        config_id = str(uuid.UUID(cfg["id"]))
        with (ROOT / config_id / "state.json").open() as src:
            recorded = json.load(src)
        instance, volumes = inventory(cfg)
        if (
            not instance
            or any(recorded[k] != cfg[k] for k in ("id", "pool"))
            or recorded["phase"] not in ("ready", "creating", "retained")
        ):
            raise ValueError(
                "management node ownership changed before cluster configuration"
            )
        assert_owned(recorded, instance, volumes)
        if any(name not in volumes for name in recorded["volumes"]):
            raise ValueError("management state volume missing")
        validate_runtime()
        subprocess.run(
            [
                *INCUS,
                "exec",
                NAME,
                "--mode",
                "non-interactive",
                "--",
                "env",
                "HOME=/root",
                "USER=root",
                "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:/snap/bin",
                "bash",
                "-se",
            ],
            stdin=sys.stdin,
            check=True,
            timeout=7200,
        )
        return None
    deploy_id = str(uuid.UUID(cfg["id"]))
    folder = ROOT / deploy_id
    recordfile = folder / "state.json"
    kubeconfig = folder / "kubeconfig"
    record = json.loads(recordfile.read_text()) if recordfile.exists() else {}
    fabric = record.get("controller_fabric", {})
    if ethernet_subnet or bf_image:
        subnet = ethernet_subnet or "198.19.65.0/28"
        if fabric and fabric["subnet"] != subnet:
            raise ValueError("controller fabric differs from recorded subnet")
        fabric = {**fabric, "subnet": subnet}
    active = ROOT / "active"
    if (action in ("inspect", "application-state", "delete", "purge") and
            not folder.exists() and not active.exists()):
        # A repeat teardown has no ownership record. Inspect only, including
        # every pool since the original deployment may have removed its pool.
        if shutil.which("incus"):
            if any(i["name"] == NAME for i in json.loads(cli("list", "--format=json"))):
                raise ValueError("unowned management instance")
            names = {NAME + "-" + deploy_id, NAME + "-" + deploy_id + "-pvc"}
            for pool in cli("storage", "list", "-c", "n", "--format=csv").splitlines():
                volumes = json.loads(cli("storage", "volume", "list", pool, "--format=json"))
                if any(v["type"] == "custom" and v["name"] in names for v in volumes):
                    raise ValueError("unowned management state volume")
        elif any(Path(path).exists() for path in ("/var/lib/incus/database", "/var/lib/incus/unix.socket")):
            raise ValueError("cannot verify management absence without the Incus client")
        return {"id": deploy_id, "phase": "removed", "remote_config": str(kubeconfig)}
    if action == "application-state":
        if (
            not record
            or str(kubeconfig) != record.get("remote_config")
            or record.get("id") != deploy_id
        ):
            raise ValueError("no matching durable management identity")
        # Standalone application cleanup receives only the selected kubeconfig path.
        # Inspect the recorded pool, instance, and volumes under the same host lock.
        cfg = {
            k: record[k]
            for k in ("id", "pool", "image", "build", "registry_hosts")
            if k in record
        }
    volume = NAME + "-" + deploy_id
    mounts = {
        volume: "/var/snap/microk8s",
        volume + "-pvc": "/opt/local-path-provisioner",
    }
    requested_image = cfg["image"]
    build_key = (
        hashlib.sha256(
            json.dumps([cfg.get("build"), files], sort_keys=True).encode()
        ).hexdigest()
        if files
        else ""
    )
    if cfg.get("build") and record:
        cfg["image"] = record["image"]
    identity = {
        **cfg,
        "build_key": build_key,
        "host_id": MACHINE_ID.read_text().strip(),
        "project": "default",
        "instance": NAME,
        "volume": volume,
        "volumes": mounts,
        "mode": "devlab",
        "remote_config": str(kubeconfig),
    }
    if record and action not in ("preflight", "prepare"):
        # A newer runner can clean the deployment that owns the recorded input pins.
        identity["build_key"] = record.get("build_key", "")
    if record and any(record.get(k) != v for k, v in identity.items()):
        raise ValueError("configuration differs from recorded management identity")
    if active.exists() and active.read_text().strip() != deploy_id:
        raise ValueError("a different management deployment owns this Spark")
    bootstrap_file = folder / "bootstrap.json"
    def track_bootstrap(key, value):
        ROOT.mkdir(mode=0o711, exist_ok=True)
        folder.mkdir(mode=0o711, exist_ok=True)
        receipt = json.loads(bootstrap_file.read_bytes()) if bootstrap_file.exists() else {"host_id": MACHINE_ID.read_text().strip()}
        if key not in receipt:
            receipt[key] = value
            atomic(bootstrap_file, json.dumps(receipt))
    def finish_purge():
        if active.exists():
            raise ValueError("management deployment still active")
        purge_bootstrap(bootstrap_file)
        # Keep the evidence needed for another attempt until all host operations finish.
        for entry in folder.iterdir():
            if entry.name != "state.json":
                if entry.is_dir() and not entry.is_symlink():
                    shutil.rmtree(entry)
                else:
                    entry.unlink()
        recordfile.unlink()
        folder.rmdir()
        if not any(ROOT.iterdir()):
            ROOT.rmdir()
        return record_result({**record, "phase": "removed"})
    if bootstrap and not record:
        bootstrap_incus(cfg["pool"], track_bootstrap)
    if action == "purge" and not record and not folder.exists() and not active.exists() and not shutil.which("incus"):
        return {"id": deploy_id, "phase": "removed"}
    if action == "purge" and record.get("phase") == "purging":
        return finish_purge()
    if (action == "purge" and record.get("phase") == "removed" and
            cfg["pool"] not in cli("storage", "list", "-c", "n", "--format=csv").splitlines()):
        nodes = json.loads(cli("list", "--format=json"))
        inst, vols = next((n for n in nodes if n["name"] == NAME), None), {}
    else:
        inst, vols = inventory(cfg)
    if record:
        assert_owned(record, inst, vols)
    elif inst or mounts.keys() & vols.keys():
        raise ValueError("unowned management instance or state volume")
    built_image = False
    if action in ("preflight", "prepare"):
        preflight(bool(inst and inst["status"] == "Running"))
        if requested_image or record:
            image = json.loads(cli("query", "/1.0/images/" + cfg["image"]))
            if (
                image["architecture"] != "aarch64"
                or image["properties"].get("dsx.management.schema") != "1"
            ):
                raise ValueError("expected a pinned ARM64 DSX management system image")
        else:
            run("docker", "info", "--format", "{{.ServerVersion}}")
            alias = "dsx-mgmt-" + base64.b32encode(bytes.fromhex(build_key)).decode().rstrip("=").lower()
            legacy_alias = "dsx-management-" + build_key
            images = json.loads(cli("image", "list", "--format=json"))
            match = [
                im for im in images if any(a["name"] in (alias, legacy_alias) for a in im["aliases"])
            ]
            if not match and action == "prepare":
                with tempfile.TemporaryDirectory() as tmp:
                    for name, content in files.items():
                        (Path(tmp) / name).write_text(content)
                    subprocess.run(
                        ["bash", str(Path(tmp) / "build.sh")],
                        env={**os.environ, **cfg["build"], "DSX_BUILD_ALIAS": alias},
                        stdout=sys.stderr,
                        check=True,
                        timeout=3600,
                    )
                built_image = True
                match = [
                    json.loads(
                        cli(
                            "query",
                            "/1.0/images/"
                            + json.loads(cli("query", "/1.0/images/aliases/" + alias))[
                                "target"
                            ],
                        )
                    )
                ]
            if match:
                (im,) = match
                if (
                    im["properties"].get("dsx.management.build") not in (alias, legacy_alias)
                    or im["architecture"] != "aarch64"
                    or im["properties"].get("dsx.management.schema") != "1"
                ):
                    raise ValueError("foreign image at management build alias")
                identity["image"] = cfg["image"] = im["fingerprint"]
    elif action == "purge":
        if not record and not folder.exists() and not active.exists():
            return {"id": deploy_id, "phase": "removed"}
        if not record or record.get("phase") != "removed" or active.exists() or inst or mounts.keys() & vols.keys():
            raise ValueError("full cleanup requires a removed management deployment")
        if record.get("built_image"):
            images = json.loads(cli("image", "list", record["image"], "--format=json"))
            if images:
                image, = images
                if (image["fingerprint"] != record["image"] or image.get("used_by")
                        or any(a["name"] != image["properties"].get("dsx.management.build") for a in image["aliases"])
                        or any(i["config"].get("volatile.base_image") == record["image"]
                               for i in json.loads(run("incus", "list", "--all-projects", "--format=json")))):
                    raise ValueError("management image is still referenced")
                cli("image", "delete", record["image"])
        record["phase"] = "purging"
        atomic(recordfile, json.dumps(record))
        return finish_purge()
    elif not record:
        raise ValueError("management ownership record missing")
    if fabric and action in ("prepare", "preflight", "attach-ethernet"):
        import ethernet
        ethernet.reconcile(record.get("token"), cfg["pool"], fabric.get("image"), fabric["subnet"], "preflight")
    if action == "preflight":
        return identity

    def save():
        atomic(recordfile, json.dumps(record, indent=2))

    def prepare_fabric():
        if fabric:
            import ethernet
            record["controller_fabric"] = fabric
            save()
            ethernet.reconcile(record["token"], cfg["pool"], fabric.get("image"), fabric["subnet"], "prepare")

    if action == "attach-ethernet":
        if not fabric or record["phase"] != "ready" or not inst or inst["status"] != "Running":
            raise ValueError("a running, published controller is required for live fabric attachment")
        validate_runtime()
        pin_api_addresses()
        prepare_fabric()
    elif action == "prepare":
        if not record:
            ROOT.mkdir(mode=0o711, exist_ok=True)
            folder.mkdir(mode=0o711, exist_ok=True)
            record = {
                **identity,
                "host": socket.gethostname(),
                "token": secrets.token_hex(24),
                "built_image": built_image,
                "phase": "creating",
            }
            atomic(folder / "before.json", json.dumps(snapshot()))
            save()
        atomic(active, deploy_id)
        if record["phase"] in ("removing", "retained"):
            # A retained volume can contain live databases and cluster credentials.
            # Reuse an intact node on warm deploy; never initialize a detached volume.
            raise ValueError("management teardown incomplete")
        if record["phase"] == "removed":
            atomic(folder / "before.json", json.dumps(snapshot()))
            record.update(phase="creating", instance_id="", cluster_uid="", endpoint="")
            save()
        if not inst and record.get("instance_id"):
            raise ValueError(
                "recorded instance is missing; explicit teardown is required"
            )
        if fabric and inst and inst["status"] == "Running" and record["phase"] == "ready":
            pin_api_addresses()
        prepare_fabric()
        required_modules = ("br_netfilter", "squashfs", "overlay")
        for module in required_modules:
            run("modprobe", module)
        for name in mounts:
            if name not in vols:
                if record.get("cluster_uid"):
                    raise ValueError("cluster state volume is missing")
                cli(
                    "storage",
                    "volume",
                    "create",
                    cfg["pool"],
                    name,
                    OWNER + "=" + record["token"],
                )
        if not inst:
            cli(
                "init",
                cfg["image"],
                NAME,
                "--no-profiles",
                "--storage",
                cfg["pool"],
                "-c",
                OWNER + "=" + record["token"],
                "-c",
                "security.privileged=true",
                "-c",
                "security.nesting=true",
                "-c",
                "raw.lxc=" + RAW,
                "-c",
                "boot.autostart=true",
                "-c",
                "boot.autorestart=true",
            )
            inst, _ = inventory(cfg)
        if (
            inst["config"].get("volatile.base_image") != cfg["image"]
            or inst["config"].get("raw.lxc") != RAW
        ):
            raise ValueError("unexpected management image or namespace configuration")
        record["instance_id"] = inst["config"]["volatile.uuid"]
        save()
        # Incus also needs to load these when autostart follows a host reboot.
        configured = inst.get("expanded_config", inst["config"]).get("linux.kernel_modules", "")
        modules = [name.strip() for name in configured.split(",") if name.strip()]
        missing = [name for name in required_modules if name not in modules]
        if missing:
            cli("config", "set", NAME, "linux.kernel_modules", ",".join(modules + missing))
        for key, value in POLICY.items():
            if inst["config"].get(key) != value:
                cli("config", "set", NAME, key, value)
        if (
            inst["config"].get("security.privileged") != "true"
            or inst["config"].get("security.nesting") != "true"
        ):
            raise ValueError("management instance namespace configuration drifted")
        for i, (name, mount) in enumerate(mounts.items()):
            key = "management-state-" + str(i)
            device = inst["devices"].get(key)
            if not device:
                cli(
                    "config",
                    "device",
                    "add",
                    NAME,
                    key,
                    "disk",
                    "pool=" + cfg["pool"],
                    "source=" + name,
                    "path=" + mount,
                )
            elif (device.get("source"), device.get("pool"), device.get("path")) != (
                name,
                cfg["pool"],
                mount,
            ):
                raise ValueError("unexpected management volume attachment")
        kmsg = {"type": "unix-char", "source": "/dev/kmsg", "path": "/dev/kmsg"}
        if "management-kmsg" not in inst["devices"]:
            cli(
                "config",
                "device",
                "add",
                NAME,
                "management-kmsg",
                kmsg["type"],
                "source=/dev/kmsg",
                "path=/dev/kmsg",
            )
        elif any(
            inst["devices"]["management-kmsg"].get(k) != v for k, v in kmsg.items()
        ):
            raise ValueError("unexpected kernel log device on the management instance")
        if inst["status"] != "Running":
            cli("start", NAME)
        validate_runtime()
        # The instance shares the host's network, including its loopback registry.
        # Docker export omits /etc/hosts. Supply the host's static mappings and
        # give container-local sudo a name it can resolve without a DNS lookup.
        files = [
            ("/etc/hosts", "127.0.1.1 " + NAME + "\n" + Path("/etc/hosts").read_text()),
            ("/etc/resolv.conf", Path("/etc/resolv.conf").read_text()),
            *kernel_metadata(platform.release()),
        ]
        for path, data in files:
            run(
                *INCUS, "exec", NAME, "--mode", "non-interactive", "--",
                "sh", "-ec",
                'mkdir -p "$(dirname "$1")"; f=$(mktemp "$1.XXXXXX"); '
                'trap \'rm -f "$f"\' EXIT; cat > "$f"; chmod 0644 "$f"; mv -f "$f" "$1"',
                "sh", path, data=data,
            )
        node("timeout", "600", "/usr/local/sbin/dsx-management-first-boot", timeout=630)
        # A freshly installed MicroK8s omits the authenticator used by DPF's
        # per-device bootstrap tokens. Set it before any DPU requests its CSR,
        # including when the management image was retained from an earlier run.
        node(
            "sh", "-ec",
            """args=/var/snap/microk8s/current/args/kube-apiserver
flag=--enable-bootstrap-token-auth=true
setting=$(grep -E '^[[:space:]]*--enable-bootstrap-token-auth([=[:space:]]|$)' "$args" || test "$?" = 1)
case "$setting" in
    "$flag") ;;
    '') printf '\\n%s\\n' "$flag" >> "$args"
        systemctl restart snap.microk8s.daemon-kubelite.service ;;
    *) echo "Conflicting MicroK8s bootstrap-token authentication setting" >&2; exit 1 ;;
esac
/snap/bin/microk8s status --wait-ready >/dev/null""",
            timeout=630,
        )
        # In the shared network namespace Calico can mistake the host's XDP
        # programs for its own. Keep the default iptables datapath.
        node(
            "/snap/bin/microk8s", "kubectl", "-n", "kube-system", "set", "env",
            "daemonset/calico-node", "--containers=calico-node", "FELIX_XDPENABLED=false",
        )
        node(
            "/snap/bin/microk8s", "kubectl", "-n", "kube-system", "rollout", "status",
            "daemonset/calico-node", "--timeout=180s", timeout=200,
        )
        registry = cfg.get("registry_hosts")
        if registry:
            from stat import S_ISDIR, S_ISREG

            source = Path(registry)
            # Limit imported data to private, explicitly selected registry files.
            for path in [source, *source.rglob("*")]:
                st = path.lstat()
                if (
                    st.st_uid != 0
                    or st.st_mode & 0o022
                    or not (S_ISDIR(st.st_mode) or S_ISREG(st.st_mode))
                ):
                    raise ValueError("insecure registry material")
            changed = False
            for path in sorted(source.rglob("*")):
                if path.is_file():
                    dest = "/var/snap/microk8s/current/args/certs.d/" + str(
                        path.relative_to(source)
                    )
                    expected = hashlib.sha256(path.read_bytes()).hexdigest()
                    actual = subprocess.run(
                        [*INCUS, "exec", NAME, "--", "sha256sum", dest],
                        text=True,
                        capture_output=True,
                        timeout=20,
                    )
                    if actual.returncode or actual.stdout.split()[0] != expected:
                        cli(
                            "file",
                            "push",
                            str(path),
                            NAME + dest,
                            "-p",
                            "--mode",
                            "0600",
                        )
                        changed = True
            if changed:
                node("systemctl", "restart", "snap.microk8s.daemon-containerd.service")
    elif action in ("inspect", "application-state"):
        if not inst and record["phase"] not in ("removed", "retained"):
            if record["phase"] not in ("removing", "creating") or (
                record["phase"] == "creating" and record.get("instance_id")
            ):
                raise ValueError("management instance disappeared before cleanup")
        if record["phase"] == "removed" and (inst or mounts.keys() & vols.keys()):
            raise ValueError("management resources still exist after recorded removal")
        if record["phase"] == "retained" and inst:
            raise ValueError("management instance present after retention")
        if action == "application-state" and record["phase"] == "ready":
            return lifecycle("verify", cfg)
    elif action in ("verify", "publish"):
        if not inst or inst["status"] != "Running":
            raise ValueError("recorded management instance is absent or stopped")
        validate_runtime()
        uid = node(
            "/snap/bin/microk8s",
            "kubectl",
            "--request-timeout=20s",
            "get",
            "ns",
            "kube-system",
            "-o",
            "jsonpath={.metadata.uid}",
        )
        if record.get("cluster_uid", uid) not in ("", uid) or not uid:
            raise ValueError("management cluster identity mismatch")
        if action == "publish":
            data = node("/snap/bin/microk8s", "config")
            publish_tools(folder)
            atomic(kubeconfig, data + "\n", int(os.environ["SUDO_UID"]), 0o400)
        elif not record.get("cluster_uid") or not kubeconfig.is_file():
            raise ValueError("management credentials were never published")
        kubectl = [
            "sudo",
            "-n",
            "-u",
            "#" + os.environ["SUDO_UID"],
            str(folder / "bin/kubectl"),
            "--kubeconfig",
            str(kubeconfig),
        ]
        observed = run(
            *kubectl, "--request-timeout=15s",
            "get",
            "ns",
            "kube-system",
            "-o",
            "jsonpath={.metadata.uid}",
        )
        if observed != uid:
            raise ValueError("exported kubeconfig selects a different cluster")
        if action == "publish":
            endpoint = run(*kubectl, "config", "view", "--minify",
                           "-o", "jsonpath={.clusters[0].cluster.server}")
            record.update(cluster_uid=uid, endpoint=endpoint, phase="ready")
            save()
            if fabric:
                pin_api_addresses()
    elif action in ("retain", "delete"):
        if (
            record["phase"] == "removing"
            and record.get("removal_policy", action) != action
        ):
            raise ValueError(
                "resume the interrupted removal with its original storage policy"
            )
        record["removal_policy"] = action
        if (
            record["phase"] == "removed"
            and not inst
            and not mounts.keys() & vols.keys()
        ):
            # Recover a process exit between saving the state and releasing ownership.
            active.unlink(missing_ok=True)
            return record_result(record)
        record["phase"] = "removing"
        save()
        if record.get("controller_fabric"):
            import ethernet
            ethernet.reconcile(record["token"], cfg["pool"], fabric.get("image"), fabric["subnet"], "delete")
        removal = folder / "network-removal.json"
        retiring = retire_instance(inst, record, action, removal)
        if retiring is not None:
            clear_cluster_network(retiring, json.loads((folder / "before.json").read_bytes()))
            removal.unlink()
        if action == "delete":
            for name in mounts:
                if name in vols:
                    cli("storage", "volume", "delete", cfg["pool"], name)
            record.update(phase="removed", instance_id="", cluster_uid="")
            record.pop("controller_fabric", None)
        else:
            record["phase"] = "retained"
        kubeconfig.unlink(missing_ok=True)
        save()
        atomic(folder / "after.json", json.dumps(snapshot()))
        if action == "delete":
            active.unlink(missing_ok=True)
    else:
        raise ValueError("unknown lifecycle operation")
    return record_result(record)


def record_result(record):
    return {k: v for k, v in record.items() if k not in ("token", "volumes")}


if __name__ == "__main__":
    # A directory FD provides a process-wide host lock without creating a lock on preflight.
    fd = os.open("/run", os.O_RDONLY)
    deadline = time.monotonic() + 60
    while True:
        try:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
            break
        except BlockingIOError:
            if time.monotonic() >= deadline:
                raise TimeoutError(
                    "another management lifecycle operation holds the host lock"
                )
            time.sleep(1)
    try:
        result = lifecycle(sys.argv[1], json.loads(base64.b64decode(sys.argv[2])))
    except (ValueError, OSError, subprocess.SubprocessError) as err:
        # Never include command arguments or subprocess output in runner reports.
        message = str(err) if type(err) is ValueError else type(err).__name__
        print("DSX_MANAGEMENT_ERROR=" + message.splitlines()[0], file=sys.stderr)
        sys.exit(1)
    if result is not None:
        print("DSX_MANAGEMENT_RESULT=" + json.dumps(result))
