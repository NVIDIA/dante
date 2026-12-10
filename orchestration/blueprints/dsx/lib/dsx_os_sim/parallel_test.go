// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// runParallel sources dsx-parallel.sh in a strict shell and runs snippet with env.
func runParallel(t *testing.T, env []string, snippet string) (string, error) {
	t.Helper()
	helper := filepath.Join(t.TempDir(), "dsx-parallel.sh")
	if err := os.WriteFile(helper, []byte(readAsset(t, "assets/site/dsx-parallel.sh")), 0o644); err != nil {
		t.Fatal(err)
	}
	return runBash(t, env, "set -Eeuo pipefail\nsource \"$1\"\n"+snippet, helper)
}

// Every item runs, each line names its item, and the call passes when every run passed.
func TestParallelRunsEveryItemAndPrefixesItsLines(t *testing.T) {
	out, err := runParallel(t, nil, `work() { echo "out $1"; echo "err $1" >&2; }
dsx_parallel work a b c
echo "rc=$?"`)
	if err != nil {
		t.Fatalf("dsx_parallel: %v\n%s", err, out)
	}
	mustContain(t, "the output", out, "[a] out a", "[a] err a", "[b] out b", "[b] err b", "[c] out c", "[c] err c", "rc=0")
}

// A failed run fails the call, names the item and its exit status, and does not stop the other runs.
func TestParallelReportsEachFailedItem(t *testing.T) {
	out, err := runParallel(t, nil, `work() { [[ $1 != b && $1 != d ]] || return 7; echo "ran $1"; }
dsx_parallel work a b c d
echo "went on after dsx_parallel failed"`)
	if err == nil {
		t.Fatalf("a failed run passed:\n%s", out)
	}
	mustContain(t, "the output", out, "[a] ran a", "[c] ran c", "dsx_parallel: work failed for 2 of 4: b (exit 7) d (exit 7)")
	mustNotContain(t, "the output", out, "went on after dsx_parallel failed")
}

// A run stops at its first failed command, as the script it came from would.
func TestParallelRunsStopAtTheFirstFailedCommand(t *testing.T) {
	out, err := runParallel(t, nil, `work() { false; echo "went on after a failure"; }
dsx_parallel work a`)
	if err == nil {
		t.Fatalf("a run with a failed command passed:\n%s", out)
	}
	mustNotContain(t, "the output", out, "went on after a failure")
	mustContain(t, "the output", out, "a (exit 1)")
}

// In a condition or before || bash ignores errexit in the runs, so dsx_parallel refuses to run there.
func TestParallelRefusesAContextThatIgnoresErrexit(t *testing.T) {
	for _, call := range []string{"dsx_parallel work a || echo rc=$?", "if dsx_parallel work a; then :; else echo rc=$?; fi",
		"! dsx_parallel work a; echo rc=2"} {
		out, err := runParallel(t, nil, "work() { echo \"ran $1\"; }\n"+call)
		if err != nil {
			t.Fatalf("%s: %v\n%s", call, err, out)
		}
		mustContain(t, call, out, "called where bash ignores errexit", "rc=2")
		mustNotContain(t, call, out, "ran a")
	}
}

// No more than DSX_SITE_PARALLEL runs at a time.
func TestParallelHoldsTheCap(t *testing.T) {
	running := t.TempDir()
	// Each run waits up to 3 s for a second run to start, then records how many runs it saw.
	out, err := runParallel(t, []string{"DSX_SITE_PARALLEL=2", "RUNNING=" + running}, `work() {
  local count tries
  : >"$RUNNING/$1"
  for ((tries = 60; tries > 0; tries--)); do
    count=$(ls "$RUNNING" | wc -l)
    ((count < 2)) || break
    sleep 0.05
  done
  ls "$RUNNING" | wc -l >"$RUNNING.$1"
  sleep 0.1
  rm -f -- "$RUNNING/$1"
}
dsx_parallel work a b c d`)
	if err != nil {
		t.Fatalf("dsx_parallel: %v\n%s", err, out)
	}
	var counts []string
	for _, item := range []string{"a", "b", "c", "d"} {
		content, err := os.ReadFile(running + "." + item)
		if err != nil {
			t.Fatal(err)
		}
		counts = append(counts, strings.TrimSpace(string(content)))
	}
	sort.Strings(counts)
	if counts[len(counts)-1] != "2" {
		t.Fatalf("runs at a time: %v, want at most 2, and 2 at least once", counts)
	}
}

// Wrong input fails before anything runs.
func TestParallelRejectsWrongInput(t *testing.T) {
	for name, test := range map[string]struct {
		env  []string
		call string
		want string
	}{
		"twice":      {nil, "dsx_parallel work a b a", "a is given twice"},
		"cap":        {[]string{"DSX_SITE_PARALLEL=0"}, "dsx_parallel work a", "DSX_SITE_PARALLEL must be a positive integer"},
		"no command": {nil, "dsx_parallel missing a", "missing is not a function"},
	} {
		out, err := runParallel(t, test.env, "work() { echo \"ran $1\"; }\n"+test.call)
		if err == nil {
			t.Fatalf("%s: passed:\n%s", name, out)
		}
		mustContain(t, name, out, test.want)
		mustNotContain(t, name, out, "ran a")
	}
	if out, err := runParallel(t, nil, "work() { :; }\ndsx_parallel work\necho done"); err != nil || !strings.Contains(out, "done") {
		t.Fatalf("no items: %v\n%s", err, out)
	}
}

// The guests rotate their host keys in parallel and finish in any order; known_hosts still lists them in the fixed
// guest order. When one guest fails, the script fails and names the guest, and known_hosts keeps its entries and
// trusts the new keys of the guests that rotated, which vm shell otherwise could not reach again.
func TestRotateHostKeysInParallel(t *testing.T) {
	guests := []string{"csc-host", "csc-dpu", "csc-host-bmc", "csc-dpu-bmc", "dhs-host", "dhs-dpu", "dhs-host-bmc",
		"dhs-dpu-bmc", "dh-host", "dh-dpu", "dh-host-bmc", "dh-dpu-bmc", "dh2-host", "dh2-dpu", "dh2-host-bmc",
		"dh2-dpu-bmc", "dh3-host", "dh3-dpu", "dh3-host-bmc", "dh3-dpu-bmc", "site-router"}
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("sleep is unavailable")
	}
	run := func(bad string) (*siteScripts, string, string, error) {
		s := newSiteScripts(t, "timeout")
		// Later guests answer sooner, so the runs end out of order.
		s.vm(`guests=(` + strings.Join(guests, " ") + `)
for i in "${!guests[@]}"; do [[ ${guests[i]} == "$2" ]] && break; done
case "$1" in
  inspect) printf '{"image": "nico-local/node", "id": "00000000-0000-0000-0000-%012d"}\n' "$i" ;;
  shell)
    case "$*" in
      *ssh-keygen*)
        ` + sleep + ` "0.$((30 - i))"
        if [[ $2 == "$BAD" ]]; then echo "not a key"; else echo "ssh-ed25519 AAAA$2"; fi ;;
    esac ;;
esac
`)
		knownHosts := filepath.Join(s.dir, "state/ssh/identity.known_hosts")
		s.write(knownHosts, "old\n", 0o600)
		out, err := s.run([]string{"BAD=" + bad}, "rotate-dsx-guest-host-keys.sh")
		return s, out, readFile(t, knownHosts), err
	}

	_, out, known, err := run("")
	if err != nil {
		t.Fatalf("rotate-dsx-guest-host-keys.sh: %v\n%s", err, out)
	}
	var want strings.Builder
	for i, guest := range guests {
		fmt.Fprintf(&want, "vm-00000000-0000-0000-0000-%012d ssh-ed25519 AAAA%s\n", i, guest)
	}
	if known != want.String() {
		t.Fatalf("known_hosts:\n%s\nwant:\n%s", known, want.String())
	}
	mustContain(t, "the output", out, "rotating the SSH host keys of 21 guests", "[dh3-dpu-bmc] new host key",
		"every rotated guest answers SSH with its new host key")

	_, out, known, err = run("dh2-dpu")
	if err == nil {
		t.Fatalf("a guest without a new key passed:\n%s", out)
	}
	mustContain(t, "the output", out, "[dh2-dpu] invalid SSH host key returned by dh2-dpu", "rotate failed for 1 of 21: dh2-dpu (exit 1)",
		"known_hosts trusts the new keys of: csc-host")
	want.Reset()
	want.WriteString("old\n")
	for i, guest := range guests {
		if guest != "dh2-dpu" {
			fmt.Fprintf(&want, "vm-00000000-0000-0000-0000-%012d ssh-ed25519 AAAA%s\n", i, guest)
		}
	}
	if known != want.String() {
		t.Fatalf("known_hosts after a failure:\n%s\nwant:\n%s", known, want.String())
	}
}

func readFile(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// A signal to the caller ends every run and the processes it started, and then reaches the caller's own trap.
func TestParallelStopsItsRunsOnASignal(t *testing.T) {
	dir := t.TempDir()
	helper := filepath.Join(dir, "dsx-parallel.sh")
	if err := os.WriteFile(helper, []byte(readAsset(t, "assets/site/dsx-parallel.sh")), 0o644); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("bash", "-c", `set -Eeuo pipefail
source "$1"
trap 'echo "caller trap"' TERM
work() { : >"$2/started-$1"; sleep 2; : >"$2/finished-$1"; }
# c's process ignores SIGTERM: the stop must end it with SIGKILL.
stubborn() { (trap '' TERM; echo "$BASHPID" >"$DIR/stubborn"; exec sleep 30); }
run() { if [[ $1 == c ]]; then : >"$DIR/started-c"; stubborn; else work "$1" "$DIR"; fi; }
dsx_parallel run a b c
echo "went on after the signal"`, "test", helper)
	tmp := filepath.Join(dir, "tmp")
	if err := os.Mkdir(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	command.Env = append(os.Environ(), "DIR="+dir, "TMPDIR="+tmp)
	var output strings.Builder
	command.Stdout, command.Stderr = &output, &output
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		started, _ := filepath.Glob(filepath.Join(dir, "started-*"))
		if _, err := os.Stat(filepath.Join(dir, "stubborn")); err == nil && len(started) == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the runs did not start")
		}
	}
	if err := command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := command.Wait(); err == nil {
		t.Fatalf("the caller went on after the signal:\n%s", output.String())
	}
	time.Sleep(2500 * time.Millisecond)
	if finished, _ := filepath.Glob(filepath.Join(dir, "finished-*")); len(finished) != 0 {
		t.Fatalf("runs went on after the signal: %v", finished)
	}
	stubborn, err := strconv.Atoi(strings.TrimSpace(readFile(t, filepath.Join(dir, "stubborn"))))
	if err != nil {
		t.Fatal(err)
	}
	if stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", stubborn)); err == nil && !strings.Contains(string(stat), ") Z ") {
		t.Fatalf("a run's process that ignores SIGTERM is still running: %s", stat)
	}
	mustContain(t, "the output", output.String(), "dsx_parallel: run stopped by SIGTERM", "caller trap")
	mustNotContain(t, "the output", output.String(), "went on after the signal")
	if left, err := os.ReadDir(tmp); err != nil || len(left) != 0 {
		t.Fatalf("the results directory is left behind: %v %v", left, err)
	}
}

// A signal during the rotation ends it, and known_hosts trusts the new keys of the guests that rotated before it.
func TestRotateHostKeysKeepsTheRotatedKeysOnASignal(t *testing.T) {
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("sleep is unavailable")
	}
	s := newSiteScripts(t, "timeout")
	// dh3-host never finishes its rotation; the other dh3 guests rotate at once.
	s.vm(`case "$1 $2" in
  "inspect dh3-host") echo '{"image": "nico-local/node", "id": "00000000-0000-0000-0000-000000000001"}' ;;
  "inspect dh3-dpu") echo '{"image": "nico-local/dpu", "id": "00000000-0000-0000-0000-000000000002"}' ;;
  "inspect dh3-host-bmc") echo '{"image": "nico-local/bmc", "id": "00000000-0000-0000-0000-000000000003"}' ;;
  inspect\ *) exit 1 ;;
  shell\ *)
    case "$*" in
      *ssh-keygen*)
        [[ $2 != dh3-host ]] || ` + sleep + ` 30
        echo "ssh-ed25519 AAAA$2"
        : >"` + s.dir + `/rotated-$2" ;;
    esac ;;
esac
`)
	knownHosts := filepath.Join(s.dir, "state/ssh/identity.known_hosts")
	s.write(knownHosts, "vm-00000000-0000-0000-0000-000000000001 ssh-ed25519 OLD1\n", 0o600)
	s.script("stock-dpu-bmc-units.sh")
	s.script("dsx-parallel.sh")
	command := exec.Command("bash", s.script("rotate-dsx-guest-host-keys.sh"))
	command.Env = []string{"PATH=" + s.bin + ":" + os.Getenv("PATH"), "HOME=" + s.home, "DSX_SITE_OPERATOR_HOME=" + s.home,
		"DSX_VMCTL_STATE_DIR=" + filepath.Join(s.dir, "state"), "DSX_SITE_ROLES=dh3", "DSX_SITE_STOCK_DPU_BMC_UNITS=dh3"}
	var output strings.Builder
	command.Stdout, command.Stderr = &output, &output
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		done, _ := filepath.Glob(filepath.Join(s.dir, "rotated-*"))
		if len(done) == 2 {
			break
		}
		if time.Now().After(deadline) {
			_ = command.Process.Kill()
			t.Fatalf("the rotations did not run:\n%s", output.String())
		}
	}
	time.Sleep(200 * time.Millisecond)
	if err := command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := command.Wait(); err == nil {
		t.Fatalf("an interrupted rotation passed:\n%s", output.String())
	}
	want := "vm-00000000-0000-0000-0000-000000000001 ssh-ed25519 OLD1\n" +
		"vm-00000000-0000-0000-0000-000000000002 ssh-ed25519 AAAAdh3-dpu\n" +
		"vm-00000000-0000-0000-0000-000000000003 ssh-ed25519 AAAAdh3-host-bmc\n"
	if known := readFile(t, knownHosts); known != want {
		t.Fatalf("known_hosts:\n%s\nwant:\n%s\noutput:\n%s", known, want, output.String())
	}
	mustContain(t, "the output", output.String(), "stopped by SIGTERM", "known_hosts trusts the new keys of: dh3-dpu dh3-host-bmc")
}

// A blank guest that something else starts again between the detach and the start (a DPU follows its BMC's board
// power) passes when it runs without its config drive; a guest that does not run after a failed start fails.
func TestDetachConfigDrivesAcceptsAGuestStartedAgain(t *testing.T) {
	run := func(stuck string) (*siteScripts, string, error) {
		s := newSiteScripts(t, "timeout")
		s.vm(`g=$2; [ "$1" = machine ] && g=$3
state=` + s.dir + `/state-$g; drive=` + s.dir + `/drive-$g
[ -f "$state" ] || echo running >"$state"
case "$1" in
  inspect)
    case $2 in *-host|*-dpu) ;; *) exit 1 ;; esac
    image=nico-local/blank-host; [ "$2" = csc-host ] && image=nvke/node-arm64
    path='"/drive"'; [ -f "$drive" ] && path=null
    printf '{"image": "%s", "state": "%s", "config_drive_path": %s}\n' "$image" "$(cat "$state")" "$path" ;;
  kill) echo stopped >"$state" ;;
  machine) touch "$drive" ;;
  start)
    if [ "$2" = dh3-dpu ]; then
      [ "$STUCK" = dh3-dpu ] || echo running >"$state"
      echo "vm: machine cannot be started"; echo "  required state: stopped"; exit 1
    fi
    echo running >"$state" ;;
esac
`)
		out, err := s.run([]string{"STUCK=" + stuck}, "detach-dsx-host-config-drives.sh")
		return s, out, err
	}
	_, out, err := run("")
	if err != nil {
		t.Fatalf("a DPU started again by its BMC: %v\n%s", err, out)
	}
	mustContain(t, "the output", out, "dh3-dpu was already running again",
		"PASS dh3-dpu runs a blank disk without a config drive", "PASS dhs-host runs a blank disk without a config drive")
	mustNotContain(t, "the output", out, "PASS csc-host")

	_, out, err = run("dh3-dpu")
	if err == nil || !strings.Contains(out, "dh3-dpu: could not be started again") || !strings.Contains(out, "required state: stopped") {
		t.Fatalf("a DPU that stays stopped after a failed start: %v\n%s", err, out)
	}
}
