// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"bytes"
	"fmt"
	"path"
	"strconv"
	"strings"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	"gopkg.in/yaml.v3"
)

// standaloneBMCPort is the Redfish port of a hardware-only BMC. An external
// controller reaches it the way it reaches a physical BMC.
const standaloneBMCPort = 443

// HardwareDeployRequest starts the nico-local emulated hardware (hosts, DPUs,
// their BMCs and networks) for an external controller. No NICo software is
// built, no infra-controller checkout or Kubernetes cluster is needed, and
// nothing is attached to NICo.
type HardwareDeployRequest struct {
	ImageRegistry       cachetypes.Config
	WorkingDirectory    string
	BMC                 BMCSourceConfig
	BMCImage            string
	BMCSourceRepository string
	BMCSourceRevision   string
	Machines            int
	// SudoPassword feeds sudo -S for the host network export and
	// unexport; empty uses sudo -n.
	SudoPassword string
	// ExportNetworks exports the lab networks to host bridges after the
	// stack starts, for a controller that runs on the host.
	ExportNetworks bool
	// NestedVirtualization starts ARM64 managed hosts with the virtual EL2
	// exposed (machine virt,virtualization=on) so their guests can run KVM.
	NestedVirtualization bool
}

// renderHardwareStackManifest renders the full managed-host stack with every
// DPU and host left for an external controller to provision (no direct
// injection) and every BMC configured as a standalone BMC: Redfish on 443
// with authentication and its own self-signed certificate.
func renderHardwareStackManifest(machineCount int, exampleDirectory, hostArchitecture string, nestedVirtualization bool) ([]byte, error) {
	rendered, err := renderStackManifest(machineCount, 0, exampleDirectory, hostArchitecture, nestedVirtualization)
	if err != nil {
		return nil, err
	}
	var manifest stackManifest
	if err := yaml.Unmarshal(rendered, &manifest); err != nil {
		return nil, fmt.Errorf("parse rendered NICo VM manifest: %w", err)
	}
	for name, value := range manifest.VMs {
		if !strings.Contains(name, "-bmc-") {
			continue
		}
		vm, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("rendered NICo VM %s is not an object", name)
		}
		for key, setting := range map[string]string{
			"BMC_PORT":            strconv.Itoa(standaloneBMCPort),
			"BMC_REDFISH_AUTH":    "true",
			"BMC_TLS_CERTIFICATE": "self-signed",
			"BMC_TLS_SERVER_NAME": name,
		} {
			if err := putEnvironmentValue(vm, key, setting); err != nil {
				return nil, fmt.Errorf("configure %s: %w", name, err)
			}
		}
	}
	var output bytes.Buffer
	output.WriteString("# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.\n# SPDX-License-Identifier: Apache-2.0\n\n")
	encoded, err := yaml.Marshal(manifest)
	if err != nil {
		return nil, fmt.Errorf("render hardware-only NICo VM manifest: %w", err)
	}
	output.Write(encoded)
	return output.Bytes(), nil
}

// putEnvironmentValue sets a literal VM environment value, adding the entry
// when the embedded manifest does not declare it.
func putEnvironmentValue(vm map[string]any, name, value string) error {
	environment, ok := vm["env"].(map[string]any)
	if !ok {
		if _, present := vm["env"]; present {
			return fmt.Errorf("env is not an object")
		}
		environment = map[string]any{}
		vm["env"] = environment
	}
	environment[name] = map[string]any{"value": value}
	return nil
}

// DeployHardware starts the hardware-only lab. It reuses Deploy's staging
// (assets, DPU simulation tools, vm binary) and runs nico-local in
// hardware-only mode, which builds only NICo-free images.
func (c Client) DeployHardware(req HardwareDeployRequest) (DeployResult, error) {
	if strings.TrimSpace(req.BMCImage) != "" && req.BMC != (BMCSourceConfig{}) {
		return DeployResult{}, fmt.Errorf("bmc source overrides cannot be combined with bmc_image, which skips the source build")
	}
	if req.BMC.Repository == "" && req.BMC.SourcePath == "" {
		req.BMC.Repository = req.BMCSourceRepository
	}
	if req.BMC.Revision == "" {
		req.BMC.Revision = req.BMCSourceRevision
	}
	if err := ValidateBMCSource(req.BMC); err != nil {
		return DeployResult{}, err
	}
	workingDirectory, err := validateWorkingDirectory(req.WorkingDirectory)
	if err != nil {
		return DeployResult{}, err
	}
	if req.Machines == 0 {
		req.Machines = defaultMachineCount
	}
	if err := validateMachinePartition(req.Machines, 0); err != nil {
		return DeployResult{}, err
	}
	req.BMCImage = strings.TrimSpace(req.BMCImage)
	if err := c.authenticateImageRegistry(req.ImageRegistry); err != nil {
		return DeployResult{}, err
	}
	assetDirectory, err := c.stageAssets(workingDirectory)
	if err != nil {
		return DeployResult{}, err
	}
	hostArchitecture, err := c.targetArchitecture()
	if err != nil {
		return DeployResult{}, err
	}
	if req.NestedVirtualization && hostArchitecture == "arm64" {
		if _, err := c.runWithEnv(nestedVirtualizationPreflightScript, map[string]string{
			"VM_BIN":                     path.Join(workingDirectory, "bin", "vm"),
			"NICO_LOCAL_NESTED_FIRMWARE": nestedVirtualizationFirmware,
		}); err != nil {
			return DeployResult{}, fmt.Errorf("nested virtualization preflight: %w", err)
		}
	}
	manifest, err := renderHardwareStackManifest(req.Machines, path.Join(assetDirectory, "examples", "nico-local"), hostArchitecture, req.NestedVirtualization)
	if err != nil {
		return DeployResult{}, err
	}
	stackPath, err := c.stageStackManifest(workingDirectory, "vm.yaml", manifest)
	if err != nil {
		return DeployResult{}, err
	}
	toolDirectory, toolSHA256, err := c.stageDPUSimulationTools(workingDirectory)
	if err != nil {
		return DeployResult{}, err
	}
	vmBinary := path.Join(workingDirectory, "bin", "vm")
	stateDirectory := path.Join(workingDirectory, "state")
	assetSHA256 := path.Base(assetDirectory)
	env := hardwareDeployEnvironment(req, workingDirectory, assetDirectory, toolDirectory, stackPath)
	cacheConfig, err := bmcSourceCacheConfig(req.ImageRegistry, req.BMC.Repository, req.BMC.Revision)
	if err != nil {
		return DeployResult{}, err
	}
	cacheScript, err := c.stageImageCache(assetDirectory, cacheConfig, "")
	if err != nil {
		return DeployResult{}, err
	}
	env["DANTE_NICO_IMAGE_CACHE_SCRIPT"] = cacheScript
	artifactEnvironment, err := VMArtifactCacheEnvironment(req.ImageRegistry)
	if err != nil {
		return DeployResult{}, err
	}
	for key, value := range artifactEnvironment {
		env[key] = value
	}
	result := DeployResult{
		WorkingDirectory: workingDirectory, VMBinaryPath: vmBinary, StateDirectory: stateDirectory,
		AssetDirectory: assetDirectory, AssetSHA256: assetSHA256, ToolDirectory: toolDirectory,
		ToolSHA256: toolSHA256, StackPath: stackPath, VMCount: 4 * req.Machines,
		MachineCount: req.Machines, ManagedHosts: ManagedHostTopologyForCount(req.Machines, 0),
	}
	if _, err := c.runWithEnv(deployHardwareRemoteScript(assetDirectory, workingDirectory), env); err != nil {
		return result, fmt.Errorf("deploy hardware-only NICo VMs: %w", err)
	}
	return result, nil
}

// hardwareDeployEnvironment is the nico-local run.sh environment for
// hardware-only mode. req must already carry the resolved BMC source and
// machine count.
func hardwareDeployEnvironment(req HardwareDeployRequest, workingDirectory, assetDirectory, toolDirectory, stackPath string) map[string]string {
	stateDirectory := path.Join(workingDirectory, "state")
	return map[string]string{
		"VM_BIN":                        path.Join(workingDirectory, "bin", "vm"),
		"VM_STATE_DIR":                  stateDirectory,
		"NICO_LOCAL_MODE":               "hardware-only",
		"NICO_VM_ASSET_SHA256":          path.Base(assetDirectory),
		"NICO_BMC_VIRSH_BINARY":         path.Join(toolDirectory, "linux-amd64", "vm-bmc-virsh"),
		"NICO_VM_PHASE_DIR":             path.Join(stateDirectory, "dante-phases"),
		"NICO_LOCAL_BMC_IMAGE":          req.BMCImage,
		"NICO_BMC_SOURCE_PATH":          req.BMC.SourcePath,
		"NICO_BMC_SOURCE_REPOSITORY":    req.BMC.Repository,
		"NICO_BMC_SOURCE_REVISION":      req.BMC.Revision,
		"NICO_LOCAL_SKIP_BMC_BUILD":     strconv.FormatBool(req.BMCImage != ""),
		"NICO_LOCAL_MACHINE_COUNT":      strconv.Itoa(req.Machines),
		"NICO_LOCAL_FORCE_INJECT":       "0",
		"NICO_LOCAL_VM_MANIFEST":        stackPath,
		"SUDO_PASSWORD":                 req.SudoPassword,
		"NICO_HARDWARE_EXPORT_NETWORKS": strconv.FormatBool(req.ExportNetworks),
	}
}

// deployHardwareRemoteScript checks only what hardware-only mode uses: the vm
// daemon, Packer for the hardware images and, when DANTE builds the BMC
// simulator image, Docker and the local registry it publishes to.
func deployHardwareRemoteScript(assetDirectory, workingDirectory string) string {
	return fmt.Sprintf(`
asset_root=%s
install -d -m 0755 "${NICO_VM_PHASE_DIR}"
test -x "${VM_BIN}" || { echo "workspace-local vm binary is unavailable: ${VM_BIN}" >&2; exit 1; }
[ "$(uname -s)" = Linux ] || { echo "NICo VM deployment requires Linux" >&2; exit 1; }
case "$(uname -m)" in
  x86_64|amd64)
    export PKR_VAR_nico_local_x86_accelerator=kvm
    export PKR_VAR_nico_local_arm_accelerator=tcg
    ;;
  aarch64|arm64)
    export PKR_VAR_nico_local_x86_accelerator=tcg
    export PKR_VAR_nico_local_arm_accelerator=kvm
    ;;
  *) echo "NICo VM deployment requires Linux amd64 or arm64" >&2; exit 1 ;;
esac
for command in packer python3 tar; do
  command -v "${command}" >/dev/null || { echo "required NICo VM deployment command is unavailable: ${command}" >&2; exit 1; }
done
if [ "${NICO_LOCAL_SKIP_BMC_BUILD}" != true ]; then
  for command in curl docker git patch; do
    command -v "${command}" >/dev/null || { echo "required BMC simulator build command is unavailable: ${command}" >&2; exit 1; }
  done
  docker info >/dev/null
  docker buildx version >/dev/null
  curl -fsS --connect-timeout 5 http://127.0.0.1:5000/v2/ >/dev/null || {
    echo "a Docker registry is required on 127.0.0.1:5000 to build the BMC simulator image; set bmc_image to use a published one" >&2
    exit 1
  }
fi
%s
"${VM_BIN}" doctor
"${asset_root}/examples/nico-local/run.sh"
`, shellQuote(assetDirectory), validateVMDaemonReadyRemoteScript(path.Join(workingDirectory, "bin", "vm"), path.Join(workingDirectory, "state")))
}
