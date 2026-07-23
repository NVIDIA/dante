# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import os
import threading
import time
from typing import Optional
import carb

from ..webrtc_api import OmniverseAPI

class LogSmuggler:
    """Tail the Kit log file and forward new lines to the web client."""

    def __init__(self):
        self._log_path: Optional[str] = None
        self._thread: Optional[threading.Thread] = None
        self._stop_event = threading.Event()
        self._position = 0
        self._enabled = False

    def startup(self):
        if self._enabled:
            carb.log_warning("Log smuggler already enabled")
            return
        
        settings = carb.settings.get_settings()
        if not settings.get("/exts/omni.dante/enable_log_smuggling"):
            return

        log_setting = settings.get("/log/file")
        if not log_setting:
            carb.log_warn("Log smuggler enabled but '/log/file' setting is unset")
            return

        tokens = carb.tokens.get_tokens_interface()
        resolved_path = tokens.resolve(log_setting) if tokens else log_setting
        if not resolved_path:
            carb.log_warn("Log smuggler failed to resolve log file path")
            return

        self._log_path = os.path.abspath(resolved_path)
        self._stop_event.clear()
        self._position = 0
        self._enabled = True

        self._thread = threading.Thread(
            target=self._tail_loop, name="LogSmuggler", daemon=True
        )
        self._thread.start()
        carb.log_info(f"Log smuggler tailing '{self._log_path}'")

    def shutdown(self):
        if not self._enabled:
            return

        self._stop_event.set()
        if self._thread and self._thread.is_alive():
            self._thread.join(timeout=2.0)
        self._thread = None
        self._enabled = False
        carb.log_info("Log smuggler stopped")

    def _tail_loop(self):
        while not self._stop_event.is_set():
            if not self._log_path or not os.path.exists(self._log_path):
                time.sleep(1.0)
                continue

            try:
                with open(
                    self._log_path, "r", encoding="utf-8", errors="replace"
                ) as stream:
                    stream.seek(self._position)

                    while not self._stop_event.is_set():
                        line = stream.readline()
                        if line:
                            self._position = stream.tell()
                            self._send_line(line.rstrip("\r\n"))
                        else:
                            current_size = self._safe_file_size()
                            if current_size is not None and current_size < self._position:
                                self._position = current_size
                            time.sleep(0.2)
            except Exception as exc:
                carb.log_warn(f"Log smuggler error reading log file: {exc}")
                time.sleep(1.0)

    def _safe_file_size(self):
        try:
            return os.path.getsize(self._log_path)
        except OSError:
            return None

    def _send_line(self, line: str):
        if not line:
            return
        try:
            OmniverseAPI.sendToWebClient("kit_log_line", {"line": line})
        except Exception as exc:
            carb.log_warn(f"Log smuggler failed to send log line: {exc}")



app = OmniverseAPI()
_smuggler = LogSmuggler()


@app.request
def begin_log_smuggling():
    settings = carb.settings.get_settings()
    if not settings.get("/exts/omni.dante/enable_log_smuggling"):
        return {"error": "log smuggling is disabled"}

    _smuggler.startup()
    return {"status": "started"}


@app.request
def end_log_smuggling():
    _smuggler.shutdown()
    return {"status": "stopped"}
