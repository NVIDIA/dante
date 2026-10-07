#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Preserve bundle identities while fitting component-specific OCI tag limits."""

import hashlib
import json
import re


IMAGE_TAG = re.compile(r"[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}\Z")


def validate_tag(tag):
    if not isinstance(tag, str) or not IMAGE_TAG.fullmatch(tag):
        raise ValueError("Bundle tag must contain 1-128 ASCII letters, digits, underscores, periods or hyphens, "
                         "starting with a letter, digit or underscore")
    return tag


def component_digest(original, tag):
    """Bind the complete original identity and exact user tag without ambiguity."""
    validate_tag(tag)
    identity = json.dumps([original, tag], separators=(",", ":")).encode("utf-8")
    return hashlib.sha256(identity).hexdigest()[:32]


def image_tag(original, tag, limit=128):
    """Append the literal bundle tag when it fits; otherwise retain a hashed identity."""
    if not isinstance(original, str) or not IMAGE_TAG.fullmatch(original):
        raise ValueError("Original image tag is not a valid OCI tag")
    validate_tag(tag)
    if not isinstance(limit, int) or not 1 <= limit <= 128:
        raise ValueError("Component tag limit must be between 1 and 128")
    result = original + "-" + tag
    if len(result) <= limit:
        return result
    suffix = "-b" + component_digest(original, tag)
    if limit <= len(suffix):
        raise ValueError("Component tag limit cannot retain a 128-bit bundle identity")
    return original[:limit - len(suffix)] + suffix
