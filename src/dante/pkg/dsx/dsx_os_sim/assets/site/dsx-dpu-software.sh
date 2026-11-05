#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Install NICo's DPU software on a DSX site DPU, as NICo's BFB install does on a real one: forge-dpu-agent,
# forge-dhcp-server and forge-scout come from the installer image (carbide.root) the area's NICo serves, so they
# match the site's NICo release. dsx-site-ingest-assist runs it once it has restarted the DPU out of NICo's
# installer; to reinstall, run it as the simulator operator on the outer host. Needs the area's relay handoff.
# The DHS and data hall DPUs are DPF's: NICo's DPU software is installed on none of them.
set -Eeuo pipefail

readonly vm=${DSX_SITE_OPERATOR_HOME:-$HOME}/vm
kit=$(dirname -- "$(readlink -f -- "${BASH_SOURCE[0]}")")/dpu-software
readonly kit
readonly ipv4='([0-9]{1,3}\.){3}[0-9]{1,3}'
fail() { echo "ERROR: $*" >&2; exit 1; }

dpu=${1:-}
case $dpu in
  *) echo "$0: every NICo-managed DPU is DPF's" >&2; exit 2 ;;
esac
command -v cpio >/dev/null || fail "cpio is not installed"
[[ -d $kit ]] || fail "missing $kit"

# The relay handoff records the area's NICo addresses for its gateway DNS.
record() { sed -n "s|^address=/$1/\(.*\)$|\1|p" "$dns" | tail -n 1; }
[[ -r $dns ]] || fail "no NICo DNS records for $dpu's area: run the area's relay handoff first"
api=$(record carbide-api.forge)
pxe=$(record carbide-pxe.forge)
[[ $api =~ ^$ipv4$ && $pxe =~ ^$ipv4$ ]] || fail "carbide-api.forge or carbide-pxe.forge missing from $dns"

work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
# Fetched fresh every run, so the binaries always match the NICo now serving this area.
# Accepted security exception: NICo serves carbide.root over plain HTTP with no published digest, so it is not
# verified; the fetch never leaves the simulator's admin network, as NICo's own DPU provisioning does.
image=$work/carbide.root
echo "downloading NICo's DPU installer image from $pxe"
curl --fail --silent --show-error --max-time 1800 --output "$image" \
  "http://$pxe:8080/public/blobs/internal/aarch64/carbide.root"
zcat "$image" >"$work/carbide.cpio"   # whole, so cpio stopping at its trailer cannot SIGPIPE zcat
(cd "$work" && cpio -id --quiet forge-dpu.deb forge-scout <carbide.cpio)
rm -f -- "$work/carbide.cpio" "$image"
[[ -s $work/forge-dpu.deb && -s $work/forge-scout ]] || fail "carbide.root lacks forge-dpu.deb or forge-scout"
dpkg-deb -x "$work/forge-dpu.deb" "$work/deb"
stage=$work/stage
install -d "$stage"
cp -r "$kit/." "$stage/"
chmod -R u+w "$stage"   # the simulator's assets are read-only
install -d "$stage/nico-bin"
install -m 0755 "$work/deb/usr/bin/forge-dpu-agent" \
  "$work/deb/var/lib/hbn/var/support/forge-dhcp/bin/forge-dhcp-server" "$work/forge-scout" "$stage/nico-bin/"
echo "NICo DPU software $(dpkg-deb -f "$work/forge-dpu.deb" Version | LC_ALL=C tr -cd '\40-\176') from $pxe"
cat >"$stage/dpu-kit.env" <<EOF
DPU_SERIAL=$serial
DPU_ADMIN_MAC=$admin_mac
DPU_HOST_MAC=$host_mac
DPU_FACTORY_MAC=$factory_mac
NICO_CORE_API=https://carbide-api.forge:443
NICO_API_ADDRESS=$api
NICO_PXE_URL=http://$pxe:8080
NICO_PXE_ADDRESS=$pxe
NICO_DNS_ADDRESSES=
NICO_NTP_DNS_ADDRESSES=
NICO_ROOT_CA_URL=
DPU_MACHINE_INTERFACE_ID=
DPU_FABRIC_ADDRESS=$fabric
DPU_FABRIC_PEER_IPS=10.120.0.1
NICO_HARDWARE_SHIM_LISTEN_ADDRESS=127.0.0.1:8765
NVUE_USERNAME=carbide
NVUE_PASSWORD=
EOF
tar -C "$stage" -cf "$work/dpu-software.tar" .
"$vm" cp "$work/dpu-software.tar" "$dpu:/tmp/dpu-software.tar" </dev/null
"$vm" shell "$dpu" -- sudo sh -c 'set -e
  rm -rf /root/dpu-software; install -d -m 0700 /root/dpu-software
  tar -C /root/dpu-software -xf /tmp/dpu-software.tar; rm -f /tmp/dpu-software.tar
  install -d -m 0755 /opt/nico/bin; install -m 0755 /root/dpu-software/nico-bin/* /opt/nico/bin/
  rm -rf /root/dpu-software/nico-bin; sync
  cd /root/dpu-software && umask 022 && ./install-dpu-software.sh --admin0-dhcp' </dev/null 2>&1 |
  { grep -viE 'password|token|secret' || true; } | LC_ALL=C tr -cd '\11\12\40-\176'
echo "$dpu: NICo DPU software installed"
