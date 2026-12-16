// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The site checks and configure-dsx-bmc-auth.sh, which gives the CSC's DPU BMC the site credential back after the
// contract check's factory reset.
var siteChecks = []string{"dsx-site-health-check.sh", "check-dsx-host-ssh-auth.sh", "check-dsx-nvke-csc-host.sh",
	"check-dsx-new-hardware-contracts.sh", "configure-dsx-bmc-auth.sh"}

// checkHarness is the revision harness without the rack stage, and without the DS9 marker of an earlier version.
func checkHarness(t *testing.T) (*destroyHarness, string) {
	t.Helper()
	h, library := revisionHarness(t)
	for _, marker := range []string{"rack-deployed", "ds9-deployed"} {
		if err := os.Remove(filepath.Join(h.root, "work/dsx-site/markers", marker)); err != nil {
			t.Fatal(err)
		}
	}
	return h, library
}

// The stubs record the site script each call runs, by its file name.
const recordCalls = `record() { local a; for a in "$@"; do [[ $a != */*.sh ]] || { printf '%s\n' "${a##*/}" >>"$CALLS"; return 0; }; done; }
as_operator() { record "$@"; }
bash() { record "$@"; }
nvke_node_name() { echo csc-host; }
`

func readCalls(t *testing.T, calls string) []string {
	t.Helper()
	content, err := os.ReadFile(calls)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(calls)
	return strings.Fields(string(content))
}

func indexOf(calls []string, name string) int {
	for i, call := range calls {
		if call == name {
			return i
		}
	}
	return -1
}

// acceptance makes the site usable and publishes its access. It runs none of the site checks: health does.
func TestAcceptanceRunsNoSiteChecks(t *testing.T) {
	for _, csc := range []string{"ubuntu", "nvke"} {
		h, library := checkHarness(t)
		_ = os.Remove(filepath.Join(h.root, "work/dsx-site/markers/bringup-complete"))
		calls := filepath.Join(h.root, "calls")
		out, err := runFunctions(t, h, library, recordCalls+"stage_acceptance", "CALLS="+calls, "DSX_SITE_CSC_HOST_OS="+csc)
		if err != nil {
			t.Fatalf("%s: stage_acceptance: %v\n%s", csc, err, out)
		}
		got := readCalls(t, calls)
		for _, check := range siteChecks {
			if indexOf(got, check) >= 0 {
				t.Errorf("%s: acceptance ran %s: %v", csc, check, got)
			}
		}
		if indexOf(got, "publish-dsx-site-access.sh") < 0 || !h.exists("markers/bringup-complete") {
			t.Errorf("%s: acceptance did not publish the access and complete the bring-up: %v", csc, got)
		}
	}
}

// Each health run runs every site check: the read-only checks first, then the hardware contracts, then the CSC's DPU
// BMC gets the site credential back. It logs how long each step took.
func TestHealthRunsEverySiteCheckEachTime(t *testing.T) {
	for _, csc := range []string{"ubuntu", "nvke"} {
		h, library := checkHarness(t)
		h.write(filepath.Join(h.root, "work/dsx-site/markers/csc-host-os"), csc+"\n")
		calls := filepath.Join(h.root, "calls")
		for run := 1; run <= 2; run++ {
			out, err := runFunctions(t, h, library, recordCalls+"stage_health", "CALLS="+calls)
			if err != nil {
				t.Fatalf("%s run %d: stage_health: %v\n%s", csc, run, err, out)
			}
			got := readCalls(t, calls)
			health, ssh := indexOf(got, "dsx-site-health-check.sh"), indexOf(got, "check-dsx-host-ssh-auth.sh")
			nvke := indexOf(got, "check-dsx-nvke-csc-host.sh")
			contracts, auth := indexOf(got, "check-dsx-new-hardware-contracts.sh"), indexOf(got, "configure-dsx-bmc-auth.sh")
			if health < 0 || ssh < 0 || contracts <= health || contracts <= ssh || auth <= contracts {
				t.Fatalf("%s run %d: health order: %v", csc, run, got)
			}
			if (csc == "nvke") != (nvke >= 0 && nvke < contracts) {
				t.Fatalf("%s run %d: csc-host check: %v", csc, run, got)
			}
			mustContain(t, "the output", out,
				"[dsx-site-health-check.sh] [dsx-site] step dsx-site-health-check.sh: done in ",
				"step check-dsx-new-hardware-contracts.sh: done in ", "step configure-dsx-bmc-auth.sh: done in ")
		}
	}
}

// A failed site check fails health before the hardware contracts.
func TestHealthFailsOnAFailedSiteCheck(t *testing.T) {
	h, library := checkHarness(t)
	calls := filepath.Join(h.root, "calls")
	out, err := runFunctions(t, h, library, recordCalls+
		`as_operator() { record "$@"; [[ " $* " != *check-dsx-host-ssh-auth.sh* ]]; }`+"\nstage_health", "CALLS="+calls)
	if err == nil {
		t.Fatalf("health passed with a failed check:\n%s", out)
	}
	mustContain(t, "the output", out, "step check-dsx-host-ssh-auth.sh: failed after ", "check-dsx-host-ssh-auth.sh (exit 1)")
	if got := readCalls(t, calls); indexOf(got, "check-dsx-new-hardware-contracts.sh") >= 0 {
		t.Fatalf("the contracts ran after a failed check: %v", got)
	}
}

// main logs how long each stage took.
func TestMainLogsEachStageDuration(t *testing.T) {
	h, library := checkHarness(t)
	out, err := runFunctions(t, h, library,
		"select_vm_source() { :; }; select_csc_host_os() { :; }; select_stock_dpu_bmc() { :; }; stage_rack() { :; }; main rack")
	if err != nil {
		t.Fatalf("main rack: %v\n%s", err, out)
	}
	mustContain(t, "the output", out, "stage rack: done in ")
}
