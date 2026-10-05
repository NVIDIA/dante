// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	valuetypes "github.com/nvidia/dante/src/dante/pkg/dsx/vmaas/types"
)

func TestReleaseValuesFilesAreLiteralAndAppliedAfterDefaults(t *testing.T) {
	directory := t.TempDir()
	userValues := filepath.Join(directory, "mirror $(touch unexpected).yaml")
	if err := os.WriteFile(userValues, []byte("image: nvcr.io/org/team/mirror:pinned\n"), 0600); err != nil {
		t.Fatal(err)
	}
	capture := filepath.Join(directory, "helm-args")
	helm := `#!/bin/bash
if [[ $1 == status ]]; then
 printf '{"info":{"status":"deployed"}}\n'
else
 printf '%s\0' "$@" > "$CAPTURE"
fi
`
	if err := os.WriteFile(filepath.Join(directory, "helm"), []byte(helm), 0700); err != nil {
		t.Fatal(err)
	}
	script, env := releaseScript(release{name: "reflector", namespace: "reflector", chartRef: "repo/reflector", version: "1", values: []string{"image: original:1\n"}, valuesFiles: []string{userValues}})
	command := exec.Command("bash", "-e", "-c", script)
	command.Dir = directory
	command.Env = append(os.Environ(), "PATH="+directory+":"+os.Getenv("PATH"), "CAPTURE="+capture, "TMPDIR="+directory)
	for key, value := range env {
		command.Env = append(command.Env, key+"="+value)
	}
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("rendered release: %v\n%s", err, output)
	}
	data, err := os.ReadFile(capture)
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Split(strings.TrimSuffix(string(data), "\x00"), "\x00")
	var values []string
	for index, arg := range args {
		if arg == "-f" {
			values = append(values, args[index+1])
		}
	}
	if len(values) != 2 || values[1] != userValues {
		t.Fatalf("values order/literal path changed: %q", values)
	}
	if content, err := os.ReadFile(values[0]); err != nil || string(content) != "image: original:1\n" {
		t.Fatalf("bundled values lost: %q %v", content, err)
	}
	if _, err := os.Stat(filepath.Join(directory, "unexpected")); !os.IsNotExist(err) {
		t.Fatal("values path was interpreted as shell code")
	}
	if args[len(args)-3] != "--wait" {
		t.Fatalf("release readiness changed: %q", args)
	}
}

func TestFRRBootstrapGuardFollowsFinalUserValues(t *testing.T) {
	script, env := releaseScript(release{name: "frr-k8s", namespace: "frr", chartRef: "repo/frr-k8s", values: []string{"image: original\n"}, valuesFiles: []string{"/opt/mirrors/frr.yaml"}, finalValues: []string{"defaultFrrConfig:\n  create: false\n"}})
	start := strings.Index(script, "HELM_STATUS=0")
	command := script[start:]
	user := strings.Index(command, "'/opt/mirrors/frr.yaml'")
	guard := strings.Index(command, "${DANTE_VMAAS_VALUES_FRR_K8S_1_file}")
	if user < 0 || guard <= user || env["DANTE_VMAAS_VALUES_FRR_K8S_1"] != "defaultFrrConfig:\n  create: false\n" {
		t.Fatalf("FRR bootstrap guard no longer wins: %s", command)
	}
}

func TestReleaseOverridesRejectUnknownNamesAndUnsafePathsBeforeClientUse(t *testing.T) {
	for _, files := range [][]string{{"relative.yaml"}, {"/opt/../elsewhere.yaml"}, {"/opt/new\nline.yaml"}} {
		if err := DeployKamaji(nico.NewClient(""), KamajiRequest{ValuesFiles: files}); err == nil {
			t.Fatalf("invalid path accepted: %q", files)
		}
	}
	bad := map[string]valuetypes.ReleaseValues{"typo": {ValuesFiles: []string{"/opt/mirrors.yaml"}}}
	if _, err := InstallTenantSDN(nico.NewClient(""), TenantSDNRequest{Releases: bad}); err == nil {
		t.Fatal("unknown SDN release accepted")
	}
	if err := InstallTenantVirtualization(nico.NewClient(""), TenantVirtualizationRequest{Releases: bad}); err == nil {
		t.Fatal("unknown virtualization release accepted")
	}
	if err := validateReleaseOverrides(map[string]valuetypes.ReleaseValues{"reflector": {ValuesFiles: []string{"/opt/mirrors.yaml"}}}, "reflector"); err != nil {
		t.Fatal(err)
	}
}
