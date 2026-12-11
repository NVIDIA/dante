// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package dsx_os_sim

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const (
	nestedMachineType = `    machine_type: "virt,virtualization=on,gic-version=3"`
	// vmctl's per-VM stack setting (vmctl #362): false starts the guest's QEMU with mem-merge=off.
	nestedNoMerge = nestedMachineType + "\n    memory_merge: false"
	// Where the pinned vmctl declares the setting; install_site_stack looks for it in the VM source.
	memoryMergeSource = "work/dsx-site/source/dante-vm/internal/stack/config.go"
)

// ksmHarness is the revision harness with the host's KSM directory and /proc replaced by directories of the test,
// and an install that does not change the owner. It returns the harness, the function library and the two directories.
func ksmHarness(t *testing.T) (*destroyHarness, string, string, string) {
	t.Helper()
	h, library := revisionHarness(t)
	ksm, proc := filepath.Join(h.root, "ksm"), filepath.Join(h.root, "proc")
	content, err := os.ReadFile(library)
	if err != nil {
		t.Fatal(err)
	}
	h.write(library, ksmPaths(t, string(content), ksm, proc))
	h.write(filepath.Join(h.stubs, "install"), "#!/bin/bash\nargs=()\nwhile (($#)); do\n"+
		"  case $1 in -o | -g) shift 2 ;; *) args+=(\"$1\"); shift ;; esac\ndone\nexec /usr/bin/install \"${args[@]}\"\n")
	stack, err := assets.ReadFile("assets/site/stack-arm64.yaml")
	if err != nil {
		t.Fatal(err)
	}
	h.write(filepath.Join(h.root, "assets/site/stack-arm64.yaml"), string(stack))
	if err := os.MkdirAll(filepath.Dir(filepath.Join(h.root, memoryMergeSource)), 0o755); err != nil {
		t.Fatal(err)
	}
	h.write(filepath.Join(h.root, memoryMergeSource), "\tMemoryMerge *bool `yaml:\"memory_merge,omitempty\" stackdiff:\"restart\"`\n")
	return h, library, ksm, proc
}

// ksmPaths points the script's KSM directory and /proc at directories of the test.
func ksmPaths(t *testing.T, script, ksm, proc string) string {
	t.Helper()
	for name, value := range map[string]string{"KSM_DIR=/sys/kernel/mm/ksm": ksm, "KSM_PROC=/proc": proc} {
		if !strings.Contains(script, "readonly "+name+"\n") {
			t.Fatalf("dsx-site.sh no longer sets %s", name)
		}
		script = strings.Replace(script, "readonly "+name+"\n", "readonly "+strings.SplitN(name, "=", 2)[0]+"="+value+"\n", 1)
	}
	return script
}

// ksmDir makes a KSM directory with the kernel's defaults: off, 100 pages every 200 ms.
func ksmDir(t *testing.T, h *destroyHarness, dir, run string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"run": run, "pages_to_scan": "100", "sleep_millisecs": "200"} {
		h.write(filepath.Join(dir, name), value+"\n")
	}
}

// guest adds a process to the test's /proc whose command line is a QEMU's with this name and -machine value.
func guest(t *testing.T, h *destroyHarness, proc, pid, name, machine string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(proc, pid), 0o755); err != nil {
		t.Fatal(err)
	}
	arguments := []string{"/usr/local/lib/vm/qemu/current/bin/qemu-system-aarch64", "-name", name, "-machine", machine, "-m", "1024"}
	h.write(filepath.Join(proc, pid, "cmdline"), strings.Join(arguments, "\x00")+"\x00")
}

func ksmValues(t *testing.T, dir string) string {
	t.Helper()
	var values []string
	for _, name := range []string{"run", "pages_to_scan", "sleep_millisecs"} {
		content, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		values = append(values, name+"="+strings.TrimSpace(string(content)))
	}
	return strings.Join(values, " ")
}

// With host_ksm, the stack differs from the embedded one in one line: dh-host, the only guest that asks for
// virtualization=on, gains memory_merge: false after its machine type, which stays as it is. The change is idempotent.
func TestHostKSMStackChangesOnlyTheNestedGuest(t *testing.T) {
	h, library, _, _ := ksmHarness(t)
	stack := filepath.Join(h.root, "assets/site/stack-arm64.yaml")
	original, err := os.ReadFile(stack)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(original), "virtualization=on") != strings.Count(string(original), nestedMachineType+"\n") {
		t.Fatal("the stack names virtualization=on outside the machine type this test knows; update the test")
	}
	out, err := runFunctions(t, h, library, "set -- "+stack+"\n"+`ksm_stack "$1"`)
	if err != nil {
		t.Fatalf("ksm_stack: %v\n%s", err, out)
	}
	before, after := strings.Split(string(original), "\n"), strings.Split(out, "\n")
	if len(after) != len(before)+1 {
		t.Fatalf("ksm_stack gave %d lines, want one more than the stack's %d", len(after), len(before))
	}
	added := 0
	for added < len(before) && before[added] == after[added] {
		added++
	}
	if added == 0 || before[added-1] != nestedMachineType || after[added] != "    memory_merge: false" ||
		strings.Join(before[added:], "\n") != strings.Join(after[added+1:], "\n") {
		t.Fatalf("ksm_stack did not add only memory_merge: false after the dh-host machine type (line %d)", added)
	}
	if strings.Contains(out, "mem-merge") {
		t.Error("ksm_stack wrote mem-merge into the stack; the setting is memory_merge")
	}
	owner := ""
	for index := added; index >= 0 && owner == ""; index-- {
		if strings.HasPrefix(before[index], "  ") && !strings.HasPrefix(before[index], "   ") && strings.HasSuffix(before[index], ":") {
			owner = strings.TrimSuffix(strings.TrimSpace(before[index]), ":")
		}
	}
	if owner != "dh-host" {
		t.Errorf("the added setting belongs to %q, want dh-host", owner)
	}
	twice := filepath.Join(h.root, "twice.yaml")
	h.write(twice, out)
	again, err := runFunctions(t, h, library, "set -- "+twice+"\n"+`ksm_stack "$1"`)
	if err != nil || again != out {
		t.Errorf("ksm_stack is not idempotent: %v", err)
	}
	// The check form prints nothing: it passes on the rewritten stack and fails on the embedded one.
	if said, err := runFunctions(t, h, library, "set -- "+twice+"\n"+`ksm_stack "$1" check`); err != nil || said != "" {
		t.Errorf("the check refused the rewritten stack: %v\n%s", err, said)
	}
	if said, err := runFunctions(t, h, library, "set -- "+stack+"\n"+`ksm_stack "$1" check`); err == nil || said != "" {
		t.Errorf("the check accepted a stack whose nested guest is mergeable: %v\n%s", err, said)
	}
}

// A guest that already has the setting, or mem-merge=off in its machine type, is left as it is: vmctl refuses the two
// together. A guest without virtualization=on keeps whatever it has.
func TestHostKSMStackKeepsAnExcludedGuest(t *testing.T) {
	h, library, _, _ := ksmHarness(t)
	stack := filepath.Join(h.root, "excluded.yaml")
	h.write(stack, "vms:\n  by-machine-type:\n    machine_type: virt,virtualization=on,mem-merge=off\n"+
		"  by-setting:\n    memory_merge: false # nested\n    cpus: 2\n    machine_type: \"virt,virtualization=on\" # EL2\n\n"+
		"  plain:\n    machine_type: virt\n    memory_merge: true\n")
	original, err := os.ReadFile(stack)
	if err != nil {
		t.Fatal(err)
	}
	out, err := runFunctions(t, h, library, "set -- "+stack+"\n"+`ksm_stack "$1" && ksm_stack "$1" check`)
	if err != nil || out != string(original) {
		t.Errorf("ksm_stack changed a stack whose nested guests are excluded: %v\n%s", err, out)
	}
}

// The stack that the topology stage installs is the embedded one, byte for byte, without host_ksm; with it, the
// installed stack is the embedded one with memory_merge: false on the nested guest.
func TestInstalledStackIsUnchangedWithoutHostKSM(t *testing.T) {
	h, library, _, _ := ksmHarness(t)
	stack := filepath.Join(h.root, "assets/site/stack-arm64.yaml")
	original, err := os.ReadFile(stack)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		env  []string
		want string
	}{
		{"unset", nil, string(original)},
		{"false", []string{"DSX_SITE_HOST_KSM=false"}, string(original)},
		{"true", []string{"DSX_SITE_HOST_KSM=true"}, strings.Replace(string(original), nestedMachineType+"\n", nestedNoMerge+"\n", 1)},
	} {
		target := filepath.Join(h.root, "installed-"+test.name+".yaml")
		out, err := runFunctions(t, h, library, "set -- "+stack+" "+target+"\n"+`install_site_stack "$1" "$2"`, test.env...)
		if err != nil {
			t.Fatalf("host_ksm %s: %v\n%s", test.name, err, out)
		}
		installed, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}
		if string(installed) != test.want {
			t.Errorf("host_ksm %s: the installed stack is not the expected one", test.name)
		}
		if said := strings.Contains(out, "host_ksm"); said != (test.name == "true") {
			t.Errorf("host_ksm %s: unexpected output:\n%s", test.name, out)
		}
	}
}

// A guest with virtualization=on that the rewrite cannot exclude fails the install, and nothing is installed: a machine
// type in a form it does not read, a guest that turns merging on, and mem-merge in the machine type together with the
// setting.
func TestHostKSMFailsOnAGuestItCannotExclude(t *testing.T) {
	h, library, _, _ := ksmHarness(t)
	for name, vms := range map[string]string{
		"machine type forms": "  odd:\n    machine_type:\n      \"virt,virtualization=on\"\n    machine_type: [virt, virtualization=on]\n",
		"merging on":         "  odd:\n    machine_type: virt,virtualization=on\n    memory_merge: true\n",
		"merging on by type": "  odd:\n    machine_type: virt,virtualization=on,mem-merge=on\n",
		"both":               "  odd:\n    memory_merge: false\n    machine_type: virt,virtualization=on,mem-merge=off\n",
	} {
		stack, target := filepath.Join(h.root, "odd.yaml"), filepath.Join(h.root, "odd-installed.yaml")
		h.write(stack, "vms:\n"+vms)
		out, err := runFunctions(t, h, library, "set -- "+stack+" "+target+"\n"+`install_site_stack "$1" "$2"`, "DSX_SITE_HOST_KSM=true")
		if err == nil || !strings.Contains(out, "could not set memory_merge: false") {
			t.Fatalf("%s: install_site_stack accepted a guest it did not exclude: %v\n%s", name, err, out)
		}
		if _, err := os.Stat(target); err == nil {
			t.Errorf("%s: a stack was installed although the rewrite failed", name)
		}
	}
}

// The setting is vmctl's: with a VM source that does not have it (a vmctl_revision before vmctl #362), host_ksm stops
// the install before it writes a stack that vmctl would refuse. Without host_ksm the VM source is not read.
func TestHostKSMNeedsAVmctlWithTheSetting(t *testing.T) {
	h, library, _, _ := ksmHarness(t)
	h.write(filepath.Join(h.root, memoryMergeSource), "package stack\n")
	stack, target := filepath.Join(h.root, "assets/site/stack-arm64.yaml"), filepath.Join(h.root, "installed.yaml")
	out, err := runFunctions(t, h, library, "set -- "+stack+" "+target+"\n"+`install_site_stack "$1" "$2"`, "DSX_SITE_HOST_KSM=true")
	if err == nil || !strings.Contains(out, "this vmctl has no memory_merge stack setting") {
		t.Fatalf("install_site_stack wrote memory_merge for a vmctl without it: %v\n%s", err, out)
	}
	if _, err := os.Stat(target); err == nil {
		t.Error("a stack was installed for a vmctl without the setting")
	}
	if out, err := runFunctions(t, h, library, "set -- "+stack+" "+target+"\n"+`install_site_stack "$1" "$2"`); err != nil {
		t.Fatalf("without host_ksm: %v\n%s", err, out)
	}
}

// KSM goes on with the site's settings only when every running QEMU with virtualization=on has mem-merge=off. Every
// other case leaves KSM as it was, says why, and does not fail.
func TestEnableHostKSM(t *testing.T) {
	const plain, nested = "virt-11.1,accel=kvm", "virt-11.1,virtualization=on,gic-version=3,accel=kvm"
	const excluded = "virt-11.1,virtualization=on,gic-version=3,mem-merge=off,accel=kvm"
	for _, test := range []struct {
		name          string
		kernelHasKSM  bool
		run           string
		guests        map[string]string
		wantValues    string
		wantMarker    bool
		wantInMessage string
	}{
		{"kernel without KSM", false, "", map[string]string{"csc-host": plain, "dh-host": excluded}, "", false,
			"KSM not enabled: this kernel has no KSM"},
		{"no guest to check", true, "0", nil, "run=0 pages_to_scan=100 sleep_millisecs=200", false,
			"KSM not enabled: found no running QEMU"},
		{"nested guest still mergeable", true, "0", map[string]string{"csc-host": plain, "dh-host": nested},
			"run=0 pages_to_scan=100 sleep_millisecs=200", false, "dh-host (pid "},
		{"nested guest excluded", true, "0", map[string]string{"csc-host": plain, "dh-host": excluded},
			"run=1 pages_to_scan=5000 sleep_millisecs=20", true, "KSM enabled on the host: pages_to_scan=5000 sleep_millisecs=20 run=1"},
		{"no nested guest", true, "0", map[string]string{"csc-host": plain}, "run=1 pages_to_scan=5000 sleep_millisecs=20", true,
			"KSM enabled on the host"},
		{"already on", true, "1", map[string]string{"dh-host": excluded}, "run=1 pages_to_scan=100 sleep_millisecs=200", false,
			"KSM already on"},
	} {
		h, library, ksm, proc := ksmHarness(t)
		if err := os.MkdirAll(proc, 0o755); err != nil {
			t.Fatal(err)
		}
		if test.kernelHasKSM {
			ksmDir(t, h, ksm, test.run)
		}
		pid := 100
		for name, machine := range test.guests {
			pid++
			guest(t, h, proc, strconv.Itoa(pid), name, machine)
		}
		// A process that is not a QEMU never counts.
		if err := os.MkdirAll(filepath.Join(proc, "7"), 0o755); err != nil {
			t.Fatal(err)
		}
		h.write(filepath.Join(proc, "7/cmdline"), "bash\x00-c\x00true\x00")
		out, err := runFunctions(t, h, library, "enable_host_ksm; echo returned=$?")
		if err != nil || !strings.Contains(out, "returned=0") {
			t.Errorf("%s: enable_host_ksm failed: %v\n%s", test.name, err, out)
		}
		if !strings.Contains(out, test.wantInMessage) {
			t.Errorf("%s: output lacks %q:\n%s", test.name, test.wantInMessage, out)
		}
		if test.kernelHasKSM {
			if got := ksmValues(t, ksm); got != test.wantValues {
				t.Errorf("%s: KSM is %s, want %s", test.name, got, test.wantValues)
			}
		}
		if h.exists("markers/host-ksm") != test.wantMarker {
			t.Errorf("%s: marker present = %t, want %t", test.name, !test.wantMarker, test.wantMarker)
		}
	}
}

// The acceptance stage reaches KSM only with host_ksm; without it, a host whose kernel has KSM keeps its settings.
func TestAcceptanceLeavesKSMAloneWithoutHostKSM(t *testing.T) {
	for _, test := range []struct {
		name, want string
		env        []string
	}{
		{"unset", "run=0 pages_to_scan=100 sleep_millisecs=200", nil},
		{"false", "run=0 pages_to_scan=100 sleep_millisecs=200", []string{"DSX_SITE_HOST_KSM=false"}},
		{"true", "run=1 pages_to_scan=5000 sleep_millisecs=20", []string{"DSX_SITE_HOST_KSM=true"}},
	} {
		h, library, ksm, proc := ksmHarness(t)
		ksmDir(t, h, ksm, "0")
		guest(t, h, proc, "101", "dh-host", "virt-11.1,virtualization=on,gic-version=3,mem-merge=off,accel=kvm")
		// The acceptance checks themselves are the site's scripts; here they pass.
		out, err := runFunctions(t, h, library, "as_operator() { :; }\nbash() { :; }\nstage_acceptance", test.env...)
		if err != nil {
			t.Fatalf("host_ksm %s: stage_acceptance: %v\n%s", test.name, err, out)
		}
		if got := ksmValues(t, ksm); got != test.want {
			t.Errorf("host_ksm %s: KSM is %s, want %s", test.name, got, test.want)
		}
		if !h.exists("markers/bringup-complete") {
			t.Errorf("host_ksm %s: acceptance did not complete", test.name)
		}
		if said := strings.Contains(out, "KSM"); said != (test.name == "true") {
			t.Errorf("host_ksm %s: unexpected output:\n%s", test.name, out)
		}
	}
}

// Teardown turns off the KSM that this simulator turned on, and only that: without the marker it does not touch KSM,
// and with another nested guest still mergeable on the host it leaves KSM on instead of blocking on the write.
func TestDestroyTurnsOffTheKSMItTurnedOn(t *testing.T) {
	for _, test := range []struct {
		name          string
		marker        bool
		otherNested   bool
		want          string
		wantInMessage string
	}{
		{"turned on by this simulator", true, false, "run=0 pages_to_scan=5000 sleep_millisecs=20", "KSM turned off on the host"},
		{"not turned on by this simulator", false, false, "run=1 pages_to_scan=5000 sleep_millisecs=20", ""},
		{"another nested guest is mergeable", true, true, "run=1 pages_to_scan=5000 sleep_millisecs=20", "KSM left on"},
	} {
		h := newDestroyHarness(t, systemctlAbsentUnits)
		ksm, proc := filepath.Join(h.root, "ksm"), filepath.Join(h.root, "proc")
		script, err := os.ReadFile(filepath.Join(h.root, "assets/dsx-site.sh"))
		if err != nil {
			t.Fatal(err)
		}
		h.write(filepath.Join(h.root, "assets/dsx-site.sh"), ksmPaths(t, string(script), ksm, proc))
		ksmDir(t, h, ksm, "1")
		h.write(filepath.Join(ksm, "pages_to_scan"), "5000\n")
		h.write(filepath.Join(ksm, "sleep_millisecs"), "20\n")
		if err := os.MkdirAll(proc, 0o755); err != nil {
			t.Fatal(err)
		}
		if test.otherNested {
			guest(t, h, proc, "202", "other-nested", "virt,virtualization=on")
		}
		if test.marker {
			h.write(filepath.Join(h.root, "work/dsx-site/markers/host-ksm"), "")
		}
		output, err := h.destroy(false)
		if err != nil {
			t.Fatalf("%s: destroy failed: %v\n%s", test.name, err, output)
		}
		if got := ksmValues(t, ksm); got != test.want {
			t.Errorf("%s: KSM is %s, want %s", test.name, got, test.want)
		}
		if h.exists("markers/host-ksm") || h.exists("markers/bringup-complete") {
			t.Errorf("%s: markers remain after a successful teardown:\n%s", test.name, output)
		}
		if test.wantInMessage == "" {
			if strings.Contains(output, "KSM turned") || strings.Contains(output, "KSM left") {
				t.Errorf("%s: teardown mentions KSM:\n%s", test.name, output)
			}
		} else if !strings.Contains(output, test.wantInMessage) {
			t.Errorf("%s: output lacks %q:\n%s", test.name, test.wantInMessage, output)
		}
	}
}

// host_ksm is a boolean for the script too.
func TestHostKSMMustBeABoolean(t *testing.T) {
	h, library, _, _ := ksmHarness(t)
	out, err := runFunctions(t, h, library, "main health", "DSX_SITE_HOST_KSM=yes")
	if err == nil || !strings.Contains(out, "host_ksm must be true or false") {
		t.Fatalf("dsx-site.sh accepted host_ksm=yes: %v\n%s", err, out)
	}
}
