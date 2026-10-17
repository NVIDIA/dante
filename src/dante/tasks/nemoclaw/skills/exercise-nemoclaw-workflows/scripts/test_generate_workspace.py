#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Regression coverage for provider-specific benchmark request controls."""

import unittest

from generate_workspace import (
    AGENT_CONFIGS,
    PROFILES,
    provider_config_for_profile,
    render_aiperf_direct_target,
    render_aiperf_target,
    render_dante_yaml,
    render_all_yaml,
)


class ContextWindowTest(unittest.TestCase):
    def test_vllm_context_tracks_runtime_override(self):
        profile = dict(PROFILES["spark2"], vllm_max_model_len=32768)
        self.assertEqual(provider_config_for_profile("vllm", profile)["openclaw_context_window"], 32768)

    def test_nim_context_matches_generated_runtime(self):
        for profile in PROFILES.values():
            expected = 131072 if profile["is_csp"] else 65536
            self.assertEqual(provider_config_for_profile("nim", profile)["openclaw_context_window"], expected)


class OllamaRequestControlsTest(unittest.TestCase):
    def test_default_model_preserves_literal_none_on_direct_target_only(self):
        config = provider_config_for_profile("ollama", PROFILES["spark2"])
        self.assertEqual(config["direct_extra_args"], ["--use-legacy-max-tokens"])
        self.assertEqual(config["direct_request_body_overrides"], {"reasoning_effort": "none"})
        direct = render_aiperf_direct_target(config)
        self.assertIn('reasoning_effort: "none"', direct)
        self.assertNotIn("--extra-inputs", direct)
        for agent in AGENT_CONFIGS.values():
            self.assertNotIn("reasoning_effort", render_aiperf_target(config, agent))

    def test_other_ollama_models_keep_cap_without_reasoning_override(self):
        profile = dict(PROFILES["spark2"], ollama_model="other-model")
        config = provider_config_for_profile("ollama", profile)
        self.assertEqual(config["direct_extra_args"], ["--use-legacy-max-tokens"])
        self.assertNotIn("reasoning_effort", render_aiperf_direct_target(config))


class DemoAgentBudgetTest(unittest.TestCase):
    def test_demo_budget_survives_provider_and_all_workflow_generation(self):
        import yaml
        for profile in PROFILES.values():
            for agent in AGENT_CONFIGS:
                configs = [render_all_yaml(profile, agent, "demo")]
                configs.extend(
                    render_dante_yaml(profile, provider, agent, "demo")
                    for provider in ("ollama", "vllm", "nim")
                )
                for rendered in configs:
                    config = yaml.safe_load(rendered)
                    perf = config["tasks"]["aiperf"]
                    # The old 16-token demo cap can truncate OpenClaw tool calls.
                    self.assertGreaterEqual(min(perf["output_tokens"]), 128)
                    self.assertEqual(perf["request_count"], 1)
                    self.assertFalse(perf["streaming"])
                    effective_configs = [perf] if perf["targets"] else []
                    for steps in config["workflows"].values():
                        if isinstance(steps, list):
                            for step in steps:
                                if isinstance(step, dict) and step.get("name") == "aiperf":
                                    effective_configs.append(dict(perf, **step.get("config", {})))
                    self.assertTrue(effective_configs)
                    for effective in effective_configs:
                        self.assertGreaterEqual(min(effective["output_tokens"]), 128)
                        self.assertEqual(
                            {target["group"] for target in effective["targets"].values()},
                            {"direct", "agent"},
                        )


class ManagedCLIAdminPolicyTest(unittest.TestCase):
    def test_generated_workspaces_declare_unattended_cli_authorization(self):
        import yaml
        for profile in ("spark1", "spark2", "csp"):
            for provider in ("ollama", "vllm", "nim"):
                for perf in ("demo", "spark-balanced"):
                    config = yaml.safe_load(render_dante_yaml(PROFILES[profile], provider, "nemoclaw", perf))
                    self.assertEqual(config["tasks"]["deploy-nemoclaw"]["openclaw_cli_admin_policy"], "managed-local-cli")
            config = yaml.safe_load(render_all_yaml(PROFILES[profile], "nemoclaw", "demo"))
            self.assertEqual(config["tasks"]["deploy-nemoclaw"]["openclaw_cli_admin_policy"], "managed-local-cli")


class ModelAlignmentTest(unittest.TestCase):
    def test_spark_runtime_agent_and_benchmark_models_match(self):
        import yaml
        for name in ("spark1", "spark2"):
            for provider in ("ollama", "vllm", "nim"):
                for agent in ("nemoclaw", "nemohermes"):
                    config = yaml.safe_load(render_dante_yaml(PROFILES[name], provider, agent, "demo"))
                    tasks = config["tasks"]
                    model = tasks[f"deploy-{agent}"]["inference_model"]
                    self.assertIn("3.5", model)
                    runtime = tasks[f"deploy-{provider}"]
                    if provider == "ollama":
                        self.assertEqual(runtime["preload_models"], [model])
                    elif provider == "vllm":
                        self.assertEqual(runtime["vllm_args"]["model"], model)
                        self.assertEqual(runtime["vllm_args"]["served_model_name"], model)
                        self.assertEqual(runtime["vllm_args"]["moe_backend"], "marlin")
                        self.assertFalse(runtime["vllm_args"]["default_chat_template_kwargs"]["enable_thinking"])
                    else:
                        self.assertEqual(runtime["model_name"], model)
                        self.assertEqual(runtime["nim_served_model_name"], model)
                        self.assertIn("nemotron_v3", runtime["container_env"]["NIM_PASSTHROUGH_ARGS"])
                    direct = tasks["aiperf"]["targets"][f"{provider}-direct"]
                    self.assertEqual(direct["models"], [model])
                    self.assertIn("3.5-Lightning", direct["tokenizer"])

    def test_csp_keeps_its_smaller_hardware_specific_models(self):
        import yaml
        for provider in ("ollama", "vllm", "nim"):
            config = yaml.safe_load(render_dante_yaml(PROFILES["csp"], provider, "nemoclaw", "demo"))
            tasks = config["tasks"]
            model = tasks["deploy-nemoclaw"]["inference_model"]
            self.assertNotIn("3.5", model)
            self.assertEqual(tasks["aiperf"]["targets"][f"{provider}-direct"]["models"], [model])
            self.assertNotIn("moe_backend", tasks["deploy-vllm"]["vllm_args"])
            self.assertNotIn("NIM_PASSTHROUGH_ARGS", tasks["deploy-nim"]["container_env"])


class CacheLifecycleTest(unittest.TestCase):
    def test_generated_destroy_and_purge(self):
        import yaml
        for profile in ("spark1", "spark2"):
            for agent in ("nemoclaw", "nemohermes"):
                for render in (
                    lambda: render_dante_yaml(PROFILES[profile], "ollama", agent, "spark-balanced"),
                    lambda: render_all_yaml(PROFILES[profile], agent, "spark-balanced"),
                ):
                    config = yaml.safe_load(render())
                    task = config["tasks"]["destroy-nemoclaw"]
                    self.assertFalse(task["remove_install_dir"])
                    self.assertFalse(task["remove_docker_images"])
                    self.assertFalse(task["purge_cache"])
                    self.assertTrue(task["remove_related_docker_artifacts"])
                    for name, steps in config["workflows"].items():
                        if not name.startswith(("destroy-", "purge-")):
                            continue
                        steps = [s.strip() for s in steps.split(",")] if isinstance(steps, str) else steps
                        names = [s if isinstance(s, str) else s["name"] for s in steps]
                        self.assertEqual(names[0], "archive-nemoclaw-run", name)
                        if name.startswith("purge-"):
                            invocation = next(s for s in steps if s["name"] == f"destroy-{agent}")
                            self.assertTrue(invocation["config"]["purge_cache"])

    def test_default_destroy_is_distinct_from_purge(self):
        import yaml
        config = yaml.safe_load(render_all_yaml(PROFILES["spark2"], "nemoclaw", "demo", deploy_name="deploy", destroy_name="destroy"))
        destroy = config["workflows"]["destroy"]
        purge = config["workflows"]["purge"]
        self.assertFalse(any(step.get("config", {}).get("purge_cache") for step in destroy))
        self.assertTrue(any(step.get("config", {}).get("purge_cache") for step in purge))
        self.assertEqual(config["tasks"]["aiperf"]["request_count"], 1)
        self.assertFalse(config["tasks"]["aiperf"]["pull_container_image"])
        self.assertFalse(config["tasks"]["aiperf"]["streaming"])

    def test_cloud_destroy_still_deprovisions(self):
        import yaml
        config = yaml.safe_load(render_all_yaml(PROFILES["csp"], "nemoclaw", "spark-balanced"))
        names = [s["name"] for s in config["workflows"]["destroy-nemoclaw-all"]]
        self.assertEqual(names, ["provision-nemoclaw-vm", "archive-nemoclaw-run", "deprovision-nemoclaw-vm"])


if __name__ == "__main__":
    unittest.main()
