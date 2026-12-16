# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

packer {
  required_version = ">= 1.14.0"
}

variable "vm_ssh_authorized_key" {
  type      = string
  sensitive = true
}

variable "vm_ssh_private_key_file" {
  type      = string
  sensitive = true
}

source "file" "target" {
  content = "vm NICo local DPF blank DPU disk seed\n"
  target  = "output/target/seed"
}

build {
  sources = ["source.file.target"]

  post-processors {
    post-processor "shell-local" {
      inline = [
        "mkdir -p output/target",
        "rm -f output/target/target.qcow2",
        "qemu-img create -f qcow2 output/target/target.qcow2 32G"
      ]
    }
    post-processor "artifice" {
      files = ["output/target/target.qcow2"]
    }
  }
}

locals {
  vm_format     = "qcow2"
  vm_arch       = "aarch64"
  vm_cpus       = "1"
  vm_memory_mib = "8192"
  vm_ssh_user   = "vm"
  vm_probes     = jsonencode({ version = 1, readiness = { provider = "ssh", user = "vm" } })
}
