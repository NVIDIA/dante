// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package tasks defines the core types and interfaces for Dante's task system.
// It includes workflow configuration, task execution control, and result types.
package tasks

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	aws "github.com/nvidia/dante/src/dante/pkg/aws/types"
	azure "github.com/nvidia/dante/src/dante/pkg/azure/types"
	kubectl "github.com/nvidia/dante/src/dante/pkg/kubectl/types"
	ngc "github.com/nvidia/dante/src/dante/pkg/ngc/types"
	nvcf "github.com/nvidia/dante/src/dante/pkg/nvcf/types"
	ssh "github.com/nvidia/dante/src/dante/pkg/ssh/types"
	tofu "github.com/nvidia/dante/src/dante/pkg/tofu/types"
	"gopkg.in/yaml.v3"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"
)

type RunWhen string

const (
	RunWhenHealthy   = "healthy"
	RunWhenUnhealthy = "unhealthy"
	RunWhenAlways    = "always"
	RunWhenNever     = "never"

	// Time format constants - centralized for consistent datetime formatting across Dante

	// ReportDirTimeFormat is the timestamp format used for report directory names
	// Uses underscores and hyphens instead of spaces and colons for filesystem compatibility
	// Format: 2006-01-02_15-04-05
	ReportDirTimeFormat = "2006-01-02_15-04-05"

	// LogTimeFormat is the timestamp format for human-readable logs and output
	// Format: 2006-01-02 15:04:05 (same as time.DateTime)
	LogTimeFormat = time.DateTime

	// PreciseTimeFormat is the timestamp format for high-precision logging
	// Format: 2006-01-02T15:04:05.999999999Z07:00 (same as time.RFC3339Nano)
	PreciseTimeFormat = time.RFC3339Nano

	// StandardTimeFormat is the timestamp format for standard timestamps
	// Format: 2006-01-02T15:04:05Z07:00 (same as time.RFC3339)
	StandardTimeFormat = time.RFC3339
)

type TaskControlConfig struct {
	MaxRetries    int           `yaml:"max_retries" default:"1"`
	MinSuccesses  int           `yaml:"min_successes" default:"1"`
	RetryDelay    time.Duration `yaml:"retry_duration" default:"1s"`
	Skip          bool          `yaml:"skip" default:"false"`
	NumExecutions int           `yaml:"num_executions" default:"0"`
	RunWhen       RunWhen       `yaml:"run_when" default:"healthy"`
}

type TaskInvocation struct {
	Name   string         `yaml:"name" helptext:"The name of the task to invoke."`
	Config map[string]any `yaml:"config" helptext:"Optional task config overrides applied only to this workflow invocation."`
}

func (t *TaskInvocation) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		t.Name = strings.TrimSpace(value.Value)
		if t.Name == "" {
			return fmt.Errorf("workflow task name cannot be empty")
		}
		return nil
	case yaml.MappingNode:
		type taskInvocation TaskInvocation
		var decoded taskInvocation
		if err := value.Decode(&decoded); err != nil {
			return err
		}
		decoded.Name = strings.TrimSpace(decoded.Name)
		if decoded.Name == "" {
			return fmt.Errorf("workflow task invocation is missing name")
		}
		*t = TaskInvocation(decoded)
		return nil
	default:
		return fmt.Errorf("workflow task invocation must be a task name string or a mapping with name")
	}
}

type WorkflowMap map[string][]TaskInvocation

func (w *WorkflowMap) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode && value.Tag == "!!null" {
		*w = nil
		return nil
	}
	if value.Kind != yaml.MappingNode {
		return fmt.Errorf("workflows must be a mapping")
	}

	out := make(WorkflowMap, len(value.Content)/2)
	for i := 0; i < len(value.Content); i += 2 {
		nameNode := value.Content[i]
		stepsNode := value.Content[i+1]
		workflowName := strings.TrimSpace(nameNode.Value)
		if workflowName == "" {
			return fmt.Errorf("workflow name cannot be empty")
		}
		steps, err := decodeWorkflowSteps(stepsNode)
		if err != nil {
			return fmt.Errorf("workflow %q: %w", workflowName, err)
		}
		out[workflowName] = steps
	}
	*w = out
	return nil
}

func decodeWorkflowSteps(value *yaml.Node) ([]TaskInvocation, error) {
	switch value.Kind {
	case yaml.SequenceNode:
		steps := make([]TaskInvocation, 0, len(value.Content))
		for _, item := range value.Content {
			var step TaskInvocation
			if err := item.Decode(&step); err != nil {
				return nil, err
			}
			steps = append(steps, step)
		}
		return steps, nil
	case yaml.ScalarNode:
		if value.Tag == "!!null" || strings.TrimSpace(value.Value) == "" {
			return nil, fmt.Errorf("workflow must include at least one task")
		}
		parts := strings.Split(value.Value, ",")
		steps := make([]TaskInvocation, 0, len(parts))
		for _, part := range parts {
			name := strings.TrimSpace(part)
			if name == "" {
				continue
			}
			steps = append(steps, TaskInvocation{Name: name})
		}
		if len(steps) == 0 {
			return nil, fmt.Errorf("workflow must include at least one task")
		}
		return steps, nil
	case yaml.MappingNode:
		var step TaskInvocation
		if err := value.Decode(&step); err != nil {
			return nil, err
		}
		return []TaskInvocation{step}, nil
	default:
		return nil, fmt.Errorf("workflow steps must be a comma-separated string, a list of task names, or a list of {name: task} mappings")
	}
}

type WorkflowConfig struct {
	WorkflowName string `yaml:"-" helptext:"The name of the workflow that was executed. Needs to be set by the cli invocation of dante, cannot be set in the workflow file."`
	RunTimestamp string `yaml:"-" helptext:"Timestamp of when this workflow run started, used for report directory paths"`
	ReportDir    string `yaml:"-" helptext:"Resolved root report directory for this workflow run."`
	Resume       bool   `yaml:"-" envconfig:"-" helptext:"If true, reuse the latest report directory and resume from its workflow cursor."`
	ResumeFrom   string `yaml:"-" envconfig:"-" helptext:"Optional task selector to resume from, using name or name#occurrence syntax."`
	ResumeReport string `yaml:"-" envconfig:"-" helptext:"Optional exact report ID to resume instead of selecting the latest compatible incomplete run."`

	Global    GlobalConfig      `yaml:"global"`
	Tasks     TasksConfig       `yaml:"tasks"`
	Workflows WorkflowMap       `yaml:"workflows" default:""`
	Metadata  map[string]string `yaml:"metadata" default:"" helptext:"Metadata values merged from external sources (for example, merge subcommands)."`

	// TaskControlConfig describes
	// how the workflow engine should run this task
	// The 'strings' used to access this are the yaml keys of the task, NOT
	// the task names.
	// The WorkflowEngine that loads the TaskControlConfig for a given task will have to
	// be cute about this, sadly.
	TasksControlConfig map[string]TaskControlConfig `yaml:"-"`

	// Deprecated.
	// Supersceded by 'Workflows' list above.
	// This is still used if `dante execute` is run with an empty workflow.
	Workflow []string `yaml:"workflow" helptext:"Deprecated. Was originally used to pass in a custom task list to dante execute. 'workflows' is now the preferred method."`

	// Client-specific configs
	// Very frequently set by users
	// So these appear at the top-level of the workflow config type
	Tofu tofu.Config    `yaml:"tofu"`
	AWS  aws.Config     `yaml:"aws"`
	AKS  azure.Config   `yaml:"aks"`
	NGC  ngc.Config     `yaml:"ngc"`
	NVCF nvcf.Config    `yaml:"nvcf"`
	SSH  ssh.Config     `yaml:"ssh"`
	K8s  kubectl.Config `yaml:"k8s"`
}

type ClientConfig struct {
	Tofu tofu.Config
	AWS  aws.Config
	AKS  azure.Config
	NGC  ngc.Config
	NVCF nvcf.Config
	SSH  ssh.Config
	K8s  kubectl.Config
}

type VisualizerMCPConfig struct {
	Enabled *bool `yaml:"enabled" default:"false" helptext:"Explicitly enable read-only MCP discovery at /api/mcp; disabled by default"`
}

type VisualizerHTTPProxyConfig struct {
	Enabled    *bool  `yaml:"enabled" default:"false" helptext:"If true, serve this endpoint through the Visualizer reverse proxy"`
	Path       string `yaml:"path" helptext:"Browser-facing Visualizer path used for the endpoint proxy"`
	LocalHost  string `yaml:"local_host" default:"127.0.0.1" helptext:"DANTE-private host where the endpoint SSH forward listens"`
	LocalPort  int    `yaml:"local_port" helptext:"DANTE-private port where the endpoint SSH forward listens"`
	RemotePort int    `yaml:"remote_port,omitempty" helptext:"Optional managed-host loopback port used as the SSH-forward target; defaults to local_port"`
}

type StreamerConfig struct {
	Enabled      *bool  `yaml:"enabled" default:"true"`
	Host         string `yaml:"host" default:"127.0.0.1"`
	Port         int    `yaml:"port" default:"8080"`
	ShowControls bool   `yaml:"show_controls"`

	MediaServerOverride     string `yaml:"media_server_override" helptext:"If passed, overrides the ICE Candidate passed from the streaming peer"`
	MediaPortOverride       uint16 `yaml:"media_port_override" helptext:"If passed alongside MediaServerOverride, overrides the ICE Candidate passed from the streaming peer"`
	SignalingServerOverride string `yaml:"signaling_server_override" helptext:"If passed, connects all local streaming to this address"`
	SignalingPortOverride   uint16 `yaml:"signaling_port_override" helptext:"If passed connect all local streaming to this port"`
	MaxReconnectsOverride   int    `yaml:"max_reconnects_override" helptext:"If non-0, overrides the MaxREtries passed by the connecting task."`

	Width  int `yaml:"width" default:"1920" helptext:"Streaming resolution width"`
	Height int `yaml:"height" default:"1080" helptext:"Streaming resolution height"`

	ForceWSS bool `yaml:"force_wss" default:"false" helptext:"If true, forces the web client to use WSS (secure WebSocket) for the signaling connection"`
}

type ProxyConfig struct {
	Enabled               *bool       `yaml:"enabled" default:"true"`
	Host                  string      `yaml:"host" default:"127.0.0.1" helptext:"Host interface used by the Dante proxy listener"`
	Port                  int         `yaml:"port" default:"8844" helptext:"Port used by the Dante proxy listener"`
	Mode                  string      `yaml:"mode" default:"nvcf" helptext:"Proxy mode. Valid values are 'nvcf' and 'broker'"`
	EnableSelfSignedCerts *bool       `yaml:"enable_self_signed_certs" default:"false" helptext:"If true, generate a self-signed TLS certificate and serve the proxy over HTTPS"`
	ExposeTracyPorts      bool        `yaml:"expose_tracy_ports" default:"false" helptext:"When true, starts a local TCP listener per session that forwards traffic to the NVCF function via the /tcp route for Tracy profiling captures"`
	Broker                BrokerProxy `yaml:"broker" helptext:"Broker mode configuration for user-to-signaling routing"`
}

type BrokerProxy struct {
	CookieName              string            `yaml:"cookie_name" default:"dante-broker" helptext:"Cookie name used to read the broker user id"`
	UserSignalingAddressMap map[string]string `yaml:"user_signaling_address_map" default:"" helptext:"Mapping from broker user id to signaling address (host:port or URL). Supports ws://, wss://, http://, and https:// prefixes. Defaults to ws/http when scheme is omitted."`
}

type LogConfig struct {
	// Accepts debug, info, notice, warn, error
	// Moving from most verbose to least verbose.
	Level string `yaml:"level" default:"debug"`
	// Three tasks: true, false, and null.
	// If no value is provided, attempt to auto-detect logging strategy
	Structured *bool `yaml:"structured" default:"false"`
	// StreamCaptureMaxBytes caps the stdout/stderr bytes retained in log.json
	// per task attempt. Command output still reaches the terminal and returned
	// buffers; only report capture is truncated to protect shared workflows from
	// unbounded logs.
	StreamCaptureMaxBytes int `yaml:"stream_capture_max_bytes" default:"1048576" helptext:"Maximum stdout/stderr bytes retained in log.json per task attempt"`
}

type TelemetryConfig struct {
	Labels map[string]string `yaml:"labels" helptext:"Custom labels added to all metrics (key-value pairs only)"`
}

type Task interface {
	// It is each tasks responsibility to perform the actions they need to make
	// Then update the field with their results for later tasks.
	// If a task has been skipped, its result can be null.
	Run(results WorkflowResults) (WorkflowResults, error)
	// GetName() must return the yaml key listed in the task config
	// Still looking for a way to automate these definitions.
	// For now, we have tests for this.
	GetName() string
}

// AttributeProvider is an optional interface that tasks can implement
// to provide global telemetry attributes after successful execution.
type AttributeProvider interface {
	GetAttributes(results WorkflowResults) map[string]string
}

func (c WorkflowConfig) Clients() ClientConfig {
	return ClientConfig{
		Tofu: c.Tofu,
		AWS:  c.AWS,
		AKS:  c.AKS,
		NGC:  c.NGC,
		NVCF: c.NVCF,
		SSH:  c.SSH,
		K8s:  c.K8s,
	}
}

// ImageRegistryDefaults supplies the workflow's NGC credential at runtime.
// The credential is excluded from the image selection's YAML and JSON forms.

// ChartRegistryDefaults supplies the workflow key without serializing it into
// the chart catalog, task results or generated configuration.

// GetStringsToMask returns all string values tagged with secret:"true".
func (c WorkflowConfig) GetStringsToMask() []string {
	values := make([]string, 0)
	seen := make(map[string]struct{})

	var walk func(v reflect.Value, t reflect.Type)
	walk = func(v reflect.Value, t reflect.Type) {
		if !v.IsValid() {
			return
		}

		switch v.Kind() {
		case reflect.Pointer:
			if v.IsNil() {
				return
			}
			walk(v.Elem(), v.Elem().Type())
		case reflect.Interface:
			if v.IsNil() {
				return
			}
			walk(v.Elem(), v.Elem().Type())
		case reflect.Struct:
			for i := range t.NumField() {
				fieldType := t.Field(i)
				fieldValue := v.Field(i)

				if !fieldValue.CanInterface() {
					continue
				}

				if fieldType.Tag.Get("secret") == "true" && fieldValue.Kind() == reflect.String {
					s := fieldValue.String()
					if s != "" {
						if _, ok := seen[s]; !ok {
							seen[s] = struct{}{}
							values = append(values, s)
						}
					}
					continue
				}

				walk(fieldValue, fieldValue.Type())
			}
		case reflect.Slice, reflect.Array:
			for i := range v.Len() {
				walk(v.Index(i), v.Index(i).Type())
			}
		case reflect.Map:
			iter := v.MapRange()
			for iter.Next() {
				val := iter.Value()
				walk(val, val.Type())
			}
		}
	}

	root := reflect.ValueOf(c)
	walk(root, root.Type())
	return values
}

// generateRandomSuffix returns 16 cryptographically random lowercase ASCII letters/digits.
func generateRandomSuffix() (string, error) {
	const charset = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 16)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(charset))))
		if err != nil {
			return "", fmt.Errorf("generate report suffix: %w", err)
		}
		b[i] = charset[n.Int64()]
	}
	return string(b), nil
}

func validReportSuffix(suffix string) bool {
	if len(suffix) != 16 {
		return false
	}
	for _, char := range suffix {
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') {
			return false
		}
	}
	return true
}

// ResolveReportPaths resolves any paths with report="true" tag relative to reports/<timestamp>
func (c WorkflowConfig) ResolveReportPaths(timestamp time.Time) (WorkflowConfig, error) {
	if c.Global.WorkspaceDir == "" {
		return c, fmt.Errorf("WorkspaceDir must be set before resolving report paths")
	}

	reportDir := ""
	reportDirName := ""
	if c.Resume {
		var err error
		if strings.TrimSpace(c.ResumeReport) != "" {
			reportDir, err = exactResumeReportDir(c.Global.WorkspaceDir, c.ResumeReport)
		} else {
			reportDir, err = latestResumeReportDir(c.Global.WorkspaceDir, c.WorkflowName)
		}
		if err != nil {
			return c, err
		}
		reportDirName = filepath.Base(reportDir)
	} else {
		timestampStr := timestamp.Format(ReportDirTimeFormat)
		suffix := strings.TrimSpace(c.Global.Reporter.Suffix)
		if suffix == "" {
			var err error
			suffix, err = generateRandomSuffix()
			if err != nil {
				return c, err
			}
		} else if !validReportSuffix(suffix) {
			return c, fmt.Errorf("report suffix must be exactly 16 lowercase ASCII letters or digits")
		}
		reportDirName = timestampStr + "-" + suffix

		// Create the report directory
		reportDir = filepath.Join(c.Global.WorkspaceDir, "reports", reportDirName)
		if err := os.MkdirAll(reportDir, 0755); err != nil {
			return c, fmt.Errorf("failed to create report directory: %w", err)
		}
	}
	c.RunTimestamp = reportDirName
	c.ReportDir = reportDir

	// Get the reflect.Value of the config struct
	v := reflect.ValueOf(&c).Elem()

	// Helper function to recursively process struct fields
	var processStruct func(v reflect.Value) error
	processStruct = func(v reflect.Value) error {
		switch v.Kind() {
		case reflect.Slice:
			// Handle slice types by processing each element
			for i := range v.Len() {
				if err := processStruct(v.Index(i)); err != nil {
					return err
				}
			}
			return nil
		case reflect.Struct:
			// Process struct fields
			t := v.Type()
			for i := range t.NumField() {
				field := t.Field(i)
				fieldValue := v.Field(i)

				// Check if field has report="true" tag
				if reportTag := field.Tag.Get("report"); reportTag == "true" {
					if fieldValue.Kind() == reflect.String && fieldValue.String() != "" {
						currentPath := fieldValue.String()

						// Only resolve if the path doesn't already start with the report directory
						if !filepath.IsAbs(currentPath) && !strings.HasPrefix(currentPath, reportDir) {
							resolvedPath := filepath.Join(reportDir, currentPath)
							fieldValue.SetString(resolvedPath)
						}
					}
				}

				// Recursively process nested structs
				if err := processStruct(fieldValue); err != nil {
					return err
				}
			}
		}
		return nil
	}

	// Process the entire config struct
	if err := processStruct(v); err != nil {
		return c, fmt.Errorf("failed to resolve report paths: %w", err)
	}

	return c, nil
}

type resumeCursorIdentity struct {
	Workflow string `json:"workflow"`
	Status   string `json:"status"`
}

func exactResumeReportDir(workspaceDir, reportID string) (string, error) {
	reportID = strings.TrimSpace(reportID)
	if reportID == "" || reportID == "." || filepath.IsAbs(reportID) || filepath.Base(reportID) != reportID {
		return "", fmt.Errorf("resume report must be a report ID, not a path: %q", reportID)
	}
	reportsRoot := filepath.Join(workspaceDir, "reports")
	reportDir := filepath.Join(reportsRoot, reportID)
	info, err := os.Stat(reportDir)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("resume report does not exist: %s", reportDir)
		}
		return "", fmt.Errorf("failed to inspect resume report %s: %w", reportDir, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("resume report is not a directory: %s", reportDir)
	}
	resolvedRoot, err := filepath.EvalSymlinks(reportsRoot)
	if err != nil {
		return "", fmt.Errorf("failed to resolve reports directory %s: %w", reportsRoot, err)
	}
	resolvedReport, err := filepath.EvalSymlinks(reportDir)
	if err != nil {
		return "", fmt.Errorf("failed to resolve resume report %s: %w", reportDir, err)
	}
	rel, err := filepath.Rel(resolvedRoot, resolvedReport)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("resume report is outside the current workspace: %s", reportDir)
	}
	return reportDir, nil
}

func latestResumeReportDir(workspaceDir, workflow string) (string, error) {
	reportsRoot := filepath.Join(workspaceDir, "reports")
	entries, err := os.ReadDir(reportsRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("resume requested but reports directory does not exist: %s", reportsRoot)
		}
		return "", fmt.Errorf("failed to read reports directory for resume: %w", err)
	}
	latest := ""
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		cursorRaw, readErr := os.ReadFile(filepath.Join(reportsRoot, name, "workflow-cursor.json"))
		if readErr != nil {
			continue
		}
		var cursor resumeCursorIdentity
		if json.Unmarshal(cursorRaw, &cursor) != nil || cursor.Workflow != workflow || cursor.Status == "completed" {
			continue
		}
		if latest == "" || name > latest {
			latest = name
		}
	}
	if latest == "" {
		return "", fmt.Errorf("resume requested but no failed or incomplete report for workflow %q exists under %s", workflow, reportsRoot)
	}
	return filepath.Join(reportsRoot, latest), nil
}

// VisualizerSSHConnectionProfile binds access and routing to an operator-owned
// credential. Only its ID, label, guest account and route type reach the UI.
