// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

import React, { useRef } from "react";
import { Button, Text, Badge } from "@nvidia/foundations-react-core";
import { RefreshCw } from "lucide-react";

import {
  DanteActionReport,
  DanteEngineStats,
  DanteExecutionReport,
  DanteStatsReport,
  WorkspaceReport,
  retryTasks,
} from "../api.tsx";
import { alerter } from "./Alert.tsx";
import {
  TaskOccurrence,
  actionLogForTaskOccurrence,
  buildTaskOccurrences,
} from "../taskOccurrences.ts";

type SidebarProps = {
  selectTask: (newTask: string) => void;
  currentTask: string;
  currentView: string;
  workspaceReports: WorkspaceReport[];
  selectedWorkspaceReport: string | null;
  selectWorkspaceReport: (reportID: string) => void;
  setFixedDanteReport: (r: DanteExecutionReport) => void;
  setFixedDanteStats: (s: DanteStatsReport) => void;
  report: DanteExecutionReport;
  stats: DanteStatsReport;
  engineStats: DanteEngineStats | null;
  alert: alerter;
};

type TaskLifecycleState = "pending" | "running" | "success" | "failed" | "skipped";

const RUN_TIMESTAMP_FORMATTER = new Intl.DateTimeFormat(undefined, {
  year: "numeric",
  month: "long",
  day: "numeric",
  hour: "numeric",
  minute: "2-digit",
  second: "2-digit",
  timeZoneName: "short",
});
const MIN_VALID_REPORT_TIMESTAMP_MS = Date.UTC(2000, 0, 1);

function getTaskLifecycleState(
  target: TaskOccurrence,
  report: DanteExecutionReport,
  stats: DanteStatsReport,
): TaskLifecycleState {
  const targetTask = target.taskName;
  if (target.totalOccurrences > 1) {
    const logs = report[targetTask];
    const entries = flattenTaskLogs(
      actionLogForTaskOccurrence(targetTask, logs?.action_log ?? {}, target.occurrence),
    );
    return inferLifecycleStateFromLogEntries(targetTask, entries, "pending");
  }

  const metricsState = getTaskMetricsState(targetTask, stats);
  if (metricsState != null && metricsState !== "running") {
    return metricsState;
  }

  const logs = report[targetTask];
  const entries = flattenTaskLogs(logs?.action_log ?? {});
  if (entries.length === 0) {
    return metricsState ?? "pending";
  }

  return inferLifecycleStateFromLogEntries(targetTask, entries, metricsState ?? "running");
}

function inferLifecycleStateFromLogEntries(
  targetTask: string,
  entries: DanteActionReport[],
  initialState: TaskLifecycleState,
): TaskLifecycleState {
  let state: TaskLifecycleState = initialState;
  for (const entry of entries) {
    const msg = entry.message;
    if (entry.level === "ERROR") {
      state = "failed";
    }
    if (msg.includes(`Skipping task ${targetTask}`)) {
      state = "skipped";
    }
    if (msg.includes(`Running task ${targetTask}`)) {
      state = "running";
    }
    if (
      msg.includes(`Task ${targetTask} failed`) ||
      msg.includes(`failed to execute task ${targetTask}`)
    ) {
      state = "failed";
    }
    if (msg.includes(`Task ${targetTask} completed successfully`)) {
      state = "success";
    }
  }

  return state;
}

function flattenTaskLogs(actionLog: Record<string, DanteActionReport[]>): DanteActionReport[] {
  return Object.values(actionLog)
    .flat()
    .sort((a, b) => a.timestamp.localeCompare(b.timestamp));
}

function getTaskMetricsState(taskName: string, stats: DanteStatsReport): TaskLifecycleState | null {
  const statusValues = readTaskMetricValues(taskName, stats, "status");
  const stateValues = readTaskMetricValues(taskName, stats, "dante_task_state");
  const value = [...statusValues, ...stateValues].at(-1);
  switch (value) {
    case "success":
      return "success";
    case "failed":
      return "failed";
    case "running":
      return "running";
    case "skipped":
      return "skipped";
    default:
      return null;
  }
}

function readTaskMetricValues(taskName: string, stats: DanteStatsReport, path: string): string[] {
  return stats
    .filter((stat) => stat.attributes?.task === taskName && stat.attributes?.path === path)
    .map((stat) => String(stat.attributes?.value ?? "").trim().toLowerCase())
    .filter((value) => value.length > 0);
}

function statusDotClass(kind: TaskLifecycleState): string {
  switch (kind) {
    case "pending":
      return "task-status-dot pending";
    case "running":
      return "task-status-dot running";
    case "success":
      return "task-status-dot success";
    case "failed":
      return "task-status-dot error";
    case "skipped":
      return "task-status-dot skipped";
    default:
      return "task-status-dot";
  }
}

function statusLabel(kind: TaskLifecycleState): { text: string; color: "blue" | "green" | "yellow" | "red" | "gray" } {
  switch (kind) {
    case "pending":
      return { text: "Pending", color: "gray" };
    case "running":
      return { text: "Running", color: "blue" };
    case "success":
      return { text: "Success", color: "green" };
    case "failed":
      return { text: "Failed", color: "red" };
    case "skipped":
      return { text: "Skipped", color: "yellow" };
    default:
      return { text: "Unknown", color: "blue" };
  }
}

function isTerminalTaskState(kind: TaskLifecycleState): boolean {
  return kind === "success" || kind === "failed" || kind === "skipped";
}

function formatRunStartedAt(report: DanteExecutionReport, selectedWorkspaceReport: string | null): string {
  const taskStartedAt = earliestTaskStartedAt(report);
  const startedAt = taskStartedAt ?? parseWorkspaceReportTimestamp(selectedWorkspaceReport);
  return startedAt == null ? "" : RUN_TIMESTAMP_FORMATTER.format(startedAt);
}

function formatRunDuration(
  report: DanteExecutionReport,
  selectedWorkspaceReport: string | null,
  isWorkflowRunning: boolean,
): string {
  const startedAt = earliestTaskStartedAt(report) ?? parseWorkspaceReportTimestamp(selectedWorkspaceReport);
  if (startedAt == null) {
    return "";
  }

  const endedAt = isWorkflowRunning ? new Date() : latestReportActivityAt(report);
  if (endedAt == null) {
    return "";
  }

  return formatDurationWords(Math.max(0, endedAt.getTime() - startedAt.getTime()));
}

function earliestTaskStartedAt(report: DanteExecutionReport): Date | null {
  let earliestTime = Number.POSITIVE_INFINITY;

  for (const task of Object.values(report)) {
    const startedAt = parseReportDate(task?.started_at);
    if (startedAt != null && startedAt.getTime() < earliestTime) {
      earliestTime = startedAt.getTime();
    }
  }

  return Number.isFinite(earliestTime) ? new Date(earliestTime) : null;
}

function latestReportActivityAt(report: DanteExecutionReport): Date | null {
  let latestTime = Number.NEGATIVE_INFINITY;

  for (const task of Object.values(report)) {
    const startedAt = parseReportDate(task?.started_at);
    if (startedAt != null && startedAt.getTime() > latestTime) {
      latestTime = startedAt.getTime();
    }

    for (const entry of flattenTaskLogs(task?.action_log ?? {})) {
      const timestamp = parseReportDate(entry.timestamp);
      if (timestamp != null && timestamp.getTime() > latestTime) {
        latestTime = timestamp.getTime();
      }
    }
  }

  return Number.isFinite(latestTime) ? new Date(latestTime) : null;
}

function parseReportDate(value: unknown): Date | null {
  const rawValue = String(value ?? "").trim();
  if (rawValue === "") {
    return null;
  }

  const time = new Date(rawValue).getTime();
  if (!Number.isFinite(time) || time < MIN_VALID_REPORT_TIMESTAMP_MS) {
    return null;
  }

  return new Date(time);
}

function parseWorkspaceReportTimestamp(reportID: string | null): Date | null {
  const match = reportID?.match(/^(\d{4})-(\d{2})-(\d{2})_(\d{2})-(\d{2})-(\d{2})/);
  if (match == null) {
    return null;
  }

  const [, year, month, day, hour, minute, second] = match.map(Number);
  const startedAt = new Date(year, month - 1, day, hour, minute, second);
  return Number.isFinite(startedAt.getTime()) ? startedAt : null;
}

function formatDurationWords(durationMs: number): string {
  const totalSeconds = Math.floor(durationMs / 1000);
  if (totalSeconds < 1) {
    return "less than 1 sec";
  }

  const units = [
    { label: "day", seconds: 86400, plural: true },
    { label: "hour", seconds: 3600, plural: true },
    { label: "min", seconds: 60, plural: false },
    { label: "sec", seconds: 1, plural: false },
  ];
  let remainingSeconds = totalSeconds;
  const parts: string[] = [];

  for (const unit of units) {
    const value = Math.floor(remainingSeconds / unit.seconds);
    if (value === 0) {
      continue;
    }
    parts.push(`${value} ${unit.label}${unit.plural && value !== 1 ? "s" : ""}`);
    remainingSeconds -= value * unit.seconds;
    if (parts.length === 2) {
      break;
    }
  }

  return parts.join(" ");
}

function Sidebar(props: SidebarProps) {
  const taskOccurrences = buildTaskOccurrences(props.report, props.engineStats);

  let viewUtils = null;
  switch (props.currentView) {
    case "logs":
    case "links":
      viewUtils = (
        <ReportSidebarUtils
          setFixedDanteReport={props.setFixedDanteReport}
          report={props.report}
          alert={props.alert}
        />
      );
      break;
    case "stats":
      viewUtils = (
        <StatsSidebarUtils
          setFixedDanteStats={props.setFixedDanteStats}
          stats={props.stats}
          alert={props.alert}
        />
      );
      break;
  }

  const isWorkflowRunning = taskOccurrences.some(
    (occurrence) => getTaskLifecycleState(occurrence, props.report, props.stats) === "running",
  );
  const targetHost = props.report.global?.target_host;
  const runStartedAt = formatRunStartedAt(props.report, props.selectedWorkspaceReport);
  const runDuration = formatRunDuration(
    props.report,
    props.selectedWorkspaceReport,
    isWorkflowRunning,
  );

  return (
    <div className="content-left">
      <div className="sidebar-section workspace-selector-section">
        <div className="sidebar-section-label">Workspace</div>
        <select
          className="workspace-report-select"
          value={props.selectedWorkspaceReport ?? ""}
          onChange={(event) => props.selectWorkspaceReport(event.target.value)}
          disabled={props.workspaceReports.length === 0}
          aria-label="Workspace report"
        >
          {props.workspaceReports.length === 0 && <option value="">Live report</option>}
          {props.workspaceReports.map((report) => (
            <option key={report.id} value={report.id}>
              {report.latest ? `${report.label} (latest)` : report.label}
            </option>
          ))}
        </select>
        {targetHost && (
          <div className="workspace-report-host" title={targetHost}>Host: {targetHost}</div>
        )}
        {runStartedAt !== "" && (
          <div className="workspace-report-timestamp" title={`Run started: ${runStartedAt}`}>
            {runStartedAt}
          </div>
        )}
        {runDuration !== "" && (
          <div className="workspace-report-duration" title={`Run Time: ${runDuration}`}>
            Run Time: {runDuration}
          </div>
        )}
      </div>

      {/* Task list */}
      <div className="sidebar-section" style={{ paddingBottom: 0 }}>
        <div className="sidebar-section-label">
          Tasks ({taskOccurrences.length})
        </div>
      </div>
      <div className="sidebar-tasks">
        {taskOccurrences.length === 0 && (
          <div className="empty-state" style={{ padding: "24px 8px" }}>
            <Text kind="body/regular/sm" style={{ color: "var(--text-color-secondary)" }}>
              No tasks yet
            </Text>
          </div>
        )}
        {taskOccurrences.map((occurrence) => {
          const status = getTaskLifecycleState(occurrence, props.report, props.stats);
          const label = statusLabel(status);
          const isActive = props.currentTask === occurrence.id;
          const canRerunTask = isTerminalTaskState(status);
          return (
            <div
              key={occurrence.id}
              className={`task-item ${isActive ? "active" : ""}`}
              onClick={() => props.selectTask(occurrence.id)}
              onKeyDown={(e) => {
                if (e.key === "Enter" || e.key === " ") {
                  props.selectTask(occurrence.id);
                  e.preventDefault();
                }
              }}
              role="button"
              tabIndex={0}
            >
              <span className={statusDotClass(status)} />
              <span className="task-item-name" title={occurrence.label}>
                {occurrence.label}
              </span>
              <span className="task-status-label">
                <Badge color={label.color} kind="solid">
                  {label.text}
                </Badge>
              </span>
              <button
                type="button"
                className="task-rerun-button"
                aria-disabled={!canRerunTask}
                aria-label={`Retry Task: ${occurrence.label}`}
                tabIndex={canRerunTask ? 0 : -1}
                title="Retry Task"
                onClick={(e: React.MouseEvent) => {
                  e.stopPropagation();
                  if (!canRerunTask) {
                    return;
                  }
                  retryTasks(
                    [occurrence.taskName],
                    () => props.alert("success", `Retry requested for ${occurrence.label}`),
                    (error) => {
                      void error;
                      props.alert("error", `Failed to retry ${occurrence.label}`);
                    },
                  );
                }}
                onKeyDown={(e: React.KeyboardEvent) => {
                  e.stopPropagation();
                }}
              >
                <RefreshCw />
              </button>
            </div>
          );
        })}
      </div>

      {/* Utilities */}
      <div className="sidebar-utils">
        <Button
          kind="secondary"
          size="small"
          className="util-button"
          onClick={(e: React.MouseEvent) => {
            e.stopPropagation();
            retryTasks(
              taskOccurrences.map((occurrence) => occurrence.taskName),
              () => props.alert("success", "Retry requested for workflow"),
              (error) => {
                void error;
                props.alert("error", "Failed to retry workflow");
              },
            );
          }}
        >
          <RefreshCw /> Retry Workflow
        </Button>
        {viewUtils}
      </div>
    </div>
  );
}

interface ReportSidebarUtilsProps {
  setFixedDanteReport: (r: DanteExecutionReport) => void;
  report: DanteExecutionReport;
  alert: alerter;
}

function ReportSidebarUtils(props: ReportSidebarUtilsProps) {
  const handleFileChange = (event: React.ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    if (file) {
      const reader = new FileReader();
      reader.onload = (e) => {
        try {
          const fileJson = JSON.parse(e.target?.result as string);
          props.setFixedDanteReport(fileJson);
        } catch {
          props.alert("error", "Failed to import log - check file format");
        }
      };
      reader.readAsText(file);
    }
  };

  const exportLog = () => {
    const text = JSON.stringify(props.report, null, 2);
    const blob = new Blob([text], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = "dante_log.json";
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    URL.revokeObjectURL(url);
  };

  const fileImportRef = useRef<HTMLInputElement>(null);
  const importLog = () => {
    if (fileImportRef.current) {
      fileImportRef.current.value = "";
      fileImportRef.current.click();
    }
  };

  return (
    <>
      <Button kind="secondary" size="small" className="util-button" onClick={exportLog}>
        Export Log
      </Button>
      <Button kind="secondary" size="small" className="util-button" onClick={importLog}>
        Import Log
        <input
          type="file"
          accept=".json"
          ref={fileImportRef}
          style={{ display: "none" }}
          onChange={handleFileChange}
        />
      </Button>
    </>
  );
}

interface StatsSidebarUtilsProps {
  setFixedDanteStats: (s: DanteStatsReport) => void;
  stats: DanteStatsReport;
  alert: alerter;
}

function StatsSidebarUtils(props: StatsSidebarUtilsProps) {
  const handleFileChange = (event: React.ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    if (file) {
      const reader = new FileReader();
      reader.onload = (e) => {
        try {
          const fileJson = JSON.parse(e.target?.result as string);
          props.setFixedDanteStats(fileJson);
        } catch {
          props.alert("error", "Failed to import stats - check file format");
        }
      };
      reader.readAsText(file);
    }
  };

  const exportStats = () => {
    const text = JSON.stringify(props.stats, null, 2);
    const blob = new Blob([text], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = "dante_stats.json";
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    URL.revokeObjectURL(url);
  };

  const fileImportRef = useRef<HTMLInputElement>(null);
  const importStats = () => {
    if (fileImportRef.current) {
      fileImportRef.current.value = "";
      fileImportRef.current.click();
    }
  };

  return (
    <>
      <Button kind="secondary" size="small" className="util-button" onClick={exportStats}>
        Export Stats
      </Button>
      <Button kind="secondary" size="small" className="util-button" onClick={importStats}>
        Import Stats
        <input
          type="file"
          accept=".json"
          ref={fileImportRef}
          style={{ display: "none" }}
          onChange={handleFileChange}
        />
      </Button>
    </>
  );
}

export default Sidebar;
