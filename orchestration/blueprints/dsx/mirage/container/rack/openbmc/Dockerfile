# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
FROM golang:1.25.12@sha256:dbeddb5e728ea4b5ba7920574413e311025ffa42d196793857e4d160e8dfe60d AS trust
FROM ubuntu@sha256:261d8cb462e9e7dba34577fd5e443220b1d9cc650157958bbab4523a5c5124e2 AS unpack
COPY --from=trust /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
RUN sed -i 's|http://ports.ubuntu.com/ubuntu-ports|https://snapshot.ubuntu.com/ubuntu/20261201T000000Z|g' /etc/apt/sources.list.d/ubuntu.sources && \
    apt-get -o Acquire::Check-Valid-Until=false update && \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends squashfs-tools ca-certificates
COPY notify-inventory mirage-bmc-inventory.service package-incus /recipe/
ARG ROLE
RUN --mount=from=openbmc-release,source=/,target=/input,ro \
    mkdir -p /output /rootfs && bash /recipe/package-incus "$ROLE" && \
    tar --acls --xattrs --xattrs-include='*' -xf /output/rootfs.tar.gz -C /rootfs && \
    install -d /rootfs/usr/share/mirage && \
    tar -xOzf /input/ast2700-default-obmc.tar.gz ast2700-default/obmc-phosphor-image-ast2700-default.manifest > /rootfs/usr/share/mirage/packages.tsv
FROM scratch AS native-bmc
COPY --from=unpack /rootfs/ /
CMD ["/sbin/init"]
FROM native-bmc AS host-bmc
FROM native-bmc AS dpu-bmc
