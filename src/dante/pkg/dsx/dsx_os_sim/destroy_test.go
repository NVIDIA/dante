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
	// settle is DSX_SITE_DESTROY_SETTLE_SECONDS.
	settle string
}

func newDestroyHarness(t *testing.T, systemctl string) *destroyHarness {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is unavailable")
	}
	dir := t.TempDir()
	h := &destroyHarness{t: t, root: dir, state: filepath.Join(dir, "work/dsx-site/state"), stubs: filepath.Join(dir, "stubs"),
		settle: "1"}
	for _, d := range []string{h.stubs, h.state, filepath.Join(dir, "work/dsx-site/markers"), filepath.Join(dir, "work/dsx-site/bin"),
		filepath.Join(dir, "work/dsx-site/source/dante-nico-vm/nico-local/dsx-site-roles"), filepath.Join(dir, "assets/site/nvke"),
		filepath.Join(dir, "inputs"), filepath.Join(dir, "home"), filepath.Join(dir, "other")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"dsx-site.sh", "catalog.sh", "site/nvke/build-nvke.sh"} {
		content, err := assets.ReadFile("assets/" + name)
		if err != nil {
			t.Fatal(err)
		}
		h.write(filepath.Join(dir, "assets", name), string(content))
	}
	for _, marker := range []string{"topology-abc", "bringup-complete", "rack-deployed", "ds9-deployed"} {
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

func (h *destroyHarness) destroy(purge bool) (string, error) {
	command := exec.Command("bash", filepath.Join(h.root, "assets/dsx-site.sh"), "destroy")
	command.Env = []string{
		"PATH=" + h.stubs + ":" + os.Getenv("PATH"),
		"DSX_SITE_WORK_DIR=" + filepath.Join(h.root, "work"), "DSX_SITE_INPUTS_DIR=" + filepath.Join(h.root, "inputs"),
		"DSX_SITE_ASSETS_DIR=" + filepath.Join(h.root, "assets"), "DSX_SITE_ASSETS_SHA256=abc",
		"DSX_SITE_OPERATOR=operator", fmt.Sprintf("DSX_SITE_PURGE=%t", purge), "DSX_SITE_DESTROY_SETTLE_SECONDS=" + h.settle,
	}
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

// The DPU BMC proxy's power follower starts and resets DPF units' guests, and its follow timer restarts the proxy:
// teardown stops and disables them before it stops the stacks.
func TestDestroyStopsTheDPUBMCProxyFirst(t *testing.T) {
	h := newDestroyHarness(t, "")
	calls := filepath.Join(h.root, "calls")
	h.write(filepath.Join(h.stubs, "systemctl"), fmt.Sprintf(`#!/bin/bash
echo "systemctl $*" >>%s
case "$*" in
  *"show --property LoadState"*dsx-dpu-bmc-proxy*) echo loaded;;
  *"show --property LoadState"*) echo not-found;;
  *is-active*) exit 3;;
esac
exit 0
`, calls))
	h.write(filepath.Join(h.root, "work/dsx-site/bin/vm"), fmt.Sprintf("#!/bin/sh\necho \"vm $*\" >>%s\n", calls))
	output, err := h.destroy(false)
	if err != nil {
		t.Fatalf("destroy failed: %v\n%s", err, output)
	}
	log, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	order := []string{"systemctl disable --now dsx-dpu-bmc-proxy-follow.timer",
		"systemctl disable --now dsx-dpu-bmc-proxy-follow.service", "systemctl disable --now dsx-dpu-bmc-proxy.service", "vm stack down"}
	at := -1
	for _, call := range order {
		i := strings.Index(string(log), call)
		if i <= at {
			t.Fatalf("%q missing or out of order in:\n%s", call, log)
		}
		at = i
	}
}

// The VM daemon can start a guest again just after the stop (a pending BMC power operation): teardown stops it again
// and succeeds only when no guest comes back for the settle period.
func TestDestroyStopsGuestsTheDaemonStartsAgain(t *testing.T) {
	h := newDestroyHarness(t, systemctlAbsentUnits)
	h.settle = "4"
	tail, err := exec.LookPath("tail")
	if err != nil {
		t.Skip("tail is unavailable")
	}
	content, err := os.ReadFile(tail)
	if err != nil {
		t.Fatal(err)
	}
	h.write(filepath.Join(h.root, "qemu-system-aarch64"), string(content))
	h.write(filepath.Join(h.state, "late.qcow2"), "")
	pids := filepath.Join(h.root, "pids")
	// The first stack stop "succeeds", and the daemon starts a guest of the stack again two seconds later.
	h.write(filepath.Join(h.root, "work/dsx-site/bin/vm"), fmt.Sprintf(`#!/bin/bash
[[ -e %[1]s/restarted ]] && exit 0
touch %[1]s/restarted
( sleep 2; exec %[1]s/qemu-system-aarch64 -f %[2]s/late.qcow2 ) >/dev/null 2>&1 &
echo $! >>%[3]s
exit 0
`, h.root, h.state, pids))
	t.Cleanup(func() {
		content, _ := os.ReadFile(pids)
		for _, pid := range strings.Fields(string(content)) {
			_ = exec.Command("kill", "-9", pid).Run()
		}
	})
	output, err := h.destroy(false)
	if err != nil {
		t.Fatalf("destroy failed: %v\n%s", err, output)
	}
	if !strings.Contains(output, "started guests of this simulator again") {
		t.Errorf("the restarted guest was not reported:\n%s", output)
	}
	content, _ = os.ReadFile(pids)
	for _, pid := range strings.Fields(string(content)) {
		if exec.Command("kill", "-0", pid).Run() == nil {
			t.Errorf("guest %s still runs after the teardown:\n%s", pid, output)
		}
	}
}
