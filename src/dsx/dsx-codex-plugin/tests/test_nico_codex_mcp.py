# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Native registration contracts; no real credentials, config, or NICo calls."""

import contextlib
import copy
import io
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "scripts"))
import nico_codex_mcp as native


SITE = "11111111-1111-4111-8111-111111111111"
PROFILE = {"rest": {"base_url": "http://127.0.0.1:30388", "org": "test-org", "api_name": "nico"},
           "mcp": {"url": "http://127.0.0.1:30080/mcp"},
           "auth": {"type": "token_command", "command": ["/trusted/auth"]}}
TOOLS = ["nico_get_all_site", "nico_get_metadata", "nico_get_site"]


class FakeReader:
    def __init__(self, profile):
        self.profile = profile
        self.metadata = {"version": "fixture"}
        self.site = {"id": SITE, "org": "test-org", "infrastructureProviderId": "provider"}
        self.remote_metadata = self.metadata
        self.remote_site = self.site
        self.remote_sites = [self.site]

    def rest(self, path, **kwargs):
        return {"data": self.metadata if path == "metadata" else [self.site] if path == "site" else self.site}

    def tools(self):
        return {"complete": True, "tools": [{"name": name} for name in TOOLS]}

    def call(self, name, args=None):
        value = self.remote_metadata if name == "nico_get_metadata" else self.remote_sites
        return {"content": [{"type": "text", "text": json.dumps(value)}]}


class FakeApi:
    def __init__(self, config_path, config=None):
        self.path = str(config_path)
        self.config = copy.deepcopy(config or {"model": "unchanged", "mcp_servers": {"other": {"url": "https://other.invalid/mcp"}}})
        self.requests = []

    def request(self, method, params):
        self.requests.append((method, params))
        if method == "config/read":
            return {"config": copy.deepcopy(self.config), "layers": [{
                "name": {"type": "user", "file": self.path}, "version": "original-version",
                "config": copy.deepcopy(self.config)}]}
        if method == "config/batchWrite":
            assert params["expectedVersion"] == "original-version"
            assert params["filePath"] == self.path
            for edit in params["edits"]:
                assert edit["mergeStrategy"] == "replace"
                self.config.setdefault("mcp_servers", {})[edit["keyPath"].split(".", 1)[1]] = edit["value"]
            return {"status": "ok"}
        raise AssertionError(method)

    def __enter__(self):
        return self

    def __exit__(self, *args):
        pass


class RegistrationTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.config_path = self.root / "codex" / "config.toml"

    def test_verification_matches_authenticated_inventory_and_metadata(self):
        reader = FakeReader(PROFILE)
        result = native.verify(PROFILE, lambda _: reader)
        self.assertEqual(result["tools"], TOOLS)
        self.assertEqual(result["inventoryCount"], 1)

    def test_mismatched_target_fails_before_registration(self):
        reader = FakeReader(PROFILE)
        reader.remote_metadata = {"version": "another-deployment"}
        with self.assertRaisesRegex(native.RegistrationError, "metadata differ"):
            native.verify(PROFILE, lambda _: reader)
        reader.remote_metadata = reader.metadata
        reader.remote_sites = [dict(reader.site, org="other-org")]
        with self.assertRaisesRegex(native.RegistrationError, "does not match"):
            native.verify(PROFILE, lambda _: reader)

    def test_empty_remote_inventory_cannot_hide_visible_rest_sites(self):
        reader = FakeReader(PROFILE)
        reader.remote_sites = []
        with self.assertRaisesRegex(native.RegistrationError, "visibility differs"):
            native.verify(PROFILE, lambda _: reader)

    def test_null_mcp_is_a_safe_missing_endpoint_error(self):
        with self.assertRaisesRegex(native.RegistrationError, "Discover and save"):
            native.verify(dict(PROFILE, mcp=None), lambda _: self.fail("must not authenticate"))

    def test_catalog_and_inventory_failures_stop_before_config(self):
        for response in ({"isError": True}, {"content": [{"type": "text", "text": "not-json"}]},
                         {"content": [{"type": "text", "text": '{"id":"not-a-list"}'}]}):
            with self.subTest(response=response):
                reader = FakeReader(PROFILE)
                reader.call = lambda *args, **kwargs: response
                with self.assertRaises(native.RegistrationError):
                    native.verify(PROFILE, lambda _: reader)

    def test_malformed_mcp_content_stops_before_configuration_without_echoing_body(self):
        private = "private-upstream-canary"
        for blocks in (None, {}, [None], [private], [{"type": "text", "text": [private]}]):
            with self.subTest(blocks=blocks):
                reader = FakeReader(PROFILE)
                reader.call = lambda *args, **kwargs: {"content": blocks}
                api_factory = mock.Mock(side_effect=AssertionError("must not configure"))
                with mock.patch.object(native, "load_connection", return_value=("lab", PROFILE)), \
                        self.assertRaises(native.RegistrationError) as caught:
                    native.register("lab", self.config_path.parent, self.root / "runtime",
                                    reader_factory=lambda _: reader, api_factory=api_factory)
                self.assertNotIn(private, str(caught.exception))
                api_factory.assert_not_called()
                self.assertFalse(self.config_path.parent.exists())

    def test_malformed_rest_site_detail_fails_safely(self):
        for data in (None, [], "private-upstream-canary"):
            with self.subTest(data=data):
                reader = FakeReader(PROFILE)
                original_rest = reader.rest
                reader.rest = lambda path, **kwargs: ({"data": data} if path.startswith("site/")
                                                       else original_rest(path, **kwargs))
                with self.assertRaisesRegex(native.RegistrationError, "unsupported result shape"):
                    native.verify(PROFILE, lambda _: reader)

    def test_config_write_preserves_unrelated_settings_and_uses_version(self):
        api = FakeApi(self.config_path)
        entry = native.make_entry("lab", PROFILE, self.root, self.root / "connections.json", TOOLS)
        native.configure(api, "nico-lab", entry, self.config_path, {})
        self.assertEqual(api.config["model"], "unchanged")
        self.assertEqual(api.config["mcp_servers"]["other"], {"url": "https://other.invalid/mcp"})
        self.assertEqual(api.config["mcp_servers"]["nico-lab"], entry)
        self.assertEqual(len([r for r in api.requests if r[0] == "config/batchWrite"]), 1)

    def test_independent_server_name_collision_is_preserved(self):
        original = {"mcp_servers": {"nico-lab": {"url": "https://unrelated.invalid"}}}
        api = FakeApi(self.config_path, original)
        with self.assertRaisesRegex(native.RegistrationError, "independently managed"):
            native.configure(api, "nico-lab", {"url": PROFILE["mcp"]["url"]}, self.config_path, {})
        self.assertEqual(api.config, original)
        self.assertFalse(any(method == "config/batchWrite" for method, _ in api.requests))

    def test_only_unchanged_owned_registration_can_be_updated(self):
        old = {"url": "https://previous.invalid/mcp"}
        api = FakeApi(self.config_path, {"mcp_servers": {"nico-lab": old}})
        replacement = {"url": PROFILE["mcp"]["url"]}
        native.configure(api, "nico-lab", replacement, self.config_path, {"nico-lab": {"config": old}})
        self.assertEqual(api.config["mcp_servers"]["nico-lab"], replacement)
        before = len(api.requests)
        native.configure(api, "nico-lab", replacement, self.config_path, {})
        self.assertFalse(any(method == "config/batchWrite" for method, _ in api.requests[before:]))

    def test_runtime_is_private_content_addressed_and_survives_source_removal(self):
        source = self.root / "source"
        source.mkdir()
        for name in native.RUNTIME_FILES:
            (source / name).write_text("# source " + name)
        installed = native.install_runtime(self.root / "runtime", source)
        self.assertEqual(native.install_runtime(self.root / "runtime", source), installed)
        for name in native.RUNTIME_FILES:
            (source / name).unlink()
            self.assertTrue((installed / name).is_file())
            self.assertEqual((installed / name).stat().st_mode & 0o777, 0o600)

    def test_interrupted_runtime_install_can_be_retried(self):
        destination = self.root / "runtime"
        with mock.patch.object(native.os, "replace", side_effect=OSError("interrupted")):
            with self.assertRaises(OSError):
                native.install_runtime(destination)
        self.assertFalse(any(item.is_dir() for item in destination.iterdir()))
        installed = native.install_runtime(destination)
        self.assertTrue((installed / "nico_mcp_adapter.py").is_file())

    def test_pending_receipt_recovers_after_write_then_failed_read(self):
        api = FakeApi(self.config_path)
        old_request = api.request
        def fail_after_write(method, params):
            if method == "config/read" and params.get("includeLayers") is False:
                raise native.RegistrationError("read interrupted")
            return old_request(method, params)
        api.request = fail_after_write
        receipt = {}
        entry = {"url": PROFILE["mcp"]["url"]}
        def save_pending(current):
            receipt["nico-lab"] = {"config": current, "pendingConfig": entry}
        with self.assertRaisesRegex(native.RegistrationError, "interrupted"):
            native.configure(api, "nico-lab", entry, self.config_path, receipt, save_pending)
        self.assertEqual(receipt["nico-lab"]["pendingConfig"], entry)
        api.request = old_request
        changed = dict(entry, tool_timeout_sec=45)
        native.configure(api, "nico-lab", changed, self.config_path, receipt)
        self.assertEqual(api.config["mcp_servers"]["nico-lab"], changed)

    def test_adapter_argv_preserves_paths_and_pins_connection_target(self):
        entry = native.make_entry("lab", PROFILE, self.root / "path with spaces'", self.root / "registry.json", TOOLS)
        argv = [entry["command"], *entry["args"]]
        self.assertIn(str(self.root / "path with spaces'" / "nico_mcp_adapter.py"), argv)
        for flag, value in (("--connection", "lab"), ("--expected-mcp-url", PROFILE["mcp"]["url"]),
                            ("--expected-org", "test-org"), ("--expected-rest-base", PROFILE["rest"]["base_url"])):
            self.assertEqual(argv[argv.index(flag) + 1], value)
        self.assertEqual(entry["enabled_tools"], TOOLS)
        self.assertNotIn("http_headers", entry)
        self.assertNotIn("url", entry)
        self.assertNotIn("http_headers_helper", entry)
        self.assertNotIn("bearer_token_env_var", entry)

    def test_owned_http_registration_migrates_without_leaving_cached_headers(self):
        old = {"url": PROFILE["mcp"]["url"], "http_headers_helper": "/old/helper", "enabled": True}
        api = FakeApi(self.config_path, {"mcp_servers": {"nico-lab": old, "other": {"url": "https://other.invalid"}}})
        entry = native.make_entry("lab", PROFILE, self.root, self.root / "connections.json", TOOLS)
        native.configure(api, "nico-lab", entry, self.config_path, {"nico-lab": {"config": old}})
        updated = api.config["mcp_servers"]["nico-lab"]
        self.assertEqual(updated, entry)
        self.assertNotIn("url", updated)
        self.assertNotIn("http_headers_helper", updated)
        self.assertEqual(api.config["mcp_servers"]["other"], {"url": "https://other.invalid"})

    def test_register_receipt_distinguishes_config_from_task_catalog(self):
        api = FakeApi(self.config_path)
        with mock.patch.object(native, "load_connection", return_value=("lab", PROFILE)), \
             mock.patch.object(native, "registry_path", return_value=self.root / "connections.json"):
            result = native.register("lab", self.config_path.parent, self.root / "runtime",
                                     reader_factory=FakeReader, api_factory=lambda *args: api)
        self.assertTrue(result["configured"])
        self.assertFalse(result["taskCatalogVerified"])
        self.assertEqual(result["serverName"], "nico-lab")
        receipt = json.loads((self.config_path.parent / "nico-mcp-registrations.json").read_text())
        self.assertEqual(receipt["nico-lab"]["connection"], "lab")

    def test_cli_does_not_echo_untrusted_exception(self):
        stdout, stderr = io.StringIO(), io.StringIO()
        with mock.patch.object(native, "register", side_effect=ValueError("private-bearer-canary")), \
             contextlib.redirect_stdout(stdout), contextlib.redirect_stderr(stderr):
            self.assertEqual(native.main(["register"]), 1)
        self.assertEqual(stdout.getvalue(), "")
        self.assertNotIn("private-bearer-canary", stderr.getvalue())


if __name__ == "__main__":
    unittest.main()
