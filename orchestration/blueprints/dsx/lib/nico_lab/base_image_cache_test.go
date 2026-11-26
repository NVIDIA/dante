// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

func writeTestFile(t *testing.T, name, contents string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(name, []byte(contents), mode); err != nil {
		t.Fatal(err)
	}
}

func TestBaseInventoryPreservesStagingArchitectureTags(t *testing.T) {
	req := BuildImagesRequest{Target: "images-all", Registry: "localhost:5000/nico", Tag: "sha", ImageRegistry: cachetypes.Config{Repository: "nvcr.io/org/team", Tag: "release"}}
	inventory, err := ImageInventory(req)
	if err != nil {
		t.Fatal(err)
	}
	var bases int
	for _, spec := range inventory {
		if spec.LocalTag == "" {
			continue
		}
		bases++
		arch := strings.TrimPrefix(spec.Platform, "linux/")
		if localImageReference(req, spec) != req.Registry+"/"+spec.Name+":sha-"+arch {
			t.Fatalf("incorrect architecture staging reference: %+v", spec)
		}
		if spec.Reference != "nvcr.io/org/team/"+spec.Name+":release-"+arch {
			t.Fatalf("cache override changed staging tag or lost architecture: %+v", spec)
		}
	}
	if bases != 4 {
		t.Fatalf("want all four base intermediates, got %d", bases)
	}
}

func TestDockerBuildContextOverlayPreservesUpstreamInputs(t *testing.T) {
	for _, tc := range []struct {
		name     string
		fileFlag string
		specific bool
		status   string
	}{
		{name: "short", fileFlag: "-f"},
		{name: "long", fileFlag: "--file", specific: true},
		{name: "equals", fileFlag: "--file="},
		{name: "default"},
		{name: "failure cleanup", fileFlag: "-f", status: "17"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			recipe := "FROM scratch\nCOPY . /\n"
			ignore := "target/*\n!target/release/forge-admin-cli\n.git/\n"
			if tc.specific {
				ignore = "upstream-specific/\n!pxe/static/blobs/\n"
			}
			dockerfile := filepath.Join(root, "Dockerfile")
			writeTestFile(t, dockerfile, recipe, 0644)
			writeTestFile(t, filepath.Join(root, ".dockerignore"), "target/*\n!target/release/forge-admin-cli\n.git/\n", 0644)
			if tc.specific {
				writeTestFile(t, dockerfile+".dockerignore", ignore, 0644)
			}
			record := filepath.Join(t.TempDir(), "record.json")
			fake := filepath.Join(t.TempDir(), "docker")
			writeTestFile(t, fake, `#!/usr/bin/env python3
import json, os, pathlib, sys
args = sys.argv[1:]
recipe = next((v.split("=", 1)[1] for v in args if v.startswith("--file=")), None)
if recipe is None:
    index = next(i for i, v in enumerate(args) if v in ("-f", "--file"))
    recipe = args[index + 1]
path = pathlib.Path(recipe)
with open(os.environ["OVERLAY_RECORD"], "w") as output:
    json.dump({"Args": args, "Recipe": path.read_text(), "Ignore": pathlib.Path(recipe + ".dockerignore").read_text(), "Path": recipe}, output)
sys.exit(int(os.environ.get("OVERLAY_STATUS", "0") or "0"))
`, 0755)
			args := []string{"buildx", "build", "--build-arg", "LITERAL=with spaces"}
			if tc.fileFlag == "--file=" {
				args = append(args, "--file="+dockerfile)
			} else if tc.fileFlag != "" {
				args = append(args, tc.fileFlag, dockerfile)
			}
			args = append(args, root)
			cmd := exec.Command("sh", append([]string{"assets/pxe/docker-cache-wrapper.sh"}, args...)...)
			cmd.Env = append(os.Environ(), "DANTE_NICO_DOCKER="+fake, "DANTE_NICO_BUILD_SOURCE="+root, "DANTE_NICO_CACHED_BUILD_TAGS=", "OVERLAY_RECORD="+record, "OVERLAY_STATUS="+tc.status)
			out, err := cmd.CombinedOutput()
			if tc.status == "" && err != nil {
				t.Fatalf("overlay: %v %s", err, out)
			} else if tc.status != "" && (err == nil || err.(*exec.ExitError).ExitCode() != 17) {
				t.Fatalf("build failure not preserved: %v %s", err, out)
			}
			var got struct {
				Args                 []string
				Recipe, Ignore, Path string
			}
			data, err := os.ReadFile(record)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			if got.Recipe != recipe || got.Ignore != ignore+"\ntarget-arm64-local/\ntarget-amd64-local/\n" || got.Args[len(got.Args)-1] != root || !strings.Contains(strings.Join(got.Args, "\n"), "LITERAL=with spaces") {
				t.Fatalf("upstream recipe, inputs or arguments changed: %+v", got)
			}
			if _, err := os.Stat(filepath.Dir(got.Path)); !os.IsNotExist(err) {
				t.Fatalf("temporary recipe was not removed: %v", err)
			}
			unchanged, _ := os.ReadFile(dockerfile)
			if string(unchanged) != recipe {
				t.Fatal("original recipe changed")
			}
			entries, _ := os.ReadDir(root)
			wantEntries := 2
			if tc.specific {
				wantEntries++
			}
			if len(entries) != wantEntries {
				t.Fatalf("overlay wrote into source checkout: %v", entries)
			}
		})
	}
}

func TestDockerBuildContextOverlayForwardsOtherInputs(t *testing.T) {
	root := t.TempDir()
	dockerfile := filepath.Join(root, "Dockerfile")
	writeTestFile(t, dockerfile, "FROM scratch\nCOPY target-arm64-local /\n", 0644)
	fake := filepath.Join(t.TempDir(), "docker")
	writeTestFile(t, fake, "#!/bin/sh\nprintf '%s\\n' \"$@\"\ncat\n", 0755)
	for _, args := range [][]string{
		{"buildx", "build", "-f", dockerfile, root},
		{"buildx", "build", "--file", "-", root},
		{"buildx", "build", "-f", dockerfile, t.TempDir()},
		{"buildx", "build", "https://example.test/repo.git"},
		{"push", "registry/image:tag"},
	} {
		cmd := exec.Command("sh", append([]string{"assets/pxe/docker-cache-wrapper.sh"}, args...)...)
		cmd.Env = append(os.Environ(), "DANTE_NICO_DOCKER="+fake, "DANTE_NICO_BUILD_SOURCE="+root, "DANTE_NICO_CACHED_BUILD_TAGS=")
		cmd.Stdin = strings.NewReader("original stdin\n")
		out, err := cmd.CombinedOutput()
		if err != nil || string(out) != strings.Join(args, "\n")+"\noriginal stdin\n" {
			t.Fatalf("unrelated arguments/stdin changed: %v %s", err, out)
		}
	}
}

func TestDockerBuildContextOverlayWithBuildkit(t *testing.T) {
	builder := os.Getenv("DANTE_NICO_TEST_BUILDX_BUILDER")
	if builder == "" {
		t.Skip("set DANTE_NICO_TEST_BUILDX_BUILDER to test against an existing Linux Buildx builder")
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	output := t.TempDir()
	for _, name := range []string{"target/release", "target-arm64-local/incremental", "pxe/static/blobs/internal/aarch64"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, filepath.Join(root, "Dockerfile"), "FROM scratch\nCOPY . /\n", 0644)
	writeTestFile(t, filepath.Join(root, ".dockerignore"), "target/*\n!target/release/forge-admin-cli\n*.ignored\n", 0644)
	for _, name := range []string{"target/release/forge-admin-cli", "target/release/unneeded", "target-arm64-local/incremental/cache", "pxe/static/blobs/internal/aarch64/forge.bfb", "source", "test.ignored"} {
		writeTestFile(t, filepath.Join(root, name), "fixture\n", 0644)
	}
	cmd := exec.Command("sh", "assets/pxe/docker-cache-wrapper.sh", "buildx", "build", "--builder", builder, "--platform", "linux/arm64", "--output", "type=local,dest="+output, root)
	cmd.Env = append(os.Environ(), "DANTE_NICO_DOCKER="+docker, "DANTE_NICO_BUILD_SOURCE="+root, "DANTE_NICO_CACHED_BUILD_TAGS=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("BuildKit context test: %v\n%s", err, out)
	}
	for _, name := range []string{"target/release/forge-admin-cli", "pxe/static/blobs/internal/aarch64/forge.bfb", "source"} {
		if _, err := os.Stat(filepath.Join(output, name)); err != nil {
			t.Fatalf("required input %s missing: %v", name, err)
		}
	}
	for _, name := range []string{"target-arm64-local", "target/release/unneeded", "test.ignored"} {
		if _, err := os.Stat(filepath.Join(output, name)); !os.IsNotExist(err) {
			t.Fatalf("excluded input %s entered build context: %v", name, err)
		}
	}
}

func TestDockerCacheWrapperSkipsOnlyRestoredSingleTagBuilds(t *testing.T) {
	dir := t.TempDir()
	docker := filepath.Join(dir, "docker")
	if err := os.WriteFile(docker, []byte("#!/bin/sh\nprintf 'EXEC %s\\n' \"$*\"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		skip bool
	}{
		{[]string{"buildx", "build", "--push", "-t", "registry/base:sha-arm64", "."}, true},
		{[]string{"buildx", "build", "--tag=registry/base:sha-arm64", "."}, true},
		{[]string{"buildx", "build", "-t", "registry/base:sha-arm64", "-t", "registry/second:tag", "."}, false},
		{[]string{"buildx", "build", "-t", "registry/base:sha-amd64", "."}, false},
		{[]string{"push", "registry/base:sha-arm64"}, false},
	} {
		cmd := exec.Command("sh", append([]string{"assets/pxe/docker-cache-wrapper.sh"}, tc.args...)...)
		cmd.Env = append(os.Environ(), "DANTE_NICO_DOCKER="+docker, "DANTE_NICO_CACHED_BUILD_TAGS=registry/base:sha-arm64")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("wrapper failed: %v %s", err, out)
		}
		if strings.Contains(string(out), "EXEC ") == tc.skip {
			t.Fatalf("incorrect dispatch for %v: %s", tc.args, out)
		}
		if !tc.skip && !strings.Contains(string(out), "EXEC "+strings.Join(tc.args, " ")) {
			t.Fatalf("forwarded arguments changed: %s", out)
		}
	}
}

func TestPackagingBuilderWorksWithoutRegistryCache(t *testing.T) {
	script := renderBaseImageCacheCommands(BuildImagesRequest{PackagingBuilderName: "local-packaging"})
	for _, want := range []string{"export DANTE_NICO_PACKAGING_BUILDER='local-packaging'", "docker buildx inspect --bootstrap", "DANTE_NICO_BUILD_SOURCE", "dante-build-wrappers"} {
		if !strings.Contains(script, want) {
			t.Fatalf("packaging builder not configured independently of image cache: missing %q", want)
		}
	}
	if strings.Contains(script, "dante_registry_image_exists") {
		t.Fatal("packaging-only configuration unexpectedly checks a registry cache")
	}
	if got := renderBaseImageCacheCommands(BuildImagesRequest{}); got != "" {
		t.Fatalf("unconfigured wrapper should remain disabled: %s", got)
	}
}

func TestDockerPackagingBuilderSelectsOnlyCanonicalRecipes(t *testing.T) {
	for _, tc := range []struct {
		name, recipe, fileFlag, builderFlag string
		disabled, secondaryContext          bool
		selected                            bool
	}{
		{name: "runner", recipe: "dev/docker/Dockerfile.machine-validation-runner", fileFlag: "-f", selected: true},
		{name: "config", recipe: "dev/docker/Dockerfile.machine-validation-config", fileFlag: "--file", builderFlag: "--builder", selected: true},
		{name: "arm config", recipe: "dev/docker/Dockerfile.machine-validation-config-aarch64", fileFlag: "--file=", builderFlag: "--builder=", selected: true},
		{name: "x86 boot", recipe: "dev/docker/Dockerfile.release-artifacts-x86_64", fileFlag: "-f", builderFlag: "--builder", selected: true},
		{name: "arm boot", recipe: "dev/docker/Dockerfile.release-artifacts-aarch64", fileFlag: "--file=", selected: true},
		{name: "unset", recipe: "dev/docker/Dockerfile.machine-validation-runner", fileFlag: "-f", builderFlag: "--builder=", disabled: true},
		{name: "core compiler", recipe: "dev/docker/Dockerfile.release-container-sa-x86_64", fileFlag: "-f", builderFlag: "--builder"},
		{name: "rest", recipe: "rest-api/Dockerfile.nico-rest-api", fileFlag: "--file=", builderFlag: "--builder="},
		{name: "similar name", recipe: "dev/docker/Dockerfile.machine-validation-runner-custom", fileFlag: "-f"},
		{name: "other directory", recipe: "adapter/Dockerfile.machine-validation-runner", fileFlag: "-f", builderFlag: "--builder"},
		{name: "other context", recipe: "dev/docker/Dockerfile.machine-validation-runner", fileFlag: "-f", builderFlag: "--builder=", secondaryContext: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dockerfile := filepath.Join(root, tc.recipe)
			if err := os.MkdirAll(filepath.Dir(dockerfile), 0755); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, dockerfile, "FROM scratch\nCOPY payload /payload\n", 0644)
			fake := filepath.Join(t.TempDir(), "docker")
			writeTestFile(t, fake, "#!/usr/bin/env python3\nimport json,sys\nprint(json.dumps(sys.argv[1:]))\n", 0755)
			args := []string{"buildx", "build", "--platform", "linux/amd64", "--build-arg", "LITERAL=with spaces"}
			if tc.fileFlag == "--file=" {
				args = append(args, tc.fileFlag+dockerfile)
			} else {
				args = append(args, tc.fileFlag, dockerfile)
			}
			if tc.builderFlag == "--builder=" {
				args = append(args, tc.builderFlag+"native-compilers")
			} else if tc.builderFlag != "" {
				args = append(args, tc.builderFlag, "native-compilers")
			}
			context := root
			if tc.secondaryContext {
				context = t.TempDir()
			}
			args = append(args, "-t", "registry.test/image:source-amd64", "--push", context)
			want := append([]string(nil), args...)
			if tc.selected {
				if tc.builderFlag == "" {
					want = append(want[:2:2], append([]string{"--builder", "local-packaging"}, want[2:]...)...)
				} else {
					for i := range want {
						if want[i] == "native-compilers" {
							want[i] = "local-packaging"
						} else if want[i] == "--builder=native-compilers" {
							want[i] = "--builder=local-packaging"
						}
					}
				}
			}
			packaging := "local-packaging"
			if tc.disabled {
				packaging = ""
			}
			cmd := exec.Command("sh", append([]string{"assets/pxe/docker-cache-wrapper.sh"}, args...)...)
			cmd.Env = append(os.Environ(), "DANTE_NICO_DOCKER="+fake, "DANTE_NICO_BUILD_SOURCE="+root, "DANTE_NICO_CACHED_BUILD_TAGS=", "DANTE_NICO_PACKAGING_BUILDER="+packaging)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("wrapper: %v\n%s", err, out)
			}
			var got []string
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatal(err)
			}
			for i, value := range got {
				if value == "-f" || value == "--file" {
					got[i+1] = dockerfile
				} else if strings.HasPrefix(value, "--file=") {
					got[i] = "--file=" + dockerfile
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("arguments changed beyond selected builder/ignore overlay:\n got: %#v\nwant: %#v", got, want)
			}
		})
	}
}

func TestDockerPackagingBuilderWithBuildkit(t *testing.T) {
	builder := os.Getenv("DANTE_NICO_TEST_PACKAGING_BUILDER")
	registry := os.Getenv("DANTE_NICO_TEST_PACKAGING_REGISTRY")
	if builder == "" || registry == "" {
		t.Skip("set DANTE_NICO_TEST_PACKAGING_BUILDER and DANTE_NICO_TEST_PACKAGING_REGISTRY for a local Linux packaging build test")
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	run := func(t *testing.T, args ...string) string {
		t.Helper()
		out, err := exec.Command(docker, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("docker %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	for _, arch := range []string{"amd64", "arm64"} {
		for _, kind := range []string{"copy", "tar"} {
			t.Run(arch+"/"+kind, func(t *testing.T) {
				root := t.TempDir()
				dir := filepath.Join(root, "dev", "docker")
				if err := os.MkdirAll(dir, 0755); err != nil {
					t.Fatal(err)
				}
				name := "Dockerfile.release-artifacts-x86_64"
				recipe := "FROM scratch\nCOPY payload /payload\n"
				if kind == "tar" {
					name = "Dockerfile.machine-validation-config"
					recipe = "FROM docker.io/library/alpine:3.20.10@sha256:d9e853e87e55526f6b2917df91a2115c36dd7c696a35be12163d44e6e2a4b6bc\nCOPY payload /payload\nRUN mkdir /packed && tar -cf /packed/payload.tar /payload && tar -xf /packed/payload.tar -C /packed\n"
				}
				dockerfile := filepath.Join(dir, name)
				writeTestFile(t, dockerfile, recipe, 0644)
				writeTestFile(t, filepath.Join(root, "payload"), "packaging fixture\n", 0644)
				ref := strings.TrimSuffix(registry, "/") + "/dante-packaging-probe:" + strconv.FormatInt(time.Now().UnixNano(), 10) + "-" + arch + "-" + kind
				cmd := exec.Command("sh", "assets/pxe/docker-cache-wrapper.sh", "buildx", "build", "--builder=must-not-select-native-builder", "--platform", "linux/"+arch, "--push", "-t", ref, "--file", dockerfile, root)
				cmd.Env = append(os.Environ(), "DANTE_NICO_DOCKER="+docker, "DANTE_NICO_BUILD_SOURCE="+root, "DANTE_NICO_CACHED_BUILD_TAGS=", "DANTE_NICO_PACKAGING_BUILDER="+builder)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("packaging build: %v\n%s", err, out)
				}
				run(t, "pull", "--platform", "linux/"+arch, ref)
				t.Cleanup(func() { exec.Command(docker, "image", "rm", ref).Run() })
				if actual := run(t, "image", "inspect", "--format", "{{.Os}}/{{.Architecture}}", ref); actual != "linux/"+arch {
					t.Fatalf("packaging image has incorrect platform: %s", actual)
				}
				container := run(t, "create", "--platform", "linux/"+arch, ref, "/probe-only")
				t.Cleanup(func() { exec.Command(docker, "rm", container).Run() })
				payload := "/payload"
				if kind == "tar" {
					payload = "/packed/payload"
				}
				output := filepath.Join(t.TempDir(), "payload")
				run(t, "cp", container+":"+payload, output)
				data, err := os.ReadFile(output)
				if err != nil || string(data) != "packaging fixture\n" {
					t.Fatalf("packaging output mismatch: %v %q", err, data)
				}
			})
		}
	}
}
