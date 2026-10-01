# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Separate NICo/StratumSIM workspace renderer; legacy graphs are not transformed."""
import re
import shlex
import json
import hashlib
from pathlib import Path

from generate_workspace import (
    WORKFLOW_FILES as LEGACY_FILES, ALL_VM_LIFECYCLE_STAGES,
    apply_minimum_disk_gb, render_workflow, resolve_git_sha, resolve_ssh_key_path,
    set_scalar, DEFAULT_IMAGE_REPOSITORY, DEFAULT_CHART_REPOSITORY,
)

WORKFLOW_FILES = ("dante-deploy-nico-stratumsim.yaml", "dante-destroy-nico-stratumsim.yaml")
FORBIDDEN = (*ALL_VM_LIFECYCLE_STAGES, "nico-add-machine-a-tron-instance",
             "destroy-nico-machine-a-tron", "populate-mock-aifactory-data",
             "destroy-mock-aifactory-data", "nico/machine-a-tron", "nico-mat")


def validate(text, deploy):
    for task in FORBIDDEN:
        if task in text:
            raise ValueError("StratumSIM-only template contains excluded component: " + task)
    required = ["  block_on_exit: always", "  visualizer:\n    enabled: true", "    host: 0.0.0.0"]
    if deploy:
        required += ["    include_machine_a_tron: false", "    expected_machine_count: 1",
                     "    simulate_host_lifecycle: true", "    recreate_linked_machine: false",
                     "    - deploy-nico-stratum-sim", "    - integrate-nico-stratum-sim"]
    else:
        required += ["    - destroy-nico-stratum-sim"]
    for setting in required:
        if setting not in text:
            raise ValueError("StratumSIM-only template missing " + setting.strip())


def generate_stratumsim_workspace(args):
    if args.no_vm_lifecycle:
        raise ValueError("--stratumsim-only is separate from --no-vm-lifecycle; do not combine them")
    output = args.output.expanduser().resolve()
    if any((output / name).exists() for name in LEGACY_FILES):
        raise ValueError("refusing a mixed legacy/StratumSIM workspace; select a new output directory")
    destinations = (*WORKFLOW_FILES, "README.md")
    if not args.force and any((output / name).exists() for name in destinations):
        raise FileExistsError("refusing to overwrite an existing StratumSIM workspace without --force")
    source = args.dante_repo.resolve() / "docs/examples/dsx/stratumsim"
    sha = resolve_git_sha(args.repository, args.revision, args.git_sha)
    key = resolve_ssh_key_path(args.ssh_key_path)
    image = getattr(args, "stratumsim_image", None)
    source_revision = getattr(args, "stratumsim_source_revision", None)
    source_repository = getattr(args, "stratumsim_source_repository", None)
    if image and ("@" in image or not source_revision):
        raise ValueError("a custom StratumSIM image requires a tag and matching --stratumsim-source-revision for source fallback")
    if source_revision and not re.fullmatch(r"[a-f0-9]{40}", source_revision):
        raise ValueError("--stratumsim-source-revision must be a full immutable source commit")
    dataset_file = getattr(args, "stratumsim_dataset_file", None)
    racks = getattr(args, "stratumsim_dataset_racks", None)
    performance_profile = getattr(args, "stratumsim_dataset_performance_profile", None)
    if performance_profile and (not dataset_file or performance_profile not in ("standard", "stress")):
        raise ValueError("dataset performance profile requires a dataset file and standard or stress")
    if racks and (not dataset_file or len(racks) != len(set(racks)) or
                  (racks != ["*"] and any(not re.fullmatch(r"[a-z0-9][a-z0-9-]*", rack) for rack in racks))):
        raise ValueError("dataset rack selection requires unique rack labels or a single '*' and a dataset file")
    if dataset_file:
        path = Path(dataset_file)
        if path.is_absolute() or ".." in path.parts or path.suffix.lower() not in (".yaml", ".yml") or any(c in dataset_file for c in "\r\n\\"):
            raise ValueError("StratumSIM dataset file must be a workspace-relative YAML path without traversal")
        namespace = "stratumsim-dataset-" + hashlib.sha256(args.workspace_name.encode()).hexdigest()[:10]
    if image and ("/" not in image or not re.fullmatch(r"[a-z0-9][a-z0-9./:_-]*(?::(?!latest$)[A-Za-z0-9_][A-Za-z0-9_.-]*|@sha256:[a-f0-9]{64})", image)):
        raise ValueError("StratumSIM image requires a registry path and an explicit version tag")
    files = {}
    for name in WORKFLOW_FILES:
        text = render_workflow((source / name).read_text(), args.visualizer_port, args.openapi_port,
                               args.kubernetes_proxy_port, args.workspace_name,
                               args.target_host, args.remote_user, args.repository, args.revision, sha, key)
        text = set_scalar(text, ("global", "image_registry", "repository"), getattr(args, "image_repository", DEFAULT_IMAGE_REPOSITORY))
        text = set_scalar(text, ("global", "chart_registry", "repository"), getattr(args, "chart_repository", DEFAULT_CHART_REPOSITORY))
        if name == WORKFLOW_FILES[0]:
            if source_revision:
                text = set_scalar(text, ("tasks", "deploy-nico-stratum-sim", "build", "revision"), source_revision)
                if not image:
                    text = set_scalar(text, ("tasks", "deploy-nico-stratum-sim", "image_registry", "images", "stratumsim", "tag"), source_revision[:12])
                    text, count = re.subn(r"(?m)^(    image: [^\n]+/dante/stratumsim:)[^\n]+$",
                                          lambda match: match[1] + source_revision[:12], text)
                    if count != 1:
                        raise ValueError("expected exactly one source-derived StratumSIM image in the deploy template")
            if source_repository:
                text = set_scalar(text, ("tasks", "deploy-nico-stratum-sim", "build", "repository"), source_repository)
        text, user_count = re.subn(r'(?m)^  user: ""$',
                                  "  user: " + json.dumps(args.remote_user), text)
        if user_count != 1:
            raise ValueError("expected one SSH username in the StratumSIM template")
        text = re.sub(r"(?m)^(      local_port: |    remote_forward_port: )18089$",
                      lambda match: match[1] + str(args.stratumsim_proxy_port), text)
        if image and name == WORKFLOW_FILES[0]:
            text, count = re.subn(r"(?m)^    image: [^\n]+/dante/stratumsim:[^\n]+$", "    image: " + image, text)
            if count != 1:
                raise ValueError("expected exactly one StratumSIM image in the deploy template")
            repository, tagged = image.rsplit("/", 1)
            image_path, tag = tagged.rsplit(":", 1)
            text = set_scalar(text, ("tasks", "deploy-nico-stratum-sim", "image_registry", "images", "stratumsim", "repository"), repository)
            text = set_scalar(text, ("tasks", "deploy-nico-stratum-sim", "image_registry", "images", "stratumsim", "path"), image_path)
            text = set_scalar(text, ("tasks", "deploy-nico-stratum-sim", "image_registry", "images", "stratumsim", "tag"), tag)
        if args.minimum_disk_gb is not None:
            text = apply_minimum_disk_gb(name, text, args.minimum_disk_gb)
        validate(text, name == WORKFLOW_FILES[0])
        if dataset_file:
            text = re.sub(r"(?m)^(    (?:namespace|stratumsim_namespace): |      - (?:name: )?)stratumsim$", lambda m: m[1] + namespace, text)
            if name == WORKFLOW_FILES[0]:
                if performance_profile:
                    text = text.replace("  integrate-nico-stratum-sim:\n", "  integrate-nico-stratum-sim:\n    dataset_performance_profile: " + performance_profile + "\n", 1)
                if performance_profile == "stress":
                    prepare = "    prepare-nico-lab-config:\n"
                    if text.count(prepare) != 1:
                        raise ValueError("expected one dedicated lab preparation task")
                    text = text.replace(prepare, prepare + "      stratumsim_dataset_performance_profile: stress\n", 1)
                    marker = "        unbound.enabled: false\n"
                    if text.count(marker) != 1:
                        raise ValueError("expected one NICo Core values block for stress CPU allowance")
                    text = text.replace(marker, marker + "        nico-api.resources.limits.cpu: 8\n"
                                        "        nico-api.terminationGracePeriodSeconds: 30\n", 1)
                    agent = re.search(r"(?ms)^    deploy-nico-site-agent:\n.*?(?=^ {2,4}\S|\Z)", text)
                    if not agent or agent[0].count("      values:\n") != 1:
                        raise ValueError("expected one site-agent values block for stress inventory cadence")
                    agent_body = agent[0].replace("      values:\n", "      values:\n        envConfig.TEMPORAL_INVENTORY_SCHEDULE: '@every 30s'\n"
                                                "        resources.requests.cpu: 500m\n"
                                                "        resources.requests.memory: 256Mi\n"
                                                "        resources.limits.cpu: 2\n"
                                                "        resources.limits.memory: 1Gi\n", 1)
                    text = text[:agent.start()] + agent_body + text[agent.end():]
                    # Stress runs are benchmarks: fail once, with one shared
                    # enrollment/UI budget rather than hiding failed attempts.
                    section = re.search(r"(?ms)^  integrate-nico-stratum-sim:\n.*?(?=^  \S|\Z)", text)
                    if not section:
                        raise ValueError("missing dataset integration task")
                    body = re.sub(r"(?m)^    max_retries: \d+$", "    max_retries: 1", section[0])
                    body = re.sub(r"(?m)^    discovery_timeout_seconds: \d+$", "    discovery_timeout_seconds: 1200", body)
                    text = text[:section.start()] + body + text[section.end():]
                text = text.replace("  deploy-nico-stratum-sim:\n", "  deploy-nico-stratum-sim:\n    dataset_file: " + json.dumps(dataset_file) + "\n", 1)
                if racks:
                    text = text.replace("  integrate-nico-stratum-sim:\n", "  integrate-nico-stratum-sim:\n    dataset_racks: " + json.dumps(racks) + "\n", 1)
        files[name] = text
    readme = (source / "README.md").read_text()
    readme = readme.replace("nico-workspace-1", args.workspace_name).replace("nico-host-1", args.target_host)
    readme = readme.replace("username1", args.remote_user).replace("8888", str(args.visualizer_port))
    readme = readme.replace("@SSH_KEY_MOUNT@", "" if not key else " -v " + shlex.quote(key + ":" + key + ":ro"))
    if dataset_file:
        readme += ("\n## Selected equipment dataset\n\n"
                   "Place your equipment YAML at `" + dataset_file + "` inside this workspace before running DANTE. "
                   "The generator does not copy or publish the dataset. The simulator uses the separate namespace `" + namespace + "`. "
                   "The `deploy-nico-stratum-sim-only` workflow loads and verifies equipment without starting all listeners. "
                   "Loading is not NICo enrollment or UI readiness. Existing single-host deployments are not replaced. "
                   "Dataset integration enrolls the selected rack through isolated identity routing, per-host DHCP/PXE and simulated Scout sessions, "
                   "then verifies managed host and REST/UI resource links. Selection defaults to the first rack; regenerate with `--stratumsim-dataset-racks '*'` to select every rack. "
                   "DANTE sizes the configured aligned boot and tenant network bases for the selected host count, checks overlaps, and preserves a matching loaded network on retries. "
                   "Changing selection on a loaded pilot requires a deliberate reset; it never silently clears simulator state. "
                   "Shared logical resources are created through NICo REST, with a targeted instance per selected compute tray. "
                   "Dataset DHCP uses NICo ACKs and StratumSIM's supported lease-import API; no simulator source patch is required. "
                   "Rack inventory linkage does not prove RMS, switch or power-shelf operational readiness. "
                   "Do not run a full NICo warm destroy merely to validate this loader stage.\n")
    # Prepare every output before replacing anything, so template validation
    # failures leave an existing workspace intact.
    files["README.md"] = readme
    output.mkdir(parents=True, exist_ok=True)
    (output / "reports").mkdir(exist_ok=True)
    for name, text in files.items():
        (output / name).parent.mkdir(parents=True, exist_ok=True)
        (output / name).write_text(text)
    env = output / ".env"
    if not env.exists():
        env.write_text("SSH_USER=\nSSH_PASSWORD=\n")
        env.chmod(0o600)
