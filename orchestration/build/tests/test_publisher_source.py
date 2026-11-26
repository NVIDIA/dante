# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Publication supports historical checkouts and selected blueprint staging."""
import importlib.util
from pathlib import Path
import tempfile
import unittest

path = Path(__file__).resolve().parents[2] / 'blueprints/dsx/assets/ci/dsx-publication/resolve-source-root.py'
spec = importlib.util.spec_from_file_location('publisher_source', path)
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


class PublisherSourceTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name).resolve()

    def test_legacy_checkout_is_preserved(self):
        target = self.root / 'src/dante/go.mod'
        target.parent.mkdir(parents=True)
        target.write_text('module dante\n')
        self.assertEqual(module.resolve(self.root), self.root)
        self.assertFalse((self.root / '.build').exists())

    def test_blueprint_uses_its_own_assembler(self):
        manifest = self.root / 'blueprints/dsx/blueprint.yaml'
        manifest.parent.mkdir(parents=True)
        manifest.write_text('{}')
        script = self.root / 'build/assemble.py'
        script.parent.mkdir()
        script.write_text("from pathlib import Path\np=Path('.build/dsx/src/dante/go.mod')\np.parent.mkdir(parents=True, exist_ok=True)\np.write_text('module dante\\n')\n")
        self.assertEqual(module.resolve(self.root), self.root / '.build/dsx')

    def test_nested_orchestration_checkout_uses_its_selected_assembler(self):
        source = self.root / 'orchestration'
        manifest = source / 'blueprints/dsx/blueprint.yaml'
        manifest.parent.mkdir(parents=True)
        manifest.write_text('{}')
        script = source / 'build/assemble.py'
        script.parent.mkdir()
        script.write_text("from pathlib import Path\np=Path('.build/dsx/src/dante/go.mod')\np.parent.mkdir(parents=True, exist_ok=True)\np.write_text('module dante\\n')\n")
        self.assertEqual(module.resolve(self.root), source / '.build/dsx')
        self.assertEqual(module.resolve(source), source / '.build/dsx')

    def test_incomplete_new_layout_cannot_fall_back_to_legacy(self):
        manifest = self.root / 'blueprints/dsx/blueprint.yaml'
        manifest.parent.mkdir(parents=True)
        manifest.write_text('{}')
        with self.assertRaisesRegex(ValueError, 'assembler'):
            module.resolve(self.root)

    def test_invalid_checkout_is_rejected(self):
        with self.assertRaisesRegex(ValueError, 'Go module'):
            module.resolve(self.root)
