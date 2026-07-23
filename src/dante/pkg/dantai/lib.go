// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package dantai provides MCP (Model Context Protocol) integration for DANTE.
// It exposes HTTP APIs for AI-powered control and observability of DANTE workflows.
package dantai

import (
	"embed"
	"net/http"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
)

// Config contains configuration for DantAI integration
type Config struct {
	Enabled      bool                `helptext:"Enable DantAI API endpoints"`
	ClientConfig *tasks.ClientConfig // Client configuration for exposing to MCP tools
	DocsContent  embed.FS            // Embedded filesystem containing task documentation HTML
}

// RegisterHandlers registers all DantAI HTTP handlers to the provided mux
//
// DantAI endpoints:
// - /api/mcp - MCP protocol endpoint (POST for JSON-RPC, GET with SSE for streaming)
//
// Task discovery is available via MCP protocol tools (list_tasks, get_task_definition, get_client_info).
func RegisterHandlers(mux *http.ServeMux, config Config) {
	if !config.Enabled {
		return
	}

	// Register MCP protocol handlers at /api/mcp
	req := MCPHandlersRequest{
		ClientConfig: config.ClientConfig,
		DocsContent:  config.DocsContent,
	}
	RegisterMCPHandlers(mux, req)

	log.Info("DantAI API enabled - MCP protocol available at /api/mcp")
}
