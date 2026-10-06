// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func pxeSourceFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"library/nico/lab/build-pxe-artifacts.sh", "library/nico/lab/publish-dpu-image.sh"} {
		data, err := os.ReadFile(filepath.Join("assets/reference", name))
		if err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, data, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "dante"), 0755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("python3", "assets/adapter/configure-pxe-cache.py", "wire", root)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("wire pinned source: %v %s", err, out)
	}
	return root
}

func TestDPFPXECacheWiringPreservesRecipesAndFailsClosed(t *testing.T) {
	root := pxeSourceFixture(t)
	for _, name := range []string{"library/nico/lab/build-pxe-artifacts.sh", "library/nico/lab/publish-dpu-image.sh", "dante/pxe-builder-source.sh"} {
		if out, err := exec.Command("bash", "-n", filepath.Join(root, name)).CombinedOutput(); err != nil {
			t.Fatalf("syntax %s: %v %s", name, err, out)
		}
	}
	bin := t.TempDir()
	log := filepath.Join(bin, "commands")
	fake := `#!/bin/sh
echo "$*" >>"$DPF_PXE_TEST_LOG"
if [ "$1" = image ] && [ "$2" = inspect ]; then
 case $(uname -m) in arm64|aarch64) echo linux/arm64 ;; *) echo linux/amd64 ;; esac
fi
if [ "$1" = start ]; then exit 42; fi
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(fake), 0755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "-c", "source assets/adapter/pxe-cache.sh\ndante_dpf_prepare_pxe_builder test-builder ubuntu:26.04\n")
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "DANTE_DPF_SOURCE="+root, "DPF_PXE_TEST_LOG="+log, "DANTE_DPF_PXE_BUILDER_CACHE_IMAGE=")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("source installation failure ignored: %s", out)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "commit ") || strings.Contains(string(data), "push ") {
		t.Fatalf("failed builder was committed or published: %s", data)
	}
}

func TestDPFPXEStagingTransportIsScopedAndFailsClosed(t *testing.T) {
	const registry = "192.0.2.10:5000"
	for _, tc := range []struct {
		name, operation, registry, image, platform, failure string
		staging, wantFailure                                bool
	}{
		{name: "staging-arm64", operation: "pull", registry: registry, image: registry + "/nico/static:1", platform: "linux/arm64", staging: true},
		{name: "staging-amd64", operation: "pull", registry: registry, image: registry + "/other/static:1", platform: "linux/amd64", staging: true},
		{name: "ipv6-staging", operation: "pull", registry: "[::1]:5000", image: "[::1]:5000/nico/static:1", platform: "linux/arm64", staging: true},
		{name: "port-lookalike", operation: "pull", registry: registry, image: registry + "0/nico/static:1", platform: "linux/arm64"},
		{name: "host-lookalike", operation: "pull", registry: "registry.example", image: "registry.example.evil/nico/static:1", platform: "linux/arm64"},
		{name: "private-cache", operation: "pull", registry: registry, image: "nvcr.io/other/team/custom-static:override", platform: "linux/arm64"},
		{name: "registry-unset", operation: "pull", image: registry + "/nico/static:1", platform: "linux/arm64"},
		{name: "staging-pull-denied", operation: "pull", registry: registry, image: registry + "/nico/static:1", platform: "linux/arm64", staging: true, failure: "transfer", wantFailure: true},
		{name: "cache-pull-denied", operation: "pull", registry: registry, image: "nvcr.io/other/team/custom-static:override", platform: "linux/arm64", failure: "transfer", wantFailure: true},
		{name: "wrong-platform", operation: "pull", registry: registry, image: registry + "/nico/static:1", platform: "linux/arm64", staging: true, failure: "platform", wantFailure: true},
		{name: "inspect-failure", operation: "pull", registry: registry, image: registry + "/nico/static:1", platform: "linux/arm64", staging: true, failure: "inspect", wantFailure: true},
		{name: "staging-push", operation: "push", registry: registry, image: registry + "/nico/static:1", staging: true},
		{name: "push-lookalike", operation: "push", registry: registry, image: registry + "0/nico/static:1"},
		{name: "private-push", operation: "push", registry: registry, image: "nvcr.io/other/team/custom-static:override"},
		{name: "push-unset", operation: "push", image: registry + "/nico/static:1"},
		{name: "staging-push-denied", operation: "push", registry: registry, image: registry + "/nico/static:1", staging: true, failure: "transfer", wantFailure: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin := t.TempDir()
			log := filepath.Join(bin, "commands")
			fake := `#!/bin/bash
set -eu
tool=${0##*/}
printf '%s %s\n' "$tool" "$*" >>"$DPF_PXE_TEST_LOG"
if [[ $tool == skopeo || $1 == pull || $1 == push ]]; then
  [[ $DPF_PXE_TEST_FAILURE != transfer ]] || { echo 'unauthorized: access denied' >&2; exit 42; }
elif [[ $1 == image && $2 == inspect ]]; then
  [[ $DPF_PXE_TEST_FAILURE != inspect ]] || exit 43
  if [[ $DPF_PXE_TEST_FAILURE == platform ]]; then echo linux/386; else echo "$DPF_PXE_TEST_PLATFORM"; fi
else
  exit 99
fi
`
			for _, name := range []string{"docker", "skopeo"} {
				if err := os.WriteFile(filepath.Join(bin, name), []byte(fake), 0755); err != nil {
					t.Fatal(err)
				}
			}
			script := "source assets/adapter/pxe-cache.sh\n"
			if tc.operation == "pull" {
				script += `dante_dpf_pull_platform_image "$DPF_PXE_TEST_IMAGE" "$DPF_PXE_TEST_PLATFORM"`
			} else {
				script += `dante_dpf_push_image "$DPF_PXE_TEST_IMAGE"`
			}
			cmd := exec.Command("bash", "-c", script)
			cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "DANTE_DPF_REGISTRY="+tc.registry,
				"DPF_PXE_TEST_LOG="+log, "DPF_PXE_TEST_IMAGE="+tc.image, "DPF_PXE_TEST_PLATFORM="+tc.platform, "DPF_PXE_TEST_FAILURE="+tc.failure)
			out, err := cmd.CombinedOutput()
			if (err != nil) != tc.wantFailure {
				t.Fatalf("unexpected result: %v %s", err, out)
			}
			data, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			want := "docker " + tc.operation + " " + tc.image
			if tc.operation == "pull" {
				want = "docker pull --platform " + tc.platform + " " + tc.image
			}
			if tc.staging {
				want = "skopeo copy --dest-no-creds --dest-tls-verify=false docker-daemon:" + tc.image + " docker://" + tc.image
				if tc.operation == "pull" {
					platform := strings.Split(tc.platform, "/")
					want = "skopeo --override-os " + platform[0] + " --override-arch " + platform[1] + " copy --src-no-creds --src-tls-verify=false docker://" + tc.image + " docker-daemon:" + tc.image
				}
			}
			if lines[0] != want {
				t.Fatalf("incorrect transport or authentication boundary: %q, expected %q", lines[0], want)
			}
			wantCalls := 1
			if tc.operation == "pull" && tc.failure != "transfer" {
				wantCalls++
				if lines[len(lines)-1] != "docker image inspect --format {{.Os}}/{{.Architecture}} "+tc.image {
					t.Fatalf("missing platform validation: %s", data)
				}
			}
			if len(lines) != wantCalls {
				t.Fatalf("unexpected fallback or command after failure: %s", data)
			}
		})
	}
}

func TestDPFPXECacheRestorePublishesOnlyToScopedStaging(t *testing.T) {
	for _, kind := range []string{"static", "final"} {
		for _, denied := range []bool{false, true} {
			t.Run(kind+map[bool]string{false: "-hit", true: "-push-denied"}[denied], func(t *testing.T) {
				bin := t.TempDir()
				log := filepath.Join(bin, "commands")
				fake := `#!/bin/bash
set -eu
tool=${0##*/}
printf '%s %s\n' "$tool" "$*" >>"$DPF_PXE_TEST_LOG"
if [[ $tool == skopeo ]]; then
  if [[ $* == *--dest-no-creds* && $DPF_PXE_TEST_DENIED == true ]]; then exit 42; fi
elif [[ $1 == image && $2 == inspect ]]; then
  if [[ $4 == '{{.Id}}' ]]; then echo sha256:base; else echo linux/arm64; fi
elif [[ $1 == create ]]; then echo container
elif [[ $1 == cp || $1 == rm ]]; then :
else exit 99
fi
`
				for _, name := range []string{"docker", "skopeo"} {
					if err := os.WriteFile(filepath.Join(bin, name), []byte(fake), 0755); err != nil {
						t.Fatal(err)
					}
				}
				script := `set -eu
source assets/adapter/pxe-cache.sh
dante_dpf_native_platform() { echo linux/arm64; }
dante_dpf_prepare_pxe_builder() { return 0; }
dante_dpf_input_digest() { echo deadbeef; }
dante_pull_cached_image() { printf 'cache %s\n' "$*" >>"$DPF_PXE_TEST_LOG"; }
builder_image=builder
builder_base_image=ubuntu:26.04
artifact_base_image=$DANTE_DPF_REGISTRY/nico/base:source
artifact_image=$DANTE_DPF_REGISTRY/nico/artifacts:source
dpu_image_as_bfb=true
metadata_root=$DPF_PXE_TEST_METADATA
if [[ $DPF_PXE_TEST_KIND == static ]]; then
  dante_dpf_restore_static "$artifact_image" "$artifact_base_image" /source /assets arm64
else
  dante_dpf_restore_final /input/dpu.vmi
fi
`
				cmd := exec.Command("bash", "-c", script)
				cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "DANTE_DPF_REGISTRY=192.0.2.10:5000",
					"DPF_PXE_TEST_LOG="+log, "DPF_PXE_TEST_METADATA="+filepath.Join(bin, "metadata"), "DPF_PXE_TEST_KIND="+kind,
					"DPF_PXE_TEST_DENIED="+map[bool]string{false: "false", true: "true"}[denied], "DANTE_DPF_SCOUT=/scout",
					"DANTE_DPF_PXE_STATIC_CACHE_IMAGE=nvcr.io/custom/team/static:selected", "DANTE_DPF_PXE_FINAL_CACHE_IMAGE=nvcr.io/custom/team/final:selected")
				out, err := cmd.CombinedOutput()
				if (err != nil) != denied {
					t.Fatalf("unexpected restore result: %v %s", err, out)
				}
				data, err := os.ReadFile(log)
				if err != nil {
					t.Fatal(err)
				}
				commands := string(data)
				if !strings.Contains(commands, "cache nvcr.io/custom/team/"+kind+":selected-inputsdeadbeef linux/arm64 192.0.2.10:5000/nico/artifacts:source") {
					t.Fatalf("configured cache selection was changed: %s", data)
				}
				if !strings.Contains(commands, "skopeo copy --dest-no-creds --dest-tls-verify=false docker-daemon:192.0.2.10:5000/nico/artifacts:source docker://192.0.2.10:5000/nico/artifacts:source") {
					t.Fatalf("restore did not use the scoped staging push: %s", data)
				}
				if strings.Contains(commands, "docker pull ") || strings.Contains(commands, "docker push ") {
					t.Fatalf("restore used Docker TLS for the HTTP staging registry: %s", data)
				}
				if strings.Contains(string(out), "DANTE_DPF_PXE_IMAGE=") == denied {
					t.Fatalf("incorrect success marker after staging publication: %s", out)
				}
				if denied && strings.Contains(commands, "docker create ") {
					t.Fatal("failed publication continued into artifact extraction")
				}
			})
		}
	}
}

func TestDPFPXEStaticCacheRestoresInstallerTemplate(t *testing.T) {
	recipe, err := os.ReadFile("assets/reference/library/nico/lab/build-pxe-artifacts.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, contract := range []string{
		`"$context_dir/aarch64/dpu-qcow-imager.efi"`,
		`/usr/local/libexec/nico-local-installer-media template`,
		`"$asset_root/dpu-installer-template.img"`,
		`[[ -x "$asset_root/host-firmware-installer" ]]`,
	} {
		if !strings.Contains(string(recipe), contract) {
			t.Fatalf("pinned template-generation contract changed: %s", contract)
		}
	}
	for _, tc := range []struct {
		name, failure string
		explicitTool  bool
		noHost        bool
		wantFailure   bool
	}{
		{name: "fresh-runtime-helper"},
		{name: "fresh-explicit-helper", explicitTool: true},
		{name: "recipe-without-host-installer", noHost: true},
		{name: "genuine-miss", failure: "miss", wantFailure: true},
		{name: "cache-platform-denied", failure: "cache", wantFailure: true},
		{name: "container-create-failed", failure: "create", wantFailure: true},
		{name: "uki-extraction-failed", failure: "copy", wantFailure: true},
		{name: "container-cleanup-failed", failure: "remove", wantFailure: true},
		{name: "template-generation-failed", failure: "template", wantFailure: true},
		{name: "empty-template-output", failure: "empty", wantFailure: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			bin, assets := filepath.Join(root, "bin"), filepath.Join(root, "assets")
			for _, directory := range []string{bin, assets} {
				if err := os.MkdirAll(directory, 0755); err != nil {
					t.Fatal(err)
				}
			}
			write := func(path, contents string, mode os.FileMode) {
				t.Helper()
				if err := os.WriteFile(path, []byte(contents), mode); err != nil {
					t.Fatal(err)
				}
			}
			if !tc.noHost {
				write(filepath.Join(assets, "host-firmware-installer"), "host installer", 0755)
			}
			output := filepath.Join(assets, "dpu-installer-template.img")
			if tc.wantFailure {
				write(output, "previous complete template", 0644)
			}
			log := filepath.Join(root, "commands")
			fake := `#!/bin/bash
set -eu
tool=${0##*/}
printf '%s %s\n' "$tool" "$*" >>"$DPF_PXE_TEST_LOG"
if [[ $tool == skopeo ]]; then exit 0; fi
case $1 in
  image)
    if [[ $4 == '{{.Id}}' ]]; then echo sha256:base; else echo linux/arm64; fi ;;
  create)
    [[ $2 == --pull=never && $3 == --platform && $4 == linux/arm64 ]] || exit 90
    [[ $DPF_PXE_TEST_FAILURE != create ]] || exit 41
    touch "$DPF_PXE_TEST_ROOT/container"
    echo cached-container ;;
  cp)
    [[ $2 == cached-container:/aarch64/dpu-qcow-imager.efi ]] || exit 91
    [[ $DPF_PXE_TEST_FAILURE != copy ]] || exit 42
    printf 'cached DPU UKI' >"$3" ;;
  rm)
    if [[ $DPF_PXE_TEST_FAILURE == remove && ! -f $DPF_PXE_TEST_ROOT/remove-attempt ]]; then
      touch "$DPF_PXE_TEST_ROOT/remove-attempt"; exit 43
    fi
    rm "$DPF_PXE_TEST_ROOT/container" ;;
  *) exit 99 ;;
esac
`
			for _, name := range []string{"docker", "skopeo"} {
				write(filepath.Join(bin, name), fake, 0755)
			}
			installer := filepath.Join(bin, "installer-media")
			if tc.explicitTool {
				installer = filepath.Join(root, "custom-installer-media")
			}
			write(installer, `#!/bin/bash
set -eu
printf 'installer %s\n' "$*" >>"$DPF_PXE_TEST_LOG"
[[ $1 == template && $(cat "$2") == 'cached DPU UKI' ]] || exit 92
printf 'partial template' >"$3"
[[ $DPF_PXE_TEST_FAILURE != template ]] || exit 44
if [[ $DPF_PXE_TEST_FAILURE == empty ]]; then : >"$3"; else printf 'template from cached DPU UKI' >"$3"; fi
`, 0755)
			script := `set -eu
source assets/adapter/pxe-cache.sh
dante_dpf_prepare_pxe_builder() { return 0; }
dante_dpf_input_digest() { echo fixed; }
dante_pull_cached_image() {
  printf 'cache %s\n' "$*" >>"$DPF_PXE_TEST_LOG"
  case $DPF_PXE_TEST_FAILURE in miss) return 3 ;; cache) return 45 ;; esac
}
builder_image=builder
builder_base_image=base
if dante_dpf_restore_static "$DANTE_DPF_REGISTRY/nico/static:source" "$DANTE_DPF_REGISTRY/nico/base:source" /source "$DPF_PXE_TEST_ASSETS" arm64; then
  echo restored
else
  status=$?
  echo "restore-status=$status"
  exit "$status"
fi
`
			cmd := exec.Command("bash", "-c", script)
			cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "DANTE_DPF_REGISTRY=192.0.2.10:5000",
				"DANTE_DPF_RUNTIME="+root, "DANTE_DPF_SCOUT=/scout", "DANTE_DPF_PXE_STATIC_CACHE_IMAGE=nvcr.io/custom/team/static:selected",
				"DPF_PXE_TEST_ROOT="+root, "DPF_PXE_TEST_ASSETS="+assets, "DPF_PXE_TEST_LOG="+log, "DPF_PXE_TEST_FAILURE="+tc.failure)
			if tc.explicitTool {
				cmd.Env = append(cmd.Env, "NICO_LOCAL_INSTALLER_MEDIA="+installer)
			} else {
				cmd.Env = append(cmd.Env, "NICO_LOCAL_INSTALLER_MEDIA=")
			}
			out, runErr := cmd.CombinedOutput()
			if (runErr != nil) != tc.wantFailure {
				t.Fatalf("unexpected restore result: %v: %s", runErr, out)
			}
			data, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			commands := string(data)
			if strings.Contains(commands, "docker pull ") || strings.Contains(commands, "docker push ") {
				t.Fatalf("cache restoration bypassed scoped transport: %s", commands)
			}
			if strings.Contains(string(out), "DANTE_DPF_PXE_IMAGE=") == tc.wantFailure {
				t.Fatalf("incorrect success marker: %s", out)
			}
			if tc.failure == "miss" && !strings.Contains(string(out), "restore-status=3") {
				t.Fatalf("genuine miss status changed: %s", out)
			}
			if tc.failure == "cache" && (!strings.Contains(string(out), "restore-status=45") || strings.Contains(commands, "docker create ")) {
				t.Fatalf("cache failure reached extraction or fallback: %s %s", out, commands)
			}
			if tc.noHost {
				if strings.Contains(commands, "docker create ") || strings.Contains(commands, "installer template ") {
					t.Fatalf("recipe without host installer generated a sidecar: %s", commands)
				}
			} else {
				contents, err := os.ReadFile(output)
				if err != nil {
					t.Fatal(err)
				}
				want := "template from cached DPU UKI"
				if tc.wantFailure {
					want = "previous complete template"
				}
				if string(contents) != want {
					t.Fatalf("template contents=%q, want %q", contents, want)
				}
			}
			if _, err := os.Stat(filepath.Join(root, "container")); !os.IsNotExist(err) {
				t.Fatalf("extraction container leaked: %v", err)
			}
			if paths, err := filepath.Glob(filepath.Join(assets, ".dante-installer-template.*")); err != nil || len(paths) != 0 {
				t.Fatalf("temporary extraction files leaked: %v %v", paths, err)
			}
		})
	}
}

func TestDPFPXEStaticPublicationPreservesCacheIdentity(t *testing.T) {
	command := exec.Command("python3", "dpf_test_assets/pxe_publication_test.py", "assets/adapter/pxe-cache.sh")
	command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("PXE publication tests: %v\n%s", err, output)
	}
}

func TestDPFPXEFinalDigestTracksVerifiedInputsIndependentlyOfImportTime(t *testing.T) {
	command := exec.Command("python3", "dpf_test_assets/pxe_vmi_input_test.py")
	command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("VMI PXE input identity: %v\n%s", err, output)
	}
}

func TestDPFPXEArchiveContainsInputVerifier(t *testing.T) {
	payload, _, err := DPFArchive()
	if err != nil {
		t.Fatal(err)
	}
	compressed, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer compressed.Close()
	archive := tar.NewReader(compressed)
	for {
		header, err := archive.Next()
		if err == io.EOF {
			t.Fatal("DPF archive omitted VMI verifier")
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Name == "dante/pxe_vmi_input.py" {
			got, err := io.ReadAll(archive)
			if err != nil {
				t.Fatal(err)
			}
			want, err := os.ReadFile("assets/adapter/pxe_vmi_input.py")
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("embedded VMI verifier differs from maintained source: %v", err)
			}
			return
		}
	}
}

func TestDPFPXEStaticDigestExcludesOnlyGeneratedInstallerTemplate(t *testing.T) {
	root := t.TempDir()
	snapshot := filepath.Join(root, "snapshot")
	source := filepath.Join(root, "source")
	assets := filepath.Join(root, "assets")
	scout := filepath.Join(root, "scout")
	write := func(path, contents string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	manifest := filepath.Join(snapshot, "dante-source-manifest.json")
	adapter := filepath.Join(snapshot, "dante", "build.sh")
	recipe := filepath.Join(source, "pxe", "mkosi.conf")
	asset := filepath.Join(assets, "dhcp.network")
	write(manifest, "pinned adapter snapshot")
	write(adapter, "pinned adapter recipe")
	write(recipe, "pinned upstream PXE recipe")
	write(asset, "source network configuration")
	write(scout, "pinned scout binary")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", source}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	git("init", "--quiet")
	git("add", "pxe/mkosi.conf")
	git("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--quiet", "-m", "Pinned fixture")
	run := func(base string) string {
		t.Helper()
		cmd := exec.Command("python3", "assets/adapter/pxe-input-digest.py", "static", base, source, assets, scout)
		cmd.Env = append(os.Environ(), "DANTE_DPF_SOURCE="+snapshot)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("static digest: %v: %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	baseline := run("sha256:base")
	generated := filepath.Join(assets, "dpu-installer-template.img")
	for _, contents := range []string{"first generated image", "different regenerated image"} {
		write(generated, contents)
		if got := run("sha256:base"); got != baseline {
			t.Fatalf("generated installer output changed static key: got %s, want %s", got, baseline)
		}
	}
	for _, tc := range []struct{ name, path string }{
		{"source asset", asset},
		{"nested output basename remains an input", filepath.Join(assets, "nested", "dpu-installer-template.img")},
		{"scout binary", scout},
		{"tracked source edit", recipe},
		{"adapter recipe", adapter},
		{"snapshot manifest", manifest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original, err := os.ReadFile(tc.path)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			write(tc.path, "changed input")
			defer func() {
				if err == nil {
					write(tc.path, string(original))
				} else if err := os.Remove(tc.path); err != nil {
					t.Fatal(err)
				}
			}()
			if run("sha256:base") == baseline {
				t.Fatal("changed input reused the static cache key")
			}
		})
	}
	if run("sha256:different-base") == baseline {
		t.Fatal("different base image reused the static cache key")
	}
	git("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--quiet", "--allow-empty", "-m", "New pinned revision")
	if run("sha256:base") == baseline {
		t.Fatal("different source revision reused the static cache key")
	}
}

func TestDPFPXERequiresStaticInputsBeforeAnyBuild(t *testing.T) {
	_, err := DPFBuildPXEImages(DPFBuildPXEImagesRequest{WorkingDirectory: "/tmp/dante/nico-pxe", Registry: "localhost:5000/nico"})
	if err == nil || !strings.Contains(err.Error(), "scout_binary_path") {
		t.Fatalf("missing static prerequisites accepted: %v", err)
	}
}
