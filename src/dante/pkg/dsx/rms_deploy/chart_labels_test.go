// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_deploy

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestChartLabelNormalizationPreservesOrdinaryManifest(t *testing.T) {
	original := lifecycleKustomization("rack-manager")
	got, changed, err := chartLabelKustomization([]byte(validManifest), original)
	if err != nil || changed || !bytes.Equal(got, original) {
		t.Fatalf("ordinary chart overlay changed: changed=%v err=%v", changed, err)
	}
}

func TestChartLabelNormalizationRejectsUnrepairableValue(t *testing.T) {
	raw := strings.Replace(validManifest, "  namespace: rack-manager", "  namespace: rack-manager\n  labels:\n    helm.sh/chart: 'invalid value+source'", 1)
	if _, _, err := chartLabelKustomization([]byte(raw), lifecycleKustomization("rack-manager")); err == nil {
		t.Fatal("invalid chart label accepted")
	}
}

func TestSourceChartLabelPostRendererWithKustomize(t *testing.T) {
	if _, err := exec.LookPath("kubectl"); err != nil {
		t.Skip("kubectl is required for the real Kustomize integration test")
	}
	label := "rack-manager-1.0.1+source.5de19b402f3e5326"
	raw := strings.ReplaceAll(validManifest, "  namespace: rack-manager", "  namespace: rack-manager\n  labels:\n    helm.sh/chart: "+label+"\n  annotations:\n    original-version: 1.0.1+source.5de19b402f3e5326")
	raw = strings.Replace(raw, "  template:\n    spec:", "  selector:\n    matchLabels:\n      app: rms-api-server\n  template:\n    metadata:\n      labels:\n        app: rms-api-server\n        helm.sh/chart: "+label+"\n    spec:", 1)
	overlay, changed, err := chartLabelKustomization([]byte(raw), lifecycleKustomization("rack-manager"))
	if err != nil || !changed {
		t.Fatalf("source chart not normalized: %v", err)
	}
	dir := t.TempDir()
	for name, contents := range map[string][]byte{"resources.yaml": []byte(raw), "kustomization.yaml": overlay} {
		if err := os.WriteFile(filepath.Join(dir, name), contents, 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "kubectl", "kustomize", dir).CombinedOutput()
	if err != nil {
		t.Fatalf("Kustomize post-rendering failed: %v: %s", err, output)
	}
	if strings.Count(string(output), "helm.sh/chart: "+strings.ReplaceAll(label, "+", "_")) != 4 {
		t.Fatalf("expected three resource labels and one Pod label: %s", output)
	}
	if strings.Count(string(output), "original-version: 1.0.1+source.5de19b402f3e5326") != 3 || !strings.Contains(string(output), "matchLabels:\n      app: rms-api-server") {
		t.Fatalf("annotations or selectors changed: %s", output)
	}
	if err := validateManifest(output, labRequest()); err != nil {
		t.Fatal(err)
	}
	if err := validateLifecycle(output); err != nil {
		t.Fatal(err)
	}
	if _, pending, err := chartLabelKustomization(output, overlay); err != nil || pending {
		t.Fatalf("normalization did not converge: changed=%v err=%v", pending, err)
	}
}
