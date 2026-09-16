// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"gotest.tools/v3/assert"
)

// Mirrors the real nico-api-site-config.toml layout around the pool: other
// pools with their own "ranges = [" lines before it (the shape that
// false-positived the old grep-based probe) and another table after it.
func vpcVNISiteConfig(ranges string) string {
	return `sitename = "nico-local-lab"

[pools.vlan]
type = "integer"
ranges = [{ start = "2000", end = "2099" }]

[pools.vni]
type = "integer"
ranges = [{ start = "1024500", end = "1024599" }]

[pools.vpc-vni]
type = "integer"
# REQUIRED: your VPC VNI range. FNN sites: use the range allocated by your network team
` + ranges + `

# -----------------------------------------------------------------------
# Networks
[networks.admin]
type = "admin"
prefix = "192.168.176.0/29"

[pools.external-vpc-vni]
type = "integer"
ranges = [
  { start = "51008", end = "51011" },
]
`
}

const (
	vpcVNIStaleRanges = `ranges = [{ start = "60000", end = "60099" }]`
	vpcVNISplitRanges = `ranges = [
  { start = "61226", end = "61230" },
  { start = "61231", end = "61258", auto_assign = false },
]`
	// Canonical content, but formatted differently and commented -- must
	// still count as correct.
	vpcVNICanonicalReformatted = `ranges = [ { start = "61221", end = "61226" }, # non-LL
  { start = "61226", end = "61259", auto_assign = false } ]`
)

func writeVPCVNIConfigMap(t *testing.T, data map[string]string) string {
	t.Helper()
	cm := map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"metadata": map[string]any{
			"name":            "nico-api-site-config-files",
			"namespace":       "nico-system",
			"resourceVersion": "12345",
			"uid":             "abc",
		},
		"data": data,
	}
	raw, err := json.Marshal(cm)
	assert.NilError(t, err)
	path := filepath.Join(t.TempDir(), "cm.json")
	assert.NilError(t, os.WriteFile(path, raw, 0o644))
	return path
}

func runVPCVNIPython(t *testing.T, mode, path string) (string, string, int) {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	cmd := exec.Command("python3", "-c", vpcVNIPoolPython, mode, path, nico.VPCVNIPoolRangesTOML)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		code = exitErr.ExitCode()
	} else {
		assert.NilError(t, err, stderr.String())
	}
	return stdout.String(), stderr.String(), code
}

func TestVPCVNIPoolProbeDetectsEveryStaleShape(t *testing.T) {
	for name, ranges := range map[string]string{
		"single un-split 60000 range": vpcVNIStaleRanges,
		"intermediate split":          vpcVNISplitRanges,
	} {
		t.Run(name, func(t *testing.T) {
			path := writeVPCVNIConfigMap(t, map[string]string{
				"nico-api-site-config.toml":    vpcVNISiteConfig(ranges),
				"carbide-api-site-config.toml": vpcVNISiteConfig(ranges),
			})
			_, stderr, code := runVPCVNIPython(t, "probe", path)
			assert.Equal(t, code, 3, stderr)
			assert.Assert(t, strings.Contains(stderr, "nico-api-site-config.toml: vpc-vni ranges need the fix"), stderr)
			assert.Assert(t, strings.Contains(stderr, "carbide-api-site-config.toml: vpc-vni ranges need the fix"), stderr)
		})
	}
}

func TestVPCVNIPoolProbeAcceptsCanonicalRegardlessOfFormatting(t *testing.T) {
	for name, ranges := range map[string]string{
		"verbatim":    nico.VPCVNIPoolRangesTOML,
		"reformatted": vpcVNICanonicalReformatted,
	} {
		t.Run(name, func(t *testing.T) {
			path := writeVPCVNIConfigMap(t, map[string]string{
				"nico-api-site-config.toml":    vpcVNISiteConfig(ranges),
				"carbide-api-site-config.toml": vpcVNISiteConfig(ranges),
			})
			_, stderr, code := runVPCVNIPython(t, "probe", path)
			assert.Equal(t, code, 0, stderr)
		})
	}
}

func TestVPCVNIPoolApplyRewritesOnlyTheVPCVNIRanges(t *testing.T) {
	path := writeVPCVNIConfigMap(t, map[string]string{
		"nico-api-site-config.toml":    vpcVNISiteConfig(vpcVNIStaleRanges),
		"carbide-api-site-config.toml": vpcVNISiteConfig(vpcVNISplitRanges),
	})
	stdout, stderr, code := runVPCVNIPython(t, "apply", path)
	assert.Equal(t, code, 0, stderr)
	assert.Assert(t, strings.Contains(stderr, "patched 2 config key(s)"), stderr)

	var patched map[string]any
	assert.NilError(t, json.Unmarshal([]byte(stdout), &patched))
	metadata := patched["metadata"].(map[string]any)
	_, hasResourceVersion := metadata["resourceVersion"]
	assert.Assert(t, !hasResourceVersion, "resourceVersion must be stripped before kubectl apply")
	data := patched["data"].(map[string]any)
	for _, key := range []string{"nico-api-site-config.toml", "carbide-api-site-config.toml"} {
		// Exactly the canonical block in the vpc-vni table, everything else
		// byte-identical.
		assert.Equal(t, data[key], vpcVNISiteConfig(nico.VPCVNIPoolRangesTOML), key)
	}

	// Applying the output is a fixpoint: the probe now passes.
	fixed := filepath.Join(t.TempDir(), "fixed.json")
	assert.NilError(t, os.WriteFile(fixed, []byte(stdout), 0o644))
	_, stderr, code = runVPCVNIPython(t, "probe", fixed)
	assert.Equal(t, code, 0, stderr)
}

func TestVPCVNIPoolRepairsPartiallyFixedConfigMap(t *testing.T) {
	path := writeVPCVNIConfigMap(t, map[string]string{
		"nico-api-site-config.toml":    vpcVNISiteConfig(nico.VPCVNIPoolRangesTOML),
		"carbide-api-site-config.toml": vpcVNISiteConfig(vpcVNIStaleRanges),
	})
	_, stderr, code := runVPCVNIPython(t, "probe", path)
	assert.Equal(t, code, 3, stderr)

	stdout, stderr, code := runVPCVNIPython(t, "apply", path)
	assert.Equal(t, code, 0, stderr)
	assert.Assert(t, strings.Contains(stderr, "patched 1 config key(s): carbide-api-site-config.toml"), stderr)
	var patched map[string]any
	assert.NilError(t, json.Unmarshal([]byte(stdout), &patched))
	data := patched["data"].(map[string]any)
	assert.Equal(t, data["carbide-api-site-config.toml"], vpcVNISiteConfig(nico.VPCVNIPoolRangesTOML))
}

func TestVPCVNIPoolRefusesUnknownShapes(t *testing.T) {
	t.Run("no vpc-vni pool declared", func(t *testing.T) {
		path := writeVPCVNIConfigMap(t, map[string]string{
			"nico-api-site-config.toml": "[pools.vni]\nranges = [{ start = \"1\", end = \"2\" }]\n",
		})
		_, stderr, code := runVPCVNIPython(t, "probe", path)
		assert.Equal(t, code, 1, stderr)
		assert.Assert(t, strings.Contains(stderr, "no site-config key declares [pools.vpc-vni]"), stderr)
	})
	t.Run("pool without ranges", func(t *testing.T) {
		path := writeVPCVNIConfigMap(t, map[string]string{
			"nico-api-site-config.toml": vpcVNISiteConfig(`# ranges intentionally omitted`),
		})
		_, stderr, code := runVPCVNIPython(t, "apply", path)
		assert.Equal(t, code, 1, stderr)
		assert.Assert(t, strings.Contains(stderr, "has no ranges assignment"), stderr)
	})
}

func TestFixNICoVPCVNIPoolScriptContract(t *testing.T) {
	script := fixNICoVPCVNIPoolScript()
	assert.Assert(t, !strings.Contains(script, "__PYTHON__"))
	assert.Assert(t, !strings.Contains(script, "__CANONICAL_RANGES__"))
	assert.Assert(t, !strings.Contains(script, "__EXPECTED_ROWS__"))
	assert.Assert(t, strings.Contains(script, nico.VPCVNIPoolRangesTOML))
	for _, row := range nico.VPCVNIPoolExpectedRows {
		assert.Assert(t, strings.Contains(script, row), row)
	}
	// Every helper pod must not read the streamed script off stdin.
	assert.Equal(t, strings.Count(script, "kubectl -n nico-system run"), 1)
	assert.Assert(t, strings.Contains(script, "-d nico_system_nico -At \"$@\" \\\n    < /dev/null"))
	// Only free rows, only this pool.
	assert.Assert(t, strings.Contains(script, `DELETE FROM resource_pool WHERE name='vpc-vni' AND state='{\"state\": \"free\"}'::jsonb;`))
	assert.Assert(t, strings.Contains(script, `POSTCONDITION FAILED`))

	// The heredoc/quoting gymnastics must at least parse as bash.
	if _, err := exec.LookPath("bash"); err == nil {
		out, err := exec.Command("bash", "-n", "-c", script).CombinedOutput()
		assert.NilError(t, err, string(out))
	}
}
