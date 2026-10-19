#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Bound every bundle job by the same GitHub run-attempt deadline."""

import argparse
from datetime import datetime, timezone
import json
import math
import os
from pathlib import Path
import re
import signal
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request


DEFAULT_MINUTES = 360
MAX_MINUTES = 360
WORK_RESERVE_SECONDS = 180
STOP_GRACE_SECONDS = 10
WATCH_CANCEL_GRACE_SECONDS = 30
WATCH_FORCE_GRACE_SECONDS = 10
EXPECTED_JOBS = {"prepare", "native-amd64", "images", "images-amd64", "vm-images-arm64", "vm-images-amd64",
                 "charts", "vmctl-amd64", "vmctl-arm64", "bundle"}
KNOWN_JOBS = EXPECTED_JOBS
JOB_ALIASES = {"nico-prerequisites-amd64": "native-amd64", "images-arm64": "images"}


def publication_jobs(jobs):
    """Account for a matrix skipped before GitHub expands its job names."""
    for job in jobs:
        if not isinstance(job, dict):
            continue
        name = JOB_ALIASES.get(job.get("name", ""), job.get("name", ""))
        if (job.get("status") == "completed" and job.get("conclusion") == "skipped"
                and re.fullmatch(r"images(?:-|\s*-?\s*\$\{\{\s*matrix\.architecture\s*\}\})?", job.get("name", ""))):
            yield dict(job, name="images")
            yield dict(job, name="images-amd64")
        elif name in KNOWN_JOBS:
            yield dict(job, name=name)
        elif (job.get("status") == "completed" and job.get("conclusion") == "skipped"
              and re.fullmatch(r"vmctl(?:-|\s*-?\s*\$\{\{\s*matrix\.architecture\s*\}\})?", name)):
            for architecture in ("amd64", "arm64"):
                yield dict(job, name="vmctl-" + architecture)


def minutes(value):
    if not re.fullmatch(r"[1-9][0-9]{0,2}", str(value)) or not 1 <= int(value) <= MAX_MINUTES:
        raise ValueError(f"timeout_minutes must be an integer from 1 to {MAX_MINUTES}")
    return int(value)


def github_identity(environment):
    repository = environment.get("GITHUB_REPOSITORY", "")
    run = environment.get("GITHUB_RUN_ID", "")
    attempt = environment.get("GITHUB_RUN_ATTEMPT", "")
    if not re.fullmatch(r"[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+", repository):
        raise ValueError("GITHUB_REPOSITORY is required")
    if not re.fullmatch(r"[1-9][0-9]*", run) or not re.fullmatch(r"[1-9][0-9]*", attempt):
        raise ValueError("A positive GitHub run ID and attempt are required")
    return repository, int(run), int(attempt)


class GitHub:
    def __init__(self, environment):
        self.repository, self.run, self.attempt = github_identity(environment)
        self.token = environment.get("GH_TOKEN", "")
        if not self.token:
            raise ValueError("A GitHub Actions token is required to read the current run attempt")
        self.base = environment.get("GITHUB_API_URL", "https://api.github.com").rstrip("/")
        url = urllib.parse.urlsplit(self.base)
        if url.scheme != "https" or not url.hostname or url.username or url.password or url.query or url.fragment:
            raise ValueError("GITHUB_API_URL must be an HTTPS API origin")
        self.path = f"/repos/{self.repository}/actions/runs/{self.run}"

    def request(self, suffix, method="GET"):
        request = urllib.request.Request(self.base + self.path + suffix, method=method,
                                         headers={"Authorization": "Bearer " + self.token,
                                                  "Accept": "application/vnd.github+json",
                                                  "X-GitHub-Api-Version": "2022-11-28"})
        for attempt in range(3):
            remaining = getattr(self, "request_deadline", float("inf")) - time.time()
            if remaining <= 0:
                raise ValueError("GitHub run-budget API deadline reached")
            transient = True
            message = "GitHub run-budget API request failed"
            try:
                with urllib.request.urlopen(request, timeout=min(5, remaining)) as response:
                    raw = response.read()
                return json.loads(raw) if raw else None
            except urllib.error.HTTPError as error:
                # Cancellation can race successful completion. Never print
                # headers, response bodies, credentials, or command values.
                code = error.code
                error.close()
                if method == "POST" and code == 409:
                    return None
                transient = code in (408, 429, 500, 502, 503, 504)
                message += f" (HTTP {code})"
            except (OSError, urllib.error.URLError):
                pass
            if not transient or attempt == 2:
                raise ValueError(message) from None
            remaining = getattr(self, "request_deadline", float("inf")) - time.time()
            time.sleep(max(0, min(attempt + 1, remaining)))

    def metadata(self):
        return self.request(f"/attempts/{self.attempt}")

    def jobs(self, attempt=None):
        attempt = self.attempt if attempt is None else attempt
        result = []
        for page in range(1, 101):
            response = self.request(f"/attempts/{attempt}/jobs?per_page=100&page={page}")
            jobs = response.get("jobs") if isinstance(response, dict) else None
            if not isinstance(jobs, list):
                raise ValueError("GitHub returned invalid run-attempt jobs")
            result.extend(jobs)
            if len(jobs) < 100:
                return result
        raise ValueError("GitHub run-attempt job pagination exceeded its limit")

    def earlier_successes(self):
        # Re-run failed jobs does not execute already successful prerequisites.
        # They remain valid for this source-pinned attempt, as do jobs skipped
        # by its immutable component selection. Failed jobs must run again.
        results = {}
        for attempt in range(self.attempt - 1, 0, -1):
            for job in publication_jobs(self.jobs(attempt)):
                name = job.get("name")
                if name in KNOWN_JOBS and name not in results:
                    results[name] = job
            if KNOWN_JOBS <= results.keys():
                break
        return [job for job in results.values() if job.get("status") == "completed"
                and job.get("conclusion") in ("success", "skipped")]

    def cancel(self, force=False):
        self.request("/force-cancel" if force else "/cancel", "POST")


def attempt_budget(metadata, run, attempt, budget_minutes):
    budget_minutes = minutes(budget_minutes)
    if not isinstance(metadata, dict) or metadata.get("id") != run or metadata.get("run_attempt") != attempt:
        raise ValueError("GitHub metadata does not match this run attempt")
    try:
        started = datetime.fromisoformat(metadata["run_started_at"].replace("Z", "+00:00"))
        if started.tzinfo is None:
            raise ValueError("missing timezone")
        start = started.timestamp()
    except (KeyError, AttributeError, TypeError, ValueError, OverflowError):
        raise ValueError("GitHub run attempt has no valid run_started_at") from None
    return start, start + budget_minutes * 60


def initialize(environment):
    api = GitHub(environment)
    start, deadline = attempt_budget(api.metadata(), api.run, api.attempt, environment.get("DSX_TIMEOUT", str(DEFAULT_MINUTES)))
    if start > time.time() + 60:
        raise ValueError("GitHub run start is ahead of this runner's clock")
    if deadline <= time.time():
        print("Bundle attempt has exhausted its shared deadline; no work started.", file=sys.stderr, flush=True)
        return 124
    output = Path(environment["GITHUB_ENV"])
    with output.open("a") as stream:
        stream.write(f"DSX_RUN_STARTED_AT={start:.6f}\nDSX_RUN_DEADLINE={deadline:.6f}\nDSX_RUN_ATTEMPT={api.attempt}\n")
    print(f"Bundle attempt {api.attempt} deadline: {datetime.fromtimestamp(deadline, timezone.utc).isoformat()}", flush=True)
    return 0


def selected_deadline(environment):
    if environment.get("DSX_RUN_ATTEMPT") != environment.get("GITHUB_RUN_ATTEMPT") or not environment.get("DSX_RUN_ATTEMPT"):
        raise ValueError("Initialize the budget for the current GitHub run attempt before starting work")
    try:
        deadline = float(environment["DSX_RUN_DEADLINE"])
        start = float(environment["DSX_RUN_STARTED_AT"])
        if not math.isfinite(start) or not math.isfinite(deadline) or not 0 < deadline - start <= MAX_MINUTES * 60:
            raise ValueError("invalid deadline")
    except (KeyError, ValueError):
        raise ValueError("Bundle run deadline is missing or invalid") from None
    return deadline


def group_exists(pid):
    try:
        os.killpg(pid, 0)
        return True
    except ProcessLookupError:
        return False
    except PermissionError:
        # Some kernels report EPERM while an exited group leader awaits reaping.
        # Treat this as still present, and let the caller reap/check again.
        return True


def signal_group(pid, selected_signal):
    try:
        os.killpg(pid, selected_signal)
    except ProcessLookupError:
        pass


def stop_group(process, selected_signal=signal.SIGTERM, grace=STOP_GRACE_SECONDS):
    signal_group(process.pid, selected_signal)
    end = time.monotonic() + grace
    while time.monotonic() < end:
        process.poll()  # Reap the leader while still tracking its descendants.
        if not group_exists(process.pid):
            break
        time.sleep(0.05)
    process.poll()
    if group_exists(process.pid):
        signal_group(process.pid, signal.SIGKILL)
    process.wait()


def run_command(command, stage, deadline, reserve=WORK_RESERVE_SECONDS,
                grace=STOP_GRACE_SECONDS, heartbeat=60):
    if not command:
        raise ValueError("A command is required")
    if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_. -]{0,79}", stage):
        raise ValueError("Stage must be a short, printable name")
    if reserve < 0:
        raise ValueError("Reserved time must not be negative")
    remaining = deadline - time.time() - reserve - grace
    if remaining <= 0:
        print(f"[budget] {stage}: shared deadline exhausted; no work started", file=sys.stderr, flush=True)
        return 124
    started = time.monotonic()
    expires = started + remaining
    next_heartbeat = started + heartbeat
    received = []
    previous = {}

    def interrupted(selected_signal, _frame):
        if not received:
            received.append(selected_signal)

    for selected_signal in (signal.SIGINT, signal.SIGTERM):
        previous[selected_signal] = signal.signal(selected_signal, interrupted)
    process = None
    stopped = False
    print(f"[budget] {stage}: starting; {int(remaining)}s available before cleanup reserve", flush=True)
    try:
        # The wrapper must never echo command arguments or inherited secrets.
        # Descendants (including the private daemon and Packer) share this group.
        process = subprocess.Popen(command, start_new_session=True)
        while True:
            if received:
                stop_group(process, received[0], grace)
                stopped = True
                return 128 + received[0]
            result = process.poll()
            if result is not None:
                # A failed shell may leave a daemon behind. Bound its cleanup
                # even when the command leader has already exited.
                if group_exists(process.pid):
                    stop_group(process, grace=grace)
                stopped = True
                print(f"[budget] {stage}: finished after {int(time.monotonic() - started)}s (exit {result})", flush=True)
                return result if result >= 0 else 128 - result
            now = time.monotonic()
            if now >= expires:
                print(f"[budget] {stage}: deadline reached; terminating stage and descendants", file=sys.stderr, flush=True)
                stop_group(process, grace=grace)
                stopped = True
                return 124
            if now >= next_heartbeat:
                print(f"[budget] {stage}: running {int(now - started)}s; {max(0, int(expires - now))}s remaining", flush=True)
                next_heartbeat = now + heartbeat
            time.sleep(min(0.2, max(0, expires - now)))
    finally:
        if process is not None and not stopped and group_exists(process.pid):
            stop_group(process, grace=grace)
        for selected_signal, handler in previous.items():
            signal.signal(selected_signal, handler)


def work_complete(jobs, earlier=()):
    selected = {job["name"]: job for job in publication_jobs(earlier)
                if job.get("status") == "completed" and job.get("conclusion") in ("success", "skipped")}
    current = {job["name"]: job for job in publication_jobs(jobs)}
    # The finalizer must have reached a terminal state in this attempt. This
    # prevents a gap while dependent jobs are being created from looking done.
    if "bundle" not in current:
        return False
    selected.update(current)
    # Both native image workers and VM host jobs must be terminal, including
    # explicit skips; a failed prerequisite must not hide an active sibling.
    return EXPECTED_JOBS <= selected.keys() and all(job.get("status") == "completed" for job in selected.values())


def watch(environment, poll_seconds=15):
    api = GitHub(environment)
    try:
        _, deadline = attempt_budget(api.metadata(), api.run, api.attempt, environment.get("DSX_TIMEOUT", str(DEFAULT_MINUTES)))
    except ValueError:
        api.cancel()
        raise
    cancel_at = deadline - WATCH_CANCEL_GRACE_SECONDS
    force_at = deadline - WATCH_FORCE_GRACE_SECONDS
    api.request_deadline = cancel_at
    try:
        earlier = api.earlier_successes() if time.time() < cancel_at else []
    except ValueError:
        api.request_deadline = deadline
        api.cancel()
        raise ValueError("Cannot monitor the bundle deadline; run cancellation requested") from None
    cancelled = False
    print("[budget] Monitoring the shared bundle deadline", flush=True)
    while True:
        now = time.time()
        boundary = cancel_at if now < cancel_at else force_at if now < force_at else deadline
        api.request_deadline = boundary
        try:
            current = api.jobs()
            complete = work_complete(current, earlier)
        except ValueError:
            if time.time() < boundary:
                # Losing the monitor must not leave queued/setup jobs unbounded.
                # API calls already received bounded retries; stop the run now.
                api.request_deadline = deadline
                api.cancel()
                raise ValueError("Cannot monitor the bundle deadline; run cancellation requested") from None
            complete = False
        if complete:
            print("[budget] All publication jobs finished; deadline monitor stopped", flush=True)
            latest = {job["name"]: job for job in publication_jobs([*earlier, *current])}
            # GitHub's Re-run failed jobs must include this independent monitor.
            # A successful monitor on a failed bundle would otherwise be reused.
            successful = all(job.get("conclusion") in ("success", "skipped") for job in latest.values())
            successful = successful and all(latest[name].get("conclusion") == "success" for name in ("prepare", "bundle"))
            return 0 if successful else 1
        now = time.time()
        if now >= force_at:
            # A monitor that starts after the deadline still cancels immediately.
            api.request_deadline = max(deadline, now + 5)
            if not cancelled:
                api.cancel()
            # Only escalate after requesting normal cancellation. The extra
            # allowance bounds the final API call within the shared deadline.
            api.cancel(force=True)
            return 124
        if now >= cancel_at and not cancelled:
            print("[budget] Shared bundle deadline reached; cancelling unfinished jobs", file=sys.stderr, flush=True)
            api.request_deadline = force_at
            api.cancel()
            cancelled = True
        boundary = force_at if cancelled else cancel_at
        time.sleep(min(poll_seconds, max(0, boundary - time.time())))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="mode", required=True)
    commands.add_parser("init")
    commands.add_parser("watch")
    run = commands.add_parser("run")
    run.add_argument("--stage", required=True)
    run.add_argument("--reserve-seconds", type=int, default=WORK_RESERVE_SECONDS)
    run.add_argument("command", nargs=argparse.REMAINDER)
    args = parser.parse_args()
    if args.mode == "init":
        return initialize(os.environ)
    if args.mode == "watch":
        return watch(os.environ)
    command = args.command[1:] if args.command[:1] == ["--"] else args.command
    deadline = selected_deadline(os.environ)
    # Keep the three-minute reserve proportional for intentionally shorter runs.
    reserve = min(args.reserve_seconds, (deadline - float(os.environ["DSX_RUN_STARTED_AT"])) / 20)
    return run_command(command, args.stage, deadline, reserve)


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (ValueError, OSError) as error:
        print(f"Bundle run budget: {error}", file=sys.stderr)
        sys.exit(2)
