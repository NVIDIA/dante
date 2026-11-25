// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

import React, { useState } from "react";
import { Table, TextInput, Text } from "@nvidia/foundations-react-core";

import {
  DanteCounterEntry,
  DanteStatsReport,
  DanteHistogramEntry,
} from "../api.tsx";
import { blueprintStatsPanels } from "../extensions.generated";

const DECIMAL_WIDTH = 4;

type BodyProps = {
  selectedTask: string;
  stats: DanteStatsReport;
};

function Body(props: BodyProps) {
  const [nameFilter, setNameFilter] = useState<string>("");
  const [descriptionFilter, setDescriptionFilter] = useState<string>("");
  const extensionPanels = blueprintStatsPanels.filter(panel => props.stats.some(stat => stat.name.startsWith(panel.metricPrefix)));

  const nameRe: RegExp = new RegExp(nameFilter, "");
  const descRe: RegExp = new RegExp(descriptionFilter, "");

  const histograms = [];
  const counters = [];

  for (const stat of props.stats) {
    if (
      stat.name.search(nameRe) === -1 ||
      stat.description.search(descRe) === -1
    ) {
      continue;
    }
    switch (stat.type) {
      case "histogram": {
        const h: DanteHistogramEntry = stat as DanteHistogramEntry;
        histograms.push({
          id: h.name,
          cells: [
            { children: <span style={{ fontFamily: "monospace", fontSize: "0.8125rem" }}>{h.name}</span> },
            { children: h.description },
            { children: h.min.toFixed(DECIMAL_WIDTH) },
            { children: h.max.toFixed(DECIMAL_WIDTH) },
            { children: h.avg.toFixed(DECIMAL_WIDTH) },
            { children: h.counts.reduce((acc, v) => acc + v, 0) },
            {
              children: (
                <span style={{ fontFamily: "monospace", fontSize: "0.75rem" }}>
                  {h.buckets.map((e, i) => `${e}: ${h.counts[i]}`).join("; ")}
                </span>
              ),
            },
          ],
        });
        break;
      }
      case "counter": {
        const c: DanteCounterEntry = stat as DanteCounterEntry;
        counters.push({
          id: c.name,
          cells: [
            { children: <span style={{ fontFamily: "monospace", fontSize: "0.8125rem" }}>{c.name}</span> },
            { children: c.description },
            { children: <strong>{c.sum}</strong> },
          ],
        });
        break;
      }
    }
  }

  histograms.sort((a, b) => a.id.localeCompare(b.id));
  counters.sort((a, b) => a.id.localeCompare(b.id));

  return (
    <div>
      {extensionPanels.map(({ key, Component }) => <Component key={key} stats={props.stats} />)}

      {/* Filter bar */}
      <div className="filter-bar">
        <div className="filter-group">
          <label>Name</label>
          <TextInput
            onChange={(e: React.ChangeEvent<HTMLInputElement>) => setNameFilter(e.target.value)}
            type="text"
            id="nameFilter"
            placeholder="Filter..."
            size="small"
          />
        </div>
        <div className="filter-group">
          <label>Description</label>
          <TextInput
            onChange={(e: React.ChangeEvent<HTMLInputElement>) => setDescriptionFilter(e.target.value)}
            type="text"
            id="descriptionFilter"
            placeholder="Filter..."
            size="small"
          />
        </div>
      </div>

      {/* Histograms */}
      <div className="stats-section">
        <Text kind="title/sm" className="stats-section-header">
          Histograms
          <span style={{ fontSize: "0.75rem", fontWeight: 400, color: "var(--text-color-secondary)", marginLeft: 8 }}>
            ({histograms.length})
          </span>
        </Text>
        {histograms.length === 0 ? (
          <div className="empty-state" style={{ padding: "24px" }}>
            <Text kind="body/regular/md" style={{ color: "var(--text-color-secondary)" }}>
              No histograms match the current filters.
            </Text>
          </div>
        ) : (
          <Table
            layout="auto"
            align="left"
            columns={[
              { children: "Name" },
              { children: "Description" },
              { children: "Min" },
              { children: "Max" },
              { children: "Mean" },
              { children: "Count" },
              { children: "Buckets" },
            ]}
            rows={histograms}
          />
        )}
      </div>

      {/* Counters */}
      <div className="stats-section">
        <Text kind="title/sm" className="stats-section-header">
          Counters
          <span style={{ fontSize: "0.75rem", fontWeight: 400, color: "var(--text-color-secondary)", marginLeft: 8 }}>
            ({counters.length})
          </span>
        </Text>
        {counters.length === 0 ? (
          <div className="empty-state" style={{ padding: "24px" }}>
            <Text kind="body/regular/md" style={{ color: "var(--text-color-secondary)" }}>
              No counters match the current filters.
            </Text>
          </div>
        ) : (
          <Table
            layout="auto"
            align="left"
            columns={[
              { children: "Name" },
              { children: "Description" },
              { children: "Count" },
            ]}
            rows={counters}
          />
        )}
      </div>
    </div>
  );
}

export default Body;
