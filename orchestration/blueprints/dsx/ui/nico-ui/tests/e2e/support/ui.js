// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";

const { expect } = require("@playwright/test");

async function openMockNICo(page, nicoApi, role = "provider") {
  nicoApi.setRole(role);
  await page.goto("./");
  await expect(page.locator("html")).toHaveAttribute("data-nico-data-mode", "live");
  await expect(page.getByRole("heading", { name: "Site overview" })).toBeVisible();
}

async function navigateTo(page, view) {
  await page.locator(`.nav-item[data-view="${view === "hardware" ? "machines" : view}"]`).click();
  if (view === "hardware") await page.getByRole("navigation", { name: "Infrastructure workspace" }).getByRole("link", { name: "Registrations", exact: true }).click();
  const headings = {
    tenants: "Tenants & capacity",
    instances: "Instances"
  };
  if (headings[view]) await expect(page.getByRole("heading", { name: headings[view], exact: true })).toBeVisible();
}

function workflowAction(scope, action) {
  return scope.locator(`[data-workflow-action="${action}"]`);
}

function resource(scope, kind, id) {
  return scope.locator(`[data-resource-kind="${kind}"][data-resource-id="${id}"]`).first();
}

function workflowDialog(page, name) {
  return page.getByRole("dialog", { name: new RegExp(name, "i") });
}

function control(dialog, name) {
  return dialog.locator(`[name="${name}"]`);
}

async function expectTotal(page, testId, total) {
  await expect(page.getByTestId(testId)).toHaveAttribute("data-total", String(total));
}

async function submit(dialog, name) {
  await dialog.getByRole("button", { name, exact: true }).click();
  await expect(dialog).toBeHidden();
}

module.exports = {
  control,
  expectTotal,
  navigateTo,
  openMockNICo,
  resource,
  submit,
  workflowAction,
  workflowDialog
};
