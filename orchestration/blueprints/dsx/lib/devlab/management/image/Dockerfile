# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
ARG UBUNTU_IMAGE=ubuntu@sha256:261d8cb462e9e7dba34577fd5e443220b1d9cc650157958bbab4523a5c5124e2
FROM ${UBUNTU_IMAGE} AS archive-trust
# Ubuntu's minimal rootfs includes its archive signing key but no HTTPS CA bundle.
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates

FROM ${UBUNTU_IMAGE}
COPY --from=archive-trust /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
ARG BASE_SNAP
ARG BASE_REVISION
ARG MICROK8S_REVISION
ARG APT_SNAPSHOT
RUN test "$(dpkg --print-architecture)" = arm64 && test -n "$APT_SNAPSHOT" && \
    sed -i "s|http://ports.ubuntu.com/ubuntu-ports|https://snapshot.ubuntu.com/ubuntu/${APT_SNAPSHOT}|g" /etc/apt/sources.list.d/ubuntu.sources && \
    apt-get -o Acquire::Check-Valid-Until=false update && \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends systemd systemd-sysv snapd sudo kmod iproute2 iptables mount curl python3 squashfs-tools ca-certificates && \
    rm -rf /var/lib/apt/lists/*
RUN mkdir -p /opt/dsx/snaps && cd /opt/dsx/snaps && \
    snap download "$BASE_SNAP" --revision="$BASE_REVISION" --basename=base && \
    snap download microk8s --revision="$MICROK8S_REVISION" --basename=microk8s && \
    unsquashfs -cat microk8s.snap meta/snap.yaml | grep -Fx "base: $BASE_SNAP" && \
    echo "$MICROK8S_REVISION" > revision
# The MicroK8s classic snap also requires the system snap, even with snapd installed by apt.
RUN cd /opt/dsx/snaps && snap download snapd --revision=28331 --basename=snapd
COPY first-boot /usr/local/sbin/dsx-management-first-boot
RUN chmod 0755 /usr/local/sbin/dsx-management-first-boot && \
    systemctl mask systemd-networkd.service systemd-networkd.socket systemd-networkd-wait-online.service systemd-resolved.service && \
    systemctl enable snapd.socket && rm -f /etc/ssh/ssh_host_* /var/lib/dbus/machine-id && truncate -s0 /etc/machine-id
CMD ["/sbin/init"]
