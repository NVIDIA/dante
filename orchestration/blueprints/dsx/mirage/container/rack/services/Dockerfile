# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
FROM golang:1.25.12@sha256:dbeddb5e728ea4b5ba7920574413e311025ffa42d196793857e4d160e8dfe60d AS build
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
WORKDIR /src
COPY . .
RUN go list -mod=readonly -deps -json ./cmd/dsx-scout > /tmp/packages.json && \
    go build -mod=readonly -buildvcs=false -trimpath -o /out/dsx-scout ./cmd/dsx-scout
FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/dsx-scout /usr/local/bin/dsx-scout
COPY --from=build /src/LICENSE /usr/share/doc/mirage/LICENSE
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/dsx-scout"]
