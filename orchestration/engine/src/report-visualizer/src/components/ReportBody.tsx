// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

import React, { useState, useMemo } from "react";
import {
  Table,
  Select,
  TextInput,
  Text,
  TableRowDefinition,
} from "@nvidia/foundations-react-core";
import { ChevronUp, ChevronDown } from "lucide-react";

import {
  DanteExecutionReport,
  DanteTaskReport,
  DanteActionReport,
} from "../api.tsx";
import { LogLevelName, LogLevels } from "../logs.ts";
import { actionLogForTaskOccurrence, parseTaskOccurrenceID } from "../taskOccurrences.ts";

type BodyProps = {
  selectedTask: string;
  report: DanteExecutionReport;
};

function Body(props: BodyProps) {
  const [activityFilter, setActivityFilter] = useState<string>("");
  const [levelFilter, setLevelFilter] = useState<number | undefined>(
    LogLevels["ALL"].level,
  );
  const [messageFilter, setMessageFilter] = useState<string>("");

  const [selectedSort, setSelectedSort] = useState<string>("timestamp");
  const [sortAsc, setSortAsc] = useState<boolean>(false);

  const firstTime = useMemo(() => {
    let ft = "";
    for (const task of Object.keys(props.report)) {
      const startedAt = props.report[task]?.started_at;
      if (!startedAt) continue;
      if (ft === "" || ft > startedAt) {
        ft = startedAt;
      }
    }
    return ft;
  }, [props.report]);
  const messageRe = useMemo(
    () => buildOptionalRegex(messageFilter),
    [messageFilter],
  );

  const selection = parseTaskOccurrenceID(props.selectedTask);
  const selectedTaskName = selection.taskName;
  const selectedTaskLabel = selection.occurrence == null
    ? selectedTaskName
    : `${selectedTaskName} #${selection.occurrence}`;

  // Empty state - no task selected or task not in report
  if (!(selectedTaskName in props.report)) {
    return (
      <div className="empty-state">
        <div className="empty-state-icon">&#9776;</div>
        <Text kind="title/sm">No Task Selected</Text>
        <Text kind="body/regular/md" style={{ color: "var(--text-color-secondary)" }}>
          Select a task from the sidebar to view its execution logs.
        </Text>
      </div>
    );
  }

  const task = props.report[selectedTaskName];

  // Task exists but has no log data
  if (!task?.action_log) {
    return (
      <div className="empty-state">
        <div className="empty-state-icon">&#9776;</div>
        <Text kind="title/sm">{selectedTaskLabel}</Text>
        <Text kind="body/regular/md" style={{ color: "var(--text-color-secondary)" }}>
          This task has no log entries yet.
        </Text>
      </div>
    );
  }

  const actionLog = actionLogForTaskOccurrence(
    selectedTaskName,
    task.action_log,
    selection.occurrence,
  );
  const selectedTask: DanteTaskReport = { ...task, action_log: actionLog };
  const actions = Object.keys(actionLog);
  const logLevelOptions = Object.keys(LogLevels);

  const activityQuery = activityFilter.trim().toLowerCase();

  const items = convertActionLogToTableItems(
    selectedTask,
    actions,
    activityQuery,
    levelFilter,
    messageRe,
    selectedSort,
    sortAsc,
    firstTime,
  );

  const toggleSort = () => {
    setSelectedSort("timestamp");
    setSortAsc(!sortAsc);
  };

  const tsSortColor = selectedSort === "timestamp" ? "var(--text-color-feedback-success)" : "var(--text-color-secondary)";
  const tsSortIcon = sortAsc ? (
    <ChevronUp onClick={toggleSort} />
  ) : (
    <ChevronDown onClick={toggleSort} />
  );

  return (
    <div>
      {/* Filter bar */}
      <div className="filter-bar">
        <div className="filter-group">
          <label>Activity</label>
          <TextInput
            onChange={(e: React.ChangeEvent<HTMLInputElement>) =>
              setActivityFilter(e.target.value)
            }
            type="text"
            id="activityFilter"
            placeholder="Search..."
            size="small"
          />
        </div>
        <div className="filter-group" style={{ flex: "0 0 auto", minWidth: 140 }}>
          <label>Level</label>
          <Select
            items={logLevelOptions}
            defaultValue="ALL"
            onValueChange={(v: string) => {
              setLevelFilter(LogLevels[v as LogLevelName]?.level);
            }}
            size="small"
          />
        </div>
        <div className="filter-group">
          <label>Message</label>
          <TextInput
            onChange={(e: React.ChangeEvent<HTMLInputElement>) =>
              setMessageFilter(e.target.value)
            }
            type="text"
            id="messageFilter"
            placeholder="Regex..."
            size="small"
          />
        </div>
      </div>

      {/* Results summary */}
      <div style={{ marginBottom: 8, fontSize: "0.75rem", color: "var(--text-color-secondary)" }}>
        {items.length} log {items.length === 1 ? "entry" : "entries"}
      </div>

      {/* Log table */}
      <Table
        layout="auto"
        className="report-table"
        align="left"
        columns={[
          { children: "#" },
          {
            children: (
              <span style={{ display: "inline-flex", alignItems: "center", gap: 4, cursor: "pointer", color: tsSortColor }}
                onClick={toggleSort}
              >
                Timestamp {tsSortIcon}
              </span>
            ),
          },
          { children: "Activity" },
          { children: "Level" },
          { children: "Message" },
        ]}
        rows={items}
      />
    </div>
  );
}

function convertActionLogToTableItems(
  task: DanteTaskReport,
  actions: string[],
  activityQuery: string,
  levelFilter: number | undefined,
  messageRe: RegExp | undefined,
  selectedSort: string,
  sortAsc: boolean,
  firstTime: string,
): TableRowDefinition[] {
  let i = 0;
  const items: (TableRowDefinition & { nid: number })[] = [];

  const flat: { activity: string; action: DanteActionReport }[] = [];
  for (const activity of actions) {
    const logs = task.action_log[activity];
    for (const log of logs) {
      flat.push({ activity: activity, action: log });
    }
  }

  flat.sort((a, b) => {
    if (a.action.timestamp < b.action.timestamp) return -1;
    return 1;
  });

  for (const log of flat) {
    const level = LogLevels[log.action.level]?.level ?? 0;
    const activityMatches =
      activityQuery === "" ||
      log.activity.toLowerCase().includes(activityQuery);
    const messageMatches =
      messageRe === undefined || messageRe.test(log.action.message);

    if (
      activityMatches &&
      messageMatches &&
      (level === levelFilter || levelFilter == undefined)
    ) {
      items.push({
        id: i.toString(),
        nid: i,
        cells: [
          { children: <span style={{ color: "var(--text-color-secondary)", fontSize: "0.75rem" }}>{i}</span> },
          { children: <span style={{ whiteSpace: "nowrap" }}>{formatTimestamp(firstTime, log.action.timestamp)}</span> },
          { children: <span style={{ fontFamily: "monospace", fontSize: "0.8125rem" }}>{log.activity}</span> },
          { children: <LogLevelBadge level={log.action.level} /> },
          { children: <span className="message-cell">{log.action.message}</span> },
        ],
      });
    }
    i++;
  }

  switch (selectedSort) {
    case "timestamp":
      items.sort((a, b) => {
        if (a.nid < b.nid) return sortAsc ? -1 : 1;
        return sortAsc ? 1 : -1;
      });
  }
  return items as TableRowDefinition[];
}

function buildOptionalRegex(pattern: string): RegExp | undefined {
  if (pattern === "") return undefined;
  try {
    return new RegExp(pattern, "");
  } catch {
    return /a^/;
  }
}

function LogLevelBadge({ level }: { level: LogLevelName }) {
  const classMap: Record<string, string> = {
    DEBUG: "log-level-badge debug",
    NOTICE: "log-level-badge notice",
    INFO: "log-level-badge info",
    WARN: "log-level-badge warn",
    ERROR: "log-level-badge error",
  };
  return <span className={classMap[level] || "log-level-badge"}>{level}</span>;
}

function formatTimestamp(firstTs: string, base: string): string {
  if (!base) return "—";
  let first = 0;
  if (firstTs && firstTs !== "") {
    first = new Date(firstTs).getTime();
  }
  const past = new Date(base).getTime();
  if (isNaN(first) || isNaN(past)) return "—";
  const diff = Math.floor(past - first);

  if (diff < 1000) {
    return `+${diff}ms`;
  } else if (diff < 60 * 1000) {
    return `+${Math.floor(diff / 1000)}s`;
  } else if (diff < 60 * 60 * 1000) {
    const minutes = Math.floor(diff / (60 * 1000));
    const secs = Math.floor((diff % (60 * 1000)) / 1000);
    return `+${minutes}m ${secs}s`;
  } else if (diff < 24 * 60 * 60 * 1000) {
    const hours = Math.floor(diff / (60 * 60 * 1000));
    const mins = Math.floor((diff % (60 * 60 * 1000)) / (60 * 1000));
    return `+${hours}h ${mins}m`;
  } else {
    const days = Math.floor(diff / (24 * 60 * 60 * 1000));
    return `+${days}d`;
  }
}

export default Body;
