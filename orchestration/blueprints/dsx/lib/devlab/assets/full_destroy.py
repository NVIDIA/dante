# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Post-infrastructure cleanup, run as the deployment's SSH login."""
import base64
from contextlib import ExitStack
import fcntl
import hashlib
import json
from pathlib import Path
import re
import shlex
import shutil
import subprocess
import sys

ROLES = {"host-bmc", "host-os", "dpu-bmc", "dpu-os", "nvlink-switch-tray", "tenant-os", "power-shelf"}
DPF_FILES = {"argo-cd.yaml", "cluster.yaml", "datastore.yaml", "kamaji.yaml",
             "maintenance-operator.yaml", "node-feature-discovery.yaml", "operator.yaml"}


def checked(path):
    if path.resolve() != path:
        raise ValueError("unexpected symlink in cleanup path " + str(path))
    return path


def run(*cmd):
    return subprocess.check_output(cmd, text=True).strip()


def incus(*cmd):
    return run("sudo", "-n", "incus", "--project", "default", *cmd)


def retire_docker_images(refs):
    if not refs:
        return
    rows = run("docker", "image", "ls", "--digests", "--no-trunc", "--format",
               "{{.ID}} {{.Repository}}@{{.Digest}}").splitlines()
    candidates = {row.split()[0] for row in rows if any(field in refs for field in row.split())}
    if not candidates:
        return
    ids = run("docker", "container", "ls", "--all", "--quiet").splitlines()
    consumers = set(run("docker", "container", "inspect", "--format", "{{.Image}}", *ids).splitlines()) if ids else set()
    inventory = json.loads(run("docker", "image", "inspect", *sorted(candidates)))
    for image in inventory:
        if image["Id"] in consumers:
            continue
        for ref in sorted(set(image.get("RepoDigests") or []) & refs):
            run("docker", "image", "rm", ref)
        if (image["Id"] in refs and not image.get("RepoTags") and
                not (set(image.get("RepoDigests") or []) & refs)):
            run("docker", "image", "rm", image["Id"])


def prune_images(owned, fleet, registries, site_pins=()):
    if any(not isinstance(fp, str) or not re.fullmatch(r"[0-9a-f]{64}", fp) for fp in site_pins):
        raise ValueError("expected full Incus image fingerprints")
    if not shutil.which("incus") and not owned:
        return
    images = {i["fingerprint"]: i for i in json.loads(incus("image", "list", "--format=json"))}
    pins = set(site_pins)
    routers = {fp for fp, image in images.items() if fleet and image["properties"].get("dsx.router-source-fleet") == fleet}
    selected = (owned.keys() | pins | routers) & images.keys()
    for fp, role in owned.items():
        if role not in ROLES or not re.fullmatch("[0-9a-f]{64}", fp):
            raise ValueError("invalid rack import receipt")
        if fp in images and images[fp]["properties"].get("dsx.role") != role:
            raise ValueError("rack import ownership changed: " + fp)
    if selected:
        instances = json.loads(run("sudo", "-n", "incus", "query", "/1.0/instances?all-projects=true&recursion=2"))
        consumers = {entry["config"].get("volatile.base_image")
                     for instance in instances for entry in [instance, *(instance.get("snapshots") or [])]}
        for fp in selected:
            if fp in consumers or images[fp].get("used_by") or (fp not in pins and images[fp]["aliases"]):
                raise ValueError("selected Incus image is still referenced: " + fp)
    # Only local OCI references recorded on these exact role imports qualify.
    refs = {ref for fp in owned.keys() & images.keys() for ref in images[fp]["properties"].values()
            if "@sha256:" in ref and any(ref.startswith(r + "/devlab-") for r in registries)}
    retire_docker_images(refs)
    for fp, role in owned.items():
        if role == "host-os":
            policy = Path("/var/lib/swtpm/devlab/boot/approved", fp)
            present = subprocess.run(["sudo", "-n", "test", "-d", policy])
            if present.returncode not in (0, 1):
                present.check_returncode()
            if present.returncode == 0:
                if run("sudo", "-n", "realpath", policy) != str(policy) or json.loads(
                        run("sudo", "-n", "cat", policy / "reference.json"))["image"] != fp:
                    raise ValueError("unexpected measured launch policy for " + fp)
                run("sudo", "-n", "rm", "-r", "--one-file-system", "--", policy)
    for fp in sorted(selected):
        incus("image", "delete", fp)


def legacy_build_inputs(old, selected):
    """Recover native build inputs from the content keys of selected legacy roles."""
    directories = []
    files = []
    revisions = set()
    for row in selected.values():
        revision = row.get("properties", {}).get("dsx.nico.revision", "")
        if re.fullmatch("[0-9a-f]{40}", revision):
            revisions.add(revision)

    def role_key(repository, revision, parent, recipe):
        inputs = json.dumps([repository, revision, parent, recipe, None]).encode()
        return old / hashlib.sha256(inputs).hexdigest()

    for path in old.glob("scout-*/receipt.json"):
        match = re.fullmatch(r"scout-([0-9a-f]{40})-([0-9a-f]{64})", path.parent.name)
        if not match:
            continue
        revision, recipe = match.groups()
        scout = json.loads(checked(path).read_bytes())
        if scout.get("nicoRevision") != revision or scout.get("role") != "host-os-discovery":
            continue
        revisions.add(revision)
        digest = scout.get("squashfsSHA256", "")
        for role_path, row in selected.items():
            props = row.get("properties", {})
            if (props.get("dsx.role") == "host-os" and props.get("dsx.source.squashfs.sha256") == digest
                    and role_key(row["publishedImage"].split("@")[0], revision, digest, recipe) == role_path):
                directories.append(path.parent)
                break

    for path in old.glob("source-*.json"):
        match = re.fullmatch(r"source-([0-9a-f]{64})\.json", path.name)
        if not match:
            continue
        runtime = json.loads(checked(path).read_bytes())
        if runtime.get("source") != match[1] or not re.fullmatch(r"sha256:[0-9a-f]{64}", runtime.get("digest", "")):
            continue
        repository = runtime["repository"]
        parent = repository + "@" + runtime["digest"]
        for role_path, row in selected.items():
            if (row.get("role") == "dpu-os" and row["publishedImage"].split("@")[0] == repository + "-dpu-os"
                    and any(role_key(repository + "-dpu-os", rev, parent, row["checkout"]) == role_path
                            for rev in revisions)):
                archive = checked(old / ("runtime-" + match[1] + ".tar"))
                files.extend([archive, path])
                break
    return files, directories


def retire_cache(builder, legacy, fleet, site_pins=()):
    parent = checked(Path.home() / ".cache/dsx")
    cache = checked(parent / "devlab-builders" / builder)
    old = checked(parent / "devlab-rack")
    owned = {}
    registries = set()
    matched = {}
    with ExitStack() as locks:
        for directory in [cache, old] if legacy else [cache]:
            if directory.exists():
                lock = locks.enter_context(checked(directory / ".lock").open("a"))
                fcntl.flock(lock, fcntl.LOCK_EX)
        if cache.exists():
            for receipt in cache.glob("*/owned-import"):
                data = json.loads(checked(receipt.with_name("receipt.json")).read_bytes())
                fp = checked(receipt).read_text()
                if data["fingerprint"] != fp:
                    raise ValueError("rack import receipt mismatch")
                registries.add(data["publishedImage"].rsplit("/", 1)[0])
                owned[fp] = data.get("role") or data["properties"]["dsx.role"]
            for receipt in cache.glob("import-*"):
                owned[receipt.name.removeprefix("import-")] = checked(receipt).read_text()
        legacy = legacy or {}
        for role, row in legacy.items():
            if role not in ROLES or not re.fullmatch("[0-9a-f]{64}", row["fingerprint"]) or not re.fullmatch(
                    r"[a-z0-9.:-]+/[a-z0-9._/-]+/devlab-" + role + "@sha256:[0-9a-f]{64}", row["image"]):
                raise ValueError("invalid legacy rack receipt")
            owned[row["fingerprint"]] = role
            registries.add(row["image"].rsplit("/", 1)[0])
        if old.exists() and legacy:
            for receipt in old.glob("*/receipt.json"):
                row = json.loads(checked(receipt).read_bytes())
                fp = row.get("fingerprint")
                role = row.get("role") or row.get("properties", {}).get("dsx.role")
                ref = row.get("publishedImage", "")
                if fp in site_pins and role in ROLES and any(
                        re.fullmatch(re.escape(reg + "/devlab-" + role) + r"@sha256:[0-9a-f]{64}", ref)
                        for reg in registries):
                    owned[fp] = role
                elif owned.get(fp) not in legacy or ref != legacy[owned[fp]]["image"]:
                    continue
                if not re.fullmatch("[0-9a-f]{64}", receipt.parent.name):
                    raise ValueError("unexpected legacy rack directory")
                matched[receipt.parent] = row
        input_files, input_dirs = legacy_build_inputs(old, matched) if matched else ([], [])
        prune_images(owned, fleet, registries, site_pins)
        for path in input_files:
            path.unlink(missing_ok=True)
        for directory in [*input_dirs, *matched]:
            shutil.rmtree(directory)
        if cache.exists():
            shutil.rmtree(cache)
    if cache.parent.is_dir() and not any(cache.parent.iterdir()):
        cache.parent.rmdir()


def check_clone(repo):
    if repo.exists() and (run("git", "-C", repo, "rev-parse", "--show-toplevel") != str(repo)
                          or run("git", "-C", repo, "status", "--porcelain")
                          or not run("git", "-C", repo, "branch", "-r", "--contains", "HEAD")
                          or run("git", "-C", repo, "log", "--branches", "--not", "--remotes", "-1", "--oneline")
                          or run("git", "-C", repo, "stash", "list")):
        raise ValueError("simulator checkout has local work: " + str(repo))


def retire_external_paths(root):
    receipt = checked(root / ".devlab-external-paths.json")
    if not receipt.exists():
        return
    data = json.loads(receipt.read_bytes())
    if data["root"] != str(root) or set(data["clones"]) - {"stratum", "nv-rms"}:
        raise ValueError("invalid site build path receipt")
    for name in data["clones"]:
        repo = checked(Path(data["source"]) / name)
        if repo.exists():
            check_clone(repo)
            shutil.rmtree(repo)
    if data["bazel"]:
        cache = checked(Path(data["bazel"]) / (".dsx-" + root.name))
        if cache.exists():
            shutil.rmtree(cache)
    receipt.unlink()


def retire_sources(root):
    sources = checked(root / "simulator-sources")
    if not sources.exists():
        return
    if set(p.name for p in sources.iterdir()) - {"stratum", "nv-rms", ".dante-simulator-build"}:
        raise ValueError("unexpected content in simulator source root")
    for name in ("nv-rms", "stratum"):
        check_clone(checked(sources / name))
    build = checked(sources / ".dante-simulator-build")
    if build.exists():
        # Docker and Bazel can leave root-owned output in this dedicated cache.
        run("sudo", "-n", "rm", "--one-file-system", "-rf", "--", str(build))
    shutil.rmtree(sources)


def docker_objects(kind, label):
    listing = ["ps", "-aq"] if kind == "container" else [kind, "ls", "-q"]
    ids = run("docker", *listing, "--filter", "label=" + label).splitlines()
    return json.loads(run("docker", kind, "inspect", *ids)) if ids else []


def retire_services(root, workers):
    # FMDS bind mounts identify the exact Incus worker even after it has stopped.
    journal = checked(root / ".devlab-service-cleanup.json")
    state = json.loads(journal.read_bytes()) if journal.is_file() else {}
    groups = state.get("groups", {})
    service_images = set(state.get("images", []))
    if workers:
        for c in docker_objects("container", "com.docker.compose.service=fmds"):
            for m in c["Mounts"]:
                node = next((n for n in workers if m["Source"].endswith("/dsx-os-sim_" + n + "/rootfs/opt/forge")), None)
                if m["Destination"] == "/opt/forge" and node:
                    group = c["Config"]["Labels"]["com.docker.compose.project"]
                    if group in groups and groups[group] != node:
                        raise ValueError("software service group changed worker")
                    groups[group] = node
    if not groups:
        return
    for group, node in groups.items():
        if node not in workers or not re.fullmatch(r"[a-z0-9][a-z0-9-]{0,41}", group):
            raise ValueError("unexpected software service ownership")
    root.mkdir(exist_ok=True)
    pending = checked(journal.with_suffix(".tmp"))
    pending.write_text(json.dumps({"groups": groups, "images": sorted(service_images)}))
    pending.replace(journal)
    for group, node in groups.items():
        networks_to_remove = []
        volumes_to_remove = []
        all_ids = set()
        for owner in (group, group + "-hbn"):
            label = "com.docker.compose.project=" + owner
            containers = docker_objects("container", label)
            networks = docker_objects("network", label)
            volumes = docker_objects("volume", label)
            ids = {c["Id"] for c in containers}
            all_ids.update(ids)
            service_images.update(c["Image"] for c in containers)
            services = {"hbn", "peer"} if owner.endswith("-hbn") else {"dhcp", "fmds"}
            for c in containers:
                service = c["Config"]["Labels"]["com.docker.compose.service"]
                if service not in services or (service == "fmds" and not any(
                        m["Destination"] == "/opt/forge" and m["Source"].endswith("/dsx-os-sim_" + node + "/rootfs/opt/forge")
                        for m in c["Mounts"])):
                    raise ValueError("foreign container in software service project " + owner)
            networks_to_remove.extend(networks)
            volumes_to_remove.extend(volumes)
        for network in networks_to_remove:
            if set(network.get("Containers") or {}) - all_ids:
                raise ValueError("foreign network consumer in " + owner)
            name = network["Name"]
            if name not in (group + "-hbn_host_pf", group + "-metadata-l2"):
                continue
            bridge = (network.get("Options") or {}).get("com.docker.network.bridge.name", "br-" + network["Id"][:12])
            for binary in ("iptables", "ip6tables"):
                proc = subprocess.run(["sudo", "-n", binary, "-w", "5", "-S", "DOCKER-USER"], capture_output=True, text=True)
                if proc.returncode and ("No chain/target/match" in proc.stderr or "does not exist" in proc.stderr):
                    continue
                proc.check_returncode()
                rule = ["DOCKER-USER", "-i", bridge, "-o", bridge, "-m", "comment", "--comment",
                        "dsx-devlab-tenant:" + name, "-j", "ACCEPT"]
                for line in proc.stdout.splitlines():
                    if shlex.split(line) == ["-A", *rule]:
                        run("sudo", "-n", binary, "-w", "5", "-D", *rule)
        if all_ids:
            pending.write_text(json.dumps({"groups": groups, "images": sorted(service_images)}))
            pending.replace(journal)
            run("docker", "rm", "-f", *sorted(all_ids))
        if networks_to_remove:
            run("docker", "network", "rm", *(n["Id"] for n in networks_to_remove))
        if volumes_to_remove:
            run("docker", "volume", "rm", *(v["Name"] for v in volumes_to_remove))
    retire_docker_images(service_images)
    journal.unlink()


def retire_fleet_pool(fleet):
    if not fleet:
        return
    name = "dsx" + hashlib.sha256(fleet.encode()).hexdigest()[:9]
    pools = json.loads(incus("storage", "list", "--format=json"))
    pool = next((p for p in pools if p["name"] == name), None)
    if not pool:
        return
    if pool["config"].get("user.dsx.fleet") != fleet or pool["driver"] != "dir" or pool["used_by"]:
        raise ValueError("fleet storage pool has foreign ownership or users: " + name)
    source = Path(pool["config"]["source"])
    if source != Path("/var/lib/incus/storage-pools", name):
        raise ValueError("unexpected storage pool source: " + str(source))
    ids = run("docker", "ps", "-aq").splitlines()
    for c in json.loads(run("docker", "inspect", *ids)) if ids else []:
        if any(Path(m["Source"]).is_relative_to(source) for m in c["Mounts"]):
            raise ValueError("Docker container still references the fleet pool: " + c["Name"])
    incus("storage", "delete", name)


def retire_helpers(config):
    if any(i.get("config", {}).get("user.dsx.role") == "host-os" for i in
           json.loads(run("sudo", "-n", "incus", "list", "--all-projects", "--format=json"))):
        return
    for directory, filename, key in (("/run/dsx-devlab", "host_tpm.py", "host_tpm"),
                                     ("/var/lib/swtpm/devlab/boot", "host_boot.py", "host_boot")):
        path = Path(directory, filename)
        if key in config and subprocess.run(["sudo", "-n", "test", "-f", path]).returncode == 0:
            if run("sudo", "-n", "realpath", path) != str(path) or run("sudo", "-n", "sha256sum", path).split()[0] != config[key]:
                raise ValueError("Devlab helper differs from the deployment runner: " + filename)
            run("sudo", "-n", "rm", "--", path)
    for name in ("/run/dsx-devlab", "/var/lib/swtpm/devlab/boot/approved", "/var/lib/swtpm/devlab/boot",
                 "/var/lib/swtpm/devlab", "/var/lib/dsx/devlab-hardware", "/var/lib/dsx/forge-links",
                 "/var/lib/dsx/chassis-power", "/var/lib/dsx/bfb-bootstrap"):
        if subprocess.run(["sudo", "-n", "test", "-d", name]).returncode == 0:
            run("sudo", "-n", "find", name, "-maxdepth", "0", "-type", "d", "-empty", "-delete")


def finalize(config):
    root = checked(Path(config["root"]))
    if root.parent != Path.home() / "nico" or not re.fullmatch("[a-z0-9][a-z0-9_-]*", root.name):
        raise ValueError("expected the dedicated remote deployment root")
    if not re.fullmatch("dante-[a-z0-9][a-z0-9_-]*", config["builder"]):
        raise ValueError("expected a named DANTE builder")
    staged = checked(root / "config/dpf")
    marker = checked(staged / ".dante-full-deploy-inputs")
    if staged.exists() and (not marker.is_file() or marker.read_text() != str(root)
                            or {p.name for p in staged.iterdir()} - DPF_FILES - {marker.name, ".dante-input-sha256.json"}):
        raise ValueError("unexpected DPF configuration ownership or files")
    receipt = checked(staged / ".dante-input-sha256.json")
    if receipt.exists():
        files = json.loads(receipt.read_bytes())
        if set(files) != DPF_FILES or any(checked(staged / n).is_file() and
                hashlib.sha256((staged / n).read_bytes()).hexdigest() != digest for n, digest in files.items()):
            raise ValueError("staged DPF configuration changed since installation")
    retire_services(root, config.get("workers") or [])
    retire_cache(config["builder"], config.get("legacy"), config.get("fleet"), config.get("retire_image_fingerprints") or [])
    scout_images = run("docker", "image", "ls", "--no-trunc", "--quiet", "--filter",
                       "label=io.dsx.devlab.scout-builder=" + config["builder"]).splitlines()
    for image in sorted(set(scout_images)):
        run("docker", "image", "rm", image)
    retire_external_paths(root)
    retire_sources(root)
    if staged.exists():
        shutil.rmtree(staged)
    for directory in [root / "config", root]:
        if directory.exists():
            directory.rmdir()  # Report any unexpected leftovers.
    if not shutil.which("incus"):
        return
    projects = json.loads(incus("project", "list", "--format=json"))
    project = next((p for p in projects if p["name"] == "dsx-os-sim"), None)
    if project and project["config"].get("user.dsx.owner") == "devlab" and not project["used_by"]:
        incus("project", "delete", project["name"])
    retire_fleet_pool(config.get("fleet"))
    retire_helpers(config)


if __name__ == "__main__":
    finalize(json.loads(base64.b64decode(sys.argv[1], validate=True)))
