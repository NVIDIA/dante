// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	"github.com/nvidia/dante/src/dante/tasks"
)

func registerDsxLinks(c tasks.WorkflowConfig) {
	if c.Global.Visualizer.Enabled == nil || !*c.Global.Visualizer.Enabled {
		return
	}
	nicoUI := report_visualizer.NormalizeNICoUIConfig(c.Global.Visualizer.NICoUI)
	if nicoUI.Enabled == nil || !*nicoUI.Enabled {
		return
	}
	log.LogGlobalLink(log.Link{
		Name:        "NICo UI",
		URL:         report_visualizer.NICoUIURL(c),
		Description: "Incubating NICo operations UI backed by NICo APIs",
	})
}
