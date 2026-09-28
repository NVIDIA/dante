// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"github.com/nvidia/dante/src/dante/pkg/nemoclaw/dashboard"
	"github.com/nvidia/dante/src/dante/tasks"
)

// OpenClawProxyURL returns the dashboard URL from workflow configuration.
func OpenClawProxyURL(conf tasks.WorkflowConfig, token string) string {
	v := conf.Global.Visualizer
	return dashboard.OpenClawProxyURL(v.Host, v.Port, v.OpenClawProxy, token)
}

// HermesProxyURL returns the dashboard URL from workflow configuration.
func HermesProxyURL(conf tasks.WorkflowConfig) string {
	v := conf.Global.Visualizer
	return dashboard.HermesProxyURL(v.Host, v.Port, v.HermesProxy)
}
