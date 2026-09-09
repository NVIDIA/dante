// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package apply_event_bus_jetstream_crds

// Config controls applying the nats-event-bus chart's nack subchart CRDs.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip applying JetStream CRDs"`
}

// Result records that JetStream CRDs were applied.
type Result struct {
	Applied bool `yaml:"applied"`
}
