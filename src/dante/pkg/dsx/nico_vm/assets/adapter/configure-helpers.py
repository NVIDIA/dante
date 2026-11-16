#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Apply deployment-independent adaptations before caching NICo helpers."""
from pathlib import Path
import sys


def replace(text, old, new):
    if text.count(old) != 1:
        raise ValueError("NICo helper source contract changed: " + old)
    return text.replace(old, new)


def configure(source):
    helpers = source / "examples/nico-local-dpf/src"
    proxy = helpers / "registry-proxy/main.go"
    text = proxy.read_text()
    if 'if args[2] == "-" && args[3] == "-"' not in text:
        text = replace(text,
            "if err := server.ListenAndServeTLS(args[2], args[3]); !errors.Is(err, http.ErrServerClosed) {",
            'serve := func() error {\n\t\tif args[2] == "-" && args[3] == "-" { return server.ListenAndServe() }; return server.ListenAndServeTLS(args[2], args[3])\n\t}\n\tif err := serve(); !errors.Is(err, http.ErrServerClosed) {')
        proxy.write_text(text)


if __name__ == "__main__":
    configure(Path(sys.argv[1]))
