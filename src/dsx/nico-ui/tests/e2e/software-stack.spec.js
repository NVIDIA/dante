// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const { expect, test } = require("./fixtures/nico-api");
const { openMockNICo } = require("./support/ui");

test("software stack supports navigation, rotation, isolation, and reset", async ({
  page,
  nicoApi,
}) => {
  await openMockNICo(page, nicoApi);
  await page
    .getByRole("button", { name: "Software stack", exact: true })
    .click();
  await expect(page).toHaveURL(/#provider\/software-stack/);
  const stage = page.getByRole("group", { name: /Interactive software stack/ });
  const scene = page.locator("#stack-scene");
  const initial = await scene.getAttribute("data-rotation");
  await stage.focus();
  await page.keyboard.press("ArrowLeft");
  expect(await scene.getAttribute("data-rotation")).not.toBe(initial);
  const physical = page.getByRole("button", {
    name: /StratumSim simulation \+ vmctl VMs Datacenter and hosts/,
  });
  await physical.click();
  await expect(physical).toHaveAttribute("aria-pressed", "true");
  await stage.hover();
  await expect(page.locator('.stack-layer[data-l="0"]')).toBeVisible();
  await expect(page.locator('.stack-layer[data-l="3"]')).toBeHidden();
  await page.getByRole("button", { name: "Reset view", exact: true }).click();
  await expect(physical).toHaveAttribute("aria-pressed", "false");
  await expect(scene).toHaveAttribute("data-rotation", initial);
  await expect(page.locator('.stack-layer[data-l="3"]')).toBeVisible();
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
    name: /NVIDIA software, unmodified NICo and RMS/,
  });
  await card.focus();
  await expect(page.locator('.stack-layer[data-l="2"]')).toBeVisible();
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

test("solid tops remain visible across the supported rotation range", async ({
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
    const bounds = await stage.boundingBox();
    const x = bounds.x + bounds.width / 2,
      y = bounds.y + bounds.height / 2;
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x + (45 - rz) / 0.3, y + (62 - rx) / 0.2, {
      steps: 8,
    });
    await page.mouse.up();
    const surfaces = await page
      .locator(
        '.stack-layer[data-l="3"] .stack-block:not([data-block="0"]) [data-face="top"]',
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
