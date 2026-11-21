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

variable "nico_bmc_arch" {
  type = string
  default = "x86_64"
  validation {
    condition = contains(["x86_64", "aarch64"], var.nico_bmc_arch)
    error_message = "BMC architecture must be x86_64 or aarch64."
  }
}

locals {
  bmc_arm64 = var.nico_bmc_arch == "aarch64"
  bmc_image_arch = local.bmc_arm64 ? "arm64" : "amd64"
}

variable "vm_ssh_authorized_key" {
  type      = string
  sensitive = true
}

variable "vm_ssh_private_key_file" {
  type      = string
  sensitive = true
}

variable "nico_local_x86_accelerator" {
  type    = string
  default = "kvm"
  validation {
    condition     = contains(["kvm", "tcg"], var.nico_local_x86_accelerator)
    error_message = "The nico_local_x86_accelerator value must be kvm or tcg."
  }
}

variable "nico_bmc_virsh_binary" {
  type = string
  validation {
    condition     = fileexists(var.nico_bmc_virsh_binary)
    error_message = "The nico_bmc_virsh_binary value must name the staged vm-bmc-virsh executable."
  }
}

variable "nico_dpu_bmc_firmware" {
  type    = string
  default = "BF-25.10-24"
  validation {
    condition     = can(regex("^[A-Za-z0-9_./,:=@-]+$", var.nico_dpu_bmc_firmware))
    error_message = "The nico_dpu_bmc_firmware value must be a non-empty firmware version without whitespace or shell metacharacters."
  }
}

variable "nico_dpu_uefi_firmware" {
  type    = string
  default = "4.13.2-12-g943a91640d"
  validation {
    condition     = can(regex("^[A-Za-z0-9_./,:=@-]+$", var.nico_dpu_uefi_firmware))
    error_message = "The nico_dpu_uefi_firmware value must be a non-empty firmware version without whitespace or shell metacharacters."
  }
}

variable "nico_dpu_cec_firmware" {
  type    = string
  default = "00.02.0195.0000_n02"
  validation {
    condition     = can(regex("^[A-Za-z0-9_./,:=@-]+$", var.nico_dpu_cec_firmware))
    error_message = "The nico_dpu_cec_firmware value must be a non-empty firmware version without whitespace or shell metacharacters."
  }
}

variable "nico_dpu_nic_firmware" {
  type    = string
  default = "32.47.3576"
  validation {
    condition     = can(regex("^[A-Za-z0-9_./,:=@-]+$", var.nico_dpu_nic_firmware))
    error_message = "The nico_dpu_nic_firmware value must be a non-empty firmware version without whitespace or shell metacharacters."
  }
}

source "qemu" "bmc" {
  iso_url              = "https://cloud-images.ubuntu.com/releases/noble/release-20260814/ubuntu-24.04-server-cloudimg-${local.bmc_image_arch}.img"
  iso_checksum         = "file:https://cloud-images.ubuntu.com/releases/noble/release-20260814/SHA256SUMS"
  disk_image           = true
  qemu_binary          = local.bmc_arm64 ? "qemu-system-aarch64" : "qemu-system-x86_64"
  machine_type         = local.bmc_arm64 ? "virt" : "q35"
  cpu_model            = var.nico_local_x86_accelerator == "kvm" ? "host" : (local.bmc_arm64 ? "cortex-a72" : "qemu64")
  efi_boot             = local.bmc_arm64
  efi_firmware_code    = local.bmc_arm64 ? "/usr/share/AAVMF/AAVMF_CODE.fd" : null
  efi_firmware_vars    = local.bmc_arm64 ? "/usr/share/AAVMF/AAVMF_VARS.fd" : null
  efi_drop_efivars     = local.bmc_arm64
  accelerator          = var.nico_local_x86_accelerator
  headless             = true
  format               = "qcow2"
  disk_size            = "8G"
  output_directory     = "output/bmc"
  vm_name              = "bmc.qcow2"
  memory               = 1024
  cpus                 = 1
  ssh_username         = "vm"
  ssh_private_key_file = var.vm_ssh_private_key_file
  ssh_timeout          = "10m"
  shutdown_command     = "sudo sh -c 'rm -f /home/vm/.ssh/authorized_keys; shutdown -P now'"
  cd_label             = "cidata"
  cd_content = {
    "meta-data" = "instance-id: vm-nico-local-bmc-image\nlocal-hostname: nico-local-bmc\n"
    "user-data" = <<-CLOUD
      #cloud-config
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
  sources = ["source.qemu.bmc"]

  provisioner "file" {
    destination = "/tmp/nico-local-defaults"
    content     = <<-ENVIRONMENT
      BMC_HARDWARE_PROFILE='dell_poweredge_r750'
      BMC_DPU_COUNT='1'
      BMC_DPU_INDEX='0'
      BMC_DPU_BMC_FIRMWARE='${var.nico_dpu_bmc_firmware}'
      BMC_DPU_UEFI_FIRMWARE='${var.nico_dpu_uefi_firmware}'
      BMC_DPU_CEC_FIRMWARE='${var.nico_dpu_cec_firmware}'
      BMC_DPU_NIC_FIRMWARE='${var.nico_dpu_nic_firmware}'
    ENVIRONMENT
  }
  provisioner "file" {
    source      = var.nico_bmc_virsh_binary
    destination = "/tmp/vm-bmc-virsh"
    generated   = true
  }
  provisioner "file" {
    source      = "first-boot.sh"
    destination = "/tmp/vm-first-boot"
  }
  provisioner "file" {
    source      = "run-bmc.sh"
    destination = "/tmp/run-bmc"
  }
  provisioner "file" {
    source      = "vm-nico-bmc.service"
    destination = "/tmp/vm-nico-bmc.service"
  }
  provisioner "file" {
    destination = "/tmp/vm-vsock-ssh.service"
    content     = <<-UNIT
      [Unit]
      Description=Bridge VM vsock to local SSH
      After=ssh.service
      Requires=ssh.service
      [Service]
      ExecStart=/usr/bin/socat VSOCK-LISTEN:22,reuseaddr,fork TCP:127.0.0.1:22
      Restart=always
      [Install]
      WantedBy=multi-user.target
    UNIT
  }
  provisioner "shell" {
    inline = [
      "sudo cloud-init status --wait",
      "sudo apt-get update",
      "sudo DEBIAN_FRONTEND=noninteractive apt-get install -y podman socat",
      "echo 'network: {config: disabled}' | sudo tee /etc/cloud/cloud.cfg.d/99-disable-network-config.cfg >/dev/null",
      "sudo rm -f /etc/netplan/50-cloud-init.yaml",
      "sudo install -d -m 0755 /usr/local/bin /usr/local/libexec /etc/containers/registries.conf.d /etc/vm",
      "sudo install -m 0644 /tmp/nico-local-defaults /etc/vm/nico-local-defaults",
      "sudo install -m 0755 /tmp/vm-bmc-virsh /usr/local/libexec/vm-bmc-virsh",
      "sudo install -m 0755 /tmp/vm-first-boot /usr/local/libexec/vm-first-boot",
      "sudo install -m 0755 /tmp/run-bmc /usr/local/libexec/vm-nico-run-bmc",
      "sudo install -m 0644 /tmp/vm-nico-bmc.service /etc/systemd/system/vm-nico-bmc.service",
      "sudo install -m 0644 /tmp/vm-vsock-ssh.service /etc/systemd/system/vm-vsock-ssh.service",
      "sudo systemctl enable vm-vsock-ssh.service",
      # A daily package upgrade restarts services and aborts a DPU installation in progress.
      "sudo systemctl mask apt-daily.timer apt-daily-upgrade.timer apt-daily.service apt-daily-upgrade.service",
      # The recipe leaves the links unconfigured until the BMC service sets them up,
      # so waiting for the network only delays every boot by its two-minute timeout.
      "sudo systemctl mask systemd-networkd-wait-online.service",
      "sudo cloud-init clean --logs",
      "sudo rm -f /var/lib/dbus/machine-id",
      "sudo truncate -s 0 /etc/machine-id"
    ]
  }

}

locals {
  vm_format     = "qcow2"
  vm_arch       = var.nico_bmc_arch
  vm_cpus       = "1"
  vm_memory_mib = "1024"
  vm_ssh_user   = "vm"
  vm_probes     = jsonencode({ version = 1, readiness = { provider = "ssh", user = "vm", command = ["test", "-f", "/run/vm-nico-bmc-ready"], attempts = 100, interval = "4s", timeout = "3s" } })
}

locals {
  vm_ssh_identity = "instance"
}
