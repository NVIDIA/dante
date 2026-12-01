// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(function () {
  "use strict";
  let active = null;

  function createSession(pane, instance, config, onClose) {
    const status = pane.querySelector('[role="status"]');
    const container = pane.querySelector(".instance-terminal-screen");
    const reconnect = pane.querySelector("[data-terminal-reconnect]");
    let ws = null;
    let term = null;
    let observer = null;
    let closed = false;
    let generation = 0;

    function disconnect() {
      generation += 1;
      observer?.disconnect();
      observer = null;
      if (ws) {
        if (ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ type: "disconnect" }));
        ws.close();
        ws = null;
      }
      term?.dispose();
      term = null;
    }

    function dispose() {
      if (closed) return;
      closed = true;
      disconnect();
    }

    async function connect() {
      disconnect();
      const current = generation;
      status.textContent = "Connecting…";
      pane.dataset.connection = "connecting";
      reconnect.disabled = true;
      term = new window.Terminal({
        cursorBlink: true, fontSize: 14, fontFamily: 'ui-monospace, "SFMono-Regular", Consolas, monospace',
        scrollback: 3000, screenReaderMode: true,
        theme: { background: "#101416", foreground: "#e8edf0", cursor: "#76b900", selectionBackground: "#344529" }
      });
      const terminal = term;
      const fit = new window.FitAddon.FitAddon();
      terminal.loadAddon(fit);
      terminal.open(container);
      fit.fit();
      terminal.options.disableStdin = true;
      let socket;
      try {
        if (config.openTicketedSocket) {
          socket = await config.openTicketedSocket();
          if (closed || generation !== current) { socket.close(); return; }
        } else {
          const endpoint = new URL(config.terminalPath || "./terminal", window.location.href);
          if (endpoint.origin !== window.location.origin) throw new Error("Terminal endpoint must be same-origin");
          endpoint.protocol = endpoint.protocol === "https:" ? "wss:" : "ws:";
          socket = new WebSocket(endpoint);
        }
      } catch (error) {
        if (closed || generation !== current) return;
        pane.dataset.connection = "error";
        status.textContent = config.openTicketedSocket && error.message ? error.message : "Could not connect to the terminal service.";
        reconnect.disabled = false;
        return;
      }
      socket.binaryType = "arraybuffer";
      ws = socket;
      const send = (message) => {
        if (socket.readyState === WebSocket.OPEN) socket.send(JSON.stringify(message));
      };
      socket.addEventListener("open", () => {
        if (closed || generation !== current) return;
        if (!config.openTicketedSocket) send({ type: "connect", instanceId: instance.id, cols: terminal.cols, rows: terminal.rows });
      });
      socket.addEventListener("message", (event) => {
        if (closed || generation !== current) return;
        if (event.data instanceof ArrayBuffer) {
          // xterm's UTF-8 decoder handles characters split between network frames.
          const bytes = new Uint8Array(event.data);
          terminal.write(bytes, () => {
            if (!config.openTicketedSocket && !closed && generation === current) send({ type: "ack", bytes: bytes.byteLength });
          });
          return;
        }
        let message;
        try { message = JSON.parse(event.data); } catch { return; }
        status.textContent = message.message || "";
        if (message.type === "ready") {
          pane.dataset.connection = "connected";
          terminal.options.disableStdin = false;
          if (config.openTicketedSocket) send({ type: "resize", cols: terminal.cols, rows: terminal.rows });
        } else if (message.type === "error" || message.type === "exit" || message.type === "closed") {
          pane.dataset.connection = message.type === "error" ? "error" : "disconnected";
          terminal.options.disableStdin = true;
          reconnect.disabled = false;
        }
      });
      socket.addEventListener("close", () => {
        if (closed || generation !== current) return;
        terminal.options.disableStdin = true;
        reconnect.disabled = false;
        if (!["error", "disconnected"].includes(pane.dataset.connection)) {
          pane.dataset.connection = "disconnected";
          status.textContent = "Disconnected. Reconnect to open a new shell.";
        }
      });
      socket.addEventListener("error", () => {
        if (closed || generation !== current) return;
        pane.dataset.connection = "error";
        status.textContent = "Could not connect to the terminal service.";
        reconnect.disabled = false;
      });
      terminal.onData((data) => {
        if (pane.dataset.connection !== "connected") return;
        // Bound paste frames to the server's message limit, including JSON escaping.
        const points = Array.from(data);
        for (let offset = 0; offset < points.length; offset += 4096) send({ type: "input", data: points.slice(offset, offset + 4096).join("") });
      });
      terminal.onResize(({ cols, rows }) => {
        if (pane.dataset.connection === "connected") send({ type: "resize", cols, rows });
      });
      observer = new ResizeObserver(() => { if (!closed && generation === current) fit.fit(); });
      observer.observe(container);
    }

    pane.querySelector("[data-terminal-close]").addEventListener("click", onClose);
    reconnect.addEventListener("click", () => { connect(); term?.focus(); });
    return { connect, dispose, focus: () => term?.focus() };
  }

  function sessionMarkup(titleId, grid) {
    const heading = grid ? "h3" : "h2";
    return `<header class="instance-terminal-header"><div><${heading} id="${titleId}"></${heading}><p role="status" aria-live="polite">Connecting…</p></div><div class="instance-terminal-actions"><button type="button" class="button" data-terminal-reconnect>Reconnect</button><button type="button" class="button" data-terminal-close>Close terminal</button></div></header><div class="instance-terminal-screen"></div>`;
  }

  function openSessions(instances, config, grid) {
    const unique = [...new Map(instances.filter((instance) => instance?.id).map((instance) => [instance.id, instance])).values()];
    if (!unique.length) return;
    active?.close();
    const previousFocus = document.activeElement;
    const dialog = document.createElement("dialog");
    dialog.className = `instance-terminal-dialog${grid ? " instance-terminal-grid-dialog" : ""}`;
    dialog.setAttribute("aria-labelledby", "instance-terminal-title");
    dialog.innerHTML = grid
      ? `<header class="instance-terminal-header"><div><h2 id="instance-terminal-title">Instance terminals</h2><p data-terminal-count></p></div><div class="instance-terminal-actions"><button type="button" class="button" data-terminal-close-all>Close all terminals</button></div></header><div class="instance-terminal-grid"></div>`
      : sessionMarkup("instance-terminal-title", false);
    const footer = document.createElement("footer");
    footer.textContent = grid ? "Each terminal runs independently · Closing this window disconnects all shells." : "Interactive VM shell · Closing this window disconnects the shell.";
    dialog.append(footer);
    const sessions = new Map();
    let closed = false;

    function close() {
      if (closed) return;
      closed = true;
      sessions.forEach((session) => session.dispose());
      sessions.clear();
      dialog.close();
      dialog.remove();
      window.removeEventListener("pagehide", close);
      window.removeEventListener("hashchange", close);
      if (previousFocus?.isConnected) previousFocus.focus();
      if (active?.close === close) active = null;
    }

    function updateCount() {
      if (!grid) return;
      dialog.querySelector("[data-terminal-count]").textContent = `${sessions.size} ${sessions.size === 1 ? "terminal" : "terminals"} · Click a terminal to type`;
      dialog.querySelector(".instance-terminal-grid").classList.toggle("instance-terminal-grid-single", sessions.size === 1);
    }

    unique.forEach((instance, index) => {
      const pane = grid ? document.createElement("section") : dialog;
      const titleId = grid ? `instance-terminal-title-${index}` : "instance-terminal-title";
      if (grid) {
        pane.className = "instance-terminal-pane";
        pane.dataset.instanceId = instance.id;
        pane.setAttribute("aria-labelledby", titleId);
        pane.innerHTML = sessionMarkup(titleId, true);
        dialog.querySelector(".instance-terminal-grid").append(pane);
      }
      pane.querySelector(`#${titleId}`).textContent = grid ? instance.name || instance.id : `Terminal · ${instance.name || instance.id}`;
      const session = createSession(pane, instance, config, () => {
        if (!grid || sessions.size === 1) return close();
        session.dispose();
        sessions.delete(pane);
        pane.remove();
        updateCount();
        sessions.values().next().value.focus();
      });
      sessions.set(pane, session);
    });
    updateCount();
    dialog.querySelector("[data-terminal-close-all]")?.addEventListener("click", close);
    // Escape belongs to interactive programs (vim, shells); the explicit close
    // button remains keyboard-accessible through Tab.
    dialog.addEventListener("cancel", (event) => event.preventDefault());
    window.addEventListener("pagehide", close);
    window.addEventListener("hashchange", close);
    document.body.append(dialog);
    dialog.showModal();
    active = { close };
    sessions.forEach((session) => session.connect());
    // Focus once. Later connections must not steal input from another pane.
    sessions.values().next().value.focus();
  }

  window.NICO_TERMINAL = Object.freeze({
    open: (instance, config) => openSessions([instance], config, false),
    openAll: (instances, config) => openSessions(instances, config, true),
    openWorkshop(pane, openTicketedSocket) {
      const session = createSession(pane, {}, { openTicketedSocket }, () => { session.dispose(); window.close(); });
      window.addEventListener("pagehide", session.dispose, { once: true });
      session.connect();
      session.focus();
    },
    close: () => active?.close()
  });
})();
