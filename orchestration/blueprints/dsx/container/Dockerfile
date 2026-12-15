# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
ARG BUILDER_IMAGE
ARG VM_BUILDER_IMAGE
ARG RUNTIME_IMAGE
FROM ${BUILDER_IMAGE} AS builder
WORKDIR /source/src/dante
COPY src/dante/go.mod src/dante/go.sum ./
RUN go mod download
COPY src/dante/ ./
RUN CGO_ENABLED=0 go build -trimpath -buildvcs=false -o /out/dante . && CGO_ENABLED=0 go build -trimpath -buildvcs=false -o /out/rms-test-runner ./cmd/rms-test-runner
FROM ${VM_BUILDER_IMAGE} AS vm-tools
COPY ci/vmctl-artifacts/fetch-release.sh /tmp/
RUN bash /tmp/fetch-release.sh /source/vmctl
WORKDIR /source/vmctl
RUN mkdir -p /out/linux-amd64 /out/linux-arm64 && \
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -o /out/linux-amd64/vm ./cmd/vm && \
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -o /out/linux-amd64/vm-bmc-virsh ./library/bmc/shims/virsh/cmd/vm-bmc-virsh && \
    CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -buildvcs=false -o /out/linux-arm64/vm ./cmd/vm
FROM ${RUNTIME_IMAGE}
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates openssh-client python3 python3-yaml bash curl git jq rsync util-linux iproute2 unzip && rm -rf /var/lib/apt/lists/*
COPY container/install-tools-dsx.sh /tmp/install-tools.sh
RUN bash /tmp/install-tools.sh && rm /tmp/install-tools.sh
COPY --from=builder /out/ /usr/local/bin/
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
