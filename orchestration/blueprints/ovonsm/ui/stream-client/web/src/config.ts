// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

declare global {
  interface Window {
    OVAS_DEFAULT_SERVER?: string;
    OVAS_DEFAULT_MEDIA_PORT?: number | string;
    OVAS_DEFAULT_SIGNALING_PORT?: number | string;
  }
}

const OVAS_DEFAULT_SERVER =
  typeof window !== "undefined" && typeof window.OVAS_DEFAULT_SERVER === "string"
    ? window.OVAS_DEFAULT_SERVER
    : "127.0.0.1";
const OVAS_DEFAULT_MEDIA_PORT =
  typeof window !== "undefined" &&
  (typeof window.OVAS_DEFAULT_MEDIA_PORT === "number" || typeof window.OVAS_DEFAULT_MEDIA_PORT === "string")
    ? window.OVAS_DEFAULT_MEDIA_PORT
    : 1024;
const OVAS_DEFAULT_SIGNALING_PORT =
  typeof window !== "undefined" &&
  (typeof window.OVAS_DEFAULT_SIGNALING_PORT === "number" || typeof window.OVAS_DEFAULT_SIGNALING_PORT === "string")
    ? window.OVAS_DEFAULT_SIGNALING_PORT
    : 49100;

export {
  OVAS_DEFAULT_SERVER,
  OVAS_DEFAULT_MEDIA_PORT,
  OVAS_DEFAULT_SIGNALING_PORT,
};
