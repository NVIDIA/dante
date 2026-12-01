# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import json
import re
import subprocess
try:
    import tomllib
except ModuleNotFoundError:  # Ubuntu 22.04 uses Python 3.10.
    import tomli as tomllib


def trust_local_plugin_registry(site, registry, inherited):
    """Add one authority to the effective site policy, preserving other TOML."""
    section = "machine_validation_config"
    key = "approved_plugin_registries"
    config = tomllib.loads(site)
    policy = config.setdefault(section, {})
    existing = policy[key] if key in policy else inherited()
    if not isinstance(existing, list) or not all(isinstance(v, str) for v in existing):
        raise ValueError("approved_plugin_registries must be a list of registry addresses")
    if any(v.lower() == registry.lower() for v in existing):
        return site

    header = re.search(r"(?m)^[ \t]*\[machine_validation_config\][ \t]*(?:#[^\n]*)?$", site)
    if header is None:
        site += "\n[machine_validation_config]\n"
        start = len(site)
    else:
        start = header.end()
    if key in policy:
        # Insert inside the existing array to retain multiline entries and comments.
        match = re.search(r"(?m)^[ \t]*approved_plugin_registries[ \t]*=[ \t]*\[", site[start:])
        if not match:
            raise ValueError("unable to locate the configured registry array")
        pos = start + match.end()
        site = site[:pos] + json.dumps(registry) + (", " if existing else "") + site[pos:]
        policy[key] = [registry, *existing]
    else:
        policy[key] = [*existing, registry]
        site = site[:start] + "\n" + key + " = " + json.dumps(policy[key]) + "\n" + site[start:]
    if tomllib.loads(site) != config:
        raise ValueError("unexpected change to NICo site policy")
    return site


def configure_local_plugin_registry(root, registry):
    import yaml

    file = root / "helm-prereqs/values/nico-core.yaml"
    original = file.read_text()
    values = yaml.safe_load(original)
    api = values["nico-api"]
    site = api["siteConfig"]["nicoApiSiteConfig"]

    def inherited():
        # An absent site array inherits the base TOML, which can itself be
        # overridden via configFiles.nicoApiConfig in the NICo Helm values.
        chart = root / "helm/charts/nico-api"
        defaults = yaml.safe_load((chart / "values.yaml").read_text())
        config_files = {**(defaults.get("configFiles") or {}), **(api.get("configFiles") or {})}
        base = config_files.get("nicoApiConfig")
        if not base:
            template = (chart / "files/carbide-api-config.toml").read_text()
            if "approved_plugin_registries" not in template:
                return []
            # Resolve Helm expressions before interpreting an inherited array.
            result = subprocess.run(
                ["helm", "template", "nico", str(chart), "--show-only", "templates/configmap.yaml",
                 "-f", "-", "--set", "global.image.repository=local/nico,global.image.tag=local"],
                input=json.dumps({**api, "global": {**values.get("global", {}), **api.get("global", {})}}),
                capture_output=True, text=True, check=True)
            base = next(doc["data"]["nico-api-config.toml"] for doc in yaml.safe_load_all(result.stdout)
                        if doc and "nico-api-config.toml" in doc.get("data", {}))
        return tomllib.loads(base).get("machine_validation_config", {}).get("approved_plugin_registries", [])

    updated = trust_local_plugin_registry(site, registry, inherited)
    if site == updated:
        return
    # Replace only this block scalar, preserving Helm comments and other values.
    node = yaml.compose(original)
    for name in ("nico-api", "siteConfig", "nicoApiSiteConfig"):
        (key_node, node), = [(k, v) for k, v in node.value if k.value == name]
    indent = " " * (key_node.start_mark.column + 2)
    block = "|\n" + "".join(indent + line + "\n" if line else "\n" for line in updated.splitlines())
    result = original[:node.start_mark.index] + block + original[node.end_mark.index:]
    api["siteConfig"]["nicoApiSiteConfig"] = updated
    if yaml.safe_load(result) != values:
        raise ValueError("unexpected change to NICo Helm values")
    file.write_text(result)
