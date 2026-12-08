// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// fakeBMCIP models the ip commands dsx-bmc-reset-network.sh runs in a BMC guest. The NIC's global addresses are the
// lines of $FAKE/addresses, in `ip -o` form; taking the link down or flushing it removes them, as the kernel does.
// Every state-changing command is appended to $FAKE/calls.
const fakeBMCIP = `#!/bin/sh
case "$*" in
  "-4 -o address show dev eth9 scope global") cat "$FAKE/addresses" 2>/dev/null || true ;;
  "link set dev eth9 down") echo "link down" >>"$FAKE/calls"; : >"$FAKE/addresses" ;;
  "link set dev eth9 up") echo "link up" >>"$FAKE/calls" ;;
  "-4 address flush dev eth9 scope global") echo "flush" >>"$FAKE/calls"; : >"$FAKE/addresses" ;;
  *) echo "ip: unexpected command: $*" >&2; exit 1 ;;
esac
`

// fakeBMCNetworkctl models systemd-networkd for the BMC NIC: status names the NIC's network file, and reconfigure
// starts a new DHCP client, which gets the lease in $FAKE/offer when the DHCP server answers (the file exists).
const fakeBMCNetworkctl = `#!/bin/sh
case "$*" in
  "status eth9") printf '     Link File: /usr/lib/systemd/network/99-default.link\n  Network File: %s\n' "$FAKE/bmc.network" ;;
  "reconfigure eth9")
    echo "reconfigure" >>"$FAKE/calls"
    if [ -f "$FAKE/offer" ]; then cat "$FAKE/offer" >"$FAKE/addresses"; fi ;;
  *) echo "networkctl: unexpected command: $*" >&2; exit 1 ;;
esac
`

const (
	bmcDHCPNetwork   = "[Match]\nMACAddress=02:00:00:03:00:01\n\n[Network]\nDHCP=ipv4\nLinkLocalAddressing=ipv6\n"
	bmcStaticNetwork = "[Match]\nMACAddress=02:00:00:03:00:01\n\n[Network]\nAddress=10.45.1.31/24\n"
	bmcLease         = "2: eth9    inet 10.45.1.31/24 metric 1024 brd 10.45.1.255 scope global dynamic eth9\\       valid_lft 3000sec preferred_lft 3000sec\n"
	// What a saved BMC state must never leak into the service's output or record.
	bmcAccountMarker = "do-not-leak-this-password-hash"
)

// bmcGuest is a BMC guest as dsx-bmc-reset-network.sh sees it: bmc-mock's saved state, the BMC NIC and its
// addressing, and the service's own record directory.
type bmcGuest struct {
	t    *testing.T
	fake string
	dir  string
}

func newBMCGuest(t *testing.T, network string) *bmcGuest {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh is unavailable")
	}
	dir := t.TempDir()
	guest := &bmcGuest{t: t, fake: filepath.Join(dir, "fake"), dir: dir}
	for _, path := range []string{guest.fake, filepath.Join(dir, "bin"), filepath.Join(dir, "net", "eth9"),
		filepath.Join(dir, "net", "lo")} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	guest.write("bin/ip", fakeBMCIP, 0o755)
	guest.write("bin/networkctl", fakeBMCNetworkctl, 0o755)
	guest.write("service.sh", readAsset(t, "assets/site/dsx-bmc-reset-network.sh"), 0o755)
	guest.write("net/eth9/address", "02:00:00:03:00:01\n", 0o644)
	guest.write("net/lo/address", "00:00:00:00:00:00\n", 0o644)
	guest.write("environment", "BMC_MAC=02:00:00:03:00:01\nBMC_MACHINE_ROLE=dpu\n", 0o644)
	guest.write("fake/bmc.network", network, 0o644)
	guest.write("fake/addresses", bmcLease, 0o644)
	guest.write("fake/offer", bmcLease, 0o644)
	return guest
}

func (g *bmcGuest) write(name, content string, mode os.FileMode) {
	g.t.Helper()
	if err := os.WriteFile(filepath.Join(g.dir, name), []byte(content), mode); err != nil {
		g.t.Fatal(err)
	}
}

func (g *bmcGuest) read(name string) string {
	g.t.Helper()
	content, err := os.ReadFile(filepath.Join(g.dir, name))
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		g.t.Fatal(err)
	}
	return string(content)
}

// save writes bmc-mock's state as its VM backend does, with the factory reset count when one is given.
func (g *bmcGuest) save(generation string) {
	g.t.Helper()
	state := `{"version":3,"accounts":[{"name":"root","hash":"` + bmcAccountMarker + `"}],` + generation +
		`"uefi_passwords":{}}`
	g.write("accounts.json", state, 0o600)
}

// pass runs the service for one read of the saved state and returns what it printed.
func (g *bmcGuest) pass(extra ...string) string {
	g.t.Helper()
	command := exec.Command("sh", filepath.Join(g.dir, "service.sh"))
	command.Env = append([]string{
		"PATH=" + filepath.Join(g.dir, "bin") + string(os.PathListSeparator) + os.Getenv("PATH"),
		"FAKE=" + g.fake,
		"DSX_BMC_STATE_FILE=" + filepath.Join(g.dir, "accounts.json"),
		"DSX_BMC_RESET_NETWORK_DIR=" + filepath.Join(g.dir, "record"),
		"DSX_BMC_ENVIRONMENT=" + filepath.Join(g.dir, "environment"),
		"DSX_BMC_NET_DIR=" + filepath.Join(g.dir, "net"),
		"DSX_BMC_RESET_NETWORK_POLL=0", "DSX_BMC_RESET_NETWORK_GRACE=0", "DSX_BMC_RESET_NETWORK_OUTAGE=0",
		"DSX_BMC_RESET_NETWORK_LEASE_WAIT=1", "DSX_BMC_RESET_NETWORK_PASSES=1",
	}, extra...)
	out, err := command.CombinedOutput()
	if err != nil {
		g.t.Fatalf("dsx-bmc-reset-network.sh failed: %v: %s", err, out)
	}
	if strings.Contains(string(out), bmcAccountMarker) || strings.Contains(g.read("record/events.log"), bmcAccountMarker) {
		g.t.Fatal("the service printed or recorded account data from the BMC's saved state")
	}
	return string(out)
}

func (g *bmcGuest) calls() []string {
	calls := strings.Fields(strings.ReplaceAll(g.read("fake/calls"), "link ", "link-"))
	if len(calls) == 0 {
		return nil
	}
	return calls
}

func (g *bmcGuest) events() []string {
	content := strings.TrimSpace(g.read("record/events.log"))
	if content == "" {
		return nil
	}
	return strings.Split(content, "\n")
}

func (g *bmcGuest) baseline() string { return strings.TrimSpace(g.read("record/generation")) }

// A factory reset of a BMC on DHCP takes the NIC down, drops its lease and starts a new DHCP client, once.
func TestBMCResetNetworkRestartsDHCPOncePerFactoryReset(t *testing.T) {
	guest := newBMCGuest(t, bmcDHCPNetwork)
	guest.save(`"factory_reset_generation":3,`)
	guest.pass()
	if got := guest.calls(); got != nil || guest.baseline() != "3" || guest.events() != nil {
		t.Fatalf("first read acted on an earlier reset: calls %q, baseline %q, events %q", got, guest.baseline(), guest.events())
	}

	guest.save(`"factory_reset_generation": 4,`)
	out := guest.pass()
	if want := []string{"link-down", "flush", "link-up", "reconfigure"}; !reflect.DeepEqual(guest.calls(), want) {
		t.Fatalf("calls %q, want %q", guest.calls(), want)
	}
	events := guest.events()
	if len(events) != 1 {
		t.Fatalf("events %q, want one", events)
	}
	stamp := `\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z`
	// The fake DHCP server answers inside reconfigure, so the NIC holds the new lease when the service looks.
	want := regexp.MustCompile(`^generation=4 seen=` + stamp + ` interface=eth9 addressing=dhcp action=dhcp-restart` +
		` before=10\.45\.1\.31/24 down=` + stamp + ` up=` + stamp +
		` after-restart=10\.45\.1\.31/24 lease=10\.45\.1\.31/24 lease-checked=` + stamp + `$`)
	if !want.MatchString(events[0]) {
		t.Fatalf("event %q", events[0])
	}
	if !strings.Contains(out, "factory reset 4: eth9 down") || guest.baseline() != "4" {
		t.Fatalf("output %q, baseline %q", out, guest.baseline())
	}

	// The same count again, as after any other change to the saved state (a new password, a restart).
	guest.save(`"factory_reset_generation":4,`)
	guest.pass()
	if len(guest.calls()) != 4 || len(guest.events()) != 1 {
		t.Fatalf("acted again without a new reset: calls %q, events %q", guest.calls(), guest.events())
	}
}

// With the lease gone and no answer from the DHCP server, the NIC is left without an address: what follows from it
// is a new DHCP request, not a renewal. The service records that and still counts the reset as handled.
func TestBMCResetNetworkLeavesNoLeaseToRenew(t *testing.T) {
	guest := newBMCGuest(t, bmcDHCPNetwork)
	guest.save(`"factory_reset_generation":0,`)
	guest.pass()
	if err := os.Remove(filepath.Join(guest.fake, "offer")); err != nil {
		t.Fatal(err)
	}
	guest.save(`"factory_reset_generation":1,`)
	out := guest.pass()
	events := guest.events()
	if len(events) != 1 || !strings.Contains(events[0], " before=10.45.1.31/24 ") ||
		!strings.Contains(events[0], " after-restart=none lease=none ") {
		t.Fatalf("events %q", events)
	}
	if guest.read("fake/addresses") != "" || !strings.Contains(out, "eth9 has no lease after 1s") || guest.baseline() != "1" {
		t.Fatalf("addresses %q, output %q, baseline %q", guest.read("fake/addresses"), out, guest.baseline())
	}
}

// On the simulator's bootstrap static addressing there is no DHCP client to restart: the NIC is not touched.
func TestBMCResetNetworkLeavesStaticAddressing(t *testing.T) {
	guest := newBMCGuest(t, bmcStaticNetwork)
	guest.write("fake/addresses", strings.Replace(bmcLease, " dynamic", "", 1), 0o644)
	guest.save(`"factory_reset_generation":7,`)
	guest.pass()
	guest.save(`"factory_reset_generation":8,`)
	out := guest.pass()
	events := guest.events()
	if guest.calls() != nil || len(events) != 1 ||
		!strings.Contains(events[0], "generation=8 ") || !strings.Contains(events[0], " addressing=static action=none ") {
		t.Fatalf("calls %q, events %q", guest.calls(), events)
	}
	if !strings.Contains(out, "static address") || guest.baseline() != "8" {
		t.Fatalf("output %q, baseline %q", out, guest.baseline())
	}
}

// Saved states from before bmc-mock counted resets have no count (0); a missing or unreadable state is not a reset;
// a count that went down (the BMC's state was replaced) is followed without touching the NIC.
func TestBMCResetNetworkReadsTheSavedCount(t *testing.T) {
	guest := newBMCGuest(t, bmcDHCPNetwork)
	guest.pass()
	if guest.baseline() != "" || guest.calls() != nil {
		t.Fatalf("acted without a saved state: baseline %q, calls %q", guest.baseline(), guest.calls())
	}
	guest.save("")
	guest.pass()
	if guest.baseline() != "0" || guest.calls() != nil {
		t.Fatalf("baseline %q, calls %q, want 0 and none", guest.baseline(), guest.calls())
	}
	guest.save("\n  \"factory_reset_generation\" :\n 12,")
	guest.pass()
	if guest.baseline() != "12" || len(guest.calls()) != 4 {
		t.Fatalf("baseline %q, calls %q, want 12 and one restart", guest.baseline(), guest.calls())
	}
	guest.save(`"factory_reset_generation":2,`)
	out := guest.pass()
	if guest.baseline() != "2" || len(guest.calls()) != 4 || len(guest.events()) != 1 ||
		!strings.Contains(out, "went from 12 to 2") {
		t.Fatalf("baseline %q, calls %q, events %q, output %q", guest.baseline(), guest.calls(), guest.events(), out)
	}
}

// A guest whose BMC NIC cannot be found records the reset and changes nothing.
func TestBMCResetNetworkNeedsTheBMCNIC(t *testing.T) {
	guest := newBMCGuest(t, bmcDHCPNetwork)
	guest.save(`"factory_reset_generation":1,`)
	guest.pass()
	guest.write("environment", "BMC_MAC=02:00:00:09:09:09\n", 0o644)
	guest.save(`"factory_reset_generation":2,`)
	guest.pass()
	events := guest.events()
	if guest.calls() != nil || len(events) != 1 || !strings.HasSuffix(events[0], "action=none reason=no-bmc-interface") {
		t.Fatalf("calls %q, events %q", guest.calls(), events)
	}
}

func TestBMCResetNetworkRejectsInvalidSettings(t *testing.T) {
	guest := newBMCGuest(t, bmcDHCPNetwork)
	command := exec.Command("sh", filepath.Join(guest.dir, "service.sh"))
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "DSX_BMC_RESET_NETWORK_OUTAGE=5s",
		"DSX_BMC_RESET_NETWORK_DIR=" + filepath.Join(guest.dir, "record")}
	out, err := command.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "invalid numeric setting: 5s") {
		t.Fatalf("error %v, output %q", err, out)
	}
}

// The topology stage installs the service after it has started the BMCs, on the host BMCs whose addresses NICo
// leases: those of the four DPF units, each of which the stage started. A DPU BMC and the CSC's BMCs get nothing.
func TestBMCResetNetworkIsInstalledOnTheLeasedHostBMCs(t *testing.T) {
	site := readAsset(t, "assets/dsx-site.sh")
	start := strings.Index(site, `as_operator bash "$ASSETS/start-dsx-bmc-services.sh"`)
	install := strings.Index(site, `as_operator bash "$ASSETS/configure-dsx-bmc-reset-network.sh"`)
	if start < 0 || install < start {
		t.Fatal("dsx-site.sh does not install dsx-bmc-reset-network after starting the BMC services")
	}
	list := regexp.MustCompile(`(?s)readonly bmcs=\((.*?)\)`)
	var lists [2][]string
	for index, name := range []string{"assets/site/start-dsx-bmc-services.sh", "assets/site/configure-dsx-bmc-reset-network.sh"} {
		match := list.FindStringSubmatch(readAsset(t, name))
		if match == nil {
			t.Fatalf("%s has no BMC list", name)
		}
		lists[index] = strings.Fields(match[1])
	}
	var want []string
	for _, bmc := range lists[0] {
		if strings.HasSuffix(bmc, "-host-bmc") && !strings.HasPrefix(bmc, "csc-") {
			want = append(want, bmc)
		}
	}
	if len(want) != 4 || !reflect.DeepEqual(want, lists[1]) {
		t.Fatalf("BMCs %q, want the started host BMCs outside the CSC %q", lists[1], want)
	}
	installer := readAsset(t, "assets/site/configure-dsx-bmc-reset-network.sh")
	for _, want := range []string{
		`"$assets/dsx-bmc-reset-network.sh" /usr/local/libexec/dsx-bmc-reset-network 0755`,
		`"$assets/dsx-bmc-reset-network.service" /etc/systemd/system/dsx-bmc-reset-network.service 0644`,
	} {
		if !strings.Contains(installer, want) {
			t.Fatalf("configure-dsx-bmc-reset-network.sh does not install %s", want)
		}
	}
	unit := readAsset(t, "assets/site/dsx-bmc-reset-network.service")
	if !strings.Contains(unit, "ExecStart=/usr/local/libexec/dsx-bmc-reset-network\n") {
		t.Fatalf("the unit does not run the installed service:\n%s", unit)
	}
}
