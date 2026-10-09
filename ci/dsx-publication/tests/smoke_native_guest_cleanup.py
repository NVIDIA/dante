#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Run real native chroot namespace cleanup checks on privileged Linux.

Invoke explicitly with sudo; this script first enters its own private mount
namespace. Requires a C compiler with static libc, mount, umount and unshare.
No guest image, network access, Docker socket or block device is needed.
"""
import argparse
import importlib.util
import json
import os
from pathlib import Path
import shutil
import signal
import subprocess
import sys
import tempfile
import threading
import time

sys.dont_write_bytecode = True
SCRIPT = Path(__file__).resolve()
BUILDER = SCRIPT.parents[3] / "src/dante/pkg/dsx/nico_vm/assets/adapter/native-image-builder.py"
PROBE = r'''
#include <fcntl.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mount.h>
#include <sys/stat.h>
#include <sys/types.h>
#include <unistd.h>

int main(int argc, char **argv) {
    struct stat guest, init, shm;
    if (argc != 2 || stat("/", &guest) || stat("/proc/1/root", &init) ||
        (guest.st_dev == init.st_dev && guest.st_ino == init.st_ino)) return 20;
    if (stat("/dev/shm", &shm) || (shm.st_mode & 07777) != 01777) return 21;
    if (mount("/data", "/data", NULL, MS_BIND, NULL)) { perror("self-bind"); return 22; }
    int ready[2];
    if (pipe(ready)) return 23;
    pid_t child = fork();
    if (child < 0) return 24;
    if (child == 0) {
        close(ready[0]);
        if (setsid() < 0 || chdir("/data")) _exit(25);
        signal(SIGTERM, SIG_IGN);
        int fd = open("writes", O_WRONLY | O_CREAT | O_APPEND, 0600);
        if (fd < 0 || write(fd, "x", 1) != 1 || fsync(fd) || write(ready[1], "x", 1) != 1) _exit(26);
        close(ready[1]); close(STDIN_FILENO); close(STDOUT_FILENO); close(STDERR_FILENO);
        for (;;) { if (write(fd, "x", 1) != 1 || fsync(fd)) _exit(27); usleep(10000); }
    }
    close(ready[1]);
    char value;
    if (read(ready[0], &value, 1) != 1) return 28;
    close(ready[0]);
    if (strcmp(argv[1], "success") == 0) return 0;
    if (strcmp(argv[1], "failure") == 0) return 7;
    for (;;) pause();
}
'''


def run(arguments, **kwargs):
    return subprocess.run([str(value) for value in arguments], check=True, timeout=30, **kwargs)


def smoke():
    spec = importlib.util.spec_from_file_location("native_builder", BUILDER)
    builder = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(builder)
    with tempfile.TemporaryDirectory(prefix="native-guest-cleanup-") as temporary:
        work = Path(temporary)
        source, binary = work / "probe.c", work / "probe"
        source.write_text(PROBE)
        run(["cc", "-static", "-O2", "-Wall", "-Werror", source, "-o", binary])
        unrelated = subprocess.Popen(["sleep", "300"])
        try:
            for mode in ("success", "failure", "timeout", "cancel"):
                root = work / mode
                root.mkdir()
                run(["mount", "-t", "tmpfs", "-o", "size=8m", "tmpfs", root])
                try:
                    shutil.copyfile(binary, root / "probe")
                    (root / "probe").chmod(0o755)
                    (root / "data").mkdir()
                    runner = builder.Runner(30)
                    with builder.mounted_chroot(runner, root):
                        timer, previous = None, None
                        if mode == "cancel":
                            def interrupted(_signal, _frame):
                                raise InterruptedError("cancelled by test")
                            previous = signal.signal(signal.SIGTERM, interrupted)
                            timer = threading.Timer(0.5, os.kill, args=(os.getpid(), signal.SIGTERM))
                            timer.start()
                        try:
                            status = runner.chroot(root, "/probe", mode, check=False,
                                                   timeout=0.5 if mode == "timeout" else 10)
                            assert mode in ("success", "failure"), mode
                            assert status == (7 if mode == "failure" else 0), (mode, status)
                        except subprocess.TimeoutExpired:
                            assert mode == "timeout"
                        except InterruptedError:
                            assert mode == "cancel"
                        finally:
                            if timer:
                                timer.cancel()
                                timer.join()
                                signal.signal(signal.SIGTERM, previous)
                        # Namespace init exited: its detached, SIGTERM-ignoring
                        # writer must already be dead before filesystem cleanup.
                        writes = root / "data/writes"
                        before = writes.read_bytes()
                        assert before
                        time.sleep(0.1)
                        assert writes.read_bytes() == before, "guest writer survived " + mode
                        assert unrelated.poll() is None, "unrelated process was killed"
                        assert not any(str(root / "data") in line.split()[4]
                                       for line in Path("/proc/self/mountinfo").read_text().splitlines()), mode
                    # No lazy/forced unmount: held cwd/fds or leaked self-binds
                    # make this fail just as the original BMC disk failed.
                    run(["umount", root])
                    print(json.dumps({"mode": mode, "result": "PASS", "init_outside_chroot": True,
                                      "external_process_alive": True, "normal_unmount": True}), flush=True)
                finally:
                    if os.path.ismount(root):
                        run(["umount", "--recursive", root])
        finally:
            unrelated.terminate()
            unrelated.wait(timeout=10)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--isolated", action="store_true", help=argparse.SUPPRESS)
    args = parser.parse_args()
    if sys.platform != "linux" or os.geteuid() != 0:
        parser.error("Run this smoke as root on Linux (for example sudo -n python3 ...)")
    if args.isolated:
        smoke()
    else:
        raise SystemExit(subprocess.call(["unshare", "--mount", "--propagation", "private",
                                         sys.executable, str(SCRIPT), "--isolated"]))
