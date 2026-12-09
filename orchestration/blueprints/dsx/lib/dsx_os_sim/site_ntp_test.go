// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package dsx_os_sim

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var siteNTPGateways = []string{"10.44.0.1", "10.44.1.1", "10.45.0.1", "10.45.1.1"}

// siteNTP runs configure-dsx-site-ntp.sh against stubbed host commands. present are the host's addresses, listens
// the addresses something answers NTP on, active whether systemctl reports the units as running, and disableFails
// and ssFails whether stopping a unit and listing the listeners fail. sockets are the addresses whose server has a
// command socket, and chronycFails whether a server refuses the request to exit; one that accepts it stops answering.
type siteNTP struct {
	t                     *testing.T
	dir, etc, units, runs string
	present, listens      []string
	sockets               []string
	active                bool
	disableFails          bool
	ssFails               bool
	chronycFails          bool
}

func newSiteNTP(t *testing.T) *siteNTP {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is unavailable")
	}
	dir := t.TempDir()
	n := &siteNTP{t: t, dir: dir, etc: filepath.Join(dir, "etc"), units: filepath.Join(dir, "units"),
		runs: filepath.Join(dir, "run"), present: siteNTPGateways, listens: siteNTPGateways}
	for _, d := range []string{filepath.Join(dir, "stubs"), n.units, n.runs} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return n
}

func (n *siteNTP) stub(name, content string) {
	n.t.Helper()
	if err := os.WriteFile(filepath.Join(n.dir, "stubs", name), []byte("#!/bin/bash\n"+content), 0o755); err != nil {
		n.t.Fatal(err)
	}
}

func (n *siteNTP) run(action string) (string, error) {
	n.t.Helper()
	content, err := assets.ReadFile("assets/site/configure-dsx-site-ntp.sh")
	if err != nil {
		n.t.Fatal(err)
	}
	script := filepath.Join(n.dir, "configure-dsx-site-ntp.sh")
	if err := os.WriteFile(script, content, 0o755); err != nil {
		n.t.Fatal(err)
	}
	var addresses, sockets strings.Builder
	listeners := filepath.Join(n.dir, "listeners")
	for i, address := range n.present {
		addresses.WriteString("echo '" + string(rune('2'+i)) + ": net" + string(rune('0'+i)) + "    inet " + address + "/24 brd x scope global net'\n")
	}
	for _, address := range n.listens {
		sockets.WriteString("UNCONN 0 0 " + address + ":123 0.0.0.0:*\n")
	}
	if err := os.WriteFile(listeners, []byte(sockets.String()), 0o644); err != nil {
		n.t.Fatal(err)
	}
	for _, address := range siteNTPGateways {
		_ = os.Remove(filepath.Join(n.runs, "dsx-site-ntp-"+address+".sock"))
	}
	for _, address := range n.sockets {
		if err := os.WriteFile(filepath.Join(n.runs, "dsx-site-ntp-"+address+".sock"), nil, 0o644); err != nil {
			n.t.Fatal(err)
		}
	}
	isActive := "exit 3"
	if n.active {
		isActive = "exit 0"
	}
	n.stub("id", "echo 1000\n")
	n.stub("sudo", "exec \"$@\"\n")
	n.stub("ip", addresses.String())
	ss := "cat " + listeners + "\n"
	if n.ssFails {
		ss += "exit 1\n"
	}
	n.stub("ss", ss)
	n.stub("chronyd", "exit 0\n")
	// chronyc -h <socket> shutdown: the server named by the socket stops answering, unless it refuses.
	chronyc := "address=${2##*/dsx-site-ntp-}; address=${address%.sock}\ngrep -vF \"$address:123\" " + listeners + " >" + listeners + ".new\nmv " + listeners + ".new " + listeners + "\necho '200 OK'\n"
	if n.chronycFails {
		chronyc = "echo '506 Cannot talk to daemon'; exit 1\n"
	}
	n.stub("chronyc", "echo \"$*\" >>"+filepath.Join(n.dir, "chronyc.log")+"\n"+chronyc)
	disable := "exit 0"
	if n.disableFails {
		disable = "echo 'Failed to disable unit: Access denied' >&2; exit 1"
	}
	n.stub("systemctl", "echo \"$*\" >>"+filepath.Join(n.dir, "systemctl.log")+"\ncase \"$*\" in *is-active*) "+isActive+";; *disable*dsx-site-ntp*) "+disable+";; esac\nexit 0\n")
	command := exec.Command("bash", script, action)
	command.Env = []string{
		"PATH=" + filepath.Join(n.dir, "stubs") + ":" + os.Getenv("PATH"),
		"DSX_SITE_NTP_ETC=" + n.etc, "DSX_SITE_NTP_UNIT_DIR=" + n.units,
		"DSX_SITE_NTP_CHRONYD=" + filepath.Join(n.dir, "stubs", "chronyd"), "DSX_SITE_NTP_WAIT_SECONDS=1",
		"DSX_SITE_NTP_CHRONYC=" + filepath.Join(n.dir, "stubs", "chronyc"), "DSX_SITE_NTP_RUN=" + n.runs,
	}
	output, err := command.CombinedOutput()
	return string(output), err
}

func (n *siteNTP) read(name string) string {
	content, err := os.ReadFile(name)
	if err != nil {
		return ""
	}
	return string(content)
}

// The server is one chronyd per gateway address, bound to that address, answering only the site's networks, and it
// never adjusts the host's clock.
func TestSiteNTPServesTheHostClockOnTheSiteGatewaysOnly(t *testing.T) {
	n := newSiteNTP(t)
	output, err := n.run("install")
	if err != nil {
		t.Fatalf("install failed: %v\n%s", err, output)
	}
	for _, address := range siteNTPGateways {
		conf := n.read(filepath.Join(n.etc, address+".conf"))
		for _, want := range []string{"bindaddress " + address + "\n", "local stratum 10\n", "allow 10.44.0.0/15\n", "cmdport 0\n",
			"bindcmdaddress " + n.runs + "/dsx-site-ntp-" + address + ".sock\n", "user _chrony\n",
			"pidfile " + n.runs + "/dsx-site-ntp-" + address + ".pid\n"} {
			if !strings.Contains(conf, want) {
				t.Errorf("%s.conf lacks %q:\n%s", address, want, conf)
			}
		}
		// "deny all" after an allow overrides it in chrony; an address that is not allowed gets no answer anyway.
		if strings.Contains(conf, "deny") || strings.Count(conf, "bindaddress") != 1 {
			t.Errorf("%s.conf must bind one address and deny nothing explicitly:\n%s", address, conf)
		}
		if !strings.Contains(n.read(filepath.Join(n.dir, "systemctl.log")), "enable --now dsx-site-ntp@"+address+".service") {
			t.Errorf("dsx-site-ntp@%s.service was not enabled", address)
		}
	}
	unit := n.read(filepath.Join(n.units, "dsx-site-ntp@.service"))
	if !strings.Contains(unit, " -d -x -f "+n.etc+"/%i.conf") {
		t.Errorf("the unit must run chronyd in the foreground without clock control:\n%s", unit)
	}
	// A stop asks chronyd to exit over its own socket: a signal can be denied on a host that is a container. The
	// socket's directory belongs to chronyd's user, or chronyd would not serve the socket.
	for _, want := range []string{
		"ExecStop=-" + filepath.Join(n.dir, "stubs", "chronyc") + " -h " + n.runs + "/dsx-site-ntp-%i.sock shutdown\n",
		"ExecStartPre=/usr/bin/install -d -m 0750 -o _chrony -g 1000 " + n.runs + "\n",
	} {
		if !strings.Contains(unit, want) {
			t.Errorf("the unit lacks %q:\n%s", want, unit)
		}
	}
	if strings.Contains(unit, "RuntimeDirectory") {
		t.Errorf("systemd must not own the socket directory (it would give it to root):\n%s", unit)
	}
	if !strings.Contains(n.read(filepath.Join(n.dir, "systemctl.log")), "disable --now chrony.service chronyd.service") {
		t.Error("the distribution's chronyd was not stopped; it would take the port on every address")
	}
	if !strings.Contains(output, "PASS") {
		t.Errorf("unexpected output:\n%s", output)
	}
}

// The gateway addresses exist only after the site network step; without them nothing is installed.
func TestSiteNTPRefusesAHostWithoutTheGatewayAddresses(t *testing.T) {
	n := newSiteNTP(t)
	n.present = siteNTPGateways[:3]
	output, err := n.run("install")
	if err == nil || !strings.Contains(output, "does not have 10.45.1.1") {
		t.Fatalf("install must fail naming the missing address: %v\n%s", err, output)
	}
	if _, err := os.Stat(filepath.Join(n.units, "dsx-site-ntp@.service")); err == nil {
		t.Error("a unit was written although the host lacks a gateway address")
	}
}

// A unit that starts but does not listen is a failure, named by address.
func TestSiteNTPFailsWhenAnAddressDoesNotAnswer(t *testing.T) {
	n := newSiteNTP(t)
	n.listens = siteNTPGateways[:2]
	output, err := n.run("install")
	if err == nil || !strings.Contains(output, "nothing answers NTP on: 10.45.0.1 10.45.1.1") {
		t.Fatalf("install must fail naming the silent addresses: %v\n%s", err, output)
	}
}

// Teardown removes the unit and the configuration only after every server is confirmed stopped. A stop that fails or
// cannot be confirmed is reported and keeps both, so that a second teardown can try again.
func TestSiteNTPRemove(t *testing.T) {
	kept := func(n *siteNTP) {
		t.Helper()
		for _, name := range []string{filepath.Join(n.units, "dsx-site-ntp@.service"), filepath.Join(n.etc, "10.44.0.1.conf")} {
			if _, err := os.Stat(name); err != nil {
				t.Errorf("a failed removal deleted %s", name)
			}
		}
	}
	for name, test := range map[string]struct {
		set  func(*siteNTP)
		want string
	}{
		"systemctl fails":           {func(n *siteNTP) { n.disableFails, n.listens = true, nil }, "systemctl disable --now dsx-site-ntp@10.44.0.1.service failed: Failed to disable unit: Access denied"},
		"a unit still runs":         {func(n *siteNTP) { n.active, n.listens = true, nil }, "dsx-site-ntp@10.45.1.1.service is still running"},
		"an address still answers":  {func(n *siteNTP) { n.listens = []string{"10.45.0.1"} }, "something still answers NTP on 10.45.0.1"},
		"the listeners are unknown": {func(n *siteNTP) { n.ssFails, n.listens = true, nil }, "cannot list the NTP listeners"},
	} {
		t.Run(name, func(t *testing.T) {
			n := newSiteNTP(t)
			if output, err := n.run("install"); err != nil {
				t.Fatalf("install failed: %v\n%s", err, output)
			}
			test.set(n)
			output, err := n.run("remove")
			if err == nil || !strings.Contains(output, test.want) || !strings.Contains(output, "its unit and configuration are kept") {
				t.Fatalf("remove must fail and say why: %v\n%s", err, output)
			}
			kept(n)
			// The next teardown, once the servers are stopped, finishes the removal.
			n.active, n.disableFails, n.ssFails, n.listens = false, false, false, nil
			if output, err := n.run("remove"); err != nil || !strings.Contains(output, "removed the site NTP server") {
				t.Fatalf("the second remove failed: %v\n%s", err, output)
			}
			for _, name := range []string{filepath.Join(n.units, "dsx-site-ntp@.service"), n.etc} {
				if _, err := os.Stat(name); err == nil {
					t.Errorf("%s is still there after removal", name)
				}
			}
		})
	}
}

// systemd reports a unit as stopped although its signal to chronyd was denied (a host that is a container, where
// chronyd's AppArmor profile does not accept the service manager's label). The removal then asks each server that
// still answers to exit over its command socket, and goes on only once nothing answers.
func TestSiteNTPRemoveStopsServersThatSystemdCouldNotSignal(t *testing.T) {
	asked := func(n *siteNTP) string { return n.read(filepath.Join(n.dir, "chronyc.log")) }
	t.Run("the servers exit on request", func(t *testing.T) {
		n := newSiteNTP(t)
		if output, err := n.run("install"); err != nil {
			t.Fatalf("install failed: %v\n%s", err, output)
		}
		n.sockets = siteNTPGateways
		output, err := n.run("remove")
		if err != nil || !strings.Contains(output, "removed the site NTP server") {
			t.Fatalf("remove failed: %v\n%s", err, output)
		}
		for _, address := range siteNTPGateways {
			if !strings.Contains(asked(n), "-h "+n.runs+"/dsx-site-ntp-"+address+".sock shutdown\n") {
				t.Errorf("the server on %s was not asked to exit:\n%s", address, asked(n))
			}
		}
		if _, err := os.Stat(n.etc); err == nil {
			t.Error("the configuration is still there after removal")
		}
	})
	t.Run("a server refuses", func(t *testing.T) {
		n := newSiteNTP(t)
		if output, err := n.run("install"); err != nil {
			t.Fatalf("install failed: %v\n%s", err, output)
		}
		n.sockets, n.listens, n.chronycFails = siteNTPGateways, []string{"10.44.1.1"}, true
		output, err := n.run("remove")
		for _, want := range []string{"chronyc shutdown for 10.44.1.1 failed: 506 Cannot talk to daemon",
			"something still answers NTP on 10.44.1.1", "its unit and configuration are kept"} {
			if err == nil || !strings.Contains(output, want) {
				t.Fatalf("remove must fail and say %q: %v\n%s", want, err, output)
			}
		}
		if strings.Count(asked(n), "shutdown") != 1 {
			t.Errorf("only the server that still answers is asked:\n%s", asked(n))
		}
	})
	// A server without a socket cannot be asked; the removal fails as before.
	t.Run("a server has no socket", func(t *testing.T) {
		n := newSiteNTP(t)
		if output, err := n.run("install"); err != nil {
			t.Fatalf("install failed: %v\n%s", err, output)
		}
		n.listens = []string{"10.45.0.1"}
		output, err := n.run("remove")
		if err == nil || !strings.Contains(output, "something still answers NTP on 10.45.0.1") || asked(n) != "" {
			t.Fatalf("remove must fail without asking: %v\n%s\n%s", err, output, asked(n))
		}
	})
	// Servers that systemd did stop are not asked.
	t.Run("nothing answers", func(t *testing.T) {
		n := newSiteNTP(t)
		if output, err := n.run("install"); err != nil {
			t.Fatalf("install failed: %v\n%s", err, output)
		}
		n.sockets, n.listens = siteNTPGateways, nil
		if output, err := n.run("remove"); err != nil || asked(n) != "" {
			t.Fatalf("remove failed or asked a stopped server: %v\n%s\n%s", err, output, asked(n))
		}
	})
}

// A removal that was interrupted leaves the unit without the configuration, or the configuration without the unit.
// Either is finished by the next one; without the unit systemd's complaint about the unknown unit is not an error.
func TestSiteNTPRemoveFinishesAnInterruptedRemoval(t *testing.T) {
	for name, leave := range map[string]func(*siteNTP) string{
		"the unit is left":          func(n *siteNTP) string { return n.etc },
		"the configuration is left": func(n *siteNTP) string { return filepath.Join(n.units, "dsx-site-ntp@.service") },
	} {
		t.Run(name, func(t *testing.T) {
			n := newSiteNTP(t)
			if output, err := n.run("install"); err != nil {
				t.Fatalf("install failed: %v\n%s", err, output)
			}
			if err := os.RemoveAll(leave(n)); err != nil {
				t.Fatal(err)
			}
			n.listens, n.disableFails = nil, name == "the configuration is left"
			if output, err := n.run("remove"); err != nil || !strings.Contains(output, "removed the site NTP server") {
				t.Fatalf("remove failed: %v\n%s", err, output)
			}
			for _, name := range []string{filepath.Join(n.units, "dsx-site-ntp@.service"), n.etc} {
				if _, err := os.Stat(name); err == nil {
					t.Errorf("%s is still there after removal", name)
				}
			}
		})
	}
}

// destroy-dsx-site removes the NTP server of a host that has one, fails when it cannot, and does not look for it on a
// host that never had one.
func TestDestroyRemovesTheSiteNTPServer(t *testing.T) {
	for _, test := range []struct {
		name      string
		installed bool
		systemctl string
		wantErr   bool
	}{
		{"installed", true, systemctlAbsentUnits, false},
		{"still running", true, "case \"$*\" in\n  *\"show --property LoadState\"*) echo not-found;;\n  *is-active*dsx-site-ntp*) exit 0;;\n  *is-active*) exit 3;;\nesac\nexit 0\n", true},
		{"stop fails", true, "case \"$*\" in\n  *\"show --property LoadState\"*) echo not-found;;\n  *disable*dsx-site-ntp*) echo 'Failed to disable unit' >&2; exit 1;;\n  *is-active*) exit 3;;\nesac\nexit 0\n", true},
		{"never installed", false, systemctlAbsentUnits, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := newDestroyHarness(t, test.systemctl)
			content, err := assets.ReadFile("assets/site/configure-dsx-site-ntp.sh")
			if err != nil {
				t.Fatal(err)
			}
			h.write(filepath.Join(h.root, "assets/site/configure-dsx-site-ntp.sh"), string(content))
			// Nothing of this simulator runs, so the stage's own stops have nothing to do.
			h.write(filepath.Join(h.root, "work/dsx-site/bin/vm"), "#!/bin/sh\nexit 0\n")
			h.write(filepath.Join(h.stubs, "ss"), "#!/bin/sh\nexit 0\n")
			units, etc := filepath.Join(h.root, "units"), filepath.Join(h.root, "ntp")
			if err := os.MkdirAll(units, 0o755); err != nil {
				t.Fatal(err)
			}
			if test.installed {
				if err := os.MkdirAll(etc, 0o755); err != nil {
					t.Fatal(err)
				}
				h.write(filepath.Join(units, "dsx-site-ntp@.service"), "")
			}
			command := exec.Command("bash", filepath.Join(h.root, "assets/dsx-site.sh"), "destroy")
			command.Env = []string{
				"PATH=" + h.stubs + ":" + os.Getenv("PATH"),
				"DSX_SITE_WORK_DIR=" + filepath.Join(h.root, "work"), "DSX_SITE_INPUTS_DIR=" + filepath.Join(h.root, "inputs"),
				"DSX_SITE_ASSETS_DIR=" + filepath.Join(h.root, "assets"), "DSX_SITE_ASSETS_SHA256=abc",
				"DSX_SITE_OPERATOR=operator", "DSX_SITE_PURGE=false",
				"DSX_SITE_NTP_UNIT_DIR=" + units, "DSX_SITE_NTP_ETC=" + etc,
			}
			output, err := command.CombinedOutput()
			if (err != nil) != test.wantErr {
				t.Fatalf("destroy: err=%v, want error %t:\n%s", err, test.wantErr, output)
			}
			_, statErr := os.Stat(filepath.Join(units, "dsx-site-ntp@.service"))
			switch {
			case test.wantErr:
				_, etcErr := os.Stat(etc)
				if statErr != nil || etcErr != nil || !strings.Contains(string(output), "the site NTP server was not removed") || !h.exists("markers/bringup-complete") {
					t.Errorf("a failed removal must keep the unit, the configuration and the markers:\n%s", output)
				}
			case test.installed:
				if statErr == nil || !strings.Contains(string(output), "removed the site NTP server") {
					t.Errorf("the unit was not removed:\n%s", output)
				}
			default:
				if strings.Contains(string(output), "NTP") {
					t.Errorf("a host without the server must not be touched:\n%s", output)
				}
			}
		})
	}
}

// The deploy starts the server only with site_ntp_server, right after the host has its gateway addresses.
func TestSiteNTPStartsOnlyWithTheSetting(t *testing.T) {
	content, err := assets.ReadFile("assets/dsx-site.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := string(content)
	network := strings.Index(script, `bash "$ASSETS/configure-dsx-site-network.sh"`)
	ntp := strings.Index(script, `[[ $SITE_NTP_SERVER != true ]] || step configure-dsx-site-ntp.sh bash "$ASSETS/configure-dsx-site-ntp.sh" install`)
	if !strings.Contains(script, `readonly SITE_NTP_SERVER=${DSX_SITE_NTP_SERVER:-false}`) {
		t.Error("the NTP server must be off unless DSX_SITE_NTP_SERVER is set")
	}
	services := strings.Index(script, `bash "$ASSETS/start-dsx-bmc-services.sh"`)
	if network < 0 || ntp < network || services < ntp {
		t.Errorf("the NTP step must be guarded by the setting and run between the network step and the BMC services (offsets %d, %d, %d)", network, ntp, services)
	}
}
