// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

const testedBFBKernel = "6.8.0-1064-nvidia-64k"

func TestBFBKernelCacheIdentityAndScope(t *testing.T) {
	req := BuildImagesRequest{Target: "images-all", Registry: "localhost:5000/build", Tag: "source", ImageRegistry: cachetypes.Config{Repository: "nvcr.io/org/team"}}
	baseline, err := ImageInventory(req)
	if err != nil {
		t.Fatal(err)
	}
	for _, kernel := range []string{testedBFBKernel, "6.8.0-1063-nvidia-64k"} {
		req.BFBKernelVersion = kernel
		images, err := ImageInventory(req)
		if err != nil {
			t.Fatal(err)
		}
		if len(images) != len(baseline) {
			t.Fatal("kernel override changed the image inventory")
		}
		for index, image := range images {
			if image.Key == "boot-artifacts-aarch64" {
				if image.Reference != "nvcr.io/org/team/boot-artifacts-aarch64:source-kernel-"+kernel || image.InputDerived || localImageReference(req, image) != "localhost:5000/build/boot-artifacts-aarch64:source" {
					t.Fatalf("kernel cache identity/local staging contract: %+v", image)
				}
			} else if image != baseline[index] {
				t.Fatalf("kernel override changed unrelated image: %+v", image)
			}
		}
	}
	for _, override := range []cachetypes.Config{
		{Repository: "nvcr.io/org/team", Tag: "chosen"},
		{Repository: "nvcr.io/org/team", Images: map[string]cachetypes.Reference{"boot-artifacts-aarch64": {Tag: "chosen"}}},
	} {
		req.ImageRegistry = override
		images, err := ImageInventory(req)
		if err != nil {
			t.Fatal(err)
		}
		for _, image := range images {
			if image.Key == "boot-artifacts-aarch64" && !strings.HasSuffix(image.Reference, ":chosen") {
				t.Fatal("explicit user tag override lost precedence")
			}
		}
	}
	for _, invalid := range []BuildImagesRequest{
		{Target: "images", BFBKernelVersion: testedBFBKernel},
		{Target: "images-arm64", BFBKernelVersion: testedBFBKernel},
		{Target: "images-all", DPFEnabled: true, BFBKernelVersion: testedBFBKernel},
		{Target: "images-all", BFBKernelVersion: "6.8.0-1064-nvidia-64k; true"},
		{Target: "images-all", BFBKernelVersion: "6.8.0-1064-generic"},
	} {
		if _, err := ImageInventory(invalid); err == nil {
			t.Fatalf("invalid kernel selection accepted: %+v", invalid)
		}
		if _, err := NewLocalClient().BuildImages(invalid); err == nil || !strings.Contains(err.Error(), "bfb_kernel_version") {
			t.Fatalf("invalid kernel selection did not fail before execution: %v", err)
		}
	}
}

func TestBFBKernelOverlayPreservesTrackedRecipes(t *testing.T) {
	for _, scenario := range []string{"valid", "changed source", "staged source", "different architecture", "different kernel", "duplicate meta", "extra kernel", "symlink", "symlink output"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			outputGuardGit(t, root, "init", "-q")
			writeTestFile(t, filepath.Join(root, ".gitignore"), "target/\n", 0644)
			originals := map[string]string{}
			for _, pair := range []struct{ profile, output string }{{"scout-oss-aarch64", "scout"}, {"scout-loader-aarch64", "loader"}} {
				relative := "pxe/mkosi.profiles/" + pair.profile + "/mkosi.conf"
				text := "[Output]\nOutput=" + pair.output + "\n[Distribution]\nDistribution=ubuntu\nRelease=noble\nArchitecture=arm64\n[Content]\nPackages=\n    curl\n    linux-nvidia-64k-hwe-24.04\n    systemd\nRootPassword=fixture\n"
				if pair.output == "loader" {
					switch scenario {
					case "different architecture":
						text = strings.ReplaceAll(text, "Architecture=arm64", "Architecture=x86-64")
					case "different kernel":
						text = strings.ReplaceAll(text, "linux-nvidia-64k-hwe-24.04", "linux-image-virtual")
					case "duplicate meta":
						text = strings.ReplaceAll(text, "    linux-nvidia-64k-hwe-24.04", "    linux-nvidia-64k-hwe-24.04\n    linux-nvidia-64k-hwe-24.04")
					case "extra kernel":
						text = strings.ReplaceAll(text, "    systemd", "    linux-image-virtual\n    systemd")
					}
				}
				if err := os.MkdirAll(filepath.Dir(filepath.Join(root, relative)), 0755); err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, filepath.Join(root, relative), text, 0644)
				originals[relative] = text
			}
			outputGuardGit(t, root, "add", ".")
			outputGuardGit(t, root, "commit", "-qm", "pinned ARM profiles")
			loader := filepath.Join(root, "pxe/mkosi.profiles/scout-loader-aarch64/mkosi.conf")
			switch scenario {
			case "changed source", "staged source":
				writeTestFile(t, loader, originals["pxe/mkosi.profiles/scout-loader-aarch64/mkosi.conf"]+"# user edit\n", 0644)
				if scenario == "staged source" {
					outputGuardGit(t, root, "add", loader)
				}
			case "symlink":
				outside := filepath.Join(t.TempDir(), "loader")
				writeTestFile(t, outside, originals["pxe/mkosi.profiles/scout-loader-aarch64/mkosi.conf"], 0644)
				if err := os.Remove(loader); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, loader); err != nil {
					t.Fatal(err)
				}
			case "symlink output":
				if err := os.Symlink(t.TempDir(), filepath.Join(root, "target")); err != nil {
					t.Fatal(err)
				}
			}
			before := outputGuardGit(t, root, "status", "--porcelain")
			cmd := exec.Command("python3", "assets/pxe/bfb-kernel-overlay.py", root, testedBFBKernel)
			out, err := cmd.CombinedOutput()
			if scenario != "valid" {
				if err == nil || !strings.Contains(string(out), "BFB kernel override rejected") {
					t.Fatalf("unknown/modified recipe accepted: %v %s", err, out)
				}
				if _, err := os.Stat(filepath.Join(root, "target/dante-pxe/bfb-kernel-overlay", testedBFBKernel)); !os.IsNotExist(err) {
					t.Fatalf("invalid recipe generated a partial overlay: %v", err)
				}
			} else {
				if err != nil {
					t.Fatalf("overlay: %v %s", err, out)
				}
				directory := strings.TrimSpace(string(out))
				for relative, original := range originals {
					profile := filepath.Base(filepath.Dir(relative))
					got, err := os.ReadFile(filepath.Join(directory, profile+".mkosi.conf"))
					want := strings.Replace(original, "    linux-nvidia-64k-hwe-24.04\n", "    linux-image-"+testedBFBKernel+"\n    linux-headers-"+testedBFBKernel+"\n", 1)
					if err != nil || string(got) != want {
						t.Fatalf("unexpected recipe transformation: %v\n%s", err, got)
					}
					unchanged, _ := os.ReadFile(filepath.Join(root, relative))
					if string(unchanged) != original {
						t.Fatal("tracked source recipe changed")
					}
				}
				var metadata struct {
					KernelVersion  string                       `json:"kernel_version"`
					SourceRevision string                       `json:"source_revision"`
					Profiles       map[string]map[string]string `json:"profiles"`
				}
				data, err := os.ReadFile(filepath.Join(directory, "metadata.json"))
				if err != nil || json.Unmarshal(data, &metadata) != nil || metadata.KernelVersion != testedBFBKernel || metadata.SourceRevision != strings.TrimSpace(outputGuardGit(t, root, "rev-parse", "HEAD")) || len(metadata.Profiles) != 2 {
					t.Fatalf("kernel overlay provenance missing: %v %+v", err, metadata)
				}
			}
			if after := outputGuardGit(t, root, "status", "--porcelain"); before != after {
				t.Fatal("kernel override changed tracked source or its index")
			}
		})
	}
}

func TestBFBCargoKernelMountsOnlyPhysicalARMProfiles(t *testing.T) {
	for _, task := range []string{"build-boot-artifacts-bfb-sa", "build-boot-artifacts-x86-host-sa"} {
		dir := t.TempDir()
		configs := t.TempDir()
		for _, profile := range []string{"scout-oss-aarch64", "scout-loader-aarch64"} {
			writeTestFile(t, filepath.Join(configs, profile+".mkosi.conf"), "validated config\n", 0444)
		}
		writeTestFile(t, filepath.Join(dir, "docker"), "#!/bin/sh\nprintf '%s\\n' \"$@\"\n", 0755)
		cmd := exec.Command("sh", "assets/pxe/cargo-wrapper.sh", "make", "--cwd", "pxe", "--env", "SA_ENABLEMENT=1", task)
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "DOCKER_CONFIG="+t.TempDir(), "VERSION=v1.2.3", "DANTE_NICO_PXE_SOURCE="+dir, "DANTE_NICO_PXE_BUILDER=registry/pxe:tag", "DANTE_NICO_BFB_BUILDER=registry/bfb:tag", "DANTE_NICO_BFB_PLATFORM=linux/arm64", "DANTE_NICO_BFB_KERNEL_CONFIG_DIR="+configs)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("wrapper: %v %s", err, out)
		}
		if task == "build-boot-artifacts-bfb-sa" {
			for _, profile := range []string{"scout-oss-aarch64", "scout-loader-aarch64"} {
				want := filepath.Join(configs, profile+".mkosi.conf") + ":" + filepath.Join(dir, "pxe/mkosi.profiles", profile, "mkosi.conf") + ":ro"
				if !strings.Contains(string(out), want) {
					t.Fatalf("readonly physical ARM profile mount missing: %s", out)
				}
			}
		} else if strings.Contains(string(out), configs) {
			t.Fatal("physical ARM kernel override leaked into x86 PXE build")
		}
	}
}
