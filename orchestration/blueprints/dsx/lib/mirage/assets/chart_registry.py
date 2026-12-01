# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Serve OCI manifest reads over pod-local TLS for the DPF chart metadata client."""

import http.client
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import re
import ssl
import sys


class RegistryHandler(BaseHTTPRequestHandler):
    def fetch(self):
        if self.path != "/v2/" and not re.fullmatch(
            r"/v2/[a-zA-Z0-9_./-]+/manifests/[a-zA-Z0-9_.:-]+", self.path
        ):
            self.send_error(404)
            return
        upstream = http.client.HTTPConnection(sys.argv[1], timeout=20)
        try:
            upstream.request(self.command, self.path, headers={"Accept": self.headers.get("Accept", "*/*")})
            response = upstream.getresponse()
            self.send_response(response.status)
            for key in (
                "Content-Type",
                "Content-Length",
                "Docker-Content-Digest",
                "Docker-Distribution-Api-Version",
            ):
                if response.getheader(key):
                    self.send_header(key, response.getheader(key))
            self.end_headers()
            if self.command != "HEAD":
                while chunk := response.read(65536):
                    self.wfile.write(chunk)
        finally:
            upstream.close()

    do_GET = do_HEAD = fetch


class RegistryServer(ThreadingHTTPServer):
    def get_request(self):
        sock, addr = super().get_request()
        try:
            sock.settimeout(20)
            ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
            ctx.load_cert_chain("/mirage-tls/tls.crt", "/mirage-tls/tls.key")
            return ctx.wrap_socket(sock, server_side=True), addr
        except Exception:
            sock.close()
            raise


if __name__ == "__main__":
    RegistryServer(("127.0.0.1", int(sys.argv[2])), RegistryHandler).serve_forever()
