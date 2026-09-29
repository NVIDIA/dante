// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package cache separates reusable downloads from NemoClaw deployment state.
// The SSH client owns execution and dry-run behavior; rendering has no effects.
package cache

// LifecycleScript operates only on the dedicated installer download cache and
// DANTE's checkout. It never prunes shared Docker or package-manager caches.
const LifecycleScript = `
NEMOCLAW_DOWNLOAD_CACHE=/var/cache/dante/nemoclaw

prepare_nemoclaw_download_cache() {
  sudo_cmd mkdir -p "$NEMOCLAW_DOWNLOAD_CACHE/npm" "$NEMOCLAW_DOWNLOAD_CACHE/pip" "$NEMOCLAW_DOWNLOAD_CACHE/uv"
  sudo_cmd chmod 700 "$NEMOCLAW_DOWNLOAD_CACHE"
}

clean_nemoclaw_download_cache() {
  if [ "$PURGE_CACHE" = true ]; then
    sudo_cmd rm -rf -- "$NEMOCLAW_DOWNLOAD_CACHE"
  else
    # Keep npm's content-addressed packages, never installer diagnostic logs.
    sudo_cmd rm -rf -- "$NEMOCLAW_DOWNLOAD_CACHE/npm/_logs"
  fi
}

clean_nemoclaw_checkout() {
  if [ "$REMOVE_INSTALL_DIR" = true ] || [ "$PURGE_CACHE" = true ]; then
    sudo_cmd rm -rf -- "$INSTALL_DIR"
  elif [ -d "$INSTALL_DIR/.git" ] && [ ! -L "$INSTALL_DIR" ]; then
    # Retain Git objects and tracked source only. In particular, do not retain
    # ignored .env files, node_modules, generated configuration or old dist.
    sudo_cmd git -C "$INSTALL_DIR" reset --hard HEAD
    sudo_cmd git -C "$INSTALL_DIR" clean -ffdx
  elif [ -e "$INSTALL_DIR" ] || [ -L "$INSTALL_DIR" ]; then
    echo "Refusing to preserve an unrecognized NemoClaw checkout" >&2
    return 1
  fi
}
`
