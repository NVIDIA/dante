# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
ARG BUILDER_IMAGE=docker.io/library/golang:1.25.12@sha256:dbeddb5e728ea4b5ba7920574413e311025ffa42d196793857e4d160e8dfe60d
ARG VM_BUILDER_IMAGE=docker.io/library/golang:1.26.10@sha256:cfa27959837144bf4649802ba38e59daffd0dd2a7994aa83daaf113285b0f551
ARG RUNTIME_IMAGE=docker.io/library/ubuntu:22.04@sha256:b000e69a50ff940390233025e7a337fb8469b509e2334fa4d018ac30f3e18cdb
ARG VENDOR_BASE=docker.io/library/ubuntu:24.04@sha256:562111b88caa79c71391c0c4d3c2114a7d5c35915c20561fd893cb1e07929e6b
ARG WORKER_IMAGE=docker.io/kindest/node@sha256:7416a61b42b1662ca6ca89f02028ac133a309a2a30ba309614e8ec94d976dc5a
FROM ${BUILDER_IMAGE} AS go-source
WORKDIR /source/src/dante
COPY src/dante/go.mod src/dante/go.sum ./
RUN go mod download
COPY src/dante/ ./
FROM go-source AS scout-build
RUN CGO_ENABLED=0 go build -trimpath -buildvcs=false -o /out/dsx-scout ./cmd/dsx-scout
FROM go-source AS builder
RUN CGO_ENABLED=0 go build -trimpath -buildvcs=false -o /out/dante . && CGO_ENABLED=0 go build -trimpath -buildvcs=false -o /out/rms-test-runner ./cmd/rms-test-runner
FROM ${BUILDER_IMAGE} AS sf-build
WORKDIR /source
COPY devlab/guestless-sf/go.mod devlab/guestless-sf/go.sum ./
RUN go mod download
COPY devlab/guestless-sf/ ./
RUN CGO_ENABLED=0 go build -trimpath -buildvcs=false -o /out/device-plugin .

FROM ${VENDOR_BASE} AS netlink-build
RUN apt-get update && apt-get install -y --no-install-recommends gcc libc6-dev
COPY devlab/guestless-ovs/netlink.c /tmp/netlink.c
RUN gcc -std=c11 -Wall -Wextra -Werror -O2 -shared -fPIC /tmp/netlink.c -o /tmp/netlink.so

FROM ${VENDOR_BASE} AS vendor-ovs
ARG TARGETARCH
ARG repository=https://linux.mellanox.com/public/repo/doca/3.4.0/ubuntu24.04
ADD --checksum=sha256:86a70649496819f9335a16d3fc8cee889246fcb62a20edc3e0532117068c0619 https://linux.mellanox.com/public/repo/doca/3.4.0/ubuntu24.04/arm64/nvidia-doca-debian-gpg-public-key.asc /usr/share/keyrings/dsx-doca.asc
RUN chmod 0644 /usr/share/keyrings/dsx-doca.asc && apt-get update && \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends ca-certificates && \
    echo "deb [signed-by=/usr/share/keyrings/dsx-doca.asc] $repository/$TARGETARCH/ ./" > /etc/apt/sources.list.d/dsx-doca.list && \
    apt-get update && apt-get install --download-only -y --no-install-recommends doca-openvswitch-switch=3.4.0040-1 && \
    for pkg in /var/cache/apt/archives/*.deb; do dpkg-deb -x "$pkg" / || exit 1; done && \
    ldconfig && /usr/lib/openvswitch-switch/ovs-vswitchd --version && rm -rf /var/cache/apt/archives/*.deb /var/lib/apt/lists/*
COPY --from=netlink-build /tmp/netlink.so /usr/local/lib/dsx/netlink.so

FROM ${WORKER_IMAGE} AS devlab
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends openvswitch-switch lldpd && \
    systemctl --root=/ disable openvswitch-switch.service lldpd.service && rm -rf /var/lib/apt/lists/*
COPY --from=vendor-ovs / /opt/dsx/ovs/vendor/
COPY --from=sf-build /out/device-plugin /usr/local/lib/dsx/device-plugin
# Rack images install the discovery entrypoint into their own NRI directory.
# Its distinct name lets downstream builds check for this capability.
RUN mkdir -p /opt/nri/plugins && ln -s /usr/local/lib/dsx/device-plugin /opt/nri/plugins/71-dsx-kube-proxy && \
    ln -s device-plugin /usr/local/lib/dsx/72-devlab-nico-discovery
COPY --from=scout-build /out/dsx-scout /usr/local/bin/dsx-scout
COPY devlab/assets/ /opt/dsx/devlab/
COPY --chmod=0755 devlab/entrypoint.sh /usr/local/bin/devlab
COPY LICENSE THIRD_PARTY_NOTICE /usr/share/doc/devlab/
COPY LICENSES/ /usr/share/doc/devlab/LICENSES/
USER 65532:65532
STOPSIGNAL SIGTERM
ENTRYPOINT ["/usr/local/bin/devlab"]
CMD []

FROM ${VM_BUILDER_IMAGE} AS vm-tools
COPY ci/vmctl-artifacts/fetch-release.sh /tmp/
RUN bash /tmp/fetch-release.sh /source/vmctl
WORKDIR /source/vmctl
RUN mkdir -p /out/linux-amd64 /out/linux-arm64 && \
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -o /out/linux-amd64/vm ./cmd/vm && \
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -o /out/linux-amd64/vm-bmc-virsh ./library/bmc/shims/virsh/cmd/vm-bmc-virsh && \
    CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -buildvcs=false -o /out/linux-arm64/vm ./cmd/vm
FROM go-source AS devlab-source
WORKDIR /source
COPY devlab/ devlab/
COPY container/Dockerfile.dsx container/Dockerfile.dsx
COPY LICENSE THIRD_PARTY_NOTICE ./
COPY LICENSES/ LICENSES/
RUN tar --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner \
    --exclude=src/dante/dante -czf /devlab-source.tar.gz \
    container/Dockerfile.dsx devlab src/dante LICENSE THIRD_PARTY_NOTICE LICENSES

FROM ${RUNTIME_IMAGE} AS dante
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates openssh-client python3 python3-yaml bash curl git jq rsync util-linux iproute2 unzip && rm -rf /var/lib/apt/lists/*
COPY container/install-tools-dsx.sh /tmp/install-tools.sh
RUN bash /tmp/install-tools.sh && rm /tmp/install-tools.sh
COPY --from=builder /out/ /usr/local/bin/
COPY --from=devlab-source /devlab-source.tar.gz /dante/devlab-source.tar.gz
COPY --from=scout-build /out/dsx-scout /usr/local/bin/
COPY devlab/assets/ /opt/dsx/devlab/
COPY --from=vm-tools /out/ /dante/src/nico-vm-tools/
COPY src/dante/pkg/dsx/nico_vm/ssh-instance /dante/src/nico-vm-tools/ssh-instance
COPY src/skills/ /dante/src/skills/
ENV DANTE_SKILLS_DIR=/dante/src/skills
COPY LICENSE THIRD_PARTY_NOTICE /usr/share/doc/dante/
COPY LICENSES/ /usr/share/doc/dante/LICENSES/
COPY --from=vm-tools /source/vmctl/LICENSE /usr/share/doc/dante/LICENSES/vmctl-MIT.txt
COPY iac/ /iac/
WORKDIR /workspace
ENTRYPOINT ["/usr/local/bin/dante"]
