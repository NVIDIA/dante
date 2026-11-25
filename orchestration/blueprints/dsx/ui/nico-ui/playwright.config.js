// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const { defineConfig, devices } = require("@playwright/test");

const configuredLiveBaseURL = process.env.NICO_UI_E2E_BASE_URL;
const liveBaseURL = configuredLiveBaseURL ? `${configuredLiveBaseURL.replace(/\/+$/, "")}/` : "";
const localPort = Number(process.env.NICO_UI_E2E_PORT || 4173);

module.exports = defineConfig({
  testDir: "./tests/e2e",
  outputDir: "./test-results",
  fullyParallel: true,
  forbidOnly: Boolean(process.env.CI),
  retries: process.env.CI ? 2 : 0,
  workers: liveBaseURL ? 1 : process.env.CI ? 2 : undefined,
  reporter: process.env.CI
    ? [["line"], ["html", { open: "never" }]]
    : [["list"], ["html", { open: "never" }]],
  timeout: 30_000,
  expect: { timeout: 7_500 },
  use: {
    baseURL: liveBaseURL || `http://127.0.0.1:${localPort}`,
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
    video: "retain-on-failure"
  },
  projects: [
    {
      name: "chromium",
      use: { ...devices["Desktop Chrome"] }
    }
  ],
  webServer: liveBaseURL ? undefined : {
    command: `npm run build && node scripts/serve-e2e.js --port ${localPort}`,
    url: `http://127.0.0.1:${localPort}`,
    reuseExistingServer: !process.env.CI,
    timeout: 30_000
  }
});
