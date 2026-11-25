# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import copy
import importlib.util
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch
sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location('schema', Path(__file__).with_name('kamaji-datastore-schema.py'))
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)

def fixture():
    old = {'kind': 'CustomResourceDefinition', 'metadata': {'name': module.NAME, 'uid': 'old-uid', 'resourceVersion': '7'}, 'spec': {'group': 'kamaji.clastix.io', 'conversion': {'strategy': 'None'}, 'versions': [{'name': 'v1alpha1', 'storage': True, 'served': True, 'schema': {'openAPIV3Schema': {'properties': {'spec': {'preserved': True}, 'status': {'type': 'object', 'properties': {'usedBy': {'type': 'array'}}}}}}}]}}
    selected = copy.deepcopy(old)
    selected['spec']['versions'][0]['schema']['openAPIV3Schema']['properties']['status']['properties'].update({'conditions': {'type': 'array'}, 'observedGeneration': {'type': 'integer'}, 'ready': {'type': 'boolean'}})
    return old, selected

class Tests(unittest.TestCase):
    def test_add_only_missing_status_with_identity_guards(self):
        old, selected = fixture(); before = copy.deepcopy(old)
        required, operations = module.plan(selected, old)
        self.assertTrue(required)
        self.assertEqual(operations[:2], [{'op': 'test', 'path': '/metadata/uid', 'value': 'old-uid'}, {'op': 'test', 'path': '/metadata/resourceVersion', 'value': '7'}])
        self.assertEqual({o['path'].split('/')[-1] for o in operations[2:]}, set(module.FIELDS))
        self.assertTrue(all(o['op']=='add' and '/properties/status/properties/' in o['path'] for o in operations[2:]))
        self.assertEqual(old, before)
    def test_idempotent_and_older_chart_and_fresh_install(self):
        old, selected = fixture()
        self.assertEqual(module.plan(selected, selected), (True, []))
        self.assertEqual(module.plan(old, old), (False, []))
        self.assertEqual(module.plan(selected, None), (True, []))
    def test_conflicting_field_rejected(self):
        old, selected = fixture()
        old['spec']['versions'][0]['schema']['openAPIV3Schema']['properties']['status']['properties']['ready']={'type':'string'}
        with self.assertRaisesRegex(ValueError,'conflicts'):module.plan(selected,old)
    def test_incompatible_version_rejected(self):
        old, selected = fixture();old['spec']['versions'][0]['storage']=False
        with self.assertRaisesRegex(ValueError,'storage version'):module.plan(selected,old)
    def test_incomplete_selected_schema_rejected(self):
        old, selected = fixture()
        del selected['spec']['versions'][0]['schema']['openAPIV3Schema']['properties']['status']['properties']['ready']
        with self.assertRaisesRegex(ValueError,'incomplete'):module.plan(selected,old)
    def test_dry_run_backup_and_guarded_apply(self):
        old, selected = fixture()
        with tempfile.TemporaryDirectory() as tmp:
            directory=Path(tmp);(directory/'kamaji.clastix.io_datastores.yaml').write_text(json.dumps(selected));calls=[]
            def fake(args,payload=None):calls.append((args,payload));return json.dumps(old)
            with patch.object(module,'kubectl',fake),patch.object(module.Path,'home',return_value=directory),patch.dict(os.environ,{'DANTE_KAMAJI_DATASTORE':'default'}):self.assertTrue(module.prepare(directory))
            self.assertEqual(len(calls),5);self.assertIn('--dry-run=server',calls[1][0]);self.assertNotIn('--dry-run=server',calls[2][0]);self.assertEqual(calls[1][1],calls[2][1])
            backups=list((directory/'.dante/vmaas/kamaji-crd-backups').glob('*.json'));self.assertEqual(len(backups),1);self.assertEqual(json.loads(backups[0].read_text()),old);self.assertEqual(backups[0].stat().st_mode&0o777,0o600)
            self.assertEqual(calls[4][0][0:3],['patch','datastore','default']);reconcile=json.loads(calls[4][1]);self.assertTrue(all(op['path'].startswith('/metadata/') for op in reconcile));self.assertEqual(reconcile[0]['value'],'old-uid')
    def test_failed_dry_run_prevents_write(self):
        old, selected = fixture()
        with tempfile.TemporaryDirectory() as tmp:
            directory=Path(tmp);(directory/'kamaji.clastix.io_datastores.yaml').write_text(json.dumps(selected));calls=[]
            def fake(args,payload=None):
                calls.append(args)
                if args[0]=='patch':raise RuntimeError('preflight rejected')
                return json.dumps(old)
            with patch.object(module,'kubectl',fake),self.assertRaisesRegex(RuntimeError,'preflight rejected'):module.prepare(directory)
            self.assertEqual(len(calls),2);self.assertIn('--dry-run=server',calls[-1])
if __name__=='__main__':unittest.main()
