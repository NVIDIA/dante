# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Derive the DPF workspace from the existing MicroK8s example, without YAML dependencies."""

import json
import re
from pathlib import Path

DPF_TEMPLATE = "dante-nico-dpf.yaml"
DPF_README_TEMPLATE = "NICO_DPF_WORKSPACE.md"


def task_definitions(source: str) -> dict[str, str]:
    body = source.split("\ntasks:\n", 1)[1].split("\nworkflows:\n", 1)[0]
    matches = list(re.finditer(r"(?m)^  ([a-z][a-z0-9-]*):\n", body))
    return {
        match[1]: body[match.start():matches[index + 1].start() if index + 1 < len(matches) else len(body)].rstrip() + "\n"
        for index, match in enumerate(matches)
    }


def plain_workflow(source: str, name: str) -> list[str]:
    workflows = source.split("\nworkflows:\n", 1)[1]
    match = re.search(
        rf"(?ms)^  {re.escape(name)}:\n(?P<body>.*?)(?=^  [a-z][a-z0-9-]*:|\Z)", workflows,
    )
    if match is None:
        raise ValueError(f"DPF template is missing the plain workflow {name}")
    tasks = []
    for line in match["body"].splitlines():
        if not line.strip() or line.lstrip().startswith("#"):
            continue
        entry = re.fullmatch(r" {2,4}- ([a-z][a-z0-9-]*)", line)
        if entry is None:
            raise ValueError(f"DPF template workflow {name} must contain only plain task names")
        tasks.append(entry[1])
    return tasks


def ordered(tasks: list[str], before: str, after: str) -> None:
    if before not in tasks or after not in tasks or tasks.index(before) >= tasks.index(after):
        raise ValueError(f"DPF template must run {before} before {after}")


def dpf_workflow_sources(examples: Path, host_arch: str, vm_binary_path: str) -> dict[str, str]:
    source = (examples / DPF_TEMPLATE).read_text()
    definitions = task_definitions(source)
    deploy = plain_workflow(source, "deploy-nico-dpf")
    destroy = plain_workflow(source, "destroy-nico-dpf")
    if not deploy or deploy[-1] != "analyze-nico-run":
        raise ValueError("DPF deploy must finish with analyze-nico-run")
    for before, after in (
        ("build-nico-images", "prepare-nico-dpf"),
        ("deploy-nico-microk8s", "prepare-nico-dpf"),
        ("configure-nico", "prepare-nico-dpf"),
        ("install-nico-vm-prereqs", "prepare-nico-dpf"),
        ("prepare-nico-dpf", "deploy-nico-prerequisites"),
        ("deploy-nico-prerequisites", "deploy-nico-core"),
        ("deploy-nico-core", "deploy-nico-vms"),
        ("deploy-nico-vms", "exercise-nico-machine-flow"),
        ("exercise-nico-machine-flow", "provision-nico-dpf"),
    ):
        ordered(deploy, before, after)
    ordered(destroy, "deregister-nico-machines", "destroy-nico-core")
    ordered(destroy, "destroy-nico-core", "destroy-nico-prerequisites")
    ordered(destroy, "destroy-nico-prerequisites", "destroy-nico-vms")
    for task in ("build-nico-images", "prepare-nico-lab-config", "prepare-nico-dpf",
                 "deploy-nico-prerequisites", "deploy-nico-vms", "exercise-nico-machine-flow",
                 "provision-nico-dpf", "destroy-nico-vms"):
        if "    dpf:\n      enabled: true\n" not in definitions[task]:
            raise ValueError(f"DPF template must enable {task}.dpf.enabled")
    if "    install_if_missing: false\n" not in definitions["deploy-nico-microk8s"]:
        raise ValueError("DPF template must reuse existing MicroK8s")
    if "    register_only: true\n" not in definitions["exercise-nico-machine-flow"]:
        raise ValueError("DPF enrollment must stop at Expected Machine registration")
    if "    machines: 3\n    force_inject: 0\n" not in definitions["deploy-nico-vms"]:
        raise ValueError("DPF requires three managed hosts without direct injection")
    if "NICO_SKIP_DPF" in definitions["deploy-nico-prerequisites"]:
        raise ValueError("DPF prerequisites must not opt out of DPF")
    if any(task in deploy + destroy for task in (
        "destroy-nico-microk8s", "destroy-nico-registry", "destroy-nico-lab",
        "uninstall-nico-vm-prereqs", "nico-add-machine-a-tron-instance",
    )):
        raise ValueError("DPF template must retain the host infrastructure and use the modeled fleet")

    # Keep repository/revision selection consistent with the normal generator.
    canonical = task_definitions((examples / "dante-deploy-nico-microk8s.yaml").read_text())
    definitions = {"checkout-nico-source": canonical["checkout-nico-source"], **definitions}
    deploy.insert(0, "checkout-nico-source")
    definitions["build-nico-images"], count = re.subn(
        r"(?m)^    target: images-arm64$",
        f"    target: {'images-arm64' if host_arch == 'arm64' else 'images-all'}",
        definitions["build-nico-images"],
    )
    if count != 1:
        raise ValueError("DPF template must declare its ARM64 image build target")
    definitions["install-nico-vm-prereqs"], count = re.subn(
        r"(?m)^    remote_vm_binary_path: .*$",
        lambda _: f"    remote_vm_binary_path: {json.dumps(vm_binary_path)}",
        definitions["install-nico-vm-prereqs"],
    )
    if count != 1:
        raise ValueError("DPF template must select an explicit vmctl binary")

    # Preserve the example's guarded cleanup order and attempt diagnostics after
    # failed deployment or teardown. The adapter refuses premature VM cleanup.
    for task in definitions:
        if task.startswith("destroy-nico-") or task == "deregister-nico-machines":
            if "    run_when:" not in definitions[task]:
                definitions[task] = definitions[task].replace(f"  {task}:\n", f"  {task}:\n    run_when: always\n", 1)
    destroy += ["analyze-nico-run"]
    graphs = {
        "dante-deploy-nico-microk8s.yaml": {"deploy-nico-microk8s": deploy},
        "dante-destroy-nico-microk8s.yaml": {"destroy-nico-microk8s": destroy},
        "dante-nico-microk8s.yaml": {"deploy-and-destroy-nico-microk8s": deploy[:-1] + destroy},
    }
    header = source.split("\ntasks:\n", 1)[0]
    outputs = {}
    for filename, workflows in graphs.items():
        used = {task for sequence in workflows.values() for task in sequence}
        missing = used - definitions.keys()
        if missing:
            raise ValueError(f"DPF template is missing task definitions: {sorted(missing)}")
        outputs[filename] = header + "\ntasks:\n" + "\n".join(
            definition for task, definition in definitions.items() if task in used
        ) + "workflows:\n" + "".join(
            f"  {name}:\n" + "".join(f"    - {task}\n" for task in sequence)
            for name, sequence in workflows.items()
        )
    return outputs


def dpf_readme_source(examples: Path) -> str:
    standard = (examples / "NICO_MICROK8S_WORKSPACE.md").read_text()
    bootstrap = "## Prepare a new Ubuntu 22.04 or 24.04 target host\n" + standard.split(
        "## Prepare a new Ubuntu 22.04 or 24.04 target host\n", 1,
    )[1].split("## Generate the workspace\n", 1)[0]
    bootstrap = bootstrap.replace("at least 150 GB", "at least 300 GB")
    bootstrap = bootstrap.replace(
        "Do not preinstall MicroK8s: the\ngenerated workflow sets `install_if_missing: true` and installs it from the\nconfigured snap channel.",
        "DPF uses an existing single-node MicroK8s cluster. The generated workflow\nsets `install_if_missing: false`; prepare the cluster before deployment.",
    )
    bootstrap = bootstrap.replace(
        "Use `--no-vm-lifecycle` only when `/dev/kvm` or `/dev/vhost-vsock` cannot be\nprovided. That reduced graph deploys the NICo control plane and\nMachine-a-Tron, but it does not exercise the managed-host VM lifecycle.",
        "DPF requires the VM lifecycle; `--no-vm-lifecycle` cannot be combined with `--dpf`.",
    )
    return (examples / DPF_README_TEMPLATE).read_text().replace("<!-- NICO_HOST_BOOTSTRAP -->", bootstrap.rstrip())
