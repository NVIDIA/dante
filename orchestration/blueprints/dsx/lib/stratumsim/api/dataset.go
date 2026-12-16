// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const MaxDatasetBytes = 32 << 20

var labelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,252}$`)

// ReadDataset permits only a regular file contained in the resolved workspace.
func ReadDataset(workspace, name string) (*Dataset, error) {
	data, err := ReadDatasetFile(workspace, name)
	if err != nil {
		return nil, err
	}
	return ParseDataset(data)
}

// ReadDatasetFile reads private equipment input with the same workspace confinement as ReadDataset.
func ReadDatasetFile(workspace, name string) ([]byte, error) {
	if strings.TrimSpace(workspace) == "" || strings.TrimSpace(name) == "" {
		return nil, errors.New("dataset workspace and file are required")
	}
	root, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		return nil, errors.New("cannot resolve dataset workspace")
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return nil, errors.New("cannot resolve dataset workspace")
	}
	path := name
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return nil, errors.New("cannot resolve dataset file")
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, errors.New("dataset file must remain inside the workspace")
	}
	// Open relative to a directory handle as well as checking the resolved path;
	// a symlink changed between inspection and open must not escape the root.
	rootDir, err := os.OpenRoot(root)
	if err != nil {
		return nil, errors.New("cannot open dataset workspace")
	}
	defer rootDir.Close()
	f, err := rootDir.Open(rel)
	if err != nil {
		return nil, errors.New("cannot open dataset file")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > MaxDatasetBytes {
		return nil, errors.New("dataset must be a regular file no larger than 32 MiB")
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxDatasetBytes+1))
	if err != nil {
		return nil, errors.New("cannot read dataset file")
	}
	return data, nil
}

// ParseDataset preserves the full document while producing a canonical JSON
// fingerprint. Formatting and mapping-key order do not change its identity.
func ParseDataset(data []byte) (*Dataset, error) {
	if len(data) == 0 || len(data) > MaxDatasetBytes {
		return nil, errors.New("dataset must contain between 1 byte and 32 MiB")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var doc, extra yaml.Node
	if err := decoder.Decode(&doc); err != nil {
		return nil, errors.New("invalid dataset YAML")
	}
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, errors.New("dataset must contain exactly one YAML document")
	}
	budget := 2_000_000
	value, err := jsonNode(&doc, 0, &budget)
	if err != nil {
		return nil, err
	}
	config, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("dataset must be an equipment configuration mapping")
	}
	if _, exists := config["auto_start"]; exists {
		return nil, errors.New("dataset auto_start is unsupported; load and start are separate operations")
	}
	raw, ok := config["equipment"].([]any)
	if !ok || len(raw) == 0 || len(raw) > 100_000 {
		return nil, errors.New("dataset requires between 1 and 100000 equipment entries")
	}
	canonical, err := json.Marshal(config)
	if err != nil {
		return nil, errors.New("dataset contains values that cannot be encoded as JSON")
	}
	d := &Dataset{SHA256: fmt.Sprintf("%x", sha256.Sum256(canonical)), Racks: []string{}}
	d.Name, _ = config["name"].(string)
	labels := map[string]Equipment{}
	listeners := map[string]bool{}
	for _, row := range raw {
		entry, ok := row.(map[string]any)
		if !ok {
			return nil, errors.New("dataset equipment entries must be mappings")
		}
		encoded, _ := json.Marshal(entry)
		e := Equipment{Enabled: true}
		if json.Unmarshal(encoded, &e) != nil || !labelPattern.MatchString(e.Label) || !labelPattern.MatchString(e.Type) {
			return nil, errors.New("equipment requires valid label, type and listener fields")
		}
		if _, exists := labels[e.Label]; exists {
			return nil, errors.New("dataset contains duplicate equipment labels")
		}
		for _, p := range e.Protocols {
			if err := validateProtocol(p, e.Enabled, listeners); err != nil {
				return nil, err
			}
		}
		labels[e.Label] = e
		d.Equipment = append(d.Equipment, e)
		if e.Type == "rack" || strings.HasSuffix(e.Type, "-rack") {
			d.Racks = append(d.Racks, e.Label)
		}
	}
	if err := validateReferences(raw, labels); err != nil {
		return nil, err
	}
	sort.Strings(d.Racks)
	var metadata map[string]any
	if v, exists := config["metadata"]; exists {
		var valid bool
		metadata, valid = v.(map[string]any)
		if !valid {
			return nil, errors.New("dataset metadata must be a mapping")
		}
	} else {
		metadata = map[string]any{"datacenter_id": "dante-" + d.SHA256[:20], "datacenter_name": d.Name, "version": "1.0", "last_updated": "", "location": ""}
	}
	description, ok := metadata["description"].(string)
	if _, exists := metadata["description"]; exists && !ok {
		return nil, errors.New("dataset metadata description must be a string")
	}
	if strings.Contains(description, "DANTE dataset sha256:") {
		return nil, errors.New("dataset source must not contain a reserved ownership marker")
	}
	metadata["description"] = description + "\n" + marker(d.SHA256)
	config["metadata"] = metadata
	d.payload, err = json.Marshal(config)
	if err != nil || len(d.payload) > MaxDatasetBytes {
		return nil, errors.New("canonical dataset exceeds the 32 MiB limit")
	}
	d.identity = d.SHA256
	// Keep a separate inventory so a caller cannot mutate the verified source.
	inventory, _ := json.Marshal(d.Equipment)
	_ = json.Unmarshal(inventory, &d.inventory)
	return d, nil
}

func validateProtocol(p Protocol, enabled bool, listeners map[string]bool) error {
	ip := net.ParseIP(p.Address)
	if !labelPattern.MatchString(p.Type) || ip == nil {
		return errors.New("dataset protocol requires a valid type and IP bind address")
	}
	if ip.IsLoopback() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return errors.New("dataset protocol bind address must be reachable through Pod networking; use a wildcard bind")
	}
	if p.EndpointMode != "" && p.EndpointMode != "direct" && p.EndpointMode != "port_map" {
		return errors.New("dataset protocol endpoint_mode must be direct or port_map for device Services")
	}
	ports := []int{p.Port}
	if strings.EqualFold(p.Type, "NVOS") {
		ports = []int{p.Port, p.NVUEPort, p.SSHPort}
		if p.NMXC == nil || p.NMXC.Enabled == nil || *p.NMXC.Enabled {
			ports = append(ports, p.NMXCPort)
		}
		if p.GNMI != nil && p.GNMI.Enabled != nil && *p.GNMI.Enabled {
			if p.GNMI.Port < 1 || p.GNMI.Port > 65535 {
				return errors.New("enabled gNMI requires an explicit valid port")
			}
			ports = append(ports, p.GNMI.Port)
		}
	}
	found := false
	for _, port := range ports {
		if port == 0 && strings.EqualFold(p.Type, "NVOS") {
			continue
		}
		if port < 1 || port > 65535 {
			return errors.New("dataset listener ports must be between 1 and 65535")
		}
		found = true
		transport := "TCP"
		if strings.EqualFold(p.Type, "SNMP") || strings.EqualFold(p.Type, "BACnet") {
			transport = "UDP"
		}
		key := fmt.Sprintf("%s/%d", transport, port)
		if enabled && listeners[key] {
			return errors.New("dataset has conflicting enabled protocol listeners")
		}
		if enabled {
			listeners[key] = true
		}
	}
	if !found {
		return errors.New("dataset protocol requires an explicit listener port")
	}
	return nil
}

func validateReferences(rows []any, labels map[string]Equipment) error {
	known := func(v any) bool {
		label, ok := v.(string)
		_, exists := labels[label]
		return ok && exists
	}
	for _, raw := range rows {
		row := raw.(map[string]any)
		for _, key := range []string{"parent", "container"} {
			if v, exists := row[key]; exists && v != nil && v != "" && !known(v) {
				return errors.New("dataset references missing parent or container equipment")
			}
		}
		if v, exists := row["children"]; exists {
			children, ok := v.([]any)
			if !ok {
				return errors.New("dataset children must be a list")
			}
			for _, child := range children {
				if !known(child) {
					return errors.New("dataset references missing child equipment")
				}
			}
		}
		if v, exists := row["feeds"]; exists {
			feeds, ok := v.([]any)
			if !ok {
				return errors.New("dataset feeds must be a list")
			}
			for _, item := range feeds {
				feed, ok := item.(map[string]any)
				if !ok || !known(feed["parent"]) {
					return errors.New("dataset references missing power-feed equipment")
				}
			}
		}
	}
	// A three-colour walk avoids quadratic work for large containment chains.
	for _, container := range []bool{false, true} {
		state := map[string]uint8{}
		for label := range labels {
			path := []string{}
			for label != "" && state[label] == 0 {
				state[label] = 1
				path = append(path, label)
				e := labels[label]
				label = e.Parent
				if container {
					label = e.Container
				}
			}
			if label != "" && state[label] == 1 {
				return errors.New("dataset contains a cyclic parent or container chain")
			}
			for _, seen := range path {
				state[seen] = 2
			}
		}
	}
	return nil
}

func jsonNode(n *yaml.Node, depth int, budget *int) (any, error) {
	*budget--
	if depth > 100 || *budget < 0 {
		return nil, errors.New("dataset exceeds YAML nesting or expansion limit")
	}
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 1 {
			return jsonNode(n.Content[0], depth+1, budget)
		}
	case yaml.AliasNode:
		if n.Alias != nil {
			return jsonNode(n.Alias, depth+1, budget)
		}
	case yaml.MappingNode:
		result := map[string]any{}
		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i]
			if key.Tag != "!!str" {
				return nil, errors.New("dataset mapping keys must be strings")
			}
			if _, duplicate := result[key.Value]; duplicate {
				return nil, errors.New("dataset contains duplicate mapping keys")
			}
			value, err := jsonNode(n.Content[i+1], depth+1, budget)
			if err != nil {
				return nil, err
			}
			result[key.Value] = value
		}
		return result, nil
	case yaml.SequenceNode:
		result := make([]any, 0, len(n.Content))
		for _, child := range n.Content {
			value, err := jsonNode(child, depth+1, budget)
			if err != nil {
				return nil, err
			}
			result = append(result, value)
		}
		return result, nil
	case yaml.ScalarNode:
		if n.Tag == "!!timestamp" {
			return n.Value, nil
		}
		switch n.Tag {
		case "!!str", "!!int", "!!float", "!!bool", "!!null":
			var value any
			if n.Decode(&value) == nil {
				return value, nil
			}
		}
	}
	return nil, errors.New("unsupported dataset YAML value")
}

func marker(hash string) string { return "DANTE dataset sha256:" + hash }

func (d *Dataset) valid() bool {
	return d != nil && len(d.payload) != 0 && len(d.inventory) != 0 && d.identity == d.SHA256
}

// SelectRacks selects physical containment, not electrical parent chains. An
// omitted selection chooses the first rack, or all equipment for a rackless
// single-host fixture. ["*"] explicitly selects every rack.
func SelectRacks(d *Dataset, racks []string) ([]Equipment, error) {
	if !d.valid() {
		return nil, errors.New("a parsed dataset is required")
	}
	knownRacks := map[string]bool{}
	byLabel := map[string]Equipment{}
	for _, e := range d.inventory {
		byLabel[e.Label] = e
		if e.Type == "rack" || strings.HasSuffix(e.Type, "-rack") {
			knownRacks[e.Label] = true
		}
	}
	if len(knownRacks) == 0 && (len(racks) == 0 || (len(racks) == 1 && racks[0] == "*")) {
		return cloneEquipment(d.inventory), nil
	}
	all := make([]string, 0, len(knownRacks))
	for label := range knownRacks {
		all = append(all, label)
	}
	sort.Strings(all)
	if len(racks) == 0 {
		racks = all[:1]
	} else if len(racks) == 1 && racks[0] == "*" {
		racks = all
	}
	wanted := map[string]bool{}
	for _, rack := range racks {
		if !knownRacks[rack] || wanted[rack] {
			return nil, errors.New("rack selection contains unknown or duplicate labels")
		}
		wanted[rack] = true
	}
	selected := []Equipment{}
	for _, e := range d.inventory {
		for label := e.Label; label != ""; label = byLabel[label].Container {
			if wanted[label] {
				selected = append(selected, e)
				break
			}
		}
	}
	return cloneEquipment(selected), nil
}

func cloneEquipment(source []Equipment) []Equipment {
	result := append([]Equipment(nil), source...)
	for i := range result {
		result[i].Protocols = append([]Protocol(nil), result[i].Protocols...)
		for j := range result[i].Protocols {
			clone := func(surface *SurfaceOptions) *SurfaceOptions {
				if surface == nil {
					return nil
				}
				copy := *surface
				if copy.Enabled != nil {
					enabled := *copy.Enabled
					copy.Enabled = &enabled
				}
				return &copy
			}
			result[i].Protocols[j].GNMI = clone(result[i].Protocols[j].GNMI)
			result[i].Protocols[j].NMXC = clone(result[i].Protocols[j].NMXC)
		}
	}
	return result
}
