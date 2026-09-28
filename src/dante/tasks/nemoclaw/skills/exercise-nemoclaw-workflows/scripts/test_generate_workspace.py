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
)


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


if __name__ == "__main__":
    unittest.main()
