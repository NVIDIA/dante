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

// siteNTP runs configure-dsx-site-ntp.sh against stubbed host commands. present are the host's addresses, listening
// the addresses something answers NTP on, and active whether systemctl reports the units as running.
type siteNTP struct {
	t                *testing.T
	dir, etc, units  string
	present, listens []string
	active           bool
}

func newSiteNTP(t *testing.T) *siteNTP {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is unavailable")
	}
	dir := t.TempDir()
	n := &siteNTP{t: t, dir: dir, etc: filepath.Join(dir, "etc"), units: filepath.Join(dir, "units"),
		present: siteNTPGateways, listens: siteNTPGateways}
	for _, d := range []string{filepath.Join(dir, "stubs"), n.units} {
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
	for i, address := range n.present {
		addresses.WriteString("echo '" + string(rune('2'+i)) + ": net" + string(rune('0'+i)) + "    inet " + address + "/24 brd x scope global net'\n")
	}
	for _, address := range n.listens {
		sockets.WriteString("echo 'UNCONN 0 0 " + address + ":123 0.0.0.0:*'\n")
	}
	isActive := "exit 3"
	if n.active {
		isActive = "exit 0"
	}
	n.stub("id", "echo 1000\n")
	n.stub("sudo", "exec \"$@\"\n")
	n.stub("ip", addresses.String())
	n.stub("ss", sockets.String())
	n.stub("chronyd", "exit 0\n")
	n.stub("systemctl", "echo \"$*\" >>"+filepath.Join(n.dir, "systemctl.log")+"\ncase \"$*\" in *is-active*) "+isActive+";; esac\nexit 0\n")
	command := exec.Command("bash", script, action)
	command.Env = []string{
		"PATH=" + filepath.Join(n.dir, "stubs") + ":" + os.Getenv("PATH"),
		"DSX_SITE_NTP_ETC=" + n.etc, "DSX_SITE_NTP_UNIT_DIR=" + n.units,
		"DSX_SITE_NTP_CHRONYD=" + filepath.Join(n.dir, "stubs", "chronyd"), "DSX_SITE_NTP_WAIT_SECONDS=1",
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
			"bindcmdaddress /\n", "pidfile /run/chrony/dsx-site-ntp-" + address + ".pid\n"} {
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

// Teardown removes the units and their configuration, and keeps both when a server is still running.
func TestSiteNTPRemove(t *testing.T) {
	n := newSiteNTP(t)
	if output, err := n.run("install"); err != nil {
		t.Fatalf("install failed: %v\n%s", err, output)
	}
	n.active = true
	if output, err := n.run("remove"); err == nil || !strings.Contains(output, "is still running") {
		t.Fatalf("remove must fail while a server runs: %v\n%s", err, output)
	}
	if _, err := os.Stat(filepath.Join(n.units, "dsx-site-ntp@.service")); err != nil {
		t.Error("a failed removal deleted the unit")
	}
	n.active = false
	if output, err := n.run("remove"); err != nil {
		t.Fatalf("remove failed: %v\n%s", err, output)
	}
	for _, name := range []string{filepath.Join(n.units, "dsx-site-ntp@.service"), n.etc} {
		if _, err := os.Stat(name); err == nil {
			t.Errorf("%s is still there after removal", name)
		}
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
			units, etc := filepath.Join(h.root, "units"), filepath.Join(h.root, "ntp")
			for _, d := range []string{units, etc} {
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if test.installed {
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
				if statErr != nil || !strings.Contains(string(output), "site NTP server is still running") || !h.exists("markers/bringup-complete") {
					t.Errorf("a failed removal must keep the unit and the markers:\n%s", output)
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
	ntp := strings.Index(script, `[[ $SITE_NTP_SERVER != true ]] || bash "$ASSETS/configure-dsx-site-ntp.sh" install`)
	if !strings.Contains(script, `readonly SITE_NTP_SERVER=${DSX_SITE_NTP_SERVER:-false}`) {
		t.Error("the NTP server must be off unless DSX_SITE_NTP_SERVER is set")
	}
	services := strings.Index(script, `bash "$ASSETS/start-dsx-bmc-services.sh"`)
	if network < 0 || ntp < network || services < ntp {
		t.Errorf("the NTP step must be guarded by the setting and run between the network step and the BMC services (offsets %d, %d, %d)", network, ntp, services)
	}
}
