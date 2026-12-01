# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Resolve the Incus project before running a Mirage router or chassis operation."""
import csv
import fcntl
import json
import os
import subprocess
import sys


def select_project(fleet, prepare):
    target = "dsx-os-sim"
    env = {k: v for k, v in os.environ.items() if k != "INCUS_PROJECT"}

    def cli(*args):
        return subprocess.check_output(["incus", *args], env=env, text=True).strip()

    with open("/run/lock/dsx-mirage-incus.lock", "a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        rows = cli("list", "--all-projects", "-c", "e,user.dsx.fleet,user.dsx.router-fleet", "--format=csv")
        owners = {p for p, node, tor in csv.reader(rows.splitlines()) if fleet in (node, tor)}
        if owners - {"default", target} or len(owners) > 1:
            raise ValueError("fleet spans unexpected Incus projects: " + str(sorted(owners)))
        projects = {p["name"]: p for p in json.loads(cli("project", "list", "--format=json"))}
        # Existing workspaces can still reconcile and destroy legacy fleets.
        if owners == {"default"} or (target not in projects and not prepare):
            return "default"
        shared = {"features." + k: "false" for k in ("images", "networks", "profiles", "storage.volumes")}
        settings = {**shared, "user.dsx.owner": "mirage"}
        if target not in projects:
            cli("project", "create", target, *(arg for k, v in settings.items() for arg in ("-c", k+"="+v)))
        elif any(projects[target]["config"].get(k) != v for k, v in settings.items()):
            raise ValueError("unexpected ownership or settings for Incus project " + target)
        if prepare and (target not in projects or projects[target]["description"] != "dsx os sim"):
            cli("project", "set", target, "--property", "description=dsx os sim")
        return target
