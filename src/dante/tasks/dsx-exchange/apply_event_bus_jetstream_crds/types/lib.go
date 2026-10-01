// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package apply_event_bus_jetstream_crds

import (
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	nico_types "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
)

// Config controls applying the nats-event-bus chart's nack subchart CRDs.
type Config struct {
	ChartRegistry charttypes.Config              `yaml:"chart_registry" helptext:"Helm chart cache repository, enable flag, version and per-chart overrides; inherits global.chart_registry"`
	Chart         nico_types.HelmReleaseOverride `yaml:"chart" helptext:"Chart containing the nack dependency; defaults to the published event-bus chart"`
	Skip          *bool                          `yaml:"skip" default:"false" helptext:"If true, skip applying JetStream CRDs"`
}

// Result records that JetStream CRDs were applied.
type Result struct {
	Applied bool `yaml:"applied"`
}
