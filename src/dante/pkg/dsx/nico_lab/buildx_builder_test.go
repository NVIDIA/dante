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
	commandLog := runBuildxReconcileScript(t, true,
		`builder_config_args=(--buildkitd-config "/tmp/current-buildkitd.toml")`)
	assert.DeepEqual(t, commandLog, []string{
		"buildx inspect dante-mat",
		"buildx rm --force --keep-state dante-mat",
		"buildx create --name dante-mat --driver docker-container --driver-opt network=host --buildkitd-config /tmp/current-buildkitd.toml",
		"buildx inspect --bootstrap dante-mat",
	})
}

func TestReconcileBuildxBuilderDropsStaleConfigForSecureRegistry(t *testing.T) {
	commandLog := runBuildxReconcileScript(t, true, "builder_config_args=()")
	assert.DeepEqual(t, commandLog, []string{
		"buildx inspect dante-mat",
		"buildx rm --force --keep-state dante-mat",
		"buildx create --name dante-mat --driver docker-container --driver-opt network=host",
		"buildx inspect --bootstrap dante-mat",
	})
}

func TestReconcileBuildxBuilderCreatesAbsentBuilder(t *testing.T) {
	commandLog := runBuildxReconcileScript(t, false, "builder_config_args=()")
	assert.DeepEqual(t, commandLog, []string{
		"buildx inspect dante-mat",
		"buildx create --name dante-mat --driver docker-container --driver-opt network=host",
		"buildx inspect --bootstrap dante-mat",
	})
}

func runBuildxReconcileScript(t *testing.T, builderExists bool, configArgs string) []string {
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

	script := "set -euo pipefail\nbuilder_name=dante-mat\n" + configArgs + "\n" + reconcileBuildxBuilderScript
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
