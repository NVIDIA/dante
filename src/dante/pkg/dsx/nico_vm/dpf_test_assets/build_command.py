#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Local build boundary fixture; never invokes a VM, container, or compiler."""
import json
import os
from pathlib import Path
import re
import sys
import yaml

tool = Path(sys.argv[0]).name
args = sys.argv[1:]
with Path(os.environ["DPF_TEST_BUILD_LOG"]).open("a") as log:
    log.write(json.dumps([tool,args])+"\n")

if tool == "go":
    assert args[0] == "build", args
    output = Path(args[args.index("-o")+1])
    output.parent.mkdir(parents=True,exist_ok=True)
    output.write_text(os.environ.get("GOARCH","amd64"))
    output.chmod(0o755)
elif tool == "vm":
    assert args[:1] == ["--state-dir"], args
    args=args[2:]
    if args[:2] == ["image","build"]:
        directory = Path(args[-1])
        architecture = "arm64" if directory.name in ["dpu","dpu-target"] else "amd64"
        if "library/bmc-" in args[args.index("-t")+1]:
            helper = directory / "dante-vm-bmc-virsh"
            assert helper.read_text() == architecture, "BMC build must hash the current compiled helper"
            assert 'source      = "dante-vm-bmc-virsh"' in (directory / "Image.pkr.hcl").read_text()
        for hcl in directory.glob("*.pkr.hcl"):
            for name,body in re.findall(r'variable\s+"([^"]+)"\s*\{([^}]+)\}',hcl.read_text()):
                if name.startswith("nico_local_") and "default" not in body:
                    key="PKR_VAR_"+name
                    assert key in os.environ, f"missing build input {name} for {directory.name}"
                    binary=Path(os.environ[key])
                    assert binary.read_text() == architecture, f"wrong architecture for {name} in {directory.name}"
    elif args[:2] == ["image","export"]:
        Path(args[args.index("--output")+1]).write_text("fixture image archive")
    else:
        assert args[:2] == ["stack","build"], args
elif tool == "docker":
    if args[0] == "create":
        print("fixture-container")
    elif args[0] == "cp":
        Path(args[2]).write_text("fixture boot artifact")
    else:
        assert args[0] == "rm", args
elif tool == "helm":
    if args[0] == "lint":
        assert Path(args[1],"Chart.yaml").is_file()
    elif args[0] == "package":
        chart=yaml.safe_load(Path(args[1],"Chart.yaml").read_text())
        Path(args[args.index("--destination")+1],f'{chart["name"]}-{chart["version"]}.tgz').touch()
    else:
        assert args[0] == "push" and Path(args[1]).is_file() and args[2:] == ["oci://192.0.2.1:5000/team/nico","--plain-http"], args
elif tool == "skopeo":
    assert args[:3] == ["copy", "--dest-tls-verify=false", "--authfile"], args
    assert json.loads(Path(args[3]).read_text()) == {"auths": {}}
    receipt = Path(os.environ["DANTE_DPF_RUNTIME"], "bmc-built.ref")
    image = receipt.read_text().strip()
    assert args[4:] == ["docker-daemon:" + image, "docker://" + image], args
else:
    raise AssertionError("unexpected build command: "+tool)
