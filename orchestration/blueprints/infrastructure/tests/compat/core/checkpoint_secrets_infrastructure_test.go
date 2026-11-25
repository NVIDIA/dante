// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"bytes"
	"github.com/nvidia/dante/src/dante/tasks"
	deploy_k8s "github.com/nvidia/dante/src/dante/tasks/deploy_k8s/types"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckpointWriteKeepsCredentialsOutsideEvidenceAndResumes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "reports", "run")
	s := workflowCursorState{enabled: true, cursor: workflowCursor{ReportDir: dir, Workflow: "synthetic-workflow", WorkflowHash: "synthetic-hash"}}
	r := tasks.WorkflowResults{DeployK8s: &deploy_k8s.Result{ClusterName: "public-cluster"}}
	r.DeployK8s.AKS.ClientSecret = "synthetic-resume-credential-sentinel"
	if err := s.writeCheckpoint(1, r); err != nil {
		t.Fatal(err)
	}
	path := workflowCheckpointPath(dir, 1)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("synthetic-resume-credential-sentinel")) {
		t.Fatal("credential persisted in report checkpoint")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("checkpoint file mode")
	}
	checkpoint, err := readWorkflowCheckpoint(dir, 1)
	if err != nil {
		t.Fatal(err)
	}
	if checkpoint.Results.DeployK8s.AKS.ClientSecret != r.DeployK8s.AKS.ClientSecret {
		t.Fatal("resume lost credential")
	}
	if r.DeployK8s.AKS.ClientSecret != "synthetic-resume-credential-sentinel" {
		t.Fatal("live state mutated")
	}
}
