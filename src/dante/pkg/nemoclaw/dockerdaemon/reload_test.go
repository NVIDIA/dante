// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dockerdaemon

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyDockerConfig(t *testing.T) {
	for _, tc := range []struct {
		name, current, desired, calls                     string
		validateFails, reloadFails, staleRuntime, wantErr bool
	}{
		{name: "reload runtime and preserve registry settings", current: `{"default-runtime":"nvidia","insecure-registries":["spark:5000"]}`, desired: `{"default-runtime":"runc","insecure-registries":["spark:5000"]}`, calls: "validate\nreload docker\n"},
		{name: "skip equivalent configuration", current: `{"default-runtime":"runc"}`, desired: "{\n\"default-runtime\": \"runc\"\n}"},
		{name: "create missing configuration", desired: `{"default-runtime":"runc"}`, calls: "validate\nreload docker\n"},
		{name: "restore absent configuration", current: `{"default-runtime":"nvidia"}`, desired: "absent", calls: "validate\nreload docker\n"},
		{name: "skip absent configuration", desired: "absent"},
		{name: "reject bridge change before writing", current: `{"bip":"172.17.0.1/16"}`, desired: `{"bip":"172.20.0.1/16"}`, wantErr: true},
		{name: "reject removing nonreloadable setting", current: `{"dns":["1.1.1.1"]}`, desired: "absent", wantErr: true},
		{name: "preserve registry changes made after snapshot", current: `{"insecure-registries":["spark:5000"]}`, desired: `{}`, wantErr: true},
		{name: "reload runtime registration", current: `{}`, desired: `{"runtimes":{"nvidia":{"path":"nvidia-container-runtime"}}}`, calls: "validate\nreload docker\n"},
		{name: "reject malformed existing JSON", current: `{`, desired: `{"default-runtime":"runc"}`, wantErr: true},
		{name: "reject malformed desired JSON", current: `{}`, desired: `{`, wantErr: true},
		{name: "reject array configuration", current: `{}`, desired: `[]`, wantErr: true},
		{name: "validation failure preserves file", current: `{"default-runtime":"nvidia"}`, desired: `{"default-runtime":"runc"}`, validateFails: true, wantErr: true, calls: "validate\n"},
		{name: "reload failure restores original bytes", current: "{ \"default-runtime\": \"nvidia\" }\n", desired: `{"default-runtime":"runc"}`, reloadFails: true, wantErr: true, calls: "validate\nreload docker\nreload docker\n"},
		{name: "reload failure removes newly created file", desired: `{"default-runtime":"runc"}`, reloadFails: true, wantErr: true, calls: "validate\nreload docker\nreload docker\n"},
		{name: "accepted signal without runtime change rolls back", current: `{ "default-runtime": "nvidia" }`, desired: `{"default-runtime":"runc"}`, staleRuntime: true, wantErr: true, calls: "validate\nreload docker\nreload docker\n"},
		{name: "reload failure restores removed file", current: `{"default-runtime":"nvidia"}`, desired: "absent", reloadFails: true, wantErr: true, calls: "validate\nreload docker\nreload docker\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name, content string, mode os.FileMode) string {
				t.Helper()
				p := filepath.Join(dir, name)
				if err := os.WriteFile(p, []byte(content), mode); err != nil {
					t.Fatal(err)
				}
				return p
			}
			current := filepath.Join(dir, "daemon.json")
			if tc.current != "" {
				write("daemon.json", tc.current, 0600)
			}
			desired := tc.desired
			if desired != "absent" {
				desired = write("desired.json", desired, 0600)
			}
			validateExit, reloadExit := "0", "0"
			if tc.validateFails {
				validateExit = "1"
			}
			if tc.reloadFails {
				reloadExit = "1"
			}
			write("dockerd", "#!/bin/sh\nprintf 'validate\\n' >> \"$CALL_LOG\"\nexit "+validateExit+"\n", 0700)
			dockerBody := "#!/usr/bin/env python3\nimport json, os\np = os.environ['TEST_DAEMON_CONFIG']\nprint((json.load(open(p)) if os.path.exists(p) else {}).get('default-runtime') or 'runc')\n"
			if tc.staleRuntime {
				dockerBody = "#!/bin/sh\necho nvidia\n"
			}
			write("docker", dockerBody, 0700)
			write("sleep", "#!/bin/sh\nexit 0\n", 0700)
			write("systemctl", "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$CALL_LOG\"\nexit "+reloadExit+"\n", 0700)
			script := write("run.sh", "#!/bin/bash\nset -euo pipefail\nsudo_cmd() { \"$@\"; }\n"+ReloadScript+"\nif apply_docker_config \"$1\" \"$2\"; then exit 0; else exit 1; fi\n", 0700)
			cmd := exec.Command("bash", script, desired, current)
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "CALL_LOG="+filepath.Join(dir, "calls"), "TEST_DAEMON_CONFIG="+current)
			out, err := cmd.CombinedOutput()
			if (err != nil) != tc.wantErr {
				t.Fatalf("error=%v, output=%s", err, out)
			}
			calls, _ := os.ReadFile(filepath.Join(dir, "calls"))
			if string(calls) != tc.calls {
				t.Fatalf("calls=%q, want %q; output=%s", calls, tc.calls, out)
			}
			want := tc.desired
			if tc.wantErr || tc.calls == "" {
				want = tc.current
			} else if want == "absent" {
				want = ""
			}
			got, err := os.ReadFile(current)
			if string(got) != want || (want == "" && !os.IsNotExist(err)) {
				t.Fatalf("configuration=%q, error=%v, want=%q", got, err, want)
			}
			if tc.current != "" && want != "" {
				info, err := os.Stat(current)
				if err != nil || info.Mode().Perm() != 0600 {
					t.Fatalf("original permissions were not preserved: %v", err)
				}
			}
			if strings.Contains(string(calls), "restart") {
				t.Fatal("must not restart Docker")
			}
		})
	}
}
