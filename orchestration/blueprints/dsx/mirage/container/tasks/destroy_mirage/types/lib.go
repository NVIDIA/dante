// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package types

import (
	management "github.com/nvidia/dante/src/dante/pkg/dsx/mirage/management/types"
	m "github.com/nvidia/dante/src/dante/pkg/dsx/mirage/types"
)

type Config struct {
	Management     management.Config `yaml:"management,omitempty" helptext:"Management placement identity for separate-process teardown"`
	ChartNamespace string            `yaml:"chart_namespace,omitempty" helptext:"DPF namespace containing the fleet-owned chart reader to detach"`
	RemoveWorkers  *bool             `yaml:"remove_workers" default:"false" helptext:"Remove the listed Incus kubelets and their host Forge relays and VTEP tables during full teardown"`
	Router         m.Router          `yaml:"router" helptext:"Independent Incus router to remove after detaching Mirage"`
	m.Target       `yaml:",inline"`
	TimeoutSeconds int   `yaml:"timeout_seconds" default:"600" helptext:"Deadline for detaching the fleet and waiting for affected deployments"`
	Skip           *bool `yaml:"skip" default:"false" helptext:"Skip Mirage teardown"`
}
type Result struct {
	SiteID   string `json:"site_id" yaml:"site_id"`
	Planned  bool   `json:"planned" yaml:"planned"`
	Detached bool   `json:"detached" yaml:"detached"`
}
