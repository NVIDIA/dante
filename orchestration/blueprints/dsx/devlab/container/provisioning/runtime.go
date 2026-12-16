// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab"
	simruntime "github.com/nvidia/dante/src/dante/pkg/dsx/simulatorruntime"
	"net/netip"
	"reflect"
	"regexp"
	"strings"
)

//go:embed assets/network_bridge.py
var bridge string

//go:embed assets/scout_state_init.py
var scoutStateInit string

const ownerKey = "dante.nvidia.com/simulator-fleet"
const fingerprintKey = "dante.nvidia.com/fleet-fingerprint"

func meta(r Request, name, ns string) map[string]any {
	return map[string]any{"name": name, "namespace": ns, "labels": map[string]any{ownerKey: r.Name}}
}
func own(o map[string]any, r Request) error {
	if o != nil && obj(obj(o["metadata"])["labels"])[ownerKey] != r.Name {
		return fmt.Errorf("refusing to adopt existing unowned %s/%s", o["kind"], obj(o["metadata"])["name"])
	}
	return nil
}
func (c Client) applyOwned(ctx context.Context, r Request, o map[string]any) error {
	m := obj(o["metadata"])
	prior, e := c.Kube.Get(ctx, str(m["namespace"]), str(o["kind"]), str(m["name"]))
	if e != nil {
		return e
	}
	if e = own(prior, r); e != nil {
		return e
	}
	return c.Kube.Apply(ctx, o)
}
func (c Client) preflight(ctx context.Context, r Request, p plan) (map[string]any, map[string]any, error) {
	// A matching site-agent ID alone does not distinguish a vmctl site from a
	// simulator site. Require the namespace ownership established by PrepareSite
	// before attaching sidecars or modifying Core configuration.
	namespace, e := c.Kube.Get(ctx, "", "namespace", r.Namespace)
	if e != nil {
		return nil, nil, e
	}
	metadata := obj(namespace["metadata"])
	if r.SharedSiteAgentNamespace == "" && (obj(metadata["labels"])[ownerKey] != r.Namespace || obj(metadata["annotations"])["dante.nvidia.com/site-id"] != r.SiteID) {
		return nil, nil, fmt.Errorf("Core namespace must belong to the selected DANTE simulator site; refusing to attach to a vmctl, unmarked or foreign site")
	}
	agentNamespace := r.Namespace
	if r.SharedSiteAgentNamespace != "" {
		agentNamespace = r.SharedSiteAgentNamespace
	}
	agent, e := c.Kube.Get(ctx, agentNamespace, "configmap", r.SiteAgentConfigMap)
	if e != nil {
		return nil, nil, e
	}
	if obj(agent["data"])["CLUSTER_ID"] != r.SiteID {
		return nil, nil, fmt.Errorf("site-agent identity does not match simulator site_id")
	}
	var selector map[string]any
	if r.SharedSiteAgentNamespace != "" {
		address := str(obj(agent["data"])["CORE_GRPC_ADDRESS"])
		host := r.CoreService + "." + r.Namespace + ".svc.cluster.local"
		if address != host+":1079" && address != host+".:1079" {
			return nil, nil, fmt.Errorf("site agent does not point to the selected shared Core")
		}
		service, err := c.Kube.Get(ctx, r.Namespace, "service", r.CoreService)
		if err != nil {
			return nil, nil, err
		}
		selector = obj(obj(service["spec"])["selector"])
		if len(selector) == 0 {
			return nil, nil, fmt.Errorf("shared Core service has no deployment selector")
		}
	}
	deployment, e := c.Kube.Get(ctx, r.Namespace, "deployment", r.CoreDeployment)
	if e != nil {
		return nil, nil, e
	}
	if deployment == nil {
		return nil, nil, fmt.Errorf("dedicated Core Deployment is missing")
	}
	if n := obj(deployment["spec"])["replicas"]; n != nil && n != float64(1) && n != 1 {
		return nil, nil, fmt.Errorf("simulated source ownership requires exactly one Core replica")
	}
	template := obj(obj(deployment["spec"])["template"])
	for key, value := range selector {
		if obj(obj(template["metadata"])["labels"])[key] != value {
			return nil, nil, fmt.Errorf("shared Core service selector does not match deployment %s", r.CoreDeployment)
		}
	}
	spec := obj(template["spec"])
	if spec["hostNetwork"] == true || spec["hostPID"] == true {
		return nil, nil, fmt.Errorf("simulator routes require an isolated Pod network")
	}
	prior := str(obj(obj(deployment["metadata"])["labels"])[ownerKey])
	if prior != "" && prior != r.Name {
		return nil, nil, fmt.Errorf("the Core belongs to another simulator fleet")
	}
	containers := array(spec["containers"])
	if prior == "" && (len(containers) != 1 || len(array(spec["hostAliases"])) != 0) {
		return nil, nil, fmt.Errorf("the Core has preexisting sidecars or host aliases; refusing to overwrite")
	}
	state, e := c.Kube.Get(ctx, r.Namespace, "configmap", r.Name)
	if e != nil {
		return nil, nil, e
	}
	if e = own(state, r); e != nil {
		return nil, nil, e
	}
	if state != nil && obj(obj(state["metadata"])["annotations"])[fingerprintKey] != p.Fingerprint {
		return nil, nil, fmt.Errorf("fleet identity changed; use a separate deployment rather than replacing an enrolled fleet")
	}
	secret, e := c.Kube.Get(ctx, r.Namespace, "secret", r.CoreCASecret)
	if e != nil {
		return nil, nil, e
	}
	if str(obj(secret["data"])["ca.crt"]) == "" {
		return nil, nil, fmt.Errorf("the Core CA Secret must contain ca.crt")
	}
	config, e := c.Kube.Get(ctx, r.Namespace, "configmap", r.CoreConfigMap)
	if e != nil {
		return nil, nil, e
	}
	if config == nil {
		return nil, nil, fmt.Errorf("the Core site ConfigMap is missing")
	}
	copyData, _ := json.Marshal(config)
	var copyConfig map[string]any
	_ = json.Unmarshal(copyData, &copyConfig)
	if e = configureFleetExplorer(copyConfig, r); e != nil {
		return nil, nil, e
	}
	// Reject prefixes that would capture existing cluster traffic inside the Pod.
	prefixes := []netip.Prefix{}
	for _, cidr := range []string{r.BMCNetwork, r.HostNetwork, r.AdminNetwork, r.DPUOSNetwork} {
		prefix, _ := netip.ParsePrefix(cidr)
		prefixes = append(prefixes, prefix)
	}
	for _, kind := range []string{"services", "pods"} {
		raw, e := c.Kube.Kubectl(ctx, nil, "get", kind, "--all-namespaces", "-o", "json")
		if e != nil {
			return nil, nil, e
		}
		var list map[string]any
		if json.Unmarshal(raw, &list) != nil {
			return nil, nil, fmt.Errorf("invalid cluster address inventory")
		}
		for _, v := range array(list["items"]) {
			o := obj(v)
			address := str(obj(o["spec"])["clusterIP"])
			if kind == "pods" {
				address = str(obj(o["status"])["podIP"])
			}
			ip, parseErr := netip.ParseAddr(address)
			overlaps := false
			if parseErr == nil {
				for _, prefix := range prefixes {
					overlaps = overlaps || prefix.Contains(ip)
				}
			}
			if overlaps {
				return nil, nil, fmt.Errorf("simulator prefixes overlap a real cluster address")
			}
		}
	}
	if err := c.checkSharedProxyAddresses(ctx, r, p); err != nil {
		return nil, nil, err
	}
	return deployment, config, nil
}
func configureFleetExplorer(config map[string]any, r Request) error {
	mode := r.ExploreMode
	if mode == "" {
		mode = "nv-redfish"
	}
	if mode != "nv-redfish" && mode != "libredfish" {
		return fmt.Errorf("unsupported Site Explorer client")
	}
	re := regexp.MustCompile(`(?ms)^\[site_explorer\]\s*\n.*?(?:\z|\n\[)`)
	data := obj(config["data"])
	sections := map[string][]int{}
	for key, value := range data {
		if strings.HasSuffix(key, ".toml") {
			locations := re.FindAllStringIndex(str(value), -1)
			if len(locations) > 1 {
				return fmt.Errorf("expected exactly one site_explorer TOML section")
			}
			if len(locations) == 1 {
				sections[key] = locations[0]
			}
		}
	}
	// Core charts publish both names while consumers migrate from carbide to nico.
	// Only accept these aliases when the complete configuration is identical.
	aliases := len(sections) == 2 && sections["carbide-api-site-config.toml"] != nil && sections["nico-api-site-config.toml"] != nil && data["carbide-api-site-config.toml"] == data["nico-api-site-config.toml"]
	if len(sections) != 1 && !aliases {
		return fmt.Errorf("expected exactly one site_explorer TOML section or identical Core configuration aliases")
	}
	settings := []string{"create_machines = true", "create_switches = true", "create_power_shelves = true"}
	if r.SharedSiteAgentNamespace == "" {
		settings = append(settings, fmt.Sprintf("explore_mode = %q", mode), "run_interval = \"30s\"", "explorations_per_run = 500", "concurrent_explorations = 64", "machines_created_per_run = 100", "switches_created_per_run = 50", "power_shelves_created_per_run = 50")
	}
	for key, loc := range sections {
		text := str(data[key])
		end := loc[1]
		if strings.HasSuffix(text[loc[0]:end], "\n[") {
			end -= 2
		}
		section := text[loc[0]:end]
		for _, setting := range settings {
			k := strings.Split(setting, " ")[0]
			line := regexp.MustCompile(`(?m)^` + k + `\s*=.*$`)
			if line.MatchString(section) {
				section = line.ReplaceAllString(section, setting)
			} else {
				section = strings.TrimRight(section, "\n") + "\n" + setting + "\n"
			}
		}
		header := text[:loc[0]]
		if r.AttestHostScouts != nil && *r.AttestHostScouts {
			// This is a top-level site policy. Match only before the first table.
			top, rest, _ := strings.Cut(header, "\n[")
			flag := regexp.MustCompile(`(?m)^attestation_enabled\s*=\s*(?:true|false)\s*$`)
			if len(flag.FindAllStringIndex(top, -1)) != 1 {
				return fmt.Errorf("missing or ambiguous top-level NICo attestation setting")
			}
			header = flag.ReplaceAllString(top, "attestation_enabled = true")
			if rest != "" {
				header += "\n[" + rest
			}
			if !strings.HasSuffix(header, "\n") {
				header += "\n"
			}
		}
		data[key] = header + section + text[end:]
	}
	return nil
}
func (c Client) install(ctx context.Context, r Request, p plan, dep, config map[string]any) error {
	spec := obj(obj(obj(dep["spec"])["template"])["spec"])
	slotErr := devlab.CheckContainerSlot(array(spec["containers"]), str(obj(obj(dep["metadata"])["labels"])[ownerKey]), r.Name)
	if r.DevlabImage != "" && slotErr != nil {
		return slotErr
	}
	receipts, err := c.prepareBootReceiptRuntime(ctx, r, p)
	if err != nil {
		return err
	}
	bootstrap := ""
	if r.DPUAgentImage == "" {
		for _, raw := range array(spec["containers"]) {
			sidecar := obj(raw)
			cmd := array(sidecar["command"])
			if (sidecar["name"] == r.Name+"-scout" || sidecar["name"] == r.Name+"-devlab" || (sidecar["name"] == devlab.ContainerName && slotErr == nil)) && len(cmd) == 1 && cmd[0] == "/usr/local/bin/dsx-scout" {
				return fmt.Errorf("fleet has a DANTE DPU agent; keep dpu_agent_image configured to preserve credentials")
			}
		}
		bootstrap, err = c.scoutBootstrapConfig(ctx, r, p)
	} else {
		err = c.checkDPUMigration(ctx, r, p, dep)
	}
	if err != nil {
		return err
	}
	routes := configuredFleetRoutes(r, p)
	data, _ := json.Marshal(routes)
	cm := map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": meta(r, r.Name, r.Namespace), "data": map[string]any{"routes.json": string(data), "network_bridge.py": bridge}}
	// Direct BMCs have no proxy routes. Worker bootstrap still needs the
	// fleet's exact DPU identities to match stock DPF device objects.
	dpus := map[string]any{}
	for _, d := range p.Devices {
		if d.Kind == "bluefield-dpu" {
			dpus[d.IP] = map[string]string{"kind": d.Kind, "serial": d.Serial, "mac": d.MAC}
		}
	}
	inventory, err := json.Marshal(dpus)
	if err != nil {
		return err
	}
	obj(cm["data"])["dpu-inventory.json"] = string(inventory)
	obj(cm["metadata"])["annotations"] = map[string]any{fingerprintKey: p.Fingerprint}
	service := map[string]any{"apiVersion": "v1", "kind": "Service", "metadata": meta(r, p.Simulator.Name+"-fleet-runtime", p.Simulator.Namespace), "spec": map[string]any{"clusterIP": "None", "selector": map[string]any{"dante.nvidia.com/stratumsim": p.Simulator.Name}, "ports": []any{map[string]any{"name": "api", "port": 8088, "targetPort": 8088}}}}
	obj(service["metadata"])["annotations"] = map[string]any{"dante.nvidia.com/site-id": r.SiteID}
	pvcSpec := map[string]any{"accessModes": []any{"ReadWriteOnce"}, "resources": map[string]any{"requests": map[string]any{"storage": "1Gi"}}}
	if r.StorageClass != "" {
		pvcSpec["storageClassName"] = r.StorageClass
	}
	pvc := map[string]any{"apiVersion": "v1", "kind": "PersistentVolumeClaim", "metadata": meta(r, r.Name, r.Namespace), "spec": pvcSpec}
	resources := []map[string]any{pvc, cm}
	if p.Simulator.EndpointMode != "metadata" && p.Simulator.EndpointMode != "static" {
		resources = append(resources, service)
	}
	resources = append(resources, receipts.resources...)
	published, err := sharedProxyServices(r, p)
	if err != nil {
		return err
	}
	resources = append(resources, published...)
	endpoints, err := directBMCEndpoints(r, p)
	if err != nil {
		return err
	}
	resources = append(resources, endpoints...)
	for _, o := range resources {
		if e := c.applyOwned(ctx, r, o); e != nil {
			return e
		}
	}
	for _, slice := range endpoints {
		if err := c.retireProxyEndpoints(ctx, r, str(obj(slice["metadata"])["name"])); err != nil {
			return err
		}
	}
	original, _ := json.Marshal(dep)
	oldConfig, _ := json.Marshal(config)
	if e := configureFleetExplorer(config, r); e != nil {
		return e
	}
	security := map[string]any{"runAsUser": 65532, "runAsGroup": 65532, "runAsNonRoot": true, "allowPrivilegeEscalation": false, "capabilities": map[string]any{"drop": []any{"ALL"}}}
	mount := func(name, path string) map[string]any {
		return map[string]any{"name": name, "mountPath": path, "readOnly": true}
	}
	noAPI := mount(r.Name+"-no-api", "/var/run/secrets/kubernetes.io/serviceaccount")
	stateMount := map[string]any{"name": r.Name + "-state", "mountPath": "/state"}
	dpfCertificates := r.SharedSiteAgentNamespace != "" && r.RequireDPFIngestion != nil && *r.RequireDPFIngestion
	stateArgs := "/state 65532 65532"
	if dpfCertificates {
		stateArgs += " --dpf-certificates"
	}
	init := map[string]any{"name": r.Name + "-init", "image": r.NetworkImage, "command": []any{"sh", "-ec", fleetLocalRoutes(r, p, true) + "\npython3 - " + stateArgs + " <<'PY'\n" + scoutStateInit + "\nPY\n"}, "securityContext": map[string]any{"runAsUser": 0, "capabilities": map[string]any{"add": []any{"NET_ADMIN"}}}, "volumeMounts": []any{stateMount, noAPI}}
	resource := func(mem string) map[string]any {
		return map[string]any{"requests": map[string]any{"cpu": "100m", "memory": "128Mi"}, "limits": map[string]any{"cpu": "4", "memory": mem}}
	}
	network := map[string]any{"name": r.Name + "-network", "image": r.NetworkImage, "command": []any{"python3", "/fleet/network_bridge.py", "/fleet/routes.json"}, "securityContext": security, "volumeMounts": []any{mount(r.Name, "/fleet"), noAPI}, "resources": resource("512Mi"), "readinessProbe": map[string]any{"httpGet": map[string]any{"path": "/healthz", "port": 8089}, "periodSeconds": 5}}
	if r.GoScoutImage != "" {
		network["image"] = compatibilityProxyImage(r)
		network["command"] = []any{"/usr/local/bin/dsx-scout"}
		network["args"] = []any{"proxy", "--config", "/fleet/routes.json"}
		if r.SharedSiteAgentNamespace != "" {
			network["env"] = []any{map[string]any{"name": "POD_IP", "valueFrom": map[string]any{"fieldRef": map[string]any{"fieldPath": "status.podIP"}}}}
			network["args"] = append(array(network["args"]), "--publish-on", "$(POD_IP)")
			if dpfCertificates {
				network["args"] = append(array(network["args"]), "--dpf-state", "/dpu-certificates")
				network["volumeMounts"] = append(array(network["volumeMounts"]), map[string]any{"name": r.Name + "-state", "mountPath": "/dpu-certificates", "subPath": "dpu-certificates"})
			}
		}
	}
	scout := map[string]any{"name": r.Name + "-scout", "image": r.ScoutImage, "command": []any{simruntime.Binary(r.RuntimeBinary)}, "args": []any{"--db-mode", "file", "--db-path", "/state/settings.db"}, "env": []any{map[string]any{"name": simruntime.Env(r.RuntimeBinary, "WORKER_THREADS"), "value": "4"}, map[string]any{"name": simruntime.Env(r.RuntimeBinary, "FORGE_STATE_DIR"), "value": "/state/forge"}}, "securityContext": security, "volumeMounts": []any{stateMount, mount(r.Name+"-ca", "/trust"), noAPI}, "resources": resource("4Gi"), "readinessProbe": map[string]any{"httpGet": map[string]any{"path": "/api/v1/health", "port": 8088}, "periodSeconds": 5}}
	if r.ValidationCatalogTag != "" {
		scout["env"] = append(array(scout["env"]), map[string]any{"name": simruntime.Env(r.RuntimeBinary, "VALIDATION_CATALOG_TAG"), "value": r.ValidationCatalogTag})
	}
	if receipts.binding != "" {
		scout["env"] = append(array(scout["env"]),
			map[string]any{"name": simruntime.Env(r.RuntimeBinary, "BOOT_RECEIPT_TOKEN_FILE"), "value": "/run/stratumsim-boot-receipts/token"},
			map[string]any{"name": simruntime.Env(r.RuntimeBinary, "BOOT_RECEIPT_BINDING_FILE"), "value": "/run/stratumsim-boot-receipt-binding/binding.json"},
		)
		scout["volumeMounts"] = append(array(scout["volumeMounts"]), mount(r.Name+"-boot-receipt-auth", "/run/stratumsim-boot-receipts"), mount(r.Name+"-boot-receipt-binding", "/run/stratumsim-boot-receipt-binding"))
	}
	scout["workingDir"] = "/state"
	if bootstrap != "" {
		scout["args"] = append(array(scout["args"]), "--config", scoutBootstrapPath)
		scout["volumeMounts"] = append(array(scout["volumeMounts"]), mount(r.Name+"-scout-config", "/bootstrap"))
	}
	replaceNamed := func(field string, values ...map[string]any) {
		items := array(spec[field])
		for _, v := range values {
			matched := false
			for i, item := range items {
				if obj(item)["name"] == v["name"] {
					items[i] = v
					matched = true
					break
				}
			}
			if !matched {
				items = append(items, v)
			}
		}
		spec[field] = items
	}
	if r.DPUAgentImage != "" {
		// Keep the fleet-owned container slot across upgrades. Its Go process
		// has a separate PVC directory and serves all DPU sessions.
		scout = map[string]any{"name": r.Name + "-scout", "image": r.DPUAgentImage, "command": []any{"/usr/local/bin/dsx-scout"}, "args": []any{"--probe-image", r.DPUAgentImage, "--listen", "0.0.0.0:8093", "--state", "/state/go-dpu", "--workers", fmt.Sprint(r.GoScoutWorkers), "--core-endpoint", "https://" + r.CoreService + "." + r.Namespace + ".svc.cluster.local:1079", "--hardware-url", hardwareFleetURL(p)}, "securityContext": security, "volumeMounts": []any{stateMount, mount(r.Name+"-ca", "/trust"), noAPI}, "resources": resource("1Gi"), "readinessProbe": map[string]any{"httpGet": map[string]any{"path": "/healthz", "port": 8093}, "periodSeconds": 5}}
	}
	if r.SimulatedNodeAccessSecret != "" {
		if !dpfCertificates || r.DPUAgentImage == "" {
			return fmt.Errorf("simulated nodes require a DPF-enabled shared Go DPU agent")
		}
		// Kubelet projects cold-site bindings into this directory when the
		// installer publishes them. Redfish must stay up throughout enrollment.
		secret := map[string]any{"name": r.SimulatedNodeAccessSecret, "items": []any{
			map[string]any{"key": "config.json", "path": "config.json"},
			map[string]any{"key": "tenant.crt", "path": "tenant.crt"},
			map[string]any{"key": "tenant.token", "path": "tenant.token"},
		}}
		images := map[string]any{"name": r.Name + "-node-images", "optional": true, "items": []any{
			map[string]any{"key": "images.json", "path": "images.json"},
		}}
		replaceNamed("volumes", map[string]any{"name": r.Name + "-node-access",
			"projected": map[string]any{"sources": []any{map[string]any{"secret": secret}, map[string]any{"configMap": images}}}})
		scout["env"] = append(array(scout["env"]), map[string]any{"name": "DSX_SIMULATED_NODE_ACCESS", "value": "/run/dsx-nodes"})
		scout["volumeMounts"] = append(array(scout["volumeMounts"]), mount(r.Name+"-node-access", "/run/dsx-nodes"))
	}
	// Remove only the fleet slots that this transition replaces. Recreate keeps
	// the old and new processes from opening the same credential journals.
	if r.DevlabImage == "" {
		spec["containers"] = devlab.WithoutNamed(array(spec["containers"]), r.Name+"-devlab")
		if slotErr == nil {
			spec["containers"] = devlab.WithoutNamed(array(spec["containers"]), devlab.ContainerName)
		}
		replaceNamed("containers", network, scout)
	}
	if r.GoScoutImage != "" {
		hostRuntime := r.HostScoutRuntimeImage
		if hostRuntime == "" {
			hostRuntime = r.GoScoutImage
		}
		goScout := map[string]any{"name": r.Name + "-host-scout", "image": hostRuntime, "command": []any{"/usr/local/bin/dsx-scout"}, "args": []any{"--probe-image", r.GoScoutImage, "--workers", fmt.Sprint(r.GoScoutWorkers), "--core-endpoint", "https://" + r.CoreService + "." + r.Namespace + ".svc.cluster.local:1079", "--hardware-url", hardwareFleetURL(p)}, "securityContext": security, "volumeMounts": []any{stateMount, mount(r.Name+"-ca", "/trust"), noAPI}, "resources": resource("1Gi"), "readinessProbe": map[string]any{"httpGet": map[string]any{"path": "/healthz", "port": 8092}, "periodSeconds": 5}}
		if r.DevlabImage == "" {
			replaceNamed("containers", goScout)
		} else {
			spec["containers"] = devlab.WithoutNamed(array(spec["containers"]), r.Name+"-devlab", r.Name+"-scout", r.Name+"-network", r.Name+"-host-scout")
			if c.StartHostScouts != nil {
				goScout = nil
			}
			if c.StartHostScouts != nil && r.RedfishProviders["dpu-bmc"] == "rust" {
				if len(obj(routes["routes"])) == 0 {
					spec["containers"] = devlab.WithoutNamed(array(spec["containers"]), devlab.ContainerName)
				} else {
					network["name"] = devlab.ContainerName
					replaceNamed("containers", network)
				}
			} else {
				replaceNamed("containers", devlab.Container(r.DevlabImage, network, goScout, scout))
			}
		}
	}
	replaceNamed("initContainers", init)
	replaceNamed("volumes", map[string]any{"name": r.Name, "configMap": map[string]any{"name": r.Name}}, map[string]any{"name": r.Name + "-state", "persistentVolumeClaim": map[string]any{"claimName": r.Name}}, map[string]any{"name": r.Name + "-no-api", "emptyDir": map[string]any{}}, map[string]any{"name": r.Name + "-ca", "secret": map[string]any{"secretName": r.CoreCASecret, "items": []any{map[string]any{"key": "ca.crt", "path": "core-ca.pem"}}}})
	if bootstrap != "" {
		replaceNamed("volumes", map[string]any{"name": r.Name + "-scout-config", "configMap": map[string]any{"name": r.Name + "-scout-config"}})
	}
	if receipts.binding != "" {
		replaceNamed("volumes",
			map[string]any{"name": r.Name + "-boot-receipt-auth", "secret": map[string]any{"secretName": r.Name + "-boot-receipts", "defaultMode": 0440, "items": []any{map[string]any{"key": "token", "path": "token"}}}},
			map[string]any{"name": r.Name + "-boot-receipt-binding", "configMap": map[string]any{"name": r.Name + "-boot-receipts"}},
		)
	}
	// The native agents share one durable journal. Two live Pods must not run
	// independent actors against that journal during a rolling update.
	obj(dep["spec"])["strategy"] = map[string]any{"type": "Recreate"}
	sec := obj(spec["securityContext"])
	if receipts.binding != "" && sec["fsGroup"] == nil {
		// The Scout runs as 65532; Secret volumes are root-owned and mode 0440.
		sec["fsGroup"] = 65532
	}
	sysctls := array(sec["sysctls"])
	have := false
	for _, v := range sysctls {
		if obj(v)["name"] == "net.ipv4.ip_unprivileged_port_start" {
			obj(v)["value"] = "0"
			have = true
		}
	}
	if !have {
		sysctls = append(sysctls, map[string]any{"name": "net.ipv4.ip_unprivileged_port_start", "value": "0"})
	}
	sec["sysctls"] = sysctls
	spec["securityContext"] = sec
	spec["hostAliases"] = []any{map[string]any{"ip": "127.0.0.1", "hostnames": []any{r.CoreService + "." + r.Namespace + ".svc.cluster.local"}}}
	template := obj(obj(dep["spec"])["template"])
	tm := obj(template["metadata"])
	tl := obj(tm["labels"])
	tl[ownerKey] = r.Name
	if r.SharedSiteAgentNamespace != "" {
		tl[sharedProxyLabel] = r.Name
	}
	tm["labels"] = tl
	ta := obj(tm["annotations"])
	runtimeIdentity := bridge + scoutStateInit + string(data) + r.ScoutImage + r.NetworkImage + "|go-scout=" + r.GoScoutImage + "|working-dir=/state|native-agents=v1|explore-mode=" + r.ExploreMode + "|scout-bootstrap=" + bootstrap + "|strategy=recreate"
	if r.DPUAgentImage != "" {
		runtimeIdentity += "|dpu-agent=" + r.DPUAgentImage
	}
	if r.DevlabImage != "" {
		runtimeIdentity += "|devlab=" + r.DevlabImage
	}
	if c.StartHostScouts != nil {
		runtimeIdentity += "|host-scout=incus"
	}
	if r.HostScoutRuntimeImage != "" {
		runtimeIdentity += "|host-runtime=" + r.HostScoutRuntimeImage
	}
	if r.CompatibilityProxyImage != "" {
		runtimeIdentity += "|compatibility-proxy=" + r.CompatibilityProxyImage
	}
	if receipts.binding != "" {
		runtimeIdentity += "|boot-receipt-binding=" + receipts.binding
	}
	if r.ValidationCatalogTag != "" {
		runtimeIdentity += "|validation-catalog-tag=" + r.ValidationCatalogTag
	}
	ta["dante.nvidia.com/fleet-runtime"] = fmt.Sprintf("%x", sha256.Sum256([]byte(runtimeIdentity)))
	tm["annotations"] = ta
	template["metadata"] = tm
	labels := obj(obj(dep["metadata"])["labels"])
	labels[ownerKey] = r.Name
	obj(dep["metadata"])["labels"] = labels
	// Replace includes resourceVersion: concurrent edits fail instead of being lost.
	for _, pair := range []struct {
		object map[string]any
		before []byte
	}{{config, oldConfig}, {dep, original}} {
		after, _ := json.Marshal(pair.object)
		if reflect.DeepEqual(pair.before, after) {
			continue
		}
		if _, e := c.Kube.Kubectl(ctx, after, "replace", "-f", "-"); e != nil {
			return e
		}
	}
	if err := c.Kube.WaitDeployment(ctx, r.Namespace, r.CoreDeployment); err != nil {
		return err
	}
	if r.DPUAgentImage != "" {
		// The shared agent connects directly to Core. The native REST workers
		// reconnect to its Service independently of fleet enrollment.
		return nil
	}
	return c.refreshSiteAgent(ctx, r, str(ta["dante.nvidia.com/fleet-runtime"]))
}

// Inventory workers keep long-lived Core channels. Roll their owned StatefulSet
// once per fleet runtime so reads do not remain pinned to a draining Core pod.
func (c Client) refreshSiteAgent(ctx context.Context, r Request, digest string) error {
	const name = "nico-rest-site-agent"
	agent, err := c.Kube.Get(ctx, r.Namespace, "statefulset", name)
	if err != nil || agent == nil {
		return err
	}
	a := obj(obj(agent["metadata"])["annotations"])
	if a["meta.helm.sh/release-name"] != r.Namespace+"-agent" || a["meta.helm.sh/release-namespace"] != r.Namespace {
		return fmt.Errorf("site-agent StatefulSet is not owned by the dedicated site release")
	}
	template := obj(obj(agent["spec"])["template"])
	metadata := obj(template["metadata"])
	annotations := obj(metadata["annotations"])
	if annotations["dante.nvidia.com/fleet-runtime"] == digest {
		return nil
	}
	annotations["dante.nvidia.com/fleet-runtime"] = digest
	metadata["annotations"] = annotations
	template["metadata"] = metadata
	obj(agent["spec"])["template"] = template
	raw, _ := json.Marshal(agent)
	if _, err = c.Kube.Kubectl(ctx, raw, "replace", "-f", "-"); err != nil {
		return err
	}
	_, err = c.Kube.Kubectl(ctx, nil, "-n", r.Namespace, "rollout", "status", "statefulset/"+name, "--timeout=180s")
	return err
}

// Explicit migration is safe only before native enrollment. A recorded
// submission can have succeeded even if its response or its Pod was lost.
func (c Client) checkDPUMigration(ctx context.Context, r Request, p plan, dep map[string]any) error {
	spec := obj(obj(obj(dep["spec"])["template"])["spec"])
	for _, x := range array(spec["containers"]) {
		v := obj(x)
		if v["name"] != r.Name+"-scout" {
			continue
		}
		if v["image"] != r.ScoutImage {
			cmd := array(v["command"])
			if len(cmd) != 1 || cmd[0] != "/usr/local/bin/dsx-scout" {
				return fmt.Errorf("unrecognized agent container in fleet slot")
			}
			return nil
		}
		marker, err := c.Kube.Get(ctx, r.Namespace, "configmap", r.Name+"-enrollment")
		if err != nil {
			return err
		}
		if err = own(marker, r); err != nil {
			return err
		}
		if marker != nil && (obj(marker["data"])["phase"] != "prepared" || obj(marker["data"])["fingerprint"] != p.Fingerprint) {
			return fmt.Errorf("native DPU enrollment has outstanding state")
		}
		raw, err := c.Kube.Kubectl(ctx, nil, "-n", r.Namespace, "get", "pods", "-l", ownerKey+"="+r.Name, "-o", "json")
		if err != nil {
			return err
		}
		var pods map[string]any
		if err = json.Unmarshal(raw, &pods); err != nil {
			return err
		}
		ip, err := scoutPodIP(pods)
		if err != nil {
			return err
		}
		status, err := c.request(ctx, "GET", "http://"+ip+":8088/api/v1/forge-agent/status", nil)
		if err != nil {
			return err
		}
		sessions, ok := obj(status["data"])["sessions"].([]any)
		if !ok || len(sessions) != 0 || len(array(obj(status["data"])["unsupported_sessions"])) != 0 {
			return fmt.Errorf("native Scout must have zero sessions before DPU agent migration")
		}
	}
	return nil
}
