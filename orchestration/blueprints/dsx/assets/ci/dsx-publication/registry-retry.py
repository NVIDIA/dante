#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Retry individual NGC CLI transfers without retrying builds or cache decisions."""
import argparse
import os
from pathlib import Path
import re
import signal
import subprocess
import sys
import tempfile
import time

ATTEMPTS = 5
DELAYS = (2, 4, 8, 16)
RETRY_STATUS = {"408", "429", "500", "502", "503", "504"}
STATUS = re.compile(r"(?:^|[^a-z0-9_./-])(?:HTTP(?:/[0-9.]+)?\s+(?:status(?:\s+code)?[\s:=]*)?|"
                    r"HTTP\s*:\s+|status(?:\s+code)?[\s:=]+|"
                    r"status from (?:HEAD|GET|POST|PUT|PATCH|DELETE) request to \S+:\s*)([1-5][0-9]{2})(?![a-z0-9_./-])", re.I)
PERMANENT = re.compile(r"unauthorized|authentication required|access denied|requested access.*denied|forbidden|permission denied|"
                       r"certificate|x509|digest[^\n]*(?:mismatch|invalid|verification failed)|"
                       r"(?:mismatch|invalid|unexpected)[^\n]*digest|checksum|"
                       r"no matching manifest|no image found in manifest list|wrong platform|unsupported platform|"
                       r"invalid (?:reference|manifest|config|argument)|unsupported (?:manifest|config|protocol)|"
                       r"unknown flag|unknown shorthand flag|flag provided but not defined|(?:context|operation) cancel(?:ed|led)|"
                       r"does not match.*platform|cannot connect to the Docker daemon|is the docker daemon running|"
                       r"no such file or directory|no such host", re.I)
TRANSIENT = re.compile(r"too many requests|timeout|timed out|context deadline exceeded|connection (?:reset|refused|aborted)|"
                       r"broken pipe|temporary failure in name resolution|server misbehaving|"
                       r"network (?:is )?unreachable|no route to host|unexpected EOF|(?:^|[\s:])EOF\s*$|"
                       r"\b(?:408\s+Request Timeout|429\s+Too Many Requests|500\s+Internal Server Error|"
                       r"502\s+Bad Gateway|503\s+Service Unavailable|504\s+Gateway Timeout)\b", re.I)


def text(value):
    return value.decode(errors="replace") if isinstance(value, bytes) else str(value or "")


def transient(message):
    statuses = STATUS.findall(message)
    if any(status in {"401", "403", "404"} for status in statuses) or PERMANENT.search(message):
        return False
    return bool(any(status in RETRY_STATUS for status in statuses) or TRANSIENT.search(message))


def ngc_operation(args):
    if not args or not any(re.match(r"^(?:(?:docker|oci)://)?nvcr\.io(?:/|$)", str(arg)) for arg in args[1:]):
        return False
    tool = Path(str(args[0])).name
    words = list(map(str, args[1:]))
    # Known global options can precede the operation. Never search arbitrary
    # build/run arguments for a word that happens to look like a registry verb.
    options = {"docker": {"--config", "--context", "--host", "-H", "--log-level"},
               "skopeo": {"--override-os", "--override-arch", "--override-variant", "--registries-conf", "--policy"}}
    while words and words[0].startswith("-"):
        option = words.pop(0)
        if "=" in option and option.split("=", 1)[0] in options.get(tool, set()):
            continue
        if option not in options.get(tool, set()) or not words:
            return False
        words.pop(0)
    if not words:
        return False
    if tool == "docker":
        return words[0] in {"login", "pull", "push"}
    if tool == "skopeo":
        return words[0] in {"inspect", "copy", "login"}
    if tool == "helm":
        return words[0] in {"pull", "push"} or words[:2] == ["registry", "login"]
    if tool == "oras":
        return words[0] in {"login", "resolve", "cp", "tag", "push", "pull"} or words[:2] in (["manifest", "fetch"], ["manifest", "push"], ["blob", "fetch"])
    return False


def run(args, *, runner=None, sleep=None, **kwargs):
    """Match subprocess.run results/check semantics; preserve captured bytes.

    Only allowlisted NGC operations are retried. Callers retain their original
    missing-manifest and digest checks after the command finally returns.
    """
    runner, sleep = runner or subprocess.run, sleep or time.sleep
    if not ngc_operation(args) or os.environ.get("DSX_REGISTRY_RETRY_ACTIVE") == "1":
        return runner(args, **kwargs)
    kwargs["env"] = dict(kwargs.get("env") or os.environ, DSX_REGISTRY_RETRY_ACTIVE="1")
    check = kwargs.pop("check", False)
    for attempt in range(ATTEMPTS):
        # Fetch callers already capture output. For streamed transfers, leave
        # stdout untouched and spool stderr only for failure classification.
        spool = not kwargs.get("capture_output") and "stderr" not in kwargs
        if spool:
            with tempfile.TemporaryFile() as errors:
                result = runner(args, check=False, stderr=errors, **kwargs)
                errors.seek(0)
                diagnostic = errors.read()
            if diagnostic:
                sys.stderr.write(text(diagnostic))
                sys.stderr.flush()
            if result.stderr is None:
                result.stderr = text(diagnostic) if kwargs.get("text") or kwargs.get("encoding") else diagnostic
        else:
            result = runner(args, check=False, **kwargs)
        message = text(result.stderr) + "\n" + text(result.stdout)
        if (result.returncode == 0 or result.returncode < 0 or result.returncode >= 128
                or attempt == ATTEMPTS - 1 or not transient(message)):
            if check:
                result.check_returncode()
            return result
        # Do not print argv or stdin: login credentials remain scoped inputs.
        print(f"Transient NGC registry failure; retry {attempt + 2}/{ATTEMPTS} in {DELAYS[attempt]}s.", file=sys.stderr)
        sleep(DELAYS[attempt])
    raise AssertionError("unreachable registry retry state")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--passthrough", action="store_true", help="Execute non-NGC commands once without modification")
    parser.add_argument("--stdin", action="store_true", help="Read stdin once and replay it for each login attempt")
    parser.add_argument("command", nargs=argparse.REMAINDER)
    args = parser.parse_args()
    if not args.command:
        parser.error("a registry command is required")
    if not ngc_operation(args.command) and args.passthrough:
        os.execvp(args.command[0], args.command)
    if not ngc_operation(args.command):
        parser.error("only NGC registry CLI operations are supported")
    options = {"input": sys.stdin.buffer.read()} if args.stdin else {}
    try:
        result = run(args.command, **options)
    except KeyboardInterrupt:
        return 130
    if result.returncode < 0:
        signum = -result.returncode
        if signum not in (signal.SIGKILL, signal.SIGSTOP):
            signal.signal(signum, signal.SIG_DFL)
        signal.raise_signal(signum)
    return result.returncode


if __name__ == "__main__":
    raise SystemExit(main())
