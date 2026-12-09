// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package dsx_os_sim

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
)

// destroyHarness runs the embedded dsx-site.sh destroy stage against stubbed host commands. The QEMU processes are
// real processes whose command lines look like vmctl's, so the stage's ownership check reads a real /proc.
type destroyHarness struct {
	t                  *testing.T
	root, state, stubs string
	pids               []string
}

func newDestroyHarness(t *testing.T, systemctl string) *destroyHarness {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is unavailable")
	}
	dir := t.TempDir()
	h := &destroyHarness{t: t, root: dir, state: filepath.Join(dir, "work/dsx-site/state"), stubs: filepath.Join(dir, "stubs")}
	for _, d := range []string{h.stubs, h.state, filepath.Join(dir, "work/dsx-site/markers"), filepath.Join(dir, "work/dsx-site/bin"),
		filepath.Join(dir, "work/dsx-site/source/dante-nico-vm/nico-local/dsx-site-roles"), filepath.Join(dir, "assets/site"),
		filepath.Join(dir, "inputs"), filepath.Join(dir, "home"), filepath.Join(dir, "other")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"dsx-site.sh", "catalog.sh", "site/dsx-parallel.sh"} {
		content, err := assets.ReadFile("assets/" + name)
		if err != nil {
			t.Fatal(err)
		}
		h.write(filepath.Join(dir, "assets", name), string(content))
	}
	for _, marker := range []string{"topology-abc", "bringup-complete", "rack-deployed"} {
		h.write(filepath.Join(dir, "work/dsx-site/markers", marker), "")
	}
	h.write(filepath.Join(dir, "work/dsx-site/source/dante-nico-vm/nico-local/dsx-site-roles/stack-csc.yaml"), "")
	// Every stack stop fails: the stage must then rely on what it can verify.
	h.write(filepath.Join(dir, "work/dsx-site/bin/vm"), "#!/bin/sh\nexit 1\n")
	h.write(filepath.Join(h.stubs, "id"), "#!/bin/sh\ncase \"$1\" in -gn) echo operator;; *) [ $# -eq 1 ] && echo 0 || echo 1000;; esac\n")
	h.write(filepath.Join(h.stubs, "getent"), fmt.Sprintf("#!/bin/sh\necho 'operator:x:1000:1000::%s:/bin/bash'\n", filepath.Join(dir, "home")))
	// as_operator: run the command after the "as_operator" argument, as the test user.
	h.write(filepath.Join(h.stubs, "sudo"), "#!/bin/bash\nwhile (($#)) && [[ $1 != as_operator ]]; do shift; done\nshift\nexec \"$@\"\n")
	h.write(filepath.Join(h.stubs, "pgrep"), fmt.Sprintf("#!/bin/sh\ncat %s 2>/dev/null\n", filepath.Join(dir, "pids")))
	h.write(filepath.Join(h.stubs, "systemctl"), "#!/bin/bash\n"+systemctl)
	return h
}

func (h *destroyHarness) write(name, content string) {
	h.t.Helper()
	if err := os.WriteFile(name, []byte(content), 0o755); err != nil {
		h.t.Fatal(err)
	}
}

// qemu starts a process named qemu-system-aarch64 that holds a file in dir open, as a guest holds its disk.
func (h *destroyHarness) qemu(dir string) *exec.Cmd {
	h.t.Helper()
	tail, err := exec.LookPath("tail")
	if err != nil {
		h.t.Skip("tail is unavailable")
	}
	binary := filepath.Join(h.root, "qemu-system-aarch64")
	if _, err := os.Stat(binary); err != nil {
		content, err := os.ReadFile(tail)
		if err != nil {
			h.t.Fatal(err)
		}
		h.write(binary, string(content))
	}
	disk := filepath.Join(dir, "disk.qcow2")
	h.write(disk, "")
	command := exec.Command(binary, "-f", disk)
	if err := command.Start(); err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { _ = command.Process.Kill(); _, _ = command.Process.Wait() })
	h.pids = append(h.pids, fmt.Sprint(command.Process.Pid))
	h.write(filepath.Join(h.root, "pids"), strings.Join(h.pids, "\n")+"\n")
	return command
}

func (h *destroyHarness) destroy(purge bool, environment ...string) (string, error) {
	command := exec.Command("bash", filepath.Join(h.root, "assets/dsx-site.sh"), "destroy")
	command.Env = append([]string{
		"PATH=" + h.stubs + ":" + os.Getenv("PATH"),
		"DSX_SITE_WORK_DIR=" + filepath.Join(h.root, "work"), "DSX_SITE_INPUTS_DIR=" + filepath.Join(h.root, "inputs"),
		"DSX_SITE_ASSETS_DIR=" + filepath.Join(h.root, "assets"), "DSX_SITE_ASSETS_SHA256=abc",
		"DSX_SITE_OPERATOR=operator", fmt.Sprintf("DSX_SITE_PURGE=%t", purge),
	}, environment...)
	var output bytes.Buffer
	command.Stdout, command.Stderr = &output, &output
	err := command.Run()
	return output.String(), err
}

func (h *destroyHarness) exists(name string) bool {
	_, err := os.Stat(filepath.Join(h.root, "work/dsx-site", name))
	return err == nil
}

func running(command *exec.Cmd) bool {
	done := make(chan struct{})
	go func() { _, _ = command.Process.Wait(); close(done) }()
	select {
	case <-done:
		return false
	case <-time.After(300 * time.Millisecond):
		return command.Process.Signal(syscall.Signal(0)) == nil
	}
}

const systemctlAbsentUnits = `case "$*" in
  *"show --property LoadState"*) echo not-found;;
  *is-active*) exit 3;;
esac
exit 0
`

// A teardown whose stop operations all fail must fail, and must keep the stage markers and the state, also with purge.
func TestDestroyFailsWhenNothingStops(t *testing.T) {
	h := newDestroyHarness(t, `case "$*" in
  *"show --property LoadState"*) echo loaded; exit 0;;
  *is-active*) exit 0;;
esac
exit 1
`)
	output, err := h.destroy(true)
	if err == nil {
		t.Fatalf("destroy succeeded although no unit stopped:\n%s", output)
	}
	for _, name := range []string{"markers/bringup-complete", "markers/topology-abc", "markers/rack-deployed", "state"} {
		if !h.exists(name) {
			t.Errorf("%s was removed by a failed teardown:\n%s", name, output)
		}
	}
	if !strings.Contains(output, "is still running") || !strings.Contains(output, "teardown did not finish") {
		t.Errorf("unexpected output:\n%s", output)
	}
}

// Teardown stops this simulator's leftover guests, by their state directory, and leaves the operator's other guests
// and the shared VM daemon alone.
func TestDestroyStopsOnlyThisSimulatorsGuests(t *testing.T) {
	h := newDestroyHarness(t, `case "$*" in
  *"stop vm-daemon.service"*) echo "the VM daemon must not be stopped" >&2; exit 1;;
esac
`+systemctlAbsentUnits)
	mine, other := h.qemu(h.state), h.qemu(filepath.Join(h.root, "other"))
	output, err := h.destroy(false)
	if err != nil {
		t.Fatalf("destroy failed: %v\n%s", err, output)
	}
	if running(mine) {
		t.Errorf("this simulator's guest is still running:\n%s", output)
	}
	if !running(other) {
		t.Errorf("another workload's guest was stopped:\n%s", output)
	}
	if h.exists("markers/bringup-complete") || h.exists("markers/rack-deployed") || !h.exists("state") {
		t.Errorf("markers or state are wrong after a successful teardown:\n%s", output)
	}
}

// A purge needs the shared VM daemon stopped. With another workload's guest on that daemon, the purge is refused and
// the state is kept.
func TestDestroyRefusesPurgeWhileDaemonServesOthers(t *testing.T) {
	h := newDestroyHarness(t, `case "$*" in
  *"--user is-active"*) exit 0;;
  *"stop vm-daemon.service"*) echo "the VM daemon must not be stopped" >&2; exit 1;;
esac
`+systemctlAbsentUnits)
	other := h.qemu(filepath.Join(h.root, "other"))
	output, err := h.destroy(true)
	if err == nil {
		t.Fatalf("purge succeeded while the VM daemon serves another guest:\n%s", output)
	}
	if !running(other) || !h.exists("state") || !h.exists("markers/bringup-complete") {
		t.Errorf("a refused purge changed the host:\n%s", output)
	}
	if !strings.Contains(output, "runs other guests") {
		t.Errorf("unexpected output:\n%s", output)
	}
}

// The followers of a site with stock DPU BMC firmware, the pending boot replay and the DPU BMC proxy with its address
// follower keep running the operator's vm: the teardown stops and removes them before the stacks go down, and leaves
// a host without them alone.
func TestDestroyRemovesTheFollowerUnits(t *testing.T) {
	all := []string{"dsx-dpu-power-follow.service", "dsx-site-dpu-host-key.timer", "dsx-site-dpu-host-key.service",
		"dsx-site-pending-boot-replay.timer", "dsx-site-pending-boot-replay.service",
		"dsx-dpu-bmc-proxy-follow.timer", "dsx-dpu-bmc-proxy-follow.service", "dsx-dpu-bmc-proxy.service"}
	for _, test := range []struct {
		name      string
		installed []string
		active    string
		vm        bool
		wantErr   bool
	}{
		{"all installed", all, "", true, false},
		{"none installed", nil, "", true, false},
		{"only the replay", all[3:5], "", true, false},
		{"only the proxy", all[5:], "", true, false},
		{"a follower does not stop", all, "dsx-dpu-power-follow.service", true, true},
		{"no vm binary", all, "", false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := newDestroyHarness(t, systemctlAbsentUnits)
			calls, units := filepath.Join(h.root, "calls"), filepath.Join(h.root, "units")
			if err := os.MkdirAll(units, 0o755); err != nil {
				t.Fatal(err)
			}
			h.write(filepath.Join(h.stubs, "systemctl"), fmt.Sprintf(`#!/bin/bash
echo "systemctl $*" >>%q
case "$*" in
  *"show --property LoadState"*) echo not-found;;
  "is-active --quiet "%q) exit 0;;
  *is-active*) exit 3;;
esac
exit 0
`, calls, test.active))
			vm := filepath.Join(h.root, "work/dsx-site/bin/vm")
			if test.vm {
				h.write(vm, fmt.Sprintf("#!/bin/sh\necho \"vm $*\" >>%q\nexit 0\n", calls))
			} else if err := os.Remove(vm); err != nil {
				t.Fatal(err)
			}
			for _, unit := range test.installed {
				h.write(filepath.Join(units, unit), "")
			}
			command := exec.Command("bash", filepath.Join(h.root, "assets/dsx-site.sh"), "destroy")
			command.Env = []string{
				"PATH=" + h.stubs + ":" + os.Getenv("PATH"),
				"DSX_SITE_WORK_DIR=" + filepath.Join(h.root, "work"), "DSX_SITE_INPUTS_DIR=" + filepath.Join(h.root, "inputs"),
				"DSX_SITE_ASSETS_DIR=" + filepath.Join(h.root, "assets"), "DSX_SITE_ASSETS_SHA256=abc",
				"DSX_SITE_OPERATOR=operator", "DSX_SITE_PURGE=false", "DSX_SITE_SYSTEMD_DIR=" + units,
			}
			output, err := command.CombinedOutput()
			if (err != nil) != test.wantErr {
				t.Fatalf("destroy: err=%v, want error %t:\n%s", err, test.wantErr, output)
			}
			recorded, _ := os.ReadFile(calls)
			log := string(recorded)
			down := strings.Index(log, "vm stack down")
			if test.vm && down < 0 {
				t.Fatalf("the stacks were not stopped:\n%s", log)
			}
			for _, unit := range all {
				_, statErr := os.Stat(filepath.Join(units, unit))
				stop := strings.Index(log, "systemctl disable --now "+unit)
				installed := strings.Contains(" "+strings.Join(test.installed, " ")+" ", " "+unit+" ")
				switch {
				case !installed:
					if strings.Contains(log, unit) {
						t.Errorf("%s is not installed and must not be touched:\n%s", unit, log)
					}
				case stop < 0 || (test.vm && stop > down):
					t.Errorf("%s must be stopped and disabled before the stacks go down:\n%s", unit, log)
				case unit == test.active:
					if statErr != nil || !strings.Contains(string(output), "ERROR: "+unit+" was not removed") {
						t.Errorf("%s still runs: its unit must stay and the error must name it:\n%s", unit, output)
					}
				case statErr == nil:
					t.Errorf("%s was not removed:\n%s", unit, output)
				}
			}
			if reloaded := strings.Contains(log, "systemctl daemon-reload"); reloaded != (len(test.installed) > 0) {
				t.Errorf("systemd reloaded: %t, with %d units installed:\n%s", reloaded, len(test.installed), log)
			}
			if h.exists("markers/bringup-complete") != test.wantErr {
				t.Errorf("the markers are kept only when the teardown fails (error %t):\n%s", test.wantErr, output)
			}
		})
	}
}

// siteUnitsHarness is a host with every site unit that the deploy installs outside the simulator's directory, and what
// those units leave on the host: the proxy's DNAT rules, the tenant routes, the DHCP and DNS configuration. The host
// commands are stubs that record their calls.
type siteUnitsHarness struct {
	*destroyHarness
	calls, units, etc string
}

var siteServiceUnits = []string{"dsx-site-tenant-route.service", "dsx-site-dh-tenant-dns.service", "dsx-site-dh-dns.service",
	"dsx-site-dns.service", "dsx-site-dante-dhcp.service"}

var siteConfigurationFiles = []string{"dsx-site-dante-dhcp.conf", "dsx-site-dhcp-site.conf", "dsx-site-dhcp-site.conf.local",
	"dsx-site-dhcp-dh.conf", "dsx-site-dhcp-dh.conf.local", "dsx-site-dns.conf", "dsx-site-dh-dns.conf",
	"dsx-site-dh-tenant-dns.conf"}

func newSiteUnitsHarness(t *testing.T, installed bool, active, failing string) *siteUnitsHarness {
	t.Helper()
	d := newDestroyHarness(t, systemctlAbsentUnits)
	h := &siteUnitsHarness{d, filepath.Join(d.root, "calls"), filepath.Join(d.root, "units"), filepath.Join(d.root, "etc")}
	for _, dir := range []string{h.units, h.etc} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	h.write(filepath.Join(h.stubs, "systemctl"), fmt.Sprintf(`#!/bin/bash
echo "systemctl $*" >>%q
case "$*" in
  *"show --property LoadState"*) echo not-found;;
  "is-active --quiet "%q) exit 0;;
  *is-active*) exit 3;;
esac
exit 0
`, h.calls, active))
	h.write(filepath.Join(h.root, "work/dsx-site/bin/vm"), fmt.Sprintf("#!/bin/sh\necho \"vm $*\" >>%q\nexit 0\n", h.calls))
	// The proxy's two rules, one of them for an address its follower moved it to, and rules of other owners.
	h.write(filepath.Join(h.stubs, "iptables"), fmt.Sprintf(`#!/bin/bash
echo "iptables $*" >>%q
[[ %q != iptables ]] || exit 1
[[ "$*" == "-t nat -S PREROUTING" ]] || exit 0
cat <<'RULES'
-P PREROUTING ACCEPT
-A PREROUTING -d 10.45.1.31/32 -p tcp -m tcp --dport 443 -j DNAT --to-destination 10.45.1.1:18443
-A PREROUTING -d 10.44.1.150/32 -p tcp -m tcp --dport 443 -j DNAT --to-destination 10.44.1.1:18445
-A PREROUTING -d 10.45.1.41/32 -p tcp -m tcp --dport 443 -j DNAT --to-destination 10.45.1.1:18444
-A PREROUTING -d 192.0.2.7/32 -p tcp -m tcp --dport 443 -j DNAT --to-destination 192.0.2.1:8443
RULES
`, h.calls, failing))
	// The tenant routes through the fabric router, between routes of other owners.
	h.write(filepath.Join(h.stubs, "ip"), fmt.Sprintf(`#!/bin/bash
echo "ip $*" >>%q
[[ %q != ip ]] || exit 1
case "$*" in
  "-4 route show") cat <<'ROUTES'
default via 192.0.2.1 dev eth0
10.44.0.0/24 dev site-admin proto kernel scope link src 10.44.0.1
10.45.0.0/25 via 10.44.0.254 dev site-admin mtu 1450
10.46.0.0/16 via 10.44.0.254 dev site-admin src 10.44.0.253 mtu 1450
198.51.100.0/24 via 10.44.0.25 dev site-admin
ROUTES
    ;;
  "-o -4 address show to 10.44.0.253/32") echo "7: site-admin    inet 10.44.0.253/32 scope global site-admin";;
esac
exit 0
`, h.calls, failing))
	if !installed {
		return h
	}
	for _, unit := range append([]string{"dsx-dpu-bmc-proxy-follow.timer", "dsx-dpu-bmc-proxy-follow.service",
		"dsx-dpu-bmc-proxy.service"}, siteServiceUnits...) {
		h.write(filepath.Join(h.units, unit), "")
	}
	if err := os.MkdirAll(filepath.Join(h.units, "dsx-site-dns.service.d"), 0o755); err != nil {
		t.Fatal(err)
	}
	h.write(filepath.Join(h.units, "dsx-site-dns.service.d/10-dpf-resolver.conf"), "")
	for _, name := range append([]string{"hosts"}, siteConfigurationFiles...) {
		h.write(filepath.Join(h.etc, name), "")
	}
	// The proxy's configuration as configure-dsx-dpu-bmc-proxy.sh writes it: the unit with listener 18444 runs stock
	// firmware and is not in it.
	h.write(filepath.Join(h.state, "dpu-bmc-proxy.json"), `{
  "stateDir": "state",
  "bmcs": [
    {
      "name": "dh-dpu-bmc",
      "address": "10.45.1.31",
      "listen": "10.45.1.1:18443",
      "mac": "02:00:00:03:00:01"
    },
    {
      "name": "dhs-dpu-bmc",
      "listen": "10.44.1.1:18445"
    }
  ]
}
`)
	return h
}

func (h *siteUnitsHarness) run() (string, string, error) {
	_ = os.Remove(h.calls)
	output, err := h.destroy(false, "DSX_SITE_SYSTEMD_DIR="+h.units, "DSX_SITE_ETC_DIR="+h.etc)
	recorded, _ := os.ReadFile(h.calls)
	return output, string(recorded), err
}

func (h *siteUnitsHarness) present(dir, name string) bool {
	_, err := os.Stat(filepath.Join(dir, name))
	return err == nil
}

// The deploy leaves the DPU BMC proxy, the bootstrap DHCP, the relay DNS and the tenant routes on the host as systemd
// units. The teardown stops, disables and removes them: the DHCP, the DNS and the routes only after the stacks went
// down, because the guests use them while they stop. It also takes back what the units put on the host, and nothing
// that belongs to somebody else. A second teardown finds nothing left and passes.
func TestDestroyRemovesTheSiteUnits(t *testing.T) {
	h := newSiteUnitsHarness(t, true, "", "")
	output, log, err := h.run()
	if err != nil {
		t.Fatalf("destroy failed: %v\n%s", err, output)
	}
	down := strings.LastIndex(log, "vm stack down")
	if down < 0 {
		t.Fatalf("the stacks were not stopped:\n%s", log)
	}
	for _, unit := range []string{"dsx-dpu-bmc-proxy-follow.timer", "dsx-dpu-bmc-proxy-follow.service", "dsx-dpu-bmc-proxy.service"} {
		if stop := strings.Index(log, "systemctl disable --now "+unit); stop < 0 || stop > down {
			t.Errorf("%s must be stopped and disabled before the stacks go down:\n%s", unit, log)
		}
	}
	if strings.Index(log, "disable --now dsx-dpu-bmc-proxy-follow.timer") > strings.Index(log, "disable --now dsx-dpu-bmc-proxy.service") {
		t.Errorf("the proxy's follower restarts the proxy and must stop before it:\n%s", log)
	}
	for _, unit := range siteServiceUnits {
		if stop := strings.Index(log, "systemctl disable --now "+unit); stop < down {
			t.Errorf("%s must be stopped and disabled, after the stacks went down:\n%s", unit, log)
		}
	}
	entries, _ := os.ReadDir(h.units)
	for _, entry := range entries {
		t.Errorf("%s was not removed from the unit directory:\n%s", entry.Name(), output)
	}
	for _, name := range siteConfigurationFiles {
		if h.present(h.etc, name) {
			t.Errorf("%s was not removed:\n%s", name, output)
		}
	}
	if !h.present(h.etc, "hosts") || !h.present(h.state, "dpu-bmc-proxy.json") {
		t.Errorf("the teardown removed a file that is not a site unit's configuration, or state without a purge:\n%s", output)
	}
	for _, want := range []string{
		"iptables -t nat -D PREROUTING -d 10.45.1.31/32 -p tcp -m tcp --dport 443 -j DNAT --to-destination 10.45.1.1:18443\n",
		"iptables -t nat -D PREROUTING -d 10.44.1.150/32 -p tcp -m tcp --dport 443 -j DNAT --to-destination 10.44.1.1:18445\n",
		"ip route del 10.45.0.0/25 via 10.44.0.254\n", "ip route del 10.46.0.0/16 via 10.44.0.254\n",
		"ip address del 10.44.0.253/32 dev site-admin\n",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("missing call %q:\n%s", want, log)
		}
	}
	if got := strings.Count(log, "iptables -t nat -D"); got != 2 {
		t.Errorf("%d DNAT rules were deleted, want only the 2 of the proxy's configuration:\n%s", got, log)
	}
	if got := strings.Count(log, "ip route del"); got != 2 {
		t.Errorf("%d routes were deleted, want only the 2 through the fabric router:\n%s", got, log)
	}
	if strings.Index(log, "ip route del") < down {
		t.Errorf("the tenant routes must stay until the stacks went down:\n%s", log)
	}
	if h.exists("markers/bringup-complete") {
		t.Errorf("the markers were kept by a successful teardown:\n%s", output)
	}

	output, log, err = h.run()
	if err != nil {
		t.Fatalf("a second destroy failed: %v\n%s", err, output)
	}
	for _, call := range []string{"disable --now", "daemon-reload", "\niptables ", "\nip "} {
		if strings.Contains("\n"+log, call) {
			t.Errorf("a second destroy has nothing to remove, but ran %q:\n%s", call, log)
		}
	}
}

// A host that never had the site units is not touched: no unit is stopped, and no rule, route or file is looked at.
func TestDestroyLeavesAHostWithoutTheSiteUnitsAlone(t *testing.T) {
	h := newSiteUnitsHarness(t, false, "", "")
	h.write(filepath.Join(h.etc, "dsx-site-dns.conf"), "")
	output, log, err := h.run()
	if err != nil {
		t.Fatalf("destroy failed: %v\n%s", err, output)
	}
	for _, call := range []string{"disable --now", "daemon-reload", "\niptables ", "\nip "} {
		if strings.Contains("\n"+log, call) {
			t.Errorf("the host has no site unit, but the teardown ran %q:\n%s", call, log)
		}
	}
	if !h.present(h.etc, "dsx-site-dns.conf") {
		t.Errorf("a file was removed without its unit:\n%s", output)
	}
}

// A unit that does not stop, or whose rules or routes cannot be taken back, keeps its unit file, which marks the host
// for the next teardown. The teardown reports the unit, fails and keeps the markers; the other units still go.
func TestDestroyKeepsASiteUnitItCannotRemove(t *testing.T) {
	for _, test := range []struct {
		name, active, failing, kept string
	}{
		{"the DHCP does not stop", "dsx-site-dante-dhcp.service", "", "dsx-site-dante-dhcp.service"},
		{"the proxy's DNAT cannot be removed", "", "iptables", "dsx-dpu-bmc-proxy.service"},
		{"the tenant routes cannot be removed", "", "ip", "dsx-site-tenant-route.service"},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := newSiteUnitsHarness(t, true, test.active, test.failing)
			output, log, err := h.run()
			if err == nil {
				t.Fatalf("destroy succeeded:\n%s", output)
			}
			if !strings.Contains(output, "ERROR: "+test.kept+" was not removed") {
				t.Errorf("the error must name %s:\n%s", test.kept, output)
			}
			entries, _ := os.ReadDir(h.units)
			if len(entries) != 1 || entries[0].Name() != test.kept {
				t.Errorf("only %s must stay in the unit directory, got %v:\n%s", test.kept, entries, output)
			}
			if test.active != "" && !h.present(h.etc, "dsx-site-dante-dhcp.conf") {
				t.Errorf("the configuration of a DHCP that still runs was removed:\n%s", output)
			}
			if !h.exists("markers/bringup-complete") || !strings.Contains(log, "vm stack down") {
				t.Errorf("a failed teardown keeps the markers and still stops the stacks:\n%s\n%s", output, log)
			}
		})
	}
}

// The teardown names the units and the two addresses that the site scripts install. A unit that a script adds, or an
// address that it changes, must reach the teardown too.
func TestDestroyKnowsEverySiteUnitOfTheDeploy(t *testing.T) {
	read := func(name string) string {
		content, err := assets.ReadFile("assets/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}
	script := read("dsx-site.sh")
	start, end := strings.Index(script, "\nremove_site_unit_leftovers() {"), strings.Index(script, "\nreadonly ALL_STAGES=")
	if start < 0 || end < start {
		t.Fatal("dsx-site.sh has no teardown")
	}
	teardown := script[start:end]
	unit := regexp.MustCompile(`dsx-[a-z0-9-]+\.(?:service|timer)`)
	for _, installer := range []string{"configure-dsx-dpu-bmc-proxy.sh", "configure-dsx-site-dhcp.sh", "handoff-dsx-dhcp.sh",
		"configure-dsx-dpu-power-follow.sh", "configure-dsx-dpu-host-key-follow.sh", "configure-dsx-pending-boot-replay.sh"} {
		for _, name := range unit.FindAllString(read("site/"+installer), -1) {
			if !strings.Contains(teardown, name) {
				t.Errorf("%s installs %s, which the teardown does not remove", installer, name)
			}
		}
	}
	router := read("site/configure-dsx-fabric-router.sh")
	for _, want := range []string{"dsx-site-tenant-route.service", "router_admin=10.44.0.254", "operator_src=10.44.0.253"} {
		if !strings.Contains(router, want) || !strings.Contains(teardown, want) {
			t.Errorf("configure-dsx-fabric-router.sh and the teardown must both name %s", want)
		}
	}
}

// A deploy without a stock unit must reach the power follower's own removal path, so that a follower of an earlier
// deploy (observe or enforce) does not keep acting on the same machine names. The host key follower and the pending
// boot replay are configured on every deploy and remove themselves there.
func TestDeployConfiguresTheFollowersWithoutAStockUnitToo(t *testing.T) {
	content, err := assets.ReadFile("assets/dsx-site.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := string(content)
	for _, call := range []string{
		"  step configure-dsx-dpu-power-follow.sh \\\n" +
			`    as_operator bash "$ASSETS/configure-dsx-dpu-power-follow.sh" "$STOCK_DPU_BMC_POWER_FOLLOW" $STOCK_DPU_BMC_UNITS` + "\n",
		`  step configure-dsx-dpu-host-key-follow.sh as_operator bash "$ASSETS/configure-dsx-dpu-host-key-follow.sh"` + "\n",
		`  step configure-dsx-pending-boot-replay.sh as_operator bash "$ASSETS/configure-dsx-pending-boot-replay.sh" install` + "\n",
	} {
		at := strings.Index(script, call)
		if at < 0 {
			t.Errorf("the deploy does not run, as a statement of its own: %s", call)
			continue
		}
		before := strings.TrimRight(script[:at], "\n")
		if previous := before[strings.LastIndex(before, "\n")+1:]; strings.HasSuffix(previous, "||") || strings.HasSuffix(previous, "&&") {
			t.Errorf("the call is guarded by %q: a deploy without a stock unit would skip its removal path", previous)
		}
	}
}
