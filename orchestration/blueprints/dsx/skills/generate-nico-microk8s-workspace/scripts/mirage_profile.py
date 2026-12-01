# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Include Mirage in explicitly selected full DSX lifecycle profiles."""
from copy import deepcopy
from ipaddress import ip_address
from pathlib import Path
import os
import tempfile
from urllib.parse import urlsplit


def configure_mirage(text, filename, profile_path):
    if profile_path is None:
        return text
    import yaml
    profile = yaml.safe_load(profile_path.read_bytes())
    deploy = "deploy-mirage"
    destroy = "destroy-mirage"
    inventory = "set-equipment-inventory"
    # Existing private profiles can still generate workspaces with the current task name.
    legacy_inventory = "prepare-nico-simulator-inventory"
    if isinstance(profile, dict) and legacy_inventory in profile:
        if inventory in profile:
            raise ValueError("Mirage profile specifies both inventory task names")
        profile[inventory] = profile.pop(legacy_inventory)
    if not isinstance(profile, dict) or profile.keys() - {deploy, destroy, inventory}:
        raise ValueError("unexpected Mirage profile settings")
    workflow = Path(filename).stem
    tasks = [inventory, deploy] if workflow == "deploy-dsx-full" else [destroy]
    config = yaml.safe_load(text)
    graph = config["workflows"][workflow]
    for task in tasks:
        if not isinstance(profile.get(task), dict) or not profile[task]:
            raise ValueError(f"Mirage profile requires {task} settings")
        config["tasks"][task] = profile[task]
    if tasks == [destroy]:
        graph.insert(0, destroy)
    else:
        graph.insert(0, inventory)
        graph.append(deploy)
    return yaml.safe_dump(config, sort_keys=False)


MIRAGE_WORKFLOWS = {
    "full_deploy": "deploy-dsx-mirage",
    "warm_destroy": "destroy-dsx-mirage-warm",
    "full_destroy": "destroy-dsx-mirage-full",
}


def select_mirage(args, parser):
    if getattr(args, "dsx_mirage_redeploy", None):
        if args.mirage_mode:
            parser.error("--dsx-mirage-redeploy selects both Mirage phases")
        if not args.mirage_profile:
            parser.error("DSX Mirage requires --mirage-profile for this fleet")
        args.dsx_redeploy = args.dsx_mirage_redeploy
    if not args.mirage_mode:
        return
    if any((args.full_deploy, args.full_destroy, args.warm_destroy, args.dsx_redeploy, args.full_stack)):
        parser.error("select one DSX lifecycle operation")
    if not args.mirage_profile:
        parser.error("DSX Mirage requires --mirage-profile for this fleet")
    setattr(args, args.mirage_mode, True)


def mirage_only(text, original, workflow):
    """Select the guestless platform stages and validate after fleet enrollment."""
    import yaml
    config = yaml.safe_load(text)
    graph = config["workflows"].pop(original)
    config["workflows"][workflow] = graph
    tasks = config["tasks"]
    if workflow.startswith("destroy-"):
        tasks["destroy-mirage"].setdefault("chart_namespace", "dpf-operator-system")
        nico = tasks["destroy-nico"]
        nico["vm_lifecycle"] = False
        for name in ("deregister-nico-machines", "destroy-nico-vms", "uninstall-nico-vm-prereqs"):
            nico.pop(name, None)
        for step in graph:
            if isinstance(step, dict):
                step["config"].pop("uninstall-nico-vm-prereqs", None)
        return yaml.safe_dump(config, sort_keys=False)

    tasks["deploy-mirage"].setdefault("initialize_site_credential", True)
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
    verify["config"]["analyze-nico-run"]["skip"] = False
    releases["config"]["validate-nico"]["skip"] = True
    graph.append(verify)

    inventory = tasks["set-equipment-inventory"]
    inventory["dataset_file"] = "datasets/equipment.yaml"
    sim = tasks["deploy-stratum-sim"]
    sim.pop("dataset_file")  # Consume the prepared inventory task result.
    sim["redfish_compatibility_proxy"] = True
    restore_image = tasks["deploy-mirage"].get("fleet", {}).get("mirage_image")
    if restore_image:
        sim.update(database_storage_class="local-path", restore_image=restore_image)
    nico["build-nico-simulator-images"]["build_fleet_network"] = True
    nico["deploy-nico-prerequisites"]["dpf"] = {"enabled": False}
    lab = nico["prepare-nico-lab-config"]
    lab["workshop_rack_profile"] = True
    build = tasks["build-dpf"]
    lab["dpf"].update(service_registry=build["registry"], helm_repository="oci://" + build["registry"],
                      image_tag=build["tag"], chart_version=build["chart_version"])
    fleet = tasks["deploy-mirage"].get("fleet", {})
    if fleet.get("simulated_node_access_secret"):
        lab["dpf"]["bootstrap_ca_config_map"] = fleet.get("name", "simulator-fleet") + "-bootstrap-ca"
    config["global"]["dsx_workshop"] = {
        "enabled": True, "execution_mode": "live", "site_name": lab["site_name"],
        "inventory_file": inventory.get("output_inventory", "factory-expected.json"),
    }
    return yaml.safe_dump(config, sort_keys=False)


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
        alias = "mirage-chart-registry.invalid"
    controller, = [r for r in tasks["deploy-dpf"]["releases"] if r["name"] == "dpf-operator"]
    target = {"registry": f"{alias}:{port}", "endpoint": f"{control_plane_ip}:{port}", "namespace": controller["namespace"]}
    if tasks["deploy-mirage"].setdefault("chart_registry", target) != target:
        raise ValueError("Mirage chart_registry must match the generated DPF controller and build registry")
    tasks["deploy-nico"]["prepare-nico-lab-config"]["dpf"]["helm_repository"] = "oci://" + target["registry"] + ref.path


def mirage_dpf_input(name, template, config, control_plane_ip):
    import yaml
    if name == "cluster.yaml":
        operator, cluster = yaml.safe_load_all(template)
        del cluster["spec"]["clusterEndpoint"]  # Mirage uses the DPF-allocated NodePort.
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
        values["configs"].setdefault("repositories", {})["mirage-dpf"] = repo
        return yaml.safe_dump(values, sort_keys=False)
    return template
