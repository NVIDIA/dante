// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

import { LogLevelName } from "./logs.ts"; 

export type DanteExecutionReport = Record<string, DanteTaskReport>;

export type DanteTaskReport = {
  target_host?: string;
  started_at: string;
  action_log: DanteActionLog;
  links: DanteLink[];
};

export type DanteLink = {
  name: string;
  url: string;
  description: string;
};

export type DanteActionLog = Record<string, DanteActionReport[]>;

export type DanteActionReport = {
  level: LogLevelName;
  timestamp: string;
  message: string;
};

function fetchTaskReport(
  setReport: (report: DanteExecutionReport) => void,
  setError: (error: string) => void,
  workspaceReportID?: string | null,
) {
  fetch(withWorkspaceReport("/task-report.json", workspaceReportID))
    .then((response) => response.json())
    .then((responseJson) => {
      setReport(responseJson);
    })
    .catch((error) => {
      setError(error);
    });
}

function retryTasks(
  tasks: string[],
  setSuccess: () => void,
  setError: (error: string) => void,
) {
  fetch("/api/tasks/retry", {
    method: "POST",
    body: JSON.stringify({ tasks: tasks }),
  })
    .then((resp) => {
      if (resp.ok) {
        setSuccess();
      } else {
        setError("Failed to retry tasks");
      }
    })
    .catch((error) => {
      setError(error);
    });
}

export type DanteStatsReport = Array<DanteHistogramEntry | DanteGaugeEntry | DanteStatsGeneric>;

export interface DanteStatsGeneric {
  name: string;
  description: string;
  unit: string;
  type: string;
  attributes?: Record<string, string | number | boolean>;
}

export interface DanteHistogramEntry extends DanteStatsGeneric {
  sum: number;
  min: number;
  max: number;
  avg: number;
  buckets: Array<string>;
  counts: Array<number>;
}

export interface DanteCounterEntry extends DanteStatsGeneric {
  sum: number;
}

export interface DanteGaugeEntry extends DanteStatsGeneric {
  value: number;
}

function fetchTaskStats(
  setStats: (stats: DanteStatsReport) => void,
  workspaceReportID?: string | null,
) {
  fetch(withWorkspaceReport("/stats.json", workspaceReportID))
    .then(async (response): Promise<DanteStatsReport> => {
      if (!response.ok) {
        // Stats are optional and can legitimately be unavailable before any
        // task publishes metrics. Keep the visualizer usable without raising a
        // global error banner on every polling interval.
        return [];
      }
      const text = (await response.text()).trim();
      if (text === "") {
        return [];
      }
      const parsed = JSON.parse(text);
      return Array.isArray(parsed) ? parsed : [];
    })
    .then((responseJson) => {
      setStats(responseJson);
    })
    .catch((error) => {
      // Avoid a persistent "unable to find stats" banner when live stats are
      // temporarily absent or not yet initialized. Bad imported stats files are
      // still reported by the import path in Sidebar.tsx.
      console.debug("Ignoring unavailable live task stats", error);
      setStats([]);
    });
}

export type WorkspaceReport = {
  id: string;
  label: string;
  hasLog: boolean;
  hasStats: boolean;
  hasAnalysis: boolean;
  latest: boolean;
  current: boolean;
};

export type WorkspaceReportAnalysisManifest = {
  title?: string;
  type?: string;
  html?: string;
  source?: string;
  created_at?: string;
};

function fetchWorkspaceReports(
  setReports: (reports: WorkspaceReport[]) => void,
  setError: (error: string) => void,
) {
  fetch("/api/workspace-reports")
    .then((response) => {
      if (!response.ok) {
        throw new Error("failed to fetch workspace reports");
      }
      return response.json();
    })
    .then((responseJson) => {
      setReports(Array.isArray(responseJson) ? responseJson : []);
    })
    .catch((error) => {
      setError(String(error));
    });
}

function withWorkspaceReport(path: string, workspaceReportID?: string | null): string {
  if (!workspaceReportID) {
    return path;
  }
  const params = new URLSearchParams({ workspace_report: workspaceReportID });
  return `${path}?${params.toString()}`;
}

function workspaceReportArtifactURL(workspaceReportID: string, artifactPath: string): string {
  const params = new URLSearchParams({
    workspace_report: workspaceReportID,
    path: artifactPath,
  });
  return `/api/workspace-reports/artifact?${params.toString()}`;
}

function fetchAnalysisManifest(
  workspaceReportID: string,
  setManifest: (manifest: WorkspaceReportAnalysisManifest | null) => void,
  setError: (error: string) => void,
) {
  fetch(workspaceReportArtifactURL(workspaceReportID, "analysis/manifest.json"))
    .then((response) => {
      if (response.status === 404) {
        return null;
      }
      if (!response.ok) {
        throw new Error("failed to fetch analysis manifest");
      }
      return response.json();
    })
    .then((responseJson) => {
      setManifest(responseJson && typeof responseJson === "object" ? responseJson : null);
    })
    .catch((error) => {
      setError(String(error));
      setManifest(null);
    });
}

export interface DanteEngineStats {
  executedWorkflows: DanteWorkflowStats[];

  totalWorkflowsSubmitted: number;
  totalWorkflowsFinished: number;
  totalWorkflowsErrored: number;

  lastAction: string;
  status: string;
}

export interface DanteWorkflowStats {
  tasks?: string[];
  complete?: boolean;
  result?: string | null;
}

function fetchEngineStats(
  setEngineStats: (stats: DanteEngineStats) => void,
  setError: (error: string) => void,
) {
  fetch("/api/engine/status")
    .then((response) => response.json())
    .then((responseJson) => {
      setEngineStats(responseJson);
    })
    .catch((error) => {
      setError(error);
    });
}

export {
  fetchTaskReport,
  retryTasks,
  fetchTaskStats,
  fetchEngineStats,
  fetchWorkspaceReports,
  fetchAnalysisManifest,
  workspaceReportArtifactURL,
};
