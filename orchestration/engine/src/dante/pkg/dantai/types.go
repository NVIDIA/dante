// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package dantai provides MCP (Model Context Protocol) integration for DANTE.
// It exposes HTTP APIs for AI-powered control and observability of DANTE workflows.
package dantai

import (
	"embed"

	"github.com/nvidia/dante/src/dante/tasks"
)

// TaskMetadata contains discoverable information about a DANTE task
// ConfigYAML, ResultsYAML, and DocsHTML are only populated in get_task_definition, not in list_tasks
type TaskMetadata struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Deprecated  bool   `json:"deprecated,omitempty"`
	ConfigYAML  string `json:"config_yaml,omitempty"`
	ResultsYAML string `json:"results_yaml,omitempty"`
	DocsHTML    string `json:"docs_html,omitempty"`
}

// MCPHandlersRequest contains all parameters needed to register MCP handlers
type MCPHandlersRequest struct {
	ClientConfig *tasks.ClientConfig
	DocsContent  embed.FS
}
