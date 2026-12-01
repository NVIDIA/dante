// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"encoding/json"
	"fmt"
	miragetypes "github.com/nvidia/dante/src/dante/pkg/dsx/mirage/types"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
	"gopkg.in/yaml.v3"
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
		if len(args) >= 6 && args[1] == "endpointslices" && args[2] == "-n" && args[4] == "-l" {
			service := strings.TrimPrefix(args[5], "kubernetes.io/service-name=")
			var slices []map[string]any
			if slice := k.objects[objectKey(args[3], "endpointslice", service)]; slice != nil {
				slices = append(slices, slice)
			}
			return json.Marshal(map[string]any{"items": slices})
		}
		return json.Marshal(map[string]any{"items": []any{map[string]any{"spec": map[string]any{"clusterIP": k.clusterAddress}}}})
	}
	return []byte(`{"items":[{"metadata":{"name":"test-core"},"status":{"podIP":"192.0.2.10"}}]}`), nil
}
func (k *fakeCluster) WaitDeployment(context.Context, string, string) error { return nil }
func runtimeObjects(r Request) (map[string]any, map[string]any) {
	return map[string]any{"apiVersion": "apps/v1", "kind": "Deployment", "metadata": map[string]any{"name": r.CoreDeployment, "namespace": r.Namespace, "resourceVersion": "7"}, "spec": map[string]any{"replicas": 1, "template": map[string]any{"metadata": map[string]any{"labels": map[string]any{"app": "core"}}, "spec": map[string]any{"containers": []any{map[string]any{"name": "core", "image": "core:pinned"}}, "volumes": []any{}}}}}, map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": map[string]any{"name": r.CoreConfigMap, "namespace": r.Namespace}, "data": map[string]any{"site.toml": "[site_explorer]\ncreate_machines = false\n[rms]\napi_url = \"http://rms\"\n"}}
}
func seedScoutRuntime(k *fakeCluster, r Request) {
	seedSimulatorNamespace(k, r)
	dep, config := runtimeObjects(r)
	k.objects[objectKey(r.Namespace, "deployment", r.CoreDeployment)] = dep
	k.objects[objectKey(r.Namespace, "configmap", r.CoreConfigMap)] = config
	k.objects[objectKey(r.Namespace, "configmap", r.SiteAgentConfigMap)] = map[string]any{"data": map[string]any{"CLUSTER_ID": r.SiteID}}
	k.objects[objectKey(r.Namespace, "secret", r.CoreCASecret)] = map[string]any{"data": map[string]any{"ca.crt": "dGVzdA=="}}
}

func seedSimulatorNamespace(k *fakeCluster, r Request) {
	metadata := meta(Request{Name: r.Namespace}, r.Namespace, "")
	metadata["annotations"] = map[string]any{"dante.nvidia.com/site-id": r.SiteID}
	k.objects[objectKey("", "namespace", r.Namespace)] = map[string]any{"kind": "Namespace", "metadata": metadata}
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

func TestNativeRuntimeRemovesProxyWhenItsLastRouteBecomesDirect(t *testing.T) {
	ctx := context.Background()
	r, simulator, _ := prepared(t)
	r.SharedSiteAgentNamespace = "nico-rest"
	r.GoScoutImage = "registry.example/scout:fixed"
	r.DPUAgentImage = "registry.example/dpu:fixed"
	r.MirageImage = "registry.example/mirage:fixed"
	r.RedfishProviders = map[string]string{"dpu-bmc": "rust"}
	shelf := device{Kind: "gb200-power-shelf-33kw", IP: "198.18.0.8", Port: 17000}
	p := plan{Simulator: simulator, Devices: []device{shelf}, ChassisRelays: map[string]string{shelf.IP: "10.58.121.8"}}
	c := Client{
		Kube: newCluster(),
		StartHostScouts: func(context.Context, string, string, []miragetypes.ScoutBoot) error {
			return nil
		},
	}
	dep, cfg := runtimeObjects(r)
	spec := obj(obj(obj(dep["spec"])["template"])["spec"])
	if err := c.install(ctx, r, p, dep, cfg); err != nil {
		t.Fatal(err)
	}
	if containers := array(spec["containers"]); len(containers) != 2 || obj(containers[1])["name"] != "mirage" {
		t.Fatalf("mixed fleet lost its proxy: %v", containers)
	}

	r.RedfishProviders["power-shelf"] = "rust"
	if err := c.install(ctx, r, p, dep, cfg); err != nil {
		t.Fatal(err)
	}
	if containers := array(spec["containers"]); len(containers) != 1 || obj(containers[0])["name"] != "core" {
		t.Fatalf("direct fleet should retain only the Core container: %v", containers)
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
	seedSimulatorNamespace(k, r)
	dep, cfg := runtimeObjects(r)
	_ = k.Apply(context.Background(), dep)
	_ = k.Apply(context.Background(), cfg)
	_ = k.Apply(context.Background(), map[string]any{"kind": "ConfigMap", "metadata": map[string]any{"name": r.SiteAgentConfigMap, "namespace": r.Namespace}, "data": map[string]any{"CLUSTER_ID": r.SiteID}})
	_ = k.Apply(context.Background(), map[string]any{"kind": "Secret", "metadata": map[string]any{"name": r.CoreCASecret, "namespace": r.Namespace}, "data": map[string]any{"ca.crt": "test-ca"}})
	k.writes = 0
	return k
}

func TestDPFEnrollmentChecksCoreBeforeWaitingForInventory(t *testing.T) {
	r, simulator, _ := prepared(t)
	required := true
	r.RequireDPFIngestion = &required
	r.WaitExpectedInventory = &required
	cluster := preflightCluster(r)
	calls := 0
	client := Client{Kube: cluster, HTTP: &http.Client{}, RPC: func(_ context.Context, method string, payload map[string]any) (map[string]any, error) {
		calls++
		if method != "Version" || payload["display_config"] != true {
			t.Fatalf("unexpected preflight request %s", method)
		}
		return map[string]any{"runtimeConfig": map[string]any{}}, nil
	}}
	_, err := client.Connect(context.Background(), r, simulator)
	if err == nil || !strings.Contains(err.Error(), "does not report DPF enabled") || calls != 1 || cluster.writes != 0 {
		t.Fatalf("DPF preflight: err=%v calls=%d writes=%d", err, calls, cluster.writes)
	}
}

func TestPreflightRequiresSimulatorSiteOwnership(t *testing.T) {
	r, s, records := prepared(t)
	p, err := (Client{RPC: fakeRPC(records)}).makePlan(context.Background(), r, s)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"owned", "missing", "vmctl", "foreign-owner", "foreign-site"} {
		t.Run(mode, func(t *testing.T) {
			k := preflightCluster(r)
			key := objectKey("", "namespace", r.Namespace)
			ns := k.objects[key]
			switch mode {
			case "missing":
				delete(k.objects, key)
			case "vmctl":
				// Matching Core and agent names do not authorize adopting a VM site.
				obj(ns["metadata"])["labels"] = map[string]any{"app.kubernetes.io/managed-by": "DANTE"}
			case "foreign-owner":
				obj(obj(ns["metadata"])["labels"])[ownerKey] = "another-site"
			case "foreign-site":
				obj(obj(ns["metadata"])["annotations"])["dante.nvidia.com/site-id"] = "another-uuid"
			}
			before := copyObject(k.objects[objectKey(r.Namespace, "deployment", r.CoreDeployment)])
			_, _, err := (Client{Kube: k}).preflight(context.Background(), r, p)
			if (err == nil) != (mode == "owned") {
				t.Fatalf("unexpected admission for %s: %v", mode, err)
			}
			if k.writes != 0 {
				t.Fatal("preflight changed the other backend")
			}
			old, _ := json.Marshal(before)
			after, _ := json.Marshal(k.objects[objectKey(r.Namespace, "deployment", r.CoreDeployment)])
			if string(old) != string(after) {
				t.Fatal("preflight changed Core")
			}
		})
	}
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
	seedScoutRuntime(k, r)
	posts := 0
	client := Client{Kube: k, HTTP: &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/api/v1/datacenter/inventory" {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":{"loaded":true,"inventory":{"deployment_generation":1}}}`)), Header: http.Header{}}, nil
		}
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

	r.FlowTemporalNamespace = "another-site-flow"
	if _, err := (Client{DryRun: true}).PrepareSite(context.Background(), r); err == nil {
		t.Fatal("accepted a foreign Flow workflow namespace")
	}
	r.FlowTemporalNamespace = ""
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

type flowRenderProbe struct {
	*fakeCluster
	values   map[string]any
	defaults []byte
}

func (k *flowRenderProbe) Helm(_ context.Context, input []byte, args ...string) ([]byte, error) {
	if args[0] == "show" {
		if k.defaults == nil {
			return []byte("flowConfig: ''\n"), nil
		}
		return k.defaults, nil
	}
	if err := json.Unmarshal(input, &k.values); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("stop after capturing chart values")
}
func TestFlowChartReceivesStructuredSettingsWhenDeclared(t *testing.T) {
	cluster := &flowRenderProbe{fakeCluster: newCluster(), defaults: []byte("flowConfig:\n  inventoryRunFrequency: 1m\n  disableInventory: false\n  disableLeakDetection: false\n")}
	r := factorytypes.SiteRequest{Name: "workshop-core", FlowRepository: "example.invalid/nico", FlowTag: "pinned"}
	if err := (Client{Kube: cluster}).deployFlow(context.Background(), r); err == nil {
		t.Fatal("probe should stop before applying resources")
	}
	config, ok := cluster.values["flowConfig"].(map[string]any)
	if !ok || config["inventoryRunFrequency"] != "30s" || config["disableInventory"] != false || config["disableLeakDetection"] != true {
		t.Fatal("structured chart received incompatible runtime settings", cluster.values)
	}
}

func TestFlowChartRejectsUnrecognizedSettingsContract(t *testing.T) {
	for _, defaults := range []string{"flowConfig: true", "flowConfig: [unsupported]", "flowConfig: ["} {
		cluster := &flowRenderProbe{fakeCluster: newCluster(), defaults: []byte(defaults)}
		if err := (Client{Kube: cluster}).deployFlow(context.Background(), factorytypes.SiteRequest{Name: "workshop-core"}); err == nil || cluster.values != nil || len(cluster.objects) != 0 {
			t.Fatal("invalid chart contract reached deployment")
		}
	}
}
func TestFlowChartReceivesNativeYAMLConfigurationText(t *testing.T) {
	cluster := &flowRenderProbe{fakeCluster: newCluster()}
	r := factorytypes.SiteRequest{Name: "workshop-core", FlowRepository: "example.invalid/nico", FlowTag: "pinned", HostNetwork: "198.19.32.0/24", BMCNetwork: "198.18.32.0/24"}
	if err := (Client{Kube: cluster}).deployFlow(context.Background(), r); err == nil {
		t.Fatal("probe should stop before applying resources")
	}
	config, ok := cluster.values["flowConfig"].(string)
	if !ok {
		t.Fatal("Flow chart requires YAML text, not a values map")
	}
	var settings struct {
		Frequency        string `yaml:"inventory_run_frequency"`
		DisableInventory bool   `yaml:"disable_inventory"`
		DisableLeaks     bool   `yaml:"disable_leak_detection"`
	}
	if err := yaml.Unmarshal([]byte(config), &settings); err != nil {
		t.Fatal(err)
	}
	if settings.Frequency != "30s" || settings.DisableInventory || !settings.DisableLeaks {
		t.Fatalf("incorrect Flow runtime settings: %+v", settings)
	}
}
func TestSiteRejectsCertificateNamesBeforeBootstrap(t *testing.T) {
	err := siteValidate(factorytypes.SiteRequest{Name: "workshop-stratum-core"})
	if err == nil || !strings.Contains(err.Error(), "commonName") {
		t.Fatalf("unissuable certificate was not rejected: %v", err)
	}
}

func TestHelmMappingNormalizationRejectsConflicts(t *testing.T) {
	for _, tc := range []struct {
		source string
		valid  bool
	}{
		{"metadata:\n  labels:\n    app: flow\n    app: flow\n", true},
		{"metadata:\n  labels:\n    app: flow\n    app: other\n", false},
	} {
		var document yaml.Node
		if err := yaml.Unmarshal([]byte(tc.source), &document); err != nil {
			t.Fatal(err)
		}
		err := normalizeHelmMappings(&document)
		if (err == nil) != tc.valid {
			t.Fatalf("normalization valid=%t error=%v", tc.valid, err)
		}
		if tc.valid {
			var resource map[string]any
			if err := document.Decode(&resource); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestFlowIsolationKeepsDeclaredImageAndOnlyRequiredVolumes(t *testing.T) {
	r := factorytypes.SiteRequest{Name: "workshop-core", FlowRepository: "example.invalid/nico-flow", FlowTag: "pinned"}
	flow := map[string]any{"name": "flow", "image": "wrong/chart-derived:image", "volumeMounts": []any{map[string]any{"name": "flow-state", "mountPath": "/state"}}}
	spec := map[string]any{"containers": []any{flow, map[string]any{"name": "psm"}, map[string]any{"name": "nsm"}}, "volumes": []any{map[string]any{"name": "flow-state"}, map[string]any{"name": "psm-state"}}}
	deployment := map[string]any{"spec": map[string]any{"template": map[string]any{"spec": spec}}}
	if err := isolateFlowContainer(deployment, r); err != nil {
		t.Fatal(err)
	}
	if len(array(spec["containers"])) != 1 || flow["image"] != "example.invalid/nico-flow:pinned" || len(array(spec["volumes"])) != 1 {
		t.Fatal("Flow isolation retained unrelated components or changed its image")
	}
	spec["containers"] = []any{flow, map[string]any{"name": "unexpected"}}
	if err := isolateFlowContainer(deployment, r); err == nil {
		t.Fatal("unknown sidecar silently discarded")
	}
}

func TestSimulatorAttachmentPreservesSimultaneousVMctlBackend(t *testing.T) {
	for _, mode := range []string{"legacy", "go-proxy", "shared-dpu"} {
		t.Run(mode, func(t *testing.T) {
			goProxy := mode != "legacy"
			r, s, records := prepared(t)
			if goProxy {
				r.GoScoutImage = "registry.example/scout@sha256:" + strings.Repeat("a", 64)
				r.GoScoutWorkers = 32
				r.ValidationCatalogTag = "workshop"
			}
			if mode == "shared-dpu" {
				r.DPUAgentImage = "registry.example/dpu@sha256:" + strings.Repeat("b", 64)
			}
			k := preflightCluster(r)
			rms, marker := rmsObjects(r)
			k.objects[objectKey(r.RMSNamespace, "deployment", "rms-api-server")] = rms
			k.objects[objectKey(r.RMSNamespace, "configmap", "dante-rms-"+r.RMSRelease)] = marker
			vm := r
			vm.Namespace = "customer-vm-core"
			vm.CoreDeployment = "vm-core"
			vm.CoreConfigMap = "vm-config"
			vm.RMSNamespace = "customer-vm-rms"
			vm.RMSRelease = "vm-rms"
			vmCore, vmConfig := runtimeObjects(vm)
			vmRMS, vmMarker := rmsObjects(vm)
			sentinels := map[string]map[string]any{objectKey(vm.Namespace, "deployment", vm.CoreDeployment): vmCore, objectKey(vm.Namespace, "configmap", vm.CoreConfigMap): vmConfig, objectKey(vm.RMSNamespace, "deployment", "rms-api-server"): vmRMS, objectKey(vm.RMSNamespace, "configmap", "dante-rms-"+vm.RMSRelease): vmMarker}
			before := map[string]string{}
			for key, value := range sentinels {
				k.objects[key] = copyObject(value)
				raw, _ := json.Marshal(value)
				before[key] = string(raw)
			}
			c := Client{Kube: k, RPC: fakeRPC(records)}
			p, err := c.makePlan(context.Background(), r, s)
			if err != nil {
				t.Fatal(err)
			}
			dep, cfg, err := c.preflight(context.Background(), r, p)
			if err != nil {
				t.Fatal(err)
			}
			rms, err = c.preflightRMS(context.Background(), r, p)
			if err != nil {
				t.Fatal(err)
			}
			if err = c.install(context.Background(), r, p, dep, cfg); err != nil {
				t.Fatal(err)
			}
			if mode == "shared-dpu" {
				spec := obj(obj(obj(dep["spec"])["template"])["spec"])
				cs := array(spec["containers"])
				if len(cs) != 4 {
					t.Fatalf("wanted Core and three shared add-ons, got %d containers", len(cs))
				}
				for _, c := range cs {
					if obj(c)["image"] == r.ScoutImage {
						t.Fatal("extra native simulator installed")
					}
				}
			}
			if err = c.installRMS(context.Background(), r, p, rms); err != nil {
				t.Fatal(err)
			}
			current, _ := k.Get(context.Background(), r.RMSNamespace, "deployment", "rms-api-server")
			containers := array(obj(obj(obj(current["spec"])["template"])["spec"])["containers"])
			proxy := obj(containers[1])
			wantImage := r.NetworkImage
			if goProxy {
				wantImage = r.GoScoutImage
			}
			if proxy["image"] != wantImage {
				t.Fatal("RMS did not use the selected optional bridge", proxy)
			}
			for key, want := range before {
				raw, _ := json.Marshal(k.objects[key])
				if string(raw) != want {
					t.Fatalf("simulator attachment changed VM backend %s", key)
				}
			}
			for _, command := range k.commands {
				joined := strings.Join(command, " ")
				if strings.Contains(joined, vm.Namespace) || strings.Contains(joined, vm.RMSNamespace) {
					t.Fatalf("simulator command targeted VM backend: %s", joined)
				}
			}
		})
	}
}

func TestSharedCorePairsServiceAndRoutesOnlyFixtureDevices(t *testing.T) {
	r, s, records := prepared(t)
	p, err := (Client{RPC: fakeRPC(records)}).makePlan(context.Background(), r, s)
	if err != nil {
		t.Fatal(err)
	}
	r.SharedSiteAgentNamespace = "nico-rest"
	_, config := runtimeObjects(r)
	obj(config["data"])["site.toml"] = "[site_explorer]\nexplore_mode = \"libredfish\"\nconcurrent_explorations = 8\n"
	if err := configureFleetExplorer(config, r); err != nil {
		t.Fatal(err)
	}
	siteConfig := str(obj(config["data"])["site.toml"])
	for _, setting := range []string{"explore_mode = \"libredfish\"", "concurrent_explorations = 8", "create_switches = true", "create_power_shelves = true"} {
		if !strings.Contains(siteConfig, setting) {
			t.Fatalf("missing %s after shared setup", setting)
		}
	}
	routes := fleetLocalRoutes(r, p, true)
	for _, d := range p.Devices {
		if !strings.Contains(routes, "local "+d.IP+" dev lo") {
			t.Fatalf("missing device route: %s", routes)
		}
	}
	if strings.Contains(routes, "/") {
		t.Fatalf("shared Core captured a subnet: %s", routes)
	}
	for _, tc := range []string{"paired", "wrong-site", "wrong-core", "wrong-selector"} {
		t.Run(tc, func(t *testing.T) {
			k := preflightCluster(r)
			agent := map[string]any{"CLUSTER_ID": r.SiteID, "CORE_GRPC_ADDRESS": r.CoreService + "." + r.Namespace + ".svc.cluster.local:1079"}
			selector := map[string]any{"app": "core"}
			switch tc {
			case "wrong-site":
				agent["CLUSTER_ID"] = "unrelated-site"
			case "wrong-core":
				agent["CORE_GRPC_ADDRESS"] = "another-api.other-core.svc.cluster.local:1079"
			case "wrong-selector":
				selector["app"] = "another-core"
			}
			k.objects[objectKey(r.SharedSiteAgentNamespace, "configmap", r.SiteAgentConfigMap)] = map[string]any{"data": agent}
			k.objects[objectKey(r.Namespace, "service", r.CoreService)] = map[string]any{"spec": map[string]any{"selector": selector}}
			_, _, err := (Client{Kube: k}).preflight(context.Background(), r, p)
			if (err == nil) != (tc == "paired") || k.writes != 0 {
				t.Fatalf("admission %s: %v, writes=%d", tc, err, k.writes)
			}
		})
	}
}

func TestSharedPlanIgnoresOtherHostsAndRejectsConflictingDeclarations(t *testing.T) {
	r, s, records := prepared(t)
	r.SharedSiteAgentNamespace = "nico-rest"
	r.GoScoutImage = "registry.example/scout@sha256:" + strings.Repeat("a", 64)
	r.DPUAgentImage, r.GoScoutWorkers, r.ValidationCatalogTag = r.GoScoutImage, 1, "workshop"
	conflict := false
	c := Client{RPC: func(ctx context.Context, method string, in map[string]any) (map[string]any, error) {
		result, err := fakeRPC(records)(ctx, method, in)
		if err == nil && method == "GetAllExpectedMachines" {
			rows := array(result["expectedMachines"])
			foreignMAC := "02:00:11:22:33:44"
			if conflict {
				foreignMAC = str(obj(rows[0])["bmcMacAddress"])
			}
			result["expectedMachines"] = append(rows, map[string]any{"bmcMacAddress": foreignMAC}, map[string]any{"bmcMacAddress": "02:00:11:22:33:45"})
		}
		return result, err
	}}
	if p, err := c.makePlan(context.Background(), r, s); err != nil || len(p.Devices) != 1 {
		t.Fatalf("expected only the workshop host: %v", err)
	}
	conflict = true
	if _, err := c.makePlan(context.Background(), r, s); err == nil {
		t.Fatal("accepted an unrelated expected host claiming the workshop BMC MAC")
	}
}

func TestSharedProxyPublishesOnlyModeledAddressesAndLeavesFreshRMSAlone(t *testing.T) {
	r := request()
	r.SharedSiteAgentNamespace = "nico-rest"
	p := plan{Devices: []device{{IP: "198.18.0.4", Port: 17000, HostIP: "192.168.49.198"},
		{IP: "198.18.0.5", Port: 17001, NVOSIP: "198.18.0.6", NVUEPort: 25000, SSHPort: 25001, NMXCPort: 25002}}}
	services, err := sharedProxyServices(r, p)
	if err != nil || len(services) != 3 {
		t.Fatalf("shared proxy Services: %v (%d)", err, len(services))
	}
	for i, ip := range []string{"198.18.0.4", "198.18.0.5", "198.18.0.6"} {
		spec := obj(services[i]["spec"])
		if spec["externalIPs"].([]string)[0] != ip || obj(spec["selector"])[ownerKey] != r.Name {
			t.Fatalf("incorrect proxy selection: %v", spec)
		}
	}
	ports := obj(services[2]["spec"])["ports"].([]map[string]any)
	if len(ports) != 3 || ports[2]["targetPort"] != 25002 || ports[2]["port"] != 9370 {
		t.Fatalf("incorrect switch mapping: %v", ports)
	}
	k := newCluster()
	dep, _ := rmsObjects(r)
	if err := (Client{Kube: k}).installRMS(context.Background(), r, p, dep); err != nil || k.writes != 0 {
		t.Fatalf("shared mode modified fresh RMS: %v", err)
	}
	p.Devices[1].NMXCPort = 17000
	if _, err := sharedProxyServices(r, p); err == nil {
		t.Fatal("accepted two devices using one published port")
	}
}

func TestSharedAdminPoolRequiresExistingContainingSegment(t *testing.T) {
	r := request()
	r.SharedSiteAgentNamespace = "nico-rest"
	r.AdminNetwork = "192.168.49.192/28"
	for _, cidr := range []string{"192.168.49.0/24", "192.168.49.192/29", "192.168.50.0/24"} {
		c := Client{RPC: func(_ context.Context, method string, _ map[string]any) (map[string]any, error) {
			switch method {
			case "FindNetworkSegmentIds":
				return map[string]any{"networkSegmentsIds": []any{"some-id"}}, nil
			case "FindNetworkSegmentsByIds":
				segment := map[string]any{"metadata": map[string]any{"name": "site-admin"}, "config": map[string]any{"segmentType": "ADMIN", "prefixes": []any{map[string]any{"prefix": cidr}}}}
				return map[string]any{"networkSegments": []any{segment}}, nil
			}
			return map[string]any{}, nil
		}}
		creates, _, err := c.enrollmentPlan(context.Background(), r, plan{})
		if (err == nil) != (cidr == "192.168.49.0/24") {
			t.Fatalf("prefix %s: %v", cidr, err)
		}
		for _, segment := range creates {
			if segment["segmentType"] == "ADMIN" {
				t.Fatal("created another admin segment")
			}
		}
	}
}

func TestNodeAccessWaitsForOwnedInstallerSecret(t *testing.T) {
	kube := newCluster()
	client := Client{Kube: kube}
	r := Request{Name: "fleet", Namespace: "core", SimulatedNodeAccessSecret: "node-access"}
	ctx := context.Background()
	dep, _ := runtimeObjects(r)
	spec := obj(obj(obj(dep["spec"])["template"])["spec"])
	spec["volumes"] = []any{map[string]any{"name": r.Name + "-node-access"}}
	if _, err := client.nodeAccessAvailable(ctx, r, dep); err == nil || kube.writes != 0 {
		t.Fatal("replaced a missing Secret on an existing deployment")
	}
	delete(spec, "volumes")
	if ready, err := client.nodeAccessAvailable(ctx, r, dep); ready || err != nil {
		t.Fatal(ready, err)
	}
	key := objectKey(r.Namespace, "secret", r.SimulatedNodeAccessSecret)
	labels := map[string]any{"dsx.nvidia.com/simulated-fleet": "other"}
	kube.objects[key] = map[string]any{"metadata": map[string]any{"labels": labels}}
	if _, err := client.nodeAccessAvailable(ctx, r, dep); err == nil {
		t.Fatal("accepted another fleet's node credentials")
	}
	labels["dsx.nvidia.com/simulated-fleet"] = r.Name
	kube.objects[key]["data"] = map[string]any{"config.json": "e30="}
	if ready, err := client.nodeAccessAvailable(ctx, r, dep); !ready || err != nil {
		t.Fatal(ready, err)
	}
}
