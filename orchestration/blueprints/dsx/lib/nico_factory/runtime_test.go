// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"encoding/json"
	"fmt"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeCluster struct {
	objects        map[string]map[string]any
	writes         int
	commands       [][]string
	clusterAddress string
}

func newCluster() *fakeCluster               { return &fakeCluster{objects: map[string]map[string]any{}} }
func objectKey(ns, kind, name string) string { return ns + "/" + strings.ToLower(kind) + "/" + name }
func copyObject(o map[string]any) map[string]any {
	if o == nil {
		return nil
	}
	b, _ := json.Marshal(o)
	var x map[string]any
	_ = json.Unmarshal(b, &x)
	return x
}
func (k *fakeCluster) Get(ctx context.Context, ns, kind, name string) (map[string]any, error) {
	return copyObject(k.objects[objectKey(ns, kind, name)]), nil
}
func (k *fakeCluster) Apply(ctx context.Context, o map[string]any) error {
	m := obj(o["metadata"])
	k.objects[objectKey(str(m["namespace"]), str(o["kind"]), str(m["name"]))] = copyObject(o)
	k.writes++
	return nil
}
func (k *fakeCluster) Kubectl(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	k.commands = append(k.commands, args)
	if len(input) > 0 {
		var o map[string]any
		if json.Unmarshal(input, &o) == nil {
			m := obj(o["metadata"])
			key := objectKey(str(m["namespace"]), str(o["kind"]), str(m["name"]))
			if args[0] == "create" && k.objects[key] != nil {
				return nil, fmt.Errorf("already exists")
			}
			return nil, k.Apply(ctx, o)
		}
	}
	if args[0] == "get" {
		return json.Marshal(map[string]any{"items": []any{map[string]any{"spec": map[string]any{"clusterIP": k.clusterAddress}}}})
	}
	return []byte(`{"items":[{"metadata":{"name":"test-core"},"status":{"podIP":"192.0.2.10"}}]}`), nil
}
func (k *fakeCluster) WaitDeployment(context.Context, string, string) error { return nil }
func runtimeObjects(r Request) (map[string]any, map[string]any) {
	return map[string]any{"apiVersion": "apps/v1", "kind": "Deployment", "metadata": map[string]any{"name": r.CoreDeployment, "namespace": r.Namespace, "resourceVersion": "7"}, "spec": map[string]any{"replicas": 1, "template": map[string]any{"metadata": map[string]any{"labels": map[string]any{"app": "core"}}, "spec": map[string]any{"containers": []any{map[string]any{"name": "core", "image": "core:pinned"}}, "volumes": []any{}}}}}, map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": map[string]any{"name": r.CoreConfigMap, "namespace": r.Namespace}, "data": map[string]any{"site.toml": "[site_explorer]\ncreate_machines = false\n[rms]\napi_url = \"http://rms\"\n"}}
}
func TestRuntimeUsesOnlyPodRoutesAndPreservesCore(t *testing.T) {
	r, s, rs := prepared(t)
	k := newCluster()
	c := Client{Kube: k, RPC: fakeRPC(rs)}
	p, e := c.makePlan(context.Background(), r, s)
	if e != nil {
		t.Fatal(e)
	}
	dep, cfg := runtimeObjects(r)
	if e = c.install(context.Background(), r, p, dep, cfg); e != nil {
		t.Fatal(e)
	}
	got, _ := k.Get(context.Background(), r.Namespace, "deployment", r.CoreDeployment)
	spec := obj(obj(obj(got["spec"])["template"])["spec"])
	if spec["hostNetwork"] != nil || len(array(spec["containers"])) != 3 || obj(array(spec["containers"])[0])["image"] != "core:pinned" {
		t.Fatal("Core or host networking changed")
	}
	init := obj(array(spec["initContainers"])[0])
	command := str(array(init["command"])[2])
	if !strings.Contains(command, r.BMCNetwork) || !strings.Contains(command, r.HostNetwork) || strings.Contains(command, "198.18.0.0/20") {
		t.Fatal(command)
	}
	for _, raw := range array(spec["containers"])[1:] {
		container := obj(raw)
		if obj(container["securityContext"])["allowPrivilegeEscalation"] != false {
			t.Fatal("unexpected privileges")
		}
		mounted := false
		for _, m := range array(container["volumeMounts"]) {
			mounted = mounted || obj(m)["mountPath"] == "/var/run/secrets/kubernetes.io/serviceaccount"
		}
		if !mounted {
			t.Fatal("sidecar sees Core token")
		}
	}
	count := len(k.commands)
	cfg, _ = k.Get(context.Background(), r.Namespace, "configmap", r.CoreConfigMap)
	if e = c.install(context.Background(), r, p, got, cfg); e != nil {
		t.Fatal(e)
	}
	if len(k.commands) != count {
		t.Fatal("unchanged runtime triggered another Core replacement")
	}
}
func TestOwnedResourcesAreNotAdopted(t *testing.T) {
	r := request()
	k := newCluster()
	o := map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": map[string]any{"name": r.Name, "namespace": r.Namespace}}
	_ = k.Apply(context.Background(), o)
	k.writes = 0
	if e := (Client{Kube: k}).applyOwned(context.Background(), r, o); e == nil || k.writes != 0 {
		t.Fatal("adopted unowned resource")
	}
}
func preflightCluster(r Request) *fakeCluster {
	k := newCluster()
	dep, cfg := runtimeObjects(r)
	_ = k.Apply(context.Background(), dep)
	_ = k.Apply(context.Background(), cfg)
	_ = k.Apply(context.Background(), map[string]any{"kind": "ConfigMap", "metadata": map[string]any{"name": r.SiteAgentConfigMap, "namespace": r.Namespace}, "data": map[string]any{"CLUSTER_ID": r.SiteID}})
	_ = k.Apply(context.Background(), map[string]any{"kind": "Secret", "metadata": map[string]any{"name": r.CoreCASecret, "namespace": r.Namespace}, "data": map[string]any{"ca.crt": "test-ca"}})
	k.writes = 0
	return k
}
func TestPreflightRejectsOtherSiteOrClusterAddress(t *testing.T) {
	r, s, rs := prepared(t)
	p, e := (Client{RPC: fakeRPC(rs)}).makePlan(context.Background(), r, s)
	if e != nil {
		t.Fatal(e)
	}
	for _, kind := range []string{"site", "network"} {
		t.Run(kind, func(t *testing.T) {
			k := preflightCluster(r)
			if kind == "site" {
				obj(k.objects[objectKey(r.Namespace, "configmap", r.SiteAgentConfigMap)]["data"])["CLUSTER_ID"] = "another-site"
			} else {
				k.clusterAddress = "198.18.32.50"
			}
			if _, _, e := (Client{Kube: k}).preflight(context.Background(), r, p); e == nil || k.writes != 0 {
				t.Fatal("preflight mutated or accepted conflicting scope")
			}
		})
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestScoutDoesNotReplayUncertainSubmission(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	r, s, rs := prepared(t)
	p, e := (Client{RPC: fakeRPC(rs)}).makePlan(context.Background(), r, s)
	if e != nil {
		t.Fatal(e)
	}
	k := newCluster()
	posts := 0
	client := Client{Kube: k, HTTP: &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method == "POST" {
			posts++
			return nil, fmt.Errorf("connection lost")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":{"sessions":[]}}`)), Header: http.Header{}}, nil
	})}}
	if _, e = client.scout(ctx, r, p); e == nil {
		t.Fatal("uncertain submission reported success")
	}
	if _, e = client.scout(ctx, r, p); e == nil {
		t.Fatal("missing persistent sessions accepted")
	}
	if posts != 1 {
		t.Fatalf("registration replayed %d times", posts)
	}
}
func TestSiteDryRunAndProtectedNamespaces(t *testing.T) {
	r := factorytypes.SiteRequest{Name: "another-factory", SiteID: request().SiteID, SiteName: "Another factory", CoreChart: "/operator/charts/core", AgentChart: "/operator/charts/agent", FlowChart: "/operator/charts/flow", CoreRepository: "example.invalid/core", CoreTag: "pinned", AgentRepository: "example.invalid/agent", AgentTag: "pinned", FlowRepository: "example.invalid/flow", FlowTag: "pinned", RMSAddress: "http://rms.another.svc:8801", BaseCoreNamespace: "nico-system", DatabaseNamespace: "postgres", RESTNamespace: "nico-rest", TemporalNamespace: "temporal", CertificateIssuer: "vault-nico-issuer", BMCNetwork: "198.18.32.0/24", HostNetwork: "198.19.64.0/24", TimeoutSeconds: 300}
	if got, e := (Client{DryRun: true}).PrepareSite(context.Background(), r); e != nil || !got.Planned {
		t.Fatal(got, e)
	}
	r.Name = "nico-system"
	if _, e := (Client{DryRun: true}).PrepareSite(context.Background(), r); e == nil {
		t.Fatal("would modify existing site")
	}
}
func TestPrepareAddsShelfListenerWithoutPortCollision(t *testing.T) {
	r := inventoryRequest(t)
	source := strings.Replace(fixture, `"children":["host-z"]`, `"children":["host-z","shelf-z"]`, 1)
	source = strings.TrimSuffix(source, "]}") + `,{"label":"shelf-z","type":"vera-rubin-power-shelf-110kw","container":"rack-z","parent":"rack-z","protocols":[]}]}`
	source = strings.ReplaceAll(source, "16000", "24000")
	if e := os.WriteFile(filepath.Join(r.Workspace, r.DatasetFile), []byte(source), 0600); e != nil {
		t.Fatal(e)
	}
	got, e := PrepareInventory(r, false)
	if e != nil || got.Records != 3 {
		t.Fatal(got, e)
	}
}

func rmsObjects(r Request) (map[string]any, map[string]any) {
	dep := map[string]any{"apiVersion": "apps/v1", "kind": "Deployment", "metadata": map[string]any{"namespace": r.RMSNamespace, "name": "rms-api-server", "resourceVersion": "9", "annotations": map[string]any{"meta.helm.sh/release-name": r.RMSRelease, "meta.helm.sh/release-namespace": r.RMSNamespace}}, "spec": map[string]any{"template": map[string]any{"spec": map[string]any{"containers": []any{map[string]any{"name": "rms", "image": "rms:pinned"}}, "volumes": []any{map[string]any{"name": "rms-config", "configMap": map[string]any{"name": "rms-config"}}}}}}}
	marker := map[string]any{"kind": "ConfigMap", "metadata": map[string]any{"namespace": r.RMSNamespace, "name": "dante-rms-" + r.RMSRelease, "labels": map[string]any{"app.kubernetes.io/managed-by": "DANTE", "dante.nvidia.com/component": "rms"}}, "data": map[string]any{"namespace": r.RMSNamespace, "release": r.RMSRelease}}
	return dep, marker
}
func TestRMSRoutingPreservesBackendAndRerunsWithoutReplacement(t *testing.T) {
	r, s, rs := prepared(t)
	p, err := (Client{RPC: fakeRPC(rs)}).makePlan(context.Background(), r, s)
	if err != nil {
		t.Fatal(err)
	}
	k := newCluster()
	dep, marker := rmsObjects(r)
	_ = k.Apply(context.Background(), dep)
	_ = k.Apply(context.Background(), marker)
	c := Client{Kube: k}
	dep, err = c.preflightRMS(context.Background(), r, p)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.installRMS(context.Background(), r, p, dep); err != nil {
		t.Fatal(err)
	}
	got, _ := k.Get(context.Background(), r.RMSNamespace, "deployment", "rms-api-server")
	spec := obj(obj(obj(got["spec"])["template"])["spec"])
	if len(array(spec["containers"])) != 2 || obj(array(spec["containers"])[0])["image"] != "rms:pinned" || spec["hostNetwork"] != nil || spec["hostAliases"] != nil {
		t.Fatal("RMS backend or network isolation changed")
	}
	command := str(array(obj(array(spec["initContainers"])[0])["command"])[2])
	if !strings.Contains(command, r.BMCNetwork) || strings.Contains(command, r.HostNetwork) || strings.Contains(command, "/state") {
		t.Fatal("RMS route touched Scout state", command)
	}
	cm, _ := k.Get(context.Background(), r.RMSNamespace, "configmap", r.Name)
	var payload map[string]any
	if err = json.Unmarshal([]byte(str(obj(cm["data"])["routes.json"])), &payload); err != nil {
		t.Fatal(err)
	}
	endpoint := obj(obj(payload["routes"])[p.Devices[0].IP])
	if endpoint["port"] != float64(16000) || endpoint["host"] != "stratum-fleet-runtime.other-sim.svc.cluster.local" {
		t.Fatal(endpoint)
	}
	calls := len(k.commands)
	if err = c.installRMS(context.Background(), r, p, got); err != nil {
		t.Fatal(err)
	}
	if len(k.commands) != calls {
		t.Fatal("unchanged RMS restarted")
	}
}
func TestRMSPreflightRefusesSharedOrForeignRuntime(t *testing.T) {
	r, s, _ := prepared(t)
	for _, namespace := range []string{r.Namespace, s.Namespace, "rack-manager", "nico-system"} {
		bad := r
		bad.RMSNamespace = namespace
		if validate(bad, s) == nil {
			t.Fatal("accepted shared RMS namespace", namespace)
		}
	}
	for _, change := range []string{"marker", "release", "host-network", "owner", "collision"} {
		t.Run(change, func(t *testing.T) {
			k := newCluster()
			dep, marker := rmsObjects(r)
			switch change {
			case "marker":
				marker["data"] = map[string]any{}
			case "release":
				obj(obj(dep["metadata"])["annotations"])["meta.helm.sh/release-name"] = "foreign"
			case "host-network":
				obj(obj(obj(dep["spec"])["template"])["spec"])["hostNetwork"] = true
			case "owner":
				obj(dep["metadata"])["labels"] = map[string]any{ownerKey: "foreign"}
			case "collision":
				obj(obj(obj(dep["spec"])["template"])["spec"])["volumes"] = []any{map[string]any{"name": r.Name}}
			}
			_ = k.Apply(context.Background(), dep)
			_ = k.Apply(context.Background(), marker)
			k.writes = 0
			if _, err := (Client{Kube: k}).preflightRMS(context.Background(), r, plan{}); err == nil || k.writes != 0 {
				t.Fatal("accepted or modified foreign RMS")
			}
		})
	}
}
