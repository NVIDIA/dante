// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/nvidia/dante/src/dante/pkg/dsx/dsx_os_sim/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
)

func TestStockDPUBMCValidate(t *testing.T) {
	no, yes := false, true
	valid := []types.StockDPUBMC{
		{},
		{LargeWrites: &no},
		{Units: []string{"dh3"}, FirmwareFile: "/srv/bf3-bmc-fw.fwpkg", DPUNVMeDisk: &yes},
		{Units: []string{"dh3"}, FirmwareFile: "/srv/bf3-bmc-fw.fwpkg", BoardPower: &yes},
		{FirmwareURL: "http://example.com/ignored-without-a-unit"},
		{Units: []string{"dh3"}, FirmwareFile: "/srv/bf3-bmc-fw.fwpkg"},
		{Units: []string{"dh3", "dhs", "dh", "dh2"}, FirmwareURL: "https://mirror.example.com/bf3-bmc-fw.fwpkg",
			FirmwareSHA256: types.StockDPUBMCFirmwareSHA256},
	}
	for _, setting := range valid {
		if err := (types.Site{StockDPUBMC: setting}).Validate(); err != nil {
			t.Errorf("%+v: %v", setting, err)
		}
	}
	invalid := map[string]types.StockDPUBMC{
		"is not a DPF unit":  {Units: []string{"csc"}, FirmwareFile: "/srv/fw"},
		`"" is not a DPF`:    {Units: []string{""}, FirmwareFile: "/srv/fw"},
		"is named twice":     {Units: []string{"dh", "dh"}, FirmwareFile: "/srv/fw"},
		"needs stock_dpu":    {Units: []string{"dh3"}},
		"is not an https":    {Units: []string{"dh3"}, FirmwareURL: "http://mirror.example.com/fw"},
		"64 lowercase hexad": {Units: []string{"dh3"}, FirmwareFile: "/srv/fw", FirmwareSHA256: "B6F4"},
	}
	for want, setting := range invalid {
		err := (types.Site{StockDPUBMC: setting}).Validate()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: error %v, want one with %q", setting, err, want)
		}
	}
	if _, err := NewClient(nil, types.Site{StockDPUBMC: types.StockDPUBMC{Units: []string{"dh9"}}}).Stage(); err == nil ||
		!strings.Contains(err.Error(), "stock_dpu_bmc.units") {
		t.Fatalf("Stage accepted an unknown stock DPU BMC unit: %v", err)
	}
}

func TestStockDPUBMCFirmwarePinMatchesTheBuild(t *testing.T) {
	// The site's default firmware digest is the package DANTE's stock DPU BMC build accepts.
	files, err := nico_vm.StockDPUBMCAssets()
	if err != nil {
		t.Fatal(err)
	}
	want := `PACKAGE_SHA = "` + types.StockDPUBMCFirmwareSHA256 + `"`
	if !strings.Contains(string(files["stock_dpu_bmc.py"]), want) {
		t.Fatalf("stock_dpu_bmc.py lacks %s", want)
	}
}

func TestEnvPassesStockDPUBMCOnlyWhenAUnitIsNamed(t *testing.T) {
	// Without a unit the scripts see the environment they saw before the setting existed.
	off := NewClient(nil, types.Site{StockDPUBMC: types.StockDPUBMC{FirmwareURL: "https://mirror.example.com/fw"}})
	for name := range off.env("digest") {
		if strings.HasPrefix(name, "DSX_SITE_STOCK_DPU_BMC_") {
			t.Errorf("%s is set without a stock DPU BMC unit", name)
		}
	}
	for _, name := range off.inputNames() {
		if name == stockDPUBMCFirmwareInput {
			t.Errorf("%s is staged without a stock DPU BMC unit", name)
		}
	}

	no := false
	byURL := NewClient(nil, types.Site{WorkDir: "/var/lib/dsx-site", StockDPUBMC: types.StockDPUBMC{
		Units: []string{"dh3", "dhs"}, LargeWrites: &no, FirmwareURL: "https://mirror.example.com/fw"}}).env("digest")
	for name, want := range map[string]string{
		"DSX_SITE_STOCK_DPU_BMC_UNITS":           "dh3 dhs",
		"DSX_SITE_STOCK_DPU_BMC_LARGE_WRITES":    "false",
		"DSX_SITE_STOCK_DPU_BMC_FIRMWARE_SHA256": types.StockDPUBMCFirmwareSHA256,
		"DSX_SITE_STOCK_DPU_BMC_FIRMWARE_URL":    "https://mirror.example.com/fw",
	} {
		if byURL[name] != want {
			t.Errorf("%s = %q, want %q", name, byURL[name], want)
		}
	}
	if _, set := byURL["DSX_SITE_STOCK_DPU_BMC_FIRMWARE_FILE"]; set {
		t.Error("DSX_SITE_STOCK_DPU_BMC_FIRMWARE_FILE is set without firmware_file")
	}
	// The DPUs keep their virtio disk unless dpu_nvme_disk is on, and the scripts hear of it only then.
	if _, set := byURL["DSX_SITE_STOCK_DPU_BMC_DPU_NVME_DISK"]; set {
		t.Error("DSX_SITE_STOCK_DPU_BMC_DPU_NVME_DISK is set without dpu_nvme_disk")
	}
	yes := true
	for _, test := range []struct {
		setting *bool
		want    string
	}{{&no, ""}, {&yes, "true"}} {
		env := NewClient(nil, types.Site{StockDPUBMC: types.StockDPUBMC{
			Units: []string{"dh3"}, FirmwareFile: "/srv/fw.fwpkg", DPUNVMeDisk: test.setting}}).env("digest")
		if got := env["DSX_SITE_STOCK_DPU_BMC_DPU_NVME_DISK"]; got != test.want {
			t.Errorf("dpu_nvme_disk %t: DSX_SITE_STOCK_DPU_BMC_DPU_NVME_DISK = %q, want %q", *test.setting, got, test.want)
		}
	}
	// The board power controller is the same kind of setting: the scripts hear of it only when it is on.
	if _, set := byURL["DSX_SITE_STOCK_DPU_BMC_BOARD_POWER"]; set {
		t.Error("DSX_SITE_STOCK_DPU_BMC_BOARD_POWER is set without board_power")
	}
	for _, test := range []struct {
		setting *bool
		want    string
	}{{&no, ""}, {&yes, "true"}} {
		env := NewClient(nil, types.Site{StockDPUBMC: types.StockDPUBMC{
			Units: []string{"dh3"}, FirmwareFile: "/srv/fw.fwpkg", BoardPower: test.setting}}).env("digest")
		if got := env["DSX_SITE_STOCK_DPU_BMC_BOARD_POWER"]; got != test.want {
			t.Errorf("board_power %t: DSX_SITE_STOCK_DPU_BMC_BOARD_POWER = %q, want %q", *test.setting, got, test.want)
		}
	}

	// A staged file wins over the URL, and large writes are on unless set to false.
	byFile := NewClient(nil, types.Site{WorkDir: "/var/lib/dsx-site", StockDPUBMC: types.StockDPUBMC{
		Units: []string{"dh3"}, FirmwareFile: "/srv/fw.fwpkg", FirmwareURL: "https://mirror.example.com/fw"}})
	env := byFile.env("digest")
	if got, want := env["DSX_SITE_STOCK_DPU_BMC_FIRMWARE_FILE"], "/var/lib/dsx-site/inputs/"+stockDPUBMCFirmwareInput; got != want {
		t.Errorf("DSX_SITE_STOCK_DPU_BMC_FIRMWARE_FILE = %q, want %q", got, want)
	}
	if _, set := env["DSX_SITE_STOCK_DPU_BMC_FIRMWARE_URL"]; set {
		t.Error("DSX_SITE_STOCK_DPU_BMC_FIRMWARE_URL is set with firmware_file")
	}
	if env["DSX_SITE_STOCK_DPU_BMC_LARGE_WRITES"] != "true" {
		t.Errorf("large writes default = %q, want true", env["DSX_SITE_STOCK_DPU_BMC_LARGE_WRITES"])
	}
	if names := strings.Join(byFile.inputNames(), ","); names != stockDPUBMCFirmwareInput {
		t.Errorf("inputs = %s, want %s", names, stockDPUBMCFirmwareInput)
	}
}

func TestArchiveCarriesTheStockDPUBMCBuild(t *testing.T) {
	entries, err := archiveEntries()
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, entry := range entries {
		have[entry.name] = true
	}
	for _, name := range []string{"dante/stock-dpu-bmc/stock_dpu_bmc.py", "dante/stock-dpu-bmc/patch-bf3-usb.py", "dante/stock-dpu-bmc/bf3-bfb-writer.go",
		"dante/stock-dpu-bmc/stock-dpu-bmc.pkr.hcl", "site/stock-dpu-bmc-roles.py", "site/build-stock-dpu-bmc-flash.py",
		"site/write-dsx-dpu-bfcfg-suffix.sh", "site/dpu-stack-keys.sh", "site/dpf-bfcfg/make-bfcfg-suffix.py",
		"site/dpu-power-follow.py", "site/configure-dsx-dpu-power-follow.sh", "site/replay-dsx-pending-boot.py",
		"site/configure-dsx-pending-boot-replay.sh"} {
		if !have[name] {
			t.Errorf("the staged assets lack %s", name)
		}
	}
}

// TestStockDPUBMCScripts runs the Python tests of the stock DPU BMC site scripts: the role manifest rewrite against
// the site's own manifest with DANTE's adapter, and the flash build's layout and checks.
func TestStockDPUBMCScripts(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is unavailable")
	}
	for _, name := range []string{"stock_dpu_bmc_roles_test.py", "build_stock_dpu_bmc_flash_test.py",
		"dpu_power_follow_test.py", "replay_pending_boot_test.py"} {
		command := exec.Command(python, "-B", filepath.Join("testdata", name))
		command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
		if name == "stock_dpu_bmc_roles_test.py" {
			// The rewrite is DANTE's adapter: the test runs the embedded one.
			command.Env = append(command.Env, "STOCK_DPU_BMC_ADAPTER="+stockDPUBMCAdapter(t, ""))
		}
		if output, err := command.CombinedOutput(); err != nil {
			t.Errorf("%s: %v\n%s", name, err, output)
		}
	}
}

// stockDPUBMCAdapter writes DANTE's stock DPU BMC adapter, as the site stages it, to a directory and returns it.
// override is appended to stock_dpu_bmc.py and so replaces the functions it defines.
func stockDPUBMCAdapter(t *testing.T, override string) string {
	t.Helper()
	files, err := nico_vm.StockDPUBMCAssets()
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	for name, content := range files {
		if name == "stock_dpu_bmc.py" {
			content = append(append(content, '\n'), override...)
		}
		target := filepath.Join(directory, name)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return directory
}

// fakeStockDPUBMCBuild replaces the flash build of DANTE's stock_dpu_bmc.py: it accepts the firmware "fw" and records
// each unit's writable flash build. The attach stays DANTE's.
const fakeStockDPUBMCBuild = `FLASH_SHA = PACKAGE_SHA = "0" * 64
def payload(path):
    if Path(path).read_bytes() != b"fw":
        raise ValueError("expected the BF-26.04-8 .fwpkg or its verified 64 MiB flash image")
    return b"boot flash"
def boot_flash(flash, large_writes, staging):
    return flash
def prepare(directory, firmware, large_writes, mac, overlay=None):
    directory.mkdir(parents=True, exist_ok=True)
    (directory / "built").write_text(f"{firmware.read_bytes().decode()} {large_writes} {mac}\n")
    (directory / "inputs").mkdir(exist_ok=True)
    (directory / "inputs/flash.qcow2").write_bytes(b"flash " + mac.encode())
`

// stockDPUBMCStage runs dsx-site.sh's stage_stock_dpu_bmc on a copy of the site manifest, with a VM source that has
// the named features, then splits the manifest and runs attach_stock_dpu_bmc on the role manifests, as the topology
// stage does. It returns the output, the stock units' role manifests afterwards (empty when the run stopped before
// the split), the harness and the error.
func stockDPUBMCStage(t *testing.T, features []string, env ...string) (string, string, *destroyHarness, error) {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is unavailable")
	}
	install, err := exec.LookPath("install")
	if err != nil {
		t.Fatal(err)
	}
	h := newDestroyHarness(t, "exit 0\n")
	h.write(filepath.Join(h.stubs, "install"), "#!/bin/bash\nargs=()\nwhile (($#)); do\n"+
		"  case $1 in -o|-g) [[ $2 == operator ]] || exit 1; shift 2 ;; *) args+=(\"$1\"); shift ;; esac\n"+
		"done\nexec "+install+" \"${args[@]}\"\n")
	h.write(filepath.Join(h.stubs, "chown"), "#!/bin/sh\n[ \"$1\" = operator:operator ]\n")
	for _, tool := range []string{"mkfs.jffs2", "unsquashfs", "mksquashfs"} {
		h.write(filepath.Join(h.stubs, tool), "#!/bin/sh\nexit 0\n")
	}
	// qemu-img describes every flash as the 128 MiB QCOW2 that the board takes.
	h.write(filepath.Join(h.stubs, "qemu-img"), "#!/bin/sh\necho '{\"format\": \"qcow2\", \"virtual-size\": 134217728}'\n")
	for _, name := range []string{"stock-dpu-bmc-roles.py", "build-stock-dpu-bmc-flash.py", "stack-arm64.yaml",
		"create-vmctl-image-artifact.py", "split-dsx-site-stack.py"} {
		content, err := assets.ReadFile("assets/site/" + name)
		if err != nil {
			t.Fatal(err)
		}
		h.write(filepath.Join(h.root, "assets/site", name), string(content))
	}
	source := filepath.Join(h.root, "work/dsx-site/source/dante-vm")
	files := map[string]string{
		filepath.Join(h.root, "inputs/stock-dpu-bmc-firmware.fwpkg"): "fw",
		filepath.Join(source, "go.mod"):                              "module github.com/NVIDIA/vmctl\n",
		// vm records the image imports the stage asks for.
		filepath.Join(h.root, "work/dsx-site/bin/vm"): "#!/bin/sh\necho \"$@\" >>\"$(dirname \"$0\")/vm.calls\"\n",
	}
	for _, feature := range features {
		switch feature {
		case "board":
			files[filepath.Join(source, "internal/domain/platform.go")] = "const BlueFieldBMCBoard = \"bluefield3-bmc\"\n"
		case "nvme":
			files[filepath.Join(source, "internal/domain/disk_attachment.go")] = "case DefaultDiskController, \"nvme\":\n"
		case "board-power", "board-power-old-vmctl", "board-power-old-shim", "board-power-old-launcher":
			// What stock_dpu_bmc.board_power needs: the device, the BMC shim's commands for it, a vmctl that scopes a
			// device's power requests, and DANTE's launcher option. Each "old" variant lacks one of the last three.
			files[filepath.Join(source, "devices/board_power_controller/go.mod")] = "module x\n"
			shim, lifecycle, launcher := "case \"board-full-power-cycle\":\n", "package state\n", "--board-power\n"
			switch feature {
			case "board-power-old-shim":
				shim = "case \"boot-selection\":\n"
			case "board-power-old-vmctl":
				lifecycle = "Summary: \"device lifecycle attachment was removed\"\n"
			case "board-power-old-launcher":
				launcher = "--tray-power-settle-seconds\n"
			}
			files[filepath.Join(source, "library/bmc/shims/virsh/internal/client.go")] = shim
			files[filepath.Join(source, "internal/state/device_lifecycle.go")] = lifecycle
			files[filepath.Join(h.root, "work/dsx-site/source/dante-nico-vm/nico-local/bmc/run-bmc.sh")] = launcher
		case "usb":
			files[filepath.Join(source, "devices/rshim/usb.go")] = "// usb_only\n"
		case "fru":
			files[filepath.Join(source, "devices/bluefield-fru/go.mod")] = "module x\n"
			files[filepath.Join(source, "devices/bluefield-fru/main.go")] = "// port0_mac port1_mac oob_mac\n"
			files[filepath.Join(source, "devices/bluefield-fru/ipmb.go")] = "area := make([]byte, (len(rendered)/25+1)*25)\n"
		case "mctp":
			files[filepath.Join(source, "devices/bluefield-mctp/go.mod")] = "module mctp\n"
		case "default-config":
			// The RShim device names the parameter where it reads its endpoint's settings.
			files[filepath.Join(source, "devices/rshim/main.go")] = "defaultConfig, err := rshimDefaultConfig(d.Parameter(\"default_config\"))\n"
		case "fru-fixed-areas":
			files[filepath.Join(source, "devices/bluefield-fru/go.mod")] = "module x\n"
			files[filepath.Join(source, "devices/bluefield-fru/ipmb.go")] = "area := make([]byte, 3200)\n"
		}
	}
	for name, content := range files {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		h.write(name, content)
	}
	stack, err := assets.ReadFile("assets/site/stack-arm64.yaml")
	if err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(h.root, "work/dsx-site/source/dante-nico-vm/nico-local/dsx-site.yaml")
	h.write(manifest, string(stack))
	adapter := filepath.Join(h.root, "assets/dante/stock-dpu-bmc")
	if err := os.MkdirAll(filepath.Dir(adapter), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(stockDPUBMCAdapter(t, fakeStockDPUBMCBuild), adapter); err != nil {
		t.Fatal(err)
	}
	roles := filepath.Join(filepath.Dir(manifest), "dsx-site-roles")
	command := exec.Command("bash", "-c", `set -euo pipefail; source "$1"; stage_stock_dpu_bmc "$2"
python3 "$ASSETS/split-dsx-site-stack.py" "$2" "$3"; attach_stock_dpu_bmc "$3"`, "test",
		functionsLibrary(t, h), manifest, roles)
	command.Env = functionsEnv(h, append([]string{
		"DSX_SITE_STOCK_DPU_BMC_UNITS=dh3 dhs",
		// SHA-256 of "fw".
		"DSX_SITE_STOCK_DPU_BMC_FIRMWARE_SHA256=07f7ab476bc3a83fad639d34a012cb4a5f859441f0d24c11627ca96696839012",
		"DSX_SITE_STOCK_DPU_BMC_FIRMWARE_FILE=" + filepath.Join(h.root, "inputs/stock-dpu-bmc-firmware.fwpkg"),
	}, env...)...)
	output, err := command.CombinedOutput()
	after, readErr := os.ReadFile(manifest)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(after) != string(stack) {
		t.Error("the site manifest changed: only the role manifests are rewritten")
	}
	var written strings.Builder
	for _, unit := range []string{"dh3", "dhs"} {
		content, readErr := os.ReadFile(filepath.Join(roles, "stack-"+unit+".yaml"))
		if readErr == nil {
			written.Write(content)
		}
	}
	return string(output), written.String(), h, err
}

func TestStockDPUBMCStageBuildsFlashAndRewritesTheManifest(t *testing.T) {
	all := []string{"board", "usb", "fru", "mctp"}
	output, manifest, h, err := stockDPUBMCStage(t, all)
	if err != nil {
		t.Fatalf("stage_stock_dpu_bmc: %v\n%s", err, output)
	}
	if got := strings.Count(manifest, "type: bluefield3-bmc"); got != 2 {
		t.Fatalf("the role manifests have %d stock BMCs, want 2 (dh3, dhs)\n%s", got, output)
	}
	directory := filepath.Join(h.state, "stock-dpu-bmc")
	// Each unit's writable flash is imported as the vm image its BMC names.
	calls, err := os.ReadFile(filepath.Join(h.root, "work/dsx-site/bin/vm.calls"))
	if err != nil {
		t.Fatalf("vm was not called: %v\n%s", err, output)
	}
	for _, want := range []string{
		"image import " + directory + "/dh3/image.tar.gz --tag nico-local/bf3-rw-flash:02-00-00-05-00-01-128 --replace",
		"image import " + directory + "/dhs/image.tar.gz --tag nico-local/bf3-rw-flash:02-00-00-02-00-01-128 --replace",
	} {
		if !strings.Contains(string(calls), want) {
			t.Errorf("vm calls lack %q:\n%s", want, calls)
		}
	}
	// The imported archive records the 128 MiB virtual size that vm requires of a board's writable flash.
	artifact, err := exec.Command("tar", "-xzOf", filepath.Join(directory, "dh3/image.tar.gz"), "manifest.json").Output()
	if err != nil {
		t.Fatalf("read the dh3 image archive: %v", err)
	}
	for _, want := range []string{`"schema":"vm.image/v2"`, `"identityVersion":3`, `"virtualSizeBytes":134217728`,
		`"sshUser":"vm"`} {
		if !strings.Contains(string(artifact), want) {
			t.Errorf("the dh3 image manifest lacks %s:\n%s", want, artifact)
		}
	}
	for name, want := range map[string]string{
		"units":        "dh3 dhs\n",
		"firmware.mtd": "boot flash",
		"dh3/built":    "boot flash True 02:00:00:05:00:01\n",
		"dhs/built":    "boot flash True 02:00:00:02:00:01\n",
	} {
		content, err := os.ReadFile(filepath.Join(directory, name))
		if err != nil || string(content) != want {
			t.Errorf("%s = %q (%v), want %q", name, content, err, want)
		}
	}
	// The FRU device is the vmctl-library's, built from the site's VM source.
	for _, want := range []string{"firmware: " + directory + "/firmware.mtd", "image: nico-local/bf3-rw-flash:02-00-00-05-00-01-128\n",
		"usb_boot_fifo_kib: '128'", "uefi_version: 4.15.0-19-g37c6f5adb2\n", "os_version: Ubuntu 24.04.4 LTS\n",
		"oob_mac: 02:00:00:05:00:03\n", "build: ../../../dante-vm/devices/rshim\n"} {
		if !strings.Contains(manifest, want) {
			t.Errorf("the role manifests lack %q", want)
		}
	}
	if _, err := os.Stat(filepath.Join(directory, "bluefield-fru")); err == nil {
		t.Error("a copy of FRU device sources is left next to the flash images")
	}
	if got := strings.Count(manifest, "build: ../../../dante-vm/devices/bluefield-fru\n"); got != 2 {
		t.Errorf("%d units build the vmctl-library FRU device, want 2", got)
	}

	// Large writes off: the vendor daemon and the default FIFO.
	output, manifest, h, err = stockDPUBMCStage(t, all,
		"DSX_SITE_STOCK_DPU_BMC_LARGE_WRITES=false")
	if err != nil {
		t.Fatalf("stage_stock_dpu_bmc without large writes: %v\n%s", err, output)
	}
	if strings.Contains(manifest, "usb_boot_fifo_kib") {
		t.Error("the manifest sets the large FIFO with large writes off")
	}
	if content, _ := os.ReadFile(filepath.Join(h.state, "stock-dpu-bmc/dh3/built")); !strings.Contains(string(content), " False ") {
		t.Errorf("dh3 was built with large writes: %q", content)
	}
	if strings.Contains(manifest, "controller:") {
		t.Error("a DPU's disk controller is set without dpu_nvme_disk")
	}

	// dpu_nvme_disk: the two stock units' DPUs get their disk on NVMe, on a vmctl that has the controller.
	output, manifest, _, err = stockDPUBMCStage(t, append([]string{"nvme"}, all...), "DSX_SITE_STOCK_DPU_BMC_DPU_NVME_DISK=true")
	if err != nil {
		t.Fatalf("stage_stock_dpu_bmc with NVMe DPU disks: %v\n%s", err, output)
	}
	if got := strings.Count(manifest, "volumes:\n      default:\n        controller: nvme\n"); got != 2 {
		t.Errorf("%d DPUs have an NVMe disk, want 2 (dh3, dhs)\n%s", got, manifest)
	}
	if !strings.Contains(output, "DPU NVMe disk: true") {
		t.Errorf("the stage does not report the NVMe disks:\n%s", output)
	}
	if strings.Contains(manifest, "board-power-cycle") || !strings.Contains(output, "board power: false") {
		t.Errorf("a unit has a board power controller without board_power:\n%s", output)
	}

	// board_power: the two stock units get one board power controller each, with four attachments, on a VM source
	// that has the device, the shim's commands and the scoped power requests.
	output, manifest, _, err = stockDPUBMCStage(t, append([]string{"board-power"}, all...), "DSX_SITE_STOCK_DPU_BMC_BOARD_POWER=true")
	if err != nil {
		t.Fatalf("stage_stock_dpu_bmc with board power: %v\n%s", err, output)
	}
	for _, unit := range []string{"dh3", "dhs"} {
		if !strings.Contains(manifest, "  "+unit+"-board-power-cycle:\n    build: ../../../dante-vm/devices/board_power_controller\n") {
			t.Errorf("%s has no board power controller\n%s", unit, manifest)
		}
		for _, port := range []string{"management", "compute", "dpu", "dpu_bmc"} {
			if !strings.Contains(manifest, "source: "+unit+"-board-power-cycle\n        port: "+port+"\n") {
				t.Errorf("%s's board power controller has no %s attachment\n%s", unit, port, manifest)
			}
		}
	}
	if got := strings.Count(manifest, "-board-power-cycle:\n"); got != 2 {
		t.Errorf("%d units have a board power controller, want 2 (dh3, dhs)", got)
	}
	if !strings.Contains(output, "board power: true") {
		t.Errorf("the stage does not report the board power controllers:\n%s", output)
	}
}

// stockDPUBMCDefaultBFCfg runs dsx-site.sh's default_stock_dpu_bfcfg on the role manifests stockDPUBMCStage left, as
// the topology stage does after the first stack up: the operator's vm answers for the stacks' SSH keys, and the
// site's vm records the stack up of each manifest with the BMC image reference it was given. It returns the output,
// the role manifests by name and vm's calls.
func stockDPUBMCDefaultBFCfg(t *testing.T, h *destroyHarness) (string, map[string]string, string) {
	t.Helper()
	if exec.Command("python3", "-c", "import yaml").Run() != nil {
		t.Skip("python3 has no yaml module (make-bfcfg-suffix.py needs it)")
	}
	// The whole site tree, as the archive stages it: the suffix is made of many of its files.
	err := fs.WalkDir(assets, "assets/site", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(h.root, name)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		content, err := assets.ReadFile(name)
		if err != nil {
			return err
		}
		return os.WriteFile(target, content, 0o755)
	})
	if err != nil {
		t.Fatal(err)
	}
	h.write(filepath.Join(h.root, "home/vm"), fakeStackVM)
	calls := filepath.Join(h.root, "work/dsx-site/bin/vm.calls")
	if err := os.Remove(calls); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	h.write(filepath.Join(h.root, "work/dsx-site/bin/vm"),
		"#!/bin/sh\necho \"$NICO_LOCAL_BMC_IMAGE: $*\" >>\"$(dirname \"$0\")/vm.calls\"\n")
	roles := filepath.Join(h.root, "work/dsx-site/source/dante-nico-vm/nico-local/dsx-site-roles")
	command := exec.Command("bash", "-c", `set -euo pipefail; source "$1"; default_stock_dpu_bfcfg "$2" bmc-image`,
		"test", functionsLibrary(t, h), roles)
	command.Env = functionsEnv(h, "DSX_SITE_STOCK_DPU_BMC_UNITS=dh3 dhs")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("default_stock_dpu_bfcfg: %v\n%s", err, output)
	}
	recorded, _ := os.ReadFile(calls)
	return string(output), roleManifests(t, h), string(recorded)
}

// roleManifests reads the site's role manifests by file name.
func roleManifests(t *testing.T, h *destroyHarness) map[string]string {
	t.Helper()
	roles := filepath.Join(h.root, "work/dsx-site/source/dante-nico-vm/nico-local/dsx-site-roles")
	manifests := map[string]string{}
	entries, err := os.ReadDir(roles)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		content, err := os.ReadFile(filepath.Join(roles, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		manifests[entry.Name()] = string(content)
	}
	return manifests
}

// A BFB that reaches a stock unit's RShim device without a bf.cfg (NICo's native install) is installed with the
// virtual-board suffix: the deploy writes the suffix once the stacks' keys exist, gives it to the stock units' RShim
// devices as default_config and starts their stacks again. The units behind the proxy are not touched.
func TestStockDPUBMCDefaultBFCfgReachesTheRShimDevice(t *testing.T) {
	output, _, h, err := stockDPUBMCStage(t, []string{"board", "usb", "fru", "mctp", "default-config"})
	if err != nil {
		t.Fatalf("stage_stock_dpu_bmc: %v\n%s", err, output)
	}
	before := roleManifests(t, h)
	output, after, calls := stockDPUBMCDefaultBFCfg(t, h)
	suffix, err := os.ReadFile(filepath.Join(h.state, "dpu-bmc-proxy-bfcfg-suffix.sh"))
	if err != nil {
		t.Fatalf("the suffix was not written: %v\n%s", err, output)
	}
	// The device's rules: UTF-8 text of at most 1 MiB, no control byte but newline, carriage return and tab, no DEL.
	want := "DSX_SITE_NATIVE_INSTALL=yes\n" + string(suffix)
	if !utf8.ValidString(want) || len(want) > 1<<20 || len(suffix) < 10<<10 {
		t.Fatalf("the default bf.cfg is not UTF-8 text of tens of KiB within 1 MiB (%d bytes)", len(want))
	}
	for index, char := range []byte(want) {
		if (char < 0x20 && char != '\n' && char != '\r' && char != '\t') || char == 0x7f {
			t.Fatalf("the default bf.cfg has the control byte %#x at offset %d", char, index)
		}
	}
	// The marker is the DPU BMC proxy's own for an install without DPF's bf.cfg.
	if !strings.Contains(readAsset(t, "assets/site/dpu-bmc-proxy/native.go.txt"), `nativeBFCfg = "DSX_SITE_NATIVE_INSTALL=yes\n"`) {
		t.Error("the DPU BMC proxy's native-install marker is no longer the one the stock units' default bf.cfg starts with")
	}
	roles := filepath.Join(h.root, "work/dsx-site/source/dante-nico-vm/nico-local/dsx-site-roles")
	for _, unit := range []string{"dh3", "dhs"} {
		// Read as vm reads the manifest, with Go's YAML: the text must arrive byte for byte.
		var stack struct {
			Devices map[string]struct {
				Build      string            `yaml:"build"`
				Parameters map[string]string `yaml:"parameters"`
			} `yaml:"devices"`
		}
		if err := yaml.Unmarshal([]byte(after["stack-"+unit+".yaml"]), &stack); err != nil {
			t.Fatal(err)
		}
		device := stack.Devices[unit+"-rshim"]
		if device.Build != "../../../dante-vm/devices/rshim" || device.Parameters["usb_only"] != "true" ||
			device.Parameters["usb_boot_fifo_kib"] != "128" || len(device.Parameters) != 3 {
			t.Errorf("%s-rshim: build %q, parameters %v", unit, device.Build, parameterNames(device.Parameters))
		}
		if got := device.Parameters["default_config"]; got != want {
			t.Errorf("%s-rshim: default_config is not the native-install marker and the suffix (%d bytes, want %d)", unit, len(got), len(want))
		}
		if up := "bmc-image: --state-dir " + h.state + " stack up --force -f " + filepath.Join(roles, "stack-"+unit+".yaml") + "\n"; !strings.Contains(calls, up) {
			t.Errorf("the %s stack was not started again with its new device parameter:\n%s", unit, calls)
		}
	}
	if got := strings.Count(calls, " stack up "); got != 2 {
		t.Errorf("%d stacks were started again, want the two stock units':\n%s", got, calls)
	}
	for name, content := range before {
		if name != "stack-dh3.yaml" && name != "stack-dhs.yaml" && after[name] != content {
			t.Errorf("%s changed: only the stock units' manifests get a default bf.cfg", name)
		}
	}
	// A second deploy of the same site finds the text in place and restarts nothing.
	_, again, calls := stockDPUBMCDefaultBFCfg(t, h)
	if strings.Contains(calls, " stack up ") || again["stack-dh3.yaml"] != after["stack-dh3.yaml"] {
		t.Errorf("a second run changed a manifest or started a stack:\n%s", calls)
	}
}

func parameterNames(parameters map[string]string) []string {
	names := make([]string, 0, len(parameters))
	for name := range parameters {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// A vmctl-library whose RShim device does not take default_config keeps the stock units as they were: no manifest
// changes and no stack is started again.
func TestStockDPUBMCDefaultBFCfgNeedsALibraryThatTakesIt(t *testing.T) {
	output, _, h, err := stockDPUBMCStage(t, []string{"board", "usb", "fru", "mctp"})
	if err != nil {
		t.Fatalf("stage_stock_dpu_bmc: %v\n%s", err, output)
	}
	before := roleManifests(t, h)
	output, after, calls := stockDPUBMCDefaultBFCfg(t, h)
	if strings.Contains(calls, " stack up ") {
		t.Errorf("a stack was started again for a device without the parameter:\n%s", calls)
	}
	for name, content := range before {
		if after[name] != content {
			t.Errorf("%s changed for a device without the parameter", name)
		}
	}
	if strings.Contains(after["stack-dh3.yaml"], "default_config") {
		t.Error("an older RShim device was given default_config, which it refuses")
	}
	if !strings.Contains(output, "takes no default_config") {
		t.Errorf("the deploy does not say that the device has no default bf.cfg:\n%s", output)
	}
}

func TestStockDPUBMCStageFailsClosed(t *testing.T) {
	for _, test := range []struct {
		features []string
		env      []string
		want     string
	}{
		{[]string{"usb", "fru"}, nil, "vmctl_revision"},
		{[]string{"board", "fru"}, nil, "no USB RShim"},
		{[]string{"board", "usb"}, nil, "no bluefield-fru device"},
		{[]string{"board", "usb", "fru-fixed-areas"}, nil, "serves fixed 3200-byte network areas"},
		{[]string{"board", "usb", "fru"}, nil, "requires BlueField MCTP"},
		{[]string{"board", "usb", "fru", "mctp"}, []string{"DSX_SITE_STOCK_DPU_BMC_FIRMWARE_SHA256=" + strings.Repeat("0", 64)},
			"does not have stock_dpu_bmc.firmware_sha256"},
		{[]string{"board", "usb", "fru"}, []string{"DSX_SITE_STOCK_DPU_BMC_LARGE_WRITES=yes"}, "must be true or false"},
		{[]string{"board", "usb", "fru", "nvme"}, []string{"DSX_SITE_STOCK_DPU_BMC_DPU_NVME_DISK=yes"},
			"stock_dpu_bmc.dpu_nvme_disk must be true or false"},
		{[]string{"board", "usb", "fru"}, []string{"DSX_SITE_STOCK_DPU_BMC_DPU_NVME_DISK=true"}, "no NVMe disk controller"},
		{[]string{"board", "usb", "fru", "board-power"}, []string{"DSX_SITE_STOCK_DPU_BMC_BOARD_POWER=yes"},
			"stock_dpu_bmc.board_power must be true or false"},
		{[]string{"board", "usb", "fru"}, []string{"DSX_SITE_STOCK_DPU_BMC_BOARD_POWER=true"}, "no board power controller"},
		{[]string{"board", "usb", "fru", "board-power-old-shim"}, []string{"DSX_SITE_STOCK_DPU_BMC_BOARD_POWER=true"},
			"BMC shim has no board power commands"},
		{[]string{"board", "usb", "fru", "board-power-old-vmctl"}, []string{"DSX_SITE_STOCK_DPU_BMC_BOARD_POWER=true"},
			"refuses the power requests of a device with unbound ports"},
		{[]string{"board", "usb", "fru", "board-power-old-launcher"}, []string{"DSX_SITE_STOCK_DPU_BMC_BOARD_POWER=true"},
			"cannot give a BMC its board power controller"},
		{[]string{"board", "usb", "fru", "mctp"}, []string{"DSX_SITE_STOCK_DPU_BMC_UNITS=csc"}, "is not a DPF unit"},
	} {
		output, manifest, _, err := stockDPUBMCStage(t, test.features, test.env...)
		if err == nil || !strings.Contains(output, test.want) {
			t.Errorf("%v %v: error %v, want output with %q\n%s", test.features, test.env, err, test.want, output)
		}
		if manifest != "" {
			t.Errorf("%v %v: role manifests were written although the stage failed early", test.features, test.env)
		}
	}
}

// The new stock_dpu_bmc options are checked before any task runs.
func TestStockDPUBMCOptionsValidate(t *testing.T) {
	base := types.StockDPUBMC{Units: []string{"dh3"}}
	for name, test := range map[string]struct {
		change func(*types.StockDPUBMC)
		want   string
	}{
		"no firmware source":      {func(s *types.StockDPUBMC) {}, "firmware_host_file"},
		"a relative host file":    {func(s *types.StockDPUBMC) { s.FirmwareHostFile = "srv/fw" }, "is not an absolute path"},
		"a host file with spaces": {func(s *types.StockDPUBMC) { s.FirmwareHostFile = "/srv/my fw" }, "is not an absolute path"},
		"an unpinned image":       {func(s *types.StockDPUBMC) { s.FirmwareHostFile = "/srv/fw"; s.RShimImage = "r:latest" }, "digest-pinned"},
		"a quoted version":        {func(s *types.StockDPUBMC) { s.FirmwareHostFile = "/srv/fw"; s.UEFIVersion = `4"1` }, "uefi_version must be printable ASCII"},
		"a non-ASCII version":     {func(s *types.StockDPUBMC) { s.FirmwareHostFile = "/srv/fw"; s.BSPVersion = "4.1\n" }, "bsp_version must be printable ASCII"},
	} {
		setting := base
		test.change(&setting)
		if err := (types.Site{StockDPUBMC: setting}).Validate(); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: %v, want an error with %q", name, err, test.want)
		}
	}
	ok := base
	ok.FirmwareHostFile, ok.UEFIVersion, ok.BSPVersion = "/srv/fw.fwpkg", "4.15.0-19-g37c6f5adb2", "4.15.0.13977"
	if err := (types.Site{StockDPUBMC: ok}).Validate(); err != nil {
		t.Errorf("valid options: %v", err)
	}
}
