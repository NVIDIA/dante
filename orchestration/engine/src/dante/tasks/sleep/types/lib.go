// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package sleep

import "time"

type Result struct {
}

type Config struct {
	Duration time.Duration `yaml:"duration" helptext:"The duration to sleep (e.g., '5m', '30s', '1h')"`
	Skip     bool          `yaml:"skip" default:"false" helptext:"If true, skips this task entirely"`
}
