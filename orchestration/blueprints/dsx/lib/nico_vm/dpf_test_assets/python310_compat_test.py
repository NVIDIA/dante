#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Check that the scripts DANTE runs on VM hosts work with Python 3.10.

Ubuntu 22.04 VM hosts run Python 3.10. This test parses every host-side
Python file with the 3.10 grammar, rejects standard-library APIs that Python
3.11 or later added, and requires each tomllib import to fall back to tomli.
It then loads the host TOML users with tomllib removed, as on Python 3.10.
CI also runs this file with the Python 3.10 of an Ubuntu 22.04 container.
"""
import ast
import importlib.util
import os
from pathlib import Path
import re
import subprocess
import sys
import unittest

sys.dont_write_bytecode = True
HERE = Path(__file__).resolve().parent
NICO_VM = HERE.parent
ASSETS = NICO_VM / 'assets'
REPOSITORY = HERE.parents[5]

# Trees whose Python runs on the VM host (or on BMCs and guests that DANTE
# builds from Ubuntu 22.04), plus the bundle consumer and the NVCF sample.
ROOTS = [
    ASSETS / 'adapter',
    ASSETS / 'nico-local',
    ASSETS / 'nico-e2e',
    ASSETS / 'reference/examples',
    ASSETS / 'reference/stock/examples',
    ASSETS / 'reference/devices/rshim',
    REPOSITORY / 'src/vm/devices/rshim',
    REPOSITORY / 'ci/dsx-publication',
    REPOSITORY / 'src/dante/pkg/nvcf_sample',
]

# Files that never run on a Python 3.10 host. Each entry states where it runs.
EXCLUDED = {
    # Upstream profile test; DANTE does not run it.
    'reference/stock/examples/nico-local/rshim/profile-test.py',
}


def relative(path):
    try:
        return path.relative_to(ASSETS).as_posix()
    except ValueError:
        return path.relative_to(REPOSITORY).as_posix()


def is_test(path):
    parts = path.relative_to(REPOSITORY).parts
    return 'tests' in parts or path.name.startswith('test_') or path.stem.endswith('_test')


def host_python_files():
    for root in ROOTS:
        for path in sorted(root.rglob('*.py')):
            if not is_test(path) and relative(path) not in EXCLUDED:
                yield path


def host_shell_files():
    for root in ROOTS:
        for path in sorted(root.rglob('*')):
            if path.is_file() and (path.suffix == '.sh' or (not path.suffix and path.read_bytes()[:2] == b'#!')):
                if not is_test(path) and relative(path) not in EXCLUDED:
                    yield path


# Names that only Python 3.11 or later provides, by module.
NEW_ATTRIBUTES = {
    'hashlib': {'file_digest'},
    'datetime': {'UTC'},
    'enum': {'StrEnum', 'ReprEnum', 'verify', 'EnumCheck'},
    'asyncio': {'TaskGroup', 'timeout', 'Runner'},
    'typing': {'Self', 'LiteralString', 'Never', 'assert_never', 'reveal_type', 'TypeVarTuple', 'Unpack'},
    'itertools': {'batched'},
    'contextlib': {'chdir'},
    'operator': {'call'},
}
NEW_BUILTINS = {'ExceptionGroup', 'BaseExceptionGroup'}
NEW_MODULES = {'tomllib', 'wsgiref.types'}


def guarded(node, parents):
    """Report whether an import sits in a try that falls back on ModuleNotFoundError."""
    for parent in reversed(parents):
        if isinstance(parent, ast.Try) and node in [child for statement in parent.body for child in ast.walk(statement)]:
            for handler in parent.handlers:
                names = handler.type.elts if isinstance(handler.type, ast.Tuple) else [handler.type]
                if any(isinstance(name, ast.Name) and name.id in ('ModuleNotFoundError', 'ImportError') for name in names):
                    return True
    return False


def python310_problems(source, name):
    try:
        tree = ast.parse(source, name, feature_version=(3, 10))
    except SyntaxError as error:
        return [f'{name}:{error.lineno}: not Python 3.10 syntax: {error.msg}']
    problems = []
    parents = []

    def visit(node):
        line = f'{name}:{getattr(node, "lineno", 0)}'
        if type(node).__name__ == 'TryStar':
            problems.append(f'{line}: except* needs Python 3.11')
        if isinstance(node, ast.Import):
            for alias in node.names:
                if alias.name in NEW_MODULES and not guarded(node, parents):
                    problems.append(f'{line}: import {alias.name} needs Python 3.11 without a fallback')
        if isinstance(node, ast.ImportFrom) and node.module:
            if node.module in NEW_MODULES and not guarded(node, parents):
                problems.append(f'{line}: from {node.module} needs Python 3.11 without a fallback')
            for alias in node.names:
                if alias.name in NEW_ATTRIBUTES.get(node.module, ()):
                    problems.append(f'{line}: {node.module}.{alias.name} needs Python 3.11')
        if isinstance(node, ast.Attribute) and isinstance(node.value, ast.Name):
            if node.attr in NEW_ATTRIBUTES.get(node.value.id, ()):
                problems.append(f'{line}: {node.value.id}.{node.attr} needs Python 3.11')
        if isinstance(node, ast.Name) and node.id in NEW_BUILTINS:
            problems.append(f'{line}: {node.id} needs Python 3.11')
        parents.append(node)
        for child in ast.iter_child_nodes(node):
            visit(child)
        parents.pop()

    visit(tree)
    return problems


# Inline Python in shell scripts: python3 -c '...' and python3 - <<'TAG' ... TAG.
INLINE_C = re.compile(r"python3\s+-c\s+'([^']*)'")
INLINE_HEREDOC = re.compile(r"python3\b[^\n]*<<-?\s*'?(\w+)'?[^\n]*\n(.*?)\n\1\n", re.S)


def inline_python(source):
    for match in INLINE_C.finditer(source):
        yield source[:match.start()].count('\n') + 1, match[1]
    for match in INLINE_HEREDOC.finditer(source):
        yield source[:match.start()].count('\n') + 2, match[2]


class Python310Tests(unittest.TestCase):
    def test_host_python_uses_only_python310_apis(self):
        files = list(host_python_files())
        self.assertGreater(len(files), 50)
        problems = [problem for path in files
                    for problem in python310_problems(path.read_text(), relative(path))]
        self.assertEqual(problems, [])

    def test_inline_host_python_uses_only_python310_apis(self):
        problems = []
        snippets = 0
        for path in host_shell_files():
            for line, code in inline_python(path.read_text(errors='ignore')):
                snippets += 1
                for problem in python310_problems(code, f'{relative(path)}+{line}'):
                    # Shell may substitute values into -c code; only report
                    # snippets that parse once quoted values are present.
                    if 'not Python 3.10 syntax' not in problem or '$' not in code:
                        problems.append(problem)
        self.assertGreater(snippets, 5)
        self.assertEqual(problems, [])

    def test_checker_rejects_python311_apis(self):
        cases = {
            'import tomllib\n': 'import tomllib',
            'from tomllib import loads\n': 'from tomllib',
            'import hashlib\nhashlib.file_digest(f, "sha256")\n': 'hashlib.file_digest',
            'from hashlib import file_digest\n': 'hashlib.file_digest',
            'raise ExceptionGroup("x", [])\n': 'ExceptionGroup',
            'import datetime\ndatetime.UTC\n': 'datetime.UTC',
            'try:\n    import tomllib\nexcept KeyError:\n    pass\n': 'import tomllib',
        }
        for source, expected in cases.items():
            with self.subTest(source=source):
                problems = python310_problems(source, 'case.py')
                self.assertEqual(len(problems), 1, problems)
                self.assertIn(expected, problems[0])
        self.assertEqual(python310_problems(
            'try:\n    import tomllib\nexcept ModuleNotFoundError:\n    import tomli as tomllib\n', 'case.py'), [])

    def test_host_toml_users_fall_back_to_tomli(self):
        # Remove tomllib as on Python 3.10. Use the installed tomli when there
        # is one (python3-tomli on Ubuntu 22.04); otherwise stand in for it.
        program = r'''
import importlib.util, json, sys
sys.dont_write_bytecode = True
try:
    import tomli
except ModuleNotFoundError:
    import tomllib, types
    tomli = types.ModuleType("tomli")
    tomli.loads, tomli.TOMLDecodeError = tomllib.loads, tomllib.TOMLDecodeError
    sys.modules["tomli"] = tomli
sys.modules["tomllib"] = None

def load(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    module = importlib.util.module_from_spec(spec)
    sys.path.insert(0, str(path.rsplit("/", 1)[0]))
    spec.loader.exec_module(module)
    return module

core = load("core_values", sys.argv[1])
assert core.tomllib is tomli, core.tomllib
retry = load("discovery_retry", sys.argv[2])
chart = load("select_chart", sys.argv[3])
assert chart.tomllib is tomli, chart.tomllib
site = '[dpf.services.doca_hbn]\nhelm_repo_url = "old"  # kept\nhelm_chart = "old"\nhelm_version = "0"\n[other]\nvalue = 1\n'
document = {"kind": "ConfigMap", "data": {"nico-api-site-config.toml": site}}
result = chart.site_config(document, ("https://example.invalid/doca", "doca-hbn", "3.4.0"))
print(json.dumps(tomli.loads(result["data"]["nico-api-site-config.toml"]), sort_keys=True))
'''
        result = subprocess.run(
            [sys.executable, '-c', program, str(ASSETS / 'adapter/core_values.py'),
             str(ASSETS / 'adapter/discovery_retry.py'),
             str(ASSETS / 'reference/examples/nico-local-dpf/hbn/select-chart.py')],
            capture_output=True, text=True, timeout=60, env={**os.environ, 'PYTHONDONTWRITEBYTECODE': '1'})
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(result.stdout.strip(),
            '{"dpf": {"services": {"doca_hbn": {"helm_chart": "doca-hbn", '
            '"helm_repo_url": "https://example.invalid/doca", "helm_version": "3.4.0"}}}, "other": {"value": 1}}')


if __name__ == '__main__':
    unittest.main()
