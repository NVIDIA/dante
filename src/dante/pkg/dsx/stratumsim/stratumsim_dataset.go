// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	dataset_types "github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/dataset"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gopkg.in/yaml.v3"
)

const stratumSIMDatasetMaxBytes = 32 << 20

// StratumSIMDataset contains a checked equipment document. Payload is deliberately
// excluded from reports: equipment configuration may contain protocol credentials.
type StratumSIMDataset = dataset_types.Manifest
type StratumSIMDatasetEquipment = dataset_types.Equipment
type StratumSIMDatasetProtocol = dataset_types.Protocol
type StratumSIMDatasetResult = dataset_types.Result

// ReadStratumSIMDataset reads only an operator-supplied file within the mounted
// workspace. Resolve symlinks before checking containment; never fetch URLs.
func ReadStratumSIMDataset(workspace, name string) (*StratumSIMDataset, error) {
	root, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		return nil, fmt.Errorf("resolve dataset workspace: %w", err)
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	path := name
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return nil, fmt.Errorf("resolve dataset_file: %w", err)
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("dataset_file must remain inside the DANTE workspace")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() || stat.Size() > stratumSIMDatasetMaxBytes {
		return nil, fmt.Errorf("dataset_file must be a regular file no larger than 32 MiB")
	}
	data, err := io.ReadAll(io.LimitReader(f, stratumSIMDatasetMaxBytes+1))
	if err != nil {
		return nil, err
	}
	return ParseStratumSIMDataset(data)
}

// ParseStratumSIMDataset preserves the complete equipment document, including
// power feeds and physical containment. Power parents are not rack membership.
func ParseStratumSIMDataset(data []byte) (*StratumSIMDataset, error) {
	if len(data) == 0 || len(data) > stratumSIMDatasetMaxBytes {
		return nil, fmt.Errorf("dataset must contain between 1 byte and 32 MiB")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var document yaml.Node
	if err := decoder.Decode(&document); err != nil {
		return nil, fmt.Errorf("invalid equipment YAML: %w", err)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("dataset_file must contain exactly one YAML document")
	}
	// A node walk preserves YAML dates as strings instead of converting them to
	// time.Time, and rejects duplicate keys before conversion to API JSON.
	budget := 2_000_000
	value, err := stratumSIMDatasetJSONNode(&document, 0, &budget)
	if err != nil {
		return nil, err
	}
	config, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("dataset must be an equipment configuration mapping")
	}
	if _, ok := config["auto_start"]; ok {
		return nil, fmt.Errorf("dataset auto_start is unsupported; loading and starting are separate operations")
	}
	raw, ok := config["equipment"].([]any)
	if !ok || len(raw) == 0 {
		return nil, fmt.Errorf("dataset requires a nonempty equipment list; it does not replace --simulator-config")
	}
	result := &StratumSIMDataset{SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), TypeCounts: map[string]int{}, Racks: []string{}}
	result.Name, _ = config["name"].(string)
	labels := map[string]bool{}
	listeners := map[string]string{}
	for _, item := range raw {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("equipment entry must be a mapping")
		}
		encoded, err := json.Marshal(entry)
		if err != nil {
			return nil, err
		}
		equipment := StratumSIMDatasetEquipment{Enabled: true}
		if err = json.Unmarshal(encoded, &equipment); err != nil {
			return nil, fmt.Errorf("invalid equipment fields: %w", err)
		}
		if equipment.Label == "" || strings.ContainsAny(equipment.Label, "/?#\\\r\n\t ") || equipment.Type == "" {
			return nil, fmt.Errorf("equipment requires a nonempty URL-safe label and type")
		}
		if labels[equipment.Label] {
			return nil, fmt.Errorf("duplicate equipment label %q", equipment.Label)
		}
		labels[equipment.Label] = true
		for _, protocol := range equipment.Protocols {
			if protocol.Port < 1 || protocol.Port > 65535 || net.ParseIP(protocol.Address) == nil {
				return nil, fmt.Errorf("equipment %s has an invalid protocol listener", equipment.Label)
			}
			transport := "TCP"
			if protocol.Type == "SNMP" || protocol.Type == "BACnet" {
				transport = "UDP"
			}
			// All dataset listeners share one pod network namespace. Conservatively
			// reject a reused transport/port, including wildcard/specific overlaps.
			key := fmt.Sprintf("%s/%d", transport, protocol.Port)
			if previous := listeners[key]; previous != "" {
				return nil, fmt.Errorf("equipment %s and %s share listener %s", previous, equipment.Label, key)
			}
			listeners[key] = equipment.Label
		}
		result.Equipment = append(result.Equipment, equipment)
		result.TypeCounts[equipment.Type]++
		if strings.HasSuffix(equipment.Type, "-rack") || equipment.Type == "rack" {
			result.Racks = append(result.Racks, equipment.Label)
		}
	}
	for _, item := range raw {
		entry := item.(map[string]any)
		for _, field := range []string{"parent", "container"} {
			ref, _ := entry[field].(string)
			if ref != "" && !labels[ref] {
				return nil, fmt.Errorf("equipment %s references missing %s %s", entry["label"], field, ref)
			}
		}
		if children, ok := entry["children"].([]any); ok {
			for _, child := range children {
				ref, ok := child.(string)
				if !ok || !labels[ref] {
					return nil, fmt.Errorf("equipment %s references a missing child", entry["label"])
				}
			}
		}
		if feeds, ok := entry["feeds"].([]any); ok {
			for _, feed := range feeds {
				f, ok := feed.(map[string]any)
				if !ok {
					return nil, fmt.Errorf("invalid equipment feed")
				}
				ref, _ := f["parent"].(string)
				if !labels[ref] {
					return nil, fmt.Errorf("equipment %s references missing feed %s", entry["label"], ref)
				}
			}
		}
	}
	byLabel := map[string]StratumSIMDatasetEquipment{}
	for _, item := range result.Equipment {
		byLabel[item.Label] = item
	}
	for _, item := range result.Equipment {
		for _, container := range []bool{false, true} {
			seen := map[string]bool{}
			for label := item.Label; label != ""; {
				if seen[label] {
					return nil, fmt.Errorf("equipment %s has a cyclic parent or container chain", item.Label)
				}
				seen[label] = true
				next := byLabel[label]
				label = next.Parent
				if container {
					label = next.Container
				}
			}
		}
	}
	sort.Strings(result.Racks)
	metadata, _ := config["metadata"].(map[string]any)
	if metadata == nil {
		metadata = map[string]any{"datacenter_id": "dante-" + result.SHA256[:20], "datacenter_name": result.Name, "version": "1.0", "last_updated": "", "location": ""}
		config["metadata"] = metadata
	}
	description, _ := metadata["description"].(string)
	metadata["description"] = description + "\n" + stratumSIMDatasetMarker(*result)
	result.Payload, err = json.Marshal(config)
	return result, err
}

func stratumSIMDatasetJSONNode(node *yaml.Node, depth int, budget *int) (any, error) {
	*budget--
	if depth > 100 || *budget < 0 {
		return nil, fmt.Errorf("equipment YAML exceeds nesting or expansion limit")
	}
	switch node.Kind {
	case yaml.DocumentNode:
		if len(node.Content) != 1 {
			return nil, fmt.Errorf("empty equipment YAML")
		}
		return stratumSIMDatasetJSONNode(node.Content[0], depth+1, budget)
	case yaml.AliasNode:
		return stratumSIMDatasetJSONNode(node.Alias, depth+1, budget)
	case yaml.MappingNode:
		result := map[string]any{}
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i]
			if key.Tag != "!!str" {
				return nil, fmt.Errorf("equipment YAML mapping keys must be strings")
			}
			if _, exists := result[key.Value]; exists {
				return nil, fmt.Errorf("duplicate equipment YAML key %q", key.Value)
			}
			value, err := stratumSIMDatasetJSONNode(node.Content[i+1], depth+1, budget)
			if err != nil {
				return nil, err
			}
			result[key.Value] = value
		}
		return result, nil
	case yaml.SequenceNode:
		result := make([]any, 0, len(node.Content))
		for _, child := range node.Content {
			value, err := stratumSIMDatasetJSONNode(child, depth+1, budget)
			if err != nil {
				return nil, err
			}
			result = append(result, value)
		}
		return result, nil
	case yaml.ScalarNode:
		if node.Tag == "!!timestamp" {
			return node.Value, nil
		}
		var result any
		if err := node.Decode(&result); err != nil {
			return nil, err
		}
		return result, nil
	}
	return nil, fmt.Errorf("unsupported equipment YAML node")
}

func stratumSIMDatasetMarker(d StratumSIMDataset) string { return "DANTE dataset sha256:" + d.SHA256 }

type stratumSIMDatasetStatus struct {
	Label   string `json:"label"`
	Type    string `json:"equipment_type"`
	Running bool   `json:"running"`
}

func readStratumSIMDatasetInventory(ctx context.Context, endpoint string) ([]stratumSIMDatasetStatus, error) {
	var all []stratumSIMDatasetStatus
	seen := map[string]bool{}
	for page := 1; page <= 10000; page++ {
		var response struct {
			Simulators []stratumSIMDatasetStatus `json:"simulators"`
			Total      int                       `json:"total"`
		}
		if err := stratumSIMNativeJSON(ctx, endpoint, http.MethodGet, fmt.Sprintf("/api/v1/simulators?page=%d&per_page=200", page), nil, &response); err != nil {
			return nil, err
		}
		for _, item := range response.Simulators {
			if item.Label == "" || seen[item.Label] {
				return nil, fmt.Errorf("dataset inventory contains duplicate or missing labels")
			}
			seen[item.Label] = true
			all = append(all, item)
		}
		if len(all) == response.Total {
			return all, nil
		}
		if len(response.Simulators) == 0 || len(all) > response.Total {
			return nil, fmt.Errorf("dataset inventory pagination is inconsistent")
		}
	}
	return nil, fmt.Errorf("dataset inventory exceeds pagination limit")
}

// VerifyStratumSIMDataset checks a report-restored manifest without needing to
// retain the potentially secret-bearing source payload in the report.
func (c Client) VerifyStratumSIMDataset(ctx context.Context, endpoint string, manifest StratumSIMDataset) error {
	if len(manifest.SHA256) != 64 || len(manifest.Equipment) == 0 {
		return fmt.Errorf("invalid dataset manifest")
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("stratumsim verify loaded dataset", map[string]any{"sha256": manifest.SHA256})
	}
	var current struct {
		Loaded     bool `json:"loaded"`
		Datacenter *struct {
			Description string `json:"description"`
		} `json:"datacenter"`
	}
	if err := stratumSIMNativeJSON(ctx, endpoint, http.MethodGet, "/api/v1/deployments/current", nil, &current); err != nil {
		return err
	}
	if !current.Loaded || current.Datacenter == nil || !strings.HasSuffix(current.Datacenter.Description, "\n"+stratumSIMDatasetMarker(manifest)) {
		return fmt.Errorf("loaded dataset does not match this workflow; resume deploy-nico-stratum-sim, never restore the H100 profile")
	}
	inventory, err := readStratumSIMDatasetInventory(ctx, endpoint)
	if err != nil {
		return err
	}
	if len(inventory) != len(manifest.Equipment) {
		return fmt.Errorf("loaded dataset equipment count changed")
	}
	wanted := map[string]string{}
	for _, item := range manifest.Equipment {
		wanted[item.Label] = item.Type
	}
	for _, item := range inventory {
		if wanted[item.Label] != item.Type {
			return fmt.Errorf("loaded dataset identity changed: %s", item.Label)
		}
	}
	return nil
}

// LoadStratumSIMDataset is non-destructive: a different or unowned datacenter
// is rejected, never cleared. A lost response is recovered by reading the
// source marker and exact label/type inventory instead of replaying the POST.
func (c Client) LoadStratumSIMDataset(ctx context.Context, endpoint string, dataset *StratumSIMDataset) (StratumSIMDatasetResult, error) {
	if dataset == nil || len(dataset.Payload) == 0 {
		return StratumSIMDatasetResult{}, fmt.Errorf("a parsed dataset is required")
	}
	result := StratumSIMDatasetResult{Manifest: *dataset}
	if dante_exec.DefaultExecMode == "dry-run" {
		result.Loaded = true
		return result, dante_exec.RecordActionEvent("stratumsim load equipment dataset", map[string]any{"sha256": dataset.SHA256, "equipment_count": len(dataset.Equipment), "start": false})
	}
	var current struct {
		Loaded     bool `json:"loaded"`
		Datacenter *struct {
			Description string `json:"description"`
		} `json:"datacenter"`
	}
	if err := stratumSIMNativeJSON(ctx, endpoint, http.MethodGet, "/api/v1/deployments/current", nil, &current); err != nil {
		return result, err
	}
	if current.Loaded {
		if current.Datacenter == nil || !strings.HasSuffix(current.Datacenter.Description, "\n"+stratumSIMDatasetMarker(*dataset)) {
			return result, fmt.Errorf("refusing to replace a different or unowned StratumSIM dataset; use a separate deployment")
		}
		result.Reused = true
	} else {
		inventory, err := readStratumSIMDatasetInventory(ctx, endpoint)
		if err != nil {
			return result, err
		}
		if len(inventory) != 0 {
			return result, fmt.Errorf("refusing to load over a nonempty StratumSIM inventory")
		}
		var response struct {
			Failed   int               `json:"failed"`
			Failures []json.RawMessage `json:"failures"`
		}
		if err := stratumSIMNativeJSONWithLimits(ctx, endpoint, http.MethodPost, "/api/v1/config/load", dataset.Payload, &response, 2*time.Minute, 64<<20); err != nil {
			return result, fmt.Errorf("load equipment dataset (retry will inspect current state): %w", err)
		}
		if response.Failed > 0 || len(response.Failures) > 0 {
			return result, fmt.Errorf("StratumSIM reported partial dataset load; no equipment was started")
		}
	}
	inventory, err := readStratumSIMDatasetInventory(ctx, endpoint)
	if err != nil {
		return result, err
	}
	if len(inventory) != len(dataset.Equipment) {
		return result, fmt.Errorf("dataset inventory count mismatch: expected %d, observed %d", len(dataset.Equipment), len(inventory))
	}
	wanted := map[string]string{}
	for _, item := range dataset.Equipment {
		wanted[item.Label] = item.Type
	}
	for _, item := range inventory {
		if wanted[item.Label] != item.Type {
			return result, fmt.Errorf("dataset inventory mismatch for %s", item.Label)
		}
		if item.Running {
			result.Running++
		}
	}
	result.Loaded = true
	return result, nil
}

// SelectStratumSIMDatasetRacks returns physical containment, never the facility's electrical
// ancestry. Without an explicit selection the first rack is the bounded pilot.
func SelectStratumSIMDatasetRacks(d StratumSIMDataset, racks []string) ([]StratumSIMDatasetEquipment, error) {
	if len(racks) == 1 && racks[0] == "*" {
		racks = d.Racks
	}
	if len(racks) == 0 {
		if len(d.Racks) == 0 {
			return nil, fmt.Errorf("dataset has no racks; explicit equipment selection is required")
		}
		racks = d.Racks[:1]
	}
	wanted := map[string]bool{}
	for _, rack := range racks {
		if wanted[rack] {
			return nil, fmt.Errorf("duplicate selected rack %s", rack)
		}
		found := false
		for _, known := range d.Racks {
			if rack == known {
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("unknown dataset rack %s", rack)
		}
		wanted[rack] = true
	}
	byLabel := map[string]StratumSIMDatasetEquipment{}
	for _, item := range d.Equipment {
		byLabel[item.Label] = item
	}
	var selected []StratumSIMDatasetEquipment
	for _, item := range d.Equipment {
		for label := item.Label; label != ""; label = byLabel[label].Container {
			if wanted[label] {
				selected = append(selected, item)
				break
			}
		}
	}
	return selected, nil
}

// StartStratumSIMDatasetEquipment starts only selected, enabled listeners. It
// never invokes whole-datacenter start while proving the first rack.
func (c Client) StartStratumSIMDatasetEquipment(ctx context.Context, endpoint string, selected []StratumSIMDatasetEquipment) error {
	if dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("stratumsim start selected dataset equipment", map[string]any{"equipment_count": len(selected)})
	}
	inventory, err := readStratumSIMDatasetInventory(ctx, endpoint)
	if err != nil {
		return err
	}
	status := map[string]stratumSIMDatasetStatus{}
	for _, item := range inventory {
		status[item.Label] = item
	}
	pending := make([]StratumSIMDatasetEquipment, 0, len(selected))
	seen := map[string]bool{}
	for _, item := range selected {
		observed, ok := status[item.Label]
		if !ok || observed.Type != item.Type || seen[item.Label] {
			return fmt.Errorf("selected equipment %s is not the loaded dataset identity", item.Label)
		}
		seen[item.Label] = true
		if !item.Enabled || len(item.Protocols) == 0 || observed.Running {
			continue
		}
		pending = append(pending, item)
	}
	// Validate the complete selection before starting any listener. Each unique
	// equipment start is independent; standard keeps its serial behavior.
	if err := forEachStratumSIMDatasetWorker(ctx, len(pending), datasetWorkers(ctx, 1, 16), func(ctx context.Context, index int) error {
		item := pending[index]
		if err := stratumSIMNativeJSON(ctx, endpoint, http.MethodPost, "/api/v1/simulators/"+url.PathEscape(item.Label)+"/start", nil, nil); err != nil {
			return fmt.Errorf("start dataset equipment %s: %w", item.Label, err)
		}
		return nil
	}); err != nil {
		return err
	}
	// A successful start request is not evidence that its listeners started.
	// Observe convergence without replaying POSTs; retries re-read running state.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		inventory, err = readStratumSIMDatasetInventory(ctx, endpoint)
		if err != nil {
			return err
		}
		status = map[string]stratumSIMDatasetStatus{}
		for _, item := range inventory {
			status[item.Label] = item
		}
		pending := ""
		for _, item := range selected {
			if item.Enabled && len(item.Protocols) != 0 && !status[item.Label].Running {
				pending = item.Label
				break
			}
		}
		if pending == "" {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("dataset listener %s did not reach running state: %w", pending, ctx.Err())
		case <-ticker.C:
		}
	}
}
