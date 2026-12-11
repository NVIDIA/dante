// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package dsx_os_sim

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

)

// stackHarness runs start-dsx-site-stacks.sh against a stub vm. Each stack up records its start and end, and runs the
// stack's own behavior from a file named after the stack (behavior-<stack>).
type stackHarness struct {
	*siteScripts
	manifests []string
}

func newStackHarness(t *testing.T) *stackHarness {
	t.Helper()
	s := newSiteScripts(t)
	if err := exec.Command("python3", "-c", "import yaml").Run(); err != nil {
		t.Skip("PyYAML is unavailable")
	}
	h := &stackHarness{siteScripts: s}
	roles := filepath.Join(s.dir, "roles")
	if err := os.MkdirAll(roles, 0o755); err != nil {
		t.Fatal(err)
	}
	guest := func(name, image string) string { return fmt.Sprintf("  %s:\n    image: %s\n", name, image) }
	for _, stack := range []struct{ name, vms string }{
		{"csc", guest("csc-host", "nico-local/node-arm64") + guest("csc-host-bmc", "nico-local/bmc")},
		{"dhs", guest("dhs-host", "nico-local/blank-host") + guest("dhs-host-bmc", "nico-local/bmc")},
		{"dh", guest("dh-host", "nico-local/blank-host")},
	} {
		h.manifests = append(h.manifests, s.write(filepath.Join(roles, "stack-"+stack.name+".yaml"),
			"version: \"0.4\"\nname: dsx-site-"+stack.name+"\nvms:\n"+stack.vms, 0o644))
	}
	s.write(filepath.Join(s.dir, "image-builder"), "#!/bin/sh\nexit 0\n", 0o755)
	s.write(filepath.Join(s.dir, "images.json"), "{}\n", 0o644)
	events := filepath.Join(s.dir, "events")
	// A network's namespace runs once the fabric stack has started (its router attaches), or when it is exported.
	s.vm(`case "$*" in
  "--state-dir "*" image list") printf 'ID NAME READY\n1 nico-local/node-arm64 yes\n2 nico-local/bmc yes\n3 nico-local/blank-host yes\n' ;;
  "--state-dir "*" network inspect --format json "*)
    if [ "$7" = site-admin ]; then printf '{"network": "site-admin", "runtime": "present"}\n'
    elif grep -qx 'start fabric' ` + events + `; then printf 'running %s\n' "$7" >>` + events + `; printf '{"network": {"name": "%s", "namespace_pid": 42}}\n' "$7"
    else printf '{"network": {"name": "%s"}}\n' "$7"; fi ;;
  "--state-dir "*" stack up --force -f "*)
    stack=$(basename "$7" .yaml); stack=${stack#stack-}
    printf 'start %s\n' "$stack" >>` + events + `
    status=0
    if [ -f "` + s.dir + `/behavior-$stack" ]; then . "` + s.dir + `/behavior-$stack"; fi
    printf 'end %s\n' "$stack" >>` + events + `
    exit $status ;;
esac
exit 0
`)
	return h
}

func (h *stackHarness) behavior(stack, body string) {
	h.write(filepath.Join(h.dir, "behavior-"+stack), body, 0o644)
}

func (h *stackHarness) start(env ...string) (string, error) {
	return h.run(append([]string{
		"DSX_SITE_STACK_MANIFESTS=" + strings.Join(h.manifests, ":"),
		"DSX_SITE_IMAGE_BUILDER=" + filepath.Join(h.dir, "image-builder"),
		"DSX_SITE_VMCTL_IMAGE_LOCK=" + filepath.Join(h.dir, "images.json"),
		"DSX_SITE_ASSETS_SHA256=abc", "NICO_LOCAL_BMC_IMAGE=localhost/bmc:test", "DSX_SITE_MACHINE_COUNT=1",
	}, env...), "start-dsx-site-stacks.sh")
}

func (h *stackHarness) events() string {
	content, err := os.ReadFile(filepath.Join(h.dir, "events"))
	if err != nil {
		h.t.Fatal(err)
	}
	return string(content)
}

// barrier makes a stack wait, up to 10 seconds, until the other named stack has started: only stacks that start
// together get past it.
func barrier(dir, other string) string {
	return fmt.Sprintf(`for i in $(seq 100); do grep -qx 'start %s' %s/events && break; /bin/sleep 0.1; done
grep -qx 'start %s' %s/events || { echo "%s did not start alongside"; status=1; }
`, other, dir, other, dir, other)
}

// Every stack starts together, after the networks they share are ensured.
func TestStartStacksTogether(t *testing.T) {
	h := newStackHarness(t)
	h.behavior("csc", barrier(h.dir, "dh"))
	h.behavior("dhs", barrier(h.dir, "csc"))
	h.behavior("dh", barrier(h.dir, "dhs"))
	out, err := h.start()
	if err != nil {
		t.Fatalf("start: %v\n%s", err, out)
	}
	events := strings.Split(strings.TrimSpace(h.events()), "\n")
	if len(events) != 6 {
		t.Fatalf("start: events %q, want each of the three stacks to start and end", events)
	}
	mustContain(t, "the output", out, "ready: "+h.manifests[0], "ready: "+h.manifests[1], "ready: "+h.manifests[2],
		"the site's hosts, DPUs, BMCs and networks are running")
	// Without a fabric stack, no stack waits for a network.
	mustNotContain(t, "the vm calls", h.calls(), "network inspect --format json")
	calls := h.calls()
	firstUp := strings.Index(calls, " stack up ")
	for _, network := range []string{"bmc-admin", "fabric", "host-link-1"} {
		ensured := strings.Index(calls, "network inspect "+network+"\n")
		if ensured < 0 || ensured > firstUp {
			t.Errorf("network %s was not ensured before the first stack up:\n%s", network, calls)
		}
	}
	for _, name := range []string{"stack-up-stack-csc.log", "stack-up-stack-dhs.log", "stack-up-stack-dh.log"} {
		if _, err := os.Stat(filepath.Join(h.dir, "state/dsx-site-phases", name)); err != nil {
			t.Errorf("no stack log %s: %v", name, err)
		}
	}
}

// A failed stack fails the run after the others finish; a stack whose machine configuration changed is
// taken down and started again by itself.
func TestStartStacksFailureAndRecreate(t *testing.T) {
	h := newStackHarness(t)
	h.behavior("dhs", "echo 'boom from dhs'; status=1\n")
	h.behavior("dh", `if [ ! -f "`+h.dir+`/dh-recreated" ]; then touch "`+h.dir+`/dh-recreated"
  echo "stack machine configuration changed"; status=1; fi
`)
	out, err := h.start()
	if err == nil || !strings.Contains(out, "stacks failed: "+h.manifests[1]) || strings.Contains(out, "stacks failed: "+h.manifests[1]+" ") {
		t.Fatalf("a failed dhs stack: %v\n%s", err, out)
	}
	mustContain(t, "the output", out, "boom from dhs", "recreating "+h.manifests[2], "ready: "+h.manifests[2])
	mustContain(t, "the vm calls", h.calls(), "stack down --force --remove-orphans -f "+h.manifests[2])
	mustNotContain(t, "the vm calls", h.calls(), "stack down --force --remove-orphans -f "+h.manifests[1])
}

// The fabric stack's router shares the data halls' uplink networks, whose namespaces start with the first guest that
// attaches. The fabric stack starts first, and the other stacks start, while it still runs, once those uplinks run.
func TestStartStacksOnceTheFabricUplinksRun(t *testing.T) {
	h := newStackHarness(t)
	fabric := h.write(filepath.Join(h.dir, "roles", "stack-fabric.yaml"), `version: "0.4"
name: dsx-site-fabric
vms:
  site-router:
    image: nico-local/node-arm64
    nics:
      - {network: site-admin, mac: "02:00:00:00:00:01"}
      - {network: dh-uplink-p0, mac: "52:54:00:30:03:01"}
      - site-fabric
`, 0o644)
	// The data hall DPU's uplink is a device port; csc shares only site-admin, which the pre-up hook exported.
	h.write(h.manifests[2], `version: "0.6"
name: dsx-site-dh
vms:
  dh-dpu:
    image: nico-local/blank-host
    devices:
      nic-p0: {source: dh-mlx5, port: dpu, network: dh-uplink-p0}
    nics:
      - {network: dh-oob, mac: "02:00:00:03:00:03"}
`, 0o644)
	h.write(h.manifests[0], `version: "0.4"
name: dsx-site-csc
vms:
  csc-host:
    image: nico-local/node-arm64
    nics: [site-admin]
`, 0o644)
	// The fabric stack comes last in the manifest list, as dsx-site.sh writes it.
	h.manifests = append(h.manifests, fabric)
	h.behavior("fabric", barrier(h.dir, "dh")+barrier(h.dir, "csc"))
	h.behavior("dhs", barrier(h.dir, "dh"))
	h.behavior("dh", barrier(h.dir, "dhs"))
	out, err := h.start()
	if err != nil {
		t.Fatalf("start with a fabric stack: %v\n%s", err, out)
	}
	events := strings.Split(strings.TrimSpace(h.events()), "\n")
	if len(events) != 9 || events[0] != "start fabric" || events[1] != "running dh-uplink-p0" {
		t.Fatalf("events %q, want the fabric stack first and the others once dh-uplink-p0 runs", events)
	}
	mustContain(t, "the output", out, "ready: "+fabric, "ready: "+h.manifests[0], "ready: "+h.manifests[1], "ready: "+h.manifests[2])
	mustNotContain(t, "the output", out, "before these shared networks run")
	mustContain(t, "the vm calls", h.calls(), "network inspect --format json site-admin", "network inspect --format json dh-uplink-p0")
	mustNotContain(t, "the vm calls", h.calls(), "network inspect --format json site-fabric", "network inspect --format json dh-oob")

	// A fabric stack that ends without its uplinks running does not hold the others back.
	h = newStackHarness(t)
	h.write(h.manifests[2], "version: \"0.4\"\nname: dsx-site-dh\nvms:\n  dh-dpu:\n    image: nico-local/blank-host\n    nics: [dh-uplink-p0]\n", 0o644)
	fabric = h.write(filepath.Join(h.dir, "roles", "stack-fabric.yaml"),
		"version: \"0.4\"\nname: dsx-site-fabric\nvms:\n  site-router:\n    image: nico-local/node-arm64\n    nics: [dh-uplink-p0]\n", 0o644)
	h.manifests = append(h.manifests, fabric)
	h.behavior("fabric", "echo 'fabric failed'; status=1\n")
	h.vm(`case "$*" in
  "--state-dir "*" image list") printf 'ID NAME READY\n1 nico-local/node-arm64 yes\n2 nico-local/bmc yes\n3 nico-local/blank-host yes\n' ;;
  "--state-dir "*" network inspect --format json "*) printf '{"network": {"name": "%s"}}\n' "$7" ;;
  "--state-dir "*" stack up --force -f "*)
    stack=$(basename "$7" .yaml); stack=${stack#stack-}
    printf 'start %s\n' "$stack" >>` + filepath.Join(h.dir, "events") + `
    status=0
    if [ -f "` + h.dir + `/behavior-$stack" ]; then . "` + h.dir + `/behavior-$stack"; fi
    exit $status ;;
esac
exit 0
`)
	out, err = h.start()
	if err == nil || !strings.Contains(out, "stacks failed: "+fabric) {
		t.Fatalf("a failed fabric stack: %v\n%s", err, out)
	}
	mustContain(t, "the output", out, "fabric failed", "ready: "+h.manifests[0], "ready: "+h.manifests[2])
}

// vmctl fails a stack up when another stack changed a shared network meanwhile and says to retry; the stack is
// started again, and a stack that keeps failing that way fails the run.
func TestStartStacksRetriesAChangedSharedNetwork(t *testing.T) {
	h := newStackHarness(t)
	h.behavior("dh", `if [ ! -f "`+h.dir+`/dh-retried" ]; then touch "`+h.dir+`/dh-retried"
  echo "vm: stack changed during the operation"; status=1; fi
`)
	out, err := h.start()
	if err != nil {
		t.Fatalf("a stack that changed once: %v\n%s", err, out)
	}
	mustContain(t, "the output", out, "retrying "+h.manifests[2], "ready: "+h.manifests[2])
	mustNotContain(t, "the vm calls", h.calls(), "stack down --force --remove-orphans -f "+h.manifests[2])

	h = newStackHarness(t)
	h.behavior("dh", "echo 'vm: stack changed during the operation'; status=1\n")
	out, err = h.start()
	if err == nil || !strings.Contains(out, "stacks failed: "+h.manifests[2]) {
		t.Fatalf("a stack that always changed: %v\n%s", err, out)
	}
	if got := strings.Count(h.events(), "start dh\n"); got != 4 {
		t.Errorf("dh started %d times, want 4 (one try and three retries)\n%s", got, h.events())
	}
}
