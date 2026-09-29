// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

type fakeKube struct {
	objects        map[string]map[string]any
	release        bool
	manifest       string
	commands       [][]string
	inputs         [][]byte
	mutations      int
	patches        int
	kustomizations [][]byte
	failInstall    bool
	failUninstall  error
	dialError      error
	pods           map[string]string
	podErrors      map[string]error
}

func newFake() *fakeKube {
	return &fakeKube{objects: map[string]map[string]any{}, pods: map[string]string{}, podErrors: map[string]error{}}
}
func key(ns, kind, name string) string { return ns + "/" + kind + "/" + name }
func (f *fakeKube) Get(_ context.Context, ns, kind, name string) (map[string]any, error) {
	return f.objects[key(ns, kind, name)], nil
}
func (f *fakeKube) Apply(_ context.Context, object map[string]any) error {
	f.mutations++
	f.objects[key(fmt.Sprint(field(object, "metadata", "namespace")), strings.ToLower(fmt.Sprint(object["kind"])), fmt.Sprint(field(object, "metadata", "name")))] = object
	return nil
}
func (f *fakeKube) Delete(_ context.Context, ns, kind, name string) error {
	f.mutations++
	delete(f.objects, key(ns, kind, name))
	return nil
}
func (f *fakeKube) EnsureNamespace(context.Context, string) error        { f.mutations++; return nil }
func (f *fakeKube) WaitDeployment(context.Context, string, string) error { return nil }
func (f *fakeKube) Diagnostics(context.Context, string, string) string   { return "rms-pod: Pending" }
func (f *fakeKube) DialContext(_ context.Context, network, address string) (net.Conn, error) {
	if network != "tcp" || address != "10.152.183.20:8801" {
		return nil, fmt.Errorf("unexpected dial %s/%s", network, address)
	}
	if f.dialError != nil {
		return nil, f.dialError
	}
	a, b := net.Pipe()
	_ = b.Close()
	return a, nil
}
func (f *fakeKube) Kubectl(_ context.Context, input []byte, args ...string) ([]byte, error) {
	f.commands = append(f.commands, args)
	if args[0] == "get" && args[1] == "pods" {
		namespace := ""
		for i, arg := range args {
			if arg == "--namespace" && i+1 < len(args) {
				namespace = args[i+1]
			}
		}
		if namespace == "" {
			return nil, errors.New("Pod query must specify a namespace")
		}
		if f.pods[namespace] == "" {
			return []byte(`{"items":[]}`), f.podErrors[namespace]
		}
		return []byte(f.pods[namespace]), f.podErrors[namespace]
	}
	f.mutations++
	f.patches++
	var patch map[string]any
	if err := json.Unmarshal(input, &patch); err != nil {
		return nil, err
	}
	deployment := f.objects[key("rack-manager", "deployment", "rms-api-server")]
	spec := deployment["spec"].(map[string]any)
	spec["strategy"] = field(patch, "spec", "strategy")
	spec["template"] = field(patch, "spec", "template")
	return nil, nil
}
func (f *fakeKube) Helm(_ context.Context, input []byte, args ...string) ([]byte, error) {
	f.commands = append(f.commands, args)
	f.inputs = append(f.inputs, input)
	switch args[0] {
	case "show":
		return []byte("apiVersion: v2\nname: rms\n"), nil
	case "list":
		if f.release {
			return []byte(`[{"name":"rack-manager"}]`), nil
		}
		return []byte(`[]`), nil
	case "template":
		if f.manifest != "" {
			return []byte(f.manifest), nil
		}
		return []byte(validManifest), nil
	case "upgrade":
		f.mutations++
		f.release = true
		if f.failInstall {
			return nil, errors.New("install failed")
		}
		deployment := ownedDeployment()
		deployment["spec"] = map[string]any{"replicas": 1, "strategy": map[string]any{"type": "Recreate"}, "template": map[string]any{"spec": map[string]any{"terminationGracePeriodSeconds": 330}}}
		f.objects[key("rack-manager", "deployment", "rms-api-server")] = deployment
		f.objects[key("rack-manager", "service", "rms-api-server")] = map[string]any{"spec": map[string]any{"clusterIP": "10.152.183.20"}}
	case "uninstall":
		f.mutations++
		if f.failUninstall != nil {
			return nil, f.failUninstall
		}
		f.release = false
		delete(f.objects, key("rack-manager", "deployment", "rms-api-server"))
	default:
		return nil, fmt.Errorf("unexpected Helm operation %s", args[0])
	}
	return nil, nil
}
func (f *fakeKube) HelmWithKustomize(ctx context.Context, input, kustomization []byte, args ...string) ([]byte, error) {
	f.kustomizations = append(f.kustomizations, append([]byte(nil), kustomization...))
	return f.Helm(ctx, input, args...)
}
func ownedDeployment() map[string]any {
	return map[string]any{"metadata": map[string]any{"annotations": map[string]any{"meta.helm.sh/release-name": "rack-manager", "meta.helm.sh/release-namespace": "rack-manager"}}, "spec": map[string]any{"replicas": 1}}
}
func ownedFake() *fakeKube {
	f := newFake()
	f.release = true
	f.objects[key("rack-manager", "configmap", markerName("rack-manager"))] = ownershipMarker("rack-manager", "rack-manager")
	f.objects[key("rack-manager", "deployment", "rms-api-server")] = ownedDeployment()
	return f
}
func labRequest() Request {
	return Request{Namespace: "rack-manager", Release: "rack-manager", ChartPath: "/src/nv-rms/helm", ImageRepository: "registry.example/rms", ImageTag: "v1.2.3", Insecure: true}
}

const validManifest = `apiVersion: apps/v1
kind: Deployment
metadata:
  name: rms-api-server
  namespace: rack-manager
spec:
  replicas: 1
  strategy:
    type: Recreate
  template:
    spec:
      terminationGracePeriodSeconds: 330
      containers:
        - name: rms-api-server
          image: registry.example/rms:v1.2.3
---
apiVersion: v1
kind: Service
metadata:
  name: rms-api-server
  namespace: rack-manager
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: rms-api-config
  namespace: rack-manager
data:
  config.toml: "port = 8801"
`

func TestDeployLifecycleIsPartOfEveryHelmInstallWithoutLivePatches(t *testing.T) {
	f := newFake()
	c := Client{Kube: f}
	for range 2 {
		result, err := c.Deploy(context.Background(), labRequest())
		if err != nil {
			t.Fatal(err)
		}
		if result.Validation != "deployment-rollout-and-tcp" || result.Endpoint != "http://rms-api-server.rack-manager.svc.cluster.local:8801" {
			t.Fatalf("unexpected result: %#v", result)
		}
	}
	if f.patches != 0 {
		t.Fatalf("lifecycle policy patched %d times", f.patches)
	}
	if len(f.kustomizations) != 4 {
		t.Fatalf("preflight/install did not share post-rendering on each deployment: %d calls", len(f.kustomizations))
	}
	for _, overlay := range f.kustomizations {
		if string(overlay) != string(lifecycleKustomization("rack-manager")) {
			t.Fatal("Helm lifecycle overlay changed between preflight and install")
		}
	}
	deployment := f.objects[key("rack-manager", "deployment", "rms-api-server")]
	if field(deployment, "spec", "strategy", "type") != "Recreate" || fmt.Sprint(field(deployment, "spec", "template", "spec", "terminationGracePeriodSeconds")) != "330" {
		t.Fatal("missing single-process shutdown policy")
	}
}

func TestDeployRejectsUnownedReleaseBeforeMutation(t *testing.T) {
	f := newFake()
	f.release = true
	_, err := (Client{Kube: f}).Deploy(context.Background(), labRequest())
	if err == nil || !strings.Contains(err.Error(), "refusing to adopt") || f.mutations != 0 {
		t.Fatalf("err=%v mutations=%d", err, f.mutations)
	}
}

func TestDeployRejectsForeignMarkerAndDeployment(t *testing.T) {
	for _, kind := range []string{"marker", "deployment", "orphan"} {
		t.Run(kind, func(t *testing.T) {
			f := ownedFake()
			switch kind {
			case "marker":
				f.objects[key("rack-manager", "configmap", markerName("rack-manager"))]["data"] = map[string]any{"release": "foreign"}
			case "deployment":
				f.objects[key("rack-manager", "deployment", "rms-api-server")]["metadata"] = map[string]any{}
			case "orphan":
				f.release = false
			}
			if _, err := (Client{Kube: f}).Deploy(context.Background(), labRequest()); err == nil || f.mutations != 0 {
				t.Fatalf("expected ownership rejection: %v", err)
			}
		})
	}
}

func TestDeployRejectsUnsafeChartBeforeMutation(t *testing.T) {
	for _, manifest := range []string{
		strings.ReplaceAll(validManifest, "namespace: rack-manager", "namespace: shared"),
		validManifest + "---\nkind: Job\nmetadata:\n  name: drop-database\n  namespace: rack-manager\n  annotations:\n    helm.sh/hook: pre-delete\n",
		strings.ReplaceAll(validManifest, "replicas: 1", "replicas: 2"),
		strings.ReplaceAll(validManifest, "registry.example/rms:v1.2.3", "foreign/image:latest"),
		strings.ReplaceAll(validManifest, "terminationGracePeriodSeconds: 330", "terminationGracePeriodSeconds: 30"),
		"secret: [\nplaintext-password: sensitive-value\n",
	} {
		f := newFake()
		f.manifest = manifest
		_, err := (Client{Kube: f}).Deploy(context.Background(), labRequest())
		if err == nil || f.mutations != 0 || strings.Contains(err.Error(), "sensitive-value") {
			t.Fatalf("unsafe render accepted/leaked: %v", err)
		}
	}
}

func TestInstallFailureRetainsMarkerForRetry(t *testing.T) {
	f := newFake()
	f.failInstall = true
	_, err := (Client{Kube: f}).Deploy(context.Background(), labRequest())
	if err == nil || !strings.Contains(err.Error(), "RMS pod status") {
		t.Fatalf("missing actionable failure: %v", err)
	}
	if f.objects[key("rack-manager", "configmap", markerName("rack-manager"))] == nil {
		t.Fatal("lost ownership after install failure")
	}
	f.failInstall = false
	if _, err = (Client{Kube: f}).Deploy(context.Background(), labRequest()); err != nil {
		t.Fatal(err)
	}
}

func TestUninstallSuppressesHooksAndPreservesOtherResources(t *testing.T) {
	f := ownedFake()
	f.objects[key("rack-manager", "persistentvolumeclaim", "firmware")] = map[string]any{"kind": "PersistentVolumeClaim"}
	req := DestroyRequest{Namespace: "rack-manager", Release: "rack-manager"}
	result, err := (Client{Kube: f}).Destroy(context.Background(), req)
	if err != nil || !result.Removed || !result.DataRetained {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	found := false
	for _, args := range f.commands {
		if args[0] == "uninstall" {
			command := strings.Join(args, " ")
			found = strings.Contains(command, "--no-hooks") && strings.Contains(command, "--cascade foreground") && strings.Contains(command, "--wait")
		}
	}
	if !found || f.objects[key("rack-manager", "persistentvolumeclaim", "firmware")] == nil {
		t.Fatal("uninstall must wait for dependent Pods, suppress hooks and preserve data")
	}
	result, err = (Client{Kube: f}).Destroy(context.Background(), req)
	if err != nil || result.Removed {
		t.Fatalf("repeat cleanup not idempotent: %+v %v", result, err)
	}
}

func TestUninstallFailureRetainsOwnershipForRetry(t *testing.T) {
	f := ownedFake()
	f.failUninstall = errors.New("uninstall failed")
	req := DestroyRequest{Namespace: "rack-manager", Release: "rack-manager"}
	result, err := (Client{Kube: f}).Destroy(context.Background(), req)
	if err == nil || result.Removed {
		t.Fatalf("failed uninstall reported success: result=%+v err=%v", result, err)
	}
	if f.objects[key("rack-manager", "configmap", markerName("rack-manager"))] == nil {
		t.Fatal("failed uninstall discarded ownership needed for retry")
	}
	f.failUninstall = nil
	result, err = (Client{Kube: f}).Destroy(context.Background(), req)
	if err != nil || !result.Removed || f.objects[key("rack-manager", "configmap", markerName("rack-manager"))] != nil {
		t.Fatalf("retry did not finish owned removal: result=%+v err=%v", result, err)
	}
}

func TestUninstallRetryRetainsOwnershipUntilRMSPodsStop(t *testing.T) {
	for _, test := range []struct {
		name, pods string
		podError   error
	}{
		{"terminating", `{"items":[{"metadata":{"name":"rms-api-server-abc","deletionTimestamp":"2026-09-29T00:00:00Z"},"status":{"phase":"Running"}}]}`, nil},
		{"orphan", `{"items":[{"metadata":{"name":"orphan","labels":{"app":"rms-api-server"}},"status":{"phase":"Pending"}}]}`, nil},
		{"unknown-phase", `{"items":[{"metadata":{"name":"orphan","labels":{"app.kubernetes.io/name":"rms-api-server"}}}]}`, nil},
		{"forbidden", "", errors.New("forbidden")},
		{"invalid-list", "invalid", nil},
		{"missing-list", "{}", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := ownedFake()
			f.failUninstall = context.DeadlineExceeded
			req := DestroyRequest{Namespace: "rack-manager", Release: "rack-manager"}
			if _, err := (Client{Kube: f}).Destroy(context.Background(), req); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("uninstall timeout was lost: %v", err)
			}
			// A timed-out Helm uninstall can remove its release record, while
			// Pods from the deleted Deployment are still shutting down.
			f.failUninstall, f.release = nil, false
			delete(f.objects, key("rack-manager", "deployment", "rms-api-server"))
			f.pods["rack-manager"], f.podErrors["rack-manager"] = test.pods, test.podError
			before := f.mutations
			_, err := (Client{Kube: f}).Destroy(context.Background(), req)
			if err == nil || f.mutations != before || f.objects[key("rack-manager", "configmap", markerName("rack-manager"))] == nil {
				t.Fatalf("unsafe retry discarded ownership: err=%v mutations=%d", err, f.mutations-before)
			}
			f.pods["rack-manager"], f.podErrors["rack-manager"] = "", nil
			result, err := (Client{Kube: f}).Destroy(context.Background(), req)
			if err != nil || result.Removed || f.objects[key("rack-manager", "configmap", markerName("rack-manager"))] != nil {
				t.Fatalf("retry after Pod shutdown failed: result=%+v err=%v", result, err)
			}
		})
	}
}

func TestUninstallChecksRMSPodsAfterHelmAndKeepsNamespacesSeparate(t *testing.T) {
	f := ownedFake()
	f.pods["rack-manager"] = `{"items":[{"metadata":{"name":"rms-api-server-abc"},"status":{"phase":"Running"}}]}`
	req := DestroyRequest{Namespace: "rack-manager", Release: "rack-manager", ClientsDetached: true}
	_, err := (Client{Kube: f}).Destroy(context.Background(), req)
	if err == nil || f.release || f.objects[key("rack-manager", "configmap", markerName("rack-manager"))] == nil {
		t.Fatalf("remaining RMS Pod after Helm removal was ignored: %v", err)
	}
	// Detached NICo callers may still run in their own namespace. Terminal
	// RMS Pods and unrelated workloads are safe for ownership cleanup.
	f.pods["nico-system"] = `{"items":[{"metadata":{"name":"nico-api-abc"},"status":{"phase":"Running"}}]}`
	f.pods["rack-manager"] = `{"items":[{"metadata":{"name":"rms-api-server-abc"},"status":{"phase":"Succeeded"}},{"metadata":{"name":"other"},"status":{"phase":"Running"}}]}`
	if _, err = (Client{Kube: f}).Destroy(context.Background(), req); err != nil {
		t.Fatalf("RMS shutdown check used unrelated Pods: %v", err)
	}
}

func TestUninstallBlocksLiveNICoUntilDetached(t *testing.T) {
	f := ownedFake()
	f.objects[key("nico-system", "deployment", "nico-api")] = map[string]any{"spec": map[string]any{"replicas": 1}}
	_, err := (Client{Kube: f}).Destroy(context.Background(), DestroyRequest{Namespace: "rack-manager", Release: "rack-manager"})
	if err == nil || f.mutations != 0 {
		t.Fatal("removed RMS with active NICo callers")
	}
	if _, err = (Client{Kube: f}).Destroy(context.Background(), DestroyRequest{Namespace: "rack-manager", Release: "rack-manager", ClientsDetached: true}); err != nil {
		t.Fatal(err)
	}
}

func TestUninstallWaitsForActualNICoPodTermination(t *testing.T) {
	for _, test := range []struct {
		name, pods string
		podError   error
		blocked    bool
	}{
		{"terminating", `{"items":[{"metadata":{"name":"nico-api-abc","deletionTimestamp":"2026-09-29T00:00:00Z"},"status":{"phase":"Running"}}]}`, nil, true},
		{"orphan", `{"items":[{"metadata":{"name":"orphan","labels":{"app.kubernetes.io/name":"nico-api"}},"status":{"phase":"Pending"}}]}`, nil, true},
		{"finished-job", `{"items":[{"metadata":{"name":"nico-api-migration"},"status":{"phase":"Succeeded"}}]}`, nil, false},
		{"other-workload", `{"items":[{"metadata":{"name":"other"},"status":{"phase":"Running"}}]}`, nil, false},
		{"forbidden", "", errors.New("forbidden"), true},
		{"invalid-list", "invalid", nil, true},
		{"missing-list", "{}", nil, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := ownedFake()
			f.objects[key("nico-system", "deployment", "nico-api")] = map[string]any{"spec": map[string]any{"replicas": 0}}
			f.pods["nico-system"], f.podErrors["nico-system"] = test.pods, test.podError
			_, err := (Client{Kube: f}).Destroy(context.Background(), DestroyRequest{Namespace: "rack-manager", Release: "rack-manager"})
			if (err != nil) != test.blocked || (test.blocked && f.mutations != 0) {
				t.Fatalf("err=%v mutations=%d blocked=%t", err, f.mutations, test.blocked)
			}
		})
	}
}

func TestValidationAndDryRunRequireNoCluster(t *testing.T) {
	for _, edit := range []func(*Request){
		func(r *Request) { r.ImageTag = "latest" }, func(r *Request) { r.ImageTag = "main" }, func(r *Request) { r.ChartPath = "relative" },
		func(r *Request) { r.Insecure = false }, func(r *Request) { r.DatabaseMode = "external" },
		func(r *Request) { r.DatabaseMode = "standalone" }, func(r *Request) { r.ImageRepository = "repo:tag" },
	} {
		req := labRequest()
		edit(&req)
		if _, err := (Client{DryRun: true}).Deploy(context.Background(), req); err == nil {
			t.Fatalf("accepted invalid request: %+v", req)
		}
	}
	if _, err := (Client{DryRun: true}).Deploy(context.Background(), labRequest()); err != nil {
		t.Fatal(err)
	}
	if _, err := (Client{DryRun: true}).Destroy(context.Background(), DestroyRequest{Namespace: "rack-manager", Release: "rack-manager"}); err != nil {
		t.Fatal(err)
	}
}

func TestOverridesDisableDestructiveAndOptionalDependencies(t *testing.T) {
	req, _ := normalizeDeploy(labRequest())
	raw, err := values(req)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err = yaml.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, keys := range [][]string{{"dropDatabaseOnUninstall"}, {"apiServer", "serviceMonitor", "enabled"}, {"certificates", "enabled"}, {"postgres", "enabled"}, {"rmsPostgres", "patchExternalCluster", "enabled"}} {
		if field(decoded, keys...) != false {
			t.Fatalf("missing false override for %v", keys)
		}
	}
}

// TestAuthoritativeChartRendering exercises the real chart without creating any
// cluster resources. The chart is supplied by the caller, never copied here.
func TestAuthoritativeChartRendering(t *testing.T) {
	chart := os.Getenv("RMS_TEST_CHART_PATH")
	if chart == "" {
		t.Skip("set RMS_TEST_CHART_PATH to an nv-rms Helm chart checkout")
	}
	if _, err := osexec.LookPath("helm"); err != nil {
		t.Skip("Helm is unavailable")
	}
	for _, profile := range []struct {
		name, mode, site string
		insecure         bool
		wantErr          bool
	}{
		{name: "memory-lab", mode: "memory", insecure: true},
		{name: "secure-memory", mode: "memory", site: "apiServer:\n  tls:\n    existingSecret: rms-api-tls\n  defaultSwitchDomain: lab.example\n  clientTlsCertificates:\n    - domain: lab.example\n      secret: rms-switch-client\n"},
		{name: "secure-external", mode: "external", site: "apiServer:\n  tls:\n    existingSecret: rms-api-tls\n  defaultSwitchDomain: lab.example\n  clientTlsCertificates:\n    - domain: lab.example\n      secret: rms-switch-client\ndatabase:\n  host: postgres.lab.svc.cluster.local\n  name: rms_lab\n  credentialsSecret: rms-database-credentials\n"},
		{name: "external-placeholders", mode: "external", insecure: true, site: "{}\n", wantErr: true},
	} {
		t.Run(profile.name, func(t *testing.T) {
			req := labRequest()
			req.ChartPath, req.DatabaseMode, req.Insecure = chart, profile.mode, profile.insecure
			if profile.site != "" {
				req.ValuesPath = filepath.Join(t.TempDir(), "site-values.yaml")
				if err := os.WriteFile(req.ValuesPath, []byte(profile.site), 0600); err != nil {
					t.Fatal(err)
				}
			}
			req, err := normalizeDeploy(req)
			if err != nil {
				t.Fatal(err)
			}
			overrides, err := values(req)
			if err != nil {
				t.Fatal(err)
			}
			args := append([]string{"template", req.Release, req.ChartPath}, chartArgs(req)...)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			command := osexec.CommandContext(ctx, "helm", args...)
			command.Stdin = strings.NewReader(string(overrides))
			out, err := command.Output()
			if err != nil {
				t.Fatalf("render authoritative chart: %v", err)
			}
			out = postRenderLifecycle(t, out, req.Namespace)
			err = validateManifest(out, req)
			if (err != nil) != profile.wantErr {
				t.Fatalf("manifest validation error=%v, wantErr=%v", err, profile.wantErr)
			}
			if err = validateLifecycle(out); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func postRenderLifecycle(t *testing.T, raw []byte, namespace string) []byte {
	t.Helper()
	if _, err := osexec.LookPath("kubectl"); err != nil {
		t.Fatal("kubectl is required to test RMS Helm post-rendering")
	}
	dir := t.TempDir()
	for name, contents := range map[string][]byte{"resources.yaml": raw, "kustomization.yaml": lifecycleKustomization(namespace)} {
		if err := os.WriteFile(filepath.Join(dir, name), contents, 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	output, err := osexec.CommandContext(ctx, "kubectl", "kustomize", dir).CombinedOutput()
	if err != nil {
		t.Fatalf("post-render lifecycle: %v: %s", err, output)
	}
	return output
}
