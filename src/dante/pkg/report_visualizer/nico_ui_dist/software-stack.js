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
<button type="button" class="stack-card" data-l="4" aria-pressed="false"><span class="stack-pill stack-b">Dynamo and NVCF</span><h3>Platform &amp; Applications</h3><p>Dynamo accelerates multi-node inference with KV cache–aware routing. NVCF enables serverless inference through one API across cloud and on-prem clusters.</p></button>
<div class="stack-card-shell">
<button type="button" class="stack-card" data-l="3" aria-pressed="false"><span class="stack-pill stack-p">NKE</span><h3>Managed Kubernetes</h3><p>In this deployment, LaunchLayer provisions NKE and VMaaS creates guest VMs on it. A guest VM can run microk8s. The reference shows this workload stack hosted by a vmctl VM.</p></button>
<button type="button" class="stack-reference-trigger" id="stack-reference-open" aria-haspopup="dialog"><img src="./assets/launchlayer-vmaas-deployment.png" alt="" width="1800" height="1400" /><span>Deployment reference<strong>View full diagram <span aria-hidden="true">↗</span></strong></span></button>
</div>
<button type="button" class="stack-card" data-l="2" aria-pressed="false"><span class="stack-pill stack-p">LaunchLayer + VMaaS</span><h3>Tenant Onboarding</h3><p>LaunchLayer handles tenant compute requests and VPCs. VMaaS provides VM lifecycle and images on provisioned host capacity; both use shared provisioning services.</p></button>
<button type="button" class="stack-card" data-l="1" aria-pressed="false"><span class="stack-pill stack-p">NICo + RMS</span><h3>Infrastructure Management</h3><p>NICo owns host discovery, provisioning, inventory, and tenant isolation. RMS performs rack power, firmware, and switch operations. NICo also interacts directly with hosts and devices.</p></button>
<button type="button" class="stack-card" data-l="0" aria-pressed="false"><span class="stack-pill stack-g">Stratum Sim + vmctl</span><h3>Simulation Infrastructure</h3><p>Stratum Sim models racks, fabric, power, and cooling, exposing emulated BMC and switch interfaces and telemetry. vmctl runs executable VMs that stand in for managed servers, distinct from the tenant VMs provided by VMaaS.</p></button>
<div class="stack-tools"><button type="button" class="button" id="stack-reset">Reset view</button><output id="stack-zoom" class="stack-zoom" aria-label="Diagram zoom">100%</output><span class="stack-hint">Drag to rotate; scroll to zoom. Keyboard: arrows to rotate, + / − to zoom. Hover or focus a card to zoom into a layer; select it to keep it in view.</span></div>
</div>
</div><p class="stack-context">Logical demo architecture · NVCF and Dynamo form the AI platform above managed Kubernetes. LaunchLayer provisions NKE; VMaaS creates guest VMs on NKE. Guest VMs can run microk8s. NICo coordinates host lifecycle and RMS hardware operations; Stratum Sim and vmctl provide the simulation infrastructure. This view does not indicate which services are enabled in the selected deployment.</p>
<dialog class="stack-reference-dialog" id="stack-reference-dialog" aria-labelledby="stack-reference-title"><header><h2 id="stack-reference-title">LaunchLayer / VMaaS deployment</h2><button type="button" class="button" id="stack-reference-close" autofocus>Close diagram</button></header><img src="./assets/launchlayer-vmaas-deployment.png" width="1800" height="1400" alt="Deployment reference: VMaaS, LaunchLayer and NICo form the control plane. LaunchLayer provisions NKE on a vmctl VM. VMaaS creates Ubuntu VMs on NKE, and VM 1 runs microk8s." /></dialog>`,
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
      let focusWeights;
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
      const FL = "left:10px;top:6px;font-size:12px";
      function layer(index) {
        const value = { index, faces: [], blocks: [] };
        layers.push(value);
        return value;
      }
      // Use one vertical rhythm for every platform and every software block.
      const layerPitch = 210,
        platformHeight = 20,
        blockHeight = 30;
      const Z = [0, 1, 2, 3, 4].map((index) => index * layerPitch),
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
          "Simulation Infrastructure",
          "",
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
        30,
        224,
        210,
        32,
        12,
        T[0],
        lbl("Stratum Sim", "", "left:14px;top:8px;font-size:16px"),
        "",
      );
      const margin = 25,
        gap = 15;
      const cellWidth = (W - 2 * margin - gap) / 2;
      const blockDepth = D - 2 * margin;
      L = layer(1);
      box(
        L,
        "p",
        0,
        0,
        W,
        D,
        T[1],
        Z[1],
        "",
        lbl("Infrastructure Management", "", FL),
      );
      box(
        L,
        "p",
        margin,
        margin,
        cellWidth,
        blockDepth,
        blockHeight,
        Z[1] + T[1],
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
        Z[1] + T[1],
        lbl(
          "RMS",
          "",
          `left:${cellWidth / 2}px;top:${blockDepth / 2 - 9}px;font-size:22px;text-anchor:middle`,
        ),
        "",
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
        lbl("Tenant Onboarding", "", FL),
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
          "LaunchLayer",
          "",
          `left:${cellWidth / 2}px;top:${blockDepth / 2 - 6}px;font-size:14px;text-anchor:middle`,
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
          "VMaaS",
          "",
          `left:${cellWidth / 2}px;top:${blockDepth / 2 - 9}px;font-size:22px;text-anchor:middle`,
        ),
        "",
      );
      L = layer(3);
      box(
        L, "p", 0, 0, W, D, T[3], Z[3],
        "",
        lbl("Managed Kubernetes", "", FL),
      );
      const cubeSize = 44,
        cubePitch = 66;
      for (let row = 0; row < 2; row++)
        for (let column = 0; column < 3; column++) {
          box(
            L,
            "p",
            (W - 2 * cubePitch - cubeSize) / 2 + column * cubePitch,
            34 + row * cubePitch,
            cubeSize,
            cubeSize,
            cubeSize,
            Z[3] + T[3],
            {
              ...lbl("NKE", "", "left:22px;top:28px;font-size:10px;text-anchor:middle"),
              icon: { href: "./vendor/kubernetes-logo.svg", x: 12, y: 5, width: 20, height: 20 },
            },
            "",
          );
        }
      L = layer(4);
      box(
        L, "b", 0, 0, W, D, T[4], Z[4],
        "",
        lbl("Platform & Applications", "NVIDIA software", FL),
      );
      for (const [index, name] of ["Dynamo", "NVCF"].entries()) {
        box(
          L,
          "b",
          margin + index * (cellWidth + gap),
          margin,
          cellWidth,
          blockDepth,
          blockHeight,
          Z[4] + T[4],
          lbl(
            name,
            "",
            `left:${cellWidth / 2}px;top:${blockDepth / 2 - 9}px;font-size:22px;text-anchor:middle`,
          ),
          "",
        );
      }
      focusWeights = layers.map(() => 0);
      let rx = rotation.rx,
        rz = rotation.rz;
      function project(point, angleX = rx, angleZ = rz) {
        const x = point[0] - W / 2,
          y = point[1] - D / 2,
          z = point[2] - (Z[4] + T[4] + blockHeight) / 2;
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
      function projectedPoints(layer, angleX = rx, angleZ = rz) {
        return layer.faces.flatMap((face) =>
          face.points.map((point) => project(point, angleX, angleZ)),
        );
      }
      const initialPoints = layers.flatMap((layer) =>
        projectedPoints(layer, 62, 45),
      );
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
          const points = projectedPoints(layer);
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
              const transform = `matrix(${unitX.x - point.x} ${unitX.y - point.y} ${unitY.x - point.x} ${unitY.y - point.y} ${point.x} ${point.y})`;
              if (label.icon) {
                solid.append(svg("image", {
                  class: "stack-icon",
                  ...label.icon,
                  transform,
                }));
              }
              if (!label.title) continue;
              const text = svg("text", {
                class: `stack-label stack-${face.color}`,
                x: label.x,
                y: label.y + label.size * 0.85,
                "font-size": label.size,
                "text-anchor": label.anchor,
                transform,
              });
              text.textContent = label.title;
              if (label.subtitle) {
                const subtitle = svg("tspan", {
                  class: "stack-sub",
                  "font-size": 12,
                });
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
      const reference = host.querySelector("#stack-reference-dialog");
      const referenceTrigger = host.querySelector("#stack-reference-open");
      referenceTrigger.addEventListener("click", () => reference.showModal());
      host.querySelector("#stack-reference-close").addEventListener("click", () => reference.close());
      reference.addEventListener("close", () => referenceTrigger.focus());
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
