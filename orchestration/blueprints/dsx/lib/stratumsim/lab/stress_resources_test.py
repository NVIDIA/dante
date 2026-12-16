# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import tempfile
import unittest
from pathlib import Path

from stress_resources import DATABASE_RESOURCES, REST_DATABASE, apply_initial_stress_resources, apply_nvl72_postgres_cpu


class InitialResourcesTest(unittest.TestCase):
    def fixture(self, root):
        for relative, prefix, baseline, _ in DATABASE_RESOURCES:
            path = root / relative
            path.parent.mkdir(parents=True, exist_ok=True)
            lines = ["# preserved\n"]
            for i, key in enumerate(prefix):
                lines.append("  " * i + key + ":\n")
            for group, values in baseline.items():
                lines.append("  " * len(prefix) + group + ":\n")
                for key, value in values.items():
                    lines.append("  " * (len(prefix) + 1) + key + ': "' + value + '" # retained\n')
            path.write_text("".join(lines) + "unrelated: unchanged\n")

    def test_resources_idempotent_and_preserve_comments(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            self.fixture(root)
            apply_initial_stress_resources(root)
            first = [(root / row[0]).read_text() for row in DATABASE_RESOURCES]
            self.assertIn('memory: "32Gi" # retained', first[0])
            self.assertIn('cpu: "1" # retained', first[1])
            self.assertTrue(all(s.startswith("# preserved\n") and s.endswith("unrelated: unchanged\n") for s in first))
            apply_initial_stress_resources(root)
            self.assertEqual(first, [(root / row[0]).read_text() for row in DATABASE_RESOURCES])

    def test_nvl72_updates_only_stock_rest_database_cpu(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            self.fixture(root)
            core = root / DATABASE_RESOURCES[0][0]
            rest = root / REST_DATABASE[0]
            core_before, rest_before = core.read_text(), rest.read_text()
            expected = rest_before.replace('cpu: "250m"', 'cpu: "1"').replace('cpu: "500m"', 'cpu: "2"')
            for _ in range(2):
                apply_nvl72_postgres_cpu(root)
                self.assertEqual(rest.read_text(), expected)
                self.assertEqual(core.read_text(), core_before)
            custom = rest_before.replace('cpu: "500m"', 'cpu: "4"')
            rest.write_text(custom)
            apply_nvl72_postgres_cpu(root)
            self.assertEqual(rest.read_text(), custom)

    def test_all_files_validated_before_any_write(self):
        for replacement in ('cpu: "custom"', 'cpu: "250m"\n            cpu: "250m"'):
            with self.subTest(replacement=replacement), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                self.fixture(root)
                first = root / DATABASE_RESOURCES[0][0]
                before = first.read_text()
                second = root / DATABASE_RESOURCES[1][0]
                second.write_text(second.read_text().replace('cpu: "250m"', replacement))
                with self.assertRaises(ValueError):
                    apply_initial_stress_resources(root)
                self.assertEqual(first.read_text(), before)

    def test_symlink_rejected(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            self.fixture(root)
            target = root / DATABASE_RESOURCES[1][0]
            source = target.with_suffix(".real")
            target.rename(source)
            target.symlink_to(source)
            with self.assertRaises(ValueError):
                apply_initial_stress_resources(root)


if __name__ == "__main__":
    unittest.main()
