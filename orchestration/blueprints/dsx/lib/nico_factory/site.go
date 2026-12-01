// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"net/netip"
	"regexp"
	"strings"
	"time"
)

// SiteKubernetes adds Helm to the constrained, credential-safe cluster adapter.
type SiteKubernetes interface {
	Kubernetes
	Helm(context.Context, []byte, ...string) ([]byte, error)
}

// ValidateSiteRequest checks all declared inputs without touching the platform.
func ValidateSiteRequest(r factorytypes.SiteRequest, planned bool) error {
	if planned && strings.HasPrefix(r.SiteID, "dry-run-") {
		r.SiteID = uuid.NewSHA1(uuid.NameSpaceOID, []byte(r.SiteID)).String()
	}
	if r.ExistingCoreService != "" {
		if _, err := uuid.Parse(r.SiteID); err != nil || !dnsLabel.MatchString(r.ExistingCoreService) || !dnsLabel.MatchString(r.BaseCoreNamespace) || !dnsLabel.MatchString(r.RESTNamespace) || !dnsLabel.MatchString(r.Name) || r.TimeoutSeconds < 1 || r.TimeoutSeconds > 3600 {
			return fmt.Errorf("existing Core preparation requires the registered site UUID, Core service and namespace, site-agent namespace, rack-group owner and a bounded deadline")
		}
		return nil
	}
	if r.FlowTemporalNamespace != "" && r.FlowTemporalNamespace != r.Name+"-flow" && r.FlowTemporalNamespace != "dante-flow-"+r.SiteID {
		return fmt.Errorf("declared site registration must own the Flow Temporal namespace")
	}
	return siteValidate(r)
}

func siteNetworkDefaults(r factorytypes.SiteRequest) factorytypes.SiteRequest {
	if r.AdminNetwork == "" {
		r.AdminNetwork = "10.224.0.0/20"
	}
	if r.FabricNetwork == "" {
		r.FabricNetwork = "10.222.0.0/20"
	}
	if r.LoopbackNetwork == "" {
		r.LoopbackNetwork = "10.223.0.0/20"
	}
	return r
}
func siteValidate(r factorytypes.SiteRequest) error {
	if r.SimulationProbeImage != "" && !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]*@sha256:[0-9a-f]{64}$`).MatchString(r.SimulationProbeImage) {
		return fmt.Errorf("simulation_probe_image must be an immutable registry digest")
	}

	r = siteNetworkDefaults(r)

	if r.RackComputeCount < 0 || r.RackSwitchCount < 0 || r.RackPowerShelfCount < 0 {
		return fmt.Errorf("rack profile counts must not be negative")
	}
	if len(r.Name) > 40 {
		return fmt.Errorf("simulator site namespace must be at most 40 characters")
	}
	if len(r.Name+"-api."+r.Name+".svc.cluster.local") > 64 {
		return fmt.Errorf("simulator site name creates a certificate commonName longer than 64 bytes; choose a shorter name")
	}
	for _, v := range []string{r.Name, r.BaseCoreNamespace, r.DatabaseNamespace, r.RESTNamespace, r.TemporalNamespace, r.CertificateIssuer} {
		if !dnsLabel.MatchString(v) {
			return fmt.Errorf("explicit DNS-safe site resource names are required")
		}
	}
	for _, ns := range []string{"default", "nico-system", "nico-rest", "kube-system", r.BaseCoreNamespace, r.DatabaseNamespace, r.RESTNamespace, r.TemporalNamespace} {
		if r.Name == ns {
			return fmt.Errorf("simulator site requires a separate namespace")
		}
	}
	if _, e := uuid.Parse(r.SiteID); e != nil {
		return fmt.Errorf("registered site UUID is required")
	}
	for _, s := range []string{r.SiteName, r.CoreChart, r.AgentChart, r.FlowChart, r.CoreRepository, r.CoreTag, r.AgentRepository, r.AgentTag, r.FlowRepository, r.FlowTag, r.RMSAddress} {
		if s == "" || strings.ContainsAny(s, "\n\r\x00") {
			return fmt.Errorf("explicit charts, images, site name and RMS endpoint are required")
		}
	}
	if r.TimeoutSeconds < 1 || r.TimeoutSeconds > 3600 {
		return fmt.Errorf("site bootstrap deadline must be 1 to 3600 seconds")
	}
	prefixes := []netip.Prefix{}
	for _, cidr := range []string{r.BMCNetwork, r.HostNetwork, r.FabricNetwork, r.LoopbackNetwork, r.AdminNetwork} {
		prefix, err := netip.ParsePrefix(cidr)
		if err != nil || !prefix.Addr().Is4() || prefix != prefix.Masked() || prefix.Bits() < 16 || prefix.Bits() > 28 {
			return fmt.Errorf("distinct canonical IPv4 /16 through /28 management, fabric, loopback and admin prefixes are required")
		}
		for _, prior := range prefixes {
			if prior.Overlaps(prefix) {
				return fmt.Errorf("management, fabric, loopback and admin prefixes must not overlap")
			}
		}
		prefixes = append(prefixes, prefix)
	}

	return nil
}
func (c Client) waitObject(ctx context.Context, ns, kind, name string, ready func(map[string]any) bool) (map[string]any, error) {
	for {
		o, e := c.Kube.Get(ctx, ns, kind, name)
		if e != nil {
			return nil, e
		}
		if o != nil && ready(o) {
			return o, nil
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("waiting for %s/%s in %s: %w", kind, name, ns, ctx.Err())
		case <-time.After(5 * time.Second):
		}
	}
}
func (c Client) copySecret(ctx context.Context, r Request, fromNS, from, toNS, to string) error {
	source, e := c.waitObject(ctx, fromNS, "secret", from, func(x map[string]any) bool { return len(obj(x["data"])) > 0 })
	if e != nil {
		return e
	}
	return c.applyOwned(ctx, r, map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": meta(r, to, toNS), "type": source["type"], "data": source["data"]})
}

// PrepareSite provisions a dedicated database, Core, site pairing and Flow. It
// reuses only explicitly named shared platform services; no existing site is
// reconfigured. A live operator must already own the shared platform.
func (c Client) PrepareSite(ctx context.Context, r factorytypes.SiteRequest) (factorytypes.SiteResult, error) {
	result := factorytypes.SiteResult{Planned: c.DryRun, SiteID: r.SiteID, Namespace: r.Name, CoreService: r.Name + "-api", FlowNamespace: r.Name + "-flow"}
	if e := ValidateSiteRequest(r, c.DryRun); e != nil {
		return result, e
	}
	if r.ExistingCoreService != "" {
		result.Namespace, result.CoreService, result.FlowNamespace = r.BaseCoreNamespace, r.ExistingCoreService, ""
		result.SharedSiteAgentNamespace = r.RESTNamespace
		if c.DryRun {
			return result, nil
		}
		agent, err := c.Kube.Get(ctx, r.RESTNamespace, "configmap", "nico-rest-site-agent-config")
		if err != nil {
			return result, err
		}
		data := obj(agent["data"])
		addr := result.CoreService + "." + result.Namespace + ".svc.cluster.local"
		actual := str(data["CORE_GRPC_ADDRESS"])
		if data["CLUSTER_ID"] != r.SiteID || (actual != addr+":1079" && actual != addr+".:1079") {
			return result, fmt.Errorf("existing site agent does not pair site %s with Core %s", r.SiteID, addr)
		}
		return result, nil
	}
	if c.DryRun {
		return result, nil
	}
	if _, ok := c.Kube.(SiteKubernetes); !ok {
		return result, fmt.Errorf("site preparation requires a cluster and Helm client")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(r.TimeoutSeconds)*time.Second)
	defer cancel()
	owned := Request{Name: r.Name}
	// Check ownership and registration before creating any resource.
	for _, ns := range []string{r.Name, r.Name + "-flow"} {
		prior, e := c.Kube.Get(ctx, "", "namespace", ns)
		if e != nil {
			return result, e
		}
		if e = own(prior, owned); e != nil {
			return result, e
		}
		if prior != nil && obj(obj(prior["metadata"])["annotations"])["dante.nvidia.com/site-id"] != r.SiteID {
			return result, fmt.Errorf("namespace belongs to a different site identity")
		}
	}
	site, e := c.waitObject(ctx, r.RESTNamespace, "site", "site-"+r.SiteID, func(o map[string]any) bool { return o != nil })
	if e != nil {
		return result, e
	}
	for _, ns := range []string{r.Name, r.Name + "-flow"} {
		if e = c.applyOwned(ctx, owned, map[string]any{"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": ns, "annotations": map[string]any{"dante.nvidia.com/site-id": r.SiteID}, "labels": map[string]any{ownerKey: r.Name, "nico.nvidia.com/managed": "true"}}}); e != nil {
			return result, e
		}
	}
	planBytes, _ := json.Marshal(r)
	planHash := fmt.Sprintf("%x", sha256.Sum256(planBytes))
	planName := r.Name + "-site-plan"
	priorPlan, e := c.Kube.Get(ctx, r.Name, "configmap", planName)
	if e != nil {
		return result, e
	}
	if e = own(priorPlan, owned); e != nil {
		return result, e
	}
	if priorPlan != nil && obj(priorPlan["data"])["fingerprint"] != planHash {
		return result, fmt.Errorf("site configuration changed (recorded %s, requested %s); use an explicit maintenance workflow rather than silently replacing an enrolled site", str(obj(priorPlan["data"])["fingerprint"]), planHash)
	}
	if e = c.applyOwned(ctx, owned, map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": meta(owned, planName, r.Name), "data": map[string]any{"fingerprint": planHash}}); e != nil {
		return result, e
	}
	for _, name := range r.ImagePullSecrets {
		if !dnsLabel.MatchString(name) {
			return result, fmt.Errorf("invalid image pull Secret name")
		}
		for _, ns := range []string{r.Name, r.Name + "-flow"} {
			if e = c.copySecret(ctx, owned, r.BaseCoreNamespace, name, ns, name); e != nil {
				return result, e
			}
		}
	}
	cluster := r.Name + "-pg"
	dbUser := r.Name + ".nico"
	flowUser := r.Name + "-flow.nico"
	volume := map[string]any{"size": "10Gi"}
	if r.DatabaseStorageClass != "" {
		volume["storageClass"] = r.DatabaseStorageClass
	}
	database := map[string]any{"apiVersion": "acid.zalan.do/v1", "kind": "postgresql", "metadata": meta(owned, cluster, r.DatabaseNamespace), "spec": map[string]any{"teamId": "nico", "numberOfInstances": 1, "volume": volume, "postgresql": map[string]any{"version": "15", "parameters": map[string]any{"max_connections": "256"}}, "users": map[string]any{dbUser: []any{}, flowUser: []any{}}, "databases": map[string]any{"nico_simulator": dbUser, "flow_simulator": flowUser}, "resources": map[string]any{"requests": map[string]any{"cpu": "250m", "memory": "512Mi"}, "limits": map[string]any{"cpu": "2", "memory": "4Gi"}}}}
	if e = c.applyOwned(ctx, owned, database); e != nil {
		return result, e
	}
	log.Notice("Simulator site: waiting for its dedicated PostgreSQL credentials")
	for _, v := range []struct{ user, ns, name string }{{dbUser, r.Name, r.Name + "-db"}, {flowUser, r.Name + "-flow", "factory-flow-db"}} {
		if e = c.copySecret(ctx, owned, r.DatabaseNamespace, v.user+"."+cluster+".credentials.postgresql.acid.zalan.do", v.ns, v.name); e != nil {
			return result, e
		}
	}
	if e = c.copySecret(ctx, owned, r.BaseCoreNamespace, "nico-vault-token", r.Name, "nico-vault-token"); e != nil {
		return result, e
	}
	if e = c.configureVaultRole(ctx, r); e != nil {
		return result, e
	}
	vault, e := c.Kube.Get(ctx, r.BaseCoreNamespace, "configmap", "vault-cluster-info")
	if e != nil {
		return result, e
	}
	if len(obj(vault["data"])) == 0 {
		return result, fmt.Errorf("platform Vault trust configuration is missing")
	}
	if e = c.deployCore(ctx, r, vault["data"]); e != nil {
		return result, e
	}
	pairing, e := c.Kube.Get(ctx, r.Name, "secret", "site-registration")
	if e != nil {
		return result, e
	}
	if e = own(pairing, owned); e != nil {
		return result, e
	}
	if pairing != nil {
		raw, e := base64.StdEncoding.DecodeString(str(obj(pairing["data"])["site-uuid"]))
		if e != nil || string(raw) != r.SiteID {
			return result, fmt.Errorf("site registration Secret belongs to another identity")
		}
	} else {
		if str(obj(obj(site["status"])["otp"])["passcode"]) == "" {
			return result, fmt.Errorf("site has no unused pairing OTP; request a new registration token through NICo")
		}
		trust, e := c.Kube.Get(ctx, r.RESTNamespace, "secret", "site-manager-tls")
		if e != nil {
			return result, e
		}
		ca, e := base64.StdEncoding.DecodeString(str(obj(trust["data"])["ca.crt"]))
		if e != nil || len(ca) == 0 {
			return result, fmt.Errorf("site-manager CA is missing")
		}
		secret := map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": meta(owned, "site-registration", r.Name), "type": "Opaque", "stringData": map[string]any{"site-uuid": r.SiteID, "otp": obj(obj(site["status"])["otp"])["passcode"], "creds-url": "https://nico-rest-site-manager." + r.RESTNamespace + ".svc.cluster.local:8100/v1/sitecreds", "cacert": string(ca)}}
		if e = c.applyOwned(ctx, owned, secret); e != nil {
			return result, e
		}
	}
	if e = c.prepareTemporal(ctx, r, r.SiteID); e != nil {
		return result, e
	}
	if e = c.prepareTemporal(ctx, r, flowTemporalNamespace(r)); e != nil {
		return result, e
	}
	if e = c.deployFlow(ctx, r); e != nil {
		return result, e
	}
	if e = c.deployAgent(ctx, r); e != nil {
		return result, e
	}
	return result, nil
}
func (c Client) helm(ctx context.Context, release, chart, ns string, values map[string]any) error {
	cluster, ok := c.Kube.(SiteKubernetes)
	if !ok {
		return fmt.Errorf("a Helm adapter is required")
	}
	data, _ := json.Marshal(values)
	_, e := cluster.Helm(ctx, data, "upgrade", "--install", release, chart, "--namespace", ns, "--values", "-", "--wait", "--timeout", "300s")
	return e
}
func flowTemporalNamespace(r factorytypes.SiteRequest) string {
	if r.FlowTemporalNamespace != "" {
		return r.FlowTemporalNamespace
	}
	return "dante-flow-" + r.SiteID
}

func (c Client) prepareTemporal(ctx context.Context, r factorytypes.SiteRequest, name string) error {
	// Use the platform's configured admin-tools client identity, without copying keys.
	data, e := c.Kube.Kubectl(ctx, nil, "-n", r.TemporalNamespace, "get", "pods", "-l", "app.kubernetes.io/component=admintools", "-o", "json")
	if e != nil {
		return e
	}
	var list map[string]any
	if json.Unmarshal(data, &list) != nil || len(array(list["items"])) != 1 {
		return fmt.Errorf("one Temporal admin-tools Pod is required")
	}
	pod := str(obj(obj(array(list["items"])[0])["metadata"])["name"])
	cmd := []string{"-n", r.TemporalNamespace, "exec", pod, "--", "tctl", "--ns", name, "namespace"}
	if _, e = c.Kube.Kubectl(ctx, nil, append(cmd, "describe")...); e == nil {
		return nil
	}
	// A failed create is surfaced, never treated as evidence of success.
	_, e = c.Kube.Kubectl(ctx, nil, append(cmd, "register", "--retention", "1", "--description", "DANTE "+r.Name)...)
	return e
}
