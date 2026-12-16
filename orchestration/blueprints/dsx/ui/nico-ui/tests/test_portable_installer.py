# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import importlib.util
import json
import os
from pathlib import Path
import shutil
import shlex
import subprocess
import sys
import tempfile
import unittest
import zipfile


DSX = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("package_demo", DSX / "scripts/package-demo.py")
packager = importlib.util.module_from_spec(spec)
spec.loader.exec_module(packager)
CODEX = shutil.which("codex")


class PackagePluginTests(unittest.TestCase):
    def test_plugin_edits_change_packaged_version_without_editing_source_manifest(self):
        with tempfile.TemporaryDirectory() as temporary:
            plugin = Path(temporary) / "dsx-codex-plugin"
            shutil.copytree(DSX / "dsx-codex-plugin", plugin, ignore=shutil.ignore_patterns("__pycache__", "*.pyc"))
            manifest_path = plugin / ".codex-plugin/plugin.json"
            original_manifest = manifest_path.read_bytes()
            first = packager.plugin_files(plugin)
            (plugin / "scripts/nico_read.py").write_bytes(first["scripts/nico_read.py"] + b"\n# New demo version\n")
            second = packager.plugin_files(plugin)
            self.assertNotEqual(json.loads(first[".codex-plugin/plugin.json"])["version"],
                                json.loads(second[".codex-plugin/plugin.json"])["version"])
            self.assertEqual(original_manifest, manifest_path.read_bytes())
            self.assertEqual(second, packager.plugin_files(plugin))
            (plugin / "scripts/accidental.env").write_text("must-not-package-this")
            with self.assertRaisesRegex(SystemExit, "Unexpected plugin file"):
                packager.plugin_files(plugin)


@unittest.skipUnless(CODEX, "Install Codex CLI to run real plugin installer integration tests")
class CodexInstallerTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.build_tmp = tempfile.TemporaryDirectory(prefix="dsx demo build ")
        cls.archive = Path(cls.build_tmp.name) / "demo.zip"
        subprocess.run(["bash", str(DSX / "make-dsx-demo-installer"), "--output", str(cls.archive)],
                       check=True, capture_output=True, timeout=30)

    @classmethod
    def tearDownClass(cls):
        cls.build_tmp.cleanup()

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory(prefix="dsx demo install ")
        self.root = Path(self.tmp.name).resolve()
        self.profile = self.root / "codex profile"
        self.profile.mkdir()
        self.config = self.profile / "config.toml"
        self.config.write_text('model = "demo-preserve-this-setting"\n')
        self.env = {**os.environ, "CODEX_HOME": str(self.profile), "DSX_CODEX_BIN": CODEX,
                    "XDG_CONFIG_HOME": str(self.root / 'config')}
        with zipfile.ZipFile(self.archive) as archive:
            archive.extractall(self.root / "extracted")
        self.bundle = self.root / "extracted/dsx-demo"
        # The installer now reads the shared config, not ambient app settings.
        # Keep every real CLI operation isolated to this test's Codex profile.
        (self.bundle / "demo.env").write_text(
            "CODEX_HOME=" + shlex.quote(str(self.profile)) + "\nDSX_CODEX_BIN=" + shlex.quote(CODEX) + "\n")

    def tearDown(self):
        self.tmp.cleanup()

    def codex(self, *arguments):
        result = subprocess.run([CODEX, "plugin", *arguments, "--json"], env=self.env,
                                capture_output=True, text=True, timeout=30, check=True)
        return json.loads(result.stdout)

    def install(self, expected=0):
        result = subprocess.run(["bash", str(self.bundle / "install-codex-plugin.sh")],
                                cwd=self.root, env=self.env, capture_output=True, text=True, timeout=30)
        self.assertEqual(result.returncode, expected, result.stdout + result.stderr)
        return result

    def test_real_cli_installs_reinstalls_updates_and_survives_bundle_removal(self):
        self.install()
        first = self.codex("list", "--marketplace", "dsx-demo")["installed"][0]
        self.assertTrue(first["enabled"])
        self.install()
        self.assertEqual(first, self.codex("list", "--marketplace", "dsx-demo")["installed"][0])
        source = self.bundle / "codex-marketplace/plugins/dsx-codex-plugin"
        # Simulate the changed contents/version produced by the builder.
        readme = source / "README.md"
        readme.write_text(readme.read_text() + "\nUpdated demo bundle.\n")
        changed = packager.plugin_files(source)
        (source / ".codex-plugin/plugin.json").write_bytes(changed[".codex-plugin/plugin.json"])
        self.install()
        updated = self.codex("list", "--marketplace", "dsx-demo")["installed"][0]
        self.assertNotEqual(first["version"], updated["version"])
        cache = self.profile / "plugins/cache/dsx-demo/dsx-codex-plugin" / updated["version"]
        self.assertEqual((cache / "README.md").read_bytes(), readme.read_bytes())
        self.assertEqual(len(list((cache / "skills").glob("*/SKILL.md"))), 9)
        # The copied source and Codex cache must be independent of the zip.
        shutil.rmtree(self.bundle)
        self.assertEqual(updated, self.codex("list", "--marketplace", "dsx-demo")["installed"][0])
        self.assertTrue(Path(updated["source"]["path"]).is_dir())
        self.assertIn('model = "demo-preserve-this-setting"', self.config.read_text())
        subprocess.run(["python3", str(cache / "scripts/nico_read.py"), "--help"],
                       check=True, capture_output=True, timeout=10)

    def test_conflicting_marketplace_stops_before_touching_existing_files(self):
        source = self.bundle / "codex-marketplace"
        self.codex("marketplace", "add", str(source))
        original = self.config.read_bytes()
        result = self.install(expected=1)
        self.assertIn("different 'dsx-demo' marketplace", result.stderr)
        self.assertFalse((self.profile / "dsx-demo").exists())
        self.assertEqual(self.config.read_bytes(), original)

    def test_generic_nvcf_launcher_installs_helper_without_separate_setup(self):
        demo_home = self.root / 'berlin demo profile'
        with (self.bundle / 'demo.env').open('a') as stream:
            stream.write('DSX_CODEX_BACKEND=nvcf\n'
                         'DSX_CODEX_NVCF_HOME=' + shlex.quote(str(demo_home)) + '\n'
                         'DSX_CODEX_NVCF_SSH_HOST=operator@future-station.example.com\n'
                         'DSX_CODEX_NVCF_REMOTE_STATE=/opt/demo/nvcf\n'
                         'DSX_CODEX_NVCF_MODEL=qwen-demo\n')
        # Berlin's destination is not assigned. Preparation must remain offline,
        # and work from an extracted generic ZIP without an earlier install step.
        for relocate in (False, True):
            if relocate:
                moved = self.root / 'relocated bundle'
                self.bundle.rename(moved)
                self.bundle = moved
            result = subprocess.run(['bash', str(self.bundle / 'launch-codex.sh'), '--prepare-only'],
                                    cwd=self.root, env=self.env, capture_output=True, text=True, timeout=30)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertIn('Installed dsx-codex-plugin@dsx-demo', result.stdout)
            self.assertNotIn('Run bash launch-codex.sh', result.stdout)
            profile = demo_home / 'codex'
            self.assertIn('http://127.0.0.1:18436/v1', (profile / 'config.toml').read_text())
            self.assertEqual((profile / 'dsx-demo/nvcf/codex_nvcf_compat.py').read_bytes(),
                             (self.bundle / 'codex_nvcf_compat.py').read_bytes())
            self.assertTrue((profile / 'dsx-demo/workspace/dsx-demo-picker.html').is_file())

    def test_hq_zip_installs_and_relocates_without_deployment_credentials(self):
        settings = self.root / 'private settings'
        settings.mkdir()
        hq_home = self.root / 'hq profile'
        (settings / 'hq.env').write_text(
            'DSX_CODEX_BACKEND=nvcf\n'
            'DSX_CODEX_NVCF_HOME=' + shlex.quote(str(hq_home)) + '\n'
            'DSX_CODEX_NVCF_SSH_HOST=operator@station.example.com\n'
            'DSX_CODEX_NVCF_REMOTE_STATE=/opt/demo/nvcf\n'
            'DSX_CODEX_NVCF_MODEL=example-model\n'
            'DSX_CODEX_HQ_AUTH_CONFIG=/opt/demo/console/dante.yaml\n'
            'DSX_CODEX_HQ_TOKEN_URL=http://127.0.0.1:28082/token\n'
            'DSX_CODEX_CONNECTION=station\n'
            'DSX_CODEX_CONNECTIONS_FILE=./hq-connections.json\n'
            'DSX_CODEX_BIN=' + shlex.quote(CODEX) + '\n')
        (settings / 'hq-profile-template.json').write_text(json.dumps({
            'rest': {'base_url': 'http://127.0.0.1:58388', 'org': 'demo'}}))
        (settings / 'credentials.json').write_text('Do not distribute this file')
        (settings / 'hq-connections.json').write_text('Do not distribute generated state')
        archive = self.root / 'hq.zip'
        packager.package(archive, settings)
        original_archive = archive.read_bytes()
        packager.package(archive, settings)
        self.assertEqual(archive.read_bytes(), original_archive)
        with zipfile.ZipFile(archive) as zipped:
            self.assertNotIn('dsx-demo/credentials.json', zipped.namelist())
            self.assertNotIn('dsx-demo/hq-connections.json', zipped.namelist())
            self.assertEqual((zipped.getinfo('dsx-demo/hq.env').external_attr >> 16) & 0o777, 0o600)
            zipped.extractall(self.root / 'hq extracted')
        bundle = self.root / 'hq extracted/dsx-demo'
        for destination in (bundle, self.root / 'moved hq bundle'):
            if destination != bundle:
                bundle.rename(destination)
            result = subprocess.run(['bash', str(destination / 'setup-hq.sh')],
                                    env=self.env, capture_output=True, text=True, timeout=30)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            registry = json.loads((hq_home / 'codex/dsx-demo/connections.json').read_text())
            command = registry['connections']['station']['auth']['command']
            self.assertEqual(command[1:], [str(destination / 'hq-token.py'),
                                           str(destination / 'hq-auth-source.json')])
            source = json.loads((destination / 'hq-auth-source.json').read_text())
            self.assertEqual(source['ssh_host'], 'operator@station.example.com')
            self.assertEqual(source['auth_config'], '/opt/demo/console/dante.yaml')
            self.assertTrue((hq_home / 'codex/dsx-demo/workspace/dsx-demo-picker.html').is_file())

    def test_hq_settings_symlinks_are_not_packaged(self):
        settings = self.root / 'private settings'
        settings.mkdir()
        (settings / 'hq.env').symlink_to(self.config)
        with self.assertRaisesRegex(SystemExit, 'regular hq.env'):
            packager.package(self.root / 'hq.zip', settings)

    def test_zip_prepares_isolated_native_nvcf_profile_without_ssh(self):
        try:
            import tomllib
        except ImportError:
            import tomli as tomllib
        nvcf_root = self.root / 'separate nvcf'
        original = self.config.read_bytes()
        # The portable updater must work on Python 3.10 with no installed TOML
        # library; -S excludes site-packages for both install and refresh.
        python = self.root / 'python-no-site'
        python.write_text('#!/bin/sh\nexec ' + shlex.quote(sys.executable) + ' -S "$@"\n')
        python.chmod(0o700)
        with (self.bundle / 'demo.env').open('a') as stream:
            stream.write('\nDSX_CODEX_BACKEND=nvcf\nDSX_CODEX_NVCF_HOME=' + shlex.quote(str(nvcf_root)) + '\n'
                         'NICO_PYTHON=' + shlex.quote(str(python)) + '\n'
                         'DSX_CODEX_NVCF_SSH_HOST=not-a-real-station\n'
                         'DSX_CODEX_NVCF_REMOTE_STATE=/var/tmp/example-deployment\n'
                         'DSX_CODEX_NVCF_MODEL=demo-model\n')
        self.install()
        config = nvcf_root / 'codex/config.toml'
        first = config.read_bytes()
        parsed = tomllib.loads(first.decode())
        self.assertEqual(parsed['model'], 'demo-model')
        self.assertEqual(parsed['model_providers']['nvcf']['base_url'], 'https://127.0.0.1:18435/v1')
        self.assertTrue(parsed['plugins']['dsx-codex-plugin@dsx-demo']['enabled'])
        self.assertNotIn('features', parsed)
        self.assertNotIn('web_search', parsed)
        self.assertTrue((self.bundle / 'NVCF.md').is_file())
        result = subprocess.run(['bash', str(self.bundle / 'launch-codex.sh'), '--prepare-only'],
                                env=self.env, capture_output=True, text=True, timeout=30)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(config.read_bytes(), first)
        self.assertEqual(self.config.read_bytes(), original)
        edited = config.read_text().replace('model = ', '  model = ', 1).replace(
            '[model_providers.nvcf]', '[model_providers.nvcf] # provider comment')
        config.write_text(edited)
        result = subprocess.run(['bash', str(self.bundle / 'launch-codex.sh'), '--prepare-only'],
                                env=self.env, capture_output=True, text=True, timeout=30)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(tomllib.loads(config.read_text()), parsed)
        self.assertIn('# provider comment', config.read_text())
        helper = Path(parsed['model_providers']['nvcf']['auth']['args'][0])
        self.assertTrue(helper.is_relative_to(nvcf_root))
        shutil.rmtree(self.bundle)
        self.assertTrue(helper.is_file())
        subprocess.run([sys.executable, '-S', str(helper), '--help'], check=True, capture_output=True, timeout=10)

    def test_zip_prepares_selected_connection_and_launch_refreshes_without_model(self):
        source = self.root / 'saved-connections.json'
        profile = {'rest': {'base_url': 'http://127.0.0.1:18388', 'org': 'demo'},
                   'auth': {'type': 'token_command', 'command': ['/never-run-this']}}
        source.write_text(json.dumps({'version': 1, 'default': 'other', 'connections': {'station': profile}}))
        with (self.bundle / 'demo.env').open('a') as stream:
            stream.write('DSX_CODEX_CONNECTION=station\nDSX_CODEX_CONNECTIONS_FILE=' + shlex.quote(str(source)) + '\n')
        self.install()
        workspace = self.profile / 'dsx-demo/workspace'
        page = workspace / 'dsx-demo-picker.html'
        import re
        def payload():
            return json.loads(re.search(r'data-catalog>(.*?)</script>', page.read_text(), re.S)[1])
        self.assertEqual(payload()['connection'], 'station')
        self.assertEqual(len(payload()['questions']), 10)
        self.assertNotIn('/never-run-this', page.read_text())
        self.assertIn(f'::codex-inline-vis{{path="{page}"}}', (workspace / 'AGENTS.md').read_text())
        self.assertIn(str(self.profile / 'dsx-demo/connections.json'), self.config.read_text())
        registry = self.profile / 'dsx-demo/connections.json'
        saved = json.loads(registry.read_text())
        saved['connections']['new-lab'] = profile
        registry.write_text(json.dumps(saved))
        result = subprocess.run(['bash', str(self.bundle / 'launch-codex.sh'), '--prepare-only'],
                                env=self.env, capture_output=True, text=True, timeout=30)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual([item['name'] for item in payload()['connections']], ['new-lab', 'station'])
        self.assertNotIn('onboarding', payload())
        self.assertTrue(all('followups' not in item for item in payload()['questions']))

    @unittest.skipUnless(Path('/usr/lib/chatgpt/resources/codex').is_file(), 'Linux desktop backend required')
    def test_regular_launch_blocks_desktop_when_sandboxed_credentials_fail(self):
        source = self.root / 'saved-connections.json'
        profile = {'rest': {'base_url': 'http://127.0.0.1:18388', 'org': 'demo'},
                   'auth': {'type': 'token_command', 'command': [sys.executable, '-c', 'raise SystemExit(1)']}}
        source.write_text(json.dumps({'version': 1, 'default': 'station', 'connections': {'station': profile}}))
        app = self.root / 'desktop/ChatGPT'
        (app.parent / 'resources').mkdir(parents=True)
        (app.parent / 'resources/codex').symlink_to('/usr/lib/chatgpt/resources/codex')
        marker = self.root / 'desktop-was-opened'
        app.write_text('#!/bin/sh\ntouch ' + shlex.quote(str(marker)) + '\n')
        app.chmod(0o700)
        with (self.bundle / 'demo.env').open('a') as stream:
            stream.write('DSX_CODEX_CONNECTION=station\nDSX_CODEX_CONNECTIONS_FILE=' + shlex.quote(str(source)) + '\n'
                         'DSX_CODEX_APP=' + shlex.quote(str(app)) + '\n')
        self.install()
        for args in ([], ['--check']):
            result = subprocess.run(['bash', str(self.bundle / 'launch-codex.sh'), *args],
                                    env=self.env, capture_output=True, text=True, timeout=30)
            self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertIn('Demo question access failed inside the Codex sandbox', result.stderr)
            self.assertIn('Credential source failed', result.stderr)
            self.assertFalse(marker.exists())

    def test_existing_plugin_from_another_marketplace_is_preserved(self):
        source = self.root / "existing marketplace"
        shutil.copytree(self.bundle / "codex-marketplace", source)
        manifest_path = source / ".agents/plugins/marketplace.json"
        manifest = json.loads(manifest_path.read_text())
        manifest["name"] = "existing-demo"
        manifest_path.write_text(json.dumps(manifest))
        self.codex("marketplace", "add", str(source))
        self.codex("add", "dsx-codex-plugin@existing-demo")
        result = self.install(expected=1)
        self.assertIn("already enabled from 'existing-demo'", result.stderr)
        self.assertFalse((self.profile / "dsx-demo").exists())
        self.assertTrue(self.codex("list")["installed"][0]["enabled"])

    def test_unmanaged_install_directory_is_not_overwritten(self):
        destination = self.profile / "dsx-demo/marketplace"
        destination.mkdir(parents=True)
        existing = destination / "keep.txt"
        existing.write_text("Unrelated data")
        result = self.install(expected=1)
        self.assertIn("not managed by this installer", result.stderr)
        self.assertEqual(existing.read_text(), "Unrelated data")


if __name__ == "__main__":
    unittest.main()
