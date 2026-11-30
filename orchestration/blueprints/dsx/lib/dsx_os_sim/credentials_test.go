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

			command := exec.Command("bash", "-c", `set -euo pipefail; umask "$2"; source "$1"; stage_credentials; umask`, "test",
				functionsLibrary(t, h), test.umask)
			command.Env = functionsEnv(h)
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

// functionsLibrary writes dsx-site.sh without its final `main "$@"` call, so that a test can source the functions.
func functionsLibrary(t *testing.T, h *destroyHarness) string {
	t.Helper()
	script, err := os.ReadFile(filepath.Join(h.root, "assets/dsx-site.sh"))
	if err != nil {
		t.Fatal(err)
	}
	body := strings.TrimSuffix(strings.TrimRight(string(script), "\n"), `main "$@"`)
	if body == strings.TrimRight(string(script), "\n") {
		t.Fatal(`dsx-site.sh no longer ends with main "$@"`)
	}
	library := filepath.Join(h.root, "assets/dsx-site-functions.sh")
	h.write(library, body)
	return library
}

func functionsEnv(h *destroyHarness, extra ...string) []string {
	return append([]string{
		"PATH=" + h.stubs + ":" + os.Getenv("PATH"),
		"DSX_SITE_WORK_DIR=" + filepath.Join(h.root, "work"), "DSX_SITE_INPUTS_DIR=" + filepath.Join(h.root, "inputs"),
		"DSX_SITE_ASSETS_DIR=" + filepath.Join(h.root, "assets"), "DSX_SITE_ASSETS_SHA256=abc",
		"DSX_SITE_OPERATOR=operator",
	}, extra...)
}

// Root clones the InfraSim source and archives it for the builder image; the build user and the image read both. A
// restrictive caller umask (root's own, for example) must not make that tree owner-only, and must stay in effect for
// the rest of the script: the credential files stay owner-only and the token copy keeps its own modes.
func TestInfraSimCloneIgnoresRestrictiveUmask(t *testing.T) {
	install, err := exec.LookPath("install")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("tar"); err != nil {
		t.Skip("tar is unavailable")
	}
	const commit = "0123456789abcdef0123456789abcdef01234567"
	password := strings.Repeat("a1", 32)
	h := newDestroyHarness(t, "exit 0\n")
	record := filepath.Join(h.root, "record")
	if err := os.MkdirAll(record, 0o755); err != nil {
		t.Fatal(err)
	}
	// The harness user cannot hand files to another user: drop the owner and group options and the chown.
	h.write(filepath.Join(h.stubs, "install"), "#!/bin/bash\nargs=()\nwhile (($#)); do\n"+
		"  case $1 in -o|-g) shift 2 ;; *) args+=(\"$1\"); shift ;; esac\n"+
		"done\nexec "+install+" \"${args[@]}\"\n")
	h.write(filepath.Join(h.stubs, "chown"), "#!/bin/sh\nexit 0\n")
	h.write(filepath.Join(h.stubs, "openssl"), "#!/bin/sh\necho "+password+"\n")
	// The checkout writes the files the build reads, as git does: under the process umask.
	h.write(filepath.Join(h.stubs, "git"), "#!/bin/bash\ncase $1 in\n"+
		"  checkout) mkdir -p bazel && echo 'build --config=release' >.bazelrc && echo 'exports_files([])' >bazel/BUILD.bazel &&\n"+
		"    echo 'FROM scratch' >Dockerfile.stratumsim-rust-builder ;;\n"+
		"  -C) [[ $3 == rev-parse ]] && echo "+commit+" ;;\n"+
		"esac\nexit 0\n")
	// The builder image build is the first step that reads the tree: record what it sees, then stop the build there.
	h.write(filepath.Join(h.stubs, "podman"), fmt.Sprintf("#!/bin/bash\nrecord=%s\n", record)+
		"[[ $1 == image && $2 == exists ]] && exit 1\n"+
		"[[ $1 == build ]] || exit 1\n"+
		"source=${!#}\nwork=${source%/source}\n"+
		"umask >$record/umask\n"+
		"find \"$source\" -mindepth 1 -printf '%m %y %P\\n' >$record/tree\n"+
		"tar -tvf \"$source/rust-builder-publish/source.tar\" >$record/archive\n"+
		"stat -c '%a %n' \"$work/credentials\" \"$work/credentials/token\" >$record/credentials\n"+
		"exit 1\n")
	h.write(filepath.Join(h.root, "inputs/redfish-password"), password+"\n")
	h.write(filepath.Join(h.root, "inputs/stratum-git-token"), "token\n")

	command := exec.Command("bash", "-c",
		`set -euo pipefail; umask 077; source "$1"; stage_credentials; build_stratumsim "$2" "$3" localhost/stratumsim:test`,
		"test", functionsLibrary(t, h), filepath.Join(h.root, "stratumsim.tar.gz"), commit)
	command.Env = functionsEnv(h, "DSX_SITE_STRATUM_REPOSITORY=https://example.com/stratum.git",
		"DSX_SITE_STRATUM_GIT_TOKEN_FILE="+filepath.Join(h.root, "inputs/stratum-git-token"))
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if err := command.Run(); err == nil || !strings.Contains(stderr.String(), "the builder image did not build") {
		t.Fatalf("build_stratumsim did not stop at the builder image: %v\n%s", err, stderr.String())
	}

	read := func(name string) string {
		content, err := os.ReadFile(filepath.Join(record, name))
		if err != nil {
			t.Fatalf("the builder image build did not run: %v\n%s", err, stderr.String())
		}
		return strings.TrimSpace(string(content))
	}
	if got := read("umask"); got != "0077" {
		t.Errorf("umask outside the clone = %s, want the caller's 0077", got)
	}
	tree := read("tree")
	for _, want := range []string{".bazelrc", "bazel/BUILD.bazel", "Dockerfile.stratumsim-rust-builder",
		"rust-builder-publish/source.tar"} {
		if !strings.Contains(tree, " "+want+"\n") && !strings.HasSuffix(tree, " "+want) {
			t.Errorf("the source tree has no %s:\n%s", want, tree)
		}
	}
	for _, line := range strings.Split(tree, "\n") {
		var mode os.FileMode
		var kind, name string
		if _, err := fmt.Sscanf(line, "%o %s %s", &mode, &kind, &name); err != nil {
			t.Fatalf("tree line %q: %v", line, err)
		}
		want := os.FileMode(0o044)
		if kind == "d" {
			want = 0o055
		}
		if mode&want != want {
			t.Errorf("%s has mode %o: group and other cannot read it", name, mode)
		}
	}
	for _, line := range strings.Split(read("archive"), "\n") {
		if fields := strings.Fields(line); len(fields) == 0 || fields[0][4] != 'r' || fields[0][7] != 'r' {
			t.Errorf("source.tar member is not readable by group and other: %s", line)
		}
	}
	if got := read("credentials"); !strings.HasPrefix(got, "700 ") || !strings.Contains(got, "\n400 ") {
		t.Errorf("token directory and copy modes = %q, want 700 and 400", got)
	}
	secrets := filepath.Join(h.root, "work/dsx-site/secrets")
	for _, name := range []string{"redfish-password", "redfish.curl"} {
		info, err := os.Stat(filepath.Join(secrets, name))
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("%s/%s has mode %o, want 600", secrets, name, mode)
		}
	}
}
