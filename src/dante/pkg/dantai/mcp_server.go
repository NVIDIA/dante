// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dantai

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"reflect"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/secrets"
	"github.com/nvidia/dante/src/dante/pkg/utils"
	"github.com/nvidia/dante/src/dante/tasks"
)

func validateEmbeddedDocumentName(name string) error {
	if name == "" || len(name) > 128 || !utf8.ValidString(name) || strings.IndexFunc(name, unicode.IsControl) >= 0 || !fs.ValidPath(name) || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("invalid embedded document name %q", name)
	}
	return nil
}

// CreateMCPServer creates an MCP server with DANTE task discovery tools
// Returns the *mcp.Server which can be used to create HTTP handlers
func CreateMCPServer(req MCPHandlersRequest) *mcp.Server {
	// Create the MCP server
	server := mcp.NewServer(
		&mcp.Implementation{
			Name:    "dantai",
			Version: "1.0.0",
		},
		nil,
	)

	// Bound discovery responses before the SDK serializes them for downstream agents.
	server.AddReceivingMiddleware(discoveryLimits)
	// Register MCP tools (callable by AI agents)
	registerMCPTools(server, req)

	log.Info("DantAI MCP server created with task discovery and client info tools")
	return server
}

// registerMCPTools adds MCP tools to the server
func registerMCPTools(server *mcp.Server, req MCPHandlersRequest) {
	// Tool: List all available tasks (name + description only)
	mcp.AddTool(
		server,
		&mcp.Tool{
			Name:        "list_tasks",
			Description: "List all available DANTE tasks with their names and descriptions. Use get_task_definition to get full configuration schemas.",
		},
		func(ctx context.Context, req *mcp.CallToolRequest, input ListTasksInput) (*mcp.CallToolResult, ListTasksOutput, error) {
			if len(input.NameFilter) > 128 || len(input.Tag) > 128 || !utf8.ValidString(input.NameFilter+input.Tag) || strings.IndexFunc(input.NameFilter+input.Tag, unicode.IsControl) >= 0 {
				return nil, ListTasksOutput{}, fmt.Errorf("task filters must be valid UTF-8, contain no control characters and be at most 128 bytes each")
			}
			taskList := listTasks()
			return nil, ListTasksOutput{Tasks: taskList, Count: len(taskList)}, nil
		},
	)

	// Tool: Get full task definition with config/results schemas and documentation
	mcp.AddTool(
		server,
		&mcp.Tool{
			Name:        "get_task_definition",
			Description: "Get detailed task definition including full configuration and results schemas as YAML with helptext comments. Set include_docs=true to also get HTML documentation (WARNING: large response).",
		},
		func(ctx context.Context, mcpReq *mcp.CallToolRequest, input GetTaskDefinitionInput) (*mcp.CallToolResult, GetTaskDefinitionOutput, error) {
			task, err := getTaskDefinition(input.TaskName, req.DocsContent, input.IncludeDocs)
			if err != nil {
				return nil, GetTaskDefinitionOutput{}, err
			}
			return nil, GetTaskDefinitionOutput{Task: task}, nil
		},
	)

	// Tool: Get client configuration (sanitized, secrets redacted)
	mcp.AddTool(
		server,
		&mcp.Tool{
			Name:        "get_client_info",
			Description: "Get current DANTE client configuration (AWS, NGC, NVCF, K8s, etc.) with sensitive credentials redacted. Shows what cloud providers and services are configured.",
		},
		func(ctx context.Context, mcpReq *mcp.CallToolRequest, input GetClientInfoInput) (*mcp.CallToolResult, GetClientInfoOutput, error) {
			if req.ClientConfig == nil {
				return nil, GetClientInfoOutput{
					ClientConfigYAML: "# No client configuration available\n",
					Message:          "No client configuration available",
				}, nil
			}
			yamlStr, err := sanitizeClientConfig(req.ClientConfig)
			if err != nil {
				return nil, GetClientInfoOutput{}, fmt.Errorf("failed to sanitize client config: %w", err)
			}
			return nil, GetClientInfoOutput{
				ClientConfigYAML: yamlStr,
				Message:          "Client configuration retrieved successfully (secrets redacted with ****************)",
			}, nil
		},
	)

	// Tool: List all available "Dante by Example" examples
	mcp.AddTool(
		server,
		&mcp.Tool{
			Name:        "list_examples",
			Description: "List all available 'Dante by Example' configurations. Each example is a complete dante.yaml with a specific use case (e.g., deploy to AKS, validate NVCF cluster). Use get_example to retrieve the full documentation for a specific example.",
		},
		func(ctx context.Context, mcpReq *mcp.CallToolRequest, input ListExamplesInput) (*mcp.CallToolResult, ListExamplesOutput, error) {
			examples, err := listExamples(req.DocsContent)
			if err != nil {
				return nil, ListExamplesOutput{}, fmt.Errorf("failed to list examples: %w", err)
			}
			return nil, ListExamplesOutput{Examples: examples, Count: len(examples)}, nil
		},
	)

	// Tool: Get a specific "Dante by Example" example with full documentation
	mcp.AddTool(
		server,
		&mcp.Tool{
			Name:        "get_example",
			Description: "Get a specific 'Dante by Example' configuration with full documentation including complete dante.yaml, prerequisites, and usage instructions. Use list_examples first to see available examples.",
		},
		func(ctx context.Context, mcpReq *mcp.CallToolRequest, input GetExampleInput) (*mcp.CallToolResult, GetExampleOutput, error) {
			example, err := getExample(input.ExampleName, req.DocsContent)
			if err != nil {
				return nil, GetExampleOutput{}, err
			}
			return nil, GetExampleOutput{Example: *example}, nil
		},
	)

	// Tool: Get empty workflow template
	mcp.AddTool(
		server,
		&mcp.Tool{
			Name:        "get_workflow_template",
			Description: "Get a rendered YAML template of an empty DANTE workflow with all available configuration fields and their helptext comments. This shows the complete structure agents can use to create workflows.",
		},
		func(ctx context.Context, mcpReq *mcp.CallToolRequest, input GetWorkflowTemplateInput) (*mcp.CallToolResult, GetWorkflowTemplateOutput, error) {
			yamlStr, err := getWorkflowTemplate()
			if err != nil {
				return nil, GetWorkflowTemplateOutput{}, fmt.Errorf("failed to render workflow template: %w", err)
			}
			return nil, GetWorkflowTemplateOutput{
				WorkflowYAML: yamlStr,
				Message:      "Empty workflow template with all configuration fields and helptext",
			}, nil
		},
	)
}

const maxDiscoveryResponseBytes = 4 << 20
const maxDiscoveryDocumentBytes = 1 << 20

func discoveryLimits(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		result, err := next(ctx, method, req)
		if err != nil || method != "tools/call" {
			return result, err
		}
		body, err := json.Marshal(result)
		if err != nil {
			return nil, fmt.Errorf("cannot encode discovery response")
		}
		if len(body) > maxDiscoveryResponseBytes {
			return nil, fmt.Errorf("discovery response exceeds %d bytes", maxDiscoveryResponseBytes)
		}
		return result, nil
	}
}

func readDiscoveryDocument(r io.Reader) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, maxDiscoveryDocumentBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxDiscoveryDocumentBytes || !utf8.Valid(body) {
		return nil, fmt.Errorf("discovery document must be valid UTF-8 and at most %d bytes", maxDiscoveryDocumentBytes)
	}
	return body, nil
}

// RegisterMCPHandlers registers MCP protocol handlers on the HTTP mux
// This allows AI agents to communicate with DANTE using the MCP protocol over HTTP
// Uses the StreamableHTTPHandler which implements the MCP HTTP transport
func RegisterMCPHandlers(mux *http.ServeMux, req MCPHandlersRequest) {
	// Create HTTP handler using StreamableHTTPHandler
	// This handler implements the MCP protocol over HTTP (POST + SSE)
	// IMPORTANT: Each request/session gets its own server instance
	handler := mcp.NewStreamableHTTPHandler(func(httpReq *http.Request) *mcp.Server {
		// Create a new server instance for each session
		// This is required for proper session management in the MCP SDK
		return CreateMCPServer(req)
	}, &mcp.StreamableHTTPOptions{})

	// Browser-originated MCP requests must be same-origin. This supplements the
	// SDK's default localhost Host-header validation and prevents a malicious
	// website from invoking DANTE tools through a user's browser.
	protectedHandler := new(http.CrossOriginProtection).Handler(handler)

	// Mount on /api/mcp endpoint
	mux.Handle("/api/mcp", protectedHandler)
	mux.Handle("/api/mcp/", protectedHandler) // Also handle sub-paths

	log.Info("DantAI MCP protocol enabled at /api/mcp (use POST for messages, GET with Accept: text/event-stream for SSE)")
}

// listTasks returns metadata for all tasks (name + description only)
func listTasks() []TaskMetadata {
	tasksConfigType := reflect.TypeOf(tasks.TasksConfig{})
	metadata := make([]TaskMetadata, 0, tasksConfigType.NumField())

	for i := 0; i < tasksConfigType.NumField(); i++ {
		field := tasksConfigType.Field(i)
		yamlTag := field.Tag.Get("yaml")

		if yamlTag == "" {
			continue
		}

		description := tasks.TaskDescriptions[yamlTag]
		if description == "" {
			description = fmt.Sprintf("DANTE task: %s", yamlTag)
		}

		deprecated := tasks.TaskDeprecated[yamlTag]

		metadata = append(metadata, TaskMetadata{
			Name:        yamlTag,
			Description: description,
			Deprecated:  deprecated,
		})
	}

	return metadata
}

// getTaskDefinition returns full metadata for a specific task
func getTaskDefinition(name string, docsContent embed.FS, includeDocs bool) (*TaskMetadata, error) {
	if err := validateEmbeddedDocumentName(name); err != nil {
		return nil, err
	}

	description := tasks.TaskDescriptions[name]
	if description == "" {
		description = fmt.Sprintf("DANTE task: %s", name)
	}

	deprecated := tasks.TaskDeprecated[name]

	metadata := TaskMetadata{
		Name:        name,
		Description: description,
		Deprecated:  deprecated,
		ConfigYAML:  "",
		ResultsYAML: "",
	}

	// Find config type by matching yaml tag in TasksConfig
	tasksConfigType := reflect.TypeOf(tasks.TasksConfig{})

	for i := 0; i < tasksConfigType.NumField(); i++ {
		field := tasksConfigType.Field(i)
		yamlTag := field.Tag.Get("yaml")

		if yamlTag == name {
			// Found the field with matching yaml tag
			configType := field.Type

			// Create zero-value instance of the config type
			configInstance := reflect.New(configType).Interface()

			// Render to YAML with helptext comments
			yamlBytes, err := utils.RenderWorkflowConfig(configInstance)
			if err == nil {
				metadata.ConfigYAML = string(yamlBytes)
			} else {
				log.Warn(fmt.Sprintf("Failed to render config YAML for task %s: %v", name, err))
				metadata.ConfigYAML = fmt.Sprintf("# Error rendering config: %v", err)
			}
			break
		}
	}

	// Find result type by matching yaml tag in WorkflowResults
	workflowResultsType := reflect.TypeOf(tasks.WorkflowResults{})

	for i := 0; i < workflowResultsType.NumField(); i++ {
		field := workflowResultsType.Field(i)
		yamlTag := field.Tag.Get("yaml")

		if yamlTag == name {
			// Found the field with matching yaml tag
			fieldType := field.Type

			// Handle pointer types
			if fieldType.Kind() == reflect.Ptr {
				fieldType = fieldType.Elem()
			}

			// Create zero-value instance of the result type
			resultInstance := reflect.New(fieldType).Interface()

			// Render to YAML with helptext comments
			yamlBytes, err := utils.RenderWorkflowConfig(resultInstance)
			if err == nil {
				metadata.ResultsYAML = string(yamlBytes)
			} else {
				log.Warn(fmt.Sprintf("Failed to render results YAML for task %s: %v", name, err))
				metadata.ResultsYAML = fmt.Sprintf("# Error rendering results: %v", err)
			}
			break
		}
	}

	if metadata.ResultsYAML == "" {
		metadata.ResultsYAML = "# No result type found for this task\n"
	}

	if metadata.ConfigYAML == "" {
		return nil, fmt.Errorf("task not found: %s", name)
	}

	// Load documentation HTML from embedded filesystem
	// Path format: build/docs/Tasks/{taskname}/index.html
	if !includeDocs {
		return &metadata, nil
	}
	docsPath := fmt.Sprintf("build/docs/Tasks/%s/index.html", name)
	docsFile, err := docsContent.Open(docsPath)
	if err == nil {
		defer docsFile.Close()
		docsBytes, readErr := readDiscoveryDocument(docsFile)
		if readErr == nil {
			metadata.DocsHTML = string(docsBytes)
		} else {
			return nil, fmt.Errorf("cannot read task documentation: %w", readErr)
		}
	} else {
		log.Warn(fmt.Sprintf("No documentation HTML found for task %s at %s", name, docsPath))
	}

	return &metadata, nil
}

// MCP Tool Input/Output Types

// ListTasksInput is the input schema for the list_tasks tool
type ListTasksInput struct {
	NameFilter string `json:"name_filter,omitempty" jsonschema:"Filter tasks by name pattern"`
	Tag        string `json:"tag,omitempty" jsonschema:"Filter tasks by tag (future feature)"`
}

// ListTasksOutput is the output schema for the list_tasks tool
type ListTasksOutput struct {
	Tasks []TaskMetadata `json:"tasks" jsonschema:"List of available DANTE tasks"`
	Count int            `json:"count" jsonschema:"Number of tasks returned"`
}

// GetTaskDefinitionInput is the input schema for the get_task_definition tool
type GetTaskDefinitionInput struct {
	TaskName    string `json:"task_name" jsonschema:"required,Name of the DANTE task (e.g., deploy-k8s, sleep)"`
	IncludeDocs bool   `json:"include_docs,omitempty" jsonschema:"Include HTML documentation (WARNING: adds ~8k tokens to response)"`
}

// GetTaskDefinitionOutput is the output schema for the get_task_definition tool
type GetTaskDefinitionOutput struct {
	Task *TaskMetadata `json:"task" jsonschema:"Task definition with complete configuration schema"`
}

// GetClientInfoInput is the input schema for the get_client_info tool
type GetClientInfoInput struct {
	// No input parameters needed
}

// GetClientInfoOutput is the output schema for the get_client_info tool
type GetClientInfoOutput struct {
	ClientConfigYAML string `json:"client_config_yaml" jsonschema:"Sanitized client configuration as YAML with secrets redacted (replaced with ****************)"`
	Message          string `json:"message" jsonschema:"Informational message about the configuration"`
}

// GetWorkflowTemplateInput is the input schema for the get_workflow_template tool
type GetWorkflowTemplateInput struct {
	// No input parameters needed
}

// GetWorkflowTemplateOutput is the output schema for the get_workflow_template tool
type GetWorkflowTemplateOutput struct {
	WorkflowYAML string `json:"workflow_yaml" jsonschema:"Empty workflow configuration as YAML with all fields and helptext comments"`
	Message      string `json:"message" jsonschema:"Informational message about the template"`
}

// ListExamplesInput is the input schema for the list_examples tool
type ListExamplesInput struct {
	// No input parameters needed
}

// ExampleMetadata contains metadata about a Dante by Example entry
type ExampleMetadata struct {
	Name string `json:"name" jsonschema:"Example identifier (used with get_example)"`
}

// ListExamplesOutput is the output schema for the list_examples tool
type ListExamplesOutput struct {
	Examples []ExampleMetadata `json:"examples" jsonschema:"List of available Dante by Example configurations"`
	Count    int               `json:"count" jsonschema:"Number of examples returned"`
}

// GetExampleInput is the input schema for the get_example tool
type GetExampleInput struct {
	ExampleName string `json:"example_name" jsonschema:"required,Name of the example (e.g., validate-nvcf-cluster, deploy-to-aks). Use list_examples to see available names."`
}

// GetExampleOutput is the output schema for the get_example tool
type GetExampleOutput struct {
	Example ExampleDetail `json:"example" jsonschema:"Full example documentation"`
}

// ExampleDetail contains the full documentation for a Dante by Example entry
type ExampleDetail struct {
	Name     string `json:"name" jsonschema:"Example identifier"`
	DocsHTML string `json:"docs_html" jsonschema:"Full HTML documentation including dante.yaml configuration, prerequisites, and usage instructions"`
}

// listExamples scans the embedded docs FS for "Dante by Example" entries
func listExamples(docsContent embed.FS) ([]ExampleMetadata, error) {
	examplesDir := "build/docs/Dante by Example"
	entries, err := docsContent.ReadDir(examplesDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read examples directory: %w", err)
	}

	var examples []ExampleMetadata
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		// Verify it has an index.html
		htmlPath := fmt.Sprintf("%s/%s/index.html", examplesDir, entry.Name())
		if _, err := docsContent.Open(htmlPath); err != nil {
			continue
		}
		examples = append(examples, ExampleMetadata{
			Name: entry.Name(),
		})
	}

	return examples, nil
}

// getExample returns the full documentation for a specific "Dante by Example" entry
func getExample(name string, docsContent embed.FS) (*ExampleDetail, error) {
	if err := validateEmbeddedDocumentName(name); err != nil {
		return nil, err
	}

	htmlPath := fmt.Sprintf("build/docs/Dante by Example/%s/index.html", name)
	docsFile, err := docsContent.Open(htmlPath)
	if err != nil {
		return nil, fmt.Errorf("example not found: %s (use list_examples to see available examples)", name)
	}
	defer docsFile.Close()

	docsBytes, err := readDiscoveryDocument(docsFile)
	if err != nil {
		return nil, fmt.Errorf("failed to read example docs: %w", err)
	}

	return &ExampleDetail{
		Name:     name,
		DocsHTML: string(docsBytes),
	}, nil
}

// getWorkflowTemplate returns a rendered empty workflow configuration with example workflow
func getWorkflowTemplate() (string, error) {
	// Create a workflow config with example workflow
	exampleConfig := tasks.WorkflowConfig{
		Workflows: tasks.WorkflowMap{
			"example-workflow": {
				{Name: "sleep"},
				// Add more tasks here as needed
			},
		},
	}

	// Use the same rendering function that dante render uses
	yamlBytes, err := utils.RenderWorkflowConfig(exampleConfig)
	if err != nil {
		return "", fmt.Errorf("failed to render workflow config: %w", err)
	}

	return string(yamlBytes), nil
}

// sanitizeClientConfig uses reflection to convert ClientConfig to YAML,
// replacing any field with secret:"true" tag with "****************"
func sanitizeClientConfig(config *tasks.ClientConfig) (string, error) {
	if config == nil {
		return "", fmt.Errorf("config is nil")
	}

	// Create a sanitized copy using reflection
	sanitized := sanitizeValue(reflect.ValueOf(*config))

	// Marshal to YAML
	yamlBytes, err := utils.RenderWorkflowConfig(sanitized.Interface())
	if err != nil {
		return "", fmt.Errorf("failed to render YAML: %w", err)
	}

	return string(yamlBytes), nil
}

// sanitizeValue recursively sanitizes a reflect.Value by replacing secret fields
func sanitizeValue(v reflect.Value) reflect.Value {
	if !v.IsValid() {
		return v
	}
	return reflect.ValueOf(secrets.Copy(v.Interface()))
}
