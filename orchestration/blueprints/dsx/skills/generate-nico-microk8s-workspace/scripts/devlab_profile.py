# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Include Devlab in explicitly selected full DSX lifecycle profiles."""
from collections import Counter
from copy import deepcopy
from ipaddress import ip_address
from pathlib import Path
import json
import os
import re
import subprocess
import tempfile
from urllib.parse import urlsplit
from urllib.request import urlopen
from uuid import NAMESPACE_URL, UUID, uuid5


def management_placement(profile, host, remote_root):
    if "management_cluster" in profile:
        return profile["management_cluster"]
    # Separate invocations for deploy and destroy must select the same owner.
    return {
        "devlab_mode": True,
        "deployment_id": str(uuid5(NAMESPACE_URL, f"dsx-devlab://{host}{remote_root}")),
        "storage_pool": "default",
        "image_build": {
            "ubuntu_image": "ubuntu@sha256:261d8cb462e9e7dba34577fd5e443220b1d9cc650157958bbab4523a5c5124e2",
            "apt_snapshot": "20261201T000000Z", "base_snap": "core20",
            "base_revision": "3018", "microk8s_revision": "8707",
        },
        "delete_management_storage": True,
    }


def configure_site_inputs(config, profile):
    """Carry the selected site's build directories and Secret reference into a fresh deployment."""
    tasks = config["tasks"]
    nico = profile.pop("deploy-nico", {})
    if not isinstance(nico, dict) or nico.keys() - {"build-nico-simulator-images"}:
        raise ValueError("Devlab deploy-nico accepts only build-nico-simulator-images settings")
    build = nico.get("build-nico-simulator-images", {})
    rms = profile.pop("deploy-rms", {})
    dpf = profile.pop("deploy-dpf", {})
    for settings, allowed in ((build, {"source_root", "bazel_cache_path"}), (rms, {"chart_path"}),
                              (dpf, {"operator_chart_path"})):
        if not isinstance(settings, dict) or settings.keys() - allowed:
            raise ValueError("unexpected Devlab simulator build, RMS chart or DPF chart setting")
        for key, value in settings.items():
            if not isinstance(value, str) or not value.isprintable():
                raise ValueError(f"{key} requires an absolute build-host path")
            path = Path(value)
            if not path.is_absolute() or ".." in path.parts or path == path.parent:
                raise ValueError(f"{key} requires an absolute build-host path")
    if dpf and not dpf["operator_chart_path"].endswith(".tgz"):
        raise ValueError("operator_chart_path requires a packaged Helm chart (.tgz)")
    sim = profile.pop("deploy-stratum-sim", {})
    if not isinstance(sim, dict) or sim.keys() - {"initial_uefi_password_secret"}:
        raise ValueError("Devlab deploy-stratum-sim accepts only initial_uefi_password_secret")
    secret = sim.get("initial_uefi_password_secret", "")
    if not isinstance(secret, str) or len(secret) > 63 or (secret and not re.fullmatch(r"[a-z0-9](?:[-a-z0-9]*[a-z0-9])?", secret)):
        raise ValueError("initial_uefi_password_secret must be a Kubernetes Secret name")
    if "deploy-nico" in tasks:
        tasks["deploy-nico"]["build-nico-simulator-images"].update(build)
        if "source_root" in build:
            tasks["deploy-rms"]["chart_path"] = str(Path(build["source_root"]) / "nv-rms" / "helm")
        tasks["deploy-rms"].update(rms)
        tasks["deploy-stratum-sim"].update(sim)
        if dpf:
            operator, = [r for r in tasks["deploy-dpf"]["releases"] if r["name"] == "dpf-operator"]
            operator["chart"] = dpf["operator_chart_path"]


def configure_devlab(text, filename, profile_path, *, guestless=False, remote_root=None):
    if profile_path is None:
        return text
    import yaml
    profile = yaml.safe_load(profile_path.read_bytes())
    deploy = "deploy-devlab"
    destroy = "destroy-devlab"
    inventory = "set-equipment-inventory"
    # Existing private profiles can still generate workspaces with the current task name.
    legacy_inventory = "prepare-nico-simulator-inventory"
    if isinstance(profile, dict) and legacy_inventory in profile:
        if inventory in profile:
            raise ValueError("Devlab profile specifies both inventory task names")
        profile[inventory] = profile.pop(legacy_inventory)
    config = yaml.safe_load(text)
    if guestless and isinstance(profile, dict):
        placement = management_placement(profile, config["ssh"]["ip_address"], remote_root)
        if not isinstance(placement, dict):
            raise ValueError("management_cluster must be a mapping")
        profile.pop("management_cluster", None)
        configure_site_inputs(config, profile)
    else:
        placement = profile.pop("management_cluster", None) if isinstance(profile, dict) else None
    if placement is not None and not guestless:
        raise ValueError("management_cluster is supported only in DSX Devlab workflows")
    if not isinstance(profile, dict) or profile.keys() - {deploy, destroy, inventory}:
        raise ValueError("unexpected Devlab profile settings")
    workflow = Path(filename).stem
    tasks = [inventory, deploy] if workflow == "deploy-dsx-full" else [destroy]
    graph = config["workflows"][workflow]
    for task in tasks:
        if not isinstance(profile.get(task), dict) or not profile[task]:
            raise ValueError(f"Devlab profile requires {task} settings")
        config["tasks"][task] = profile[task]
    if placement is not None:
        configure_management(config, placement, workflow)
    if tasks == [destroy]:
        graph.insert(0, destroy)
    else:
        graph.insert(0, inventory)
        graph.append(deploy)
    return yaml.safe_dump(config, sort_keys=False)


def configure_management(config, placement, workflow):
    if not isinstance(placement, dict) or type(placement.get("devlab_mode")) is not bool:
        raise ValueError("management_cluster requires an explicit devlab_mode boolean")
    if not placement["devlab_mode"]:
        if len(placement) != 1:
            raise ValueError("management image options require devlab_mode: true")
        return
    keys = {"devlab_mode", "deployment_id", "image_fingerprint", "storage_pool", "delete_management_storage", "image_build", "registry_hosts_directory", "bluefield_image", "bluefield_subnet", "ethernet_subnet"}
    if placement.keys() - keys or type(placement.get("delete_management_storage", False)) is not bool:
        raise ValueError("unexpected management placement options")
    deployment = str(UUID(str(placement.get("deployment_id"))))
    image = placement.get("image_fingerprint", "")
    build = placement.get("image_build")
    if deployment != placement["deployment_id"] or bool(image) == bool(build) or (image and not re.fullmatch(r"[a-f0-9]{64}", image)):
        raise ValueError("management_cluster requires a canonical UUID and pinned Incus image fingerprint")
    pool = placement.get("storage_pool", "default")
    if not isinstance(pool, str) or not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.-]{0,62}", pool):
        raise ValueError("invalid management storage pool")
    cfg = dict(deployment_id=deployment, storage_pool=pool)
    from ipaddress import IPv4Network
    subnet = placement.get("ethernet_subnet", placement.get("bluefield_subnet", "198.19.65.0/28"))
    if placement.get("bluefield_subnet", subnet) != subnet or IPv4Network(subnet).prefixlen != 28:
        raise ValueError("management Ethernet requires one aligned IPv4 /28")
    cfg["ethernet_subnet"] = subnet
    if build:
        pins = dict(ubuntu_image=r"[A-Za-z0-9./:_-]+@sha256:[a-f0-9]{64}", apt_snapshot=r"[0-9]{8}T[0-9]{6}Z",
                    base_snap=r"core[0-9]+", base_revision=r"[0-9]+", microk8s_revision=r"[0-9]+")
        if not isinstance(build,dict) or build.keys()!=pins.keys() or any(not re.fullmatch(pat,str(build[k])) for k,pat in pins.items()):
            raise ValueError("invalid management image build pins")
        cfg["image_build"]={k:str(v) for k,v in build.items()}
    else:
        cfg["image_fingerprint"]=image
    if path:=placement.get("registry_hosts_directory"):
        if not Path(path).is_absolute() or ".." in Path(path).parts or path=="/":
            raise ValueError("invalid registry_hosts_directory")
        cfg["registry_hosts_directory"]=path
    directory = "/var/lib/dsx-devlab-management/" + deployment
    # Select only management API clients. The report and tenant kubeconfigs have
    # different owners and may refer to paths on other machines.
    remote_config = directory + "/kubeconfig"
    config["k8s"]["kubeconfig_path"] = remote_config
    if workflow.startswith("deploy-"):
        # REST is reached through its Service forward; an unused NodePort can
        # collide with dynamically assigned LoadBalancer health-check ports.
        rest = config["tasks"]["deploy-nico"]["deploy-nico-rest"]
        rest.setdefault("values", {})["nico-rest-api.nodePort.enabled"] = False
        dpf = config["tasks"]["deploy-dpf"]
        dpf["kubectl_path"] = directory + "/bin/kubectl"
        dpf["kubeconfig_path"] = remote_config
        config["tasks"]["deploy-nico"]["deploy-nico-microk8s"]["kubeconfig_path"] = remote_config
    parent = "deploy-nico" if workflow.startswith("deploy-") else "destroy-nico"
    stage = config["tasks"][parent][parent + "-microk8s"]
    stage.update(devlab_mode=True, management=cfg)
    if parent == "destroy-nico":
        stage["delete_management_storage"] = workflow.endswith("-full") or placement.get("delete_management_storage", False)
        if workflow.endswith("-warm") and stage["delete_management_storage"]:
            stage["skip"] = False
        config["tasks"]["destroy-devlab"]["management"] = dict(cfg)


DEVLAB_WORKFLOWS = {
    "full_deploy": "deploy-dsx-devlab",
    "warm_destroy": "destroy-dsx-devlab-warm",
    "full_destroy": "destroy-dsx-devlab-full",
}


def select_devlab(args, parser):
    if getattr(args, "dsx_devlab_redeploy", None):
        if args.devlab_mode:
            parser.error("--dsx-devlab-redeploy selects both Devlab phases")
        if not args.devlab_profile:
            parser.error("DSX Devlab requires --devlab-profile for this fleet")
        args.dsx_redeploy = args.dsx_devlab_redeploy
    if not args.devlab_mode:
        return
    if any((args.full_deploy, args.full_destroy, args.warm_destroy, args.dsx_redeploy, args.full_stack)):
        parser.error("select one DSX lifecycle operation")
    if not args.devlab_profile:
        parser.error("DSX Devlab requires --devlab-profile for this fleet")
    setattr(args, args.devlab_mode, True)


def devlab_only(text, original, workflow, *, rack=None):
    """Select the guestless platform stages and validate after fleet enrollment."""
    import yaml
    config = yaml.safe_load(text)
    graph = config["workflows"].pop(original)
    config["workflows"][workflow] = graph
    tasks = config["tasks"]
    if workflow.startswith("destroy-"):
        teardown = tasks["destroy-devlab"]
        if "finalize_root" in teardown or "rack_builder" in teardown:
            raise ValueError("full cleanup paths come from the selected destroy workspace")
        if workflow.endswith("-full"):
            teardown["skip"] = False
        if teardown.get("simulator_name") == "" and teardown.get("simulator_namespace") == "":
            graph.remove("destroy-stratum-sim")
            tasks.pop("destroy-stratum-sim")
        teardown.setdefault("chart_namespace", "dpf-operator-system")
        management = tasks["destroy-nico"]["destroy-nico-microk8s"]
        if (workflow.endswith("-full") or management.get("delete_management_storage")) and teardown.get("router", {}).get("workers"):
            teardown["remove_workers"] = workflow.endswith("-full") or teardown.get("remove_workers", True)
        nico = tasks["destroy-nico"]
        nico["vm_lifecycle"] = False
        for name in ("deregister-nico-machines", "destroy-nico-vms", "uninstall-nico-vm-prereqs"):
            nico.pop(name, None)
        for step in graph:
            if isinstance(step, dict):
                step["config"].pop("uninstall-nico-vm-prereqs", None)
        return yaml.safe_dump(config, sort_keys=False)

    tasks["deploy-devlab"].setdefault("initialize_site_credential", True)
    nico = tasks["deploy-nico"]
    nico["vm_lifecycle"] = False
    # NICo merges these Figment dictionaries over its site TOML at startup.
    # Keep the complete rack, DPF and authentication configuration from the chart.
    nico["deploy-nico-core"]["values"].setdefault("nico-api.extraEnv", []).extend([
        {"name": "CARBIDE_API_MACHINE_STATE_CONTROLLER",
         "value": '{dpu_wait_time="5s",controller={iteration_time="10s"}}'},
        {"name": "CARBIDE_API_SITE_EXPLORER", "value": '{run_interval="10s"}'},
    ])
    # Standalone DPF tasks install the operator, cluster, and service artifacts.
    nico["dpf_lifecycle"]["enabled"] = False
    vm_stages = ("build-nico-vm-images", "build-nico-vm-runtime", "install-nico-vm-prereqs",
                 "prepare-nico-dpf", "deploy-nico-vms", "exercise-nico-machine-flow")
    for name in vm_stages:
        tasks.pop(name, None)
        nico.pop(name, None)
    graph[:] = [s for s in graph if not isinstance(s, str) or s not in vm_stages]
    for step in graph:
        if isinstance(step, dict):
            for name in vm_stages:
                step["config"].pop(name, None)
    releases = next(s for s in graph if isinstance(s, dict) and
                    s["config"]["deploy-nico-core"]["skip"] is False)
    verify = deepcopy(releases)
    for stage in verify["config"].values():
        if "skip" in stage:
            stage["skip"] = True
    verify["config"]["validate-nico"]["skip"] = False
    verify["config"]["diagnose-nico"]["skip"] = False
    verify["config"]["analyze-nico-run"]["skip"] = False
    releases["config"]["validate-nico"]["skip"] = True
    graph.append(verify)

    inventory = tasks["set-equipment-inventory"]
    inventory["dataset_file"] = "datasets/equipment.yaml"
    sim = tasks["deploy-stratum-sim"]
    sim.pop("dataset_file")  # Consume the prepared inventory task result.
    sim["redfish_compatibility_proxy"] = True
    restore_image = tasks["deploy-devlab"].get("fleet", {}).get("devlab_image")
    if tasks["deploy-devlab"].get("fleet", {}).get("initialize_from_equipment"):
        sim["endpoint_mode"] = "metadata"
    if restore_image:
        sim.update(database_storage_class="local-path", restore_image=restore_image)
    nico["build-nico-simulator-images"].update(build_fleet_network=True, builder_name=nico["build-nico-images"]["builder_name"])
    nico["deploy-nico-prerequisites"]["dpf"] = {"enabled": False}
    lab = nico["prepare-nico-lab-config"]
    build = tasks["build-dpf"]
    lab["dpf"].update(service_registry=build["registry"], helm_repository="oci://" + build["registry"],
                      image_tag=build["tag"], chart_version=build["chart_version"])
    devlab = tasks["deploy-devlab"]
    fleet = devlab.get("fleet", {})
    if fleet.get("redfish_providers", {}).get("nvlink-switch-tray") == "rust":
        for key in ("nvos_username", "nvos_password"):
            fleet.setdefault(key, inventory.get(key, ""))
    native_workers = (rack or devlab.get("router", {}).get("workers")) and fleet.get("require_dpf_ingestion")
    worker_bootstrap = native_workers and (fleet.get("dpu_agent_image") or
                                           (rack and not fleet.get("devlab_image")))
    if native_workers:
        if devlab.get("site", {}).get("existing_core_service"):
            devlab["site"].setdefault("provider_ipv4_cidr", "10.60.0.0/16")
        native = nico["build-nico-images"]
        images = devlab.setdefault("rack_images", {})
        for key, source in (("registry", "registry"), ("revision", "tag"), ("source_path", "source_path"),
                            ("builder", "builder_name"), ("registry_insecure", "registry_insecure")):
            images.setdefault(key, native[source])
    if worker_bootstrap and not fleet.get("simulated_node_access_secret"):
        fleet["simulated_node_access_secret"] = fleet.get("name", "simulator-fleet") + "-node-access"
    if fleet.get("simulated_node_access_secret"):
        lab["dpf"]["bootstrap_ca_config_map"] = fleet.get("name", "simulator-fleet") + "-bootstrap-ca"
    config["global"]["dsx_workshop"] = {
        "enabled": True, "execution_mode": "live", "site_name": lab["site_name"],
        "inventory_file": inventory.get("output_inventory", "factory-expected.json"),
    }
    if nico["deploy-nico-microk8s"].get("devlab_mode"):
        config["global"]["dsx_workshop"]["allow_container_exec"] = True
    return yaml.safe_dump(config, sort_keys=False)


def configure_switch_fabric(router, dataset, devices, workers):
    switches = {}
    for item in devices.values():
        if item["type"] != "network-switch":
            continue
        mgmt, = [p for p in item["management_interfaces"] if p["id"] == "mgmt"]
        switches[item["label"]] = dict(name=item["label"], rack=item["metadata"]["rack_served"],
                                       router_id=mgmt["assignment"]["address"], ports=[])
    if not switches:
        return
    # The first in-band ToR also provides the management cluster's fabric uplink.
    primary = min(n for n in switches if devices[n]["metadata"]["role"] == "in-band management")
    router["name"] = primary
    router.setdefault("router_id", switches[primary]["router_id"])
    switches[primary]["router_id"] = router["router_id"]
    used = set()
    for cable in dataset["physical_links"]:
        ends = sorted(cable["endpoints"], key=lambda end: end["equipment"] in switches)
        device, switch = ends
        target = switches[switch["equipment"]]
        label, nic = device["equipment"], device["port"]
        for end in ends:
            endpoint = (end["equipment"], end["port"])
            if endpoint in used:
                raise ValueError(f"duplicate Ethernet attachment {endpoint}")
            used.add(endpoint)
        if label in workers:
            worker, bmc = workers[label]
            instance = worker if nic in ("p0", "p1") else bmc
        else:
            instance = label + "-host-bmc" if devices[label]["type"].endswith("compute-tray") else label
        target["ports"].append(dict(instance=instance, nic=nic, port=switch["port"], equipment=label))
    router["switches"] = list(switches.values())


def pin_router_image(router):
    """Resolve the public starter profile to an immutable Incus image before deployment."""
    product = router.pop("image_stream", None)
    if product is None:
        return
    if product != "debian:bookworm:arm64:default" or "image_fingerprint" in router:
        raise ValueError("set either router.image_fingerprint or router.image_stream: debian:bookworm:arm64:default")
    url = "https://images.linuxcontainers.org/streams/v1/images.json"
    try:
        with urlopen(url, timeout=45) as response:
            versions = json.load(response)["products"][product]["versions"]
        # SimpleStreams version keys are sortable build timestamps. Select a
        # published Incus container image, even if a newer VM is listed first.
        for version in sorted(versions, reverse=True):
            items = versions[version]["items"]
            digest = items.get("incus.tar.xz", {}).get("combined_squashfs_sha256")
            if "root.squashfs" in items and isinstance(digest, str) and re.fullmatch(r"[a-f0-9]{64}", digest):
                router["image_fingerprint"] = digest
                return
    except (OSError, ValueError, KeyError, TypeError) as error:
        raise ValueError(f"cannot resolve the {product} Incus image from {url}: {error}") from error
    raise ValueError(f"no published Incus container fingerprint for {product} at {url}")


def configure_authored_rack(config, dataset, static, rack):
    tasks = config["tasks"]
    inventory = tasks["set-equipment-inventory"]
    devlab = tasks["deploy-devlab"]
    devlab["rack"] = rack
    fleet = devlab["fleet"]
    devices = {item["label"]: item for item in dataset["equipment"]}
    networks = {item["label"]: item["cidr"] for item in dataset["management_networks"]}
    for role, key in (("bmc", "bmc_network"), ("host", "host_network"), ("admin", "admin_network"), ("dpu", "dpu_os_network")):
        fleet[key] = inventory[key] = networks["dante-factory-" + role]
    inventory.update(authored=True, racks=["*"])
    # The fleet consumes the resolved path from set-equipment-inventory.
    fleet.pop("dataset_file", None)
    fleet["initialize_from_equipment"] = True
    counts = Counter(device["type"] for device in devices.values())
    topology, profile = "devlab_nvl72", "DEVLAB_NVL72_NVIDIA"
    site = devlab["site"]
    site.update(rack_group_topology=topology, rack_profile_id=profile,
                rack_compute_count=counts["gb200-compute-tray"], rack_switch_count=counts["gb200-nvl-switch-tray"],
                rack_power_shelf_count=counts["gb200-power-shelf-33kw"])
    imported_inventory = devlab.get("inventory", {})
    site.setdefault("auto_register_expected_rack", bool(imported_inventory.get("inventory_file") or
                                                        imported_inventory.get("api_base_url")))
    if not site["auto_register_expected_rack"]:
        fleet.setdefault("wait_expected_inventory", True)
    inventory["rack_profile_id"] = profile
    tasks["deploy-nico"]["validate-nico"]["expected_machine_count"] = site["rack_compute_count"]
    lab = tasks["deploy-nico"]["prepare-nico-lab-config"]
    if lab["lab_oob_cidr"] == fleet["admin_network"]:
        lab["lab_oob_cidr"] = lab["lab_admin_cidr"]
    lab["lab_admin_cidr"] = fleet["admin_network"]
    lab["devlab_rack_profile"] = rack
    def bmc_mac(device):
        mac, = [nic["mac"] for nic in device["management_interfaces"] if nic["kind"] == "bmc"]
        return mac.replace(":", "-").lower()
    workers = {}
    for host in devices.values():
        for card in host.get("attachments", []):
            if card["kind"] != "pcie_card":
                continue
            label = card["equipment"]
            worker = "node-" + bmc_mac(host) + "-device-" + bmc_mac(devices[label])
            primary = host["boot_options"][0]["interface"]["equipment"] == label
            bmc = host["label"] + "-dpu-bmc" + ("" if primary else "-" + card["slot"])
            workers[label] = (worker, bmc)
    devlab["router"]["workers"] = sorted(w for w, _ in workers.values())
    configure_switch_fabric(devlab["router"], dataset, devices, workers)
    sim = tasks["deploy-stratum-sim"]
    sim["endpoint_mode"] = "metadata"
    graph = config["workflows"]["deploy-dsx-devlab"]
    core = tasks["deploy-nico"]["deploy-nico-core"]
    # The pinned native NICo image provides this dedicated static directory.
    core["values"].setdefault("nico-pxe.bootArtifacts.servePath", "/opt/carbide/static")
    if devlab.get("initialize_site_credential"):
        credentials = {key: fleet.get(key, default) for key, default in (
            ("vault_namespace", "vault"), ("vault_pod", "vault-0"),
            ("vault_token_namespace", "nico-system"), ("vault_token_secret", "nico-vault-token"))}
        secret = sim.get("initial_uefi_password_secret") or (devlab.get("initial_uefi_secret") if static else "")
        if secret:
            credentials.update(initial_uefi_secret=secret, uefi_secret_namespace=(
                sim["namespace"] if sim.get("initial_uefi_password_secret") else devlab["uefi_secret_namespace"]))
        core["devlab_credentials"] = dict(enabled=True, **credentials)
    if not static:
        sim["builder_design"] = "devlab-nvl72"
        sim["dataset_file"] = inventory.pop("dataset_file")
        graph.remove("set-equipment-inventory")
        graph.insert(graph.index("deploy-stratum-sim") + 1, "set-equipment-inventory")
    else:
        graph.remove("deploy-stratum-sim")
        tasks.pop("deploy-stratum-sim")
        if secret := sim.get("initial_uefi_password_secret"):
            devlab.update(initial_uefi_secret=secret, uefi_secret_namespace=sim["namespace"])
        fleet.pop("scout_image", None)
        build = tasks["deploy-nico"]["build-nico-simulator-images"]
        build["skip_stratum"] = True
        for key in ("stratum_repository", "stratum_revision", "bazel_path", "bazel_cache_path"):
            build.pop(key, None)


def write_private_workflow(destination, content):
    """Publish credentials and fleet identities with private permissions from creation."""
    with tempfile.NamedTemporaryFile(dir=destination.parent, delete=False) as staged:
        try:
            staged.write(content)
            staged.close()
            os.replace(staged.name, destination)
        finally:
            Path(staged.name).unlink(missing_ok=True)


def configure_chart_registry(config, control_plane_ip):
    tasks = config["tasks"]
    build = tasks["build-dpf"]
    if not build["registry_insecure"]:
        return
    ref = urlsplit("//" + build["registry"])
    host, port = ref.hostname, ref.port
    # A numeric registry address cannot be redirected using a Pod host alias.
    try:
        ip_address(host)
    except ValueError:
        alias = host
    else:
        alias = "devlab-chart-registry.invalid"
    controller, = [r for r in tasks["deploy-dpf"]["releases"] if r["name"] == "dpf-operator"]
    target = {"registry": f"{alias}:{port}", "endpoint": f"{control_plane_ip}:{port}", "namespace": controller["namespace"]}
    if tasks["deploy-devlab"].setdefault("chart_registry", target) != target:
        raise ValueError("Devlab chart_registry must match the generated DPF controller and build registry")
    tasks["deploy-nico"]["prepare-nico-lab-config"]["dpf"]["helm_repository"] = "oci://" + target["registry"] + ref.path


def devlab_dpf_input(name, template, config, control_plane_ip):
    import yaml
    if name == "cluster.yaml":
        operator, cluster = yaml.safe_load_all(template)
        del cluster["spec"]["clusterEndpoint"]  # Devlab uses the DPF-allocated NodePort.
        return yaml.safe_dump_all([operator, cluster], sort_keys=False)
    if name == "argo-cd.yaml":
        build = config["tasks"]["build-dpf"]
        registry = config["tasks"]["deploy-nico"]["prepare-nico-lab-config"]["dpf"]["helm_repository"].removeprefix("oci://")
        values = yaml.safe_load(template)
        registry_host = urlsplit("//" + registry).hostname
        if build["registry_insecure"] or registry_host == config["ssh"]["ip_address"] and registry_host != control_plane_ip:
            values["global"].setdefault("hostAliases", []).append(
                {"ip": control_plane_ip, "hostnames": [registry_host]})
        repo = {"type": "helm", "url": registry, "enableOCI": "true"}
        if build["registry_insecure"]:
            repo["insecureOCIForceHttp"] = "true"
        values["configs"].setdefault("repositories", {})["devlab-dpf"] = repo
        return yaml.safe_dump(values, sort_keys=False)
    return template


def configure_chassis_login(workspace, devlab):
    """Select a dedicated key for operator access to the workshop host OSes."""
    if devlab.get("host_ssh_public_key"):
        return
    path = workspace / "workshop-host-login"
    if not path.exists():
        with tempfile.TemporaryDirectory(dir=workspace) as stage:
            candidate = Path(stage) / "key"
            subprocess.run(["ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "devlab-workshop", "-f", str(candidate)], check=True)
            try:
                os.link(candidate, path)
            except FileExistsError:
                pass
    if path.is_symlink() or not path.is_file() or path.stat().st_mode & 0o077:
        raise ValueError("workshop-host-login must be a private regular file")
    devlab["host_ssh_public_key"] = subprocess.check_output(
        ["ssh-keygen", "-y", "-P", "", "-f", str(path)], text=True).strip()
