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
	"gotest.tools/v3/assert"
)

func goldenArtifactFixture() valuetypes.GoldenArtifactSource {
	return valuetypes.GoldenArtifactSource{Repository: "nvcr.io/org/team", Key: strings.Repeat("a", 64), SHA256: strings.Repeat("b", 64), HTTPOrigin: "http://192.0.2.10:8080"}
}

func TestGoldenArtifactDryRunRecordsWithoutRegistryOrClusterIO(t *testing.T) {
	invocations, actions := hostQEMUTestExecution(t, "dry-run")
	result, err := RestoreGoldenArtifact(nico.NewClient(""), goldenArtifactFixture(), "")
	assert.NilError(t, err)
	assert.Equal(t, result.Source, "http://192.0.2.10:8080/public/blobs/internal/vmaas-images/"+strings.Repeat("b", 64)+"/disk.qcow2")
	assert.Equal(t, result.Reference, "nvcr.io/org/team/vmctl-golden-image:inputs-"+strings.Repeat("a", 64))
	assert.Assert(t, !result.Staged)
	_, err = os.Stat(invocations)
	assert.Assert(t, os.IsNotExist(err))
	recorded, err := os.ReadFile(actions)
	assert.NilError(t, err)
	assert.Equal(t, strings.Count(string(recorded), "\n"), 1)
}

func TestGoldenArtifactRejectsUnpinnedOrUnsafeSelectionsBeforeIO(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*valuetypes.GoldenArtifactSource)
	}{
		{"missing key", func(c *valuetypes.GoldenArtifactSource) { c.Key = "" }},
		{"missing checksum", func(c *valuetypes.GoldenArtifactSource) { c.SHA256 = "" }},
		{"mutable key", func(c *valuetypes.GoldenArtifactSource) { c.Key = "latest" }},
		{"URL credentials", func(c *valuetypes.GoldenArtifactSource) { c.HTTPOrigin = "http://user:password@example.com" }},
		{"URL path", func(c *valuetypes.GoldenArtifactSource) { c.HTTPOrigin = "http://example.com/custom" }},
		{"repository scheme", func(c *valuetypes.GoldenArtifactSource) { c.Repository = "https://nvcr.io/org/team" }},
		{"absolute file", func(c *valuetypes.GoldenArtifactSource) { c.File = "/etc/passwd" }},
		{"escaping file", func(c *valuetypes.GoldenArtifactSource) { c.File = "../disk.qcow2" }},
		{"relative credentials", func(c *valuetypes.GoldenArtifactSource) { c.RegistryConfigFile = "config.json" }},
		{"invalid kind", func(c *valuetypes.GoldenArtifactSource) { c.Kind = "../image" }},
		{"invalid deployment", func(c *valuetypes.GoldenArtifactSource) { c.PXEDeployment = "--all" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			invocations, actions := hostQEMUTestExecution(t, "dry-run")
			c := goldenArtifactFixture()
			test.change(&c)
			_, err := RestoreGoldenArtifact(nico.NewClient(""), c, "")
			assert.Assert(t, err != nil)
			for _, path := range []string{invocations, actions} {
				_, err = os.Stat(path)
				assert.Assert(t, os.IsNotExist(err))
			}
		})
	}
}

func TestGoldenArtifactStandardRequiresVerifiedCompletion(t *testing.T) {
	hostQEMUTestExecution(t, "standard")
	_, err := RestoreGoldenArtifact(nico.NewClient(""), goldenArtifactFixture(), "")
	assert.ErrorContains(t, err, "did not report the verified source identity")
}

func TestGoldenArtifactHelperBehavior(t *testing.T) {
	command := exec.Command("python3", "assets/test_golden_artifact.py")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("golden artifact helper: %v\n%s", err, output)
	}
}

func TestGoldenArtifactSelectionRejectsPartialIdentity(t *testing.T) {
	defaults := valuetypes.GoldenArtifactSource{Kind: "golden-image", File: "disk.qcow2", VMBinary: "vm", PXENamespace: "nico-system", PXEDeployment: "nico-pxe", PXEContainer: "nico-pxe", TimeoutSeconds: 1800}
	assert.Assert(t, !defaults.Selected(), "initialized defaults must retain HTTP mode")
	assert.Assert(t, !(valuetypes.GoldenArtifactSource{}).Selected())
	for _, source := range []valuetypes.GoldenArtifactSource{
		{Repository: "nvcr.io/org/team"}, {SHA256: strings.Repeat("a", 64)}, {HTTPOrigin: "http://192.0.2.1:8080"}, {File: "nested/disk.qcow2"},
	} {
		assert.Assert(t, source.Selected())
		_, err := normalizeGoldenArtifact(source)
		assert.ErrorContains(t, err, "requires an exact key")
	}
}

func TestGoldenImageSourceGuardRejectsDifferentOrUnknownExistingImage(t *testing.T) {
	directory := t.TempDir()
	assert.NilError(t, os.WriteFile(filepath.Join(directory, "microk8s"), []byte("#!/bin/sh\nprintf '192.0.2.3\\n'\n"), 0o755))
	assert.NilError(t, os.WriteFile(filepath.Join(directory, "curl"), []byte("#!/bin/sh\nprintf '%s' \"$TEST_RESPONSE\"\n"), 0o755))
	for _, test := range []struct {
		name, response, allowMissing string
		wantError                    bool
	}{
		{"matching", `{"source":"http://pxe/disk.qcow2"}` + "\n200", "false", false},
		{"different", `{"source":"https://upstream/old.img"}` + "\n200", "true", true},
		{"source missing", `{"status":"ready"}` + "\n200", "false", true},
		{"absent before import", "{}\n404", "true", false},
		{"absent after import", "{}\n404", "false", true},
		{"authorization failure", "{}\n403", "true", true},
		{"invalid response", "not JSON\n200", "false", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			command := exec.Command("bash", "-c", goldenImageSourceScript)
			command.Env = append(os.Environ(), "PATH="+directory+string(os.PathListSeparator)+os.Getenv("PATH"), "TEST_RESPONSE="+test.response,
				"DANTE_DH_NAMESPACE=test", "DANTE_IMAGE_NAME=ubuntu-24", "DANTE_IMAGE_SOURCE=http://pxe/disk.qcow2", "DANTE_IMAGE_ALLOW_MISSING="+test.allowMissing)
			output, err := command.CombinedOutput()
			if test.wantError {
				assert.Assert(t, err != nil, string(output))
			} else {
				assert.NilError(t, err, string(output))
			}
		})
	}
}
