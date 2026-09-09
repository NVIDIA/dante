// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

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
	session := &MachineFlowSession{client: NewLifecycleHTTPClient(server.Client(), false), token: "test", req: LifecycleRequest{BaseURL: server.URL, Organization: "test"}}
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
