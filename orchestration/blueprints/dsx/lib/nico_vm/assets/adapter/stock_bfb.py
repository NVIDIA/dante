#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Adapt pinned stock-BFB inputs to DANTE's existing NICo control plane."""
import base64
import gzip
import importlib.util
import json
from pathlib import Path
import re
import shlex
import shutil
import subprocess
import sys
import tempfile

import yaml

sys.dont_write_bytecode = True

SYSROOT_REQUEUE_FAILURE = ('DANTE_SYSROOT_REQUEUE_INSTALL_FAILED: continuing the BFB install '
                           'without the initramfs root-mount recovery unit')


def load(path):
    spec = importlib.util.spec_from_file_location(path.stem.replace('-', '_'), path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def replace_once(text, before, after):
    if text.count(before) != 1:
        raise ValueError(f'stock BFB source contract changed: {before!r}')
    return text.replace(before, after)


def boot_diagnostics(config):
    enabled = config.get('dpu_boot_diagnostics', False)
    if type(enabled) is not bool:
        raise ValueError('dpu_boot_diagnostics must be a boolean')
    return enabled


def installed_os_command(name, on_failure=None):
    """Return a bf.cfg command that runs one adapter script in the installed OS.

    By default a failure fails the install hook. With on_failure, the hook
    writes that message to stderr and continues; use it for a script whose
    result the installed OS can boot without.
    """
    script = Path(__file__).with_name(name).read_bytes()
    payload = base64.b64encode(gzip.compress(script, mtime=0)).decode()
    command = ("  printf '%s' " + payload + " | base64 -d | "
               "chroot /mnt /bin/bash -o pipefail -c '/usr/bin/gzip -d | /bin/bash -e'")
    if on_failure is None:
        return command + " || return\n"
    return command + " || echo " + shlex.quote(on_failure) + " >&2\n"


def mctp_enabled(config):
    board = config.get('dpu_bmc') or {}
    if not any(board.get(name) for name in ('firmware', 'rshim_image', 'mctp_image')):
        return False
    image = board.get('mctp_image', '')
    if not isinstance(image, str) or not re.fullmatch(r'[^\s@]+@sha256:[0-9a-f]{64}', image):
        raise ValueError('stock DPU BMCs require dpu_bmc.mctp_image to name a digest-pinned BlueField MCTP package')
    if not board.get('firmware') or not board.get('rshim_image'):
        raise ValueError('dpu_bmc.mctp_image requires firmware and rshim_image')
    return True


def prepare_flavor(source, diagnostics=False, public_key=None, stack=None):
    """Build the NICo flavor from DANTE's topology and DSX board configuration."""
    example = source / 'examples/nico-local-dpf'
    if stack is None:
        stack = yaml.safe_load((example / 'vm.yaml').read_text())
    flavor = yaml.safe_load((example / 'flavors/doca-on-v1.yaml').read_text())['spec']
    board = load(source / 'platform/dpf-bfcfg/make-bfcfg-suffix.py')
    machines = {}
    for index in range(1, 4):
        name = f'nico-local-dpf-dpu-{index}'
        nics = [dict(nic) for nic in stack['vms'][name]['nics']]
        if len(nics) != 5 or nics[-1]['network'] != f'nico-local-dpf-tmfifo-{index}':
            raise ValueError('missing DPU RShim network for ' + name)
        nics[-1]['network'] = name + '-tmfifo'
        machines[name] = dict(image=board.DPU_IMAGE, nics=nics)
    commands = installed_os_command('install-sysroot-requeue.sh', SYSROOT_REQUEUE_FAILURE)
    if diagnostics:
        commands += installed_os_command('install-udev-capture.sh')
    hook = board.suffix({'vms': machines}, public_key, before_grub=commands)
    flavor['bfcfgParameters'] = ['UPDATE_DPU_OS=yes', hook]
    flavor['grub']['kernelParameters'].append('default_hugepagesz=2M')
    if not diagnostics:
        return flavor
    parameters = flavor['grub']['kernelParameters']
    # Keep diagnostic access available if initramfs never reaches the disk OS.
    # The rd. prefix limits the serial root shell to the initramfs boot phase.
    # The optional dracut command-line prompt takes the same controlling TTY
    # even when rd.cmdline=ask is absent; do not let it wait behind the shell.
    for parameter in ('rd.debug', 'rd.udev.log_level=debug', 'systemd.log_level=debug',
                      'systemd.log_target=console', 'log_buf_len=16M',
                      'rd.systemd.debug_shell=ttyAMA0',
                      'rd.systemd.mask=dracut-cmdline-ask.service'):
        if parameter not in parameters:
            parameters.append(parameter)
    return flavor


def prepare(source, runtime, stack, config, flavor_path):
    pin_path = source / 'dante/stock-bfb.json'
    pin = json.loads(pin_path.read_text())
    dpu_memory = config.get('dpu_memory_mib', 12288)
    if type(dpu_memory) is not int or dpu_memory <= 0:
        raise ValueError('stock BFB dpu_memory_mib must be a positive integer')
    bmc = source / 'examples/nico-local/bmc'
    rshim_inputs = bmc / 'rshim'
    rshim_inputs.mkdir(exist_ok=True)
    shutil.copyfile(source / 'dante/install-bmc-rshim.sh', rshim_inputs / 'install-bmc-rshim.sh')
    shutil.copytree(source / 'devices/rshim/guest', rshim_inputs / 'guest', dirs_exist_ok=True)
    shutil.copyfile(pin_path, rshim_inputs / 'stock-bfb.json')
    recipe_path = bmc / 'Image.pkr.hcl'
    recipe = recipe_path.read_text()
    recipe = replace_once(recipe, '  sources = ["source.qemu.bmc"]', '''  sources = ["source.qemu.bmc"]
  provisioner "file" {
    source = "rshim"
    destination = "/tmp/rshim-install"
  }
  provisioner "file" {
    source = "dante-rshim-bmc-proxy"
    destination = "/tmp/dante-rshim-bmc-proxy"
    generated = true
  }
  provisioner "file" {
    source = "run-rshim-proxy.sh"
    destination = "/tmp/run-rshim-proxy.sh"
  }
  provisioner "file" {
    source = "vm-nico-rshim-proxy.service"
    destination = "/tmp/vm-nico-rshim-proxy.service"
  }
  provisioner "shell" {
    inline = [
      "sudo cloud-init status --wait",
      "sudo install -d -m 0755 /usr/local/libexec",
      "sudo bash /tmp/rshim-install/install-bmc-rshim.sh",
      "sudo install -m 0755 /tmp/dante-rshim-bmc-proxy /usr/local/libexec/nico-local-bmc-proxy",
      "sudo install -m 0755 /tmp/run-rshim-proxy.sh /usr/local/libexec/run-rshim-proxy",
      "sudo install -m 0644 /tmp/vm-nico-rshim-proxy.service /etc/systemd/system/vm-nico-rshim-proxy.service"
    ]
  }''')
    recipe = replace_once(recipe, 'default = "4.13.2-12-g943a91640d"',
                          'default = ' + json.dumps(pin['versions']['uefi']))
    recipe_path.write_text(recipe)
    (bmc / 'run-rshim-proxy.sh').write_text('''#!/usr/bin/env bash
set -euo pipefail
state=/var/lib/dsx-dpf-install
install -d -m 0700 "$state"
digest=$(jq -er .sha256 /usr/share/nico-local/rshim/stock-bfb.json)
server=$(cat /var/lib/nico-bmc/tls/server-name)
jq -n --arg digest "$digest" --arg name "$server" --arg dir "$state" '
  {stateDir:$dir, mediaListen:"127.0.0.1:18081", mediaClients:["127.0.0.1/32"],
   stockInstall:{inGuest:true,bfb:($dir+"/stock.bfb"),bfbSha256:$digest,bfcfgSuffix:"/dev/null"},
   bmcs:[{name:"controller",address:"127.0.0.1",listen:":443",
          upstreamCA:"/var/lib/nico-bmc/tls/tls.crt",upstreamServerName:$name}]}' > "$state/config.json"
exec /usr/local/libexec/nico-local-bmc-proxy "$state/config.json"
''')
    (bmc / 'vm-nico-rshim-proxy.service').write_text('''[Unit]
Description=NICo stock BFB installation through RShim
After=vm-nico-bmc.service nico-local-rshim.service
Requires=vm-nico-bmc.service nico-local-rshim.service
[Service]
ExecStart=/usr/local/libexec/run-rshim-proxy
Restart=on-failure
RestartSec=2s
[Install]
WantedBy=multi-user.target
''')
    first_boot = bmc / 'first-boot.sh'
    text = first_boot.read_text()
    text = replace_once(text, '  [ "$candidate" != lo ] || continue',
                        '  [ "$candidate" != lo ] || continue\n  [ "$candidate" != tmfifo_net0 ] || continue')
    text += '''
[ "$BMC_MACHINE_ROLE" = dpu ] || exit 0
systemctl enable --now nico-local-rshim.service
timeout 60s sh -c 'until test -c /dev/rshim0/boot; do sleep 1; done'
systemctl enable --now vm-nico-rshim-proxy.service
'''
    first_boot.write_text(text)
    board_config = config.get('dpu_bmc')
    board = None
    if board_config is not None:
        # Board-capable vmctl derives NIC capacity from its PCI topology.
        stack['vms']['nico-local-dpf-tor'].pop('max_nic_slots', None)
        board = load(source / 'dante/stock_dpu_bmc.py')
    for number in range(1, 4):
        name = f'rshim-{number}'
        network = f'nico-local-dpf-tmfifo-{number}'
        stack['networks'][network] = {'mtu': 1500}
        dpu = stack['vms'][f'nico-local-dpf-dpu-{number}']
        dpu['devices']['rshim'] = {'source': name, 'port': 'chip'}
        dpu['nics'].append({'network': network, 'mac': '02:00:00:00:00:01'})
        dpu['memory_mib'] = dpu_memory
        if board:
            board.attach(stack, runtime, board_config, number, network, pin["versions"])
            continue
        stack['devices'][name] = {'build': str(source / 'devices/rshim')}
        bmc_vm = stack['vms'][f'nico-local-dpf-dpu-bmc-{number}']
        if bmc_vm.get('arch', 'host') not in ('aarch64', 'arm64', 'host'):
            raise ValueError('stock BFB provisioning requires native ARM64 KVM')
        bmc_vm.setdefault('devices', {})['rshim'] = {
            'source': name, 'port': 'host', 'pci_address': '0000:08:00.0', 'network': network}
        bmc_vm['memory_mib'] = max(bmc_vm.get('memory_mib', 0), 2048)
        bmc_vm['machine_type'] = 'virt,iommu=smmuv3'
        bmc_vm['env'].update({key: {'value': value} for key, value in {
            'BMC_PORT': '8443',
            'BMC_DPU_BSP_FIRMWARE': pin['versions']['bsp'],
            'BMC_DPU_UEFI_FIRMWARE': pin['versions']['uefi'],
        }.items()})


    mctp_enabled(config)
    flavor = prepare_flavor(source, boot_diagnostics(config), stack=stack)
    flavor_path.write_text(json.dumps(flavor) + '\n')


def installed_dpu_public_key(runtime, state, vm):
    cli = [str(vm), '--state-dir', str(state)]
    commands = subprocess.check_output([*cli, 'stack', '--help'], text=True)
    if not any(line.split()[:1] == ['identity'] for line in commands.splitlines()):
        # The bundled vmctl predates per-stack identities.
        public_key = state / 'ssh/identity.pub'
        if not public_key.is_file():
            raise ValueError('build a managed image before authorizing the installed DPU public key')
        return public_key.read_text()

    source = runtime / 'source'
    stack = yaml.safe_load((source / 'examples/nico-local-dpf/vm.yaml').read_text())
    name = stack['name']
    manifest = runtime / 'identity-stack.yaml'
    registrations = json.loads(subprocess.check_output([*cli, 'stack', 'list', '--format', 'json']))
    for entry in registrations:
        registration = entry.get('registration') or {}
        if registration.get('name') == name:
            if registration.get('source') not in (str(manifest), str(runtime / 'launch-vm.yaml')):
                raise ValueError(f'refusing to use unrelated stack registration for {name}')
            break
    else:
        # Format 0.1 supports image-only stacks. Bind the identity using the
        # installed target image before DPF consumes the flavor or any guest boots.
        tag = 'nico-local-dpf/dpu-target'
        subprocess.run([*cli, 'image', 'inspect', tag], check=True, stdout=subprocess.DEVNULL)
        manifest.write_text(yaml.safe_dump({
            'version': '0.1', 'name': name,
            'images': {tag: {'build': str(source / 'examples/nico-local-dpf/dpu-target')}},
        }))
        subprocess.run([*cli, 'stack', 'up', '-f', str(manifest)], check=True)
    return subprocess.check_output([*cli, 'stack', 'identity', '--public', name], text=True)


def authorize(runtime):
    source = runtime / 'source'
    config = json.loads((runtime / 'config.json').read_text())
    working = Path(config['working_directory'])
    public_key = installed_dpu_public_key(runtime, working / 'state', working / 'bin/vm')
    path = runtime / 'native-doca-spec.json'
    mctp_enabled(config)
    flavor = prepare_flavor(source, boot_diagnostics(config), public_key)
    # Match the deployment registry rather than the standalone example's default.
    text = json.dumps(flavor).replace('192.168.50.250:32000/nico',
                                     '192.168.50.250:32000/' + config['registry'].split('/', 1)[1])
    with tempfile.NamedTemporaryFile(mode='w', dir=runtime, delete=False) as output:
        output.write(text + '\n')
    Path(output.name).replace(path)


def publish(runtime, bfb):
    source = runtime / 'source'
    pin = json.loads((source / 'dante/stock-bfb.json').read_text())
    publisher = load(source / 'dante/bfb_media.py')
    host = runtime / 'inputs/host-image.vmi'
    with host.open('rb') as stream:
        zstd_export = stream.read(4) == bytes.fromhex('28 b5 2f fd')
    if not zstd_export:
        publisher.publish(bfb, host, pin=pin)
        return

    # Normalize zstd exports for the gzip reader. Preserve the exported
    # manifest and disk bytes when adapting newer vmctl exports.
    if shutil.which('zstd') is None:
        raise ValueError('the vmctl host image export is zstd-compressed; install the zstd package on this host')
    with tempfile.TemporaryDirectory(dir=runtime / 'inputs') as temporary:
        legacy = Path(temporary) / 'host-image.tar.gz'
        with subprocess.Popen(['zstd', '-dc', '--', str(host)], stdout=subprocess.PIPE) as decoder:
            with gzip.open(legacy, 'wb', compresslevel=1) as output:
                shutil.copyfileobj(decoder.stdout, output, 1 << 20)
            decoder.stdout.close()
            if decoder.wait():
                raise ValueError('failed to decompress vmctl host image export')
        publisher.publish(bfb, legacy, pin=pin)


if __name__ == '__main__':
    if len(sys.argv) == 3 and sys.argv[1] == 'authorize':
        authorize(Path(sys.argv[2]))
    elif len(sys.argv) == 4 and sys.argv[1] == 'publish':
        publish(Path(sys.argv[2]), Path(sys.argv[3]))
    else:
        raise SystemExit('usage: stock_bfb.py authorize RUNTIME | publish RUNTIME STOCK_BFB')
