// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const fs = require("node:fs");
const path = require("node:path");

const root = path.resolve(__dirname, "..");
const output = path.join(root, "dist");
const embeddedOutput = path.resolve(root, "../../dante/pkg/report_visualizer/nico_ui_dist");
const files = [
  "index.html",
  "app.js",
  "terminal.js",
  "terminal.css",
  "vendor/xterm.js",
  "vendor/xterm.css",
  "vendor/xterm-LICENSE",
  "vendor/addon-fit.js",
  "vendor/addon-fit-LICENSE",
  "vendor/kubernetes-logo.svg",
  "vendor/kubernetes-logo.svg.license",
  "vendor/kubernetes-LICENSE",
  "vendor/kubernetes-logo-LICENSE",
  "vendor/SOURCES.txt",
  "assets/launchlayer-vmaas-deployment.png",
  "onboarding-defaults.js",
  "onboarding-bulk.js",
  "software-stack.js",
  "software-stack.css",
  "routes.js",
  "onboarding-cli.js",
  "hardware.js",
  "hardware-view.js",
  "bootstrap.js",
  "config.js",
  "mock-data.js",
  "v2.css",
  "api/nico-client.js",
  "api/kubernetes-status-client.js",
  "adapters/view-models.js",
  "adapters/hardware-models.js",
  "adapters/infrastructure-models.js"
];

function replaceDirectory(target) {
  fs.rmSync(target, { recursive: true, force: true });
  for (const file of files) {
    const destination = path.join(target, file);
    fs.mkdirSync(path.dirname(destination), { recursive: true });
    fs.copyFileSync(path.join(root, file), destination);
  }
}

replaceDirectory(output);
if (process.argv.includes("--embed")) replaceDirectory(embeddedOutput);
console.log(`built ${files.length} NICo UI assets${process.argv.includes("--embed") ? " and refreshed DANTE embedded assets" : ""}`);
