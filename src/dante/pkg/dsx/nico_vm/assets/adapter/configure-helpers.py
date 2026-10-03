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
    # Redfish clients authenticate with the token returned by session creation.
    # Keep the imported snapshot pristine; adapt its explicit header allowlist.
    text = proxy.read_text()
    if '"X-Auth-Token", "WWW-Authenticate"' not in text:
        text = replace(text, '\t"Location", "Retry-After",',
                       '\t"Location", "Retry-After", "X-Auth-Token", "WWW-Authenticate",')
        proxy.write_text(text)
    proxy = helpers / "registry-proxy/main.go"
    text = proxy.read_text()
    if 'if args[2] == "-" && args[3] == "-"' not in text:
        text = replace(text,
            "if err := server.ListenAndServeTLS(args[2], args[3]); !errors.Is(err, http.ErrServerClosed) {",
            'serve := func() error {\n\t\tif args[2] == "-" && args[3] == "-" { return server.ListenAndServe() }; return server.ListenAndServeTLS(args[2], args[3])\n\t}\n\tif err := serve(); !errors.Is(err, http.ErrServerClosed) {')
        proxy.write_text(text)
    configure_completion(helpers)


def configure_completion(helpers):
    """Keep installed-OS proof across the agent's intentional system reset."""
    proxy = helpers / "bmc-proxy/main.go"
    text = proxy.read_text()
    if "Handler:           http.HandlerFunc(handler.serveMediaHTTP)," not in text:
        text = replace(text, "Handler:           handler.media,",
                       "Handler:           http.HandlerFunc(handler.serveMediaHTTP),")
        proxy.write_text(text)
    status = helpers / "bmc-proxy/status.go"
    text = status.read_text()
    if "p.media.completed(id)" not in text:
        text = replace(text, '\tstatus.Phase = "waiting"', '''\tp.installMu.Lock()
	defer p.installMu.Unlock()
	status.Phase = "waiting"''')
        text = replace(text, "\tstatus.RequestID = id\n", '''\tstatus.RequestID = id
	completed, err := p.media.completed(id)
	if err != nil {
		return status, err
	}
	if completed {
		status.Phase = "booted"
		return status, nil
	}
''')
        text = replace(text, "\treturn observed, nil\n", '''\tif observed.Phase == "booted" {
		if err := p.media.markCompleted(id); err != nil {
			return status, err
		}
	}
	return observed, nil
''')
        status.write_text(text)
    media = helpers / "bmc-proxy/media.go"
    text = media.read_text()
    if '"invalidate prior installation completion: %w"' not in text:
        text = replace(text, '\tpath := filepath.Join(m.root, "accepted.new")', '''\tm.mu.Lock()
	defer m.mu.Unlock()
	previous, err := m.accepted()
	if err != nil {
		return err
	}
	if previous != id {
		if err := os.Remove(filepath.Join(m.root, "completed")); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("invalidate prior installation completion: %w", err)
		}
		if err := syncDirectory(m.root); err != nil {
			return err
		}
	}
	path := filepath.Join(m.root, "accepted.new")''')
        media.write_text(text)
    installer = helpers / "firmware-installer/status.go"
    text = installer.read_text()
    if 'args[0] == "await-ack"' not in text:
        text = replace(text, '\tstatusOnly := len(args) == 1 && args[0] == "status"', '''\tif len(args) == 1 && args[0] == "await-ack" {
		return awaitCompletionAck(ctx, cfg)
	}
	statusOnly := len(args) == 1 && args[0] == "status"''')
        installer.write_text(text)
    adapter = Path(__file__).parent
    for template, destination in [("bmc-completion.go.txt", "bmc-proxy/dante_completion.go"),
                                  ("firmware-completion.go.txt", "firmware-installer/dante_completion.go")]:
        path = helpers / destination
        path.write_bytes((adapter / template).read_bytes())
        path.chmod(0o644)
    dpu = helpers.parent / "dpu"
    unit = dpu / "nico-local-firmware-ack.service"
    unit.write_bytes((adapter / unit.name).read_bytes())
    unit.chmod(0o644)
    recipe = dpu / "Image.pkr.hcl"
    text = recipe.read_text()
    if 'source      = "nico-local-firmware-ack.service"' not in text:
        text = replace(text, '''  provisioner "file" {
    source      = "nico-local-firmware-status.service"''', '''  provisioner "file" {
    source      = "nico-local-firmware-ack.service"
    destination = "/tmp/nico-local-firmware-ack.service"
  }

  provisioner "file" {
    source      = "nico-local-firmware-status.service"''')
        text = replace(text, '      "sudo systemctl enable nico-local-firmware-status.service",', '''      "sudo systemctl enable nico-local-firmware-status.service",
      "sudo install -m 0644 /tmp/nico-local-firmware-ack.service /etc/systemd/system/nico-local-firmware-ack.service",
      "sudo systemctl enable nico-local-firmware-ack.service",''')
        recipe.write_text(text)


if __name__ == "__main__":
    configure(Path(sys.argv[1]))
