#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Check SSH source access for uncached bundle images before any source builds."""

import argparse
import importlib.util
import json
import os
from pathlib import Path
import re
import signal
import subprocess
import sys
from urllib.parse import urlsplit


spec = importlib.util.spec_from_file_location("publisher_metadata", Path(__file__).with_name("prepare-publisher.py"))
metadata = importlib.util.module_from_spec(spec)
spec.loader.exec_module(metadata)


class SourceAccessError(RuntimeError):
    """A source-access diagnostic that contains no external tool output."""


def ssh_repository(repository):
    if repository.startswith("ssh://"):
        parsed = urlsplit(repository)
        if not parsed.hostname or parsed.password or parsed.query or parsed.fragment:
            raise ValueError("SSH source must have a hostname and no embedded password, query or fragment")
        return True
    return bool(re.fullmatch(r"[\w.-]+@[\w.-]+:[^\s]+", repository))


def check_access(repository, timeout=90):
    # Use the publication job's existing strict SSH identity/configuration.
    # ls-remote verifies connectivity and read authorization without cloning.
    process, completed = None, False
    previous = {}

    def interrupted(selected_signal, _frame):
        raise SystemExit(128 + selected_signal)

    try:
        for selected_signal in (signal.SIGINT, signal.SIGTERM):
            previous[selected_signal] = signal.signal(selected_signal, interrupted)
        process = subprocess.Popen(["git", "ls-remote", "--", repository, "HEAD"],
                                   stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
                                   stderr=subprocess.PIPE, start_new_session=True,
                                   env=dict(os.environ, GIT_TERMINAL_PROMPT="0"))
        try:
            _, diagnostic = process.communicate(timeout=timeout)
            completed = True
        except subprocess.TimeoutExpired:
            raise SourceAccessError("SSH source access timed out; check runner routing and SSH configuration") from None
    finally:
        try:
            if process is not None and not completed:
                # Git has a separate process group so timeout cleanup reaches
                # its SSH children. Cancellation must clean that group too;
                # the outer publication deadline cannot signal it directly.
                for selected_signal in previous:
                    signal.signal(selected_signal, signal.SIG_IGN)
                try:
                    os.killpg(process.pid, signal.SIGKILL)
                except ProcessLookupError:
                    pass
                process.communicate()
        finally:
            for selected_signal, handler in previous.items():
                signal.signal(selected_signal, handler)
    if process.returncode:
        # Do not copy arbitrary credential-helper output into uploaded reports.
        if b"Could not resolve hostname" in diagnostic:
            reason = "runner DNS could not resolve the source host"
        elif b"Host key verification failed" in diagnostic:
            reason = "SSH host trust is missing or does not match"
        elif b"Permission denied" in diagnostic:
            reason = "SSH source identity is not authorized"
        else:
            reason = "Git could not read the repository; check source routing and SSH access"
        raise SourceAccessError(reason)


def preflight(root, authfile, *, inspect=None, access=None):
    root = Path(root)
    inspect, access = inspect or metadata.inspect_image, access or check_access
    plan = json.loads((root / "reports/bundle-image-build-plan.json").read_text())
    source = json.loads((root / "reports/source.json").read_text())
    for field in ("publisher_commit", "workflow", "bundle_tag"):
        if not plan.get(field) or plan[field] != source.get(field):
            raise ValueError("Source preflight requires the current bundle image build plan")
    report = {"complete": False, "publisher_commit": source["publisher_commit"], "sources": []}
    try:
        repositories = {}
        for image in plan["images"]:
            repository = image.get("source", {}).get("Repository", "")
            if ssh_repository(repository):
                repositories.setdefault(repository, []).append(image)
        for repository, images in repositories.items():
            entry = {"repository": repository, "status": "checking"}
            report["sources"].append(entry)
            stage = "registry"
            try:
                # Only confirmed cache hits avoid source checks. Registry errors
                # and invalid architecture metadata are failures, never misses.
                missing = False
                for image in images:
                    reference, platform = image.get("canonical_reference"), image.get("platform")
                    if not reference or platform not in ("linux/arm64", "linux/amd64"):
                        missing = True
                        break
                    if not inspect(reference, platform, {}, authfile):
                        missing = True
                        break
                if missing:
                    print(f"Checking SSH source access: {repository}", flush=True)
                    stage = "source"
                    access(repository)
                    entry["status"] = "accessible"
                else:
                    entry["status"] = "cached"
            except (OSError, ValueError, RuntimeError) as error:
                if stage == "source" and isinstance(error, SourceAccessError):
                    reason = str(error)
                elif stage == "source":
                    reason = "SSH source access check failed; check runner routing and SSH configuration"
                else:
                    reason = "Registry cache metadata could not be verified; check registry access and image architecture"
                entry.update(status="failed", error=reason)
                raise RuntimeError(f"Source preflight failed for {repository}: {reason}. "
                                   "Required uncached sources must be reachable from this runner "
                                   "before starting component builds.") from None
        report["complete"] = True
        return report
    finally:
        (root / "reports/source-preflight.json").write_text(json.dumps(report, indent=2) + "\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("root")
    parser.add_argument("authfile")
    args = parser.parse_args()
    try:
        preflight(args.root, args.authfile)
    except (OSError, ValueError, RuntimeError) as error:
        sys.exit(str(error))
