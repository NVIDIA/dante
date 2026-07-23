// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

import { Text } from "@nvidia/foundations-react-core";

import {
  WorkspaceReportAnalysisManifest,
  workspaceReportArtifactURL,
} from "../api.tsx";

type BodyProps = {
  workspaceReportID: string | null;
  manifest: WorkspaceReportAnalysisManifest | null;
  manifestLoading: boolean;
};

function Body(props: BodyProps) {
  if (!props.workspaceReportID) {
    return (
      <div className="empty-state">
        <div className="empty-state-icon">&#9635;</div>
        <Text kind="title/sm">No Analysis</Text>
        <Text kind="body/regular/md" style={{ color: "var(--text-color-secondary)" }}>
          Select a workspace report to view generated analysis.
        </Text>
      </div>
    );
  }

  if (props.manifest == null && props.manifestLoading) {
    return (
      <div className="empty-state">
        <div className="empty-state-icon">&#9635;</div>
        <Text kind="title/sm">Loading Analysis</Text>
        <Text kind="body/regular/md" style={{ color: "var(--text-color-secondary)" }}>
          Loading analysis for the selected report.
        </Text>
      </div>
    );
  }

  if (props.manifest == null) {
    return (
      <div className="empty-state">
        <div className="empty-state-icon">&#9635;</div>
        <Text kind="title/sm">No Analysis</Text>
        <Text kind="body/regular/md" style={{ color: "var(--text-color-secondary)" }}>
          The selected report analysis manifest could not be loaded.
        </Text>
      </div>
    );
  }

  const title = safeDisplayText(props.manifest?.title) || "Run Analysis";
  const htmlPath = analysisHTMLPath(props.manifest?.html);
  const htmlURL = workspaceReportArtifactURL(props.workspaceReportID, htmlPath);
  const details = [
    safeDisplayText(props.manifest?.source),
    safeDisplayText(props.manifest?.created_at),
  ]
    .filter((value) => value !== "")
    .join(" | ");

  return (
    <div className="analysis-view">
      <div className="analysis-toolbar">
        <div className="analysis-title-block">
          <Text kind="title/sm">{title}</Text>
          {details && (
            <Text kind="body/regular/sm" style={{ color: "var(--text-color-secondary)" }}>
              {details}
            </Text>
          )}
        </div>
        <a className="analysis-open-link" href={htmlURL} target="_blank" rel="noopener noreferrer">
          Open
        </a>
      </div>
      <iframe
        key={htmlURL}
        className="analysis-frame"
        title={title}
        sandbox=""
        src={htmlURL}
      />
    </div>
  );
}

function analysisHTMLPath(manifestHTML?: string): string {
  const trimmed = (manifestHTML ?? "").trim();
  if (trimmed === "") {
    return "analysis/perf-summary.html";
  }
  if (trimmed.startsWith("analysis/")) {
    return trimmed;
  }
  return `analysis/${trimmed}`;
}

function safeDisplayText(value?: string): string {
  return (value ?? "").trim();
}

export default Body;
