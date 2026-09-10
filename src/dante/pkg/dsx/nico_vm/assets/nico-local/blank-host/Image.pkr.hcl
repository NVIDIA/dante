# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

packer { required_version = ">= 1.14.0" }
variable "vm_ssh_authorized_key" {
  type = string
  sensitive = true
}
variable "vm_ssh_private_key_file" {
  type = string
  sensitive = true
}
source "file" "blank_host" {
  content = "Blank disk for NICo installation\n"
  target = "output/blank-host/seed"
}
build {
  sources = ["source.file.blank_host"]
  post-processors {
    post-processor "shell-local" {
      inline = ["qemu-img create -f qcow2 output/blank-host/blank-host.qcow2 32G"]
    }
    post-processor "artifice" {
      files = ["output/blank-host/blank-host.qcow2"]
    }
  }
}
locals {
  vm_format = "qcow2"
  vm_arch = "aarch64"
  vm_cpus = "4"
  vm_memory_mib = "16384"
  vm_boot_once = "network"
  vm_ssh_user = "ubuntu"
}
