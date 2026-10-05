// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

(function () {
  "use strict";
  let rotation = { rx: 62, rz: 45 };
  let selected = null;
  let zoom = 1;
  let pan = { x: 0, y: 0 };
  let resizeObserver;
  let animationFrame;
  window.NICO_SOFTWARE_STACK = {
    render: () =>
      `<div class="stack-ss">
<div class="stack-stage" id="stack-stage" tabindex="0" role="group" aria-label="Interactive software stack. Use arrow keys to rotate and plus or minus to zoom."><svg class="stack-scene" id="stack-scene" aria-hidden="true"></svg></div>
<div class="stack-cards" id="stack-cards">
<button type="button" class="stack-card" data-l="3" aria-pressed="false"><span class="stack-pill stack-p">NVIDIA software, unmodified</span><h3>DSX</h3><p>Datacenter operations: Exchange event bus (AsyncAPI) and Flex power-flexibility policy.</p></button>
<button type="button" class="stack-card" data-l="2" aria-pressed="false"><span class="stack-pill stack-p">NVIDIA software, unmodified</span><h3>NICo and RMS</h3><p>Infrastructure management: NICo owns managed-host lifecycle and state; RMS manages racks.</p></button>
<button type="button" class="stack-card" data-l="1" aria-pressed="false"><span class="stack-pill stack-g">StratumSim + vmctl emulation</span><h3>Device interfaces</h3><p>StratumSim emulates Redfish BMCs, NVOS switches, and power and cooling telemetry. vmctl VMs emulate compute hosts on the management network.</p></button>
<button type="button" class="stack-card" data-l="0" aria-pressed="false"><span class="stack-pill stack-g">StratumSim simulation + vmctl VMs</span><h3>Datacenter and hosts</h3><p>StratumSim simulates racks, NVLink switches, power distribution, and liquid cooling. Compute hosts run as vmctl virtual machines.</p></button>
<div class="stack-tools"><button type="button" class="button" id="stack-reset">Reset view</button><output id="stack-zoom" class="stack-zoom" aria-label="Diagram zoom">100%</output><span class="stack-hint">Drag to rotate; scroll to zoom. Keyboard: arrows to rotate, + / − to zoom. Hover or focus a card to zoom into a layer; select it to keep it in view.</span></div>
</div>
</div><p class="stack-context">Demo architecture · This illustration explains the software and simulation layers; it is not a live inventory or deployment-health view.</p>`,
    unmount() {
      resizeObserver?.disconnect();
      cancelAnimationFrame(animationFrame);
    },
    mount(host) {
      resizeObserver?.disconnect();
      cancelAnimationFrame(animationFrame);
      const scene = host.querySelector("#stack-scene"),
        stage = host.querySelector("#stack-stage");
      const W = 270,
        D = 270;
      const namespace = "http://www.w3.org/2000/svg";
      const layers = [];
      let focusWeights = [0, 0, 0, 0];
      const reducedMotion = window.matchMedia(
        "(prefers-reduced-motion: reduce)",
      );
      function svg(tag, attributes = {}) {
        const element = document.createElementNS(namespace, tag);
        for (const [key, value] of Object.entries(attributes))
          element.setAttribute(key, value);
        return element;
      }
      // Retain the model in world coordinates. Project vector faces and text at
      // the current size, rather than magnifying composited CSS 3D textures.
      function box(layer, color, x, y, w, d, h, z, top, front) {
        const roof = z + h;
        const block = { x, y, z, color, faces: [], id: layer.blocks.length };
        layer.blocks.push(block);
        const face = (points, fill, label, u, v) => {
          const value = { points, color, fill, label, u, v };
          block.faces.push(value);
          layer.faces.push(value);
        };
        face(
          [
            [x, y, roof],
            [x + w, y, roof],
            [x + w, y + d, roof],
            [x, y + d, roof],
          ],
          "top",
          top,
          [1, 0, 0],
          [0, 1, 0],
        );
        face(
          [
            [x, y + d, roof],
            [x + w, y + d, roof],
            [x + w, y + d, z],
            [x, y + d, z],
          ],
          "fr",
          typeof front === "object" ? front : null,
          [1, 0, 0],
          [0, 0, -1],
        );
        face(
          [
            [x + w, y, roof],
            [x + w, y + d, roof],
            [x + w, y + d, z],
            [x + w, y, z],
          ],
          "rt",
          null,
        );
        if (typeof front === "string" && front) {
          const frontFace = layer.faces[layer.faces.length - 2];
          frontFace.stripes = [];
          for (let row = 0; row < 6; row++) {
            const stripeZ = roof - 5 - row * 7;
            frontFace.stripes.push([
              [x + 3, y + d, stripeZ],
              [x + w - 3, y + d, stripeZ],
              [x + w - 3, y + d, stripeZ - 3],
              [x + 3, y + d, stripeZ - 3],
            ]);
          }
        }
      }
      function lbl(title, subtitle, css) {
        const values = Object.fromEntries(
          css
            .split(";")
            .filter(Boolean)
            .map((part) => part.split(":")),
        );
        return {
          title,
          subtitle,
          x: parseFloat(values.left),
          y: parseFloat(values.top),
          size: parseFloat(values["font-size"]),
          anchor: values["text-anchor"] || "start",
        };
      }
      const FL = "left:10px;top:3px;font-size:12px";
      function layer(index) {
        const value = { index, faces: [], blocks: [] };
        layers.push(value);
        return value;
      }
      // Use one vertical rhythm for every platform and every software block.
      const layerPitch = 180,
        platformHeight = 20,
        blockHeight = 30;
      const Z = [0, 1, 2, 3].map((index) => index * layerPitch),
        T = Z.map(() => platformHeight);
      let L = layer(0);
      box(
        L,
        "g",
        0,
        0,
        W,
        D,
        T[0],
        Z[0],
        "",
        lbl(
          "StratumSim + vmctl",
          "datacenter & hosts",
          "left:10px;top:6px;font-size:12px",
        ),
      );
      box(
        L,
        "g",
        30,
        161,
        210,
        38,
        12,
        T[0],
        lbl("vmctl", "host VMs", "left:14px;top:10px;font-size:16px"),
        "",
      );
      for (let r = 0; r < 2; r++)
        for (let i = 0; i < 5; i++) {
          box(L, "k", 30 + i * 44, 35 + r * 64, 32, 40, 50, T[0], "", "rack");
        }
      box(
        L,
        "g",
        25,
        224,
        62,
        32,
        22,
        T[0],
        lbl("CDU", "", "left:6px;top:8px;font-size:12px"),
        "",
      );
      box(
        L,
        "g",
        102,
        224,
        62,
        32,
        22,
        T[0],
        lbl("Power", "", "left:6px;top:8px;font-size:12px"),
        "",
      );
      box(
        L,
        "g",
        179,
        224,
        66,
        32,
        16,
        T[0],
        lbl("Fabric", "", "left:6px;top:8px;font-size:12px"),
        "",
      );
      const margin = 25,
        gap = 15;
      const cellWidth = (W - 2 * margin - gap) / 2;
      const cellDepth = (D - 2 * margin - gap) / 2;
      const blockDepth = D - 2 * margin;
      L = layer(1);
      box(
        L,
        "g",
        0,
        0,
        W,
        D,
        T[1],
        Z[1],
        "",
        lbl(
          "Emulated device interfaces",
          "",
          "left:10px;top:3px;font-size:12px",
        ),
      );
      [
        ["Redfish BMC", margin, margin],
        ["NVOS switch", margin + cellWidth + gap, margin],
        ["Power telemetry", margin, margin + cellDepth + gap],
        [
          "Cooling telemetry",
          margin + cellWidth + gap,
          margin + cellDepth + gap,
        ],
      ].forEach(([n, x, y]) =>
        box(
          L,
          "g",
          x,
          y,
          cellWidth,
          cellDepth,
          blockHeight,
          Z[1] + T[1],
          lbl(
            n,
            "",
            `left:${cellWidth / 2}px;top:${cellDepth / 2 - 7}px;font-size:12px;text-anchor:middle`,
          ),
          "",
        ),
      );
      L = layer(2);
      box(
        L,
        "p",
        0,
        0,
        W,
        D,
        T[2],
        Z[2],
        "",
        lbl("Infrastructure management", "NVIDIA software", FL),
      );
      box(
        L,
        "p",
        margin,
        margin,
        cellWidth,
        blockDepth,
        blockHeight,
        Z[2] + T[2],
        lbl(
          "NICo",
          "",
          `left:${cellWidth / 2}px;top:${blockDepth / 2 - 9}px;font-size:22px;text-anchor:middle`,
        ),
        "",
      );
      box(
        L,
        "p",
        margin + cellWidth + gap,
        margin,
        cellWidth,
        blockDepth,
        blockHeight,
        Z[2] + T[2],
        lbl(
          "RMS",
          "",
          `left:${cellWidth / 2}px;top:${blockDepth / 2 - 9}px;font-size:22px;text-anchor:middle`,
        ),
        "",
      );
      L = layer(3);
      box(
        L,
        "p",
        0,
        0,
        W,
        D,
        T[3],
        Z[3],
        "",
        lbl("Datacenter operations", "NVIDIA software", FL),
      );
      box(
        L,
        "p",
        margin,
        margin,
        cellWidth,
        blockDepth,
        blockHeight,
        Z[3] + T[3],
        lbl(
          "DSX",
          "Exchange",
          `left:${cellWidth / 2}px;top:${blockDepth / 2 - 19}px;font-size:22px;text-anchor:middle`,
        ),
        "",
      );
      box(
        L,
        "p",
        margin + cellWidth + gap,
        margin,
        cellWidth,
        blockDepth,
        blockHeight,
        Z[3] + T[3],
        lbl(
          "DSX",
          "Flex",
          `left:${cellWidth / 2}px;top:${blockDepth / 2 - 19}px;font-size:22px;text-anchor:middle`,
        ),
        "",
      );
      let rx = rotation.rx,
        rz = rotation.rz;
      function project(point, angleX = rx, angleZ = rz) {
        const x = point[0] - W / 2,
          y = point[1] - D / 2,
          z = point[2] - 212;
        const ax = (angleX * Math.PI) / 180,
          az = (angleZ * Math.PI) / 180;
        const rotatedX = x * Math.cos(az) - y * Math.sin(az);
        const rotatedY = x * Math.sin(az) + y * Math.cos(az);
        const depth = rotatedY * Math.sin(ax) + z * Math.cos(ax);
        const perspective = 2600 / (2600 - depth);
        return {
          x: rotatedX * perspective,
          y: (rotatedY * Math.cos(ax) - z * Math.sin(ax)) * perspective,
          depth,
        };
      }
      const allPoints = layers.flatMap((layer) =>
        layer.faces.flatMap((face) => face.points),
      );
      const initialPoints = allPoints.map((point) => project(point, 62, 45));
      const bounds = {
        left: Math.min(...initialPoints.map((point) => point.x)),
        right: Math.max(...initialPoints.map((point) => point.x)),
        top: Math.min(...initialPoints.map((point) => point.y)),
        bottom: Math.max(...initialPoints.map((point) => point.y)),
      };
      function draw() {
        const width = stage.clientWidth,
          height = stage.clientHeight;
        if (!width || !height) return;
        scene.setAttribute("viewBox", `0 0 ${width} ${height}`);
        const fit = Math.min(
          (width - 28) / (bounds.right - bounds.left),
          (height - 52) / (bounds.bottom - bounds.top),
        );
        const focusAmount = focusWeights.reduce(
          (sum, weight) => sum + weight,
          0,
        );
        let cameraScale = fit * (1 - focusAmount);
        let centerX = ((bounds.left + bounds.right) / 2) * (1 - focusAmount);
        let centerY = ((bounds.top + bounds.bottom) / 2) * (1 - focusAmount);
        layers.forEach((layer, index) => {
          if (!focusWeights[index]) return;
          const points = layer.faces.flatMap((face) =>
            face.points.map((projectPoint) => project(projectPoint)),
          );
          const left = Math.min(...points.map((p) => p.x)),
            right = Math.max(...points.map((p) => p.x));
          const top = Math.min(...points.map((p) => p.y)),
            bottom = Math.max(...points.map((p) => p.y));
          cameraScale +=
            focusWeights[index] *
            Math.min(
              fit * 2.2,
              (width - 64) / (right - left),
              (height - 80) / (bottom - top),
            );
          centerX += (focusWeights[index] * (left + right)) / 2;
          centerY += (focusWeights[index] * (top + bottom)) / 2;
        });
        const scale = cameraScale * zoom;
        const offsetX = width * (0.5 + pan.x) - centerX * scale;
        const offsetY = height * (0.5 + pan.y) - centerY * scale;
        const screen = (point) => {
          const projected = project(point);
          return {
            x: projected.x * scale + offsetX,
            y: projected.y * scale + offsetY,
            depth: projected.depth,
          };
        };
        const fragment = document.createDocumentFragment();
        // Rotation stays in the positive x/y/z viewing octant. These axis-aligned,
        // nonintersecting blocks therefore have a stable painter order: platforms
        // before the blocks on them, then back rows before front rows. Sorting
        // individual faces by their centers can put a platform over its blocks
        // as the camera turns. Keep every solid and its surface details together.
        for (const layer of layers) {
          const group = svg("g", {
            class: "stack-layer",
            "data-l": layer.index,
          });
          const opacity = Math.max(
            0,
            1 - focusAmount + focusWeights[layer.index],
          );
          group.setAttribute("opacity", opacity);
          if (opacity < 0.001) group.setAttribute("visibility", "hidden");
          const blocks = [...layer.blocks].sort(
            (a, b) => a.z - b.z || a.y - b.y || a.x - b.x,
          );
          for (const block of blocks) {
            const solid = svg("g", {
              class: `stack-block stack-${block.color}`,
              "data-block": block.id,
            });
            group.append(solid);
            const faces = block.faces.map((face) => ({
              ...face,
              projected: face.points.map(screen),
            }));
            for (const face of faces) {
              solid.append(
                svg("polygon", {
                  class: `stack-face stack-${face.color}`,
                  "data-face": face.fill,
                  points: face.projected
                    .map((point) => `${point.x},${point.y}`)
                    .join(" "),
                  fill: `var(--${face.fill})`,
                }),
              );
              for (const stripe of face.stripes || []) {
                solid.append(
                  svg("polygon", {
                    class: `stack-${face.color}`,
                    fill: "var(--s)",
                    points: stripe
                      .map(screen)
                      .map((point) => `${point.x},${point.y}`)
                      .join(" "),
                  }),
                );
              }
              if (!face.label) continue;
              const origin = face.points[0],
                point = screen(origin);
              const unitX = screen(
                origin.map((value, index) => value + face.u[index]),
              );
              const unitY = screen(
                origin.map((value, index) => value + face.v[index]),
              );
              const label = face.label;
              const text = svg("text", {
                class: `stack-label stack-${face.color}`,
                x: label.x,
                y: label.y + label.size * 0.85,
                "font-size": label.size,
                "text-anchor": label.anchor,
                transform: `matrix(${unitX.x - point.x} ${unitX.y - point.y} ${unitY.x - point.x} ${unitY.y - point.y} ${point.x} ${point.y})`,
              });
              text.textContent = label.title;
              if (label.subtitle) {
                const subtitle = svg("tspan", {
                  class: "stack-sub",
                  "font-size": 12,
                });
                // Give software names a second line, rather than squeezing their
                // descriptions into tiny text on the same tilted surface.
                if (label.title === "DSX") {
                  subtitle.setAttribute("x", label.x);
                  subtitle.setAttribute("dy", 17);
                  subtitle.setAttribute("font-size", 15);
                }
                subtitle.textContent = ` ${label.subtitle}`;
                text.append(subtitle);
              }
              solid.append(text);
            }
          }
          fragment.append(group);
        }
        scene.replaceChildren(fragment);
      }
      const apply = () => {
        rotation = { rx, rz };
        scene.dataset.rotation = `${rx},${rz}`;
        scene.dataset.zoom = String(zoom);
        host.querySelector("#stack-zoom").textContent =
          `${Math.round(zoom * 100)}%`;
        draw();
      };
      apply();
      resizeObserver = new ResizeObserver(draw);
      resizeObserver.observe(stage);
      const setZoom = (value, anchor = { x: 0.5, y: 0.5 }) => {
        const next = Math.max(0.6, Math.min(3, value));
        const ratio = next / zoom;
        pan = {
          x: anchor.x - 0.5 - (anchor.x - 0.5 - pan.x) * ratio,
          y: anchor.y - 0.5 - (anchor.y - 0.5 - pan.y) * ratio,
        };
        zoom = next;
        apply();
      };
      stage.addEventListener(
        "wheel",
        (event) => {
          if (event.ctrlKey || event.metaKey) return; // Preserve browser page zoom.
          event.preventDefault();
          const unit =
            event.deltaMode === 1
              ? 16
              : event.deltaMode === 2
                ? stage.clientHeight
                : 1;
          const rect = stage.getBoundingClientRect();
          setZoom(
            zoom *
              Math.exp(
                -Math.max(-200, Math.min(200, event.deltaY * unit)) * 0.002,
              ),
            {
              x: (event.clientX - rect.left) / rect.width,
              y: (event.clientY - rect.top) / rect.height,
            },
          );
        },
        { passive: false },
      );
      let drag = null;
      stage.addEventListener("pointerdown", (e) => {
        if (e.button !== 0) return;
        drag = { x: e.clientX, y: e.clientY, rx, rz };
        stage.setPointerCapture(e.pointerId);
        stage.style.cursor = "grabbing";
      });
      stage.addEventListener("pointermove", (e) => {
        if (!drag) return;
        rz = Math.max(12, Math.min(78, drag.rz - (e.clientX - drag.x) * 0.3));
        rx = Math.max(40, Math.min(72, drag.rx - (e.clientY - drag.y) * 0.2));
        apply();
      });
      const end = () => {
        drag = null;
        stage.style.cursor = "grab";
      };
      stage.addEventListener("pointerup", end);
      stage.addEventListener("pointercancel", end);

      const cards = [...host.querySelectorAll(".stack-card")];
      function hot(i) {
        cancelAnimationFrame(animationFrame);
        const from = [...focusWeights];
        const target = layers.map((layer) =>
          String(layer.index) === i ? 1 : 0,
        );
        const start = performance.now();
        const duration =
          reducedMotion.matches ||
          from.every((value, index) => value === target[index])
            ? 0
            : 700;
        function animate(now) {
          const progress = duration ? Math.min(1, (now - start) / duration) : 1;
          const eased = progress * progress * (3 - 2 * progress);
          focusWeights = from.map(
            (value, index) => value + (target[index] - value) * eased,
          );
          draw();
          if (progress < 1) animationFrame = requestAnimationFrame(animate);
        }
        if (duration) animationFrame = requestAnimationFrame(animate);
        else animate(start);
        cards.forEach((c) => {
          c.classList.toggle("stack-on", c.dataset.l === i);
          c.setAttribute("aria-pressed", String(c.dataset.l === selected));
        });
      }
      cards.forEach((c) => {
        c.addEventListener("mouseenter", () => hot(c.dataset.l));
        c.addEventListener("mouseleave", () => hot(selected));
        c.addEventListener("focus", () => hot(c.dataset.l));
        c.addEventListener("blur", () => hot(selected));
        c.addEventListener("click", () => {
          selected = selected === c.dataset.l ? null : c.dataset.l;
          hot(selected);
        });
      });
      function reset() {
        rx = 62;
        rz = 45;
        zoom = 1;
        pan = { x: 0, y: 0 };
        selected = null;
        apply();
        hot(null);
      }
      host.querySelector("#stack-reset").addEventListener("click", reset);
      stage.addEventListener("keydown", (e) => {
        if (e.ctrlKey || e.metaKey || e.altKey) return;
        if (["+", "=", "-", "_"].includes(e.key)) {
          e.preventDefault();
          setZoom(zoom * (["+", "="].includes(e.key) ? 1.15 : 1 / 1.15));
          return;
        }
        if (e.key === "Escape" || e.key === "Home") {
          e.preventDefault();
          reset();
          return;
        }
        if (
          !["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"].includes(e.key)
        )
          return;
        e.preventDefault();
        rz = Math.max(
          12,
          Math.min(
            78,
            rz + (e.key === "ArrowLeft" ? -5 : e.key === "ArrowRight" ? 5 : 0),
          ),
        );
        rx = Math.max(
          40,
          Math.min(
            72,
            rx + (e.key === "ArrowUp" ? -5 : e.key === "ArrowDown" ? 5 : 0),
          ),
        );
        apply();
      });
      hot(selected);
    },
  };
})();
