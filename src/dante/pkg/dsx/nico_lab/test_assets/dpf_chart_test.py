# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Render the packaged chart's endpoint and existing configuration contracts."""
import importlib.util
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import tomllib
import unittest
import yaml

adapter_path, fixture = map(Path, [sys.argv.pop(1), sys.argv.pop(1)])
spec = importlib.util.spec_from_file_location("adapter", adapter_path)
adapter = importlib.util.module_from_spec(spec)
spec.loader.exec_module(adapter)


class ChartTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.chart = Path(temporary.name) / "chart"
        shutil.copytree(fixture, self.chart)

    def render(self, values):
        path = self.chart.parent / "values.yaml"
        path.write_text(yaml.safe_dump(values))
        result = subprocess.run(["helm", "template", "agent", str(self.chart), "-f", str(path)],
                                capture_output=True, text=True, timeout=10, check=True)
        return {v["kind"]: v for v in yaml.safe_load_all(result.stdout) if v}

    def test_default_is_unchanged(self):
        before = self.render({})
        adapter.configure(self.chart)
        self.assertEqual(self.render({}), before)

    def test_endpoint_combines_with_signing_and_network_configuration(self):
        adapter.configure(self.chart)
        for extras in [{}, {"fmds": {"sign_proxy_url": "https://signer.example"},
                            "supplementalNetworkConfig": {"name": "operator-network"}}]:
            with self.subTest(extras=extras):
                values = {**extras, "forgeSystem": {"apiServer": "https://carbide-api.forge:1079"}}
                rendered = self.render(values)
                config = tomllib.loads(rendered["ConfigMap"]["data"]["config.toml"])
                self.assertEqual(config["forge-system"]["api-server"], values["forgeSystem"]["apiServer"])
                if extras:
                    self.assertEqual(config["machine-identity"]["sign-proxy-url"], "https://signer.example")
                    self.assertEqual(config["network"]["supplemental-config-path"],
                                     "/etc/forge/supplemental-network-config/supplemental.json")
                pod = rendered["DaemonSet"]["spec"]["template"]
                container = pod["spec"]["containers"][0]
                self.assertEqual(container["args"], ["--config-path=/etc/forge/config.toml", "run"])
                self.assertEqual(container["volumeMounts"][0]["mountPath"], "/etc/forge/config.toml")
                self.assertTrue(container["volumeMounts"][0]["readOnly"])
                self.assertEqual(pod["spec"]["volumes"][0]["configMap"]["name"], rendered["ConfigMap"]["metadata"]["name"])
                values["forgeSystem"]["apiServer"] = "https://another-core.example:1079"
                changed = self.render(values)["DaemonSet"]["spec"]["template"]
                self.assertNotEqual(pod["metadata"]["annotations"], changed["metadata"]["annotations"])

    def test_existing_config_without_endpoint_is_unchanged(self):
        values = {"fmds": {"sign_proxy_url": "https://signer.example"}}
        before = self.render(values)
        adapter.configure(self.chart)
        self.assertEqual(self.render(values), before)

    def test_changed_chart_fails_before_writing(self):
        path = self.chart / "templates/daemonset.yaml"
        path.write_text(path.read_text().replace("$agentConfigEnabled :=", "$newConfigSwitch :="))
        before = {p: p.read_bytes() for p in self.chart.rglob("*") if p.is_file()}
        with self.assertRaisesRegex(ValueError, "unsupported DPU-agent chart"):
            adapter.configure(self.chart)
        self.assertEqual({p: p.read_bytes() for p in before}, before)


if __name__ == "__main__":
    unittest.main()
