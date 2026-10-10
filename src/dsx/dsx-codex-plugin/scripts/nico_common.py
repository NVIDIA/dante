# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Shared nonsecret URL validation and private local-state transactions."""

from contextlib import contextmanager
import ipaddress
import json
import os
from pathlib import Path
import tempfile
import re
from urllib.parse import unquote, urlsplit


def registry_path():
    """Reuse an existing NICo registry when upgrading to the DSX plugin."""
    override = os.environ.get("NICO_CONNECTIONS_FILE")
    if override is not None:
        return Path(override).expanduser()
    directory = Path.home() / ".config"
    current = directory / "dsx-codex-plugin" / "connections.json"
    legacy = directory / "nico-codex-plugin" / "connections.json"
    if not current.exists() and legacy.is_file():
        return legacy
    return current


def validate_url(value):
    """Validate a saved endpoint and return its canonical trailing-slash form."""
    if not isinstance(value, str) or not value:
        raise ValueError("Connection URL must be a nonempty string")
    if any(character.isspace() or ord(character) <= 32 or ord(character) == 127 for character in value):
        raise ValueError("Connection URL contains whitespace or control characters")
    try:
        parsed = urlsplit(value)
        host, port = parsed.hostname, parsed.port
    except ValueError:
        raise ValueError("Invalid connection URL") from None
    if not host or parsed.username is not None or parsed.password is not None or parsed.query or parsed.fragment or port == 0:
        raise ValueError("Connection URL must have a host and no credentials, query, or fragment")
    loopback = host.lower() == "localhost"
    try:
        loopback = loopback or ipaddress.ip_address(host).is_loopback
    except ValueError:
        pass
    if parsed.scheme != "https" and not (parsed.scheme == "http" and loopback):
        raise ValueError("Use HTTPS or an explicit HTTP loopback URL")
    if any(part in (".", "..") for part in unquote(parsed.path).split("/")):
        raise ValueError("Connection URL contains path traversal")
    return value.rstrip("/")


def presentation_settings(profile):
    """Validate the small, nonsecret context shared by readers and skill summaries."""
    settings = profile.get("presentation", {})
    if not isinstance(settings, dict) or set(settings) - {"mode", "ui_base_url", "site_hardware"}:
        raise ValueError("Invalid presentation settings")
    if "mode" in settings and settings["mode"] not in ("operator", "booth"):
        raise ValueError("Presentation mode must be operator or booth")
    if "ui_base_url" in settings:
        value = settings["ui_base_url"]
        if not isinstance(value, str) or not value or any(c.isspace() or ord(c) < 32 or ord(c) == 127 for c in value):
            raise ValueError("Invalid UI base URL")
        parsed = urlsplit(value)
        if (parsed.scheme not in ("http", "https") or not parsed.hostname or parsed.port == 0
                or parsed.username is not None or parsed.password is not None or parsed.query or parsed.fragment
                or any(part in (".", "..") for part in unquote(parsed.path).split("/"))):
            raise ValueError("UI base URL must be HTTP(S) without credentials, query, or fragment")
    hardware = settings.get("site_hardware", {})
    if (not isinstance(hardware, dict) or any(
            not isinstance(site, str) or not re.fullmatch(r"[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}", site)
            or mode not in ("simulated", "virtual", "physical", "unknown")
            for site, mode in hardware.items())):
        raise ValueError("Site hardware requires Site UUIDs and known hardware modes")
    # Accept legacy profiles, but no longer expose dashboard settings to agents.
    return {key: value for key, value in settings.items() if key != "ui_base_url"}


def atomic_json(path, data):
    """Replace JSON privately; callers lock the entire transaction when updating.

    Flush the replacement's directory on POSIX before returning. Unsupported
    directory syncing raises an error instead of asserting a durable journal write.
    Windows retains atomic replacement and file flushing; directory durability
    there depends on the filesystem and operating system.
    """
    path = Path(path)
    path.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    fd, name = tempfile.mkstemp(prefix="." + path.name + "-", dir=path.parent)
    try:
        with os.fdopen(fd, "w") as stream:
            json.dump(data, stream, indent=2)
            stream.write("\n")
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(name, path)
        if os.name != "nt":
            directory = os.open(path.parent, os.O_RDONLY | getattr(os, "O_DIRECTORY", 0))
            try:
                os.fsync(directory)
            finally:
                os.close(directory)
    finally:
        if os.path.exists(name):
            os.unlink(name)


@contextmanager
def locked_file(path):
    """Serialize local-state transactions on a stable sidecar lock file.

    Atomic replacement changes the state file's inode, so locking that file itself
    would let later callers bypass an existing waiter. Keep this sidecar in place.
    """
    path = Path(path)
    path.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    descriptor = os.open(str(path) + ".lock", os.O_RDWR | os.O_CREAT, 0o600)
    with os.fdopen(descriptor, "r+b") as lock:
        if os.name == "nt":
            import msvcrt
            # Windows byte-range locks need an existing byte.
            if os.fstat(lock.fileno()).st_size == 0:
                lock.write(b"\0")
                lock.flush()
            lock.seek(0)
            msvcrt.locking(lock.fileno(), msvcrt.LK_LOCK, 1)
        else:
            import fcntl
            fcntl.flock(lock.fileno(), fcntl.LOCK_EX)
        try:
            yield
        finally:
            if os.name == "nt":
                lock.seek(0)
                msvcrt.locking(lock.fileno(), msvcrt.LK_UNLCK, 1)
            else:
                fcntl.flock(lock.fileno(), fcntl.LOCK_UN)
