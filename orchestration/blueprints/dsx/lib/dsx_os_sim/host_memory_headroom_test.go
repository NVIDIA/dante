// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package dsx_os_sim

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/dsx_os_sim/types"
)

// headroomHarness is the revision harness with the host's /proc/sys/vm and /proc/meminfo replaced by files of the
// test. The host has memTotalKiB of memory, and its vm settings start at the kernel's defaults for such a host.
func headroomHarness(t *testing.T, memTotalKiB, minFree string) (*destroyHarness, string, string) {
	t.Helper()
	h, library := revisionHarness(t)
	vm, meminfo := filepath.Join(h.root, "sys-vm"), filepath.Join(h.root, "meminfo")
	content, err := os.ReadFile(library)
	if err != nil {
		t.Fatal(err)
	}
	script := string(content)
	for name, value := range map[string]string{"VM_SYSCTL_DIR=/proc/sys/vm": vm, "MEMINFO=/proc/meminfo": meminfo} {
		if !strings.Contains(script, "readonly "+name+"\n") {
			t.Fatalf("dsx-site.sh no longer sets %s", name)
		}
		script = strings.Replace(script, "readonly "+name+"\n", "readonly "+strings.SplitN(name, "=", 2)[0]+"="+value+"\n", 1)
	}
	h.write(library, script)
	if err := os.MkdirAll(vm, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"min_free_kbytes": minFree, "watermark_scale_factor": "10", "drop_caches": "0"} {
		h.write(filepath.Join(vm, name), value+"\n")
	}
	h.write(meminfo, "MemTotal:       "+memTotalKiB+" kB\nMemFree:        1000 kB\n")
	return h, library, vm
}

func vmValue(t *testing.T, vm, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(vm, name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(content))
}

func headroomMarker(h *destroyHarness) string {
	return filepath.Join(h.root, "work/dsx-site/markers/host-memory-headroom")
}

// The reserve is 3% of the host's memory, capped at 8 GiB, and never lower than the host already has. Background
// reclaim starts earlier (watermark_scale_factor 200), the clean page cache is dropped, and the previous values are
// recorded for destroy.
func TestHostMemoryHeadroomSetsTheReserve(t *testing.T) {
	for _, test := range []struct {
		name, total, before, want string
	}{
		{"large host: capped at 8 GiB", "394264576", "67584", "8388608"},
		{"small host: 3% of memory", "65536000", "45056", "1966080"},
		{"higher reserve already set: kept", "394264576", "10000000", "10000000"},
	} {
		h, library, vm := headroomHarness(t, test.total, test.before)
		if out, err := runFunctions(t, h, library, "enable_host_memory_headroom"); err != nil {
			t.Fatalf("%s: enable_host_memory_headroom: %v\n%s", test.name, err, out)
		}
		if got := vmValue(t, vm, "min_free_kbytes"); got != test.want {
			t.Errorf("%s: min_free_kbytes = %s, want %s", test.name, got, test.want)
		}
		if got := vmValue(t, vm, "watermark_scale_factor"); got != "200" {
			t.Errorf("%s: watermark_scale_factor = %s, want 200", test.name, got)
		}
		if got := vmValue(t, vm, "drop_caches"); got != "1" {
			t.Errorf("%s: drop_caches = %s, want 1 (clean page cache dropped)", test.name, got)
		}
		marker, err := os.ReadFile(headroomMarker(h))
		if err != nil {
			t.Fatalf("%s: no marker: %v", test.name, err)
		}
		if want := "min_free_kbytes=" + test.before + "\nwatermark_scale_factor=10\n"; string(marker) != want {
			t.Errorf("%s: marker = %q, want %q", test.name, marker, want)
		}
	}
}

// A second deploy keeps the values that the first one recorded, so destroy restores the host's own values and not
// the ones the first deploy set.
func TestHostMemoryHeadroomRerunKeepsTheFirstRecord(t *testing.T) {
	h, library, vm := headroomHarness(t, "394264576", "67584")
	for run := 1; run <= 2; run++ {
		if out, err := runFunctions(t, h, library, "enable_host_memory_headroom"); err != nil {
			t.Fatalf("run %d: %v\n%s", run, err, out)
		}
	}
	marker, err := os.ReadFile(headroomMarker(h))
	if err != nil {
		t.Fatal(err)
	}
	if string(marker) != "min_free_kbytes=67584\nwatermark_scale_factor=10\n" {
		t.Errorf("marker after two runs = %q, want the host's first values", marker)
	}
	if got := vmValue(t, vm, "min_free_kbytes"); got != "8388608" {
		t.Errorf("min_free_kbytes = %s, want 8388608", got)
	}
}

// A host that does not take the values fails the deploy: without the reserve, the guests' faults can stall later.
func TestHostMemoryHeadroomFailsWhenTheHostRefuses(t *testing.T) {
	h, library, vm := headroomHarness(t, "394264576", "67584")
	if err := os.Chmod(filepath.Join(vm, "min_free_kbytes"), 0o444); err != nil {
		t.Fatal(err)
	}
	if os.Getuid() == 0 {
		t.Skip("root writes read-only files")
	}
	out, err := runFunctions(t, h, library, "enable_host_memory_headroom")
	if err == nil {
		t.Fatalf("enable_host_memory_headroom succeeded on a host that refuses the value:\n%s", out)
	}
	if !strings.Contains(out, "did not take") {
		t.Errorf("unexpected error output:\n%s", out)
	}
}

// Destroy restores the recorded values and removes the marker. A second destroy changes nothing.
func TestHostMemoryHeadroomDestroyRestores(t *testing.T) {
	h, library, vm := headroomHarness(t, "394264576", "67584")
	if out, err := runFunctions(t, h, library, "enable_host_memory_headroom"); err != nil {
		t.Fatalf("enable: %v\n%s", err, out)
	}
	for run := 1; run <= 2; run++ {
		if out, err := runFunctions(t, h, library, "disable_host_memory_headroom"); err != nil {
			t.Fatalf("destroy %d: %v\n%s", run, err, out)
		}
	}
	if got := vmValue(t, vm, "min_free_kbytes"); got != "67584" {
		t.Errorf("min_free_kbytes = %s, want 67584", got)
	}
	if got := vmValue(t, vm, "watermark_scale_factor"); got != "10" {
		t.Errorf("watermark_scale_factor = %s, want 10", got)
	}
	if _, err := os.Stat(headroomMarker(h)); !os.IsNotExist(err) {
		t.Errorf("marker still present after destroy: %v", err)
	}
}

// A value that another owner changed after the deploy is left as it is; the other value is still restored.
func TestHostMemoryHeadroomDestroyLeavesOtherOwnersValues(t *testing.T) {
	h, library, vm := headroomHarness(t, "394264576", "67584")
	if out, err := runFunctions(t, h, library, "enable_host_memory_headroom"); err != nil {
		t.Fatalf("enable: %v\n%s", err, out)
	}
	h.write(filepath.Join(vm, "watermark_scale_factor"), "150\n")
	out, err := runFunctions(t, h, library, "disable_host_memory_headroom")
	if err != nil {
		t.Fatalf("destroy: %v\n%s", err, out)
	}
	if got := vmValue(t, vm, "watermark_scale_factor"); got != "150" {
		t.Errorf("watermark_scale_factor = %s, want the other owner's 150", got)
	}
	if got := vmValue(t, vm, "min_free_kbytes"); got != "67584" {
		t.Errorf("min_free_kbytes = %s, want 67584", got)
	}
	if !strings.Contains(out, "left as it is") {
		t.Errorf("destroy did not report the value it left:\n%s", out)
	}
}

// A restore that fails fails destroy and keeps the marker, so that destroy can be repeated.
func TestHostMemoryHeadroomFailedRestoreKeepsTheMarker(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes read-only files")
	}
	h, library, vm := headroomHarness(t, "394264576", "67584")
	if out, err := runFunctions(t, h, library, "enable_host_memory_headroom"); err != nil {
		t.Fatalf("enable: %v\n%s", err, out)
	}
	if err := os.Chmod(filepath.Join(vm, "min_free_kbytes"), 0o444); err != nil {
		t.Fatal(err)
	}
	out, err := runFunctions(t, h, library, "disable_host_memory_headroom")
	if err == nil {
		t.Fatalf("destroy succeeded although the restore failed:\n%s", out)
	}
	if _, err := os.Stat(headroomMarker(h)); err != nil {
		t.Errorf("marker removed after a failed restore: %v", err)
	}
}

// Without host_memory_headroom, destroy has no marker and changes nothing.
func TestHostMemoryHeadroomDestroyWithoutMarkerChangesNothing(t *testing.T) {
	h, library, vm := headroomHarness(t, "394264576", "67584")
	if out, err := runFunctions(t, h, library, "disable_host_memory_headroom"); err != nil {
		t.Fatalf("destroy: %v\n%s", err, out)
	}
	if got := vmValue(t, vm, "min_free_kbytes"); got != "67584" {
		t.Errorf("min_free_kbytes = %s, want 67584", got)
	}
}

// The scripts get DSX_SITE_HOST_MEMORY_HEADROOM only when host_memory_headroom is on: without the setting, and with
// it off, their environment is the one they had before the setting existed.
func TestEnvPassesHostMemoryHeadroomOnlyWhenOn(t *testing.T) {
	off, on := false, true
	plain := NewClient(nil, types.Site{}).env("digest")
	for name, site := range map[string]types.Site{"unset": {}, "false": {HostMemoryHeadroom: &off}} {
		env := NewClient(nil, site).env("digest")
		if value, ok := env["DSX_SITE_HOST_MEMORY_HEADROOM"]; ok || len(env) != len(plain) {
			t.Errorf("host_memory_headroom %s: DSX_SITE_HOST_MEMORY_HEADROOM=%q, %d variables, want none and %d", name, value, len(env), len(plain))
		}
	}
	env := NewClient(nil, types.Site{HostMemoryHeadroom: &on}).env("digest")
	if env["DSX_SITE_HOST_MEMORY_HEADROOM"] != "true" || len(env) != len(plain)+1 {
		t.Errorf("host_memory_headroom true: DSX_SITE_HOST_MEMORY_HEADROOM = %q with %d variables, want true and %d",
			env["DSX_SITE_HOST_MEMORY_HEADROOM"], len(env), len(plain)+1)
	}
}

// A dry run records host_memory_headroom on the script runs when it is on, and not otherwise.
func TestDryRunRecordsHostMemoryHeadroomOnlyWhenOn(t *testing.T) {
	events := dryRunEvents(t)
	on := true
	for _, site := range []types.Site{{WorkDir: "/var/lib/dsx-site"}, {WorkDir: "/var/lib/dsx-site", HostMemoryHeadroom: &on}} {
		if _, err := NewClient(nil, site).Run("digest", "dsx-site.sh", nil, "all"); err != nil {
			t.Fatal(err)
		}
	}
	recorded := events()
	if len(recorded) != 2 {
		t.Fatalf("recorded %d events, want 2", len(recorded))
	}
	without, _ := recorded[0].Payload.(string)
	with, _ := recorded[1].Payload.(string)
	if strings.Contains(without, "host_memory_headroom") {
		t.Errorf("payload names host_memory_headroom although it is off: %s", without)
	}
	if !strings.Contains(with, `"host_memory_headroom":true`) {
		t.Errorf("payload lacks host_memory_headroom although it is on: %s", with)
	}
}
