// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

import type {
  DanteActionLog,
  DanteActionReport,
  DanteEngineStats,
  DanteExecutionReport,
} from "./api.tsx";

const OCCURRENCE_SEPARATOR = "::occurrence:";

export type TaskOccurrence = {
  id: string;
  taskName: string;
  occurrence: number;
  totalOccurrences: number;
  label: string;
};

export type TaskSelection = {
  taskName: string;
  occurrence: number | null;
};

type FlatTaskLog = {
  activity: string;
  action: DanteActionReport;
};

export function buildTaskOccurrences(
  report: DanteExecutionReport,
  engineStats: DanteEngineStats | null,
): TaskOccurrence[] {
  const workflowTasks = latestWorkflowTaskNames(engineStats).filter((taskName) => taskName !== "global");
  if (workflowTasks.length > 0) {
    return buildOccurrencesFromTaskNames(workflowTasks);
  }

  return buildOccurrencesFromReport(report);
}

export function parseTaskOccurrenceID(selectionID: string): TaskSelection {
  const separatorIndex = selectionID.lastIndexOf(OCCURRENCE_SEPARATOR);
  if (separatorIndex === -1) {
    return { taskName: selectionID, occurrence: null };
  }

  const taskName = selectionID.slice(0, separatorIndex);
  const occurrence = Number(selectionID.slice(separatorIndex + OCCURRENCE_SEPARATOR.length));
  if (!Number.isInteger(occurrence) || occurrence < 1 || taskName === "") {
    return { taskName: selectionID, occurrence: null };
  }

  return { taskName, occurrence };
}

export function taskOccurrenceMatchesReport(
  selectionID: string,
  report: DanteExecutionReport,
  occurrences: TaskOccurrence[],
): boolean {
  if (selectionID === "") {
    return true;
  }
  if (occurrences.some((occurrence) => occurrence.id === selectionID)) {
    return true;
  }
  return report[parseTaskOccurrenceID(selectionID).taskName] != null;
}

export function actionLogForTaskOccurrence(
  taskName: string,
  actionLog: DanteActionLog,
  occurrence: number | null,
): DanteActionLog {
  if (occurrence == null) {
    return actionLog;
  }

  const flat = flattenActionLogWithActivity(actionLog);
  if (!flat.some((entry) => isTaskRunStart(taskName, entry.action))) {
    return occurrence === 1 ? actionLog : {};
  }

  const selected: FlatTaskLog[] = [];
  let currentOccurrence = 0;
  for (const entry of flat) {
    if (isTaskRunStart(taskName, entry.action)) {
      currentOccurrence += 1;
    }
    if (currentOccurrence === occurrence) {
      selected.push(entry);
    }
  }

  return groupActionLog(selected);
}

export function flattenActionLog(actionLog: DanteActionLog): DanteActionReport[] {
  return flattenActionLogWithActivity(actionLog).map((entry) => entry.action);
}

function latestWorkflowTaskNames(engineStats: DanteEngineStats | null): string[] {
  const workflows = engineStats?.executedWorkflows ?? [];
  for (let index = workflows.length - 1; index >= 0; index -= 1) {
    const workflow = workflows[index];
    const tasks = workflow.tasks ?? [];
    if (tasks.length > 0) {
      return tasks.map((taskName) => String(taskName).trim()).filter((taskName) => taskName !== "");
    }
  }
  return [];
}

function buildOccurrencesFromTaskNames(taskNames: string[]): TaskOccurrence[] {
  const totals = new Map<string, number>();
  for (const taskName of taskNames) {
    totals.set(taskName, (totals.get(taskName) ?? 0) + 1);
  }

  const seen = new Map<string, number>();
  return taskNames.map((taskName) => {
    const occurrence = (seen.get(taskName) ?? 0) + 1;
    const totalOccurrences = totals.get(taskName) ?? 1;
    seen.set(taskName, occurrence);
    return {
      id: taskOccurrenceID(taskName, occurrence, totalOccurrences),
      taskName,
      occurrence,
      totalOccurrences,
      label: totalOccurrences > 1 ? `${taskName} #${occurrence}` : taskName,
    };
  });
}

function buildOccurrencesFromReport(report: DanteExecutionReport): TaskOccurrence[] {
  const starts = sortedReportTaskNames(report).flatMap((taskName) => {
    const actionLog = report[taskName]?.action_log ?? {};
    const runStarts = flattenActionLogWithActivity(actionLog)
      .filter((entry) => isTaskRunStart(taskName, entry.action))
      .map((entry) => ({ taskName, timestamp: entry.action.timestamp }));

    if (runStarts.length > 0) {
      return runStarts;
    }

    return [{ taskName, timestamp: report[taskName]?.started_at ?? "" }];
  });

  starts.sort((a, b) => {
    const startedAtOrder = compareReportDates(a.timestamp, b.timestamp);
    if (startedAtOrder !== 0) {
      return startedAtOrder;
    }
    return a.taskName.localeCompare(b.taskName);
  });

  return buildOccurrencesFromTaskNames(starts.map((start) => start.taskName));
}

function taskOccurrenceID(taskName: string, occurrence: number, totalOccurrences: number): string {
  if (totalOccurrences <= 1) {
    return taskName;
  }
  return `${taskName}${OCCURRENCE_SEPARATOR}${occurrence}`;
}

function sortedReportTaskNames(report: DanteExecutionReport): string[] {
  return Object.keys(report)
    .filter((taskName) => taskName !== "global")
    .sort((a, b) => {
      const startedAtOrder = compareReportDates(report[a]?.started_at, report[b]?.started_at);
      if (startedAtOrder !== 0) {
        return startedAtOrder;
      }
      return a.localeCompare(b);
    });
}

function flattenActionLogWithActivity(actionLog: DanteActionLog): FlatTaskLog[] {
  return Object.entries(actionLog)
    .flatMap(([activity, logs]) => logs.map((action) => ({ activity, action })))
    .sort((a, b) => compareReportDates(a.action.timestamp, b.action.timestamp));
}

function groupActionLog(entries: FlatTaskLog[]): DanteActionLog {
  const grouped: DanteActionLog = {};
  for (const entry of entries) {
    grouped[entry.activity] = grouped[entry.activity] ?? [];
    grouped[entry.activity].push(entry.action);
  }
  return grouped;
}

function isTaskRunStart(taskName: string, entry: DanteActionReport): boolean {
  return entry.message === `Running task ${taskName}`;
}

function compareReportDates(a: unknown, b: unknown): number {
  const aNanos = parseReportTimestampNanos(a);
  const bNanos = parseReportTimestampNanos(b);
  if (aNanos != null && bNanos != null) {
    if (aNanos < bNanos) {
      return -1;
    }
    if (aNanos > bNanos) {
      return 1;
    }
    return 0;
  }

  const aDate = parseReportDate(a);
  const bDate = parseReportDate(b);
  if (aDate == null && bDate == null) {
    return 0;
  }
  if (aDate == null) {
    return 1;
  }
  if (bDate == null) {
    return -1;
  }
  return aDate.getTime() - bDate.getTime();
}

function parseReportDate(value: unknown): Date | null {
  const rawValue = String(value ?? "").trim();
  if (rawValue === "") {
    return null;
  }

  const time = new Date(rawValue).getTime();
  if (!Number.isFinite(time) || time < Date.UTC(2000, 0, 1)) {
    return null;
  }

  return new Date(time);
}

function parseReportTimestampNanos(value: unknown): bigint | null {
  const rawValue = String(value ?? "").trim();
  if (rawValue === "" || parseReportDate(rawValue) == null) {
    return null;
  }

  const match = rawValue.match(
    /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.(\d{1,9})\d*)?(Z|([+-])(\d{2}):(\d{2}))$/,
  );
  if (match == null) {
    return null;
  }

  const [, year, month, day, hour, minute, second, fractional = "", , offsetSign, offsetHour, offsetMinute] = match;
  const utcSecondMs = Date.UTC(
    Number(year),
    Number(month) - 1,
    Number(day),
    Number(hour),
    Number(minute),
    Number(second),
  );
  if (!Number.isFinite(utcSecondMs)) {
    return null;
  }

  let offsetMinutes = 0;
  if (offsetSign != null && offsetHour != null && offsetMinute != null) {
    offsetMinutes = (Number(offsetHour) * 60 + Number(offsetMinute)) * (offsetSign === "+" ? 1 : -1);
  }

  const epochSeconds = Math.trunc((utcSecondMs - offsetMinutes * 60 * 1000) / 1000);
  const nanos = BigInt((fractional || "0").padEnd(9, "0"));
  return BigInt(epochSeconds) * 1_000_000_000n + nanos;
}
