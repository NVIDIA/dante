// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	valuetypes "github.com/nvidia/dante/src/dante/pkg/dsx/vmaas/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

//go:embed assets/golden-artifact.py
var goldenArtifactScript string

// GoldenArtifactResult identifies the exact disk made available to CDI.
type GoldenArtifactResult struct {
	Source, Reference, SHA256 string
	Staged                    bool
}

func normalizeGoldenArtifact(c valuetypes.GoldenArtifactSource) (valuetypes.GoldenArtifactSource, error) {
	if c.Key == "" {
		return c, fmt.Errorf("golden artifact requires an exact key")
	}
	c.Key = strings.TrimPrefix(c.Key, "sha256:")
	c.SHA256 = strings.TrimPrefix(c.SHA256, "sha256:")
	digest := regexp.MustCompile(`^[a-f0-9]{64}$`)
	if !digest.MatchString(c.Key) || !digest.MatchString(c.SHA256) {
		return c, fmt.Errorf("golden artifact key and sha256 must be full lowercase SHA-256 values")
	}
	if c.Kind == "" {
		c.Kind = "golden-image"
	}
	if !regexp.MustCompile(`^[a-z][a-z0-9-]*$`).MatchString(c.Kind) {
		return c, fmt.Errorf("golden artifact kind must be a lowercase artifact family")
	}
	if _, err := (cachetypes.Config{Repository: c.Repository}).Resolve("vmctl-"+c.Kind, "vmctl-"+c.Kind, "inputs-"+c.Key); err != nil {
		return c, err
	}
	c.Repository = strings.TrimRight(c.Repository, "/")
	if c.File == "" {
		c.File = "disk.qcow2"
	}
	if path.IsAbs(c.File) || path.Clean(c.File) != c.File || c.File == "." || strings.HasPrefix(c.File, "../") || strings.ContainsAny(c.File, "\\\x00\r\n") {
		return c, fmt.Errorf("golden artifact file must be a clean relative path")
	}
	if c.VMBinary == "" {
		c.VMBinary = "vm"
	}
	if strings.ContainsAny(c.VMBinary, "\x00\r\n") || (strings.Contains(c.VMBinary, "/") && !path.IsAbs(c.VMBinary)) {
		return c, fmt.Errorf("golden artifact vm_binary must be an executable name or absolute path")
	}
	if c.RegistryConfigFile != "" && (!path.IsAbs(c.RegistryConfigFile) || strings.ContainsAny(c.RegistryConfigFile, "\x00\r\n")) {
		return c, fmt.Errorf("golden artifact registry_config_file must be an absolute path")
	}
	origin, err := url.Parse(c.HTTPOrigin)
	if err != nil || (origin.Scheme != "http" && origin.Scheme != "https") || origin.Host == "" || origin.User != nil || origin.RawQuery != "" || origin.Fragment != "" || (origin.Path != "" && origin.Path != "/") {
		return c, fmt.Errorf("golden artifact http_origin must be an existing HTTP(S) origin without credentials, path or query")
	}
	c.HTTPOrigin = strings.TrimRight(c.HTTPOrigin, "/")
	if c.PXENamespace == "" {
		c.PXENamespace = "nico-system"
	}
	if c.PXEDeployment == "" {
		c.PXEDeployment = "nico-pxe"
	}
	if c.PXEContainer == "" {
		c.PXEContainer = "nico-pxe"
	}
	for _, name := range []string{c.PXENamespace, c.PXEDeployment, c.PXEContainer} {
		if len(name) > 63 || !regexp.MustCompile(`^[a-z0-9](?:[-a-z0-9]*[a-z0-9])?$`).MatchString(name) {
			return c, fmt.Errorf("golden artifact PXE names must be Kubernetes DNS labels")
		}
	}
	if c.TimeoutSeconds == 0 {
		c.TimeoutSeconds = 1800
	}
	if c.TimeoutSeconds < 1 {
		return c, fmt.Errorf("golden artifact timeout_seconds must be positive")
	}
	return c, nil
}

// RestoreGoldenArtifact verifies an exact vmctl directory artifact and stages
// its pristine disk on the existing managed PXE Deployment. Missing artifacts
// and integrity/authentication failures never fall back to an upstream URL.
func RestoreGoldenArtifact(client nico.Client, source valuetypes.GoldenArtifactSource, ngcAPIKey string) (GoldenArtifactResult, error) {
	c, err := normalizeGoldenArtifact(source)
	if err != nil {
		return GoldenArtifactResult{}, err
	}
	payload, err := json.Marshal(c)
	if err != nil {
		return GoldenArtifactResult{}, err
	}
	result := GoldenArtifactResult{Reference: c.Repository + "/vmctl-" + c.Kind + ":inputs-" + c.Key, SHA256: c.SHA256, Source: c.HTTPOrigin + "/public/blobs/internal/vmaas-images/" + c.SHA256 + "/disk.qcow2"}
	output, err := client.RunScriptCapture("python3 - <<'DANTE_GOLDEN_ARTIFACT_PY'\n"+goldenArtifactScript+"\nDANTE_GOLDEN_ARTIFACT_PY\n", map[string]string{"DANTE_GOLDEN_ARTIFACT_CONFIG": string(payload), "DANTE_GOLDEN_NGC_API_KEY": ngcAPIKey})
	if err != nil {
		return GoldenArtifactResult{}, fmt.Errorf("restore golden artifact: %w", err)
	}
	if danteexec.DefaultExecMode == "dry-run" {
		return result, nil
	}
	if markerValue(output, "DANTE_GOLDEN_IMAGE_SOURCE") != result.Source || markerValue(output, "DANTE_GOLDEN_ARTIFACT_REFERENCE") != result.Reference {
		return GoldenArtifactResult{}, fmt.Errorf("golden artifact staging did not report the verified source identity")
	}
	result.Staged = true
	return result, nil
}

// Artifact mode cannot adopt an older same-name golden PVC with another source.
// Check both before import/adoption and after readiness, without changing the
// ordinary HTTP mode's existing idempotence policy.
func verifyGoldenImageSource(client nico.Client, req VMImageRequest, allowMissing bool) error {
	err := client.RunScript(goldenImageSourceScript, map[string]string{
		"DANTE_DH_NAMESPACE": req.DHNamespace, "DANTE_IMAGE_NAME": req.Name,
		"DANTE_IMAGE_SOURCE": req.Source, "DANTE_IMAGE_ALLOW_MISSING": strconv.FormatBool(allowMissing),
	})
	if err != nil {
		return fmt.Errorf("verify golden image source identity: %w", err)
	}
	return nil
}

const goldenImageSourceScript = `
set -eu
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
` + kubectlFallback + `
address="$(microk8s kubectl -n "$DANTE_DH_NAMESPACE" get svc vm-images -o jsonpath='{.spec.clusterIP}')"
[ -n "$address" ] || { echo 'Golden image source verification requires the vm-images Service' >&2; exit 1; }
response="$(curl -sS -m 20 -w '\n%{http_code}' "http://$address:8080/v1/vm-images/$DANTE_IMAGE_NAME")"
code="${response##*$'\n'}"
case "$code" in
  404) [ "$DANTE_IMAGE_ALLOW_MISSING" = true ] || { echo 'Expected golden image is absent after import' >&2; exit 1; } ;;
  2*) printf '%s' "${response%$'\n'*}" | python3 -c 'import json,os,sys
data=json.load(sys.stdin)
if data.get("source") != os.environ["DANTE_IMAGE_SOURCE"]:
    raise SystemExit("Existing golden image source differs from the verified artifact; choose a new image name or explicitly remove the unused old image")' ;;
  *) echo "Golden image source verification failed with HTTP $code" >&2; exit 1 ;;
esac
`
