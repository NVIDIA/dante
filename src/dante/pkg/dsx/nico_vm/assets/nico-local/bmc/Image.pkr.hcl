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
  iso_url              = "https://cloud-images.ubuntu.com/releases/noble/release-20260814/ubuntu-24.04-server-cloudimg-amd64.img"
  iso_checksum         = "file:https://cloud-images.ubuntu.com/releases/noble/release-20260814/SHA256SUMS"
  disk_image           = true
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
  shutdown_command     = "sudo shutdown -P now"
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
      BMC_HARDWARE_PROFILE='hpe_proliant_dl380a_gen11'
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
      "sudo cloud-init clean --logs",
      "sudo rm -f /var/lib/dbus/machine-id",
      "sudo truncate -s 0 /etc/machine-id"
    ]
  }

  post-processor "manifest" {
    output = "packer-manifest.json"
    custom_data = {
      "vm.disk_path"  = "output/bmc/bmc.qcow2"
      "vm.format"     = "qcow2"
      "vm.arch"       = "x86_64"
      "vm.cpus"       = "1"
      "vm.memory_mib" = "1024"
      "vm.ssh_user"   = "vm"
      "vm.probes"     = jsonencode({ version = 1, readiness = { provider = "ssh", user = "vm", command = ["test", "-f", "/run/vm-nico-bmc-ready"], attempts = 100, interval = "4s", timeout = "3s" } })
    }
  }
}
