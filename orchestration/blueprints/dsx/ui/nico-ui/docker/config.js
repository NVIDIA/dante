// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Mount a deployment-specific copy at /usr/share/nginx/html/config.js.
// This file is public browser configuration; never put service secrets here.
window.NICO_UI_CONFIG = Object.freeze({
  dataMode: "live",
  organization: "test-org",
  nicoApiBasePath: "/proxy/nico-rest/",
  kubernetesStatusEnabled: false,
  bearerTokenStorageKey: "nico.jwt"
});
