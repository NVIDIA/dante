# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import subprocess

import carb
from ..webrtc_api import OmniverseAPI

app = OmniverseAPI()


@app.request
def shell_execute(shell_cmd: str) -> dict:
    allow_shell_exec = carb.settings.get_settings().get(
        "/exts/omni.dante/allow_shell_exec"
    )
    if not allow_shell_exec or allow_shell_exec == "":
        return {
            "error": "Shell exec over command channel not supported. Pass '--/exts/omni.dante/allow_shell_exec=yes' to enable"
        }

    carb.log_info(f"Running shell command: '{shell_cmd}'")

    try:
        result = subprocess.run(
            shell_cmd, shell=True, capture_output=True, text=True, timeout=30
        )

        out = {}
        if result.stdout:
            out["stdout"] = result.stdout
        if result.stderr:
            out["stderr"] = result.stderr
        if result.returncode != 0:
            out["returncode"] = result.returncode

        # Ensure we always return something meaningful
        if not out:
            out["message"] = "Command executed successfully (no output)"

        return out

    except subprocess.TimeoutExpired:
        return {"error": "Command timed out after 30 seconds"}
    except Exception as e:
        return {"error": f"Error executing command: {str(e)}"}
