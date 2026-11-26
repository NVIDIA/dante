// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvke

import (
	"slices"
	"strings"
	"testing"
)

// Regression tests for the faults the first end-to-end run on a simulated site found. Each names the fault.

// The data volume was mounted after the Kubernetes packages were installed, so containerd's directory already
// had content and stayed on the root disk.
func TestRegressionDataVolumeIsMountedBeforeThePackages(t *testing.T) {
	mount := strings.Index(provisionScript, `mount "$mount_root"`)
	install := strings.Index(provisionScript, `apt-get install -y -q "$p"`)
	if mount < 0 || install < 0 || mount > install {
		t.Fatalf("the data volume is mounted at %d, the packages are installed at %d", mount, install)
	}
}

// deploy-dsx-site's outputs are root-only (umask 077): reading nvke.json as the SSH user failed.
func TestRegressionArtifactsAreReadThroughSudo(t *testing.T) {
	if !strings.Contains(provisionScript, `sudo -n cat "$ARTIFACTS_DIR/nvke.json"`) || strings.Contains(provisionScript, `< "$ARTIFACTS_DIR/nvke.json"`) {
		t.Fatal("nvke.json is not read through sudo")
	}
}

// A RETURN trap that removed the staging tree also fired when the script returned from the start phase, after the
// bootstrap had started, with the tree variable out of scope ("unbound variable").
func TestRegressionStagingTreeIsCleanedWithoutATrap(t *testing.T) {
	if strings.Contains(provisionScript, "RETURN") {
		t.Fatal("the script uses a RETURN trap")
	}
	if !strings.Contains(provisionScript, `rm -rf "$tree"`) {
		t.Fatal("stage_tools does not remove its staging tree")
	}
}

// The NVKE node image carries the Kubernetes packages only in its local repository, and the SPIRE agent needs
// its server address and trust bundle before the bootstrap.
func TestRegressionPrepareInstallsKubernetesAndConfiguresSpire(t *testing.T) {
	for _, want := range []string{"nvke-kubeadm-distro-$K8S_VERSION", "nvke-cni-ovn-charts-$CNI_VERSION", "/etc/nke/spire.env", "/etc/nke/trust-bundle.pem"} {
		if !strings.Contains(provisionScript, want) {
			t.Fatalf("prepare lacks %q", want)
		}
	}
}

// nvkectl runs helm and kubectl during the bootstrap; without them on PATH it failed after the seed cluster started.
func TestRegressionHelmAndKubectlAreRequired(t *testing.T) {
	if !slices.Contains(requiredTools, "helm") || !slices.Contains(requiredTools, "kubectl") {
		t.Fatalf("required tools = %v", requiredTools)
	}
}
