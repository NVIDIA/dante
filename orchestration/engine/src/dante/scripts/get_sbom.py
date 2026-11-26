# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import subprocess
import json
import sys
import os
import pathlib
import csv

ROOT_DIR = "./sbom_info"

REPORT_CSVs = "./sbom_info/report_csvs"
REPORT_HEADERS = ["Package / Component Name", "Version", "License", "Link to Component's License",
                  "Method of Distribution", "Method of Inclusion", "Usage Method with NV proprietary code", "Comments",
                  "Location where component was downloaded from",	"Link to internal IT Controlled Repository"]
METHODS_OF_DISTRIBUTION = [
    "Internal Use Only - Tool or Compiler used to build or assemble project"
    "Internal Use Only - Other (Please provide more detail in comments)",
    "Internally Hosted - Provided as a Service externally"
    "Container - Part of Base Container listed in Row 1",
    "Container - Added to Base Container listed in Row 1",
    "Component downloaded by customer from non-Nvidia location",
    "Component included in project, not part of a container"
]
METHODS_OF_INCLUSION = [
    "Copied / Pasted into project",
    "Static Linking",
    "Dynamic Linking",
    "Standalone Application",
    "Pre installed inside of container",
]


def main():
    pathlib.Path(ROOT_DIR).mkdir(parents=True, exist_ok=True)
    pathlib.Path(REPORT_CSVs).mkdir(parents=True, exist_ok=True)

    dante()
    rv()
    wc()


def dante():
    # install go-licenses:
    # just install-go
    # go install github.com/google/go-licenses@latest
    dante_lics = subprocess.check_output(["go-licenses", "csv", "."])
    with open(os.path.join(ROOT_DIR, "dante_lics.csv"), "wb") as f:
        f.write(dante_lics)

    dante_versions = subprocess.check_output(["go", "mod", "edit", "-json"])
    with open(os.path.join(ROOT_DIR, "dante_libs.json"), "wb") as f:
        f.write(dante_versions)

    dvs = json.loads(dante_versions.decode("ascii"))
    this = dvs["Module"]["Path"]
    dvs = {dv["Path"]: dv["Version"] for dv in dvs["Require"]}

    with open(os.path.join(REPORT_CSVs, "dante.csv"), "w+") as f:
        w = csv.writer(f)
        w.writerow(REPORT_HEADERS)
        for line in dante_lics.decode("ascii").strip().split("\n"):
            if this in line:
                continue
            parts = line.split(",")
            ver = "Unknown"
            for k, v in dvs.items():
                if parts[0].startswith(k):
                    ver = v
                    break
            if len(parts) < 3:
                continue
            w.writerow([parts[0], ver, parts[2], parts[1],
                       METHODS_OF_DISTRIBUTION[4], METHODS_OF_INCLUSION[1], "", "", ""])


def rv():
    # install npx:
    # just install-nvm
    # nvm install 22
    out = subprocess.check_output(
        ["npm", "sbom", ".", "--sbom-format", "spdx"], cwd="../report-visualizer")
    with open(os.path.join(ROOT_DIR, "report_visualizer.json"), "wb") as f:
        f.write(out)
    _extract_spdx_json(out.decode("utf-8"), "rv.csv")


def wc():
    # install npx:
    # just install-nvm
    # nvm install 22
    out = subprocess.check_output(
        ["npm", "sbom", "../web_client/web", "--sbom-format", "spdx"], cwd="../web-client/web")
    with open(os.path.join(ROOT_DIR, "web_client.json"), "wb") as f:
        f.write(out)
    _extract_spdx_json(out.decode("utf-8"), "wvc.csv")


def _extract_spdx_json(raw: str, fname: str, distribution=METHODS_OF_DISTRIBUTION[4], inclusion=METHODS_OF_INCLUSION[1]):
    content = json.loads(raw)
    with open(os.path.join(REPORT_CSVs, fname), "w+") as f:
        w = csv.writer(f)
        w.writerow(REPORT_HEADERS)
        for package in content["packages"]:
            lc = "Unknown"
            if "licenseConcluded" in package:
                lc = package["licenseConcluded"]
            elif "licenseDeclared" in package:
                lc = package["licenseDeclared"]
            print(package)
            w.writerow([package["name"], package.get("versionInfo", "Unknown"), lc, package["downloadLocation"],
                        distribution, inclusion, "", package["downloadLocation"], ""])


main()
