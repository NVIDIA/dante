# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Fetch the NVIDIA packages selected by the stock Scout APT install."""
from concurrent.futures import ThreadPoolExecutor
import hashlib
from pathlib import Path
import re
import shlex
import subprocess
import sys
import tempfile
import time
from urllib.parse import urlsplit

MAX_RETRIES = 10


def packages(requested):
    plan = subprocess.check_output([
        "apt-get", "--print-uris", "-o", "Acquire::ForceHash=SHA256",
        "-y", "install", *requested,
    ], text=True)
    for line in plan.splitlines():
        if not line.startswith("'"):
            continue
        url, name, size, checksum = shlex.split(line)
        origin = urlsplit(url)
        if (origin.scheme, origin.netloc) != ("https", "developer.download.nvidia.com"):
            continue
        if not re.fullmatch(r"[a-z0-9][a-zA-Z0-9_.:%+~-]*\.deb", name):
            raise ValueError(f"Unexpected APT archive name: {name}")
        if not re.fullmatch(r"SHA256:[0-9a-f]{64}", checksum):
            continue
        yield url, name, int(size), checksum.removeprefix("SHA256:")


def fetch(entry, archives):
    url, name, size, checksum = entry
    with tempfile.TemporaryDirectory(dir=archives) as tmp:
        partial = Path(tmp) / name
        command = ["curl", "-q", "--silent", "--show-error", "--fail", "--location",
                   "--proto", "=https", "--proto-redir", "=https", "--connect-timeout", "15",
                   "--max-time", "600", "--speed-limit", "65536", "--speed-time", "30",
                   "--max-filesize", str(size), "--continue-at", "-", "--output", str(partial),
                   "--write-out", "%{http_code}", url]
        for attempt in range(MAX_RETRIES + 1):
            result = subprocess.run(command, stdout=subprocess.PIPE, text=True, check=False)
            if result.returncode == 0:
                break
            status = result.stdout.strip()
            print(f"{name}: transfer attempt {attempt + 1} exited {result.returncode} (HTTP {status})", flush=True)
            # A mirror may reject a byte range. Retry that package from byte zero.
            if result.returncode == 33 or (result.returncode == 22 and status == "416"):
                partial.unlink(missing_ok=True)
            elif result.returncode not in {5, 6, 7, 16, 18, 28, 35, 52, 55, 56, 92}:
                if result.returncode != 22 or status not in {"408", "429", "500", "502", "503", "504"}:
                    result.check_returncode()
            if attempt == MAX_RETRIES:
                result.check_returncode()
            time.sleep(min(2 ** attempt, 30))
        with partial.open("rb") as stream:
            digest = hashlib.file_digest(stream, "sha256").hexdigest()
        if partial.stat().st_size != size or digest != checksum:
            raise ValueError(f"{name}: archive differs from the APT index")
        partial.chmod(0o644)
        partial.replace(archives / name)
        print(f"Verified {name} ({size} bytes)", flush=True)


def prefetch(requested, archives):
    with ThreadPoolExecutor(max_workers=4) as pool:
        transfers = [pool.submit(fetch, entry, archives) for entry in packages(requested)]
        for transfer in transfers:
            transfer.result()


if __name__ == "__main__":
    prefetch(sys.argv[1:], Path("/var/cache/apt/archives"))
