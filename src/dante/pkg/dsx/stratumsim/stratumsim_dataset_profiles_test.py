# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import unittest
import tomllib
from stratumsim_dataset_profiles import LAB_RMS_URL, RMS_RECEIPT, merge_profiles, reconcile_lab_rms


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
        for key, value in {'machines_created_per_run': 200,
                           'switches_created_per_run': 90,
                           'power_shelves_created_per_run': 32}.items():
            self.assertEqual(parsed['site_explorer'][key], value)
        self.assertEqual(parsed['site_explorer']['run_interval'], '30s')
        self.assertEqual(parsed['site_explorer']['concurrent_explorations'], 100)
        self.assertEqual(parsed['machine_state_controller'], {'max_concurrency': 10})
        self.assertEqual(merge_profiles(merged, {}, proxy), merged)


if __name__ == "__main__":
    unittest.main()
