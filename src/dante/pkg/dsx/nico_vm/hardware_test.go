// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestRenderHardwareStackManifestConfiguresStandaloneBMCs(t *testing.T) {
	for _, architecture := range []string{"amd64", "arm64"} {
		t.Run(architecture, func(t *testing.T) {
			exampleDirectory := "/work/assets/examples/nico-local"
			content, err := renderHardwareStackManifest(2, exampleDirectory, architecture, false)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(string(content), "# SPDX-FileCopyrightText:") {
				t.Error("hardware-only manifest lost its license header")
			}
			var hardware stackManifest
			if err := yaml.Unmarshal(content, &hardware); err != nil {
				t.Fatal(err)
			}
			attachedContent, err := renderStackManifest(2, 0, exampleDirectory, architecture, false)
			if err != nil {
				t.Fatal(err)
			}
			var attached stackManifest
			if err := yaml.Unmarshal(attachedContent, &attached); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(hardware.Images, attached.Images) || !reflect.DeepEqual(hardware.Networks, attached.Networks) {
				t.Error("hardware-only mode must build and connect the same hardware as the attached lab")
			}
			if len(hardware.VMs) != 8 {
				t.Fatalf("hardware-only manifest has %d VMs, want 8", len(hardware.VMs))
			}
			bmcs := 0
			for name, value := range hardware.VMs {
				vm := value.(map[string]any)
				if vm["image"] == "nico-local/dpu-os" {
					t.Errorf("%s uses the NICo DPU OS; hardware-only DPUs are provisioned by the external controller", name)
				}
				if !strings.Contains(name, "-bmc-") {
					if !reflect.DeepEqual(vm, attached.VMs[name]) {
						t.Errorf("%s differs from the attached lab", name)
					}
					continue
				}
				bmcs++
				environment := vm["env"].(map[string]any)
				for key, want := range map[string]string{
					"BMC_PORT": "443", "BMC_REDFISH_AUTH": "true",
					"BMC_TLS_CERTIFICATE": "self-signed", "BMC_TLS_SERVER_NAME": name,
				} {
					entry, ok := environment[key].(map[string]any)
					if !ok || entry["value"] != want {
						t.Errorf("%s %s = %v, want %s", name, key, environment[key], want)
					}
				}
				for key, entry := range attached.VMs[name].(map[string]any)["env"].(map[string]any) {
					if !reflect.DeepEqual(environment[key], entry) {
						t.Errorf("%s changed the attached-lab setting %s", name, key)
					}
				}
			}
			if bmcs != 4 {
				t.Errorf("configured %d BMCs, want 4", bmcs)
			}
		})
	}
}

func TestPutEnvironmentValueAddsAndRejectsMalformedEnvironment(t *testing.T) {
	vm := map[string]any{}
	if err := putEnvironmentValue(vm, "BMC_PORT", "443"); err != nil {
		t.Fatal(err)
	}
	if got := vm["env"].(map[string]any)["BMC_PORT"].(map[string]any)["value"]; got != "443" {
		t.Errorf("BMC_PORT = %v, want 443", got)
	}
	if err := putEnvironmentValue(map[string]any{"env": []any{}}, "BMC_PORT", "443"); err == nil {
		t.Error("a non-object env must be rejected")
	}
}

// hardwareRunFixture lays out run.sh as DANTE stages it (asset root with
// examples/nico-local) and stubs every external command it could call, so the
// test sees exactly which steps hardware-only mode takes.
type hardwareRunFixture struct {
	root, example, log, manifest string
	env                          []string
}

func newHardwareRunFixture(t *testing.T) hardwareRunFixture {
	t.Helper()
	if _, err := exec.LookPath("sha256sum"); err != nil {
		t.Skip("sha256sum is required by nico-local/run.sh")
	}
	root := t.TempDir()
	f := hardwareRunFixture{root: root, example: filepath.Join(root, "examples", "nico-local"), log: filepath.Join(root, "calls.log")}
	bin := filepath.Join(root, "bin")
	for _, directory := range []string{f.example, filepath.Join(root, "dante"), bin, filepath.Join(root, "state")} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	script, err := managedHostAssets.ReadFile("assets/nico-local/run.sh")
	if err != nil {
		t.Fatal(err)
	}
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(f.example, "run.sh"), string(script))
	record := "#!/bin/sh\necho \"$(basename \"$0\") $*\" >>\"$TEST_LOG\"\n"
	// Every control-plane step is stubbed too, so calling one is recorded rather than run.
	for _, name := range []string{
		"build-bmc-mock.sh", "export-networks.sh", "stop-dpu-builds.sh", "build-arm64-nico.sh",
		"build-dpu-runtime.sh", "build-dhcp-server.sh", "build-dpu-agent.sh", "build-router.sh",
		"build-socks.sh", "build-pxe-artifacts.sh", "attach-nico.sh", "publish-site-root.sh",
	} {
		write(filepath.Join(f.example, name), record)
	}
	write(filepath.Join(root, "dante", "configure-vm-cache.py"), "import os\nopen(os.environ['TEST_LOG'], 'a').write('configure-vm-cache.py\\n')\n")
	write(filepath.Join(bin, "kubectl"), record)
	write(filepath.Join(bin, "vm-bmc-virsh"), "#!/bin/sh\n")
	write(filepath.Join(bin, "vm"), `#!/bin/sh
shift 2
echo "vm $*" >>"$TEST_LOG"
case "$1 ${2:-}" in
  "image list")
    echo "ID NAME PRESENT"
    if [ -f "$TEST_IMAGES" ]; then
      echo "1 $TEST_NODE_IMAGE yes"
      echo "2 nico-local/bmc yes"
    fi
    ;;
  "network inspect") exit 1 ;;
esac
`)
	f.manifest = filepath.Join(root, "state", "vm.yaml")
	write(f.manifest, "name: nico-local\n")
	f.env = append(os.Environ(),
		"TEST_LOG="+f.log, "TEST_IMAGES="+filepath.Join(root, "images-built"),
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"VM_BIN="+filepath.Join(bin, "vm"), "VM_STATE_DIR="+filepath.Join(root, "state"),
		"KUBECTL_BIN="+filepath.Join(bin, "kubectl"),
		"NICO_BMC_VIRSH_BINARY="+filepath.Join(bin, "vm-bmc-virsh"),
		"NICO_VM_ASSET_SHA256=asset", "NICO_LOCAL_MODE=hardware-only",
		"NICO_LOCAL_MACHINE_COUNT=2", "NICO_LOCAL_VM_MANIFEST="+f.manifest,
	)
	return f
}

func (f hardwareRunFixture) run(t *testing.T, extra []string, args ...string) (string, []string, error) {
	t.Helper()
	_ = os.Remove(f.log)
	command := exec.Command("sh", append([]string{filepath.Join(f.example, "run.sh")}, args...)...)
	command.Env = append(append([]string{}, f.env...), extra...)
	output, err := command.CombinedOutput()
	calls, readErr := os.ReadFile(f.log)
	if readErr != nil && !os.IsNotExist(readErr) {
		t.Fatal(readErr)
	}
	lines := strings.Split(strings.TrimSpace(string(calls)), "\n")
	for index := range lines {
		lines[index] = strings.TrimSpace(lines[index])
	}
	return string(output), lines, err
}

func requireNoControlPlaneSteps(t *testing.T, calls []string) {
	t.Helper()
	for _, call := range calls {
		for _, forbidden := range []string{
			"build-arm64-nico", "build-dpu-runtime", "build-dhcp-server", "build-dpu-agent",
			"build-router", "build-socks", "build-pxe-artifacts", "attach-nico", "publish-site-root",
			"stop-dpu-builds", "kubectl", "dpu-os",
		} {
			if strings.Contains(call, forbidden) {
				t.Errorf("hardware-only mode ran a NICo control-plane step: %s", call)
			}
		}
	}
}

func TestRunScriptHardwareOnlyStartsHardwareWithoutNICo(t *testing.T) {
	f := newHardwareRunFixture(t)
	// No NICo binaries are staged; attached mode would refuse to start.
	output, calls, err := f.run(t, nil)
	if err != nil {
		t.Fatalf("hardware-only run failed: %v\n%s", err, output)
	}
	requireNoControlPlaneSteps(t, calls)
	want := []string{
		"configure-vm-cache.py",
		"vm stack validate -f " + f.manifest,
		"build-bmc-mock.sh",
		"vm stack build -f " + f.manifest,
		"export-networks.sh",
		"vm stack up --force -f " + f.manifest,
		"export-networks.sh",
	}
	if !reflect.DeepEqual(calls, want) {
		t.Errorf("calls =\n%s\nwant\n%s", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(output, "NICo and Kubernetes were not modified") {
		t.Errorf("missing completion message: %s", output)
	}
	_, calls, err = f.run(t, []string{"NICO_LOCAL_SKIP_BMC_BUILD=true"})
	if err != nil {
		t.Fatal(err)
	}
	for _, call := range calls {
		if strings.HasPrefix(call, "build-bmc-mock") {
			t.Error("bmc_image must skip the BMC simulator build")
		}
	}
	if _, _, err := f.run(t, nil, "/infra-controller"); err == nil {
		t.Error("hardware-only mode must reject an infra-controller argument")
	}
	if _, _, err := f.run(t, []string{"NICO_LOCAL_MODE=detached"}); err == nil {
		t.Error("an unknown NICO_LOCAL_MODE must be rejected")
	}
}

func TestRunScriptAttachedModeStillRequiresNICoBinaries(t *testing.T) {
	f := newHardwareRunFixture(t)
	output, _, err := f.run(t, []string{"NICO_LOCAL_MODE=attached"}, "/infra-controller")
	if err == nil || !strings.Contains(output, "nico-hardware-shim") {
		t.Fatalf("attached mode must still require the staged NICo binaries: %v\n%s", err, output)
	}
}

func TestRunScriptHardwareOnlyExternalBuilderAndRoleStacks(t *testing.T) {
	f := newHardwareRunFixture(t)
	builder := filepath.Join(f.root, "build-images")
	if err := os.WriteFile(builder, []byte("#!/bin/sh\necho builder >>\"$TEST_LOG\"\ntouch \"$TEST_IMAGES\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(f.root, "image.lock")
	second := filepath.Join(f.root, "state", "stack-dh.yaml")
	hook := filepath.Join(f.root, "pre-up")
	for path, content := range map[string]string{input: "lock\n", second: "name: dh\n", hook: "#!/bin/sh\necho pre-up >>\"$TEST_LOG\"\n"} {
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	extra := []string{
		"NICO_HARDWARE_IMAGE_BUILDER=" + builder, "NICO_HARDWARE_IMAGE_INPUT=" + input,
		"NICO_HARDWARE_VM_MANIFESTS=" + f.manifest + ":" + second,
		"NICO_HARDWARE_EXPORT_NETWORKS=false", "NICO_HARDWARE_PRE_UP_HOOK=" + hook,
		"NICO_LOCAL_NODE_IMAGE=lab/node", "TEST_NODE_IMAGE=lab/node",
	}
	output, calls, err := f.run(t, extra)
	if err != nil {
		t.Fatalf("hardware-only run failed: %v\n%s", err, output)
	}
	requireNoControlPlaneSteps(t, calls)
	joined := strings.Join(calls, "\n")
	for _, absent := range []string{"configure-vm-cache.py", "stack build", "build-bmc-mock", "export-networks"} {
		if strings.Contains(joined, absent) {
			t.Errorf("an external image builder must replace %s:\n%s", absent, joined)
		}
	}
	for _, network := range []string{"bmc-admin", "fabric", "host-link-1", "host-link-2"} {
		if !strings.Contains(joined, "vm network create --mtu 1500 "+network) {
			t.Errorf("role stacks must share network %s:\n%s", network, joined)
		}
	}
	builderIndex := strings.Index(joined, "builder")
	hookIndex := strings.Index(joined, "pre-up")
	firstUp := strings.Index(joined, "vm stack up --force -f "+f.manifest)
	secondUp := strings.Index(joined, "vm stack up --force -f "+second)
	if builderIndex < 0 || hookIndex < builderIndex || firstUp < hookIndex || secondUp < firstUp {
		t.Errorf("want builder, pre-up hook, then each stack in order:\n%s", joined)
	}
	_, calls, err = f.run(t, extra)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(calls, "\n"), "builder") {
		t.Error("unchanged manifests and image input must not rerun the builder")
	}
	if err := os.WriteFile(input, []byte("lock 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, calls, err = f.run(t, extra)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(calls, "\n"), "builder") {
		t.Error("a changed image input must rerun the builder")
	}
	if _, _, err := f.run(t, append(extra, "NICO_HARDWARE_IMAGE_INPUT=")); err == nil {
		t.Error("an external builder without an image input must be rejected")
	}
}
