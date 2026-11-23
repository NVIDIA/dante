// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package local_identity

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// startStubs model the host tools start.sh drives: docker knows whether the
// OpenBao container exists, and curl answers OpenBao's API from a seal state
// that an unseal request changes, as OpenBao does.
var startStubs = map[string]string{
	"sudo":  "#!/usr/bin/env bash\n[ \"$1\" = -n ] && shift\nexec \"$@\"\n",
	"ip":    "#!/usr/bin/env bash\necho \"    inet $IDENTITY_ADDRESS/32 scope global eth0\"\n",
	"chown": "#!/usr/bin/env bash\necho \"chown $*\" >> \"$STUB_STATE/calls.log\"\n",
	// install records its owner and installs without it, as an unprivileged user can.
	"install": `#!/usr/bin/env bash
echo "install $*" >> "$STUB_STATE/calls.log"
args=(); while [ $# -gt 0 ]; do case "$1" in -o|-g) shift ;; *) args+=("$1") ;; esac; shift; done
exec /usr/bin/env -u PATH /usr/bin/install "${args[@]}"
`,
	"openssl": `#!/usr/bin/env bash
case "$*" in *subjectAltName*) echo "    IP Address:$(cat "$STUB_STATE/san" 2>/dev/null || echo "$IDENTITY_ADDRESS")"; exit 0 ;; esac
while [ $# -gt 0 ]; do case "$1" in -keyout|-out) : > "$2"; shift ;; esac; shift; done
`,
	"docker": `#!/usr/bin/env bash
echo "docker $*" >> "$STUB_STATE/calls.log"
case "$1 $2" in
  "image inspect") case "$*" in *.Id*) echo sha256:pinned ;; esac ;;
  "container inspect") [ -e "$STUB_STATE/container" ] || { echo "Error: No such container: dante-local-openbao" >&2; exit 1; }
    case "$*" in *Mounts*) cat "$STUB_STATE/mounts" 2>/dev/null || echo "$IDENTITY_DIR/pki" ;; *Running*) [ -e "$STUB_STATE/stopped" ] && echo false || echo true ;;
      *openbao-version*) cat "$STUB_STATE/label" 2>/dev/null || true ;; esac ;;
  "start dante-local-openbao") rm -f "$STUB_STATE/stopped" ;;
  "rm -f") rm -f "$STUB_STATE/container" ;;
  "run --rm") case "$*" in *" -u openbao") echo 100 ;; *" -g openbao") echo 1000 ;; esac ;;
  "run -d") : > "$STUB_STATE/container"; rm -f "$STUB_STATE/stopped"
    for a in "$@"; do case "$a" in dante.openbao-version=*) echo "${a#*=}" > "$STUB_STATE/label" ;; esac; done; echo cid ;;
esac
`,
	"curl": `#!/usr/bin/env bash
echo "curl $*" >> "$STUB_STATE/calls.log"
case "$*" in
  *--cacert*https://*/v1/sys/seal-status*) echo "{\"initialized\":$(cat "$STUB_STATE/initialized"),\"sealed\":$(cat "$STUB_STATE/sealed")}" ;;
  *--cacert*https://*/v1/sys/init*) echo true > "$STUB_STATE/initialized"; echo '{"keys_base64":["unseal-key"],"root_token":"root-token"}' ;;
  *--cacert*https://*/v1/sys/unseal*) grep -q unseal-key && echo false > "$STUB_STATE/sealed" ;;
  *) exit 7 ;;
esac
`,
}

// runStart runs start.sh with the stubs; sealed is OpenBao's state when it starts.
func runStart(t *testing.T, container bool, sealed string) (dir, calls string) {
	t.Helper()
	dir, calls, err := startOnce(t, container, sealed)
	if err != nil {
		t.Fatalf("start.sh: %v\n%s", err, calls)
	}
	return dir, calls
}

func startOnce(t *testing.T, container bool, sealed string) (dir, calls string, runErr error) {
	state := map[string]string{"sealed": sealed, "initialized": "false"}
	if container {
		state["container"], state["initialized"] = "", "true"
		state["init.json"] = `{"keys_base64":["unseal-key"],"root_token":"root-token"}`
	}
	return startOnceWith(t, state)
}

// startOnceWith runs start.sh with the stubs and this stub state; "init.json"
// is the init record in data_dir.
func startOnceWith(t *testing.T, state map[string]string) (dir, calls string, runErr error) {
	t.Helper()
	return startIn(t, t.TempDir(), state)
}

// startIn runs start.sh in dir, which may hold an earlier run's stub state and data_dir.
func startIn(t *testing.T, dir string, state map[string]string) (data, calls string, runErr error) {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	bin, stateDir, data := filepath.Join(dir, "bin"), filepath.Join(dir, "state"), filepath.Join(dir, "identity")
	for _, d := range []string{bin, stateDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range startStubs {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// A deployment's data_dir carries the marker; "foreign" fills data_dir with another file instead.
	if _, deployed := state["container"]; deployed {
		state[".dante-local-identity"] = ""
	}
	for name, content := range state {
		path := filepath.Join(stateDir, name)
		switch name {
		case "init.json":
			path = filepath.Join(data, "openbao", name)
		case ".dante-local-identity", "foreign":
			path = filepath.Join(data, name)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// The SSH supervisor runs scripts with umask 077.
	cmd := exec.Command("bash", "-c", "umask 077\n"+startScript)
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "STUB_STATE="+stateDir, "IDENTITY_ADDRESS=192.0.2.10",
		"IDENTITY_DIR="+data, "OPENBAO_IMAGE=quay.io/openbao/openbao:2.4.1"+testDigest, "WAIT_TIMEOUT_SECONDS=30")
	out, err := cmd.CombinedOutput()
	log, _ := os.ReadFile(filepath.Join(stateDir, "calls.log"))
	if err != nil {
		return data, string(out) + string(log), err
	}
	return data, string(log), nil
}

// After a host or Docker restart the container comes back sealed; a deploy
// rerun unseals it, and leaves an unsealed one alone.
func TestStartUnsealsASealedOpenBaoAndOnlyThen(t *testing.T) {
	_, calls := runStart(t, true, "true")
	if strings.Count(calls, "/v1/sys/unseal") != 1 || strings.Contains(calls, "/v1/sys/init") {
		t.Fatalf("restart of a sealed store:\n%s", calls)
	}
	_, calls = runStart(t, true, "false")
	if strings.Contains(calls, "/v1/sys/unseal") || strings.Contains(calls, "/v1/sys/init") {
		t.Fatalf("rerun on an unsealed store:\n%s", calls)
	}
}

// OpenBao listens only on TLS, runs as the image's openbao user, and keeps its
// data in a 0700 directory that user owns.
func TestStartServesTLSOnlyAndLocksTheDataDirectory(t *testing.T) {
	// A new OpenBao reports itself sealed until its first unseal.
	data, calls := runStart(t, false, "true")
	config, err := os.ReadFile(filepath.Join(data, "openbao", "config", "bao.hcl"))
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(data, "openbao", "config", "bao.hcl")); err != nil || info.Mode().Perm() != 0o644 {
		t.Fatalf("bao.hcl must be readable by the OpenBao user: %v", err)
	}
	if strings.Count(string(config), "listener") != 1 || strings.Contains(string(config), "tls_disable") ||
		!strings.Contains(string(config), `tls_cert_file = "/openbao/pki/server.pem"`) ||
		!strings.Contains(string(config), `api_addr      = "https://192.0.2.10:8200"`) {
		t.Fatalf("bao.hcl:\n%s", config)
	}
	if strings.Contains(calls, "http://") || strings.Contains(startScript, "8280") {
		t.Fatalf("a plain-HTTP call or listener:\n%s", calls)
	}
	info, err := os.Stat(filepath.Join(data, "openbao", "data"))
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("data directory mode = %v, %v", info.Mode().Perm(), err)
	}
	if !strings.Contains(calls, "chown 100:1000 "+filepath.Join(data, "openbao", "data")+"\n") ||
		!strings.Contains(calls, "docker run -d --name dante-local-openbao --network host --restart unless-stopped --user 100:1000 ") {
		t.Fatalf("owner or container user:\n%s", calls)
	}
	if !strings.Contains(calls, "/v1/sys/init") || !strings.Contains(calls, "/v1/sys/unseal") {
		t.Fatalf("first start:\n%s", calls)
	}
	// The server key stays 0600; OpenBao reads its own 0400 copy.
	key, err := os.Stat(filepath.Join(data, "pki", "server.key"))
	if err != nil || key.Mode().Perm() != 0o600 || !strings.Contains(string(config), `tls_key_file  = "/openbao/pki/openbao.key"`) ||
		!strings.Contains(calls, "install -m 0400 -o 100 -g 1000 "+filepath.Join(data, "pki", "server.key")+" "+filepath.Join(data, "pki", "openbao.key")) {
		t.Fatalf("server key: %v %v\n%s", key.Mode().Perm(), err, calls)
	}
	if info, err := os.Stat(filepath.Join(data, "openbao", "init.json")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("init record: %v", err)
	}
}

// An initialized OpenBao without its init record cannot be unsealed: the run
// stops and says how to recover, and does not initialize again.
func TestStartStopsOnAnInitializedStoreWithoutItsRecord(t *testing.T) {
	// The container is there and the store is initialized, but the record is gone.
	dir, out, err := startOnceWith(t, map[string]string{"container": "", "initialized": "true", "sealed": "true"})
	if err == nil || !strings.Contains(out, "init.json is missing") || strings.Contains(out, "/v1/sys/init") {
		t.Fatalf("lost record in %s: %v\n%s", dir, err, out)
	}
}

// A container with the expected name that does not mount data_dir belongs to
// another deployment: start.sh stops instead of using it.
func TestStartRefusesAnotherDeploymentsContainer(t *testing.T) {
	_, out, err := startOnceWith(t, map[string]string{"container": "", "initialized": "true", "sealed": "false", "mounts": "/var/lib/dante/local-identity.1/pki"})
	if err == nil || !strings.Contains(out, "is not this deployment's") {
		t.Fatalf("foreign container: %v\n%s", err, out)
	}
}

// The certificate names the address: a rerun with another address stops
// with a recovery hint instead of waiting for a listener that never comes.
func TestStartStopsWhenTheAddressChanged(t *testing.T) {
	_, out, err := startOnceWith(t, map[string]string{"container": "", "initialized": "true", "sealed": "false", "san": "192.0.2.99",
		"init.json": `{"keys_base64":["unseal-key"],"root_token":"root-token"}`})
	if err == nil || !strings.Contains(out, "is not for 192.0.2.10") {
		t.Fatalf("changed address: %v\n%s", err, out)
	}
}

// data_dir is the task's alone: a directory that holds other files is refused.
func TestStartRefusesADirectoryItDidNotMake(t *testing.T) {
	_, out, err := startOnceWith(t, map[string]string{"initialized": "false", "sealed": "true", "foreign": "data"})
	if err == nil || !strings.Contains(out, "is not a local identity data directory") {
		t.Fatalf("foreign directory: %v\n%s", err, out)
	}
}

// A rerun keeps a running container, starts a stopped one, and creates the
// container again when its settings changed or it has no settings label (a
// container from an earlier version). The data in data_dir stays.
func TestStartKeepsStartsOrReplacesTheContainer(t *testing.T) {
	dir := t.TempDir()
	run := func(extra map[string]string) string {
		t.Helper()
		state := map[string]string{"sealed": "false", "initialized": "true"}
		for k, v := range extra {
			state[k] = v
		}
		_, calls, err := startIn(t, dir, state)
		if err != nil {
			t.Fatalf("start.sh: %v\n%s", err, calls)
		}
		return calls
	}
	if calls := run(map[string]string{"initialized": "false", "sealed": "true"}); !strings.Contains(calls, "docker run -d") {
		t.Fatalf("first start:\n%s", calls)
	}
	stub := filepath.Join(dir, "state")
	mark := func() int { log, _ := os.ReadFile(filepath.Join(stub, "calls.log")); return len(log) }
	since := func(n int) string { log, _ := os.ReadFile(filepath.Join(stub, "calls.log")); return string(log[n:]) }
	n := mark()
	run(nil)
	if calls := since(n); strings.Contains(calls, "docker rm") || strings.Contains(calls, "docker run -d") || strings.Contains(calls, "docker start") {
		t.Fatalf("an unchanged rerun touched the container:\n%s", calls)
	}
	n = mark()
	run(map[string]string{"stopped": ""})
	if calls := since(n); !strings.Contains(calls, "docker start dante-local-openbao") || strings.Contains(calls, "docker run -d") {
		t.Fatalf("stopped container:\n%s", calls)
	}
	if err := os.Remove(filepath.Join(stub, "label")); err != nil {
		t.Fatal(err)
	}
	n = mark()
	run(nil)
	if calls := since(n); !strings.Contains(calls, "docker rm -f -v dante-local-openbao") || !strings.Contains(calls, "docker run -d") {
		t.Fatalf("a container without the settings label was kept:\n%s", calls)
	}
}
