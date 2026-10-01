# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Optional StratumSIM workspace family. No legacy graph is transformed."""


def register_arguments(parser):
    parser.add_argument("--stratumsim-only", action="store_true", help="Generate the separate StratumSIM-only deploy and destroy workflows")
    parser.add_argument("--stratumsim-image", help="Versioned StratumSIM application image; requires --stratumsim-only")
    parser.add_argument("--stratumsim-source-repository", help="Stratum Git URL for a missing image's source build")
    parser.add_argument("--stratumsim-source-revision", help="Full Stratum commit matching a custom --stratumsim-image tag")
    parser.add_argument("--stratumsim-dataset-file", help="Workspace-relative equipment YAML supplied by the operator; requires --stratumsim-only")
    parser.add_argument("--stratumsim-dataset-racks", nargs="+", help="Rack labels, or quoted '*' for all racks; requires a StratumSIM dataset file")
    parser.add_argument("--stratumsim-dataset-performance-profile", choices=("standard", "stress"), help="Dataset-only throughput profile; stress is an experimental dedicated-lab load test")
    parser.add_argument("--stratumsim-proxy-port", type=int, default=18089, help="StratumSIM-only managed proxy port")


def validate_arguments(parser, args, ports):
    if args.stratumsim_dataset_performance_profile and not (args.stratumsim_only and args.stratumsim_dataset_file):
        parser.error("--stratumsim-dataset-performance-profile requires --stratumsim-only and --stratumsim-dataset-file")
    if args.stratumsim_image and not args.stratumsim_only:
        parser.error("--stratumsim-image requires --stratumsim-only")
    if (args.stratumsim_source_repository or args.stratumsim_source_revision) and not args.stratumsim_only:
        parser.error("Stratum source overrides require --stratumsim-only")
    if args.stratumsim_dataset_file and not args.stratumsim_only:
        parser.error("--stratumsim-dataset-file requires --stratumsim-only")
    if args.stratumsim_dataset_racks and not (args.stratumsim_only and args.stratumsim_dataset_file):
        parser.error("--stratumsim-dataset-racks requires --stratumsim-only and --stratumsim-dataset-file")
    if args.stratumsim_only:
        if args.dpf or args.dpf_host_arch:
            parser.error("StratumSIM-only workflows do not support DPF; omit --dpf and --dpf-host-arch")
        if not 1 <= args.stratumsim_proxy_port <= 65535:
            parser.error("--stratumsim-proxy-port must be between 1 and 65535")
        if args.stratumsim_proxy_port in ports:
            parser.error("--stratumsim-proxy-port must differ from the other listener ports")


def generate_if_selected(args):
    if not args.stratumsim_only:
        return False
    from .workspace import generate_stratumsim_workspace
    generate_stratumsim_workspace(args)
    return True
