// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
)

func ValidateSettings(w tasks.WorkflowConfig) bool {
	valid := true
	valid = valid && validateEnv(w)
	return valid
}

func validateEnv(w tasks.WorkflowConfig) bool {
	valid := true
	_, ok := tasks.ValidEnvironments[w.Global.Environment]
	if !ok {
		vs := []string{}
		for k := range tasks.ValidEnvironments {
			vs = append(vs, string(k))
		}
		log.Suggestion("Environment selected not valid", &w, &w.Global.Environment, strings.Join(vs, " | "))
		valid = false
	}
	return valid
}
