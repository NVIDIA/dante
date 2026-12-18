// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestVMProjectConfigMatchesSourceCapabilities(t *testing.T) {
	site := readAsset(t, "assets/dsx-site.sh")
	_, body, found := strings.Cut(site, "vm_project_config() {")
	body, _, end := strings.Cut(body, "\n}")
	if !found || !end {
		t.Fatal("vm_project_config not found")
	}
	const upload = `yaml:"max-upload-mib,omitempty"`
	const timeout = `case "virtual-media-import":`
	for _, fields := range []string{"", upload, timeout, upload + "\n" + timeout} {
		dir := t.TempDir()
		config := filepath.Join(dir, "internal", "projectconfig")
		if err := os.MkdirAll(config, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(config, "config.go"), []byte(fields), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("bash", "-ec", "vm_project_config() {"+body+"\n}\nvm_project_config")
		cmd.Env = append(os.Environ(), "SOURCE="+dir)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("vm_project_config: %v\n%s", err, out)
		}
		want := "ssh:\n  strict-host-key-checking: true\ntimeouts:\n  database-lock: 120s\n"
		if fields == upload+"\n"+timeout {
			want += "  virtual-media-import: 15m\nvirtual-media:\n  max-upload-mib: 8192\n"
		}
		if string(out) != want {
			t.Errorf("vmctl fields %q: got %q, want %q", fields, out, want)
		}
	}
}

func readAsset(t *testing.T, name string) string {
	t.Helper()
	content, err := assets.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func readonlyValue(t *testing.T, content, file, name, pattern string) string {
	t.Helper()
	match := regexp.MustCompile(`(?m)^readonly ` + name + `=(` + pattern + `)$`).FindStringSubmatch(content)
	if match == nil {
		t.Fatalf("%s has no readonly %s", file, name)
	}
	return match[1]
}

// UPSTREAM.md records the vmctl and vmctl-library pins of dsx-site.sh, the VM source archive digest and the native
// QEMU build of the lock. The lock has a reference digest for each native-device input; a deploy refuses a lock
// without one.
func TestVMSourcePinsAgree(t *testing.T) {
	site := readAsset(t, "assets/dsx-site.sh")
	upstream := readAsset(t, "assets/site/UPSTREAM.md")
	vmctl := readonlyValue(t, site, "dsx-site.sh", "VMCTL_PIN", "[0-9a-f]{40}")
	library := readonlyValue(t, site, "dsx-site.sh", "VMCTL_LIBRARY_PIN", "[0-9a-f]{40}")
	var lock struct {
		Schema     string `json:"schema"`
		NativeQemu struct {
			BuildID string `json:"buildId"`
			SHA256  string `json:"sha256"`
		} `json:"nativeQemu"`
		Mlx5OptionRom struct {
			SHA256 string `json:"sha256"`
		} `json:"mlx5OptionRom"`
		RshimLoader struct {
			SHA256 string `json:"sha256"`
		} `json:"rshimLoader"`
	}
	if err := json.Unmarshal([]byte(readAsset(t, "assets/site/native-devices-arm64.lock.json")), &lock); err != nil {
		t.Fatal(err)
	}
	if lock.Schema != "dsx-site-native-devices/v2" {
		t.Errorf("the native-device lock has schema %q", lock.Schema)
	}
	digest := regexp.MustCompile(`^[0-9a-f]{64}$`)
	if !digest.MatchString(lock.NativeQemu.BuildID) {
		t.Fatalf("native QEMU build ID %q is not a SHA-256", lock.NativeQemu.BuildID)
	}
	for name, value := range map[string]string{"nativeQemu.sha256": lock.NativeQemu.SHA256,
		"mlx5OptionRom.sha256": lock.Mlx5OptionRom.SHA256, "rshimLoader.sha256": lock.RshimLoader.SHA256} {
		if !digest.MatchString(value) {
			t.Errorf("the native-device lock's %s is %q, not a SHA-256", name, value)
		}
	}
	source := readonlyValue(t, site, "dsx-site.sh", "VM_SOURCE_SHA256", "[0-9a-f]{64}")
	for _, want := range []string{vmctl, library, source, lock.NativeQemu.BuildID} {
		if !strings.Contains(upstream, "`"+want+"`") {
			t.Errorf("UPSTREAM.md does not record %s", want)
		}
	}
}

func readStack(t *testing.T) map[string]map[string]any {
	t.Helper()
	var stack struct {
		VMs map[string]map[string]any `yaml:"vms"`
	}
	if err := yaml.Unmarshal([]byte(readAsset(t, "assets/site/stack-arm64.yaml")), &stack); err != nil {
		t.Fatal(err)
	}
	if len(stack.VMs) == 0 {
		t.Fatal("stack-arm64.yaml has no vms")
	}
	return stack.VMs
}

// vmctl #318 removed max_nic_slots: the pinned vmctl rejects a stack that sets it.
func TestStackUsesNoRemovedVMFields(t *testing.T) {
	for name, vm := range readStack(t) {
		if _, ok := vm["max_nic_slots"]; ok {
			t.Errorf("%s sets max_nic_slots, which vmctl removed", name)
		}
	}
}

// The five host BMCs force a GracefulRestart that their host ignores (a host at its UEFI shell) after 4 minutes, below
// the vm daemon's 5-minute graceful shutdown timeout, so the restart is forced while it still runs. No other guest
// sets it, so the DPU BMCs leave GracefulRestart unchanged.
func TestHostBMCsForceAStalledGracefulRestart(t *testing.T) {
	hosts := map[string]bool{"csc-host-bmc": true, "dhs-host-bmc": true, "dh-host-bmc": true, "dh2-host-bmc": true,
		"dh3-host-bmc": true}
	found := 0
	for name, vm := range readStack(t) {
		var spec struct {
			Env map[string]struct {
				Value string `yaml:"value"`
			} `yaml:"env"`
		}
		encoded, err := yaml.Marshal(vm)
		if err != nil {
			t.Fatal(err)
		}
		if err := yaml.Unmarshal(encoded, &spec); err != nil {
			t.Fatal(err)
		}
		force, set := spec.Env["VM_BMC_GRACEFUL_RESTART_FORCE_AFTER"]
		switch {
		case hosts[name] || spec.Env["BMC_MACHINE_ROLE"].Value == "host":
			found++
			if !hosts[name] || spec.Env["BMC_MACHINE_ROLE"].Value != "host" || force.Value != "4m" {
				t.Errorf("%s: VM_BMC_GRACEFUL_RESTART_FORCE_AFTER = %q, want 4m on a host BMC", name, force.Value)
			}
		case set:
			t.Errorf("%s is not a host BMC but sets VM_BMC_GRACEFUL_RESTART_FORCE_AFTER", name)
		}
	}
	if found != len(hosts) {
		t.Errorf("found %d host BMCs, want the %d named ones", found, len(hosts))
	}
}

// Only csc-host's BMC fetches its virtual media again when it starts the host: the CSC reimage checks the ISO
// server's log for a read of its image after its reset. The other BMCs keep bmc-mock's default.
func TestOnlyTheCSCHostBMCFetchesVirtualMediaAgainOnStart(t *testing.T) {
	for name, vm := range readStack(t) {
		var spec struct {
			Env map[string]struct {
				Value string `yaml:"value"`
			} `yaml:"env"`
		}
		encoded, err := yaml.Marshal(vm)
		if err != nil {
			t.Fatal(err)
		}
		if err := yaml.Unmarshal(encoded, &spec); err != nil {
			t.Fatal(err)
		}
		reinsert, set := spec.Env["BMC_VIRTUAL_MEDIA_REINSERT_ON_START"]
		switch {
		case name == "csc-host-bmc" && reinsert.Value != "true":
			t.Errorf("%s: BMC_VIRTUAL_MEDIA_REINSERT_ON_START = %q, want true", name, reinsert.Value)
		case name != "csc-host-bmc" && set:
			t.Errorf("%s sets BMC_VIRTUAL_MEDIA_REINSERT_ON_START; only csc-host-bmc should", name)
		}
	}
}

// csc-host has NVMe disks like a production CSC: its root disk and its data volume both attach through vmctl's nvme
// controller, so a reimage writes the OS to the root disk, /dev/nvme0n1.
func TestCSCHostDisksAreNVMe(t *testing.T) {
	var spec struct {
		Volumes map[string]struct {
			Source     string `yaml:"source"`
			Controller string `yaml:"controller"`
		} `yaml:"volumes"`
	}
	encoded, err := yaml.Marshal(readStack(t)["csc-host"])
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(encoded, &spec); err != nil {
		t.Fatalf("csc-host's volumes are not a vmctl attachment mapping: %v", err)
	}
	if root := spec.Volumes["default"]; root.Controller != "nvme" || root.Source != "" {
		t.Errorf("csc-host's root disk: %+v, want controller nvme", root)
	}
	var data []string
	for name, volume := range spec.Volumes {
		if name == "default" {
			continue
		}
		data = append(data, name)
		if volume.Source != "csc-host-data" || volume.Controller != "nvme" {
			t.Errorf("csc-host volume %s: %+v, want csc-host-data on controller nvme", name, volume)
		}
	}
	if len(data) != 1 {
		t.Errorf("csc-host attaches volumes %v, want only csc-host-data", data)
	}
}

// The DSXOS installer images the smallest disk by default, so csc-host's data volume must stay larger than the root
// disk that grow-dsx-csc-root.sh sizes; otherwise a reimage overwrites the data disk and leaves the old root behind.
// This checks the default size; grow-dsx-csc-root.sh refuses a DSX_CSC_ROOT_GIB that is not smaller than the data disk
// (TestGrowCSCRootRefusesARootAsLargeAsTheDataDisk).
func TestCSCHostDataDiskIsLargerThanRoot(t *testing.T) {
	var stack struct {
		Volumes map[string]struct {
			Size string `yaml:"size"`
		} `yaml:"volumes"`
	}
	if err := yaml.Unmarshal([]byte(readAsset(t, "assets/site/stack-arm64.yaml")), &stack); err != nil {
		t.Fatal(err)
	}
	size := regexp.MustCompile(`^([0-9]+)GiB$`).FindStringSubmatch(stack.Volumes["csc-host-data"].Size)
	if size == nil {
		t.Fatalf("csc-host-data size %q, want <n>GiB", stack.Volumes["csc-host-data"].Size)
	}
	root := regexp.MustCompile(`DSX_CSC_ROOT_GIB:-([0-9]+)`).FindStringSubmatch(readAsset(t, "assets/site/grow-dsx-csc-root.sh"))
	if root == nil {
		t.Fatal("grow-dsx-csc-root.sh does not set a default DSX_CSC_ROOT_GIB")
	}
	data, _ := strconv.Atoi(size[1])
	rootGiB, _ := strconv.Atoi(root[1])
	if data <= rootGiB {
		t.Errorf("csc-host-data is %d GiB, want more than the %d GiB root disk", data, rootGiB)
	}
}
