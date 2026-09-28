# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set shell := ["bash", "-c"]

export KIT_APP_ROOT_DIR := `pwd`+"/src/kit-apps"
export NGC_CLI_VERSION := "3.56.0"
export KUBECTL_VERSION := "v1.32.0"
export HELM_VERSION := "v3.18.5"
export AZ_CLI_VERSION := "2.82.0"

export GO_VERSION := "1.25.0"
export GOSEC_VERSION := "2.22.0"
export STATICCHECK_VERSION := "2026.1"

export NVM_VERSION := "v0.40.1"

export PROTOC_VERSION := "31.1"
export BUF_VERSION := "1.55.1"

export REGSYNC_VERSION := "v0.7.2"

export WEBSOCAT_VERSION := "1.14.1"
export TINYGO_VERSION := "0.40.1"
export ENVOY_VERSION := "1.33.0"
export TELEPORT_VERSION := "18.7.4"

import? '.build/Justfiles/JustInstallers'
import? 'src/web-client/.Just'
import? 'src/dante/.Just'
import? 'src/udprouter/.Just'
import? 'src/kit-apps/kit-debug-app/.Just'
import? 'src/report-visualizer/.Just'
import? 'src/dsx/nico-ui/.Just'
import? 'src/dsx/dsx-codex-plugin/.Just'
import? 'tests/.Just'
import? 'src/kit-apps/kit-debug-app/tools/containers/test/.Just'

_default:
  just --list

# Build the controller-bundled NICo VM tools for their target architectures.
nico-vm-tools-build:
    mkdir -p src/nico-vm-tools/linux-amd64 src/nico-vm-tools/linux-arm64 src/nico-vm-tools/systemd
    cd src/vm && GOTOOLCHAIN=go1.26.7 CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -o ../nico-vm-tools/linux-amd64/vm ./cmd/vm
    cd src/vm && GOTOOLCHAIN=go1.26.7 CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -o ../nico-vm-tools/linux-amd64/vm-bmc-virsh ./library/bmc/shims/virsh/cmd/vm-bmc-virsh
    cd src/vm && GOTOOLCHAIN=go1.26.7 CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -buildvcs=false -o ../nico-vm-tools/linux-arm64/vm ./cmd/vm
    cd src/devtech-dpu-shim && GOTOOLCHAIN=go1.26.7 CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -buildvcs=false -o ../nico-vm-tools/linux-arm64/nico-hardware-shim ./cmd/nico-hardware-shim
    cd src/devtech-dpu-shim && GOTOOLCHAIN=go1.26.7 CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -buildvcs=false -o ../nico-vm-tools/linux-arm64/nico-flint ./cmd/nico-flint
    install -m 0644 src/devtech-dpu-shim/packaging/systemd/nico-hardware-shim.service src/nico-vm-tools/systemd/nico-hardware-shim.service

mktmp:
    mkdir -p ./tmp

export NGC_CLI_API_KEY := `echo ${NGC_CLI_API_KEY}`
export LAUNCH_DOCKER_FLAGS := `echo ${LAUNCH_DOCKER_FLAGS:-"-it"}`
