# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Render the opt-in source stack without changing the legacy DPF contracts."""
from copy import deepcopy
from pathlib import Path
import tempfile

from generate_workspace import WORKFLOW_FILES, generate_workspace, resolve_git_sha


def merge(base, overlay):
    for key, value in overlay.items():
        if isinstance(value, dict) and value and isinstance(base.get(key), dict):
            merge(base[key], value)
        else:
            base[key] = deepcopy(value)


def generate(args):
    try:
        import yaml
    except ImportError as error:
        raise RuntimeError('--source-stack requires PyYAML in the generator Python environment') from error
    sha = resolve_git_sha(args.repository, args.revision, args.git_sha)
    if len(sha) != 40 or args.repository.startswith('REPLACE_WITH_'):
        raise ValueError('--source-stack requires a concrete NICo repository and immutable revision')
    output = args.output.expanduser().resolve()
    names = (*WORKFLOW_FILES, 'README.md', 'equipment.yaml')
    if not args.force and any((output / name).exists() for name in names):
        raise FileExistsError('refusing to overwrite existing source-stack workspace')
    source_root = f'/home/{args.remote_user}/nico/{args.workspace_name}'
    tokens = {
        'SOURCE_ROOT': source_root, 'TARGET_HOST': args.target_host,
        'NICO_REVISION': sha, 'STRATUM_REPOSITORY': args.source_stack_stratum_repository,
        'STRATUM_REVISION': args.source_stack_stratum_revision.lower(),
        'RMS_REPOSITORY': args.source_stack_rms_repository,
        'RMS_REVISION': args.source_stack_rms_revision.lower(),
        'BAZEL_PATH': args.source_stack_bazel_path,
    }
    def render(value):
        if isinstance(value, dict): return {k: render(v) for k, v in value.items()}
        if isinstance(value, list): return [render(v) for v in value]
        if value == 'HOST_MEMORY_MIB': return args.source_stack_host_memory_mib
        if isinstance(value, str):
            for old, new in tokens.items(): value = value.replace(old, new)
        return value
    overlay = render(yaml.safe_load((args.dante_repo / 'docs/examples/dsx/nico-source-stack/overlay.yaml').read_text()))
    # Generate and validate the unchanged base in isolation; write only after all
    # profile rendering and input validation have succeeded.
    with tempfile.TemporaryDirectory() as temporary:
        temp = Path(temporary)
        generate_workspace(repo_root=args.dante_repo, output=temp, workspace_name=args.workspace_name,
            visualizer_port=args.visualizer_port, openapi_port=args.openapi_port,
            kubernetes_proxy_port=args.kubernetes_proxy_port, force=False,
            target_host=args.target_host, remote_user=args.remote_user, repository=args.repository,
            revision=sha, git_sha=sha, ssh_key_path=args.ssh_key_path, dpf=True, dpf_host_arch='arm64',
            minimum_disk_gb=args.minimum_disk_gb)
        base = yaml.safe_load((temp / WORKFLOW_FILES[2]).read_text())
        def paths(v):
            if isinstance(v, dict): return {k: paths(x) for k,x in v.items()}
            if isinstance(v, list): return [paths(x) for x in v]
            if isinstance(v, str):
                return v.replace(f'/home/{args.remote_user}/nico/infra-controller-fork', source_root+'/infra-controller').replace(f'/home/{args.remote_user}/nico/vm', source_root+'/vm')
            return v
        base = paths(base)
        base['tasks'].pop('deploy-dpf')
        # The base combined workflow defers analysis to destroy. Restore the
        # deploy-only analysis settings for this profile's final deploy phase.
        deploy_base = yaml.safe_load((temp / WORKFLOW_FILES[0]).read_text())
        base['tasks']['deploy-nico']['analyze-nico-run'] = deploy_base['tasks']['deploy-nico']['analyze-nico-run']
        merge(base, overlay)
        base['tasks']['deploy-nico']['analyze-nico-run']['title'] = 'NICo + RMS + StratumSIM + vmctl + DPF source stack'
        deploy = base['workflows']['deploy-nico-microk8s']
        destroy = base['workflows']['destroy-nico-microk8s']
        rendered = {}
        for filename, workflows, prefix in [
            (WORKFLOW_FILES[0], {'deploy-nico-microk8s': deploy}, 'deploy'),
            (WORKFLOW_FILES[1], {'destroy-nico-microk8s': destroy}, 'destroy'),
            (WORKFLOW_FILES[2], {'deploy-and-destroy-nico-microk8s': deploy+destroy}, 'both'),
        ]:
            doc = deepcopy(base)
            doc['workflows'] = workflows
            doc['tasks'] = {k:v for k,v in doc['tasks'].items() if prefix == 'both' or (k.startswith('destroy-') == (prefix == 'destroy'))}
            rendered[filename] = '# Generated source-stack profile; review before execution.\n' + yaml.safe_dump(doc, sort_keys=False)
        # Keep bootstrap, SSH key handling, Docker publication and resume guidance.
        readme = (temp/'README.md').read_text()
        notes = (args.dante_repo/'docs/examples/dsx/NICO_SOURCE_STACK_WORKSPACE.md').read_text()
        notes = notes.replace('(NICO_SPARK_LOCAL.md)', '(' + str(args.dante_repo.resolve()/'docs/examples/dsx/NICO_SPARK_LOCAL.md') + ')')
        bootstrap = readme.split('## Prepare a new Ubuntu 22.04 or 24.04 target host\n', 1)[1].split('## Run DANTE on Spark itself\n', 1)[0]
        bootstrap = bootstrap.replace('DPF uses an existing single-node MicroK8s cluster. The generated workflow\nsets `install_if_missing: false`; prepare the cluster before deployment.', 'This source-stack workflow installs MicroK8s with `install_if_missing: true`.')
        run_guidance = readme.split('## Run the workflows\n', 1)[1].split('### Standalone DPF deployment\n', 1)[0]
        run_guidance = run_guidance.replace('and each workflow here contains only `deploy-nico` or\n`destroy-nico`, so resume reruns that task from its first stage.', 'and resume reruns the recorded task. Use `deploy-nico#2` to identify the\nsecond NICo invocation; each NICo invocation restarts from its first enabled stage.')
        readme = notes + '\n\n## Prepare a new Ubuntu 22.04 or 24.04 target host\n' + bootstrap + '\n## Run the workflows\n' + run_guidance
        dataset = args.source_stack_dataset.read_bytes()
    output.mkdir(parents=True, exist_ok=True)
    (output/'reports').mkdir(exist_ok=True)
    for name, content in rendered.items(): (output/name).write_text(content)
    (output/'README.md').write_text(readme)
    (output/'equipment.yaml').write_bytes(dataset)
    env = output/'.env'
    if not env.exists():
        env.write_text('SSH_USER=\nSSH_PASSWORD=\n')
        env.chmod(0o600)
