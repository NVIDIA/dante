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

variable "nico_local_arm_accelerator" {
  type    = string
  default = "kvm"
  validation {
    condition     = contains(["kvm", "tcg"], var.nico_local_arm_accelerator)
    error_message = "The nico_local_arm_accelerator value must be kvm or tcg."
  }
}

locals {
  vm_format     = "qcow2"
  vm_arch       = "aarch64"
  vm_cpus       = "4"
  vm_memory_mib = "16384"
  vm_ssh_user   = "vm"
  vm_probes     = jsonencode({ version = 1, readiness = { provider = "ssh", user = "vm", command = ["test", "-f", "/run/vm-nico-local-node-ready"], attempts = 100, interval = "2s", timeout = "3s" } })
}

source "qemu" "node_arm64" {
  iso_url              = "https://cloud-images.ubuntu.com/releases/noble/release-20260814/ubuntu-24.04-server-cloudimg-arm64.img"
  iso_checksum         = "file:https://cloud-images.ubuntu.com/releases/noble/release-20260814/SHA256SUMS"
  disk_image           = true
  qemu_binary          = "qemu-system-aarch64"
  accelerator          = var.nico_local_arm_accelerator
  machine_type         = "virt"
  cpu_model            = var.nico_local_arm_accelerator == "kvm" ? "host" : "max"
  disk_interface       = "virtio-scsi"
  cdrom_interface      = "virtio-scsi"
  net_device           = "virtio-net"
  efi_firmware_code    = "/usr/share/AAVMF/AAVMF_CODE.fd"
  efi_firmware_vars    = "/usr/share/AAVMF/AAVMF_VARS.fd"
  efi_drop_efivars     = true
  headless             = true
  format               = "qcow2"
  disk_size            = "8G"
  output_directory     = "output/node-arm64"
  vm_name              = "node-arm64.qcow2"
  memory               = 1024
  cpus                 = 1
  ssh_username         = "vm"
  ssh_private_key_file = var.vm_ssh_private_key_file
  ssh_timeout          = "10m"
  shutdown_command     = "sudo sh -c 'rm -f /home/vm/.ssh/authorized_keys; shutdown -P now'"
  cd_label             = "CIDATA"
  cd_content = {
    "meta-data" = "instance-id: vm-nico-local-node-arm64-image\nlocal-hostname: nico-local-node-arm64\n"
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
  sources = ["source.qemu.node_arm64"]

  provisioner "file" {
    source      = "../node/first-boot.sh"
    destination = "/tmp/vm-first-boot"
  }
  provisioner "file" {
    destination = "/tmp/vm-first-boot.service"
    content     = <<-UNIT
      [Unit]
      Description=Configure the NICo local host endpoint
      After=cloud-final.service
      Wants=cloud-final.service
      [Service]
      Type=oneshot
      ExecStart=/usr/local/libexec/vm-first-boot
      RemainAfterExit=yes
      [Install]
      WantedBy=cloud-init.target
    UNIT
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
      "sudo DEBIAN_FRONTEND=noninteractive apt-get install -y iputils-ping isc-dhcp-client socat",
      "echo 'network: {config: disabled}' | sudo tee /etc/cloud/cloud.cfg.d/99-disable-network-config.cfg >/dev/null",
      "sudo rm -f /etc/netplan/50-cloud-init.yaml",
      "sudo systemctl mask systemd-networkd-wait-online.service",
      "sudo install -d -m 0755 /usr/local/bin /usr/local/libexec",
      "sudo install -m 0755 /tmp/vm-first-boot /usr/local/libexec/vm-first-boot",
      "sudo install -m 0644 /tmp/vm-first-boot.service /etc/systemd/system/vm-first-boot.service",
      "sudo install -m 0644 /tmp/vm-vsock-ssh.service /etc/systemd/system/vm-vsock-ssh.service",
      "sudo systemctl enable vm-first-boot.service",
      "sudo systemctl enable vm-vsock-ssh.service",
      "sudo cloud-init clean --logs",
      "sudo rm -f /var/lib/dbus/machine-id",
      "sudo truncate -s 0 /etc/machine-id"
    ]
  }

}

locals {
  vm_ssh_identity = "instance"
}

locals {
  vm_cache_inputs = jsonencode(["../node/first-boot.sh"])
}
