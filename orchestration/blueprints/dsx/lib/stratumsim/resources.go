// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	simruntime "github.com/nvidia/dante/src/dante/pkg/dsx/simulatorruntime"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/api"
)

const (
	storageClassKey = "dante.nvidia.com/database-storage-class"
	managedByKey    = "app.kubernetes.io/managed-by"
	managedBy       = "DANTE"
	instanceKey     = "dante.nvidia.com/stratumsim"
	datasetKey      = "dante.nvidia.com/dataset-sha256"
	selectionKey    = "dante.nvidia.com/selection-sha256"
	apiPort         = 8088
)

var dnsLabel = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
var resourceQuantity = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?(m|Ki|Mi|Gi|Ti|K|M|G|T)?$`)
var imageReference = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@-]*$`)
var imageDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)
var imageTag = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

func normalize(req Request) Request {
	if req.RedfishSerialFormat == "" {
		req.RedfishSerialFormat = "legacy"
	}
	if req.EndpointMode == "" {
		req.EndpointMode = "services"
	}
	if req.Namespace == "" {
		req.Namespace = "stratumsim"
	}
	if req.Name == "" {
		req.Name = "stratumsim"
	}
	if req.CPURequest == "" {
		req.CPURequest = "250m"
	}
	if req.CPULimit == "" {
		req.CPULimit = "4"
	}
	if req.MemoryRequest == "" {
		req.MemoryRequest = "512Mi"
	}
	if req.MemoryLimit == "" {
		req.MemoryLimit = "8Gi"
	}
	if req.TimeoutSeconds == 0 {
		req.TimeoutSeconds = 600
	}
	return req
}

func validateIdentity(namespace, name string) error {
	if len(namespace) > 63 || !dnsLabel.MatchString(namespace) {
		return fmt.Errorf("namespace must be a Kubernetes DNS label")
	}
	// Leave space for role names and hashes in per-device Service names.
	if len(name) > 40 || !dnsLabel.MatchString(name) {
		return fmt.Errorf("name must be a Kubernetes DNS label of at most 40 characters")
	}
	return nil
}

func validate(req Request) error {
	if req.DatabaseStorageClass != "" {
		if len(req.DatabaseStorageClass) > 253 {
			return fmt.Errorf("invalid database_storage_class")
		}
		for _, label := range strings.Split(req.DatabaseStorageClass, ".") {
			if len(label) > 63 || !dnsLabel.MatchString(label) {
				return fmt.Errorf("invalid database_storage_class")
			}
		}
	}
	if (req.DatabaseStorageClass == "") != (req.RestoreImage == "") || (req.RestoreImage != "" && !imageReference.MatchString(req.RestoreImage)) {
		return fmt.Errorf("persistent simulator storage requires database_storage_class and a compatible restore_image")
	}
	if err := simruntime.Validate(req.RuntimeBinary); err != nil {
		return err
	}
	if req.BootReceiptAuthSecret != "" && (len(req.BootReceiptAuthSecret) > 63 || !dnsLabel.MatchString(req.BootReceiptAuthSecret)) {
		return fmt.Errorf("boot_receipt_auth_secret must be a Kubernetes Secret name")
	}
	if req.InitialUEFIPasswordSecret != "" && (len(req.InitialUEFIPasswordSecret) > 63 || !dnsLabel.MatchString(req.InitialUEFIPasswordSecret)) {
		return fmt.Errorf("initial_uefi_password_secret must be a Kubernetes Secret name")
	}
	if req.RedfishSerialFormat != "legacy" && req.RedfishSerialFormat != "compact32" {
		return fmt.Errorf("redfish_serial_format must be legacy or compact32")
	}
	if req.EndpointMode != "services" && req.EndpointMode != "pod-ports" && req.EndpointMode != "metadata" {
		return fmt.Errorf("endpoint_mode must be services, pod-ports or metadata")
	}
	if err := validateIdentity(req.Namespace, req.Name); err != nil {
		return err
	}
	if !imageReference.MatchString(req.Image) || strings.Contains(req.Image, "://") {
		return fmt.Errorf("image must be a pinned container image reference")
	}
	if repository, digest, ok := strings.Cut(req.Image, "@sha256:"); ok {
		if repository == "" || strings.Contains(repository, "@") || !imageDigest.MatchString(digest) {
			return fmt.Errorf("image requires a complete sha256 digest")
		}
	} else {
		last := req.Image[strings.LastIndex(req.Image, "/")+1:]
		_, tag, ok := strings.Cut(last, ":")
		if !ok || !imageTag.MatchString(tag) || strings.Contains(req.Image, "@") {
			return fmt.Errorf("image requires an explicit version tag or sha256 digest")
		}
		switch strings.ToLower(tag) {
		case "latest", "main", "master", "dev", "stable", "nightly", "edge":
			return fmt.Errorf("image tag %q is moving; use a version or digest", tag)
		}
	}
	if req.DatasetFile == "" {
		return fmt.Errorf("dataset_file is required")
	}
	if req.TimeoutSeconds < 1 || req.TimeoutSeconds > 7200 {
		return fmt.Errorf("timeout_seconds must be between 1 and 7200")
	}
	for _, secret := range req.ImagePullSecrets {
		if len(secret) > 63 || !dnsLabel.MatchString(secret) {
			return fmt.Errorf("image_pull_secrets contains an invalid Secret name")
		}
	}
	for key, value := range map[string]string{"cpu_request": req.CPURequest, "cpu_limit": req.CPULimit, "memory_request": req.MemoryRequest, "memory_limit": req.MemoryLimit} {
		if !resourceQuantity.MatchString(value) {
			return fmt.Errorf("%s must be a nonnegative Kubernetes resource quantity", key)
		}
	}
	return nil
}

func selectionHash(selected []api.Equipment) string {
	labels := make([]string, 0, len(selected))
	for _, item := range selected {
		labels = append(labels, item.Label)
	}
	sort.Strings(labels)
	data, _ := json.Marshal(labels)
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func validateSelectedListeners(selected []api.Equipment) error {
	for _, item := range selected {
		if !item.Enabled {
			continue
		}
		for _, protocol := range item.Protocols {
			ports := []int{protocol.Port, protocol.NVUEPort, protocol.SSHPort, protocol.NMXCPort}
			if protocol.GNMI != nil && (protocol.GNMI.Enabled == nil || *protocol.GNMI.Enabled) {
				ports = append(ports, protocol.GNMI.Port)
			}
			for _, port := range ports {
				if port == apiPort || port == 8089 {
					return fmt.Errorf("device %s listener %d conflicts with the reserved StratumSIM API/WebTransport ports", item.Label, port)
				}
			}
		}
	}
	return nil
}

func labels(name string) map[string]any {
	return map[string]any{managedByKey: managedBy, instanceKey: name}
}

func metadata(req Request, name, dataset, selection string) map[string]any {
	return map[string]any{
		"name": name, "namespace": req.Namespace, "labels": labels(req.Name),
		"annotations": map[string]any{datasetKey: dataset, selectionKey: selection},
	}
}

func configMap(req Request, dataset, selection string) map[string]any {
	meta := metadata(req, req.Name+"-config", dataset, selection)
	if req.DatabaseStorageClass != "" {
		objectMap(meta["annotations"])[storageClassKey] = req.DatabaseStorageClass
	}
	return map[string]any{
		"apiVersion": "v1", "kind": "ConfigMap",
		"metadata": meta,
		"data":     map[string]any{"SIMULATOR_API_PORT": strconv.Itoa(apiPort), "RUST_LOG": "info", simruntime.Env(req.RuntimeBinary, "REDFISH_SERIAL_FORMAT"): req.RedfishSerialFormat},
	}
}

func stateMap(req Request, dataset, selection string, serviceNames []string, result Result) map[string]any {
	services, _ := json.Marshal(serviceNames)
	endpoints, _ := json.Marshal(result)
	return map[string]any{
		"apiVersion": "v1", "kind": "ConfigMap",
		"metadata": metadata(req, req.Name+"-state", dataset, selection),
		"data":     map[string]any{"services.json": string(services), "endpoints.json": string(endpoints)},
	}
}

func deployment(req Request, dataset, selection string) map[string]any {
	env := []any{map[string]any{"name": simruntime.Env(req.RuntimeBinary, "REDFISH_SERIAL_FORMAT"), "value": req.RedfishSerialFormat}}
	volumes := []any{map[string]any{"name": "traces", "emptyDir": map[string]any{}}}
	mounts := []any{map[string]any{"name": "traces", "mountPath": "/app/traces"}}
	if req.BootReceiptAuthSecret != "" {
		volumes = append(volumes, map[string]any{"name": "boot-receipt-auth", "secret": map[string]any{"secretName": req.BootReceiptAuthSecret, "defaultMode": 0440, "items": []any{map[string]any{"key": "token", "path": "token"}}}})
		mounts = append(mounts, map[string]any{"name": "boot-receipt-auth", "mountPath": "/run/stratumsim-boot-receipts", "readOnly": true})
		env = append(env,
			map[string]any{"name": simruntime.Env(req.RuntimeBinary, "BOOT_RECEIPT_TOKEN_FILE"), "value": "/run/stratumsim-boot-receipts/token"},
			map[string]any{"name": simruntime.Env(req.RuntimeBinary, "BOOT_RECEIPT_SOURCE_ID"), "valueFrom": map[string]any{"fieldRef": map[string]any{"apiVersion": "v1", "fieldPath": "metadata.uid"}}},
		)
	}
	if req.InitialUEFIPasswordSecret != "" {
		env = append(env, map[string]any{"name": simruntime.Env(req.RuntimeBinary, "INITIAL_UEFI_PASSWORD"), "valueFrom": map[string]any{"secretKeyRef": map[string]any{"name": req.InitialUEFIPasswordSecret, "key": "password"}}})
	}
	pullSecrets := make([]any, 0, len(req.ImagePullSecrets))
	for _, name := range req.ImagePullSecrets {
		pullSecrets = append(pullSecrets, map[string]any{"name": name})
	}
	probe := func() map[string]any {
		return map[string]any{"httpGet": map[string]any{"path": "/api/v1/health", "port": apiPort}, "periodSeconds": 5, "timeoutSeconds": 3, "failureThreshold": 6}
	}
	startup := probe()
	startup["failureThreshold"] = 60
	object := map[string]any{
		"apiVersion": "apps/v1", "kind": "Deployment",
		"metadata": metadata(req, req.Name, dataset, selection),
		"spec": map[string]any{
			"replicas": 1, "strategy": map[string]any{"type": "Recreate"},
			"selector": map[string]any{"matchLabels": labels(req.Name)},
			"template": map[string]any{
				"metadata": map[string]any{"labels": labels(req.Name), "annotations": map[string]any{datasetKey: dataset, selectionKey: selection}},
				"spec": map[string]any{
					"automountServiceAccountToken": false,
					"imagePullSecrets":             pullSecrets,
					// The published runtime is non-root and seeds synthetic traces
					// at startup. Keep its writable data separate from the image.
					"securityContext": map[string]any{"fsGroup": 65532},
					"volumes":         volumes,
					"containers": []any{map[string]any{
						"name": "stratumsim", "image": req.Image, "imagePullPolicy": "IfNotPresent",
						"command":      []string{simruntime.Binary(req.RuntimeBinary)},
						"args":         []string{"--db-mode", "memory"},
						"env":          env,
						"envFrom":      []any{map[string]any{"configMapRef": map[string]any{"name": req.Name + "-config"}}},
						"volumeMounts": mounts,
						"ports":        []any{map[string]any{"name": "api", "containerPort": apiPort}},
						"resources": map[string]any{
							"requests": map[string]any{"cpu": req.CPURequest, "memory": req.MemoryRequest},
							"limits":   map[string]any{"cpu": req.CPULimit, "memory": req.MemoryLimit},
						},
						"startupProbe": startup, "readinessProbe": probe(), "livenessProbe": probe(),
					}},
				},
			},
		},
	}
	if req.DatabaseStorageClass != "" {
		configurePersistentPod(object, req, dataset)
	}
	return object
}

func service(req Request, name, dataset, selection string, ports []Port) map[string]any {
	values := make([]any, 0, len(ports))
	for i, port := range ports {
		values = append(values, map[string]any{"name": fmt.Sprintf("management-%d", i), "protocol": "TCP", "port": port.Port, "targetPort": port.TargetPort})
	}
	return map[string]any{
		"apiVersion": "v1", "kind": "Service", "metadata": metadata(req, name, dataset, selection),
		"spec": map[string]any{"type": "ClusterIP", "selector": labels(req.Name), "ports": values},
	}
}

func deviceServiceName(name, label, role string) string {
	hash := sha256.Sum256([]byte(label))
	return name + "-" + hex.EncodeToString(hash[:6]) + "-" + role
}

func runtimeDevices(req Request, observed []api.Device) ([]Device, error) {
	result := make([]Device, 0, len(observed))
	seen := map[string]bool{}
	for _, device := range observed {
		if device.Label == "" || seen[device.Label] {
			return nil, fmt.Errorf("runtime returned a missing or duplicate device label")
		}
		seen[device.Label] = true
		item := Device{Label: device.Label, Type: device.Type, Rack: device.Rack}
		bmc, nvos := map[int]Port{}, map[int]Port{}
		for _, connection := range device.Connections {
			var destination map[int]Port
			var port int
			switch strings.ToLower(connection.Protocol) {
			case "redfish":
				destination, port = bmc, 443
			case "nvue":
				destination, port = nvos, 443
			case "ssh", "sftp", "ssh/sftp":
				destination, port = nvos, 22
			case "nmx-c", "nmxc":
				destination, port = nvos, 9370
			case "gnmi":
				destination, port = nvos, 9339
			default:
				item.UnsupportedProtocols = append(item.UnsupportedProtocols, connection.Protocol)
				continue
			}
			if connection.Port < 1 || connection.Port > 65535 {
				return nil, fmt.Errorf("%s %s has no usable runtime port", device.Label, connection.Protocol)
			}
			if connection.Port == apiPort || connection.Port == 8089 {
				return nil, fmt.Errorf("%s %s runtime port overlaps the StratumSIM control API", device.Label, connection.Protocol)
			}
			if ip := net.ParseIP(strings.Trim(connection.Address, "[]")); ip != nil && ip.IsLoopback() {
				return nil, fmt.Errorf("%s %s listens on pod loopback; configure a pod-reachable listener", device.Label, connection.Protocol)
			}
			if previous, ok := destination[port]; ok && previous.TargetPort != connection.Port {
				return nil, fmt.Errorf("%s has conflicting %s runtime listeners", device.Label, connection.Protocol)
			}
			destination[port] = Port{Protocol: connection.Protocol, Port: port, TargetPort: connection.Port}
		}
		toEndpoint := func(ports map[int]Port, role string) *Endpoint {
			if len(ports) == 0 {
				return nil
			}
			name := deviceServiceName(req.Name, device.Label, role)
			endpoint := &Endpoint{}
			if req.EndpointMode != "metadata" {
				endpoint.Service = name
				endpoint.DNSName = name + "." + req.Namespace + ".svc.cluster.local"
			}
			for _, port := range ports {
				endpoint.Ports = append(endpoint.Ports, port)
			}
			sort.Slice(endpoint.Ports, func(i, j int) bool { return endpoint.Ports[i].Port < endpoint.Ports[j].Port })
			return endpoint
		}
		item.BMC, item.NVOS = toEndpoint(bmc, "bmc"), toEndpoint(nvos, "nvos")
		sort.Strings(item.UnsupportedProtocols)
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Label < result[j].Label })
	return result, nil
}

func objectMap(value any) map[string]any {
	result, _ := value.(map[string]any)
	return result
}

func objectString(value any) string { result, _ := value.(string); return result }

func checkOwned(object map[string]any, namespace, name, dataset, selection string) error {
	if object == nil {
		return nil
	}
	meta := objectMap(object["metadata"])
	objectLabels := objectMap(meta["labels"])
	annotations := objectMap(meta["annotations"])
	if objectString(meta["namespace"]) != namespace || objectString(objectLabels[managedByKey]) != managedBy || objectString(objectLabels[instanceKey]) != name {
		return fmt.Errorf("refusing to adopt unowned %s/%s", objectString(object["kind"]), objectString(meta["name"]))
	}
	if objectString(annotations[datasetKey]) == "" || objectString(annotations[selectionKey]) == "" {
		return fmt.Errorf("%s has incomplete StratumSIM ownership metadata", objectString(meta["name"]))
	}
	if dataset != "" && objectString(annotations[datasetKey]) != dataset {
		return fmt.Errorf("refusing to switch dataset for %s; destroy the owned deployment or choose another name", name)
	}
	if selection != "" && objectString(annotations[selectionKey]) != selection {
		return fmt.Errorf("refusing to change rack selection for %s; destroy the owned deployment or choose another name", name)
	}
	return nil
}
