# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

###############################
# Stage 1: Build the Go binary
###############################
FROM docker.io/library/golang:1.25.12 AS builder

WORKDIR /app

# Install dependencies first (for caching)
COPY go.* ./
RUN go mod download

# Copy source and build
COPY . ./
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o udprouter ./cmd/router

###############################
# Stage 2: Minimal scratch image
###############################
FROM scratch

# Copy the binary from builder
COPY --from=builder /app/udprouter /udprouter

# Copy CA certificates for HTTPS
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/

EXPOSE 3478/udp
EXPOSE 8000/tcp

ENTRYPOINT ["/udprouter"]
