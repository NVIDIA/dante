// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	resulttypes "github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/types"
	"github.com/nvidia/dante/src/dante/pkg/utils"
	"net"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/api"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

type resourceName struct{ kind, name string }

// Deploy keeps dataset and rack selection immutable within one named runtime.
// Management ports come only from the live API, never from guessed address plans.
func (c *EquipmentClient) Deploy(ctx context.Context, request Request) (Result, error) {
	req := normalize(request)
	if err := validate(req); err != nil {
		return Result{}, err
	}
	source, err := api.ReadDatasetFile(req.Workspace, req.DatasetFile)
	if err != nil {
		return Result{}, err
	}
	dataset, err := api.ParseDataset(source)
	if err != nil {
		return Result{}, err
	}
	selected, err := api.SelectRacks(dataset, req.Racks)
	if err != nil {
		return Result{}, err
	}
	if err := validateSelectedListeners(selected); err != nil {
		return Result{}, err
	}
	selection := selectionHash(selected)
	if req.DatabaseStorageClass != "" && len(source) > 1<<20 {
		return Result{}, fmt.Errorf("persistent simulator dataset exceeds the Kubernetes Secret limit of 1 MiB")
	}
	result := Result{EndpointMode: req.EndpointMode, Namespace: req.Namespace, Name: req.Name, DatasetSHA256: dataset.SHA256, Devices: []Device{}, Planned: c.dryRun}
	if req.EndpointMode == "metadata" {
		result.InitialUEFISecret = req.InitialUEFIPasswordSecret
	}
	if c.dryRun {
		if req.BuilderDesign != "" {
			// Plan downstream inventory from the design without claiming a live export.
			result.BuilderExport = &resulttypes.BuilderExport{DatasetFile: req.DatasetFile}
		}
		for _, item := range selected {
			result.Devices = append(result.Devices, Device{Label: item.Label, Type: item.Type})
		}
		err := danteexec.RecordActionEvent("stratumsim deploy", map[string]any{
			"namespace": req.Namespace, "name": req.Name, "image": req.Image,
			"dataset_sha256": dataset.SHA256, "selected_devices": len(selected),
			"management_endpoints": "allocated and verified during deployment",
		})
		return result, err
	}
	if c.kube == nil {
		return Result{}, fmt.Errorf("StratumSIM requires a Kubernetes client")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(req.TimeoutSeconds)*time.Second)
	defer cancel()
	if req.BootReceiptAuthSecret != "" {
		secret, err := c.kube.Get(ctx, req.Namespace, "secret", req.BootReceiptAuthSecret)
		if err != nil {
			return Result{}, fmt.Errorf("read boot receipt authentication Secret: %w", err)
		}
		data, _ := secret["data"].(map[string]any)
		encoded, _ := data["token"].(string)
		token, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(token) < 32 || len(token) > 512 || strings.IndexFunc(string(token), func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
			return Result{}, fmt.Errorf("boot receipt authentication Secret must contain a 32 to 512 byte printable token without whitespace")
		}
	}
	if req.InitialUEFIPasswordSecret != "" {
		secret, err := c.kube.Get(ctx, req.Namespace, "secret", req.InitialUEFIPasswordSecret)
		if err != nil {
			return Result{}, fmt.Errorf("read initial UEFI password Secret: %w", err)
		}
		data, _ := secret["data"].(map[string]any)
		if password, ok := data["password"].(string); !ok || password == "" {
			return Result{}, fmt.Errorf("initial UEFI password Secret must exist with a nonempty password key")
		}
	}
	log.Info("Checking StratumSIM resource ownership", "namespace", req.Namespace, "name", req.Name)
	resources := []resourceName{
		{"configmap", req.Name + "-config"}, {"configmap", req.Name + "-state"},
		{"deployment", req.Name}, {"service", req.Name + "-api"},
	}
	if req.DatabaseStorageClass != "" {
		resources = append(resources, resourceName{"secret", req.Name + "-startup"}, resourceName{"persistentvolumeclaim", req.Name + "-data"})
		if err := c.checkStorageClass(ctx, req.DatabaseStorageClass); err != nil {
			return Result{}, err
		}
	}
	hasPersistentDeployment := false
	for _, resource := range resources {
		object, err := c.kube.Get(ctx, req.Namespace, resource.kind, resource.name)
		if err != nil {
			return Result{}, fmt.Errorf("read %s/%s: %w", resource.kind, resource.name, err)
		}
		storageResource := resource.kind == "persistentvolumeclaim" || resource.kind == "secret"
		if resource.name == req.Name+"-config" && object != nil {
			existing := objectString(objectMap(objectMap(object["metadata"])["annotations"])[storageClassKey])
			if existing != req.DatabaseStorageClass {
				return Result{}, fmt.Errorf("destroy the simulator before changing its storage class or mode")
			}
		}
		if storageResource && hasPersistentDeployment && object == nil {
			return Result{}, fmt.Errorf("persistent simulator is missing %s/%s; recover or destroy it before redeploying", resource.kind, resource.name)
		}
		if err := checkOwned(object, req.Namespace, req.Name, dataset.SHA256, selection); err != nil {
			return Result{}, err
		}
		if object != nil && resource.kind == "deployment" {
			hasPersistentDeployment = persistentDeployment(object)
			if hasPersistentDeployment != (req.DatabaseStorageClass != "") {
				return Result{}, fmt.Errorf("destroy the simulator before changing its storage mode")
			}
		}
		if object != nil && resource.kind == "persistentvolumeclaim" {
			if objectMap(object["spec"])["storageClassName"] != req.DatabaseStorageClass {
				return Result{}, fmt.Errorf("existing simulator PVC uses a different storage class")
			}
			if err := c.checkBoundVolume(ctx, object); err != nil {
				return Result{}, err
			}
		}
	}
	existingServices, err := c.listServices(ctx, req.Namespace, req.Name)
	if err != nil {
		return Result{}, err
	}
	for _, object := range existingServices {
		if err := checkOwned(object, req.Namespace, req.Name, dataset.SHA256, selection); err != nil {
			return Result{}, err
		}
	}
	if err := c.kube.EnsureNamespace(ctx, req.Namespace); err != nil {
		return Result{}, err
	}
	log.Info("Deploying StratumSIM runtime", "namespace", req.Namespace, "name", req.Name)
	if err := c.kube.Apply(ctx, configMap(req, dataset.SHA256, selection)); err != nil {
		return Result{}, err
	}
	if req.DatabaseStorageClass != "" {
		secret := map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": metadata(req, req.Name+"-startup", dataset.SHA256, selection), "type": "Opaque", "data": map[string]any{"inventory.yaml": base64.StdEncoding.EncodeToString(source)}}
		if err := c.kube.Apply(ctx, secret); err != nil {
			return Result{}, fmt.Errorf("apply private StratumSIM startup Secret: %w", err)
		}
		if err := c.kube.Apply(ctx, storageClaim(req, dataset.SHA256, selection)); err != nil {
			return Result{}, err
		}
	}

	if err := c.kube.Apply(ctx, deployment(req, dataset.SHA256, selection)); err != nil {
		return Result{}, err
	}
	apiService := service(req, req.Name+"-api", dataset.SHA256, selection, []Port{{Protocol: "HTTP", Port: apiPort, TargetPort: apiPort}})
	address, err := c.applyService(ctx, req, dataset.SHA256, selection, apiService)
	if err != nil {
		return Result{}, err
	}
	result.APIURL = "http://" + net.JoinHostPort(address, strconv.Itoa(apiPort))
	if err := c.kube.WaitDeployment(ctx, req.Namespace, req.Name); err != nil {
		diagnosticsCtx, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		return Result{}, fmt.Errorf("wait for StratumSIM deployment: %w; %s", err, c.kube.Diagnostics(diagnosticsCtx, req.Namespace, instanceKey+"="+req.Name))
	}
	sim, err := c.newAPI(result.APIURL, api.Options{ReadyTimeout: time.Duration(req.TimeoutSeconds) * time.Second})
	if err != nil {
		return Result{}, err
	}
	if err := sim.WaitHealthy(ctx); err != nil {
		return Result{}, fmt.Errorf("StratumSIM API health: %w", err)
	}
	if req.BuilderDesign != "" {
		revision, err := sim.InitialBuilderRevision(ctx, req.BuilderDesign, source)
		if err != nil {
			return Result{}, fmt.Errorf("export StratumSIM Builder design: %w", err)
		}
		const exportPath = "stratumsim-builder/equipment.yaml"
		exported := []byte(revision.YAML)
		dataset, err = api.ParseDataset(exported)
		if err != nil || dataset.SHA256 != result.DatasetSHA256 {
			return Result{}, fmt.Errorf("Builder export changed the selected rack topology")
		}
		if err := utils.WritePrivateFile(filepath.Join(req.Workspace, exportPath), exported); err != nil {
			return Result{}, err
		}
		result.BuilderExport = &resulttypes.BuilderExport{DatasetFile: exportPath, DraftID: revision.DraftID.String(), Revision: revision.Revision, ContentSHA256: revision.ContentSHA256}
	}
	log.Info("Loading or reusing StratumSIM dataset", "dataset_sha256", dataset.SHA256)
	runtimeDataset := dataset
	if req.RedfishCompatibilityProxy {
		runtimeDataset, err = dataset.ForRedfishProxy()
		if err != nil {
			return Result{}, err
		}
	}
	if _, err := sim.EnsureLoaded(ctx, runtimeDataset); err != nil {
		return Result{}, fmt.Errorf("load StratumSIM dataset: %w", err)
	}
	log.Info("Starting selected StratumSIM equipment", "selected", len(selected))
	observed, err := sim.Start(ctx, dataset, selected)
	if err != nil {
		return Result{}, fmt.Errorf("start selected StratumSIM equipment: %w", err)
	}
	result.Devices, err = runtimeDevices(req, observed)
	if err != nil {
		return Result{}, err
	}
	if req.EndpointMode == "metadata" {
		for _, svc := range existingServices {
			if objectString(objectMap(svc["metadata"])["name"]) != req.Name+"-api" {
				return Result{}, fmt.Errorf("metadata handoff requires a simulator without published device Services")
			}
		}
		// Return only equipment metadata to consumers. The simulator keeps its management API.
		result.APIURL = ""
		if err := c.kube.Apply(ctx, stateMap(req, dataset.SHA256, selection, []string{req.Name + "-api"}, result)); err != nil {
			return Result{}, err
		}
		log.Info("Equipment metadata handed off", "devices", len(result.Devices), "dataset_sha256", result.DatasetSHA256)
		return result, nil
	}
	if req.EndpointMode == "pod-ports" {
		if len(existingServices) > 1 {
			return Result{}, fmt.Errorf("cannot switch to pod-ports while device Services exist; destroy this simulator or use a separate deployment")
		}
		return c.publishPodPorts(ctx, req, dataset.SHA256, selection, result)
	}
	log.Info("Publishing observed StratumSIM management listeners", "devices", len(result.Devices))
	wanted := map[string]bool{req.Name + "-api": true}
	for _, item := range result.Devices {
		for _, endpoint := range []*Endpoint{item.BMC, item.NVOS} {
			if endpoint != nil {
				if wanted[endpoint.Service] {
					return Result{}, fmt.Errorf("duplicate derived Service name %s", endpoint.Service)
				}
				wanted[endpoint.Service] = true
			}
		}
	}
	if len(wanted) == 1 {
		return Result{}, fmt.Errorf("selected equipment exposes no supported management listeners")
	}
	// Never leave a removed listener reachable at an old device Service. A
	// material topology change requires an explicit destroy or a different name.
	for _, object := range existingServices {
		name := objectString(objectMap(object["metadata"])["name"])
		if !wanted[name] {
			return Result{}, fmt.Errorf("owned Service %s is absent from the observed topology; refusing a stale endpoint set", name)
		}
	}
	serviceNames := make([]string, 0, len(wanted))
	for name := range wanted {
		serviceNames = append(serviceNames, name)
	}
	sort.Strings(serviceNames)
	// Check every prospective Service before changing any management endpoint.
	for _, name := range serviceNames {
		object, err := c.kube.Get(ctx, req.Namespace, "service", name)
		if err != nil {
			return Result{}, err
		}
		if err := checkOwned(object, req.Namespace, req.Name, dataset.SHA256, selection); err != nil {
			return Result{}, err
		}
	}
	if err := c.kube.Apply(ctx, stateMap(req, dataset.SHA256, selection, serviceNames, result)); err != nil {
		return Result{}, err
	}
	log.Info("Checking device management reachability through Kubernetes Services", "services", len(serviceNames)-1)
	for i := range result.Devices {
		for _, endpoint := range []*Endpoint{result.Devices[i].BMC, result.Devices[i].NVOS} {
			if endpoint == nil {
				continue
			}
			object := service(req, endpoint.Service, dataset.SHA256, selection, endpoint.Ports)
			endpoint.Address, err = c.applyService(ctx, req, dataset.SHA256, selection, object)
			if err != nil {
				return Result{}, err
			}
			for _, port := range endpoint.Ports {
				if err := c.waitTCP(ctx, endpoint.Address, port.Port); err != nil {
					return Result{}, fmt.Errorf("device %s %s is not reachable through Service %s: %w", result.Devices[i].Label, port.Protocol, endpoint.Service, err)
				}
			}
		}
	}
	if err := c.kube.Apply(ctx, stateMap(req, dataset.SHA256, selection, serviceNames, result)); err != nil {
		return Result{}, err
	}
	return result, nil
}

func (c *EquipmentClient) applyService(ctx context.Context, req Request, dataset, selection string, desired map[string]any) (string, error) {
	name := objectString(objectMap(desired["metadata"])["name"])
	live, err := c.kube.Get(ctx, req.Namespace, "service", name)
	if err != nil {
		return "", err
	}
	if err := checkOwned(live, req.Namespace, req.Name, dataset, selection); err != nil {
		return "", err
	}
	if live != nil {
		spec := objectMap(live["spec"])
		if kind := objectString(spec["type"]); kind != "" && kind != "ClusterIP" {
			return "", fmt.Errorf("refusing to change non-ClusterIP Service %s", name)
		}
		if objectString(spec["clusterIP"]) == "None" {
			return "", fmt.Errorf("refusing to replace headless Service %s", name)
		}
		for _, key := range []string{"clusterIP", "clusterIPs", "ipFamilies", "ipFamilyPolicy"} {
			if value, exists := spec[key]; exists {
				objectMap(desired["spec"])[key] = value
			}
		}
	}
	if err := c.kube.Apply(ctx, desired); err != nil {
		return "", err
	}
	readback, err := c.kube.Get(ctx, req.Namespace, "service", name)
	if err != nil {
		return "", err
	}
	if readback == nil {
		return "", fmt.Errorf("service %s missing after apply", name)
	}
	if err := checkOwned(readback, req.Namespace, req.Name, dataset, selection); err != nil {
		return "", err
	}
	address := objectString(objectMap(readback["spec"])["clusterIP"])
	if net.ParseIP(address) == nil {
		return "", fmt.Errorf("service %s has no allocated ClusterIP", name)
	}
	if live != nil {
		previous := objectString(objectMap(live["spec"])["clusterIP"])
		if previous != "" && previous != address {
			return "", fmt.Errorf("service %s unexpectedly changed ClusterIP", name)
		}
	}
	return address, nil
}

func (c *EquipmentClient) listServices(ctx context.Context, namespace, name string) ([]map[string]any, error) {
	data, err := c.kube.Kubectl(ctx, nil, "--namespace", namespace, "get", "services", "--selector", instanceKey+"="+name, "--output", "json")
	if err != nil {
		return nil, fmt.Errorf("list StratumSIM Services: %w", err)
	}
	var list struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("decode StratumSIM Service list: %w", err)
	}
	return list.Items, nil
}

func (c *EquipmentClient) waitTCP(ctx context.Context, address string, port int) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("TCP probe failed: %w", err)
		}
		// A newly created Service can drop its first connection while routing
		// converges. Leave time for another attempt; the task-owned SSH client
		// replaces a transport interrupted by an expired channel-open request.
		attemptCtx, stopAttempt := context.WithTimeout(ctx, 5*time.Second)
		connection, err := c.kube.DialContext(attemptCtx, "tcp", net.JoinHostPort(address, strconv.Itoa(port)))
		stopAttempt()
		if err == nil {
			_ = connection.Close()
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("TCP probe failed: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

// Destroy removes only resources carrying the exact instance ownership labels
// and one consistent dataset/selection identity. The namespace is retained.
func (c *EquipmentClient) Destroy(ctx context.Context, req DestroyRequest) (DestroyResult, error) {
	if req.Namespace == "" {
		req.Namespace = "stratumsim"
	}
	if req.Name == "" {
		req.Name = "stratumsim"
	}
	if err := validateIdentity(req.Namespace, req.Name); err != nil {
		return DestroyResult{}, err
	}
	if !req.Confirm {
		return DestroyResult{}, fmt.Errorf("destroy-stratum-sim requires confirm: true")
	}
	result := DestroyResult{Removed: []string{}, Planned: c.dryRun}
	if c.dryRun {
		return result, danteexec.RecordActionEvent("stratumsim destroy", map[string]any{"namespace": req.Namespace, "name": req.Name, "retain_namespace": true})
	}
	if c.kube == nil {
		return result, fmt.Errorf("StratumSIM requires a Kubernetes client")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	log.Info("Checking StratumSIM cleanup ownership", "namespace", req.Namespace, "name", req.Name)
	config, err := c.kube.Get(ctx, req.Namespace, "configmap", req.Name+"-config")
	if err != nil {
		return result, err
	}
	dep, err := c.kube.Get(ctx, req.Namespace, "deployment", req.Name)
	if err != nil {
		return result, err
	}
	objects := make([]map[string]any, 0)
	if dep != nil {
		objects = append(objects, dep)
	}
	persistent := persistentDeployment(dep) || objectString(objectMap(objectMap(config["metadata"])["annotations"])[storageClassKey]) != ""
	resources := []resourceName{{"configmap", req.Name + "-state"}, {"service", req.Name + "-api"}}
	if persistent {
		resources = append(resources, resourceName{"persistentvolumeclaim", req.Name + "-data"}, resourceName{"secret", req.Name + "-startup"})
	}
	for _, resource := range resources {
		object, err := c.kube.Get(ctx, req.Namespace, resource.kind, resource.name)
		if err != nil {
			return result, err
		}
		if object != nil {
			objects = append(objects, object)
		}
	}
	services, err := c.listServices(ctx, req.Namespace, req.Name)
	if err != nil {
		return result, err
	}
	objects = append(objects, services...)
	if config != nil {
		objects = append(objects, config)
	}
	dataset, selection := "", ""
	for _, object := range objects {
		if err := checkOwned(object, req.Namespace, req.Name, dataset, selection); err != nil {
			return result, err
		}
		if object["kind"] == "PersistentVolumeClaim" {
			if err := c.checkBoundVolume(ctx, object); err != nil {
				return result, err
			}
		}
		annotations := objectMap(objectMap(object["metadata"])["annotations"])
		dataset, selection = objectString(annotations[datasetKey]), objectString(annotations[selectionKey])
	}
	// Ownership validation finishes for the entire set before the first delete.
	log.Info("Removing owned StratumSIM resources and retaining namespace", "namespace", req.Namespace, "name", req.Name)
	seen := map[string]bool{}
	for _, object := range objects {
		kind, name := objectString(object["kind"]), objectString(objectMap(object["metadata"])["name"])
		identity := kind + "/" + name
		if seen[identity] {
			continue
		}
		seen[identity] = true
		// Delete the durable cleanup marker only after storage reclamation.
		if persistent && kind == "ConfigMap" && name == req.Name+"-config" {
			if err := c.waitForReclaim(ctx, req.Namespace, req.Name+"-data"); err != nil {
				return result, err
			}
		}
		if err := c.kube.Delete(ctx, req.Namespace, kind, name); err != nil {
			return result, err
		}
		result.Removed = append(result.Removed, identity)
	}
	if persistent && config == nil {
		if err := c.waitForReclaim(ctx, req.Namespace, req.Name+"-data"); err != nil {
			return result, err
		}
	}
	return result, nil
}
