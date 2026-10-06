#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Select configured runtime mirrors before applying owned manifests or Helm charts."""
import copy
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
import yaml

DPF_DEFAULTS = {
    ('nvipam', 'controller'): 'ghcr.io/mellanox/nvidia-k8s-ipam:v0.4.0@sha256:4b984dd345754e28ff964a209d76bff71ed31bb392b25aa5ddccf3925ac4e2ce',
    ('monitoring', 'kubeStateMetrics', 'daemon'): 'registry.k8s.io/kube-state-metrics/kube-state-metrics:v2.18.0@sha256:1545919b72e3ae035454fc054131e8d0f14b42ef6fc5b2ad5c751cafa6b2130e',
    ('kamajiClusterManager', 'controller'): 'nvcr.io/nvidia/doca/dpf-system:v26.4.0',
}
for component, workload in (
    ('provisioningController', 'controller'), ('dpuServiceController', 'controller'),
    ('serviceSetController', 'controller'), ('sfcController', 'controller'),
    ('staticClusterManager', 'controller'), ('dpuDetector', 'daemon'),
    ('nodeSRIOVDevicePluginController', 'controller'),
):
    DPF_DEFAULTS[(component, workload)] = 'nvcr.io/nvidia/doca/dpf-system:v26.4.0'
DPF_SERVICE_ACCOUNT = 'dante-dpf-control-plane'
OWNER_LABEL = 'runtime-images.dante.nvidia.com/managed'


def canonical(image):
    if not isinstance(image, str) or not image:
        return image
    first = image.split('/', 1)[0]
    if '/' not in image or ('.' not in first and ':' not in first and first != 'localhost'):
        image = 'docker.io/' + image
    if image.startswith('docker.io/') and '/' not in image[len('docker.io/'):]:
        image = 'docker.io/library/' + image[len('docker.io/'):]
    if '@' not in image and ':' not in image.rsplit('/', 1)[-1]:
        image += ':latest'
    return image


def config():
    return json.loads(os.environ['DANTE_RUNTIME_IMAGE_CONFIG'])


def mapping(cfg):
    result = {}
    for source, target in cfg['images'].items():
        key = canonical(source)
        if key in result and result[key] != target:
            raise ValueError('conflicting runtime image aliases: ' + key)
        result[key] = target
    return result


def secret(spec, cfg):
    secrets = spec.setdefault('imagePullSecrets', [])
    if not isinstance(secrets, list):
        raise ValueError('imagePullSecrets must be a list')
    if {'name': cfg['pull_secret_name']} not in secrets:
        secrets.append({'name': cfg['pull_secret_name']})
    selector = spec.setdefault('nodeSelector', {})
    existing = selector.get('kubernetes.io/arch', cfg['architecture'])
    if existing != cfg['architecture']:
        raise ValueError('runtime image architecture conflicts with Pod nodeSelector')
    selector['kubernetes.io/arch'] = cfg['architecture']


def transform(value, cfg):
    replacements = mapping(cfg)
    destinations = set(replacements.values())

    def visit(node):
        if isinstance(node, list):
            for item in node:
                visit(item)
        elif isinstance(node, dict):
            image = node.get('image')
            if isinstance(image, str):
                node['image'] = replacements.get(canonical(image), image)
            # ConfigMap data can contain the local-path provisioner's helper Pod.
            if node.get('kind') == 'ConfigMap' and isinstance(node.get('data'), dict):
                for key, text in list(node['data'].items()):
                    if key == 'helperPod.yaml' and isinstance(text, str):
                        helper = yaml.safe_load(text)
                        visit(helper)
                        node['data'][key] = yaml.safe_dump(helper, sort_keys=False)
            for child in node.values():
                if isinstance(child, (dict, list)):
                    visit(child)
            containers = [container for key in ('containers', 'initContainers', 'ephemeralContainers')
                          if isinstance(node.get(key), list) for container in node[key]]
            if containers and any(isinstance(c, dict) and c.get('image') in destinations for c in containers):
                secret(node, cfg)
            if node.get('kind') == 'DPFOperatorConfig' and node.get('apiVersion') == 'operator.dpu.nvidia.com/v1alpha1':
                spec = node.setdefault('spec', {})
                selected = False
                for path, source in DPF_DEFAULTS.items():
                    # Legacy component-level image and the newer workload image
                    # are mutually exclusive in the selected DPF CRD.
                    component = spec
                    for part in path[:-1]:
                        component = component.get(part, {})
                    if 'image' in component:
                        legacy = component['image']
                        component['image'] = replacements.get(canonical(legacy), legacy)
                        selected |= component['image'] in destinations
                        continue
                    current = spec
                    for part in path:
                        current = current.get(part, {})
                    original = current.get('image', source)
                    destination = replacements.get(canonical(original), original)
                    if destination in destinations:
                        current = spec
                        for part in path:
                            current = current.setdefault(part, {})
                        current['image'] = destination
                        selected = True
                if selected:
                    secrets = spec.setdefault('imagePullSecrets', [])
                    if not isinstance(secrets, list) or any(not isinstance(item, str) for item in secrets):
                        raise ValueError('DPFOperatorConfig imagePullSecrets must contain names')
                    if cfg['pull_secret_name'] not in secrets:
                        secrets.append(cfg['pull_secret_name'])
    result = copy.deepcopy(value)
    visit(result)
    return result


def render(data, cfg):
    documents = []
    for value in yaml.safe_load_all(data):
        if value is None:
            continue
        document = transform(value, cfg)
        if document.get('kind') == 'DPFOperatorConfig' and document.get('spec', {}).get('kamajiClusterManager', {}).get('controller', {}).get('image') in cfg['images'].values():
            namespace = document.get('metadata', {}).get('namespace')
            if not namespace:
                raise ValueError('DPFOperatorConfig requires an explicit namespace for pull credentials')
            documents.append({'apiVersion': 'v1', 'kind': 'ServiceAccount',
                'metadata': {'name': DPF_SERVICE_ACCOUNT, 'namespace': namespace, 'labels': {OWNER_LABEL: 'true'}},
                'imagePullSecrets': [{'name': cfg['pull_secret_name']}]})
        documents.append(document)
    return yaml.safe_dump_all(documents, sort_keys=False)


def preserve_service_accounts(documents, real):
    for desired in documents:
        metadata = desired.get('metadata', {})
        if desired.get('kind') != 'ServiceAccount' or metadata.get('labels', {}).get(OWNER_LABEL) != 'true':
            continue
        found = checked([real, '-n', metadata['namespace'], 'get', 'serviceaccount', metadata['name'], '--ignore-not-found', '-o', 'json'], capture_output=True, text=True).stdout
        if not found.strip():
            continue
        existing = json.loads(found)
        if existing.get('metadata', {}).get('labels', {}).get(OWNER_LABEL) != 'true':
            raise ValueError('refusing to replace an unmanaged DPF control-plane ServiceAccount')
        for entry in existing.get('imagePullSecrets', []):
            if entry not in desired['imagePullSecrets']:
                desired['imagePullSecrets'].append(entry)


def checked(command, **kwargs):
    return subprocess.run(command, check=True, **kwargs)


def prerequisites(cfg, namespace):
    kubectl = os.environ['DANTE_RUNTIME_REAL_KUBECTL']
    nodes = json.loads(checked([kubectl, 'get', 'nodes', '-o', 'json'], capture_output=True, text=True).stdout)
    architectures = {n.get('status', {}).get('nodeInfo', {}).get('architecture') for n in nodes.get('items', [])}
    if cfg['architecture'] not in architectures:
        raise ValueError('no target Kubernetes node matches runtime_images.architecture')
    checked([kubectl, '-n', namespace, 'get', 'secret', cfg['pull_secret_name'], '-o', 'name'], stdout=subprocess.DEVNULL)


VALUE_FLAGS = set('''--namespace -n --kubeconfig --kube-context --kube-apiserver --kube-token --kube-ca-file --kube-tls-server-name --kube-as-user --kube-as-group --registry-config --repository-cache --repository-config --version --values -f --set --set-string --set-file --set-json --set-literal --timeout --description --history-max --post-renderer --post-renderer-args --repo --username --password --ca-file --cert-file --key-file --keyring --output -o --labels -l --name-template --kube-version --api-versions --show-only -s'''.split())


def operands(args, start):
    result, i = [], start
    while i < len(args):
        if args[i] in VALUE_FLAGS:
            i += 2
        elif args[i].startswith('-'):
            i += 1
        else:
            result.append(i)
            i += 1
    return result


def option(args, *names, default=None):
    value = default
    for i, arg in enumerate(args):
        if arg in names and i + 1 < len(args):
            value = args[i + 1]
        for name in names:
            if arg.startswith(name + '='):
                value = arg.split('=', 1)[1]
    return value


def hook_mapping(cfg):
    result = {}
    for source, target in mapping(cfg).items():
        aliases = {source}
        if source.startswith('docker.io/'):
            aliases.add(source[len('docker.io/'):])
        if source.startswith('docker.io/library/'):
            aliases.add(source[len('docker.io/library/'):])
        for alias in list(aliases):
            if alias.endswith(':latest'):
                aliases.add(alias[:-7])
        for alias in aliases:
            result[alias] = target
    return result


def adapt_hooks(chart, cfg):
    """Helm post-renderers exclude hooks, so adapt their private template copy."""
    image_map = hook_mapping(cfg)
    pairs = ' '.join(json.dumps(k) + ' ' + json.dumps(v) for k, v in sorted(image_map.items()))
    helper = '{{- define "dante.runtimeImage.v1" -}}{{- $image := trimAll "\\\"" . -}}{{- $images := dict ' + pairs + ' -}}{{- if hasKey $images $image -}}{{- get $images $image | quote -}}{{- else -}}{{- $image | quote -}}{{- end -}}{{- end -}}\n'
    for template in chart.rglob('*'):
        if 'templates' not in template.parts or not template.is_file() or template.suffix not in ('.yaml', '.yml', '.tpl'):
            continue
        text = template.read_text()
        if 'helm.sh/hook' not in text:
            continue
        def image_line(match):
            expression = match.group(2).strip()
            if not expression or expression.startswith(('|', '>')):
                raise ValueError('unsupported hook image field: ' + str(template))
            if expression.count('{{') != expression.count('}}'):
                raise ValueError('multiline hook image expression is unsupported: ' + str(template))
            if expression[0:1] in ('"', "'") and expression[-1:] == expression[0]:
                expression = expression[1:-1]
            # Evaluate expressions in their original lexical scope: tpl loses
            # range variables and can bind $ to a nested value instead of root.
            parts = re.split(r'(\{\{.*?\}\})', expression)
            statements = ['{{ $danteRuntimeImage := "" }}']
            for part in parts:
                if not part:
                    continue
                if part.startswith('{{'):
                    command = part[2:-2].strip().strip('-').strip()
                    if re.match(r'^(define|block|template)\b', command):
                        raise ValueError('hook image control flow requires explicit adaptation: ' + str(template))
                    if re.match(r'^(if|else|end|range|with)\b', command):
                        statements.append('{{ ' + command + ' }}')
                        continue
                    argument = '(' + command + ')'
                else:
                    argument = json.dumps(part)
                statements.append('{{ $danteRuntimeImage = printf "%s%v" $danteRuntimeImage ' + argument + ' }}')
            statements.append('{{ include "dante.runtimeImage.v1" $danteRuntimeImage }}')
            return match.group(1) + ''.join(statements)
        text = re.sub(r'^(\s*image:\s*)([^\n]+)$', image_line, text, flags=re.M)
        documents = text.split('\n---')
        for index, doc in enumerate(documents):
            # Known hook templates use a single Job PodSpec per YAML document.
            # Refuse ambiguous layouts instead of silently emitting bad YAML.
            pod_specs = list(re.finditer(r'^( +)containers:\s*$', doc, re.M))
            if len(pod_specs) > 1:
                raise ValueError('multiple hook Pod specs in one document: ' + str(template))
            if pod_specs:
                match = pod_specs[0]
                indent = match.group(1)
                fields = ''
                if re.search(r'^' + indent + r'imagePullSecrets:', doc, re.M):
                    # NFD's hook obtains its list through a chart helper, which
                    # also implements the chart's global-values fallback. Keep
                    # that evaluation in its original scope and merge its result.
                    included = re.search(r'^' + indent + r'imagePullSecrets:[ \t]*\{\{-?[ \t]*(include[ \t]+"[^"\n]+"[ \t]+(?:\.|\$))[ \t]*-?\}\}[ \t]*$', doc, re.M)
                    if included:
                        merged = indent + 'imagePullSecrets: {{ include "dante.runtimePullSecrets.v1" (' + included.group(1) + ') }}'
                        doc = doc[:included.start()] + merged + doc[included.end():]
                    else:
                        references = set(re.findall(r'\$?\.Values(?:\.[A-Za-z0-9_-]+)*\.imagePullSecrets', doc))
                        if not references:
                            raise ValueError('literal hook imagePullSecrets requires explicit adaptation: ' + str(template))
                        for reference in sorted(references, key=len, reverse=True):
                            merged = '(concat (' + reference + ' | default (list)) (list (dict "name" ' + json.dumps(cfg['pull_secret_name']) + ')))'
                            doc = doc.replace(reference, merged)
                    match = list(re.finditer(r'^( +)containers:\s*$', doc, re.M))[0]
                else:
                    fields += indent + 'imagePullSecrets:\n' + indent + '  - name: ' + json.dumps(cfg['pull_secret_name']) + '\n'
                if not re.search(r'^' + indent + r'nodeSelector:', doc, re.M):
                    fields += indent + 'nodeSelector:\n' + indent + '  kubernetes.io/arch: ' + cfg['architecture'] + '\n'
                else:
                    references = set(re.findall(r'\$?\.Values(?:\.[A-Za-z0-9_-]+)*\.nodeSelector', doc))
                    if not references:
                        raise ValueError('literal hook nodeSelector requires explicit adaptation: ' + str(template))
                    for reference in sorted(references, key=len, reverse=True):
                        checked_selector = '(include "dante.runtimeNodeSelector.v1" (' + reference + ' | default (dict)) | fromYaml)'
                        doc = doc.replace(reference, checked_selector)
                    match = list(re.finditer(r'^( +)containers:\s*$', doc, re.M))[0]
                documents[index] = doc[:match.start()] + fields + doc[match.start():]
        template.write_text('\n---'.join(documents))
        helpers = template.parent / '_dante-runtime-images.tpl'
        selector_helper = '{{- define "dante.runtimeNodeSelector.v1" -}}{{- $selector := deepCopy . -}}{{- if and (hasKey $selector "kubernetes.io/arch") (ne (get $selector "kubernetes.io/arch") ' + json.dumps(cfg['architecture']) + ') -}}{{- fail "runtime image architecture conflicts with hook nodeSelector" -}}{{- end -}}{{- $_ := set $selector "kubernetes.io/arch" ' + json.dumps(cfg['architecture']) + ' -}}{{- toYaml $selector -}}{{- end -}}\n'
        pull_secrets_helper = '''{{- define "dante.runtimePullSecrets.v1" -}}
{{- $secrets := list -}}{{- $present := false -}}
{{- if trim . -}}{{- $secrets = fromYamlArray . -}}{{- end -}}
{{- range $secret := $secrets -}}
{{- if not (kindIs "map" $secret) -}}{{- fail "hook imagePullSecrets helper must return a list of named references" -}}{{- end -}}
{{- if not (kindIs "string" $secret.name) -}}{{- fail "hook imagePullSecrets helper must return a list of named references" -}}{{- end -}}
{{- if not $secret.name -}}{{- fail "hook imagePullSecrets helper must return a list of named references" -}}{{- end -}}
{{- if eq $secret.name RUNTIME_SECRET -}}{{- $present = true -}}{{- end -}}
{{- end -}}
{{- if not $present -}}{{- $secrets = append $secrets (dict "name" RUNTIME_SECRET) -}}{{- end -}}
{{- toJson $secrets -}}
{{- end -}}
'''.replace('RUNTIME_SECRET', json.dumps(cfg['pull_secret_name']))
        helpers.write_text(helper + selector_helper + pull_secrets_helper)


def chart_copy(reference, real, args, directory):
    source = Path(reference)
    if not source.exists():
        pull = [real, 'pull', reference, '--destination', str(directory)]
        for flag in ('--version', '--repo', '--username', '--password', '--ca-file', '--cert-file', '--key-file', '--registry-config', '--repository-config', '--repository-cache'):
            value = option(args, flag)
            if value is not None:
                pull += [flag, value]
        checked(pull)
        archives = list(directory.glob('*.tgz'))
        if len(archives) != 1:
            raise ValueError('Helm pull did not produce exactly one chart')
        source = archives[0]
    target = directory / 'chart'
    if source.is_dir():
        shutil.copytree(source, target)
    else:
        unpacked = directory / 'unpacked'
        unpacked.mkdir()
        with tarfile.open(source) as archive:
            for item in archive.getmembers():
                if not (item.isfile() or item.isdir()) or Path(item.name).is_absolute() or '..' in Path(item.name).parts:
                    raise ValueError('unsafe chart archive entry')
            archive.extractall(unpacked, filter='data')
        roots = list(unpacked.iterdir())
        if len(roots) != 1 or not (roots[0] / 'Chart.yaml').is_file():
            raise ValueError('invalid chart archive root')
        shutil.move(str(roots[0]), target)
    # Helm dependencies can themselves contain hooks.
    for archive in list(target.rglob('charts/*.tgz')):
        nested = archive.parent / (archive.name + '.unpack')
        nested.mkdir()
        dependency = chart_copy(str(archive), real, [], nested)
        name = yaml.safe_load((dependency / 'Chart.yaml').read_text())['name']
        destination = archive.parent / name
        if destination.exists():
            raise ValueError('duplicate unpacked chart dependency')
        shutil.move(str(dependency), destination)
        archive.unlink()
        shutil.rmtree(nested)
    return target


def helm(args, cfg):
    real = os.environ['DANTE_RUNTIME_REAL_HELM']
    positions = operands(args, 0)
    if not positions or args[positions[0]] not in ('install', 'upgrade', 'template'):
        # Preserve inherited descriptors, including Bash <(...) input files.
        os.execv(real, [real, *args])
    command = positions[0]
    selected_template = args[command] == 'template' and any(
        arg == '--show-only' or arg.startswith('--show-only=') or
        (arg.startswith('-s') and not arg.startswith('--')) for arg in args)
    if selected_template and any(arg == '--output-dir' or arg.startswith('--output-dir=') for arg in args):
        raise ValueError('runtime image Helm show-only transformation does not support --output-dir; use stdout')
    positional = operands(args, command + 1)
    if len(positional) < 2:
        raise ValueError('runtime image Helm wrapper requires explicit release and chart')
    namespace = option(args, '--namespace', '-n', default='default')
    prerequisites(cfg, namespace)
    with tempfile.TemporaryDirectory(dir=os.environ['DANTE_RUNTIME_IMAGE_WORK'], prefix='chart-') as work:
        root = Path(work)
        chart = chart_copy(args[positional[1]], real, args, root)
        adapt_hooks(chart, cfg)
        args = list(args)
        args[positional[1]] = str(chart)
        if selected_template:
            # Helm selects --show-only documents using their Source comments
            # after post-rendering. Our YAML transform removes those comments,
            # so let Helm select first, preserving any original renderer.
            output = checked([real, *args], stdout=subprocess.PIPE, text=True).stdout
            sys.stdout.write(render(output, cfg))
            return 0
        previous, renderer_args, selected, i = None, [], [], 0
        while i < len(args):
            arg = args[i]
            if arg in ('--post-renderer', '--post-renderer-args'):
                if i + 1 >= len(args):
                    raise ValueError('missing Helm post-renderer option')
                if arg == '--post-renderer':
                    previous = args[i + 1]
                else:
                    renderer_args.append(args[i + 1])
                i += 2
                continue
            if arg.startswith('--post-renderer='):
                previous = arg.split('=', 1)[1]
            elif arg.startswith('--post-renderer-args='):
                renderer_args.append(arg.split('=', 1)[1])
            else:
                selected.append(arg)
            i += 1
        env = dict(os.environ)
        env['DANTE_RUNTIME_PREVIOUS_RENDERER'] = json.dumps(([previous] + renderer_args) if previous else [])
        selected += ['--post-renderer', str(Path(os.environ['DANTE_RUNTIME_IMAGE_WORK']) / 'render')]
        return checked([real, *selected], env=env).returncode


def kubectl(args, cfg):
    real = os.environ['DANTE_RUNTIME_REAL_KUBECTL']
    positions = operands(args, 0)
    if not positions or args[positions[0]] != 'apply':
        # Preserve inherited descriptors, including Bash <(...) input files.
        os.execv(real, [real, *args])
    filenames, kustomize, retained, i = [], None, [], 0
    while i < len(args):
        arg = args[i]
        flag, separator, inline = arg.partition('=')
        if flag in ('-f', '--filename', '-k', '--kustomize'):
            if separator:
                value = inline
                increment = 1
            elif i + 1 < len(args):
                value = args[i + 1]
                increment = 2
            else:
                raise ValueError('missing kubectl apply source')
            if flag in ('-k', '--kustomize'):
                kustomize = value
            else:
                filenames.extend(value.split(','))
            i += increment
        else:
            retained.append(arg)
            i += 1
    if kustomize:
        if filenames:
            raise ValueError('cannot combine kubectl filename and kustomize')
        data = checked([real, 'kustomize', kustomize], capture_output=True, text=True).stdout
    elif filenames:
        chunks = []
        for filename in filenames:
            if filename == '-':
                chunks.append(sys.stdin.read())
            elif Path(filename).is_file():
                chunks.append(Path(filename).read_text())
            elif Path(filename).is_dir():
                glob = Path(filename).rglob('*') if '-R' in args or '--recursive' in args else Path(filename).iterdir()
                chunks.extend(path.read_text() for path in sorted(glob) if path.is_file() and path.suffix.lower() in ('.yaml', '.yml', '.json'))
            else:
                raise ValueError('runtime image apply requires local manifest files or kustomize')
        data = '\n---\n'.join(chunks)
    else:
        raise ValueError('runtime image apply requires explicit manifests')
    documents = list(yaml.safe_load_all(render(data, cfg)))
    preserve_service_accounts(documents, real)
    transformed = yaml.safe_dump_all(documents, sort_keys=False)
    namespaces = set()
    for document in yaml.safe_load_all(transformed):
        if document and cfg['pull_secret_name'] in json.dumps(document):
            namespaces.add(document.get('metadata', {}).get('namespace') or option(args, '--namespace', '-n', default='default'))
    for namespace in namespaces:
        prerequisites(cfg, namespace)
    return checked([real, *retained, '-f', '-'], input=transformed, text=True).returncode


def main():
    mode, cfg = sys.argv[1], config()
    if mode == 'render':
        data = sys.stdin.read()
        previous = json.loads(os.environ.get('DANTE_RUNTIME_PREVIOUS_RENDERER', '[]'))
        if previous:
            data = checked(previous, input=data, capture_output=True, text=True).stdout
        sys.stdout.write(render(data, cfg))
        return 0
    return {'helm': helm, 'kubectl': kubectl}[mode](sys.argv[2:], cfg)


if __name__ == '__main__':
    try:
        sys.exit(main())
    except subprocess.CalledProcessError as error:
        print('Runtime image selection command failed with status ' + str(error.returncode), file=sys.stderr)
        sys.exit(error.returncode)
    except (ValueError, OSError, yaml.YAMLError) as error:
        print('Runtime image selection failed: ' + str(error), file=sys.stderr)
        sys.exit(1)
