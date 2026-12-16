// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package devlab

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab/deployscript"
	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab/types"
	"golang.org/x/crypto/ssh"
)

//go:embed assets/initialize_hardware.py
var initializeHardwareScript string

//go:embed assets/stratum_firmware.py
var stratumFirmwareScript string

//go:embed assets/chassis.py
var chassisScript string

//go:embed assets/chassis_power.py
var powerScript string

//go:embed assets/start_host_scout.py
var hostScoutScript string

//go:embed assets/host_tpm.py
var hostTPMScript string

//go:embed assets/host_boot.py
var hostBootScript string

//go:embed assets/bootstrap_workers.py
var bootstrapWorkersScript string

// BootstrapWorkers hands each stock provisioning service its DPF-generated BFB configuration.
func (c RouterClient) BootstrapWorkers(ctx context.Context, fleet, core, kubeconfig string, router types.Router, tenant types.TenantEndpoint, registry types.ChartRegistry) error {
	if c.DryRun {
		return nil
	}
	if !dnsLabel.MatchString(fleet) || !dnsLabel.MatchString(core) || !dnsLabel.MatchString(tenant.Namespace) || !dnsLabel.MatchString(tenant.Cluster) || !filepath.IsAbs(kubeconfig) {
		return fmt.Errorf("native worker bootstrap requires a selected cluster, fleet and tenant")
	}
	files := map[string]string{"bootstrap_workers.py": bootstrapWorkersScript}
	for _, name := range []string{"prepare_simulated_nodes.py", "join_guestless_workers.py", "guestless_worker_host.py", "native_dpu_bootstrap.py"} {
		data, err := os.ReadFile(filepath.Join("/opt/dsx/devlab", name))
		if err != nil {
			return fmt.Errorf("load packaged Devlab worker bootstrap: %w", err)
		}
		files[name] = string(data)
	}
	if c.ManagementKubeconfig != "" {
		kubeconfig = c.ManagementKubeconfig
	}
	plan, err := json.Marshal(map[string]any{"files": files, "core": core, "workers": router.Workers, "image": router.DPUOSImageFingerprint,
		"kubeconfig": kubeconfig, "tenant": map[string]string{"namespace": tenant.Namespace, "cluster": tenant.Cluster}, "registry": registry})
	if err != nil {
		return err
	}
	// Keep the asset bundle out of SSH argv. Incus project discovery reads the
	// fleet from sys.argv, as it does for chassis and Scout initialization.
	script := "import sys\nsys.argv = ['bootstrap', '" + fleet + "', '" + base64.StdEncoding.EncodeToString(plan) + "']\n" + withIncusProject(bootstrapWorkersScript)
	_, err = deployscript.Run(ctx, c.SSH, "DPU bootstrap", "sudo -n python3 - <<'DEVLAB_DPF'\n"+script+"\nDEVLAB_DPF\n", nil)
	return err
}

func (c RouterClient) StartHostScouts(ctx context.Context, fleet, fingerprint, pxe, caDigest string, hosts []types.ScoutBoot) error {
	if c.DryRun {
		return nil
	}
	if !dnsLabel.MatchString(fleet) {
		return fmt.Errorf("invalid Scout fleet")
	}
	cfg, err := json.Marshal(map[string]any{"image": fingerprint, "pxe": pxe, "ca": caDigest, "hosts": hosts})
	if err != nil {
		return err
	}
	cmd := fmt.Sprintf("sudo -n python3 - %s %s <<'DEVLAB_SCOUT'\n%s\nDEVLAB_SCOUT\n", fleet,
		base64.StdEncoding.EncodeToString(cfg), withIncusProject(hostScoutScript))
	_, err = deployscript.Run(ctx, c.SSH, "host Scout startup", cmd, nil)
	return err
}

// ValidateConnectX checks static host assignments before creating any site resources.
func ValidateConnectX(addresses map[string]string, reserved ...string) error {
	var network netip.Prefix
	seen := map[netip.Addr]bool{}
	for label, cidr := range addresses {
		p, err := netip.ParsePrefix(cidr)
		if err != nil || !p.Addr().Is4() || !p.Addr().IsGlobalUnicast() || p.Bits() > 30 || label == "" {
			return fmt.Errorf("invalid ConnectX IPv4 interface %s: %s", label, cidr)
		}
		ip := p.Addr()
		subnet := p.Masked()
		if seen[ip] || ip == subnet.Addr() || !subnet.Contains(ip.Next()) || (network.IsValid() && subnet != network) {
			return fmt.Errorf("ConnectX addresses must be unique usable hosts on one subnet: %s", cidr)
		}
		seen[ip], network = true, subnet
	}
	if network.IsValid() {
		for _, value := range reserved {
			if value == "" {
				continue
			}
			prefix, err := netip.ParsePrefix(value)
			if err != nil || network.Overlaps(prefix) {
				return fmt.Errorf("ConnectX subnet %s conflicts with site prefix %s", network, value)
			}
		}
	}
	return nil
}

func ValidateChassisKey(key string) error {
	_, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(key))
	if err != nil || len(options) != 0 || len(rest) != 0 || strings.ContainsAny(strings.TrimSpace(key), "\r\n") {
		return fmt.Errorf("host_ssh_public_key requires one plain OpenSSH public key")
	}
	return nil
}

func (c RouterClient) PrepareChassis(ctx context.Context, fleet string, router types.Router, pairs []types.Chassis, devices []types.RackDevice, dns, upstream, namespace, key string, factoryAccount, nvosAccount [2]string) (map[string]string, error) {
	if err := ValidateRouter(fleet, router); err != nil {
		return nil, err
	}
	if err := ValidateChassisKey(key); err != nil {
		return nil, err
	}
	pending := make(map[string]bool)
	for _, worker := range router.Workers {
		pending[worker] = true
	}
	expected := make(map[string]bool)
	for _, pair := range pairs {
		if !pending[pair.Worker] {
			return nil, fmt.Errorf("chassis %q has an unexpected worker %q", pair.Name, pair.Worker)
		}
		delete(pending, pair.Worker)
		bmcs := []types.BMC{pair.DPU}
		if !pair.Secondary {
			bmcs = append(bmcs, pair.Host)
		}
		for _, device := range bmcs {
			if expected[device.Address] {
				return nil, fmt.Errorf("duplicate chassis BMC address")
			}
			expected[device.Address] = true
		}
	}
	if len(expected) == 0 || len(pending) != 0 {
		return nil, fmt.Errorf("selected workers and equipment attachments differ")
	}
	for _, device := range devices {
		if expected[device.BMC.Address] {
			return nil, fmt.Errorf("duplicate rack BMC address %s", device.BMC.Address)
		}
		expected[device.BMC.Address] = true
	}
	var nativeBMC, nativeNVOS bool
	for _, pair := range pairs {
		nativeBMC = nativeBMC || pair.Host.LocalRedfish || pair.DPU.LocalRedfish || pair.Host.RustRedfish || pair.DPU.RustRedfish
	}
	for _, device := range devices {
		nativeBMC = nativeBMC || device.BMC.RustRedfish
		nativeNVOS = nativeNVOS || (device.Role == "nvlink-switch-tray" && device.BMC.RustRedfish)
	}
	env := map[string]string{}
	sudo := "sudo -n"
	if nativeBMC {
		if factoryAccount[0] == "" || factoryAccount[1] == "" || strings.ContainsAny(factoryAccount[0]+factoryAccount[1], "\r\n\x00") {
			return nil, fmt.Errorf("local BMC initialization requires a factory username and password")
		}
		env["DEVLAB_BMC_USER"], env["DEVLAB_BMC_PASSWORD"] = factoryAccount[0], factoryAccount[1]
		sudo = "sudo -n --preserve-env=DEVLAB_BMC_USER,DEVLAB_BMC_PASSWORD"
	}
	if nativeNVOS {
		if nvosAccount[0] == "" || nvosAccount[1] == "" || strings.ContainsAny(nvosAccount[0]+nvosAccount[1], "\r\n\x00") {
			return nil, fmt.Errorf("local NVOS initialization requires the site's expected NVOS account")
		}
		env["DEVLAB_NVOS_USER"], env["DEVLAB_NVOS_PASSWORD"] = nvosAccount[0], nvosAccount[1]
		sudo += ",DEVLAB_NVOS_USER,DEVLAB_NVOS_PASSWORD"
	}
	if c.DryRun {
		return nil, nil
	}
	cfg, err := json.Marshal(map[string]any{"pairs": pairs, "rack_devices": devices, "image_fingerprint": router.ImageFingerprint, "host_os_image": router.HostOSImageFingerprint, "dpu_os_image": router.DPUOSImageFingerprint, "public_key": strings.TrimSpace(key), "namespace": namespace, "management_kubeconfig": c.ManagementKubeconfig, "power_script": powerScript, "host_tpm_script": hostTPMScript, "host_boot_script": hostBootScript, "attest_host_scouts": c.AttestHostScouts, "initialize_from_equipment": c.InitializeFromEquipment, "dns": dns, "upstream": upstream})
	if err != nil {
		return nil, err
	}
	cmd := fmt.Sprintf("%s python3 - %s config <<'DEVLAB_CHASSIS_SCRIPT'\n%s\nDEVLAB_CHASSIS_SCRIPT\n", sudo, fleet, withIncusProject("DEVLAB_CONFIG = "+fmt.Sprintf("%q", base64.StdEncoding.EncodeToString(cfg))+"\n"+initializeHardwareScript+"\n"+stratumFirmwareScript+"\n"+chassisScript))
	out, err := deployscript.Run(ctx, c.SSH, "chassis preparation", cmd, env)
	if err != nil {
		return nil, err
	}
	for _, line := range bytes.Split(out, []byte("\n")) {
		data, ok := bytes.CutPrefix(line, []byte("DEVLAB_CHASSIS "))
		if !ok {
			continue
		}
		var routes map[string]string
		if err := json.Unmarshal(data, &routes); err != nil {
			return nil, err
		}
		used := map[string]bool{}
		for device, address := range routes {
			ip, err := netip.ParseAddr(address)
			if !expected[device] || err != nil || !ip.Is4() || !ip.IsPrivate() || used[address] {
				return nil, fmt.Errorf("invalid Incus BMC relay for %s", device)
			}
			used[address] = true
		}
		if len(routes) == len(expected) {
			return routes, nil
		}
	}
	return nil, fmt.Errorf("incomplete Incus BMC relay inventory")
}
