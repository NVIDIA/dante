// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const { expect, test } = require("./fixtures/nico-api");
const { openMockNICo } = require("./support/ui");

test("software stack supports navigation, rotation, isolation, and reset", async ({
  page,
  nicoApi,
}) => {
  await openMockNICo(page, nicoApi);
  const logoResponse = page.waitForResponse((response) =>
    response.url().endsWith("/vendor/kubernetes-logo.svg"),
  );
  await page
    .getByRole("button", { name: "Software stack", exact: true })
    .click();
  await expect(page).toHaveURL(/#provider\/software-stack/);
  const stage = page.getByRole("group", { name: /Interactive software stack/ });
  const scene = page.locator("#stack-scene");
  await expect(page.locator(".stack-layer")).toHaveCount(4);
  await expect(page.locator(".stack-card")).toHaveCount(4);
  const logo = await logoResponse;
  expect(logo.ok()).toBe(true);
  expect(logo.headers()["content-type"]).toContain("image/svg+xml");
  const kubernetes = page.locator('.stack-layer[data-l="3"]');
  const cubes = kubernetes.locator(".stack-block");
  await expect(cubes).toHaveCount(6);
  await expect(cubes.locator(".stack-face")).toHaveCount(18);
  await expect(cubes.locator("image")).toHaveCount(6);
  const icon = cubes.first().locator("image");
  await expect(icon).toBeVisible();
  const iconBounds = await icon.boundingBox();
  const vmaasBounds = await scene.getByText("VMaaS", { exact: true }).boundingBox();
  expect(iconBounds.y + iconBounds.height).toBeLessThan(vmaasBounds.y);
  const marker = kubernetes.locator(".stack-icon").first();
  const initialMarker = await marker.getAttribute("transform");
  await expect(page.locator('.stack-card[data-l="3"]')).toContainText(
    "Deploy Kubernetes clusters on VMaaS virtual machines with NVIDIA Kubernetes Engine.",
  );
  const simulation = page.locator('.stack-layer[data-l="0"]');
  await expect(simulation).toContainText("StratumSim");
  await expect(simulation).toContainText("vmctl");
  await expect(simulation).not.toContainText(/CDU|Power|Fabric/);
  const initial = await scene.getAttribute("data-rotation");
  await stage.focus();
  await page.keyboard.press("ArrowLeft");
  expect(await scene.getAttribute("data-rotation")).not.toBe(initial);
  expect(await marker.getAttribute("transform")).not.toBe(initialMarker);
  const physical = page.getByRole("button", {
    name: /StratumSim simulation \+ vmctl VMs Simulation infrastructure/,
  });
  await physical.click();
  await expect(physical).toHaveAttribute("aria-pressed", "true");
  await stage.hover();
  await expect(page.locator('.stack-layer[data-l="0"]')).toBeVisible();
  await expect(page.locator('.stack-layer[data-l="2"]')).toBeHidden();
  await expect(kubernetes).toBeHidden();
  await page.getByRole("button", { name: "Reset view", exact: true }).click();
  await expect(physical).toHaveAttribute("aria-pressed", "false");
  await expect(scene).toHaveAttribute("data-rotation", initial);
  await expect(page.locator('.stack-layer[data-l="2"]')).toBeVisible();
  await expect(kubernetes).toBeVisible();
  await page.reload();
  await expect(
    page.getByRole("heading", { name: "Software stack", exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Overview", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Site overview" }),
  ).toBeVisible();
  await page.goBack();
  await expect(stage).toBeVisible();
});

test("software stack supports touch-sized layouts and keyboard layer selection", async ({
  page,
  nicoApi,
}) => {
  nicoApi.setRole("provider");
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("./#software-stack");
  const card = page.getByRole("button", {
    name: /Kubernetes on VMaaS NVIDIA Kubernetes Engine/,
  });
  await card.focus();
  await expect(page.locator('.stack-layer[data-l="3"]')).toBeVisible();
  await expect(page.locator('.stack-layer[data-l="0"]')).toBeHidden();
  await page.keyboard.press("Enter");
  await expect(card).toHaveAttribute("aria-pressed", "true");
  await page.keyboard.press("Enter");
  await expect(card).toHaveAttribute("aria-pressed", "false");
  const size = await page
    .locator("#software-stack-content")
    .evaluate((element) => ({
      width: element.clientWidth,
      content: element.scrollWidth,
    }));
  expect(size.content).toBeLessThanOrEqual(size.width);
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
});

test("mouse-wheel zoom is bounded, follows rotation, and resets", async ({
  page,
  nicoApi,
}) => {
  nicoApi.setRole("provider");
  await page.goto("./#software-stack");
  const stage = page.locator("#stack-stage");
  const scene = page.locator("#stack-scene");
  await stage.hover();
  const firstFace = scene.locator("polygon").first();
  const points = await firstFace.getAttribute("points");
  await page.mouse.wheel(0, -180);
  await expect
    .poll(async () => Number(await scene.getAttribute("data-zoom")))
    .toBeGreaterThan(1);
  expect(await firstFace.getAttribute("points")).not.toBe(points);
  for (let i = 0; i < 8; i++) await page.mouse.wheel(0, -200);
  await expect(scene).toHaveAttribute("data-zoom", "3");
  for (let i = 0; i < 12; i++) await page.mouse.wheel(0, 200);
  await expect(scene).toHaveAttribute("data-zoom", "0.6");
  await stage.focus();
  await page.keyboard.press("+");
  await expect
    .poll(async () => Number(await scene.getAttribute("data-zoom")))
    .toBeGreaterThan(0.6);
  await page.keyboard.press("ArrowRight");
  await expect(scene).toHaveAttribute("data-rotation", "62,50");
  await page.getByRole("button", { name: "Reset view", exact: true }).click();
  await expect(scene).toHaveAttribute("data-zoom", "1");
  await expect(page.locator("#stack-zoom")).toHaveText("100%");
  await expect(firstFace).toHaveAttribute("points", points);
});

test("focused solid tops remain visible across the supported rotation range", async ({
  page,
  nicoApi,
}) => {
  nicoApi.setRole("provider");
  await page.setViewportSize({ width: 1500, height: 1050 });
  await page.goto("./#software-stack");
  const stage = page.locator("#stack-stage");
  await expect(stage).toBeVisible();
  for (const [rx, rz] of [
    [40, 12],
    [40, 78],
    [72, 12],
    [72, 78],
    [62, 45],
  ]) {
    await page.getByRole("button", { name: "Reset view", exact: true }).click();
    // Isolate this plane: the NKE cubes on VMaaS naturally obscure its surface.
    // Check that each cloud-service solid paints its own top.
    await page.locator('.stack-card[data-l="2"]').click();
    await expect(page.locator('.stack-layer[data-l="3"]')).toHaveAttribute("opacity", "0");
    const bounds = await stage.boundingBox();
    const x = bounds.x + bounds.width / 2,
      y = bounds.y + bounds.height / 2;
    await page.mouse.move(x, y);
    await expect(page.locator('.stack-layer[data-l="2"]')).toHaveAttribute("opacity", "1");
    await page.mouse.down();
    await page.mouse.move(x + (45 - rz) / 0.3, y + (62 - rx) / 0.2, {
      steps: 8,
    });
    await page.mouse.up();
    const surfaces = await page
      .locator(
        '.stack-layer[data-l="2"] .stack-block:not([data-block="0"]) [data-face="top"]',
      )
      .evaluateAll((faces) =>
        faces.map((face) => {
          const points = [...face.points].map((point) =>
            new DOMPoint(point.x, point.y).matrixTransform(face.getScreenCTM()),
          );
          const x =
            points.reduce((sum, point) => sum + point.x, 0) / points.length;
          const y =
            points.reduce((sum, point) => sum + point.y, 0) / points.length;
          return {
            expected: face.closest(".stack-block").dataset.block,
            visible: document.elementFromPoint(x, y)?.closest(".stack-block")
              ?.dataset.block,
          };
        }),
      );
    expect(surfaces).toHaveLength(2);
    for (const surface of surfaces)
      expect(surface.visible, `rotation ${rx}, ${rz}`).toBe(surface.expected);
  }
});

test("hover centers and enlarges a layer, then restores the overview", async ({
  page,
  nicoApi,
}) => {
  await page.setViewportSize({ width: 1500, height: 1050 });
  await openMockNICo(page, nicoApi);
  await page.goto("./#software-stack");
  const stage = page.locator("#stack-stage");
  const layer = page.locator('.stack-layer[data-l="2"]');
  const other = page.locator('.stack-layer[data-l="0"]');
  await expect(layer).toBeVisible();
  const original = await layer.boundingBox();
  await page.locator('.stack-card[data-l="2"]').hover();
  await expect
    .poll(async () => Number(await other.getAttribute("opacity")))
    .toBeLessThan(0.95);
  expect(Number(await other.getAttribute("opacity"))).toBeGreaterThan(0);
  await expect(other).toHaveAttribute("opacity", "0");
  const focused = await layer.boundingBox();
  const viewport = await stage.boundingBox();
  // Focus zoom is capped to fit the selected plane within the stage.
  expect(focused.width).toBeGreaterThan(original.width * 1.05);
  expect(
    Math.abs(focused.x + focused.width / 2 - viewport.x - viewport.width / 2),
  ).toBeLessThan(2);
  expect(
    Math.abs(focused.y + focused.height / 2 - viewport.y - viewport.height / 2),
  ).toBeLessThan(2);
  await stage.hover();
  await expect(other).toHaveAttribute("opacity", "1");
  const restored = await layer.boundingBox();
  expect(restored.x).toBeCloseTo(original.x, 1);
  expect(restored.y).toBeCloseTo(original.y, 1);
  expect(restored.width).toBeCloseTo(original.width, 1);
});
