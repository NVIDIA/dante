#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise source isolation/selection and failure before publishing, without a registry."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

ASSETS = Path(sys.argv.pop(1)).resolve()
PIN = dict(line.split("=", 1) for line in (ASSETS/"bmc-mock/source.env").read_text().splitlines()
           if line and not line.startswith("#"))
COMMIT = PIN["BMC_SOURCE_REVISION"]
REPOSITORY = PIN["BMC_SOURCE_REPOSITORY"]
ADAPTER_INPUTS = {
    "Containerfile": "FROM scratch\n",
    "adapter/Cargo.toml": "[package]\nname = \"vm-bmc-mock\"\n",
    "adapter/Cargo.lock.patch": "--- a/Cargo.lock\n+++ b/Cargo.lock\n@@ -1 +1 @@\n-upstream\n+upstream with vm-bmc-mock\n",
    "adapter/src/main.rs": "fn main() {}\n",
}
# The board cycle request and the script that adds it to the source's libvirt actor are used as they are.
STAGED_INPUTS = ("stage-board-session.py", "board-session.rs")
# The places of the pinned libvirt actor that the script adds to.
ACTOR = ("enum SessionRequest {\n}\nstruct LibvirtBackend {\n}\n"
         "fn new() -> LibvirtBackend {\n    LibvirtBackend {\n        boot_pending: None,\n    }\n}\n"
         "async fn refresh_power_state(&mut self) {\n    if observed == PowerState::On {\n    }\n}\n"
         "fn session_request() {\n    match request {\n    }\n}\n")

def adapter_digest(directory):
    """The digest build-bmc-mock.sh records: sorted `sha256sum` lines, hashed."""
    names = sorted(p.relative_to(directory).as_posix() for p in directory.rglob("*")
                   if p.is_file() and p.name != "source.env")
    lines = [hashlib.sha256((directory/name).read_bytes()).hexdigest()+"  "+name+"\n" for name in names]
    return hashlib.sha256("".join(lines).encode()).hexdigest()

class BuilderTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.builder = self.root/"builder"
        (self.builder/"bmc-mock").mkdir(parents=True)
        shutil.copy2(ASSETS/"build-bmc-mock.sh", self.builder/"build-bmc-mock.sh")
        shutil.copy2(ASSETS/"bmc-mock/source.env", self.builder/"bmc-mock/source.env")
        for name, content in ADAPTER_INPUTS.items():
            (self.builder/"bmc-mock"/name).parent.mkdir(parents=True, exist_ok=True)
            (self.builder/"bmc-mock"/name).write_text(content)
        for name in STAGED_INPUTS:
            shutil.copy2(ASSETS/"bmc-mock"/name, self.builder/"bmc-mock"/name)
        self.source = self.root/"source with spaces"
        (self.source/"crates/bmc-mock/src/libvirt").mkdir(parents=True)
        (self.source/"crates/bmc-mock/Cargo.toml").write_text("[package]\n")
        (self.source/"crates/bmc-mock/src/libvirt/mod.rs").write_text(ACTOR)
        (self.source/"Cargo.lock").write_text("upstream\n")
        (self.source/"behavior").write_text("old\n")
        self.bin = self.root/"bin"
        self.bin.mkdir()
        self.log = self.root/"calls.jsonl"
        self.env = {k:v for k,v in os.environ.items() if not k.startswith(("NICO_", "BMC_"))}
        self.env.update(PATH=str(self.bin)+os.pathsep+os.environ["PATH"], TEST_LOG=str(self.log), TEST_SOURCE=str(self.source), TEST_COMMIT=COMMIT)
        patch_digest = adapter_digest(self.builder/"bmc-mock")
        self.env["TEST_CACHE_IDENTITY"] = COMMIT+" "+patch_digest
        self.tool("docker", '''import json, os, pathlib, sys
with open(os.environ["TEST_LOG"],"a") as f: f.write(json.dumps(sys.argv)+"\\n")
if sys.argv[1:3]==["image","inspect"]:
 print(os.environ["TEST_CACHE_IDENTITY"])
elif sys.argv[1]!="push":
 source=pathlib.Path(sys.argv[-1])
 assert (source/"behavior").read_text()=="old\\n"  # upstream bmc-mock stays unpatched, apart from the board cycle
 actor=(source/"crates/bmc-mock/src/libvirt/mod.rs").read_text()
 assert "BoardCycle { wait" in actor and "self.board_cycle(wait).await" in actor and actor.endswith('include!("board-session.rs");\\n'), actor
 assert "board_child: Option<BoardCycleChild>" in actor and "self.poll_board_completion().await" in actor, actor
 assert "if observed == PowerState::On && self.board_child.is_none() {" in actor, actor
 assert "pub async fn board_cycle" in (source/"crates/bmc-mock/src/libvirt/board-session.rs").read_text()
 assert (source/"Cargo.lock").read_text()=="upstream with vm-bmc-mock\\n"
 assert (source/"crates/vm-bmc-mock/src/main.rs").read_text()=="fn main() {}\\n"
 assert sys.argv[sys.argv.index("--file")+1].endswith("bmc-mock/Containerfile")
''')
        # Fake Git is a source-provider fixture; no repository operation is run.
        self.tool("git", '''import json, os, pathlib, shutil, sys, tarfile
args=sys.argv[1:]
with open(os.environ["TEST_LOG"],"a") as f: f.write(json.dumps(sys.argv)+"\\n")
if "rev-parse" in args: print(os.environ.get("TEST_RESOLVED",os.environ["TEST_COMMIT"]))
elif "checkout" in args: shutil.copytree(os.environ["TEST_SOURCE"],args[1],dirs_exist_ok=True)
elif "archive" in args:
 with tarfile.open(fileobj=sys.stdout.buffer,mode="w|") as tf: tf.add(os.environ["TEST_SOURCE"],arcname=".")
''')

    def tool(self, name, script):
        p = self.bin/name
        p.write_text("#!/usr/bin/env python3\n"+script)
        p.chmod(0o755)

    def run_builder(self, **env):
        result = subprocess.run(["sh",str(self.builder/"build-bmc-mock.sh")],env=self.env|env,text=True,capture_output=True)
        calls = [json.loads(line) for line in self.log.read_text().splitlines()] if self.log.exists() else []
        return result, calls

    def test_local_source_isolated_and_native_platform_selected(self):
        result,calls=self.run_builder(NICO_BMC_SOURCE_PATH=str(self.source),NICO_BMC_PLATFORM="linux/arm64",NICO_BMC_OUTPUT="load")
        self.assertEqual(result.returncode,0,result.stderr)
        self.assertEqual((self.source/"behavior").read_text(),"old\n")
        self.assertEqual(len(calls),1)
        self.assertIn("linux/arm64",calls[0]); self.assertIn("--load",calls[0])
        self.assertIn("org.opencontainers.image.revision=local-source",calls[0])
        self.assertFalse(Path(calls[0][-1]).exists())

    def test_default_is_pinned_and_repository_override_uses_exact_commit(self):
        for override in ({}, {"NICO_BMC_SOURCE_REPOSITORY":"https://example.com/fork.git","NICO_BMC_SOURCE_REVISION":COMMIT}):
            self.log.unlink(missing_ok=True)
            result,calls=self.run_builder(**override)
            self.assertEqual(result.returncode,0,result.stderr)
            fetch=next(call for call in calls if "fetch" in call)
            self.assertEqual(fetch[-1],COMMIT)
            self.assertEqual(fetch[-2],override.get("NICO_BMC_SOURCE_REPOSITORY",REPOSITORY))
            self.assertIn("org.opencontainers.image.revision="+COMMIT,calls[-1])

    def test_local_revision_materialized_without_checkout_in_original(self):
        result,calls=self.run_builder(NICO_BMC_SOURCE_PATH=str(self.source),NICO_BMC_SOURCE_REVISION=COMMIT)
        self.assertEqual(result.returncode,0,result.stderr)
        self.assertTrue(any("archive" in c for c in calls))
        self.assertFalse(any("checkout" in c for c in calls))
        self.assertEqual((self.source/"behavior").read_text(),"old\n")

    def test_wrong_commit_and_incompatible_patch_fail_before_docker(self):
        result,calls=self.run_builder(TEST_RESOLVED="0"*40)
        self.assertNotEqual(result.returncode,0)
        self.assertFalse(any(Path(c[0]).name=="docker" for c in calls))
        self.log.unlink()
        (self.source/"Cargo.lock").write_text("incompatible\n")
        result,calls=self.run_builder(NICO_BMC_SOURCE_PATH=str(self.source))
        self.assertNotEqual(result.returncode,0)
        self.assertEqual(calls,[])

    def test_an_unrecognized_libvirt_actor_fails_before_docker(self):
        # The board cycle request goes into fixed places of the actor; a source that has them differently is not built.
        original = (self.source/"crates/bmc-mock/src/libvirt/mod.rs").read_text()
        for actor in ("enum SessionRequest {\n}\n", ACTOR+"fn other() {\n    match request {\n    }\n}\n"):
            (self.source/"crates/bmc-mock/src/libvirt/mod.rs").write_text(actor)
            result,calls=self.run_builder(NICO_BMC_SOURCE_PATH=str(self.source))
            self.assertNotEqual(result.returncode,0)
            self.assertIn("unexpected libvirt actor layout",result.stderr)
            self.assertEqual(calls,[])
        self.assertEqual((self.source/"crates/bmc-mock/src/libvirt/mod.rs").read_text(),actor)
        (self.source/"crates/bmc-mock/src/libvirt/mod.rs").write_text(original)
        (self.builder/"bmc-mock/board-session.rs").unlink()
        result,calls=self.run_builder(NICO_BMC_SOURCE_PATH=str(self.source))
        self.assertNotEqual(result.returncode,0)
        self.assertIn("BMC adapter input is missing: board-session.rs",result.stderr)
        self.assertEqual(calls,[])

    def test_cache_hit_denial_and_missing_source_fallback(self):
        helper = self.root/"cache.sh"
        helper.write_text('dante_vm_cache_pull() { return "$TEST_CACHE_STATUS"; }\n'
                          'dante_vm_cache_publish() { echo cache-published; }\n')
        for status in (0, 42, 3):
            self.log.unlink(missing_ok=True)
            result, calls = self.run_builder(DANTE_NICO_IMAGE_CACHE_SCRIPT=str(helper),
                                            TEST_CACHE_STATUS=str(status))
            self.assertEqual(result.returncode, 42 if status == 42 else 0, result.stderr)
            self.assertEqual(any("buildx" in call for call in calls), status == 3)
            self.assertEqual(any("push" in call for call in calls), status == 0)
            self.assertEqual("cache-published" in result.stdout, status == 3)

    def test_stale_or_missing_cache_labels_fail_before_push_or_build(self):
        helper = self.root/"cache.sh"
        helper.write_text('dante_vm_cache_pull() { return 0; }\n')
        for identity in (COMMIT+" old-patch", "", "other-source "+self.env["TEST_CACHE_IDENTITY"].split()[1]):
            self.log.unlink(missing_ok=True)
            result, calls = self.run_builder(DANTE_NICO_IMAGE_CACHE_SCRIPT=str(helper),
                                            TEST_CACHE_IDENTITY=identity)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("expected", result.stderr)
            self.assertEqual(len(calls), 1)
            self.assertEqual(calls[0][1:3], ["image", "inspect"])

    def test_explicit_local_source_bypasses_published_cache(self):
        helper = self.root/"cache.sh"
        helper.write_text('dante_vm_cache_pull() { exit 89; }\n'
                          'dante_vm_cache_publish() { exit 89; }\n')
        result, calls = self.run_builder(DANTE_NICO_IMAGE_CACHE_SCRIPT=str(helper),
                                        NICO_BMC_SOURCE_PATH=str(self.source))
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(len(calls), 1)
        self.assertIn("org.opencontainers.image.revision=local-source", calls[0])

    def test_unreadable_patch_or_failed_hash_never_reuses_or_publishes(self):
        helper = self.root/"cache.sh"
        helper.write_text('dante_vm_cache_pull() { return 0; }\n')
        environment = {"DANTE_NICO_IMAGE_CACHE_SCRIPT": str(helper),
                       "TEST_CACHE_IDENTITY": COMMIT+" "}
        for script in ("import sys; sys.exit(17)\n", "print('invalid-digest')\n"):
            self.tool("sha256sum", script)
            result, calls = self.run_builder(**environment)
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual(calls, [])
        (self.bin/"sha256sum").unlink()
        (self.builder/"bmc-mock/Containerfile").unlink()
        result, calls = self.run_builder(**environment)
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(calls, [])

    def test_mutable_revision_rejected(self):
        result,calls=self.run_builder(NICO_BMC_SOURCE_REVISION="main")
        self.assertNotEqual(result.returncode,0); self.assertEqual(calls,[])

    def guest_launcher(self):
        guest = self.root/"guest"
        for directory in ("etc/vm", "sys/class/net/eth0", "run", "var/lib/vm-bmc-mock"):
            (guest/directory).mkdir(parents=True)
        (guest/"sys/class/net/eth0/address").write_text("02:00:00:00:00:01\n")
        (guest/"etc/vm/nico-local-defaults").write_text("")
        (guest/"etc/vm/environment").write_text("\n".join([
            "BMC_MAC=02:00:00:00:00:01", "BMC_MACHINE_ROLE=dpu",
            "BMC_INSTANCE_INDEX=1", "NICO_BMC_IMAGE=nico/bmc:test",
            "BMC_HARDWARE_PROFILE=generic_ami",
            *["BMC_DPU_"+part+"_FIRMWARE=v1" for part in ("BMC", "UEFI", "CEC", "NIC")],
        ]))
        state = guest/"var/lib/vm-bmc-mock/accounts.json"
        state.write_text('{"fixture":"retained account state"}\n')
        launcher = self.root/"run-bmc.sh"
        script = (ASSETS/"bmc/run-bmc.sh").read_text()
        for directory in ("/etc/vm/", "/sys/class/net/", "/run/", "/var/lib/vm-bmc-mock", "/var/lib/nico-bmc/"):
            script = script.replace(directory, str(guest)+directory)
        launcher.write_text(script)
        self.tool("ip", 'print("inet 192.0.2.10/24")\n')
        self.tool("timeout", 'pass\n')
        # Every BMC has a self-signed certificate; these tests cover the containers,
        # so the fake OpenSSL writes placeholder PEM files without logging.
        self.tool("openssl", '''import sys
args=sys.argv[1:]
open(args[args.index("-keyout")+1],"w").write("key\\n")
open(args[args.index("-out")+1],"w").write("certificate\\n")
''')
        # TEST_MEDIA is the adapter's block list; TEST_MEDIA_FAIL fails an adapter command.
        self.tool("podman", '''import json, os, sys
args=sys.argv[1:]
if args[0]=="run":
 with open(os.environ["TEST_LOG"],"a") as f: f.write(json.dumps(args)+"\\n")
 if "--connect" in args:
  command=args[args.index("--connect")+2]
  if command in os.environ.get("TEST_MEDIA_FAIL","").split(): sys.exit(1)
  if command=="domblklist": print("Type Device Target Source\\n"+os.environ.get("TEST_MEDIA",""),end="")
elif args[0]=="inspect": print("true")
elif args[0]=="wait": print("0")
''')
        return launcher, state

    def run_launcher(self, launcher, **env):
        result = subprocess.run(["sh", str(launcher)], env=self.env|env, capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode, 0, result.stderr)
        calls = [json.loads(line) for line in self.log.read_text().splitlines()]
        self.log.unlink()
        adapter = [args[args.index("--connect"):] for args in calls if "--detach" not in args]
        for args in calls:
            if "--detach" not in args:
                self.assertEqual(args[args.index("--entrypoint")+1], "/usr/local/libexec/vm-bmc-virsh")
                self.assertIn("vm-bmc-virsh-media:/var/lib/vm-bmc-virsh:rw", args)
                self.assertIn("--rm", args)
        bmc = [args for args in calls if "--detach" in args]
        self.assertEqual(len(bmc), 1)
        self.assertEqual(calls[-1], bmc[0], "media are ejected before the BMC starts")
        return result, adapter, bmc[0]

    def test_guest_launcher_preserves_and_mounts_account_state(self):
        launcher, state = self.guest_launcher()
        for _ in range(2):
            _, _, args = self.run_launcher(launcher)
            self.assertEqual(state.read_text(), '{"fixture":"retained account state"}\n')
            self.assertEqual(args[args.index("--state-file")+1], str(state))
            self.assertNotIn("--account-state-file", args)
            self.assertIn("--dpu-bmc-firmware", args)
            self.assertIn(str(state.parent)+":"+str(state.parent)+":rw", args)
            self.assertIn("vm-bmc-virsh-media:/var/lib/vm-bmc-virsh:rw", args)
        self.assertEqual(state.parent.stat().st_mode & 0o777, 0o700)

    def test_guest_launcher_hpe_legacy_restart_is_opt_in(self):
        # The default lab emulates Dell BMCs; the iLO 5 legacy restart is for
        # labs that select the HPE profile and ask for it.
        launcher, _ = self.guest_launcher()
        legacy = "--hpe-ilo5-legacy-graceful-restart"
        _, _, args = self.run_launcher(launcher)
        self.assertNotIn(legacy, args)
        _, _, args = self.run_launcher(launcher, BMC_HPE_ILO5_LEGACY_GRACEFUL_RESTART="false")
        self.assertNotIn(legacy, args)
        # A request on a non-HPE profile fails before anything starts.
        result = subprocess.run(["sh", str(launcher)], env=self.env|{"BMC_HPE_ILO5_LEGACY_GRACEFUL_RESTART": "true"},
                                capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode, 2)
        self.assertIn("requires an hpe_* BMC_HARDWARE_PROFILE", result.stderr)
        self.assertFalse(self.log.exists())
        environment = self.root/"guest/etc/vm/environment"
        environment.write_text(environment.read_text().replace("generic_ami", "hpe_proliant_dl380a_gen11"))
        _, _, args = self.run_launcher(launcher, BMC_HPE_ILO5_LEGACY_GRACEFUL_RESTART="true")
        self.assertIn(legacy, args)
        # The setting is checked before the DHCP wait: without a BMC interface,
        # an invalid value still reports itself.
        (self.root/"guest/sys/class/net/eth0/address").unlink()
        result = subprocess.run(["sh", str(launcher)], env=self.env|{"BMC_HPE_ILO5_LEGACY_GRACEFUL_RESTART": "yes"},
                                capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode, 2)
        self.assertIn("invalid BMC_HPE_ILO5_LEGACY_GRACEFUL_RESTART", result.stderr)
        self.assertFalse(self.log.exists(), "an invalid setting starts nothing")

    def test_guest_launcher_passes_virtual_media_timeout_only_when_set(self):
        # Unset or empty keeps bmc-mock's 30-second media deadline; a set value reaches bmc-mock as its option.
        launcher, _ = self.guest_launcher()
        flag = "--virtual-media-timeout-seconds"
        _, _, default = self.run_launcher(launcher)
        self.assertNotIn(flag, default)
        _, _, empty = self.run_launcher(launcher, BMC_VIRTUAL_MEDIA_TIMEOUT_SECONDS="")
        self.assertEqual(empty, default)
        _, _, args = self.run_launcher(launcher, BMC_VIRTUAL_MEDIA_TIMEOUT_SECONDS="960")
        timeout = args.index(flag)
        self.assertEqual(args[timeout+1], "960")
        self.assertGreater(timeout, args.index("nico/bmc:test"), "the timeout is a bmc-mock argument")
        for invalid in ("0", "015", "10000", "15m", "-1", "1 2"):
            result = subprocess.run(["sh", str(launcher)], env=self.env|{"BMC_VIRTUAL_MEDIA_TIMEOUT_SECONDS": invalid},
                                    capture_output=True, text=True, timeout=10)
            self.assertEqual(result.returncode, 2, invalid)
            self.assertIn("invalid BMC_VIRTUAL_MEDIA_TIMEOUT_SECONDS", result.stderr)
            self.assertFalse(self.log.exists(), "an invalid setting starts nothing")

    def test_guest_launcher_answers_virtual_media_when_queued_only_when_set(self):
        launcher, _ = self.guest_launcher()
        flag = "--virtual-media-returns-when-queued"
        _, _, args = self.run_launcher(launcher)
        self.assertNotIn(flag, args)
        _, _, args = self.run_launcher(launcher, BMC_VIRTUAL_MEDIA_RETURNS_WHEN_QUEUED="false")
        self.assertNotIn(flag, args)
        _, _, args = self.run_launcher(launcher, BMC_VIRTUAL_MEDIA_RETURNS_WHEN_QUEUED="true")
        self.assertIn(flag, args)
        self.assertGreater(args.index(flag), args.index("nico/bmc:test"), "the option is a bmc-mock argument")
        result = subprocess.run(["sh", str(launcher)], env=self.env|{"BMC_VIRTUAL_MEDIA_RETURNS_WHEN_QUEUED": "yes"},
                                capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode, 2)
        self.assertIn("invalid BMC_VIRTUAL_MEDIA_RETURNS_WHEN_QUEUED", result.stderr)
        self.assertFalse(self.log.exists(), "an invalid setting starts nothing")

    def test_guest_launcher_reinserts_virtual_media_on_start_only_when_set(self):
        launcher, _ = self.guest_launcher()
        flag = "--reinsert-virtual-media-on-start"
        _, _, args = self.run_launcher(launcher)
        self.assertNotIn(flag, args)
        _, _, args = self.run_launcher(launcher, BMC_VIRTUAL_MEDIA_REINSERT_ON_START="false")
        self.assertNotIn(flag, args)
        _, _, args = self.run_launcher(launcher, BMC_VIRTUAL_MEDIA_REINSERT_ON_START="true")
        self.assertIn(flag, args)
        result = subprocess.run(["sh", str(launcher)], env=self.env|{"BMC_VIRTUAL_MEDIA_REINSERT_ON_START": "yes"},
                                capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode, 2)
        self.assertIn("invalid BMC_VIRTUAL_MEDIA_REINSERT_ON_START", result.stderr)
        self.assertFalse(self.log.exists(), "an invalid setting starts nothing")

    def test_guest_launcher_passes_graceful_restart_escalation_only_when_set(self):
        # The shim's opt-in GracefulRestart escalation reaches the BMC container
        # only when configured; unset or empty leaves the arguments unchanged.
        launcher, _ = self.guest_launcher()
        _, _, default = self.run_launcher(launcher)
        self.assertFalse(any(arg.startswith("VM_BMC_GRACEFUL_RESTART_FORCE_AFTER") for arg in default))
        _, _, empty = self.run_launcher(launcher, VM_BMC_GRACEFUL_RESTART_FORCE_AFTER="")
        self.assertEqual(empty, default)
        _, _, args = self.run_launcher(launcher, VM_BMC_GRACEFUL_RESTART_FORCE_AFTER="5m")
        setting = args.index("VM_BMC_GRACEFUL_RESTART_FORCE_AFTER=5m")
        self.assertEqual(args[setting-1], "--env")
        self.assertLess(setting, args.index("nico/bmc:test"), "the setting is a podman option, not a bmc-mock argument")
        # An unsafe value fails before anything starts.
        result = subprocess.run(["sh", str(launcher)], env=self.env|{"VM_BMC_GRACEFUL_RESTART_FORCE_AFTER": "5m; true"},
                                capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode, 2)
        self.assertIn("invalid VM_BMC_GRACEFUL_RESTART_FORCE_AFTER", result.stderr)
        self.assertFalse(self.log.exists(), "an invalid setting starts nothing")

    def test_guest_launcher_passes_the_tray_power_settle_time_only_when_set(self):
        # A host BMC serves the tray's AC power cycle only on request; unset or
        # empty leaves the arguments unchanged, so the BMC rejects the cycle.
        launcher, _ = self.guest_launcher()
        option = "--tray-power-settle-seconds"
        _, _, default = self.run_launcher(launcher)
        self.assertNotIn(option, default)
        _, _, empty = self.run_launcher(launcher, BMC_TRAY_POWER_SETTLE_SECONDS="")
        self.assertEqual(empty, default)
        # The fixture is a DPU BMC, which has no tray to cycle: a request there,
        # or an unsafe value, fails before anything starts.
        for value, message in (("30", "requires BMC_MACHINE_ROLE=host"),
                               ("30; true", "invalid BMC_TRAY_POWER_SETTLE_SECONDS")):
            result = subprocess.run(["sh", str(launcher)], env=self.env|{"BMC_TRAY_POWER_SETTLE_SECONDS": value},
                                    capture_output=True, text=True, timeout=10)
            self.assertEqual(result.returncode, 2)
            self.assertIn(message, result.stderr)
            self.assertFalse(self.log.exists(), "an invalid setting starts nothing")
        environment = self.root/"guest/etc/vm/environment"
        environment.write_text(environment.read_text().replace("BMC_MACHINE_ROLE=dpu", "BMC_MACHINE_ROLE=host"))
        _, _, host = self.run_launcher(launcher)
        self.assertNotIn(option, host)
        _, _, args = self.run_launcher(launcher, BMC_TRAY_POWER_SETTLE_SECONDS="30")
        self.assertEqual(args[args.index(option)+1], "30")
        self.assertGreater(args.index(option), args.index("nico/bmc:test"), "the setting is a bmc-mock argument")
        self.assertEqual([arg for arg in args if arg not in (option, "30")], host, "nothing else changes")

    def test_guest_launcher_passes_chassis_serial_only_when_set(self):
        # Unset or empty keeps bmc-mock's MAC-derived serial, which expected
        # machines may name; a set serial reaches the adapter as its option.
        launcher, _ = self.guest_launcher()
        _, _, default = self.run_launcher(launcher)
        self.assertNotIn("--chassis-serial", default)
        _, _, empty = self.run_launcher(launcher, BMC_CHASSIS_SERIAL="")
        self.assertEqual(empty, default)
        _, _, args = self.run_launcher(launcher, BMC_CHASSIS_SERIAL="DSX-CSC-0001")
        serial = args.index("--chassis-serial")
        self.assertEqual(args[serial+1], "DSX-CSC-0001")
        self.assertGreater(serial, args.index("nico/bmc:test"), "the serial is a bmc-mock argument")
        # An unsafe value fails before anything starts.
        for invalid in ("DSX CSC", "DSX;true", "-x"):
            result = subprocess.run(["sh", str(launcher)], env=self.env|{"BMC_CHASSIS_SERIAL": invalid},
                                    capture_output=True, text=True, timeout=10)
            self.assertEqual(result.returncode, 2, invalid)
            self.assertIn("invalid BMC_CHASSIS_SERIAL", result.stderr)
            self.assertFalse(self.log.exists(), "an invalid setting starts nothing")

    def test_guest_launcher_passes_gpus_only_when_set(self):
        # Unset, empty or 0 keeps the BMC's Redfish without processors; a count reaches the adapter with the model
        # and the file that names absent GPUs, which is in the state directory the container already mounts.
        launcher, state = self.guest_launcher()
        environment = self.root/"guest/etc/vm/environment"
        dpu = environment.read_text()
        environment.write_text(dpu.replace("BMC_MACHINE_ROLE=dpu", "BMC_MACHINE_ROLE=host")
                               .replace("generic_ami", "hpe_proliant_dl380a_gen11"))
        _, _, default = self.run_launcher(launcher)
        self.assertFalse([arg for arg in default if "gpu" in arg.lower()])
        for unset in ({"BMC_GPU_COUNT": ""}, {"BMC_GPU_COUNT": "0"},
                      {"BMC_GPU_COUNT": "0", "BMC_GPU_MODEL": "", "BMC_GPU_MANUFACTURER": ""}):
            _, _, args = self.run_launcher(launcher, **unset)
            self.assertEqual(args, default, unset)
        _, _, args = self.run_launcher(launcher, BMC_GPU_COUNT="2", BMC_GPU_MODEL="L40S")
        count = args.index("--gpu-count")
        self.assertGreater(count, args.index("nico/bmc:test"), "the GPUs are bmc-mock arguments")
        self.assertEqual(args[count:count+6], ["--gpu-count", "2", "--gpu-model", "L40S",
                                               "--gpu-absent-file", str(state.parent/"gpu-absent")])
        self.assertNotIn("--gpu-manufacturer", args)
        self.assertEqual([arg for arg in args if arg not in args[count:count+6]], default)
        _, _, args = self.run_launcher(launcher, BMC_GPU_COUNT="255", BMC_GPU_MODEL="GPU-1",
                                       BMC_GPU_MANUFACTURER="Example.Corp")
        self.assertEqual(args[args.index("--gpu-count")+1], "255")
        self.assertEqual(args[args.index("--gpu-manufacturer")+1], "Example.Corp")
        # A value with a space arrives whole, from the process environment and from the environment file, which
        # the VM tooling writes with every value in single quotes.
        _, _, args = self.run_launcher(launcher, BMC_GPU_COUNT="4", BMC_GPU_MODEL="NVIDIA GB200",
                                       BMC_GPU_MANUFACTURER="Example Corp.")
        self.assertEqual(args[args.index("--gpu-model")+1], "NVIDIA GB200")
        self.assertEqual(args[args.index("--gpu-manufacturer")+1], "Example Corp.")
        host = environment.read_text()
        environment.write_text(host+"\nBMC_GPU_COUNT='4'\nBMC_GPU_MODEL='NVIDIA GB200'\n")
        _, _, args = self.run_launcher(launcher)
        count = args.index("--gpu-count")
        self.assertEqual(args[count:count+4], ["--gpu-count", "4", "--gpu-model", "NVIDIA GB200"])
        self.assertEqual([arg for arg in args if arg not in args[count:count+6]], default)
        environment.write_text(host)
        # A setting the adapter would refuse, or an unsafe value, fails before anything starts.
        for invalid, message in (
                ({"BMC_GPU_COUNT": "2"}, "BMC_GPU_COUNT requires BMC_GPU_MODEL"),
                ({"BMC_GPU_MODEL": "L40S"}, "require BMC_GPU_COUNT"),
                ({"BMC_GPU_COUNT": "0", "BMC_GPU_MANUFACTURER": "NVIDIA"}, "require BMC_GPU_COUNT"),
                ({"BMC_GPU_COUNT": "256", "BMC_GPU_MODEL": "L40S"}, "invalid BMC_GPU_COUNT"),
                ({"BMC_GPU_COUNT": "1000", "BMC_GPU_MODEL": "L40S"}, "invalid BMC_GPU_COUNT"),
                ({"BMC_GPU_COUNT": "2; true", "BMC_GPU_MODEL": "L40S"}, "invalid BMC_GPU_COUNT"),
                ({"BMC_GPU_COUNT": "2", "BMC_GPU_MODEL": "L40S; true"}, "invalid BMC_GPU_MODEL"),
                ({"BMC_GPU_COUNT": "2", "BMC_GPU_MODEL": "-x"}, "invalid BMC_GPU_MODEL"),
                *[({"BMC_GPU_COUNT": "2", "BMC_GPU_MODEL": model}, "invalid BMC_GPU_MODEL")
                  for model in ("L40S\ntrue", "L40S'", 'L40S"', "$HOME", "`true`", "L40S\\", " L40S", "L40S ",
                                "L40S\tX", "L40(S)", "L40S&")],
                ({"BMC_GPU_COUNT": "2", "BMC_GPU_MODEL": "L40S", "BMC_GPU_MANUFACTURER": "a;b"},
                 "invalid BMC_GPU_MODEL or BMC_GPU_MANUFACTURER")):
            result = subprocess.run(["sh", str(launcher)], env=self.env|invalid,
                                    capture_output=True, text=True, timeout=10)
            self.assertEqual(result.returncode, 2, invalid)
            self.assertIn(message, result.stderr)
            self.assertFalse(self.log.exists(), "an invalid setting starts nothing")
        # A DPU BMC lists no GPUs.
        environment.write_text(dpu)
        result = subprocess.run(["sh", str(launcher)], env=self.env|{"BMC_GPU_COUNT": "2", "BMC_GPU_MODEL": "L40S"},
                                capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode, 2)
        self.assertIn("BMC_GPU_COUNT requires BMC_MACHINE_ROLE=host", result.stderr)
        self.assertFalse(self.log.exists())

    def test_guest_launcher_gives_a_host_bmc_its_board_power_controller(self):
        # A host BMC whose machine has the board power controller (PCI 1234:11f2) gets the device's register in its
        # container and serves power cycles with it. Without the device nothing changes.
        launcher, _ = self.guest_launcher()
        devices = self.root/"guest/sys/bus/pci/devices"
        launcher.write_text(launcher.read_text().replace("/sys/bus/pci/devices/", str(devices)+"/"))
        option = "--board-power"

        def pci(address, vendor, device):
            (devices/address).mkdir(parents=True)
            for name, value in (("vendor", vendor), ("device", device), ("enable", "0"), ("resource0", "")):
                (devices/address/name).write_text(value+"\n" if value else "")
            return devices/address

        other = pci("0000:00:01.0", "0x1af4", "0x1000")
        environment = self.root/"guest/etc/vm/environment"
        dpu = environment.read_text()
        environment.write_text(dpu.replace("BMC_MACHINE_ROLE=dpu", "BMC_MACHINE_ROLE=host"))
        _, _, plain = self.run_launcher(launcher)
        self.assertNotIn(option, plain)
        self.assertNotIn("--mount", plain)
        board = pci("0000:00:02.0", "0x1234", "0x11f2")
        _, _, args = self.run_launcher(launcher)
        self.assertGreater(args.index(option), args.index("nico/bmc:test"), "the option is a bmc-mock argument")
        mount = args[args.index("--mount")+1]
        # The fixture moves the launcher's /run under the guest directory, the container path included.
        self.assertEqual(mount, f"type=bind,src={(board/'resource0').resolve()},"
                                f"target={self.root/'guest'}/run/vm-board-power")
        self.assertLess(args.index("--mount"), args.index("nico/bmc:test"), "the mount is a container option")
        self.assertEqual([arg for arg in args if arg not in (option, "--mount", mount)], plain, "nothing else changes")
        self.assertEqual((board/"enable").read_text(), "1\n", "the device's memory is enabled")
        self.assertEqual((other/"enable").read_text(), "0\n", "another device is left alone")
        # The settle time only assumes the DPUs lose power; with the device it is a contradiction, not a fallback.
        result = subprocess.run(["sh", str(launcher)], env=self.env|{"BMC_TRAY_POWER_SETTLE_SECONDS": "30"},
                                capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode, 2)
        self.assertIn("remove one", result.stderr)
        self.assertFalse(self.log.exists(), "a contradictory setting starts nothing")
        # Two such devices in one BMC name no board.
        pci("0000:00:03.0", "0x1234", "0x11f2")
        result = subprocess.run(["sh", str(launcher)], env=self.env, capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode, 1)
        self.assertIn("ambiguous board power attachment", result.stderr)
        self.assertFalse(self.log.exists())
        # A DPU BMC manages no board: the device is not looked for.
        environment.write_text(dpu)
        _, _, args = self.run_launcher(launcher)
        self.assertNotIn(option, args)
        self.assertNotIn("--mount", args)

    def test_guest_launcher_runs_the_adapter_entrypoint(self):
        # An image without the adapter (a stale or upstream-only bmc-mock under
        # the same tag) must fail to start, not serve without the VM extensions.
        launcher, _ = self.guest_launcher()
        _, _, args = self.run_launcher(launcher)
        self.assertIn("--entrypoint", args)
        entrypoint = args.index("--entrypoint")
        self.assertEqual(args[entrypoint+1], "/usr/local/bin/vm-bmc-mock")
        self.assertLess(entrypoint, args.index("nico/bmc:test"), "podman reads it before the image")

    def test_mirror_settings_pass_validated_build_arguments(self):
        result,calls=self.run_builder(NICO_BMC_SOURCE_PATH=str(self.source),
                                      NICO_BMC_DEBIAN_MIRROR="https://mirror.example/debian",
                                      NICO_BMC_CARGO_REGISTRY="sparse+https://mirror.example/crates/")
        self.assertEqual(result.returncode,0,result.stderr)
        self.assertIn("DEBIAN_MIRROR=https://mirror.example/debian",calls[0])
        self.assertIn("CARGO_REGISTRY=sparse+https://mirror.example/crates/",calls[0])
        self.log.unlink()
        result,calls=self.run_builder(NICO_BMC_SOURCE_PATH=str(self.source),NICO_BMC_DEBIAN_MIRROR="http://x/ ; rm")
        self.assertNotEqual(result.returncode,0); self.assertEqual(calls,[])
        # The check runs before the source is read, so a missing source is not reached.
        result,calls=self.run_builder(NICO_BMC_SOURCE_PATH=str(self.root/"missing"),NICO_BMC_RUST_IMAGE="rust image")
        self.assertEqual(result.returncode,2,result.stderr); self.assertEqual(calls,[])
        self.assertIn("invalid NICO_BMC_RUST_IMAGE",result.stderr)

    def test_adapter_already_in_source_is_rejected(self):
        (self.source/"crates/vm-bmc-mock").mkdir()
        result,calls=self.run_builder(NICO_BMC_SOURCE_PATH=str(self.source))
        self.assertNotEqual(result.returncode,0); self.assertEqual(calls,[])

    def standalone_launcher(self, extra_environment):
        guest = self.root/"guest"
        for directory in ("etc/vm", "sys/class/net/eth0", "run", "var/lib/vm-bmc-mock"):
            (guest/directory).mkdir(parents=True, exist_ok=True)
        (guest/"sys/class/net/eth0/address").write_text("02:00:00:00:00:01\n")
        (guest/"etc/vm/nico-local-defaults").write_text("")
        (guest/"etc/vm/environment").write_text("\n".join([
            "BMC_MAC=02:00:00:00:00:01", "BMC_MACHINE_ROLE=host",
            "BMC_INSTANCE_INDEX=2", "NICO_BMC_IMAGE=nico/bmc:test",
            "BMC_HARDWARE_PROFILE=generic_ami",
            *["BMC_DPU_"+part+"_FIRMWARE=v1" for part in ("BMC", "UEFI", "CEC", "NIC")],
            *extra_environment,
        ]))
        launcher = self.root/"run-bmc.sh"
        script = (ASSETS/"bmc/run-bmc.sh").read_text()
        for directory in ("/etc/vm/", "/sys/class/net/", "/run/", "/var/lib/vm-bmc-mock", "/var/lib/nico-bmc/"):
            script = script.replace(directory, str(guest)+directory)
        launcher.write_text(script)
        self.tool("ip", 'print("inet 192.0.2.10/24")\n')
        self.tool("timeout", 'pass\n')
        self.tool("podman", '''import json, os, sys
args=sys.argv[1:]
if args[0]=="run":
 with open(os.environ["TEST_LOG"],"a") as f: f.write(json.dumps(args)+"\\n")
elif args[0]=="inspect": print("true")
elif args[0]=="wait": print("0")
''')
        # Fake OpenSSL records each certificate request and writes placeholder PEM files.
        self.tool("openssl", '''import json, os, sys
args=sys.argv[1:]
with open(os.environ["TEST_LOG"],"a") as f: f.write(json.dumps(["openssl"]+args)+"\\n")
open(args[args.index("-keyout")+1],"w").write("key\\n")
open(args[args.index("-out")+1],"w").write("certificate for "+args[args.index("-subj")+1]+"\\n")
''')
        return guest, launcher

    def launch(self, launcher):
        result = subprocess.run(["sh", str(launcher)], env=self.env, capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode, 0, result.stderr)
        calls = [json.loads(line) for line in self.log.read_text().splitlines()]
        self.log.unlink()
        # Leave out the short-lived adapter run that lists leftover virtual media
        # before bmc-mock starts; these tests cover the bmc-mock run itself.
        return [args for args in calls if not (args[0] == "run" and "domblklist" in args)]

    def test_guest_launcher_always_requires_redfish_auth_and_a_self_signed_certificate(self):
        guest, launcher = self.standalone_launcher([])
        calls = self.launch(launcher)
        self.assertEqual([args[0] for args in calls], ["openssl", "run"])
        # The default server name follows the BMC's role and instance.
        self.assertIn("/CN=nico-local-host-bmc-2", calls[0])
        args = calls[1]
        self.assertEqual(args[args.index("--port")+1], "8443")
        self.assertIn("--redfish-auth", args)
        mounted = str(guest)+"/run/nico-bmc-tls"
        self.assertEqual(args[args.index("--cert-path")+1], mounted)
        self.assertIn(str(guest)+"/var/lib/nico-bmc/tls:"+mounted+":ro", args)
        # The removed settings no longer select the image certificate or
        # unauthenticated Redfish.
        environment = guest/"etc/vm/environment"
        environment.write_text(environment.read_text()+"\nBMC_REDFISH_AUTH=false\nBMC_TLS_CERTIFICATE=image\n")
        args = self.launch(launcher)[-1]
        self.assertIn("--redfish-auth", args)
        self.assertIn("--cert-path", args)

    def test_guest_launcher_keeps_its_certificate_across_restarts(self):
        guest, launcher = self.standalone_launcher([
            "BMC_PORT=443", "BMC_TLS_SERVER_NAME=lab-host-bmc-2",
        ])
        tls = guest/"var/lib/nico-bmc/tls"
        first = self.launch(launcher)
        self.assertEqual([args[0] for args in first], ["openssl", "run"])
        self.assertIn("/CN=lab-host-bmc-2", first[0])
        self.assertIn("subjectAltName=DNS:lab-host-bmc-2", first[0])
        args = first[1]
        self.assertEqual(args[args.index("--port")+1], "443")
        self.assertIn("--redfish-auth", args)
        mounted = str(guest)+"/run/nico-bmc-tls"
        self.assertEqual(args[args.index("--cert-path")+1], mounted)
        self.assertIn(str(tls)+":"+mounted+":ro", args)
        self.assertEqual(tls.stat().st_mode & 0o777, 0o700)
        self.assertEqual((tls/"tls.key").stat().st_mode & 0o777, 0o600)
        certificate = (tls/"tls.crt").read_text()
        # A restart keeps the certificate, as a real BMC does.
        second = self.launch(launcher)
        self.assertEqual([args[0] for args in second], ["run"])
        self.assertEqual((tls/"tls.crt").read_text(), certificate)
        # A new server name replaces it.
        environment = guest/"etc/vm/environment"
        environment.write_text(environment.read_text().replace("lab-host-bmc-2", "lab-host-bmc-9"))
        third = self.launch(launcher)
        self.assertEqual([args[0] for args in third], ["openssl", "run"])
        self.assertIn("/CN=lab-host-bmc-9", third[0])
        self.assertEqual((tls/"server-name").read_text(), "lab-host-bmc-9\n")

    def test_guest_launcher_reports_certificate_generation_failure(self):
        guest, launcher = self.standalone_launcher([
            "BMC_PORT=443", "BMC_TLS_SERVER_NAME=lab-host-bmc-2",
        ])
        # OpenSSL fails after writing a partial certificate, as it can when
        # the guest disk is full.
        self.tool("openssl", '''import sys
args=sys.argv[1:]
open(args[args.index("-out")+1],"w").write("partial\\n")
sys.stderr.write("req: unable to write certificate: No space left on device\\n")
sys.exit(1)
''')
        result = subprocess.run(["sh", str(launcher)], env=self.env, capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode, 1, result.stderr)
        # The cause reaches the BMC service log instead of a bare exit status.
        self.assertIn("lab-host-bmc-2", result.stderr)
        self.assertIn("No space left on device", result.stderr)
        self.assertFalse(self.log.exists(), "bmc-mock must not start without its certificate")
        tls = guest/"var/lib/nico-bmc/tls"
        self.assertEqual(sorted(path.name for path in tls.iterdir()), [])

    def test_guest_launcher_rejects_invalid_server_names(self):
        for setting in ("BMC_TLS_SERVER_NAME=bad_name", "BMC_TLS_SERVER_NAME=-lead"):
            _, launcher = self.standalone_launcher([setting])
            result = subprocess.run(["sh", str(launcher)], env=self.env, capture_output=True, text=True, timeout=10)
            self.assertEqual(result.returncode, 2, setting)
            self.assertFalse(self.log.exists(), setting)

    def test_guest_launcher_ejects_media_left_by_previous_run(self):
        launcher, _ = self.guest_launcher()
        listing = ["--connect", "vm:///system", "domblklist", "--details", "power-target"]
        def detach(target):
            return ["--connect", "vm:///system", "detach-disk", "power-target", target, "--persistent"]
        _, adapter, _ = self.run_launcher(launcher)
        self.assertEqual(adapter, [listing])
        _, adapter, _ = self.run_launcher(launcher, TEST_MEDIA="file cdrom sdc vm-media://config\n")
        self.assertEqual(adapter, [listing, detach("sdc")])
        both = "file cdrom sdc vm-media://config\nfile cdrom sdb vm-media://os\n"
        _, adapter, _ = self.run_launcher(launcher, TEST_MEDIA=both)
        self.assertEqual(adapter, [listing, detach("sdb"), detach("sdc")])
        result, adapter, _ = self.run_launcher(launcher, TEST_MEDIA=both, TEST_MEDIA_FAIL="detach-disk")
        self.assertEqual(adapter, [listing, detach("sdb"), detach("sdc")])
        self.assertIn("could not eject virtual media sdb", result.stderr)
        self.assertIn("could not eject virtual media sdc", result.stderr)
        result, adapter, _ = self.run_launcher(launcher, TEST_MEDIA_FAIL="domblklist")
        self.assertEqual(adapter, [listing])
        self.assertIn("could not list virtual media", result.stderr)

if __name__ == "__main__": unittest.main()
