// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

func TestNativeSupportInventoryAndCNIIdentity(t *testing.T) {
	config := cachetypes.Config{Repository: "nvcr.io/org/team"}
	nativeRefs := map[string]string{}
	legacy, err := DPFSupportImageInventory(DPFBuildSupportImagesRequest{ImageRegistry: config})
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"amd64", "arm64"} {
		images, err := SupportImageInventory(BuildSupportImagesRequest{SinglePlatform: true, Architecture: arch, ImageRegistry: config})
		if err != nil {
			t.Fatal(err)
		}
		guestArtifact := false
		for _, image := range images {
			if image.Platform != "linux/"+arch {
				t.Errorf("%s: %s has %s", arch, image.Key, image.Platform)
			}
			guestArtifact = guestArtifact || image.Key == "nico-vm-arm64-binaries"
		}
		if guestArtifact != (arch == "arm64") {
			t.Fatal("ARM binary artifact must be emitted only by ARM worker")
		}
		req := DPFBuildSupportImagesRequest{SinglePlatform: true, Architecture: arch, ImageRegistry: config}
		images, err = DPFSupportImageInventory(req)
		if err != nil {
			t.Fatal(err)
		}
		env, err := dpfSupportImageCacheEnvironment(req)
		if err != nil {
			t.Fatal(err)
		}
		for _, image := range images {
			if image.Platform != "linux/"+arch {
				t.Errorf("%s has wrong platform %s", image.Key, image.Platform)
			}
			if image.Key == "nico-dpf-ovs-cni" {
				nativeRefs[arch] = image.Reference
				if env["DANTE_DPF_CNI_CACHE_IMAGE"] != image.Reference {
					t.Fatal("inventory/environment identity mismatch")
				}
			}
		}
	}
	if nativeRefs["amd64"] != nativeRefs["arm64"] {
		t.Fatal("native CNI leaves must share source/recipe identity")
	}
	if nativeRefs["arm64"] == legacy[1].Reference {
		t.Fatal("source-built native CNI must not reuse stock vendor cache")
	}
}

func TestSupportCompilerUsesNativeBinariesWithoutPublishingGuestArchive(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64"} {
		for _, shared := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/shared=%t", arch, shared), func(t *testing.T) {
				if shared {
					if _, err := exec.LookPath("flock"); err != nil {
						t.Skip("shared Cargo cache verification requires flock")
					}
				}
				dir := t.TempDir()
				source := filepath.Join(dir, "source")
				bin := filepath.Join(dir, "bin")
				for _, path := range []string{bin, filepath.Join(source, "dev/docker")} {
					if err := os.MkdirAll(path, 0755); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.WriteFile(filepath.Join(source, "dev/docker/Dockerfile.build-artifacts-container-cross-aarch64"), []byte("FROM rust:pinned\n"), 0600); err != nil {
					t.Fatal(err)
				}
				helper := filepath.Join(dir, "cache.sh")
				if err := os.WriteFile(helper, []byte("dante_vm_cache_pull() { return 3; }\ndante_vm_cache_publish() { printf 'publish %s\\n' \"$1\" >>\"$TEST_LOG\"; }\n"), 0600); err != nil {
					t.Fatal(err)
				}
				fake := `#!/bin/sh
printf '%s %s\n' "${0##*/}" "$*" >>"$TEST_LOG"
case "${0##*/}" in
 uname) printf '%s\n' "$TEST_ARCH" ;;
 git) printf '%s\n' "$TEST_SOURCE" ;;
 docker)
  case " $* " in
   *' cargo build '*)
    if [ -n "${DANTE_CARGO_CACHE_ROOT:-}" ] && flock -n "$DANTE_CARGO_CACHE_ROOT/.runtime.lock" true; then
      echo 'shared Cargo cache is not locked' >&2; exit 98
    fi
    triple=aarch64-unknown-linux-gnu
    [ "$TEST_ARCH" != amd64 ] || triple=x86_64-unknown-linux-gnu
    mkdir -p "$TEST_SOURCE/target-$TEST_ARCH-local/$triple/release"
    for name in forge-dpu-agent forge-dhcp-server forge-scout; do
      printf 'fixture\n' >"$TEST_SOURCE/target-$TEST_ARCH-local/$triple/release/$name"
    done ;;
  esac ;;
esac
`
				for _, name := range []string{"docker", "git", "uname"} {
					if err := os.WriteFile(filepath.Join(bin, name), []byte(fake), 0755); err != nil {
						t.Fatal(err)
					}
				}
				log := filepath.Join(dir, "commands")
				cmd := exec.Command("sh", "assets/nico-local/build-arm64-nico.sh", source)
				cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "TEST_LOG="+log, "TEST_ARCH="+arch, "TEST_SOURCE="+source, "NICO_SERVICE_ARCH="+arch, "DANTE_NICO_IMAGE_CACHE_SCRIPT="+helper)
				cacheRoot := ""
				if shared {
					cacheRoot = filepath.Join(dir, "shared cargo")
				}
				cmd.Env = append(cmd.Env, "DANTE_CARGO_CACHE_ROOT="+cacheRoot)
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("build: %v %s", err, out)
				}
				raw, err := os.ReadFile(log)
				if err != nil {
					t.Fatal(err)
				}
				commands := string(raw)
				if shared {
					for _, part := range []string{"registry", "git"} {
						if !strings.Contains(commands, cacheRoot+"/"+part+":/cargo/"+part) {
							t.Fatalf("missing shared %s mount: %s", part, commands)
						}
					}
					if err := exec.Command("flock", "-n", filepath.Join(cacheRoot, ".runtime.lock"), "true").Run(); err != nil {
						t.Fatalf("build exit did not release shared cache lock: %v", err)
					}
				}
				triple := "aarch64-unknown-linux-gnu"
				if arch == "amd64" {
					triple = "x86_64-unknown-linux-gnu"
				}
				if !strings.Contains(commands, "--target="+triple) {
					t.Fatal("wrong compile target: " + commands)
				}
				if strings.Contains(commands, "publish nico-vm-arm64-binaries") != (arch == "arm64") {
					t.Fatal("guest archive published by wrong worker")
				}
				if strings.Contains(commands, "--bin forge-scout") != (arch == "arm64") {
					t.Fatal("AMD service compiler must not produce mislabeled ARM Scout")
				}
				if !strings.Contains(commands, "publish nico-vm-arm64-builder") {
					t.Fatal("native cross compiler missing from publication")
				}
			})
		}
	}
}

func TestNativeSupportRuntimeBuildersUseSelectedPlatform(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64"} {
		for _, name := range []string{"build-router.sh", "build-socks.sh"} {
			t.Run(arch+"/"+name, func(t *testing.T) {
				dir := t.TempDir()
				log := filepath.Join(dir, "commands")
				fake := []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >>\"$TEST_LOG\"\n")
				if err := os.WriteFile(filepath.Join(dir, "docker"), fake, 0755); err != nil {
					t.Fatal(err)
				}
				cmd := exec.Command("sh", filepath.Join("assets/nico-local", name))
				cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "TEST_LOG="+log, "NICO_SERVICE_ARCH="+arch, "DANTE_NICO_IMAGE_CACHE_SCRIPT=")
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("build: %v %s", err, out)
				}
				raw, err := os.ReadFile(log)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(raw), "--platform linux/"+arch+" --push") {
					t.Fatal("wrong runtime platform: " + string(raw))
				}
			})
		}
	}
}

func TestNativeCNIPolicySurvivesConsumerConfiguration(t *testing.T) {
	withoutCache, err := DPFImageCacheEnvironment(cachetypes.Config{DPFCNISource: "public-v26.4.0"}, "")
	if err != nil || withoutCache["DANTE_DPF_CNI_SOURCE"] != "public-v26.4.0" {
		t.Fatal("explicit provenance must also govern uncached builds")
	}
	global := cachetypes.Config{Repository: "nvcr.io/org/team", DPFCNISource: "public-v26.4.0"}
	config := (cachetypes.Config{}).WithDefaults(global)
	native, err := DPFSupportImageInventory(DPFBuildSupportImagesRequest{SinglePlatform: true, Architecture: "arm64", ImageRegistry: global})
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := DPFImageCacheEnvironment(config, "")
	if err != nil {
		t.Fatal(err)
	}
	if runtime["DANTE_DPF_CNI_CACHE_IMAGE"] != native[1].Reference {
		t.Fatal("consumer recomputed legacy CNI identity")
	}
	if runtime["DANTE_DPF_CNI_SOURCE"] != "public-v26.4.0" {
		t.Fatal("consumer fallback lost native source provenance")
	}
	if runtime["DANTE_DPF_CNI_ARCH"] != "" {
		t.Fatal("consumer must preserve default ARM DPU target regardless of host")
	}
	explicit := (cachetypes.Config{DPFCNISource: "vendor"}).WithDefaults(global)
	value, err := explicit.NativeDPFCNI()
	if err != nil || value {
		t.Fatal("explicit vendor policy did not override inherited source")
	}
	_, err = (cachetypes.Config{DPFCNISource: "unknown"}).NativeDPFCNI()
	if err == nil {
		t.Fatal("unknown source policy accepted")
	}
}

func TestNativeHBNRejectsHardwareShimArchitectureMismatch(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64"} {
		for _, valid := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", arch, valid), func(t *testing.T) {
				dir := t.TempDir()
				shim := filepath.Join(dir, "shim")
				log := filepath.Join(dir, "commands")
				header := make([]byte, 20)
				copy(header, []byte{0x7f, 'E', 'L', 'F', 2, 1})
				machine := uint16(62)
				if arch == "arm64" {
					machine = 183
				}
				if !valid {
					machine = 0
				}
				binary.LittleEndian.PutUint16(header[18:], machine)
				if err := os.WriteFile(shim, header, 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >>\"$TEST_LOG\"\n"), 0755); err != nil {
					t.Fatal(err)
				}
				cmd := exec.Command("sh", "assets/nico-local/build-hbn-shim.sh", shim, filepath.Join(dir, "runtime"))
				cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "TEST_LOG="+log, "NICO_SERVICE_ARCH="+arch, "NICO_SUPPORT_IMAGES_ONLY=true", "DANTE_NICO_IMAGE_CACHE_SCRIPT=")
				out, err := cmd.CombinedOutput()
				if (err == nil) != valid {
					t.Fatalf("status %v for valid=%t: %s", err, valid, out)
				}
				raw, readErr := os.ReadFile(log)
				if valid {
					if readErr != nil {
						t.Fatal(readErr)
					}
					if !strings.Contains(string(raw), "--platform linux/"+arch) {
						t.Fatal("wrong native HBN platform")
					}
					if strings.Contains(string(raw), "pause:") {
						t.Fatal("container publisher must not create guest preload archives")
					}
				} else if readErr == nil {
					t.Fatal("mismatched ELF reached Docker: " + string(raw))
				}
			})
		}
	}
}

func TestNativeBMCCachePreservesLegacyARMSelection(t *testing.T) {
	for _, mode := range []struct {
		arch          string
		native, cache bool
	}{{"amd64", false, true}, {"arm64", false, false}, {"arm64", true, true}, {"amd64", true, true}} {
		t.Run(fmt.Sprintf("%s/native=%t", mode.arch, mode.native), func(t *testing.T) {
			dir := t.TempDir()
			log := filepath.Join(dir, "commands")
			helper := filepath.Join(dir, "cache.sh")
			if err := os.WriteFile(helper, []byte("dante_vm_cache_pull() { printf '%s\\n' \"$*\" >>\"$TEST_LOG\"; }\n"), 0600); err != nil {
				t.Fatal(err)
			}
			labels, err := BMCExpectedLabels(DefaultBMCSourceRevision)
			if err != nil {
				t.Fatal(err)
			}
			docker := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = image ]; then printf '%%s %%s\\n' %s %s; fi\n", shellQuote(DefaultBMCSourceRevision), shellQuote(labels["io.dante.bmc.runtime-patch.sha256"]))
			if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(docker), 0755); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("sh", "assets/nico-local/build-bmc-mock.sh", filepath.Join(dir, "absent-source"))
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "TEST_LOG="+log, "DANTE_NICO_IMAGE_CACHE_SCRIPT="+helper, "NICO_BMC_PLATFORM=linux/"+mode.arch, fmt.Sprintf("NICO_SUPPORT_IMAGES_ONLY=%t", mode.native))
			out, err := cmd.CombinedOutput()
			if (err == nil) != mode.cache {
				t.Fatalf("status %v expected cache=%t: %s", err, mode.cache, out)
			}
			raw, readErr := os.ReadFile(log)
			if mode.cache {
				if readErr != nil || !strings.Contains(string(raw), "linux/"+mode.arch) {
					t.Fatalf("wrong cached platform %s: %v", raw, readErr)
				}
			} else if readErr == nil {
				t.Fatal("legacy ARM build attempted default AMD cache")
			}
		})
	}
}
