#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Install a pinned vendor userspace switch into one fleet-owned Incus worker."""
import re
import subprocess
import sys

def install(node, fleet, image):
    if image != "bundled" and not re.fullmatch(r"sha256:[a-f0-9]{64}", image):
        raise ValueError("expected a local immutable Docker image ID")
    def run(*args, **kwargs):
        return subprocess.check_output(args, **kwargs).strip()
    if run("incus", "config", "get", node, "user.dsx.fleet").decode() != fleet:
        raise ValueError("foreign worker")
    if image != "bundled" and run("docker", "image", "inspect", "--format", "{{.Id}}", image).decode() != image:
        raise ValueError("image identity changed")
    inside = ["incus", "exec", node, "--"]
    root = "/opt/dsx/ovs/vendor" if image == "bundled" else "/opt/dsx/ovs/" + image.split(":")[1]
    if image == "bundled":
        run(*inside, "chroot", root, "/usr/lib/openvswitch-switch/ovs-vswitchd", "--version")
    elif subprocess.run([*inside, "test", "-d", root]).returncode:
        container = run("docker", "create", image).decode()
        try:
            with subprocess.Popen(["docker", "export", container], stdout=subprocess.PIPE) as stream:
                run(*inside, "sh", "-ec", """
mkdir -p /opt/dsx/ovs
stage=$(mktemp -d /opt/dsx/ovs/.stage.XXXXXX)
trap 'rm -rf "$stage"' EXIT
tar --no-same-owner -C "$stage" -xf -
test -f "$stage/usr/local/lib/dsx/netlink.so"
chroot "$stage" /usr/lib/openvswitch-switch/ovs-vswitchd --version
mv -T "$stage" "$1"
""", "install", root, stdin=stream.stdout)
                if stream.wait():
                    raise RuntimeError("switch image export failed")
        finally:
            run("docker", "rm", container)
    # The service uses the worker network and OVSDB. Keep the vendor's loader
    # and libraries in their own root so the Debian worker can upgrade independently.
    unit = f"""[Service]
RootDirectory={root}
RootDirectoryStartOnly=yes
MountAPIVFS=yes
BindPaths=/run/openvswitch /dev/net/tun
ExecStartPre=/usr/local/lib/dsx/ovs-schema {root}/usr/share/openvswitch/vswitch.ovsschema
ExecStart=
ExecStart=/usr/lib/openvswitch-switch/ovs-vswitchd unix:/run/openvswitch/db.sock --pidfile --no-chdir
"""
    schema = """#!/bin/sh
set -eu
socket=unix:/run/openvswitch/db.sock
if [ "$(ovsdb-client get-schema-cksum "$socket" Open_vSwitch)" != "$(ovsdb-tool schema-cksum "$1")" ]; then
    ovsdb-client convert "$socket" "$1"
fi
"""
    run(*inside, "install", "-d", "/usr/local/lib/dsx", "/etc/systemd/system/ovs-vswitchd.service.d")
    run(*inside, "sh", "-ec", 'cat > /usr/local/lib/dsx/ovs-schema.new; chmod 755 /usr/local/lib/dsx/ovs-schema.new; mv /usr/local/lib/dsx/ovs-schema.new /usr/local/lib/dsx/ovs-schema', input=schema.encode())
    run(*inside, "sh", "-ec", """
dst=/etc/systemd/system/ovs-vswitchd.service.d/vendor.conf
cat > "$dst.new"
changed=0
cmp -s "$dst" "$dst.new" || changed=1
mv "$dst.new" "$dst"
install -m 0644 "$1/usr/local/lib/dsx/netlink.so" /usr/local/lib/dsx/netlink.so.new
mv /usr/local/lib/dsx/netlink.so.new /usr/local/lib/dsx/netlink.so
printf '%s\n' 'export LD_PRELOAD=/usr/local/lib/dsx/netlink.so' > /usr/local/lib/dsx/nl2docad.env
systemctl daemon-reload
if [ "$changed" = 1 ]; then systemctl restart ovs-vswitchd; else systemctl start ovs-vswitchd; fi
systemctl is-active --quiet ovs-vswitchd
""", "install", root, input=unit.encode())


if __name__ == "__main__":
    install(*sys.argv[1:])
