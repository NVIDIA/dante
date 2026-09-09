// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestParseSystemArtifacts(t *testing.T) {
	date := base64.StdEncoding.EncodeToString([]byte("2026-08-05T20:00:00Z\n"))
	pods := base64.StdEncoding.EncodeToString([]byte("NAMESPACE NAME STATUS\n"))
	files, err := parseSystemArtifacts(
		"ignored\nDANTE_NICO_SYSTEM_ARTIFACT=environment/date.txt:" + date +
			"\nDANTE_NICO_SYSTEM_ARTIFACT=microk8s/pods.txt:" + pods + "\n",
	)
	assert.NilError(t, err)
	assert.Equal(t, string(files["environment/date.txt"]), "2026-08-05T20:00:00Z\n")
	assert.Equal(t, string(files["microk8s/pods.txt"]), "NAMESPACE NAME STATUS\n")
}

func TestParseSystemArtifactsRejectsUnsafePath(t *testing.T) {
	_, err := parseSystemArtifacts("DANTE_NICO_SYSTEM_ARTIFACT=../secret:dGVzdA==\n")
	assert.ErrorContains(t, err, "invalid NICo system artifact record")
}

func TestCheckoutSourceDryRunRecordsRemoteOperation(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })
	result, err := NewClient().CheckoutSource(SourceCheckoutRequest{
		Repository: "https://github.com/NVIDIA/infra-controller.git",
		Revision:   "main", SourcePath: "/srv/nico/infra-controller",
		Update: true, IncludeSubmodules: true,
	})
	assert.NilError(t, err)
	assert.Equal(t, result.Revision, "main")
	assert.Equal(t, result.SourcePath, "/srv/nico/infra-controller")
}

func TestSourceCheckoutAllowsOnlyUntrackedDPFBuildOutput(t *testing.T) {
	for _, scenario := range []struct {
		name       string
		status     string
		statusExit string
		wantError  bool
	}{
		{name: "clean"},
		{name: "cached DPF build", status: "?? target-arm64-local/\n"},
		{name: "tracked source edit", status: " M Cargo.toml\n?? target-arm64-local/\n", wantError: true},
		{name: "untracked source", status: "?? target-arm64-local/\n?? local.rs\n", wantError: true},
		{name: "tracked output edit", status: " M target-arm64-local/file\n", wantError: true},
		{name: "file or symlink", status: "?? target-arm64-local\n", wantError: true},
		{name: "similar directory", status: "?? target-arm64-local-backup/\n", wantError: true},
		{name: "status failure", statusExit: "128", wantError: true},
		{name: "stray lab worktree submodule stub", status: "?? helm-prereqs/doca-platform/\n?? helm-prereqs/nv-rms/\n?? pxe/ipxe/upstream/\n?? pxe/mkosi/\n"},
		{name: "tracked edit inside stray submodule stub", status: " M helm-prereqs/doca-platform/file\n", wantError: true},
		{name: "submodule stub file or symlink", status: "?? helm-prereqs/doca-platform\n", wantError: true},
		{name: "similar submodule directory", status: "?? helm-prereqs/doca-platform-backup/\n", wantError: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			// Exercise the remote guard with a fixture, without invoking Git.
			command := exec.Command("bash", "-c", `set -euo pipefail
created=false
source_path=/fixture/nico
git() {
  [ "$*" = '-C /fixture/nico status --porcelain' ] || return 99
  printf '%s' "$DANTE_TEST_STATUS"
  return "${DANTE_TEST_STATUS_EXIT:-0}"
}
`+validateSourceCheckoutScript)
			command.Env = append(os.Environ(), "DANTE_TEST_STATUS="+scenario.status, "DANTE_TEST_STATUS_EXIT="+scenario.statusExit)
			output, err := command.CombinedOutput()
			if scenario.wantError {
				assert.Assert(t, err != nil, string(output))
			} else {
				assert.NilError(t, err, string(output))
			}
		})
	}
}

func TestRenderRegistryConfigUsesExplicitHTTP(t *testing.T) {
	rendered := renderRegistryConfig(RegistryTrustRequest{Endpoint: "nico-host-1:5000", Insecure: true})
	assert.Assert(t, strings.Contains(rendered, `"http://nico-host-1:5000"`))
	assert.Assert(t, !strings.Contains(rendered, "insecure_skip_verify"))
}

func TestRegistryValidationBypassesProxyAndReportsFailingURL(t *testing.T) {
	binDir := t.TempDir()
	curlLog := filepath.Join(t.TempDir(), "curl.log")
	fakeCurl := filepath.Join(binDir, "curl")
	assert.NilError(t, os.WriteFile(fakeCurl, []byte(`#!/bin/sh
printf '%s\n' "$*" >>"${DANTE_TEST_CURL_LOG}"
printf '404'
`), 0o755))

	req := RegistryValidationRequest{
		Endpoint: "nico-host-1:5000",
		Scheme:   "http",
		Images:   []string{"nico/nico"},
		Tag:      "immutable-tag",
	}
	base := req.Scheme + "://" + req.Endpoint
	script := renderRegistryValidationScript(base, req.Images, req.Tag)

	command := exec.Command("bash", "-c", script)
	command.Env = append(os.Environ(),
		"PATH="+binDir+":"+os.Getenv("PATH"),
		"HTTP_PROXY=http://proxy.invalid:3128",
		"HTTPS_PROXY=http://proxy.invalid:3128",
		"DANTE_TEST_CURL_LOG="+curlLog,
	)
	output, err := command.CombinedOutput()
	assert.ErrorContains(t, err, "exit status 22")
	assert.Assert(t, strings.Contains(string(output), "url=http://nico-host-1:5000/v2/"))
	assert.Assert(t, strings.Contains(string(output), "http_status=404"))

	loggedArgs, err := os.ReadFile(curlLog)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(loggedArgs), "--noproxy *"))
}

func TestRegistryProbeIsSharedWithMicrok8sRegistryTrust(t *testing.T) {
	assert.Assert(t, strings.Contains(registryHTTPProbeFunction, "--noproxy '*'"))
	assert.Assert(t, strings.Contains(registryHTTPProbeFunction, "url=%s http_status=%s"))
}

func TestDeployRegistryUsesPersistentVolumeAndRestartPolicy(t *testing.T) {
	script := renderDeployRegistryScript(
		RegistryRequest{Name: "nico-registry", Port: 5000},
		"registry:2",
		"nico-registry-data",
	)
	command := exec.Command("bash", "-n")
	command.Stdin = strings.NewReader(script)
	output, err := command.CombinedOutput()
	assert.NilError(t, err, string(output))
	assert.Assert(t, strings.Contains(script, "--restart unless-stopped"))
	assert.Assert(t, strings.Contains(script, "nico-registry-data"))
	assert.Assert(t, strings.Contains(script, ":/var/lib/registry"))
	assert.Assert(t, strings.Contains(script, "docker update --restart unless-stopped"))
	assert.Assert(t, strings.Contains(script, `.Destination "/var/lib/registry"`))
}

func TestRenderRegistryValidationScriptIncludesManifestProbe(t *testing.T) {
	script := renderRegistryValidationScript(
		"http://nico-host-1:5000",
		[]string{"nico/nico-rest-api"},
		"immutable-tag",
	)
	command := exec.Command("bash", "-n")
	command.Stdin = strings.NewReader(script)
	output, err := command.CombinedOutput()
	assert.NilError(t, err, string(output))
	assert.Assert(t, strings.Contains(script,
		"http://nico-host-1:5000/v2/nico/nico-rest-api/manifests/immutable-tag"))
	assert.Assert(t, strings.Contains(script, "application/vnd.oci.image.index.v1+json"))
}

func TestPrepareLabConfigRejectsHAReplicasOnTwoNodes(t *testing.T) {
	_, err := NewClient().PrepareLabConfig(LabConfigRequest{
		SourcePath:       "/unused",
		OutputPath:       "/unused-output",
		SchedulableNodes: 2,
		PostgresReplicas: 3,
		VaultReplicas:    1,
	})
	assert.ErrorContains(t, err, "requires explicit non-HA")
}

func TestPrepareLabConfigDryRunAcceptsExplicitLabNetwork(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })

	result, err := NewClient().PrepareLabConfig(LabConfigRequest{
		SourcePath:           "/srv/nico/infra-controller",
		OutputPath:           "/srv/nico/infra-controller-dante-lab",
		ReplaceExisting:      true,
		SiteName:             "nico-local-lab",
		MetalLBInternalRange: "192.168.49.200-192.168.49.220",
		MetalLBExternalRange: "192.168.49.221-192.168.49.230",
		LabAdminCIDR:         "192.168.176.0/24",
		LabOOBCIDR:           "10.96.64.0/24",
		SchedulableNodes:     1,
		PostgresReplicas:     1,
		VaultReplicas:        1,
	})
	assert.NilError(t, err)
	assert.Equal(t, result.SiteName, "nico-local-lab")
	assert.Equal(t, result.MetalLBExternalRange, "192.168.49.221-192.168.49.230")
	assert.Equal(t, result.LabAdminCIDR, "192.168.176.0/24")
	assert.Equal(t, result.LabOOBCIDR, "10.96.64.0/24")
}

func TestValidateLabNetworks(t *testing.T) {
	admin, oob, err := validateLabNetworks(
		"192.168.176.0/29",
		"10.96.64.0/29",
		"192.168.49.200-192.168.49.220",
		"192.168.49.221-192.168.49.230",
	)
	assert.NilError(t, err)
	assert.Equal(t, admin, "192.168.176.0/29")
	assert.Equal(t, oob, "10.96.64.0/29")
}

func TestValidateLabNetworksRejectsInvalidIsolationOrCapacity(t *testing.T) {
	tests := []struct {
		name        string
		admin       string
		oob         string
		internal    string
		external    string
		errorString string
	}{
		{
			name: "ipv6", admin: "2001:db8::/64", oob: "10.96.64.0/24",
			internal: "192.168.49.200-192.168.49.220", external: "192.168.49.221-192.168.49.230",
			errorString: "lab_admin_cidr must be an IPv4 CIDR",
		},
		{
			name: "host bits", admin: "192.168.176.1/24", oob: "10.96.64.0/24",
			internal: "192.168.49.200-192.168.49.220", external: "192.168.49.221-192.168.49.230",
			errorString: "must use its IPv4 network address",
		},
		{
			name: "too small", admin: "192.168.176.0/30", oob: "10.96.64.0/24",
			internal: "192.168.49.200-192.168.49.220", external: "192.168.49.221-192.168.49.230",
			errorString: "at least one allocatable address",
		},
		{
			name: "lab networks overlap", admin: "192.168.176.0/24", oob: "192.168.176.128/25",
			internal: "192.168.49.200-192.168.49.220", external: "192.168.49.221-192.168.49.230",
			errorString: "must not overlap",
		},
		{
			name: "MetalLB overlap", admin: "192.168.49.0/24", oob: "10.96.64.0/24",
			internal: "192.168.49.200-192.168.49.220", external: "192.168.50.221-192.168.50.230",
			errorString: "must not overlap metallb_internal_range",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, _, err := validateLabNetworks(test.admin, test.oob, test.internal, test.external)
			assert.ErrorContains(t, err, test.errorString)
		})
	}
}

func TestNicoCoreDatacenterASNCompatibilityRelocatesRootAssignmentIdempotently(t *testing.T) {
	root := t.TempDir()
	coreValues := filepath.Join(root, "helm-prereqs", "values", "nico-core.yaml")
	assert.NilError(t, os.MkdirAll(filepath.Dir(coreValues), 0o755))
	assert.NilError(t, os.WriteFile(coreValues, []byte(`nico-api:
  siteConfig:
    nicoApiSiteConfig: |
      sitename = "nico-local-lab"
      deny_prefixes = []

      # Site explorer
      [site_explorer]
      run_interval = "30s"

      [machine_state_controller]
      failure_retry_time = "90m"

      # FNN related configuration
      # datacenter_asn
      # Replace 4266030000 with the ASN for the physical datacenter itself
      datacenter_asn = 4266030000


      [fnn.admin_vpc]
      enabled = true
`), 0o644))

	python := "from pathlib import Path\nimport re, sys\nroot = Path(sys.argv[1])\n" +
		nicoCoreDatacenterASNCompatibilityPython
	output, err := exec.Command("python3", "-c", python, root).CombinedOutput()
	assert.NilError(t, err, string(output))
	firstContent, err := os.ReadFile(coreValues)
	assert.NilError(t, err)
	first := string(firstContent)
	assert.Equal(t, strings.Count(first, "datacenter_asn = 4266030000"), 1)
	assert.Assert(t, strings.Index(first, "datacenter_asn = 4266030000") < strings.Index(first, "[site_explorer]"))
	machineControllerStart := strings.Index(first, "[machine_state_controller]")
	adminVPCStart := strings.Index(first, "[fnn.admin_vpc]")
	assert.Assert(t, machineControllerStart >= 0 && adminVPCStart > machineControllerStart)
	assert.Assert(t, !strings.Contains(first[machineControllerStart:adminVPCStart], "datacenter_asn"))

	output, err = exec.Command("python3", "-c", python, root).CombinedOutput()
	assert.NilError(t, err, string(output))
	secondContent, err := os.ReadFile(coreValues)
	assert.NilError(t, err)
	assert.Equal(t, string(secondContent), first)
}

func TestNicoCoreDatacenterASNCompatibilityRejectsUnexpectedParent(t *testing.T) {
	root := t.TempDir()
	coreValues := filepath.Join(root, "helm-prereqs", "values", "nico-core.yaml")
	assert.NilError(t, os.MkdirAll(filepath.Dir(coreValues), 0o755))
	assert.NilError(t, os.WriteFile(coreValues, []byte(`nico-api:
  siteConfig:
    nicoApiSiteConfig: |
      sitename = "nico-local-lab"

      [firmware_global]
      # datacenter_asn
      # Replace this with the site ASN
      datacenter_asn = 4266030000

      [fnn.admin_vpc]
      enabled = true
`), 0o644))

	python := "from pathlib import Path\nimport re, sys\nroot = Path(sys.argv[1])\n" +
		nicoCoreDatacenterASNCompatibilityPython
	output, err := exec.Command("python3", "-c", python, root).CombinedOutput()
	assert.Assert(t, err != nil)
	assert.Assert(t, strings.Contains(string(output), "unexpected TOML parent [firmware_global]"))
}

func TestNicoCoreInsecureDiscoveryCompatibilityAddsRootAssignmentIdempotently(t *testing.T) {
	root := t.TempDir()
	coreValues := filepath.Join(root, "helm-prereqs", "values", "nico-core.yaml")
	assert.NilError(t, os.MkdirAll(filepath.Dir(coreValues), 0o755))
	assert.NilError(t, os.WriteFile(coreValues, []byte(`nico-api:
  siteConfig:
    nicoApiSiteConfig: |
      sitename = "nico-local-lab"
      deny_prefixes = []

      # Site explorer
      [site_explorer]
      run_interval = "30s"
`), 0o644))

	python := "from pathlib import Path\nimport re, sys\nroot = Path(sys.argv[1])\n" +
		nicoCoreInsecureDiscoveryCompatibilityPython
	output, err := exec.Command("python3", "-c", python, root).CombinedOutput()
	assert.NilError(t, err, string(output))
	firstContent, err := os.ReadFile(coreValues)
	assert.NilError(t, err)
	first := string(firstContent)
	assert.Equal(t, strings.Count(first, "allow_insecure_discovery = true"), 1)
	assert.Assert(t,
		strings.Index(first, "allow_insecure_discovery = true") < strings.Index(first, "[site_explorer]"))
	assert.Assert(t, strings.Contains(first,
		"# Shared-IP machine-a-tron compatibility; test environments only.\n"+
			"      allow_insecure_discovery = true\n"))

	output, err = exec.Command("python3", "-c", python, root).CombinedOutput()
	assert.NilError(t, err, string(output))
	secondContent, err := os.ReadFile(coreValues)
	assert.NilError(t, err)
	assert.Equal(t, string(secondContent), first)
}

func TestNicoCoreInsecureDiscoveryCompatibilityRejectsUnsafeOrUnexpectedAssignments(t *testing.T) {
	tests := []struct {
		name        string
		siteConfig  string
		errorString string
	}{
		{
			name: "explicit root false",
			siteConfig: `      allow_insecure_discovery = false

      [site_explorer]
`,
			errorString: "root allow_insecure_discovery = false conflicts",
		},
		{
			name: "nested true",
			siteConfig: `      [site_explorer]
      allow_insecure_discovery = true
`,
			errorString: "must be at TOML root, found under [site_explorer]",
		},
		{
			name: "duplicate root true",
			siteConfig: `      allow_insecure_discovery = true
      allow_insecure_discovery = true

      [site_explorer]
`,
			errorString: "expected at most one NICo Core allow_insecure_discovery assignment",
		},
		{
			name: "non-boolean value",
			siteConfig: `      allow_insecure_discovery = "true"

      [site_explorer]
`,
			errorString: "root allow_insecure_discovery has unexpected value",
		},
		{
			name: "malformed occurrence",
			siteConfig: `      allow_insecure_discovery true

      [site_explorer]
`,
			errorString: "unexpected NICo Core allow_insecure_discovery occurrence",
		},
	}

	python := "from pathlib import Path\nimport re, sys\nroot = Path(sys.argv[1])\n" +
		nicoCoreInsecureDiscoveryCompatibilityPython
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			coreValues := filepath.Join(root, "helm-prereqs", "values", "nico-core.yaml")
			assert.NilError(t, os.MkdirAll(filepath.Dir(coreValues), 0o755))
			original := "nico-api:\n  siteConfig:\n    nicoApiSiteConfig: |\n" + test.siteConfig
			assert.NilError(t, os.WriteFile(coreValues, []byte(original), 0o644))

			output, err := exec.Command("python3", "-c", python, root).CombinedOutput()
			assert.Assert(t, err != nil)
			assert.Assert(t, strings.Contains(string(output), test.errorString), string(output))
			content, readErr := os.ReadFile(coreValues)
			assert.NilError(t, readErr)
			assert.Equal(t, string(content), original)
		})
	}
}

func TestNicoCoreMutableBMCProxyCompatibilityAddsSiteExplorerOptInIdempotently(t *testing.T) {
	root := t.TempDir()
	coreValues := filepath.Join(root, "helm-prereqs", "values", "nico-core.yaml")
	assert.NilError(t, os.MkdirAll(filepath.Dir(coreValues), 0o755))
	assert.NilError(t, os.WriteFile(coreValues, []byte(`nico-api:
  siteConfig:
    nicoApiSiteConfig: |
      sitename = "nico-local-lab"

      [site_explorer]
      run_interval = "30s"

      [machine_state_controller]
      failure_retry_time = "90m"
`), 0o644))

	python := "from pathlib import Path\nimport re, sys\nroot = Path(sys.argv[1])\n" +
		nicoCoreMutableBMCProxyCompatibilityPython
	output, err := exec.Command("python3", "-c", python, root).CombinedOutput()
	assert.NilError(t, err, string(output))
	firstContent, err := os.ReadFile(coreValues)
	assert.NilError(t, err)
	first := string(firstContent)
	assert.Equal(t, strings.Count(first, "allow_changing_bmc_proxy = true"), 1)
	assert.Assert(t, strings.Index(first, "[site_explorer]") < strings.Index(first, "allow_changing_bmc_proxy = true"))
	assert.Assert(t, strings.Index(first, "allow_changing_bmc_proxy = true") < strings.Index(first, "[machine_state_controller]"))

	output, err = exec.Command("python3", "-c", python, root).CombinedOutput()
	assert.NilError(t, err, string(output))
	secondContent, err := os.ReadFile(coreValues)
	assert.NilError(t, err)
	assert.Equal(t, string(secondContent), first)
}

func TestMachineATronMatZeroCompatibilityIsGuardedAndIdempotent(t *testing.T) {
	root := t.TempDir()
	chartValues := filepath.Join(root, "helm", "charts", "nico-machine-a-tron", "values.yaml")
	labValues := filepath.Join(root, "helm-prereqs", "values", "machine-a-tron.yaml")
	installer := filepath.Join(root, "helm-prereqs", "setup-machine-a-tron.sh")
	for _, path := range []string{chartValues, labValues, installer} {
		assert.NilError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	}
	assert.NilError(t, os.WriteFile(chartValues, []byte("pods:\n  mat-0:\n    machines: {}\n"), 0o644))
	assert.NilError(t, os.WriteFile(labValues, []byte(`# bmc_proxy = "nico-machine-a-tron-bmc-mock.nico-mat.svc.cluster.local:1266"
machineATron:
  configureBmcProxyHost: "nico-machine-a-tron-bmc-mock.nico-mat.svc.cluster.local"
pods:
  default:
    machines: {}
`), 0o644))
	assert.NilError(t, os.WriteFile(installer, []byte(`RELEASE="nico-machine-a-tron"
BMC_MOCK_SVC="nico-machine-a-tron-bmc-mock"
pods:
  default:
    machines: {}
cat > "$MERGED_VALUES" <<EOF
image:
  repository: "${MAT_IMAGE_REPO}"
  tag: "${MAT_IMAGE_TAG}"
EOF
kubectl delete secret "${RELEASE}-certificate" -n "$MAT_NAMESPACE" --ignore-not-found
kubectl rollout status deployment/"$RELEASE" -n "$MAT_NAMESPACE"
kubectl wait --for=condition=Ready certificate/"${RELEASE}-certificate" -n "$MAT_NAMESPACE"
kubectl logs -n ${MAT_NAMESPACE} deploy/${RELEASE}
`), 0o700))

	python := "from pathlib import Path\nimport re, sys\nroot = Path(sys.argv[1])\n" +
		machineATronCompatibilityPython + "\n" + machineATronAbsoluteDNSPython
	for range 2 {
		output, err := exec.Command("python3", "-c", python, root).CombinedOutput()
		assert.NilError(t, err, string(output))
	}

	valuesContent, err := os.ReadFile(labValues)
	assert.NilError(t, err)
	values := string(valuesContent)
	assert.Assert(t, strings.Contains(values, "pods:\n  mat-0:"))
	assert.Assert(t, strings.Contains(values,
		`configureBmcProxyHost: "nico-machine-a-tron-mat-0-bmc-mock.nico-mat.svc.cluster.local."`))
	assert.Assert(t, !strings.Contains(values, "nico-machine-a-tron-bmc-mock.nico-mat.svc.cluster.local"))

	installerContent, err := os.ReadFile(installer)
	assert.NilError(t, err)
	setup := string(installerContent)
	assert.Assert(t, strings.Contains(setup, `MAT_RESOURCE="${RELEASE}-mat-0"`))
	assert.Assert(t, strings.Contains(setup, `BMC_MOCK_SVC="${BMC_MOCK_SVC:-nico-machine-a-tron-mat-0-bmc-mock}"`))
	assert.Assert(t, strings.Contains(setup, `machineATron:
  configureBmcProxyHost: "${BMC_MOCK_FQDN}"`))
	assert.Assert(t, strings.Contains(setup, `pullPolicy: Always`))
	assert.Assert(t, strings.Contains(setup, `secret "${MAT_RESOURCE}-tls"`))
	assert.Assert(t, strings.Contains(setup, `deployment/"${MAT_RESOURCE}"`))
	assert.Assert(t, strings.Contains(setup, `certificate/"${MAT_RESOURCE}-certificate"`))
	assert.Assert(t, strings.Contains(setup, `deploy/${MAT_RESOURCE}`))
}

func TestMetalLBReleaseParserCompatibilityIsIdempotent(t *testing.T) {
	root := t.TempDir()
	setup := filepath.Join(root, "helm-prereqs", "setup.sh")
	assert.NilError(t, os.MkdirAll(filepath.Dir(setup), 0o755))
	oldMatch := `    /^  - name:[[:space:]]*metallb[[:space:]]*$/ { release=1; next }
    release && /^  - name:/ { exit }`
	content := "METALLB_CHART=\"$(awk '\n" + oldMatch + "\n' helmfile.yaml)\"\n" +
		"METALLB_CHART_VERSION=\"$(awk '\n" + oldMatch + "\n' helmfile.yaml)\"\n"
	assert.NilError(t, os.WriteFile(setup, []byte(content), 0o700))

	python := "from pathlib import Path\nimport sys\nroot = Path(sys.argv[1])\n" + metalLBReleaseParserCompatibilityPython
	for range 2 {
		output, err := exec.Command("python3", "-c", python, root).CombinedOutput()
		assert.NilError(t, err, string(output))
	}

	updated, err := os.ReadFile(setup)
	assert.NilError(t, err)
	assert.Equal(t, strings.Count(string(updated), `releases && /^  - name:[[:space:]]*metallb`), 2)
}

func TestMetalLBReleaseParserCompatibilityAcceptsCurrentSetup(t *testing.T) {
	root := t.TempDir()
	setup := filepath.Join(root, "helm-prereqs", "setup.sh")
	assert.NilError(t, os.MkdirAll(filepath.Dir(setup), 0o755))
	assert.NilError(t, os.WriteFile(setup, []byte(`METALLB_CHART_VERSION="$(awk '/chart: metallb\/metallb/{found=1}' helmfile.yaml)"`), 0o700))

	python := "from pathlib import Path\nimport sys\nroot = Path(sys.argv[1])\n" + metalLBReleaseParserCompatibilityPython
	output, err := exec.Command("python3", "-c", python, root).CombinedOutput()
	assert.NilError(t, err, string(output))
}

func TestMachineATronMatZeroCompatibilitySupportsCurrentDefaultPodValues(t *testing.T) {
	root := t.TempDir()
	chartValues := filepath.Join(root, "helm", "charts", "nico-machine-a-tron", "values.yaml")
	labValues := filepath.Join(root, "helm-prereqs", "values", "machine-a-tron.yaml")
	installer := filepath.Join(root, "helm-prereqs", "setup-machine-a-tron.sh")
	for _, path := range []string{chartValues, labValues, installer} {
		assert.NilError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	}
	assert.NilError(t, os.WriteFile(chartValues, []byte("pods:\n  mat-0:\n    machines: {}\n"), 0o644))
	assert.NilError(t, os.WriteFile(labValues, []byte(`machineATron:
  configureBmcProxyHost: "nico-machine-a-tron-default-bmc-mock.nico-mat.svc.cluster.local"
pods:
  default:
    machines: {}
`), 0o644))
	assert.NilError(t, os.WriteFile(installer, []byte(`RELEASE="nico-machine-a-tron"
BMC_MOCK_SVC="${BMC_MOCK_SVC:-nico-machine-a-tron-default-bmc-mock}"
pods:
  default:
    machines: {}
cat > "$MERGED_VALUES" <<EOF
image:
  repository: "${MAT_IMAGE_REPO}"
  tag: "${MAT_IMAGE_TAG}"
EOF
kubectl delete secret "${RELEASE}-certificate" -n "$MAT_NAMESPACE" --ignore-not-found
kubectl rollout status deployment/"$RELEASE" -n "$MAT_NAMESPACE"
kubectl wait --for=condition=Ready certificate/"${RELEASE}-certificate" -n "$MAT_NAMESPACE"
kubectl logs -n ${MAT_NAMESPACE} deploy/${RELEASE}
`), 0o700))

	python := "from pathlib import Path\nimport re, sys\nroot = Path(sys.argv[1])\n" +
		machineATronCompatibilityPython + "\n" + machineATronAbsoluteDNSPython
	for range 2 {
		output, err := exec.Command("python3", "-c", python, root).CombinedOutput()
		assert.NilError(t, err, string(output))
	}

	valuesContent, err := os.ReadFile(labValues)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(valuesContent),
		`configureBmcProxyHost: "nico-machine-a-tron-mat-0-bmc-mock.nico-mat.svc.cluster.local."`))
	installerContent, err := os.ReadFile(installer)
	assert.NilError(t, err)
	setup := string(installerContent)
	assert.Assert(t, strings.Contains(setup, `MAT_RESOURCE="${RELEASE}-mat-0"`))
	assert.Assert(t, strings.Contains(setup, `BMC_MOCK_SVC="${BMC_MOCK_SVC:-nico-machine-a-tron-mat-0-bmc-mock}"`))
}

func TestMachineATronNamespaceCompatibilityDoesNotRequireMatZeroChart(t *testing.T) {
	root := t.TempDir()
	chartValues := filepath.Join(root, "helm", "charts", "nico-machine-a-tron", "values.yaml")
	installer := filepath.Join(root, "helm-prereqs", "setup-machine-a-tron.sh")
	assert.NilError(t, os.MkdirAll(filepath.Dir(chartValues), 0o755))
	assert.NilError(t, os.MkdirAll(filepath.Dir(installer), 0o755))
	assert.NilError(t, os.WriteFile(chartValues, []byte("pods:\n  default:\n    machines: {}\n"), 0o644))
	assert.NilError(t, os.WriteFile(installer, []byte(`cat > "$MERGED_VALUES" <<EOF
image:
  repository: "${MAT_IMAGE_REPO}"
  tag: "${MAT_IMAGE_TAG}"
EOF
`), 0o700))

	python := "from pathlib import Path\nimport re, sys\nroot = Path(sys.argv[1])\n" + machineATronCompatibilityPython
	output, err := exec.Command("python3", "-c", python, root).CombinedOutput()
	assert.NilError(t, err, string(output))

	installerContent, err := os.ReadFile(installer)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(installerContent), `machineATron:
  configureBmcProxyHost: "${BMC_MOCK_FQDN}"`))
}

func TestMachineATronRedfishSerialConsoleCompatibilityAddsDisabledIPMIIdempotently(t *testing.T) {
	root := t.TempDir()
	serialConsole := filepath.Join(root, "crates", "bmc-mock", "src", "redfish", "serial_console.rs")
	assert.NilError(t, os.MkdirAll(filepath.Dir(serialConsole), 0o755))
	assert.NilError(t, os.WriteFile(serialConsole, []byte(`pub(crate) fn simulated_ssh(port: u16) -> SerialConsole {
    builder()
        .ssh(&protocol_builder().service_enabled(true).port(port).build())
        .build()
}
`), 0o644))

	python := "from pathlib import Path\nimport sys\nroot = Path(sys.argv[1])\n" +
		machineATronRedfishSerialConsoleCompatibilityPython
	for range 2 {
		output, err := exec.Command("python3", "-c", python, root).CombinedOutput()
		assert.NilError(t, err, string(output))
	}

	content, err := os.ReadFile(serialConsole)
	assert.NilError(t, err)
	assert.Equal(t, strings.Count(string(content), ".ipmi(&protocol_builder().service_enabled(false).build())"), 1)
	assert.Assert(t, strings.Contains(string(content), ".ssh(&protocol_builder().service_enabled(true).port(port).build())"))
}

func TestMachineATronRedfishSerialConsoleCompatibilityPreservesUpstreamFix(t *testing.T) {
	root := t.TempDir()
	serialConsole := filepath.Join(root, "crates", "bmc-mock", "src", "redfish", "serial_console.rs")
	assert.NilError(t, os.MkdirAll(filepath.Dir(serialConsole), 0o755))
	content := `pub(crate) fn simulated_ssh(port: u16) -> SerialConsole {
    builder()
        .ssh(&protocol_builder().service_enabled(true).port(port).build())
        // Legacy libredfish requires both SSH and IPMI whenever SerialConsole is present,
        // even though Redfish permits unsupported protocols to be omitted.
        .ipmi(&protocol_builder().service_enabled(false).build())
        .build()
}
`
	assert.NilError(t, os.WriteFile(serialConsole, []byte(content), 0o644))
	python := "from pathlib import Path\nimport sys\nroot = Path(sys.argv[1])\n" +
		machineATronRedfishSerialConsoleCompatibilityPython
	output, err := exec.Command("python3", "-c", python, root).CombinedOutput()
	assert.NilError(t, err, string(output))
	after, err := os.ReadFile(serialConsole)
	assert.NilError(t, err)
	assert.Equal(t, string(after), content)
}

func TestMachineATronRedfishSerialConsoleCompatibilityRejectsUnknownVariant(t *testing.T) {
	root := t.TempDir()
	serialConsole := filepath.Join(root, "crates", "bmc-mock", "src", "redfish", "serial_console.rs")
	assert.NilError(t, os.MkdirAll(filepath.Dir(serialConsole), 0o755))
	assert.NilError(t, os.WriteFile(serialConsole, []byte(`pub(crate) fn simulated_ssh(port: u16) -> SerialConsole {
    unrecognized_builder(port)
}
`), 0o644))

	python := "from pathlib import Path\nimport sys\nroot = Path(sys.argv[1])\n" +
		machineATronRedfishSerialConsoleCompatibilityPython
	output, err := exec.Command("python3", "-c", python, root).CombinedOutput()
	assert.Assert(t, err != nil)
	assert.Assert(t, strings.Contains(string(output), "simulated SSH SerialConsole source was not recognized"), string(output))
}

func TestPrepareLabConfigScriptForcesAbsoluteNICoServiceDNS(t *testing.T) {
	req := LabConfigRequest{
		ReplaceExisting:      true,
		MetalLBInternalRange: "192.168.49.200-192.168.49.220",
		MetalLBExternalRange: "192.168.49.221-192.168.49.230",
		SchedulableNodes:     1,
		PostgresReplicas:     1,
		VaultReplicas:        1,
	}
	script, err := buildPrepareLabConfigScript(
		req,
		"/srv/nico/infra-controller",
		"/srv/nico/infra-controller-dante-lab",
		"nico-spark1-lab",
	)
	if err != nil {
		t.Fatal(err)
	}

	for _, expected := range []string{
		`git -C "${output}" submodule update --init --recursive`,
		`cluster_domain_value = '  cluster_domain: "cluster.local."'`,
		`'helm-prereqs/values/machine-a-tron.yaml': {`,
		`'helm-prereqs/values/machine-a-tron-scale.yaml': {`,
		`'helm-prereqs/values/machine-a-tron-scale-4500.yaml': {`,
		`'helm-prereqs/values/machine-a-tron-multipod.yaml': {`,
		`'helm/charts/nico-machine-a-tron/values.yaml': {`,
		`'nicoApiUrl: "https://nico-api.nico-system.svc.cluster.local.:1079"'`,
		`'nico-machine-a-tron-bmc-mock.nico-mat.svc.cluster.local'`,
		`'nico-machine-a-tron-mat-0-bmc-mock.nico-mat.svc.cluster.local'`,
		`f'configureBmcProxyHost: "{host}."'`,
		`'BMC_MOCK_FQDN="${BMC_MOCK_SVC}.${MAT_NAMESPACE}.svc.cluster.local."'`,
		`.ipmi(&protocol_builder().service_enabled(false).build())`,
		`'address: "nico-rest-site-manager.nico-rest.svc.cluster.local.:8100"'`,
		`'host: "nico-pg-cluster.postgres.svc.cluster.local."'`,
		`replace_scalar('helm-prereqs/values.yaml', ['postgresql', 'synchronousMode'], False)`,
		`unseal_vault = root / 'helm-prereqs/unseal_vault.sh'`,
		`'for POD in vault-0 vault-1 vault-2; do':`,
		`'for POD in vault-0; do'`,
		`unseal_pod vault-1`,
	} {
		assert.Assert(t, strings.Contains(script, expected), expected)
	}

	// The vpc-vni pool must be seeded from the shared canonical declaration
	// so LaunchLayer's explicit-VNI VPC creates work on a fresh site without
	// the fix-nico-vpc-vni-pool repair (see nico.VPCVNIPoolRangesTOML).
	assert.Assert(t, strings.Contains(script, nicoLabVPCVNIRangesPython()))
	assert.Assert(t, strings.Contains(script, `\n        { start = "61226", end = "61259", auto_assign = false },\n      ]\n\n      # ---`))
	assert.Assert(t, !strings.Contains(script, `"60000"`))
}

func TestPrepareLabConfigScriptAcceptsSupportedVaultAddresses(t *testing.T) {
	req := LabConfigRequest{
		ReplaceExisting:      true,
		MetalLBInternalRange: "192.168.49.200-192.168.49.220",
		MetalLBExternalRange: "192.168.49.221-192.168.49.230",
		SchedulableNodes:     1,
		PostgresReplicas:     1,
		VaultReplicas:        1,
	}
	script, err := buildPrepareLabConfigScript(
		req,
		"/srv/nico/infra-controller",
		"/srv/nico/infra-controller-dante-lab",
		"nico-spark1-lab",
	)
	if err != nil {
		t.Fatal(err)
	}

	start := strings.Index(script, "absolute_dns_replacements = {")
	assert.Assert(t, start >= 0)
	loopMarker := "for relative, replacements in absolute_dns_replacements.items():"
	loopOffset := strings.Index(script[start:], loopMarker)
	assert.Assert(t, loopOffset >= 0)
	endMarker := "    path.write_text(content)\n"
	endOffset := strings.Index(script[start+loopOffset:], endMarker)
	assert.Assert(t, endOffset >= 0)

	definitions := script[start : start+loopOffset]
	rewriteLoop := script[start+loopOffset : start+loopOffset+endOffset+len(endMarker)]
	for name, prerequisiteVaultAddress := range map[string]string{
		"legacy short name": `address: "https://vault.vault:8200"`,
		"service FQDN":      `address: "https://vault.vault.svc.cluster.local:8200"`,
		"absolute FQDN":     `address: "https://vault.vault.svc.cluster.local.:8200"`,
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			python := "from pathlib import Path\nimport sys\nroot = Path(sys.argv[1])\n" + definitions + `
for relative, replacements in absolute_dns_replacements.items():
    path = root / relative
    path.parent.mkdir(parents=True, exist_ok=True)
    values = list(replacements)
    if relative == 'helm/charts/nico-flow/values.yaml':
        values.remove('address: https://vault.vault:8200')
    if relative == 'helm-prereqs/values/nico-prereqs-dynamic.yaml.gotmpl':
        values = [value for value in values if not value.startswith('address: "https://vault.vault')]
        values.append('` + prerequisiteVaultAddress + `')
    path.write_text('\n'.join(values))
` + rewriteLoop
			output, err := exec.Command("python3", "-c", python, root).CombinedOutput()
			assert.NilError(t, err, string(output))

			flowValues, err := os.ReadFile(filepath.Join(root, "helm/charts/nico-flow/values.yaml"))
			assert.NilError(t, err)
			assert.Assert(t, !strings.Contains(string(flowValues), "address: https://vault.vault"))
			assert.Assert(t, strings.Contains(
				string(flowValues),
				"host: nico-pg-cluster.postgres.svc.cluster.local.",
			))

			prerequisiteValues, err := os.ReadFile(filepath.Join(
				root,
				"helm-prereqs/values/nico-prereqs-dynamic.yaml.gotmpl",
			))
			assert.NilError(t, err)
			assert.Assert(t, strings.Contains(
				string(prerequisiteValues),
				`address: "https://vault.vault.svc.cluster.local.:8200"`,
			))
		})
	}
}

func TestBuildImagesRejectsUnsupportedTarget(t *testing.T) {
	_, err := NewClient().BuildImages(BuildImagesRequest{Target: "bootstrap"})
	assert.ErrorContains(t, err, "images, images-all, or images-arm64")
}

func TestNormalizeImageArchitecture(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{name: "x86 uname", input: "x86_64\n", expected: "amd64"},
		{name: "ARM uname", input: "aarch64\n", expected: "arm64"},
		{name: "Docker amd64", input: "amd64", expected: "amd64"},
		{name: "Docker arm64", input: "arm64", expected: "arm64"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			actual, err := normalizeImageArchitecture(test.input)
			assert.NilError(t, err)
			assert.Equal(t, actual, test.expected)
		})
	}
}

func TestNormalizeImageArchitectureRejectsUnsupportedArchitecture(t *testing.T) {
	_, err := normalizeImageArchitecture("riscv64\n")
	assert.ErrorContains(t, err, "unsupported remote architecture")
}

func TestBuildImagesRequiresDedicatedBuilder(t *testing.T) {
	_, err := NewClient().BuildImages(BuildImagesRequest{
		SourcePath: "/srv/nico", Target: "images", Registry: "spark:5000/nico", Tag: "test",
	})
	assert.ErrorContains(t, err, "builder name")
}

func TestBuildImagesValidatesRequiredConfiguration(t *testing.T) {
	client := NewClient()
	_, err := client.BuildImages(BuildImagesRequest{
		Target: "images", Registry: "registry.example/nico", Tag: "abc123", BuilderName: "dante-nico",
	})
	assert.ErrorContains(t, err, "source path")
	_, err = client.BuildImages(BuildImagesRequest{
		SourcePath: "/srv/nico", Target: "images", Registry: "https://registry.example/nico", Tag: "abc123", BuilderName: "dante-nico",
	})
	assert.ErrorContains(t, err, "URL scheme")
	_, err = client.BuildImages(BuildImagesRequest{
		SourcePath: "/srv/nico", Target: "images", Registry: "registry.example/nico", Tag: "bad tag", BuilderName: "dante-nico",
	})
	assert.ErrorContains(t, err, "whitespace or slashes")
}

func TestBuildImagesDryRunUsesDetectedRemoteArchitecture(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })

	result, err := NewClient().BuildImages(BuildImagesRequest{
		SourcePath:          "/srv/nico/infra-controller",
		Registry:            "spark:5000/nico",
		Tag:                 "test",
		Target:              "images",
		BuilderName:         "dante-nico-test",
		IncludeMachineATron: false,
	})
	assert.NilError(t, err)
	assert.Equal(t, result.SourcePath, "/srv/nico/infra-controller")
	assert.Equal(t, result.Architecture, "remote")
	assert.Assert(t, !slices.Contains(result.Images, "machine-a-tron"))
}

func TestBuildImagesDryRunIncludesMachineATron(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })

	result, err := NewClient().BuildImages(BuildImagesRequest{
		SourcePath: "/srv/nico/infra-controller", Registry: "spark:5000/nico", Tag: "test",
		Target: "images", BuilderName: "dante-nico-test", IncludeMachineATron: true,
	})
	assert.NilError(t, err)
	assert.Assert(t, slices.Contains(result.Images, "machine-a-tron"))
	assert.DeepEqual(t, machineATronBuildArgs("dante-nico-test", "crates/machine-a-tron/Dockerfile", "spark:5000/nico/machine-a-tron:test", "arm64"), []string{
		"docker", "buildx", "build", "--builder", "dante-nico-test", "--platform", "linux/arm64",
		"--file", "crates/machine-a-tron/Dockerfile", "--push", "--tag", "spark:5000/nico/machine-a-tron:test", ".",
	})
}

func TestRenderBuildImagesScriptIncludesMachineATronInsideSharedTimeout(t *testing.T) {
	req := BuildImagesRequest{
		Registry: "spark:5000/nico", Tag: "test", Target: "images",
		RegistryInsecure: true, IncludeMachineATron: true,
	}
	script := renderBuildImagesScript(req, "/srv/nico/infra-controller", "dante-nico-test", "spark:5000", 7200, "arm64",
		buildImagesMakeArgs(req, "arm64"))
	commands := renderBuildImagesCommands(req, "/srv/nico/infra-controller", "dante-nico-test", "spark:5000", "arm64",
		buildImagesMakeArgs(req, "arm64"))
	command := exec.Command("bash", "-n")
	command.Stdin = strings.NewReader(commands)
	output, err := command.CombinedOutput()
	assert.NilError(t, err, string(output))
	assert.Assert(t, strings.HasPrefix(script, "timeout 7200s bash -c "))
	assert.Assert(t, strings.Contains(commands, "/srv/nico/infra-controller/crates/machine-a-tron/Dockerfile"))
	assert.Assert(t, strings.Contains(commands, "/run/systemd/resolve/resolv.conf"))
	assert.Assert(t, strings.Contains(commands, "[dns]"))
	assert.Assert(t, strings.Contains(commands, "BuildKit cannot resolve deb.debian.org after 5 attempts"))
	assert.Assert(t, strings.Contains(commands, "Docker Hub rate limited BuildKit after 5 attempts"))
	assert.Assert(t, strings.Contains(commands, `retry_delay=$((30 << (dns_attempt - 1)))`))
	assert.Assert(t, strings.Contains(commands, `docker buildx build --builder "${builder_name}" --progress plain --network default -`))
	makeIndex := strings.Index(commands, "make ")
	dnsPreflightIndex := strings.Index(commands, "dns_preflight_dockerfile=")
	machineATronIndex := strings.Index(commands, "linux/arm64")
	assert.Assert(t, makeIndex >= 0)
	assert.Assert(t, dnsPreflightIndex >= 0)
	assert.Assert(t, dnsPreflightIndex < makeIndex)
	assert.Assert(t, machineATronIndex > makeIndex)
}

func TestBuildkitPreflightBacksOffExponentiallyForDockerHubRateLimit(t *testing.T) {
	dir := t.TempDir()
	docker := filepath.Join(dir, "docker")
	sleep := filepath.Join(dir, "sleep")
	attempts := filepath.Join(dir, "attempts")
	delays := filepath.Join(dir, "delays")
	assert.NilError(t, os.WriteFile(docker, []byte(`#!/usr/bin/env bash
attempt="$(cat "${DANTE_ATTEMPTS}" 2>/dev/null || echo 0)"
attempt=$((attempt + 1))
printf '%s\n' "${attempt}" >"${DANTE_ATTEMPTS}"
if [ "${attempt}" -lt 3 ]; then
  echo 'unexpected status: 429 Too Many Requests' >&2
  exit 1
fi
`), 0o755))
	assert.NilError(t, os.WriteFile(sleep, []byte(`#!/usr/bin/env bash
printf '%s\n' "$1" >>"${DANTE_DELAYS}"
`), 0o755))

	preflightLog := filepath.Join(dir, "preflight.log")
	script := "set -euo pipefail\nbuilder_name=test\npreflight_log=" + shellQuote(preflightLog) +
		"\n" + validateBuildkitDNSScript
	command := exec.Command("bash", "-c", script)
	command.Env = append(os.Environ(),
		"PATH="+dir+":"+os.Getenv("PATH"),
		"DANTE_ATTEMPTS="+attempts,
		"DANTE_DELAYS="+delays,
	)
	output, err := command.CombinedOutput()
	assert.NilError(t, err, string(output))
	delayLog, err := os.ReadFile(delays)
	assert.NilError(t, err)
	assert.Equal(t, string(delayLog), "30\n60\n")
}

func TestRenderBuildImagesScriptOmitsMachineATronWhenDisabled(t *testing.T) {
	req := BuildImagesRequest{
		Registry: "spark:5000/nico", Tag: "test", Target: "images", IncludeMachineATron: false,
	}
	script := renderBuildImagesScript(req, "/srv/nico", "dante-nico-test", "spark:5000", 7200, "amd64",
		buildImagesMakeArgs(req, "amd64"))
	assert.Assert(t, !strings.Contains(script, "machine-a-tron"))
}

func TestBuildImagesMakeArgsUseArchitectureOnlyForServiceImages(t *testing.T) {
	for _, architecture := range []string{"amd64", "arm64"} {
		request := BuildImagesRequest{
			Registry: "nico-host:5000/nico", Tag: "test",
		}
		request.Target = "images"
		serviceArgs := strings.Join(buildImagesMakeArgs(request, architecture), " ")
		assert.Assert(t, strings.Contains(serviceArgs, "IMAGE_ARCHES="+architecture))
		assert.Assert(t, strings.Contains(serviceArgs, "NICO_ARCHES="+architecture))
	}

	request := BuildImagesRequest{
		Registry: "nico-host:5000/nico", Tag: "test",
	}
	request.Target = "images-all"
	allArgs := strings.Join(buildImagesMakeArgs(request, "arm64"), " ")
	assert.Assert(t, !strings.Contains(allArgs, "IMAGE_ARCHES="))
	assert.Assert(t, !strings.Contains(allArgs, "NICO_ARCHES="))
}

func TestConfigureRegistryTrustDryRunDoesNotCreateTargetDirectory(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })
	targetDir := filepath.Join(t.TempDir(), "not-created")

	_, err := NewClient().ConfigureRegistryTrust(RegistryTrustRequest{
		Endpoint:   "nico-host-1:5000",
		Insecure:   true,
		TargetPath: filepath.Join(targetDir, "registries.yaml"),
	})
	assert.NilError(t, err)
	_, err = os.Stat(targetDir)
	assert.Assert(t, os.IsNotExist(err))
}

func TestDeployMicrok8sRejectsInvalidProxyMode(t *testing.T) {
	_, err := NewClient().DeployMicrok8s(Microk8sRequest{ProxyMode: "userspace"})
	assert.ErrorContains(t, err, "unsupported kube-proxy mode")
}

func TestDeployMicrok8sOwnsMultusReadiness(t *testing.T) {
	for _, required := range []string{
		"microk8s addons repo list",
		"microk8s enable community",
		"microk8s enable multus",
		"rollout status daemonset/kube-multus-ds",
		"/var/snap/microk8s/current/args/cni-network/00-multus.conf",
		"DANTE_NICO_MULTUS_STATUS=Ready",
	} {
		assert.Assert(t, strings.Contains(enableMicrok8sMultusScript, required), "missing Multus readiness contract %q", required)
	}
	rolloutIndex := strings.Index(enableMicrok8sMultusScript, "rollout status daemonset/kube-multus-ds")
	configIndex := strings.Index(enableMicrok8sMultusScript, "00-multus.conf")
	readyIndex := strings.Index(enableMicrok8sMultusScript, "DANTE_NICO_MULTUS_STATUS=Ready")
	assert.Assert(t, rolloutIndex >= 0 && configIndex > rolloutIndex && readyIndex > configIndex,
		"Multus readiness checks are not ordered safely")
}

func TestDeployMicrok8sDryRun(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })

	result, err := NewClient().DeployMicrok8s(Microk8sRequest{
		InstallIfMissing:  true,
		Channel:           "1.32/stable",
		ProxyMode:         "iptables",
		EnableDNS:         true,
		EnableHostpath:    true,
		EnsureSchedulable: true,
		InsecureRegistries: []string{
			"nico-host-1:5000",
		},
		KubeconfigPath: "/home/devtech1/.kube/config",
	})
	assert.NilError(t, err)
	assert.Equal(t, result.Channel, "1.32/stable")
	assert.Equal(t, result.ContainerRuntime, "containerd")
	assert.Equal(t, result.KubeconfigPath, "/home/devtech1/.kube/config")
	assert.Equal(t, result.Status, "dry-run")
}

func TestExportMicrok8sKubeconfigDryRunDoesNotWriteCredentials(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })
	outputPath := filepath.Join(t.TempDir(), "spark1-microk8s.yaml")

	result, err := NewClient().ExportMicrok8sKubeconfig(KubeconfigExportRequest{
		SudoPassword: "not-recorded",
		OutputPath:   outputPath,
	})

	assert.NilError(t, err)
	assert.Equal(t, result.OutputPath, outputPath)
	assert.Equal(t, result.CurrentContext, "microk8s")
	assert.Equal(t, result.Server, "https://127.0.0.1:16443")
	_, err = os.Stat(outputPath)
	assert.Assert(t, os.IsNotExist(err))
}

func TestKubeconfigMetadata(t *testing.T) {
	contextName, server, err := kubeconfigMetadata([]byte(`
apiVersion: v1
clusters:
  - cluster:
      server: https://192.168.7.198:16443
    name: microk8s-cluster
current-context: microk8s
`))

	assert.NilError(t, err)
	assert.Equal(t, contextName, "microk8s")
	assert.Equal(t, server, "https://192.168.7.198:16443")
}

func TestWritePrivateFileReplacesOutputWithOwnerOnlyPermissions(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "spark1-microk8s.yaml")
	assert.NilError(t, os.WriteFile(outputPath, []byte("old"), 0644))

	assert.NilError(t, writePrivateFile(outputPath, []byte("new")))

	content, err := os.ReadFile(outputPath)
	assert.NilError(t, err)
	assert.Equal(t, string(content), "new")
	info, err := os.Stat(outputPath)
	assert.NilError(t, err)
	assert.Equal(t, info.Mode().Perm(), os.FileMode(0600))
}

func TestDestroyMicrok8sRequiresConfirmation(t *testing.T) {
	_, err := NewClient().DestroyMicrok8s(DestroyMicrok8sRequest{Reset: true})
	assert.ErrorContains(t, err, "confirm: true")
}

func TestDestroyRejectsUnsafeSourceRemovalPath(t *testing.T) {
	_, err := NewClient().Destroy(DestroyRequest{
		Confirm: true, RemoveSource: true, SourcePath: "/",
	})
	assert.ErrorContains(t, err, "non-root absolute path")
}

func TestDestroyRequiresExactImageRepositoryPrefix(t *testing.T) {
	_, err := NewClient().Destroy(DestroyRequest{
		Confirm: true, RemoveImages: true, ImageRepositoryPrefix: "spark:5000/nico*",
	})
	assert.ErrorContains(t, err, "exact image_repository_prefix")
}

func TestDestroyCleanRoomDryRun(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })

	result, err := NewClient().Destroy(DestroyRequest{
		Confirm: true, SourcePath: "/home/devtech2/nico/infra-controller-fork",
		LabSourcePath: "/home/devtech2/nico/infra-controller-fork-dante-lab",
		RemoveSource:  true, RemoveImages: true,
		ImageRepositoryPrefix: "nico-host-2:5000/nico", RemoveBuildCache: true,
		BuildCacheBuilder: "dante-nico-spark2",
		BuildCacheFilter:  "description~=nico|infra-controller",
	})
	assert.NilError(t, err)
	assert.Equal(t, result.RemovedLabSource, true)
	assert.Equal(t, result.RemovedSource, true)
	assert.Equal(t, result.RemovedImages, 1)
	assert.Equal(t, result.PrunedBuildCache, true)
}

func TestDestroyMicrok8sDryRun(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })

	result, err := NewClient().DestroyMicrok8s(DestroyMicrok8sRequest{
		Confirm: true, Reset: true, RemoveSnap: true,
	})
	assert.NilError(t, err)
	assert.Equal(t, result.Reset, true)
	assert.Equal(t, result.SnapRemoved, true)
}

func TestDestroyRegistryRequiresNamedVolume(t *testing.T) {
	_, err := NewClient().DestroyRegistry(DestroyRegistryRequest{
		Confirm: true, Name: "nico-registry", RemoveDataVolume: true,
	})
	assert.ErrorContains(t, err, "requires data_volume")
}

func TestDestroyRegistryDryRunRemovesExplicitVolume(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })

	result, err := NewClient().DestroyRegistry(DestroyRegistryRequest{
		Confirm: true, Name: "nico-registry", DataVolume: "nico-registry-data", RemoveDataVolume: true,
	})
	assert.NilError(t, err)
	assert.Equal(t, result.Removed, true)
	assert.Equal(t, result.DataVolumeRemoved, true)
}
