// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

function loadWindowVar<T>(v: string, def: T): T {
    let w = (window as any);
  if (typeof w !== 'undefined' && v in w) {
    return w[v] as T;
  } else {
    return def;
  }
}

let OVAS_DEFAULT_SERVER = loadWindowVar("OVAS_DEFAULT_SERVER", "127.0.0.1");
let OVAS_DEFAULT_MEDIA_PORT = loadWindowVar("OVAS_DEFAULT_MEDIA_PORT", 1024);
let OVAS_DEFAULT_SIGNALING_PORT = loadWindowVar("OVAS_DEFAULT_SIGNALING_PORT", 49100);


export {
  OVAS_DEFAULT_SERVER,
  OVAS_DEFAULT_MEDIA_PORT,
  OVAS_DEFAULT_SIGNALING_PORT,
};
