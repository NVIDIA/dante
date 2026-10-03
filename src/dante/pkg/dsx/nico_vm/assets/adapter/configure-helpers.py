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
    proxy = helpers / "bmc-proxy/main.go"
    text = proxy.read_text()
    if "func danteRuntimePath(" not in text:
        for variable, default in [
            ("DANTE_DPF_MEDIA_DIRECTORY", "/var/lib/nico-local/dpf-media"),
            ("DANTE_DPF_INSTALLER_TEMPLATE", "/usr/share/nico-local/boot-artifacts/dpu-installer-template.img"),
        ]:
            text = replace(text, '"' + default + '"', 'danteRuntimePath("' + variable + '", "' + default + '")')
        text = replace(text, "func main() {", '''func danteRuntimePath(variable, fallback string) string {
	if value := os.Getenv(variable); value != "" {
		return value
	}
	return fallback
}

func main() {''')
        proxy.write_text(text)
    proxy = helpers / "registry-proxy/main.go"
    text = proxy.read_text()
    if 'if args[2] == "-" && args[3] == "-"' not in text:
        text = replace(text,
            "if err := server.ListenAndServeTLS(args[2], args[3]); !errors.Is(err, http.ErrServerClosed) {",
            'serve := func() error {\n\t\tif args[2] == "-" && args[3] == "-" { return server.ListenAndServe() }; return server.ListenAndServeTLS(args[2], args[3])\n\t}\n\tif err := serve(); !errors.Is(err, http.ErrServerClosed) {')
        proxy.write_text(text)


if __name__ == "__main__":
    configure(Path(sys.argv[1]))
