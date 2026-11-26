// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

import { useState, useEffect, useMemo } from "react";
import { v4 as uuidv4 } from "uuid";

import "./App.css";
import {
  DanteExecutionReport,
  DanteEngineStats,
  DanteStatsReport,
  WorkspaceReport,
  WorkspaceReportAnalysisManifest,
  fetchAnalysisManifest,
  fetchEngineStats,
  fetchTaskReport,
  fetchTaskStats,
  fetchWorkspaceReports,
} from "./api.tsx";
import Alert, { AlertType } from "./components/Alert.tsx";
import Sidebar from "./components/Sidebar.tsx";
import ReportBody from "./components/ReportBody.tsx";
import LinksBody from "./components/LinksBody.tsx";
import StatsBody from "./components/StatsBody.tsx";
import AnalysisBody from "./components/AnalysisBody.tsx";
import { blueprintViews } from "./extensions.generated";
import Header from "./components/Header.tsx";
import type { VisualizerTheme } from "./theme.ts";
import { buildTaskOccurrences, taskOccurrenceMatchesReport } from "./taskOccurrences.ts";

const TASK_REPORT_FETCH_ERROR = "failed to fetch task report";
const ANALYSIS_REFETCH_INTERVAL_MS = 15 * 1000;
const EMPTY_ENGINE_STATS: DanteEngineStats = {
  executedWorkflows: [],
  status: "unknown",
  lastAction: new Date(0).toISOString(),
  totalWorkflowsSubmitted: 0,
  totalWorkflowsErrored: 0,
  totalWorkflowsFinished: 0,
};

type AppProps = {
  theme: VisualizerTheme;
  setTheme: (theme: VisualizerTheme) => void;
};

function App(props: AppProps) {
  return <DanteReportVisualizer theme={props.theme} setTheme={props.setTheme} />;
}

function DanteReportVisualizer(props: AppProps) {
  const [danteReport, setDanteReport] = useState<DanteExecutionReport>({});
  const [danteStats, setDanteStats] = useState<DanteStatsReport>([]);
  const [engineStats, setEngineStats] = useState<DanteEngineStats>(EMPTY_ENGINE_STATS);
  // calling setFixedDanteReport causes us to stop fetching from the server
  const [fixedDanteReport, setFixedDanteReport] =
    useState<DanteExecutionReport | null>(null);
  const [fixedDanteStats, setFixedDanteStats] =
    useState<DanteStatsReport | null>(null);
  const [workspaceReports, setWorkspaceReports] = useState<WorkspaceReport[]>([]);
  const [selectedWorkspaceReport, setSelectedWorkspaceReport] = useState<string | null>(null);
  const [followLatestWorkspaceReport, setFollowLatestWorkspaceReport] = useState(true);
  const [workspaceReportsLoaded, setWorkspaceReportsLoaded] = useState(false);
  const [analysisManifest, setAnalysisManifest] =
    useState<WorkspaceReportAnalysisManifest | null>(null);
  const [analysisManifestReportID, setAnalysisManifestReportID] =
    useState<string | null>(null);
  const [analysisManifestLoading, setAnalysisManifestLoading] = useState(false);
  const [analysisRefetchKey, setAnalysisRefetchKey] = useState<string>("");

  const [selectedTask, selectTask] = useState<string>("");

  const [alertMsg, setAlertMsg] = useState<{
    type: AlertType;
    message: string;
  } | null>(null);
  const [taskReportFetchErrorDismissed, setTaskReportFetchErrorDismissed] =
    useState(false);
  const alert = (type: AlertType, message: string) => {
    if (message === TASK_REPORT_FETCH_ERROR && taskReportFetchErrorDismissed) {
      return;
    }
    setAlertMsg({ type: type, message: message });
  };
  const dismissAlert = () => {
    setAlertMsg((current) => {
      if (current?.message === TASK_REPORT_FETCH_ERROR) {
        setTaskReportFetchErrorDismissed(true);
      }
      return null;
    });
  };

  const [viewType, selectViewType] = useState<string>(blueprintViews.some(view => "#" + view.key === window.location.hash) ? window.location.hash.slice(1) : "logs");
  const preferredWorkspaceReportID = useMemo(
    () => preferredWorkspaceReport(workspaceReports)?.id ?? null,
    [workspaceReports],
  );

  useEffect(() => {
    const onHash = () => selectViewType(blueprintViews.some(view => "#" + view.key === window.location.hash) ? window.location.hash.slice(1) : "logs");
    window.addEventListener("hashchange", onHash);
    return () => window.removeEventListener("hashchange", onHash);
  }, []);

  // Call fetchTaskReport every time refetchKey is updated by the timer!
  //  or the user somehow injects a fixedDanteReport
  // Done with file refetch logic!

  // Handle file refetches
  // 1. On a timer, every 2 seconds
  const [refetchKey, setRefetchKey] = useState<string>("");
  const triggerRefetch = () => {
    setRefetchKey(uuidv4());
  };
  // Trigger a server-refetch every 2 seconds
  useEffect(() => {
    setTimeout(() => {
      triggerRefetch();
    }, 2 * 1000);
  }, [refetchKey]);

  // Analysis is a generated artifact rather than live task output. Poll it less
  // frequently and keep the current manifest mounted while checking for an
  // updated one so the embedded report does not flash and reload every 2 seconds.
  useEffect(() => {
    const timeout = setTimeout(() => {
      setAnalysisRefetchKey(uuidv4());
    }, ANALYSIS_REFETCH_INTERVAL_MS);
    return () => clearTimeout(timeout);
  }, [analysisRefetchKey]);

  useEffect(() => {
    fetchWorkspaceReports(
      (reports) => {
        setWorkspaceReports(reports);
        setWorkspaceReportsLoaded(true);
      },
      () => {
        setWorkspaceReportsLoaded(true);
      },
    );
  }, [refetchKey]);

  useEffect(() => {
    fetchEngineStats(
      (s: DanteEngineStats) => setEngineStats(s),
      (error) => console.debug("fetchEngineStats error", error),
    );
  }, [refetchKey]);

  useEffect(() => {
    const shouldFetchAnalysis =
      selectedWorkspaceReport != null && viewType === "analysis";
    if (!selectedWorkspaceReport || !shouldFetchAnalysis) {
      setAnalysisManifest(null);
      setAnalysisManifestReportID(null);
      setAnalysisManifestLoading(false);
      return;
    }

    const reportID = selectedWorkspaceReport;
    let ignore = false;

    setAnalysisManifestReportID(reportID);
    setAnalysisManifestLoading(true);
    fetchAnalysisManifest(
      reportID,
      (manifest) => {
        if (ignore) {
          return;
        }
        setAnalysisManifest(manifest);
        setAnalysisManifestReportID(reportID);
        setAnalysisManifestLoading(false);
        if (manifest != null) {
          setWorkspaceReports((reports) =>
            reports.map((report) =>
              report.id === reportID && !report.hasAnalysis
                ? { ...report, hasAnalysis: true }
                : report,
            ),
          );
        }
      },
      (error) => {
        if (ignore) {
          return;
        }
        console.debug("fetchAnalysisManifest error", error);
        setAnalysisManifest(null);
        setAnalysisManifestReportID(reportID);
        setAnalysisManifestLoading(false);
      },
    );

    return () => {
      ignore = true;
    };
  }, [
    analysisRefetchKey,
    selectedWorkspaceReport,
    viewType,
  ]);

  useEffect(() => {
    if (!workspaceReportsLoaded) {
      return;
    }
    if (workspaceReports.length === 0) {
      if (selectedWorkspaceReport != null) {
        setSelectedWorkspaceReport(null);
      }
      return;
    }

    const latestReportID = preferredWorkspaceReportID ?? workspaceReports[0].id;
    if (followLatestWorkspaceReport) {
      if (selectedWorkspaceReport !== latestReportID) {
        setSelectedWorkspaceReport(latestReportID);
      }
      return;
    }

    if (
      selectedWorkspaceReport == null ||
      !workspaceReports.some((report) => report.id === selectedWorkspaceReport)
    ) {
      setFollowLatestWorkspaceReport(true);
      if (selectedWorkspaceReport !== latestReportID) {
        setSelectedWorkspaceReport(latestReportID);
      }
    }
  }, [
    followLatestWorkspaceReport,
    preferredWorkspaceReportID,
    selectedWorkspaceReport,
    workspaceReports,
    workspaceReportsLoaded,
  ]);

  useEffect(() => {
    if (!workspaceReportsLoaded) {
      return;
    }
    if (workspaceReports.length > 0 && selectedWorkspaceReport == null) {
      return;
    }

    if (fixedDanteReport == null) {
      fetchTaskReport(
        (r: DanteExecutionReport) => {
          setDanteReport(r);
          setTaskReportFetchErrorDismissed(false);
          setAlertMsg((current) =>
            current?.message === TASK_REPORT_FETCH_ERROR ? null : current,
          );
        },
        () => {
          if (!taskReportFetchErrorDismissed) {
            setAlertMsg({ type: "error", message: TASK_REPORT_FETCH_ERROR });
          }
        },
        selectedWorkspaceReport,
      );
    }

    if (fixedDanteStats == null) {
      fetchTaskStats((s: DanteStatsReport) => setDanteStats(s), selectedWorkspaceReport);
    }
  }, [
    refetchKey,
    fixedDanteReport,
    fixedDanteStats,
    selectedWorkspaceReport,
    workspaceReports.length,
    workspaceReportsLoaded,
    taskReportFetchErrorDismissed,
  ]);

  const effectiveDanteReport = fixedDanteReport ?? danteReport;
  const effectiveDanteStats = fixedDanteStats ?? danteStats;
  const latestWorkspaceReportID = workspaceReports[0]?.id ?? null;
  const effectiveEngineStats = useMemo(
    () =>
      selectedWorkspaceReport == null || selectedWorkspaceReport === latestWorkspaceReportID
        ? engineStats
        : null,
    [engineStats, latestWorkspaceReportID, selectedWorkspaceReport],
  );
  const taskOccurrences = useMemo(
    () => buildTaskOccurrences(effectiveDanteReport, effectiveEngineStats),
    [effectiveDanteReport, effectiveEngineStats],
  );
  const selectedAnalysisManifest =
    analysisManifestReportID === selectedWorkspaceReport ? analysisManifest : null;
  const selectedAnalysisManifestLoading =
    analysisManifestReportID === selectedWorkspaceReport && analysisManifestLoading;

  useEffect(() => {
    if (!taskOccurrenceMatchesReport(selectedTask, effectiveDanteReport, taskOccurrences)) {
      selectTask("");
    }
  }, [effectiveDanteReport, selectedTask, taskOccurrences]);

  const activeExtension = blueprintViews.find(view => view.key === viewType);
  let body = <div></div>;
  switch (viewType) {
    case "logs":
      body = <ReportBody selectedTask={selectedTask} report={effectiveDanteReport} />;
      break;
    case "links":
      body = <LinksBody selectedTask={selectedTask} report={effectiveDanteReport} />;
      break;
    case "stats":
      body = <StatsBody selectedTask={selectedTask} stats={effectiveDanteStats} />;
      break;
    case "analysis":
      body = (
        <AnalysisBody
          workspaceReportID={selectedWorkspaceReport}
          manifest={selectedAnalysisManifest}
          manifestLoading={selectedAnalysisManifestLoading}
        />
      );
      break;
  }

  if (activeExtension) { const ExtensionView = activeExtension.Component; body = <ExtensionView />; }

  return (
    <div className={`app-container${activeExtension?.className ? " " + activeExtension.className : ""}`}>
      <Header
        currentView={viewType}
        selectView={(view) => { history.replaceState(null, "", blueprintViews.some(extension => extension.key === view) ? "#" + view : location.pathname); selectViewType(view); }}
        theme={props.theme}
        setTheme={props.setTheme}
      >
        <Alert
          type={alertMsg?.type ?? null}
          message={alertMsg?.message ?? null}
          setAlertMsg={dismissAlert}
        />
      </Header>
      <main className="main-content">
        {!activeExtension?.fullWidth && <Sidebar
          selectTask={(newTask: string) => {
            selectTask(newTask);
          }}
          setFixedDanteReport={setFixedDanteReport}
          setFixedDanteStats={setFixedDanteStats}
          currentTask={selectedTask}
          currentView={viewType}
          workspaceReports={workspaceReports}
          selectedWorkspaceReport={selectedWorkspaceReport}
          selectWorkspaceReport={(reportID: string) => {
            setFollowLatestWorkspaceReport(reportID === (preferredWorkspaceReportID ?? ""));
            setSelectedWorkspaceReport(reportID || null);
            setFixedDanteReport(null);
            setFixedDanteStats(null);
            setAnalysisManifest(null);
            setAnalysisManifestReportID(null);
            setAnalysisManifestLoading(false);
            setTaskReportFetchErrorDismissed(false);
            triggerRefetch();
          }}
          report={effectiveDanteReport}
          stats={effectiveDanteStats}
          engineStats={effectiveEngineStats}
          alert={alert}
        />}
        <div className="content-right">{body}</div>
      </main>
    </div>
  );
}

function preferredWorkspaceReport(reports: WorkspaceReport[]): WorkspaceReport | null {
  return (
    reports.find((report) => report.current) ??
    reports.find((report) => report.latest) ??
    reports.find((report) => report.hasLog || report.hasStats || report.hasAnalysis) ??
    reports[0] ??
    null
  );
}

export default App;
