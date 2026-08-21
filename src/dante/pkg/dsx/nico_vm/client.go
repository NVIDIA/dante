// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package nico_vm owns dry-run-aware host preparation and VM-backed NICo
// managed-host lifecycle operations on an SSH-reachable Linux host.
package nico_vm

import (
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

var runtimePackages = []string{
	"qemu-system-x86", "qemu-system-arm", "qemu-efi-aarch64", "qemu-utils", "ipxe-qemu", "iproute2", "openssh-client",
	"acl", "util-linux", "wireguard-tools", "apparmor", "ovmf", "xorriso",
	"qemu-user-static", "gcc-aarch64-linux-gnu", "ca-certificates", "curl", "gpg", "jq", "kmod", "udev", "make", "patch",
	"golang-go", "just",
}

type Client struct {
	sshClient dante_ssh.Client
}

func NewClient(client dante_ssh.Client) Client { return Client{sshClient: client} }

func (c Client) run(script string) (string, error) {
	if err := dante_ssh.RequireClient(c.sshClient); err != nil {
		return "", err
	}
	output, err := dante_ssh.RunScriptStreaming(c.sshClient, remoteShellPrefix()+script)
	return string(output), err
}

func (c Client) runWithEnv(script string, env map[string]string) (string, error) {
	if err := dante_ssh.RequireClient(c.sshClient); err != nil {
		return "", err
	}
	output, err := dante_ssh.RunScriptStreamingWithEnv(c.sshClient, remoteShellPrefix()+script, env)
	return string(output), err
}

func (c Client) Install(req InstallRequest) (InstallResult, error) {
	workingDirectory, err := validateWorkingDirectory(req.WorkingDirectory)
	if err != nil {
		return InstallResult{}, err
	}
	if req.RuntimeUserID < 0 {
		return InstallResult{}, fmt.Errorf("runtime user ID must not be negative")
	}
	req.LocalVMBinaryPath = strings.TrimSpace(req.LocalVMBinaryPath)
	req.RemoteVMBinaryPath = strings.TrimSpace(req.RemoteVMBinaryPath)
	req.RemoteVMSourcePath = strings.TrimSpace(req.RemoteVMSourcePath)
	sources := 0
	for _, value := range []string{req.LocalVMBinaryPath, req.RemoteVMBinaryPath, req.RemoteVMSourcePath} {
		if strings.TrimSpace(value) != "" {
			sources++
		}
	}
	if sources > 1 {
		return InstallResult{}, fmt.Errorf("configure only one VM binary source")
	}
	if sources == 0 && dante_exec.DefaultExecMode != "dry-run" {
		return InstallResult{}, fmt.Errorf("a local VM binary, remote VM binary, or remote VM source path is required")
	}
	if req.RemoteVMBinaryPath != "" {
		req.RemoteVMBinaryPath, err = validateRemotePath("remote_vm_binary_path", req.RemoteVMBinaryPath)
		if err != nil {
			return InstallResult{}, err
		}
	}
	if req.RemoteVMSourcePath != "" {
		req.RemoteVMSourcePath, err = validateRemotePath("remote_vm_source_path", req.RemoteVMSourcePath)
		if err != nil {
			return InstallResult{}, err
		}
	}
	expectedSHA256 := strings.ToLower(strings.TrimSpace(req.VMBinarySHA256))
	if expectedSHA256 != "" {
		decoded, decodeErr := hex.DecodeString(expectedSHA256)
		if decodeErr != nil || len(decoded) != 32 {
			return InstallResult{}, fmt.Errorf("vm_binary_sha256 must be a 64-character SHA-256 digest")
		}
	}
	switch {
	case req.LocalVMBinaryPath != "":
		info, statErr := os.Stat(req.LocalVMBinaryPath)
		if statErr != nil {
			return InstallResult{}, fmt.Errorf("inspect local VM binary: %w", statErr)
		}
		if !info.Mode().IsRegular() {
			return InstallResult{}, fmt.Errorf("local_vm_binary_path must be a regular file")
		}
	case req.RemoteVMBinaryPath != "":
		if _, err := c.run(fmt.Sprintf("test -f %s && test -r %s\n", shellQuote(req.RemoteVMBinaryPath), shellQuote(req.RemoteVMBinaryPath))); err != nil {
			return InstallResult{}, fmt.Errorf("validate remote VM binary: %w", err)
		}
	case req.RemoteVMSourcePath != "":
		if _, err := c.run(fmt.Sprintf("test -f %s && test -f %s\n",
			shellQuote(path.Join(req.RemoteVMSourcePath, "go.mod")),
			shellQuote(path.Join(req.RemoteVMSourcePath, "cmd", "vm", "main.go")))); err != nil {
			return InstallResult{}, fmt.Errorf("validate remote VM source: %w", err)
		}
	}

	uidExpression := "$(id -u)"
	if req.RuntimeUserID > 0 {
		uidExpression = strconv.Itoa(req.RuntimeUserID)
	}
	packageList := shellJoin(runtimePackages)
	installScript := fmt.Sprintf(`
working_directory=%s
runtime_uid=%s
sudo_cmd() {
  if [ -n "${SUDO_PASSWORD:-}" ]; then
    printf '%%s\n' "${SUDO_PASSWORD}" | sudo -S -p '' -- "$@"
  else
    sudo -n -- "$@"
  fi
}
if [ "$(uname -s)" != Linux ] || [ "$(uname -m)" != x86_64 ]; then
  echo "NICo VM hosting requires Linux amd64" >&2
  exit 1
fi
[ "${runtime_uid}" -gt 0 ] || { echo "NICo VM runtime user must be non-root" >&2; exit 1; }
command -v apt-get >/dev/null || { echo "apt-get is required" >&2; exit 1; }
. /etc/os-release
case "${ID:-}" in ubuntu) ;; *) echo "NICo VM package installation requires Ubuntu" >&2; exit 1 ;; esac
sudo_cmd apt-get update
sudo_cmd env DEBIAN_FRONTEND=noninteractive apt-get install -y %s
key_file="$(mktemp)"
repository_file="$(mktemp)"
trap 'rm -f "${key_file}" "${repository_file}"' EXIT
curl -fsSL https://apt.releases.hashicorp.com/gpg | gpg --dearmor --yes --output "${key_file}"
sudo_cmd install -m 0644 "${key_file}" /usr/share/keyrings/dante-hashicorp-archive-keyring.gpg
codename="${UBUNTU_CODENAME:-${VERSION_CODENAME:-}}"
[ -n "${codename}" ] || { echo "Ubuntu codename is unavailable" >&2; exit 1; }
architecture="$(dpkg --print-architecture)"
repository="deb [arch=${architecture} signed-by=/usr/share/keyrings/dante-hashicorp-archive-keyring.gpg] https://apt.releases.hashicorp.com ${codename} main"
printf '%%s\n' "${repository}" >"${repository_file}"
sudo_cmd install -m 0644 "${repository_file}" /etc/apt/sources.list.d/dante-hashicorp.list
sudo_cmd apt-get update
sudo_cmd env DEBIAN_FRONTEND=noninteractive apt-get install -y packer
install -d -m 0755 "${working_directory}/bin" "${working_directory}/state" "${working_directory}/logs"
printf 'DANTE_NICO_VM_UID=%%s\n' "${runtime_uid}"
`, shellQuote(workingDirectory), uidExpression, packageList)
	output, err := c.runWithEnv(installScript, map[string]string{"SUDO_PASSWORD": req.SudoPassword})
	if err != nil {
		return InstallResult{}, fmt.Errorf("install NICo VM host packages: %w", err)
	}
	runtimeUID := markerInt(output, "DANTE_NICO_VM_UID")
	if runtimeUID == 0 {
		if req.RuntimeUserID > 0 {
			runtimeUID = req.RuntimeUserID
		} else {
			runtimeUID = 1000
		}
	}
	vmBinaryPath := path.Join(workingDirectory, "bin", "vm")
	if err := c.stageVMBinary(req, vmBinaryPath); err != nil {
		return InstallResult{}, err
	}
	binarySource := vmBinarySource(req)
	provenanceScript := fmt.Sprintf(`
vm_binary=%s
expected_sha256=%s
actual_sha256="$(sha256sum "${vm_binary}" | awk '{print $1}')"
if [ -n "${expected_sha256}" ] && [ "${actual_sha256}" != "${expected_sha256}" ]; then
  echo "workspace-local vm binary SHA-256 does not match vm_binary_sha256" >&2
  exit 1
fi
vm_version="$("${vm_binary}" version)"
printf 'DANTE_NICO_VM_SHA256=%%s\n' "${actual_sha256}"
printf 'DANTE_NICO_VM_VERSION=%%s\n' "${vm_version}"
`, shellQuote(vmBinaryPath), shellQuote(expectedSHA256))
	provenanceOutput, err := c.run(provenanceScript)
	if err != nil {
		return InstallResult{}, fmt.Errorf("record workspace-local VM binary provenance: %w", err)
	}
	binarySHA256 := markerValue(provenanceOutput, "DANTE_NICO_VM_SHA256")
	vmVersion := markerValue(provenanceOutput, "DANTE_NICO_VM_VERSION")
	if dante_exec.DefaultExecMode == "dry-run" {
		if binarySHA256 == "" {
			binarySHA256 = expectedSHA256
		}
		if binarySHA256 == "" {
			binarySHA256 = "dry-run"
		}
		vmVersion = "dry-run"
	}
	policyScript := fmt.Sprintf(`
vm_binary=%s
runtime_uid=%d
profile_name="dante-nico-vm-${runtime_uid}"
profile_path="/etc/apparmor.d/${profile_name}"
rule_path="/etc/udev/rules.d/70-dante-nico-vm-uaccess-${runtime_uid}.rules"
sudo_cmd() {
  if [ -n "${SUDO_PASSWORD:-}" ]; then
    printf '%%s\n' "${SUDO_PASSWORD}" | sudo -S -p '' -- "$@"
  else
    sudo -n -- "$@"
  fi
}
escaped_binary="$(printf '%%s' "${vm_binary}" | sed -e 's/[\\&|\"]/\\&/g')"
profile_file="$(mktemp)"
rule_file="$(mktemp)"
trap 'rm -f "${profile_file}" "${rule_file}"' EXIT
cat >"${profile_file}" <<EOF
abi <abi/4.0>,
include <tunables/global>

profile ${profile_name} "${escaped_binary}" flags=(unconfined) {
  userns,
}
EOF
cat >"${rule_file}" <<EOF
ACTION=="add|change", SUBSYSTEM=="misc", KERNEL=="kvm", TAG+="uaccess", RUN+="/usr/bin/setfacl -m u:${runtime_uid}:rw \$env{DEVNAME}"
ACTION=="add|change", SUBSYSTEM=="misc", KERNEL=="vhost-vsock", TAG+="uaccess", RUN+="/usr/bin/setfacl -m u:${runtime_uid}:rw \$env{DEVNAME}"
EOF
sudo_cmd install -m 0644 "${profile_file}" "${profile_path}"
sudo_cmd apparmor_parser -r "${profile_path}"
sudo_cmd install -m 0644 "${rule_file}" "${rule_path}"
sudo_cmd udevadm control --reload-rules
sudo_cmd modprobe vhost_vsock
for device in /dev/kvm /dev/vhost-vsock; do
  [ -e "${device}" ] || continue
  sudo_cmd setfacl -m "u:${runtime_uid}:rw" "${device}"
  device_path="$(udevadm info --query=path --name="${device}" 2>/dev/null || true)"
  if [ -n "${device_path}" ] && [ -e "/sys${device_path}" ]; then
    sudo_cmd udevadm trigger --action=change --settle "/sys${device_path}"
  fi
done
`, shellQuote(vmBinaryPath), runtimeUID)
	if _, err := c.runWithEnv(policyScript, map[string]string{"SUDO_PASSWORD": req.SudoPassword}); err != nil {
		return InstallResult{}, fmt.Errorf("configure NICo VM host policy: %w", err)
	}
	doctorScript := fmt.Sprintf(`
vm_binary=%s
doctor_output="$("${vm_binary}" doctor 2>&1)" || {
  status=$?
  printf '%%s\n' "${doctor_output}"
  exit "${status}"
}
printf '%%s\n' "${doctor_output}"
printf '%%s\n' "${doctor_output}" | awk '$1 == "packer" && $2 == "ok" { found=1 } END { exit found ? 0 : 1 }' || {
  echo "packer is required because deploy-nico-vms always builds the stack" >&2
  exit 1
}
test -r /usr/share/ovmf/OVMF.fd || { echo "/usr/share/ovmf/OVMF.fd is required" >&2; exit 1; }
test -r /usr/lib/ipxe/qemu/compat-256k-efi-virtio.rom || { echo "the compatible iPXE virtio ROM is required" >&2; exit 1; }
test -r /usr/share/qemu-efi-aarch64/QEMU_EFI.fd || { echo "/usr/share/qemu-efi-aarch64/QEMU_EFI.fd is required for ARM DPU targets" >&2; exit 1; }
test -r /usr/share/AAVMF/AAVMF_CODE.fd || { echo "/usr/share/AAVMF/AAVMF_CODE.fd is required for ARM DPU image builds" >&2; exit 1; }
test -r /usr/share/AAVMF/AAVMF_VARS.fd || { echo "/usr/share/AAVMF/AAVMF_VARS.fd is required for ARM DPU image builds" >&2; exit 1; }
for command in qemu-system-aarch64 aarch64-linux-gnu-gcc aarch64-linux-gnu-strip; do
  command -v "${command}" >/dev/null || { echo "${command} is required for ARM DPU builds" >&2; exit 1; }
done
`, shellQuote(vmBinaryPath))
	doctorOutput, err := c.run(doctorScript)
	if err != nil {
		log.DebugText("vm doctor failure", doctorOutput)
		return InstallResult{WorkingDirectory: workingDirectory, VMBinaryPath: vmBinaryPath, VMBinarySource: binarySource, VMBinarySHA256: binarySHA256, VMVersion: vmVersion, RuntimeUserID: runtimeUID, DoctorOutput: doctorOutput}, fmt.Errorf("validate NICo VM host with vm doctor: %w", err)
	}
	return InstallResult{WorkingDirectory: workingDirectory, VMBinaryPath: vmBinaryPath, VMBinarySource: binarySource, VMBinarySHA256: binarySHA256, VMVersion: vmVersion, RuntimeUserID: runtimeUID, DoctorOutput: doctorOutput, Ready: true}, nil
}

func (c Client) stageVMBinary(req InstallRequest, target string) error {
	switch {
	case strings.TrimSpace(req.LocalVMBinaryPath) != "":
		content, err := os.ReadFile(req.LocalVMBinaryPath)
		if err != nil {
			return fmt.Errorf("read local VM binary: %w", err)
		}
		inputScript := fmt.Sprintf("set -euo pipefail; target=%s; temporary=\"${target}.tmp.$$\"; trap 'rm -f \"${temporary}\"' EXIT; install -d -m 0755 \"$(dirname \"${target}\")\"; umask 022; dd of=\"${temporary}\" status=none; chmod 0755 \"${temporary}\"; mv -f \"${temporary}\" \"${target}\"", shellQuote(target))
		command := "bash -c " + shellQuote(inputScript)
		if _, err := dante_ssh.RunCommandStreamingInput(c.sshClient, command, content); err != nil {
			return fmt.Errorf("stage local VM binary: %w", err)
		}
	case strings.TrimSpace(req.RemoteVMBinaryPath) != "":
		script := fmt.Sprintf("install -m 0755 %s %s\n", shellQuote(path.Clean(req.RemoteVMBinaryPath)), shellQuote(target))
		if _, err := c.run(script); err != nil {
			return fmt.Errorf("stage remote VM binary: %w", err)
		}
	case strings.TrimSpace(req.RemoteVMSourcePath) != "":
		source := path.Clean(req.RemoteVMSourcePath)
		script := fmt.Sprintf("cd %s\ngo build -o %s ./cmd/vm\nchmod 0755 %s\n", shellQuote(source), shellQuote(target), shellQuote(target))
		if _, err := c.run(script); err != nil {
			return fmt.Errorf("build VM binary from remote source: %w", err)
		}
	default:
		if dante_exec.DefaultExecMode == "dry-run" {
			_, err := c.run("# VM binary would be staged from the configured release artifact\n")
			return err
		}
	}
	return nil
}

func (c Client) Deploy(req DeployRequest) (DeployResult, error) {
	workingDirectory, err := validateWorkingDirectory(req.WorkingDirectory)
	if err != nil {
		return DeployResult{}, err
	}
	for name, value := range map[string]string{
		"infra_controller_path": req.InfraControllerPath,
		"hardware_shim_path":    req.HardwareShimPath,
		"kubeconfig_path":       req.KubeconfigPath,
	} {
		if strings.TrimSpace(value) == "" {
			return DeployResult{}, fmt.Errorf("%s is required", name)
		}
	}
	assetDirectory, err := c.stageAssets(workingDirectory)
	if err != nil {
		return DeployResult{}, err
	}
	vmBinary := path.Join(workingDirectory, "bin", "vm")
	stateDirectory := path.Join(workingDirectory, "state")
	exampleDirectory := path.Join(assetDirectory, "examples", "nico-local")
	assetSHA256 := path.Base(assetDirectory)
	kubectlPath := req.KubectlPath
	if kubectlPath == "" {
		kubectlPath = "/snap/microk8s/current/kubectl"
	}
	env := map[string]string{
		"VM_BIN":                              vmBinary,
		"VM_STATE_DIR":                        stateDirectory,
		"KUBECTL_BIN":                         kubectlPath,
		"KUBECONFIG":                          req.KubeconfigPath,
		"NICO_HARDWARE_SHIM_SOURCE":           req.HardwareShimPath,
		"NICO_VM_PHASE_DIR":                   path.Join(stateDirectory, "dante-phases"),
		"NICO_VM_SNAPSHOT_DIR":                path.Join(stateDirectory, "dante-phases", "nico-attachment-snapshot"),
		"SUDO_PASSWORD":                       req.SudoPassword,
		"NICO_LOCAL_BMC_IMAGE":                req.BMCImage,
		"NICO_LOCAL_SKIP_BMC_BUILD":           strconv.FormatBool(strings.TrimSpace(req.BMCImage) != ""),
		"NICO_LOCAL_DPU_AGENT_IMAGE":          req.DPUAgentImage,
		"NICO_LOCAL_SKIP_DPU_AGENT_BUILD":     strconv.FormatBool(strings.TrimSpace(req.DPUAgentImage) != ""),
		"NICO_LOCAL_DHCP_SERVER_IMAGE":        req.DHCPServerImage,
		"NICO_LOCAL_SKIP_DHCP_SERVER_BUILD":   strconv.FormatBool(strings.TrimSpace(req.DHCPServerImage) != ""),
		"NICO_LOCAL_PXE_ARTIFACT_IMAGE":       req.PXEArtifactImage,
		"NICO_LOCAL_PXE_ARTIFACT_BUILD_IMAGE": req.PXEArtifactImage,
		"NICO_LOCAL_PXE_BUILDER_BASE_IMAGE":   req.PXEBuilderBaseImage,
		"NICO_LOCAL_PXE_ARTIFACT_BASE_IMAGE":  req.PXEArtifactBaseImage,
		"NICO_LOCAL_CORE_IMAGE":               req.CoreImage,
		"NICO_LOCAL_RUNTIME_IMAGE":            req.RuntimeImage,
	}
	deployScript := fmt.Sprintf(`
asset_root=%s
infra_source=%s
install -d -m 0755 "${NICO_VM_PHASE_DIR}"
test -x "${VM_BIN}" || { echo "workspace-local vm binary is unavailable: ${VM_BIN}" >&2; exit 1; }
[ "$(uname -s)" = Linux ] && [ "$(uname -m)" = x86_64 ] || { echo "NICo VM deployment requires Linux amd64 with KVM" >&2; exit 1; }
test -f "${infra_source}/go.mod" || { echo "infra-controller source is unavailable: ${infra_source}" >&2; exit 1; }
test -f "${NICO_HARDWARE_SHIM_SOURCE}/go.mod" || { echo "NICo hardware shim source is unavailable: ${NICO_HARDWARE_SHIM_SOURCE}" >&2; exit 1; }
test -x "${KUBECTL_BIN}" || { echo "kubectl is unavailable: ${KUBECTL_BIN}" >&2; exit 1; }
test -r "${KUBECONFIG}" || { echo "kubeconfig is unavailable: ${KUBECONFIG}" >&2; exit 1; }
for command in curl docker jq just make packer; do
  command -v "${command}" >/dev/null || { echo "required NICo VM deployment command is unavailable: ${command}" >&2; exit 1; }
done
docker info >/dev/null
docker buildx version >/dev/null
"${VM_BIN}" doctor
node_count="$("${KUBECTL_BIN}" --kubeconfig "${KUBECONFIG}" get nodes --no-headers | awk '$2 !~ /NotReady/ { count++ } END { print count+0 }')"
[ "${node_count}" -eq 1 ] || { echo "NICo VM Multus attachment currently requires one ready Kubernetes node" >&2; exit 1; }
"${asset_root}/examples/nico-local/run.sh" "${infra_source}"
touch "${NICO_VM_PHASE_DIR}/deploy-complete"
`, shellQuote(assetDirectory), shellQuote(path.Clean(req.InfraControllerPath)))
	if _, err := c.runWithEnv(deployScript, env); err != nil {
		return DeployResult{WorkingDirectory: workingDirectory, VMBinaryPath: vmBinary, StateDirectory: stateDirectory, AssetDirectory: assetDirectory, AssetSHA256: assetSHA256, StackPath: path.Join(exampleDirectory, "vm.yaml"), VMCount: 12}, fmt.Errorf("deploy NICo managed-host VMs: %w", err)
	}
	return DeployResult{WorkingDirectory: workingDirectory, VMBinaryPath: vmBinary, StateDirectory: stateDirectory, AssetDirectory: assetDirectory, AssetSHA256: assetSHA256, StackPath: path.Join(exampleDirectory, "vm.yaml"), VMCount: 12, MultusAttached: true}, nil
}

func (c Client) Destroy(req DestroyRequest) (DestroyResult, error) {
	workingDirectory, err := validateWorkingDirectory(req.WorkingDirectory)
	if err != nil {
		return DestroyResult{}, err
	}
	assetDirectory, err := c.stageAssets(workingDirectory)
	if err != nil {
		return DestroyResult{}, err
	}
	kubectlPath := req.KubectlPath
	if kubectlPath == "" {
		kubectlPath = "/snap/microk8s/current/kubectl"
	}
	env := map[string]string{
		"VM_BIN":               path.Join(workingDirectory, "bin", "vm"),
		"VM_STATE_DIR":         path.Join(workingDirectory, "state"),
		"KUBECTL_BIN":          kubectlPath,
		"KUBECONFIG":           req.KubeconfigPath,
		"NICO_VM_PHASE_DIR":    path.Join(workingDirectory, "state", "dante-phases"),
		"NICO_VM_SNAPSHOT_DIR": path.Join(workingDirectory, "state", "dante-phases", "nico-attachment-snapshot"),
		"SUDO_PASSWORD":        req.SudoPassword,
	}
	destroyScript := fmt.Sprintf(`
asset_root=%s
"${asset_root}/examples/nico-local/down.sh"
rm -f "${NICO_VM_PHASE_DIR}/deploy-complete"
`, shellQuote(assetDirectory))
	if _, err := c.runWithEnv(destroyScript, env); err != nil {
		return DestroyResult{WorkingDirectory: workingDirectory}, fmt.Errorf("destroy NICo managed-host VMs: %w", err)
	}
	return DestroyResult{WorkingDirectory: workingDirectory, StackRemoved: true, NetworksDetached: true, MultusRemoved: true}, nil
}

func (c Client) Uninstall(req UninstallRequest) (UninstallResult, error) {
	workingDirectory, err := validateWorkingDirectory(req.WorkingDirectory)
	if err != nil {
		return UninstallResult{}, err
	}
	if req.RuntimeUserID < 0 {
		return UninstallResult{}, fmt.Errorf("runtime user ID must not be negative")
	}
	uidExpression := "$(id -u)"
	if req.RuntimeUserID > 0 {
		uidExpression = strconv.Itoa(req.RuntimeUserID)
	}
	packages := append([]string{"packer"}, runtimePackages...)
	script := fmt.Sprintf(`
working_directory=%s
runtime_uid=%s
sudo_cmd() {
  if [ -n "${SUDO_PASSWORD:-}" ]; then
    printf '%%s\n' "${SUDO_PASSWORD}" | sudo -S -p '' -- "$@"
  else
    sudo -n -- "$@"
  fi
}
profile_path="/etc/apparmor.d/dante-nico-vm-${runtime_uid}"
rule_path="/etc/udev/rules.d/70-dante-nico-vm-uaccess-${runtime_uid}.rules"
if [ -f "${profile_path}" ]; then
  sudo_cmd apparmor_parser -R "${profile_path}" >/dev/null 2>&1 || true
  sudo_cmd rm -f -- "${profile_path}"
fi
sudo_cmd rm -f -- "${rule_path}"
sudo_cmd udevadm control --reload-rules >/dev/null 2>&1 || true
for device in /dev/kvm /dev/vhost-vsock; do
  [ -e "${device}" ] || continue
  sudo_cmd setfacl -x "u:${runtime_uid}" "${device}" >/dev/null 2>&1 || true
done
sudo_cmd env DEBIAN_FRONTEND=noninteractive apt-get remove -y %s
sudo_cmd rm -f -- /etc/apt/sources.list.d/dante-hashicorp.list /usr/share/keyrings/dante-hashicorp-archive-keyring.gpg
sudo_cmd rm -rf -- "${working_directory}"
`, shellQuote(workingDirectory), uidExpression, shellJoin(packages))
	if _, err := c.runWithEnv(script, map[string]string{"SUDO_PASSWORD": req.SudoPassword}); err != nil {
		return UninstallResult{WorkingDirectory: workingDirectory}, fmt.Errorf("uninstall NICo VM prerequisites: %w", err)
	}
	return UninstallResult{WorkingDirectory: workingDirectory, PackagesRemoved: true, WorkspaceRemoved: true}, nil
}

func (c Client) stageAssets(workingDirectory string) (string, error) {
	archive, digest, err := managedHostArchive()
	if err != nil {
		return "", fmt.Errorf("archive embedded NICo VM assets: %w", err)
	}
	target := path.Join(workingDirectory, "assets", digest)
	inputScript := fmt.Sprintf(`set -euo pipefail
target=%s
if [ -f "${target}/.complete" ]; then
  cat >/dev/null
  exit 0
fi
temporary="${target}.tmp.$$"
trap 'rm -rf -- "${temporary}"' EXIT
install -d -m 0755 "$(dirname "${target}")"
rm -rf -- "${temporary}"
install -d -m 0755 "${temporary}"
tar -xzf - -C "${temporary}"
touch "${temporary}/.complete"
rm -rf -- "${target}"
mv "${temporary}" "${target}"
`, shellQuote(target))
	command := "bash -c " + shellQuote(inputScript)
	if _, err := dante_ssh.RunCommandStreamingInput(c.sshClient, command, archive); err != nil {
		return "", fmt.Errorf("stage embedded NICo VM assets: %w", err)
	}
	return target, nil
}

func validateWorkingDirectory(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", fmt.Errorf("working_directory is required")
	}
	if strings.ContainsAny(value, "\x00\r\n") {
		return "", fmt.Errorf("working_directory contains unsupported control characters")
	}
	cleaned := path.Clean(value)
	if !path.IsAbs(cleaned) {
		return "", fmt.Errorf("working_directory must be an absolute remote path")
	}
	components := strings.Split(strings.TrimPrefix(cleaned, "/"), "/")
	if len(components) < 3 || cleaned == "/" || cleaned == "/home" || cleaned == "/root" || cleaned == "/opt" || cleaned == "/var" {
		return "", fmt.Errorf("working_directory is too broad for lifecycle cleanup: %s", cleaned)
	}
	return cleaned, nil
}

func validateRemotePath(name, value string) (string, error) {
	if strings.ContainsAny(value, "\x00\r\n") {
		return "", fmt.Errorf("%s contains unsupported control characters", name)
	}
	cleaned := path.Clean(value)
	if !path.IsAbs(cleaned) {
		return "", fmt.Errorf("%s must be an absolute remote path", name)
	}
	return cleaned, nil
}

func markerInt(output, name string) int {
	value, _ := strconv.Atoi(markerValue(output, name))
	return value
}

func markerValue(output, name string) string {
	prefix := name + "="
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(line, prefix))
		}
	}
	return ""
}

func vmBinarySource(req InstallRequest) string {
	switch {
	case strings.TrimSpace(req.LocalVMBinaryPath) != "":
		return "local-binary"
	case strings.TrimSpace(req.RemoteVMBinaryPath) != "":
		return "remote-binary"
	case strings.TrimSpace(req.RemoteVMSourcePath) != "":
		return "remote-source-build"
	default:
		return "dry-run-unconfigured"
	}
}

func shellJoin(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, value := range values {
		quoted = append(quoted, shellQuote(value))
	}
	return strings.Join(quoted, " ")
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
}

func remoteShellPrefix() string {
	return "set -euo pipefail\nexport PATH=\"${HOME}/.local/bin:${HOME}/bin:/usr/local/bin:/snap/bin:${PATH}\"\n"
}
