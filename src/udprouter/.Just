# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Define variables for output binary names
export UDPROUTER_BINARY := "udprouter"
export UDPROUTER_CLIENT_BINARY := "udprouter-client"
export UDPROUTER_SERVER_BINARY := "udprouter-server"
export UDPROUTER_TESTER_BINARY := "udprouter-tester"
export UDPROUTER_FLOOD_BINARY := "udprouter-flood"

export UDPROUTER_IMAGE_TAG := env('UDPROUTER_IMAGE_TAG', `[ -e .git ] && git rev-parse --short=8 HEAD || echo 'unknown'`)
export UDPROUTER_IMAGE_NAME := env('UDPROUTER_IMAGE_NAME', "udprouter")
export UDPROUTER_IMAGE_FULL := UDPROUTER_IMAGE_NAME + ":" + UDPROUTER_IMAGE_TAG

# build the udprouter binary
[group("udprouter")]
[working-directory: "./src/udprouter"]
udprouter-build:
    go build -o ${UDPROUTER_BINARY} ./cmd/router

# build the udprouter client binary
[group("udprouter")]
[working-directory: "./src/udprouter"]
udprouter-build-client:
    go build -o ${UDPROUTER_CLIENT_BINARY} ./cmd/client

# build the udprouter server (backend) binary
[group("udprouter")]
[working-directory: "./src/udprouter"]
udprouter-build-server:
    go build -o ${UDPROUTER_SERVER_BINARY} ./cmd/server

# build the udprouter tester binary
[group("udprouter")]
[working-directory: "./src/udprouter"]
udprouter-build-tester:
    go build -o ${UDPROUTER_TESTER_BINARY} ./cmd/tester

# build the udprouter flood test binary
[group("udprouter")]
[working-directory: "./src/udprouter"]
udprouter-build-flood:
    go build -o ${UDPROUTER_FLOOD_BINARY} ./cmd/flood

# build all udprouter binaries
[group("udprouter")]
[working-directory: "./src/udprouter"]
udprouter-build-all: udprouter-build udprouter-build-client udprouter-build-server udprouter-build-tester udprouter-build-flood

# fmt the udprouter code base
[group("udprouter")]
[working-directory: "./src/udprouter"]
udprouter-fmt:
    go fmt ./...

# check if udprouter codebase has been properly fmt'ed - useful for CI
[group("udprouter")]
[working-directory: "./src/udprouter"]
udprouter-check-fmt: udprouter-fmt
    git diff-files .
    git diff-files --quiet .

# run static scan tools on udprouter src
[group("udprouter")]
[working-directory: "./src/udprouter"]
udprouter-vet:
    go vet ./...

# run tests on udprouter src
[group("udprouter")]
[working-directory: "./src/udprouter"]
udprouter-test:
    go test ./...

# clean the udprouter source directory
[group("udprouter")]
[working-directory: "./src/udprouter"]
udprouter-clean:
    rm -f ${UDPROUTER_BINARY} ${UDPROUTER_CLIENT_BINARY} ${UDPROUTER_SERVER_BINARY} ${UDPROUTER_TESTER_BINARY} ${UDPROUTER_FLOOD_BINARY}

# run the udprouter (for manual testing)
[group("udprouter")]
[working-directory: "./src/udprouter"]
udprouter-run: udprouter-build
    ./${UDPROUTER_BINARY}

# run the full integration test (runs router, server, client in-process)
[group("udprouter")]
[working-directory: "./src/udprouter"]
udprouter-integration-test: udprouter-build-tester
    ./${UDPROUTER_TESTER_BINARY} --pings 3

# run the integration test in a loop (useful for stress testing)
[group("udprouter")]
[working-directory: "./src/udprouter"]
udprouter-integration-test-loop iterations="10": udprouter-build-tester
    #!/usr/bin/env bash
    set -e
    for i in $(seq 1 {{iterations}}); do
        echo "═══════════════════════════════════════════"
        echo "  Iteration $i of {{iterations}}"
        echo "═══════════════════════════════════════════"
        ./${UDPROUTER_TESTER_BINARY} --pings 3
        echo ""
    done
    echo "All {{iterations}} iterations passed!"

# run integration test with metrics check
[group("udprouter")]
[working-directory: "./src/udprouter"]
udprouter-integration-test-metrics: udprouter-build-tester
    ./${UDPROUTER_TESTER_BINARY} --pings 10 --metrics

# run load test with allocation counting (default 60 seconds)
[group("udprouter")]
[working-directory: "./src/udprouter"]
udprouter-load-test duration="60s": udprouter-build-tester
    ./${UDPROUTER_TESTER_BINARY} --load --duration={{duration}}

# run quick load test (10 seconds) for CI
[group("udprouter")]
[working-directory: "./src/udprouter"]
udprouter-load-test-quick: udprouter-build-tester
    ./${UDPROUTER_TESTER_BINARY} --load --duration=10s

# build the udprouter container image
[group("udprouter")]
[working-directory: "./src/udprouter"]
udprouter-build-image:
    docker build --network=host -t ${UDPROUTER_IMAGE_FULL} .

# ═══════════════════════════════════════════════════════════════════════════════
# Test Targets
# ═══════════════════════════════════════════════════════════════════════════════

# Integration test: IPv4 only
[group("udprouter tests")]
[working-directory: "./src/udprouter"]
udprouter-test-ipv4: udprouter-build-tester
    @echo "Running IPv4-only integration test..."
    ./${UDPROUTER_TESTER_BINARY} --pings 5

# Integration test: IPv6 only
[group("udprouter tests")]
[working-directory: "./src/udprouter"]
udprouter-test-ipv6: udprouter-build-tester
    @echo "Running IPv6-only integration test..."
    ./${UDPROUTER_TESTER_BINARY} --pings 5 --ipv6

# Integration test: Dual-stack (IPv6 client + IPv4 server)
[group("udprouter tests")]
[working-directory: "./src/udprouter"]
udprouter-test-dual-stack: udprouter-build-tester
    @echo "Running dual-stack integration test (IPv6 client + IPv4 server)..."
    ./${UDPROUTER_TESTER_BINARY} --pings 5 --mixed

# Run ALL integration tests (IPv4, IPv6, and dual-stack)
[group("udprouter tests")]
[working-directory: "./src/udprouter"]
udprouter-integration-tests: udprouter-build-tester
    @echo "═══════════════════════════════════════════════════════════════"
    @echo "  Running all UDP Router integration tests"
    @echo "═══════════════════════════════════════════════════════════════"
    @echo ""
    @echo ">>> Test 1/3: IPv4 only"
    ./${UDPROUTER_TESTER_BINARY} --pings 5
    @echo ""
    @echo ">>> Test 2/3: IPv6 only"
    ./${UDPROUTER_TESTER_BINARY} --pings 5 --ipv6
    @echo ""
    @echo ">>> Test 3/3: Dual-stack (IPv6 client + IPv4 server)"
    ./${UDPROUTER_TESTER_BINARY} --pings 5 --mixed
    @echo ""
    @echo "═══════════════════════════════════════════════════════════════"
    @echo "  ✓ All integration tests passed!"
    @echo "═══════════════════════════════════════════════════════════════"

# Integration test: 1 client, 1 server - verify data flows correctly
# Exports metrics and pprof info
[group("udprouter tests")]
[working-directory: "./src/udprouter"]
udprouter-test-integration: udprouter-build-tester
    ./${UDPROUTER_TESTER_BINARY} --pings 10 --metrics

# Concurrent client test: N clients, N servers - test scaling
# Default: 10 clients, 60 second duration
[group("udprouter tests")]
[working-directory: "./src/udprouter"]
udprouter-test-concurrent clients="10" duration="60s": udprouter-build-tester
    ./${UDPROUTER_TESTER_BINARY} --load --clients={{clients}} --duration={{duration}} --metrics

# Flood test: Maximum throughput testing
# Sends as much data as possible through the router
[group("udprouter tests")]
[working-directory: "./src/udprouter"]
udprouter-test-flood target clients="50" pps="2000" duration="30s": udprouter-build-flood
    ./${UDPROUTER_FLOOD_BINARY} -c {{target}} -p 5004 -clients {{clients}} -pps {{pps}} -duration {{duration}}

# Quick flood test against localhost (for local testing)
[group("udprouter tests")]
[working-directory: "./src/udprouter"]
udprouter-test-flood-local: udprouter-build-flood
    ./${UDPROUTER_FLOOD_BINARY} -target 127.0.0.1:5004 -clients 10 -pps 1000 -duration 10s

# Full benchmark suite: runs all tests sequentially
[group("udprouter tests")]
[working-directory: "./src/udprouter"]
udprouter-test-bench: udprouter-test-integration
    @echo "Integration test complete. Running concurrent test..."
    just udprouter-test-concurrent 50 30s
    @echo "Concurrent test complete."
