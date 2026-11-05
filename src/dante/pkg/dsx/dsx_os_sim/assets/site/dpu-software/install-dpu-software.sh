#!/bin/bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Install the NICo DPU software stack on a DSX site DPU (dhs-dpu or dh-dpu, Ubuntu 22.04 aarch64), as root.
# Modelled on DANTE nico-local/dpu: Image.pkr.hcl's provisioning step plus the
# `nico-dpu-agent` branch of its vm-first-boot script, without the fabric NIC,
# OVS standalone bridge, router or podman registry setup. Idempotent: re-running
# re-renders every file and restarts the services.
#
# Usage: ./install-dpu-software.sh [--admin0-dhcp] [--no-apt] [--no-start]
#                                  [--skip-dmi-check] [--skip-glibc-check]
# Expects: this kit directory (files/, dpu-kit.env) and NICo's forge-dpu-agent, forge-dhcp-server and
# forge-scout in /opt/nico/bin; ~/dsx-dpu-software.sh on the outer host stages both. The DPU image carries
# DANTE's shim, flint and the shim unit.

set -euo pipefail

KIT_DIR=$(cd -- "$(dirname -- "$0")" && pwd)
NICO_BIN=${NICO_BIN:-/opt/nico/bin}
ENV_OUT=/etc/vm/environment
API_WAIT_ATTEMPTS=${API_WAIT_ATTEMPTS:-24}

admin0_dhcp=false apt=true start=true dmi_check=true glibc_check=true
for arg in "$@"; do
  case "$arg" in
    --admin0-dhcp) admin0_dhcp=true ;;
    --no-apt) apt=false ;;
    --no-start) start=false ;;
    --skip-dmi-check) dmi_check=false ;;
    --skip-glibc-check) glibc_check=false ;;
    *) echo "unknown argument: $arg" >&2; exit 2 ;;
  esac
done

log() { printf '[dpu-kit] %s\n' "$*"; }
die() { printf '[dpu-kit] ERROR: %s\n' "$*" >&2; exit 1; }
warn() { printf '[dpu-kit] WARNING: %s\n' "$*" >&2; }

[ "$(id -u)" -eq 0 ] || die "run as root"
[ "$(uname -m)" = aarch64 ] || die "expected an aarch64 DPU, got $(uname -m)"

# ---------------------------------------------------------------- site values
# shellcheck source=dpu-kit.env
. "$KIT_DIR/dpu-kit.env"
: "${DPU_SERIAL:?}" "${DPU_ADMIN_MAC:?}" "${DPU_HOST_MAC:?}"
: "${NICO_CORE_API:?}" "${NICO_API_ADDRESS:?}" "${NICO_PXE_URL:?}" "${NICO_PXE_ADDRESS:?}"
: "${DPU_FABRIC_ADDRESS:?}" "${DPU_FABRIC_PEER_IPS:?}" "${NVUE_USERNAME:?}"
[ -n "${DPU_FACTORY_MAC:-}" ] || die "set DPU_FACTORY_MAC in dpu-kit.env (see comment there)"
printf '%s' "$DPU_FACTORY_MAC" | grep -Eq '^([0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}$' ||
  die "DPU_FACTORY_MAC is not a MAC address: $DPU_FACTORY_MAC"

previous() { [ -f "$ENV_OUT" ] && sed -n "s/^$1=//p" "$ENV_OUT" | tail -n 1 || true; }

# ------------------------------------------------------------------ packages
need_cmds="curl openssl ip ovs-vsctl ovs-ofctl sysctl"
missing_pkgs=""
for c in $need_cmds; do
  command -v "$c" >/dev/null 2>&1 && continue
  case "$c" in
    ovs-vsctl|ovs-ofctl) missing_pkgs="$missing_pkgs openvswitch-switch" ;;
    ip) missing_pkgs="$missing_pkgs iproute2" ;;
    sysctl) missing_pkgs="$missing_pkgs procps" ;;
    *) missing_pkgs="$missing_pkgs $c" ;;
  esac
done
command -v socat >/dev/null 2>&1 || missing_pkgs="$missing_pkgs socat"   # vm-nico-metadata only

for b in forge-dpu-agent forge-dhcp-server forge-scout; do
  f=$NICO_BIN/$b
  [ -x "$f" ] || die "$f missing or not executable (run ~/dsx-dpu-software.sh on the outer host)"
  # ELF e_machine (bytes 18-19) must be 0xb7 = EM_AARCH64
  [ "$(od -An -tx1 -j18 -N2 "$f" | tr -d ' \n')" = b700 ] ||
    die "$f is not an aarch64 ELF (pull nvmetal-carbide with --platform linux/arm64)"
  if ldd "$f" 2>/dev/null | grep 'not found' >/dev/null; then
    for lib in $(ldd "$f" | awk '/not found/ {print $1}'); do
      case "$lib" in
        libtss2-esys*) missing_pkgs="$missing_pkgs libtss2-esys-3.0.2-0" ;;
        libtss2-tctildr*) missing_pkgs="$missing_pkgs libtss2-tctildr0" ;;
        libtss2-mu*) missing_pkgs="$missing_pkgs libtss2-mu0" ;;
        libtss2-sys*) missing_pkgs="$missing_pkgs libtss2-sys1" ;;
        libudev*) missing_pkgs="$missing_pkgs libudev1" ;;
        *) warn "$b needs $lib (no package mapping; install manually)" ;;
      esac
    done
  fi
done

if [ -n "$missing_pkgs" ]; then
  missing_pkgs=$(printf '%s\n' $missing_pkgs | sort -u | tr '\n' ' ')
  if $apt; then
    log "installing packages: $missing_pkgs"
    DEBIAN_FRONTEND=noninteractive apt-get install -y $missing_pkgs ||
      { apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y $missing_pkgs; } ||
      die "apt-get failed for: $missing_pkgs"
  else
    die "missing packages (re-run without --no-apt or install): $missing_pkgs"
  fi
fi
for c in $need_cmds; do command -v "$c" >/dev/null 2>&1 || die "$c still missing"; done

# ------------------------------------------------------------ glibc / linkage
if $glibc_check; then
  host_glibc=$(getconf GNU_LIBC_VERSION | awk '{print $2}')
  for b in forge-dpu-agent forge-dhcp-server forge-scout; do
    need=$(grep -ao 'GLIBC_2\.[0-9]\+' "$NICO_BIN/$b" | sed 's/GLIBC_//' | sort -uV | tail -n 1)
    [ -z "$need" ] && continue
    if [ "$(printf '%s\n%s\n' "$need" "$host_glibc" | sort -V | tail -n 1)" != "$host_glibc" ]; then
      die "$b needs glibc $need, host has $host_glibc (release images are built on Debian 12/Ubuntu 24.04; see README)"
    fi
  done
  for b in forge-dpu-agent forge-dhcp-server forge-scout; do
    ! ldd "$NICO_BIN/$b" | grep 'not found' >/dev/null || die "$b still has unresolved libraries: $(ldd "$NICO_BIN/$b" | grep 'not found' | tr '\n' ' ')"
  done
fi

# ------------------------------------------------------------ DMI (identity)
dmi() { tr -d '\n' </sys/class/dmi/id/"$1" 2>/dev/null || true; }
if $dmi_check; then
  # sys_vendor gates flint/VPD (hardware_enumeration.rs:806); product_name gates the
  # "Unspecified" board/chassis serials (:780); board_name gates HardwareInfo::is_dpu.
  [ "$(dmi sys_vendor)" = Nvidia ] || die "DMI sys_vendor is '$(dmi sys_vendor)', need 'Nvidia' (QEMU -smbios type=1,manufacturer=Nvidia)"
  case "$(dmi product_name)" in *BlueField*) ;; *) die "DMI product_name '$(dmi product_name)' lacks 'BlueField' (-smbios type=1,product='BlueField-3 DPU')" ;; esac
  printf '%s' "$(dmi board_name)" | grep -qi bluefield || die "DMI board_name '$(dmi board_name)' lacks 'BlueField' (-smbios type=2,product='BlueField-3 DPU')"
  [ "$(dmi product_serial)" = "$DPU_SERIAL" ] || die "DMI product_serial '$(dmi product_serial)' != $DPU_SERIAL (machine ID would not match site-explorer's)"
fi

# ------------------------------------------------------------ interfaces
mac_of() { tr 'A-F' 'a-f' </sys/class/net/"$1"/address 2>/dev/null || true; }
lower() { printf '%s' "$1" | tr 'A-F' 'a-f'; }
[ "$(mac_of admin0)" = "$(lower "$DPU_ADMIN_MAC")" ] || die "admin0 missing or MAC != $DPU_ADMIN_MAC"
[ "$(mac_of host0)" = "$(lower "$DPU_HOST_MAC")" ] || die "host0 missing or MAC != $DPU_HOST_MAC (the shim hard-codes host0)"

if $admin0_dhcp; then
  netdir=/etc/systemd/network
  if [ -f "$netdir/05-dsx-admin0.network" ] && ! grep -q '^# dpu-kit:' "$netdir/05-dsx-admin0.network"; then
    [ -e "$netdir/05-dsx-admin0.network.static-bak" ] ||
      cp -p "$netdir/05-dsx-admin0.network" "$netdir/05-dsx-admin0.network.static-bak"
  fi
  sed "s|@DPU_ADMIN_MAC@|$DPU_ADMIN_MAC|" "$KIT_DIR/files/network/05-dsx-admin0.network.dhcp" >"$netdir/05-dsx-admin0.network"
  chmod 0644 "$netdir/05-dsx-admin0.network"
  log "admin0 -> DHCP (static config kept as 05-dsx-admin0.network.static-bak)"
  networkctl reload
  networkctl reconfigure admin0
  for _ in $(seq 1 60); do
    ip -4 -o address show dev admin0 | grep -q dynamic && break
    sleep 1
  done
fi
admin0_ip=$(ip -4 -o address show dev admin0 | awk '{print $4}' | head -n 1)
[ -n "$admin0_ip" ] || die "admin0 has no IPv4 address"
ip -4 -o address show dev admin0 | grep -q dynamic ||
  warn "admin0 $admin0_ip is static. NICo identifies the DPU by source IP (PXE cloud-init, DiscoverMachine); this only works if it equals NICo's lease for $DPU_ADMIN_MAC. Consider --admin0-dhcp."

# ------------------------------------------------------------ files (packer step)
log "installing files"
install -d -m 0755 /usr/local/libexec /usr/local/bin /opt/forge /data /var/lib/hbn /etc/vm \
  /etc/systemd/system/vm-nico-dpu-agent.service.d
[ -x /usr/local/bin/nico-hardware-shim ] && [ -x /usr/local/bin/flint ] || die "the DPU image lacks DANTE's shim or flint"
install -m 0644 "$KIT_DIR/files/libexec/vm-machine-interface-id" /usr/local/libexec/vm-machine-interface-id
install -m 0755 "$KIT_DIR/files/libexec/run-nico-dpu-scout" /usr/local/libexec/run-nico-dpu-scout
for u in vm-nico-dpu-scout vm-nico-dpu-agent vm-nico-dhcp-server vm-nico-metadata; do
  install -m 0644 "$KIT_DIR/files/systemd/$u.service" "/etc/systemd/system/$u.service"
done
install -m 0644 "$KIT_DIR/files/systemd/vm-nico-dpu-agent-scout.conf" \
  /etc/systemd/system/vm-nico-dpu-agent.service.d/10-scout.conf

host_resolv=/etc/resolv.conf
[ -s /run/systemd/resolve/resolv.conf ] && host_resolv=/run/systemd/resolve/resolv.conf
grep -q '^nameserver' "$host_resolv" || warn "$host_resolv has no nameserver; agent init-container will fail (/data/nameservers)"
for p in /var/support /host-cpu-info /host-mem-info /host-resolv.conf; do
  if [ -L "$p" ]; then
    rm -f -- "$p"   # re-created below with the current target
  elif [ -e "$p" ]; then
    die "$p exists and is not a symlink; refusing to replace it"
  fi
done
sed "s|@HOST_RESOLV_CONF@|$host_resolv|" "$KIT_DIR/files/tmpfiles/vm-nico-agent-filesystem.conf" \
  >/usr/lib/tmpfiles.d/vm-nico-agent-filesystem.conf
systemd-tmpfiles --create /usr/lib/tmpfiles.d/vm-nico-agent-filesystem.conf

install -d -m 0700 /etc/nico-hardware-shim
if [ ! -s /etc/nico-hardware-shim/tls.key ] || [ ! -s /etc/nico-hardware-shim/tls.crt ]; then
  openssl req -x509 -newkey rsa:2048 -nodes -days 3650 -subj /CN=nico-hardware-shim \
    -keyout /etc/nico-hardware-shim/tls.key -out /etc/nico-hardware-shim/tls.crt 2>/dev/null
fi
chmod 0600 /etc/nico-hardware-shim/tls.key

# ------------------------------------------------------------ /etc/hosts
tmp_hosts=$(mktemp)
sed '/^# BEGIN dpu-kit$/,/^# END dpu-kit$/d' /etc/hosts >"$tmp_hosts"
if grep -Eq '[[:space:]](carbide-api|carbide-pxe|carbide-ntp)\.forge([[:space:]]|$)' "$tmp_hosts"; then
  warn "/etc/hosts already has carbide-*.forge entries outside the dpu-kit block; first match wins"
fi
{
  echo '# BEGIN dpu-kit'
  echo "$NICO_API_ADDRESS carbide-api.forge"
  echo "$NICO_PXE_ADDRESS carbide-pxe.forge carbide-pxe"
  for ntp in $(printf '%s' "${NICO_NTP_DNS_ADDRESSES:-}" | tr ',' ' '); do
    echo "$ntp carbide-ntp.forge"
  done
  echo '# END dpu-kit'
} >>"$tmp_hosts"
cat "$tmp_hosts" >/etc/hosts
rm -f -- "$tmp_hosts"

# ------------------------------------------------------------ first boot (agent mode)
# Machine interface ID: pinned > PXE DPU cloud-init (keyed on our source IP) > previous run.
. /usr/local/libexec/vm-machine-interface-id
if [ -z "${DPU_MACHINE_INTERFACE_ID:-}" ]; then
  DPU_MACHINE_INTERFACE_ID=$(
    curl --fail --silent --show-error \
      --retry 12 --retry-all-errors --retry-delay 2 --connect-timeout 5 \
      "${NICO_PXE_URL%/}/api/v0/cloud-init/dpu/user-data" |
      nico_machine_interface_id_from_user_data
  ) || DPU_MACHINE_INTERFACE_ID=$(previous DPU_MACHINE_INTERFACE_ID)
  [ -n "$DPU_MACHINE_INTERFACE_ID" ] ||
    die "machine interface ID not resolvable from ${NICO_PXE_URL}/api/v0/cloud-init/dpu/user-data for source $admin0_ip; set DPU_MACHINE_INTERFACE_ID in dpu-kit.env"
fi
log "machine interface id: $DPU_MACHINE_INTERFACE_ID"

root_ca_url=${NICO_ROOT_CA_URL:-${NICO_PXE_URL%/}/api/v0/tls/root_ca}
site_root_tmp=/opt/forge/site-root.pem.tmp.$$
rm -f -- "$site_root_tmp"
curl --fail --silent --show-error --retry 12 --retry-all-errors --retry-delay 2 \
  --connect-timeout 2 --max-time 10 --output "$site_root_tmp" "$root_ca_url" ||
  { rm -f -- "$site_root_tmp"; die "root CA could not be downloaded from $root_ca_url"; }
test -s "$site_root_tmp"
openssl x509 -in "$site_root_tmp" -noout
chmod 0644 "$site_root_tmp"
mv -f -- "$site_root_tmp" /opt/forge/forge_root.pem

attempt=1
until curl --silent --show-error --output /dev/null --connect-timeout 2 --max-time 5 \
  --cacert /opt/forge/forge_root.pem "$NICO_CORE_API"; do
  [ "$attempt" -lt "$API_WAIT_ATTEMPTS" ] || die "$NICO_CORE_API not reachable/verifiable with $root_ca_url"
  attempt=$((attempt + 1)); sleep 5
done
log "NICo API reachable over TLS at $NICO_CORE_API"

sed -e "s|@NICO_CORE_API@|$NICO_CORE_API|" -e "s|@DPU_MACHINE_INTERFACE_ID@|$DPU_MACHINE_INTERFACE_ID|" \
  "$KIT_DIR/files/config.toml.template" >/opt/forge/config.toml.tmp
mv -f /opt/forge/config.toml.tmp /opt/forge/config.toml

NVUE_PASSWORD=${NVUE_PASSWORD:-$(previous NVUE_PASSWORD)}
NVUE_PASSWORD=${NVUE_PASSWORD:-$(openssl rand -hex 16)}
umask 077
# /etc/vm/environment belongs to vmctl (SSH key, endpoint MACs); keep its lines, replace only ours.
{ [ -f "$ENV_OUT" ] && sed -e '/^# BEGIN dpu-kit$/,/^# END dpu-kit$/d' -e '/^# Generated by dpu-kit/d' \
    -e '/^\(DPU_\|NICO_\|NVUE_\)[A-Z_]*=/d' "$ENV_OUT" || true; } >"$ENV_OUT.tmp"
grep -q '^VM_SSH_AUTHORIZED_KEY=' "$ENV_OUT.tmp" ||
  die "$ENV_OUT lacks vmctl's settings (VM_SSH_AUTHORIZED_KEY); restore them before installing"
cat >>"$ENV_OUT.tmp" <<EOF
# BEGIN dpu-kit
DPU_SERIAL=$DPU_SERIAL
DPU_ADMIN_MAC=$DPU_ADMIN_MAC
DPU_HOST_MAC=$DPU_HOST_MAC
DPU_FACTORY_MAC=$DPU_FACTORY_MAC
DPU_FABRIC_ADDRESS=$DPU_FABRIC_ADDRESS
DPU_FABRIC_PEER_IPS=$DPU_FABRIC_PEER_IPS
# The DPU image's own settings: vm-first-boot configures fabric0 only with DPU_FABRIC_MAC, and the shim's
# tenant router container needs NICO_ROUTER_IMAGE.
DPU_FABRIC_MAC=${DPU_FABRIC_MAC:-$(previous DPU_FABRIC_MAC)}
NICO_ROUTER_IMAGE=${NICO_ROUTER_IMAGE:-$(previous NICO_ROUTER_IMAGE)}
DPU_MACHINE_INTERFACE_ID=$DPU_MACHINE_INTERFACE_ID
NICO_CORE_API=$NICO_CORE_API
NICO_PXE_URL=$NICO_PXE_URL
NICO_ROOT_CA_URL=${NICO_ROOT_CA_URL:-}
NICO_DNS_ADDRESSES=${NICO_DNS_ADDRESSES:-}
NICO_NTP_DNS_ADDRESSES=${NICO_NTP_DNS_ADDRESSES:-}
NICO_HARDWARE_SHIM_LISTEN_ADDRESS=${NICO_HARDWARE_SHIM_LISTEN_ADDRESS:-127.0.0.1:8765}
NVUE_USERNAME=$NVUE_USERNAME
NVUE_PASSWORD=$NVUE_PASSWORD
# END dpu-kit
EOF
mv -f "$ENV_OUT.tmp" "$ENV_OUT"
umask 022
chmod 0700 /opt/forge

# ------------------------------------------------------------ services
# NICo hard-resets the DPU during init; unflushed writes come back as empty files.
sync
systemctl daemon-reload
systemctl enable openvswitch-switch.service nico-hardware-shim.service vm-nico-dpu-scout.service \
  vm-nico-dhcp-server.service vm-nico-dpu-agent.service >/dev/null
if $start; then
  systemctl start openvswitch-switch.service
  systemctl restart --no-block nico-hardware-shim.service vm-nico-dhcp-server.service
  systemctl start --no-block vm-nico-dpu-scout.service
  systemctl restart --no-block vm-nico-dpu-agent.service
  log "started; follow with: journalctl -fu vm-nico-dpu-scout -u vm-nico-dpu-agent -u vm-nico-dhcp-server -u nico-hardware-shim"
else
  log "installed and enabled; not started (--no-start)"
fi
