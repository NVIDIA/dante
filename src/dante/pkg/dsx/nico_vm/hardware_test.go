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
	root, example, log, manifest, networks, drift string
	env                                           []string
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
	down, err := managedHostAssets.ReadFile("assets/nico-local/down.sh")
	if err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(f.example, "down.sh"), string(down))
	record := "#!/bin/sh\necho \"$(basename \"$0\") $*\" >>\"$TEST_LOG\"\n"
	// Every control-plane step is stubbed too, so calling one is recorded rather than run.
	// The export stub fails like the real export-networks.sh when a lab network
	// does not exist yet.
	write(filepath.Join(f.example, "export-networks.sh"), `#!/bin/sh
echo "export-networks.sh" >>"$TEST_LOG"
for network in bmc-admin fabric $(seq 1 "$NICO_LOCAL_MACHINE_COUNT" | sed 's/^/host-link-/'); do
  [ -f "$TEST_NETWORKS/$network" ] || { echo "network $network does not exist" >&2; exit 1; }
done
`)
	for _, name := range []string{
		"build-bmc-mock.sh", "stop-dpu-builds.sh", "build-arm64-nico.sh",
		"build-dpu-runtime.sh", "build-dhcp-server.sh", "build-dpu-agent.sh", "build-router.sh",
		"build-socks.sh", "build-pxe-artifacts.sh", "attach-nico.sh", "publish-site-root.sh",
		"unexport-networks.sh", "stop-power-controller.sh", "detach-nico.sh",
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
      # A builder lists any further images it publishes in the marker file.
      awk '{ print NR + 2, $1, "yes" }' "$TEST_IMAGES"
    fi
    ;;
  "network inspect") [ -f "$TEST_NETWORKS/$3" ] ;;
  "network create") echo created >"$TEST_NETWORKS/$5" ;;
  "network destroy") rm -f "$TEST_NETWORKS/$3" ;;
  "stack up")
    # Like vmctl: a stack whose machines changed in a recreate-class field
    # (image, environment) is refused until it is taken down.
    if [ -f "$TEST_DRIFT/$(basename "$5")" ]; then
      echo "error: stack machine configuration changed (machine nico-local-host-bmc-1, changed field environment)" >&2
      exit 1
    fi
    if [ -f "$TEST_STACK_UP_FAILS" ]; then
      echo "error: machine failed to start" >&2
      exit 1
    fi
    # Like vmctl: a manifest that declares the lab networks creates them, and
    # refuses to adopt one created outside the stack.
    if grep -q '^networks:' "$5"; then
      for network in bmc-admin fabric $(seq 1 "$NICO_LOCAL_MACHINE_COUNT" | sed 's/^/host-link-/'); do
        if [ -f "$TEST_NETWORKS/$network" ] && [ "$(cat "$TEST_NETWORKS/$network")" != "stack $5" ]; then
          echo "stack cannot adopt existing network $network" >&2
          exit 1
        fi
        echo "stack $5" >"$TEST_NETWORKS/$network"
      done
    fi
    ;;
  "stack down")
    # Taking a stack down removes its machines and the networks it owns.
    eval "manifest=\${$#}"
    rm -f "$TEST_DRIFT/$(basename "$manifest")"
    for network in "$TEST_NETWORKS"/*; do
      if [ -f "$network" ] && [ "$(cat "$network")" = "stack $manifest" ]; then
        rm -f "$network"
      fi
    done
    ;;
esac
`)
	f.drift = filepath.Join(root, "drift")
	if err := os.MkdirAll(f.drift, 0o755); err != nil {
		t.Fatal(err)
	}
	f.networks = filepath.Join(root, "networks")
	if err := os.MkdirAll(f.networks, 0o755); err != nil {
		t.Fatal(err)
	}
	f.manifest = filepath.Join(root, "state", "vm.yaml")
	write(f.manifest, "name: nico-local\nnetworks:\n  bmc-admin:\n    mtu: 1500\n")
	f.env = append(os.Environ(),
		"TEST_LOG="+f.log, "TEST_IMAGES="+filepath.Join(root, "images-built"), "TEST_NETWORKS="+f.networks,
		"TEST_DRIFT="+f.drift, "TEST_STACK_UP_FAILS="+filepath.Join(root, "stack-up-fails"),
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
	// Every run starts from a fresh vmctl state: no lab network exists yet.
	if err := os.RemoveAll(f.networks); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(f.networks, 0o755); err != nil {
		t.Fatal(err)
	}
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
		"vm stack up --force -f " + f.manifest,
	}
	// The controller runs in the stack by default, so nothing is exported to the host.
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

// A fresh state directory has no lab networks until a stack creates them, so
// exporting them first would fail and stop the deploy before any stack starts.
func TestRunScriptHardwareOnlyExportsNetworksOnlyOnceTheyExist(t *testing.T) {
	f := newHardwareRunFixture(t)
	if _, _, err := f.run(t, []string{"NICO_HARDWARE_EXPORT_NETWORKS=yes"}); err == nil {
		t.Error("NICO_HARDWARE_EXPORT_NETWORKS must be true or false")
	}
	// Export is opt-in, for a controller on the host outside the stacks.
	output, calls, err := f.run(t, []string{"NICO_LOCAL_SKIP_BMC_BUILD=true", "NICO_HARDWARE_EXPORT_NETWORKS=true"})
	if err != nil {
		t.Fatalf("fresh single-manifest deploy with network export failed: %v\n%s", err, output)
	}
	joined := strings.Join(calls, "\n")
	up := strings.Index(joined, "vm stack up --force -f "+f.manifest)
	export := strings.Index(joined, "export-networks.sh")
	if up < 0 || export < up || strings.Count(joined, "export-networks.sh") != 1 {
		t.Errorf("a single manifest must export its networks once, after its stack is up:\n%s", joined)
	}
	if strings.Contains(joined, "vm network create") {
		t.Errorf("a single manifest declares its own networks; vmctl would refuse to adopt pre-created ones:\n%s", joined)
	}

	// Role stacks share pre-created networks, so they can be exported before the
	// pre-up hook as well as after the stacks start.
	first := filepath.Join(f.root, "state", "stack-csc.yaml")
	second := filepath.Join(f.root, "state", "stack-dh.yaml")
	hook := filepath.Join(f.root, "pre-up")
	for path, content := range map[string]string{first: "name: csc\n", second: "name: dh\n", hook: "#!/bin/sh\necho pre-up >>\"$TEST_LOG\"\n"} {
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	output, calls, err = f.run(t, []string{
		"NICO_LOCAL_SKIP_BMC_BUILD=true", "NICO_HARDWARE_VM_MANIFESTS=" + first + ":" + second,
		"NICO_HARDWARE_PRE_UP_HOOK=" + hook, "NICO_HARDWARE_EXPORT_NETWORKS=true",
	})
	if err != nil {
		t.Fatalf("fresh role-stack deploy with network export failed: %v\n%s", err, output)
	}
	joined = strings.Join(calls, "\n")
	created := strings.LastIndex(joined, "vm network create")
	firstExport := strings.Index(joined, "export-networks.sh")
	hookIndex := strings.Index(joined, "pre-up")
	firstUp := strings.Index(joined, "vm stack up --force -f "+first)
	lastExport := strings.LastIndex(joined, "export-networks.sh")
	if created < 0 || firstExport < created || hookIndex < firstExport || firstUp < hookIndex || lastExport <= firstUp {
		t.Errorf("want networks created, exported, pre-up hook, stacks up, then exported again:\n%s", joined)
	}
}

// The attached mode built DPUs that ran the NVUE DPU shim, which DANTE no
// longer ships. It must fail before it builds or starts anything.
func TestRunScriptRejectsAttachedMode(t *testing.T) {
	f := newHardwareRunFixture(t)
	for _, mode := range [][]string{{"NICO_LOCAL_MODE=attached"}, {"NICO_LOCAL_MODE="}} {
		output, calls, err := f.run(t, mode, "/infra-controller")
		if err == nil || !strings.Contains(output, "no longer supported") {
			t.Fatalf("%v must be rejected: %v\n%s", mode, err, output)
		}
		if strings.Join(calls, "") != "" {
			t.Errorf("%v ran commands before it was rejected: %v", mode, calls)
		}
	}
}

func TestRunScriptHardwareOnlyExternalBuilderAndRoleStacks(t *testing.T) {
	f := newHardwareRunFixture(t)
	builder := filepath.Join(f.root, "build-images")
	if err := os.WriteFile(builder, []byte("#!/bin/sh\necho builder >>\"$TEST_LOG\"\ntouch \"$TEST_IMAGES\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(f.root, "image.lock")
	// Role stacks reference the shared lab networks instead of declaring them.
	first := filepath.Join(f.root, "state", "stack-csc.yaml")
	second := filepath.Join(f.root, "state", "stack-dh.yaml")
	hook := filepath.Join(f.root, "pre-up")
	for path, content := range map[string]string{input: "lock\n", first: "name: csc\n", second: "name: dh\n", hook: "#!/bin/sh\necho pre-up >>\"$TEST_LOG\"\n"} {
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	extra := []string{
		"NICO_HARDWARE_IMAGE_BUILDER=" + builder, "NICO_HARDWARE_IMAGE_INPUT=" + input,
		"NICO_HARDWARE_VM_MANIFESTS=" + first + ":" + second,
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
	firstUp := strings.Index(joined, "vm stack up --force -f "+first)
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

// An external builder must publish every image the hardware manifests use.
// A missing one fails before stack up and before the input stamp is written,
// so the next run retries the builder instead of trusting the stamp.
func TestRunScriptHardwareOnlyChecksEveryManifestImage(t *testing.T) {
	f := newHardwareRunFixture(t)
	builder := filepath.Join(f.root, "build-images")
	input := filepath.Join(f.root, "image.lock")
	first := filepath.Join(f.root, "state", "stack-csc.yaml")
	second := filepath.Join(f.root, "state", "stack-dh.yaml")
	for path, content := range map[string]string{
		input:  "lock\n",
		first:  "name: csc\nvms:\n  host:\n    image: lab/node\n",
		second: "name: dh\nvms:\n  dpu:\n    image: \"nico-local/dpu-target\"\n",
		// This builder publishes the node and BMC images but not the DPU target.
		builder: "#!/bin/sh\necho builder >>\"$TEST_LOG\"\ntouch \"$TEST_IMAGES\"\n",
	} {
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	extra := []string{
		"NICO_HARDWARE_IMAGE_BUILDER=" + builder, "NICO_HARDWARE_IMAGE_INPUT=" + input,
		"NICO_HARDWARE_VM_MANIFESTS=" + first + ":" + second,
		"NICO_LOCAL_NODE_IMAGE=lab/node", "TEST_NODE_IMAGE=lab/node",
	}
	output, calls, err := f.run(t, extra)
	if err == nil || !strings.Contains(output, "did not publish nico-local/dpu-target") {
		t.Fatalf("a missing manifest image must fail the run: %v\n%s", err, output)
	}
	if strings.Contains(strings.Join(calls, "\n"), "stack up") {
		t.Errorf("a missing image must fail before any stack starts:\n%s", strings.Join(calls, "\n"))
	}
	if _, err := os.Stat(filepath.Join(f.root, "state", "dante-phases", "hardware-stack-images-input.sha256")); !os.IsNotExist(err) {
		t.Errorf("a missing image must not record the builder input as built: %v", err)
	}

	// The next run reruns the builder; once it publishes the image, the stacks start.
	if err := os.WriteFile(builder, []byte("#!/bin/sh\necho builder >>\"$TEST_LOG\"\necho nico-local/dpu-target >\"$TEST_IMAGES\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	output, calls, err = f.run(t, extra)
	if err != nil {
		t.Fatalf("hardware-only run failed: %v\n%s", err, output)
	}
	joined := strings.Join(calls, "\n")
	if !strings.Contains(joined, "builder") || !strings.Contains(joined, "vm stack up --force -f "+second) {
		t.Errorf("want the builder rerun and the stacks started:\n%s", joined)
	}
}

// vmctl refuses to start a stack whose machines changed in a recreate-class
// field, such as a new BMC image or the standalone BMC settings that
// hardware_only adds to an existing attached lab. A rerun must recreate that
// stack, as attached mode does, instead of failing on every later attempt.
func TestRunScriptHardwareOnlyRecreatesAStackWhoseMachinesChanged(t *testing.T) {
	f := newHardwareRunFixture(t)
	mark := func(manifest string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(f.drift, filepath.Base(manifest)), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mark(f.manifest)
	output, calls, err := f.run(t, []string{"NICO_LOCAL_SKIP_BMC_BUILD=true", "NICO_HARDWARE_EXPORT_NETWORKS=true"})
	if err != nil {
		t.Fatalf("a changed single-manifest stack must be recreated: %v\n%s", err, output)
	}
	want := []string{
		"vm stack validate -f " + f.manifest,
		"vm stack build -f " + f.manifest,
		"vm stack up --force -f " + f.manifest,
		"unexport-networks.sh",
		"vm stack down --force --remove-orphans -f " + f.manifest,
		"vm stack up --force -f " + f.manifest,
		"export-networks.sh",
	}
	if !reflect.DeepEqual(calls[1:], want) {
		t.Errorf("calls =\n%s\nwant (after configure-vm-cache.py)\n%s", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(output, "stack machine configuration changed") {
		t.Errorf("the vmctl refusal must stay visible in the output:\n%s", output)
	}

	// With role stacks only the changed stack is recreated; the shared
	// networks, created outside the stacks, stay in place.
	first := filepath.Join(f.root, "state", "stack-csc.yaml")
	second := filepath.Join(f.root, "state", "stack-dh.yaml")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte("name: "+filepath.Base(path)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mark(second)
	hook := filepath.Join(f.root, "pre-up")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho pre-up >>\"$TEST_LOG\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	output, calls, err = f.run(t, []string{
		"NICO_LOCAL_SKIP_BMC_BUILD=true", "NICO_HARDWARE_VM_MANIFESTS=" + first + ":" + second,
		"NICO_HARDWARE_EXPORT_NETWORKS=true", "NICO_HARDWARE_PRE_UP_HOOK=" + hook,
	})
	if err != nil {
		t.Fatalf("a changed role stack must be recreated: %v\n%s", err, output)
	}
	joined := strings.Join(calls, "\n")
	// The shared bridges, and what the pre-up hook attached to them, survive
	// the recreation; the hook runs once.
	if strings.Contains(joined, "unexport-networks.sh") || strings.Count(joined, "pre-up") != 1 {
		t.Errorf("recreating a role stack must keep the shared network exports:\n%s", joined)
	}
	if strings.Contains(joined, "stack down --force --remove-orphans -f "+first) || strings.Count(joined, "vm stack up --force -f "+second) != 2 ||
		!strings.Contains(joined, "vm stack down --force --remove-orphans -f "+second) {
		t.Errorf("want only the changed role stack recreated:\n%s", joined)
	}
	for _, network := range []string{"bmc-admin", "fabric", "host-link-1", "host-link-2"} {
		if _, err := os.Stat(filepath.Join(f.networks, network)); err != nil {
			t.Errorf("recreating a role stack removed shared network %s", network)
		}
	}

	// Any other start failure still stops the deploy, without a teardown.
	if err := os.WriteFile(filepath.Join(f.root, "stack-up-fails"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	output, calls, err = f.run(t, []string{"NICO_LOCAL_SKIP_BMC_BUILD=true"})
	if err == nil || !strings.Contains(output, "hardware stack failed: "+f.manifest) || !strings.Contains(output, "machine failed to start") {
		t.Errorf("a stack start failure must fail the deploy with the vmctl error: %v\n%s", err, output)
	}
	if strings.Contains(strings.Join(calls, "\n"), "stack down") {
		t.Errorf("a start failure that is not a configuration change must not take the stack down:\n%s", strings.Join(calls, "\n"))
	}
}

// The run.sh environment is the contract between DeployHardware and
// nico-local's hardware-only mode.
func TestHardwareDeployEnvironment(t *testing.T) {
	req := HardwareDeployRequest{Machines: 2, BMC: BMCSourceConfig{Repository: "https://example.com/bmc.git", Revision: "abc"}, SudoPassword: "sudo-secret"}
	env := hardwareDeployEnvironment(req, "/work/vm", "/work/vm/assets/digest", "/work/vm/tools/t", "/work/vm/state/dante-phases/vm.yaml")
	for key, want := range map[string]string{
		"VM_BIN":                     "/work/vm/bin/vm",
		"VM_STATE_DIR":               "/work/vm/state",
		"NICO_LOCAL_MODE":            "hardware-only",
		"NICO_VM_ASSET_SHA256":       "digest",
		"NICO_BMC_VIRSH_BINARY":      "/work/vm/tools/t/linux-amd64/vm-bmc-virsh",
		"NICO_VM_PHASE_DIR":          "/work/vm/state/dante-phases",
		"NICO_LOCAL_BMC_IMAGE":       "",
		"NICO_BMC_SOURCE_REPOSITORY": "https://example.com/bmc.git",
		"NICO_BMC_SOURCE_REVISION":   "abc",
		"NICO_LOCAL_SKIP_BMC_BUILD":  "false",
		"NICO_LOCAL_MACHINE_COUNT":   "2",
		"NICO_LOCAL_FORCE_INJECT":    "0",
		"NICO_LOCAL_VM_MANIFEST":     "/work/vm/state/dante-phases/vm.yaml",
		// The network export and unexport scripts use it for sudo -S.
		"SUDO_PASSWORD": "sudo-secret",
		// Exporting is opt-in; a controller in the stack needs no host bridges.
		"NICO_HARDWARE_EXPORT_NETWORKS": "false",
	} {
		if got, ok := env[key]; !ok || got != want {
			t.Errorf("%s = %q (set %t), want %q", key, got, ok, want)
		}
	}
	for _, forbidden := range []string{"NICO_HARDWARE_SHIM_BINARY", "NICO_FLINT_BINARY", "NICO_HARDWARE_SHIM_SERVICE", "KUBECONFIG", "KUBECTL_BIN"} {
		if _, ok := env[forbidden]; ok {
			t.Errorf("hardware-only mode must not pass the NICo input %s", forbidden)
		}
	}
	req.ExportNetworks = true
	if got := hardwareDeployEnvironment(req, "/work/vm", "/work/vm/assets/digest", "/work/vm/tools/t", "/work/vm/state/dante-phases/vm.yaml")["NICO_HARDWARE_EXPORT_NETWORKS"]; got != "true" {
		t.Errorf("hardware_export_networks must opt in to the export, got %q", got)
	}
	req.BMCImage = "registry.example.com/nico/bmc-mock:published"
	env = hardwareDeployEnvironment(req, "/work/vm", "/work/vm/assets/digest", "/work/vm/tools/t", "/work/vm/state/dante-phases/vm.yaml")
	if env["NICO_LOCAL_SKIP_BMC_BUILD"] != "true" || env["NICO_LOCAL_BMC_IMAGE"] != req.BMCImage {
		t.Errorf("bmc_image must skip the BMC build: %v", env)
	}
}

// Hardware-only preflight checks only what the mode uses: no NICo build
// tools and no Kubernetes; Docker and the local registry only when DANTE
// builds the BMC image.
func TestDeployHardwareRemoteScriptChecksOnlyHardwarePrerequisites(t *testing.T) {
	script := deployHardwareRemoteScript("/work/vm/assets/digest", "/work/vm")
	for _, required := range []string{
		"for command in packer python3 tar",
		`if [ "${NICO_LOCAL_SKIP_BMC_BUILD}" != true ]; then`,
		"for command in curl docker git patch",
		"docker buildx version",
		"127.0.0.1:5000/v2/",
		"PKR_VAR_nico_local_x86_accelerator=kvm",
		"PKR_VAR_nico_local_arm_accelerator=kvm",
		`"${VM_BIN}" doctor`,
		`"${asset_root}/examples/nico-local/run.sh"`,
	} {
		if !strings.Contains(script, required) {
			t.Errorf("hardware-only preflight is missing %q", required)
		}
	}
	for _, forbidden := range []string{"kubectl", "get nodes", "go jq make", "binfmt_misc", "infra_source", `"${vm_binary}" setup`} {
		if strings.Contains(script, forbidden) {
			t.Errorf("hardware-only preflight checks %q, which the mode does not use", forbidden)
		}
	}
	registry := strings.Index(script, "127.0.0.1:5000/v2/")
	gate := strings.Index(script, `if [ "${NICO_LOCAL_SKIP_BMC_BUILD}" != true ]; then`)
	if gate < 0 || registry < gate {
		t.Error("the Docker and registry checks must apply only when DANTE builds the BMC image")
	}
}

func TestDeployHardwareDryRunReportsTheLab(t *testing.T) {
	useDryRun(t)
	result, err := NewClient(nil).DeployHardware(HardwareDeployRequest{WorkingDirectory: "/home/devtech1/nico/vm", Machines: 2})
	if err != nil {
		t.Fatal(err)
	}
	if result.MachineCount != 2 || result.VMCount != 8 || len(result.ManagedHosts) != 2 || result.ForceInjected != 0 {
		t.Fatalf("unexpected hardware-only deploy result: %#v", result)
	}
	if _, err := NewClient(nil).DeployHardware(HardwareDeployRequest{WorkingDirectory: "/home/devtech1/nico/vm", Machines: 100}); err == nil {
		t.Error("an out-of-range machine count must be rejected")
	}
}

// down.sh takes down every hardware role stack and the shared networks that
// run.sh created outside them, not only NICO_LOCAL_VM_MANIFEST.
func TestDownScriptRemovesHardwareRoleStacksAndSharedNetworks(t *testing.T) {
	f := newHardwareRunFixture(t)
	first := filepath.Join(f.root, "state", "stack-csc.yaml")
	second := filepath.Join(f.root, "state", "stack-dh.yaml")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte("name: "+filepath.Base(path)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	manifests := "NICO_HARDWARE_VM_MANIFESTS=" + first + ":" + second
	if output, _, err := f.run(t, []string{"NICO_LOCAL_SKIP_BMC_BUILD=true", manifests}); err != nil {
		t.Fatalf("hardware-only run failed: %v\n%s", err, output)
	}
	_ = os.Remove(f.log)
	command := exec.Command("sh", filepath.Join(f.example, "down.sh"))
	command.Env = append(append([]string{}, f.env...), manifests, "NICO_VM_SNAPSHOT_DIR="+filepath.Join(f.root, "state", "nico-attachment-snapshot"))
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("down.sh failed: %v\n%s", err, output)
	}
	calls, err := os.ReadFile(f.log)
	if err != nil {
		t.Fatal(err)
	}
	joined := string(calls)
	for _, manifest := range []string{first, second} {
		if !strings.Contains(joined, "vm stack down --force --remove-orphans -f "+manifest) {
			t.Errorf("down.sh did not take down %s:\n%s", manifest, joined)
		}
	}
	if strings.Contains(joined, "-f "+f.manifest) {
		t.Errorf("down.sh must use the hardware manifest list instead of NICO_LOCAL_VM_MANIFEST:\n%s", joined)
	}
	entries, err := os.ReadDir(f.networks)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("down.sh left %d shared networks:\n%s", len(entries), joined)
	}
}
