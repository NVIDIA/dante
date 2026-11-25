// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

import "./metrics.css";

import { Table, Text } from "@nvidia/foundations-react-core";

import {
  DanteGaugeEntry,
  DanteStatsGeneric,
  DanteStatsReport,
} from "../../api.tsx";

type BodyProps = {
  stats: DanteStatsReport;
};

type TaskStats = {
  id: string;
  task: string;
  occurrenceKey: string;
  occurrenceIndex: number | null;
  showOccurrence: boolean;
  entries: Map<string, DanteStatsGeneric>;
};

type MetricRow = {
  label: string;
  path: string;
  formatter?: (value: string) => string;
};

const TASK_ORDER = [
  "provision-nemoclaw-vm",
  "connect-nemoclaw-vm",
  "deploy-openshell",
  "deploy-ollama",
  "deploy-vllm",
  "deploy-nim",
  "deploy-nemoclaw",
  "deploy-nemohermes",
  "validate-nemoclaw",
  "aiperf",
  "destroy-nemoclaw",
  "destroy-nemohermes",
  "destroy-openshell",
  "destroy-ollama",
  "destroy-vllm",
  "destroy-nim",
  "deprovision-nemoclaw-vm",
];

function Body(props: BodyProps) {
  const tasks = buildTaskStats(props.stats);

  if (tasks.length === 0) {
    return (
      <div className="empty-state">
        <Text kind="title/sm">No NemoClaw metrics</Text>
        <Text kind="body/regular/md" style={{ color: "var(--text-color-secondary)" }}>
          Run a NemoClaw workflow or import a stats.json file containing metrics with the nemoclaw_ prefix.
        </Text>
      </div>
    );
  }

  return (
    <div className="nemoclaw-page">
      <div className="nemoclaw-header">
        <div className="nemoclaw-header-copy">
          <Text kind="title/sm">NemoClaw Metrics</Text>
          <Text kind="body/regular/sm" className="nemoclaw-header-description">
            Provisioning, local inference provider, and OpenClaw wiring summary from stats.json.
          </Text>
        </div>
      </div>

      <div className="nemoclaw-summary-grid">
        {tasks.map((task) => (
          <TaskSummary key={task.id} task={task} />
        ))}
      </div>

      {tasks.map((task) => (
        <TaskDetails key={task.id} task={task} />
      ))}

      <RawNemoClawMetrics stats={props.stats} />
    </div>
  );
}

function TaskSummary({ task }: { task: TaskStats }) {
  const status = read(task, "status") || read(task, "dante_task_state") || "unknown";
  const benchmarkStatus = read(task, "benchmark_status");
  const effectiveStatus = benchmarkStatus === "warning" ? "warning" : status;
  const statusClass = effectiveStatus === "success" ? "success" : effectiveStatus === "failed" ? "error" : effectiveStatus === "warning" ? "warning" : "running";
  const primary =
    read(task, "inference.selected_provider") ||
    read(task, "openshell.installed_version") ||
    read(task, "container_launch.gpu_mode") ||
    read(task, "requested_capacity.instance_type") ||
    read(task, "dante_reason") ||
    "-";
  const secondary =
    read(task, "smoke_test.latency_ms", formatDuration) ||
    read(task, "readiness.duration_ms", formatDuration) ||
    read(task, "network.ssh_ready_time_ms", formatDuration) ||
    read(task, "dante_duration_ms", formatDuration) ||
    "-";

  return (
    <div className="nemoclaw-summary-card">
      <div className="nemoclaw-summary-topline">
        <span className={`nemoclaw-status-dot ${statusClass}`} />
        <span className="nemoclaw-summary-task">{taskDisplayName(task)}</span>
      </div>
      <div className="nemoclaw-summary-status">{effectiveStatus}</div>
      <div className="nemoclaw-summary-meta">
        <span>{read(task, "duration_ms", formatDuration) || "-"}</span>
        <span>{primary}</span>
        <span>{secondary}</span>
      </div>
    </div>
  );
}

function TaskDetails({ task }: { task: TaskStats }) {
  switch (task.task) {
    case "provision-nemoclaw-vm":
      return <ProvisionDetails task={task} />;
    case "deploy-openshell":
      return <OpenShellDeployDetails task={task} />;
    case "deploy-ollama":
    case "deploy-vllm":
    case "deploy-nim":
      return <ProviderDetails task={task} />;
    case "deploy-nemoclaw":
      return <DeployNemoClawDetails task={task} />;
    case "validate-nemoclaw":
      return <ValidateNemoClawDetails task={task} />;
    case "aiperf":
      return <AIPerfDetails task={task} />;
    case "destroy-openshell":
      return <OpenShellDestroyDetails task={task} />;
    case "destroy-nemoclaw":
      return <DestroyNemoClawDetails task={task} />;
    default:
      return (
        <MetricSection
          title={taskDisplayName(task)}
          task={task}
          rows={[
            { label: "Status", path: "status" },
            { label: "Dante State", path: "dante_task_state" },
            { label: "Attempt", path: "dante_attempt" },
            { label: "Duration", path: "duration_ms", formatter: formatDuration },
            { label: "Dante Duration", path: "dante_duration_ms", formatter: formatDuration },
            { label: "Dante Reason", path: "dante_reason" },
            { label: "Dante Error", path: "dante_error" },
          ]}
        />
      );
  }
}

function ProvisionDetails({ task }: { task: TaskStats }) {
  return (
    <div className="nemoclaw-task-block">
      <Text kind="title/sm" className="stats-section-header">{detailTitle(task, "Provision VM")}</Text>
      <div className="nemoclaw-section-grid">
        <MetricSection
          title="Requested Capacity"
          task={task}
          rows={[
            { label: "Cloud", path: "requested_capacity.cloud" },
            { label: "Region", path: "requested_capacity.region" },
            { label: "Instance Type", path: "requested_capacity.instance_type" },
            { label: "GPU Type", path: "requested_capacity.gpu_type" },
            { label: "GPU Count", path: "requested_capacity.gpu_count" },
            { label: "vCPU", path: "requested_capacity.vcpu" },
            { label: "RAM", path: "requested_capacity.ram" },
            { label: "Disk", path: "requested_capacity.disk_size" },
          ]}
        />
        <MetricSection
          title="Actual Capacity"
          task={task}
          rows={[
            { label: "Host", path: "actual_capacity.hostname" },
            { label: "CPU Count", path: "actual_capacity.cpu_count" },
            { label: "Memory Total", path: "actual_capacity.memory_total_bytes", formatter: formatBytes },
            { label: "Memory Available", path: "actual_capacity.memory_available_bytes", formatter: formatBytes },
            { label: "Disk Total", path: "actual_capacity.disk_root_total_bytes", formatter: formatBytes },
            { label: "Disk Free", path: "actual_capacity.disk_root_free_bytes", formatter: formatBytes },
            { label: "GPU Count", path: "actual_capacity.gpu_count" },
            { label: "GPU 0", path: "actual_capacity.gpus.0.name" },
            { label: "GPU 0 VRAM", path: "actual_capacity.gpus.0.vram_total_mib", formatter: formatMiB },
            { label: "CUDA", path: "actual_capacity.cuda_version" },
          ]}
        />
        <MetricSection
          title="Network"
          task={task}
          rows={[
            { label: "Public IP", path: "network.public_ip" },
            { label: "Private IP", path: "network.private_ip" },
            { label: "Public DNS", path: "network.public_dns" },
            { label: "Hostname", path: "network.hostname" },
            { label: "SSH Ready", path: "network.ssh_ready_time_ms", formatter: formatDuration },
            { label: "Zone", path: "cost_placement.availability_zone" },
            { label: "Instance ID", path: "cost_placement.instance_id" },
          ]}
        />
        <MetricSection
          title="Idempotency"
          task={task}
          rows={[
            { label: "Result", path: "idempotency.result" },
            { label: "Plan Summary", path: "idempotency.plan_summary" },
            { label: "Failure Phase", path: "failure.phase" },
            { label: "Failure", path: "failure.stderr_tail" },
          ]}
        />
      </div>
      <PhaseTable task={task} />
    </div>
  );
}

function OpenShellDeployDetails({ task }: { task: TaskStats }) {
  return (
    <div className="nemoclaw-task-block">
      <Text kind="title/sm" className="stats-section-header">{detailTitle(task, "OpenShell Install")}</Text>
      <div className="nemoclaw-section-grid">
        <MetricSection
          title="OpenShell"
          task={task}
          rows={[
            { label: "Requested Version", path: "openshell.requested_version" },
            { label: "Installed Version", path: "openshell.installed_version" },
            { label: "Root Version", path: "openshell.installed_root_version" },
            { label: "User Path", path: "openshell.user_path" },
            { label: "System Path", path: "openshell.system_path" },
            { label: "Root Path", path: "openshell.root_path" },
          ]}
        />
        <MetricSection
          title="Dante"
          task={task}
          rows={[
            { label: "State", path: "dante_task_state" },
            { label: "Attempt", path: "dante_attempt" },
            { label: "Duration", path: "dante_duration_ms", formatter: formatDuration },
            { label: "Reason", path: "dante_reason" },
            { label: "Error", path: "dante_error" },
          ]}
        />
        <MetricSection
          title="Failure"
          task={task}
          rows={[
            { label: "Phase", path: "failure.phase" },
            { label: "Exit Code", path: "failure.exit_code" },
          ]}
        />
      </div>
    </div>
  );
}

function ProviderDetails({ task }: { task: TaskStats }) {
  const providerName =
    task.task === "deploy-vllm" ? "vLLM" : task.task === "deploy-nim" ? "NIM" : "Ollama";
  return (
    <div className="nemoclaw-task-block">
      <Text kind="title/sm" className="stats-section-header">{detailTitle(task, `${providerName} Provider`)}</Text>
      <div className="nemoclaw-section-grid">
        <MetricSection
          title="Image"
          task={task}
          rows={[
            { label: "Image", path: "image_pull.image" },
            { label: "Digest", path: "image_pull.resolved_digest", formatter: shortHash },
            { label: "Pull Duration", path: "image_pull.duration_ms", formatter: formatDuration },
            { label: "Pull Enabled", path: "image_pull.enabled", formatter: formatBool },
          ]}
        />
        <MetricSection
          title="Container"
          task={task}
          rows={[
            { label: "Container ID", path: "container_launch.container_id", formatter: shortHash },
            { label: "Ports", path: "container_launch.ports" },
            { label: "Bind Host", path: "container_launch.bind_host" },
            { label: "GPU Mode", path: "container_launch.gpu_mode", formatter: formatBool },
            { label: "Restart Policy", path: "container_launch.restart_policy" },
          ]}
        />
        <MetricSection
          title="Readiness"
          task={task}
          rows={[
            { label: "Endpoint", path: "readiness.endpoint" },
            { label: "Ready In", path: "readiness.duration_ms", formatter: formatDuration },
            { label: "Health Failure", path: "logs.health_failure_reason" },
            { label: "Exit Status", path: "logs.container_exit_status" },
          ]}
        />
        <MetricSection
          title="Smoke Test"
          task={task}
          rows={[
            { label: "Enabled", path: "smoke_test.enabled", formatter: formatBool },
            { label: "Endpoint", path: "smoke_test.endpoint" },
            { label: "Model", path: "smoke_test.model" },
            { label: "HTTP Status", path: "smoke_test.http_status" },
            { label: "Latency", path: "smoke_test.latency_ms", formatter: formatDuration },
            { label: "Tokens", path: "smoke_test.generated_token_count" },
            { label: "Tokens/sec", path: "smoke_test.tokens_per_second", formatter: formatNumber },
          ]}
        />
        <MetricSection
          title="Capacity After Load"
          task={task}
          rows={[
            { label: "CPU Count", path: "capacity_after_load.cpu_count" },
            { label: "Memory Total", path: "capacity_after_load.memory_total_bytes", formatter: formatBytes },
            { label: "Memory Available", path: "capacity_after_load.memory_available_bytes", formatter: formatBytes },
            { label: "Disk Free", path: "capacity_after_load.disk_root_free_bytes", formatter: formatBytes },
            { label: "GPU Count", path: "capacity_after_load.gpu_count" },
            { label: "GPU 0", path: "capacity_after_load.gpus.0.name" },
            { label: "GPU 0 VRAM Free", path: "capacity_after_load.gpus.0.vram_free_mib", formatter: formatMiB },
          ]}
        />
      </div>
      <ModelTable task={task} />
      <PhaseTable task={task} />
    </div>
  );
}

function AIPerfDetails({ task }: { task: TaskStats }) {
  return (
    <div className="nemoclaw-task-block">
      <Text kind="title/sm" className="stats-section-header">{detailTitle(task, "AIPerf Benchmark")}</Text>
      <AIPerfWarnings task={task} />
      <div className="nemoclaw-section-grid">
        <MetricSection
          title="Summary"
          task={task}
          rows={[
            { label: "Status", path: "status" },
            { label: "Benchmark Status", path: "benchmark_status" },
            { label: "Hard Failure", path: "hard_failure", formatter: formatBool },
            { label: "Runtime", path: "runtime" },
            { label: "Runner", path: "runner" },
            { label: "Container Image", path: "container_image" },
            { label: "GPU Type", path: "gpu_type" },
            { label: "GPU Count", path: "gpu_count" },
            { label: "Run Count", path: "run_count" },
            { label: "Successful Runs", path: "successful_runs" },
            { label: "Failed Runs", path: "failed_runs" },
            { label: "Primary Success", path: "primary_successful_runs" },
            { label: "Primary Failed", path: "primary_failed_runs" },
            { label: "Isolation Success", path: "isolation_successful_runs" },
            { label: "Isolation Failed", path: "isolation_failed_runs" },
            { label: "Duration", path: "duration_ms", formatter: formatDuration },
          ]}
        />
        <section className="nemoclaw-panel">
          <Text kind="title/sm">Matrix</Text>
          <dl className="nemoclaw-kv-grid">
            <AIPerfListRow label="Runtimes" task={task} path="runtimes" />
            <AIPerfListRow label="Models" task={task} path="models" />
            <AIPerfListRow label="Concurrency" task={task} path="matrix.concurrency" />
            <AIPerfListRow label="Input Tokens" task={task} path="matrix.input_tokens" />
            <AIPerfListRow label="Output Tokens" task={task} path="matrix.output_tokens" />
            <AIPerfValueRow label="Request Count" task={task} path="matrix.request_count" />
            <AIPerfValueRow label="Endpoint Type" task={task} path="matrix.endpoint_type" />
            <AIPerfValueRow label="Streaming" task={task} path="matrix.streaming" formatter={formatBool} />
          </dl>
        </section>
        <MetricSection
          title="Artifacts"
          task={task}
          rows={[
            { label: "Artifact Dir", path: "artifact_dir" },
            { label: "Summary Path", path: "summary_path" },
            { label: "First Warning", path: "warnings.0" },
            { label: "First Error", path: "errors.0" },
            { label: "Dante Error", path: "dante_error" },
          ]}
        />
      </div>
      <AIPerfRunsTable task={task} />
    </div>
  );
}

function AIPerfWarnings({ task }: { task: TaskStats }) {
  const warnings = indexedValues(task, "warnings");
  if (warnings.length === 0) {
    return null;
  }

  return (
    <div className="nemoclaw-warning-panel">
      <Text kind="title/sm">Benchmark Warnings</Text>
      <ul>
        {warnings.map((warning) => (
          <li key={`${task.id}-warning-${warning.index}`}>{warning.value}</li>
        ))}
      </ul>
    </div>
  );
}

function AIPerfValueRow({ label, task, path, formatter }: { label: string; task: TaskStats; path: string; formatter?: (value: string) => string }) {
  const value = read(task, path, formatter);
  if (!value) {
    return null;
  }
  return (
    <div className="nemoclaw-kv-row">
      <dt>{label}</dt>
      <dd>{value}</dd>
    </div>
  );
}

function AIPerfListRow({ label, task, path }: { label: string; task: TaskStats; path: string }) {
  const value = readList(task, path);
  if (!value) {
    return null;
  }
  return (
    <div className="nemoclaw-kv-row">
      <dt>{label}</dt>
      <dd>{value}</dd>
    </div>
  );
}

function AIPerfRunsTable({ task }: { task: TaskStats }) {
  const runs = uniquePathSegment(task, "runs");
  if (runs.length === 0) {
    return null;
  }

  return (
    <div className="nemoclaw-table-block">
      <Text kind="title/sm">AIPerf Runs</Text>
      <Table
        layout="auto"
        align="left"
        columns={[
          { children: "Runtime" },
          { children: "Model" },
          { children: "Status" },
          { children: "Role" },
          { children: "Mode" },
          { children: "Concurrency" },
          { children: "Input" },
          { children: "Output" },
          { children: "TTFT p50" },
          { children: "Output tok/s" },
          { children: "Requests/s" },
          { children: "Error" },
        ]}
        rows={runs.map((runIndex) => ({
          id: `${task.id}-run-${runIndex}`,
          cells: [
            { children: read(task, `runs.${runIndex}.runtime`) || "-" },
            { children: read(task, `runs.${runIndex}.model`) || "-" },
            { children: read(task, `runs.${runIndex}.status`) || "-" },
            { children: read(task, `runs.${runIndex}.benchmark_role`) || "-" },
            { children: read(task, `runs.${runIndex}.isolation_type`) || (read(task, `runs.${runIndex}.streaming`, formatBool) === "yes" ? "streaming" : "non-streaming") },
            { children: read(task, `runs.${runIndex}.concurrency`) || "-" },
            { children: read(task, `runs.${runIndex}.input_tokens_mean`) || "-" },
            { children: read(task, `runs.${runIndex}.output_tokens_mean`) || "-" },
            { children: read(task, `runs.${runIndex}.ttft_p50`, formatNumber) || "-" },
            { children: read(task, `runs.${runIndex}.output_tokens_per_second`, formatNumber) || "-" },
            { children: read(task, `runs.${runIndex}.requests_per_second`, formatNumber) || "-" },
            { children: read(task, `runs.${runIndex}.error`) || "-" },
          ],
        }))}
      />
    </div>
  );
}

function DeployNemoClawDetails({ task }: { task: TaskStats }) {
  return (
    <div className="nemoclaw-task-block">
      <Text kind="title/sm" className="stats-section-header">{detailTitle(task, "NemoClaw Wiring")}</Text>
      <div className="nemoclaw-section-grid">
        <MetricSection
          title="Inference"
          task={task}
          rows={[
            { label: "Selected Provider", path: "inference.selected_provider" },
            { label: "Installer Provider", path: "inference.installer_provider" },
            { label: "Model", path: "inference.model" },
            { label: "Endpoint", path: "inference.endpoint_url" },
            { label: "Endpoint Source", path: "inference.endpoint_source" },
            { label: "Preferred API", path: "inference.preferred_api" },
          ]}
        />
        <MetricSection
          title="Sandbox"
          task={task}
          rows={[
            { label: "Sandbox", path: "sandbox.name" },
            { label: "Sandbox ID", path: "sandbox.id", formatter: shortHash },
            { label: "Dashboard Port", path: "sandbox.dashboard_port" },
            { label: "Allowed Origin", path: "sandbox.allowed_browser_origin" },
            { label: "Token Extracted", path: "openclaw_token_extracted", formatter: formatBool },
          ]}
        />
        <MetricSection
          title="Dante"
          task={task}
          rows={[
            { label: "State", path: "dante_task_state" },
            { label: "Attempt", path: "dante_attempt" },
            { label: "Duration", path: "dante_duration_ms", formatter: formatDuration },
            { label: "Reason", path: "dante_reason" },
            { label: "Error", path: "dante_error" },
          ]}
        />
        <MetricSection
          title="Failure"
          task={task}
          rows={[
            { label: "Phase", path: "failure.phase" },
            { label: "Exit Code", path: "failure.exit_code" },
            { label: "Recoverability", path: "failure.recoverability" },
          ]}
        />
      </div>
    </div>
  );
}

function ValidateNemoClawDetails({ task }: { task: TaskStats }) {
  return (
    <div className="nemoclaw-task-block">
      <Text kind="title/sm" className="stats-section-header">{detailTitle(task, "Dante Validation")}</Text>
      <div className="nemoclaw-section-grid">
        <MetricSection
          title="Sandbox"
          task={task}
          rows={[
            { label: "Sandbox", path: "sandbox.name" },
            { label: "Sandbox ID", path: "sandbox.id", formatter: shortHash },
            { label: "Dashboard Port", path: "sandbox.dashboard_port" },
            { label: "Target Port", path: "sandbox.dashboard_target_port" },
          ]}
        />
        <MetricSection
          title="Dashboard"
          task={task}
          rows={[
            { label: "URL", path: "dashboard.url" },
            { label: "Forward Active", path: "dashboard.forward_active", formatter: formatBool },
            { label: "Public Forward", path: "dashboard.public_forward", formatter: formatBool },
            { label: "Token Extracted", path: "openclaw_token_extracted", formatter: formatBool },
            { label: "Credentials Checked", path: "credentials_checked", formatter: formatBool },
          ]}
        />
        <MetricSection
          title="API Probes"
          task={task}
          rows={[
            { label: "Base Path", path: "api_probes.base_path" },
            { label: "Models URL", path: "api_probes.models.url" },
            { label: "Models Status", path: "api_probes.models.status" },
            { label: "Models Latency", path: "api_probes.models.latency_ms", formatter: formatDuration },
            { label: "Chat URL", path: "api_probes.chat_completion.url" },
            { label: "Chat Status", path: "api_probes.chat_completion.status" },
            { label: "Chat Latency", path: "api_probes.chat_completion.latency_ms", formatter: formatDuration },
          ]}
        />
        <MetricSection
          title="Failure"
          task={task}
          rows={[
            { label: "Phase", path: "failure.phase" },
            { label: "Exit Code", path: "failure.exit_code" },
            { label: "Artifacts", path: "failure.artifacts_dir" },
            { label: "Dante Reason", path: "dante_reason" },
            { label: "Dante Error", path: "dante_error" },
          ]}
        />
      </div>
    </div>
  );
}

function OpenShellDestroyDetails({ task }: { task: TaskStats }) {
  return (
    <div className="nemoclaw-task-block">
      <Text kind="title/sm" className="stats-section-header">{detailTitle(task, "OpenShell Cleanup")}</Text>
      <div className="nemoclaw-section-grid">
        <MetricSection
          title="Removed"
          task={task}
          rows={[
            { label: "User Binary", path: "removed.user_binary", formatter: formatBool },
            { label: "System Binary", path: "removed.system_binary", formatter: formatBool },
            { label: "Root Binary", path: "removed.root_binary", formatter: formatBool },
          ]}
        />
        <MetricSection
          title="Dante"
          task={task}
          rows={[
            { label: "State", path: "dante_task_state" },
            { label: "Attempt", path: "dante_attempt" },
            { label: "Duration", path: "dante_duration_ms", formatter: formatDuration },
            { label: "Reason", path: "dante_reason" },
            { label: "Error", path: "dante_error" },
          ]}
        />
        <MetricSection
          title="Failure"
          task={task}
          rows={[
            { label: "Exit Code", path: "failure.exit_code" },
          ]}
        />
      </div>
    </div>
  );
}

function DestroyNemoClawDetails({ task }: { task: TaskStats }) {
  return (
    <div className="nemoclaw-task-block">
      <Text kind="title/sm" className="stats-section-header">{detailTitle(task, "NemoClaw Cleanup")}</Text>
      <div className="nemoclaw-section-grid">
        <MetricSection
          title="Dante"
          task={task}
          rows={[
            { label: "State", path: "dante_task_state" },
            { label: "Status", path: "status" },
            { label: "Attempt", path: "dante_attempt" },
            { label: "Duration", path: "dante_duration_ms", formatter: formatDuration },
            { label: "Reason", path: "dante_reason" },
            { label: "Error", path: "dante_error" },
          ]}
        />
        <MetricSection
          title="Failure"
          task={task}
          rows={[
            { label: "Phase", path: "failure.phase" },
            { label: "Exit Code", path: "failure.exit_code" },
            { label: "Recoverability", path: "failure.recoverability" },
          ]}
        />
      </div>
    </div>
  );
}

function MetricSection({ title, task, rows }: { title: string; task: TaskStats; rows: MetricRow[] }) {
  const visibleRows = rows
    .map((row) => ({ ...row, value: read(task, row.path, row.formatter) }))
    .filter((row) => row.value && row.value !== "null");

  return (
    <section className="nemoclaw-panel">
      <Text kind="title/sm">{title}</Text>
      {visibleRows.length === 0 ? (
        <Text kind="body/regular/sm" style={{ color: "var(--text-color-secondary)" }}>No data</Text>
      ) : (
        <dl className="nemoclaw-kv-grid">
          {visibleRows.map((row) => (
            <div key={`${title}-${row.path}`} className="nemoclaw-kv-row">
              <dt>{row.label}</dt>
              <dd>{row.value}</dd>
            </div>
          ))}
        </dl>
      )}
    </section>
  );
}

function PhaseTable({ task }: { task: TaskStats }) {
  const phases = uniquePathSegment(task, "phases");
  if (phases.length === 0) {
    return null;
  }

  return (
    <div className="nemoclaw-table-block">
      <Text kind="title/sm">Phase Timing</Text>
      <Table
        layout="auto"
        align="left"
        columns={[
          { children: "Phase" },
          { children: "Status" },
          { children: "Duration" },
          { children: "Error" },
        ]}
        rows={phases.map((phase) => ({
          id: `${task.id}-${phase}`,
          cells: [
            { children: humanize(phase) },
            { children: read(task, `phases.${phase}.status`) || "-" },
            { children: read(task, `phases.${phase}.duration_ms`, formatDuration) || "-" },
            { children: read(task, `phases.${phase}.error`) || "-" },
          ],
        }))}
      />
    </div>
  );
}

function ModelTable({ task }: { task: TaskStats }) {
  const models = uniquePathSegment(task, "models");
  if (models.length === 0) {
    return null;
  }

  return (
    <div className="nemoclaw-table-block">
      <Text kind="title/sm">Models</Text>
      <Table
        layout="auto"
        align="left"
        columns={[
          { children: "Model" },
          { children: "ID" },
          { children: "Size" },
          { children: "Cache Hit" },
          { children: "Pull Duration" },
        ]}
        rows={models.map((modelIndex) => ({
          id: `${task.id}-model-${modelIndex}`,
          cells: [
            { children: read(task, `models.${modelIndex}.name`) || "-" },
            { children: read(task, `models.${modelIndex}.id`, shortHash) || "-" },
            { children: read(task, `models.${modelIndex}.size`) || "-" },
            { children: read(task, `models.${modelIndex}.cache_hit`, formatBool) || "-" },
            { children: read(task, `models.${modelIndex}.pull_duration_ms`, formatDuration) || "-" },
          ],
        }))}
      />
    </div>
  );
}

function RawNemoClawMetrics({ stats }: { stats: DanteStatsReport }) {
  const rows = stats
    .filter((stat) => stat.name.startsWith("nemoclaw_"))
    .sort((a, b) => a.name.localeCompare(b.name))
    .map((stat, index) => ({
      id: `${stat.name}-${stat.attributes?.path || ""}-${stat.attributes?.task_occurrence || "default"}-${index}`,
      cells: [
        { children: <span className="mono-cell">{stat.attributes?.task || "-"}</span> },
        { children: <span className="mono-cell">{stat.attributes?.task_occurrence || "-"}</span> },
        { children: <span className="mono-cell">{stat.attributes?.path || stat.name}</span> },
        { children: displayStatValue(stat) },
        { children: stat.unit || "-" },
      ],
    }));

  return (
    <div className="nemoclaw-table-block">
      <Text kind="title/sm">Raw NemoClaw Metrics</Text>
      <Table
        layout="auto"
        align="left"
        columns={[
          { children: "Task" },
          { children: "Run" },
          { children: "Path" },
          { children: "Value" },
          { children: "Unit" },
        ]}
        rows={rows}
      />
    </div>
  );
}

function buildTaskStats(stats: DanteStatsReport): TaskStats[] {
  const taskMap = new Map<string, TaskStats>();
  for (const stat of stats) {
    if (!stat.name.startsWith("nemoclaw_")) {
      continue;
    }
    const task = String(stat.attributes?.task || inferTaskName(stat.name));
    const path = String(stat.attributes?.path || stat.name);
    const occurrenceKey = occurrenceKeyForStat(stat);
    const groupKey = `${task}::${occurrenceKey}`;
    if (!taskMap.has(groupKey)) {
      taskMap.set(groupKey, {
        id: groupKey,
        task,
        occurrenceKey,
        occurrenceIndex: occurrenceIndexForStat(stat),
        showOccurrence: false,
        entries: new Map(),
      });
    }
    taskMap.get(groupKey)?.entries.set(path, stat);
  }

  const tasks = Array.from(taskMap.values());
  const taskCounts = tasks.reduce((counts, task) => {
    counts.set(task.task, (counts.get(task.task) || 0) + 1);
    return counts;
  }, new Map<string, number>());
  for (const task of tasks) {
    task.showOccurrence = (taskCounts.get(task.task) || 0) > 1;
  }

  return tasks.sort((a, b) => {
    const ai = TASK_ORDER.indexOf(a.task);
    const bi = TASK_ORDER.indexOf(b.task);
    if (ai !== -1 || bi !== -1) {
      const order = (ai === -1 ? 99 : ai) - (bi === -1 ? 99 : bi);
      if (order !== 0) {
        return order;
      }
    }
    if (a.task !== b.task) {
      return a.task.localeCompare(b.task);
    }
    return occurrenceSortValue(a) - occurrenceSortValue(b);
  });
}

function occurrenceKeyForStat(stat: DanteStatsGeneric): string {
  const occurrence = stat.attributes?.task_occurrence;
  if (occurrence === undefined || occurrence === null || occurrence === "") {
    return "default";
  }
  return `run-${String(occurrence)}`;
}

function occurrenceIndexForStat(stat: DanteStatsGeneric): number | null {
  const occurrence = Number(stat.attributes?.task_occurrence);
  return Number.isFinite(occurrence) ? occurrence : null;
}

function occurrenceSortValue(task: TaskStats): number {
  return task.occurrenceIndex ?? Number.MAX_SAFE_INTEGER;
}

function taskDisplayName(task: TaskStats): string {
  if (!task.showOccurrence) {
    return task.task;
  }
  const qualifier = taskQualifier(task);
  return qualifier ? `${task.task} (${qualifier})` : task.task;
}

function detailTitle(task: TaskStats, title: string): string {
  if (!task.showOccurrence) {
    return title;
  }
  const qualifier = taskQualifier(task);
  return qualifier ? `${title} - ${qualifier}` : title;
}

function taskQualifier(task: TaskStats): string {
  return (
    read(task, "inference.selected_provider") ||
    read(task, "direct_backend.provider") ||
    read(task, "provider") ||
    read(task, "runtime") ||
    read(task, "agent") ||
    read(task, "runs.0.runtime") ||
    read(task, "targets.0.provider") ||
    read(task, "targets.0.runtime") ||
    (task.occurrenceIndex ? `run ${task.occurrenceIndex}` : "")
  );
}

function inferTaskName(metricName: string): string {
  const match = metricName.match(/^nemoclaw_(.+?)_/);
  return match ? match[1].replaceAll("_", "-") : "nemoclaw";
}

function read(task: TaskStats, path: string, formatter?: (value: string) => string): string {
  const stat = task.entries.get(path);
  if (!stat) {
    return "";
  }
  const raw = displayStatValue(stat);
  if (!raw || raw === "null") {
    return "";
  }
  if (path === "dante_task_state" && raw === "running") {
    const status = read(task, "status");
    if (status === "success" || status === "failed" || status === "skipped") {
      return formatter ? formatter(status) : status;
    }
  }
  return formatter ? formatter(raw) : raw;
}

function readList(task: TaskStats, prefix: string): string {
  return indexedValues(task, prefix)
    .map((entry) => entry.value)
    .join(", ");
}

function indexedValues(task: TaskStats, prefix: string): Array<{ index: number; value: string }> {
  const values: Array<{ index: number; value: string }> = [];
  for (const path of task.entries.keys()) {
    if (!path.startsWith(`${prefix}.`)) {
      continue;
    }
    const suffix = path.slice(prefix.length + 1);
    if (!/^\d+$/.test(suffix)) {
      continue;
    }
    const value = read(task, path);
    if (value) {
      values.push({ index: Number(suffix), value });
    }
  }
  return values.sort((a, b) => a.index - b.index);
}

function displayStatValue(stat: DanteStatsGeneric): string {
  const attrValue = stat.attributes?.value;
  if (attrValue !== undefined) {
    return String(attrValue);
  }
  if (stat.type === "gauge" && "value" in stat) {
    return String((stat as DanteGaugeEntry).value);
  }
  if (stat.type === "counter" && "sum" in stat) {
    return String((stat as { sum: number }).sum);
  }
  if (stat.type === "histogram" && "avg" in stat) {
    return String((stat as { avg: number }).avg);
  }
  return "";
}

function uniquePathSegment(task: TaskStats, prefix: string): string[] {
  const values = new Set<string>();
  for (const path of task.entries.keys()) {
    const parts = path.split(".");
    if (parts[0] === prefix && parts[1]) {
      values.add(parts[1]);
    }
  }
  return Array.from(values).sort((a, b) => {
    const an = Number(a);
    const bn = Number(b);
    if (!Number.isNaN(an) && !Number.isNaN(bn)) {
      return an - bn;
    }
    return a.localeCompare(b);
  });
}

function formatDuration(value: string): string {
  const ms = Number(value);
  if (!Number.isFinite(ms)) return value;
  if (ms < 1000) return `${Math.round(ms)} ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(1)} s`;
  return `${(ms / 60_000).toFixed(1)} min`;
}

function formatBytes(value: string): string {
  const bytes = Number(value);
  if (!Number.isFinite(bytes)) return value;
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let scaled = bytes;
  let unit = 0;
  while (scaled >= 1024 && unit < units.length - 1) {
    scaled /= 1024;
    unit += 1;
  }
  return `${scaled.toFixed(unit === 0 ? 0 : 1)} ${units[unit]}`;
}

function formatMiB(value: string): string {
  const mib = Number(value);
  if (!Number.isFinite(mib)) return value;
  return `${(mib / 1024).toFixed(1)} GiB`;
}

function formatNumber(value: string): string {
  const number = Number(value);
  if (!Number.isFinite(number)) return value;
  return number.toFixed(2);
}

function formatBool(value: string): string {
  if (value === "1" || value === "true") return "yes";
  if (value === "0" || value === "false") return "no";
  return value;
}

function shortHash(value: string): string {
  if (value.length <= 20) return value;
  return `${value.slice(0, 12)}...${value.slice(-8)}`;
}

function humanize(value: string): string {
  return value.replaceAll("_", " ");
}

export default Body;
