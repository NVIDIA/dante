# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

packer {
  required_version = ">= 1.14.0"
}

source "file" "node_arm64" {
  content = "vm NICo local ARM64 PXE host disk seed\n"
  target  = "output/node-arm64/seed"
}

build {
  sources = ["source.file.node_arm64"]

  post-processors {
    post-processor "shell-local" {
      inline = [
        "mkdir -p output/node-arm64",
        "rm -f output/node-arm64/node-arm64.qcow2",
        "qemu-img create -f qcow2 output/node-arm64/node-arm64.qcow2 16G"
      ]
    }
    post-processor "artifice" {
      files = ["output/node-arm64/node-arm64.qcow2"]
    }
    post-processor "manifest" {
      output = "packer-manifest.json"
      custom_data = {
        "vm.disk_path"  = "output/node-arm64/node-arm64.qcow2"
        "vm.format"     = "qcow2"
        "vm.arch"       = "aarch64"
        "vm.cpus"       = "4"
        "vm.memory_mib" = "16384"
        "vm.boot_once"  = "network"
      }
    }
  }
}
