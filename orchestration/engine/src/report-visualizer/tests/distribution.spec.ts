// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
import { readFileSync } from 'node:fs';
import { test, expect } from '@playwright/test';

const declarations = JSON.parse(readFileSync('../../.dante/blueprint-input.json', 'utf8'));

test('the selected distribution renders its registered views and shared dashboard', async ({ page }) => {
  await page.route('**/task-report.json*', route => route.fulfill({ json: {} }));
  await page.route('**/stats.json*', route => route.fulfill({ json: [] }));
  await page.route('**/api/workspace-reports', route => route.fulfill({ json: [] }));
  await page.route('**/api/engine/status', route => route.fulfill({ json: {
    status: 'idle', executedWorkflows: [], lastAction: new Date().toISOString(),
    totalWorkflowsSubmitted: 0, totalWorkflowsFinished: 0, totalWorkflowsErrored: 0,
  } }));
  await page.goto('/');
  const navigation = page.getByRole('navigation', { name: 'Report views' });
  const labels = ['Logs', 'Stats', 'Links', 'Analysis', ...(declarations.ui ?? []).map((view: { label: string }) => view.label)];
  await expect(navigation.getByRole('tab')).toHaveText(labels);
  for (const label of ['Stats', 'Links', 'Logs']) {
    const tab = navigation.getByRole('tab', { name: label, exact: true });
    await tab.click();
    await expect(tab).toHaveAttribute('aria-selected', 'true');
  }
  await expect(navigation.getByRole('link')).toHaveCount((declarations.ui_links ?? []).length);
});
