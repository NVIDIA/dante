# Struct Tags Reference

Dante uses struct tags extensively throughout its configuration types to control serialization, validation, documentation, and runtime behavior. This reference documents all the struct tags used in the codebase and their purposes.

## Overview

Struct tags in Dante provide metadata about configuration fields that enable:
- YAML/JSON serialization
- Default value assignment
- Path resolution and manipulation
- Report file management
- Auto-generated documentation
- Environment variable mapping

## Tag Reference

### `yaml:"<name>"`

**Purpose:** Specifies the YAML field name for serialization and deserialization.

**Usage:**
```go
type Config struct {
    ClusterName string `yaml:"cluster_name"`
    GPUNodes    int    `yaml:"gpu_nodes"`
}
```

**Notes:**
- If omitted, the Go field name is used as-is
- Use `yaml:"-"` to exclude a field from YAML serialization
- Can include `omitempty` option: `yaml:"field_name,omitempty"` to omit zero values

**Examples in codebase:**
```go
// Basic usage
ClusterName string `yaml:"cluster_name"`

// With omitempty
Password string `yaml:"password,omitempty"`

// Excluded from YAML
InternalField string `yaml:"-"`
```

---

### `default:"<value>"`

**Purpose:** Specifies the default value for a field if not provided in configuration.

**Usage:**
```go
type Config struct {
    Version  string `yaml:"version" default:"1.9.1"`
    Enabled  bool   `yaml:"enabled" default:"false"`
    GPUNodes int    `yaml:"gpu_nodes" default:"1"`
}
```

**Notes:**
- Default values are applied via the `github.com/creasty/defaults` library
- Supports strings, booleans, integers, and other basic types
- For complex types like slices, use string representation: `default:"[]"`
- For time.Duration fields, use duration notation: `default:"5m"`

**Examples in codebase:**
```go
// String default
Version string `yaml:"version" default:"1.9.1"`

// Boolean default
Skip bool `yaml:"skip" default:"false"`

// Integer default
GPUNodes int `yaml:"gpu_nodes" default:"1"`

// Duration default
CaptureDelay time.Duration `yaml:"capture_delay" default:"5m"`

// Slice default
Views []TestView `yaml:"views" default:"[]"`

// URL default
USDUrl string `yaml:"usd_url" default:"https://omniverse-content-production.s3.us-west-2.amazonaws.com/..."`
```

---

### `helptext:"<description>"`

**Purpose:** Provides human-readable documentation for a configuration field.

**Usage:**
```go
type Config struct {
    ClusterName string `yaml:"cluster_name" helptext:"Name of the cluster"`
    GPUNodes    int    `yaml:"gpu_nodes" helptext:"Number of GPU nodes"`
}
```

**Notes:**
- This is the **primary documentation mechanism** for struct fields in Dante
- Per Dante coding standards, prefer `helptext` over inline comments above fields
- Used by documentation generators and CLI help systems
- Should be a clear, concise description of the field's purpose
- Type-level comments (describing entire structs) should still use Go comments

**Best Practices:**
```go
// GOOD: Using helptext tag
type Config struct {
    WorkDir string `yaml:"work_dir" path:"true" helptext:"A scratch directory where all generated yaml files will land."`
}

// BAD: Using inline comments
type Config struct {
    // A scratch directory where all generated yaml files will land.
    WorkDir string `yaml:"work_dir" path:"true"`
}
```

**Examples in codebase:**
```go
ClusterName string `yaml:"cluster_name" helptext:"Name of the cluster"`

GPUNodes int `yaml:"gpu_nodes" default:"1" helptext:"Number of GPU nodes"`

CaptureFrame bool `yaml:"capture_frame" helptext:"Set to true to enable capturing a frame from the kit stream via the web viewer"`

MediaServerOverride string `yaml:"media_server_override" helptext:"If passed, overrides the ICE Candidate passed from the kit app"`
```

---

### `path:"true"`

**Purpose:** Marks a field as containing a filesystem path that should be resolved relative to the workspace directory.

**Usage:**
```go
type Config struct {
    WorkDir              string `yaml:"work_dir" path:"true" default:"kas"`
    OutputKubeConfigPath string `yaml:"output_kubeconfig" path:"true" default:"kubeconfig.yaml"`
}
```

**Notes:**
- Paths marked with `path:"true"` are automatically resolved to absolute paths at runtime
- Resolution is relative to the workspace directory specified in the workflow config
- Particularly useful for output files and working directories
- Works in conjunction with the `ResolveReportPaths` function

**Examples in codebase:**
```go
WorkDir string `yaml:"work_dir" default:"kas" path:"true" helptext:"A scratch directory where all generated yaml files will land."`

OutputKubeConfigPath string `yaml:"output_kubeconfig" default:"kubeconfig.yaml" path:"true" helptext:"Path to save the kubeconfig file"`

OutputDirectory string `yaml:"output_directory,omitempty" path:"true" default:"kube_logs" helptext:"Path to save logs to disk"`

ExecutionFile string `yaml:"-" envconfig:"-" default:"dante-actions.jsonl" path:"true"`
```

---

### `report:"true"`

**Purpose:** Marks a field as a report-related path that should be resolved relative to the timestamped reports directory (`reports/<timestamp>/`).

**Usage:**
```go
type Config struct {
    OutputDir  string `yaml:"output_dir" report:"true" default:"frames/"`
    DebugDir   string `yaml:"debug_dir" report:"true" default:"ovonsm/debug"`
    KitLogFile string `yaml:"kit_log_file" report:"true" default:""`
}
```

**Notes:**
- Paths marked with `report:"true"` are resolved relative to `<workspace>/reports/<timestamp>/`
- The timestamp is automatically generated at workflow execution time
- Used for task outputs that should be organized by execution time
- Processed by the `ResolveReportPaths` function in `tasks/types.go`
- Helps keep report artifacts organized and prevents overwriting between runs

**Examples in codebase:**
```go
OutputDir string `yaml:"output_dir" report:"true" default:"frames/" helptext:"The location to write the screenshot taken from the kit stream."`

DebugDir string `yaml:"debug_dir" report:"true" default:"ovonsm/debug" helptext:"A directory where debug images are written. Will match the golden image format above. Useful for grabbing new goldens once satisfied."`

KitLogFile string `yaml:"kit_log_file" default:"" report:"true" helptext:"If set, smuggles Kit application logs over the WebRTC data channel and writes them to this file path (relative to reports/<timestamp>/)."`

OutputFile string `yaml:"output_file" report:"true" helptext:"Output file path relative to reports/<timestamp>/"`
```

---

### `json:"<name>"`

**Purpose:** Specifies the JSON field name for JSON serialization and deserialization.

**Usage:**
```go
type CustomEvent struct {
    EventType string `json:"event_type"`
    Payload   any    `json:"payload"`
}
```

**Notes:**
- Similar to `yaml:` tag but for JSON encoding/decoding
- Use `json:",omitempty"` to omit zero values
- Use `json:"-"` to exclude a field from JSON serialization
- Primarily used in internal types and API responses

---

### `envconfig:"<name>"`

**Purpose:** Controls environment variable mapping for configuration fields.

**Usage:**
```go
type GlobalConfig struct {
    ExecutionFile string `yaml:"-" envconfig:"-" default:"dante-actions.jsonl" path:"true"`
    WorkspaceDir  string `yaml:"-" envconfig:"-" helptext:"The workspace directory path, set internally for report path resolution"`
}
```

**Notes:**
- Use `envconfig:"-"` to exclude a field from environment variable configuration
- Primarily used for internal fields that should not be set via environment variables
- Works with Dante's environment variable processing system
- Environment variables follow the pattern `DANTE_<SECTION>_<FIELD>`

**Examples:**
```go
// Excluded from environment variable configuration
ExecutionFile string `yaml:"-" envconfig:"-" default:"dante-actions.jsonl" path:"true"`
WorkspaceDir string `yaml:"-" envconfig:"-" helptext:"The workspace directory path, set internally for report path resolution"`
```

---

## Tag Combinations

Struct tags can be combined to provide comprehensive metadata for a field. Here are common patterns:

### Output Directory Pattern
```go
WorkDir string `yaml:"work_dir" default:"kas" path:"true" helptext:"A scratch directory where all generated yaml files will land."`
```
- `yaml:"work_dir"` - YAML field name
- `default:"kas"` - Default directory name
- `path:"true"` - Resolve relative to workspace
- `helptext:"..."` - User-facing documentation

### Report File Pattern
```go
OutputDir string `yaml:"output_dir" report:"true" default:"frames/" helptext:"The location to write the screenshot taken from the kit stream."`
```
- `yaml:"output_dir"` - YAML field name
- `report:"true"` - Resolve relative to reports/<timestamp>/
- `default:"frames/"` - Default directory name
- `helptext:"..."` - User-facing documentation

### Optional Field Pattern
```go
Password string `yaml:"password,omitempty"`
```
- `yaml:"password,omitempty"` - Omit from YAML if empty

### Internal Field Pattern
```go
WorkspaceDir string `yaml:"-" envconfig:"-" helptext:"The workspace directory path, set internally for report path resolution"`
```
- `yaml:"-"` - Exclude from YAML serialization
- `envconfig:"-"` - Exclude from environment variables
- `helptext:"..."` - Documentation for developers

### Configuration Field Pattern
```go
ClusterName string `yaml:"cluster_name" default:"" helptext:"Name of the cluster"`
```
- `yaml:"cluster_name"` - YAML field name
- `default:""` - Explicitly no default (user must provide)
- `helptext:"..."` - User-facing documentation

## Code Generation

Some struct tags are used by code generation tools:

### `generate_workflow_config.go`

The script at `src/dante/scripts/generate_workflow_config.go` scans all task packages and uses struct tags to:
1. Generate `tasks/workflow.go` with `TasksConfig` and `WorkflowResults` structs
2. Register tasks in `core/tasks-registry.go`
3. Map task names (from `yaml:` tags) to task implementations

This enables automatic workflow registration when you add new tasks.

## Best Practices

1. **Always use `helptext` tags** for user-facing configuration fields
2. **Use `path:"true"`** for any field containing filesystem paths
3. **Use `report:"true"`** for output files that should be timestamped
4. **Provide `default` values** when sensible defaults exist
5. **Use `omitempty`** for optional fields to keep YAML clean
6. **Document field purpose** clearly in helptext, not just the type
7. **Keep tag order consistent**: `yaml`, `default`, `path`/`report`, `helptext`

## Related Files

- `src/dante/tasks/types.go` - Core workflow configuration types
- `src/dante/tasks/helpers.go` - Tag processing logic
- `src/dante/scripts/generate_workflow_config.go` - Code generation that uses tags
- All `src/dante/tasks/*/types/lib.go` - Task-specific configuration types

## See Also

- [Dante by Example](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/infrastructure/docs/examples/deploy-to-aks.md) - Practical configuration examples
- [Using Dante](../Using%20Dante/engine-workflow-reference.md) - High-level workflow guide
- [Tasks](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/ovonsm/docs/tasks/validate-application.md) - Individual task documentation

