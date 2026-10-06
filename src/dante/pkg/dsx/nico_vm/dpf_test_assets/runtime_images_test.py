#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise configured DNS and installed Multus desired manifests without a cluster."""
import importlib.util
import json
import os
from pathlib import Path
import sys
import unittest
from unittest.mock import patch
import yaml

ADAPTER = Path(sys.argv.pop(1)).resolve()
sys.path.insert(0, str(ADAPTER))
import runtime_images
import runtime_multus

spec = importlib.util.spec_from_file_location('adapter_dns', ADAPTER / 'dns.py')
dns = importlib.util.module_from_spec(spec)
spec.loader.exec_module(dns)
CONFIG = {'architecture': 'arm64', 'pull_secret_name': 'runtime-pull', 'images': {
    runtime_multus.SOURCE: 'nvcr.io/org/team/multus:selected',
    'registry.k8s.io/coredns/coredns:v1.12.1': 'nvcr.io/org/team/coredns:selected'}}


class RuntimeImagesTest(unittest.TestCase):
    def test_unconfigured_dns_preserves_original_image_and_pod(self):
        with patch.dict(os.environ, {'DANTE_RUNTIME_IMAGES_JSON': '{"images":null,"architecture":"","pull_secret_name":""}'}):
            pod = dns.resources('registry.k8s.io/coredns/coredns:v1.12.1', '192.0.2.1')['items'][1]['spec']['template']['spec']
        self.assertEqual(pod['containers'][0]['image'], 'registry.k8s.io/coredns/coredns:v1.12.1')
        self.assertNotIn('imagePullSecrets', pod)
        self.assertNotIn('nodeSelector', pod)

    def test_dns_uses_selected_image_and_credentials(self):
        with patch.dict(os.environ, {'DANTE_RUNTIME_IMAGES_JSON': json.dumps(CONFIG)}):
            pod = dns.resources('registry.k8s.io/coredns/coredns:v1.12.1', '192.0.2.1')['items'][1]['spec']['template']['spec']
        self.assertEqual(pod['containers'][0]['image'], 'nvcr.io/org/team/coredns:selected')
        self.assertEqual(pod['imagePullSecrets'], [{'name': 'runtime-pull'}])
        self.assertEqual(pod['nodeSelector']['kubernetes.io/arch'], 'arm64')

    def test_multus_uses_installed_desired_spec_and_both_images(self):
        source = {'apiVersion': 'apps/v1', 'kind': 'DaemonSet', 'metadata': {'name': '$DS_NAME', 'namespace': 'kube-system'}, 'spec': {'template': {'spec': {'containers': [{'name': 'multus', 'image': runtime_multus.SOURCE}], 'initContainers': [{'name': 'install', 'image': runtime_multus.SOURCE}], 'imagePullSecrets': [{'name': 'previous'}], 'volumes': [{'hostPath': {'path': '$SNAP_DATA/args/cni-network'}}]}}}}
        with patch.dict(os.environ, {'DANTE_RUNTIME_IMAGES_JSON': json.dumps(CONFIG)}):
            result, namespace = runtime_multus.desired(yaml.safe_dump(source))
        pod = result[0]['spec']['template']['spec']
        self.assertEqual(namespace, 'kube-system')
        self.assertEqual(pod['containers'][0]['image'], 'nvcr.io/org/team/multus:selected')
        self.assertEqual(pod['initContainers'][0]['image'], 'nvcr.io/org/team/multus:selected')
        self.assertEqual(pod['imagePullSecrets'], [{'name': 'previous'}, {'name': 'runtime-pull'}])
        self.assertEqual(pod['volumes'][0]['hostPath']['path'], '/var/snap/microk8s/current/args/cni-network')
        source['spec']['template']['spec']['containers'][0]['image'] = 'different:image'
        with self.assertRaisesRegex(ValueError, 'source image changed'):
            runtime_multus.desired(yaml.safe_dump(source))

    def test_platform_guard_checks_cluster_and_preserves_other_secrets(self):
        with patch.dict(os.environ, {'DANTE_RUNTIME_IMAGES_JSON': json.dumps(CONFIG)}):
            with self.assertRaisesRegex(ValueError, 'no target Kubernetes node'):
                runtime_images.preflight('kube-system', lambda *args: json.dumps({'items': [{'status': {'nodeInfo': {'architecture': 'amd64'}}}]}))
            with self.assertRaisesRegex(ValueError, 'architecture conflicts'):
                runtime_images.pod({'containers': [{'image': runtime_multus.SOURCE}], 'nodeSelector': {'kubernetes.io/arch': 'amd64'}})


if __name__ == '__main__':
    unittest.main()
