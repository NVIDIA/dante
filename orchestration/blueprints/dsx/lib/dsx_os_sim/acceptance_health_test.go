// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// checkHarness is the revision harness without the rack and DS9 stages, with a boot ID file and an uptime file of the
// test (1000 s). Its snippets record each site script that as_operator or bash runs in the calls file.
func checkHarness(t *testing.T) (*destroyHarness, string, string, string) {
	t.Helper()
	h, library := revisionHarness(t)
	for _, marker := range []string{"rack-deployed", "ds9-deployed"} {
		if err := os.Remove(filepath.Join(h.root, "work/dsx-site/markers", marker)); err != nil {
			t.Fatal(err)
		}
	}
	content, err := os.ReadFile(library)
	if err != nil {
		t.Fatal(err)
	}
	const bootID = "readonly BOOT_ID=/proc/sys/kernel/random/boot_id\n"
	if !strings.Contains(string(content), bootID) {
		t.Fatal("dsx-site.sh no longer reads the boot ID from /proc/sys/kernel/random/boot_id")
	}
	const uptimeFile = "readonly UPTIME=/proc/uptime\n"
	if !strings.Contains(string(content), uptimeFile) {
		t.Fatal("dsx-site.sh no longer reads the uptime from /proc/uptime")
	}
	const initStat = "readonly INIT_STAT=/proc/1/stat\n"
	if !strings.Contains(string(content), initStat) {
		t.Fatal("dsx-site.sh no longer reads PID 1's start time from /proc/1/stat")
	}
	boot, uptime := filepath.Join(h.root, "boot_id"), filepath.Join(h.root, "uptime")
	h.write(boot, "boot-1\n")
	h.write(uptime, "1000.25 3000.50\n")
	h.write(filepath.Join(h.root, "init_stat"), initStatLine(77))
	replaced := strings.Replace(string(content), bootID, "readonly BOOT_ID="+boot+"\n", 1)
	replaced = strings.Replace(replaced, initStat, "readonly INIT_STAT="+filepath.Join(h.root, "init_stat")+"\n", 1)
	h.write(library, strings.Replace(replaced, uptimeFile, "readonly UPTIME="+uptime+"\n", 1))
	return h, library, boot, uptime
}

// initStatLine is a /proc/1/stat line whose start time (field 22) is start; the command name has a space and a
// parenthesis, as a command name may.
func initStatLine(start int) string {
	fields := []string{"1", "(sys (init) d)", "S"}
	for field := 4; field <= 21; field++ {
		fields = append(fields, "0")
	}
	return strings.Join(append(fields, fmt.Sprint(start), "0", "0"), " ") + "\n"
}

// The stubs record the site script each call runs, by its file name.
const recordCalls = `record() { local a; for a in "$@"; do [[ $a != */*.sh ]] || { printf '%s\n' "${a##*/}" >>"$CALLS"; return 0; }; done; }
as_operator() { record "$@"; }
bash() { record "$@"; }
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

// Acceptance runs the read-only site checks first, then the hardware contracts, and then gives the CSC's DPU BMC the
// site credential back, after the contract check's factory reset. It logs how long each step took.
func TestAcceptanceRunsTheContractsAfterTheSiteChecks(t *testing.T) {
	h, library, _, _ := checkHarness(t)
	calls := filepath.Join(h.root, "calls")
	out, err := runFunctions(t, h, library, recordCalls+"stage_acceptance", "CALLS="+calls)
	if err != nil {
		t.Fatalf("stage_acceptance: %v\n%s", err, out)
	}
	got := readCalls(t, calls)
	health, ssh := indexOf(got, "dsx-site-health-check.sh"), indexOf(got, "check-dsx-host-ssh-auth.sh")
	contracts, auth := indexOf(got, "check-dsx-new-hardware-contracts.sh"), indexOf(got, "configure-dsx-bmc-auth.sh")
	publish := indexOf(got, "publish-dsx-site-access.sh")
	if health < 0 || ssh < 0 || contracts <= health || contracts <= ssh || auth <= contracts || publish <= auth {
		t.Fatalf("acceptance order: %v", got)
	}
	mustContain(t, "the output", out, "[dsx-site-health-check.sh] [dsx-site] step dsx-site-health-check.sh: done in ",
		"step check-dsx-new-hardware-contracts.sh: done in ", "step configure-dsx-bmc-auth.sh: done in ")
	if !h.exists("markers/acceptance-checks") || !h.exists("markers/bringup-complete") {
		t.Fatal("acceptance did not record its checks and the bring-up")
	}
}

// A failed site check fails acceptance before the contracts, and nothing is recorded.
func TestAcceptanceFailsOnAFailedSiteCheck(t *testing.T) {
	h, library, _, _ := checkHarness(t)
	calls := filepath.Join(h.root, "calls")
	_ = os.Remove(filepath.Join(h.root, "work/dsx-site/markers/bringup-complete"))
	out, err := runFunctions(t, h, library, recordCalls+
		`as_operator() { record "$@"; [[ " $* " != *check-dsx-host-ssh-auth.sh* ]]; }`+"\nstage_acceptance", "CALLS="+calls)
	if err == nil {
		t.Fatalf("acceptance passed with a failed check:\n%s", out)
	}
	mustContain(t, "the output", out, "step check-dsx-host-ssh-auth.sh: failed after ", "check-dsx-host-ssh-auth.sh (exit 1)")
	if got := readCalls(t, calls); indexOf(got, "check-dsx-new-hardware-contracts.sh") >= 0 {
		t.Fatalf("the contracts ran after a failed check: %v", got)
	}
	if h.exists("markers/acceptance-checks") || h.exists("markers/bringup-complete") {
		t.Fatal("a failed acceptance recorded its checks")
	}
}

// An acceptance that does not finish leaves no record, also when its checks passed.
func TestAcceptanceRecordsItsChecksOnlyWhenItFinishes(t *testing.T) {
	h, library, _, _ := checkHarness(t)
	calls := filepath.Join(h.root, "calls")
	out, err := runFunctions(t, h, library, recordCalls+"drop_clean_page_cache() { return 1; }\nstage_acceptance",
		"CALLS="+calls, "DSX_SITE_HOST_MEMORY_HEADROOM=true")
	if err == nil {
		t.Fatalf("acceptance passed although its last step failed:\n%s", out)
	}
	if h.exists("markers/acceptance-checks") {
		t.Fatal("an acceptance that did not finish recorded its checks")
	}
}

// The first health run right after acceptance does not repeat acceptance's checks; every other health run runs them
// all, the contracts last and followed by the CSC BMC's site credential.
func TestHealthRepeatsAcceptanceChecksOnlyWhenTheyAreNotFresh(t *testing.T) {
	const checks = "dsx-site-health-check.sh check-dsx-host-ssh-auth.sh check-dsx-new-hardware-contracts.sh configure-dsx-bmc-auth.sh"
	h, library, boot, uptime := checkHarness(t)
	calls := filepath.Join(h.root, "calls")
	record := filepath.Join(h.root, "work/dsx-site/markers/acceptance-checks")
	accept := func() {
		t.Helper()
		if out, err := runFunctions(t, h, library, recordCalls+"stage_acceptance", "CALLS="+calls); err != nil {
			t.Fatalf("stage_acceptance: %v\n%s", err, out)
		}
		_ = readCalls(t, calls)
	}
	health := func(name string, want string, env ...string) {
		t.Helper()
		if env == nil {
			env = []string{"DSX_SITE_HEALTH_AFTER_DEPLOY=true"}
		}
		out, err := runFunctions(t, h, library, recordCalls+"stage_health", append(env, "CALLS="+calls)...)
		if err != nil {
			t.Fatalf("%s: stage_health: %v\n%s", name, err, out)
		}
		got := readCalls(t, calls)
		if want == "" {
			if len(got) != 0 {
				t.Errorf("%s: health ran %v", name, got)
			}
			mustContain(t, name, out, "passed in this deploy's acceptance")
		} else {
			for _, check := range strings.Fields(want) {
				if indexOf(got, check) < 0 {
					t.Errorf("%s: health did not run %s: %v", name, check, got)
				}
			}
			if indexOf(got, "configure-dsx-bmc-auth.sh") < indexOf(got, "check-dsx-new-hardware-contracts.sh") {
				t.Errorf("%s: the CSC BMC credential is not given back after the contracts: %v", name, got)
			}
		}
		if h.exists("markers/acceptance-checks") {
			t.Errorf("%s: health left the acceptance record for another run", name)
		}
	}

	accept()
	if got := readFile(t, record); got != "abc boot-1/77 1000\n" {
		t.Fatalf("acceptance record: %q", got)
	}
	health("right after acceptance", "")
	health("a second health run", checks)
	accept()
	health("a health run outside the deploy workflow", checks, "DSX_SITE_HEALTH_AFTER_DEPLOY=false")

	for name, change := range map[string]func(){
		"another asset digest": func() { h.write(record, strings.Replace(readFile(t, record), "abc ", "def ", 1)) },
		"another boot":         func() { h.write(boot, "boot-2\n") },
		"a restarted host container": func() {
			h.write(filepath.Join(h.root, "init_stat"), initStatLine(78))
		},
		"an old record":            func() { h.write(uptime, "1901.00 0.00\n") },
		"a record from the future": func() { h.write(uptime, "999.00 0.00\n") },
		"a damaged record":         func() { h.write(record, "abc\n") },
	} {
		h.write(boot, "boot-1\n")
		h.write(uptime, "1000.25 3000.50\n")
		h.write(filepath.Join(h.root, "init_stat"), initStatLine(77))
		accept()
		change()
		health(name, checks)
	}
	// A record 900 s old is still fresh.
	h.write(uptime, "1000.25 3000.50\n")
	accept()
	h.write(uptime, "1900.99 0.00\n")
	health("a record 900 s old", "")
}

// Any stage other than health removes acceptance's record, so a health run after it runs every check.
func TestOtherStagesRemoveTheAcceptanceRecord(t *testing.T) {
	h, library, _, _ := checkHarness(t)
	h.write(filepath.Join(h.root, "work/dsx-site/markers/acceptance-checks"), "abc boot-1 1\n")
	out, err := runFunctions(t, h, library,
		"select_vm_source() { :; }; select_csc_host_os() { :; }; select_stock_dpu_bmc() { :; }; stage_rack() { :; }; main rack")
	if err != nil {
		t.Fatalf("main rack: %v\n%s", err, out)
	}
	if h.exists("markers/acceptance-checks") {
		t.Fatal("the rack stage left acceptance's record")
	}
	mustContain(t, "the output", out, "stage rack: done in ")
}
