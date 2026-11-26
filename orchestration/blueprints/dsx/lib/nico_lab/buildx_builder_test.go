// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestReconcileBuildxBuilderRecreatesExistingBuilderWithCurrentConfig(t *testing.T) {
	commandLog := runBuildxReconcileScript(t, true, "/tmp/current-buildkitd.toml")
	assert.DeepEqual(t, commandLog, []string{
		"buildx inspect dante-mat",
		"buildx rm --force --keep-state dante-mat",
		"buildx create --name dante-mat --driver docker-container --driver-opt network=host --buildkitd-config /tmp/current-buildkitd.toml",
		"buildx inspect --bootstrap dante-mat",
	})
}

func TestReconcileBuildxBuilderDropsStaleConfigForSecureRegistry(t *testing.T) {
	commandLog := runBuildxReconcileScript(t, true, "")
	assert.DeepEqual(t, commandLog, []string{
		"buildx inspect dante-mat",
		"buildx rm --force --keep-state dante-mat",
		"buildx create --name dante-mat --driver docker-container --driver-opt network=host",
		"buildx inspect --bootstrap dante-mat",
	})
}

func TestReconcileBuildxBuilderCreatesAbsentBuilder(t *testing.T) {
	commandLog := runBuildxReconcileScript(t, false, "")
	assert.DeepEqual(t, commandLog, []string{
		"buildx inspect dante-mat",
		"buildx create --name dante-mat --driver docker-container --driver-opt network=host",
		"buildx inspect --bootstrap dante-mat",
	})
}

func TestReuseBuildxBuilderDoesNotMutateExistingNodes(t *testing.T) {
	for _, available := range []bool{true, false} {
		t.Run(strconv.FormatBool(available), func(t *testing.T) {
			dir := t.TempDir()
			logPath := filepath.Join(dir, "docker.log")
			assert.NilError(t, os.WriteFile(filepath.Join(dir, "docker"), []byte(`#!/usr/bin/env bash
printf '%s\n' "$*" >>"${DANTE_DOCKER_LOG}"
test "$*" = 'buildx inspect --bootstrap dante-mat' || exit 90
test "${DANTE_BUILDER_EXISTS}" = true
`), 0o755))
			cmd := exec.Command("bash", "-c", "set -euo pipefail\nbuilder_name=dante-mat\n"+buildxBuilderSetupScript(true))
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "DANTE_DOCKER_LOG="+logPath,
				"DANTE_BUILDER_EXISTS="+strconv.FormatBool(available))
			output, err := cmd.CombinedOutput()
			if available {
				assert.NilError(t, err, string(output))
			} else {
				assert.Assert(t, err != nil)
				assert.Assert(t, strings.Contains(string(output), "configured existing NICo Buildx builder is unavailable"))
			}
			log, err := os.ReadFile(logPath)
			assert.NilError(t, err)
			assert.Equal(t, string(log), "buildx inspect --bootstrap dante-mat\n")
		})
	}
}

func runBuildxReconcileScript(t *testing.T, builderExists bool, builderConfig string) []string {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "docker.log")
	fakeDocker := filepath.Join(dir, "docker")
	err := os.WriteFile(fakeDocker, []byte(`#!/usr/bin/env bash
printf '%s\n' "$*" >>"${DANTE_DOCKER_LOG}"
if [ "$1" = buildx ] && [ "$2" = inspect ] && [ "$3" = dante-mat ] && [ "$#" -eq 3 ] && [ "${DANTE_BUILDER_EXISTS}" != true ]; then
  exit 1
fi
`), 0o755)
	assert.NilError(t, err)

	script := "set -euo pipefail\nbuilder_name=dante-mat\nbuilder_config=" + shellQuote(builderConfig) +
		"\n" + reconcileBuildxBuilderScript
	cmd := exec.Command("bash", "-c", script)
	cmd.Env = append(os.Environ(),
		"PATH="+dir+":"+os.Getenv("PATH"),
		"DANTE_DOCKER_LOG="+logPath,
		"DANTE_BUILDER_EXISTS="+strconv.FormatBool(builderExists),
	)
	output, err := cmd.CombinedOutput()
	assert.NilError(t, err, string(output))

	log, err := os.ReadFile(logPath)
	assert.NilError(t, err)
	return strings.Split(strings.TrimSpace(string(log)), "\n")
}
