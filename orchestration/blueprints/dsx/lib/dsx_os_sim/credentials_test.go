// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package dsx_os_sim

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The credentials stage writes owner-only files, but later stages run as the same process and must create files that
// the operator can read (the InfraSim source that root clones and the operator builds). The stage must write the
// credential files under umask 077 and then restore the caller's umask.
func TestCredentialsStageRestoresUmask(t *testing.T) {
	install, err := exec.LookPath("install")
	if err != nil {
		t.Fatal(err)
	}
	password := strings.Repeat("a1", 32)
	for _, test := range []struct{ source, umask string }{
		{"input", "0022"}, {"existing", "0022"}, {"generated", "0022"}, {"input", "0027"},
	} {
		t.Run(test.source+"-"+test.umask, func(t *testing.T) {
			h := newDestroyHarness(t, "exit 0\n")
			secrets := filepath.Join(h.root, "work/dsx-site/secrets")
			// The harness user cannot hand files to another user: check the owner and group options, then drop them.
			h.write(filepath.Join(h.stubs, "install"), "#!/bin/bash\nargs=()\nwhile (($#)); do\n"+
				"  case $1 in -o|-g) [[ $2 == operator ]] || exit 1; shift 2 ;; *) args+=(\"$1\"); shift ;; esac\n"+
				"done\nexec "+install+" \"${args[@]}\"\n")
			// chown runs after the writes and before the final chmod: the files must already be owner-only.
			h.write(filepath.Join(h.stubs, "chown"), "#!/bin/bash\n"+
				"[[ $(umask) == 0077 ]] || { echo \"chown: umask $(umask)\" >&2; exit 1; }\n"+
				"[[ $1 == operator:operator ]] || exit 1\nshift\n"+
				"for f in \"$@\"; do [[ $(stat -c %a \"$f\") == 600 ]] || { echo \"chown: $f is not 600\" >&2; exit 1; }; done\n")
			h.write(filepath.Join(h.stubs, "openssl"), "#!/bin/sh\necho "+password+"\n")
			switch test.source {
			case "input":
				h.write(filepath.Join(h.root, "inputs/redfish-password"), password+"\n")
			case "existing":
				if err := os.MkdirAll(secrets, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(secrets, "redfish-password"), []byte(password+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			script, err := os.ReadFile(filepath.Join(h.root, "assets/dsx-site.sh"))
			if err != nil {
				t.Fatal(err)
			}
			// The functions without the final `main "$@"` call.
			body := strings.TrimSuffix(strings.TrimRight(string(script), "\n"), `main "$@"`)
			if body == strings.TrimRight(string(script), "\n") {
				t.Fatal(`dsx-site.sh no longer ends with main "$@"`)
			}
			library := filepath.Join(h.root, "assets/dsx-site-functions.sh")
			h.write(library, body)

			command := exec.Command("bash", "-c", `set -euo pipefail; umask "$2"; source "$1"; stage_credentials; umask`, "test",
				library, test.umask)
			command.Env = []string{
				"PATH=" + h.stubs + ":" + os.Getenv("PATH"),
				"DSX_SITE_WORK_DIR=" + filepath.Join(h.root, "work"), "DSX_SITE_INPUTS_DIR=" + filepath.Join(h.root, "inputs"),
				"DSX_SITE_ASSETS_DIR=" + filepath.Join(h.root, "assets"), "DSX_SITE_ASSETS_SHA256=abc",
				"DSX_SITE_OPERATOR=operator",
			}
			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr
			if err := command.Run(); err != nil {
				t.Fatalf("stage_credentials: %v\n%s", err, stderr.String())
			}
			lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
			if got := lines[len(lines)-1]; got != test.umask {
				t.Fatalf("umask after stage_credentials = %s, want the caller's %s", got, test.umask)
			}
			for name, want := range map[string]os.FileMode{"": 0o700, "redfish-password": 0o600, "redfish.curl": 0o600} {
				info, err := os.Stat(filepath.Join(secrets, name))
				if err != nil {
					t.Fatal(err)
				}
				if mode := info.Mode().Perm(); mode != want {
					t.Fatalf("%s/%s has mode %o, want %o", secrets, name, mode, want)
				}
			}
		})
	}
}
