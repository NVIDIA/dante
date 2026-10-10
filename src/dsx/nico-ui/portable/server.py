#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Local NICo demo server: static assets, fixed REST proxy and renewable auth.

Uses the standard library and bundled WebSocket libraries. No DANTE imports.
"""

import argparse
import http.client
import ipaddress
import json
import math
import mimetypes
import os
from pathlib import Path
import socket
import signal
import ssl
import sys
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.error import HTTPError, URLError
from urllib.parse import quote, unquote, urlencode, urlsplit
from urllib.request import HTTPRedirectHandler, HTTPSHandler, ProxyHandler, Request, build_opener

if sys.version_info < (3, 10):
    sys.exit("NICo UI requires Python 3.10 or newer.")
sys.path.insert(0, str(Path(__file__).resolve().parent))
import terminal
import kubernetes


PROXY_PATH = "/proxy/nico-rest/"
MAX_BODY = 16 * 1024 * 1024
MAX_RESPONSE = 64 * 1024 * 1024


class ConfigurationError(ValueError):
    pass


class UpstreamError(Exception):
    pass


def endpoint(value, name):
    try:
        parsed = urlsplit(value)
        valid = (parsed.scheme in ("http", "https") and parsed.hostname and parsed.port != 0
                 and not parsed.username and not parsed.password and not parsed.query
                 and not parsed.fragment and not any(c.isspace() for c in value))
    except ValueError:
        valid = False
    if not valid:
        raise ConfigurationError(f"{name} must be an http(s) URL without credentials, query or fragment")
    return value


class Settings:
    def __init__(self, env, bundle_dir):
        def required(name):
            value = env.get(name, "").strip()
            if not value:
                raise ConfigurationError(f"Set {name}; see demo.env.example")
            return value

        self.web = (Path(bundle_dir) / "web").resolve()
        if not (self.web / "index.html").is_file():
            raise ConfigurationError("Missing web/index.html. Extract the complete portable zip first.")
        self.rest_url = endpoint(required("NICO_REST_URL"), "NICO_REST_URL").rstrip("/") + "/"
        self.token_url = endpoint(required("NICO_TOKEN_URL"), "NICO_TOKEN_URL")
        self.organization = required("NICO_ORGANIZATION")
        self.client_id = required("NICO_CLIENT_ID")
        if env.get("NICO_CLIENT_SECRET") and env.get("NICO_CLIENT_SECRET_FILE"):
            raise ConfigurationError("Set only one of NICO_CLIENT_SECRET and NICO_CLIENT_SECRET_FILE")
        if env.get("NICO_CLIENT_SECRET_FILE"):
            try:
                self.secret = Path(env["NICO_CLIENT_SECRET_FILE"]).expanduser().read_text().strip()
            except (OSError, UnicodeError):
                raise ConfigurationError("Cannot read NICO_CLIENT_SECRET_FILE") from None
        else:
            self.secret = env.get("NICO_CLIENT_SECRET", "").strip()
        if not self.secret:
            raise ConfigurationError("Set NICO_CLIENT_SECRET or NICO_CLIENT_SECRET_FILE")
        try:
            self.port = int(env.get("NICO_UI_PORT", "8080"))
            self.timeout = float(env.get("NICO_REQUEST_TIMEOUT", "30"))
            if not 1 <= self.port <= 65535 or not math.isfinite(self.timeout) or not 0 < self.timeout <= 300:
                raise ValueError()
        except ValueError:
            raise ConfigurationError("NICO_UI_PORT must be 1–65535; NICO_REQUEST_TIMEOUT must be 0–300 seconds") from None
        self.bind_address = env.get("NICO_UI_BIND_ADDRESS", "127.0.0.1")
        self.public_origin = env.get("NICO_UI_PUBLIC_ORIGIN", "").rstrip("/")
        try:
            bind = ipaddress.IPv4Address(self.bind_address)
            if self.public_origin:
                public = urlsplit(endpoint(self.public_origin, "NICO_UI_PUBLIC_ORIGIN"))
                if (public.scheme != "http" or public.path or (public.port or 80) != self.port
                        or public.hostname == "0.0.0.0"):
                    raise ValueError()
            elif not bind.is_loopback:
                raise ValueError()
        except ValueError:
            raise ConfigurationError("Set NICO_UI_BIND_ADDRESS to an IPv4 address; network access requires NICO_UI_PUBLIC_ORIGIN=http://host:NICO_UI_PORT (no path)") from None
        try:
            self.kubernetes = kubernetes.Settings(env, self.timeout)
        except ValueError as error:
            raise ConfigurationError(str(error)) from None
        try:
            self.ssh_access = terminal.profiles(env.get("NICO_SSH_ACCESS_JSON", "{}"))
        except (ValueError, TypeError):
            raise ConfigurationError("NICO_SSH_ACCESS_JSON requires per-site SSH profiles (host, optional vmCommand/proxyJump) or local profiles (mode: local, optional vmCommand)") from None
        # Flat fields cover the usual single-site booth setup. Keep the existing
        # JSON map as an explicit advanced override for multiple sites.
        if not self.ssh_access:
            mode = env.get("NICO_VM_MODE", "off")
            if mode not in ("off", "local", "ssh"):
                raise ConfigurationError("Set NICO_VM_MODE to off, local or ssh in demo.env")
            if mode != "off":
                site = required("NICO_SITE_ID")
                profile = {"mode": mode, "vmCommand": env.get("NICO_VM_COMMAND", "vm")}
                if mode == "ssh":
                    profile["host"] = required("NICO_VM_HOST")
                    if env.get("NICO_VM_PROXY_JUMP"):
                        profile["proxyJump"] = env["NICO_VM_PROXY_JUMP"]
                try:
                    self.ssh_access = terminal.profiles(json.dumps({site: profile}))
                except ValueError:
                    raise ConfigurationError("Check NICO_VM_COMMAND, NICO_VM_HOST and NICO_VM_PROXY_JUMP in demo.env") from None
        enabled = env.get("NICO_TERMINAL_ENABLED", "true").lower()
        if enabled not in ("true", "false"):
            raise ConfigurationError("NICO_TERMINAL_ENABLED must be true or false")
        self.terminal_enabled = enabled == "true" and bool(self.ssh_access)
        try:
            self.terminal_max_sessions = int(env.get("NICO_TERMINAL_MAX_SESSIONS", "16"))
            if not 1 <= self.terminal_max_sessions <= 64:
                raise ValueError()
        except ValueError:
            raise ConfigurationError("NICO_TERMINAL_MAX_SESSIONS must be an integer from 1 to 64") from None
        try:
            self.tls = ssl.create_default_context(cafile=env.get("NICO_CA_FILE") or None)
        except (OSError, ssl.SSLError):
            raise ConfigurationError("Cannot load NICO_CA_FILE") from None

    def public_config(self):
        return {"dataMode": "live", "organization": self.organization,
                "nicoApiBasePath": PROXY_PATH, "kubernetesStatusEnabled": self.kubernetes.enabled,
                "kubernetesApiBasePath": kubernetes.PROXY_PATH,
                "serverAuthEnabled": True, "sshAccess": self.ssh_access,
                "terminalEnabled": self.terminal_enabled, "terminalPath": "/terminal"}


class NoRedirect(HTTPRedirectHandler):
    # Never forward a service token or client credentials to a redirect target.
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def opener(settings):
    return build_opener(ProxyHandler({}), NoRedirect(), HTTPSHandler(context=settings.tls))


class TokenProvider:
    def __init__(self, settings):
        self.settings = settings
        self.lock = threading.Lock()
        self.token = ""
        self.expires_at = 0
        self.http = opener(settings)

    def invalidate(self, token):
        with self.lock:
            if self.token == token:
                self.expires_at = 0

    def get(self):
        with self.lock:
            if self.token and time.monotonic() < self.expires_at:
                return self.token
            body = urlencode({"grant_type": "client_credentials", "client_id": self.settings.client_id,
                              "client_secret": self.settings.secret}).encode()
            request = Request(self.settings.token_url, data=body,
                              headers={"Content-Type": "application/x-www-form-urlencoded", "Accept": "application/json"})
            try:
                with self.http.open(request, timeout=self.settings.timeout) as response:
                    raw = response.read(1024 * 1024 + 1)
                    if len(raw) > 1024 * 1024:
                        raise ValueError()
                    payload = json.loads(raw)
                token = payload["access_token"]
                lifetime = float(payload["expires_in"])
                if (not isinstance(token, str) or not token or any(c.isspace() or ord(c) < 32 for c in token)
                        or not math.isfinite(lifetime) or lifetime <= 0):
                    raise ValueError()
            except HTTPError as error:
                error.close()
                raise UpstreamError(f"Token endpoint returned HTTP {error.code}; check the client credentials and service-account configuration.") from None
            except (URLError, OSError, http.client.HTTPException):
                raise UpstreamError("Token endpoint is unreachable; check the URL, tunnel and TLS trust.") from None
            except (ValueError, KeyError, TypeError):
                raise UpstreamError("Token endpoint returned an invalid access_token or expires_in.") from None
            self.token = token
            self.expires_at = time.monotonic() + max(lifetime * 0.5, lifetime - 30)
            return token


class DemoServer(ThreadingHTTPServer):
    daemon_threads = True

    def __init__(self, settings, address=None):
        self.settings = settings
        self.tokens = TokenProvider(settings)
        self.http = opener(settings)
        self.terminals = terminal.Sessions(settings.terminal_max_sessions)
        self.kubernetes = kubernetes.Client(settings.kubernetes)
        super().__init__(address or (settings.bind_address, settings.port), Handler)

    def server_close(self):
        self.terminals.close()
        super().server_close()

    def nico_get(self, relative):
        """Read authoritative inventory using the same renewable server identity."""
        url = self.settings.rest_url + "v2/org/" + quote(self.settings.organization, safe="") + "/nico/" + relative
        for attempt in range(2):
            try:
                token = self.tokens.get()
                request = Request(url, headers={"Authorization": "Bearer " + token, "Accept": "application/json"})
                with self.http.open(request, timeout=self.settings.timeout) as response:
                    data = response.read(8 * 1024 * 1024 + 1)
                    if len(data) > 8 * 1024 * 1024:
                        raise ValueError()
                    return json.loads(data), response.headers
            except HTTPError as error:
                error.close()
                if error.code == 401 and attempt == 0:
                    self.tokens.invalidate(token)
                    continue
                raise terminal.TerminalError(f"NICo inventory returned HTTP {error.code}. Refresh the UI and check the configured account's access.") from None
            except (UpstreamError, URLError, OSError, ValueError, http.client.HTTPException):
                raise terminal.TerminalError("Cannot verify the instance in NICo. Check API connectivity and credentials.") from None


class Handler(BaseHTTPRequestHandler):
    # Do not prefetch bytes after the HTTP headers: they belong to the WebSocket.
    rbufsize = 0
    server_version = "NICoDemo"
    sys_version = ""

    def setup(self):
        super().setup()
        self.connection.settimeout(self.server.settings.timeout)

    def log_message(self, format, *args):
        # No request paths, query strings, bodies, credentials or backend errors.
        pass

    def send_bytes(self, status, body=b"", content_type="application/json", extra=None):
        self.send_response(status)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        self.send_header("X-Content-Type-Options", "nosniff")
        self.send_header("X-Frame-Options", "DENY")
        for key, value in (extra or {}).items():
            self.send_header(key, value)
        self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(body)

    def error(self, status, message):
        self.send_bytes(status, json.dumps({"message": message}).encode())

    def trusted_request(self):
        port = self.server.server_port
        hosts = {f"127.0.0.1:{port}", f"localhost:{port}"}
        if self.server.settings.public_origin:
            hosts.add(urlsplit(self.server.settings.public_origin).netloc)
        # Host checks also prevent browser DNS rebinding against the local proxy.
        if self.headers.get("Host", "") not in hosts:
            self.error(403, "Open this server through its configured public or localhost URL.")
            return False
        if self.headers.get("Origin") not in (None, "http://" + self.headers["Host"]):
            self.error(403, "Cross-origin requests are not allowed.")
            return False
        if self.headers.get("Sec-Fetch-Site") not in (None, "none", "same-origin"):
            self.error(403, "Cross-origin requests are not allowed.")
            return False
        if self.command not in ("GET", "HEAD"):
            if self.headers.get("Origin") != "http://" + self.headers["Host"]:
                self.error(403, "Mutations require the local UI origin.")
                return False
            if (self.command != "DELETE" or self.headers.get("Content-Length", "0") != "0") and self.headers.get_content_type() != "application/json":
                self.error(415, "Mutations require application/json.")
                return False
        return True

    def handle_request(self):
        try:
            if not self.trusted_request():
                return
            parsed = urlsplit(self.path)
            decoded = unquote(parsed.path)
            normalized = decoded
            for _ in range(5):
                expanded = unquote(normalized)
                if expanded == normalized:
                    break
                normalized = expanded
            if (parsed.scheme or parsed.netloc or "\\" in normalized
                    or any(ord(c) < 32 for c in normalized)
                    or any(part in (".", "..") for part in normalized.split("/"))):
                self.error(400, "Invalid request path.")
            elif parsed.path.startswith(PROXY_PATH):
                self.proxy(parsed)
            elif parsed.path.startswith(kubernetes.PROXY_PATH):
                kubernetes.serve(self, parsed)
            elif parsed.path == "/terminal":
                terminal.serve(self)
            elif self.command not in ("GET", "HEAD"):
                self.error(405, "This route is read-only.")
            elif parsed.path in ("/config.js", "/nico-ui/config.js"):
                config = json.dumps(self.server.settings.public_config(), ensure_ascii=True)
                self.send_bytes(200, ("window.NICO_UI_CONFIG = Object.freeze(" + config + ");\n").encode(), "text/javascript")
            elif parsed.path == "/healthz":
                self.send_bytes(200, b'{"status":"running"}')
            else:
                self.static_file(decoded)
        except UpstreamError as error:
            self.error(502, str(error))
        except (BrokenPipeError, ConnectionResetError, socket.timeout):
            pass
        except (ValueError, OSError, http.client.HTTPException):
            self.error(502, "The request could not be completed. Check backend connectivity.")

    def static_file(self, path):
        # Only web/ is served; .env, Python, Bash and adjacent secrets stay private.
        if path == "/nico-ui":
            self.send_bytes(302, extra={"Location": "/nico-ui/"})
            return
        if path.startswith("/nico-ui/"):
            path = path[len("/nico-ui"):]
        relative = path.lstrip("/") or "index.html"
        target = (self.server.settings.web / relative).resolve()
        if (not target.is_relative_to(self.server.settings.web) or not target.is_file()
                or any(part.startswith(".") for part in Path(relative).parts)
                or target.suffix not in (".html", ".js", ".css", ".svg", ".png")):
            self.error(404, "Not found.")
            return
        self.send_bytes(200, target.read_bytes(), mimetypes.guess_type(target.name)[0] or "application/octet-stream")

    def proxy(self, parsed):
        relative = parsed.path[len(PROXY_PATH):]
        scope = "v2/org/" + quote(self.server.settings.organization, safe="") + "/nico/"
        if not relative.startswith(scope):
            self.error(403, "Only the configured NICo organization is available through this proxy.")
            return
        if self.headers.get("Transfer-Encoding") or len(self.headers.get_all("Content-Length", [])) > 1:
            self.error(400, "Unsupported request framing.")
            return
        try:
            length = int(self.headers.get("Content-Length", "0"))
            if not 0 <= length <= MAX_BODY:
                raise ValueError()
        except ValueError:
            self.error(413, "Request body must be at most 16 MiB.")
            return
        body = self.rfile.read(length) if length else None
        if body is not None and len(body) != length:
            self.error(400, "Incomplete request body.")
            return
        url = self.server.settings.rest_url + relative + ("?" + parsed.query if parsed.query else "")
        token = self.server.tokens.get()
        headers = {"Authorization": "Bearer " + token, "Accept": "application/json"}
        if body is not None:
            headers["Content-Type"] = "application/json"
        for attempt in range(2):
            try:
                response = self.server.http.open(Request(url, data=body, headers=headers, method=self.command),
                                                 timeout=self.server.settings.timeout)
            except HTTPError as error:
                response = error
            except (URLError, OSError, http.client.HTTPException):
                raise UpstreamError("NICo REST is unreachable; check NICO_REST_URL and its network connection.") from None
            with response:
                status = response.code
                if status == 401:
                    self.server.tokens.invalidate(token)
                    # Never replay a mutation, including an ambiguous response.
                    if self.command in ("GET", "HEAD") and attempt == 0:
                        token = self.server.tokens.get()
                        headers["Authorization"] = "Bearer " + token
                        continue
                if 300 <= status < 400:
                    raise UpstreamError("NICo REST redirected the request; configure its final API URL.")
                payload = response.read(MAX_RESPONSE + 1)
                if len(payload) > MAX_RESPONSE:
                    raise UpstreamError("NICo REST response exceeded 64 MiB.")
                # Preserve pagination and error status/body, not upstream cookies or redirects.
                extra = {key: response.headers[key] for key in ("X-Pagination", "Retry-After") if key in response.headers}
                self.send_bytes(status, payload, response.headers.get("Content-Type", "application/json"), extra)
                return

    do_GET = handle_request
    do_HEAD = handle_request
    do_POST = handle_request
    do_PATCH = handle_request
    do_PUT = handle_request
    do_DELETE = handle_request


def main():
    def stop(signum, frame):
        raise KeyboardInterrupt()

    signal.signal(signal.SIGTERM, stop)
    parser = argparse.ArgumentParser(description="Serve the standalone NICo demo. Configure with demo.env; see README.md.")
    parser.add_argument("--check", action="store_true", help="validate configuration, port availability, NICo REST access and enabled Kubernetes collections without serving requests")
    args = parser.parse_args()
    try:
        settings = Settings(os.environ, Path(__file__).resolve().parent)
        with DemoServer(settings) as server:
            server.tokens.get()  # Fail clearly before claiming the UI is ready.
            if args.check:
                print("Configuration, local port and token acquisition OK.")
                sites, _ = server.nico_get("site?pageNumber=1&pageSize=1")
                if not isinstance(sites, list):
                    raise UpstreamError("NICo REST returned an unexpected site list; check NICO_REST_URL.")
                print("NICo REST site-list access OK.")
                if settings.kubernetes.enabled:
                    for path, (_, kind) in kubernetes.COLLECTIONS.items():
                        count = len(json.loads(server.kubernetes.get(path))["items"])
                        print(f"Kubernetes {kind}: {count} records OK.")
                return 0
            origin = settings.public_origin or f"http://127.0.0.1:{server.server_port}"
            print(f"NICo UI: {origin}/nico-ui/", flush=True)
            print("Live API · server-managed authentication · Ctrl+C to stop", flush=True)
            server.serve_forever()
    except KeyboardInterrupt:
        return 0
    except (ConfigurationError, UpstreamError, kubernetes.KubernetesError, terminal.TerminalError) as error:
        print(f"NICo UI: {error}", file=sys.stderr)
        return 1
    except OSError:
        print("NICo UI: Cannot bind the local port. Stop the existing server or set NICO_UI_PORT.", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
