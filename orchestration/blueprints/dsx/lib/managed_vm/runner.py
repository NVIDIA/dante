# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Incremental NICo VM group creation. Inputs come only from DANTE's validated job."""
import copy
import fcntl
import ipaddress
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import time
import urllib.error
import urllib.request
import yaml


def make_manifest(source, number, cpus, memory):
    numbers = sorted(int(re.fullmatch(r'nico-local-host-(\d+)', n)[1]) for n in source['vms'] if re.fullmatch(r'nico-local-host-(\d+)', n))
    if not numbers or not 1 <= number <= 79:
        raise ValueError('A managed-host template and an available slot from 1 to 79 are required')
    old = numbers[0]
    replacements = {
        f'host-link-{old}': f'host-link-{number}',
        f'02:00:00:{old:02x}:00:': f'02:00:00:{number:02x}:00:',
        f'52:54:00:20:00:{20+old:02d}': f'52:54:00:20:00:{20+number:02d}',
        f'52:54:00:21:00:{20+old:02d}': f'52:54:00:21:00:{20+number:02d}',
        f'10.120.0.{20+old}/': f'10.120.0.{20+number}/',
        f'MT020000{old:02d}0003': f'MT020000{number:02d}0003',
        f'020000{old:02d}0004': f'020000{number:02d}0004',
    }
    roles = ['host', 'host-bmc', 'dpu', 'dpu-bmc']
    for role in roles:
        replacements[f'nico-local-{role}-{old}'] = f'nico-local-{role}-{number}'
    def replace(value):
        if isinstance(value, dict):
            return {k: replace(v) for k, v in value.items()}
        if isinstance(value, list):
            return [replace(v) for v in value]
        if isinstance(value, str):
            for before, after in replacements.items():
                value = value.replace(before, after)
        return value
    result = {'name': f'nico-managed-{number}', 'images': {}, 'networks': {
        'bmc-admin': {'name': 'bmc-admin', 'external': True}, 'fabric': {'name': 'fabric', 'external': True},
        f'host-link-{number}': {'mtu': 1500}}, 'vms': {}}
    for role in roles:
        vm = replace(copy.deepcopy(source['vms'][f'nico-local-{role}-{old}']))
        if 'BMC_INSTANCE_INDEX' in vm.get('env', {}):
            vm['env']['BMC_INSTANCE_INDEX'] = {'value': str(number)}
        result['vms'][f'nico-local-{role}-{number}'] = vm
    host = result['vms'][f'nico-local-host-{number}']
    host['cpus'], host['memory_mib'] = cpus, memory
    return result


def host_boot_failed(console):
    # VM logs belong to the current boot generation. UEFI's shell prompt means
    # every configured boot path was exhausted; DHCP success alone is insufficient.
    plain = re.sub(r'\x1b\[[0-?]*[ -/]*[@-~]', '', console)
    return plain.rstrip().endswith('Shell>')


def admin_projection_ready(vm, dpu):
    try:
        result = subprocess.run(vm+['shell',dpu,'--','sudo','-n','cat','/var/lib/nico-hardware-shim/state.json'], text=True, capture_output=True, timeout=15)
        if result.returncode:
            return False
        projection = json.loads(result.stdout)
        vni = projection.get('vni')
        return isinstance(vni, int) and 0 < vni <= 16777215 and projection.get('vrf') in (None, '')
    except (subprocess.TimeoutExpired, ValueError, AttributeError):
        return False


def main():
    conf = json.loads(sys.stdin.read())
    os.environ['XDG_RUNTIME_DIR'] = conf['runtimeDirectory']
    job = conf['job']
    directory = Path(conf['jobDirectory'])
    status_file = directory / 'status.json'
    def save(stage, message, **fields):
        job.update(stage=stage, message=message, updatedAt=time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime()), **fields)
        temp = status_file.with_suffix('.tmp')
        temp.write_text(json.dumps(job))
        os.chmod(temp, 0o600)
        temp.replace(status_file)
    def run(args, label, timeout=60, stdin=None, env=None):
        result = subprocess.run(args, input=stdin, text=True, capture_output=True, timeout=timeout, env=env)
        if result.returncode:
            # Command output stays in the server's private job log, never in API responses.
            print(label + ': ' + result.stderr[-6000:], file=sys.stderr, flush=True)
            raise RuntimeError(label + f' failed (exit {result.returncode})')
        return result.stdout
    vm = [str(Path(conf['workingDirectory'])/'bin/vm'), '--state-dir', str(Path(conf['workingDirectory'])/'state')]
    kube = [conf['kubectlPath']]
    if conf.get('kubeconfigPath'):
        kube += ['--kubeconfig', conf['kubeconfigPath']]
    pod = 'dante-managed-' + job['id'][:12]
    namespace = conf['cliNamespace']
    cli = kube + ['exec', '-n', namespace, pod, '--', '/opt/carbide/nico-admin-cli']
    def core(args):
        return run(cli + args, 'NICo Core request')
    def rest(method, path, body=None):
        request = urllib.request.Request(conf['restURL'] + path, data=None if body is None else json.dumps(body).encode(), method=method, headers={'Content-Type': 'application/json'})
        try:
            with urllib.request.urlopen(request, timeout=30) as response:
                return json.load(response)
        except urllib.error.HTTPError as error:
            raise RuntimeError(f'NICo REST {method} {path.split("?")[0]} returned HTTP {error.code}') from None
    def poll(stage, message, check, seconds=300):
        deadline = time.monotonic() + seconds
        attempts = 0
        while time.monotonic() < deadline:
            attempts += 1
            before = job.get('updatedAt'), job.get('message')
            value = check()
            if value:
                return value
            if (job.get('updatedAt'), job.get('message')) == before:
                save(stage, message, attempts=attempts)
            time.sleep(3)
        raise RuntimeError(message + ' Timed out; existing VMs were preserved. Inspect the job before creating another.')
    created_pod = False
    lock = None
    try:
        if job.get('expectedMachineId'):
            # A successful registration receipt permits observation only.
            # Never replay creation, power actions or a registration POST here.
            number = job.get('number')
            if type(number) is not int or not 1 <= number <= 79:
                raise RuntimeError('Registered job has no valid VM identity')
            host = f'nico-local-host-{number}'
            if job.get('hostName') != host or job.get('stack') != f'nico-managed-{number}':
                raise RuntimeError('Registered job VM identity does not match its reserved group')
            machine = json.loads(run(vm + ['inspect', host], 'Verify registered VM identity'))
            if machine.get('name') != host or machine.get('stack') != job['stack']:
                raise RuntimeError('Registered VM is missing or belongs to another stack')
            draft = json.loads((directory/'expected-machine.json').read_text())
            expected = rest('GET', '/expected-machine/' + job['expectedMachineId'])
            for key in ('siteId', 'chassisSerialNumber', 'bmcMacAddress'):
                if not draft.get(key) or str(expected.get(key, '')).lower() != str(draft[key]).lower():
                    raise RuntimeError('Registered Expected Machine no longer matches the saved VM identity')
            def observe_registered():
                expected = rest('GET', '/expected-machine/' + job['expectedMachineId'])
                if not expected.get('machineId'):
                    return False
                machine = rest('GET', '/machine/' + expected['machineId'] + '?includeMetadata=true')
                if machine.get('siteId') != draft['siteId'] or machine.get('serialNumber') != draft['chassisSerialNumber']:
                    raise RuntimeError('Discovered Machine does not match the registered Site and chassis identity')
                state = machine.get('status', 'Unknown')
                save('Discovering', f'NICo machine is {state}. Waiting for Ready or Reset.', machineId=machine['id'], machineStatus=state)
                if state == 'Error':
                    raise RuntimeError('NICo reported a machine error. Open onboarding for lifecycle details.')
                return state in ('Ready', 'Reset')
            poll('Discovering', 'Observing the existing registration; no VM or registration action is replayed.', observe_registered, 1200)
            save('Complete', 'VM is discovered and ready to associate with an Instance Type.', status='complete')
            return
        lock = open(Path(conf['workingDirectory'])/'managed-vm-create.lock', 'a')
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        save('Preparing', 'Checking cached images and reserving a unique VM identity.')
        source = yaml.safe_load(Path(conf['manifestFile']).read_text())
        if any(name.startswith('nico-local-dpf-') for name in source.get('vms', {})):
            # The Visualizer refuses this at startup; repeat it before any VM work.
            raise RuntimeError('Managed VM creation does not support the DPF lab: its DPUs do not run the NVUE DPU shim that this flow waits on.')
        current = json.loads(run(vm + ['ps', '--format', 'json'], 'Read VM inventory'))['machines']
        used = [int(m['name'].rsplit('-', 1)[1]) for m in current if re.fullmatch(r'nico-local-(?:host|dpu)(?:-bmc)?-\d+', m['name'])]
        used += [int(re.fullmatch(r'nico-local-host-(\d+)', n)[1]) for n in source['vms'] if re.fullmatch(r'nico-local-host-(\d+)', n)]
        number = job.get('number') or max(used, default=0) + 1
        manifest = make_manifest(source, number, job['cpus'], job['memoryMiB'])
        host, dpu = f'nico-local-host-{number}', f'nico-local-dpu-{number}'
        template = json.loads(Path(conf['expectedMachineFile']).read_text())
        for image in {v['image'] for v in manifest['vms'].values()}:
            run(vm + ['image', 'layers', image], 'Verify cached VM image')
        path = directory/'vm.yaml'
        # JSON is valid YAML and preserves numeric-looking serials as strings
        # across PyYAML (YAML 1.1) and the VM runtime's YAML 1.2 decoder.
        path.write_text(json.dumps(manifest, indent=2))
        os.chmod(path, 0o600)
        run(vm + ['stack', '-f', str(path), 'validate'], 'Validate VM group')
        if manifest['vms'][dpu].get('arch') != 'aarch64':
            raise RuntimeError('This managed VM launcher requires an ARM64 managed-host template')
        relay = json.loads(run(kube+['get','deployment','-n','nico-system','nico-local-dhcp-relay','-o','json'], 'Read VM DHCP topology'))
        counts = [int(e['value']) for c in relay['spec']['template']['spec']['containers'] for e in c.get('env',[]) if e['name']=='NICO_LOCAL_MACHINE_COUNT']
        if not counts:
            raise RuntimeError('The NICo DHCP relay does not declare its managed VM capacity')
        def relay_pods():
            return json.loads(run(kube+['get','pods','-n','nico-system','-l','app.kubernetes.io/name=nico-local-dhcp-relay','-o','json'], 'Read DHCP relay processes'))['items']
        previous_relays = set()
        if min(counts) < number:
            previous_relays = {p['metadata']['uid'] for p in relay_pods()}
            save('Preparing', 'Extending DHCP classification for the new host and DPU.')
            run(kube+['set','env','deployment/nico-local-dhcp-relay','-n','nico-system',f'NICO_LOCAL_MACHINE_COUNT={max(number,max(counts))}'], 'Extend VM DHCP topology')
            run(kube+['rollout','status','deployment/nico-local-dhcp-relay','-n','nico-system','--timeout=90s'], 'Wait for VM DHCP topology',timeout=100)
        # RollingUpdate can report success while the old relay still serves
        # DHCP during its termination grace period. Both share the same IP.
        # A single reply from the old capacity permanently misclassifies a MAC.
        poll('Preparing', 'Waiting for previous DHCP relay to stop.', lambda: not any(p['metadata']['uid'] in previous_relays or p['metadata'].get('deletionTimestamp') for p in relay_pods()), 90)
        save('Creating VMs', 'Creating one host, one DPU and their BMCs from cached images.', hostName=host, stack=manifest['name'], number=number)
        run(vm + ['stack', '-f', str(path), 'up'], 'Create managed VM group', timeout=180)
        # The blank host needs no bootstrap cloud-init. Leaving this drive
        # attached makes the tenant OS ignore NICo's cloud-init and SSH keys.
        save('Preparing host', 'Removing the bootstrap disk so tenant provisioning uses NICo cloud-init.')
        run(vm + ['kill', host], 'Stop blank host before detaching bootstrap disk')
        run(vm + ['machine', 'detach-config-drive', host], 'Detach host bootstrap disk')
        if json.loads(run(vm + ['inspect', host], 'Verify host bootstrap disk is detached')).get('config_drive_path'):
            raise RuntimeError('Host bootstrap disk is still attached; refusing tenant discovery.')
        run(vm + ['start', host], 'Start blank host without bootstrap disk')
        fcntl.flock(lock, fcntl.LOCK_UN)
        lock.close()
        save('Preparing boot', 'Preparing the DPU boot path and waiting for its NICo interface.')
        helper = {'apiVersion':'v1','kind':'Pod','metadata':{'name':pod,'namespace':namespace,'labels':{'app':'dante-managed-vm'}},'spec':{'restartPolicy':'Never','activeDeadlineSeconds':1800,'containers':[{'name':'cli','image':conf['cliImage'],'imagePullPolicy':'IfNotPresent','command':['sleep','1800'],'env':[{'name':'API_URL','value':conf['coreAPIURL']},{'name':'CLIENT_CERT_PATH','value':'/mtls/client.crt'},{'name':'CLIENT_KEY_PATH','value':'/mtls/client.key'},{'name':'ROOT_CA_PATH','value':'/mtls/ca.crt'}],'volumeMounts':[{'name':'mtls','mountPath':'/mtls','readOnly':True}]}],'volumes':[{'name':'mtls','secret':{'secretName':conf['cliSecret'],'defaultMode':256,'items':[{'key':conf.get('cliCertificateKey') or 'client.crt','path':'client.crt'},{'key':conf.get('cliPrivateKeyKey') or 'client.key','path':'client.key'},{'key':'ca.crt','path':'ca.crt'}]}}]}}
        run(kube+['apply','-f','-'], 'Start NICo boot helper', stdin=json.dumps(helper)); created_pod = True
        run(kube+['wait','-n',namespace,'--for=condition=Ready','pod/'+pod,'--timeout=90s'], 'Wait for NICo boot helper', timeout=100)
        mac = f'02:00:00:{number:02x}:00:03'
        interface = poll('Preparing boot', 'Waiting for the new DPU DHCP registration.', lambda: next((i for i in json.loads(core(['--format','json','machine-interfaces','show']))['interfaces'] if i['mac_address']==mac), None))
        # New managed DPU OOB interfaces are predicted on Core's underlay.
        # DPU_ADMIN_CIDR describes the route to management services, not this lease.
        if not any(ipaddress.ip_address(a) in ipaddress.ip_network('192.168.50.0/24') for a in interface.get('address', [])):
            raise RuntimeError('The new DPU received a lease outside its underlay subnet. Check DHCP relay classification before enrollment.')
        script = 'chain ${base-url}/internal/aarch64/nico-local-dpu-imager.efi loglevel=7 console=tty0 console=ttyAMA0\n'
        if manifest['vms'][dpu].get('arch') != 'aarch64':
            raise RuntimeError('This managed VM launcher requires an ARM64 managed-host template')
        run(kube+['exec','-i','-n',namespace,pod,'--','tee','/tmp/dpu.ipxe'], 'Prepare DPU boot override', stdin=script)
        core(['boot-override','set',interface['id'],'--custom-pxe','/tmp/dpu.ipxe'])
        def redfish(machine, system, action, body):
            return run(vm+['shell',machine,'--','curl','--fail','--silent','--show-error','--insecure','--header','Content-Type: application/json','--request', 'POST' if action.startswith('/Actions/') else 'PATCH','--data',json.dumps(body),f'https://127.0.0.1:8443/redfish/v1/Systems/{system}'+action], 'Configure VM boot', timeout=30)
        poll('Preparing boot','Waiting for the DPU BMC.',lambda: bmc_ready(vm, f'nico-local-dpu-bmc-{number}'), 600)
        redfish(f'nico-local-dpu-bmc-{number}', 'Bluefield', '', {'Boot':{'BootSourceOverrideEnabled':'Once','BootSourceOverrideTarget':'Pxe'}})
        redfish(f'nico-local-dpu-bmc-{number}', 'Bluefield', '/Actions/ComputerSystem.Reset', {'ResetType':'ForceRestart'})
        save('Booting DPU', 'The DPU installer is running. Waiting for its managed operating system.')
        def dpu_ready():
            try:
                result = subprocess.run(vm+['shell',dpu,'--','test','-f','/run/vm-behavioral-dpu-ready'], capture_output=True, timeout=15)
                return result.returncode == 0
            except subprocess.TimeoutExpired:
                return False
        poll('Preparing host','Waiting for the host BMC.',lambda: bmc_ready(vm, f'nico-local-host-bmc-{number}'), 600)
        template.update(name=job['name'], bmcMacAddress=f'02:00:00:{number:02x}:00:04', chassisSerialNumber=f'020000{number:02d}0004', fallbackDPUSerialNumbers=[f'MT020000{number:02d}0003'])
        addresses=json.loads(run(vm+['shell',f'nico-local-host-bmc-{number}','--','ip','-j','-4','addr'], 'Read BMC address'))
        network=ipaddress.ip_network(template['bmcIpAddress']+'/24', strict=False)
        template['bmcIpAddress']=next(a['local'] for i in addresses for a in i.get('addr_info',[]) if ipaddress.ip_address(a['local']) in network)
        draft=directory/'expected-machine.json';draft.write_text(json.dumps(template));os.chmod(draft,0o600)
        save('VM created', 'VM group is running.', bmcIpAddress=template['bmcIpAddress'])
        if not job['registerExpectedMachine']:
            save('Complete','VM group created. Add its Expected Machine in NICo to authorize discovery.',status='complete')
            return
        save('Registering', 'Adding the new VM to NICo Expected Machines through REST.', registrationAttempted=True)
        expected=rest('POST','/expected-machine',template)
        if not isinstance(expected,dict) or not expected.get('id'):
            raise RuntimeError('NICo returned an invalid Expected Machine response')
        save('Discovering','Expected Machine registered. Waiting for Scout discovery.',expectedMachineId=expected['id'])
        poll('Booting DPU', 'Expected Machine registered. Waiting for DPU enrollment and network services.', dpu_ready, 600)
        save('Preparing host', 'Connecting the DPU admin network to the boot server.')
        fabric_env = dict(os.environ, VM_BIN=vm[0], VM_STATE_DIR=vm[2], KUBECTL_BIN=conf['kubectlPath'], NICO_LOCAL_HOST_NUMBERS=str(number))
        if conf.get('kubeconfigPath'):
            fabric_env['KUBECONFIG'] = conf['kubeconfigPath']
        def connect_fabric():
            if not admin_projection_ready(vm, dpu):
                return False
            try:
                run(['sh', str(directory/'configure-admin-fabric.sh')], 'Connect VM admin network', timeout=180, env=fabric_env)
            except (RuntimeError, subprocess.TimeoutExpired):
                # NICo may reboot/reimage the DPU between the readiness probe
                # and fabric setup. Retry only while its projection is absent.
                if not admin_projection_ready(vm, dpu):
                    return False
                raise
            return True
        poll('Preparing host', 'Waiting for the DPU admin-network configuration before host boot.', connect_fabric, 600)
        before_boot = json.loads(run(vm + ['inspect', host], 'Read host boot identity')).get('runtime', {}).get('generation')
        redfish(f'nico-local-host-bmc-{number}', '1', '/settings', {'Boot':{'BootSourceOverrideEnabled':'Once','BootSourceOverrideTarget':'Pxe'}})
        redfish(f'nico-local-host-bmc-{number}', '1', '/Actions/ComputerSystem.Reset', {'ResetType':'ForceRestart'})
        def restarted():
            runtime = json.loads(run(vm + ['inspect', host], 'Observe asynchronous host restart')).get('runtime') or {}
            return runtime.get('phase') == 'running' and runtime.get('generation') and runtime['generation'] != before_boot
        poll('Preparing host', 'Waiting for the BMC-requested host boot generation.', restarted, 120)
        def discovered():
            console = run(vm+['logs',host], 'Read host boot progress')
            if host_boot_failed(console):
                raise RuntimeError('Host network boot failed and reached the UEFI shell. Inspect the DPU admin fabric and boot-server connectivity.')
            e=rest('GET','/expected-machine/'+expected['id'])
            mid=e.get('machineId')
            if not mid:return False
            m=rest('GET','/machine/'+mid+'?includeMetadata=true')
            state=m.get('status','Unknown')
            save('Discovering',f'NICo machine is {state}. Waiting for Ready or Reset.',machineId=mid,machineStatus=state)
            if state == 'Error':raise RuntimeError('NICo reported a machine error. Open onboarding for lifecycle details.')
            return state in ('Ready','Reset')
        poll('Discovering','Expected Machine registered. Waiting for Scout discovery and NICo readiness.',discovered,1200)
        save('Complete','VM is discovered and ready to associate with an Instance Type.',status='complete')
    except Exception as error:
        save('Needs attention', str(error) if isinstance(error,(RuntimeError,ValueError)) else 'VM creation could not finish. Inspect the private server job log.',status='failed')
        print(type(error).__name__+': '+str(error),file=sys.stderr,flush=True)
        sys.exit(1)
    finally:
        if lock is not None and not lock.closed:
            lock.close()
        if created_pod:
            subprocess.run(kube+['delete','pod','-n',namespace,pod,'--ignore-not-found','--wait=false'],capture_output=True,timeout=30)


def bmc_ready(vm, name):
    try:
        return subprocess.run(vm+['shell',name,'--','curl','--fail','--silent','--insecure','https://127.0.0.1:8443/redfish/v1/Systems'],capture_output=True,timeout=15).returncode == 0
    except subprocess.TimeoutExpired:
        return False

if __name__ == '__main__':
    main()
