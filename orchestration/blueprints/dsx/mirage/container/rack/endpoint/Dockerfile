# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
FROM golang:1.25.12@sha256:dbeddb5e728ea4b5ba7920574413e311025ffa42d196793857e4d160e8dfe60d AS archive-trust
FROM ubuntu@sha256:261d8cb462e9e7dba34577fd5e443220b1d9cc650157958bbab4523a5c5124e2 AS endpoint
ARG APT_SNAPSHOT=20261201T000000Z
COPY --from=archive-trust /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
RUN test "$(dpkg --print-architecture)" = arm64 && \
    sed -i "s|http://ports.ubuntu.com/ubuntu-ports|https://snapshot.ubuntu.com/ubuntu/${APT_SNAPSHOT}|g" /etc/apt/sources.list.d/ubuntu.sources && \
    rm -rf /var/lib/apt/lists/* && apt-get -o Acquire::Check-Valid-Until=false update && \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends ca-certificates dbus systemd systemd-sysv iproute2 python3 && \
    test -x /usr/lib/systemd/systemd-socket-proxyd && \
    install -d /usr/share/mirage /etc/mirage/endpoints /etc/systemd/network && \
    dpkg-query -W > /usr/share/mirage/packages.tsv && \
    rm -rf /var/lib/apt/lists/* && rm -f /var/lib/dbus/machine-id && truncate -s 0 /etc/machine-id
COPY mirage-endpoint@.service /etc/systemd/system/
COPY --chmod=0755 configure-endpoint /usr/local/sbin/mirage-configure-endpoint
COPY eth0.network /etc/systemd/network/10-mirage-endpoint.network
RUN systemctl enable systemd-networkd dbus.socket
CMD ["/sbin/init"]

FROM endpoint AS power-shelf
RUN echo power-shelf > /usr/share/mirage/role

FROM endpoint AS nvlink-switch-tray
RUN echo nvlink-switch-tray > /usr/share/mirage/role
