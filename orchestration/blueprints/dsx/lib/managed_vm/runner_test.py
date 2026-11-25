# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import copy
import unittest
from runner import make_manifest, host_boot_failed, admin_projection_ready
class BootProgressTests(unittest.TestCase):
    def test_uefi_failure_does_not_confuse_pxe_fallback_with_failed_boot(self):
        self.assertFalse(host_boot_failed('PXE-E21: Remote boot cancelled.\n>>Start HTTP Boot over IPv4.'))
        self.assertFalse(host_boot_failed('Shell> chain boot.efi\n[ 0.0] Linux version 6.8'))
        self.assertTrue(host_boot_failed('UEFI Interactive Shell v2.2\n\x1b[08;01H\x1b[33mShell> \x1b[0m'))

class AdminProjectionTests(unittest.TestCase):
    def test_requires_admin_vni_not_only_a_running_dpu(self):
        from types import SimpleNamespace
        from unittest.mock import patch
        import runner
        for code, body, ready in [(1,'',False),(0,'{}',False),(0,'{"vni":0}',False),(0,'{"vni":1024574,"vrf":"tenant"}',False),(0,'{"vni":1024574,"vrf":""}',True)]:
            with self.subTest(body=body),patch.object(runner.subprocess,'run',return_value=SimpleNamespace(returncode=code,stdout=body)):
                self.assertEqual(admin_projection_ready(['vm'],'dpu'),ready)

class ManifestTests(unittest.TestCase):
    def test_isolated_group_and_identity(self):
        original={'vms': {f'nico-local-{role}-3': {'image':'cached/'+role,'nics':[{'mac':'02:00:00:03:00:04','network':'host-link-3'}],'env':{'BMC_INSTANCE_INDEX':{'value':'3'}},'power_target':'nico-local-host-3'} for role in ['host','host-bmc','dpu','dpu-bmc']}}
        before=copy.deepcopy(original)
        actual=make_manifest(original,4,8,32768)
        self.assertEqual(original,before)
        self.assertEqual(actual['name'],'nico-managed-4')
        self.assertEqual(actual['networks']['bmc-admin'],{'name':'bmc-admin','external':True})
        self.assertEqual(actual['networks']['fabric'],{'name':'fabric','external':True})
        self.assertNotIn('nico-local-host-3',actual['vms'])
        host=actual['vms']['nico-local-host-4']
        self.assertEqual((host['cpus'],host['memory_mib']),(8,32768))
        self.assertEqual(host['nics'][0],{'mac':'02:00:00:04:00:04','network':'host-link-4'})
        self.assertEqual(host['env']['BMC_INSTANCE_INDEX']['value'],'4')
        self.assertEqual(actual['vms']['nico-local-host-bmc-4']['power_target'],'nico-local-host-4')
        with self.assertRaises(ValueError):make_manifest(original,80,4,16384)

class LifecycleTests(unittest.TestCase):
    def test_registration_precedes_dpu_readiness_and_dhcp_precedes_creation(self):
        import io
        import json
        import tempfile
        from pathlib import Path
        from types import SimpleNamespace
        from unittest.mock import patch
        import runner
        for automatic, retained_drive in ((True, False), (False, False), (True, True)):
            with self.subTest(automatic=automatic, retained_drive=retained_drive), tempfile.TemporaryDirectory() as root:
                directory=Path(root)
                source={'vms':{f'nico-local-{role}-3':{'arch':'aarch64','image':'cached/'+role,'env':{},'nics':[]} for role in ['host','host-bmc','dpu','dpu-bmc']}}
                (directory/'manifest.yaml').write_text(__import__('yaml').safe_dump(source))
                (directory/'expected.json').write_text(json.dumps({'siteId':'site-a','bmcIpAddress':'192.168.50.5','defaultBmcUsername':'test','defaultBmcPassword':'test'}))
                job={'id':'testjob','name':'new-host','cpus':4,'memoryMiB':16384,'registerExpectedMachine':automatic,'status':'running'}
                conf={'job':job,'jobDirectory':root,'runtimeDirectory':root,'workingDirectory':root,'manifestFile':str(directory/'manifest.yaml'),'expectedMachineFile':str(directory/'expected.json'),'kubectlPath':'kubectl','cliNamespace':'test','cliImage':'test/image','cliSecret':'test-secret','coreAPIURL':'https://core','restURL':'http://rest'}
                if automatic:conf.update(cliCertificateKey='tls.crt',cliPrivateKeyKey='tls.key')
                calls=[];registered=False;fabric_connected=False;dpu_is_ready=False;machine_reads=0;projection_reads=0;relay_reads=0;host_reset=False;restart_reads=0
                def command(args, **_kwargs):
                    nonlocal fabric_connected, dpu_is_ready, projection_reads, relay_reads, host_reset, restart_reads
                    calls.append(args)
                    body=''
                    if 'ps' in args:body=json.dumps({'machines':[{'name':'nico-local-host-3'}]})
                    elif 'inspect' in args:
                        if host_reset:restart_reads+=1
                        body=json.dumps({'config_drive_path':'/bootstrap.img' if retained_drive else None,'runtime':{'generation':'new-boot' if restart_reads>=2 else 'old-boot','phase':'running'}})
                    elif 'logs' in args:
                        self.assertGreaterEqual(restart_reads,2,'Old UEFI console must not be read before the asynchronous restart completes')
                    elif args[:3]==['kubectl','get','deployment']:body=json.dumps({'spec':{'template':{'spec':{'containers':[{'env':[{'name':'NICO_LOCAL_MACHINE_COUNT','value':'3'}]}]}}}})
                    elif args[:3]==['kubectl','get','pods']:
                        relay_reads+=1
                        body=json.dumps({'items':[{'metadata':{'uid':'old-relay'}}] if relay_reads<=2 else [{'metadata':{'uid':'new-relay'}}]})
                    elif args[:2]==['kubectl','apply']:
                        pod=json.loads(_kwargs['input'])
                        items=pod['spec']['volumes'][0]['secret']['items']
                        self.assertEqual(items,[{'key':'tls.crt' if automatic else 'client.crt','path':'client.crt'},{'key':'tls.key' if automatic else 'client.key','path':'client.key'},{'key':'ca.crt','path':'ca.crt'}])
                    elif 'machine-interfaces' in args:body=json.dumps({'interfaces':[{'id':'interface-4','mac_address':'02:00:00:04:00:03','address':['192.168.50.9']}]})
                    elif 'stack' in args and 'validate' in args:
                        rendered=json.loads((directory/'vm.yaml').read_text())
                        self.assertEqual(rendered['vms']['nico-local-host-4']['cpus'],4)
                    elif 'stack' in args and 'up' in args:
                        self.assertGreaterEqual(relay_reads,3,'Old relay must exit before the VM can send its first DHCP packet')
                    elif 'ip' in args:body=json.dumps([{'addr_info':[{'local':'192.168.50.11'}]}])
                    elif '/run/vm-behavioral-dpu-ready' in args:
                        self.assertTrue(registered,'DPU readiness must not gate Expected Machine registration')
                        dpu_is_ready=True
                    elif '/var/lib/nico-hardware-shim/state.json' in args:
                        projection_reads+=1
                        body=json.dumps({'vni':0 if projection_reads==1 else 1024574,'vrf':''})
                    elif args[0]=='sh' and args[1].endswith('configure-admin-fabric.sh'):
                        self.assertTrue(dpu_is_ready)
                        self.assertGreaterEqual(projection_reads,2)
                        self.assertEqual(_kwargs['env']['NICO_LOCAL_HOST_NUMBERS'],'4')
                        self.assertEqual(_kwargs['env']['VM_STATE_DIR'],str(directory/'state'))
                        fabric_connected=True
                    elif 'nico-local-host-bmc-4' in args and any('/Actions/' in a for a in args):
                        self.assertTrue(fabric_connected,'Host must not boot before the admin fabric is connected')
                        host_reset=True
                    return SimpleNamespace(returncode=0,stdout=body,stderr='')
                class Response(io.BytesIO):
                    def __enter__(self):return self
                    def __exit__(self,*_):self.close()
                def rest(request, **_kwargs):
                    nonlocal registered, machine_reads
                    if request.method=='POST':
                        self.assertTrue(any('detach-config-drive' in c and c[-1]=='nico-local-host-4' for c in calls),'Bootstrap disk must be detached before registering the host')
                        data=json.loads(request.data)
                        self.assertEqual(data['fallbackDPUSerialNumbers'],['MT020000040003'])
                        self.assertEqual(data['bmcMacAddress'],'02:00:00:04:00:04')
                        self.assertEqual(data['bmcIpAddress'],'192.168.50.11')
                        registered=True;body={'id':'expected-4'}
                    elif '/expected-machine/' in request.full_url:body={'machineId':'machine-4'}
                    else:
                        machine_reads+=1
                        body={'status':'Initializing' if machine_reads==1 else 'Ready'}
                    return Response(json.dumps(body).encode())
                def sleep(_seconds):
                    status=json.loads((directory/'status.json').read_text())
                    if relay_reads==2:
                        self.assertIn('Waiting for previous DHCP relay to stop',status['message'])
                        self.assertFalse(any('stack' in c and 'up' in c for c in calls))
                    elif host_reset and restart_reads==1:
                        self.assertIn('Waiting for the BMC-requested host boot generation',status['message'])
                    elif projection_reads==1:
                        self.assertIn('Waiting for the DPU admin-network configuration',status['message'])
                        self.assertFalse(fabric_connected)
                    else:
                        self.assertIn('NICo machine is Initializing',status['message'])
                        self.assertEqual(status['machineId'],'machine-4')
                with patch.object(runner.time,'sleep',sleep),patch.object(runner.sys,'stdin',io.StringIO(json.dumps(conf))),patch.object(runner.subprocess,'run',command),patch.object(runner.urllib.request,'urlopen',rest),patch.dict(runner.os.environ,{}):
                    if retained_drive:
                        with self.assertRaises(SystemExit):runner.main()
                    else:runner.main()
                status=json.loads((directory/'status.json').read_text())
                if retained_drive:
                    self.assertEqual(status['status'],'failed')
                    self.assertIn('bootstrap disk is still attached',status['message'])
                    self.assertFalse(registered)
                    self.assertFalse(any('start' in c for c in calls))
                    continue
                self.assertEqual(status['status'],'complete')
                self.assertEqual(registered,automatic)
                self.assertEqual(fabric_connected,automatic)
                dhcp=next(i for i,c in enumerate(calls) if 'NICO_LOCAL_MACHINE_COUNT=4' in c)
                create=next(i for i,c in enumerate(calls) if 'stack' in c and 'up' in c)
                self.assertLess(dhcp,create)
                stop=next(i for i,c in enumerate(calls) if 'kill' in c)
                detach=next(i for i,c in enumerate(calls) if 'detach-config-drive' in c)
                inspect=next(i for i,c in enumerate(calls) if 'inspect' in c)
                start=next(i for i,c in enumerate(calls) if 'start' in c)
                self.assertLess(create,stop)
                self.assertLess(stop,detach)
                self.assertLess(detach,inspect)
                self.assertLess(inspect,start)
                self.assertEqual(calls[stop][-1],'nico-local-host-4')
                self.assertEqual(calls[start][-1],'nico-local-host-4')

if __name__=='__main__':unittest.main()
