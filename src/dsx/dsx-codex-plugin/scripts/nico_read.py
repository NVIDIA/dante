#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Bounded observational REST/MCP access using the plugin's saved connections.

Only the Python standard library is required. Credentials are acquired in memory
for each invocation and are never accepted as command-line tool arguments.
"""

import argparse
import base64
import copy
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import socket
import ssl
import urllib.error
import urllib.parse
import urllib.request

from nico_common import registry_path, validate_url, presentation_settings


TIMEOUT = 20
MAX_RESPONSE = 16 * 1024 * 1024
MAX_PAGES = 100
UUID = r"[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}"
# Core machine IDs are opaque (for example fm100ht...), unlike REST UUIDs.
MACHINE_ID = r"(?!(?:current|gpu|instance-type)(?:/|$))[A-Za-z0-9][A-Za-z0-9_-]{7,127}"
# Audited upstream GET operation IDs, not a general GET/write proxy. Workload
# routes reviewed against infra-controller b8625464a5394279eca47773c6f76fbb730847f0
# rest-api/openapi/spec.yaml and the corresponding observational GET handlers.
ROUTES = {
    "metadata": "get-metadata",
    "site": "get-all-site",
    "site/{siteId}": "get-site",
    "site/{siteId}/status-history": "get-site-status-history",
    "machine": "get-all-machine",
    "machine/{machineId}": "get-machine",
    "machine/{machineId}/status-history": "get-machine-status-history",
    "machine/{machineId}/health-report": "get-all-machine-health-report",
    "instance": "get-all-instance",
    "instance/{instanceId}": "get-instance",
    "instance/{instanceId}/status-history": "get-instance-status-history",
    "instance/type": "get-all-instance-type",
    "instance/type/{instanceTypeId}": "get-instance-type",
    "instance/type/{instanceTypeId}/machine": "get-instance-type-machine-association",
    "tenant/account": "get-all-tenant-account",
    "tenant/account/{accountId}": "get-tenant-account",
    "allocation": "get-all-allocation",
    "allocation/{allocationId}": "get-allocation",
    "ipblock": "get-all-ipblock",
    "ipblock/{ipBlockId}": "get-ipblock",
    "ipblock/{ipBlockId}/derived": "get-all-derived-ipblock",
    "expected-machine": "get-all-expected-machine",
    "expected-machine/{expectedMachineId}": "get-expected-machine",
    "vpc": "get-all-vpc",
    "vpc/{vpcId}": "get-vpc",
    "vpc-prefix": "get-all-vpc-prefix",
    "vpc-prefix/{vpcPrefixId}": "get-vpc-prefix",
    "subnet": "get-all-subnet",
    "subnet/{subnetId}": "get-subnet",
    "operating-system": "get-all-operating-system",
    "operating-system/{operatingSystemId}": "get-operating-system",
    "infiniband-partition": "get-all-infiniband-partition",
    "infiniband-partition/{infiniBandPartitionId}": "get-infiniband-partition",
    "nvlink-logical-partition": "get-all-nvlink-logical-partition",
    "nvlink-logical-partition/{nvLinkLogicalPartitionId}": "get-nvlink-logical-partition",
}
ALLOWED_TOOLS = {"nico_" + operation.replace("-", "_"): route
                 for route, operation in ROUTES.items()}
# The deployment OpenAPI declares this full-array response with no pagination
# parameters or X-Pagination header. Other allowlisted collection routes paginate.
NONPAGINATED_COLLECTIONS = {"machine/{machineId}/health-report"}
OVERRIDES = {"base_url", "baseurl", "org", "organization", "api_name", "apiname",
             "token", "authorization", "headers", "url", "endpoint"}
SENSITIVE = re.compile(r"token|secret|password|private.?key|api.?key|credential|authorization|cookie|user.?data|cloud.?init|ipxe", re.I)
URL_IN_TEXT = re.compile(r"\b(?:https?|ftp)://[^\s<>\"']+", re.I)
SIGNED_QUERY_KEYS = {"sig", "signature", "auth", "awsaccesskeyid", "googleaccessid",
                     "keypairid", "policy", "accesskey", "accesskeyid",
                     "xamzsignature", "xgoogsignature"}
SAFE_REASONS = (
    "Tenant is not associated with one or more of the Sites specified in query",
    "TenantSite", "tenant/site association",
)


class ReadError(Exception):
    """Safe, user-visible error; never wrap raw credential-bearing exceptions."""


def valid_url(value):
    try:
        return validate_url(value)
    except ValueError as error:
        raise ReadError(str(error)) from None


def load_connection(name=None):
    try:
        registry = json.loads(registry_path().read_text())
        if registry.get("version") != 1 or not isinstance(registry.get("connections"), dict):
            raise ReadError("Unsupported connection registry; expected version 1")
        connections = registry["connections"]
        selected = name or registry.get("default")
        if not selected and len(connections) == 1:
            selected = next(iter(connections))
        if not selected:
            raise ReadError("Select --connection NAME; no default or sole connection exists")
        if selected not in connections:
            raise ReadError("Selected connection does not exist")
        profile = copy.deepcopy(connections[selected])
        presentation_settings(profile)
        rest = profile["rest"]
        rest.setdefault("api_name", "nico")
        rest["base_url"] = valid_url(rest["base_url"])
        for field in ("org", "api_name"):
            if not isinstance(rest.get(field), str) or not re.fullmatch(r"[A-Za-z0-9_.-]+", rest[field]) or rest[field] in (".", ".."):
                raise ReadError("Connection organization and API name must be single path segments")
        if profile.get("mcp"):
            profile["mcp"]["url"] = valid_url(profile["mcp"]["url"])
        if not isinstance(profile.get("auth"), dict):
            raise ReadError("Connection requires an authentication source")
        return selected, profile
    except ReadError:
        raise
    except (OSError, ValueError, KeyError, TypeError, AttributeError):
        raise ReadError("Cannot read a valid connection registry; run NICo connection onboarding") from None


def redact_url(match):
    """Hide embedded URL credentials while leaving ordinary URLs byte-for-byte."""
    original = match.group()
    try:
        parts = urllib.parse.urlsplit(original)
        netloc = parts.netloc
        if "@" in netloc:
            netloc = "REDACTED@" + netloc.rsplit("@", 1)[1]

        def clean_parameters(text):
            fields = re.split(r"([&;])", text)
            for index in range(0, len(fields), 2):
                key, separator, value = fields[index].partition("=")
                decoded = urllib.parse.unquote_plus(key)
                normalized = re.sub(r"[-_]", "", decoded).lower()
                if separator and (SENSITIVE.search(decoded) or normalized in SIGNED_QUERY_KEYS):
                    fields[index] = key + "=[REDACTED]"
            return "".join(fields)

        query, fragment = clean_parameters(parts.query), clean_parameters(parts.fragment)
        if (netloc, query, fragment) == (parts.netloc, parts.query, parts.fragment):
            return original
        return urllib.parse.urlunsplit((parts.scheme, netloc, parts.path, query, fragment))
    except ValueError:
        # Malformed authorities must not bypass credential removal.
        return "[REDACTED URL]"


def sensitive_payload_field(key, value):
    # isCloudInit is public OS metadata, not boot content. Do not exempt strings,
    # containers, nulls, or numbers under that name from normal secret handling.
    return not (key == "isCloudInit" and type(value) is bool) and bool(SENSITIVE.search(key))


def redact(value, secrets=()):
    if isinstance(value, dict):
        return {key: "[REDACTED]" if sensitive_payload_field(key, item) else redact(item, secrets)
                for key, item in value.items()}
    if isinstance(value, list):
        return [redact(item, secrets) for item in value]
    if isinstance(value, str):
        # MCP encodes REST JSON as a text content block.
        try:
            parsed = json.loads(value)
        except (ValueError, TypeError):
            parsed = None
        if isinstance(parsed, (dict, list)):
            return json.dumps(redact(parsed, secrets))
        for secret in secrets:
            if secret:
                value = value.replace(secret, "[REDACTED]")
        value = re.sub(r"\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+", "[REDACTED]", value)
        value = re.sub(r"(?is)-----BEGIN [^-]*PRIVATE KEY-----.*?-----END [^-]*PRIVATE KEY-----", "[REDACTED]", value)
        return URL_IN_TEXT.sub(redact_url, value)
    return value


def safe_failure(prefix, raw=b""):
    text = raw.decode("utf-8", errors="replace") if isinstance(raw, bytes) else str(raw)
    if not re.search(r"HTTP [45]\d\d", prefix):
        status = re.search(r"\b(?:HTTP(?: status)?|API error|status(?: code)?)\s*[:=]?\s*([45]\d\d)\b", text, re.I)
        if status:
            code = int(status[1])
            category = {401: "authentication", 403: "authorization", 404: "not found", 429: "rate limited"}.get(
                code, "service failure" if code >= 500 else "request rejected")
            prefix += f" (HTTP {code}: {category})"
    for reason in SAFE_REASONS:
        if reason.lower() in text.lower():
            return ReadError(prefix + ": " + reason)
    return ReadError(prefix + "; response details withheld")


def transport_failure(error):
    reason = error.reason if isinstance(error, urllib.error.URLError) else error
    if isinstance(reason, (TimeoutError, socket.timeout)):
        return ReadError("Request timed out")
    if isinstance(reason, ssl.SSLError):
        return ReadError("TLS verification or handshake failed")
    if isinstance(reason, socket.gaierror):
        return ReadError("Host name could not be resolved")
    if isinstance(reason, ConnectionRefusedError):
        return ReadError("Connection refused")
    if isinstance(reason, ValueError):
        return ReadError("Service returned invalid JSON")
    return ReadError("Network request failed; response details withheld")


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        fp.close()
        raise ReadError("HTTP redirect refused; verify the saved connection URL")


def http_json(url, method="GET", data=None, headers=None):
    valid_url(url.split("?", 1)[0])
    request = urllib.request.Request(url, data=data, method=method, headers=headers or {})
    try:
        with urllib.request.build_opener(NoRedirect()).open(request, timeout=TIMEOUT) as response:
            raw = response.read(MAX_RESPONSE + 1)
            if len(raw) > MAX_RESPONSE:
                raise ReadError("Response exceeded the bounded read size")
            return (json.loads(raw) if raw else None), response.headers
    except urllib.error.HTTPError as error:
        with error:
            raw = error.read(4096)
        raise safe_failure("HTTP " + str(error.code), raw) from None
    except ReadError:
        raise
    except (urllib.error.URLError, OSError, ValueError) as error:
        raise transport_failure(error) from None


def private_command(command):
    if not isinstance(command, list) or not command or any(not isinstance(x, str) for x in command):
        raise ReadError("Authentication command must be a nonempty argv list")
    if not Path(command[0]).is_absolute():
        raise ReadError("Authentication command executable must have an absolute path")
    try:
        result = subprocess.run(command, capture_output=True, timeout=TIMEOUT, check=False)
    except (OSError, subprocess.TimeoutExpired):
        raise ReadError("Credential source could not run or timed out") from None
    if result.returncode or len(result.stdout) > MAX_RESPONSE:
        raise ReadError("Credential source failed; stdout and stderr withheld")
    return result.stdout


def acquire_token(auth):
    try:
        if auth["type"] == "token_command":
            token = private_command(auth["command"]).decode().strip()
        elif auth["type"] == "kubernetes_client_credentials":
            command = [auth["kubectl"], "--context", auth["context"], "--namespace", auth["namespace"],
                       "get", "secret", auth["secret_name"], "-o", "json", "--request-timeout=15s"]
            payload = json.loads(private_command(command))
            secret = base64.b64decode(payload["data"][auth["secret_key"]], validate=True).decode()
            form = urllib.parse.urlencode({"grant_type": "client_credentials", "client_id": auth["client_id"],
                                           "client_secret": secret}).encode()
            result, _ = http_json(valid_url(auth["token_url"]), "POST", form,
                                  {"Content-Type": "application/x-www-form-urlencoded", "Accept": "application/json"})
            token = result["access_token"]
        else:
            raise ReadError("Unsupported authentication source")
        if not isinstance(token, str) or not token or any(c.isspace() for c in token):
            raise ReadError("Credential source did not return one bearer token")
        return token
    except ReadError:
        raise
    except (KeyError, TypeError, ValueError, UnicodeError):
        raise ReadError("Credential source returned an invalid response; details withheld") from None


def route_for(path):
    if not isinstance(path, str) or any(c in path for c in "?#%\\"):
        raise ReadError("REST path is outside the observational allowlist")
    path = path.strip("/")
    for route in ROUTES:
        pattern = re.sub(r"\{([^}]+)\}", lambda match: MACHINE_ID if match[1] == "machineId" else UUID, route)
        if re.fullmatch(pattern, path):
            return path, route
    raise ReadError("REST path is outside the observational allowlist")


def validate_arguments(arguments):
    if not isinstance(arguments, dict):
        raise ReadError("Arguments must be a JSON object")
    for key, value in arguments.items():
        if key.lower().replace("-", "_") in OVERRIDES or SENSITIVE.search(key):
            raise ReadError("Per-call connection or authentication overrides are forbidden")
        if not isinstance(value, (str, int, float, bool)):
            raise ReadError("Only scalar observational arguments are supported")
        if any(c in str(value) for c in ("\r", "\n")):
            raise ReadError("Control characters are forbidden in arguments")
    return arguments


def item_identity(item):
    """Identify resources across pages, or full events when no ID is returned."""
    if isinstance(item, dict) and isinstance(item.get("id"), (str, int)):
        return ("id", json.dumps(item["id"]))
    return ("record", json.dumps(item, sort_keys=True))


class Reader:
    def __init__(self, profile):
        self.profile = profile
        self.token = None
        self.rpc_id = 0
        self.initialized = False
        self.protocol = "2025-03-26"

    def observation(self):
        rest = self.profile["rest"]
        return {"observedAt": datetime.now(timezone.utc).isoformat(timespec="seconds"),
                "target": {"restBase": rest["base_url"], "organization": rest["org"],
                           "apiName": rest.get("api_name", "nico")},
                "visibility": "credential-visible; complete describes pagination, not fleet-wide access",
                "presentation": copy.deepcopy(presentation_settings(self.profile)),
                "hardwareBasis": "saved operator declaration; unknown for unlisted sites"}

    def headers(self):
        if self.token is None:
            self.token = acquire_token(self.profile["auth"])
        return {"Authorization": "Bearer " + self.token, "Accept": "application/json"}

    def rest(self, path, query=None, all_pages=False):
        path, route = route_for(path)
        query = dict(validate_arguments(query or {}))
        observation = self.observation()
        observation['requests'] = []
        is_list = ROUTES[route].startswith("get-all-") or route.endswith(("status-history", "/machine"))
        if all_pages and not is_list:
            raise ReadError("--all is only valid for collection reads")
        unpaginated = route in NONPAGINATED_COLLECTIONS
        if unpaginated and {"pageNumber", "pageSize"} & query.keys():
            raise ReadError("This collection does not support pagination parameters")
        paginate = all_pages and not unpaginated
        if all_pages and query.get("pageNumber", 1) != 1:
            raise ReadError("--all must start with pageNumber 1")
        rest = self.profile["rest"]
        base = rest["base_url"].rstrip("/") + "/v2/org/" + urllib.parse.quote(rest["org"], safe="") + "/" + rest["api_name"] + "/" + path
        collected = []
        previous_page = None
        pagination = None
        initial_pagination = None
        seen_items = set()
        def incomplete(error, pages):
            if not collected:
                raise error
            return redact({"data": collected, "pagination": pagination, "pages": pages,
                           "complete": False, "error": str(error), "observation": observation}, (self.token,))
        for page in range(1, MAX_PAGES + 1):
            if paginate:
                query.update(pageNumber=page)
                query.setdefault("pageSize", 100)
            encoded = urllib.parse.urlencode({key: str(value).lower() if isinstance(value, bool) else value for key, value in query.items()})
            request = {'method': 'GET', 'path': urllib.parse.urlsplit(base).path,
                       'query': dict(query), 'outcome': 'attempted'}
            observation['requests'].append(request)
            try:
                body, headers = http_json(base + ("?" + encoded if encoded else ""), headers=self.headers())
                request['outcome'] = 'received'
            except ReadError as error:
                request.update(outcome='failed', error=str(error))
                return incomplete(error, page - 1)
            pagination = None
            try:
                if headers.get("X-Pagination"):
                    pagination = json.loads(headers["X-Pagination"])
            except (ValueError, TypeError):
                return incomplete(ReadError("Invalid pagination header; collection coverage unknown"), page - 1)
            if unpaginated:
                if not isinstance(body, list):
                    raise ReadError("Expected an array from the nonpaginated collection")
                return redact({"data": body, "pagination": None, "pages": 1,
                               "complete": True, "observation": observation}, (self.token,))
            if is_list and pagination is not None:
                if not isinstance(pagination, dict):
                    return incomplete(ReadError("Invalid pagination header; collection coverage unknown"), page - 1)
                total, size, actual_page = pagination.get("total"), pagination.get("pageSize"), pagination.get("pageNumber")
                if not all(isinstance(x, int) and not isinstance(x, bool) for x in (total, size, actual_page)) or total < 0 or size < 1 or actual_page < 1 or (paginate and actual_page != page):
                    return incomplete(ReadError("Inconsistent pagination metadata; collection coverage unknown"), page - 1)
            if not paginate:
                return redact({"data": body, "pagination": pagination, "pages": 1, "observation": observation,
                               "complete": not is_list or (pagination is not None and actual_page == 1 and isinstance(body, list)
                                    and len(body) == total and len(body) <= size and len({item_identity(item) for item in body}) == len(body))}, (self.token,))
            if not isinstance(body, list) or not isinstance(pagination, dict):
                return incomplete(ReadError("Cannot establish complete collection: expected list and pagination header"), page - 1)
            if body and previous_page == body:
                return incomplete(ReadError("Server repeated a page; collection coverage unknown"), page - 1)
            overlap = False
            for item in body:
                # IDs detect overlap even when status changes between page reads;
                # history entries without IDs use their full event representation.
                identity = item_identity(item)
                if identity in seen_items:
                    overlap = True
                else:
                    seen_items.add(identity)
                    collected.append(item)
            current_pagination = (total, size, pagination.get("orderBy"))
            if initial_pagination is None:
                initial_pagination = current_pagination
            elif initial_pagination != current_pagination:
                return incomplete(ReadError("Pagination changed during collection; collection coverage unknown"), page)
            if overlap:
                return incomplete(ReadError("Collection pages overlap; collection coverage unknown"), page)
            if len(body) != min(size, max(0, total - (page - 1) * size)):
                return incomplete(ReadError("Collection page length disagrees with pagination; collection coverage unknown"), page)
            if len(collected) == total:
                return redact({"data": collected, "pagination": pagination, "pages": page, "complete": True,
                               "observation": observation}, (self.token,))
            if not body:
                return incomplete(ReadError("Collection ended before advertised total"), page)
            previous_page = body
        return incomplete(ReadError("Collection exceeded bounded page limit; narrow the requested scope"), MAX_PAGES)

    def rpc(self, method, params):
        if not self.profile.get("mcp"):
            raise ReadError("This connection has no saved MCP endpoint")
        self.rpc_id += 1
        body = {"jsonrpc": "2.0", "id": self.rpc_id, "method": method, "params": params}
        headers = self.headers() | {"Content-Type": "application/json", "Accept": "application/json, text/event-stream",
                                    "MCP-Protocol-Version": self.protocol}
        result, _ = http_json(self.profile["mcp"]["url"], "POST", json.dumps(body).encode(), headers)
        if not isinstance(result, dict) or result.get("id") != self.rpc_id or "error" in result:
            raise ReadError("MCP JSON-RPC request failed; details withheld")
        if not isinstance(result.get("result"), dict):
            raise ReadError("MCP returned an invalid result")
        return result["result"]

    def initialize(self):
        if not self.initialized:
            result = self.rpc("initialize", {"protocolVersion": self.protocol, "capabilities": {},
                                             "clientInfo": {"name": "dsx-codex-plugin-read", "version": "1"}})
            protocol = result.get("protocolVersion")
            if protocol not in ("2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25"):
                raise ReadError("MCP negotiated an unsupported protocol version")
            self.protocol = protocol
            # The supported upstream endpoint is stateless and JSON-only, but it
            # still uses the MCP initialization lifecycle.
            headers = self.headers() | {"Content-Type": "application/json", "Accept": "application/json, text/event-stream",
                                        "MCP-Protocol-Version": self.protocol}
            http_json(self.profile["mcp"]["url"], "POST",
                      json.dumps({"jsonrpc": "2.0", "method": "notifications/initialized"}).encode(), headers)
            self.initialized = True

    def tools(self):
        self.initialize()
        selected = []
        cursor = None
        seen = set()
        for _ in range(MAX_PAGES):
            result = self.rpc("tools/list", {"cursor": cursor} if cursor else {})
            if not isinstance(result.get("tools"), list):
                raise ReadError("MCP returned an invalid tool catalog")
            for tool in result["tools"]:
                if not isinstance(tool, dict):
                    raise ReadError("MCP returned an invalid tool catalog entry")
                if tool.get("name") in ALLOWED_TOOLS:
                    safe_tool = copy.deepcopy(tool)
                    schema = safe_tool.get("inputSchema", {})
                    if not isinstance(schema, dict) or not isinstance(schema.get("properties", {}), dict):
                        raise ReadError("MCP returned an invalid tool input schema")
                    schema["properties"] = {key: value for key, value in schema.get("properties", {}).items()
                                            if key not in OVERRIDES and not SENSITIVE.search(key)}
                    schema["required"] = [key for key in schema.get("required", []) if key in schema["properties"]]
                    selected.append(safe_tool)
            cursor = result.get("nextCursor")
            if not cursor:
                return redact({"tools": selected, "complete": True}, (self.token,))
            if cursor in seen:
                raise ReadError("MCP repeated a catalog cursor")
            seen.add(cursor)
        raise ReadError("MCP catalog exceeded bounded page limit")

    def call(self, name, arguments=None):
        arguments = dict(validate_arguments(arguments or {}))
        if name not in ALLOWED_TOOLS:
            raise ReadError("MCP tool is outside the observational allowlist")
        catalog = {tool["name"]: tool for tool in self.tools()["tools"]}
        if name not in catalog:
            raise ReadError("Observational tool is not present in this MCP server's catalog")
        schema = catalog[name].get("inputSchema", {})
        if set(arguments) - set(schema.get("properties", {})):
            raise ReadError("Arguments are not supported by the discovered MCP tool")
        if set(schema.get("required", [])) - set(arguments):
            raise ReadError("A required MCP tool argument is missing")
        route = ALLOWED_TOOLS[name]
        for parameter in re.findall(r"\{([^}]+)\}", route):
            pattern = MACHINE_ID if parameter == "machineId" else UUID
            if not re.fullmatch(pattern, str(arguments.get(parameter, ""))):
                raise ReadError("MCP resource IDs must be UUIDs (or opaque Core machine IDs)")
        # Pin organization and API routing internally; callers cannot override.
        arguments.update(org=self.profile["rest"]["org"], api_name=self.profile["rest"]["api_name"])
        observation = self.observation()
        result = self.rpc("tools/call", {"name": name, "arguments": arguments})
        if result.get("isError"):
            raise safe_failure("MCP tool failed", json.dumps(result))
        if not isinstance(result.get("_meta"), dict):
            result["_meta"] = {}
        result["_meta"]["observation"] = observation
        return redact(result, (self.token,))


def json_argument(value):
    try:
        return json.loads(value)
    except ValueError:
        raise argparse.ArgumentTypeError("Expected a JSON object") from None


def main(argv=None):
    from read_output import add_output_arguments, emit_result, validate_output_arguments

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--connection")
    commands = parser.add_subparsers(dest="interface", required=True)
    rest = commands.add_parser("rest", help="Read an allowlisted relative NICo REST path")
    rest.add_argument("path")
    rest.add_argument("--query", type=json_argument, default={})
    rest.add_argument("--all", action="store_true", dest="all_pages")
    add_output_arguments(rest)
    mcp = commands.add_parser("mcp")
    actions = mcp.add_subparsers(dest="action", required=True)
    actions.add_parser("tools")
    call = actions.add_parser("call")
    call.add_argument("name")
    call.add_argument("--arguments", type=json_argument, default={})
    args = parser.parse_args(argv)
    if args.interface == 'rest':
        validate_output_arguments(parser, args)
    try:
        _, profile = load_connection(args.connection)
        reader = Reader(profile)
        if args.interface == "rest":
            result = reader.rest(args.path, args.query, args.all_pages)
        elif args.action == "tools":
            result = reader.tools()
        else:
            result = reader.call(args.name, args.arguments)
        if args.interface == 'rest':
            emit_result(result, args)
        else:
            print(json.dumps(result, indent=2))
        return 0
    except OSError:
        print(json.dumps({'error': 'Cannot write the evidence file; use a new writable path'}), file=sys.stderr)
        return 1
    except ReadError as error:
        print(json.dumps({"error": str(error)}), file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
