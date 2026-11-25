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

// writeStubs writes executable stubs into a new bin directory and returns it.
func writeStubs(t *testing.T, dir string, stubs map[string]string) string {
	t.Helper()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range stubs {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return bin
}

func runScript(t *testing.T, script, bin string, env ...string) (string, error) {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	cmd := exec.Command("bash", "-c", script)
	cmd.Env = append(append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH")), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// bao.sh hands the root token and the body to bao on stdin. The docker stub
// runs the in-container command on this host, with a bao stub that records
// what it got, so the test covers the split between the token and the body.
func TestBaoScriptSendsTheTokenAndBodyOnStdin(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "identity")
	if err := os.MkdirAll(filepath.Join(data, "openbao"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "openbao", "init.json"), []byte(`{"root_token":"root-token-value","keys_base64":["k"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	bin := writeStubs(t, dir, map[string]string{
		"sudo": "#!/usr/bin/env bash\n[ \"$1\" = -n ] && shift\nexec \"$@\"\n",
		"docker": `#!/usr/bin/env bash
printf '%s\n' "$@" > "$STUB_STATE/docker.args"
shift 2
while [ "$1" = -e ]; do export "$2"; shift 2; done
shift
exec "$@"
`,
		"bao": `#!/usr/bin/env bash
printf '%s' "$BAO_TOKEN" > "$STUB_STATE/token"
cat > "$STUB_STATE/body"
printf '%s\n' "$BAO_ADDR" "$BAO_CACERT" "${BAO_NAMESPACE:-}" "$@" > "$STUB_STATE/bao.args"
echo '{"data":{}}'
`,
	})
	body := "{\"data\":{\"password\":\"line one\\nline two\"}}"
	out, err := runScript(t, baoScript, bin, "STUB_STATE="+dir, "IDENTITY_DIR="+data, "BAO_ADDRESS=192.0.2.10",
		"BAO_NAMESPACE=site-ns", "BAO_ARGS=write\n-format=json\nkv/components/data/app/db\n-", "BAO_INPUT="+body)
	if err != nil {
		t.Fatalf("bao.sh: %v\n%s", err, out)
	}
	if got := readFile(t, filepath.Join(dir, "token")); got != "root-token-value" {
		t.Fatalf("token = %q", got)
	}
	if got := readFile(t, filepath.Join(dir, "body")); got != body {
		t.Fatalf("body = %q", got)
	}
	wantArgs := "https://192.0.2.10:8200\n/openbao/pki/ca.pem\nsite-ns\nwrite\n-format=json\nkv/components/data/app/db\n-\n"
	if got := readFile(t, filepath.Join(dir, "bao.args")); got != wantArgs {
		t.Fatalf("bao arguments = %q", got)
	}
	if args := readFile(t, filepath.Join(dir, "docker.args")); strings.Contains(args, "root-token-value") || strings.Contains(args, "line one") ||
		!strings.HasPrefix(args, "exec\n-i\n") {
		t.Fatalf("docker arguments = %q", args)
	}
}

// keycloakStubs model Docker for keycloak.sh: one container whose existence,
// mounts and realm-version label live in STUB_STATE.
var keycloakStubs = map[string]string{
	"sudo":  "#!/usr/bin/env bash\n[ \"$1\" = -n ] && shift\nexec \"$@\"\n",
	"chown": "#!/usr/bin/env bash\necho \"chown $*\" >> \"$STUB_STATE/calls.log\"\n",
	// curl answers the realm on the issuer's listener while the container runs and is ready.
	"curl": `#!/usr/bin/env bash
case "$*" in
  *"--cacert $IDENTITY_DIR/pki/ca.pem https://192.0.2.10:8543/realms/site"|*"http://192.0.2.10:8580/realms/site")
    [ -e "$STUB_STATE/container" ] && [ ! -e "$STUB_STATE/stopped" ] && [ ! -e "$STUB_STATE/unready" ] ;;
  *) exit 7 ;;
esac
`,
	"install": `#!/usr/bin/env bash
echo "install $*" >> "$STUB_STATE/calls.log"
args=(); while [ $# -gt 0 ]; do case "$1" in -o|-g) shift ;; *) args+=("$1") ;; esac; shift; done
exec /usr/bin/env -u PATH /usr/bin/install "${args[@]}"
`,
	"docker": `#!/usr/bin/env bash
echo "docker $*" >> "$STUB_STATE/calls.log"
case "$1 $2" in
  "image inspect") case "$*" in *Config.User*) echo 1000 ;; esac ;;
  "container inspect")
    [ -e "$STUB_STATE/container" ] || { echo "Error: No such container: dante-local-keycloak" >&2; exit 1; }
    case "$*" in *Mounts*) cat "$STUB_STATE/mounts" ;; *realm-version*) cat "$STUB_STATE/container" ;; *Running*) [ -e "$STUB_STATE/stopped" ] && echo false || echo true ;; *) echo /dante-local-keycloak ;; esac ;;
  "start dante-local-keycloak") rm -f "$STUB_STATE/stopped" ;;
  "rm -f") rm -f "$STUB_STATE/container" ;;
  "run -d") for a in "$@"; do case "$a" in dante.realm-version=*) echo "${a#*=}" > "$STUB_STATE/container" ;; esac; done
    echo "$IDENTITY_DIR/pki" > "$STUB_STATE/mounts" ;;
esac
`,
}

func runKeycloak(t *testing.T, dir, realm string, httpIssuer ...string) (string, error) {
	t.Helper()
	timeout := "30"
	if _, err := os.Stat(filepath.Join(dir, "unready")); err == nil {
		timeout = "1"
	}
	bin := writeStubs(t, dir, keycloakStubs)
	issuer := "false"
	if len(httpIssuer) > 0 {
		issuer = httpIssuer[0]
	}
	return runScript(t, keycloakScript, bin, "STUB_STATE="+dir, "IDENTITY_ADDRESS=192.0.2.10", "IDENTITY_DIR="+filepath.Join(dir, "identity"),
		"KEYCLOAK_IMAGE=quay.io/keycloak/keycloak:26.4.2"+testDigest, "REALM=site", "REALM_JSON="+realm, "HTTP_ISSUER="+issuer, "WAIT_TIMEOUT_SECONDS="+timeout)
}

// keycloak.sh imports the realm from a 0600 file, keeps a running Keycloak
// when nothing changed, starts it again from the new import when the realm
// or the issuer changed, and refuses another deployment's container.
func TestKeycloakScriptImportsTheRealmAndStartsAgainOnlyWhenItChanges(t *testing.T) {
	dir := t.TempDir()
	importDir := filepath.Join(dir, "identity", "keycloak", "import")
	if err := os.MkdirAll(importDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(importDir, "old-realm.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "identity", "pki"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "identity", "pki", "server.key"), []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	calls := func() string { return readFile(t, filepath.Join(dir, "calls.log")) }

	if out, err := runKeycloak(t, dir, `{"realm":"site","clients":[{"secret":"realm-secret-one"}]}`); err != nil {
		t.Fatalf("first start: %v\n%s", err, out)
	}
	realmFile := filepath.Join(importDir, "site.json")
	info, err := os.Stat(realmFile)
	if err != nil || info.Mode().Perm() != 0o600 || readFile(t, realmFile) != `{"realm":"site","clients":[{"secret":"realm-secret-one"}]}` {
		t.Fatalf("realm file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(importDir, "old-realm.json")); !os.IsNotExist(err) {
		t.Fatal("a stale realm file is still in the import folder")
	}
	first := calls()
	if strings.Count(first, "docker run -d") != 1 || !strings.Contains(first, " start-dev --import-realm ") ||
		!strings.Contains(first, "--https-certificate-key-file=/pki/keycloak.key") || strings.Contains(first, "realm-secret-one") ||
		!strings.Contains(first, "install -m 0600 -o 1000 /dev/stdin "+realmFile) ||
		!strings.Contains(first, "install -m 0400 -o 1000 "+filepath.Join(dir, "identity", "pki", "server.key")) {
		t.Fatalf("first start:\n%s", first)
	}

	if out, err := runKeycloak(t, dir, `{"realm":"site","clients":[{"secret":"realm-secret-one"}]}`); err != nil {
		t.Fatalf("rerun: %v\n%s", err, out)
	}
	if rerun := strings.TrimPrefix(calls(), first); strings.Contains(rerun, "docker rm") || strings.Contains(rerun, "docker run") {
		t.Fatalf("a rerun with the same realm replaced Keycloak:\n%s", rerun)
	}

	// A stopped Keycloak with the same realm is started, not created again.
	if err := os.WriteFile(filepath.Join(dir, "stopped"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	before := calls()
	if out, err := runKeycloak(t, dir, `{"realm":"site","clients":[{"secret":"realm-secret-one"}]}`); err != nil {
		t.Fatalf("stopped: %v\n%s", err, out)
	}
	if stopped := strings.TrimPrefix(calls(), before); !strings.Contains(stopped, "docker start dante-local-keycloak") || strings.Contains(stopped, "docker run") {
		t.Fatalf("a stopped Keycloak was not started:\n%s", stopped)
	}

	before = calls()
	if out, err := runKeycloak(t, dir, `{"realm":"site","clients":[{"secret":"realm-secret-two"}]}`); err != nil {
		t.Fatalf("changed realm: %v\n%s", err, out)
	}
	if changed := strings.TrimPrefix(calls(), before); !strings.Contains(changed, "docker rm -f -v dante-local-keycloak") || !strings.Contains(changed, "docker run -d") {
		t.Fatalf("a changed realm did not start Keycloak again:\n%s", changed)
	}

	// The same realm with the plain-HTTP issuer: Keycloak starts again with the new issuer.
	before = calls()
	if out, err := runKeycloak(t, dir, `{"realm":"site","clients":[{"secret":"realm-secret-two"}]}`, "true"); err != nil {
		t.Fatalf("changed issuer: %v\n%s", err, out)
	}
	if changed := strings.TrimPrefix(calls(), before); !strings.Contains(changed, "docker rm -f -v dante-local-keycloak") ||
		!strings.Contains(changed, "--hostname=http://192.0.2.10:8580 ") {
		t.Fatalf("a changed issuer did not start Keycloak again:\n%s", changed)
	}

	// A realm that does not answer fails the run with the probed address.
	if err := os.WriteFile(filepath.Join(dir, "unready"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := runKeycloak(t, dir, `{"realm":"site","clients":[{"secret":"realm-secret-two"}]}`, "true"); err == nil ||
		!strings.Contains(out, "did not serve realm site at http://192.0.2.10:8580/realms/site") {
		t.Fatalf("unready realm: %v\n%s", err, out)
	}
	if err := os.Remove(filepath.Join(dir, "unready")); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "mounts"), []byte(filepath.Join(dir, "identity.1", "pki")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := runKeycloak(t, dir, `{"realm":"site","clients":[{"secret":"realm-secret-three"}]}`); err == nil || !strings.Contains(out, "is not this deployment's") {
		t.Fatalf("another deployment's container: %v\n%s", err, out)
	}
}

// stop.sh stops when Docker fails, instead of reading the failure as an
// absent container and purging data_dir.
func TestStopScriptKeepsTheDataWhenDockerFails(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "identity")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := writeStubs(t, dir, map[string]string{
		"sudo":   "#!/usr/bin/env bash\n[ \"$1\" = -n ] && shift\nexec \"$@\"\n",
		"docker": "#!/usr/bin/env bash\necho 'Cannot connect to the Docker daemon' >&2\nexit 1\n",
	})
	out, err := runScript(t, stopScript, bin, "IDENTITY_DIR="+data, "PURGE=true")
	if err == nil || !strings.Contains(out, "cannot inspect container") {
		t.Fatalf("stop.sh with a failing Docker: %v\n%s", err, out)
	}
	if _, err := os.Stat(data); err != nil {
		t.Fatal("data_dir was purged although Docker failed")
	}
}

// A failed removal exits non-zero and keeps data_dir; purge refuses a
// directory without the deployment's marker.
func TestStopScriptKeepsTheDataWhenARemovalFailsOrTheDirectoryIsNotOurs(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "identity")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := writeStubs(t, dir, map[string]string{
		"sudo": "#!/usr/bin/env bash\n[ \"$1\" = -n ] && shift\nexec \"$@\"\n",
		"docker": `#!/usr/bin/env bash
case "$1 $2" in
  "container inspect") case "$*" in *Mounts*) echo "$IDENTITY_DIR/pki" ;; *) echo /x ;; esac ;;
  "rm -f") echo "Error: removal failed" >&2; exit 1 ;;
esac
`,
	})
	out, err := runScript(t, stopScript, bin, "IDENTITY_DIR="+data, "PURGE=true")
	if err == nil || !strings.Contains(out, "cannot remove dante-local-keycloak") {
		t.Fatalf("failed removal: %v\n%s", err, out)
	}
	if _, err := os.Stat(data); err != nil {
		t.Fatal("data_dir was purged although a removal failed")
	}
	absent := writeStubs(t, filepath.Join(dir, "absent"), map[string]string{
		"sudo":   "#!/usr/bin/env bash\n[ \"$1\" = -n ] && shift\nexec \"$@\"\n",
		"docker": "#!/usr/bin/env bash\necho 'Error: No such container' >&2\nexit 1\n",
	})
	out, err = runScript(t, stopScript, absent, "IDENTITY_DIR="+data, "PURGE=true")
	if err == nil || !strings.Contains(out, "is not a local identity data directory") {
		t.Fatalf("unmarked directory: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(data, ".dante-local-identity"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := runScript(t, stopScript, absent, "IDENTITY_DIR="+data, "PURGE=true"); err != nil {
		t.Fatalf("marked directory: %v\n%s", err, out)
	}
	if _, err := os.Stat(data); !os.IsNotExist(err) {
		t.Fatal("a marked data_dir was not purged")
	}
}
