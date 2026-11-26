// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

import { useState, useEffect } from "react";
import logo from "../assets/dante_logo.png";
import { Badge, Switch } from "@nvidia/foundations-react-core";
import { v4 as uuidv4 } from "uuid";

import { DanteEngineStats, fetchEngineStats } from "../api.tsx";
import type { VisualizerTheme } from "../theme.ts";

import { blueprintViews, blueprintLinks } from "../extensions.generated";

type ViewKey = string;

const viewTabs: Array<{ key: ViewKey; label: string }> = [
  { key: "logs", label: "Logs" },
  { key: "stats", label: "Stats" },
  { key: "links", label: "Links" },
  { key: "analysis", label: "Analysis" },
  ...blueprintViews.map(({ key, label }) => ({ key, label })),
];

function StatusSegment() {
  const [engineStats, setEngineStats] = useState<DanteEngineStats>({
    executedWorkflows: [],
    status: "running",
    lastAction: new Date(0).toLocaleDateString("en-US"),
    totalWorkflowsSubmitted: 0,
    totalWorkflowsErrored: 0,
    totalWorkflowsFinished: 0,
  });
  const [refetchKey, setRefetchKey] = useState<string>("");

  useEffect(() => {
    setTimeout(() => {
      setRefetchKey(uuidv4());
    }, 2 * 1000);
  }, [refetchKey]);

  useEffect(() => {
    fetchEngineStats(
      (s: DanteEngineStats) => setEngineStats(s),
      () => {},
    );
  }, [refetchKey]);

  let statusBadge;
  switch (engineStats.status) {
    case "running":
      statusBadge = (
        <div className="running-status-pill" role="status" aria-label="DANTE engine running">
          <span className="running-status-orbit" aria-hidden="true">
            <span className="running-status-core" />
          </span>
          <span>Running</span>
        </div>
      );
      break;
    case "idle":
      statusBadge = (
        <Badge color="blue" kind="solid">
          Idle
        </Badge>
      );
      break;
    case "stuck":
      statusBadge = (
        <Badge color="red" kind="solid">
          Stuck
        </Badge>
      );
      break;
    default:
      statusBadge = (
        <Badge color="gray" kind="solid">
          Unknown
        </Badge>
      );
  }

  return (
    <div className="header-status">
      <div className="header-status-item">{statusBadge}</div>
      <div className="header-status-item">
        <span style={{ color: "var(--text-color-secondary)" }}>Submitted:</span>
        <strong>{engineStats.totalWorkflowsSubmitted}</strong>
      </div>
      <div className="header-status-item">
        <span style={{ color: "var(--text-color-secondary)" }}>Finished:</span>
        <strong>{engineStats.totalWorkflowsFinished}</strong>
      </div>
      {engineStats.totalWorkflowsErrored > 0 && (
        <div className="header-status-item">
          <span style={{ color: "var(--text-color-feedback-danger)" }}>Errored:</span>
          <strong style={{ color: "var(--text-color-feedback-danger)" }}>
            {engineStats.totalWorkflowsErrored}
          </strong>
        </div>
      )}
    </div>
  );
}

interface HeaderProps {
  children: React.ReactNode;
  currentView: string;
  selectView: (viewType: string) => void;
  theme: VisualizerTheme;
  setTheme: (theme: VisualizerTheme) => void;
}

function Header(props: HeaderProps) {
  return (
    <div className="header-bar">
      <div className="app-bar">
        <div className="header-left">
          <img className="brand-logo" src={logo} alt="Dante" />
          <nav className="view-tabs" aria-label="Report views">
            {viewTabs.map((tab) => (
              <button
                key={tab.key}
                type="button"
                className={`view-tab ${props.currentView === tab.key ? "active" : ""}`}
                onClick={() => props.selectView(tab.key)}
                role="tab"
                aria-selected={props.currentView === tab.key}
              >
                {tab.label}
              </button>
            ))}
            {blueprintLinks.map(link => <a key={link.href} className="view-tab" href={link.href}>{link.label}</a>)}
          </nav>
        </div>
        <div className="header-center">{props.children}</div>
        <div className="header-right">
          <Switch
            size="small"
            checked={props.theme === "dark"}
            onCheckedChange={(checked: boolean) => props.setTheme(checked ? "dark" : "light")}
            slotLabel={props.theme === "dark" ? "Dark" : "Light"}
            labelSide="start"
            attributes={{
              SwitchInput: {
                "aria-label": "Toggle dark mode",
              },
            }}
          />
          {!blueprintViews.some(view => view.key === props.currentView && view.fullWidth) && <StatusSegment />}
        </div>
      </div>
    </div>
  );
}

export default Header;
