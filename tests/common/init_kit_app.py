# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import subprocess
import os
import shutil
import select
import signal
import sys
import psutil

# TODO acwrenn
# move these to cli arg flags

repo = "https://github.com/NVIDIA-Omniverse/kit-app-template"


DOWN_KEY = b"\x1B[B"
UP_KEY = b"\x1B[A"
LEFT_KEY = b"\x1B[D"
RIGHT_KEY = b"\x1B[C"
SELECTION_CHAR = b"\xe2\x9d\xaf"
BACKSPACE_CHAR = b"\x08"
NL_CHAR = b"\r"


def clone_repo(path):
    if os.path.isdir(path):
        return
    subprocess.run(["git", "clone", repo, path])


def write(bs, w):
    w.write(bs)
    w.flush()


def read_line(stream):
    d = b""
    while True:
        d += stream.read(1)
        if len(d) == 0:
            return None
        if d[-1] == 10:  # b"\n"
            return d.strip()


def nom_lines(stream):
    lines = []
    while True:
        if select.select([stream,], [], [], 2.0)[0]:
            lines.append(read_line(stream))
        else:
            return lines


def init_kit_app(*, path="./tmp/kit-app-template", app_name="omni.network_test_service", extension=False, app_type="kit_service", version="0.1.0"):
    clone_repo(path)
    old = os.getcwd()
    os.chdir(path)

    h = subprocess.Popen(["./repo.sh", "template", "new"],
                         stdin=subprocess.PIPE, stdout=subprocess.PIPE)

    while True:
        line = read_line(h.stdout)
        if line is None:
            break
        if line == b"":
            continue
        elif line == b"\xe2\x9d\xaf Yes":
            pass
        elif line == b"No":
            write(NL_CHAR, h.stdin)
        elif line == b"\xe2\x9d\xaf Application>":
            pass
        elif line == b"Extension>":
            if extension:
                downs = 1
            else:
                downs = 0
            write(downs * DOWN_KEY + NL_CHAR, h.stdin)

        # The last line in the app selection types
        # If this is updated, we should move this down to known stubs.
        elif line == b"[kit_service]: Kit Service" or line == b"Setup Extensions>":
            if app_type == "kit_base_editor":
                downs = 0
            elif app_type == "omni_usd_composer":
                downs = 1
            elif app_type == "omni_usd_explorer":
                downs = 2
            elif app_type == "omni_usd_viewer":
                downs = 3
            elif app_type == "kit_service":
                downs = 4
            elif app_type == "basic_python_extension":
                downs = 0
            elif app_type == "basic_cpp_extension":
                downs = 1
            elif app_type == "basic_python_ui_extension":
                downs = 2
            elif app_type == "Setup Extensions":
                raise Exception("Setup extensions not yet supported!")
            # Whether we create an application or an extension,
            # We do 1. name, 2. display name, 3. version
            # The printing of these lines is pretty chaotic, so its hard to detect.
            # But we can just handle them all ahead of time, and skip the reading of the lines until after we've made all our character selections
            write(
                downs * DOWN_KEY + NL_CHAR + 50 * BACKSPACE_CHAR + app_name.encode("ascii") + NL_CHAR + NL_CHAR + 50 * BACKSPACE_CHAR + version.encode("ascii") + NL_CHAR, h.stdin)
        elif line == b"The application template you have selected requires a setup extension.":
            # TODO acwrenn
            # Allow user to customize the setup extension
            write(NL_CHAR + NL_CHAR + NL_CHAR, h.stdin)
        elif line.find(b"? Enter name of application [name-spaced, lowercase, alphanumeric]") != -1:
            pass
        elif line.find(b"? Enter name of extension [name-spaced, lowercase, alphanumeric]") != -1:
            pass
        elif line.find(b"? Enter application_display_name:") == -1:
            pass
        elif line.find(b"? Enter version:") == -1:
            pass
        elif line.find(b"? Enter extension_display_name:") != -1:
            pass
        else:
            no_op_lines = set([
                b"The NVIDIA Software License Agreement and Product-Specific Terms for NVIDIA Omniverse govern the use of NVIDIA Omniverse for both individuals and Omniverse Enterprise Subscriptions. By downloading or using NVIDIA Omniverse, you agree to the agreement.",
                b"NVIDIA Software License Agreement link: https://www.nvidia.com/en-us/agreements/enterprise-software/nvidia-software-license-agreement/",
                b"Product-Specific Terms for NVIDIA Omniverse link: https://www.nvidia.com/en-us/agreements/enterprise-software/product-specific-terms-for-omniverse/",
                b"By downloading or using the software and materials provided, you agree to the terms of use:",
                b"[ctrl+c to Exit]",
                b"? Select with arrow keys what you want to create:",
                b"? Select with arrow keys your desired template:",

                # Application types to skip
                b"[omni_usd_viewer]: USD Viewer",
                b"[kit_base_editor]: Kit Base Editor",
                b"[omni_usd_composer]: USD Composer",
                b"[omni_usd_explorer]: USD Explorer",
                b'\xe2\x9d\xaf [basic_python_extension]: Basic Python Extension',
                b'[basic_cpp_extension]: Basic C++ Extension',
                b'[basic_python_ui_extension]: Python UI Extension',
                b'Setup Extensions',

                b"The application template you have selected requires a setup extension.",

                # Setup extension noise
                b"Setup Extension ->",
                b"Configuring extension template:",
            ])

            known_stubs = [
                b"Pip installing dependencies from",
                b"Caching not enabled",
                b"? Do you accept the EULA (End User License Agreement)?",


                b"? Select with arrow keys what you want to create:",
                b"? Select with arrow keys your desired template:",
                b"? Enter name of application .kit file [name-spaced, lowercase, alphanumeric]:",
                b"? Enter version:",
                b"? Enter application_display_name:",

                # Weird noise from app doing partial writes then re-writes
                b"service_setup_extension",
                b"or",
                b"_company",
            ]

            found = False
            for s in known_stubs:
                if s in no_op_lines:
                    found = True
                    break

                if line.find(s) != -1:
                    found = True
                    break
            if found:
                continue
            raise Exception(b"Line not understood: " + line)

    h.wait()
    os.chdir(old)
    return


def inject_kit_app(src_path: str, dst_path: str):
    shutil.copytree(src_path, dst_path, dirs_exist_ok=True)
    return


# supported mode flags:
# --release, --debug, -r, -d
def build_kit_app(path: str, mode="-r"):
    old = os.getcwd()
    os.chdir(path)

    h = subprocess.run(["./repo.sh", "build", mode], capture_output=True)
    os.chdir(old)


def launch_kit_app(path: str) -> subprocess.Popen:
    h = subprocess.Popen(["./repo.sh", "launch"], cwd=path)
    return h


def stop_kit_app(h: subprocess.Popen):
    h.send_signal(signal.SIGINT)
    try:
        h.wait(10)
        return
    except subprocess.TimeoutExpired:
        pass

    p = psutil.Process(h.pid)
    children = [child.pid for child in p.children(recursive=True)]
    for c in children:
        os.kill(c, signal.SIGTERM)
    h.kill()


def main():
    init_kit_app(extension=True, app_type="basic_cpp_extension",
                 app_name="omni.socket_extension")
    init_kit_app(extension=False, app_type="kit_service",
                 app_name="omni.network_test_service")


if __name__ == "__main__":
    main()
