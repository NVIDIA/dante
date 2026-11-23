#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Adapt pinned stock-BFB inputs to DANTE's existing NICo control plane."""
import base64
import gzip
import importlib.util
import json
from pathlib import Path
import shlex
import shutil
import sys

sys.dont_write_bytecode = True

SYSROOT_REQUEUE_FAILURE = ('DANTE_SYSROOT_REQUEUE_INSTALL_FAILED: continuing the BFB install '
                           'without the initramfs root-mount recovery unit')

IMAGE_MIRRORS_FAILURE = ('DANTE_IMAGE_MIRRORS_INSTALL_FAILED: continuing the BFB install '
                         'without the host image caches')

ABSENT_CONSOLES_FAILURE = ('DANTE_ABSENT_CONSOLES_INSTALL_FAILED: continuing the BFB install; '
                           'each DPU boot waits 90 seconds for consoles it does not have')

OOB_ADDRESS_FAILURE = ('DANTE_OOB_ADDRESS_INSTALL_FAILED: continuing the BFB install; '
                       'the DPF agent may wait 30 seconds for its first API call')

PARALLEL_IMAGE_PULLS_FAILURE = ('DANTE_PARALLEL_IMAGE_PULLS_INSTALL_FAILED: continuing the BFB install; '
                                'a new DPU pulls its images one at a time')

STALE_OVS_PORTS_FAILURE = ('DANTE_STALE_OVS_PORTS_INSTALL_FAILED: continuing the BFB install; '
                           'the HBN pod starts slowly after a DPU restart')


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


def run_before_boot_configuration(flavor, command):
    """Run command in the install hook just before it rebuilds the boot configuration."""
    hooks = flavor['bfcfgParameters']
    matched = 0
    for index, hook in enumerate(hooks):
        if '  chroot /mnt update-grub || return\n' in hook:
            hooks[index] = replace_once(hook, '  chroot /mnt update-grub || return\n',
                                        command + '  chroot /mnt update-grub || return\n')
            matched += 1
    if matched != 1:
        raise ValueError('stock BFB install hook must rebuild exactly one boot configuration')


def prepare_flavor(stock, diagnostics=False):
    profile = stock / 'examples/nico-local/rshim'
    flavor = load(profile / 'prepare-flavor.py').prepare(stock)
    # A hard reset can leave the installed OS waiting forever in its
    # initramfs; install-sysroot-requeue.sh adds the recovery unit. Install it
    # in the vendor OS after extracting the BFB, and keep the published BFB and
    # vendored example unchanged. The unit only recovers a rare hang, so a
    # failure to install it is logged and the BFB install continues.
    run_before_boot_configuration(flavor, installed_os_command(
        'install-sysroot-requeue.sh', on_failure=SYSROOT_REQUEUE_FAILURE))
    # The DPF agent delays the DPU's power-off by 90 seconds, longer than a
    # short NICo power-down wait; install-agent-stop-timeout.sh bounds it.
    run_before_boot_configuration(flavor, installed_os_command('install-agent-stop-timeout.sh'))
    # Each new DPU disk would pull the public service images from the internet;
    # install-image-mirrors.sh points containerd at the host's caches. The
    # DPU pulls from the registries directly without it, so continue on failure.
    run_before_boot_configuration(flavor, installed_os_command(
        'install-image-mirrors.sh', on_failure=IMAGE_MIRRORS_FAILURE))
    # The BFB waits 90 seconds on every boot for two consoles the virtual DPU
    # lacks; install-absent-consoles.sh masks their login prompts. The DPU
    # boots without it, only more slowly, so continue on failure.
    run_before_boot_configuration(flavor, installed_os_command(
        'install-absent-consoles.sh', on_failure=ABSENT_CONSOLES_FAILURE))
    # A restarted DPU keeps the previous boot's pod ports in OVS, and removing
    # them delays the HBN pod by minutes; install-stale-ovs-ports.sh clears
    # them at boot. The pod still starts without it, so continue on failure.
    run_before_boot_configuration(flavor, installed_os_command(
        'install-stale-ovs-ports.sh', on_failure=STALE_OVS_PORTS_FAILURE))
    # Applying netplan removes the management address for a moment, just as
    # the DPF agent dials the API; install-oob-address.sh makes the apply wait
    # for the address. The agent retries without it, so continue on failure.
    run_before_boot_configuration(flavor, installed_os_command(
        'install-oob-address.sh', on_failure=OOB_ADDRESS_FAILURE))
    # The kubelet pulls a new DPU's images one at a time, which holds the
    # network and HBN images behind the rest for minutes;
    # install-parallel-image-pulls.sh lets it pull them together. The DPU
    # still comes up without it, so continue on failure.
    run_before_boot_configuration(flavor, installed_os_command(
        'install-parallel-image-pulls.sh', on_failure=PARALLEL_IMAGE_PULLS_FAILURE))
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
    # Install tracing into the vendor OS initramfs after extracting the BFB.
    run_before_boot_configuration(flavor, installed_os_command('install-udev-capture.sh'))
    return flavor


def prepare(source, runtime, stack, config, flavor_path):
    stock = source / 'stock'
    profile = stock / 'examples/nico-local/rshim'
    pin = json.loads((stock / 'examples/rshim/stock-bfb.json').read_text())
    dpu_memory = config.get('dpu_memory_mib', 12288)
    if type(dpu_memory) is not int or dpu_memory <= 0:
        raise ValueError('stock BFB dpu_memory_mib must be a positive integer')
    flavor = prepare_flavor(stock, boot_diagnostics(config))
    flavor_path.write_text(json.dumps(flavor) + '\n')
    bmc = source / 'examples/nico-local/bmc'
    rshim_inputs = bmc / 'rshim'
    rshim_inputs.mkdir(exist_ok=True)
    for name in ('install-bmc-rshim.sh',):
        shutil.copyfile(profile / name, rshim_inputs / name)
    load(stock / 'examples/rshim/stage-daemon.py').stage(
        source / 'devices/rshim/guest', rshim_inputs / 'guest')
    shutil.copyfile(stock / 'examples/rshim/stock-bfb.json', rshim_inputs / 'stock-bfb.json')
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
source /etc/vm/environment
state=/var/lib/nico-local/bmc
install -d -m 0700 "$state"
if [[ ! -s $state/redfish.crt || ! -s $state/redfish.key ]]; then
  openssl req -x509 -newkey rsa:2048 -nodes -days 365 \
    -subj /CN=nico-local-bmc -keyout "$state/redfish.key" -out "$state/redfish.crt"
  chmod 0600 "$state/redfish.key"
fi
exec /usr/local/libexec/nico-local-bmc-proxy "$BMC_INSTANCE_INDEX" lo "$state/redfish.crt" "$state/redfish.key"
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
systemctl enable --now nico-local-rshim.service
timeout 60s sh -c 'until test -c /dev/rshim0/boot; do sleep 1; done'
systemctl enable --now vm-nico-rshim-proxy.service
'''
    first_boot.write_text(text)
    for number in range(1, 4):
        name = f'rshim-{number}'
        network = f'nico-local-dpf-tmfifo-{number}'
        stack['devices'][name] = {'build': str(source / 'devices/rshim')}
        stack['networks'][network] = {'mtu': 1500}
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
        dpu = stack['vms'][f'nico-local-dpf-dpu-{number}']
        dpu['devices']['rshim'] = {'source': name, 'port': 'chip'}
        dpu['nics'].append({'network': network, 'mac': '02:00:00:00:00:01'})
        dpu['memory_mib'] = dpu_memory


def authorize(runtime):
    source = runtime / 'source'
    profile = source / 'stock/examples/nico-local/rshim'
    config = json.loads((runtime / 'config.json').read_text())
    public_key = Path(config['working_directory']) / 'state/ssh/identity.pub'
    if not public_key.is_file():
        raise ValueError('build a managed image before authorizing the installed DPU public key')
    path = runtime / 'native-doca-spec.json'
    flavor = prepare_flavor(source / 'stock', boot_diagnostics(config))
    auth = load(profile / 'authorize-flavor.py')
    flavor = auth.authorize(flavor, public_key.read_text(), (profile / 'vsock-ssh.py').read_text())
    # Match the deployment registry rather than the standalone example's default.
    text = json.dumps(flavor).replace('192.168.50.250:32000/nico',
                                     '192.168.50.250:32000/' + config['registry'].split('/', 1)[1])
    auth.save_flavor(path, json.loads(text))


def publish(runtime, bfb):
    source = runtime / 'source'
    pin = json.loads((source / 'stock/examples/rshim/stock-bfb.json').read_text())
    publisher = load(source / 'stock/examples/nico-local/rshim/publish-stock-bfb.py')
    publisher.publish(bfb, runtime / 'inputs/host-image.vmi', pin=pin)


if __name__ == '__main__':
    if len(sys.argv) == 3 and sys.argv[1] == 'authorize':
        authorize(Path(sys.argv[2]))
    elif len(sys.argv) == 4 and sys.argv[1] == 'publish':
        publish(Path(sys.argv[2]), Path(sys.argv[3]))
    else:
        raise SystemExit('usage: stock_bfb.py authorize RUNTIME | publish RUNTIME STOCK_BFB')
