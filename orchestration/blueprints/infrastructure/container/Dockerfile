# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
ARG BUILDER_IMAGE
ARG RUNTIME_IMAGE
FROM ${BUILDER_IMAGE} AS builder
WORKDIR /source/src/dante
COPY src/dante/go.mod src/dante/go.sum ./
RUN go mod download
COPY src/dante/ ./
RUN CGO_ENABLED=0 go build -trimpath -buildvcs=false -o /out/dante .
FROM ${RUNTIME_IMAGE}
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates openssh-client python3 python3-yaml bash curl git jq unzip && rm -rf /var/lib/apt/lists/*
COPY container/install-tools-infrastructure.sh /tmp/install-tools.sh
RUN bash /tmp/install-tools.sh && rm /tmp/install-tools.sh
COPY --from=builder /out/dante /usr/local/bin/dante
COPY LICENSE THIRD_PARTY_NOTICE /usr/share/doc/dante/
COPY LICENSES/ /usr/share/doc/dante/LICENSES/
COPY iac/ /iac/
COPY src/skills/ /dante/src/skills/
ENV DANTE_SKILLS_DIR=/dante/src/skills
WORKDIR /workspace
ENTRYPOINT ["/usr/local/bin/dante"]
