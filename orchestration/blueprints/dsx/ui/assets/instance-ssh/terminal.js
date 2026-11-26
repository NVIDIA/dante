// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
(function (root) {
  "use strict";
  let current = null,
    assetsPromise = null;
  const esc = (value) =>
    String(value ?? "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;")
      .replaceAll("'", "&#039;");
  function script(path) {
    return new Promise((resolve, reject) => {
      const el = document.createElement("script");
      el.src = new URL(path, document.baseURI).href;
      el.onload = resolve;
      el.onerror = () => {
        el.remove();
        reject(Error("Terminal assets could not load. Reconnect to retry."));
      };
      document.head.append(el);
    });
  }
  function assets() {
    if (assetsPromise) return assetsPromise;
    assetsPromise = (async () => {
      if (!document.querySelector("[data-xterm-style]")) {
        await new Promise((resolve, reject) => {
          const link = document.createElement("link");
          link.rel = "stylesheet";
          link.href = new URL("vendor/xterm.css", document.baseURI).href;
          link.dataset.xtermStyle = "";
          link.onload = resolve;
          link.onerror = () => {
            link.remove();
            reject(
              Error("Terminal styles could not load. Reconnect to retry."),
            );
          };
          document.head.append(link);
        });
      }
      if (!root.Terminal) await script("vendor/xterm.js");
      if (!root.FitAddon) await script("vendor/addon-fit.js");
    })().catch((e) => {
      assetsPromise = null;
      throw e;
    });
    return assetsPromise;
  }
  function open(instance, runtime) {
    if (current?.id === instance.id) {
      current.focus();
      return;
    }
    current?.close();
    const previous = document.activeElement,
      overlay = document.createElement("div");
    overlay.className = "instance-terminal-overlay";
    overlay.innerHTML = `<section class="instance-terminal-window" role="dialog" aria-modal="true" aria-labelledby="instance-terminal-title"><header class="instance-terminal-header"><div class="instance-terminal-heading"><div class="drawer-eyebrow">Instance SSH</div><h2 id="instance-terminal-title">${esc(instance.name || instance.id)}</h2></div><div class="instance-terminal-toolbar"><span class="terminal-connection-state" data-terminal-status role="status">Connecting…</span><button class="button" data-terminal-reconnect disabled>Reconnect</button><button class="button" data-terminal-disconnect disabled>Disconnect</button><button class="close-button" aria-label="Close SSH terminal" data-terminal-close>×</button></div></header><div class="instance-terminal-meta"><span data-terminal-target>Preparing your connection…</span><span data-terminal-profile-label>SSH key managed by DANTE</span></div><div class="instance-terminal-profile-picker" hidden><label for="instance-terminal-profile">Connection profile</label><select id="instance-terminal-profile" aria-label="SSH connection profile"></select><span data-terminal-profile-help>Choose a profile, then select Connect.</span></div><div class="instance-terminal-notice" role="alert" hidden></div><div class="instance-terminal-body"><div class="instance-terminal-emulator" aria-label="Instance terminal"></div></div><footer class="instance-terminal-footer"><div class="terminal-shortcuts"><button class="button button-small" data-terminal-control="interrupt" disabled>Ctrl+C</button><button class="button button-small" data-terminal-control="tab" disabled>Tab</button><button class="button button-small" data-terminal-control="escape" disabled>Esc</button><button class="button button-small" data-terminal-clear>Clear</button></div><span>Closing this window disconnects SSH.</span></footer></section>`;
    document.body.append(overlay);
    const el = (selector) => overlay.querySelector(selector),
      status = el("[data-terminal-status]"),
      notice = el("[role=alert]");
    let term = null,
      fit = null,
      socket = null,
      observer = null,
      abort = null,
      generation = 0,
      closed = false,
      connectTimer = null,
      frame = null,
      selectedProfileID = runtime.profileId || "",
      profileChoices = [],
      profilesRequired = false;
    function setStatus(text, kind) {
      status.textContent = text;
      status.dataset.state = kind;
    }
    function send(value) {
      if (socket?.readyState === WebSocket.OPEN)
        socket.send(JSON.stringify(value));
    }
    function resize() {
      if (!term || !fit || closed) return;
      try {
        fit.fit();
        if (term.cols >= 2 && term.rows >= 1)
          send({
            type: "resize",
            cols: Math.min(400, term.cols),
            rows: Math.min(200, term.rows),
          });
      } catch {
        /* A closing or hidden terminal has no measurable grid. */
      }
    }
    function stop(message = "Disconnected") {
      generation++;
      abort?.abort();
      clearTimeout(connectTimer);
      socket?.close();
      socket = null;
      if (term) term.options.disableStdin = true;
      el("[data-terminal-disconnect]").disabled = true;
      el("#instance-terminal-profile").disabled = false;
      el("[data-terminal-profile-help]").textContent =
        "Choose a profile, then select Connect.";
      el("[data-terminal-reconnect]").disabled =
        profilesRequired && !selectedProfileID;
      overlay
        .querySelectorAll("[data-terminal-control]")
        .forEach((b) => (b.disabled = true));
      setStatus(message, "closed");
    }
    function close() {
      if (closed) return;
      closed = true;
      stop();
      observer?.disconnect();
      if (frame) cancelAnimationFrame(frame);
      term?.dispose();
      overlay.remove();
      root.removeEventListener("beforeunload", close);
      if (current?.id === instance.id) current = null;
      previous?.focus();
    }
    async function connect() {
      stop("Connecting…");
      const attempt = generation;
      setStatus("Connecting…", "connecting");
      notice.hidden = true;
      el("[data-terminal-reconnect]").disabled = true;
      el("#instance-terminal-profile").disabled = true;
      abort = new AbortController();
      const signal = abort.signal;
      try {
        await assets();
        if (closed || attempt !== generation) return;
        if (!term) {
          term = new root.Terminal({
            cursorBlink: true,
            fontSize: 14,
            fontFamily:
              "ui-monospace, SFMono-Regular, Menlo, Consolas, monospace",
            scrollback: 3000,
            convertEol: false,
            screenReaderMode: true,
            disableStdin: true,
            theme: {
              background: "#10151b",
              foreground: "#dce6ef",
              cursor: "#8bd000",
              selectionBackground: "#3b536b",
              black: "#10151b",
              brightBlack: "#718096",
            },
          });
          fit = new root.FitAddon.FitAddon();
          term.loadAddon(fit);
          term.open(el(".instance-terminal-emulator"));
          term.parser.registerOscHandler(777, (data) => {
            if (data !== "dante-ssh-connected") return false;
            if (
              closed ||
              socket?.readyState !== WebSocket.OPEN ||
              status.dataset.state !== "connecting"
            )
              return true;
            clearTimeout(connectTimer);
            setStatus("Connected", "connected");
            el("[data-terminal-profile-help]").textContent =
              "Disconnect to choose another profile.";
            term.options.disableStdin = false;
            overlay
              .querySelectorAll("[data-terminal-control]")
              .forEach((b) => (b.disabled = false));
            term.focus();
            return true;
          });
          term.onData((data) => send({ type: "input", data }));
          observer = new ResizeObserver(() => {
            if (frame) cancelAnimationFrame(frame);
            frame = requestAnimationFrame(resize);
          });
          observer.observe(el(".instance-terminal-emulator"));
        } else term.reset();
        resize();
        term.writeln("\x1b[90mLoading SSH connection settings…\x1b[0m");
        const base = runtime.instanceTerminalURL || "/api/instance-ssh/";
        const metaResponse = await fetch(base + "config", {
          cache: "no-store",
          signal,
        });
        if (!metaResponse.ok)
          throw Error("The terminal service is unavailable.");
        const meta = await metaResponse.json();
        const bearer = meta.developmentAuth
          ? ""
          : sessionStorage.getItem(runtime.bearerTokenStorageKey || "nico.jwt");
        const authorization = bearer
          ? { Authorization: `Bearer ${bearer}` }
          : {};
        if (meta.connectionProfiles) {
          profilesRequired = true;
          const profileResponse = await fetch(
            base + "profiles?instanceId=" + encodeURIComponent(instance.id),
            { headers: authorization, cache: "no-store", signal },
          );
          const result = await profileResponse.json();
          if (!profileResponse.ok)
            throw Error(result.error || "SSH profiles could not be loaded.");
          if (closed || attempt !== generation) return;
          profileChoices = result.profiles || [];
          if (!profileChoices.length)
            throw Error(
              "No SSH connection profile is available for this Instance.",
            );
          if (!profileChoices.some((p) => p.id === selectedProfileID))
            selectedProfileID = "";
          if (profileChoices.length === 1)
            selectedProfileID = profileChoices[0].id;
          const picker = el(".instance-terminal-profile-picker"),
            select = el("#instance-terminal-profile");
          picker.hidden = profileChoices.length < 2;
          select.innerHTML =
            '<option value="">Choose a profile…</option>' +
            profileChoices
              .map(
                (p) =>
                  `<option value="${esc(p.id)}">${esc(p.name)} · ${esc(p.user)} · ${esc(p.route)}</option>`,
              )
              .join("");
          select.value = selectedProfileID;
          if (!selectedProfileID) {
            setStatus("Choose profile", "closed");
            term.reset();
            term.writeln(
              "\x1b[90mChoose a connection profile above to start SSH.\x1b[0m",
            );
            el("[data-terminal-target]").textContent =
              "Choose how to connect to this Instance";
            el("[data-terminal-profile-label]").textContent =
              "Profiles authorized by DANTE";
            el("[data-terminal-reconnect]").textContent = "Connect";
            select.disabled = false;
            select.focus();
            return;
          }
          const profile = profileChoices.find(
            (p) => p.id === selectedProfileID,
          );
          el("[data-terminal-profile-label]").textContent =
            `${profile.name} · ${profile.route}`;
        }
        term.reset();
        term.writeln("\x1b[90mConnecting to your Instance…\x1b[0m");
        el("[data-terminal-profile-help]").textContent =
          "Connecting with the selected profile…";
        el("[data-terminal-reconnect]").textContent = "Reconnect";
        const response = await fetch(base + "sessions", {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            "X-Nico-Terminal-CSRF": meta.csrfToken,
            ...authorization,
          },
          body: JSON.stringify({
            instanceId: instance.id,
            ...(selectedProfileID ? { profileId: selectedProfileID } : {}),
          }),
          signal,
        });
        const receipt = await response.json();
        if (!response.ok)
          throw Error(receipt.error || "The Instance could not be reached.");
        if (closed || attempt !== generation) return;
        el("[data-terminal-target]").textContent =
          `${receipt.target.user}@${receipt.target.address}`;
        const url = new URL(receipt.websocketPath, location.href);
        url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
        socket = new WebSocket(url, ["nico-terminal", receipt.ticket]);
        socket.binaryType = "arraybuffer";
        connectTimer = setTimeout(() => {
          if (attempt !== generation || closed) return;
          notice.textContent =
            "SSH did not finish connecting. Check the output below, then reconnect.";
          notice.hidden = false;
          stop("Connection timed out");
        }, 30000);
        socket.onopen = () => {
          if (attempt !== generation) return;
          setStatus("Authenticating…", "connecting");
          el("[data-terminal-disconnect]").disabled = false;
          resize();
        };
        socket.onmessage = (event) => {
          if (attempt !== generation || closed) return;
          if (event.data instanceof ArrayBuffer) {
            term.write(new Uint8Array(event.data));
            return;
          }
          try {
            const msg = JSON.parse(event.data);
            if (msg.type === "error" || msg.type === "closed") {
              notice.textContent = msg.message;
              notice.hidden = false;
            } else if (msg.type === "starting")
              setStatus("Authenticating…", "connecting");
          } catch {
            notice.textContent =
              "The terminal received an invalid status message.";
            notice.hidden = false;
          }
        };
        socket.onerror = () => {
          if (attempt !== generation || closed) return;
          notice.textContent =
            "The SSH connection could not be opened. Check the terminal output, then reconnect.";
          notice.hidden = false;
        };
        socket.onclose = () => {
          if (attempt !== generation || closed) return;
          stop("Disconnected");
          term.writeln(
            "\r\n\x1b[90mSession ended. Reconnect to open a new shell.\x1b[0m",
          );
        };
      } catch (e) {
        if (closed || attempt !== generation || e.name === "AbortError") return;
        notice.textContent = e.message;
        notice.hidden = false;
        stop("Connection failed");
      }
    }
    el("#instance-terminal-profile").onchange = (event) => {
      selectedProfileID = event.target.value;
      el("[data-terminal-reconnect]").disabled = !selectedProfileID;
      el("[data-terminal-reconnect]").textContent = "Connect";
    };
    el("[data-terminal-close]").onclick = close;
    el("[data-terminal-disconnect]").onclick = () => stop();
    el("[data-terminal-reconnect]").onclick = connect;
    el("[data-terminal-clear]").onclick = () => {
      term?.clear();
      term?.focus();
    };
    overlay.querySelectorAll("[data-terminal-control]").forEach(
      (button) =>
        (button.onclick = () => {
          send({
            type: "input",
            data: { interrupt: "\x03", tab: "\t", escape: "\x1b" }[
              button.dataset.terminalControl
            ],
          });
          term?.focus();
        }),
    );
    // Escape and Tab belong to the shell while typing. Keep dashboard shortcuts
    // and keyboard focus outside the dialog from stealing terminal input.
    overlay.addEventListener("keydown", (event) => {
      event.stopPropagation();
      if (event.target.closest(".xterm")) return;
      if (event.key !== "Tab") return;
      const controls = [
        ...overlay.querySelectorAll("button:not(:disabled), textarea"),
      ];
      const first = controls[0],
        last = controls.at(-1);
      if (event.shiftKey && event.target === first) {
        event.preventDefault();
        last?.focus();
      } else if (!event.shiftKey && event.target === last) {
        event.preventDefault();
        first?.focus();
      }
    });
    root.addEventListener("beforeunload", close);
    current = { id: instance.id, close, focus: () => term?.focus() };
    el("[data-terminal-close]").focus();
    connect();
  }
  root.DANTE_TERMINAL = { open };
})(window);
