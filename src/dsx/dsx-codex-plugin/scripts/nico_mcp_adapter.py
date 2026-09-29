#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Bound a native stdio MCP connection to an existing NICo HTTP MCP server.

The upstream catalog and bundled Reader own NICo tool schemas and operations.
This transport adapter adds fresh credentials per operation, saved-target checks,
redaction, and model-visible collection coverage. It never mutates NICo.
"""

import argparse
import json
import math
import os
from pathlib import Path
import sys

import nico_read as read


PROTOCOLS = ("2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25")
MAX_MESSAGE = read.MAX_RESPONSE


def strict_json(value):
    def invalid_constant(_):
        raise ValueError("Nonfinite JSON")
    def finite_float(raw):
        number = float(raw)
        if not math.isfinite(number):
            raise ValueError("Nonfinite JSON")
        return number
    return json.loads(value, parse_constant=invalid_constant, parse_float=finite_float)


def bound_profile(connection, registry, expected_mcp_url, expected_rest_base,
                  expected_org, expected_api_name):
    """Validate the registration before acquiring credentials or making calls."""
    if not isinstance(connection, str) or not connection or not Path(registry).is_absolute():
        raise read.ReadError("An explicit connection and absolute registry path are required")
    previous = os.environ.get("NICO_CONNECTIONS_FILE")
    try:
        os.environ["NICO_CONNECTIONS_FILE"] = str(registry)
        _, profile = read.load_connection(connection)
    finally:
        if previous is None:
            os.environ.pop("NICO_CONNECTIONS_FILE", None)
        else:
            os.environ["NICO_CONNECTIONS_FILE"] = previous
    rest = profile["rest"]
    if (not isinstance(profile.get("mcp"), dict)
            or profile["mcp"].get("url") != read.valid_url(expected_mcp_url)
            or rest["base_url"] != read.valid_url(expected_rest_base)
            or rest["org"] != expected_org or rest["api_name"] != expected_api_name):
        raise read.ReadError("The saved connection no longer matches the registered MCP target; register it again")
    return profile


def visible_result(name, arguments, result):
    """Expose JSON data and coverage without forwarding arbitrary upstream text."""
    content = result.get("content")
    if (not isinstance(content, list) or len(content) != 1
            or not isinstance(content[0], dict) or content[0].get("type") != "text"):
        raise read.ReadError("NICo MCP returned an unsupported result shape; details withheld")
    try:
        data = strict_json(content[0]["text"])
    except (ValueError, TypeError, KeyError):
        raise read.ReadError("NICo MCP returned invalid JSON; details withheld") from None
    if not isinstance(data, (dict, list)):
        raise read.ReadError("NICo MCP returned an unsupported JSON shape; details withheld")
    route = read.ALLOWED_TOOLS[name]
    collection = read.ROUTES[route].startswith("get-all-") or route.endswith(("status-history", "/machine"))
    coverage = {"complete": True, "scope": "resource"}
    pagination = None
    if collection:
        if not isinstance(data, list):
            raise read.ReadError("NICo MCP collection was not an array; details withheld")
        coverage = {"complete": False, "scope": "single page", "returnedItems": len(data), "nextPage": None}
        unique = len({read.item_identity(item) for item in data}) == len(data)
        if route in read.NONPAGINATED_COLLECTIONS:
            coverage.update(complete=unique, scope="nonpaginated collection")
            if not unique:
                coverage["reason"] = "Collection contains repeated records; coverage unknown"
        else:
            meta = result.get("_meta")
            raw = meta.get("pagination") if isinstance(meta, dict) else None
            if isinstance(raw, dict):
                # Only these public numeric fields are needed to continue paging.
                pagination = {key: raw.get(key) for key in ("pageNumber", "pageSize", "total")}
            values = tuple(pagination.values()) if pagination else ()
            valid = len(values) == 3 and all(type(value) is int for value in values)
            if valid:
                page, size, total = values
                valid = page >= 1 and size >= 1 and total >= 0
                valid = valid and ("pageNumber" not in arguments or page == arguments["pageNumber"])
                valid = valid and ("pageSize" not in arguments or size == arguments["pageSize"])
                valid = valid and len(data) == min(size, max(0, total - (page - 1) * size)) and unique
            if valid:
                coverage["complete"] = page == 1 and len(data) == total
                coverage["nextPage"] = page + 1 if page * size < total else None
                if not coverage["complete"]:
                    coverage["reason"] = "This result covers one page; earlier or later pages are not included"
            else:
                pagination = None
                coverage["reason"] = "Missing or inconsistent pagination; collection coverage unknown"
    meta = result.get("_meta")
    observation = meta.get("observation") if isinstance(meta, dict) else None
    projected = {"content": [{"type": "text", "text": json.dumps(data, allow_nan=False)},
                              {"type": "text", "text": json.dumps({"pagination": pagination, "coverage": coverage,
                                  "observation": observation}, allow_nan=False)}]}
    if pagination is not None:
        projected["_meta"] = {"pagination": pagination}
    return projected


class Adapter:
    def __init__(self, binding, reader_factory=read.Reader):
        self.binding = binding
        self.reader_factory = reader_factory
        self.initialized = False

    def reader(self):
        # Never retain a bearer across model operations. This also avoids relying
        # on REST401 being propagated as an HTTP401 by the upstream MCP server.
        return self.reader_factory(bound_profile(**self.binding))

    def dispatch(self, request):
        if not isinstance(request, dict):
            return self.error(None, -32600, "Invalid JSON-RPC request")
        identifier = request.get("id")
        notification = "id" not in request
        if (request.get("jsonrpc") != "2.0" or not isinstance(request.get("method"), str)
                or (identifier is not None and type(identifier) not in (str, int))):
            return None if notification else self.error(None, -32600, "Invalid JSON-RPC request")
        method = request["method"]
        params = request.get("params", {})
        if not isinstance(params, dict):
            return None if notification else self.error(identifier, -32602, "Parameters must be an object")
        if notification:
            # No model-visible operation is executed from a notification.
            return None
        try:
            if method == "initialize":
                protocol = params.get("protocolVersion")
                self.initialized = True
                result = {"protocolVersion": protocol if protocol in PROTOCOLS else PROTOCOLS[-1],
                          "capabilities": {"tools": {"listChanged": False}},
                          "serverInfo": {"name": "nico-codex-adapter", "version": "1"}}
            elif method == "ping":
                result = {}
            elif not self.initialized:
                return self.error(identifier, -32002, "Initialize the MCP connection first")
            elif method == "tools/list":
                if params.get("cursor"):
                    return self.error(identifier, -32602, "This catalog is returned in one response")
                catalog = self.reader().tools()
                if not catalog.get("complete"):
                    raise read.ReadError("NICo MCP catalog is incomplete")
                result = {"tools": catalog["tools"]}
            elif method == "tools/call":
                name, arguments = params.get("name"), params.get("arguments", {})
                if not isinstance(name, str) or not isinstance(arguments, dict):
                    return self.error(identifier, -32602, "A tool name and argument object are required")
                reader = self.reader()
                result = visible_result(name, arguments, reader.call(name, arguments))
            else:
                return self.error(identifier, -32601, "Method not supported")
            return {"jsonrpc": "2.0", "id": identifier, "result": result}
        except read.ReadError as error:
            message = str(error)
        except Exception:
            message = "NICo MCP operation failed; details withheld"
        if method == "tools/call":
            return {"jsonrpc": "2.0", "id": identifier,
                    "result": {"isError": True, "content": [{"type": "text", "text": message}]}}
        return self.error(identifier, -32603, message)

    @staticmethod
    def error(identifier, code, message):
        return {"jsonrpc": "2.0", "id": identifier, "error": {"code": code, "message": message}}


def serve(adapter, incoming, outgoing):
    while True:
        line = incoming.readline(MAX_MESSAGE + 1)
        if not line:
            return 0
        if len(line) > MAX_MESSAGE:
            # Terminate rather than leave trailing bytes to become new requests.
            response = adapter.error(None, -32600, "MCP request exceeds the message size limit")
            outgoing.write(json.dumps(response) + "\n")
            outgoing.flush()
            return 1
        try:
            request = strict_json(line)
        except (ValueError, UnicodeError):
            response = adapter.error(None, -32700, "Invalid JSON")
        else:
            response = adapter.dispatch(request)
        if response is not None:
            outgoing.write(json.dumps(response, allow_nan=False) + "\n")
            outgoing.flush()


class PrivateParser(argparse.ArgumentParser):
    def error(self, message):
        raise read.ReadError("Invalid NICo MCP adapter arguments")


def main(argv=None):
    parser = PrivateParser(description=__doc__)
    for name in ("connection", "registry", "expected-mcp-url", "expected-rest-base", "expected-org", "expected-api-name"):
        parser.add_argument("--" + name, required=True)
    try:
        binding = vars(parser.parse_args(argv))
        return serve(Adapter(binding), sys.stdin.buffer, sys.stdout)
    except Exception:
        print("NICo MCP adapter failed; verify the registration and credential source.", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
