// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
// Render the interactive hardware explorer in isolation for component tests.
module.exports = async function mountHardwareFixture(page) {
  const surface = page.locator('.overview-rack');
  await surface.waitFor();
  await surface.evaluate(el => window.HardwareExplorer.mount(el));
};
