#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Make the vmctl image nvke/node-arm64 for csc-host (csc_host_os: nvke) from the NVKE node OS image that
# build_nvke_os_image built from source: boot it once in a builder guest, add the vmctl guest contract (the first-boot
# hook, vsock SSH, the vm user) and the CSC bootstrap tools that the lock pins, then generalize it. Like
# build-vmctl-images.sh's export mode, it writes the image archive and its SSH host public key to the export
# directory; dsx-site.sh puts them in its artifact catalog and import-vmctl-images.sh imports them.
# Runs as the operator. Inputs (environment):
#   VM_STATE_DIR                 vmctl state directory (the build works under it)
#   DSX_SITE_NVKE_BASE_IMAGE     the NVKE node OS qcow2
#   DSX_SITE_NVKE_LOCK           nvke-node-<arch>.lock.json
#   DSX_SITE_IMAGE_EXPORT_DIR    output directory: nvke-aarch64-image.tar.gz, nvke-aarch64-ssh_host_ed25519_key.pub
#   DSX_SITE_HOST_ARCH           arm64
set -Eeuo pipefail

readonly state_dir=${VM_STATE_DIR:?VM_STATE_DIR is required}
readonly base_image=${DSX_SITE_NVKE_BASE_IMAGE:?DSX_SITE_NVKE_BASE_IMAGE is required}
readonly lock=${DSX_SITE_NVKE_LOCK:?DSX_SITE_NVKE_LOCK is required}
readonly export_dir=${DSX_SITE_IMAGE_EXPORT_DIR:?DSX_SITE_IMAGE_EXPORT_DIR is required}
readonly host_arch=${DSX_SITE_HOST_ARCH:?DSX_SITE_HOST_ARCH is required}
script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
readonly script_dir
site_dir=$(dirname -- "$script_dir")
readonly site_dir
readonly guest_arch=aarch64
readonly port=22224
# Above the image's 12 GiB root: the tools and the first boot's logs need room.
readonly disk_gib=16
readonly memory_mib=4096

log() { printf '[nvke-image-builder] %s\n' "$*" >&2; }
fail() { log "ERROR: $*"; exit 1; }

[[ $host_arch == arm64 ]] || fail "the NVKE node image is built for arm64 only"
[[ -f $base_image && ! -L $base_image ]] || fail "NVKE node OS image is missing: $base_image"
[[ -d $export_dir && ! -L $export_dir ]] || fail "export directory is missing: $export_dir"
python3 "$script_dir/nvke-lock.py" "$lock" "$host_arch" check
tag=$(python3 "$script_dir/nvke-lock.py" "$lock" "$host_arch" field tag)
readonly tag
[[ -r /usr/share/AAVMF/AAVMF_CODE.fd && -r /usr/share/AAVMF/AAVMF_VARS.fd ]] || fail "AAVMF firmware is unavailable"

work=$(mktemp -d -p "$state_dir" .nvke-image-build.XXXXXX)
qemu_pid=
cleanup() {
  [[ -z $qemu_pid ]] || kill -KILL -- "-$qemu_pid" 2>/dev/null || true
  rm -rf -- "$work"
}
trap cleanup EXIT

ssh_guest() {
  timeout --kill-after=15s 15m ssh -i "$work/builder-key" -p "$port" -o BatchMode=yes -o IdentitiesOnly=yes \
    -o ConnectTimeout=10 -o ServerAliveInterval=15 -o ServerAliveCountMax=4 \
    -o HostKeyAlias=dsx-site-nvke-image-builder -o StrictHostKeyChecking=yes \
    -o UserKnownHostsFile="$work/known_hosts" -o GlobalKnownHostsFile=/dev/null \
    -o LogLevel=ERROR vm@127.0.0.1 "$@"
}

copy_guest() {
  timeout --kill-after=15s 15m scp -q -i "$work/builder-key" -P "$port" -o BatchMode=yes -o IdentitiesOnly=yes \
    -o ConnectTimeout=10 -o HostKeyAlias=dsx-site-nvke-image-builder -o StrictHostKeyChecking=yes \
    -o UserKnownHostsFile="$work/known_hosts" -o GlobalKnownHostsFile=/dev/null "$1" "vm@127.0.0.1:$2"
}

# The bootstrap tools, pinned by the lock, fetched on this host and checked before they go into the image.
fetch_tools() {
  local name url sha256 install file
  install -d -m 0700 "$work/tools"
  : >"$work/tools/manifest.tsv"
  while IFS=$'\t' read -r name url sha256 install; do
    file="$work/tools/$name.download"
    curl --fail --silent --show-error --location --retry 3 --output "$file" "$url" || fail "could not fetch $name"
    printf '%s  %s\n' "$sha256" "$file" | sha256sum --check --status || fail "$name checksum mismatch: $url"
    printf '%s\t%s\t%s\n' "$name" "$sha256" "$install" >>"$work/tools/manifest.tsv"
  done < <(python3 "$script_dir/nvke-lock.py" "$lock" "$host_arch" tools)
}

fetch_tools
ssh-keygen -q -t ed25519 -N '' -f "$work/builder-key" -C dsx-site-ephemeral-builder
ssh-keygen -q -t ed25519 -N '' -f "$work/host-key" -C dsx-site-ephemeral-host
printf 'dsx-site-nvke-image-builder %s\n' "$(<"$work/host-key.pub")" >"$work/known_hosts"
cat >"$work/user-data" <<EOF
#cloud-config
ssh_keys:
  ed25519_private: |
$(sed 's/^/    /' "$work/host-key")
  ed25519_public: $(<"$work/host-key.pub")
users:
  - name: vm
    groups: [adm, sudo]
    shell: /bin/bash
    sudo: ALL=(ALL) NOPASSWD:ALL
    lock_passwd: true
    ssh_authorized_keys:
      - $(<"$work/builder-key.pub")
disable_root: true
ssh_pwauth: false
EOF
printf 'instance-id: dsx-site-nvke-%s\nlocal-hostname: nvke-node\n' "$guest_arch" >"$work/meta-data"
cloud-localds "$work/seed.iso" "$work/user-data" "$work/meta-data"
qemu-img create -q -f qcow2 -F qcow2 -b "$base_image" "$work/disk.qcow2"
base_size=$(qemu-img info --output=json "$base_image" | python3 -c 'import json,sys; print(json.load(sys.stdin)["virtual-size"])')
if ((base_size < disk_gib * 1024 * 1024 * 1024)); then
  qemu-img resize -q "$work/disk.qcow2" "${disk_gib}G"
fi
cp /usr/share/AAVMF/AAVMF_VARS.fd "$work/AAVMF_VARS.fd"
setsid qemu-system-aarch64 \
  -machine virt,accel=kvm -cpu host -m "$memory_mib" -smp 2 \
  -drive if=pflash,format=raw,readonly=on,file=/usr/share/AAVMF/AAVMF_CODE.fd \
  -drive "if=pflash,format=raw,file=$work/AAVMF_VARS.fd" \
  -drive "file=$work/disk.qcow2,if=virtio,format=qcow2" \
  -drive "file=$work/seed.iso,if=virtio,format=raw,readonly=on" \
  -netdev "user,id=net0,hostfwd=tcp:127.0.0.1:$port-:22" -device virtio-net-pci,netdev=net0,romfile= \
  -display none -monitor none -qmp "unix:$work/qmp.sock,server=on,wait=off" \
  -serial "file:$work/console.log" -no-reboot &
qemu_pid=$!
log "waiting for the NVKE builder guest"
for _ in $(seq 1 200); do
  ssh_guest true 2>/dev/null && break
  kill -0 "$qemu_pid" 2>/dev/null || { tail -n 40 "$work/console.log" >&2 || true; fail "the NVKE builder guest exited"; }
  sleep 3
done
ssh_guest true 2>/dev/null || { tail -n 40 "$work/console.log" >&2 || true; fail "the NVKE builder guest did not answer on SSH"; }
# cloud-init exits 2 when it finished with recoverable warnings (for example a deprecated key); only an error fails.
status=0
ssh_guest 'sudo cloud-init status --wait' >/dev/null || status=$?
if ((status != 0 && status != 2)); then
  ssh_guest 'sudo cloud-init status --long' >&2 || true
  fail "cloud-init failed in the NVKE builder guest"
fi

log "adding the vmctl guest contract and the bootstrap tools"
copy_guest "$script_dir/nvke-node-first-boot.sh" /tmp/vm-first-boot
copy_guest "$site_dir/vm-nico-node-bootstrap.service" /tmp/vm-nico-node-bootstrap.service
ssh_guest 'install -d -m 0700 /tmp/dsx-tools'
for file in "$work/tools"/*.download "$work/tools/manifest.tsv"; do
  copy_guest "$file" "/tmp/dsx-tools/$(basename "$file")"
done
ssh_guest 'sudo bash -s' <<'GUEST'
set -Eeuo pipefail
# The image's facts that the csc-host contract relies on.
for unit in nvke-agent.service spire-agent.service; do
  systemctl cat "$unit" >/dev/null || { echo "the NVKE node image has no $unit" >&2; exit 1; }
done
command -v socat >/dev/null || { echo "the NVKE node image has no socat" >&2; exit 1; }
[[ -x /usr/local/bin/get_tpm_pubhash ]] || { echo "the NVKE node image has no get_tpm_pubhash" >&2; exit 1; }
# The site owns the guest's network: the first-boot hook addresses the interfaces, and configure-dsx-guest-network.sh
# writes the one netplan stanza for admin0. The image's DHCP-on-every-NIC netplan would describe admin0 a second time.
rm -f /etc/netplan/*.yaml
printf 'network: {config: disabled}\n' >/etc/cloud/cloud.cfg.d/99-disable-network-config.cfg
systemctl mask systemd-networkd-wait-online.service
install -d -m 0755 /usr/local/libexec
install -m 0755 /tmp/vm-first-boot /usr/local/libexec/vm-first-boot
install -m 0644 /tmp/vm-nico-node-bootstrap.service /etc/systemd/system/vm-nico-node-bootstrap.service
systemctl enable vm-nico-node-bootstrap.service
# The CSC bootstrap's node setup finds its tools at these paths: nerdctl's full archive under /opt/nkectl/nerdctl,
# every other tool in /usr/local/bin.
while IFS=$'\t' read -r name sha256 install; do
  file=/tmp/dsx-tools/$name.download
  printf '%s  %s\n' "$sha256" "$file" | sha256sum --check --status || { echo "$name checksum mismatch" >&2; exit 1; }
  case $install in
    binary) install -m 0755 "$file" "/usr/local/bin/$name" ;;
    nerdctl-full)
      rm -rf /opt/nkectl/nerdctl
      install -d -m 0755 /opt/nkectl/nerdctl
      tar -xzf "$file" -C /opt/nkectl/nerdctl --no-same-owner
      ln -sfn /opt/nkectl/nerdctl/bin/nerdctl /usr/local/bin/nerdctl
      ;;
    tar:*)
      member=${install#tar:}
      tar -xzf "$file" -C /tmp/dsx-tools --no-same-owner "$member"
      install -m 0755 "/tmp/dsx-tools/$member" "/usr/local/bin/$name"
      ;;
    *) echo "unknown install kind for $name: $install" >&2; exit 1 ;;
  esac
  printf '%s  %s\n' "$sha256" "$name" >>/usr/local/share/dsx-nvke-tools.sha256.pending
done </tmp/dsx-tools/manifest.tsv
mv -f /usr/local/share/dsx-nvke-tools.sha256.pending /usr/local/share/dsx-nvke-tools.sha256
for tool in nerdctl kind kubectl helm clusterctl oras; do
  command -v "$tool" >/dev/null || { echo "$tool is not on PATH" >&2; exit 1; }
done
rm -rf /tmp/dsx-tools /tmp/vm-first-boot /tmp/vm-nico-node-bootstrap.service
GUEST

log "generalizing the NVKE builder guest"
# The boot-time settings from the config drive (dsx-guest-boot.sh): the guest's own SSH host key and static address.
for file in dsx-guest-boot.sh dsx-guest-host-key.service dsx-guest-network.service configure-dsx-guest-network.sh; do
  copy_guest "$site_dir/$file" "/tmp/$file"
done
ssh_guest 'sudo sh -s' <<'GUEST'
set -eu
cat >/etc/systemd/system/vm-vsock-ssh.service <<'UNIT'
[Unit]
Description=Bridge VM vsock to local SSH
After=ssh.socket ssh.service
Wants=ssh.socket
[Service]
ExecStart=/usr/bin/socat VSOCK-LISTEN:22,reuseaddr,fork TCP:127.0.0.1:22
Restart=always
[Install]
WantedBy=multi-user.target
UNIT
systemctl enable vm-vsock-ssh.service
install -d -m 0755 /usr/local/libexec
install -m 0755 /tmp/dsx-guest-boot.sh /usr/local/libexec/dsx-guest-boot
install -m 0755 /tmp/configure-dsx-guest-network.sh /usr/local/libexec/configure-dsx-guest-network
install -m 0644 /tmp/dsx-guest-host-key.service /tmp/dsx-guest-network.service /etc/systemd/system/
systemctl enable dsx-guest-host-key.service dsx-guest-network.service
rm -f /tmp/dsx-guest-boot.sh /tmp/configure-dsx-guest-network.sh /tmp/dsx-guest-host-key.service /tmp/dsx-guest-network.service
systemctl disable --now apt-daily.timer apt-daily-upgrade.timer unattended-upgrades.service 2>/dev/null || true
systemctl mask apt-daily.service apt-daily-upgrade.service apt-daily.timer apt-daily-upgrade.timer unattended-upgrades.service
chmod 0600 /etc/ssh/ssh_host_ed25519_key
chmod 0644 /etc/ssh/ssh_host_ed25519_key.pub
printf 'ssh_deletekeys: false\n' >/etc/cloud/cloud.cfg.d/99-preserve-ssh-host-keys.cfg
hostnamectl set-hostname nvke-node
sed -i '/^127\.0\.1\.1[[:space:]]/d' /etc/hosts
cloud-init clean --logs
rm -rf /home/vm/.ssh /root/.ssh
rm -f /var/lib/dbus/machine-id /var/lib/systemd/random-seed /var/lib/systemd/credential.secret
truncate -s 0 /etc/machine-id
journalctl --rotate >/dev/null 2>&1 || true
journalctl --vacuum-time=1s >/dev/null 2>&1 || true
sync
systemd-run --on-active=2 systemctl poweroff
GUEST
log "waiting for the NVKE builder guest to stop"
for _ in $(seq 1 120); do
  kill -0 "$qemu_pid" 2>/dev/null || break
  sleep 1
done
if kill -0 "$qemu_pid" 2>/dev/null; then
  printf '%s\n' '{"execute":"qmp_capabilities"}' '{"execute":"quit"}' |
    timeout 5s socat - "UNIX-CONNECT:$work/qmp.sock" >/dev/null 2>&1 || true
  sleep 5
  kill -0 "$qemu_pid" 2>/dev/null && fail "the NVKE builder guest did not stop"
fi
qemu_pid=
timeout --kill-after=15s 10m qemu-img check -q "$work/disk.qcow2" || fail "the NVKE image failed its integrity check"
qemu-img convert -q -O qcow2 "$work/disk.qcow2" "$work/final.qcow2"
python3 "$site_dir/create-vmctl-image-artifact.py" \
  --disk "$work/final.qcow2" --output "$work/image.tar.gz" --name "$tag" \
  --arch "$guest_arch" --probe-interval 2s --probe-command 'test -f /run/vm-nico-local-node-ready'
install -m 0644 "$work/image.tar.gz" "$export_dir/nvke-$guest_arch-image.tar.gz"
install -m 0644 "$work/host-key.pub" "$export_dir/nvke-$guest_arch-ssh_host_ed25519_key.pub"
log "exported $tag to $export_dir"
