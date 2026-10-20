#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Overlay bundle cache pulls so private images can never fall back to source builds.

Only the bundle publisher enables this overlay. Standalone publication keeps the
original cache-miss behavior and can build these images with private source access.
Bundle preparation controls image paths: their basename is the logical image key.
"""


SHELL_FILE = "src/dante/pkg/dsx/imagecache/shell.go"
PRIVATE_IMAGE_KEYS = frozenset((
    "mono-settings", "mono-tenant-mgmt", "mono-vpc", "mono-sg", "mono-compute-api",
    "mono-events", "mono-events-monitor", "mono-inventory",
    "mono-baremetal-instance-controller", "mono-shard-allocation",
    "mono-compute-provisioning", "mono-vpc-shard", "mono-virtual-instance-controller",
    "mono-vm-image-controller", "mono-vm-images", "mono-sg-shard",
    "stratumsim", "stratumsim-rust-builder", "rms-test-device-environment",
))

START = "dante_pull_cached_image() {\n"
END = "\ndante_publish_cached_image() {"
ORIGINAL = '''  else
    status=$?
    return "$status"
  fi
}'''
MARKER = "# Bundle workers require manually published private-source images."
REPLACEMENT = '''  else
    status=$?
    ''' + MARKER + '''
    if [ "$status" -eq 3 ]; then
      local required_image="${image##*/}"
      required_image="${required_image%%:*}"
      required_image="${required_image%%@*}"
      case "$required_image" in
        ''' + "|".join(sorted(PRIVATE_IMAGE_KEYS)) + ''')
          printf 'Required prepublished private-source image is missing: %s (%s). Publish the private images to NGC manually before running the bundle; private source builds are disabled for bundle workers.\\n' "$image" "$platform" >&2
          return 1
          ;;
      esac
    fi
    return "$status"
  fi
}'''


def transform(content):
    """Patch only the confirmed-miss branch; reject changed or partial overlays."""
    if content.count(START) != 1 or content.count(END) != 1:
        raise ValueError("Unsupported image cache helpers for required private images")
    before, remaining = content.split(START)
    function, after = remaining.split(END)
    if MARKER in content:
        if content.count(MARKER) != 1 or function.count(REPLACEMENT) != 1 or ORIGINAL in function:
            raise ValueError("Incomplete required-private-images overlay")
        return content
    if function.count(ORIGINAL) != 1:
        raise ValueError("Unsupported image cache miss handling for required private images")
    return before + START + function.replace(ORIGINAL, REPLACEMENT, 1) + END + after
