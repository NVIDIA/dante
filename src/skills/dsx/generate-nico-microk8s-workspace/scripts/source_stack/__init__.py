# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Opt-in source-built NICo, RMS, StratumSIM and modeled DPF profile."""
from pathlib import Path
import re


def register_arguments(parser):
    parser.add_argument('--source-stack', action='store_true', help='Build and deploy NICo, RMS, StratumSIM, vmctl and modeled DPF on one ARM64 SSH target; excludes Exchange, Launch Layer and VMaaS')
    parser.add_argument('--source-stack-stratum-revision', help='Full immutable Stratum commit')
    parser.add_argument('--source-stack-rms-revision', help='Full immutable RMS commit')
    parser.add_argument('--source-stack-dataset', type=Path, help='Existing equipment dataset to copy into the workspace')
    parser.add_argument('--source-stack-stratum-repository', default='ssh://git@gitlab-master.nvidia.com:12051/dcgm/stratum/stratum.git')
    parser.add_argument('--source-stack-rms-repository', default='https://github.com/dsx-ai-factory/nv-rms.git')
    parser.add_argument('--source-stack-bazel-path', default='bazel', help='Bazel executable on the SSH target')
    parser.add_argument('--source-stack-host-memory-mib', type=int, default=8192, help='Memory per modeled host; DPU memory is unchanged')


def validate_arguments(parser, args, ports):
    if not args.source_stack:
        return
    if args.full_stack or args.stratumsim_only or args.no_vm_lifecycle or args.dpf_host_arch == 'amd64' or args.machines != 3 or args.bfb_kernel_version:
        parser.error('--source-stack requires the ARM64 three-host DPF lifecycle and cannot combine with other profiles')
    for field in ('source_stack_stratum_revision', 'source_stack_rms_revision'):
        if not re.fullmatch(r'[0-9a-fA-F]{40}', getattr(args, field) or ''):
            parser.error('--' + field.replace('_', '-') + ' requires a full commit SHA')
    if not args.source_stack_dataset or not args.source_stack_dataset.is_file():
        parser.error('--source-stack-dataset must name an existing equipment dataset')
    if args.source_stack_host_memory_mib < 4096:
        parser.error('--source-stack-host-memory-mib must be at least 4096')


def generate_if_selected(args):
    if not args.source_stack:
        return False
    from .workspace import generate
    generate(args)
    return True
