// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_event_bus

// Config controls the event-bus Helm releases (envoy-gateway,
// vault-secrets-operator, event-bus-resources-{csc,dh},
// nats-event-bus-{csc,dh}).
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip deploying event-bus Helm releases"`
}

// Result records that the event-bus Helm releases were deployed.
type Result struct {
	Deployed bool `yaml:"deployed"`
}
