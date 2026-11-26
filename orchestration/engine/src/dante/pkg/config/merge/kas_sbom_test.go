// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package merge

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/nvidia/dante/src/dante/pkg/utils"
)

func TestCollectTaggedMergeUpdates_KasSBOMIncludesMappedPaths(t *testing.T) {
	in := &kasSBOMInput{
		Version:     "1.0",
		GeneratedAt: "2026-02-20T12:00:00Z",
		NVCFSelfManagedStack: kasSBOMNVCFSelfManagedStack{
			HelmNvcfAPI: "1.6.0",
		},
	}

	updates := collectTaggedMergeUpdates(in, kasSBOMMergeTag)

	var foundVersion bool
	var foundChartVersion bool
	for _, upd := range updates {
		if upd.Path == "metadata.kas-sbom/version" && upd.Value == "1.0" {
			foundVersion = true
		}
		if upd.Path == "tasks.deploy-nvcf-control-plane.charts.api.chart_config.version" && upd.Value == "1.6.0" {
			foundChartVersion = true
		}
	}

	assert.Assert(t, foundVersion)
	assert.Assert(t, foundChartVersion)
}

func TestMergeKasSBOM_DryRunPreviewAndSilentSkip(t *testing.T) {
	tmp := t.TempDir()
	dantePath := filepath.Join(tmp, "dante.yaml")
	inputPath := filepath.Join(tmp, "kas-sbom.yaml")

	initial := `
global:
  environment: nvcf-byoc
tasks:
  deploy-nvcf-control-plane:
    charts:
      api:
        chart_config:
          version: "old-api"
workflows: {}
`
	err := os.WriteFile(dantePath, []byte(initial), 0o644)
	assert.NilError(t, err)

	// Includes unknown keys that should be silently ignored.
	input := `
version: "1.0"
generated_at: "2026-02-20T12:00:00Z"
nvcf-self-managed-stack:
  helm-nvcf-api: "1.6.0"
  unknown-component: "0.0.1"
unknown-top-level:
  foo: "bar"
`
	err = os.WriteFile(inputPath, []byte(input), 0o644)
	assert.NilError(t, err)

	var out bytes.Buffer
	err = MergeKasSBOM(dantePath, inputPath, true, &out)
	assert.NilError(t, err)

	// Dry-run should not modify dante.yaml.
	rawAfter, err := os.ReadFile(dantePath)
	assert.NilError(t, err)
	assert.Assert(t, bytes.Equal(rawAfter, []byte(initial)))

	preview := map[string]any{}
	err = utils.LoadYamlBytes(&preview, out.Bytes())
	assert.NilError(t, err)

	assert.Equal(t, getPathString(preview, "tasks.deploy-nvcf-control-plane.charts.api.chart_config.version"), "1.6.0")
	assert.Equal(t, getPathString(preview, "metadata.kas-sbom/version"), "1.0")
	assert.Equal(t, getPathString(preview, "metadata.kas-sbom/generated_at"), "2026-02-20T12:00:00Z")
	assert.Equal(t, getPathString(preview, "unknown-top-level.foo"), "")
}

func TestMergeKasSBOM_WritesInPlace(t *testing.T) {
	tmp := t.TempDir()
	dantePath := filepath.Join(tmp, "dante.yaml")
	inputPath := filepath.Join(tmp, "kas-sbom.yaml")

	initial := `
tasks:
  deploy-containercache:
    version: "0.1.0"
workflows: {}
`
	err := os.WriteFile(dantePath, []byte(initial), 0o644)
	assert.NilError(t, err)

	input := `
version: "1.0"
generated_at: "2026-02-20T12:00:00Z"
caches:
  helm-nvcf-container-cache: "0.25.6"
`
	err = os.WriteFile(inputPath, []byte(input), 0o644)
	assert.NilError(t, err)

	err = MergeKasSBOM(dantePath, inputPath, false, nil)
	assert.NilError(t, err)

	mergedRaw, err := os.ReadFile(dantePath)
	assert.NilError(t, err)

	merged := map[string]any{}
	err = utils.LoadYamlBytes(&merged, mergedRaw)
	assert.NilError(t, err)

	assert.Equal(t, getPathString(merged, "tasks.deploy-containercache.version"), "0.25.6")
	assert.Equal(t, getPathString(merged, "metadata.kas-sbom/version"), "1.0")
}

func TestMergeKasSBOM_WritesAllNvcfHelmChartVersions(t *testing.T) {
	tmp := t.TempDir()
	dantePath := filepath.Join(tmp, "dante.yaml")
	inputPath := filepath.Join(tmp, "kas-sbom.yaml")

	initial := `
tasks:
  deploy-nvcf-control-plane:
    charts: {}
workflows: {}
`
	err := os.WriteFile(dantePath, []byte(initial), 0o644)
	assert.NilError(t, err)

	input := `
version: "1.0"
generated_at: "2026-02-20T12:00:00Z"
nvcf-self-managed-stack:
  helm-admin-token-issuer-proxy: "1.2.1"
  helm-nvcf-api: "1.6.0"
  helm-nvcf-api-keys: "1.0.4"
  helm-nvcf-cassandra: "0.8.0"
  helm-nvcf-ess-api: "1.1.0"
  helm-nvcf-grpc-proxy: "1.2.0"
  helm-nvcf-invocation-service: "1.1.0"
  helm-nvcf-nats: "0.5.0"
  helm-nvcf-notary-service: "1.1.0"
  helm-nvcf-openbao-server: "0.20.2"
  helm-nvcf-sis: "1.2.0"
`
	err = os.WriteFile(inputPath, []byte(input), 0o644)
	assert.NilError(t, err)

	err = MergeKasSBOM(dantePath, inputPath, false, nil)
	assert.NilError(t, err)

	mergedRaw, err := os.ReadFile(dantePath)
	assert.NilError(t, err)

	merged := map[string]any{}
	err = utils.LoadYamlBytes(&merged, mergedRaw)
	assert.NilError(t, err)

	assert.Equal(t, getPathString(merged, "tasks.deploy-nvcf-control-plane.charts.admin_token_issuer_proxy.chart_config.version"), "1.2.1")
	assert.Equal(t, getPathString(merged, "tasks.deploy-nvcf-control-plane.charts.api.chart_config.version"), "1.6.0")
	assert.Equal(t, getPathString(merged, "tasks.deploy-nvcf-control-plane.charts.apikeys.chart_config.version"), "1.0.4")
	assert.Equal(t, getPathString(merged, "tasks.deploy-nvcf-control-plane.charts.cassandra.chart_config.version"), "0.8.0")
	assert.Equal(t, getPathString(merged, "tasks.deploy-nvcf-control-plane.charts.ess.chart_config.version"), "1.1.0")
	assert.Equal(t, getPathString(merged, "tasks.deploy-nvcf-control-plane.charts.grpcproxy.chart_config.version"), "1.2.0")
	assert.Equal(t, getPathString(merged, "tasks.deploy-nvcf-control-plane.charts.invocation.chart_config.version"), "1.1.0")
	assert.Equal(t, getPathString(merged, "tasks.deploy-nvcf-control-plane.charts.nats.chart_config.version"), "0.5.0")
	assert.Equal(t, getPathString(merged, "tasks.deploy-nvcf-control-plane.charts.notary.chart_config.version"), "1.1.0")
	assert.Equal(t, getPathString(merged, "tasks.deploy-nvcf-control-plane.charts.openbao.chart_config.version"), "0.20.2")
	assert.Equal(t, getPathString(merged, "tasks.deploy-nvcf-control-plane.charts.sis.chart_config.version"), "1.2.0")
}

func getPathString(root map[string]any, path string) string {
	parts := splitPath(path)
	var current any = root
	for _, p := range parts {
		m, ok := current.(map[string]any)
		if !ok {
			return ""
		}
		next, ok := m[p]
		if !ok {
			return ""
		}
		current = next
	}
	s, ok := current.(string)
	if !ok {
		return ""
	}
	return s
}
