# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Validate the actual downloadable skills and request helper against a local mock, never a lab."""
import importlib.util
import os
import json
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer
from zipfile import ZipFile

from jsonschema import Draft202012Validator, FormatChecker

sys.dont_write_bytecode = True
ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "assets/ai-skills"
validator_path = os.environ.get("SKILL_VALIDATOR")
if not validator_path:
    raise SystemExit("Set SKILL_VALIDATOR to the installed skill-creator quick_validate.py")
spec = importlib.util.spec_from_file_location("validate_skill", validator_path)
validator = importlib.util.module_from_spec(spec)
spec.loader.exec_module(validator)
manifest = json.loads((OUT / "manifest.js").read_text().split("window.AI_SKILLS=", 1)[1].split("\nwindow.AI_LAUNCH_DEFAULTS=", 1)[0].rstrip(";\n"))
assert len(manifest) == 17
bodies = 0


def bind(value, schema, schemas, key=""):
    if "$ref" in schema:
        schema = schemas[schema["$ref"].split("/")[-1]]
    if isinstance(value, list):
        return [bind(item, schema.get("items", {}), schemas, key) for item in value]
    if isinstance(value, dict):
        return {name: bind(item, schema.get("properties", {}).get(name, {}), schemas, name) for name, item in value.items()}
    if isinstance(value, str) and "REPLACE_WITH_" in value:
        if schema.get("format") == "uuid":
            return "11111111-1111-4111-8111-111111111111"
        if key in ("prefix", "sourcePrefix", "destinationPrefix"):
            return "192.0.2.0/28" if key != "prefix" else "192.0.2.0"
        if key in ("sourcePortRange", "destinationPortRange"):
            return "8080"
        if key in ("bmcMacAddress", "macAddress") or key.endswith("_NVOS_MAC"):
            return "02:00:00:00:10:01"
        if key == "url":
            return "https://example.invalid/arm64/artifact"
        if key == "publicKey":
            return "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFakeCourseKeyForSchemaOnly"
        return "course-example"
    return value


with tempfile.TemporaryDirectory(prefix="dsx-skill-test-") as scratch:
    scratch = Path(scratch)
    for step, info in manifest.items():
        bundle = ROOT / info["path"]
        assert bundle.stat().st_size == info["bytes"]
        source = OUT / info["name"]
        with ZipFile(bundle) as archive:
            assert archive.testzip() is None
            expected = {str(item.relative_to(OUT)) for item in source.rglob("*") if item.is_file() and "__pycache__" not in item.parts}
            assert set(archive.namelist()) == expected
            assert all(name.startswith(info["name"] + "/") and ".." not in Path(name).parts for name in archive.namelist())
            for name in archive.namelist():
                assert archive.read(name) == (OUT / name).read_bytes()
            archive.extractall(scratch)
        folder = scratch / info["name"]
        valid, message = validator.validate_skill(folder)
        assert valid, (step, message)
        for document in folder.rglob("*.md"):
            for target in re.findall(r"\]\(([^)]+)\)", document.read_text()):
                if "://" not in target:
                    assert (document.parent / target).is_file(), (step, target)
        text = "\n".join(item.read_text() for item in folder.rglob("*") if item.is_file())
        assert not re.search(r"gns3", text, re.I), "Retired external appliance references must not ship in AI downloads"
        assert not any(re.search(r"gns3", str(item.relative_to(folder)), re.I) for item in folder.rglob("*")), "Retired appliance files must not ship"
        assert "/Users/ahunnargikar" not in text
        if step == "install":
            commands = (folder / "references/install-commands.md").read_text()
            blocks = re.findall(r"```sh\n(.*?)\n```", commands, re.S)
            assert len(blocks) == 6
            assert "workshop.yaml" in blocks[2]
            assert "existing_core_service" in blocks[2]
            assert all("reset-nico-simulator-site" not in block for block in blocks)
            for block in blocks:
                result = subprocess.run(["bash", "-n"], input=block, text=True, capture_output=True)
                assert result.returncode == 0, result.stderr
            continue
        request_file = folder / "references/requests.json"
        data = json.loads(request_file.read_text())
        templates = json.dumps([{ "parameters": [p.get("value") for p in operation["parameters"]], "bodies": operation["bodies"] } for operation in data["operations"].values()])
        assert not re.search(r"[a-f0-9]{8}-[a-f0-9]{4}-[1-5][a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}", templates), "Request templates must not contain captured or fixture identities; canonical schema examples remain unchanged"
        assert len(data["provenance"]["sha256"]) == 64
        for item in data["guidedSequence"]:
            assert item["operation"] in data["operations"]
        for operation in data["operations"].values():
            for reference in re.findall(r'"\$ref":\s*"#/components/schemas/([^"/]+)"', json.dumps(operation)):
                assert reference in data["schemas"]
            for body in operation["bodies"].values():
                if body is None:
                    continue
                schema = {**operation["schema"], "components": {"schemas": data["schemas"]}}
                sample = bind(body, operation["schema"], data["schemas"])
                Draft202012Validator(schema, format_checker=FormatChecker()).validate(sample)
                bodies += 1
        result = subprocess.run([sys.executable, str(folder / "scripts/request.py")], text=True, capture_output=True)
        assert result.returncode == 0 and all(operation_id + ":" in result.stdout for operation_id in data["operations"])
        if step in {"routed-management", "service-routes", "admin-fabric", "tenant-reachability", "topology-change"}:
            assert all(operation["method"] == "GET" for operation in data["operations"].values())
            assert (folder / "references/topology-runbook.md").is_file()
            assert "customer-provided network" in (folder / "references/topology-runbook.md").read_text()
            assert "No external network emulator is required" in (folder / "references/topology-runbook.md").read_text()
            exercise = folder / "references/networking/east-west.md"
            assert exercise.is_file()
            assert (folder / "references/networking/east-west.html").is_file()
            for block in re.findall(r"```sh\n(.*?)\n```", exercise.read_text(), re.S):
                result = subprocess.run(["bash", "-n"], input=block, text=True, capture_output=True)
                assert result.returncode == 0, (step, result.stderr)
            assert not re.search(r"vmctl|stratum", text, re.I), step
            assert (folder / "references/linux-networking.md").is_file()
            setup = folder / "references/linux-setup.sh"
            result = subprocess.run(["bash", "-n", str(setup)], text=True, capture_output=True)
            assert result.returncode == 0, result.stderr
            for reference in ("topology-runbook.md", "linux-networking.md"):
                for block in re.findall(r"```sh\n(.*?)\n```", (folder / "references" / reference).read_text(), re.S):
                    result = subprocess.run(["bash", "-n"], input=block, text=True, capture_output=True)
                    assert result.returncode == 0, (step, result.stderr)

    # Execute only against a temporary mock HTTP server. Validate ID encoding, credentials,
    # real response capture, failed requests and no automatic retries.
    seen = []

    class Handler(BaseHTTPRequestHandler):
        def do_GET(self):
            seen.append((self.command, self.path, self.headers.get("Authorization"), None))
            self.send_response(403 if "denied" in self.path else 200)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(b'{"id":"mock-returned-id","status":"Ready"}')

        def do_POST(self):
            data = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            seen.append((self.command, self.path, self.headers.get("Authorization"), data))
            self.send_response(202)
            self.end_headers()
            self.wfile.write(b'{"id":"mock-created-id","status":"Pending"}')

        def log_message(self, *args):
            pass

    server = HTTPServer(("127.0.0.1", 0), Handler)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    try:
        folder = scratch / manifest["network"]["name"]
        helper = str(folder / "scripts/request.py")
        config = json.loads((folder / "references/config.example.json").read_text())
        config["baseUrl"] = "http://127.0.0.1:" + str(server.server_port)
        config["values"] = {key: "mock-id" for key in config["values"]}
        config["values"]["REPLACE_WITH_ORG"] = "org/with space"
        config_path = scratch / "config.json"
        response_path = scratch / "response.json"
        config_path.write_text(json.dumps(config))
        import os
        env = {**os.environ, "DSX_API_TOKEN": "mock-private-token"}

        def run(operation, *options):
            return subprocess.run([sys.executable, helper, operation, "--config", str(config_path), *options], env=env, text=True, capture_output=True)

        preview = run("get-all-site")
        assert preview.returncode == 0 and "mock-private-token" not in preview.stdout
        assert len(seen) == 0
        result = run("get-all-site", "--execute", "--output", str(response_path))
        assert result.returncode == 0, result.stderr
        assert len(seen) == 1 and "org%2Fwith%20space" in seen[-1][1]
        assert seen[-1][2] == "Bearer mock-private-token"
        assert json.loads(response_path.read_text())["httpStatus"] == 200
        assert "mock-private-token" not in result.stdout
        for model in ("FNN", "ETHERNET_VIRTUALIZER", "FLAT"):
            config["networkModel"] = model
            config_path.write_text(json.dumps(config))
            result = run("create-instance", "--execute")
            assert result.returncode == 0, result.stderr
            body = seen[-1][3]
            if model == "FLAT":
                assert "interfaces" not in body
                assert body["autoNetwork"] is True
            else:
                assert ("vpcPrefixId" if model == "FNN" else "subnetId") in body["interfaces"][0]
            assert json.loads(result.stdout)["httpStatus"] == 202
        assert run("create-vpc-prefix").returncode == 2  # Flat cannot create prefixes.
        config["values"]["REPLACE_WITH_ORG"] = "denied"
        config_path.write_text(json.dumps(config))
        result = run("get-all-site", "--execute")
        assert result.returncode == 1 and json.loads(result.stdout)["httpStatus"] == 403
        assert len(seen) == 5  # No hidden preview requests or retries.
        config["values"]["REPLACE_WITH_ORG"] = "REPLACE_WITH_ORG"
        config_path.write_text(json.dumps(config))
        assert run("get-all-site", "--execute").returncode == 2
        assert len(seen) == 5
        # A complete caller override must not bypass the workshop DPF policy.
        helper = str(scratch / manifest['host']['name'] / 'scripts/request.py')
        config['values']['REPLACE_WITH_ORG'] = 'mock-org'
        config_path.write_text(json.dumps(config))
        for operation in ('create-expected-machine', 'update-expected-machine'):
            for value in (False, None):
                body_path = scratch / 'non-dpf-body.json'
                body_path.write_text(json.dumps({'isDpfEnabled': value}))
                result = run(operation, '--body', str(body_path), '--execute')
                assert result.returncode == 2 and 'requires isDpfEnabled: true' in result.stderr, result.stderr
        assert len(seen) == 5  # Rejected before any request reaches the mock.
        # The course serves REST below the Visualizer proxy, not at its root.
        helper = str(folder / 'scripts/request.py')
        origin = 'http://127.0.0.1:' + str(server.server_port)
        for suffix in ('/proxy/nico-rest', '/proxy/nico-rest/'):
            config['baseUrl'] = origin + suffix
            config_path.write_text(json.dumps(config))
            result = run('get-all-site', '--execute')
            assert result.returncode == 0, result.stderr
            assert seen[-1][1] == '/proxy/nico-rest/v2/org/mock-org/nico/site'
            result = run('create-vpc', '--execute')
            assert result.returncode == 0, result.stderr
            assert seen[-1][1] == '/proxy/nico-rest/v2/org/mock-org/nico/vpc'
        assert len(seen) == 9
        for invalid in (origin + '/nico-ui', origin + '/v2', origin + '/proxy/nico-rest/../other',
                        origin + '?token=private', origin + '#fragment',
                        origin.replace('http://', 'http://user:private@')):
            config['baseUrl'] = invalid
            config_path.write_text(json.dumps(config))
            assert run('get-all-site', '--execute').returncode == 2
        assert len(seen) == 9  # Invalid base URLs never reach the server.
    finally:
        server.shutdown()
        server.server_close()

print(f"PASS: 17 valid, self-contained skill ZIPs; {bodies} model-specific request bodies; shell syntax, placeholder gates and mock-only API execution.")
