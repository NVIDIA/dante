// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_gpu_operator

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// MIGNodeGroupSpec configures MIG partitioning for one node pool (the pool name must match
// deploy-k8s.eks.node_group or deploy-k8s.aks.node_group keys where mig_enabled is true).
type MIGNodeGroupSpec struct {
	Type     string   `yaml:"type" helptext:"MIG strategy for this pool: single or mixed"`
	Profiles []string `yaml:"profiles" helptext:"GPU instance profile names or geometries for this pool"`
}

// MIGConfig holds deploy-gpu-operator MIG settings for EKS (profiles, driver). Keys other than
// enabled and driver_version are treated as node pool names and must map to MIG node groups.
type MIGConfig struct {
	Enabled            *bool                       `yaml:"enabled" default:"false" helptext:"When true, configure GPU operator for MIG on labeled node pools"`
	DriverVersion      string                      `yaml:"driver_version" helptext:"NVIDIA driver chart version (e.g. 580.126.20)"`
	ClusterMigStrategy string                      `yaml:"cluster_mig_strategy" helptext:"ClusterPolicy mig.strategy: auto, single, or mixed (default auto: single if all pools are type: single, else mixed). GFD uses one strategy cluster-wide, so a mixed pool forces mixed for every MIG node; single-type pools then use nvidia.com/mig-* request names, not nvidia.com/gpu (see node Allocatable)."`
	NodeGroups         map[string]MIGNodeGroupSpec `yaml:"-"`
}

// EnabledValue returns true only when `enabled` is set to true. Absent, null, or false all yield false.
func (m MIGConfig) EnabledValue() bool {
	return m.Enabled != nil && *m.Enabled
}

// UnmarshalYAML accepts a mapping where enabled and driver_version are reserved; every other key
// is a node pool name whose value is a MIGNodeGroupSpec (type + profiles).
func (m *MIGConfig) UnmarshalYAML(n *yaml.Node) error {
	*m = MIGConfig{NodeGroups: make(map[string]MIGNodeGroupSpec)}
	if n.Kind == yaml.DocumentNode {
		if len(n.Content) != 1 {
			return fmt.Errorf("mig: invalid yaml document")
		}
		n = n.Content[0]
	}
	if n.Kind == yaml.ScalarNode {
		// e.g. mig: null
		return nil
	}
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("mig: expected a mapping, got yaml kind %v", n.Kind)
	}
	for i := 0; i < len(n.Content); i += 2 {
		keyNode := n.Content[i]
		valNode := n.Content[i+1]
		if keyNode.Kind != yaml.ScalarNode {
			return fmt.Errorf("mig: expected string key")
		}
		key := keyNode.Value
		switch key {
		case "enabled":
			// Unmarshal to *bool so absent and explicit null keep Enabled nil; default is false (see EnabledValue).
			if err := valNode.Decode(&m.Enabled); err != nil {
				return fmt.Errorf("mig.enabled: %w", err)
			}
		case "driver_version":
			if err := valNode.Decode(&m.DriverVersion); err != nil {
				return fmt.Errorf("mig.driver_version: %w", err)
			}
		case "cluster_mig_strategy":
			if err := valNode.Decode(&m.ClusterMigStrategy); err != nil {
				return fmt.Errorf("mig.cluster_mig_strategy: %w", err)
			}
		default:
			var spec MIGNodeGroupSpec
			if err := valNode.Decode(&spec); err != nil {
				return fmt.Errorf("mig.%s: %w", key, err)
			}
			m.NodeGroups[key] = spec
		}
	}
	return nil
}
