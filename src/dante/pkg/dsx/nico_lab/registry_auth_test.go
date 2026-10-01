// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func TestNICoRegistryAuthenticationPrecedesCacheProbes(t *testing.T) {
	for _, denied := range []bool{false, true} {
		for _, simulator := range []bool{false, true} {
			name := "nico"
			if simulator {
				name = "simulator"
			}
			if denied {
				name += "-denied"
			}
			t.Run(name, func(t *testing.T) {
				dir := t.TempDir()
				trace := filepath.Join(dir, "commands")
				for file, body := range map[string]string{
					"uname": "#!/bin/sh\nprintf 'aarch64\\n'\n",
					"skopeo": `#!/bin/sh
printf 'skopeo %s\n' "$*" >>"$AUTH_TEST_TRACE"
if [ "$1" = inspect ]; then
  while [ "$#" -gt 0 ]; do
    if [ "$1" = --override-arch ]; then printf 'linux/%s\n' "$2"; break; fi
    shift
  done
fi
`,
					"docker": `#!/bin/bash
printf 'docker %s\n' "$*" >>"$AUTH_TEST_TRACE"
if [[ $1 == login ]]; then
  value=$(cat)
  [[ $value == fake-ngc-key-for-test ]] || exit 22
  [[ $AUTH_TEST_DENIED != true ]] || exit 23
  touch "$AUTH_TEST_READY"
  exit 0
fi
[[ -f $AUTH_TEST_READY ]] || exit 24
if [[ $1 == image && $2 == inspect ]]; then printf 'linux/arm64\n'; fi
`,
				} {
					if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0755); err != nil {
						t.Fatal(err)
					}
				}
				// The client prepends conventional host binary directories. Keep
				// fake commands authoritative without changing that production PATH.
				var functions strings.Builder
				for _, name := range []string{"docker", "skopeo", "uname"} {
					functions.WriteString(name + "() { command " + shellQuote(filepath.Join(dir, name)) + " \"$@\"; }\n")
				}
				bashEnvironment := filepath.Join(dir, "bash-env")
				if err := os.WriteFile(bashEnvironment, []byte(functions.String()), 0600); err != nil {
					t.Fatal(err)
				}
				t.Setenv("BASH_ENV", bashEnvironment)
				t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
				t.Setenv("AUTH_TEST_TRACE", trace)
				t.Setenv("AUTH_TEST_READY", filepath.Join(dir, "ready"))
				t.Setenv("AUTH_TEST_DENIED", shellBool(denied))
				previous := danteexec.DefaultExecMode
				danteexec.DefaultExecMode = "standard"
				t.Cleanup(func() { danteexec.DefaultExecMode = previous })
				config := cachetypes.Config{Repository: "nvcr.io/org/team", NGCAPIKey: "fake-ngc-key-for-test"}
				client := NewLocalClient()
				var err error
				if simulator {
					_, err = client.BuildSimulatorImages(SimulatorBuildRequest{
						ImageRegistry: config, SourceRoot: filepath.Join(dir, "absent-source"),
						StratumRepository: "https://example.invalid/stratum", StratumRevision: strings.Repeat("a", 40),
						RMSRepository: "https://example.invalid/rms", RMSRevision: strings.Repeat("b", 40),
						Registry: "localhost:5000/nico", BazelPath: "/absent/bazel", Jobs: 1, TimeoutSeconds: 30,
					})
				} else {
					_, err = client.BuildImages(BuildImagesRequest{
						ImageRegistry: config, SourcePath: filepath.Join(dir, "absent-source"),
						Registry: "localhost:5000/nico", Tag: "pinned-source", Target: "images", BuilderName: "test-builder",
					})
				}
				if (err != nil) != denied {
					t.Fatalf("unexpected authentication/build result: %v", err)
				}
				data, readErr := os.ReadFile(trace)
				if readErr != nil {
					t.Fatal(readErr)
				}
				lines := strings.Split(strings.TrimSpace(string(data)), "\n")
				if !strings.HasPrefix(lines[0], "docker login ") {
					t.Fatalf("cache ran before login: %s", data)
				}
				if strings.Contains(string(data), config.NGCAPIKey) {
					t.Fatal("key appeared in command arguments")
				}
				if denied && len(lines) != 1 {
					t.Fatalf("failed login reached cache or source build: %s", data)
				}
				if !denied && !strings.Contains(string(data), "docker manifest inspect") {
					t.Fatalf("successful login did not reach cache: %s", data)
				}
			})
		}
	}
}

func TestNICoRemoteRegistryAuthAllowsBlankAndDryRunWithoutSSH(t *testing.T) {
	previous, previousRecord := danteexec.DefaultExecMode, danteexec.DefaultRecordFile
	t.Cleanup(func() { danteexec.DefaultExecMode, danteexec.DefaultRecordFile = previous, previousRecord })
	client := NewClient()
	danteexec.DefaultExecMode = "standard"
	if err := client.authenticateImageRegistry(cachetypes.Config{Repository: "nvcr.io/org/team"}); err != nil {
		t.Fatal(err)
	}
	danteexec.DefaultExecMode = "dry-run"
	danteexec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
	key := "secret-dry-run-ngc-key"
	if err := client.authenticateImageRegistry(cachetypes.Config{Repository: "nvcr.io/org/team", NGCAPIKey: key}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(danteexec.DefaultRecordFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), key) || !strings.Contains(string(data), "nvcr.io") {
		t.Fatalf("unsafe or missing login metadata: %s", data)
	}
}
