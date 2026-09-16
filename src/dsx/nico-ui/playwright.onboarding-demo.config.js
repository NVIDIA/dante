// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

"use strict";

const { defineConfig, devices } = require("@playwright/test");

const port = Number(process.env.NICO_UI_ONBOARDING_DEMO_PORT || 4175);

module.exports = defineConfig({
  testDir: "./tests/demo",
  testMatch: "onboarding-video.spec.js",
  outputDir: "./test-results/onboarding-demo-run",
  fullyParallel: false,
  retries: 0,
  workers: 1,
  reporter: [["list"]],
  timeout: 600_000,
  expect: { timeout: 10_000 },
  use: {
    baseURL: `http://127.0.0.1:${port}`,
    viewport: { width: 1440, height: 900 },
    colorScheme: "dark",
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
    video: {
      mode: "on",
      size: { width: 1440, height: 900 }
    }
  },
  projects: [{
    name: "chromium-onboarding-demo",
    use: {
      ...devices["Desktop Chrome"],
      viewport: { width: 1440, height: 900 },
      colorScheme: "dark"
    }
  }],
  webServer: {
    command: `npm run build && node scripts/serve-e2e.js --port ${port}`,
    url: `http://127.0.0.1:${port}`,
    reuseExistingServer: false,
    timeout: 30_000
  }
});
