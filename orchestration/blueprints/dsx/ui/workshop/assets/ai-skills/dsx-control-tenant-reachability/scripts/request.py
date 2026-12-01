#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Render one bundled DSX request, or execute it explicitly. Python standard library only."""
import argparse
import json
import os
from pathlib import Path
import re
import shlex
import sys
from urllib.error import HTTPError, URLError
from urllib.parse import quote, urlencode, urlsplit
from urllib.request import HTTPRedirectHandler, Request, build_opener

ROOT = Path(__file__).resolve().parents[1]
TOKEN = re.compile(r"REPLACE_WITH_[A-Z0-9_]+")


def substitute(value, bindings):
    if isinstance(value, dict):
        return {key: substitute(item, bindings) for key, item in value.items()}
    if isinstance(value, list):
        return [substitute(item, bindings) for item in value]
    if not isinstance(value, str):
        return value
    if value in bindings:
        return bindings[value]
    return TOKEN.sub(lambda match: str(bindings.get(match[0], match[0])), value)


def prepare(operation, config, overrides, body_file):
    base = config.get("baseUrl", "").rstrip("/")
    parsed = urlsplit(base)
    if TOKEN.search(base) or parsed.scheme not in ("http", "https") or not parsed.netloc:
        raise ValueError("Set baseUrl to the HTTP(S) gateway origin or Visualizer /proxy/nico-rest URL.")
    if parsed.username or parsed.password or parsed.query or parsed.fragment or parsed.path not in ("", "/proxy/nico-rest"):
        raise ValueError("baseUrl must be an origin or its /proxy/nico-rest route, without credentials, query or fragment.")
    bindings = config.get("values", {})
    path, query = operation["path"], []
    known = {parameter["name"] for parameter in operation["parameters"]}
    unknown = set(overrides) - known
    if unknown:
        raise ValueError("Unknown parameters: " + ", ".join(sorted(unknown)))
    for parameter in operation["parameters"]:
        name = parameter["name"]
        value = substitute(overrides.get(name, parameter.get("value", "")), bindings)
        if parameter.get("required") and value in (None, ""):
            raise ValueError("Missing required parameter: " + name)
        if parameter["in"] == "path":
            path = path.replace("{" + name + "}", quote(str(value), safe=""))
        elif parameter["in"] == "query" and value not in (None, ""):
            for item in value if isinstance(value, list) else [value]:
                query.append((name, str(item).lower() if isinstance(item, bool) else item))
    model = config.get("networkModel", "ETHERNET_VIRTUALIZER")
    if model not in ("FNN", "ETHERNET_VIRTUALIZER", "FLAT"):
        raise ValueError("networkModel must be FNN, ETHERNET_VIRTUALIZER or FLAT.")
    if model == "FLAT" and operation["resource"] in ("vpc-prefix", "subnet"):
        raise ValueError("FLAT uses neither a VPC Prefix nor a Subnet; skip this operation.")
    if model == "FNN" and operation["resource"] == "subnet":
        raise ValueError("FNN uses a VPC Prefix; select the matching operation.")
    if model == "ETHERNET_VIRTUALIZER" and operation["resource"] == "vpc-prefix":
        raise ValueError("ETHERNET_VIRTUALIZER uses a Subnet; select the matching operation.")
    body = json.loads(Path(body_file).read_text()) if body_file else operation["bodies"][model]
    body = substitute(body, bindings)
    if operation['resource'] == 'expected-machine' and operation['method'] in ('POST', 'PATCH', 'PUT'):
        if (operation['method'] == 'POST' or isinstance(body, dict) and 'isDpfEnabled' in body) and (not isinstance(body, dict) or body.get('isDpfEnabled') is not True):
            raise ValueError('The workshop requires isDpfEnabled: true. Non-DPF host provisioning is disabled.')
    url = base + path + ("?" + urlencode(query) if query else "")
    unresolved = sorted(set(TOKEN.findall(url + json.dumps(body))))
    if unresolved:
        raise ValueError("Bind these values in config.values or --body: " + ", ".join(unresolved))
    if "{" in path or "}" in path:
        raise ValueError("Unbound URL path parameter.")
    return url, body


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, request, fp, code, message, headers, new_url):
        return None  # Do not forward an authenticated request to another location.


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("operation", nargs="?", help="Pinned operation ID; omit to list operations")
    parser.add_argument("--config", default="config.json")
    parser.add_argument("--param", action="append", default=[], metavar="NAME=VALUE")
    parser.add_argument("--body", help="Use a complete JSON body file instead of the example")
    parser.add_argument("--execute", action="store_true", help="Send exactly one request; never retries or polls")
    parser.add_argument("--output", help="Save the actual response with HTTP status and URL as JSON")
    parser.add_argument("--timeout", type=float, default=60)
    args = parser.parse_args()
    operations = json.loads((ROOT / "references/requests.json").read_text())["operations"]
    if not args.operation:
        for name, operation in operations.items():
            print(f"{name}: {operation['method']} {operation['path']}")
        return 0
    if args.operation not in operations:
        parser.error("Operation is not in this step's workbench.")
    try:
        if args.timeout <= 0:
            raise ValueError("timeout must be positive")
        overrides = {}
        for item in args.param:
            if "=" not in item:
                raise ValueError("--param requires NAME=VALUE")
            name, value = item.split("=", 1)
            overrides[name] = value
        config = json.loads(Path(args.config).read_text())
        operation = operations[args.operation]
        url, body = prepare(operation, config, overrides, args.body)
        if not args.execute:
            command = ["curl", "--fail-with-body", "--silent", "--show-error", "--max-time", str(args.timeout), "--request", operation["method"], url, "--header", "Accept: application/json"]
            if body is not None:
                command += ["--header", "Content-Type: application/json", "--data-raw", json.dumps(body)]
            print("# Preview only. The helper reads DSX_API_TOKEN privately when --execute is used.")
            print(shlex.join(command))
            return 0
        headers = {"Accept": "application/json"}
        if os.environ.get("DSX_API_TOKEN"):
            headers["Authorization"] = "Bearer " + os.environ["DSX_API_TOKEN"]
        data = None if body is None else json.dumps(body).encode()
        if data is not None:
            headers["Content-Type"] = "application/json"
        request = Request(url, data=data, headers=headers, method=operation["method"])
        try:
            response = build_opener(NoRedirect).open(request, timeout=args.timeout)
        except HTTPError as error:
            response = error
        with response:
            raw = response.read().decode("utf-8", errors="replace")
            try:
                result = json.loads(raw)
            except json.JSONDecodeError:
                result = raw
            record = {"operation": args.operation, "method": operation["method"], "url": url, "httpStatus": response.code, "body": result}
        output = json.dumps(record, indent=2) + "\n"
        if args.output:
            Path(args.output).write_text(output)
        print(output, end="")
        return 0 if 200 <= record["httpStatus"] < 300 else 1
    except (ValueError, OSError, URLError) as error:
        print(str(error), file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
