# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import unittest
import tomllib
import json
from types import SimpleNamespace
from unittest.mock import patch
from stratumsim_dataset_profiles import (DATASET_CONTROLLER_PROFILE, DATASET_SITE_PROFILE,
                                        LAB_RMS_URL, RMS_RECEIPT, main, merge_dataset_tuning,
                                        merge_profiles, reconcile_lab_rms)


class ProfileTests(unittest.TestCase):
    def test_missing_lab_rms_is_reversible_not_a_mock_backend(self):
        source = ('[rms]\napi_url = "' + LAB_RMS_URL + '" # lab endpoint\n'
                  'enforce_tls = true\n[component_manager]\nnv_switch_backend = "rms"\n')
        suspended = reconcile_lab_rms(source, True)
        self.assertNotIn("api_url", tomllib.loads(suspended)["rms"])
        self.assertIn(RMS_RECEIPT, suspended)
        self.assertEqual(reconcile_lab_rms(suspended, True), suspended)
        self.assertEqual(reconcile_lab_rms(suspended, False), source)
        self.assertEqual(tomllib.loads(suspended)["component_manager"],
                         tomllib.loads(source)["component_manager"])
        custom = source.replace(LAB_RMS_URL, "https://operator-rms.example:8801")
        self.assertEqual(reconcile_lab_rms(custom, True), custom)
        self.assertEqual(merge_profiles(source, {}, rms_unavailable=True), source)

    def test_additive_idempotent(self):
        source = 'api_port = 1079\n[rack_profiles.NVL72]\nproduct_family = "gb200"\n'
        profiles = {"DANTE_STRATUMSIM_TEST": {
            "product_family": "vrnvl72", "rack_hardware_topology": "vr_nvl72r1_c2g4_topology",
            "rack_capabilities": {role: {"count": count, "vendor": "NVIDIA"}
                                  for role, count in (("compute", 18), ("switch", 9), ("power_shelf", 4))}}}
        merged = merge_profiles(source, profiles)
        self.assertEqual(merge_profiles(merged, profiles), merged)
        self.assertEqual(tomllib.loads(merged)["rack_profiles"]["NVL72"], {"product_family": "gb200"})
        profiles["DANTE_STRATUMSIM_TEST"]["rack_capabilities"]["compute"]["count"] = 19
        with self.assertRaises(ValueError):
            merge_profiles(merged, profiles)

    def test_reject_foreign_profile(self):
        with self.assertRaises(ValueError):
            merge_profiles("", {"NVL72": {}})

    def test_persistent_proxy_preserves_other_settings(self):
        source = '[site_explorer]\n# keep this\nbmc_proxy = "old:443"\ncreate_machines = false\n[other]\nvalue = 7\n'
        proxy = 'stratumsim-dataset-router.dataset-a.svc.cluster.local:443'
        merged = merge_profiles(source, {}, proxy)
        self.assertIn('# keep this', merged)
        self.assertEqual(tomllib.loads(merged)['other'], {'value': 7})
        self.assertTrue(tomllib.loads(merged)['site_explorer']['create_machines'])
        self.assertTrue(tomllib.loads(merged)['site_explorer']['create_switches'])
        self.assertTrue(tomllib.loads(merged)['site_explorer']['create_power_shelves'])
        self.assertEqual(tomllib.loads(merged)['site_explorer']['bmc_proxy'], proxy)
        self.assertEqual(merge_profiles(merged, {}, proxy), merged)

    def test_dataset_ingestion_limits_are_scoped_and_idempotent(self):
        source = ('[site_explorer]\nrun_interval = "30s"\n'
                  'concurrent_explorations = 100\nmachines_created_per_run = 100\n'
                  'switches_created_per_run = 9\npower_shelves_created_per_run = 1\n'
                  '[machine_state_controller]\nmax_concurrency = 10\n')
        self.assertEqual(merge_profiles(source, {}), source)
        proxy = 'stratumsim-dataset-router.dataset-a.svc.cluster.local:443'
        merged = merge_profiles(source, {}, proxy)
        parsed = tomllib.loads(merged)
        for key, value in DATASET_SITE_PROFILE.items():
            self.assertEqual(parsed['site_explorer'][key], value)
        self.assertEqual(parsed['machine_state_controller'], {'max_concurrency': 10})
        self.assertEqual(merge_profiles(merged, {}, proxy), merged)

    def test_site_tuning_overrides_old_values_without_changing_other_controllers(self):
        source = ('[site_explorer]\nrun_interval = "30s"\nconcurrent_explorations = 100\n'
                  'custom_setting = true\n[machine_state_controller.controller]\n'
                  'max_concurrency = 50\niteration_time = "30s"\n'
                  'processor_dispatch_interval = "2s"\nmax_object_handling_time = "3m"\n'
                  '[switch_state_controller.controller]\nmax_concurrency = 10\n')
        merged = merge_dataset_tuning(source)
        parsed = tomllib.loads(merged)
        self.assertEqual(parsed['site_explorer'], dict(DATASET_SITE_PROFILE, custom_setting=True))
        self.assertEqual(parsed['machine_state_controller']['controller'],
                         dict(DATASET_CONTROLLER_PROFILE, max_object_handling_time='3m'))
        self.assertEqual(parsed['switch_state_controller'],
                         tomllib.loads(source)['switch_state_controller'])
        self.assertEqual(merge_dataset_tuning(merged), merged)

    def test_site_tuning_creates_nested_table_and_preserves_parent_settings(self):
        for source in ('', '[machine_state_controller]\nhost_boot_timeout = "10m"\n'):
            parsed = tomllib.loads(merge_dataset_tuning(source))
            self.assertEqual(parsed['machine_state_controller']['controller'], DATASET_CONTROLLER_PROFILE)
            self.assertEqual(parsed['site_explorer'], DATASET_SITE_PROFILE)
            if source:
                self.assertEqual(parsed['machine_state_controller']['host_boot_timeout'], '10m')

    def test_malformed_site_configuration_is_rejected(self):
        with self.assertRaises(ValueError):
            merge_dataset_tuning('[site_explorer]\nrun_interval="30s"\nrun_interval="5s"\n')


class RolloutTests(unittest.TestCase):
    def run_helper(self, site_owned=True, site_mounted=True, already_tuned=False, proxy=True):
        calls = []
        source = '[site_explorer]\nrun_interval="30s"\n'
        router = 'stratumsim-dataset-router.dataset-a.svc.cluster.local:443'
        configs = {
            'nico-api-config-files': {
                'metadata': {'resourceVersion': '41', 'annotations': {'meta.helm.sh/release-name': 'nico'}},
                'data': {key: merge_profiles(source, {}, router, True) if already_tuned else source
                         for key in ('nico-api-config.toml', 'carbide-api-config.toml')}},
            'nico-api-site-config-files': {
                'metadata': {'resourceVersion': '42', 'annotations': {
                    'meta.helm.sh/release-name': 'nico' if site_owned else 'foreign'}},
                'data': {key: merge_dataset_tuning(source) if already_tuned else source
                         for key in ('nico-api-site-config.toml', 'carbide-api-site-config.toml')}}}

        def run(command, **kwargs):
            args = command[6:]
            calls.append((args, kwargs.get('input')))
            if args[:3] == ['get', 'deployment', 'nico-api']:
                volumes = [{'configMap': {'name': 'nico-api-config-files'}}]
                if site_mounted:
                    volumes.append({'configMap': {'name': 'nico-api-site-config-files'}})
                response = {'spec': {'template': {'spec': {'volumes': volumes}}}}
            elif args[:2] == ['get', 'configmap']:
                response = configs[args[2]]
            elif args[:2] == ['get', 'service']:
                return SimpleNamespace(stdout='')
            elif args[:3] == ['get', 'deployment', 'stratumsim-dataset-router']:
                response = {'metadata': {'labels': {'app.kubernetes.io/managed-by': 'DANTE'},
                                         'annotations': {'dante.nvidia.com/dataset-sha256': 'abc'}},
                            'status': {'availableReplicas': 1}}
            else:
                response = {}
            return SimpleNamespace(stdout=json.dumps(response))

        with patch('stratumsim_dataset_profiles.subprocess.run', side_effect=run):
            request = {'profiles': {}, 'sha256': 'abc'}
            if proxy:
                request['proxy'] = router
            if not site_owned or not site_mounted:
                with self.assertRaises(ValueError):
                    main(request)
            else:
                main(request)
        return calls

    def test_both_configs_patched_with_preconditions_before_single_restart(self):
        calls = self.run_helper()
        mutations = [(args, data) for args, data in calls if args[0] == 'patch']
        self.assertEqual([args[2] for args, _ in mutations],
                         ['nico-api-config-files', 'nico-api-site-config-files'])
        self.assertEqual([json.loads(data)['metadata']['resourceVersion'] for _, data in mutations], ['41', '42'])
        self.assertEqual(sum(args[:2] == ['rollout', 'restart'] for args, _ in calls), 1)
        for _, data in mutations:
            for body in json.loads(data)['data'].values():
                self.assertEqual(tomllib.loads(body)['site_explorer']['run_interval'], '5s')

    def test_foreign_or_unmounted_site_config_fails_before_any_mutation(self):
        for options in ({'site_owned': False}, {'site_mounted': False}):
            calls = self.run_helper(**options)
            self.assertFalse(any(args[0] in ('patch', 'rollout') for args, _ in calls))

    def test_repeat_does_not_patch_or_restart(self):
        calls = self.run_helper(already_tuned=True)
        self.assertFalse(any(args[0] == 'patch' or args[:2] == ['rollout', 'restart'] for args, _ in calls))

    def test_without_dataset_proxy_leaves_site_configuration_untouched(self):
        calls = self.run_helper(proxy=False)
        self.assertFalse(any('nico-api-site-config-files' in args or args[0] == 'patch'
                             or args[:2] == ['rollout', 'restart'] for args, _ in calls))


if __name__ == "__main__":
    unittest.main()
