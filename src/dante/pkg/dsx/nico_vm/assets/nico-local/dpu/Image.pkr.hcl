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

variable "nico_hardware_shim_binary" {
  type    = string
  default = "../../../../nico-hardware-shim/build/linux-arm64/nico-hardware-shim"
}

variable "nico_hardware_shim_service" {
  type    = string
  default = "../../../../nico-hardware-shim/packaging/systemd/nico-hardware-shim.service"
}

variable "nico_flint_binary" {
  type    = string
  default = "../../../../nico-hardware-shim/build/linux-arm64/nico-flint"
}

variable "forge_dpu_agent_binary" {
  type = string
}

variable "nico_dpu_runtime_dir" {
  type = string
}

variable "forge_scout_binary" {
  type = string
}

variable "nico_local_arm_accelerator" {
  type    = string
  default = "kvm"
  validation {
    condition     = contains(["kvm", "tcg"], var.nico_local_arm_accelerator)
    error_message = "The nico_local_arm_accelerator value must be kvm or tcg."
  }
}

variable "nico_dpu_serial_log" {
  type    = string
  default = "packer-dpu-serial.log"
}

source "qemu" "dpu" {
  iso_url      = "https://cloud-images.ubuntu.com/releases/noble/release-20260814/ubuntu-24.04-server-cloudimg-arm64.img"
  iso_checksum = "file:https://cloud-images.ubuntu.com/releases/noble/release-20260814/SHA256SUMS"
  disk_image   = true
  qemu_binary  = "qemu-system-aarch64"
  accelerator  = var.nico_local_arm_accelerator
  machine_type = "virt"
  cpu_model    = var.nico_local_arm_accelerator == "kvm" ? "host" : "max"
  # The Ubuntu ARM64 cloud image stores BOOT and UEFI in GPT partitions 16
  # and 15. virtio-blk does not expose those high-numbered partitions.
  disk_interface       = "virtio-scsi"
  cdrom_interface      = "virtio-scsi"
  net_device           = "virtio-net"
  efi_firmware_code    = "/usr/share/AAVMF/AAVMF_CODE.fd"
  efi_firmware_vars    = "/usr/share/AAVMF/AAVMF_VARS.fd"
  efi_drop_efivars     = true
  qemuargs             = [["-serial", "file:${var.nico_dpu_serial_log}"]]
  headless             = true
  format               = "qcow2"
  disk_size            = "8G"
  output_directory     = "output/dpu"
  vm_name              = "dpu.qcow2"
  memory               = 4096
  cpus                 = 4
  ssh_username         = "vm"
  ssh_private_key_file = var.vm_ssh_private_key_file
  ssh_timeout          = "30m"
  shutdown_command     = "sudo sh -c 'rm -f /home/vm/.ssh/authorized_keys; shutdown -P now'"
  cd_label             = "CIDATA"
  cd_content = {
    "meta-data" = "instance-id: vm-dpu\nlocal-hostname: dpu\n"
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
  sources = ["source.qemu.dpu"]

  provisioner "file" {
    source      = "prepare-interfaces.sh"
    destination = "/tmp/nico-prepare-interfaces"
  }

  provisioner "file" {
    destination = "/tmp/vm-first-boot"
    content     = <<-SCRIPT
      #!/bin/sh
      set -eu
      trap 'printf "%s\\n" "VM-BEHAVIORAL-DPU/1 ERROR" >/dev/ttyAMA0' EXIT
      . /etc/vm/environment
      # A published disk never retains its builder's SSH authorization.
      if [ -n "$${VM_SSH_AUTHORIZED_KEY:-}" ]; then
        case "$VM_SSH_AUTHORIZED_KEY" in
          ssh-ed25519\ *) ;;
          *) echo "VM_SSH_AUTHORIZED_KEY must be an Ed25519 SSH public key" >&2; exit 1 ;;
        esac
        install -d -o vm -g vm -m 0700 /home/vm/.ssh
        key_file=$(mktemp /home/vm/.ssh/.authorized_keys.XXXXXX)
        printf '%s\n' "$VM_SSH_AUTHORIZED_KEY" >"$key_file"
        chown vm:vm "$key_file"
        chmod 0600 "$key_file"
        mv "$key_file" /home/vm/.ssh/authorized_keys
      fi
      . /usr/local/libexec/vm-machine-interface-id

      : "$${DPU_HOST_MAC:?DPU_HOST_MAC is required}"
      : "$${DPU_FABRIC_MAC:?DPU_FABRIC_MAC is required}"
      DPU_BRIDGE=$${DPU_BRIDGE:-br-fabric}
      DPU_MTU=$${DPU_MTU:-1500}
      DPU_CONTROL_MODE=$${DPU_CONTROL_MODE:-standalone}

      case "$DPU_BRIDGE" in
        *[!A-Za-z0-9_.-]*|'') echo "invalid DPU_BRIDGE" >&2; exit 1 ;;
      esac
      case "$DPU_MTU" in
        *[!0-9]*|'') echo "invalid DPU_MTU" >&2; exit 1 ;;
      esac

      interface_for_mac() {
        wanted=$(printf '%s' "$1" | tr 'A-F' 'a-f')
        for address_file in /sys/class/net/*/address; do
          [ "$(cat "$address_file")" = "$wanted" ] || continue
          basename "$(dirname "$address_file")"
          return 0
        done
        return 1
      }

      rename_interface() {
        current=$(interface_for_mac "$1") || {
          echo "interface with MAC $1 was not found" >&2
          exit 1
        }
        target=$2
        [ "$current" = "$target" ] && return 0
        ip link set dev "$current" down
        ip link set dev "$current" name "$target"
      }

      rename_interface "$DPU_HOST_MAC" host0
      rename_interface "$DPU_FABRIC_MAC" fabric0

      systemctl start openvswitch-switch
      ip link set dev host0 up
      ip link set dev fabric0 up

      case "$DPU_CONTROL_MODE" in
        standalone)
          ovs-vsctl --may-exist add-br "$DPU_BRIDGE"
          ovs-vsctl set bridge "$DPU_BRIDGE" fail_mode=standalone stp_enable=false
          ovs-vsctl --may-exist add-port "$DPU_BRIDGE" host0
          ovs-vsctl --may-exist add-port "$DPU_BRIDGE" fabric0
          ovs-vsctl set interface host0 mtu_request="$DPU_MTU"
          ovs-vsctl set interface fabric0 mtu_request="$DPU_MTU"
          ip link set dev "$DPU_BRIDGE" up
          ;;
        nico-dpu-agent)
          ip link property add dev host0 altname pf0hpf
          # Model the real connected metadata subfunction. The native agent
          # owns the ARM endpoint; NVUE assigns its peer to the tenant VRF.
          if ! ip link show dev pf0dpu1 >/dev/null 2>&1; then
            ip link add pf0dpu1 type veth peer name pf0dpu1_if
          fi
          ip link set dev pf0dpu1_if alias nico-hardware-shim
          ip link set dev pf0dpu1 up
          ip link set dev pf0dpu1_if up
          : "$${DPU_FABRIC_ADDRESS:?DPU_FABRIC_ADDRESS is required in agent mode}"
          : "$${DPU_FABRIC_PEER_IPS:?DPU_FABRIC_PEER_IPS is required in agent mode}"
          : "$${DPU_ADMIN_MAC:?DPU_ADMIN_MAC is required in agent mode}"
          : "$${DPU_FACTORY_MAC:?DPU_FACTORY_MAC is required in agent mode}"
          : "$${NICO_CORE_API:?NICO_CORE_API is required in agent mode}"
          : "$${NICO_PXE_URL:?NICO_PXE_URL is required in agent mode}"
          : "$${NICO_DNS_ADDRESSES:?NICO_DNS_ADDRESSES is required in agent mode}"
          : "$${NICO_DPU_AGENT_IMAGE:?NICO_DPU_AGENT_IMAGE is required in agent mode}"
          : "$${NICO_DHCP_SERVER_IMAGE:?NICO_DHCP_SERVER_IMAGE is required in agent mode}"
          : "$${NVUE_USERNAME:?NVUE_USERNAME is required in agent mode}"
          : "$${NVUE_PASSWORD:?NVUE_PASSWORD is required in agent mode}"
          agent_registry=$${NICO_DPU_AGENT_IMAGE%%/*}
          case "$agent_registry" in
            *.*|*:*|localhost)
              printf '%s\n' '[[registry]]' "location = \"$agent_registry\"" 'insecure = true' \
                >/etc/containers/registries.conf.d/vm-nico-agent.conf
              ;;
          esac
          DPU_ADMIN_CIDR=$${DPU_ADMIN_CIDR:-10.124.0.0/24}
          DPU_ADMIN_GATEWAY=$${DPU_ADMIN_GATEWAY:-10.124.0.1}
          rename_interface "$DPU_ADMIN_MAC" admin0
          ip link set dev admin0 up
          fabric_address=$DPU_FABRIC_ADDRESS
          case "$fabric_address" in
            */*) ;;
            *) echo "DPU_FABRIC_ADDRESS must include a prefix length" >&2; exit 1 ;;
          esac
          ip address flush dev fabric0
          ip address add "$fabric_address" dev fabric0
          cat >/etc/systemd/network/00-vm-nico-admin.link <<EOF
      [Match]
      MACAddress=$DPU_ADMIN_MAC

      [Link]
      Name=admin0
      EOF
          cat >/etc/systemd/network/00-vm-nico-fabric.link <<EOF
      [Match]
      MACAddress=$DPU_FABRIC_MAC

      [Link]
      Name=fabric0
      EOF
          cat >/etc/systemd/network/00-vm-nico-host.link <<EOF
      [Match]
      MACAddress=$DPU_HOST_MAC

      [Link]
      Name=host0
      EOF
          cat >/etc/systemd/network/00-vm-nico-fabric.network <<EOF
      [Match]
      Name=fabric0

      [Network]
      Address=$fabric_address
      Gateway=10.120.0.1
      EOF
          cat >/etc/systemd/network/01-vm-nico-admin.network <<EOF
      [Match]
      Name=admin0

      [Network]
      DHCP=ipv4

      [DHCPv4]
      ClientIdentifier=mac
      UseRoutes=no

      [Route]
      Destination=$DPU_ADMIN_CIDR
      Gateway=_dhcp4
      EOF
          systemctl restart systemd-networkd
          if [ -z "$${DPU_MACHINE_INTERFACE_ID:-}" ]; then
            DPU_MACHINE_INTERFACE_ID=$(
              curl --fail --silent --show-error \
                --retry 12 --retry-all-errors --retry-delay 2 --connect-timeout 5 \
                "$${NICO_PXE_URL%/}/api/v0/cloud-init/dpu/user-data" |
                nico_machine_interface_id_from_user_data
            ) || {
              echo "DPU machine interface ID could not be resolved from NICo" >&2
              exit 1
            }
          fi
          grep -q '[[:space:]]carbide-api\.forge\([[:space:]]\|$\)' /etc/hosts ||
            printf '%s\n' '10.120.0.176 carbide-api.forge nico-api.lab.nico' >>/etc/hosts
          grep -q '[[:space:]]carbide-pxe\.forge\([[:space:]]\|$\)' /etc/hosts ||
            printf '%s\n' '192.168.49.202 carbide-pxe.forge carbide-pxe' >>/etc/hosts
          if ! grep -q '[[:space:]]carbide-ntp\.forge\([[:space:]]\|$\)' /etc/hosts; then
            for ntp_address in $(printf '%s' "$${NICO_NTP_DNS_ADDRESSES:-}" | tr ',' ' '); do
              printf '%s %s\n' "$ntp_address" carbide-ntp.forge >>/etc/hosts
            done
          fi
          ovs-vsctl --if-exists del-br "$DPU_BRIDGE"
          ovs-vsctl --if-exists del-br br-vpc
          export DPU_FABRIC_IP=$${fabric_address%/*}
          printf 'DPU_FABRIC_IP=%s\nDPU_ADMIN_CIDR=%s\nDPU_ADMIN_GATEWAY=%s\nDPU_MACHINE_INTERFACE_ID=%s\n' \
            "$DPU_FABRIC_IP" "$DPU_ADMIN_CIDR" "$DPU_ADMIN_GATEWAY" "$DPU_MACHINE_INTERFACE_ID" >>/etc/vm/environment
          site_root_url=$${NICO_PXE_URL%/}/public/blobs/internal/site-root.pem
          site_root_tmp=/opt/forge/site-root.pem.tmp.$$
          rm -f -- "$site_root_tmp"
          if ! curl --fail --silent --show-error \
            --retry 12 --retry-all-errors --retry-delay 2 \
            --connect-timeout 2 --max-time 10 \
            --output "$site_root_tmp" "$site_root_url"; then
            rm -f -- "$site_root_tmp"
            echo "active NICo site root could not be downloaded from PXE" >&2
            exit 1
          fi
          test -s "$site_root_tmp"
          openssl x509 -in "$site_root_tmp" -noout
          openssl verify -CAfile "$site_root_tmp" "$site_root_tmp"
          chmod 0644 "$site_root_tmp"
          mv -f -- "$site_root_tmp" /opt/forge/forge_root.pem
          attempt=1
          while [ "$attempt" -le 120 ]; do
            if curl --silent --show-error --output /dev/null \
              --connect-timeout 2 --max-time 5 \
              --cacert /opt/forge/forge_root.pem "$NICO_CORE_API"; then
              break
            fi
            if [ "$attempt" -eq 120 ]; then
              echo "NICo API did not become reachable with the PXE-published site root" >&2
              exit 1
            fi
            attempt=$((attempt + 1))
            sleep 5
          done
          cat >/opt/forge/config.toml <<EOF
      [forge-system]
      api-server = "$NICO_CORE_API"
      root-ca = "/opt/forge/forge_root.pem"
      client-cert = "/opt/forge/machine_cert.pem"
      client-key = "/opt/forge/machine_cert.key"

      [machine]
      interface-id = "$DPU_MACHINE_INTERFACE_ID"
      is-fake-dpu = false

      [metadata-service]
      address = "127.0.0.1:7777"

      [hbn]
      root-dir = "/var/lib/hbn"
      skip-reload = true

      [period]
      main-loop-active-secs = 2
      main-loop-idle-secs = 5
      network-config-fetch-secs = 2
      version-check-secs = 600
      inventory-update-secs = 3600
      EOF
          systemctl enable --now vm-nico-dpu-scout.service vm-nico-dhcp-server.service vm-nico-dpu-agent.service otelcol-contrib.service
          attempt=0
          until /usr/local/libexec/nico-shim-health; do
            attempt=$((attempt + 1))
            if [ "$attempt" -ge 60 ]; then
              echo "NICo-managed HBN shim container did not become healthy" >&2
              exit 1
            fi
            sleep 2
          done
          ;;
        *)
          echo "unsupported DPU_CONTROL_MODE: $DPU_CONTROL_MODE" >&2
          exit 1
          ;;
      esac

      : > /run/vm-behavioral-dpu-ready
      printf "%s\\n" "VM-BEHAVIORAL-DPU/1 READY" >/dev/ttyAMA0
      trap - EXIT
    SCRIPT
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

  provisioner "file" {
    source      = "machine-interface-id.sh"
    destination = "/tmp/vm-machine-interface-id"
  }

  provisioner "file" {
    source      = var.nico_hardware_shim_binary
    destination = "/tmp/nico-hardware-shim"
  }

  provisioner "file" {
    source      = var.nico_hardware_shim_service
    destination = "/tmp/nico-hardware-shim.service"
  }

  provisioner "file" {
    source      = var.nico_flint_binary
    destination = "/tmp/nico-flint"
  }

  provisioner "file" {
    source      = var.forge_scout_binary
    destination = "/tmp/forge-scout"
  }

  provisioner "file" {
    source      = var.forge_dpu_agent_binary
    destination = "/tmp/forge-dpu-agent"
  }

  provisioner "file" {
    source      = var.nico_dpu_runtime_dir
    destination = "/tmp/dpu-runtime"
  }

  provisioner "file" {
    source      = "install-runtime.sh"
    destination = "/tmp/install-runtime.sh"
  }

  provisioner "file" {
    source      = "doca_hbn.yaml"
    destination = "/tmp/doca_hbn.yaml"
  }

  provisioner "file" {
    source      = "hbn/healthcheck.sh"
    destination = "/tmp/nico-shim-health"
  }

  provisioner "file" {
    source      = "run-scout.sh"
    destination = "/tmp/run-nico-dpu-scout"
  }

  provisioner "file" {
    source      = "vm-nico-dpu-scout.service"
    destination = "/tmp/vm-nico-dpu-scout.service"
  }

  provisioner "file" {
    source      = "vm-nico-dpu-agent-scout.conf"
    destination = "/tmp/vm-nico-dpu-agent-scout.conf"
  }

  provisioner "file" {
    source      = "vm-nico-dpu-agent.service"
    destination = "/tmp/vm-nico-dpu-agent.service"
  }

  provisioner "file" {
    source      = "vm-nico-dhcp-server.service"
    destination = "/tmp/vm-nico-dhcp-server.service"
  }

  provisioner "file" {
    source      = "vm-nico-metadata.service"
    destination = "/tmp/vm-nico-metadata.service"
  }

  provisioner "file" {
    source      = "run-metadata-relay.py"
    destination = "/tmp/run-metadata-relay.py"
  }

  provisioner "file" {
    source      = "vm-nico-agent-filesystem.conf"
    destination = "/tmp/vm-nico-agent-filesystem.conf"
  }

  provisioner "shell" {
    inline = [
      "sudo cloud-init status --wait",
      "sudo apt-get -o Acquire::Languages=none -o Acquire::Retries=5 -o Acquire::http::Timeout=120 -o Acquire::https::Timeout=120 -o Acquire::IndexTargets::deb::DEP-11::DefaultEnabled=false -o Acquire::IndexTargets::deb::CNF::DefaultEnabled=false update",
      "sudo env DEBIAN_FRONTEND=noninteractive NEEDRESTART_SUSPEND=1 apt-get -o Acquire::Retries=5 -o Acquire::http::Timeout=120 -o Acquire::https::Timeout=120 install -y curl frr frr-pythontools linux-modules-extra-$(uname -r) libtss2-esys-3.0.2-0t64 libtss2-tctildr0t64 openvswitch-switch openssl podman socat",
      "sudo sh /tmp/install-runtime.sh",
      "sudo sed -i 's/^bgpd=no$/bgpd=yes/' /etc/frr/daemons",
      "sudo systemctl disable frr",
      "echo 'network: {config: disabled}' | sudo tee /etc/cloud/cloud.cfg.d/99-disable-network-config.cfg >/dev/null",
      "sudo rm -f /etc/netplan/50-cloud-init.yaml",
      "sudo systemctl mask systemd-networkd-wait-online.service",
      "sudo ln -sf /run/systemd/resolve/resolv.conf /etc/resolv.conf",
      "sudo install -d -m 0755 /usr/local/libexec /opt/forge /data /var/lib/hbn /etc/systemd/system/vm-nico-dpu-agent.service.d",
      "sudo install -m 0755 /tmp/vm-first-boot /usr/local/libexec/vm-first-boot",
      "sudo install -m 0755 /tmp/nico-prepare-interfaces /usr/local/libexec/nico-prepare-interfaces",
      "sudo install -m 0644 /tmp/vm-machine-interface-id /usr/local/libexec/vm-machine-interface-id",
      "sudo install -m 0755 /tmp/nico-hardware-shim /usr/local/bin/nico-hardware-shim",
      "sudo install -m 0755 /tmp/nico-flint /usr/local/bin/flint",
      "sudo install -m 0755 /tmp/forge-scout /opt/forge/forge-scout",
      "sudo install -m 0755 /tmp/forge-dpu-agent /opt/forge/forge-dpu-agent",
      "sudo install -m 0755 /tmp/run-nico-dpu-scout /usr/local/libexec/run-nico-dpu-scout",
      "sudo install -m 0644 /tmp/vm-vsock-ssh.service /etc/systemd/system/vm-vsock-ssh.service",
      "sudo install -m 0644 /tmp/nico-hardware-shim.service /etc/systemd/system/nico-hardware-shim.service",
      "sudo install -m 0644 /tmp/vm-nico-dpu-scout.service /etc/systemd/system/vm-nico-dpu-scout.service",
      "sudo install -m 0644 /tmp/vm-nico-dpu-agent.service /etc/systemd/system/vm-nico-dpu-agent.service",
      "sudo install -m 0644 /tmp/vm-nico-dpu-agent-scout.conf /etc/systemd/system/vm-nico-dpu-agent.service.d/10-scout.conf",
      "sudo install -m 0644 /tmp/vm-nico-dhcp-server.service /etc/systemd/system/vm-nico-dhcp-server.service",
      "sudo install -m 0644 /tmp/vm-nico-metadata.service /etc/systemd/system/vm-nico-metadata.service",
      "sudo install -m 0755 /tmp/run-metadata-relay.py /usr/local/libexec/nico-metadata-relay",
      "sudo install -m 0644 /tmp/vm-nico-agent-filesystem.conf /usr/lib/tmpfiles.d/vm-nico-agent-filesystem.conf",
      "sudo systemd-tmpfiles --create /usr/lib/tmpfiles.d/vm-nico-agent-filesystem.conf",
      "sudo install -d -m 0700 /opt/forge",
      "sudo install -d -m 0700 /etc/nico-hardware-shim",
      "sudo openssl req -x509 -newkey rsa:2048 -nodes -days 3650 -subj /CN=nico-hardware-shim -keyout /etc/nico-hardware-shim/tls.key -out /etc/nico-hardware-shim/tls.crt",
      "sudo chmod 0600 /etc/nico-hardware-shim/tls.key",
      "sudo install -d -m 0755 /etc/containers/registries.conf.d",
      "printf '%s\n' '[[registry]]' 'location = \"192.168.49.1:5000\"' 'insecure = true' | sudo tee /etc/containers/registries.conf.d/nico-lab.conf >/dev/null",
      "sudo podman system reset --force",
      "sudo systemctl enable vm-vsock-ssh.service",
      "sudo cloud-init clean --logs",
      "sudo rm -f /var/lib/dbus/machine-id",
      "sudo truncate -s 0 /etc/machine-id"
    ]
  }

}

locals {
  vm_format     = "qcow2"
  vm_arch       = "aarch64"
  vm_cpus       = "4"
  vm_memory_mib = "4096"
  vm_ssh_user   = "vm"
  vm_probes     = jsonencode({ version = 1, readiness = { provider = "ssh", user = "vm", command = ["test", "-f", "/run/vm-behavioral-dpu-ready"], attempts = 100, interval = "2s", timeout = "3s" } })
}

locals {
  vm_ssh_identity = "instance"
}

locals {
  vm_cache_ignore_variables = jsonencode(["nico_dpu_serial_log"])
}
