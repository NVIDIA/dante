# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Reject ambiguous generated configuration and UI registrations before builds."""
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest

spec = importlib.util.spec_from_file_location('extensions', Path(__file__).resolve().parents[2] / 'engine/tools/generate_extensions.py')
extensions = importlib.util.module_from_spec(spec)
spec.loader.exec_module(extensions)


class ExtensionConflicts(unittest.TestCase):
    def test_configuration_rejects_duplicate_engine_field(self):
        with tempfile.TemporaryDirectory() as directory:
            stage = Path(directory)
            (stage / '.dante').mkdir()
            declaration = {'tasks': {'types': {'Config': 'Enabled *bool `yaml:"enabled"`\n'}, 'imports': {}}}
            (stage / '.dante/configuration.json').write_text(json.dumps(declaration))
            with self.assertRaisesRegex(ValueError, 'field conflict'):
                extensions.generate_configuration(stage, {'configuration': {'tasks': {'types': {'Config': 'Enabled string\n'}}}})

    def test_ui_rejects_reserved_and_duplicate_keys(self):
        for views in ([{'key': 'logs'}], [{'key': 'example', 'label': 'Example', 'module': './extensions/example'}, {'key': 'example'}]):
            with self.subTest(views=views), tempfile.TemporaryDirectory() as directory:
                stage = Path(directory)
                (stage / 'src/report-visualizer/src').mkdir(parents=True)
                with self.assertRaisesRegex(ValueError, 'view key conflict'):
                    extensions.generate_ui(stage, {'ui': views})
                self.assertFalse((stage / 'src/report-visualizer/src/extensions.generated.ts').exists())

    def test_stats_panel_keys_cannot_collide(self):
        with tempfile.TemporaryDirectory() as directory:
            stage = Path(directory)
            (stage / 'src/report-visualizer/src').mkdir(parents=True)
            panel = {'key': 'metrics', 'module': './extensions/example', 'metricPrefix': 'example'}
            with self.assertRaisesRegex(ValueError, 'panel key conflict'):
                extensions.generate_ui(stage, {'stats_panels': [panel, panel]})


if __name__ == '__main__':
    unittest.main()
