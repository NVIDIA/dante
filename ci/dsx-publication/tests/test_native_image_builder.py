# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Native disk execution must preserve identity and fail before publication."""
import hashlib
import base64
import contextlib
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import signal
import sys
import tempfile
import time
import unittest
from unittest import mock

sys.dont_write_bytecode = True
ROOT = Path(__file__).resolve().parents[3]
SPEC = importlib.util.spec_from_file_location("native_image_builder", ROOT / "src/dante/pkg/dsx/nico_vm/assets/adapter/native-image-builder.py")
BUILDER = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(BUILDER)


def plan():
    return {"schema_version": 1, "recipe": "library/dpu/build", "builder_image": "sha256:" + "a" * 64,
            "source": {"iso_url": "file:///parent.qcow2", "iso_checksum": "sha256:" + "b" * 64,
                       "disk_size": "16G", "output_directory": "output/dpu", "vm_name": "dpu.qcow2",
                       "use_backing_file": True, "format": "qcow2", "ssh_username": "vm", "cd_content": {}},
            "steps": [{"type": "shell", "inline": ["sudo true"], "environment_vars": [], "execute_command": ""}]}


class NativeImageTests(unittest.TestCase):
    def test_plan_rejects_unknown_semantics_and_mutable_or_unsafe_outputs(self):
        BUILDER.validate(plan())
        changes = [("builder_image", "ubuntu:24.04"), ("schema_version", 2)]
        for key, value in changes:
            value_plan = plan(); value_plan[key] = value
            with self.subTest(key=key), self.assertRaises(ValueError):
                BUILDER.validate(value_plan)
        for field, value in [("vm_name", "../escape"), ("output_directory", "/tmp"),
                             ("format", "raw"), ("ssh_username", "root")]:
            value_plan = plan(); value_plan["source"][field] = value
            with self.subTest(field=field), self.assertRaises(ValueError):
                BUILDER.validate(value_plan)
        for step in [{"type": "ansible"}, {"type": "file", "source": "x", "destination": "/tmp/../escape"},
                     {"type": "shell", "inline": ["true"], "environment_vars": ["bad"], "execute_command": ""},
                     {"type": "shell", "inline": ["true"], "environment_vars": [], "execute_command": "chmod +x '<no value>'; sudo -E '<no value>'"},
                     {"type": "shell", "inline": ["true"], "environment_vars": [], "execute_command": "{{ .Unknown }}"}]:
            value_plan = plan(); value_plan["steps"] = [step]
            with self.subTest(step=step), self.assertRaises(ValueError):
                BUILDER.validate(value_plan)

    def test_plan_transport_preserves_templates_and_rejects_corrupt_input_before_docker(self):
        value = plan()
        value["steps"][0].update(execute_command="chmod +x '{{ .Path }}'; {{ .Vars }} '{{ .Path }}'",
                                 environment_vars=["LITERAL={{ .NotAPackerVariable }}"])
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / "plan"
            payload = json.dumps(value).encode()
            path.write_bytes(payload)
            self.assertEqual(BUILDER.load_plan(path), value)
            path.write_bytes(base64.b64encode(payload))
            self.assertEqual(BUILDER.load_plan(path, encoded=True), value)
            for invalid in (b"not base64!", base64.b64encode(b"not JSON"),
                            base64.b64encode(b'{"schema_version": 99}')):
                path.write_bytes(invalid)
                with self.subTest(invalid=invalid), mock.patch.object(BUILDER, "Runner") as runner:
                    with self.assertRaises(ValueError):
                        BUILDER.execute(path, encoded=True)
                    runner.assert_not_called()

    def test_guest_absolute_symlinks_stay_inside_guest(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp); (root / "usr/bin").mkdir(parents=True)
            (root / "bin").symlink_to("/usr/bin")
            self.assertEqual(BUILDER.guest_path(root, "/bin/tool"), root / "usr/bin/tool")
            (root / "loop").symlink_to("/loop")
            with self.assertRaisesRegex(ValueError, "cycle"):
                BUILDER.guest_path(root, "/loop")

    def test_deletions_propagate_without_removing_mountpoints(self):
        self.assertEqual(BUILDER.deleted_roots({"/a", "/a/b", "/keep"}, {"/keep"}, {"/": "/dev/sda1"}), ["/a"])
        with self.assertRaisesRegex(ValueError, "mountpoint"):
            BUILDER.deleted_roots({"/boot", "/boot/efi"}, set(), {"/": "/dev/sda1", "/boot/efi": "/dev/sda15"})

    def test_parent_requires_exact_checksum(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp); image = root / "parent"; image.write_bytes(b"qcow2 fixture")
            source = plan()["source"]; source["iso_url"] = image.as_uri()
            source["iso_checksum"] = "sha256:" + hashlib.sha256(image.read_bytes()).hexdigest()
            self.assertEqual(BUILDER.source_image(source, root), image.resolve())
            source["iso_checksum"] = "sha256:" + "0" * 64
            with self.assertRaisesRegex(ValueError, "checksum"):
                BUILDER.source_image(source, root)

    def test_only_build_cloud_init_wait_is_substituted(self):
        value = "#!/bin/sh\nsudo cloud-init status --wait\nsudo cloud-init clean --logs\necho cloud-init status --wait\n"
        prepared = BUILDER.prepare_script(value)
        self.assertNotIn("\nsudo cloud-init status --wait", prepared)
        self.assertIn("sudo cloud-init clean --logs", prepared)
        self.assertIn("echo cloud-init status --wait", prepared)

    def test_tor_runtime_probe_is_explicitly_replaced_by_offline_validation(self):
        source = (ROOT / "src/dante/pkg/dsx/nico_vm/assets/reference/library/network/tor/install.sh").read_text()
        changed = BUILDER.prepare_script(source, "library/network/tor/arm64/build")
        self.assertNotIn("systemctl restart", changed)
        self.assertNotIn("sysctl -p", changed)
        self.assertIn("systemctl enable frr.service", changed)
        self.assertIn("vtysh -C -f /etc/frr/frr.conf", changed)
        self.assertIn("systemctl is-enabled --quiet frr.service", changed)
        self.assertIn("cloud-init clean --logs", changed)
        self.assertIn("systemctl restart", BUILDER.prepare_script(source, "other"))
        with self.assertRaisesRegex(ValueError, "contract"):
            BUILDER.prepare_script(source.replace("systemctl restart frr", "systemctl restart other"), "library/network/tor/arm64/build")

    def test_partition_growth_preserves_gpt_ids_and_refuses_nonfinal_root(self):
        guest = mock.Mock(); guest.mounts = {"/": "/dev/sda1", "/boot/efi": "/dev/sda15"}
        responses = {"part-to-dev": "/dev/sda", "part-to-partnum": "1", "part-get-parttype": "gpt",
                     "part-list": "[0] = {part_num: 15\npart_end: 1000}\n[1] = {part_num: 1\npart_end: 2000}",
                     "part-get-disk-guid": "disk-id", "part-get-gpt-guid": "partition-id", "blockdev-getsz": "8192"}
        guest.call.side_effect = lambda command, *args: responses.get(command, "")
        BUILDER.grow_root(guest, "/dev/sda1")
        self.assertIn(mock.call("part-resize", "/dev/sda", 1, 8158), guest.call.call_args_list)
        self.assertIn(mock.call("resize2fs", "/dev/sda1"), guest.call.call_args_list)
        self.assertIn(mock.call("mount", "/dev/sda15", "/boot/efi"), guest.call.call_args_list)
        responses["part-list"] = "{part_num: 1\npart_end: 1000}\n{part_num: 15\npart_end: 2000}"
        with self.assertRaisesRegex(ValueError, "final partition"):
            BUILDER.grow_root(guest, "/dev/sda1")

    def test_chroot_cleanup_restores_original_symlinks_and_service_policy_on_error(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp); (root / "etc").mkdir(); (root / "usr/sbin").mkdir(parents=True)
            (root / "etc/resolv.conf").symlink_to("/run/systemd/resolve/resolv.conf")
            policy = root / "usr/sbin/policy-rc.d"; policy.write_text("original policy"); policy.chmod(0o700)
            grub = root / "usr/sbin/update-grub"; grub.write_text("original grub")
            runner = mock.Mock()
            with mock.patch.object(BUILDER.subprocess, "run", return_value=mock.Mock(returncode=0)) as cleanup:
                with self.assertRaisesRegex(RuntimeError, "provisioning"):
                    with BUILDER.mounted_chroot(runner, root):
                        self.assertEqual(policy.read_text(), "#!/bin/sh\nexit 101\n")
                        self.assertFalse((root / "etc/resolv.conf").is_symlink())
                        raise RuntimeError("provisioning failed")
            self.assertEqual(os.readlink(root / "etc/resolv.conf"), "/run/systemd/resolve/resolv.conf")
            self.assertEqual(policy.read_text(), "original policy")
            self.assertEqual(policy.stat().st_mode & 0o777, 0o700)
            self.assertEqual(grub.read_text(), "original grub")
            self.assertEqual(list(root.rglob("*.dante-native-original")), [])
            self.assertGreaterEqual(cleanup.call_count, 10)

    def test_chroot_cleanup_restores_unchanged_resolver_content_and_mode(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp); (root / "etc").mkdir()
            resolver = root / "etc/resolv.conf"
            resolver.write_bytes(b"nameserver 192.0.2.53\n")
            resolver.chmod(0o600)
            with mock.patch.object(BUILDER.subprocess, "run", return_value=mock.Mock(returncode=0)):
                with BUILDER.mounted_chroot(mock.Mock(), root):
                    self.assertEqual(resolver.read_bytes(), Path("/etc/resolv.conf").read_bytes())
                    self.assertEqual(resolver.stat().st_mode & 0o777, 0o644)
            self.assertEqual(resolver.read_bytes(), b"nameserver 192.0.2.53\n")
            self.assertEqual(resolver.stat().st_mode & 0o777, 0o600)
            self.assertEqual(list(root.rglob("*.dante-native-original")), [])
            self.assertFalse((root / "usr/sbin/policy-rc.d").exists())

    def test_chroot_setup_resolver_write_failure_restores_original_backup(self):
        for partial in (False, True):
            with self.subTest(partial=partial), tempfile.TemporaryDirectory() as temp:
                root = Path(temp); (root / "etc").mkdir()
                resolver = root / "etc/resolv.conf"
                resolver.symlink_to("../run/systemd/resolve/stub-resolv.conf")
                real_write = Path.write_bytes
                def write(path, data):
                    if path == resolver:
                        if partial:
                            real_write(path, b"partial resolver contents")
                        raise OSError("resolver injection failed")
                    return real_write(path, data)
                with mock.patch.object(BUILDER.Path, "write_bytes", write), \
                     mock.patch.object(BUILDER.subprocess, "run", return_value=mock.Mock(returncode=0)) as cleanup:
                    with self.assertRaisesRegex(OSError, "resolver injection failed"):
                        with BUILDER.mounted_chroot(mock.Mock(), root):
                            self.fail("Provisioning must not begin after setup fails")
                self.assertEqual(os.readlink(resolver), "../run/systemd/resolve/stub-resolv.conf")
                self.assertEqual(list(root.rglob("*.dante-native-original")), [])
                self.assertGreaterEqual(cleanup.call_count, 10)

    def test_chroot_cleanup_preserves_explicit_resolver_changes_but_restores_service_tools(self):
        for change in ("symlink", "content", "delete"):
            for failed in (False, True):
                with self.subTest(change=change, failed=failed), tempfile.TemporaryDirectory() as temp:
                    root = Path(temp); (root / "etc").mkdir(); (root / "usr/sbin").mkdir(parents=True)
                    resolver = root / "etc/resolv.conf"
                    resolver.symlink_to("../run/systemd/resolve/stub-resolv.conf")
                    policy = root / "usr/sbin/policy-rc.d"
                    policy.write_text("original policy"); policy.chmod(0o700)
                    grub = root / "usr/sbin/update-grub"
                    grub.write_text("original grub"); grub.chmod(0o750)
                    outcome = self.assertRaisesRegex(RuntimeError, "provision failed") if failed else contextlib.nullcontext()
                    with mock.patch.object(BUILDER.subprocess, "run", return_value=mock.Mock(returncode=0)), outcome:
                        with BUILDER.mounted_chroot(mock.Mock(), root):
                            self.assertFalse(resolver.is_symlink())
                            if change == "content":
                                resolver.write_bytes(b"nameserver 198.51.100.53\n")
                                resolver.chmod(0o640)
                            else:
                                resolver.unlink()
                                if change == "symlink":
                                    # The runtime-managed target is deliberately
                                    # absent during offline image provisioning.
                                    resolver.symlink_to("/run/systemd/resolve/resolv.conf")
                            policy.write_text("provisioner policy change")
                            grub.unlink()
                            if failed:
                                raise RuntimeError("provision failed")
                    if change == "symlink":
                        self.assertTrue(resolver.is_symlink())
                        self.assertEqual(os.readlink(resolver), "/run/systemd/resolve/resolv.conf")
                    elif change == "content":
                        self.assertFalse(resolver.is_symlink())
                        self.assertEqual(resolver.read_bytes(), b"nameserver 198.51.100.53\n")
                        self.assertEqual(resolver.stat().st_mode & 0o777, 0o640)
                    else:
                        self.assertFalse(resolver.exists() or resolver.is_symlink())
                    self.assertEqual(policy.read_text(), "original policy")
                    self.assertEqual(policy.stat().st_mode & 0o777, 0o700)
                    self.assertEqual(grub.read_text(), "original grub")
                    self.assertEqual(grub.stat().st_mode & 0o777, 0o750)
                    self.assertEqual(list(root.rglob("*.dante-native-original")), [])

    def test_guest_session_failure_closes_appliance(self):
        runner = mock.Mock()
        runner.run.side_effect = ["GUESTFISH_PID=123; export GUESTFISH_PID", "", "", "/dev/sda1\n/dev/sdb1"]
        with mock.patch.object(BUILDER.subprocess, "run") as cleanup:
            with self.assertRaisesRegex(ValueError, "one Linux root"):
                with BUILDER.Guest(runner, Path("disk")):
                    self.fail("Unexpected successful inspection")
            self.assertEqual(cleanup.call_args.args[0], ["guestfish", "--remote", "exit"])

    def test_native_guest_architecture_must_match_host_before_mounting(self):
        for host, guest in (("x86_64", "aarch64"), ("aarch64", "x86_64")):
            runner = mock.Mock()
            runner.run.side_effect = ["GUESTFISH_PID=123; export GUESTFISH_PID", "", "", "/dev/sda1", guest]
            with self.subTest(host=host, guest=guest), \
                 mock.patch.object(BUILDER.platform, "machine", return_value=host), \
                 mock.patch.object(BUILDER.subprocess, "run") as cleanup:
                with self.assertRaisesRegex(ValueError, "match the provisioning host"):
                    with BUILDER.Guest(runner, Path("disk")):
                        self.fail("Cross-architecture chroot was allowed")
                self.assertEqual(cleanup.call_args.args[0], ["guestfish", "--remote", "exit"])
        self.assertEqual(BUILDER.native_architecture("x86_64"), "amd64")
        self.assertEqual(BUILDER.native_architecture("aarch64"), "arm64")

    def test_native_loop_failure_unmounts_partitions_and_releases_device(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp) / "root"; root.mkdir()
            runner = mock.Mock()
            def command(args, **_kwargs):
                if args[0] == "losetup":
                    return "/dev/loop99999"
                if args[0] == "blkid":
                    return "preserved-uuid"
                return ""
            runner.run.side_effect = command
            loop = mock.MagicMock(); loop.__enter__.return_value = "/dev/loop99999"
            real_stat = BUILDER.Path.stat
            def file_stat(path, *args, **kwargs):
                if str(path) == "/dev/loop99999p1":
                    return mock.Mock(st_mode=BUILDER.stat.S_IFBLK, st_rdev=os.makedev(7, 99999))
                return real_stat(path, *args, **kwargs)
            with mock.patch.object(BUILDER.Path, "read_text", return_value="7:99999"), \
                 mock.patch.object(BUILDER.Path, "stat", file_stat), \
                 mock.patch.object(BUILDER, "loop_disk", return_value=loop), \
                 mock.patch.object(BUILDER, "mounted_chroot", return_value=contextlib.nullcontext()), \
                 mock.patch.object(BUILDER, "provision", side_effect=RuntimeError("provision failed")), \
                 mock.patch.object(BUILDER.subprocess, "run", return_value=mock.Mock(returncode=0)) as cleanup:
                with self.assertRaisesRegex(RuntimeError, "provision failed"):
                    BUILDER.provision_loop(runner, Path(temp) / "disk.qcow2", root, plan(),
                                           {"/": "/dev/sda1"}, {"/": "preserved-uuid"}, Path("/parent.qcow2"))
            self.assertEqual(cleanup.call_args_list[0].args[0], ["umount", str(root)])
            loop.__exit__.assert_called_once()

    def test_loop_attachment_sets_autoclear_atomically_and_closes_on_failure(self):
        with tempfile.TemporaryDirectory() as temp:
            raw = Path(temp) / "disk.raw"; raw.write_bytes(b"\0" * 512)
            control = mock.MagicMock(); control.__enter__.return_value.fileno.return_value = 99
            details = mock.Mock(st_mode=BUILDER.stat.S_IFBLK, st_rdev=os.makedev(7, 23))
            with mock.patch("builtins.open", return_value=control), \
                 mock.patch.object(BUILDER.Path, "exists", return_value=True), \
                 mock.patch.object(BUILDER.Path, "stat", return_value=details), \
                 mock.patch.object(BUILDER.os, "open", return_value=100), \
                 mock.patch.object(BUILDER.os, "close") as close, \
                 mock.patch.object(BUILDER.fcntl, "ioctl", side_effect=[23, 0]) as ioctl:
                with self.assertRaisesRegex(RuntimeError, "cancelled"):
                    with BUILDER.loop_disk(raw) as device:
                        self.assertEqual(device, "/dev/loop23")
                        raise RuntimeError("cancelled")
                config = ioctl.call_args.args[2]
                self.assertEqual(len(config), 304)
                self.assertEqual(BUILDER.struct.unpack_from("=I", config, 60)[0], 12)
                close.assert_called_once_with(100)

    def test_cleanup_owner_is_labeled_and_cannot_change_docker_arguments(self):
        with mock.patch.dict(os.environ, DANTE_VM_NATIVE_OWNER="run-123.attempt-1"):
            self.assertEqual(BUILDER.owner_labels(), ["--label", "io.dante.native-owner=run-123.attempt-1"])
        with mock.patch.dict(os.environ, DANTE_VM_NATIVE_OWNER="bad\n--privileged"):
            with self.assertRaises(ValueError):
                BUILDER.owner_labels()

    def test_runner_times_out_the_entire_process_group(self):
        with self.assertRaises(subprocess.TimeoutExpired):
            BUILDER.Runner(1).run(["/bin/sh", "-c", "sleep 30 & wait"], timeout=0.05)

    def test_backing_chain_preserves_local_layer_paths_and_rejects_cycles(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp).resolve()
            base, parent = root / "base.qcow2", root / "parent.qcow2"
            base.touch(); parent.touch()
            runner = mock.Mock()
            runner.run.side_effect = [json.dumps({"format": "qcow2", "backing-filename": "base.qcow2"}), json.dumps({"format": "qcow2"})]
            self.assertEqual(BUILDER.backing_files(runner, plan()["builder_image"], parent), [parent, base])
            self.assertIn(f"type=bind,src={base},dst={base},readonly", runner.run.call_args.args[0])
            runner.run.side_effect = [json.dumps({"format": "qcow2", "backing-filename": "parent.qcow2"})]
            with self.assertRaisesRegex(ValueError, "cyclic"):
                BUILDER.backing_files(runner, plan()["builder_image"], parent)

    def test_execution_never_commits_incomplete_output_and_cleans_container(self):
        for host, architecture in (("x86_64", "amd64"), ("aarch64", "arm64")):
            with self.subTest(host=host), tempfile.TemporaryDirectory() as temp:
                root = Path(temp); p = root / "plan.json"; p.write_text(json.dumps(plan()))
                parent = root / "parent.qcow2"; parent.write_bytes(b"parent")
                runner = mock.Mock(); runner.run.side_effect = [host, RuntimeError("provisioning failed")]
                with mock.patch.object(BUILDER.platform, "machine", return_value=host), \
                     mock.patch.object(BUILDER.Path, "cwd", return_value=root), \
                     mock.patch.object(BUILDER, "source_image", return_value=parent), \
                     mock.patch.object(BUILDER, "backing_files", return_value=[parent]), \
                     mock.patch.object(BUILDER, "Runner", return_value=runner), \
                     mock.patch.object(BUILDER.subprocess, "run", return_value=mock.Mock(returncode=0)) as cleanup:
                    with self.assertRaisesRegex(RuntimeError, "provisioning"):
                        BUILDER.execute(p)
                self.assertFalse((root / "output/dpu/dpu.qcow2").exists())
                self.assertTrue(any(c.args[0][:3] == ["docker", "rm", "--force"] for c in cleanup.call_args_list))
                command = runner.run.call_args.args[0]
                self.assertEqual(command[command.index("--platform") + 1], "linux/" + architecture)
                self.assertIn("--privileged", command)
                self.assertNotIn("/var/run/docker.sock", " ".join(command))

    def test_execution_rejects_mismatched_docker_host_before_source_or_output_access(self):
        for host, docker in (("x86_64", "aarch64"), ("aarch64", "x86_64")):
            with self.subTest(host=host, docker=docker), tempfile.TemporaryDirectory() as temp:
                root = Path(temp)
                p = root / "plan.json"; p.write_text(json.dumps(plan()))
                runner = mock.Mock(); runner.run.return_value = docker
                with mock.patch.object(BUILDER.platform, "machine", return_value=host), \
                     mock.patch.object(BUILDER.Path, "cwd", return_value=root), \
                     mock.patch.object(BUILDER, "Runner", return_value=runner), \
                     mock.patch.object(BUILDER, "source_image") as source:
                    with self.assertRaisesRegex(ValueError, "matching Docker host architecture"):
                        BUILDER.execute(p)
                runner.run.assert_called_once_with(["docker", "info", "--format", "{{.Architecture}}"],
                                                   capture=True, timeout=30)
                source.assert_not_called()
                self.assertFalse((root / "output").exists())

    def test_forced_rebuild_replaces_output_only_after_success(self):
        for failure in (None, "provision", "receipt", "missing", "rebase", "timeout", "cancel"):
            with self.subTest(failure=failure), tempfile.TemporaryDirectory() as temp:
                root = Path(temp).resolve()
                p = root / "plan.json"; p.write_text(json.dumps(plan()))
                parent = root / "parent.qcow2"; parent.write_bytes(b"parent disk")
                output = root / "output/dpu/dpu.qcow2"
                output.parent.mkdir(parents=True); output.write_bytes(b"previous complete disk")
                original_inode = output.stat().st_ino
                runner = mock.Mock()

                def run(args, **kwargs):
                    if args[:2] == ["docker", "info"]:
                        return "aarch64"
                    # The previous image remains usable through provisioning,
                    # receipt validation and the final backing-path rewrite.
                    self.assertEqual(output.read_bytes(), b"previous complete disk")
                    self.assertEqual(output.stat().st_ino, original_inode)
                    if "rebase" in args:
                        if failure == "rebase":
                            raise RuntimeError("rebase failed")
                        return ""
                    self.assertIn("/tool/native-image-container.sh", args)
                    mount = next(str(x) for x in args if str(x).startswith("type=bind,src=") and str(x).endswith(",dst=/work"))
                    work = Path(mount.removeprefix("type=bind,src=").removesuffix(",dst=/work"))
                    if failure != "missing":
                        (work / "result.qcow2").write_bytes(b"new complete disk")
                    (work / "complete.json").write_text(json.dumps({"schema_version": 1, "complete": failure != "receipt"}))
                    if failure == "provision":
                        raise RuntimeError("provision failed")
                    if failure == "timeout":
                        raise subprocess.TimeoutExpired("docker", 1)
                    if failure == "cancel":
                        raise BUILDER.Cancelled(signal.SIGTERM)
                    return ""

                runner.run.side_effect = run
                with mock.patch.object(BUILDER.platform, "machine", return_value="aarch64"), \
                     mock.patch.object(BUILDER.Path, "cwd", return_value=root), \
                     mock.patch.object(BUILDER, "source_image", return_value=parent), \
                     mock.patch.object(BUILDER, "backing_files", return_value=[parent]), \
                     mock.patch.object(BUILDER, "Runner", return_value=runner), \
                     mock.patch.object(BUILDER.subprocess, "run", return_value=mock.Mock(returncode=0)):
                    if failure:
                        with self.assertRaises((ValueError, RuntimeError, subprocess.TimeoutExpired, BUILDER.Cancelled)):
                            BUILDER.execute(p, force=True)
                    else:
                        BUILDER.execute(p, force=True)
                self.assertEqual(output.read_bytes(), b"previous complete disk" if failure else b"new complete disk")
                self.assertEqual(parent.read_bytes(), b"parent disk")
                self.assertEqual(list(output.parent.glob("dante-native-image-*")), [])

    def test_existing_outputs_require_force_and_cannot_alias_inputs(self):
        for kind in ("ordinary", "directory", "symlink", "same-source", "hardlink-source", "backing-layer"):
            with self.subTest(kind=kind), tempfile.TemporaryDirectory() as temp:
                root = Path(temp).resolve()
                p = root / "plan.json"; p.write_text(json.dumps(plan()))
                parent = root / "parent.qcow2"; parent.write_bytes(b"source disk")
                output = root / "output/dpu/dpu.qcow2"; output.parent.mkdir(parents=True)
                chain = [parent]
                if kind == "directory":
                    output.mkdir()
                elif kind == "symlink":
                    output.symlink_to(parent)
                elif kind == "hardlink-source":
                    output.hardlink_to(parent)
                else:
                    output.write_bytes(b"previous complete disk")
                    if kind == "same-source":
                        parent = output; chain = [output]
                    elif kind == "backing-layer":
                        chain.append(output)
                expected = {"ordinary": "already exists", "directory": "regular file", "symlink": "escapes recipe"}.get(kind, "aliases a source")
                runner = mock.Mock(); runner.run.return_value = "aarch64"
                with mock.patch.object(BUILDER.platform, "machine", return_value="aarch64"), \
                     mock.patch.object(BUILDER.Path, "cwd", return_value=root), \
                     mock.patch.object(BUILDER, "source_image", return_value=parent), \
                     mock.patch.object(BUILDER, "backing_files", return_value=chain), \
                     mock.patch.object(BUILDER, "Runner", return_value=runner):
                    with self.assertRaisesRegex(ValueError, expected):
                        BUILDER.execute(p, force=kind != "ordinary")
                self.assertEqual(runner.run.call_count, 1)
                self.assertEqual(parent.read_bytes(), b"previous complete disk" if kind == "same-source" else b"source disk")

    def test_sigterm_stops_child_and_removes_named_container(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp).resolve()
            parent = root / "parent.qcow2"; parent.write_bytes(b"parent")
            value = plan(); value["source"]["iso_url"] = parent.as_uri()
            value["source"]["iso_checksum"] = "sha256:" + BUILDER.digest(parent)
            (root / "plan.json").write_text(json.dumps(value))
            docker = root / "docker"
            docker.write_text("#!" + sys.executable + "\n" + """
import json, os, pathlib, sys, time
root = pathlib.Path(os.environ['TEST_NATIVE_ROOT'])
if sys.argv[1] == 'info':
    print('aarch64')
elif '--entrypoint' in sys.argv and 'qemu-img' in sys.argv:
    print(json.dumps({'format': 'qcow2'}))
elif sys.argv[1] == 'rm':
    (root / 'running').unlink(missing_ok=True)
    (root / 'cleaned').write_text('yes')
else:
    (root / 'running').write_text(str(os.getpid()))
    time.sleep(60)
""")
            docker.chmod(0o755)
            env = dict(os.environ, PATH=str(root) + os.pathsep + os.environ["PATH"], TEST_NATIVE_ROOT=str(root))
            # The isolated CLI process must use the same ARM host as its Docker
            # fixture, independently of the architecture running this test.
            launch = """
import runpy, sys
from unittest import mock
sys.argv = sys.argv[1:]
with mock.patch('platform.machine', return_value='aarch64'):
    runpy.run_path(sys.argv[0], run_name='__main__')
"""
            process = subprocess.Popen([sys.executable, "-c", launch, str(SPEC.origin), "plan.json"], cwd=root, env=env,
                                       stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
            try:
                deadline = time.monotonic() + 10
                while not (root / "running").exists() and time.monotonic() < deadline:
                    if process.poll() is not None:
                        self.fail(process.communicate())
                    time.sleep(0.02)
                self.assertTrue((root / "running").exists())
                child = int((root / "running").read_text())
                process.send_signal(signal.SIGTERM)
                stdout, stderr = process.communicate(timeout=10)
                self.assertEqual(process.returncode, 143, stdout + stderr)
                self.assertTrue((root / "cleaned").exists())
                self.assertFalse((root / "running").exists())
                self.assertFalse((root / "output/dpu/dpu.qcow2").exists())
                with self.assertRaises(ProcessLookupError):
                    os.kill(child, 0)
            finally:
                if process.poll() is None:
                    process.kill(); process.communicate()


if __name__ == "__main__":
    unittest.main()
