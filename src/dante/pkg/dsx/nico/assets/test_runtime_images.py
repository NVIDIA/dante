#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import contextlib
import importlib.util
import io
import json
import os
from pathlib import Path
import shlex
import shutil
import subprocess
import tempfile
import unittest
from unittest.mock import patch
import yaml

SPEC = importlib.util.spec_from_file_location('runtime_images', Path(__file__).with_name('runtime-images.py'))
runtime = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(runtime)
CONFIG = {'architecture': 'arm64', 'pull_secret_name': 'runtime-pull', 'images': {
    'docker.io/library/busybox:latest': 'nvcr.io/org/team/busybox:test',
    'docker.io/clastix/kubectl:v1.32': 'nvcr.io/org/team/kubectl:test'}}


class RuntimeImagesTest(unittest.TestCase):
    def helm_fixture(self, work, *, previous_renderer=False):
        root = Path(work)
        chart = root / 'fixture'
        (chart / 'templates').mkdir(parents=True)
        (chart / 'Chart.yaml').write_text('apiVersion: v2\nname: fixture\nversion: 1.0.0\n')
        (chart / 'templates/namespace.yaml').write_text('apiVersion: v1\nkind: Namespace\nmetadata:\n  name: flow\n')
        (chart / 'templates/certificate.yaml').write_text('apiVersion: cert-manager.io/v1\nkind: Certificate\nmetadata:\n  name: fixture\n')
        image = 'renderer-input:fixture' if previous_renderer else 'busybox'
        (chart / 'templates/pod.yaml').write_text('apiVersion: v1\nkind: Pod\nmetadata:\n  name: fixture\nspec:\n  containers:\n  - name: fixture\n    image: ' + image + '\n')
        helper = Path(__file__).with_name('runtime-images.py')
        renderer = root / 'render'
        renderer.write_text('#!/bin/sh\nexec ' + shlex.join([os.sys.executable, str(helper), 'render']) + '\n')
        renderer.chmod(0o700)
        env = {'DANTE_RUNTIME_REAL_HELM': shutil.which('helm'), 'DANTE_RUNTIME_IMAGE_WORK': str(root),
               'DANTE_RUNTIME_IMAGE_CONFIG': json.dumps(CONFIG)}
        return chart, env

    @unittest.skipUnless(shutil.which('helm'), 'Helm is needed to exercise template selection')
    def test_helm_show_only_selection_precedes_runtime_transform(self):
        with tempfile.TemporaryDirectory() as work:
            chart, env = self.helm_fixture(work)
            selections = [(['--show-only', 'templates/namespace.yaml'], 'Namespace'),
                          (['--show-only=templates/certificate.yaml'], 'Certificate'),
                          (['-s', 'templates/pod.yaml'], 'Pod'),
                          (['-s=templates/pod.yaml'], 'Pod'),
                          (['-stemplates/pod.yaml'], 'Pod')]
            for flags, kind in selections:
                with self.subTest(flags=flags), patch.dict(os.environ, env), patch.object(runtime, 'prerequisites'), contextlib.redirect_stdout(io.StringIO()) as output:
                    self.assertEqual(runtime.helm(['template', 'flow', str(chart), '--namespace', 'flow', *flags], CONFIG), 0)
                    documents = list(yaml.safe_load_all(output.getvalue()))
                    self.assertEqual([d['kind'] for d in documents], [kind])
                    if kind == 'Pod':
                        self.assertEqual(documents[0]['spec']['containers'][0]['image'], CONFIG['images']['docker.io/library/busybox:latest'])
                        self.assertEqual(documents[0]['spec']['imagePullSecrets'], [{'name': 'runtime-pull'}])
                        self.assertEqual(documents[0]['spec']['nodeSelector'], {'kubernetes.io/arch': 'arm64'})

    @unittest.skipUnless(shutil.which('helm'), 'Helm is needed to exercise template selection')
    def test_helm_show_only_preserves_original_renderer_chain(self):
        with tempfile.TemporaryDirectory() as work:
            chart, env = self.helm_fixture(work, previous_renderer=True)
            previous = Path(work) / 'previous'
            previous.write_text('#!' + os.sys.executable + '\nimport sys\nassert sys.argv[1:] == ["fixture-argument"]\nsys.stdout.write(sys.stdin.read().replace("renderer-input:fixture", "busybox"))\n')
            previous.chmod(0o700)
            with patch.dict(os.environ, env), patch.object(runtime, 'prerequisites'), contextlib.redirect_stdout(io.StringIO()) as output:
                self.assertEqual(runtime.helm(['template', 'flow', str(chart), '-s', 'templates/pod.yaml',
                                               '--post-renderer', str(previous), '--post-renderer-args', 'fixture-argument'], CONFIG), 0)
            documents = list(yaml.safe_load_all(output.getvalue()))
            self.assertEqual(len(documents), 1)
            self.assertEqual(documents[0]['spec']['containers'][0]['image'], CONFIG['images']['docker.io/library/busybox:latest'])

    @unittest.skipUnless(shutil.which('helm'), 'Helm is needed to exercise template selection')
    def test_helm_show_only_missing_template_has_no_output(self):
        with tempfile.TemporaryDirectory() as work:
            chart, env = self.helm_fixture(work)
            with patch.dict(os.environ, env), patch.object(runtime, 'prerequisites'), contextlib.redirect_stdout(io.StringIO()) as output:
                with self.assertRaises(subprocess.CalledProcessError):
                    runtime.helm(['template', 'flow', str(chart), '--show-only', 'templates/missing.yaml'], CONFIG)
                self.assertEqual(output.getvalue(), '')

    def test_helm_show_only_rejects_output_directory(self):
        for flags in [['--output-dir', '/unused'], ['--output-dir=/unused']]:
            with self.subTest(flags=flags), patch.dict(os.environ, {'DANTE_RUNTIME_REAL_HELM': '/helm'}), patch.object(runtime, 'checked') as call:
                with self.assertRaisesRegex(ValueError, 'show-only.*output-dir'):
                    runtime.helm(['template', 'flow', '/chart', '--show-only', 'templates/pod.yaml', *flags], CONFIG)
                call.assert_not_called()

    @unittest.skipUnless(shutil.which('bash') and Path('/dev/fd').is_dir(), 'Bash process substitution requires /dev/fd')
    def test_passthrough_keeps_process_substitution_descriptors(self):
        # NICo supplies credential files using <(printf ...), so the descriptor
        # must survive the wrapper and reach the real CLI without exposing its
        # content in argv. Exercise Bash itself, not a mocked subprocess call.
        with tempfile.TemporaryDirectory() as work:
            real = Path(work) / 'real-cli'
            real.write_text('#!' + os.sys.executable + '\n' + '''import fcntl, json, os, sys
from pathlib import Path
args = sys.argv[1:]
if '--kubeconfig' in args:
    source = args[args.index('--kubeconfig') + 1]
else:
    source = next(arg.split('=', 2)[2] for arg in args if arg.startswith('--from-file=password='))
descriptor = int(source.rsplit('/', 1)[1])
readonly = fcntl.fcntl(descriptor, fcntl.F_GETFL) & os.O_ACCMODE == os.O_RDONLY
print(json.dumps({'value': Path(source).read_text(), 'readonly': readonly}))
sys.exit(int(os.environ.get('FIXTURE_EXIT', '0')))
''')
            real.chmod(0o700)
            env = {**os.environ, 'DANTE_RUNTIME_IMAGE_CONFIG': json.dumps(CONFIG),
                   'DANTE_RUNTIME_REAL_KUBECTL': str(real), 'DANTE_RUNTIME_REAL_HELM': str(real)}
            wrapper = shlex.join([os.sys.executable, str(Path(__file__).with_name('runtime-images.py'))])
            for mode, args, code in [
                ('kubectl', 'create secret generic fixture --from-file=password=<(printf %s fixture-bytes) --dry-run=client -o json', 0),
                ('kubectl', '--kubeconfig <(printf %s fixture-bytes) get pods', 17),
                ('helm', '--kubeconfig <(printf %s fixture-bytes) list', 0),
            ]:
                with self.subTest(mode=mode, exit_code=code):
                    result = subprocess.run(['bash', '-c', wrapper + ' ' + mode + ' ' + args],
                                            env={**env, 'FIXTURE_EXIT': str(code)}, capture_output=True, text=True)
                    self.assertEqual(result.returncode, code, result.stderr)
                    self.assertEqual(json.loads(result.stdout), {'value': 'fixture-bytes', 'readonly': True})

    @unittest.skipUnless(shutil.which('bash') and Path('/dev/fd').is_dir(), 'Bash process substitution requires /dev/fd')
    def test_process_substitution_secret_pipe_still_uses_apply_transform(self):
        with tempfile.TemporaryDirectory() as work:
            real = Path(work) / 'real-kubectl'
            real.write_text('#!' + os.sys.executable + '\n' + '''import json, sys, yaml
from pathlib import Path
if sys.argv[1] == 'create':
    source = next(arg.split('=', 2)[2] for arg in sys.argv if arg.startswith('--from-file=password='))
    print(json.dumps({'apiVersion': 'v1', 'kind': 'Secret', 'metadata': {'name': 'fixture'},
                      'stringData': {'password': Path(source).read_text()}}))
else:
    assert sys.argv[1:] == ['apply', '-f', '-']
    document = yaml.safe_load(sys.stdin.read())
    print(json.dumps({'kind': document['kind'], 'value': document['stringData']['password']}))
''')
            real.chmod(0o700)
            env = {**os.environ, 'DANTE_RUNTIME_IMAGE_CONFIG': json.dumps(CONFIG), 'DANTE_RUNTIME_REAL_KUBECTL': str(real)}
            wrapper = shlex.join([os.sys.executable, str(Path(__file__).with_name('runtime-images.py')), 'kubectl'])
            command = wrapper + ' create secret generic fixture --from-file=password=<(printf %s fixture-bytes) --dry-run=client -o yaml | ' + wrapper + ' apply -f -'
            result = subprocess.run(['bash', '-o', 'pipefail', '-c', command], env=env, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(json.loads(result.stdout), {'kind': 'Secret', 'value': 'fixture-bytes'})

    def test_exact_mapping_nested_helper_and_unlisted_images(self):
        pod = {'apiVersion': 'v1', 'kind': 'Pod', 'spec': {'containers': [{'name': 'helper', 'image': 'busybox'}, {'name': 'other', 'image': 'example.com/other:v1'}], 'imagePullSecrets': [{'name': 'existing'}]}}
        source = {'apiVersion': 'v1', 'kind': 'ConfigMap', 'data': {'helperPod.yaml': yaml.safe_dump(pod), 'script': 'busybox command must stay unchanged'}}
        result = runtime.transform(source, CONFIG)
        helper = yaml.safe_load(result['data']['helperPod.yaml'])
        self.assertEqual(helper['spec']['containers'][0]['image'], CONFIG['images']['docker.io/library/busybox:latest'])
        self.assertEqual(helper['spec']['containers'][1]['image'], 'example.com/other:v1')
        self.assertEqual(helper['spec']['imagePullSecrets'], [{'name': 'existing'}, {'name': 'runtime-pull'}])
        self.assertEqual(helper['spec']['nodeSelector'], {'kubernetes.io/arch': 'arm64'})
        self.assertEqual(runtime.transform(result, CONFIG), result)
        self.assertEqual(source['data']['script'], result['data']['script'])
        self.assertEqual(pod['spec']['containers'][0]['image'], 'busybox')

    def test_conflicting_architecture_and_aliases_fail(self):
        with self.assertRaisesRegex(ValueError, 'architecture conflicts'):
            runtime.transform({'spec': {'nodeSelector': {'kubernetes.io/arch': 'amd64'}, 'containers': [{'image': 'busybox'}]}}, CONFIG)
        with self.assertRaisesRegex(ValueError, 'conflicting runtime image aliases'):
            runtime.mapping({**CONFIG, 'images': {**CONFIG['images'], 'busybox': 'other/image:tag'}})

    @unittest.skipUnless(shutil.which('helm'), 'Helm is needed to exercise hook rendering')
    def test_hook_dynamic_image_and_existing_pull_secret_render(self):
        with tempfile.TemporaryDirectory() as work:
            chart = Path(work)
            (chart / 'templates').mkdir()
            (chart / 'Chart.yaml').write_text('apiVersion: v2\nname: fixture\nversion: 1.0.0\n')
            (chart / 'values.yaml').write_text('imagePullSecrets:\n- name: previous\nnodeSelector:\n  custom: retained\n')
            source = '''apiVersion: batch/v1
kind: Job
metadata:
  name: hook
  annotations:
    helm.sh/hook: pre-install
spec:
  template:
    spec:
      {{- with $.Values.imagePullSecrets }}
      imagePullSecrets:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with $.Values.nodeSelector }}
      nodeSelector:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      restartPolicy: Never
      containers:
      {{- range $name := list "hook" }}
      - name: hook
        image: {{ if $.Values.unset }}unselected:image{{ else }}clastix/kubectl:v{{ $.Capabilities.KubeVersion.Major }}.{{ $.Capabilities.KubeVersion.Minor }}{{ end }}
      {{- end }}
'''
            template = chart / 'templates/hook.yaml'
            template.write_text(source)
            runtime.adapt_hooks(chart, CONFIG)
            output = subprocess.check_output(['helm', 'template', 'fixture', str(chart), '--kube-version', '1.32.0'], text=True)
            pod = next(yaml.safe_load_all(output))['spec']['template']['spec']
            self.assertEqual(pod['containers'][0]['image'], 'nvcr.io/org/team/kubectl:test')
            self.assertEqual(pod['imagePullSecrets'], [{'name': 'previous'}, {'name': 'runtime-pull'}])
            self.assertEqual(pod['nodeSelector']['kubernetes.io/arch'], 'arm64')
            self.assertEqual(pod['nodeSelector']['custom'], 'retained')

    @unittest.skipUnless(shutil.which('helm'), 'Helm is needed to exercise hook rendering')
    def test_nfd_post_delete_hook_preserves_local_and_global_pull_secrets(self):
        # NFD 0.18.3 post-delete-job.yaml:70 uses this include; its helper
        # returns local secrets, or global secrets when the local list is empty.
        # Direct .Values-only fixtures did not exercise that real chart layout.
        with tempfile.TemporaryDirectory() as work:
            chart = Path(work)
            (chart / 'templates').mkdir()
            (chart / 'Chart.yaml').write_text('apiVersion: v2\nname: node-feature-discovery\nversion: 0.18.3\n')
            (chart / 'values.yaml').write_text('postDeleteCleanup: true\nmaster:\n  nodeSelector: {}\n')
            (chart / 'templates/_helpers.tpl').write_text('''{{- define "node-feature-discovery.imagePullSecrets" -}}
{{- $imagePullSecrets := list -}}
{{- if .Values.imagePullSecrets -}}
  {{- range .Values.imagePullSecrets -}}
    {{- $imagePullSecrets = append $imagePullSecrets . -}}
  {{- end -}}
{{- else if and .Values.global .Values.global.imagePullSecrets -}}
  {{- range .Values.global.imagePullSecrets -}}
    {{- $imagePullSecrets = append $imagePullSecrets . -}}
  {{- end -}}
{{- end -}}
{{- if $imagePullSecrets -}}{{- $imagePullSecrets | toJson }}{{- end -}}
{{- end -}}
''')
            (chart / 'templates/post-delete-job.yaml').write_text('''{{- if .Values.postDeleteCleanup }}
apiVersion: v1
kind: ServiceAccount
metadata:
  name: nfd-prune
  annotations:
    helm.sh/hook: post-delete
---
apiVersion: batch/v1
kind: Job
metadata:
  name: nfd-prune
  annotations:
    helm.sh/hook: post-delete
    helm.sh/hook-delete-policy: before-hook-creation,hook-succeeded
spec:
  template:
    spec:
      serviceAccountName: nfd-prune
      imagePullSecrets: {{ include "node-feature-discovery.imagePullSecrets" . }}
      containers:
        - name: nfd-master
          image: busybox
          args: ["-prune"]
      restartPolicy: Never
      {{- with .Values.master.nodeSelector }}
      nodeSelector:
        {{- toYaml . | nindent 8 }}
      {{- end }}
{{- end }}
''')
            runtime.adapt_hooks(chart, CONFIG)
            cases = [
                ({'imagePullSecrets': [{'name': 'local'}], 'global': {'imagePullSecrets': [{'name': 'global'}]}}, ['local', 'runtime-pull']),
                ({'global': {'imagePullSecrets': [{'name': 'global'}]}}, ['global', 'runtime-pull']),
                ({'imagePullSecrets': [], 'global': {'imagePullSecrets': [{'name': 'global'}]}}, ['global', 'runtime-pull']),
                ({}, ['runtime-pull']),
                ({'imagePullSecrets': [{'name': 'runtime-pull'}, {'name': 'private'}]}, ['runtime-pull', 'private']),
            ]
            values = chart / 'selected.yaml'
            command = ['helm', 'template', 'fixture', str(chart), '-f', str(values)]
            for selected, expected in cases:
                with self.subTest(selected=selected):
                    values.write_text(yaml.safe_dump(selected))
                    documents = list(yaml.safe_load_all(subprocess.check_output(command, text=True)))
                    account, job = documents
                    self.assertEqual(account['kind'], 'ServiceAccount')
                    self.assertNotIn('imagePullSecrets', account)
                    self.assertEqual(job['metadata']['annotations'], {'helm.sh/hook': 'post-delete', 'helm.sh/hook-delete-policy': 'before-hook-creation,hook-succeeded'})
                    pod = job['spec']['template']['spec']
                    self.assertEqual(pod['imagePullSecrets'], [{'name': name} for name in expected])
                    self.assertEqual(pod['containers'][0]['image'], CONFIG['images']['docker.io/library/busybox:latest'])
                    self.assertEqual(pod['containers'][0]['args'], ['-prune'])
                    self.assertEqual(pod['serviceAccountName'], 'nfd-prune')
                    self.assertEqual(pod['nodeSelector'], {'kubernetes.io/arch': 'arm64'})
            values.write_text('postDeleteCleanup: false\n')
            self.assertFalse(subprocess.check_output(command, text=True).strip())
            for malformed in ('not-a-list', '{name: private}', '[private]', '[{}]', '[{name: 1}]', '[{name: ""}]'):
                with self.subTest(malformed=malformed):
                    (chart / 'templates/_helpers.tpl').write_text('{{- define "node-feature-discovery.imagePullSecrets" -}}' + malformed + '{{- end -}}')
                    values.write_text('{}\n')
                    result = subprocess.run(command, capture_output=True, text=True)
                    self.assertNotEqual(result.returncode, 0)
                    self.assertIn('helper must return a list of named references', result.stderr)

    def test_literal_hook_pull_secrets_still_require_explicit_adaptation(self):
        with tempfile.TemporaryDirectory() as work:
            chart = Path(work)
            (chart / 'templates').mkdir()
            (chart / 'templates/hook.yaml').write_text('''apiVersion: batch/v1
kind: Job
metadata:
  annotations:
    helm.sh/hook: post-delete
spec:
  template:
    spec:
      imagePullSecrets: [{name: private}]
      containers:
        - image: busybox
''')
            with self.assertRaisesRegex(ValueError, 'literal hook imagePullSecrets requires explicit adaptation'):
                runtime.adapt_hooks(chart, CONFIG)

    def test_postrenderer_runs_previous_first(self):
        with tempfile.TemporaryDirectory() as work:
            previous = Path(work) / 'previous.py'
            previous.write_text('import sys\nsys.stdout.write(sys.stdin.read().replace("original:tag", "busybox"))\n')
            env = {**os.environ, 'DANTE_RUNTIME_IMAGE_CONFIG': json.dumps(CONFIG), 'DANTE_RUNTIME_PREVIOUS_RENDERER': json.dumps([os.sys.executable, str(previous)])}
            output = subprocess.check_output([os.sys.executable, str(Path(__file__).with_name('runtime-images.py')), 'render'], input='apiVersion: v1\nkind: Pod\nspec:\n  containers:\n  - image: original:tag\n', text=True, env=env)
            self.assertEqual(yaml.safe_load(output)['spec']['containers'][0]['image'], 'nvcr.io/org/team/busybox:test')

    def test_platform_preflight_uses_target_nodes(self):
        def fake(command, **kwargs):
            if 'nodes' in command:
                return subprocess.CompletedProcess(command, 0, json.dumps({'items': [{'status': {'nodeInfo': {'architecture': 'amd64'}}}]}))
            self.fail('secret check should not run after architecture failure')
        with patch.dict(os.environ, {'DANTE_RUNTIME_REAL_KUBECTL': '/selected/kubectl'}), patch.object(runtime, 'checked', side_effect=fake):
            with self.assertRaisesRegex(ValueError, 'no target Kubernetes node'):
                runtime.prerequisites(CONFIG, 'owned')

    def test_dpf_defaults_and_credentials_survive_reconciliation(self):
        cfg = {**CONFIG, 'images': {source: 'nvcr.io/org/team/' + path[0] + ':selected' for path, source in runtime.DPF_DEFAULTS.items()}}
        source = {'apiVersion': 'operator.dpu.nvidia.com/v1alpha1', 'kind': 'DPFOperatorConfig', 'metadata': {'name': 'dpfoperatorconfig', 'namespace': 'dpf-system'}, 'spec': {'imagePullSecrets': ['existing']}}
        account, result = list(yaml.safe_load_all(runtime.render(yaml.safe_dump(source), cfg)))
        self.assertEqual(account['metadata']['name'], 'dante-dpf-control-plane')
        self.assertEqual(account['metadata']['namespace'], 'dpf-system')
        self.assertEqual(result['spec']['imagePullSecrets'], ['existing', 'runtime-pull'])
        for path, image in runtime.DPF_DEFAULTS.items():
            selected = result['spec']
            for part in path:
                selected = selected[part]
            self.assertEqual(selected['image'], cfg['images'][image])
        self.assertEqual(runtime.transform(result, cfg), result)
        legacy = {'kind': 'DPFOperatorConfig', 'apiVersion': 'operator.dpu.nvidia.com/v1alpha1', 'spec': {'nvipam': {'image': 'custom.invalid/ipam:v1', 'disable': True}}}
        self.assertEqual(runtime.transform(legacy, cfg)['spec']['nvipam'], legacy['spec']['nvipam'])
        existing = {**account, 'imagePullSecrets': [{'name': 'operator-owned'}]}
        with patch.object(runtime, 'checked', return_value=subprocess.CompletedProcess([], 0, json.dumps(existing))):
            runtime.preserve_service_accounts([account], '/kubectl')
        self.assertEqual(account['imagePullSecrets'], [{'name': 'runtime-pull'}, {'name': 'operator-owned'}])
        existing['metadata'] = {'name': 'dante-dpf-control-plane'}
        with patch.object(runtime, 'checked', return_value=subprocess.CompletedProcess([], 0, json.dumps(existing))):
            with self.assertRaisesRegex(ValueError, 'unmanaged'):
                runtime.preserve_service_accounts([account], '/kubectl')

    def test_crd_schema_container_properties_are_not_pod_specs(self):
        source = {'kind': 'CustomResourceDefinition', 'spec': {'properties': {'containers': {'type': 'array'}, 'image': {'type': 'string'}}}}
        self.assertEqual(runtime.transform(source, CONFIG), source)

    def test_apply_directory_and_inline_filename_preserve_flags(self):
        with tempfile.TemporaryDirectory() as work:
            root = Path(work)
            (root / 'pod.yaml').write_text('apiVersion: v1\nkind: Pod\nmetadata:\n  name: test\nspec:\n  containers:\n  - image: busybox\n')
            (root / 'ignored.txt').write_text('not a Kubernetes manifest')
            with patch.dict(os.environ, {'DANTE_RUNTIME_REAL_KUBECTL': '/kubectl'}), patch.object(runtime, 'prerequisites') as preflight, patch.object(runtime, 'checked', return_value=subprocess.CompletedProcess([], 0)) as call:
                runtime.kubectl(['apply', '--server-side', '--filename=' + work, '-n', 'target'], CONFIG)
            preflight.assert_called_once_with(CONFIG, 'target')
            self.assertEqual(call.call_args.args[0], ['/kubectl', 'apply', '--server-side', '-n', 'target', '-f', '-'])
            applied = yaml.safe_load(call.call_args.kwargs['input'])
            self.assertEqual(applied['spec']['containers'][0]['image'], 'nvcr.io/org/team/busybox:test')


if __name__ == '__main__':
    unittest.main()
