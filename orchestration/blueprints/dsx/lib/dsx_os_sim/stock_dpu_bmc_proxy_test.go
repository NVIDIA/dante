// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// stageSiteAssets writes the embedded assets/site tree to a directory, as the site archive lays it out.
func stageSiteAssets(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "site")
	err := fs.WalkDir(assets, "assets/site", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(dir, strings.TrimPrefix(name, "assets/site"))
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
	return dir
}

func runBash(t *testing.T, env []string, script string, args ...string) (string, error) {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is unavailable")
	}
	command := exec.Command(bash, append([]string{"-c", script, "test"}, args...)...)
	command.Env = append(os.Environ(), env...)
	output, err := command.CombinedOutput()
	return string(output), err
}

func TestStockDPUBMCUnitsHelper(t *testing.T) {
	site := stageSiteAssets(t)
	helper := filepath.Join(site, "stock-dpu-bmc-units.sh")
	script := `set -euo pipefail; . "$1"; stock_dpu_bmc_units | tr '\n' ' '
for unit in csc dhs dh dh2 dh3; do if stock_dpu_bmc_unit "$unit"; then printf '%s=stock ' "$unit"; fi; done`
	for _, test := range [][2]string{
		{"", ""},
		{"dh3", "dh3 dh3=stock "},
		{"dh3 dhs", "dh3 dhs dhs=stock dh3=stock "},
		{"dh2  dh ", "dh2 dh dh=stock dh2=stock "},
	} {
		units, want := test[0], test[1]
		out, err := runBash(t, []string{"DSX_SITE_STOCK_DPU_BMC_UNITS=" + units}, script, helper)
		if err != nil || out != want {
			t.Errorf("units %q: %q, %v; want %q", units, out, err, want)
		}
	}
	// A unit that is not a DPF unit fails the listing; the CSC's DPU is not provisioned by DPF.
	for _, units := range []string{"csc", "dh3 dh9"} {
		out, err := runBash(t, []string{"DSX_SITE_STOCK_DPU_BMC_UNITS=" + units}, script, helper)
		if err == nil || !strings.Contains(out, "is not a DPF unit") {
			t.Errorf("units %q: %q, %v; want a failure naming the unit", units, out, err)
		}
	}
	// Unset is the default site: nothing is stock.
	out, err := runBash(t, []string{"DSX_SITE_STOCK_DPU_BMC_UNITS="}, `set -euo pipefail; unset DSX_SITE_STOCK_DPU_BMC_UNITS
. "$1"; stock_dpu_bmc_units; if stock_dpu_bmc_unit dh3; then echo stock; fi; echo done`, helper)
	if err != nil || out != "done\n" {
		t.Errorf("unset: %q, %v", out, err)
	}
}

// The service root check sends no credential, needs a Redfish service root in the answer and the BMC's own MAC at
// the address.
func TestStockDPUBMCServiceRootCheck(t *testing.T) {
	site := stageSiteAssets(t)
	helper := filepath.Join(site, "stock-dpu-bmc-units.sh")
	bin := t.TempDir()
	record := filepath.Join(bin, "curl.args")
	for _, fake := range [][2]string{
		{"curl", "#!/bin/sh\nprintf '%s\\n' \"$@\" >\"$CURL_ARGS\"\n[ \"$CURL_FAIL\" = 1 ] && exit 22\nprintf '%s' \"$CURL_BODY\"\n"},
		{"ip", "#!/bin/sh\n[ \"$1 $2\" = \"neigh show\" ] && printf '%s\\n' \"$IP_NEIGH\"\n"},
	} {
		if err := os.WriteFile(filepath.Join(bin, fake[0]), []byte(fake[1]), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	root := `{"@odata.id":"/redfish/v1","RedfishVersion":"1.17.0","Managers":{"@odata.id":"/redfish/v1/Managers"}}`
	neighbor := "10.45.1.51 dev dh-oob lladdr 02:00:00:05:00:01 REACHABLE"
	script := `set -euo pipefail; . "$1"; stock_dpu_bmc_service_root dh3-dpu-bmc 10.45.1.51 02:00:00:05:00:01`
	run := func(body, neigh, fail string) (string, error) {
		return runBash(t, []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "CURL_ARGS=" + record, "CURL_BODY=" + body,
			"IP_NEIGH=" + neigh, "CURL_FAIL=" + fail}, script, helper)
	}
	if out, err := run(root, neighbor, ""); err != nil {
		t.Fatalf("a Redfish service at the BMC's MAC failed: %v: %s", err, out)
	}
	args, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	for _, credential := range []string{"--user", "--config", "-u\n", "--netrc", "Authorization"} {
		if strings.Contains(string(args), credential) {
			t.Errorf("the service root request carries a credential option %q: %q", credential, args)
		}
	}
	if !strings.HasSuffix(string(args), "\nhttps://10.45.1.51/redfish/v1\n") {
		t.Errorf("unexpected request: %q", args)
	}
	for _, test := range []struct{ name, body, neigh, fail, want string }{
		{"no service", root, neighbor, "1", "no Redfish service at 10.45.1.51"},
		{"not a root", `{"error":{"code":"Base.1.13.0.GeneralError"}}`, neighbor, "", "did not answer with a Redfish service root"},
		{"not JSON", "<html>", neighbor, "", "did not answer with a Redfish service root"},
		{"another MAC", root, "10.45.1.51 dev dh-oob lladdr 02:00:00:04:00:01 REACHABLE", "", "not the BMC's 02:00:00:05:00:01"},
		{"no neighbor", root, "", "", "is at no MAC"},
		{"upper case MAC", root, "10.45.1.51 dev dh-oob lladdr 02:00:00:05:00:01 STALE", "", ""},
	} {
		out, err := run(test.body, test.neigh, test.fail)
		if test.want == "" {
			if err != nil {
				t.Errorf("%s: %v: %s", test.name, err, out)
			}
			continue
		}
		if err == nil || !strings.Contains(out, test.want) {
			t.Errorf("%s: %q, %v; want a failure with %q", test.name, out, err, test.want)
		}
	}
}
