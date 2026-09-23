// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
import { copyFileSync, mkdirSync } from "node:fs";
const dir = new URL("../public/instance-ssh/vendor/", import.meta.url);
mkdirSync(dir, { recursive: true });
for (const [name, path] of Object.entries({
  "xterm.js": "@xterm/xterm/lib/xterm.js",
  "xterm.css": "@xterm/xterm/css/xterm.css",
  "xterm.LICENSE": "@xterm/xterm/LICENSE",
  "addon-fit.js": "@xterm/addon-fit/lib/addon-fit.js",
  "addon-fit.LICENSE": "@xterm/addon-fit/LICENSE",
}))
  copyFileSync(
    new URL("../node_modules/" + path, import.meta.url),
    new URL(name, dir),
  );
