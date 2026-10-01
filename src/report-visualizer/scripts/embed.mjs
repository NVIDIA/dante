// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

import { access, cp, mkdir, readdir, rm } from 'node:fs/promises';

const source = new URL('../dist/', import.meta.url);
const target = new URL('../../dante/pkg/report_visualizer/build/', import.meta.url);
await access(new URL('index.html', source));
await mkdir(target, { recursive: true });
for (const name of await readdir(target)) {
  // Documentation is produced separately and shares the embedded directory.
  if (name !== 'docs') await rm(new URL(name, target), { recursive: true, force: true });
}
await cp(source, target, { recursive: true });
