// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(function () {
  "use strict";
  let active = null;

  function open(instance, config) {
    active?.close();
    const previousFocus = document.activeElement;
    const dialog = document.createElement("dialog");
    dialog.className = "instance-terminal-dialog";
    dialog.setAttribute("aria-labelledby", "instance-terminal-title");
    dialog.innerHTML = `<header class="instance-terminal-header"><div><h2 id="instance-terminal-title"></h2><p role="status" aria-live="polite">Connecting…</p></div><div class="instance-terminal-actions"><button type="button" class="button" data-terminal-reconnect>Reconnect</button><button type="button" class="button" data-terminal-close>Close terminal</button></div></header><div class="instance-terminal-screen"></div><footer>Interactive VM shell · Closing this window disconnects the shell.</footer>`;
    dialog.querySelector("h2").textContent = `Terminal · ${instance.name || instance.id}`;
    const status = dialog.querySelector('[role="status"]');
    const container = dialog.querySelector(".instance-terminal-screen");
    const reconnect = dialog.querySelector("[data-terminal-reconnect]");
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

    function close() {
      if (closed) return;
      closed = true;
      disconnect();
      dialog.close();
      dialog.remove();
      window.removeEventListener("pagehide", close);
      window.removeEventListener("hashchange", close);
      if (previousFocus?.isConnected) previousFocus.focus();
      if (active?.close === close) active = null;
    }

    function connect() {
      disconnect();
      const current = generation;
      status.textContent = "Connecting…";
      dialog.dataset.connection = "connecting";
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
      const endpoint = new URL(config.terminalPath || "./terminal", window.location.href);
      if (endpoint.origin !== window.location.origin) throw new Error("Terminal endpoint must be same-origin");
      endpoint.protocol = endpoint.protocol === "https:" ? "wss:" : "ws:";
      const socket = new WebSocket(endpoint);
      socket.binaryType = "arraybuffer";
      ws = socket;
      const send = (message) => {
        if (socket.readyState === WebSocket.OPEN) socket.send(JSON.stringify(message));
      };
      socket.addEventListener("open", () => {
        if (closed || generation !== current) return;
        send({ type: "connect", instanceId: instance.id, cols: terminal.cols, rows: terminal.rows });
      });
      socket.addEventListener("message", (event) => {
        if (closed || generation !== current) return;
        if (event.data instanceof ArrayBuffer) {
          // xterm's UTF-8 decoder handles characters split between network frames.
          const bytes = new Uint8Array(event.data);
          terminal.write(bytes, () => {
            if (!closed && generation === current) send({ type: "ack", bytes: bytes.byteLength });
          });
          return;
        }
        let message;
        try { message = JSON.parse(event.data); } catch { return; }
        status.textContent = message.message || "";
        if (message.type === "ready") {
          dialog.dataset.connection = "connected";
          terminal.options.disableStdin = false;
          terminal.focus();
        } else if (message.type === "error" || message.type === "exit") {
          dialog.dataset.connection = message.type === "error" ? "error" : "disconnected";
          terminal.options.disableStdin = true;
          reconnect.disabled = false;
        }
      });
      socket.addEventListener("close", () => {
        if (closed || generation !== current) return;
        terminal.options.disableStdin = true;
        reconnect.disabled = false;
        if (!["error", "disconnected"].includes(dialog.dataset.connection)) {
          dialog.dataset.connection = "disconnected";
          status.textContent = "Disconnected. Reconnect to open a new shell.";
        }
      });
      socket.addEventListener("error", () => {
        if (closed || generation !== current) return;
        dialog.dataset.connection = "error";
        status.textContent = "Could not connect to the terminal service.";
        reconnect.disabled = false;
      });
      terminal.onData((data) => {
        if (dialog.dataset.connection !== "connected") return;
        // Bound paste frames to the server's message limit, including JSON escaping.
        const points = Array.from(data);
        for (let offset = 0; offset < points.length; offset += 4096) send({ type: "input", data: points.slice(offset, offset + 4096).join("") });
      });
      terminal.onResize(({ cols, rows }) => {
        if (dialog.dataset.connection === "connected") send({ type: "resize", cols, rows });
      });
      observer = new ResizeObserver(() => { if (!closed && generation === current) fit.fit(); });
      observer.observe(container);
    }

    dialog.querySelector("[data-terminal-close]").addEventListener("click", close);
    reconnect.addEventListener("click", connect);
    // Escape belongs to interactive programs (vim, shells); the explicit close
    // button remains keyboard-accessible through Tab.
    dialog.addEventListener("cancel", (event) => event.preventDefault());
    window.addEventListener("pagehide", close);
    window.addEventListener("hashchange", close);
    document.body.append(dialog);
    dialog.showModal();
    active = { close };
    connect();
  }

  window.NICO_TERMINAL = Object.freeze({ open, close: () => active?.close() });
})();
