// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package seed_event_bus_ngc_creds

import charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"

// Config controls seeding the real NGC API key into Vault and adding the
// private NGC Helm repo nats-event-bus is published to. The key itself
// comes from the workflow's global `ngc.api_key` field (WorkflowConfig.NGC,
// pkg/ngc/types.Config), which dante's config loader auto-sources from the
// NGC_CLI_API_KEY/NGC_PERSONAL_API_KEY environment variables via its
// `envalias` struct tag -- not from a per-task field here. dante.yaml does
// NOT need an `${NGC_CLI_API_KEY}`-style placeholder anywhere; dante's
// config loader does not do that kind of string templating on arbitrary
// yaml scalars (confirmed the hard way: an earlier version of this task
// tried exactly that, and the literal, unexpanded "${NGC_CLI_API_KEY}"
// string got passed straight through as the "key").
type Config struct {
	ChartRegistry charttypes.Config `yaml:"chart_registry" helptext:"Helm chart cache repository, enable flag, version and per-chart overrides; inherits global.chart_registry"`
	Skip          *bool             `yaml:"skip" default:"false" helptext:"If true, skip seeding NGC credentials"`
}

// Result records that NGC credentials were seeded.
type Result struct {
	Seeded bool `yaml:"seeded"`
}
