// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
// Standalone defaults. DSX Simulation Lab serves this route from deployment configuration.
window.DANTE_WORKSHOP_CONFIG = Object.freeze({
  executionMode: 'live', agentWorkspace: '', organization: '', installation: {},
  apiBaseUrl: new URL('/proxy/nico-rest', window.location.origin).href,
  nicoUIPath: '/nico-ui/'
});
