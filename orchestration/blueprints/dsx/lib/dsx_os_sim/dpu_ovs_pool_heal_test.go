// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// ovsPoolStubs stand in for the DPU's commands. Their answers are files under $FAKE: hw-offload (the database value,
// absent for no such key), ports (the "name,mtu" rows of the DOCA ports), elt_size (the pool's element size, or
// elt_size.PORT for one port), pid and active (ovs-vswitchd), now (the clock, which sleep advances). db-down,
// query-fails and restart-fails make the database, the pool query and the restart fail; restart-heals makes a
// restart come back with the pool of an ovs-vswitchd that started with the MTU in its database.
var ovsPoolStubs = map[string]string{
	"ovs-vsctl": `case " $* " in
  *" get Open_vSwitch . other_config:hw-offload "*)
    [ -e "$FAKE/db-down" ] && exit 1
    [ -e "$FAKE/hw-offload" ] || { echo 'ovs-vsctl: no key "hw-offload" in Open_vSwitch record "." column other_config' >&2; exit 1; }
    cat "$FAKE/hw-offload" ;;
  *" --columns=name,mtu find Interface type=dpdk "*)
    [ -e "$FAKE/db-down" ] && exit 1
    cat "$FAKE/ports" ;;
  *) echo "ovs-vsctl $*" >>"$FAKE/unexpected"; exit 1 ;;
esac
`,
	"ovs-appctl": `echo "$*" >>"$FAKE/queries"
[ "$2" = netdev-doca/get-mempool-info ] || { echo "ovs-appctl $*" >>"$FAKE/unexpected"; exit 1; }
if [ -e "$FAKE/query-fails" ]; then
  echo '"netdev-doca/get-mempool-info" is not a valid command (use "list-commands" to see a list of valid commands)' >&2
  exit 2
fi
size=$(cat "$FAKE/elt_size.$3" 2>/dev/null || cat "$FAKE/elt_size")
printf 'mempool <ovs8bdd883900021580004640>@0x114056f980\n  flags=10\n  socket_id=0\n  size=4640\n  populated_size=4640\n'
printf '  header_size=64\n  elt_size=%s\n  trailer_size=0\n  total_obj_size=%s\n  private_data_size=64\n' "$size" "$((size + 64))"
printf '    cache_size=512\n    count: avail (3641), in use (999)\n'
`,
	"systemctl": `case $1 in
  is-active) [ -e "$FAKE/active" ] ;;
  show) cat "$FAKE/pid" ;;
  restart)
    echo "$(cat "$FAKE/now") systemctl $*" >>"$FAKE/restarts"
    [ -e "$FAKE/restart-fails" ] && exit 1
    echo "$(($(cat "$FAKE/pid") + 1))" >"$FAKE/pid"
    if [ -e "$FAKE/restart-heals" ]; then rm -f "$FAKE"/elt_size.*; echo 11072 >"$FAKE/elt_size"; fi
    exit 0 ;;
  *) echo "systemctl $*" >>"$FAKE/unexpected"; exit 1 ;;
esac
`,
	"date":   "if [ \"$1\" = +%s ]; then cat \"$FAKE/now\"; else echo 2026-01-01T00:00:00Z; fi\n",
	"sleep":  "echo \"$(($(cat \"$FAKE/now\") + $1))\" >\"$FAKE/now\"\n",
	"logger": "exit 0\n",
}

// ovsPool runs dsx-dpu-ovs-pool-heal.sh on a stand-in DPU: a DPF DPU with the software datapath, the uplink and two
// representors at MTU 9216, and the pool OVS made for the 1500 MTU.
type ovsPool struct {
	t                *testing.T
	dir, fake, state string
}

func newOVSPool(t *testing.T) *ovsPool {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is unavailable")
	}
	dir := t.TempDir()
	p := &ovsPool{t: t, dir: dir, fake: filepath.Join(dir, "fake"), state: filepath.Join(dir, "state")}
	for _, d := range []string{filepath.Join(dir, "stubs"), p.fake} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range ovsPoolStubs {
		if err := os.WriteFile(filepath.Join(dir, "stubs", name), []byte("#!/bin/bash\n"+content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	content, err := assets.ReadFile("assets/site/dsx-dpu-ovs-pool-heal.sh")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "dsx-dpu-ovs-pool-heal"), content, 0o755); err != nil {
		t.Fatal(err)
	}
	p.set("hw-offload", "\"false\"\n")
	p.set("ports", "en3f0pf0sf12,9216\np0,9216\npf0hpf,9216\nen3f0pf0sf2,1500\n")
	p.set("elt_size", "2880\n")
	p.set("pid", "100\n")
	p.set("active", "")
	p.set("now", "1000\n")
	return p
}

func (p *ovsPool) set(name, content string) {
	p.t.Helper()
	if err := os.WriteFile(filepath.Join(p.fake, name), []byte(content), 0o644); err != nil {
		p.t.Fatal(err)
	}
}

func (p *ovsPool) unset(name string) {
	p.t.Helper()
	if err := os.Remove(filepath.Join(p.fake, name)); err != nil {
		p.t.Fatal(err)
	}
}

func (p *ovsPool) read(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		p.t.Fatal(err)
	}
	return string(raw)
}

// lines of one of the stubs' records: restarts, queries, unexpected.
func (p *ovsPool) lines(name string) []string {
	return strings.Fields(strings.ReplaceAll(strings.TrimSpace(p.read(filepath.Join(p.fake, name))), " ", "_"))
}

func (p *ovsPool) log() string { return p.read(filepath.Join(p.dir, "heal.log")) }

// run is one run of the timer's service, after seconds have passed.
func (p *ovsPool) run(after int) error {
	p.t.Helper()
	now, err := strconv.Atoi(strings.TrimSpace(p.read(filepath.Join(p.fake, "now"))))
	if err != nil {
		p.t.Fatal(err)
	}
	p.set("now", strconv.Itoa(now+after)+"\n")
	command := exec.Command("bash", filepath.Join(p.dir, "dsx-dpu-ovs-pool-heal"))
	command.Env = append(os.Environ(), "PATH="+filepath.Join(p.dir, "stubs")+":"+os.Getenv("PATH"), "FAKE="+p.fake,
		"DSX_OVS_POOL_HEAL_STATE="+p.state, "DSX_OVS_POOL_HEAL_LOG="+filepath.Join(p.dir, "heal.log"))
	output, err := command.CombinedOutput()
	if unexpected := p.read(filepath.Join(p.fake, "unexpected")); unexpected != "" {
		p.t.Fatalf("the script ran commands the DPU-side contract does not name:\n%s\n%s", unexpected, output)
	}
	return err
}

// The fault: OVS reports MTU 9216 on the uplink and its pool has the 2880-byte elements of the 1500 MTU. The unit
// waits for the state to last, restarts ovs-vswitchd once, sees the 11072-byte pool, and then leaves OVS alone.
func TestDPUOVSPoolHealRestartsOnceWhenThePoolIsTooSmall(t *testing.T) {
	p := newOVSPool(t)
	p.set("restart-heals", "")
	if err := p.run(0); err != nil {
		t.Fatalf("first run: %v\n%s", err, p.log())
	}
	// The uplink and the representors share the pool; the first port at the largest MTU is the one named.
	const seen = "en3f0pf0sf12 has MTU 9216, which needs 10368-byte pool elements, and its pool has 2880-byte ones"
	if !strings.Contains(p.log(), "notice: pool too small: "+seen) {
		t.Fatalf("the first run did not log what it saw:\n%s", p.log())
	}
	if err := p.run(10); err != nil || len(p.lines("restarts")) != 0 {
		t.Fatalf("restarted before the state lasted 30 s: %v %v\n%s", err, p.lines("restarts"), p.log())
	}
	if err := p.run(30); err != nil {
		t.Fatalf("heal run: %v\n%s", err, p.log())
	}
	if got := p.lines("restarts"); len(got) != 1 || got[0] != "1040_systemctl_restart_ovs-vswitchd.service" {
		t.Fatalf("restarts = %v, want one of ovs-vswitchd.service\n%s", got, p.log())
	}
	for _, want := range []string{"warning: HEAL: " + seen + " for 40s (ovs-vswitchd 100): systemctl restart ovs-vswitchd.service (restart 1 of 2 since boot)",
		"warning: HEALED: ovs-vswitchd 101: 11072-byte pool elements hold the largest MTU, 9216 on "} {
		if !strings.Contains(p.log(), want) {
			t.Errorf("the log lacks %q:\n%s", want, p.log())
		}
	}
	// Later runs, for hours: nothing more, and a judged process is not queried again.
	if err := p.run(30); err != nil {
		t.Fatal(err)
	}
	queries := len(p.lines("queries"))
	for i := 0; i < 20; i++ {
		if err := p.run(700); err != nil {
			t.Fatalf("later run %d: %v\n%s", i, err, p.log())
		}
	}
	if got := p.lines("restarts"); len(got) != 1 {
		t.Errorf("restarts after the heal = %v, want the one\n%s", got, p.log())
	}
	if got := len(p.lines("queries")); got != queries {
		t.Errorf("the pool of an unchanged, judged ovs-vswitchd was queried %d more times", got-queries)
	}
}

// Nothing is restarted when the pool is large enough, when the site's software-datapath setting is not in force, when
// OVS or its database is not up, when there is no DOCA port yet, or when the pool cannot be read.
func TestDPUOVSPoolHealDoesNothingWithoutASmallPool(t *testing.T) {
	for name, arrange := range map[string]func(*ovsPool){
		"pool already large":          func(p *ovsPool) { p.set("elt_size", "11072\n") },
		"pool exactly the buffer":     func(p *ovsPool) { p.set("elt_size", "10368\n") },
		"1500 MTU and its pool":       func(p *ovsPool) { p.set("ports", "p0,1500\nen3f0pf0sf2,1500\n") },
		"hw-offload true":             func(p *ovsPool) { p.set("hw-offload", "\"true\"\n") },
		"hw-offload not set":          func(p *ovsPool) { p.unset("hw-offload") },
		"pool query unavailable":      func(p *ovsPool) { p.set("query-fails", "") },
		"pool query without the size": func(p *ovsPool) { p.set("elt_size", "unknown\n") },
		"ovs-vswitchd not running":    func(p *ovsPool) { p.unset("active") },
		"database not answering":      func(p *ovsPool) { p.set("db-down", "") },
		"no DOCA port yet":            func(p *ovsPool) { p.set("ports", "") },
		"ports without an MTU yet":    func(p *ovsPool) { p.set("ports", "p0,\npf0hpf,\n") },
	} {
		t.Run(name, func(t *testing.T) {
			p := newOVSPool(t)
			arrange(p)
			for i := 0; i < 6; i++ {
				if err := p.run(100); err != nil {
					t.Fatalf("run %d: %v\n%s", i, err, p.log())
				}
			}
			if got := p.lines("restarts"); len(got) != 0 {
				t.Errorf("restarts = %v, want none\n%s", got, p.log())
			}
			if strings.Contains(p.log(), "HEAL") {
				t.Errorf("a heal was logged:\n%s", p.log())
			}
		})
	}
}

// The rule follows the port's MTU: the buffer is the frame (MTU + 26) rounded up to 1024 bytes plus 128.
func TestDPUOVSPoolHealJudgesEachPortByItsMTU(t *testing.T) {
	for _, check := range []struct {
		ports, size string
		small       bool
	}{
		{"p0,9216\n", "10367\n", true},
		{"p0,9216\n", "10368\n", false},
		{"p0,1500\n", "2175\n", true},
		{"p0,1500\n", "2176\n", false},
		// 10214 + 26 fills ten 1024-byte units; one byte more needs eleven.
		{"p0,10214\n", "11072\n", false},
		{"p0,10215\n", "11072\n", true},
		// The largest MTU decides, whichever port has it.
		{"p0,1500\npf0hpf,9216\n", "2880\n", true},
	} {
		p := newOVSPool(t)
		p.set("ports", check.ports)
		p.set("elt_size", check.size)
		for i := 0; i < 3; i++ {
			// The stand-in's pool stays as it is, so a heal run fails; only the decision is checked here.
			if err := p.run(40); err != nil && !check.small {
				t.Fatalf("%q with %s: %v\n%s", check.ports, check.size, err, p.log())
			}
		}
		if got := len(p.lines("restarts")) == 1; got != check.small {
			t.Errorf("ports %q with %s-byte elements: restarted %v, want %v\n%s", check.ports,
				strings.TrimSpace(check.size), got, check.small, p.log())
		}
	}
}

// One port's pool can differ from the others': the port whose own pool is too small is the one named.
func TestDPUOVSPoolHealReadsEveryPortsPool(t *testing.T) {
	p := newOVSPool(t)
	p.set("elt_size", "11072\n")
	p.set("elt_size.pf0hpf", "2880\n")
	p.set("restart-heals", "")
	for i := 0; i < 2; i++ {
		if err := p.run(40); err != nil {
			t.Fatal(err)
		}
	}
	if got := p.lines("restarts"); len(got) != 1 || !strings.Contains(p.log(), "pool too small: pf0hpf has MTU 9216") {
		t.Errorf("restarts = %v, want one for pf0hpf's pool\n%s", got, p.log())
	}
}

// A restart that does not cure the pool is not repeated without bound: two per boot, the second no sooner than ten
// minutes after the first, then the unit says it gave up, once, and leaves OVS alone.
func TestDPUOVSPoolHealNeverLoops(t *testing.T) {
	for name, arrange := range map[string]func(*ovsPool){
		"the pool stays small": func(*ovsPool) {},
		"the restart fails":    func(p *ovsPool) { p.set("restart-fails", "") },
	} {
		t.Run(name, func(t *testing.T) {
			p := newOVSPool(t)
			arrange(p)
			for i := 0; i < 200; i++ {
				// A failed heal fails the service run; the timer runs it again all the same.
				_ = p.run(30)
			}
			got := p.lines("restarts")
			if len(got) != 2 {
				t.Fatalf("restarts = %v, want two\n%s", got, p.log())
			}
			var at [2]int
			for i, line := range got {
				at[i], _ = strconv.Atoi(strings.SplitN(line, "_", 2)[0])
			}
			if at[1]-at[0] < 600 {
				t.Errorf("the second restart came %d s after the first, want at least 600", at[1]-at[0])
			}
			if got := strings.Count(p.log(), "err: GAVE UP: "); got != 1 {
				t.Errorf("gave up logged %d times, want once\n%s", got, p.log())
			}
			if got := strings.Count(p.log(), "err: HEAL FAILED: "); got != 2 {
				t.Errorf("failed heals logged %d times, want two\n%s", got, p.log())
			}
		})
	}
}

// A restart that the unit did not make (a crash, a reboot's start) can cure the pool too: the pending observation is
// dropped and nothing is restarted.
func TestDPUOVSPoolHealLeavesAPoolThatRecovered(t *testing.T) {
	p := newOVSPool(t)
	if err := p.run(0); err != nil {
		t.Fatal(err)
	}
	p.set("pid", "200\n")
	p.set("elt_size", "11072\n")
	for i := 0; i < 3; i++ {
		if err := p.run(40); err != nil {
			t.Fatal(err)
		}
	}
	if got := p.lines("restarts"); len(got) != 0 || !strings.Contains(p.log(), "large enough without a restart") {
		t.Errorf("restarts = %v, want none and the recovery logged\n%s", got, p.log())
	}
}

// The unit reaches a DPU both ways the nl2doca heal timer does: in the bf.cfg suffix of every BFB install (first
// ingest and each reinstall), and from the host for a DPU that already has an OS.
func TestDPUOVSPoolHealIsInstalledWithTheSoftwareDatapath(t *testing.T) {
	suffix := readAsset(t, "assets/site/dpf-bfcfg/make-bfcfg-suffix.py")
	for _, want := range []string{
		`("/usr/local/sbin/dsx-dpu-ovs-pool-heal", site_asset("dsx-dpu-ovs-pool-heal.sh"), "0755")`,
		`("/etc/systemd/system/dsx-dpu-ovs-pool-heal.service", site_asset("dsx-dpu-ovs-pool-heal.service"), "0644")`,
		`("/etc/systemd/system/dsx-dpu-ovs-pool-heal.timer", site_asset("dsx-dpu-ovs-pool-heal.timer"), "0644")`,
		"vm-vsock-ssh.service dsx-dpu-nl2doca-heal.timer dsx-dpu-ovs-pool-heal.timer || return",
		`asset("30-dsx-emulated-mlx5.conf")`,
	} {
		if !strings.Contains(suffix, want) {
			t.Errorf("make-bfcfg-suffix.py lacks %q", want)
		}
	}
	host := readAsset(t, "assets/site/configure-dsx-dpf-dpu-ovs.sh")
	for _, want := range []string{
		"install -m 0755 /tmp/dsx-dpu-ovs-pool-heal.sh /usr/local/sbin/dsx-dpu-ovs-pool-heal",
		"install -m 0644 /tmp/dsx-dpu-ovs-pool-heal.service /tmp/dsx-dpu-ovs-pool-heal.timer /etc/systemd/system/",
		"systemctl enable --now --quiet dsx-dpu-ovs-pool-heal.timer",
	} {
		if !strings.Contains(host, want) {
			t.Errorf("configure-dsx-dpf-dpu-ovs.sh lacks %q", want)
		}
	}
	service := readAsset(t, "assets/site/dsx-dpu-ovs-pool-heal.service")
	for _, want := range []string{"ExecStart=/usr/local/sbin/dsx-dpu-ovs-pool-heal\n", "Type=oneshot\n",
		"RuntimeDirectory=dsx-ovs-pool-heal\n", "RuntimeDirectoryPreserve=yes\n"} {
		if !strings.Contains(service, want) {
			t.Errorf("dsx-dpu-ovs-pool-heal.service lacks %q", want)
		}
	}
	if timer := readAsset(t, "assets/site/dsx-dpu-ovs-pool-heal.timer"); !strings.Contains(timer, "WantedBy=timers.target\n") ||
		!strings.Contains(timer, "OnUnitInactiveSec=30s\n") {
		t.Errorf("dsx-dpu-ovs-pool-heal.timer is not a repeating timer of timers.target:\n%s", timer)
	}
}
