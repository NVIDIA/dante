// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	"gotest.tools/v3/assert"
)

func TestBFBPreflightRequiresSelectedLocalDockerEndpoint(t *testing.T) {
	for _, tc := range []struct {
		name, context, host, endpoint string
		wantError                     bool
	}{
		{name: "current-local", endpoint: "unix:///var/run/docker.sock"},
		{name: "alternate-local-path", endpoint: "unix:///run/docker.sock"},
		{name: "current-remote", endpoint: "ssh://builder", wantError: true},
		{name: "explicit-remote-host", host: "tcp://builder:2376", endpoint: "unix:///var/run/docker.sock", wantError: true},
		{name: "explicit-local-host", host: "unix:///var/run/docker.sock", endpoint: "ssh://builder"},
		{name: "local-context-overrides-host", context: "local", host: "tcp://builder:2376", endpoint: "unix:///var/run/docker.sock"},
		{name: "remote-context-overrides-host", context: "remote", host: "unix:///var/run/docker.sock", endpoint: "ssh://builder", wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			assert.NilError(t, os.WriteFile(filepath.Join(dir, "docker"), []byte(`#!/bin/sh
case "$*" in
 'context show') echo selected;;
 'context inspect '*) printf '%s\n' "$TEST_ENDPOINT";;
 *) echo 'preflight unexpectedly attempted a Docker mutation' >&2; exit 90;;
esac
`), 0o755))
			cmd := exec.Command("bash", "-c", "set -euo pipefail\n"+requireLocalBFBDockerScript)
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "DOCKER_CONTEXT="+tc.context, "DOCKER_HOST="+tc.host, "TEST_ENDPOINT="+tc.endpoint)
			out, err := cmd.CombinedOutput()
			assert.Equal(t, err != nil, tc.wantError, "%v: %s", err, out)
			if tc.wantError {
				assert.Assert(t, strings.Contains(string(out), "outer Docker CLI to select the local"))
			}
		})
	}
}

func TestBFBCargoWrapperUsesHostPathsAndScopedAuthentication(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "anonymous-config")
	assert.NilError(t, os.Mkdir(config, 0o700))
	assert.NilError(t, os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0o755))
	cmd := exec.Command("sh", "assets/pxe/cargo-wrapper.sh", "make", "--cwd", "pxe", "--env", "SA_ENABLEMENT=1", "build-boot-artifacts-bfb-sa")
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "DOCKER_CONFIG="+config, "VERSION=v1.2.3",
		"DANTE_NICO_PXE_SOURCE="+dir, "DANTE_NICO_PXE_BUILDER=registry/pxe:tag", "DANTE_NICO_BFB_BUILDER=registry/bfb:tag", "DANTE_NICO_BFB_PLATFORM=linux/arm64")
	out, err := cmd.CombinedOutput()
	assert.NilError(t, err, string(out))
	for _, want := range []string{dir + ":" + dir, dir + "/target/dante-pxe/cargo:" + dir + "/target/dante-pxe/cargo",
		config + ":" + config + ":ro", "DOCKER_CONFIG=" + config, "${DOCKER_CONFIG:-/root/.docker}/bin", "/var/run/docker.sock:/var/run/docker.sock",
		"DOCKER_CONTEXT=default", "PKG_VERSION=1.2.3", "registry/bfb:tag", "build-boot-artifacts-bfb-sa"} {
		assert.Assert(t, strings.Contains(string(out), want), "missing BFB container contract %q: %s", want, out)
	}
	assert.Assert(t, !strings.Contains(string(out), ":/code"), "nested Docker source mounts must use actual host paths")
}

func TestBFBDockerWrapperSkipsOnlyPreparedCompiler(t *testing.T) {
	for _, scenario := range []string{"exact", "different-file", "extra-tag", "wrong-platform"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			platform := "linux/arm64"
			if scenario == "wrong-platform" {
				platform = "linux/amd64"
			}
			fake := "#!/bin/sh\nif [ \"$1\" = image ]; then echo " + platform + "; else printf 'FORWARDED %s\\n' \"$*\"; fi\n"
			assert.NilError(t, os.WriteFile(filepath.Join(dir, "docker"), []byte(fake), 0o755))
			args := []string{"build", dir + "/dev/docker", "-f", dir + "/dev/docker/Dockerfile.build-artifacts-container-cross-aarch64", "-t", "build-artifacts-container-cross-aarch64"}
			if scenario == "different-file" {
				args[3] += ".other"
			}
			if scenario == "extra-tag" {
				args = append(args, "-t", "other:tag")
			}
			cmd := exec.Command("sh", append([]string{"assets/pxe/bfb-docker-wrapper.sh"}, args...)...)
			cmd.Env = append(os.Environ(), "DANTE_NICO_PXE_SOURCE="+dir, "DANTE_NICO_BFB_PLATFORM=linux/arm64", "DANTE_NICO_BFB_DOCKER="+filepath.Join(dir, "docker"))
			out, err := cmd.CombinedOutput()
			if scenario == "wrong-platform" {
				assert.Assert(t, err != nil)
				assert.Assert(t, strings.Contains(string(out), "platform mismatch"))
			} else {
				assert.NilError(t, err, string(out))
				if scenario == "exact" {
					assert.Assert(t, strings.Contains(string(out), "Using prepared"))
				} else {
					assert.Equal(t, strings.TrimSpace(string(out)), "FORWARDED "+strings.Join(args, " "))
				}
			}
		})
	}
}

func TestBFBCompilersUseCacheOrStrictSourceFallback(t *testing.T) {
	for _, mode := range []string{"hit", "missing", "denied", "compiler-failure"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			fake := `#!/bin/sh
printf '%s\n' "$*" >>"$BFB_LOG"
if [ "$1" = manifest ]; then
 case "$BFB_MODE" in
  hit) exit 0;;
  denied) echo unauthorized >&2; exit 1;;
  *) echo 'manifest unknown' >&2; exit 1;;
 esac
fi
if [ "$1" = image ] && [ "$2" = inspect ]; then echo linux/arm64; fi
if [ "$1" = buildx ] && [ "$BFB_MODE" = compiler-failure ]; then exit 42; fi
`
			assert.NilError(t, os.WriteFile(filepath.Join(dir, "docker"), []byte(fake), 0o755))
			req := BuildImagesRequest{Target: "images-all", Registry: "localhost:5000/nico", Tag: "source", ImageRegistry: cachetypes.Config{Repository: "nvcr.io/org/team"}}
			script := "set -euo pipefail\nroot=" + shellQuote(dir) + "\nbuilder_name=test\n" + imagecache.ShellHelpers() + renderBFBBuildCommands(req, "arm64")
			cmd := exec.Command("bash", "-c", script)
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "BFB_MODE="+mode, "BFB_LOG="+filepath.Join(dir, "log"))
			out, err := cmd.CombinedOutput()
			assert.Equal(t, err != nil, mode == "denied" || mode == "compiler-failure", "%v: %s", err, out)
			log, err := os.ReadFile(filepath.Join(dir, "log"))
			assert.NilError(t, err)
			commands := string(log)
			if mode == "hit" {
				assert.Equal(t, strings.Count(commands, "pull --platform linux/arm64"), 2)
				assert.Assert(t, !strings.Contains(commands, "buildx build"))
			}
			if mode == "missing" {
				assert.Equal(t, strings.Count(commands, "buildx build"), 2)
			}
			if mode == "denied" || mode == "compiler-failure" {
				assert.Assert(t, !strings.Contains(commands, "push "), "failed builders must never be published: %s", commands)
			}
		})
	}
}
