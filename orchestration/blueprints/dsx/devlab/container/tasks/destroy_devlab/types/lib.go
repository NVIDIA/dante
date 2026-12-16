// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package types

import (
	management "github.com/nvidia/dante/src/dante/pkg/dsx/devlab/management/types"
	m "github.com/nvidia/dante/src/dante/pkg/dsx/devlab/types"
)

type Config struct {
	FinalizeRoot            string                 `yaml:"finalize_root,omitempty" helptext:"Dedicated remote deployment root to check and clean after a completed full infrastructure teardown"`
	RackBuilder             string                 `yaml:"rack_builder,omitempty" helptext:"Exact deployment-owned rack image builder for full cleanup"`
	RetireImageFingerprints []string               `yaml:"retire_image_fingerprints,omitempty" helptext:"Exact default-project Incus image fingerprints to retire on full destroy after checking all projects for consumers"`
	LegacyRackImages        map[string]m.RackImage `yaml:"legacy_rack_images,omitempty" helptext:"Exact role receipts from the selected legacy deploy-devlab checkpoint"`
	Management              management.Config      `yaml:"management,omitempty" helptext:"Management placement identity for separate-process teardown"`
	ChartNamespace          string                 `yaml:"chart_namespace,omitempty" helptext:"DPF namespace containing the fleet-owned chart reader to detach"`
	RemoveWorkers           *bool                  `yaml:"remove_workers" default:"false" helptext:"Remove the listed Incus kubelets and their host Forge relays and VTEP tables during full teardown"`
	Router                  m.Router               `yaml:"router" helptext:"Independent Incus router to remove after detaching Devlab"`
	m.Target                `yaml:",inline"`
	TimeoutSeconds          int   `yaml:"timeout_seconds" default:"600" helptext:"Deadline for detaching the fleet and waiting for affected deployments"`
	Skip                    *bool `yaml:"skip" default:"false" helptext:"Skip Devlab teardown"`
}
type Result struct {
	SiteID   string `json:"site_id" yaml:"site_id"`
	Planned  bool   `json:"planned" yaml:"planned"`
	Detached bool   `json:"detached" yaml:"detached"`
}
