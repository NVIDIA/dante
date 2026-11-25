// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestResolveStratumSIMRedfishProxyImage(t *testing.T) {
	previous := exec.DefaultExecMode
	exec.DefaultExecMode = "standard"
	t.Cleanup(func() { exec.DefaultExecMode = previous })
	digestImage := "registry.example/custom/proxy@sha256:" + strings.Repeat("a", 64)
	for _, tc := range []struct {
		name, override, registry, tag, architecture, want, errorContains string
	}{
		{name: "arm64 build", registry: "arm-host:5000/nico", tag: "revision1", architecture: "arm64", want: "arm-host:5000/nico/nico-runtime-container:revision1-arm64"},
		{name: "amd64 build", registry: "x86-host:5000/nico", tag: "revision2", architecture: "amd64", want: "x86-host:5000/nico/nico-runtime-container:revision2-amd64"},
		{name: "normalized build", registry: " registry.example/team/ ", tag: " revision3 ", architecture: "amd64", want: "registry.example/team/nico-runtime-container:revision3-amd64"},
		{name: "standalone override", override: "registry.example/custom/proxy:v1", want: "registry.example/custom/proxy:v1"},
		{name: "override wins", override: digestImage, registry: "ignored", tag: "latest", architecture: "invalid", want: digestImage},
		{name: "missing result", errorContains: "completed build-nico-images result"},
		{name: "missing registry", tag: "revision1", architecture: "arm64", errorContains: "completed build-nico-images result"},
		{name: "missing tag", registry: "registry.example/nico", architecture: "arm64", errorContains: "completed build-nico-images result"},
		{name: "missing architecture", registry: "registry.example/nico", tag: "revision1", errorContains: "completed build-nico-images result"},
		{name: "invalid architecture", registry: "registry.example/nico", tag: "revision1", architecture: "riscv64", errorContains: "supported build architecture"},
		{name: "dry-run placeholder rejected live", registry: "registry.example/nico", tag: "revision1", architecture: "remote", errorContains: "supported build architecture"},
		{name: "latest build", registry: "registry.example/nico", tag: "latest", architecture: "arm64", errorContains: "versioned tag"},
		{name: "invalid tag", registry: "registry.example/nico", tag: "bad/tag", architecture: "arm64", errorContains: "versioned tag"},
		{name: "registry URL", registry: "https://registry.example/nico", tag: "revision1", architecture: "arm64", errorContains: "valid build registry"},
		{name: "untagged override", override: "registry.example/proxy", errorContains: "invalid StratumSIM redfish_proxy_image"},
		{name: "latest override", override: "registry.example/proxy:latest", errorContains: "invalid StratumSIM redfish_proxy_image"},
		{name: "override URL", override: "https://registry.example/proxy:v1", errorContains: "without a URL scheme"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			image, err := ResolveStratumSIMRedfishProxyImage(tc.override, tc.registry, tc.tag, tc.architecture)
			if tc.errorContains != "" {
				assert.ErrorContains(t, err, tc.errorContains)
				assert.Equal(t, image, "")
				return
			}
			assert.NilError(t, err)
			assert.Equal(t, image, tc.want)
		})
	}
}

func TestResolveStratumSIMCachedRedfishProxyImage(t *testing.T) {
	for _, tc := range []struct {
		name, endpoint, architecture, want, failure string
		images                                      []string
	}{
		{name: "arm cached", endpoint: "http://registry.example:5000", architecture: "arm64", images: []string{"nico/nico:revision1", "nico/nico-rest-api:revision1"}, want: "registry.example:5000/nico/nico-runtime-container:revision1-arm64"},
		{name: "nested amd cached", endpoint: "https://registry.example", architecture: "amd64", images: []string{"team/nico/nico:revision2"}, want: "registry.example/team/nico/nico-runtime-container:revision2-amd64"},
		{name: "absent", endpoint: "http://registry.example", architecture: "arm64", failure: "registry-verified NICo core"},
		{name: "ambiguous", endpoint: "http://registry.example", architecture: "arm64", images: []string{"nico/nico:rev1", "nico/nico:rev2"}, failure: "ambiguous"},
		{name: "no architecture", endpoint: "http://registry.example", images: []string{"nico/nico:rev1"}, failure: "completed build"},
		{name: "credentials", endpoint: "https://user:password@registry.example", failure: "validated registry endpoint"},
		{name: "latest", endpoint: "http://registry.example", architecture: "arm64", images: []string{"nico/nico:latest"}, failure: "versioned tag"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			image, err := ResolveStratumSIMCachedRedfishProxyImage(tc.endpoint, tc.images, tc.architecture)
			if tc.failure != "" {
				assert.ErrorContains(t, err, tc.failure)
				return
			}
			assert.NilError(t, err)
			assert.Equal(t, image, tc.want)
		})
	}
}

func TestStratumSIMManifestDefinesSingleSecureServiceBackedInstance(t *testing.T) {
	req := normalizeStratumSIMRequest(StratumSIMRequest{
		Image:             "spark-devtech2:5000/dante/stratumsim:v0.2.0-rc10-arm64",
		RedfishProxyImage: "spark-devtech2:5000/nico/nico-runtime-container:sha-arm64",
		EnableRedfish:     true,
	})
	manifest, err := stratumSIMManifest(req)
	assert.NilError(t, err)
	text := string(manifest)

	for _, expected := range []string{
		"name: stratumsim", "namespace: stratumsim", "replicas: 1",
		"image: spark-devtech2:5000/dante/stratumsim:v0.2.0-rc10-arm64",
		"imagePullPolicy: IfNotPresent", `host: "0.0.0.0"`, "port: 8088",
		"path: /api/v1/health", "runAsNonRoot: true", "runAsUser: 10001",
		"fsGroup: 10001", "allowPrivilegeEscalation: false", "protocol: UDP", "emptyDir: {}",
		"name: redfish", "containerPort: 10000", "port: 10000",
		"name: redfish-path-proxy", "containerPort: 10001", "targetPort: redfish-proxy",
		"name: bmc-identity-proxy", "bmc-proxy.py", "proxy_pass http://127.0.0.1:10002",
		"image: spark-devtech2:5000/nico/nico-runtime-container:sha-arm64",
		"rewrite ^(.+)/+$ $1 last;", "exec nginx",
		`sub_filter '"Vendor":"ami"' '"Vendor":"AMI"'`,
		`sub_filter '"FirmwareVersion":"1.0.0"' '"FirmwareVersion":"1.0.0","DateTime":"$time_iso8601","DateTimeLocalOffset":"+00:00"'`,
		`proxy_set_header Accept-Encoding ""`,
		`proxy_set_header If-Match ""`,
		`location = /redfish/v1/Systems/DGX/Bios/SD`,
		`location = /redfish/v1/Systems/DGX/Bios/Settings`,
		`proxy_pass http://127.0.0.1:10002`,
		`location = /redfish/v1/Systems/DGX/EthernetInterfaces`,
		`location = /redfish/v1/Systems/DGX/EthernetInterfaces/EthernetInterface0`,
		`location = /redfish/v1/Systems/DGX/BootOptions/Boot0001`,
		`"MACAddress":"02:00:00:00:20:01"`,
		`"BootOrder":["Boot0001"]`,
		`"Boot":{"BootOptions":{"@odata.id":"/redfish/v1/Systems/DGX/BootOptions"}`,
		`"DisplayName":"UEFI HTTP IPv4 (MAC:02:00:00:00:20:01)"`,
		`location = /redfish/v1/Managers/bmc/HostInterfaces/Self`,
		`location = /redfish/v1/Managers/bmc/Actions/Manager.Reset`,
		`location = /redfish/v1/Systems/DGX/Actions/ComputerSystem.Reset`,
		`"InterfaceEnabled":true`,
	} {
		assert.Assert(t, strings.Contains(text, expected), expected)
	}
}

func TestStratumSIMNICoConfigurationUsesDeterministicDGXProfile(t *testing.T) {
	req := normalizeStratumSIMRequest(StratumSIMRequest{EnableRedfish: true})
	configuration, err := stratumSIMNICoConfiguration(req)
	assert.NilError(t, err)
	text := string(configuration)
	for _, expected := range []string{`"label":"nico-dgx-h100"`, `"type":"dgx-h100"`, `"type":"Redfish"`, `"port":10000`} {
		assert.Assert(t, strings.Contains(text, expected), expected)
	}
}

func TestObserveStratumSIMNICoIdentityReadsRedfishProxy(t *testing.T) {
	const serial = "STRATUMSIM-SYS-NICO-DGX-H100-DGX-C3B714BE3A0F6878"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/api/v1/management-networks" {
			_, _ = w.Write([]byte(`{"success":true,"data":{"networks":[]}}`))
			return
		}
		assert.Equal(t, req.URL.Path, "/api/v1/simulators/nico-dgx-h100/redfish-proxy")
		switch req.URL.Query().Get("path") {
		case "/redfish/v1/Managers/bmc/EthernetInterfaces/eth0":
			_, _ = w.Write([]byte(`{"MACAddress":"AA:BB:CC:DD:EE:01"}`))
		case "/redfish/v1/Systems/DGX":
			_, _ = w.Write([]byte(`{"SerialNumber":"` + serial + `"}`))
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(server.Close)
	identity, err := NewClient("").ObserveStratumSIMNICoIdentity(server.URL, "nico-dgx-h100", 0)
	assert.NilError(t, err)
	assert.Equal(t, identity.BMCMACAddress, "AA:BB:CC:DD:EE:01")
	assert.Equal(t, identity.ChassisSerialNumber, serial)
	assert.Equal(t, identity.ExpectedSerialNumber, nicoExpectedMachineSerial(serial))
}

func TestNICoExpectedMachineSerialBoundsLongStratumSIMIdentity(t *testing.T) {
	serial := "STRATUMSIM-SYS-NICO-DGX-H100-DGX-C3B714BE3A0F6878"
	assert.Equal(t, stratumSIMDGXSystemSerial("nico-dgx-h100"), serial)

	assert.Equal(t, nicoExpectedMachineSerial(serial), "DANTE-STRATUM-690bc2c048cd48e9")
	assert.Assert(t, len(nicoExpectedMachineSerial(serial)) <= nicoExpectedMachineSerialMaxLength)
}

func TestObserveStratumSIMIdentityUsesNativeBMCInsteadOfBootProjection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/api/v1/management-networks":
			_, _ = w.Write([]byte(`{"success":true,"data":{"networks":[{"label":"dante-bmc"}]}}`))
		case "/api/v1/management-networks/dante-bmc/leases":
			_, _ = w.Write([]byte(`{"success":true,"data":{"leases":[{"equipment":"nico-dgx-h100","interface":"bmc","network":"dante-bmc","mac":"AA:BB:CC:DD:EE:01","state":"static_bound","source":"static"}]}}`))
		default:
			if req.URL.Query().Get("path") == "/redfish/v1/Systems/DGX" {
				_, _ = w.Write([]byte(`{"SerialNumber":"test-serial"}`))
			} else {
				_, _ = w.Write([]byte(`{"MACAddress":"02:00:00:00:20:01"}`))
			}
		}
	}))
	t.Cleanup(server.Close)
	identity, err := NewClient("").ObserveStratumSIMNICoIdentity(server.URL, "nico-dgx-h100", 0)
	assert.NilError(t, err)
	assert.Equal(t, identity.BMCMACAddress, "AA:BB:CC:DD:EE:01")
}

func TestStratumSIMExpectedMachineWaitRetriesProjectionNotMutation(t *testing.T) {
	reads := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, req.Method, http.MethodGet)
		reads++
		if reads == 1 {
			http.NotFound(w, req)
			return
		}
		_, _ = w.Write([]byte(`{"id":"expected"}`))
	}))
	t.Cleanup(server.Close)
	session := newTestMachineFlowSession(t, testMachineFlowSession{client: newTestLifecycleHTTPClient(server.Client(), false), token: "test", req: nico.LifecycleRequest{BaseURL: server.URL, Organization: "test"}})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	expected, err := session.WaitForStratumSIMExpectedMachine(ctx, "expected", time.Millisecond)
	assert.NilError(t, err)
	assert.Equal(t, expected.ID, "expected")
	assert.Equal(t, reads, 2)
}

func TestStratumSIMManifestURLUsesSparkRegistry(t *testing.T) {
	url, host, err := stratumSIMManifestURL("spark-devtech2:5000/dante/stratumsim:v0.2.0-rc10-arm64", true)
	assert.NilError(t, err)
	assert.Equal(t, host, "spark-devtech2:5000")
	assert.Equal(t, url, "http://spark-devtech2:5000/v2/dante/stratumsim/manifests/v0.2.0-rc10-arm64")
}

func TestStratumSIMEndpointForwardUsesServiceAndHealthPath(t *testing.T) {
	spec := stratumSIMEndpointForwardSpec(normalizeStratumSIMEndpointForwardRequest(StratumSIMEndpointForwardRequest{}))
	script := endpointForwardStartShell(spec, true)

	assert.Equal(t, spec.namespace, "stratumsim")
	assert.Equal(t, spec.resource, "svc/stratumsim")
	assert.Equal(t, spec.localPort, 18089)
	assert.Assert(t, strings.Contains(script, `health_path='/api/v1/health'`))
	assert.Assert(t, strings.Contains(script, `--address 127.0.0.1`))
}

func TestDeployAndDestroyStratumSIMSupportDryRun(t *testing.T) {
	previous := exec.DefaultExecMode
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = previous })
	client := NewRemoteClient(nil, "/tmp/kubeconfig")

	result, err := client.DeployStratumSIM(StratumSIMRequest{
		Image:             "spark-devtech2:5000/dante/stratumsim:v0.2.0-rc10-arm64",
		RedfishProxyImage: "spark-devtech2:5000/nico/nico-runtime-container:sha-arm64",
		EnableRedfish:     true,
		RegistryInsecure:  true,
	})
	assert.NilError(t, err)
	assert.Equal(t, result.InClusterEndpoint, "http://stratumsim.stratumsim.svc.cluster.local:8088")
	assert.NilError(t, client.StartStratumSIMEndpointForward(StratumSIMEndpointForwardRequest{}))
	assert.NilError(t, client.StopStratumSIMEndpointForward(StratumSIMEndpointForwardRequest{}))
	destroyed, err := client.DestroyStratumSIM(DestroyStratumSIMRequest{Confirm: true})
	assert.NilError(t, err)
	assert.Assert(t, destroyed.Removed)
}

func TestCheckStratumSIMHealthRequiresLoopbackAndHealthyResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, req.URL.Path, "/api/v1/health")
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)

	assert.NilError(t, NewClient("").CheckStratumSIMHealth(server.URL, 0))
	assert.ErrorContains(t, NewClient("").CheckStratumSIMHealth("http://example.com:8088", 0), "loopback")
}
