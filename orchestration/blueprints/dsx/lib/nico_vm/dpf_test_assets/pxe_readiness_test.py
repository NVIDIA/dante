#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Run the adapted lab entrypoint with bounded Kubernetes/HTTP fixtures."""
import importlib.util
import ipaddress
import json
import os
from pathlib import Path
import re
import shlex
import shutil
import subprocess
import sys
import tempfile
import unittest

sys.dont_write_bytecode = True
ASSETS = Path(__file__).resolve().parents[1] / "assets"


class TenantBootRoutingTest(unittest.TestCase):
    def test_external_routes_require_the_lab_prefix_and_tenant_vni_target(self):
        path = ASSETS / "reference/examples/nico-local-dpf/fabric/evpn-gateway.py"
        spec = importlib.util.spec_from_file_location("evpn_gateway", path)
        gateway = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(gateway)
        prefix = ipaddress.IPv4Network("10.123.0.0/29")
        path = {"valid": True, "vni": 51008, "peer": {"interface": "dpu1"},
                "extendedCommunity": {"string": "RT:4266030000:50500 RT:4266030000:51008"}}
        route = {"routeType": 5, "ipLen": 31, "ip": "10.123.0.0", "paths": [path]}
        rib = {"rd": {"tenant": route}}
        self.assertFalse(gateway.discover(rib))
        context = gateway.discover(rib, prefix)["51008"]
        self.assertEqual(context["prefixes"], ["10.123.0.0/31"])
        self.assertEqual(context["import_rt"], "4266030000:51008")
        route["ip"] = "10.123.0.8"
        self.assertFalse(gateway.discover(rib, prefix))
        route["ip"] = "10.123.0.0"
        path["extendedCommunity"]["string"] = "RT:4266030000:50500"
        with self.assertRaisesRegex(ValueError, "VNI-specific"):
            gateway.discover(rib, prefix)


class StockBFBPXEInitTest(unittest.TestCase):
    def run_init(self, architecture="aarch64", missing=None, corrupt=None,
                 patch_name="pxe-dpf-patch.json", fs_group=None):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        root = Path(temporary.name).resolve()
        inputs = root / "inputs"
        outputs = root / "outputs"
        if fs_group is not None:
            # Model kubelet's fsGroup setup before the root init container runs.
            root.chmod(0o755)
            http = outputs / "http"
            http.mkdir(parents=True)
            os.chown(http, 0, fs_group)
            http.chmod(0o2775)
        producer = (ASSETS / "reference/library/nico/lab/build-pxe-artifacts.sh").read_text()
        # Use the producer's actual ARM64 output names; the retired DPU QCOW
        # installer must not be invented by the fixture to satisfy the consumer.
        arm_outputs = set(re.findall(r'"\$context_dir/aarch64/([^"$]+)"', producer))
        self.assertEqual(arm_outputs, {"qcow-imager.efi", "ipxe.efi", "scout.efi", "scout.squashfs"})
        files = {"aarch64/" + name: "boot artifact" for name in arm_outputs}
        files.update({"x86_64/" + name: "boot artifact"
                      for name in ("ipxe.efi", "scout.efi", "scout.squashfs")})
        for kind, digest, disk in [("dpu-image", "a" * 64, "disk.bfb"),
                                   ("host-image", "b" * 64, "disk.qcow2")]:
            files.update({kind + "/top-hash": "sha256:" + digest,
                          kind + "/layer-sha256": "c" * 64,
                          kind + "/layers/" + digest + "/" + disk: "image payload"})
        if patch_name == "pxe-patch.json":
            files["dpu-image/layers/" + "a" * 64 + "/disk.qcow2"] = "image payload"
        if missing:
            del files[missing]
        if corrupt:
            files[corrupt[0]] = corrupt[1]
        for name, content in files.items():
            path = inputs / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(content)
            if name.startswith("host-image/") and name.endswith("/disk.qcow2"):
                path.chmod(0o600)
        patch = json.loads((ASSETS / "reference/library/nico/lab/k8s" / patch_name).read_text())
        command = patch["spec"]["template"]["spec"]["initContainers"][0]["command"]
        locations = {"forge-boot-artifacts": outputs / "http", "tftp": outputs / "tftp"}
        locations.update({name: inputs / name for name in ("aarch64", "x86_64", "dpu-image", "host-image")})
        # Redirect literal container mount roots only, leaving variable-relative
        # destinations such as $artifact_root/aarch64 intact.
        script = re.sub(r'(?<![\w$}])/(forge-boot-artifacts|tftp|aarch64|x86_64|dpu-image|host-image)(?=[/\s;"\']|$)',
                        lambda match: str(locations[match[1]]), command[-1])
        result = subprocess.run([*command[:-1], script], capture_output=True, text=True, timeout=5,
                                env={**os.environ, "NICO_LOCAL_HOST_ARCH": architecture})
        return result, outputs

    def test_stock_bfb_layout_initializes_without_a_dpu_qcow_installer(self):
        for architecture in ("aarch64", "x86_64"):
            with self.subTest(architecture=architecture):
                result, outputs = self.run_init(architecture)
                self.assertEqual(result.returncode, 0, result.stderr)
                for name in ("qcow-imager.efi", "ipxe.efi", "scout.efi", "scout.squashfs"):
                    self.assertTrue((outputs / "http/blobs/internal/aarch64" / name).is_file())
                    self.assertTrue((outputs / "tftp/aarch64" / name).is_file())
                self.assertFalse(list(outputs.rglob("dpu-qcow-imager.efi")))
                disk, = (outputs / "http/blobs/internal/host-image").rglob("disk.qcow2")
                self.assertEqual(disk.stat().st_mode & 0o444, 0o444)

    def test_missing_required_boot_or_install_payload_still_fails(self):
        for missing in ("aarch64/qcow-imager.efi", "aarch64/scout.efi", "x86_64/ipxe.efi",
                        "x86_64/scout.efi", "x86_64/scout.squashfs",
                        "dpu-image/layers/" + "a" * 64 + "/disk.bfb",
                        "host-image/layers/" + "b" * 64 + "/disk.qcow2"):
            with self.subTest(missing=missing):
                result, _ = self.run_init("x86_64", missing=missing)
                self.assertNotEqual(result.returncode, 0)

    def test_invalid_digest_metadata_still_fails(self):
        for kind in ("host-image", "dpu-image"):
            for name in ("top-hash", "layer-sha256"):
                for invalid in ("", "a" * 63, "g" * 64):
                    with self.subTest(kind=kind, name=name, invalid=invalid):
                        result, _ = self.run_init(corrupt=(kind + "/" + name, invalid))
                        self.assertNotEqual(result.returncode, 0)

    def test_unsupported_architecture_still_fails(self):
        result, _ = self.run_init("unsupported")
        self.assertNotEqual(result.returncode, 0)

    def test_site_root_publisher_shell_syntax(self):
        script = ASSETS / "reference/library/nico/lab/publish-site-root.sh"
        result = subprocess.run(["sh", "-n", str(script)], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)

    def run_final_verifier(self, architecture='aarch64', legacy=False, missing=None, corrupt=False):
        initialized, outputs = self.run_init(architecture)
        self.assertEqual(initialized.returncode, 0, initialized.stderr)
        if missing:
            (outputs/'http/blobs/internal'/missing).unlink()
        if corrupt:
            (outputs/'http/blobs/internal/dpu-image/top-hash').write_text('sha256:invalid')
        canonical = (ASSETS/'reference/examples/nico-local-dpf/verify.sh').read_text()
        start = canonical.index('for artifact in ipxe.efi qcow-imager.efi')
        end = canonical.index('# DHCP leases, Redfish readiness')
        payload = canonical[start:end]
        if legacy:
            payload = payload.replace('ipxe.efi qcow-imager.efi scout.efi; do',
                                      'ipxe.efi qcow-imager.efi dpu-qcow-imager.efi scout.efi; do', 1)
        mock = outputs/'kube.py'
        mock.write_text('''import os,subprocess,sys
args=sys.argv[1:]
assert args[0]=='exec',args
command=[a.replace('/forge-boot-artifacts',os.environ['ARTIFACT_ROOT']) for a in args[args.index('--')+1:]]
raise SystemExit(subprocess.run(command).returncode)
''')
        verifier = outputs/'verify.sh'
        verifier.write_text('kube() { '+shlex.quote(sys.executable)+' '+shlex.quote(str(mock))+' "$@"; }\n'
                            'set -eu\npxe_pod=fixture\n'+payload)
        original = verifier.read_bytes()
        result = subprocess.run([sys.executable,str(ASSETS/'adapter/verify-vms.py'),str(verifier)],
                                env={**os.environ,'NICO_LOCAL_HOST_ARCH':architecture,
                                     'ARTIFACT_ROOT':str(outputs/'http')},capture_output=True,text=True,timeout=10)
        self.assertEqual(verifier.read_bytes(), original, 'retained verifier must remain unchanged')
        return result

    def test_final_verification_accepts_stock_bfb_without_retired_dpu_installer(self):
        for architecture in ('aarch64','x86_64'):
            for legacy in (False,True):
                with self.subTest(architecture=architecture,legacy=legacy):
                    result = self.run_final_verifier(architecture,legacy)
                    self.assertEqual(result.returncode,0,result.stderr)

    def test_final_verification_still_requires_boot_host_and_bfb_payloads(self):
        for missing in ('aarch64/ipxe.efi','aarch64/qcow-imager.efi','aarch64/scout.efi',
                        'dpu-image/layers/'+'a'*64+'/disk.bfb',
                        'host-image/layers/'+'b'*64+'/disk.qcow2','x86_64/scout.squashfs'):
            with self.subTest(missing=missing):
                self.assertNotEqual(self.run_final_verifier('x86_64',True,missing).returncode,0)
        self.assertNotEqual(self.run_final_verifier(legacy=True,corrupt=True).returncode,0)

    def test_final_verification_rejects_unknown_contract_before_execution(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        root = Path(temporary.name)
        verifier = root/'verify.sh'
        sentinel = root/'executed'
        verifier.write_text('touch '+shlex.quote(str(sentinel)))
        result = subprocess.run([sys.executable,str(ASSETS/'adapter/verify-vms.py'),str(verifier)],
                                capture_output=True,text=True,timeout=5)
        self.assertNotEqual(result.returncode,0)
        self.assertIn('unsupported VM verifier',result.stderr)
        self.assertFalse(sentinel.exists())

    @unittest.skipUnless(os.geteuid() == 0, "requires root to model distinct init and PXE users")
    def test_nonroot_site_root_publication_after_root_init(self):
        publisher = (ASSETS / "reference/library/nico/lab/publish-site-root.sh").read_text()
        # Execute the actual in-container publishing command, as the PXE user.
        command = re.search(r"-- sh -ec '(.*?)' sh \"\$destination\"", publisher, re.S)[1]
        for patch in ("pxe-dpf-patch.json", "pxe-patch.json"):
            with self.subTest(patch=patch):
                result, outputs = self.run_init(patch_name=patch, fs_group=10001)
                self.assertEqual(result.returncode, 0, result.stderr)
                directory = outputs / "http/blobs/internal"
                destination = directory / "site-root.pem"
                self.assertEqual(directory.stat().st_uid, 0)
                self.assertEqual(directory.stat().st_gid, 10001)
                self.assertFalse(directory.stat().st_mode & 0o002, "must not be world writable")

                def publish(certificate):
                    return subprocess.run(["sh", "-ec", command, "sh", str(destination)],
                                          input=certificate, capture_output=True, text=True,
                                          user=10001, group=10001, extra_groups=[], timeout=5)

                for certificate in ("first site CA\n", "rotated site CA\n"):
                    result = publish(certificate)
                    self.assertEqual(result.returncode, 0, result.stderr)
                    self.assertEqual(destination.read_text(), certificate)
                    self.assertEqual(destination.stat().st_mode & 0o777, 0o644)
                    self.assertTrue(directory.stat().st_mode & 0o020)
                    self.assertEqual(list(directory.glob("site-root.pem.tmp.*")), [])
                result = publish("")
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(destination.read_text(), "rotated site CA\n")
                self.assertEqual(list(directory.glob("site-root.pem.tmp.*")), [])
                directory.chmod(0o2755)
                result = publish("must not replace the CA\n")
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("not writable", result.stderr)
                self.assertEqual(destination.read_text(), "rotated site CA\n")
                self.assertEqual(list(directory.glob("site-root.pem.tmp.*")), [])

MOCK = r'''#!/usr/bin/env python3
import json,os,pathlib,sys
args=sys.argv[1:]; root=pathlib.Path(os.environ['FIXTURE'])
kind=pathlib.Path(sys.argv[0]).name
with (root/'calls').open('a') as f: f.write(json.dumps([kind,args])+'\n')
if kind=='curl':
 print(os.environ.get('HTTP_STATUS','200'));sys.exit(0)
if kind=='ip': sys.exit(0)
if kind=='render': print('{}');sys.exit(0)
if args[:1]==['--kubeconfig']: args=args[2:]
if '-' in args: sys.stdin.read()
if args[:3]==['rollout','status','deployment/nico-pxe'] and os.environ.get('ROLLOUT_FAIL'):sys.exit(1)
if args[:1]==['scale']:
 state_path=root/'state';state=json.loads(state_path.read_text())
 if args[1]=='deployment/nico-pxe':
  replicas=int(next(x.split('=')[1] for x in args if x.startswith('--replicas=')))
  if replicas and not state['pxe_replicas']:state['pxe_uid']+=1
  state['pxe_replicas']=replicas;state_path.write_text(json.dumps(state))
 sys.exit(0)
if args[:1]!=['get']:sys.exit(0)
resource=args[1];joined=' '.join(args)
site='prefix = "192.168.50.0/24"\nallow_insecure_discovery = false\n[dpf]\nenabled = true\n'
if resource=='service/nico-pxe-external':print('10.152.183.20')
elif resource=='configmap':
 name=args[2]
 if name=='nico-api-site-config-files':
  print(site if 'jsonpath=' in joined else json.dumps({'data':{'nico-api-site-config.toml':site}}))
 elif name=='nico-pxe-env-config':print('' if 'jsonpath=' in joined else '{"data":{}}')
 elif name=='nico-dhcp-config':print(json.dumps({'data':{'kea_config.json':json.dumps({'Dhcp4':{}})}}))
elif resource=='deployment':print('example.invalid/nico:test')
elif resource=='pods':print(json.dumps({'items':[{'metadata':{'name':'ready-pod'},'status':{'phase':'Running','conditions':[{'type':'Ready','status':'True'}]}}]}))
elif resource=='pod':print(json.dumps([{'interface':'admin','ips':['192.168.49.230']},{'interface':'oob','ips':['192.168.50.230']},{'interface':'fabric','ips':['192.168.51.230']}]))
else:print('{}')
'''


class PXEReadinessTest(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.source = self.root / "source"
        self.lab = self.source / "library/nico/lab"
        shutil.copytree(ASSETS / "reference/library/nico/lab", self.lab)
        (self.source / "dante").mkdir()
        shutil.copy(ASSETS / "adapter/pxe-ready.sh", self.source / "dante/pxe-ready.sh")
        (self.source / "dante/pxe_artifacts.py").write_text(
            "import json,os,pathlib,sys\n"
            "root=pathlib.Path(os.environ['FIXTURE'])\n"
            "with (root/'calls').open('a') as f: f.write(json.dumps(['reconcile',[]])+'\\n')\n"
            "sys.exit(1 if os.environ.get('RECONCILE_FAIL') else 0)\n")

        spec = importlib.util.spec_from_file_location("configure", ASSETS / "adapter/configure.py")
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        module.configure_pxe_startup(self.source)
        self.bin = self.root / "bin"
        self.bin.mkdir()
        for name in ("kubectl", "curl", "ip", "render"):
            path = self.bin / name
            path.write_text(MOCK)
            path.chmod(0o755)
        (self.root / "mode").write_text("dpf\n")
        (self.root / "top-hash").write_text("sha256:" + "a" * 64 + "\n")
        (self.root / "state").write_text(json.dumps({'pxe_replicas':0,'pxe_uid':0}))
        self.variables = {
            "DANTE_DPF_SOURCE":str(self.source), "KUBECTL_BIN":str(self.bin / "kubectl"),
            "KUBECONFIG":str(self.root / "kubeconfig"),
            "NICO_LOCAL_RENDER_TEMPLATE":str(self.bin / "render"),
            "NICO_LOCAL_PREPARED_MARKER":str(self.root / "prepared"),
            "NICO_LOCAL_PROVISIONING_MODE_FILE":str(self.root / "mode"),
            "NICO_LOCAL_DPU_IMAGE_METADATA_DIR":str(self.root),
            "NICO_LOCAL_PXE_READY_TIMEOUT_SECONDS":"1", "NICO_LOCAL_HOST_ARCH":"aarch64",
            "NICO_LOCAL_PXE_ADMIN_ORIGIN":"http://192.168.49.201:8080",
            "NICO_OOB_MAC":"02:00:00:00:00:03",
            "NICO_SITE_BMC_PREFIX":"192.168.50.0/24", "NICO_SITE_PXE_VIP":"192.168.50.201",
            "NICO_SITE_UNBOUND_VIP":"192.168.49.202", "NICO_LOCAL_HOST_LEASES":"unused",
            "NICO_LOCAL_PXE_BMC_TFTP_IP":"192.168.50.201",
            "NICO_LOCAL_PXE_BMC_BOOT_URL":"http://192.168.50.201:8080/boot",
            "NICO_LOCAL_RELAY_ADMIN_IP":"192.168.49.230", "NICO_LOCAL_RELAY_BMC_IP":"192.168.50.230",
            "NICO_LOCAL_REGISTRY_LISTEN_IP":"192.168.49.250", "NICO_LOCAL_REGISTRY_UPSTREAM_IP":"127.0.0.1",
        }
        for name in ("DHCP_ADMIN", "DHCP_BMC", "BMC_PROXY_BMC", "BMC_PROXY_ADMIN",
                     "PXE_ADMIN_TFTP", "PXE_ADMIN_HTTP", "PXE_BMC_TFTP", "PXE_BMC_HTTP",
                     "API_FABRIC", "API_ADMIN", "API_BMC", "RELAY_ADMIN", "RELAY_BMC"):
            self.variables["NICO_LOCAL_" + name + "_ADDRESS"] = "192.168.49.230/24"

    def run_attach(self, mode=None, **changes):
        environment = self.root / "environment"
        environment.write_text("".join(f"{key}={shlex.quote(value)}\n" for key,value in self.variables.items()))
        return subprocess.run(["sh", str(self.lab / "attach-nico.sh"), *([mode] if mode else [])],
            text=True, capture_output=True, timeout=25,
            env={**os.environ,"PATH":str(self.bin)+os.pathsep+os.environ["PATH"],
                 "FIXTURE":str(self.root),"VM_NICO_ENVIRONMENT_FILE":str(environment),**changes})

    def calls(self):
        return [json.loads(line) for line in (self.root / "calls").read_text().splitlines()]

    def assert_api_not_started(self):
        self.assertFalse(any(kind=='kubectl' and 'scale' in args and 'deployment/nico-api' in args and
                             '--replicas=1' in args for kind,args in self.calls()))
        self.assertFalse((self.root / "prepared").exists())

    def test_prepare_serves_exact_files_before_api_and_activation_keeps_pxe(self):
        result = self.run_attach("--prepare-control-plane")
        self.assertEqual(result.returncode,0,result.stderr)
        calls = self.calls()
        api_index = next(i for i,(kind,args) in enumerate(calls) if kind=='kubectl' and
                         'scale' in args and 'deployment/nico-api' in args and '--replicas=1' in args)
        http = [(i,args) for i,(kind,args) in enumerate(calls) if kind=='curl']
        self.assertEqual(len(http),2)
        reconcile_index = next(i for i,(kind,_) in enumerate(calls) if kind == "reconcile")
        self.assertTrue(all(reconcile_index < i for i,_ in http))
        self.assertTrue(all(i < api_index for i,_ in http))
        self.assertEqual(http[0][1][-1], 'http://nico-pxe-external.nico-system.svc.cluster.local:8080/public/blobs/internal/dpu-image/layers/'+'a'*64+'/disk.bfb')
        self.assertIn('nico-pxe-external.nico-system.svc.cluster.local:8080:10.152.183.20:8080',http[0][1])
        self.assertEqual(http[1][1][-1], 'http://192.168.49.201:8080/public/blobs/internal/aarch64/ipxe.efi')
        self.assertIn('192.168.49.201:8080:10.152.183.20:8080', http[1][1])
        for _,args in http:
            self.assertIn('--head',args)
            self.assertNotIn('--location',args)
        before = json.loads((self.root / 'state').read_text())['pxe_uid']
        (self.root / 'calls').write_text('')
        result = self.run_attach()
        self.assertEqual(result.returncode,0,result.stderr)
        self.assertEqual(json.loads((self.root / 'state').read_text())['pxe_uid'],before)
        self.assertFalse(any(kind=='kubectl' and 'delete' in args and
                             'app.kubernetes.io/name=nico-pxe' in args for kind,args in self.calls()))

    def test_failed_mount_reconciliation_prevents_probes_and_api_start(self):
        result = self.run_attach('--prepare-control-plane',RECONCILE_FAIL='1')
        self.assertNotEqual(result.returncode,0)
        self.assert_api_not_started()
        self.assertFalse(any(kind=='curl' for kind,_ in self.calls()))

    def test_listener_ready_but_missing_file_prevents_api_start(self):
        result = self.run_attach('--prepare-control-plane',HTTP_STATUS='404')
        self.assertNotEqual(result.returncode,0)
        self.assertIn('PXE artifact is not HTTP-ready',result.stderr)
        self.assert_api_not_started()

    def test_redirect_does_not_count_as_ready(self):
        result = self.run_attach('--prepare-control-plane',HTTP_STATUS='302')
        self.assertNotEqual(result.returncode,0)
        self.assert_api_not_started()

    def test_failed_rollout_prevents_api_start_and_http_probe(self):
        result = self.run_attach('--prepare-control-plane',ROLLOUT_FAIL='1')
        self.assertNotEqual(result.returncode,0)
        self.assert_api_not_started()
        self.assertFalse(any(kind=='curl' for kind,_ in self.calls()))

    def test_amd64_host_requires_both_architecture_bootloaders(self):
        self.variables['NICO_LOCAL_HOST_ARCH']='x86_64'
        result = self.run_attach('--prepare-control-plane')
        self.assertEqual(result.returncode,0,result.stderr)
        urls=[args[-1] for kind,args in self.calls() if kind=='curl']
        self.assertEqual(len(urls),3)
        self.assertTrue(urls[2].endswith('/x86_64/ipxe.efi'))

    def test_routed_boot_origin_is_checked_through_the_service_before_tor_start(self):
        self.variables['NICO_LOCAL_PXE_ADMIN_ORIGIN']='http://192.168.51.201:8080'
        self.variables['NICO_LOCAL_HOST_ARCH']='x86_64'
        result = self.run_attach('--prepare-control-plane')
        self.assertEqual(result.returncode,0,result.stderr)
        boot = [args for kind,args in self.calls() if kind == 'curl' and args[-1].endswith('/ipxe.efi')]
        self.assertEqual(len(boot),2)
        for args in boot:
            self.assertIn('192.168.51.201:8080:10.152.183.20:8080', args)
            self.assertTrue(args[-1].startswith('http://192.168.51.201:8080/'))

    def test_external_boot_url_is_not_redirected_to_the_local_pxe_service(self):
        self.variables['NICO_LOCAL_ARM_PXE_BOOT_URL']='http://external.example:8080/custom.efi'
        result = self.run_attach('--prepare-control-plane')
        self.assertEqual(result.returncode,0,result.stderr)
        args = next(args for kind,args in self.calls() if kind == 'curl' and args[-1].endswith('/custom.efi'))
        self.assertNotIn('--connect-to', args)


if __name__ == '__main__':
    unittest.main()
