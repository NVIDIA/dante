// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
	"gopkg.in/yaml.v3"
	"io"
	"net/netip"
	"strings"
)

func imageValues(repo, tag, issuer string) map[string]any {
	return map[string]any{"image": map[string]any{"repository": repo, "tag": tag}, "certificate": map[string]any{"issuerRef": map[string]any{"kind": "ClusterIssuer", "name": issuer, "group": "cert-manager.io"}}}
}
func siteImages(r factorytypes.SiteRequest, repo, tag string) map[string]any {
	v := imageValues(repo, tag, r.CertificateIssuer)
	pulls := []any{}
	for _, name := range r.ImagePullSecrets {
		pulls = append(pulls, map[string]any{"name": name})
	}
	v["imagePullSecrets"] = pulls
	return v
}
func coreTOML(r factorytypes.SiteRequest) string {
	r = siteNetworkDefaults(r)
	if r.RackProductFamily == "" {
		r.RackProductFamily = "vrnvl72"
	}
	if r.RackHardwareTopology == "" {
		r.RackHardwareTopology = "vr_nvl72r1_c2g4_topology"
	}
	if r.RackProfileID == "" {
		r.RackProfileID = "VRNVL72_DS9"
	}
	if r.RackComputeCount == 0 {
		r.RackComputeCount = 18
	}
	if r.RackSwitchCount == 0 {
		r.RackSwitchCount = 9
	}
	if r.RackPowerShelfCount == 0 {
		r.RackPowerShelfCount = 8
	}

	admin, _ := netip.ParsePrefix(r.AdminNetwork)
	h, _ := netip.ParsePrefix(r.LoopbackNetwork)
	last := h.Addr()
	for i := 0; i < (1<<(32-h.Bits()))-2; i++ {
		last = last.Next()
	}
	powerShelfVendor := "nvidia"
	if r.SimulationProbeImage != "" && r.RackProductFamily == "gb200" {
		// The selected GB200 simulator models a Lite-On shelf. RMS dispatches
		// power operations from this descriptor, not from the compute vendor.
		powerShelfVendor = "liteon"
	}
	config := fmt.Sprintf(`sitename = %q
initial_domain_name = %q
attestation_enabled = false
tpm_required = false
dhcp_servers = []
route_servers = []
enable_route_servers = false
site_fabric_prefixes = [%q]
initial_dpu_agent_upgrade_policy = "off"
[site_explorer]
create_machines = true
create_switches = true
create_power_shelves = true
run_interval = "30s"
explorations_per_run = 500
concurrent_explorations = 64
machines_created_per_run = 100
switches_created_per_run = 50
power_shelves_created_per_run = 50
[pools.lo-ip]
type = "ipv4"
ranges = [{ start = %q, end = %q }]
[pools.fnn-asn]
type = "integer"
ranges = [{ start = "4200000000", end = "4200004095" }]
[networks.admin]
type = "admin"
prefix = %q
gateway = %q
mtu = 1500
reserve_first = 2
[pools.vlan-id]
type = "integer"
ranges = [{ start = "2000", end = "2099" }]
[pools.vni]
type = "integer"
ranges = [{ start = "1024500", end = "1030000" }]
[pools.vpc-vni]
type = "integer"
ranges = [{ start = "1000", end = "1999" }]
[rms]
api_url = %q
enforce_tls = false
[component_manager]
compute_tray_backend = "rms"
nv_switch_backend = "rms"
power_shelf_backend = "rms"
[rack_profiles.%q]
product_family = %q
rack_hardware_topology = %q
[rack_profiles.%q.rack_capabilities.compute]
vendor = "nvidia"
count = %d
[rack_profiles.%q.rack_capabilities.switch]
vendor = "nvidia"
count = %d
[rack_profiles.%q.rack_capabilities.power_shelf]
vendor = %q
count = %d
`, r.SiteName, r.Name+".local", r.FabricNetwork, h.Addr().Next().String(), last.String(), r.AdminNetwork, admin.Addr().Next().String(), r.RMSAddress, r.RackProfileID, r.RackProductFamily, r.RackHardwareTopology, r.RackProfileID, r.RackComputeCount, r.RackProfileID, r.RackSwitchCount, r.RackProfileID, powerShelfVendor, r.RackPowerShelfCount)
	if r.RackProductFamily == "gb200" {
		// The prepared GB200 NVOS 25.02.2553 profile has no gNMI mTLS child.
		config += `[switch_state_controller]
switch_mtls_services = ["nvue_api", "scale_up_fabric_telemetry", "scale_up_fabric_manager"]
`
	}
	if (r.RackProfileID == "WORKSHOP_3_1_1" || r.SimulationProbeImage != "") && r.RackProductFamily == "gb200" {
		config += workshopBlueField3FirmwareTOML
		config += workshopFNNTOML
	}
	if r.SimulationProbeImage != "" {
		registry := strings.Split(r.SimulationProbeImage, "/")[0]
		config += fmt.Sprintf("\n[machine_validation_config]\nenabled = true\napproved_plugin_registries = [%q]\nallowed_plugin_types = [\"container\"]\nallow_privileged_plugins = false\nallow_full_host_plugins = false\n", registry)
	}

	return config
}
func (c Client) deployCore(ctx context.Context, r factorytypes.SiteRequest, vault any) error {
	core := r.Name + "-api"
	host := core + "." + r.Name + ".svc.cluster.local"
	values := map[string]any{"global": siteImages(r, r.CoreRepository, r.CoreTag), "nameOverride": core, "hostname": host, "legacyAlias": map[string]any{"enabled": false}, "bmcProxy": map[string]any{"enabled": false}, "auth": map[string]any{"additionalIssuerCns": []any{"site-root"}}, "certificate": map[string]any{"extraDnsNames": []any{host}}, "siteConfig": map[string]any{"enabled": true, "nicoApiSiteConfig": coreTOML(r)}, "envFrom": map[string]any{"databaseCredentials": map[string]any{"secretName": r.Name + "-db"}, "databaseConfig": map[string]any{"configMapName": r.Name + "-database-config"}}, "databaseConfig": map[string]any{"DB_HOST": r.Name + "-pg." + r.DatabaseNamespace + ".svc.cluster.local.", "DB_PORT": "5432", "DB_NAME": "nico_simulator"}, "vaultClusterInfo": vault, "resources": map[string]any{"requests": map[string]any{"cpu": "250m", "memory": "1Gi"}, "limits": map[string]any{"cpu": "2", "memory": "8Gi"}}}
	// A Helm upgrade would remove the attached fleet sidecars. Reapplying the same
	// Core is unnecessary; upgrades after enrollment require an explicit workflow.
	prior, e := c.Kube.Get(ctx, r.Name, "deployment", core)
	if e != nil {
		return e
	}
	if prior != nil {
		annotations := obj(obj(prior["metadata"])["annotations"])
		if annotations["meta.helm.sh/release-name"] != r.Name || annotations["meta.helm.sh/release-namespace"] != r.Name {
			return fmt.Errorf("existing Core is not owned by the declared site Helm release")
		}
		cluster, ok := c.Kube.(SiteKubernetes)
		if !ok {
			return fmt.Errorf("cannot reconcile Core without a Helm client")
		}
		raw, err := cluster.Helm(ctx, nil, "status", r.Name, "-n", r.Name, "-o", "json")
		if err != nil {
			return err
		}
		var release map[string]any
		if json.Unmarshal(raw, &release) != nil {
			return fmt.Errorf("invalid Core Helm status")
		}
		if obj(release["info"])["status"] != "deployed" {
			return fmt.Errorf("incomplete Core Helm release; inspect its migration before an explicit recovery")
		}
		matched := false
		for _, raw := range array(obj(obj(obj(prior["spec"])["template"])["spec"])["containers"]) {
			container := obj(raw)
			if container["name"] == core {
				matched = container["image"] == r.CoreRepository+":"+r.CoreTag
			}
		}
		if !matched {
			return fmt.Errorf("existing Core image differs from configuration; explicitly upgrade the owned deployment before rerunning, without replaying its database migration")
		}
		return c.Kube.WaitDeployment(ctx, r.Name, core)
	}
	return c.helm(ctx, r.Name, r.CoreChart, r.Name, values)
}
func (c Client) deployAgent(ctx context.Context, r factorytypes.SiteRequest) error {
	address := r.Name + "-api." + r.Name + ".svc.cluster.local.:1079"
	env := map[string]any{"CLUSTER_ID": r.SiteID, "CORE_GRPC_ADDRESS": address, "CORE_GRPC_SEC_OPT": "2", "CORE_GRPC_CA_CERT_PATH": "/etc/core-grpc/ca.crt", "CORE_GRPC_CLIENT_CERT_PATH": "/etc/core-grpc/tls.crt", "CORE_GRPC_CLIENT_KEY_PATH": "/etc/core-grpc/tls.key", "CARBIDE_ADDRESS": address, "CARBIDE_SEC_OPT": "2", "NICO_ADDRESS": address, "NICO_SEC_OPT": "2", "FLOW_GRPC_ENABLED": "true", "FLOW_GRPC_ADDRESS": "flow." + r.Name + "-flow.svc.cluster.local.:50051", "TEMPORAL_HOST": "temporal-frontend-headless." + r.TemporalNamespace + ".svc.cluster.local.", "TEMPORAL_SUBSCRIBE_NAMESPACE": r.SiteID, "TEMPORAL_SUBSCRIBE_QUEUE": "site", "TEMPORAL_INVENTORY_SCHEDULE": "@every 30s"}
	return c.helm(ctx, r.Name+"-agent", r.AgentChart, r.Name, map[string]any{"replicaCount": 3, "global": siteImages(r, r.AgentRepository, r.AgentTag), "bootstrap": map[string]any{"enabled": false}, "envConfig": env, "certificate": map[string]any{"uris": []any{"spiffe://nico.local/" + r.Name + "/sa/elektra-site-agent"}}, "resources": map[string]any{"requests": map[string]any{"cpu": "100m", "memory": "128Mi"}, "limits": map[string]any{"cpu": "1", "memory": "1Gi"}}})
}
func (c Client) deployFlow(ctx context.Context, r factorytypes.SiteRequest) error {
	cluster, ok := c.Kube.(SiteKubernetes)
	if !ok {
		return fmt.Errorf("a Helm adapter is required")
	}
	chartValues, e := cluster.Helm(ctx, nil, "show", "values", r.FlowChart)
	if e != nil {
		return e
	}
	flowConfig, e := simulatorFlowConfig(chartValues)
	if e != nil {
		return e
	}
	ns := r.Name + "-flow"
	owned := Request{Name: r.Name}
	secret, e := c.Kube.Get(ctx, ns, "secret", "factory-flow-key")
	if e != nil {
		return e
	}
	if e = own(secret, owned); e != nil {
		return e
	}
	if secret == nil {
		key := make([]byte, 32)
		if _, e = rand.Read(key); e != nil {
			return e
		}
		if e = c.applyOwned(ctx, owned, map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": meta(owned, "factory-flow-key", ns), "stringData": map[string]any{"flow-data-encryption-key": base64.StdEncoding.EncodeToString(key)}}); e != nil {
			return e
		}
	}
	values := map[string]any{"namespaceOverride": ns, "replicas": 0, "global": siteImages(r, r.FlowRepository, r.FlowTag), "certificate": map[string]any{"apiIdentity": map[string]any{"namespace": r.Name, "serviceName": "nico-flow"}}, "database": map[string]any{"host": r.Name + "-pg." + r.DatabaseNamespace + ".svc.cluster.local.", "flow": map[string]any{"name": "flow_simulator", "credentialsSecret": "factory-flow-db"}}, "nicoCoreApi": map[string]any{"url": r.Name + "-api." + r.Name + ".svc.cluster.local.:1079"}, "temporal": map[string]any{"host": "temporal-frontend-headless." + r.TemporalNamespace + ".svc.cluster.local.", "namespace": flowTemporalNamespace(r)}, "dataEncryption": map[string]any{"key": map[string]any{"existingSecret": "factory-flow-key"}}, "flowConfig": flowConfig, "extraEnv": map[string]any{"flow": []any{map[string]any{"name": "FLOW_EXPECTED_INVENTORY_SYNC_ENABLED", "value": "true"}}}}
	raw, _ := json.Marshal(values)
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	prior, e := c.Kube.Get(ctx, ns, "deployment", "flow")
	if e != nil {
		return e
	}
	if e = own(prior, owned); e != nil {
		return e
	}
	if prior != nil && obj(obj(prior["metadata"])["annotations"])[fingerprintKey] != digest {
		return fmt.Errorf("the Flow configuration changed; explicit migration/upgrade is required")
	}
	if prior != nil && obj(prior["spec"])["replicas"] == float64(1) {
		return c.Kube.WaitDeployment(ctx, ns, "flow")
	}
	render, e := cluster.Helm(ctx, raw, "template", r.Name+"-flow", r.FlowChart, "-n", ns, "-f", "-")
	if e != nil {
		return e
	}
	dec := yaml.NewDecoder(bytes.NewReader(render))
	var deployment map[string]any
	for {
		var resource map[string]any
		var document yaml.Node
		e = dec.Decode(&document)
		if e == io.EOF {
			break
		}
		if e == nil {
			e = normalizeHelmMappings(&document)
		}
		if e == nil {
			e = document.Decode(&resource)
		}
		if e != nil {
			return fmt.Errorf("invalid Flow Helm render")
		}
		if len(resource) == 0 {
			continue
		}
		m := obj(resource["metadata"])
		if resource["kind"] == "Namespace" {
			if m["name"] != ns {
				return fmt.Errorf("the Flow chart rendered a foreign namespace")
			}
			continue
		} else if m["namespace"] != ns {
			return fmt.Errorf("the Flow chart rendered a cross-namespace resource")
		}
		if resource["kind"] == "Service" && (m["name"] == "psm" || m["name"] == "nsm") {
			continue
		}
		labels := obj(m["labels"])
		labels[ownerKey] = r.Name
		m["labels"] = labels
		resource["metadata"] = m
		if resource["kind"] == "Deployment" {
			if m["name"] != "flow" {
				return fmt.Errorf("unsupported Flow chart deployment name")
			}
			m["annotations"] = map[string]any{fingerprintKey: digest}
			deployment = resource
			if e = isolateFlowContainer(resource, r); e != nil {
				return e
			}
		}
		if e = c.applyOwned(ctx, owned, resource); e != nil {
			return e
		}
	}
	if deployment == nil {
		return fmt.Errorf("the Flow chart did not render a deployment")
	}
	for _, name := range []string{"flow-certificate", "temporal-client-certs"} {
		if _, e = c.Kube.Kubectl(ctx, nil, "-n", ns, "wait", "--for=condition=Ready", "certificate/"+name, "--timeout=120s"); e != nil {
			return e
		}
	}
	jobName := "factory-flow-migrate"
	job, e := c.Kube.Get(ctx, ns, "job", jobName)
	if e != nil {
		return e
	}
	if e = own(job, owned); e != nil {
		return e
	}
	if job != nil && fmt.Sprint(obj(job["status"])["failed"]) != "<nil>" && fmt.Sprint(obj(job["status"])["failed"]) != "0" {
		return fmt.Errorf("the Flow migration previously failed; inspect before explicit retry")
	}
	if job == nil {
		copyData, _ := json.Marshal(obj(deployment["spec"])["template"])
		var pod map[string]any
		_ = json.Unmarshal(copyData, &pod)
		spec := obj(pod["spec"])
		spec["restartPolicy"] = "Never"
		spec["initContainers"] = []any{map[string]any{
			"name": "wait-database", "image": r.CoreRepository + ":" + r.CoreTag,
			"command": []any{"python3", "-c", databaseTCPProbe, r.Name + "-pg." + r.DatabaseNamespace + ".svc.cluster.local.", "5432"},
		}}
		container := obj(array(spec["containers"])[0])
		container["command"] = []any{"/app/flow", "db", "migrate"}
		delete(container, "args")
		delete(container, "readinessProbe")
		delete(container, "livenessProbe")
		job = map[string]any{"apiVersion": "batch/v1", "kind": "Job", "metadata": meta(owned, jobName, ns), "spec": map[string]any{"backoffLimit": 0, "activeDeadlineSeconds": 300, "template": pod}}
		if e = c.applyOwned(ctx, owned, job); e != nil {
			return e
		}
	}
	if _, e = c.Kube.Kubectl(ctx, nil, "-n", ns, "wait", "--for=condition=Complete", "job/"+jobName, "--timeout=330s"); e != nil {
		return e
	}
	if _, e = c.Kube.Kubectl(ctx, nil, "-n", ns, "scale", "deployment/flow", "--replicas=1"); e != nil {
		return e
	}
	return c.Kube.WaitDeployment(ctx, ns, "flow")
}

// simulatorFlowConfig follows the selected chart's public values contract.
// Older charts accept a complete file; current charts render typed settings.
func simulatorFlowConfig(chartValues []byte) (any, error) {
	var defaults map[string]any
	if err := yaml.Unmarshal(chartValues, &defaults); err != nil {
		return nil, fmt.Errorf("invalid Flow chart defaults")
	}
	switch defaults["flowConfig"].(type) {
	case map[string]any:
		return map[string]any{"inventoryRunFrequency": "30s", "disableInventory": false, "disableLeakDetection": true}, nil
	case string, nil:
		return "inventory_run_frequency: 30s\ndisable_inventory: false\ndisable_leak_detection: true\n", nil
	default:
		return nil, fmt.Errorf("unsupported Flow chart flowConfig format")
	}
}

// Wait only for DNS/TCP before starting the one-shot SQL migration. A transient
// network failure must not consume its sole migration attempt or replay SQL.
const databaseTCPProbe = `import socket, sys, time
deadline = time.monotonic() + 120
while True:
    try:
        with socket.create_connection((sys.argv[1], int(sys.argv[2])), timeout=3):
            break
    except OSError:
        if time.monotonic() >= deadline:
            raise SystemExit("database DNS/TCP did not become ready")
        time.sleep(1)
print("database DNS/TCP ready", flush=True)
`

// The pinned Flow chart emits an identical Pod label twice. Kubernetes accepts
// it; keep that behavior while rejecting duplicates with conflicting values.
func normalizeHelmMappings(node *yaml.Node) error {
	for _, child := range node.Content {
		if err := normalizeHelmMappings(child); err != nil {
			return err
		}
	}
	if node.Kind != yaml.MappingNode {
		return nil
	}
	seen := map[string][]byte{}
	content := []*yaml.Node{}
	for i := 0; i < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if key.Kind != yaml.ScalarNode {
			return fmt.Errorf("non-scalar Helm mapping key")
		}
		encoded, err := yaml.Marshal(value)
		if err != nil {
			return err
		}
		if prior, exists := seen[key.Value]; exists {
			if !bytes.Equal(prior, encoded) {
				return fmt.Errorf("conflicting duplicate Helm key")
			}
			continue
		}
		seen[key.Value] = encoded
		content = append(content, key, value)
	}
	node.Content = content
	return nil
}

// This site uses Flow for rack inventory; RMS owns its simulated components.
// Accept only the known upstream sidecars and retain only Flow's volumes.
func isolateFlowContainer(resource map[string]any, r factorytypes.SiteRequest) error {
	spec := obj(obj(obj(resource["spec"])["template"])["spec"])
	var flow map[string]any
	for _, raw := range array(spec["containers"]) {
		container := obj(raw)
		switch container["name"] {
		case "flow":
			if flow != nil {
				return fmt.Errorf("duplicate flow containers rendered by Flow chart")
			}
			flow = container
		case "psm", "nsm":
		default:
			return fmt.Errorf("unsupported sidecar rendered by Flow chart")
		}
	}
	if flow == nil || len(array(spec["initContainers"])) != 0 {
		return fmt.Errorf("expected one flow container and no additional init containers in Flow chart")
	}
	flow["image"] = r.FlowRepository + ":" + r.FlowTag
	flow["command"] = []any{"/app/flow", "serve"}
	flow["args"] = []any{"--allowed-service-identity", "spiffe://nico.local/" + r.Name + "/sa/elektra-site-agent"}
	flow["readinessProbe"] = map[string]any{"tcpSocket": map[string]any{"port": 50051}, "periodSeconds": 5}
	spec["containers"] = []any{flow}
	used := map[string]bool{}
	for _, raw := range array(flow["volumeMounts"]) {
		used[str(obj(raw)["name"])] = true
	}
	volumes := []any{}
	for _, raw := range array(spec["volumes"]) {
		if used[str(obj(raw)["name"])] {
			volumes = append(volumes, raw)
		}
	}
	spec["volumes"] = volumes
	return nil
}
