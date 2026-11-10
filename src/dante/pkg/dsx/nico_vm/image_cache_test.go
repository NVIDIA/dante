// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

func TestRouterImageCacheBuildsOnlyOnMissing(t *testing.T) {
	for _, mode := range []string{"hit", "missing", "denied"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			log := filepath.Join(dir, "commands")
			helper, err := renderImageCacheScript(cachetypes.Config{Repository: "nvcr.io/org/team"}, "0.0.1")
			if err != nil {
				t.Fatal(err)
			}
			helperPath := filepath.Join(dir, "cache.sh")
			if err = os.WriteFile(helperPath, []byte(helper), 0600); err != nil {
				t.Fatal(err)
			}
			fake := `#!/bin/bash
printf '%s\n' "$*" >>"$VM_CACHE_TEST_LOG"
if [[ $1 == manifest ]]; then
 case "$VM_CACHE_TEST_MODE" in
 missing) echo 'manifest unknown' >&2; exit 1;;
 denied) echo 'unauthorized: authentication required' >&2; exit 1;;
 esac
fi
if [[ $1 == image ]]; then printf 'linux/arm64\n'; fi
`
			if err = os.WriteFile(filepath.Join(dir, "docker"), []byte(fake), 0755); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("sh", "assets/nico-local/build-router.sh")
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "VM_CACHE_TEST_LOG="+log, "VM_CACHE_TEST_MODE="+mode, "DANTE_NICO_IMAGE_CACHE_SCRIPT="+helperPath)
			out, err := cmd.CombinedOutput()
			if (err != nil) != (mode == "denied") {
				t.Fatalf("unexpected status %v: %s", err, out)
			}
			data, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), "buildx build") != (mode == "missing") {
				t.Fatalf("wrong fallback: %s", data)
			}
			if mode == "hit" && !strings.Contains(string(data), "push localhost:5000/nico/nico-local-router:nico-local") {
				t.Fatalf("cached image not mirrored: %s", data)
			}
		})
	}
}

func TestPXESupportBuildRequiresExplicitGeneratedInputs(t *testing.T) {
	_, err := NewLocalClient().BuildSupportImages(BuildSupportImagesRequest{WorkingDirectory: "/tmp/dante/nico-build", InfraControllerPath: "/tmp/source", Registry: "localhost:5000/nico", HardwareShimBinary: "/tmp/shim", IncludePXE: true})
	if err == nil || !strings.Contains(err.Error(), "dpu_image_path") {
		t.Fatalf("unexpected preflight: %v", err)
	}
}

func TestPXEBuilderNeedsNoGeneratedArtifactInputs(t *testing.T) {
	for _, architecture := range []string{"arm64", "amd64"} {
		for _, mode := range []string{"hit", "missing", "denied", "wrong-platform"} {
			t.Run(architecture+"/"+mode, func(t *testing.T) {
				dir := t.TempDir()
				helper, err := renderImageCacheScript(cachetypes.Config{Repository: "nvcr.io/org/team"}, "0.0.1")
				if err != nil {
					t.Fatal(err)
				}
				helperPath := filepath.Join(dir, "cache.sh")
				if err := os.WriteFile(helperPath, []byte(helper), 0600); err != nil {
					t.Fatal(err)
				}
				docker := `#!/bin/bash
printf '%s\n' "$*" >>"$VM_PXE_BUILDER_LOG"
case "$1" in
 manifest)
   case "$VM_PXE_BUILDER_MODE" in
     missing) echo 'manifest unknown' >&2; exit 1 ;;
     denied) echo 'unauthorized: authentication required' >&2; exit 1 ;;
   esac ;;
 image)
   if [[ $3 == --format ]]; then
     if [[ $VM_PXE_BUILDER_MODE == wrong-platform ]]; then printf 'linux/other\n'
     else printf 'linux/%s\n' "$VM_PXE_BUILDER_ARCH"; fi
   elif [[ $VM_PXE_BUILDER_MODE == missing ]]; then exit 1; fi ;;
esac
`
				uname := "#!/bin/sh\nprintf '%s\\n' \"$VM_PXE_BUILDER_ARCH\"\n"
				for name, body := range map[string]string{"docker": docker, "uname": uname} {
					if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0755); err != nil {
						t.Fatal(err)
					}
				}
				log := filepath.Join(dir, "commands")
				cmd := exec.Command("sh", "assets/nico-local/build-pxe-builder.sh")
				cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "DANTE_NICO_IMAGE_CACHE_SCRIPT="+helperPath,
					"VM_PXE_BUILDER_LOG="+log, "VM_PXE_BUILDER_ARCH="+architecture, "VM_PXE_BUILDER_MODE="+mode)
				output, err := cmd.CombinedOutput()
				failed := mode == "denied" || mode == "wrong-platform"
				if (err != nil) != failed {
					t.Fatalf("PXE builder failed without optional disk/base inputs or accepted invalid cache: %v %s", err, output)
				}
				commands, err := os.ReadFile(log)
				if err != nil {
					t.Fatal(err)
				}
				built := strings.Contains(string(commands), "create --platform linux/"+architecture)
				if built != (mode == "missing") {
					t.Fatalf("unexpected PXE builder source fallback:\n%s", commands)
				}
				if mode == "missing" && !strings.Contains(string(commands), "docker.io/library/debian:trixie-slim") {
					t.Fatalf("PXE builder stopped using the configured source recipe: %s", commands)
				}
			})
		}
	}
}

func TestPXEArtifactDigestUsesContentsAndArchitectureNotWorkspacePaths(t *testing.T) {
	script, err := os.ReadFile("assets/nico-local/build-pxe-artifacts.sh")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	digests := map[string]string{}
	for _, entry := range []struct{ name, architecture, disk string }{
		{"first", "arm64", "same disk"}, {"relocated", "arm64", "same disk"},
		{"changed-disk", "arm64", "different disk"}, {"other-platform", "amd64", "same disk"},
	} {
		dir := filepath.Join(root, entry.name)
		for _, relative := range []string{"bin", "boot-artifacts", "source/pxe/mkosi/bin", "source/pxe/ipxe/upstream/src"} {
			if err := os.MkdirAll(filepath.Join(dir, relative), 0755); err != nil {
				t.Fatal(err)
			}
		}
		files := map[string]string{
			"build-pxe-artifacts.sh": string(script), "dpu.qcow2": entry.disk,
			"boot-artifacts/dhcp.network": "fixed DHCP input", "source/pxe/mkosi/bin/mkosi": "", "source/pxe/ipxe/upstream/src/Makefile": "",
			"bin/uname":  "#!/bin/sh\nprintf '%s\\n' '" + entry.architecture + "'\n",
			"bin/git":    "#!/bin/sh\nprintf '%s\\n' '1111111111111111111111111111111111111111'\n",
			"bin/docker": "#!/bin/sh\nif [ \"$1\" = image ]; then printf '%s\\n' 'sha256:fixed-base-config'; fi\n",
			"cache.sh":   "dante_vm_cache_pull() { test \"$1\" = nico-vm-pxe-artifacts || return 1; printf 'CACHE_DIGEST=%s\\n' \"$DANTE_NICO_PXE_CACHE_SUFFIX\"; }\n",
		}
		for relative, contents := range files {
			if err := os.WriteFile(filepath.Join(dir, relative), []byte(contents), 0755); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("sh", filepath.Join(dir, "build-pxe-artifacts.sh"), filepath.Join(dir, "source"))
		cmd.Env = append(os.Environ(), "PATH="+filepath.Join(dir, "bin")+":"+os.Getenv("PATH"),
			"DANTE_NICO_IMAGE_CACHE_SCRIPT="+filepath.Join(dir, "cache.sh"), "NICO_LOCAL_DPU_OS_PATH="+filepath.Join(dir, "dpu.qcow2"),
			"NICO_LOCAL_PXE_ARTIFACT_BASE_IMAGE=registry.example/base:pinned", "NICO_VM_ASSET_SHA256=fixed-assets")
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("digest preparation failed: %v %s", err, output)
		}
		for _, line := range strings.Split(string(output), "\n") {
			if digest, found := strings.CutPrefix(line, "CACHE_DIGEST="); found {
				digests[entry.name] = digest
			}
		}
		if len(digests[entry.name]) != 32 {
			t.Fatalf("missing cache input digest: %s", output)
		}
	}
	if digests["first"] != digests["relocated"] {
		t.Fatal("moving identical inputs changed the cache tag")
	}
	if digests["first"] == digests["changed-disk"] || digests["first"] == digests["other-platform"] {
		t.Fatal("different disk contents or compiler architecture reused a generated cache tag")
	}
}

func TestSupportBuildRequiresEveryPublishedImage(t *testing.T) {
	req := BuildSupportImagesRequest{Tag: "0.0.1", ImageRegistry: cachetypes.Config{Repository: "nvcr.io/org/team"}}
	inventory, err := SupportImageInventory(req)
	if err != nil {
		t.Fatal(err)
	}
	var complete, missingHBN strings.Builder
	for _, spec := range inventory {
		line := "DANTE_NICO_VM_IMAGE=" + spec.Reference + "\n"
		complete.WriteString(line)
		if spec.Key != "nico-vm-hbn-shim" {
			missingHBN.WriteString(line)
		}
	}
	if _, err := supportImageReferences(req, missingHBN.String(), false); err == nil || !strings.Contains(err.Error(), "doca_hbn") {
		t.Fatalf("missing HBN image was reported successful: %v", err)
	}
	refs, err := supportImageReferences(req, complete.String(), false)
	if err != nil || len(refs) != len(inventory) {
		t.Fatalf("complete build rejected: %v %v", refs, err)
	}
}

func TestBMCCacheHitDoesNotRequireSourceCheckout(t *testing.T) {
	dir := t.TempDir()
	helper, err := renderImageCacheScript(cachetypes.Config{Repository: "nvcr.io/org/team"}, "")
	if err != nil {
		t.Fatal(err)
	}
	helperPath := filepath.Join(dir, "cache.sh")
	if err := os.WriteFile(helperPath, []byte(helper), 0600); err != nil {
		t.Fatal(err)
	}
	labels, err := BMCExpectedLabels(DefaultBMCSourceRevision)
	if err != nil {
		t.Fatal(err)
	}
	docker := fmt.Sprintf(`#!/bin/sh
if [ "$1" = image ]; then
 case "$*" in
  *Config.Labels*) printf '%%s %%s\n' %s %s ;;
  *) printf 'linux/amd64\n' ;;
 esac
fi
exit 0
`, shellQuote(DefaultBMCSourceRevision), shellQuote(labels["io.dante.bmc.runtime-patch.sha256"]))
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(docker), 0755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "assets/nico-local/build-bmc-mock.sh", filepath.Join(dir, "absent-source"))
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "DANTE_NICO_IMAGE_CACHE_SCRIPT="+helperPath)
	output, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(output), "/bmc-mock:25655bd50523") {
		t.Fatalf("cached BMC required source or used wrong source tag: %v %s", err, output)
	}
}

func TestManagedBMCCacheUsesSourcePatchIdentityAndPreservesSelections(t *testing.T) {
	for _, revision := range []string{DefaultBMCSourceRevision, strings.Repeat("a", 40)} {
		digest, err := BMCBuildInputDigest(DefaultBMCSourceRepository, revision)
		if err != nil {
			t.Fatal(err)
		}
		config := cachetypes.Config{Repository: "nvcr.io/org/team"}
		selected, err := bmcSourceCacheConfig(config, "", revision)
		if err != nil {
			t.Fatal(err)
		}
		want := "nvcr.io/org/team/bmc-mock:" + revision[:12] + "-inputs" + digest
		inventory, err := SupportImageInventory(BuildSupportImagesRequest{ImageRegistry: config, BMCSourceRevision: revision})
		if err != nil {
			t.Fatal(err)
		}
		for _, image := range inventory {
			if image.Key == "nico-vm-bmc-mock" && image.Reference != want {
				t.Fatalf("inventory lost BMC build inputs: %s; want %s", image.Reference, want)
			}
		}
		script, err := renderImageCacheScript(selected, "")
		if err != nil || !strings.Contains(script, shellQuote(want)) {
			t.Fatalf("runtime reference differs from publication inventory: %v", err)
		}
		fork, err := bmcSourceCacheConfig(config, "https://example.invalid/fork.git", revision)
		if err != nil || fork.Images["nico-vm-bmc-mock"].Tag == selected.Images["nico-vm-bmc-mock"].Tag {
			t.Fatalf("source repository was omitted from cache identity: %v", err)
		}
	}
	for _, config := range []cachetypes.Config{
		{Repository: "nvcr.io/org/team", Tag: "operator.common-1.0"},
		{Repository: "nvcr.io/org/team", Images: map[string]cachetypes.Reference{"nico-vm-bmc-mock": {Tag: "published-bundle-1.0", Path: "selected-bmc"}}},
	} {
		before, err := config.Resolve("nico-vm-bmc-mock", "bmc-mock", "unused")
		if err != nil {
			t.Fatal(err)
		}
		selected, err := bmcSourceCacheConfig(config, "", DefaultBMCSourceRevision)
		if err != nil {
			t.Fatal(err)
		}
		after, err := selected.Resolve("nico-vm-bmc-mock", "bmc-mock", "unused")
		if err != nil || after != before {
			t.Fatalf("explicit BMC selection changed: %s -> %s (%v)", before, after, err)
		}
	}
}

func TestBMCPublicationPullsAMD64OnNativeARMBuilder(t *testing.T) {
	dir := t.TempDir()
	helper, err := renderImageCacheScript(cachetypes.Config{Repository: "nvcr.io/org/team"}, "")
	if err != nil {
		t.Fatal(err)
	}
	docker := `#!/bin/sh
if [ "$1" = manifest ]; then echo 'manifest unknown' >&2; exit 1; fi
if [ "$1" = pull ]; then
 [ "$2" = --platform ] && [ "$3" = linux/amd64 ] || exit 2
 echo 'pulled AMD64 BMC'
fi
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(docker), 0755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", helper+"\ndante_vm_cache_publish nico-vm-bmc-mock localhost:5000/bmc:tag true\n")
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "pulled AMD64 BMC") || !strings.Contains(string(out), "DANTE_NICO_VM_IMAGE=") {
		t.Fatalf("wrong publication platform: %v %s", err, out)
	}
}

func TestSupportBuildFetchesTheBMCSourceInsteadOfUsingNICo(t *testing.T) {
	// Without an explicit BMC checkout, the builder fetches the configured
	// repository and revision; the NICo checkout need not contain the pin.
	pinned := BuildSupportImagesRequest{InfraControllerPath: "/src/nico", BMCSourceRepository: "https://example.com/bmc.git", BMCSourceRevision: DefaultBMCSourceRevision}
	env := supportBMCSourceEnv(pinned)
	if env["NICO_BMC_SOURCE_PATH"] != "" || env["NICO_BMC_SOURCE_REPOSITORY"] != pinned.BMCSourceRepository || env["NICO_BMC_SOURCE_REVISION"] != DefaultBMCSourceRevision {
		t.Fatalf("pinned BMC source env = %v", env)
	}
	// An explicit checkout is passed as NICO_BMC_SOURCE_PATH, which the builder
	// treats as a local override that a published cache hit must not hide.
	local := pinned
	local.BMCSourcePath = "/src/bmc"
	env = supportBMCSourceEnv(local)
	if env["NICO_BMC_SOURCE_PATH"] != "/src/bmc" || env["NICO_BMC_SOURCE_REPOSITORY"] != "" || env["NICO_BMC_SOURCE_REVISION"] != DefaultBMCSourceRevision {
		t.Fatalf("local BMC source env = %v", env)
	}
	for _, value := range env {
		if value == pinned.InfraControllerPath {
			t.Fatalf("NICo checkout used as the BMC source: %v", env)
		}
	}
}
