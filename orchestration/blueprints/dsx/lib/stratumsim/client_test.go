// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/api"
)

const testDataset = `name: test-rack
equipment:
  - label: compute-1
    type: gb200-compute
    protocols:
      - type: redfish
        address: 0.0.0.0
        port: 10000
        password: SECRET-PAYLOAD-DO-NOT-REPORT
  - label: switch-1
    type: gb200-nvlsw
    protocols:
      - type: redfish
        address: 0.0.0.0
        port: 10001
      - type: nvos
        address: 0.0.0.0
        nvue_port: 11001
        ssh_port: 11002
        nmxc_port: 11003
`

type fakeKubernetes struct {
	objects   map[string]map[string]any
	applied   []map[string]any
	deleted   []string
	nextIP    int
	reads     int
	readError error
	dials     []string
}

func newFakeKubernetes() *fakeKubernetes {
	return &fakeKubernetes{objects: map[string]map[string]any{}, nextIP: 10}
}

func objectKey(namespace, kind, name string) string {
	return namespace + "/" + strings.ToLower(kind) + "/" + name
}

func cloneObject(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	payload, _ := json.Marshal(in)
	var out map[string]any
	_ = json.Unmarshal(payload, &out)
	return out
}

func (f *fakeKubernetes) Get(_ context.Context, ns, kind, name string) (map[string]any, error) {
	f.reads++
	if f.readError != nil {
		return nil, f.readError
	}
	return cloneObject(f.objects[objectKey(ns, kind, name)]), nil
}

func (f *fakeKubernetes) Apply(_ context.Context, in map[string]any) error {
	object := cloneObject(in)
	meta := objectMap(object["metadata"])
	if object["kind"] == "Service" && objectMap(object["spec"])["clusterIP"] == nil {
		objectMap(object["spec"])["clusterIP"] = fmt.Sprintf("10.96.0.%d", f.nextIP)
		f.nextIP++
	}
	f.applied = append(f.applied, cloneObject(object))
	f.objects[objectKey(objectString(meta["namespace"]), objectString(object["kind"]), objectString(meta["name"]))] = object
	return nil
}

func (f *fakeKubernetes) Delete(_ context.Context, ns, kind, name string) error {
	key := objectKey(ns, kind, name)
	f.deleted = append(f.deleted, key)
	delete(f.objects, key)
	return nil
}

func (f *fakeKubernetes) EnsureNamespace(_ context.Context, name string) error {
	f.objects[objectKey("", "Namespace", name)] = map[string]any{"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": name}}
	return nil
}

func (*fakeKubernetes) WaitDeployment(context.Context, string, string) error { return nil }
func (*fakeKubernetes) Diagnostics(context.Context, string, string) string   { return "test diagnostics" }

func (f *fakeKubernetes) Kubectl(_ context.Context, _ []byte, args ...string) ([]byte, error) {
	namespace, selector := "", ""
	for i, arg := range args {
		if arg == "--namespace" {
			namespace = args[i+1]
		}
		if arg == "--selector" {
			selector = args[i+1]
		}
	}
	_, instance, _ := strings.Cut(selector, "=")
	items := []map[string]any{}
	for _, object := range f.objects {
		meta := objectMap(object["metadata"])
		if len(args) > 1 && args[1] == "persistentvolumes" {
			if object["kind"] == "PersistentVolume" {
				items = append(items, cloneObject(object))
			}
			continue
		}
		if object["kind"] == "Service" && meta["namespace"] == namespace && objectMap(meta["labels"])[instanceKey] == instance {
			items = append(items, cloneObject(object))
		}
	}
	return json.Marshal(map[string]any{"items": items})
}

func (f *fakeKubernetes) DialContext(_ context.Context, _, address string) (net.Conn, error) {
	f.dials = append(f.dials, address)
	one, two := net.Pipe()
	_ = two.Close()
	return one, nil
}

type fakeSimulator struct{ loaded, started int }

func (*fakeSimulator) InitialBuilderRevision(_ context.Context, _ string, source []byte) (api.BuilderRevision, error) {
	return api.BuilderRevision{Revision: 1, YAML: string(source)}, nil
}
func (*fakeSimulator) WaitHealthy(context.Context) error { return nil }
func (f *fakeSimulator) EnsureLoaded(context.Context, *api.Dataset) (api.LoadResult, error) {
	f.loaded++
	return api.LoadResult{Loaded: true}, nil
}
func (f *fakeSimulator) Start(context.Context, *api.Dataset, []api.Equipment) ([]api.Device, error) {
	f.started++
	// Deliberately differ from source ports: only observed runtime ports are
	// valid Service targets when an image allocates listeners dynamically.
	return []api.Device{
		{Label: "compute-1", Type: "gb200-compute", Connections: []api.Connection{{Protocol: "Redfish", Address: "0.0.0.0", Port: 30101}}},
		{Label: "switch-1", Type: "gb200-nvlsw", Connections: []api.Connection{
			{Protocol: "Redfish", Address: "0.0.0.0", Port: 30102},
			{Protocol: "NVUE", Address: "0.0.0.0", Port: 31001},
			{Protocol: "SSH/SFTP", Address: "0.0.0.0", Port: 31002},
			{Protocol: "NMX-C", Address: "0.0.0.0", Port: 31003},
		}},
	}, nil
}

func testClient(t *testing.T) (*EquipmentClient, *fakeKubernetes, *fakeSimulator, Request) {
	t.Helper()
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "rack.yaml"), []byte(testDataset), 0600); err != nil {
		t.Fatal(err)
	}
	cluster := newFakeKubernetes()
	sim := &fakeSimulator{}
	client := NewEquipmentClient(cluster, nil, false)
	client.newAPI = func(_ string, _ api.Options) (simulator, error) { return sim, nil }
	return client, cluster, sim, Request{Workspace: workspace, DatasetFile: "rack.yaml", Image: "registry.example/stratumsim:0.3.0"}
}

func TestDeployPublishesObservedPortsAndRetainsAllocatedIPs(t *testing.T) {
	client, cluster, _, req := testClient(t)
	first, err := client.Deploy(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Devices) != 2 {
		t.Fatalf("devices = %v", first.Devices)
	}
	if first.Devices[0].BMC.Ports[0].TargetPort != 30101 {
		t.Fatal("published source port instead of observed port")
	}
	switchDevice := first.Devices[1]
	if switchDevice.BMC.Address == switchDevice.NVOS.Address {
		t.Fatal("BMC and NVOS must have independent management IPs")
	}
	ports := map[int]int{}
	for _, port := range switchDevice.NVOS.Ports {
		ports[port.Port] = port.TargetPort
	}
	if ports[22] != 31002 || ports[443] != 31001 || ports[9370] != 31003 {
		t.Fatalf("incorrect switch routing: %v", ports)
	}
	second, err := client.Deploy(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if first.APIURL != second.APIURL || first.Devices[0].BMC.Address != second.Devices[0].BMC.Address || switchDevice.NVOS.Address != second.Devices[1].NVOS.Address {
		t.Fatal("redeploy changed allocated Service IPs")
	}
	encoded, _ := json.Marshal(cluster.objects)
	if strings.Contains(string(encoded), "SECRET-PAYLOAD") {
		t.Fatal("dataset credentials persisted in Kubernetes manifests")
	}
	if len(cluster.dials) != 10 {
		t.Fatalf("wanted live TCP check of each management port on each run, got %v", cluster.dials)
	}
	var templates []string
	for _, object := range cluster.applied {
		if object["kind"] == "Deployment" {
			encoded, _ := json.Marshal(objectMap(object["spec"])["template"])
			templates = append(templates, string(encoded))
		}
	}
	if len(templates) != 2 || templates[0] != templates[1] {
		t.Fatal("identical redeploy changed the pod template and would trigger a rollout")
	}
}

func TestDatasetChangeRefusedBeforeMutation(t *testing.T) {
	client, cluster, sim, req := testClient(t)
	if _, err := client.Deploy(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	before := len(cluster.applied)
	changed := strings.Replace(testDataset, "name: test-rack", "name: another-rack", 1)
	if err := os.WriteFile(filepath.Join(req.Workspace, req.DatasetFile), []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Deploy(context.Background(), req); err == nil || !strings.Contains(err.Error(), "switch dataset") {
		t.Fatalf("expected dataset refusal, got %v", err)
	}
	if len(cluster.applied) != before || sim.loaded != 1 {
		t.Fatal("changed dataset mutated a live deployment")
	}
}

func TestForeignResourcesAndReadFailuresDoNotBecomeAdoptable(t *testing.T) {
	for _, test := range []string{"foreign", "read failure"} {
		t.Run(test, func(t *testing.T) {
			client, cluster, sim, req := testClient(t)
			if test == "foreign" {
				cluster.objects[objectKey("stratumsim", "deployment", "stratumsim")] = map[string]any{"kind": "Deployment", "metadata": map[string]any{"name": "stratumsim", "namespace": "stratumsim"}}
			} else {
				cluster.readError = errors.New("forbidden")
			}
			if _, err := client.Deploy(context.Background(), req); err == nil {
				t.Fatal("unsafe existing resource accepted")
			}
			if len(cluster.applied) != 0 || sim.loaded != 0 {
				t.Fatal("mutated before ownership preflight finished")
			}
		})
	}
}

func TestDestroyIsScopedAndRepeatable(t *testing.T) {
	client, cluster, _, req := testClient(t)
	if _, err := client.Deploy(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	foreignKey := objectKey("stratumsim", "ConfigMap", "unrelated")
	cluster.objects[foreignKey] = map[string]any{"kind": "ConfigMap", "metadata": map[string]any{"name": "unrelated", "namespace": "stratumsim"}}
	request := DestroyRequest{Confirm: true}
	result, err := client.Destroy(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Removed) != 7 {
		t.Fatalf("removed %v", result.Removed)
	}
	if cluster.objects[foreignKey] == nil || cluster.objects[objectKey("", "Namespace", "stratumsim")] == nil {
		t.Fatal("cleanup removed shared resources")
	}
	result, err = client.Destroy(context.Background(), request)
	if err != nil || len(result.Removed) != 0 {
		t.Fatalf("repeat cleanup: %+v %v", result, err)
	}
}

func TestDestroyChecksEntireOwnershipSetBeforeDeleting(t *testing.T) {
	client, cluster, _, req := testClient(t)
	if _, err := client.Deploy(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	key := objectKey("stratumsim", "Service", deviceServiceName("stratumsim", "switch-1", "nvos"))
	objectMap(objectMap(cluster.objects[key]["metadata"])["labels"])[managedByKey] = "another-owner"
	if _, err := client.Destroy(context.Background(), DestroyRequest{Confirm: true}); err == nil {
		t.Fatal("deleted foreign Service")
	}
	if len(cluster.deleted) != 0 {
		t.Fatal("partially deleted before checking all resources")
	}
}

func TestDryRunMakesNoClusterOrSimulatorCalls(t *testing.T) {
	client, cluster, sim, req := testClient(t)
	client.dryRun = true
	result, err := client.Deploy(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Planned || result.APIURL != "" || cluster.reads != 0 || len(cluster.applied) != 0 || sim.loaded != 0 {
		t.Fatal("dry run accessed external state")
	}
	for _, device := range result.Devices {
		if device.BMC != nil || device.NVOS != nil {
			t.Fatal("dry run invented a live management address")
		}
	}
	if _, err := client.Destroy(context.Background(), DestroyRequest{Confirm: true}); err != nil {
		t.Fatal(err)
	}
	if cluster.reads != 0 || len(cluster.deleted) != 0 {
		t.Fatal("dry destroy accessed external state")
	}
}

func TestValidationRejectsUnpinnedImageAndUnsafeName(t *testing.T) {
	for _, image := range []string{"registry.example/sim", "registry.example/sim:latest", "registry.example/sim:main", "registry.example/sim@sha256:123", "https://registry.example/sim:1"} {
		client, cluster, _, req := testClient(t)
		req.Image = image
		if _, err := client.Deploy(context.Background(), req); err == nil {
			t.Errorf("accepted %q", image)
		}
		if cluster.reads != 0 {
			t.Fatal("image validation happened after cluster access")
		}
	}
	if err := validateIdentity("stratumsim", "name; command"); err == nil {
		t.Fatal("accepted invalid name")
	}
}

func TestReservedRuntimePortsFailBeforeClusterAccess(t *testing.T) {
	for _, port := range []string{"8088", "8089"} {
		client, cluster, _, req := testClient(t)
		fixture := strings.Replace(testDataset, "port: 10000", "port: "+port, 1)
		if err := os.WriteFile(filepath.Join(req.Workspace, req.DatasetFile), []byte(fixture), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := client.Deploy(context.Background(), req); err == nil || !strings.Contains(err.Error(), "reserved") {
			t.Fatalf("accepted reserved listener %s: %v", port, err)
		}
		if cluster.reads != 0 {
			t.Fatal("reserved port validation happened after cluster access")
		}
	}
}

func TestUnsupportedRuntimeProtocolsRemainVisible(t *testing.T) {
	devices, err := runtimeDevices(normalize(Request{}), []api.Device{{Label: "one", Type: "compute", Connections: []api.Connection{
		{Protocol: "Redfish", Address: "0.0.0.0", Port: 12000},
		{Protocol: "Modbus", Address: "0.0.0.0", Port: 12001},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 1 || len(devices[0].UnsupportedProtocols) != 1 || devices[0].UnsupportedProtocols[0] != "Modbus" {
		t.Fatalf("unsupported native protocol vanished: %+v", devices)
	}
}

func TestRepeatDeployReloadsRuntimeAfterPodReplacement(t *testing.T) {
	client, _, firstRuntime, req := testClient(t)
	first, err := client.Deploy(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	replacementRuntime := &fakeSimulator{}
	client.newAPI = func(string, api.Options) (simulator, error) { return replacementRuntime, nil }
	second, err := client.Deploy(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if firstRuntime.loaded != 1 || replacementRuntime.loaded != 1 || replacementRuntime.started != 1 {
		t.Fatal("replacement runtime was not loaded and started")
	}
	if first.Devices[0].BMC.Address != second.Devices[0].BMC.Address {
		t.Fatal("pod replacement changed the retained device Service")
	}
}

func TestDestroyRequiresConfirmationBeforeClusterAccess(t *testing.T) {
	client, cluster, _, _ := testClient(t)
	if _, err := client.Destroy(context.Background(), DestroyRequest{}); err == nil {
		t.Fatal("unconfirmed cleanup accepted")
	}
	if cluster.reads != 0 || len(cluster.deleted) != 0 {
		t.Fatal("unconfirmed cleanup accessed the cluster")
	}
}

func TestPersistentSimulatorOwnershipAndReclaim(t *testing.T) {
	client, cluster, _, req := testClient(t)
	ctx := context.Background()
	req.DatabaseStorageClass, req.RestoreImage = "local-path", "registry.example/devlab:v1"
	class := map[string]any{"reclaimPolicy": "Retain"}
	cluster.objects[objectKey("", "storageclass", req.DatabaseStorageClass)] = class
	if _, err := client.Deploy(ctx, req); err == nil || len(cluster.applied) != 0 {
		t.Fatal("accepted Retain storage")
	}
	class["reclaimPolicy"] = "Delete"
	if _, err := client.Deploy(ctx, req); err != nil {
		t.Fatal(err)
	}
	ns, name := "stratumsim", "stratumsim"
	claim := cluster.objects[objectKey(ns, "persistentvolumeclaim", name+"-data")]
	if claim == nil || !persistentDeployment(cluster.objects[objectKey(ns, "deployment", name)]) {
		t.Fatal("missing durable state")
	}
	meta := objectMap(claim["metadata"])
	meta["uid"] = "claim-uid"
	objectMap(claim["spec"])["volumeName"] = "test-volume"
	pv := map[string]any{"persistentVolumeReclaimPolicy": "Retain", "claimRef": map[string]any{"name": name + "-data", "namespace": ns, "uid": "claim-uid"}}
	cluster.objects[objectKey("", "persistentvolume", "test-volume")] = map[string]any{"kind": "PersistentVolume", "spec": pv}
	destroy := DestroyRequest{Confirm: true}
	if _, err := client.Destroy(ctx, destroy); err == nil || len(cluster.deleted) != 0 {
		t.Fatal("removed resources despite Retain PV")
	}
	pv["persistentVolumeReclaimPolicy"] = "Delete"
	objectMap(pv["claimRef"])["uid"] = "replacement"
	if _, err := client.Destroy(ctx, destroy); err == nil || len(cluster.deleted) != 0 {
		t.Fatal("accepted mismatched bound PV identity")
	}
	objectMap(pv["claimRef"])["uid"] = "claim-uid"
	old := req
	old.DatabaseStorageClass, old.RestoreImage = "", ""
	if _, err := client.Deploy(ctx, old); err == nil {
		t.Fatal("switched running simulator to memory")
	}
	stalled, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if _, err := client.Destroy(stalled, destroy); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected reclaim deadline: %v", err)
	}
	if cluster.objects[objectKey(ns, "configmap", name+"-config")] == nil {
		t.Fatal("lost cleanup marker while PV remained")
	}
	if _, err := client.Destroy(stalled, destroy); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("retry ignored pending volume")
	}
	delete(cluster.objects, objectKey("", "persistentvolume", "test-volume"))
	if _, err := client.Destroy(ctx, destroy); err != nil {
		t.Fatal(err)
	}
	if cluster.objects[objectKey(ns, "secret", name+"-startup")] != nil || cluster.objects[objectKey(ns, "persistentvolumeclaim", name+"-data")] != nil {
		t.Fatal("left private simulator state after destroy")
	}
}

func TestBuilderExportHandoff(t *testing.T) {
	client, _, _, req := testClient(t)
	req.BuilderDesign = "devlab-nvl72"
	result, err := client.Deploy(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if result.BuilderExport == nil || result.BuilderExport.Revision != 1 || result.BuilderExport.DatasetFile == req.DatasetFile {
		t.Fatal("expected a separate Builder export")
	}
	file := filepath.Join(req.Workspace, result.BuilderExport.DatasetFile)
	data, err := os.ReadFile(file)
	if err != nil || string(data) != testDataset {
		t.Fatalf("read exported design: %v", err)
	}
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("expected a private export file")
	}
}
