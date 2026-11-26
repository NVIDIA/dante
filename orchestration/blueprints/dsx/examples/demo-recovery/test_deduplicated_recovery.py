# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise extraction and fail-before-replacement behavior with real tar streams."""
import hashlib,importlib.util,io,json,pathlib,tarfile,tempfile,unittest
from unittest.mock import patch

spec=importlib.util.spec_from_file_location('recovery',pathlib.Path(__file__).with_name('recovery.py'))
r=importlib.util.module_from_spec(spec);spec.loader.exec_module(r)

class DeduplicatedRecoveryTests(unittest.TestCase):
    def test_optional_update_is_checked_and_extracted_as_a_separate_archive(self):
        files = {name: 'a' * 64 for name in
                 ['recovery.py', 'profile.json', 'restic', 'repo-key', 'repository/config', 'updates.tar.zst']}
        manifest = {'schema': r.DEDUP_SCHEMA, 'sha256': files,
                    'stream': {'path': 'demo.stream', 'snapshot': 'b' * 64,
                               'bytes': 10240, 'sha256': 'c' * 64}}
        r.validate_manifest(manifest)
        with tempfile.TemporaryDirectory() as directory:
            stage = pathlib.Path(directory)
            data = io.BytesIO()
            with tarfile.open(fileobj=data, mode='w') as archive:
                entry = tarfile.TarInfo('kit/check.py')
                entry.size = 3
                archive.addfile(entry, io.BytesIO(b'new'))
            from unittest.mock import Mock
            process = Mock(stdout=io.BytesIO(data.getvalue()))
            process.wait.return_value = 0
            process.poll.return_value = 0
            with patch.object(r.subprocess, 'Popen', return_value=process) as execute, \
                 patch.object(r, 'unpack_deduplicated') as base:
                r.unpack(pathlib.Path('/bundle'), stage, [r.relative_path('kit')], 'updates.tar.zst')
            base.assert_not_called()
            self.assertEqual(execute.call_args.args[0], ['zstd', '-qdc', '/bundle/updates.tar.zst'])
            self.assertEqual((stage / 'kit/check.py').read_bytes(), b'new')

    def fixture(self,root,name='state/data',content=b'actual retained demo bytes',symlink=False):
        bundle=root/'bundle';bundle.mkdir();out=root/'stage';out.mkdir()
        data=io.BytesIO()
        with tarfile.open(fileobj=data,mode='w') as t:
            entry=tarfile.TarInfo(name);entry.size=len(content)
            if symlink:entry.type=tarfile.SYMTYPE;entry.linkname='/etc/passwd';entry.size=0
            t.addfile(entry,None if symlink else io.BytesIO(content))
        raw=data.getvalue();(bundle/'test-stream.tar').write_bytes(raw)
        exe=bundle/'restic';exe.write_text('#!/usr/bin/env python3\nimport pathlib,sys\nsys.stdout.buffer.write(pathlib.Path(__file__).with_name("test-stream.tar").read_bytes())\n');exe.chmod(0o700)
        manifest={'schema':r.DEDUP_SCHEMA,'stream':{'path':'demo.stream','snapshot':'a'*64,'bytes':len(raw),'sha256':hashlib.sha256(raw).hexdigest()}}
        (bundle/'manifest.json').write_text(json.dumps(manifest))
        return bundle,out,manifest

    def test_real_stream_roundtrip(self):
        with tempfile.TemporaryDirectory() as d:
            bundle,out,m=self.fixture(pathlib.Path(d));r.unpack(bundle,out,[r.relative_path('state')])
            self.assertEqual((out/'state/data').read_bytes(),b'actual retained demo bytes')

    def test_stream_hash_failure_never_stops_existing_demo(self):
        with tempfile.TemporaryDirectory() as d:
            root=pathlib.Path(d);bundle,out,m=self.fixture(root);demo=root/'demo';demo.mkdir();(demo/'sentinel').write_text('keep')
            m['stream']['sha256']='0'*64;m.update(host_contract={},logical_bytes=1)
            (bundle/'manifest.json').write_text(json.dumps(m));profile={'root':str(demo),'payload_paths':['state']}
            with patch.object(r,'validate_bundle',return_value=(m,profile)),patch.object(r,'owned_root',return_value=demo),patch.object(r,'host_contract',return_value={}),patch.object(r,'boot_id',return_value='unchanged'),patch.object(r,'stop_demo') as stop:
                with self.assertRaisesRegex(ValueError,'checksum mismatch'):r.restore(bundle,True)
                stop.assert_not_called()
            self.assertEqual((demo/'sentinel').read_text(),'keep')

    def test_path_escape_and_symlinks_rejected(self):
        for name,symlink in [('../outside',False),('another-payload/data',False),('state/link',True)]:
            with self.subTest(name=name),tempfile.TemporaryDirectory() as d:
                bundle,out,m=self.fixture(pathlib.Path(d),name=name,symlink=symlink)
                with self.assertRaises(ValueError):r.unpack(bundle,out,[r.relative_path('state')])
                self.assertFalse((pathlib.Path(d)/'outside').exists())

    def test_tar_padding_also_hashed(self):
        with tempfile.TemporaryDirectory() as d:
            bundle,out,m=self.fixture(pathlib.Path(d));p=bundle/'test-stream.tar';p.write_bytes(p.read_bytes()+b'unexpected trailing data')
            with self.assertRaisesRegex(ValueError,'checksum mismatch'):r.unpack(bundle,out,[r.relative_path('state')])

    def test_repository_checksum_failure_precedes_replacement(self):
        with tempfile.TemporaryDirectory() as d:
            bundle=pathlib.Path(d);required=['recovery.py','profile.json','restic','repo-key','repository/config']
            for name in required:
                p=bundle/name;p.parent.mkdir(exist_ok=True);p.write_bytes(b'corrupt')
            m={'schema':r.DEDUP_SCHEMA,'sha256':{n:'0'*64 for n in required},'stream':{'path':'demo.stream','snapshot':'a'*64,'bytes':10240,'sha256':'b'*64}}
            (bundle/'manifest.json').write_text(json.dumps(m))
            with patch.object(r,'stop_demo') as stop,self.assertRaisesRegex(ValueError,'Checksum mismatch'):r.restore(bundle,True)
            stop.assert_not_called()

if __name__=='__main__':unittest.main()
