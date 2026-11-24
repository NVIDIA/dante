// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvke

import (
	"encoding/json"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
)

// scriptHost runs provision.sh's phases on this machine against stub tools in
// a temporary directory: sudo, docker, the site's vm CLI (which runs the guest
// script locally), systemctl, kind, nerdctl, kubeadm and ip. Nothing outside
// the temporary directory is read or changed.
type scriptHost struct {
	t                         *testing.T
	root, bin, nvkeDir, guest string
	log                       string
}

func newScriptHost(t *testing.T) *scriptHost {
	t.Helper()
	for _, tool := range []string{"bash", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	u, err := user.Current()
	if err != nil || u.Username == "root" {
		t.Skip("needs a non-root user")
	}
	root := t.TempDir()
	h := &scriptHost{t: t, root: root, bin: filepath.Join(root, "bin"), nvkeDir: filepath.Join(root, "nvke"),
		guest: filepath.Join(root, "guest"), log: filepath.Join(root, "calls.log")}
	for _, d := range []string{h.bin, filepath.Join(root, "home"), filepath.Join(h.guest, "dante-nvke", "run"), filepath.Join(h.guest, "kubernetes", "manifests")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	h.write(filepath.Join(h.guest, "kubernetes", "manifests", "kube-apiserver.yaml"), "kind: Pod\n")
	stub := func(name, body string) {
		h.write(filepath.Join(h.bin, name), "#!/usr/bin/env bash\necho \""+name+" $*\" >>"+h.log+"\n"+body+"\n")
		if err := os.Chmod(filepath.Join(h.bin, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stub("sudo", `while [[ $# -gt 0 ]]; do case $1 in -n|-H) shift ;; -u) shift 2 ;; *) break ;; esac; done; exec "$@"`)
	stub("docker", `case $1 in
  inspect) if [[ $* == *State.Running* ]]; then echo "${DOCKER_RUNNING:-true}"; else echo 172.17.0.2; fi ;;
  exec) shift; while [[ $1 == -* ]]; do shift; done; shift; exec "$@" ;;
esac`)
	stub("getent", `echo "$2:x:$(id -u):$(id -g)::`+filepath.Join(root, "home")+`:/bin/bash"`)
	vm := filepath.Join(root, "home", "vm")
	h.write(vm, "#!/usr/bin/env bash\n# vm shell GUEST -- CMD...\nshift 3\nexec \"$@\"\n")
	if err := os.Chmod(vm, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"systemctl", "kind", "nerdctl", "kubeadm"} {
		// The guest scripts put GUEST_DIR/bin first on PATH: the guest's tools are stubbed there.
		defer func(name string) {
			data, err := os.ReadFile(filepath.Join(h.bin, name))
			if err == nil {
				err = os.MkdirAll(filepath.Join(h.guest, "dante-nvke", "bin"), 0o755)
			}
			if err == nil {
				err = os.WriteFile(filepath.Join(h.guest, "dante-nvke", "bin", name), data, 0o755)
			}
			if err != nil {
				t.Fatal(err)
			}
		}(name)
		// FAIL_STOPS: every stop fails and every check reports the unit still active.
		stub(name, `if [[ -n ${FAIL_STOPS:-} ]]; then [[ "$1" == is-active ]] && exit 0; exit 1; fi
case "`+name+` $*" in
  "systemctl is-active"*) exit 3 ;;
  "kind get clusters"*) exit 0 ;;
  "kubeadm reset"*) rm -f `+filepath.Join(h.guest, "kubernetes", "manifests")+`/* ;;
esac
exit 0`)
	}
	stub("ip", `case "$*" in
  "-4 route show exact "*) cat `+filepath.Join(root, "route")+` 2>/dev/null || true ;;
  "-4 route get "*) echo "172.17.0.2 dev docker0 src 172.17.0.1" ;;
  "-4 route replace "*) echo "$4 via $6 dev $8 " >`+filepath.Join(root, "route")+` ;;
  "-4 route del "*) [[ -z ${FAIL_STOPS:-} ]] || exit 2; rm -f `+filepath.Join(root, "route")+` ;;
esac`)
	return h
}

func (h *scriptHost) write(path, content string) {
	h.t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

func (h *scriptHost) run(phase string, extra map[string]string) (string, error) {
	u, _ := user.Current()
	env := []string{"PATH=" + h.bin + ":/usr/bin:/bin", "HOME=" + h.root, "PHASE=" + phase, "HOST_CONTAINER=dsx-site-host",
		"OPERATOR=" + u.Username, "GUEST=csc-host", "GUEST_DIR=" + filepath.Join(h.guest, "dante-nvke"), "NVKE_DIR=" + h.nvkeDir,
		"CLUSTER_NAME=dsx-sim-csc", "KUBERNETES_DIR=" + filepath.Join(h.guest, "kubernetes")}
	for k, v := range extra {
		env = append(env, k+"="+v)
	}
	cmd := exec.Command("bash", "-c", provisionScript)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (h *scriptHost) destroyEnv() map[string]string {
	return map[string]string{"RESET_NODE": "true", "KUBECONFIG_PATH": filepath.Join(h.nvkeDir, "dsx-sim-csc.kubeconfig"),
		"CA_PATH": filepath.Join(h.nvkeDir, "dsx-sim-csc-ca.crt"), "ENCRYPTION_KEY_PATH": filepath.Join(h.nvkeDir, "dsx-sim-csc-etcd-encryption-key.json")}
}

// provisioned runs the route phase, which records what it adds, records the bootstrap as the start phase does,
// and writes the outputs the collect phase writes.
func (h *scriptHost) provisioned() {
	h.t.Helper()
	if out, err := h.run("route", map[string]string{"HOST_ROUTES": "10.44.0.0/15"}); err != nil || !strings.Contains(out, "NVKE_ROUTE_RESULT") {
		h.t.Fatalf("route: %v\n%s", err, out)
	}
	doc := h.state()
	doc["bootstrap"] = true
	data, _ := json.Marshal(doc)
	h.write(filepath.Join(h.nvkeDir, "dsx-sim-csc.dante-state.json"), string(data))
	for _, f := range []string{"dsx-sim-csc.kubeconfig", "dsx-sim-csc-ca.crt", "dsx-sim-csc-etcd-encryption-key.json"} {
		h.write(filepath.Join(h.nvkeDir, f), "x")
	}
}

func (h *scriptHost) state() map[string]any {
	data, err := os.ReadFile(filepath.Join(h.nvkeDir, "dsx-sim-csc.dante-state.json"))
	if err != nil {
		return nil
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		h.t.Fatal(err)
	}
	return doc
}

func TestRouteIsRecordedOnlyWhenThisTaskAddsIt(t *testing.T) {
	h := newScriptHost(t)
	// A route someone else added is used but not recorded, so destroy leaves it.
	h.write(filepath.Join(h.root, "route"), "10.44.0.0/15 via 172.17.0.2 dev docker0 \n")
	if out, err := h.run("route", map[string]string{"HOST_ROUTES": "10.44.0.0/15"}); err != nil || !strings.Contains(out, `"10.44.0.0/15 via 172.17.0.2 dev docker0"`) {
		t.Fatalf("%v\n%s", err, out)
	}
	if h.state() != nil {
		t.Fatalf("a route this task did not add was recorded: %v", h.state())
	}
	if err := os.Remove(filepath.Join(h.root, "route")); err != nil {
		t.Fatal(err)
	}
	if out, err := h.run("route", map[string]string{"HOST_ROUTES": "10.44.0.0/15"}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if routes, _ := h.state()["routes"].([]any); len(routes) != 1 || routes[0] != "10.44.0.0/15 via 172.17.0.2 dev docker0" {
		t.Fatalf("state = %v", h.state())
	}
}

func TestDestroyOnACleanHostChangesNothing(t *testing.T) {
	h := newScriptHost(t)
	out, err := h.run("destroy", h.destroyEnv())
	if err != nil || !strings.Contains(out, `NVKE_DESTROY_RESULT {"state":"absent"}`) {
		t.Fatalf("%v\n%s", err, out)
	}
	calls, _ := os.ReadFile(h.log)
	for _, tool := range []string{"systemctl", "kubeadm", "kind", "ip -4 route del", "rm"} {
		if strings.Contains(string(calls), tool) {
			t.Fatalf("a clean-host destroy ran %q:\n%s", tool, calls)
		}
	}
	if _, err := os.Stat(filepath.Join(h.guest, "dante-nvke")); err != nil {
		t.Fatal("a clean-host destroy touched the guest directory")
	}
}

func TestDestroyRemovesOnlyRecordedResourcesAndVerifies(t *testing.T) {
	h := newScriptHost(t)
	h.provisioned()
	out, err := h.run("destroy", h.destroyEnv())
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var result DestroyResult
	if err := decodeMarker([]byte(out), "NVKE_DESTROY_RESULT ", &result); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if result.State != "removed" || !result.GuestReachable || !result.NodeReset || len(result.RemovedFiles) != 3 || strings.Join(result.RemovedRoutes, ",") != "10.44.0.0/15" {
		t.Fatalf("result = %+v\n%s", result, out)
	}
	if h.state() != nil {
		t.Fatal("the record is still there")
	}
	if _, err := os.Stat(filepath.Join(h.guest, "dante-nvke")); !os.IsNotExist(err) {
		t.Fatal("the guest directory is still there")
	}
	// A second destroy finds no record and changes nothing.
	if out, err := h.run("destroy", h.destroyEnv()); err != nil || !strings.Contains(out, `"state":"absent"`) {
		t.Fatalf("second destroy: %v\n%s", err, out)
	}
}

func TestDestroyFailsAndKeepsTheRecordWhenAStopFails(t *testing.T) {
	h := newScriptHost(t)
	h.provisioned()
	env := h.destroyEnv()
	env["FAIL_STOPS"] = "1"
	out, err := h.run("destroy", env)
	if err == nil {
		t.Fatalf("destroy succeeded with every stop failing:\n%s", out)
	}
	if strings.Contains(out, "NVKE_DESTROY_RESULT") {
		t.Fatalf("destroy reported a result after a failure:\n%s", out)
	}
	if h.state() == nil {
		t.Fatal("the record was removed after a failure")
	}
	if _, err := os.Stat(filepath.Join(h.nvkeDir, "dsx-sim-csc.kubeconfig")); err != nil {
		t.Fatal("the kubeconfig was removed after a failure")
	}
	// The route removal fails on its own too: the record and the route stay.
	h2 := newScriptHost(t)
	h2.provisioned()
	if err := os.WriteFile(filepath.Join(h2.bin, "ip"), []byte("#!/usr/bin/env bash\ncase \"$*\" in\n  \"-4 route show exact \"*) echo \"10.44.0.0/15 via 172.17.0.2 dev docker0 \" ;;\n  \"-4 route del \"*) exit 2 ;;\nesac\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := h2.run("destroy", h2.destroyEnv()); err == nil || h2.state() == nil {
		t.Fatalf("a failed route removal: err = %v, state = %v\n%s", err, h2.state(), out)
	}
}

func TestDestroyAfterTheSiteIsGoneCleansTheTargetOnly(t *testing.T) {
	h := newScriptHost(t)
	h.provisioned()
	env := h.destroyEnv()
	env["DOCKER_RUNNING"] = "false"
	out, err := h.run("destroy", env)
	if err != nil || !strings.Contains(out, `"guest_reachable": false`) || h.state() != nil {
		t.Fatalf("%v, state = %v\n%s", err, h.state(), out)
	}
}
