// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	stdexec "os/exec"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestPostgreSQLReadinessDefaults(t *testing.T) {
	req, err := normalizePostgreSQLReadinessRequest(PostgreSQLReadinessRequest{})
	assert.NilError(t, err)
	assert.Equal(t, req.Namespace, "postgres")
	assert.Equal(t, req.ClusterName, "nico-pg-cluster")
	assert.Equal(t, req.ServiceName, "nico-pg-cluster")
	assert.Equal(t, req.Database, "nico_system_nico")
	assert.Equal(t, req.Container, "postgres")
	assert.Equal(t, req.TimeoutSeconds, 300)
	assert.Equal(t, req.PollIntervalSeconds, 5)
}

func TestPostgreSQLReadinessScriptGatesServiceRoutedWritablePrimary(t *testing.T) {
	req, err := normalizePostgreSQLReadinessRequest(PostgreSQLReadinessRequest{})
	assert.NilError(t, err)
	script := buildPostgreSQLReadinessScript(req)

	for _, required := range []string{
		"application=spilo,cluster-name=nico-pg-cluster,spilo-role=master",
		"kubectl get endpoints 'nico-pg-cluster'",
		"pg_is_in_recovery()",
		"transaction_read_only",
		"default_transaction_read_only",
		"nico_system_nico",
		"for attempt in $(seq 1 60)",
		"sleep 5",
	} {
		assert.Assert(t, strings.Contains(script, required), "missing readiness condition %q", required)
	}
	command := stdexec.Command("bash", "-n")
	command.Stdin = strings.NewReader(script)
	output, err := command.CombinedOutput()
	assert.NilError(t, err, string(output))
}

func TestWaitForPostgreSQLWritableDryRun(t *testing.T) {
	previousMode := exec.DefaultExecMode
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = previousMode })

	err := NewRemoteClient(nil, "/tmp/kubeconfig").WaitForPostgreSQLWritable(PostgreSQLReadinessRequest{})
	assert.NilError(t, err)
}

func TestPostgreSQLReadinessRejectsUnsafeNames(t *testing.T) {
	_, err := normalizePostgreSQLReadinessRequest(PostgreSQLReadinessRequest{ServiceName: "nico; false"})
	assert.ErrorContains(t, err, "service_name")

	_, err = normalizePostgreSQLReadinessRequest(PostgreSQLReadinessRequest{Database: "nico' OR 1=1"})
	assert.ErrorContains(t, err, "database")
}
