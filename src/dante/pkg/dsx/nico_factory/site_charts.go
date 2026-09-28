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
	h, _ := netip.ParsePrefix(r.HostNetwork)
	last := h.Addr()
	for i := 0; i < (1<<(32-h.Bits()))-2; i++ {
		last = last.Next()
	}
	return fmt.Sprintf(`sitename = %q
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
[rack_profiles.VRNVL72_DS9]
product_family = "vrnvl72"
rack_hardware_topology = "vr_nvl72r1_c2g4_topology"
[rack_profiles.VRNVL72_DS9.rack_capabilities.compute]
vendor = "nvidia"
count = 18
[rack_profiles.VRNVL72_DS9.rack_capabilities.switch]
vendor = "nvidia"
count = 9
[rack_profiles.VRNVL72_DS9.rack_capabilities.power_shelf]
vendor = "nvidia"
count = 8
`, r.SiteName, r.Name+".local", r.BMCNetwork, h.Addr().Next().String(), last.String(), r.RMSAddress)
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
	if prior != nil && str(obj(obj(prior["metadata"])["labels"])[ownerKey]) != "" {
		return nil
	}
	return c.helm(ctx, r.Name, r.CoreChart, r.Name, values)
}
func (c Client) deployAgent(ctx context.Context, r factorytypes.SiteRequest) error {
	address := r.Name + "-api." + r.Name + ".svc.cluster.local.:1079"
	env := map[string]any{"CLUSTER_ID": r.SiteID, "CORE_GRPC_ADDRESS": address, "CORE_GRPC_SEC_OPT": "2", "CORE_GRPC_CA_CERT_PATH": "/etc/core-grpc/ca.crt", "CORE_GRPC_CLIENT_CERT_PATH": "/etc/core-grpc/tls.crt", "CORE_GRPC_CLIENT_KEY_PATH": "/etc/core-grpc/tls.key", "CARBIDE_ADDRESS": address, "CARBIDE_SEC_OPT": "2", "NICO_ADDRESS": address, "NICO_SEC_OPT": "2", "FLOW_GRPC_ENABLED": "true", "FLOW_GRPC_ADDRESS": "flow." + r.Name + "-flow.svc.cluster.local.:50051", "TEMPORAL_HOST": "temporal-frontend-headless." + r.TemporalNamespace + ".svc.cluster.local.", "TEMPORAL_SUBSCRIBE_NAMESPACE": r.SiteID, "TEMPORAL_SUBSCRIBE_QUEUE": "site", "TEMPORAL_INVENTORY_SCHEDULE": "@every 30s"}
	return c.helm(ctx, r.Name+"-agent", r.AgentChart, r.Name, map[string]any{"replicaCount": 3, "global": siteImages(r, r.AgentRepository, r.AgentTag), "bootstrap": map[string]any{"enabled": false}, "envConfig": env, "certificate": map[string]any{"uris": []any{"spiffe://nico.local/" + r.Name + "/sa/elektra-site-agent"}}, "resources": map[string]any{"requests": map[string]any{"cpu": "100m", "memory": "128Mi"}, "limits": map[string]any{"cpu": "1", "memory": "1Gi"}}})
}
func (c Client) deployFlow(ctx context.Context, r factorytypes.SiteRequest) error {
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
	values := map[string]any{"namespaceOverride": ns, "replicas": 0, "global": siteImages(r, r.FlowRepository, r.FlowTag), "certificate": map[string]any{"apiIdentity": map[string]any{"namespace": r.Name, "serviceName": "nico-flow"}}, "database": map[string]any{"host": r.Name + "-pg." + r.DatabaseNamespace + ".svc.cluster.local.", "flow": map[string]any{"name": "flow_simulator", "credentialsSecret": "factory-flow-db"}}, "nicoCoreApi": map[string]any{"url": r.Name + "-api." + r.Name + ".svc.cluster.local.:1079"}, "temporal": map[string]any{"host": "temporal-frontend-headless." + r.TemporalNamespace + ".svc.cluster.local.", "namespace": ns}, "dataEncryption": map[string]any{"key": map[string]any{"existingSecret": "factory-flow-key"}}, "flowConfig": map[string]any{"inventoryRunFrequency": "30s", "disableInventory": false, "disableLeakDetection": true}, "extraEnv": map[string]any{"flow": []any{map[string]any{"name": "FLOW_EXPECTED_INVENTORY_SYNC_ENABLED", "value": "true"}}}}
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
	cluster, ok := c.Kube.(SiteKubernetes)
	if !ok {
		return fmt.Errorf("a Helm adapter is required")
	}
	render, e := cluster.Helm(ctx, raw, "template", r.Name+"-flow", r.FlowChart, "-n", ns, "-f", "-")
	if e != nil {
		return e
	}
	dec := yaml.NewDecoder(bytes.NewReader(render))
	var deployment map[string]any
	for {
		var resource map[string]any
		e = dec.Decode(&resource)
		if e == io.EOF {
			break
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
			containers := array(obj(obj(obj(resource["spec"])["template"])["spec"])["containers"])
			if len(containers) != 1 || obj(containers[0])["name"] != "flow" {
				return fmt.Errorf("the Flow chart must render exactly one flow container")
			}
			container := obj(containers[0])
			container["command"] = []any{"/app/flow", "serve"}
			container["args"] = []any{"--allowed-service-identity", "spiffe://nico.local/" + r.Name + "/sa/elektra-site-agent"}
			container["readinessProbe"] = map[string]any{"tcpSocket": map[string]any{"port": 50051}, "periodSeconds": 5}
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
		container := obj(array(spec["containers"])[0])
		container["command"] = []any{"/app/flow", "db", "migrate"}
		delete(container, "args")
		delete(container, "readinessProbe")
		delete(container, "livenessProbe")
		job = map[string]any{"apiVersion": "batch/v1", "kind": "Job", "metadata": meta(owned, jobName, ns), "spec": map[string]any{"backoffLimit": 0, "activeDeadlineSeconds": 180, "template": pod}}
		if e = c.applyOwned(ctx, owned, job); e != nil {
			return e
		}
	}
	if _, e = c.Kube.Kubectl(ctx, nil, "-n", ns, "wait", "--for=condition=Complete", "job/"+jobName, "--timeout=180s"); e != nil {
		return e
	}
	if _, e = c.Kube.Kubectl(ctx, nil, "-n", ns, "scale", "deployment/flow", "--replicas=1"); e != nil {
		return e
	}
	return c.Kube.WaitDeployment(ctx, ns, "flow")
}
