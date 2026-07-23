// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

import { Text } from "@nvidia/foundations-react-core";

import { DanteExecutionReport, DanteTaskReport, DanteLink } from "../api.tsx";

type BodyProps = {
  selectedTask: string;
  report: DanteExecutionReport;
};

function Body(props: BodyProps) {
  const links = getVisibleLinks(props.report);

  if (links.length === 0) {
    return (
      <div className="empty-state">
        <div className="empty-state-icon">&#128279;</div>
        <Text kind="title/sm">No Links</Text>
        <Text kind="body/regular/md" style={{ color: "var(--text-color-secondary)" }}>
          This report has no associated links.
        </Text>
      </div>
    );
  }

  return (
    <div style={{ display: "flex", flexDirection: "column", gap: 8 }}>
      <Text kind="body/regular/sm" style={{ color: "var(--text-color-secondary)", marginBottom: 4 }}>
        {links.length} link{links.length !== 1 ? "s" : ""}
      </Text>
      {links.map((link) => (
        <div key={`${link.name}:${link.url}`} className="link-card">
          <span className="link-card-title">{linkTitle(link)}</span>
          <a className="link-card-url" href={link.url} target="_blank" rel="noopener noreferrer">
            {link.url}
          </a>
        </div>
      ))}
    </div>
  );
}

function getVisibleLinks(report: DanteExecutionReport): DanteLink[] {
  // The Links view is intentionally workflow-wide. Operators should see every
  // published URL in one place without selecting the task that emitted it.
  let links = getLinks(report["global"]);
  links = links.concat(getAllTaskLinks(report));
  return dedupeLinks(links);
}

function getAllTaskLinks(report: DanteExecutionReport): DanteLink[] {
  return Object.entries(report)
    .filter(([taskName]) => taskName !== "global")
    .flatMap(([, task]) => getLinks(task));
}

function getLinks(task: DanteTaskReport): DanteLink[] {
  if (task === undefined) return [];
  if (!task["links"]) return [];
  return task["links"];
}

function linkTitle(link: DanteLink): string {
  return link.description || link.name;
}

function dedupeLinks(links: DanteLink[]): DanteLink[] {
  const deduped: DanteLink[] = [];
  const seen = new Map<string, number>();

  for (const link of links) {
    const key = linkDedupeKey(link);
    const existingIndex = seen.get(key);

    if (existingIndex === undefined) {
      seen.set(key, deduped.length);
      deduped.push(link);
      continue;
    }

    // OpenClaw dashboard links can be published once with a token fragment and
    // again as the plain dashboard URL by a later validation task. Keep the
    // tokenized URL because it is the directly usable operator link.
    if (!hasURLToken(deduped[existingIndex]) && hasURLToken(link)) {
      deduped[existingIndex] = link;
    }
  }

  return deduped;
}

function linkDedupeKey(link: DanteLink): string {
  return `${linkTitle(link)}:${urlWithoutFragment(link.url)}`;
}

function urlWithoutFragment(url: string): string {
  try {
    const parsed = new URL(url);
    parsed.hash = "";
    return parsed.toString();
  } catch {
    return url.split("#", 1)[0];
  }
}

function hasURLToken(link: DanteLink): boolean {
  try {
    return new URL(link.url).hash.includes("token=");
  } catch {
    return link.url.includes("#token=");
  }
}

export default Body;
