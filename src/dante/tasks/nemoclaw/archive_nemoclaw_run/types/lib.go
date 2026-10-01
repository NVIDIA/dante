// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package archive_nemoclaw_run

// Result records the local archive bundle created for a NemoClaw backend run.
type Result struct {
	Hostname               string   `yaml:"hostname"`
	User                   string   `yaml:"user"`
	RunID                  string   `yaml:"run_id"`
	BundleDir              string   `yaml:"bundle_dir"`
	Manifest               string   `yaml:"manifest"`
	Timeline               string   `yaml:"timeline"`
	RemoteArchiveExtracted bool     `yaml:"remote_archive_extracted"`
	RemoteArchiveBytes     int      `yaml:"remote_archive_bytes"`
	Warnings               []string `yaml:"warnings"`
}

// Config controls creation of a self-contained local evidence bundle for a
// NemoClaw backend run. The task is intentionally archival: it captures raw
// logs, metrics, host snapshots, and benchmark artifacts for deterministic analysis.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip this task"`

	Hostname string `yaml:"hostname" helptext:"Hostname or IP address of the NemoClaw host to archive"`
	User     string `yaml:"user" helptext:"SSH username used to connect to the NemoClaw host"`

	OutputDir string `yaml:"output_dir" report:"true" helptext:"Local bundle output directory. When omitted, the task writes to the parent of the active engine report directory"`
	StateDir  string `yaml:"state_dir" default:"~/.dante/nemoclaw" helptext:"Remote NemoClaw state directory containing task metrics and diagnostic artifacts"`

	RunID            string `yaml:"run_id" helptext:"Optional stable run identifier written to manifest.json. Defaults to the report directory name"`
	Backend          string `yaml:"backend" helptext:"Optional backend label for manifest.json, for example ollama, vllm, or nim. When empty, Dante infers it from prior task results"`
	Agent            string `yaml:"agent" helptext:"Optional agent label for manifest.json, for example openclaw or nemohermes. When empty, Dante infers it from prior task results"`
	Model            string `yaml:"model" helptext:"Optional model label for manifest.json. When empty, Dante infers it from prior runtime or agent task results where possible"`
	BenchmarkProfile string `yaml:"benchmark_profile" helptext:"Optional AIPerf profile label, for example smoke, short-comparison, or throughput-sweep"`
	VMReuseID        string `yaml:"vm_reuse_id" helptext:"Optional identifier linking several backend runs that reused the same VM"`

	AIPerfArtifactDir string `yaml:"aiperf_artifact_dir" default:"~/.dante/nemoclaw/aiperf/artifacts" helptext:"Remote directory containing raw AIPerf per-cell artifacts"`

	ContainerNames []string `yaml:"container_names" helptext:"Additional Docker container names whose logs and inspect output should be archived. Runtime task results are included automatically"`

	IncludeRemoteArtifacts *bool `yaml:"include_remote_artifacts" default:"true" helptext:"If true, connect over SSH and archive remote NemoClaw metrics, AIPerf artifacts, Docker state, and host snapshots"`
	IncludeAIPerfArtifacts *bool `yaml:"include_aiperf_artifacts" default:"true" helptext:"If true, include raw AIPerf artifact files from aiperf_artifact_dir when remote artifact collection is enabled"`
	IncludeDockerLogs      *bool `yaml:"include_docker_logs" default:"true" helptext:"If true, capture Docker inspect output and logs for known runtime containers"`
	RedactSecrets          *bool `yaml:"redact_secrets" default:"true" helptext:"If true, redact configured secrets and common token/password/API-key fields from text artifacts before publishing the bundle"`

	MaxRemoteArchiveBytes int `yaml:"max_remote_archive_bytes" default:"209715200" helptext:"Maximum decoded remote archive size in bytes. Set to 0 to disable the limit"`
	MaxAIPerfArtifactMB   int `yaml:"max_aiperf_artifact_mb" default:"512" helptext:"Maximum remote AIPerf artifact directory size to include. Larger directories are skipped and noted in telemetry/archive-warnings.txt"`
}
