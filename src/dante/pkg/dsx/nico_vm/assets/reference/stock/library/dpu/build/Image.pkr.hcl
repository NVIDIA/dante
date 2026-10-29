# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

packer {
  required_version = ">= 1.14.0"
  required_plugins {
    qemu = {
      version = "= 1.1.5"
      source  = "github.com/hashicorp/qemu"
    }
  }
}

locals {
  vm_name = "library/dpu"
  # Match BlueField's Ubuntu userspace, including nsenter used by native HBN.
  vm_from = "library/ubuntu-24.04-arm64:latest"
}

variable "vm_ssh_authorized_key" {
  type      = string
  sensitive = true
}

variable "vm_ssh_private_key_file" {
  type      = string
  sensitive = true
}

variable "vm_parent_url" { type = string }
variable "vm_parent_checksum" { type = string }
variable "vm_parent_virtual_size_bytes" { type = string }

variable "vm_accelerator" {
  type    = string
  default = "tcg"
  validation {
    condition     = contains(["kvm", "tcg"], var.vm_accelerator)
    error_message = "VM accelerator must be kvm or tcg."
  }
}

variable "vm_cpu_model" {
  type    = string
  default = "cortex-a72"
}

source "qemu" "dpu" {
  iso_url      = var.vm_parent_url
  iso_checksum = var.vm_parent_checksum
  disk_image   = true
  qemu_binary  = "qemu-system-aarch64"
  accelerator  = var.vm_accelerator
  machine_type = "virt"
  # QEMU 10 TCG can leave AAVMF spinning before disk boot with cpu=max.
  cpu_model            = var.vm_cpu_model
  efi_boot             = true
  efi_firmware_code    = "/usr/share/AAVMF/AAVMF_CODE.fd"
  efi_firmware_vars    = "/usr/share/AAVMF/AAVMF_VARS.fd"
  efi_drop_efivars     = true
  qemuargs             = [["-serial", "file:/tmp/vm-library-dpu-serial.log"]]
  headless             = true
  format               = "qcow2"
  use_backing_file     = true
  skip_compaction      = true
  disk_size            = "32G"
  output_directory     = "output/dpu"
  vm_name              = "dpu.qcow2"
  memory               = 16384
  cpus                 = 8
  ssh_username         = "vm"
  ssh_private_key_file = var.vm_ssh_private_key_file
  ssh_timeout          = "30m"
  shutdown_command     = "sudo shutdown -P now"
  cd_label             = "cidata"
  cd_content = {
    "meta-data" = "instance-id: vm-library-dpu\nlocal-hostname: dpu\n"
    "user-data" = <<-CLOUD
      #cloud-config
      bootcmd:
        - systemctl mask --runtime apt-daily.service apt-daily-upgrade.service
      users:
        - name: vm
          groups: [adm, sudo]
          shell: /bin/bash
          sudo: ALL=(ALL) NOPASSWD:ALL
          ssh_authorized_keys:
            - ${var.vm_ssh_authorized_key}
      disable_root: true
      ssh_pwauth: false
    CLOUD
  }
}

build {
  sources = ["source.qemu.dpu"]
  provisioner "shell" {
    inline = ["mkdir -p /tmp/dpu-go-source"]
  }
  provisioner "file" {
    source = "inputs/go-source/"
    destination = "/tmp/dpu-go-source/"
  }
  provisioner "file" {
    source = "build-go-tools.sh"
    destination = "/tmp/build-go-tools.sh"
  }
  provisioner "file" {
    source = "vm-dpu-mst.service"
    destination = "/tmp/vm-dpu-mst.service"
  }
  provisioner "file" {
    source = "install-mlx5-driver.sh"
    destination = "/tmp/install-mlx5-driver.sh"
  }
  provisioner "file" {
    source = "inputs/nico-revision"
    destination = "/tmp/nico-revision"
  }
  provisioner "file" {
    source = "build-scout.sh"
    destination = "/tmp/build-scout.sh"
  }
  provisioner "file" {
    source = "scout-toolchain.env"
    destination = "/tmp/scout-toolchain.env"
  }
  provisioner "file" {
    source = "install-native-runtime.sh"
    destination = "/tmp/install-native-runtime.sh"
  }
  provisioner "file" {
    source = "interface-discovery.sh"
    destination = "/tmp/vm-interface-discovery"
  }
  provisioner "file" {
    source = "machine-interface-id.sh"
    destination = "/tmp/vm-machine-interface-id"
  }
  provisioner "file" {
    source = "run-scout.sh"
    destination = "/tmp/run-nico-dpu-scout"
  }
  provisioner "file" {
    source = "configure-kubelet-node-ip.sh"
    destination = "/tmp/configure-nico-local-kubelet-node-ip"
  }
  provisioner "file" {
    source = "10-nico-local-runtime-dns.conf"
    destination = "/tmp/10-nico-local-runtime-dns.conf"
  }
  provisioner "file" {
    source = "00-vm-nico-host.network"
    destination = "/tmp/00-vm-nico-host.network"
  }
  provisioner "file" {
    source = "00-vm-nico-pf.network"
    destination = "/tmp/00-vm-nico-pf.network"
  }
  provisioner "file" {
    source = "disable-gro.py"
    destination = "/tmp/nico-local-disable-gro"
  }
  provisioner "file" {
    source = "nico-local-disable-gro.service"
    destination = "/tmp/nico-local-disable-gro.service"
  }
  provisioner "file" {
    source = "nico-local-disable-gro.timer"
    destination = "/tmp/nico-local-disable-gro.timer"
  }
  provisioner "file" {
    source = "install-kubernetes.sh"
    destination = "/tmp/install-nico-local-kubernetes"
  }
  provisioner "file" {
    source = "install-doca-openvswitch.sh"
    destination = "/tmp/install-nico-local-doca-openvswitch"
  }
  provisioner "file" {
    source = "nico-local-dpf.modules.conf"
    destination = "/tmp/nico-local-dpf.modules.conf"
  }
  provisioner "file" {
    source = "nico-local-dpf-media-seed.service"
    destination = "/tmp/nico-local-dpf-media-seed.service"
  }
  provisioner "file" {
    source = "configure-hbn-apparmor.sh"
    destination = "/tmp/configure-hbn-apparmor"
  }
  provisioner "file" {
    source = "native-ovs.sh"
    destination = "/tmp/nico-local-native-ovs"
  }
  provisioner "file" {
    source = "nico-local-native-network"
    destination = "/tmp/nico-local-native-network"
  }
  provisioner "file" {
    source = "nico-local-native-network.service"
    destination = "/tmp/nico-local-native-network.service"
  }
  provisioner "file" {
    source = "nico-local-hardware-init.service"
    destination = "/tmp/nico-local-hardware-init.service"
  }
  provisioner "file" {
    source = "nico-local-firmware-status.service"
    destination = "/tmp/nico-local-firmware-status.service"
  }
  provisioner "file" {
    source = "nico-local-dpf.tmpfiles.conf"
    destination = "/tmp/nico-local-dpf.tmpfiles.conf"
  }
  provisioner "file" {
    source = "99-loopback.conf"
    destination = "/tmp/99-loopback.conf"
  }
  provisioner "file" {
    source = "10-nico-local-netplan-timeout.conf"
    destination = "/tmp/10-nico-local-netplan-timeout.conf"
  }
  provisioner "file" {
    source = "90-nico-local-needrestart.conf"
    destination = "/tmp/90-nico-local-needrestart.conf"
  }
  provisioner "file" {
    source = "20-nico-doca.conf"
    destination = "/tmp/20-nico-doca.conf"
  }
  provisioner "file" {
    source = "30-initial-config.conf"
    destination = "/tmp/30-initial-config.conf"
  }
  provisioner "file" {
    source = "nico-local-ovs-sockets.service"
    destination = "/tmp/nico-local-ovs-sockets.service"
  }
  provisioner "file" {
    source = "configure-deployment.sh"
    destination = "/tmp/vm-dpu-first-boot"
  }
  provisioner "shell" {
    execute_command = "chmod +x '{{ .Path }}'; sudo -E '{{ .Path }}'"
    script = "provision.sh"
  }
}

locals {
  vm_format     = "qcow2"
  vm_arch       = "aarch64"
  vm_cpus       = "4"
  vm_memory_mib = "8192"
  vm_ssh_user   = "vm"
  vm_probes = jsonencode({ version = 1, readiness = { provider = "ssh", timeout = "30s", user = "vm", command = ["sh", "-ceu", "test \"$(uname -m)\" = aarch64; test \"$(cat /usr/share/vm/dpu-runtime)\" = native-v1; systemctl is-active --quiet containerd; command -v ovs-vsctl; test -x /usr/bin/flint; test ! -e /usr/local/bin/flint; test ! -e /usr/local/bin/nico-hardware-shim; test ! -e /usr/local/bin/mlx5-backend"] } })
}
