// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_deploy

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

var chartLabelValue = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9_.-]*[A-Za-z0-9])?$`)

// Helm source-cache versions retain their SemVer build metadata. Older RMS
// charts put that version directly in labels, where '+' is invalid. Normalize
// only the chart label in Helm's stored manifests, leaving the package intact.
func chartLabelKustomization(rendered, lifecycle []byte) ([]byte, bool, error) {
	var overlay map[string]any
	if err := yaml.Unmarshal(lifecycle, &overlay); err != nil {
		return nil, false, fmt.Errorf("decode RMS lifecycle overlay: invalid YAML")
	}
	patches, _ := overlay["patches"].([]any)
	changed := false
	decoder := yaml.NewDecoder(bytes.NewReader(rendered))
	for {
		var object map[string]any
		if err := decoder.Decode(&object); err == io.EOF {
			break
		} else if err != nil {
			return nil, false, fmt.Errorf("decode RMS chart labels: invalid YAML")
		}
		var operations []map[string]any
		for _, location := range [][]string{{"metadata", "labels"}, {"spec", "template", "metadata", "labels"}} {
			labels, _ := field(object, location...).(map[string]any)
			value, ok := labels["helm.sh/chart"].(string)
			if !ok || !strings.Contains(value, "+") {
				continue
			}
			normalized := strings.ReplaceAll(value, "+", "_")
			if len(normalized) > 63 || !chartLabelValue.MatchString(normalized) {
				return nil, false, fmt.Errorf("RMS chart label remains invalid after SemVer normalization")
			}
			operations = append(operations, map[string]any{"op": "replace", "path": "/" + strings.Join(location, "/") + "/helm.sh~1chart", "value": normalized})
		}
		if len(operations) == 0 {
			continue
		}
		apiVersion, _ := object["apiVersion"].(string)
		kind, _ := object["kind"].(string)
		name, _ := field(object, "metadata", "name").(string)
		namespace, _ := field(object, "metadata", "namespace").(string)
		if apiVersion == "" || kind == "" || name == "" || namespace == "" {
			return nil, false, fmt.Errorf("RMS chart label normalization requires a complete resource identity")
		}
		group, version, grouped := strings.Cut(apiVersion, "/")
		if !grouped {
			version, group = group, ""
		}
		patch, err := yaml.Marshal(operations)
		if err != nil {
			return nil, false, err
		}
		patches = append(patches, map[string]any{
			"target": map[string]any{"group": group, "version": version, "kind": kind, "name": regexp.QuoteMeta(name), "namespace": regexp.QuoteMeta(namespace)},
			"patch":  string(patch),
		})
		changed = true
	}
	if !changed {
		return lifecycle, false, nil
	}
	overlay["patches"] = patches
	result, err := yaml.Marshal(overlay)
	return result, true, err
}
