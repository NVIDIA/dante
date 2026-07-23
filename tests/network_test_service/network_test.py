# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

from typing import List
import subprocess
import socket
import uuid
import os
import time

from ..common import init_kit_app, inject_kit_app, build_kit_app, launch_kit_app, stop_kit_app


def launch_test_kit_app() -> List[subprocess.Popen]:
    root_dir = os.getenv("KIT_APP_ROOT_DIR", "../../src/kit-apps")

    dst = "../../tmp/omni_network_test_service/"
    init_kit_app(path=dst, app_name="omni.network_test_service",
                 extension=False, app_type="kit_service", version="0.1.0")
    init_kit_app(path=dst, app_name="omni.socket_extension",
                 extension=True, app_type="cpp_extension", version="0.1.0")

    src = os.path.join(root_dir, "network_test_service/")
    inject_kit_app(src, dst)
    build_kit_app(dst)

    h = launch_kit_app(dst)
    handles = [h]

    return handles


MAX_RETRIES = 60
RETRY_TIMER = 0.5


def connect(sock, addr, port):
    for _ in range(MAX_RETRIES):
        try:
            sock.connect((addr, port))
        except socket.error:
            time.sleep(RETRY_TIMER)
            continue
        break
    else:
        raise Exception("connection never valid")

    return sock


def test_network_success():
    hs = launch_test_kit_app()
    ports = [(8800, socket.SOCK_STREAM),
             (49100, socket.SOCK_STREAM), (1024, socket.SOCK_DGRAM)]
    for p in ports:
        port = p[0]
        proto = p[1]

        sock = socket.socket(socket.AF_INET, proto)
        sock = connect(sock, "localhost", port)

        msg = uuid.uuid4().bytes
        sock.sendall(msg)

        back = b""
        while len(back) < 16:
            back += sock.recv(16)

        assert back == msg

    for h in hs:
        stop_kit_app(h)


def test_network_udp_failure():
    # TODO acwrenn
    # Nothing really to actually test here in the target application
    # We are just testing that the kit application echos traffic on the 3 target ports
    # I want to keep this test case in mind though, so leaving this here as a tombstone
    # Like - if the target application starts to exhibit some behavior on connection, like by logging the echo'ed string,
    # We can add tests here, and make sure that a failure to connect doesn't result in logged lines in the app
    # But since all testable behavior happens in this test, then there is nothing really to do here.
    return
