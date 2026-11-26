// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_event_bus

import nicotypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"

// Config controls the event-bus post-deploy validation suite -- this
// task's own success/failure IS the answer to "did the deploy actually
// work", not just a log line, so it defaults to running (Skip: false).
type Config struct {
	HelperPod nicotypes.HelperPodImage `yaml:"helper_pod" helptext:"Image and existing namespace-local pull secret for this task’s temporary setup or validation Pods"`
	Skip      *bool                    `yaml:"skip" default:"false" helptext:"If true, skip event-bus validation. Not recommended -- this is the deploy's actual success signal"`
	// SecretsDir must match whatever configure-event-bus-keycloak-realm
	// ran with; left empty, it's resolved from that task's own Result
	// when both tasks run in the same workflow invocation.
	SecretsDir string `yaml:"secrets_dir" helptext:"Target-host directory client secrets were written to; defaults to configure-event-bus-keycloak-realm's result, then ~/dsx-exchange-secrets"`
}

// Result records that validation passed.
type Result struct {
	Passed bool `yaml:"passed"`
}
