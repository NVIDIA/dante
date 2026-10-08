#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Select the Packer accelerator without requiring a guest or host vsock."""
import argparse
import fcntl
import os
import sys


def probe_kvm(path="/dev/kvm"):
    descriptor = os.open(path, os.O_RDWR | os.O_CLOEXEC)
    try:
        if fcntl.ioctl(descriptor, 0xAE00, 0) != 12:  # KVM_GET_API_VERSION
            raise OSError("unsupported KVM API version")
        guest = fcntl.ioctl(descriptor, 0xAE01, 0)  # KVM_CREATE_VM
        os.close(guest)
    finally:
        os.close(descriptor)


def resolve(policy):
    if policy not in ("auto", "kvm", "tcg"):
        raise ValueError("accelerator must be auto, kvm, or tcg")
    if policy == "tcg":
        return "tcg"
    try:
        probe_kvm()
    except OSError as error:
        if policy == "kvm":
            raise ValueError("KVM image build requested but KVM is unavailable: " + str(error)) from error
        return "tcg"
    return "kvm"


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("accelerator", choices=("auto", "kvm", "tcg"))
    args = parser.parse_args()
    try:
        print(resolve(args.accelerator))
    except ValueError as error:
        print(error, file=sys.stderr)
        sys.exit(1)
