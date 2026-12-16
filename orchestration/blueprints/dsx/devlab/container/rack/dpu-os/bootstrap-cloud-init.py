#!/usr/bin/python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Run the stock late DPF NoCloud seed in a dedicated Incus DPU OS."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import signal
import stat
import subprocess
import sys
import tempfile
import time
from uuid import UUID


STATE = Path("/var/lib/devlab/dpf-bootstrap")
CLOUD = Path("/var/lib/cloud")
SEED = CLOUD / "seed/nocloud-net"
AGENT = Path("/var/lib/dpf/dpuagent")
CONF = Path("/opt/dpf/dpuagent.conf")
UNIT = "dpu-agent.service"
APT_HOOK = Path("/etc/apt/apt.conf.d/95devlab-dpf-package")


def write(path, data):
    path.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.NamedTemporaryFile(dir=path.parent, mode="w", delete=False) as output:
        output.write(data)
    os.replace(output.name, path)


def read_json(path):
    return json.loads(path.read_text()) if path.exists() else None


def digest(path):
    with path.open("rb") as data:
        return hashlib.file_digest(data, "sha256").hexdigest()


def run(*args):
    with subprocess.Popen(args, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                          start_new_session=True) as process:
        try:
            output, _ = process.communicate(timeout=720)
        except subprocess.TimeoutExpired:
            os.killpg(process.pid, signal.SIGKILL)
            process.communicate()
            raise RuntimeError(f"{' '.join(args[:2])} timed out") from None
        if process.returncode:
            raise RuntimeError(f"{' '.join(args[:2])} exited with status {process.returncode}")
        return output


def verify_apt():
    expected = read_json(STATE / "expected.json")
    if not expected:
        raise ValueError("missing DPF package binding")
    for line in sys.stdin:
        path = Path(line.rstrip("\n"))
        if not path.name.startswith("dpu-agent_"):
            continue
        if digest(path) != expected["digest"]:
            raise ValueError("DPF package archive digest differs from the selected registry")
        fields = run("dpkg-deb", "--showformat=${Package} ${Version} ${Architecture}", "--show", str(path))
        if fields.decode().strip() != f"dpu-agent {expected['version']} arm64":
            raise ValueError("unexpected DPF package archive identity")
        write(STATE / "package.json", json.dumps(expected))


def installed(expected):
    result = subprocess.run(("dpkg-query", "-W", "-f=${Status}|${Version}|${Architecture}", "dpu-agent"),
                            capture_output=True, text=True)
    return result.stdout == f"install ok installed|{expected['version']}|arm64"


def package_ok(expected):
    return (installed(expected) and read_json(STATE / "package.json") == expected
            and not run("dpkg", "--verify", "dpu-agent").strip())


def check_configuration(payload):
    for filename, mode in payload["modes"].items():
        path = Path(filename)
        status = path.stat()
        if (path.resolve() != path or not stat.S_ISREG(status.st_mode)
                or status.st_uid != 0 or stat.S_IMODE(status.st_mode) != int(mode, 8)):
            raise ValueError(f"unexpected DPF file ownership or permissions: {filename}")
    if "--dpu-uid=" + payload["uid"] not in CONF.read_text().splitlines():
        raise ValueError("installed DPF agent configuration has a different UID")


def bootstrap(payload):
    uid = str(UUID(payload["uid"]))
    expected = {key: payload[key] for key in ("version", "digest")}
    identity = {"uid": uid, "payload": hashlib.sha256((payload["network"] + payload["cloud"]).encode()).hexdigest(),
                "package": expected}
    completed = STATE / "completed.json"
    if read_json(completed) == identity and package_ok(expected):
        check_configuration(payload)
        run("systemctl", "start", UNIT)
        return "already applied"

    # The image reserves cloud-init for the DPF payload. Clear only its
    # instance state before a fresh or interrupted handoff and keep the seed
    # private along with the userdata copies and generated scripts.
    STATE.mkdir(mode=0o700, parents=True, exist_ok=True)
    CLOUD.mkdir(mode=0o700, parents=True, exist_ok=True)
    CLOUD.chmod(0o700)
    # After a fresh DPF handoff, Devlab must bind the tenant Node before
    # kubelet can register it with the previous device's saved configuration.
    if run("systemctl", "show", "--property=LoadState", "--value", "kubelet.service").strip() == b"loaded":
        run("systemctl", "disable", "--now", "kubelet.service")
    if run("systemctl", "show", "--property=LoadState", "--value", UNIT).strip() == b"loaded":
        run("systemctl", "stop", UNIT)
    previous_uid = next((line.split("=", 1)[1] for line in CONF.read_text().splitlines()
                         if line.startswith("--dpu-uid=")), None) if CONF.exists() else None
    if previous_uid != uid:
        # kubeadm reuses a rotated client certificate if it survives a reimage.
        # A new DPU must authenticate its own join even with the same hostname.
        if Path("/usr/share/devlab/stock-kubeadm").is_file():
            for certificate in Path("/var/lib/kubelet/pki").glob("kubelet-client-*.pem"):
                certificate.unlink()
        (AGENT / "kubeconfig").unlink(missing_ok=True)
        if (AGENT / "pki").exists():
            shutil.rmtree(AGENT / "pki")
    completed.unlink(missing_ok=True)
    # A package with the same version but different contents needs a real
    # apt installation. Leave healthy verified packages in place on reprovision.
    if installed(expected) and not package_ok(expected):
        run("dpkg", "--remove", "dpu-agent")
    if (CLOUD / "instance").is_symlink() or (CLOUD / "data/status.json").exists():
        run("cloud-init", "clean")
    cache_hit = False
    for archive in Path("/var/cache/apt/archives").glob("dpu-agent_*.deb"):
        if digest(archive) == expected["digest"]:
            cache_hit = True
        else:
            archive.unlink()
    write(Path("/etc/cloud/cloud.cfg.d/dpf.cfg"), payload["network"])
    write(SEED / "meta-data", json.dumps({"instance-id": "devlab-dpf-" + uid}))
    write(SEED / "user-data", payload["cloud"])
    write(STATE / "expected.json", json.dumps(expected))
    write(APT_HOOK, 'DPkg::Pre-Install-Pkgs { "/usr/local/lib/devlab/bootstrap-cloud-init.py verify-apt"; };\n')
    try:
        units = ("cloud-init-local.service", "cloud-init.service", "cloud-config.service", "cloud-final.service")
        run("systemctl", "unmask", *units)
        # On a warm handoff network-online.target is already active. Finish
        # NoCloud discovery before systemd starts the package's config units.
        run("systemctl", "restart", *units[:2])
        run("systemctl", "restart", *units[2:])
        status = read_json(CLOUD / "data/result.json")
        if not status or status["v1"].get("errors") or "DataSourceNoCloud" not in status["v1"].get("datasource", ""):
            raise RuntimeError("DPF cloud-init did not complete")
        if not package_ok(expected):
            raise RuntimeError("DPF installer did not install the verified agent package")
        check_configuration(payload)
        # The stock agent can restart while networking or credentials settle.
        # DPF's startup report gates installation, independently of this receipt.
        run("systemctl", "is-enabled", UNIT)
        # apt leaves an already-installed package in place after a UID change.
        # Start its packaged unit after validating the replacement configuration.
        run("systemctl", "start", UNIT)
        write(completed, json.dumps(identity))
    finally:
        APT_HOOK.unlink(missing_ok=True)
    return "applied (matching archive cache available)" if cache_hit else "applied (no matching archive cache)"


if __name__ == "__main__":
    try:
        if sys.argv[1:] == ["verify-apt"]:
            verify_apt()
        else:
            started = time.monotonic()
            result = bootstrap(json.load(sys.stdin))
            print(f"DPF cloud-init {result} in {time.monotonic() - started:.1f}s", flush=True)
    except (OSError, ValueError, RuntimeError, subprocess.SubprocessError) as error:
        # Never publish output returned by cloud-init or the secret-bearing seed.
        print(f"DPF cloud-init failed: {error}", file=sys.stderr)
        sys.exit(1)
