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

// The OpenBao image declares volumes that docker creates as anonymous volumes
// for the container; removing the container without -v leaves them behind.
func TestStopScriptRemovesTheContainersAnonymousVolumes(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	dir := t.TempDir()
	bin, state := filepath.Join(dir, "bin"), filepath.Join(dir, "state")
	for _, d := range []string{bin, state} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// A stub docker with both containers mounting IDENTITY_DIR; each has one
	// anonymous volume, which only "rm -v" removes.
	stubs := map[string]string{
		"sudo": "#!/usr/bin/env bash\n[ \"$1\" = -n ] && shift\nexec \"$@\"\n",
		"docker": `#!/usr/bin/env bash
echo "docker $*" >> "$STUB_STATE/docker.log"
case "$1 $2" in
  "container inspect") n=${*: -1}; [ -e "$STUB_STATE/c-$n" ] || { echo "Error: No such container: $n" >&2; exit 1; }
    case "$*" in *Mounts*) echo "$IDENTITY_DIR/pki" ;; *) echo "/$n" ;; esac ;;
  "rm -f") shift 2; v=false; [ "$1" = -v ] && { v=true; shift; }; rm -f "$STUB_STATE/c-$1"; $v && rm -f "$STUB_STATE/vol-$1" ;;
esac
`,
	}
	for name, content := range stubs {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []string{"dante-local-openbao", "dante-local-keycloak"} {
		for _, f := range []string{"c-" + c, "vol-" + c} {
			if err := os.WriteFile(filepath.Join(state, f), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	cmd := exec.Command("bash", "-c", stopScript)
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "STUB_STATE="+state, "IDENTITY_DIR="+filepath.Join(dir, "identity"), "PURGE=false")
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "removed dante-local-openbao") {
		t.Fatalf("stop.sh: %v\n%s", err, out)
	}
	if left, _ := filepath.Glob(filepath.Join(state, "vol-*")); len(left) != 0 {
		log, _ := os.ReadFile(filepath.Join(state, "docker.log"))
		t.Fatalf("anonymous volumes left: %v\n%s", left, log)
	}
}
