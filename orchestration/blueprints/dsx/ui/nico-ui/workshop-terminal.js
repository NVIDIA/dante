// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
(() => {
  "use strict";
  const pane = document.querySelector("main");
  const query = new URLSearchParams(location.search);
  const selection = { deployment: query.get("deployment"), component: query.get("component") };
  async function request(path, options) {
    const result = await fetch(path, { cache: "no-store", redirect: "error", mode: "same-origin", ...options });
    const body = await result.json();
    if (!result.ok) throw new Error(body.error || "The workshop terminal service is unavailable.");
    return body;
  }

  window.NICO_TERMINAL.openWorkshop(pane, async () => {
    if (!selection.deployment || !selection.component) throw new Error("Select a running container in the workshop rack.");
    const { csrfToken } = await request("./config");
    const session = await request("./sessions", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-Workshop-Terminal-CSRF": csrfToken },
      body: JSON.stringify(selection)
    });
    const title = [session.host, session.chassis, session.role].filter(Boolean).join(" · ");
    document.title = title;
    pane.querySelector("h1").textContent = title;
    const endpoint = new URL(session.websocketPath, location.origin);
    if (endpoint.origin !== location.origin) throw new Error("Invalid terminal endpoint.");
    endpoint.protocol = location.protocol === "https:" ? "wss:" : "ws:";
    return new WebSocket(endpoint, ["dsx-workshop-terminal", session.ticket]);
  });
})();
