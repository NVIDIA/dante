// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

const (
	// HostQEMUVersion is the QEMU release built for the lab's managed-host VMs
	// when nested virtualization is wanted. KVM nested support (EL2 guests,
	// KVM_CAP_ARM_EL2 / KVM_ARM_VCPU_HAS_EL2 in target/arm/kvm.c) exists from
	// 10.1.0; Ubuntu 24.04 ships 8.2, which cannot start an EL2 guest under
	// KVM. 10.2.4 is the newest point release of the 10.2 stable series.
	HostQEMUVersion = "10.2.4"
	// HostQEMUSHA256 pins the qemu-10.2.4.tar.xz tarball from
	// download.qemu.org (computed 2026-09-17).
	HostQEMUSHA256 = "821b545b92f165e57dddccac5077d76d4d436a226595b8813ad59306bbfd0746"
	// HostQEMUPrefixRoot is where versioned builds live; HostQEMULink is the
	// stable path the vm daemon is pointed at.
	HostQEMUPrefixRoot = "/opt"
	HostQEMULink       = "/opt/qemu"
	// HostQEMUEnvironmentVariable is the vm daemon's aarch64 system-emulator
	// override (src/vm internal/clients/qemu EnvQEMUSystemAArch64). It is set
	// through a systemd user drop-in on vm-daemon.service so the daemon forks
	// the /opt/qemu build instead of the first qemu-system-aarch64 on PATH.
	HostQEMUEnvironmentVariable = "VM_QEMU_SYSTEM_AARCH64"
	// HostQEMUDropInName sorts after install-nico-vm-prereqs' 50- affinity
	// and 55- native QEMU drop-ins, so its aarch64 QEMU wins over the 55-
	// one; uninstall-nico-vm-prereqs removes it when it carries
	// hostQEMUDropInMarker.
	HostQEMUDropInName   = "60-dante-vmaas-qemu.conf"
	hostQEMUDropInMarker = "# Managed by DANTE install-vmaas-host-qemu."
	// HostFirmwareVersion pins the edk2 build the nested-virt hosts boot with.
	// Ubuntu 24.04's edk2 2024.02 QEMU_EFI.fd takes a Synchronous Exception
	// immediately when entered at EL2 under KVM nested virtualization
	// (reproduced on station-2: `-machine virt,virtualization=on,accel=kvm`
	// with /usr/share/qemu-efi-aarch64/QEMU_EFI.fd faults at 0x...B10 before
	// BdsDxe; the same command with edk2 2025.11 or 2026.05 reaches BdsDxe).
	// The Ubuntu package is architecture-independent (_all.deb) and only
	// contains the firmware image, so it is extracted, never installed.
	HostFirmwareVersion = "2025.11-3ubuntu7.2"
	HostFirmwareSHA256  = "2f1a0f09769bb336a84aa8f7aa46115da416ad729d4715fa780c61d1bf67550e"
	// HostFirmwareLink is the stable path the nested-virt host manifests use.
	HostFirmwareLink = "/opt/qemu-efi-aarch64"
	HostFirmwarePath = HostFirmwareLink + "/QEMU_EFI.fd"
)

var firmwareVersionPattern = regexp.MustCompile(`^[0-9]{4}\.[0-9]{2}-[0-9A-Za-z.~+]+$`)

var qemuVersionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

// HostQEMURequest controls InstallHostQEMU.
type HostQEMURequest struct {
	// Version and SHA256 pin the tarball (defaults: HostQEMUVersion /
	// HostQEMUSHA256). SHA256 is mandatory; a mismatch aborts before build.
	Version string
	SHA256  string
	// SudoPassword for apt and the install into /opt; empty means passwordless
	// sudo (same convention as install-nico-vm-prereqs).
	SudoPassword string
	// Jobs bounds `make -j` (default: nproc).
	Jobs int
	// FirmwareVersion and FirmwareSHA256 pin the Ubuntu qemu-efi-aarch64
	// package whose QEMU_EFI.fd nested-virt hosts boot (defaults:
	// HostFirmwareVersion / HostFirmwareSHA256; SHA-256 mandatory otherwise).
	FirmwareVersion string
	FirmwareSHA256  string
	// VMBinary and StateDirectory locate the vm tool (install-nico-vm-prereqs
	// result). When set, the daemon is restarted so the drop-in takes effect,
	// but only while no guest is running: a fresh bring-up gets a zero-touch
	// hand-off to deploy-nico-vms, while a populated lab keeps its guests and
	// leaves the restart to recreate-nico-hosts / install-nico-vm-prereqs.
	VMBinary       string
	StateDirectory string
}

// HostQEMUResult reports the installed binary and the vm daemon drop-in.
type HostQEMUResult struct {
	Path    string
	Version string
	Skipped bool
	DropIn  string
	// Firmware is the installed edk2 image path (HostFirmwarePath).
	Firmware string
	// DaemonRestarted reports whether the idle vm daemon was restarted so the
	// override is live; false means guests were running (or no vm binary was
	// given) and a later restart is still required.
	DaemonRestarted bool
}

// InstallHostQEMU builds QEMU from the pinned upstream tarball into
// /opt/qemu-<version> (aarch64 system target only, KVM enabled), points
// /opt/qemu at it, and writes a vm-daemon.service user drop-in exporting
// VM_QEMU_SYSTEM_AARCH64=/opt/qemu/bin/qemu-system-aarch64 so the vm daemon
// forks this build for aarch64 guests. The distro QEMU stays installed and
// untouched. The drop-in is only reloaded (systemctl --user daemon-reload),
// never applied to the running daemon: guests keep running on the QEMU they
// started with until the daemon is restarted and they are recreated, which
// is a separate, deliberate step. Idempotent: when /opt/qemu already reports
// the requested version the build is skipped and the drop-in is refreshed.
// Only needed for VMaaS labs whose tenant workers must see /dev/kvm; a plain
// NICo lab never runs it.
func InstallHostQEMU(client nico.Client, req HostQEMURequest) (HostQEMUResult, error) {
	if strings.TrimSpace(req.Version) == "" {
		req.Version = HostQEMUVersion
	}
	if !qemuVersionPattern.MatchString(req.Version) {
		return HostQEMUResult{}, fmt.Errorf("vmaas.InstallHostQEMU: version %q is not X.Y.Z", req.Version)
	}
	if strings.TrimSpace(req.SHA256) == "" {
		if req.Version != HostQEMUVersion {
			return HostQEMUResult{}, fmt.Errorf("vmaas.InstallHostQEMU: a SHA-256 is required for QEMU %s (only %s is pinned here)", req.Version, HostQEMUVersion)
		}
		req.SHA256 = HostQEMUSHA256
	}
	if len(req.SHA256) != 64 {
		return HostQEMUResult{}, fmt.Errorf("vmaas.InstallHostQEMU: SHA-256 must be 64 hex characters")
	}
	if strings.TrimSpace(req.FirmwareVersion) == "" {
		req.FirmwareVersion = HostFirmwareVersion
	}
	if !firmwareVersionPattern.MatchString(req.FirmwareVersion) {
		return HostQEMUResult{}, fmt.Errorf("vmaas.InstallHostQEMU: firmware version %q is not an Ubuntu edk2 version (YYYY.MM-revision)", req.FirmwareVersion)
	}
	if strings.TrimSpace(req.FirmwareSHA256) == "" {
		if req.FirmwareVersion != HostFirmwareVersion {
			return HostQEMUResult{}, fmt.Errorf("vmaas.InstallHostQEMU: a SHA-256 is required for qemu-efi-aarch64 %s (only %s is pinned here)", req.FirmwareVersion, HostFirmwareVersion)
		}
		req.FirmwareSHA256 = HostFirmwareSHA256
	}
	if len(req.FirmwareSHA256) != 64 {
		return HostQEMUResult{}, fmt.Errorf("vmaas.InstallHostQEMU: firmware SHA-256 must be 64 hex characters")
	}
	env := map[string]string{
		"DANTE_FIRMWARE_VERSION": req.FirmwareVersion,
		"DANTE_FIRMWARE_SHA256":  strings.ToLower(req.FirmwareSHA256),
		"DANTE_FIRMWARE_PREFIX":  HostFirmwareLink + "-" + req.FirmwareVersion,
		"DANTE_FIRMWARE_LINK":    HostFirmwareLink,
		"DANTE_QEMU_VERSION":     req.Version,
		"DANTE_QEMU_SHA256":      strings.ToLower(req.SHA256),
		"DANTE_QEMU_PREFIX":      HostQEMUPrefixRoot + "/qemu-" + req.Version,
		"DANTE_QEMU_LINK":        HostQEMULink,
		"DANTE_QEMU_JOBS":        strconv.Itoa(req.Jobs),
		"DANTE_QEMU_ENV_VAR":     HostQEMUEnvironmentVariable,
		"DANTE_QEMU_DROPIN":      HostQEMUDropInName,
		"DANTE_QEMU_MARKER":      hostQEMUDropInMarker,
		"DANTE_VM_BIN":           strings.TrimSpace(req.VMBinary),
		"DANTE_VM_STATE_DIR":     strings.TrimSpace(req.StateDirectory),
		"SUDO_PASSWORD":          req.SudoPassword,
	}
	// The build streams into the task log (it takes minutes); the probe is
	// captured for its markers.
	if err := client.RunScript(hostQEMUScript, env); err != nil {
		return HostQEMUResult{}, fmt.Errorf("vmaas.InstallHostQEMU: %w", err)
	}
	output, err := client.RunScriptCapture(hostQEMUProbeScript, env)
	if err != nil {
		return HostQEMUResult{}, fmt.Errorf("vmaas.InstallHostQEMU: probe: %w", err)
	}
	dropInOutput, err := client.RunScriptCapture(hostQEMUDropInScript, env)
	if err != nil {
		return HostQEMUResult{}, fmt.Errorf("vmaas.InstallHostQEMU: vm daemon drop-in: %w", err)
	}
	output += "\n" + dropInOutput
	firmwareOutput, err := client.RunScriptCapture(hostFirmwareScript, env)
	if err != nil {
		return HostQEMUResult{}, fmt.Errorf("vmaas.InstallHostQEMU: host firmware: %w", err)
	}
	output += "\n" + firmwareOutput
	if dante_exec.DefaultExecMode == "dry-run" {
		// The client records all four scripts without executing them, so there
		// are no probe markers. Report planned paths without claiming that an
		// existing installation was found or a running daemon was restarted.
		return HostQEMUResult{
			Path:     HostQEMUPrefixRoot + "/qemu-" + req.Version + "/bin/qemu-system-aarch64",
			Version:  req.Version,
			DropIn:   "${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user/vm-daemon.service.d/" + HostQEMUDropInName,
			Firmware: HostFirmwarePath,
		}, nil
	}
	result := HostQEMUResult{
		Path:            markerValue(output, "DANTE_QEMU_PATH"),
		Version:         markerValue(output, "DANTE_QEMU_INSTALLED_VERSION"),
		Skipped:         markerValue(output, "DANTE_QEMU_SKIPPED") == "true",
		DropIn:          markerValue(output, "DANTE_QEMU_DROPIN_PATH"),
		Firmware:        markerValue(output, "DANTE_FIRMWARE_PATH"),
		DaemonRestarted: markerValue(output, "DANTE_QEMU_DAEMON_RESTARTED") == "true",
	}
	if result.Path == "" || result.Version != req.Version {
		return result, fmt.Errorf("vmaas.InstallHostQEMU: installed version %q does not match %s", result.Version, req.Version)
	}
	if result.DropIn == "" {
		return result, fmt.Errorf("vmaas.InstallHostQEMU: vm daemon drop-in was not written")
	}
	if result.Firmware != HostFirmwarePath {
		return result, fmt.Errorf("vmaas.InstallHostQEMU: host firmware was not installed at %s (got %q)", HostFirmwarePath, result.Firmware)
	}
	return result, nil
}

// hostFirmwareScript installs the pinned Ubuntu qemu-efi-aarch64 QEMU_EFI.fd
// under /opt/qemu-efi-aarch64-<version> and links /opt/qemu-efi-aarch64 at
// it. The package is downloaded from ports.ubuntu.com, digest-verified before
// extraction, and extracted with dpkg-deb -x (never installed: the distro's
// own qemu-efi-aarch64 package stays untouched). Idempotent on the digest of
// the installed image.
const hostFirmwareScript = `
set -eu
sudo_cmd() {
  if [ -n "${SUDO_PASSWORD:-}" ]; then
    printf '%s\n' "${SUDO_PASSWORD}" | sudo -S -p '' -- "$@"
  else
    sudo -n -- "$@"
  fi
}
version="${DANTE_FIRMWARE_VERSION}"
prefix="${DANTE_FIRMWARE_PREFIX}"
link="${DANTE_FIRMWARE_LINK}"
target="${prefix}/QEMU_EFI.fd"
stamp="${prefix}/.dante-package-sha256"
if [ -r "$target" ] && [ -r "$stamp" ] && [ "$(cat "$stamp")" = "${DANTE_FIRMWARE_SHA256}" ]; then
  echo "edk2 firmware ${version} already installed at ${target}"
else
  command -v dpkg-deb >/dev/null || { echo "PRECONDITION FAILED: dpkg-deb is required to extract qemu-efi-aarch64" >&2; exit 1; }
  work="$(mktemp -d /tmp/dante-edk2.XXXXXX)"
  trap 'rm -rf "$work"' EXIT
  deb="$work/qemu-efi-aarch64_${version}_all.deb"
  echo "== download qemu-efi-aarch64_${version}_all.deb =="
  curl -fsSL -o "$deb" "http://ports.ubuntu.com/pool/main/e/edk2/qemu-efi-aarch64_${version}_all.deb"
  actual="$(sha256sum "$deb" | awk '{print $1}')"
  if [ "$actual" != "${DANTE_FIRMWARE_SHA256}" ]; then
    echo "PRECONDITION FAILED: qemu-efi-aarch64_${version}_all.deb SHA-256 $actual does not match the pinned ${DANTE_FIRMWARE_SHA256}" >&2
    exit 1
  fi
  echo "package digest verified"
  dpkg-deb -x "$deb" "$work/root"
  [ -s "$work/root/usr/share/qemu-efi-aarch64/QEMU_EFI.fd" ] || { echo "POSTCONDITION FAILED: package carries no usr/share/qemu-efi-aarch64/QEMU_EFI.fd" >&2; exit 1; }
  sudo_cmd install -d -m 0755 "$prefix"
  sudo_cmd install -m 0644 "$work/root/usr/share/qemu-efi-aarch64/QEMU_EFI.fd" "$target"
  printf '%s\n' "${DANTE_FIRMWARE_SHA256}" | sudo_cmd tee "$stamp" >/dev/null
fi
sudo_cmd ln -sfn "$prefix" "$link"
[ -r "${link}/QEMU_EFI.fd" ] || { echo "POSTCONDITION FAILED: ${link}/QEMU_EFI.fd is not readable" >&2; exit 1; }
grep -aq "version ${version}" "${link}/QEMU_EFI.fd" || echo "note: firmware image does not embed the version string ${version}; trusting the package digest"
echo "DANTE_FIRMWARE_PATH=${link}/QEMU_EFI.fd"
echo "DANTE_FIRMWARE_VERSION=${version}"
`

// hostQEMUDropInScript writes the managed vm-daemon.service drop-in (same
// XDG_CONFIG_HOME / marker conventions as install-nico-vm-prereqs' affinity
// drop-in) and reloads the user manager. It refuses to overwrite a drop-in
// of the same name that DANTE did not write. The running daemon is not
// restarted.
const hostQEMUDropInScript = `
set -eu
qemu_binary="${DANTE_QEMU_LINK}/bin/qemu-system-aarch64"
[ -x "$qemu_binary" ] || { echo "PRECONDITION FAILED: $qemu_binary missing" >&2; exit 1; }
if [ -n "${XDG_CONFIG_HOME:-}" ]; then
  config_home="${XDG_CONFIG_HOME}"
else
  [ -n "${HOME:-}" ] || { echo "PRECONDITION FAILED: HOME is required to locate the vm-daemon.service drop-in directory" >&2; exit 1; }
  # Some accounts carry a trailing slash in HOME; keep the path canonical.
  config_home="${HOME%/}/.config"
fi
case "${config_home}" in
  /*) ;;
  *) echo "PRECONDITION FAILED: vm user configuration directory is not absolute: ${config_home}" >&2; exit 1 ;;
esac
dropin_directory="${config_home}/systemd/user/vm-daemon.service.d"
dropin="${dropin_directory}/${DANTE_QEMU_DROPIN}"
if [ -e "${dropin}" ] || [ -L "${dropin}" ]; then
  [ -f "${dropin}" ] && [ ! -L "${dropin}" ] || { echo "PRECONDITION FAILED: refusing invalid drop-in: ${dropin}" >&2; exit 1; }
  IFS= read -r installed_marker < "${dropin}"
  [ "${installed_marker}" = "${DANTE_QEMU_MARKER}" ] || { echo "PRECONDITION FAILED: refusing unmanaged drop-in: ${dropin}" >&2; exit 1; }
fi
install -d -m 0755 "${dropin_directory}"
temporary="$(mktemp "${dropin_directory}/.${DANTE_QEMU_DROPIN}.XXXXXX")"
trap 'rm -f -- "${temporary}"' EXIT
printf '%s\n[Service]\nEnvironment=%s=%s\n' "${DANTE_QEMU_MARKER}" "${DANTE_QEMU_ENV_VAR}" "${qemu_binary}" > "${temporary}"
chmod 0644 "${temporary}"
mv -f -- "${temporary}" "${dropin}"
trap - EXIT
systemctl --user daemon-reload
# daemon-reload makes the unit's loaded Environment reflect the drop-in even
# though the running process keeps its old environment until restarted.
loaded="$(systemctl --user show vm-daemon.service -p Environment --value 2>/dev/null || true)"
case " ${loaded} " in
  *" ${DANTE_QEMU_ENV_VAR}=${qemu_binary} "*) echo "vm-daemon.service now carries ${DANTE_QEMU_ENV_VAR}=${qemu_binary} (effective after the next daemon restart)" ;;
  *) echo "POSTCONDITION FAILED: vm-daemon.service Environment does not include ${DANTE_QEMU_ENV_VAR} after daemon-reload: ${loaded}" >&2; exit 1 ;;
esac
echo "DANTE_QEMU_DROPIN_PATH=${dropin}"
# Apply the override to the running daemon when that is free of side effects:
# a fresh bring-up (no guest yet) restarts the daemon here, so deploy-nico-vms
# can start nested hosts on /opt/qemu without a manual step. With guests
# running the restart is left to install-nico-vm-prereqs / recreate-nico-hosts.
restarted=false
if [ -n "${DANTE_VM_BIN:-}" ] && [ -x "${DANTE_VM_BIN}" ] && systemctl --user is-active --quiet vm-daemon.service; then
  running="$("${DANTE_VM_BIN}" --state-dir "${DANTE_VM_STATE_DIR}" ps 2>/dev/null | awk 'NR > 1 && $0 ~ / Up / { n++ } END { print n+0 }')"
  daemon_pid="$(pgrep -f "^${DANTE_VM_BIN} daemon$" | head -1 || true)"
  has_override=false
  if [ -n "${daemon_pid}" ] && tr '\0' '\n' <"/proc/${daemon_pid}/environ" 2>/dev/null | grep -q "^${DANTE_QEMU_ENV_VAR}=${qemu_binary}$"; then has_override=true; fi
  if [ "${has_override}" = true ]; then
    echo "vm daemon already runs with ${DANTE_QEMU_ENV_VAR}=${qemu_binary}"
    restarted=true
  elif [ "${running}" -eq 0 ]; then
    systemctl --user restart vm-daemon.service
    for attempt in $(seq 1 30); do
      daemon_pid="$(pgrep -f "^${DANTE_VM_BIN} daemon$" | head -1 || true)"
      [ -n "${daemon_pid}" ] && tr '\0' '\n' <"/proc/${daemon_pid}/environ" 2>/dev/null | grep -q "^${DANTE_QEMU_ENV_VAR}=" && break
      sleep 1
    done
    [ -n "${daemon_pid}" ] && tr '\0' '\n' <"/proc/${daemon_pid}/environ" 2>/dev/null | grep -q "^${DANTE_QEMU_ENV_VAR}=${qemu_binary}$" || {
      echo "POSTCONDITION FAILED: vm daemon restarted but its environment lacks ${DANTE_QEMU_ENV_VAR}=${qemu_binary}" >&2; exit 1; }
    echo "vm daemon restarted (no guests were running); ${DANTE_QEMU_ENV_VAR} is live"
    restarted=true
  else
    echo "note: ${running} guest(s) running; the vm daemon keeps the current QEMU until it is restarted (install-nico-vm-prereqs or recreate-nico-hosts)"
  fi
fi
echo "DANTE_QEMU_DAEMON_RESTARTED=${restarted}"
`

// hostQEMUScript: apt build deps, pinned tarball, verified digest, configure
// for the aarch64 system emulator with KVM, build, install, symlink, probe.
const hostQEMUScript = `
set -eu
sudo_cmd() {
  if [ -n "${SUDO_PASSWORD:-}" ]; then
    printf '%s\n' "${SUDO_PASSWORD}" | sudo -S -p '' -- "$@"
  else
    sudo -n -- "$@"
  fi
}
version="${DANTE_QEMU_VERSION}"
prefix="${DANTE_QEMU_PREFIX}"
link="${DANTE_QEMU_LINK}"
bin="${prefix}/bin/qemu-system-aarch64"
[ "$(uname -m)" = aarch64 ] || { echo "PRECONDITION FAILED: this build targets aarch64 hosts (uname -m = $(uname -m))" >&2; exit 1; }

installed="$("$bin" --version 2>/dev/null | sed -n 's/^QEMU emulator version \([0-9.]*\).*/\1/p' || true)"
if [ "$installed" = "$version" ]; then
  echo "QEMU $version already installed at $prefix"
  sudo_cmd ln -sfn "$prefix" "$link"
  sudo_cmd touch "$prefix/.dante-skipped"
else
  echo "== build dependencies (apt) =="
  sudo_cmd env DEBIAN_FRONTEND=noninteractive NEEDRESTART_SUSPEND=1 apt-get install -y -q \
    build-essential ninja-build meson python3 python3-venv pkg-config git \
    libglib2.0-dev libpixman-1-dev libslirp-dev libfdt-dev libcap-ng-dev libattr1-dev \
    libaio-dev liburing-dev libseccomp-dev libzstd-dev libnuma-dev libgnutls28-dev zlib1g-dev >/dev/null
  work="$(mktemp -d /tmp/dante-qemu-build.XXXXXX)"
  trap 'rm -rf "$work"' EXIT
  tarball="$work/qemu-${version}.tar.xz"
  echo "== download qemu-${version}.tar.xz =="
  curl -fsSL -o "$tarball" "https://download.qemu.org/qemu-${version}.tar.xz"
  actual="$(sha256sum "$tarball" | awk '{print $1}')"
  if [ "$actual" != "${DANTE_QEMU_SHA256}" ]; then
    echo "PRECONDITION FAILED: qemu-${version}.tar.xz SHA-256 $actual does not match the pinned ${DANTE_QEMU_SHA256}" >&2
    exit 1
  fi
  echo "tarball digest verified"
  tar -C "$work" -xJf "$tarball"
  cd "$work/qemu-${version}"
  jobs="${DANTE_QEMU_JOBS}"; [ "${jobs:-0}" -gt 0 ] 2>/dev/null || jobs="$(nproc)"
  echo "== configure (aarch64-softmmu, kvm) =="
  ./configure --prefix="$prefix" --target-list=aarch64-softmmu \
    --enable-kvm --enable-slirp --enable-fdt --enable-linux-aio --enable-linux-io-uring --enable-seccomp --enable-numa \
    --disable-docs --disable-gtk --disable-sdl --disable-vnc --disable-werror > "$work/configure.log" 2>&1 || {
      echo "POSTCONDITION FAILED: configure failed:" >&2; tail -40 "$work/configure.log" >&2; exit 1; }
  echo "== make -j${jobs} =="
  make -j"${jobs}" > "$work/make.log" 2>&1 || { echo "POSTCONDITION FAILED: make failed:" >&2; tail -40 "$work/make.log" >&2; exit 1; }
  sudo_cmd make install > "$work/install.log" 2>&1 || { echo "POSTCONDITION FAILED: make install failed:" >&2; tail -20 "$work/install.log" >&2; exit 1; }
  sudo_cmd ln -sfn "$prefix" "$link"
  sudo_cmd rm -f "$prefix/.dante-skipped"
fi

`

// hostQEMUProbeScript verifies the installed binary and reports markers.
const hostQEMUProbeScript = `
set -eu
bin="${DANTE_QEMU_PREFIX}/bin/qemu-system-aarch64"
[ -x "$bin" ] || { echo "POSTCONDITION FAILED: $bin missing" >&2; exit 1; }
"$bin" --version | head -1
# QEMU lists machine properties indented ("  virtualization=<bool> - ...").
"$bin" -machine virt,help 2>/dev/null | grep -qE '^[[:space:]]*virtualization=' || { echo "POSTCONDITION FAILED: $bin has no virtualization machine option" >&2; exit 1; }
"$bin" -accel help 2>/dev/null | grep -qx kvm || { echo "POSTCONDITION FAILED: $bin was built without KVM" >&2; exit 1; }
echo "machine virt supports virtualization=on; KVM accelerator built in"
echo "DANTE_QEMU_PATH=${bin}"
echo "DANTE_QEMU_INSTALLED_VERSION=$("$bin" --version | sed -n 's/^QEMU emulator version \([0-9.]*\).*/\1/p')"
echo "DANTE_QEMU_SKIPPED=$([ -f "${DANTE_QEMU_PREFIX}/.dante-skipped" ] && echo true || echo false)"
`
