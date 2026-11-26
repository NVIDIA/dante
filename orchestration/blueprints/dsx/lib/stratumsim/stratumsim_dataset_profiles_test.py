# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import unittest
import tomllib
import json
import copy
import subprocess
from types import SimpleNamespace
from unittest.mock import patch
from stratumsim_dataset_profiles import (DATASET_CONTROLLER_PROFILE, DATASET_SITE_PROFILE,
                                        DHCP_RECEIPT, STRESS_DHCP_PROFILE, dhcp_tuning_patch,
                                        LAB_RMS_URL, RMS_RECEIPT, main, merge_dataset_tuning,
                                        merge_profiles, reconcile_lab_rms)
from stratumsim_dataset_profiles import STRESS_RESOURCES, resource_patch, plan_stress_resources, apply_stress_resources, wait_temporal_persistence


def resource_object(target, tuned=False):
    namespace, kind, name, container, release, baseline, desired = target
    resources = copy.deepcopy(desired if tuned else baseline)
    return {"metadata": {"name": name, "namespace": namespace, "resourceVersion": "8",
                         "labels": {"app": "postgres"},
                         "annotations": {"meta.helm.sh/release-name": release}},
            "spec": {"resources": resources, "serviceName": "postgres", "replicas": 3,
                     "template": {"spec": {"containers": [{"name": container, "resources": resources}]}}}}


class ResourceTests(unittest.TestCase):
    def test_temporal_persistence_read_retries_before_site_agent_rollout(self):
        calls = []
        def kube(*args, **kwargs):
            calls.append(args)
            if len(calls) < 3:
                raise subprocess.CalledProcessError(1, 'temporal')
            return 'site'
        with patch('stratumsim_dataset_profiles.time.sleep'):
            wait_temporal_persistence(kube)
        self.assertEqual(len(calls), 3)
        self.assertTrue(all('list' in args and '10s' in args for args in calls))
        with patch('stratumsim_dataset_profiles.time.monotonic', side_effect=[0, 121]):
            with self.assertRaises(TimeoutError):
                wait_temporal_persistence(lambda *args: (_ for _ in ()).throw(subprocess.CalledProcessError(1, 'temporal')))

    def test_increases_are_idempotent_and_only_touch_target_resources(self):
        for target in STRESS_RESOURCES:
            source = resource_object(target)
            source['spec']['template']['spec']['containers'].append({'name': 'sidecar', 'resources': {}})
            original = copy.deepcopy(source)
            result = resource_patch(source, target)
            self.assertEqual(source, original)
            self.assertEqual(result[0], {'op': 'test', 'path': '/metadata/resourceVersion', 'value': '8'})
            self.assertEqual(result[1]['value'], target[-1])
            self.assertNotIn('replicas', json.dumps(result))
            self.assertIsNone(resource_patch(resource_object(target, True), target))

    def test_custom_or_foreign_resources_fail_closed(self):
        for target in STRESS_RESOURCES:
            for mutation in ('name', 'ownership', 'resources'):
                source = resource_object(target)
                if mutation == 'name':
                    source['metadata']['name'] = 'foreign'
                elif mutation == 'ownership':
                    source['metadata']['annotations']['meta.helm.sh/release-name'] = 'foreign'
                    source['metadata']['labels']['app'] = 'foreign'
                else:
                    source['spec']['resources']['limits']['memory'] = '64Gi'
                with self.assertRaises(ValueError):
                    resource_patch(source, target)

    def test_plan_reads_all_targets_without_writing(self):
        calls = []
        def kube(*args):
            calls.append(args)
            target = next(t for t in STRESS_RESOURCES if t[2] == args[2])
            return json.dumps(resource_object(target))
        self.assertEqual(len(plan_stress_resources(kube)), 3)
        self.assertTrue(all(call[0] == 'get' for call in calls))

    def test_operator_ondelete_waits_for_actual_ready_pods_without_deleting_them(self):
        calls = []
        target = STRESS_RESOURCES[0]
        reads = 0
        def kube(*args, data=None):
            nonlocal reads
            calls.append(args)
            if args[:2] == ('get', 'statefulset'):
                state = resource_object(target, True)
                state['spec']['replicas'] = 1
                state['spec']['updateStrategy'] = {'type': 'OnDelete'}
                return json.dumps(state)
            reads += 1
            pod = {'spec': resource_object(target, reads > 1)['spec']['template']['spec'],
                   'status': {'conditions': [{'type': 'Ready', 'status': 'True'}]}}
            return json.dumps(pod)
        with patch('stratumsim_dataset_profiles.time.sleep'):
            apply_stress_resources(kube, [(target, None)])
        self.assertEqual(reads, 2)
        self.assertTrue(all(args[0] == 'get' for args in calls))

    def test_operator_wait_is_bounded_when_pod_missing(self):
        target = STRESS_RESOURCES[0]
        def kube(*args, data=None):
            return json.dumps(resource_object(target, True)) if args[1] == 'statefulset' else ''
        with patch('stratumsim_dataset_profiles.time.monotonic', side_effect=[0, 301]):
            with self.assertRaises(TimeoutError):
                apply_stress_resources(kube, [(target, None)])


class ProfileTests(unittest.TestCase):
    def test_dhcp_threading_is_scoped_idempotent_and_reversible(self):
        for original in (None, {"enable-multi-threading": False, "thread-pool-size": 2}):
            source = {"Dhcp4": {"subnet4": [{"subnet": "0.0.0.0/0"}], "hooks-libraries": [{"library": "nico"}]}}
            if original is not None:
                source["Dhcp4"]["multi-threading"] = original
            config = {"metadata": {"resourceVersion": "7", "annotations": {"meta.helm.sh/release-name": "nico"}},
                      "data": {"kea_config.json": json.dumps(source)}}
            self.assertIsNone(dhcp_tuning_patch(config, False, "abc"))
            patch = dhcp_tuning_patch(config, True, "abc")
            self.assertEqual(patch["metadata"]["resourceVersion"], "7")
            updated = json.loads(patch["data"]["kea_config.json"])
            self.assertEqual(updated["Dhcp4"]["multi-threading"], STRESS_DHCP_PROFILE)
            self.assertEqual(updated["Dhcp4"]["subnet4"], source["Dhcp4"]["subnet4"])
            self.assertEqual(updated["Dhcp4"]["hooks-libraries"], source["Dhcp4"]["hooks-libraries"])
            config["data"].update(patch["data"])
            config["metadata"]["annotations"].update(patch["metadata"]["annotations"])
            self.assertIsNone(dhcp_tuning_patch(config, True, "abc"))
            restored = dhcp_tuning_patch(config, False, "abc")
            self.assertEqual(json.loads(restored["data"]["kea_config.json"]), source)
            self.assertIsNone(restored["metadata"]["annotations"][DHCP_RECEIPT])
            with self.assertRaises(ValueError):
                dhcp_tuning_patch(config, True, "foreign")
            updated["Dhcp4"]["multi-threading"]["thread-pool-size"] = 17
            config["data"]["kea_config.json"] = json.dumps(updated)
            for stress in (True, False):
                with self.assertRaises(ValueError):
                    dhcp_tuning_patch(config, stress, "abc")

    def test_stress_is_opt_in_reversible_and_rejects_unknown_profiles(self):
        source = '[site_explorer]\nrun_interval="30s"\n[other]\nkeep=true\n'
        standard = merge_dataset_tuning(source)
        stress = merge_dataset_tuning(source, "stress")
        parsed = tomllib.loads(stress)
        self.assertEqual(parsed['site_explorer']['concurrent_explorations'], 200)
        self.assertEqual(parsed['machine_state_controller']['controller']['max_concurrency'], 400)
        self.assertEqual(parsed['api_admission_control']['max_work_in_flight'], 256)
        self.assertEqual(parsed['api_admission_control']['max_work_in_flight_per_client'], 128)
        self.assertTrue(parsed['api_admission_control']['enabled'])
        self.assertEqual(parsed['firmware_global'], {'concurrency_limit': 200, 'run_interval': '2s'})
        self.assertEqual(parsed['other'], {'keep': True})
        self.assertEqual(merge_dataset_tuning(stress, "stress"), stress)
        self.assertEqual(tomllib.loads(merge_dataset_tuning(stress)), tomllib.loads(standard))
        proxy = 'stratumsim-dataset-router.dataset-a.svc.cluster.local:443'
        base = merge_profiles(source, {}, proxy, performance_profile="stress")
        self.assertEqual(tomllib.loads(base)['site_explorer'],
                         dict(parsed['site_explorer'], bmc_proxy=proxy, create_machines=True,
                              create_switches=True, create_power_shelves=True))
        with patch('stratumsim_dataset_profiles.subprocess.run') as run:
            for request in ({'profiles': {}, 'performance_profile': 'unlimited'},
                            {'profiles': {}, 'performance_profile': 'stress'}):
                with self.assertRaises(ValueError):
                    main(request)
            run.assert_not_called()

    def test_stress_restores_custom_admission_and_preserves_service_limits(self):
        source = ('[api_admission_control]\nmax_work_in_flight_per_client=12\n'
                  '[api_admission_control.service_limits.custom]\nmax_work_in_flight=8\nmax_pending=32\n')
        stress = merge_dataset_tuning(source, "stress")
        restored = tomllib.loads(merge_dataset_tuning(stress))
        self.assertEqual(restored['api_admission_control'], tomllib.loads(source)['api_admission_control'])
        with self.assertRaises(ValueError):
            merge_dataset_tuning(stress.replace('max_work_in_flight_per_client = 128', 'max_work_in_flight_per_client = 129'))

    def test_stress_preingestion_preserves_firmware_policy_and_restores_custom_limits(self):
        source = ('[firmware_global]\nautoupdate=false\nno_reset_retries=true\n'
                  'max_uploads=4\nconcurrency_limit=24\nrun_interval="15s"\n')
        stress = merge_dataset_tuning(source, "stress")
        expected = dict(tomllib.loads(source)['firmware_global'], concurrency_limit=200, run_interval='2s')
        self.assertEqual(tomllib.loads(stress)['firmware_global'], expected)
        restored = tomllib.loads(merge_dataset_tuning(stress))
        self.assertEqual(restored['firmware_global'], tomllib.loads(source)['firmware_global'])
        with self.assertRaises(ValueError):
            merge_dataset_tuning(stress.replace('concurrency_limit = 200', 'concurrency_limit = 201'))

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
    def run_helper(self, site_owned=True, site_mounted=True, already_tuned=False, proxy=True, stress=False, dhcp_valid=True, router_ready=True):
        calls = []
        source = '[site_explorer]\nrun_interval="30s"\n'
        router = 'stratumsim-dataset-router.dataset-a.svc.cluster.local:443'
        configs = {
            'nico-dhcp-config': {'metadata': {'resourceVersion': '43', 'annotations': {'meta.helm.sh/release-name': 'nico'}},
                                 'data': {'kea_config.json': '{"Dhcp4":{}}'}},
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
            if args[0] == 'get' and args[1] in ('statefulset', 'postgresql'):
                target = next(t for t in STRESS_RESOURCES if t[2] == args[2])
                # Initial plan reads the original resources; rollout reads the
                # reconciled StatefulSet after its patch has been submitted.
                tuned = any(a[:3] == ['patch', target[1], target[2]] for a, _ in calls)
                response = resource_object(target, tuned)
            elif args[:2] == ['get', 'pod']:
                response = {'spec': resource_object(STRESS_RESOURCES[0], True)['spec']['template']['spec'],
                            'status': {'conditions': [{'type': 'Ready', 'status': 'True'}]}}
            elif args[:3] == ['get', 'deployment', 'nico-api']:
                volumes = [{'configMap': {'name': 'nico-api-config-files'}}]
                if site_mounted:
                    volumes.append({'configMap': {'name': 'nico-api-site-config-files'}})
                response = {'spec': {'template': {'spec': {'volumes': volumes}}}}
            elif args[:3] == ['get', 'deployment', 'nico-dhcp']:
                response = {'spec': {'template': {'spec': {'volumes': [{'configMap': {'name': 'nico-dhcp-config'}}]}}}}
            elif args[:2] == ['exec', '-i']:
                if not dhcp_valid:
                    raise ValueError('Kea validation rejected configuration')
                response = {}
            elif args[:2] == ['get', 'configmap']:
                response = configs[args[2]]
            elif args[:2] == ['get', 'service']:
                return SimpleNamespace(stdout='')
            elif args[:3] == ['get', 'deployment', 'stratumsim-dataset-router']:
                response = {'metadata': {'labels': {'app.kubernetes.io/managed-by': 'DANTE'},
                                         'annotations': {'dante.nvidia.com/dataset-sha256': 'abc'}},
                            'status': {'availableReplicas': (4 if stress else 1) if router_ready else 0}}
            else:
                response = {}
            return SimpleNamespace(stdout=json.dumps(response))

        with patch('stratumsim_dataset_profiles.subprocess.run', side_effect=run):
            request = {'profiles': {}, 'sha256': 'abc'}
            if stress:
                request['performance_profile'] = 'stress'
            if proxy:
                request['proxy'] = router
            if not site_owned or not site_mounted or not dhcp_valid or not router_ready:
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

    def test_router_readiness_precedes_configuration_changes(self):
        for stress in (False, True):
            calls = self.run_helper(stress=stress, router_ready=False)
            self.assertFalse(any(args[0] in ('patch', 'rollout') for args, _ in calls))

    def test_repeat_does_not_patch_or_restart(self):
        calls = self.run_helper(already_tuned=True)
        self.assertFalse(any(args[0] == 'patch' or args[:2] == ['rollout', 'restart'] for args, _ in calls))

    def test_stress_validates_dhcp_before_mutation_and_waits_for_new_endpoint(self):
        calls = self.run_helper(stress=True)
        validation = next(i for i, (args, _) in enumerate(calls) if args[:2] == ['exec', '-i'])
        mutations = [i for i, (args, _) in enumerate(calls) if args[0] == 'patch']
        self.assertTrue(all(validation < i for i in mutations))
        persistence = next(i for i, (args, _) in enumerate(calls)
                           if args[0] == 'exec' and 'namespace' in args and 'list' in args)
        agent_patch = next(i for i, (args, _) in enumerate(calls)
                           if args[:3] == ['patch', 'statefulset', 'nico-rest-site-agent'])
        self.assertLess(persistence, agent_patch)
        self.assertEqual([args[2] for args, _ in calls if args[:2] == ['rollout', 'restart']],
                         ['deployment/nico-api', 'deployment/nico-dhcp'])
        self.assertTrue(any(args[:3] == ['rollout', 'status', 'deployment/nico-dhcp'] for args, _ in calls))
        calls = self.run_helper(stress=True, dhcp_valid=False)
        self.assertFalse(any(args[0] in ('patch', 'rollout') for args, _ in calls))

    def test_without_dataset_proxy_leaves_site_configuration_untouched(self):
        calls = self.run_helper(proxy=False)
        self.assertFalse(any('nico-api-site-config-files' in args or args[0] == 'patch'
                             or args[:2] == ['rollout', 'restart'] for args, _ in calls))


if __name__ == "__main__":
    unittest.main()
