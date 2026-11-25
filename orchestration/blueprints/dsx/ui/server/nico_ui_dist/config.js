// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// DANTE replaces this file in the deployed static asset directory. Keep this
// checked-in configuration useful for local development without embedding
// credentials or environment-specific hostnames.
window.NICO_UI_CONFIG = Object.freeze({
  dataMode: "mock",
  organization: "test-org",
  nicoApiBasePath: "/proxy/nico-rest/",
  kubernetesApiBasePath: "/proxy/nico-k8s/",
  kubernetesStatusEnabled: true,
  bearerTokenStorageKey: "nico.jwt",
  authorizationRoles: []
});
