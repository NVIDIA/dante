// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	runtimeimagetypes "github.com/nvidia/dante/src/dante/pkg/dsx/runtimeimages/types"
)

func TestRuntimeImagesPreserveCallerUmaskAndRemovePrivateWork(t *testing.T) {
	directory := t.TempDir()
	c := Client{}.WithRuntimeImages(runtimeimagetypes.Config{Architecture: "arm64", PullSecretName: "runtime-pull", Images: map[string]string{"busybox:latest": "nvcr.io/org/team/busybox:pinned"}})
	script, err := c.wrapRuntimeImages("printf '%s' \"$DANTE_RUNTIME_IMAGE_WORK\" > work-path\nprintf payload > caller-output\n")
	if err != nil {
		t.Fatal(err)
	}
	// These tools are only discovered; this fixture never invokes them.
	command := exec.Command("bash", "-c", "umask 022\nhelm() { :; }; kubectl() { :; };\n"+script)
	command.Dir = directory
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("runtime wrapper: %v\n%s", err, output)
	}
	info, err := os.Stat(filepath.Join(directory, "caller-output"))
	if err != nil || info.Mode().Perm() != 0644 {
		t.Fatalf("caller umask changed: %v %v", info, err)
	}
	work, err := os.ReadFile(filepath.Join(directory, "work-path"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(string(work)); !os.IsNotExist(err) {
		t.Fatalf("temporary runtime helper directory was not removed: %v", err)
	}
}

func TestRuntimeImagesDisabledPreservesScript(t *testing.T) {
	const script = "printf original"
	actual, err := (Client{}).wrapRuntimeImages(script)
	if err != nil || actual != script {
		t.Fatalf("unconfigured script changed: %q %v", actual, err)
	}
}

func TestRuntimeImagesWrapOnceAndValidate(t *testing.T) {
	c := Client{}.WithRuntimeImages(runtimeimagetypes.Config{Architecture: "arm64", PullSecretName: "runtime-pull", Images: map[string]string{"busybox:latest": "nvcr.io/org/team/busybox:pinned"}})
	actual, err := c.wrapRuntimeImages("echo selected")
	if err != nil {
		t.Fatal(err)
	}
	again, err := c.wrapRuntimeImages(actual)
	if err != nil || again != actual || !strings.Contains(actual, "DANTE_RUNTIME_REAL_KUBECTL") {
		t.Fatal("runtime wrapper is not idempotent")
	}
	c.runtimeImages.Architecture = ""
	if _, err := c.wrapRuntimeImages("echo selected"); err == nil {
		t.Fatal("missing target architecture accepted")
	}
}

func TestRuntimeImageTransformer(t *testing.T) {
	command := exec.Command("python3", "-m", "unittest", "discover", "-s", "assets", "-p", "test_runtime_images.py")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("runtime image regression tests: %v\n%s", err, output)
	}
}
