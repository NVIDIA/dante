// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

func TestPXECargoWrapperDispatchesOnlyUpstreamX86Task(t *testing.T) {
	for _, special := range []bool{true, false} {
		dir := t.TempDir()
		for name, data := range map[string]string{
			"docker":     "#!/bin/sh\nprintf 'DOCKER %s\\n' \"$*\"\n",
			"host-cargo": "#!/bin/sh\nprintf 'HOST %s\\n' \"$*\"\n",
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0755); err != nil {
				t.Fatal(err)
			}
		}
		args := []string{"make", "--cwd", "pxe", "--env", "SA_ENABLEMENT=1", "build-boot-artifacts-x86-host-sa"}
		if !special {
			args[5] = "build-boot-artifacts-bfb-sa"
		}
		cmd := exec.Command("sh", append([]string{"assets/pxe/cargo-wrapper.sh"}, args...)...)
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "DANTE_NICO_HOST_CARGO="+filepath.Join(dir, "host-cargo"), "DANTE_NICO_PXE_SOURCE="+dir, "DANTE_NICO_PXE_BUILDER=registry/pxe:tag", "VERSION=v1.2.3")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("wrapper failed: %v %s", err, out)
		}
		if special {
			for _, expected := range []string{"DOCKER run --rm --privileged", "PKG_VERSION=1.2.3", "registry/pxe:tag", "build-boot-artifacts-x86-host-sa"} {
				if !strings.Contains(string(out), expected) {
					t.Fatalf("missing native PXE contract %q: %s", expected, out)
				}
			}
		} else if !strings.Contains(string(out), "HOST "+strings.Join(args, " ")) || strings.Contains(string(out), "DOCKER") {
			t.Fatalf("unrelated cargo invocation changed: %s", out)
		}
	}
}

func TestPXEBuilderRestoresCacheBeforeGroupedBuild(t *testing.T) {
	for _, mode := range []string{"hit", "missing", "denied"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			fake := `#!/bin/sh
echo "$*" >>"$PXE_TEST_LOG"
if [ "$1" = image ] && [ "$2" = inspect ]; then echo linux/arm64; fi
if [ "$1" = manifest ]; then
 case "$PXE_TEST_MODE" in
 missing) echo 'manifest unknown' >&2; exit 1 ;;
 denied) echo 'unauthorized' >&2; exit 1 ;;
 esac
fi
`
			if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(fake), 0755); err != nil {
				t.Fatal(err)
			}
			if mode == "missing" {
				source := filepath.Join(dir, "dev/docker/Dockerfile.pxe-build-container")
				if err := os.MkdirAll(filepath.Dir(source), 0755); err != nil {
					t.Fatal(err)
				}
				recipe := "FROM ubuntu:24.04\nRUN set -eu; \\\n\tln -sf /usr/bin/ld.lld /usr/x86_64-linux-gnu/bin/ld.lld; \\\n\ttrue\n"
				if err := os.WriteFile(source, []byte(recipe), 0644); err != nil {
					t.Fatal(err)
				}
			}
			req := BuildImagesRequest{Target: "images-all", Registry: "localhost:5000/nico", Tag: "sha", ImageRegistry: cachetypes.Config{Repository: "nvcr.io/org/team"}}
			script := "set -eu\nroot=" + shellQuote(dir) + "\nbuilder_name=test\n" + renderPXEBuildCommands(req, "arm64")
			cmd := exec.Command("bash", "-c", script)
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "PXE_TEST_MODE="+mode, "PXE_TEST_LOG="+filepath.Join(dir, "log"))
			out, err := cmd.CombinedOutput()
			if (err != nil) != (mode == "denied") {
				t.Fatalf("unexpected cache result: %v %s", err, out)
			}
			data, err := os.ReadFile(filepath.Join(dir, "log"))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), "buildx build") != (mode == "missing") {
				t.Fatalf("wrong source fallback: %s", data)
			}
			if mode == "hit" && !strings.Contains(string(data), "pull --platform linux/arm64 nvcr.io/org/team/carbide-pxe-builder:sha") {
				t.Fatalf("native compiler not restored: %s", data)
			}
		})
	}
}
