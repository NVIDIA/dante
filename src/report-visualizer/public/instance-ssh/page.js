// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
(() => {
  const base = "/api/instance-ssh/",
    el = (id) => document.getElementById(id),
    esc = (s) =>
      String(s ?? "").replace(
        /[&<>"']/g,
        (c) =>
          ({
            "&": "&amp;",
            "<": "&lt;",
            ">": "&gt;",
            '"': "&quot;",
            "'": "&#39;",
          })[c],
      );
  let meta = {},
    busy = false;
  function headers() {
    const token = sessionStorage.getItem("nico.jwt");
    return token && !meta.developmentAuth
      ? { Authorization: "Bearer " + token }
      : {};
  }
  async function api(path, body) {
    const r = await fetch(base + path, {
      cache: "no-store",
      headers: {
        ...headers(),
        ...(body
          ? {
              "Content-Type": "application/json",
              "X-Nico-Terminal-CSRF": meta.csrfToken,
            }
          : {}),
      },
      ...(body ? { method: "POST", body: JSON.stringify(body) } : {}),
    });
    if (r.status === 404)
      throw Error("Instance SSH is not enabled in this DANTE workspace.");
    const data = await r.json();
    if (!r.ok) throw Error(data.error || "Could not reach DANTE SSH");
    return data;
  }
  async function setup(button, profileId, siteId, instanceId) {
    if (busy) return;
    busy = true;
    document
      .querySelectorAll("[data-register],[data-configure]")
      .forEach((b) => (b.disabled = true));
    const card = button.closest(".card"),
      result = card.querySelector(".result");
    result.textContent =
      "Registering public key and updating NICo configuration…";
    result.classList.remove("error");
    try {
      const response = await api("setup", {
        profileId,
        siteId,
        ...(instanceId ? { instanceId } : {}),
      });
      result.textContent =
        (instanceId
          ? "SSH key group associated. "
          : "Public key registered. ") +
        `Key group: ${response.keyGroupName}. ` +
        (instanceId
          ? "Connect to verify guest access."
          : "Select this group when launching your instance in NICo.");
    } catch (e) {
      result.textContent = e.message;
      result.classList.add("error");
    } finally {
      busy = false;
      document
        .querySelectorAll("[data-register],[data-configure]")
        .forEach((b) => (b.disabled = false));
    }
  }
  async function refresh() {
    if (busy) return;
    el("error").hidden = true;
    el("loading").hidden = false;
    el("refresh").disabled = true;
    try {
      meta = await api("config");
      const [setupData, instanceData] = await Promise.all([
        api("setup"),
        api("instances"),
      ]);
      el("identity").hidden = false;
      el("identity").textContent = meta.developmentAuth
        ? "Shared development workspace: SSH uses DANTE’s configured lab identity. Access is intended for trusted lab operators."
        : "SSH access is checked against your NICo user, tenant, site and configured DANTE profiles.";
      el("profiles").innerHTML = setupData.profiles.length
        ? setupData.profiles
            .map(
              (p) =>
                `<article class="card"><div class="card-title"><h3>${esc(p.name)}</h3><span class="badge">${p.groups?.length ? "Registered" : "Setup available"}</span></div><dl><dt>Guest user</dt><dd>${esc(p.user)}</dd><dt>Route</dt><dd>${esc(p.route)}</dd><dt>Public key</dt><dd>${esc(p.fingerprint || "Unavailable")}</dd></dl>${p.error ? `<p class="error">${esc(p.error)}</p>` : `<label>NICo site <select aria-label="Site for ${esc(p.name)}">${p.siteIds.map((id) => `<option>${esc(id)}</option>`).join("")}</select></label><div class="actions"><button class="primary" data-register="${esc(p.id)}">Register with NICo</button><button data-copy="${esc(p.id)}">Copy public key</button></div>`}<p class="result" role="status">${p.groups?.map((g) => `${esc(g.name)} · ${esc(g.status)}`).join("<br>") || ""}</p></article>`,
            )
            .join("")
        : '<p class="empty">No SSH profiles are authorized for this account.</p>';
      el("instances").innerHTML = instanceData.instances.length
        ? instanceData.instances
            .map(
              (i) =>
                `<article class="card"><div class="card-title"><h3>${esc(i.name || i.id)}</h3><span class="badge">Ready</span></div><dl><dt>Address</dt><dd>${esc(i.address)}</dd><dt>Guest user</dt><dd>${esc(i.user)}</dd><dt>Connection</dt><dd>${esc(i.profileName)}</dd></dl><div class="actions"><button data-configure="${esc(i.id)}" data-profile="${esc(i.profileId)}" data-site="${esc(i.siteId)}">Configure SSH</button><button class="primary" data-connect="${esc(i.id)}" data-profile="${esc(i.profileId)}">Open SSH terminal</button></div><p class="result" role="status"></p></article>`,
            )
            .join("")
        : '<p class="empty">No authorized Ready instances yet. Register the public key above, then complete NICo onboarding.</p>';
      document
        .querySelectorAll("[data-register]")
        .forEach(
          (b) =>
            (b.onclick = () =>
              setup(
                b,
                b.dataset.register,
                b.closest(".card").querySelector("select").value,
              )),
        );
      document
        .querySelectorAll("[data-configure]")
        .forEach(
          (b) =>
            (b.onclick = () =>
              setup(b, b.dataset.profile, b.dataset.site, b.dataset.configure)),
        );
      document.querySelectorAll("[data-connect]").forEach(
        (b) =>
          (b.onclick = () => {
            const i = instanceData.instances.find(
              (i) =>
                i.id === b.dataset.connect && i.profileId === b.dataset.profile,
            );
            window.DANTE_TERMINAL.open(i, {
              instanceTerminalURL: base,
              developmentAuthEnabled: meta.developmentAuth,
              profileId: i.profileId,
            });
          }),
      );
      document.querySelectorAll("[data-copy]").forEach(
        (b) =>
          (b.onclick = async () => {
            const p = setupData.profiles.find((p) => p.id === b.dataset.copy);
            try {
              await navigator.clipboard.writeText(p.publicKey);
              b.textContent = "Public key copied";
            } catch {
              let area = b.closest(".card").querySelector("textarea");
              if (!area) {
                area = document.createElement("textarea");
                area.className = "copy-value";
                area.readOnly = true;
                area.setAttribute("aria-label", "Public key to copy");
                b.closest(".card").append(area);
              }
              area.value = p.publicKey;
              area.focus();
              area.select();
              b.textContent = "Select and copy below";
            }
          }),
      );
    } catch (e) {
      el("error").textContent = e.message;
      el("error").hidden = false;
    } finally {
      el("loading").hidden = true;
      el("refresh").disabled = false;
    }
  }
  el("refresh").onclick = refresh;
  refresh();
})();
