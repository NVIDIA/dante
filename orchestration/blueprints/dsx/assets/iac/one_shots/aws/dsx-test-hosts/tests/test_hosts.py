# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Offline safety regressions: no AWS credentials, network, or Terraform required."""

import argparse
import contextlib
import importlib.util
import io
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest import mock


SPEC = importlib.util.spec_from_file_location("hosts", Path(__file__).resolve().parents[1] / "hosts.py")
hosts = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(hosts)

ACCOUNT = "123456789012"
INSTANCE = "i-0123456789abcdef0"
OTHER_INSTANCE = "i-fedcba98765432100"


class WorkspaceTest(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name).resolve()
        self.workspace = self.root / "lab"
        self.public_key = self.root / "test.pub"
        self.public_key.write_text("ssh-ed25519 dGVzdA== unit-test\n")
        args = hosts.parser().parse_args([
            "init", "--workspace", str(self.workspace), "--profile", "team-sso",
            "--region", "us-west-2", "--expected-account-id", ACCOUNT, "--name", "team-lab",
            "--zone", "us-west-2a", "--ssh-public-key", str(self.public_key),
            "--ssh-cidr", "192.0.2.10/32",
        ])
        with mock.patch.object(hosts, "resolve_ami", return_value="ami-0123456789abcdef0"), \
                mock.patch.object(hosts, "terraform"), contextlib.redirect_stdout(io.StringIO()):
            hosts.initialize(args)
        self.config = hosts.read_json(self.workspace / hosts.MANIFEST)

    def save_plan(self, *, destroy=False):
        (self.workspace / hosts.PLAN).write_bytes(b"unit-test-saved-plan")
        hosts.write_json(self.workspace / hosts.PLAN_METADATA, {
            "destroy": destroy,
            "plan_sha256": hosts.digest(self.workspace / hosts.PLAN),
            "inputs": hosts.input_hashes(self.workspace),
        })

    def state(self):
        return {"values": {"root_module": {"resources": [
            {"mode": "managed", "type": "aws_instance", "name": "hosts", "index": "lab-01",
             "values": {"id": INSTANCE}},
            {"mode": "managed", "type": "aws_instance", "name": "unrelated", "index": "other",
             "values": {"id": OTHER_INSTANCE}},
            {"mode": "data", "type": "aws_instance", "name": "hosts", "values": {"id": OTHER_INSTANCE}},
        ], "child_modules": [{"resources": [
            {"mode": "managed", "type": "aws_instance", "name": "hosts", "values": {"id": OTHER_INSTANCE}},
        ]}]}}}

    def live(self, *, deployment="team-lab"):
        return {"Reservations": [{"Instances": [{
            "InstanceId": INSTANCE, "State": {"Name": "running"}, "InstanceType": "m8g.metal-24xl",
            "PublicIpAddress": "192.0.2.20", "PrivateIpAddress": "10.0.0.10",
            "Tags": [{"Key": "Deployment", "Value": deployment},
                     {"Key": "ManagedBy", "Value": "dante"},
                     {"Key": "Name", "Value": "team-lab-lab-01"}],
        }]}]}

    def test_init_defaults_one_pinned_arm_host_in_private_workspace(self):
        variables = hosts.read_json(self.workspace / hosts.VARIABLES)
        self.assertEqual(list(variables["instances"]), ["lab-01"])
        self.assertEqual(variables["instances"]["lab-01"]["ami_id"], "ami-0123456789abcdef0")
        self.assertEqual(variables["instances"]["lab-01"]["instance_type"], "m8g.metal-24xl")
        self.assertEqual(self.workspace.stat().st_mode & 0o777, 0o700)
        self.assertEqual((self.workspace / hosts.MANIFEST).stat().st_mode & 0o777, 0o600)
        self.assertNotIn("aws_profile", variables)
        self.assertEqual(hosts.load_workspace(str(self.workspace))[1]["profile"], "team-sso")

    def test_per_host_key_changes_invalidate_saved_plan(self):
        developer_key = self.root / "developer.pub"
        developer_key.write_text("ssh-ed25519 ZGV2ZWxvcGVy developer\n")
        variables = hosts.read_json(self.workspace / hosts.VARIABLES)
        variables["instances"]["lab-01"]["ssh_public_key_paths"] = [str(developer_key)]
        hosts.write_json(self.workspace / hosts.VARIABLES, variables)
        self.save_plan()
        developer_key.write_text("ssh-ed25519 Y2hhbmdlZA== changed\n")
        with mock.patch.object(hosts, "terraform_json") as show, self.assertRaisesRegex(hosts.Error, "changed since planning"):
            hosts.reviewed_plan(self.workspace, self.config, {}, False, False)
        show.assert_not_called()

    def test_init_supports_more_than_three_hosts_and_distributes_zones(self):
        target = self.root / "larger-lab"
        args = hosts.parser().parse_args([
            "init", "--workspace", str(target), "--profile", "team-sso", "--region", "us-west-2",
            "--expected-account-id", ACCOUNT, "--name", "larger-lab", "--host-count", "4",
            "--zone", "us-west-2a", "--zone", "us-west-2b",
            "--ssh-public-key", str(self.public_key), "--ssh-cidr", "192.0.2.10/32",
        ])
        with mock.patch.object(hosts, "resolve_ami", return_value="ami-0123456789abcdef0"), \
                mock.patch.object(hosts, "terraform"), contextlib.redirect_stdout(io.StringIO()):
            hosts.initialize(args)
        instances = hosts.read_json(target / hosts.VARIABLES)["instances"]
        self.assertEqual(len(instances), 4)
        self.assertEqual([host["availability_zone"] for host in instances.values()],
                         ["us-west-2a", "us-west-2b", "us-west-2a", "us-west-2b"])

    def test_workspace_inside_git_is_rejected(self):
        (self.root / ".git").mkdir()
        with self.assertRaisesRegex(hosts.Error, "outside every Git"):
            hosts.external_workspace(self.workspace)

    def test_unrestricted_and_noncanonical_unrestricted_cidrs_are_rejected(self):
        for value in ("0.0.0.0/0", "192.0.2.10/0", "::/0"):
            with self.subTest(value=value), self.assertRaises(hosts.Error):
                hosts.ssh_cidr(value)

    def test_private_key_content_and_multiple_public_keys_are_rejected(self):
        for value in ("-----BEGIN OPENSSH PRIVATE KEY-----\n", "ssh-ed25519 dGVzdA==\nssh-ed25519 dGVzdA==\n"):
            self.public_key.write_text(value)
            with self.assertRaises(hosts.Error):
                hosts.public_key_path(self.public_key)

    def test_source_tampering_is_rejected(self):
        with (self.workspace / "main.tf").open("a") as source:
            source.write("\n# changed\n")
        with self.assertRaisesRegex(hosts.Error, "sources changed"):
            hosts.load_workspace(self.workspace)

    def test_unexpected_tf_source_and_alternate_backend_are_rejected(self):
        (self.workspace / "override.tf").write_text("# unexpected")
        with self.assertRaisesRegex(hosts.Error, "Unexpected Terraform"):
            hosts.load_workspace(self.workspace)
        (self.workspace / "override.tf").unlink()
        (self.workspace / ".terraform").mkdir()
        hosts.write_json(self.workspace / ".terraform" / "terraform.tfstate", {"backend": {"type": "s3"}})
        with self.assertRaisesRegex(hosts.Error, "original local"):
            hosts.load_workspace(self.workspace)

    def test_changed_configuration_invalidates_saved_plan(self):
        self.save_plan()
        variables = hosts.read_json(self.workspace / hosts.VARIABLES)
        variables["instances"]["lab-01"]["root_volume_size"] = 2048
        hosts.write_json(self.workspace / hosts.VARIABLES, variables)
        with mock.patch.object(hosts, "terraform_json") as show, self.assertRaisesRegex(hosts.Error, "changed since planning"):
            hosts.reviewed_plan(self.workspace, self.config, {}, False, False)
        show.assert_not_called()

    def test_changed_public_key_invalidates_saved_plan(self):
        self.save_plan()
        self.public_key.write_text("ssh-ed25519 dGVzdA== different-comment\n")
        with self.assertRaisesRegex(hosts.Error, "changed since planning"):
            hosts.reviewed_plan(self.workspace, self.config, {}, False, False)

    def test_changed_saved_plan_is_rejected(self):
        self.save_plan()
        (self.workspace / hosts.PLAN).write_bytes(b"different-plan")
        with self.assertRaisesRegex(hosts.Error, "saved plan changed"):
            hosts.reviewed_plan(self.workspace, self.config, {}, False, False)

    def test_destroy_requires_destroy_plan_and_apply_rejects_destroy_plan(self):
        for stored, requested in ((False, True), (True, False)):
            with self.subTest(stored=stored, requested=requested):
                self.save_plan(destroy=stored)
                with self.assertRaisesRegex(hosts.Error, "matching plan"):
                    hosts.reviewed_plan(self.workspace, self.config, {}, requested, False)

    def test_replacement_is_blocked_without_explicit_allow_delete(self):
        self.save_plan()
        data = {"resource_changes": [{"address": 'aws_instance.hosts["lab-01"]',
                                      "change": {"actions": ["delete", "create"]}}]}
        with mock.patch.object(hosts, "terraform_json", return_value=data):
            with self.assertRaisesRegex(hosts.Error, "deletes or replaces"):
                hosts.reviewed_plan(self.workspace, self.config, {}, False, False)
            self.assertEqual(hosts.reviewed_plan(self.workspace, self.config, {}, False, True),
                             ['aws_instance.hosts["lab-01"]'])

    def test_failed_plan_removes_previous_plan_authorization(self):
        self.save_plan()
        with mock.patch.object(hosts, "terraform", side_effect=hosts.Error("planning failed")), self.assertRaises(hosts.Error):
            hosts.plan(self.workspace, self.config, {})
        self.assertFalse((self.workspace / hosts.PLAN_METADATA).exists())

    def test_stop_uses_only_owned_state_ids_and_checks_live_tags(self):
        replies = [self.live(), {"StoppingInstances": []}]
        args = argparse.Namespace(command="stop", yes=True)
        with mock.patch.object(hosts, "terraform_json", return_value=self.state()), \
                mock.patch.object(hosts, "aws_json", side_effect=replies) as aws, \
                contextlib.redirect_stdout(io.StringIO()):
            hosts.host_action(self.workspace, self.config, {}, args)
        self.assertEqual(aws.call_args_list[0].args[2:], ("ec2", "describe-instances", "--instance-ids", INSTANCE))
        self.assertEqual(aws.call_args_list[1].args[2:], ("ec2", "stop-instances", "--instance-ids", INSTANCE))
        self.assertNotIn(OTHER_INSTANCE, str(aws.call_args_list))

    def test_wrong_live_ownership_blocks_stop(self):
        with mock.patch.object(hosts, "terraform_json", return_value=self.state()), \
                mock.patch.object(hosts, "aws_json", return_value=self.live(deployment="another-team")) as aws, \
                self.assertRaisesRegex(hosts.Error, "ownership tags"):
            hosts.host_action(self.workspace, self.config, {}, argparse.Namespace(command="stop", yes=True))
        self.assertEqual(aws.call_count, 1)

    def test_missing_live_host_blocks_partial_stop(self):
        with mock.patch.object(hosts, "terraform_json", return_value=self.state()), \
                mock.patch.object(hosts, "aws_json", return_value={"Reservations": []}) as aws, \
                self.assertRaisesRegex(hosts.Error, "partial operation"):
            hosts.host_action(self.workspace, self.config, {}, argparse.Namespace(command="stop", yes=True))
        self.assertEqual(aws.call_count, 1)


class AuthenticationTest(unittest.TestCase):
    def setUp(self):
        self.config = {"aws_bin": "chosen-aws", "profile": "chosen-team", "region": "us-west-2",
                       "expected_account_id": ACCOUNT}
        self.credentials = {"AccessKeyId": "test-exported-access", "SecretAccessKey": "test-exported-secret",
                            "SessionToken": "test-exported-token"}

    def test_selected_profile_wins_and_environment_overrides_are_removed(self):
        inherited = {"AWS_PROFILE": "wrong-profile", "AWS_ACCESS_KEY_ID": "stale-access",
                     "AWS_SECRET_ACCESS_KEY": "stale-secret", "AWS_WEB_IDENTITY_TOKEN_FILE": "/wrong/token",
                     "TF_VAR_region": "other-region", "TF_CLI_ARGS_apply": "-auto-approve", "TF_DATA_DIR": "/wrong/state",
                     "TF_LOG": "TRACE"}
        with mock.patch.dict(os.environ, inherited, clear=True), \
                mock.patch.object(hosts, "json_command", side_effect=[self.credentials, {"Account": ACCOUNT}]) as command:
            env = hosts.session_environment(self.config)
        export = command.call_args_list[0]
        self.assertEqual(export.args[0], ["chosen-aws", "configure", "export-credentials", "--profile", "chosen-team", "--format", "process"])
        self.assertNotIn("AWS_ACCESS_KEY_ID", export.kwargs["env"])
        self.assertEqual(env["AWS_ACCESS_KEY_ID"], "test-exported-access")
        self.assertEqual(env["AWS_SESSION_TOKEN"], "test-exported-token")
        self.assertEqual(env["AWS_SHARED_CREDENTIALS_FILE"], os.devnull)
        for name in inherited.keys() - {"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY"}:
            self.assertNotIn(name, env)
        self.assertNotIn("--profile", command.call_args_list[1].args[0])

    def test_wrong_account_fails_before_any_operation(self):
        with mock.patch.object(hosts, "json_command", side_effect=[self.credentials, {"Account": "000000000000"}]):
            with self.assertRaisesRegex(hosts.Error, "account does not match"):
                hosts.session_environment(self.config)

    def test_credential_failure_does_not_echo_process_output(self):
        with mock.patch.object(hosts, "json_command", side_effect=hosts.Error("test-sensitive-output")):
            with self.assertRaises(hosts.Error) as error:
                hosts.session_environment(self.config)
        self.assertNotIn("test-sensitive-output", str(error.exception))
        self.assertIn("chosen-team", str(error.exception))

    def test_ami_resolution_pins_latest_matching_image(self):
        images = {"Images": [
            {"ImageId": "ami-older", "CreationDate": "2026-01-01", "Architecture": "arm64", "State": "available", "RootDeviceType": "ebs", "VirtualizationType": "hvm"},
            {"ImageId": "ami-newer", "CreationDate": "2026-02-01", "Architecture": "arm64", "State": "available", "RootDeviceType": "ebs", "VirtualizationType": "hvm"},
        ]}
        with mock.patch.object(hosts, "session_environment", return_value={}), \
                mock.patch.object(hosts, "aws_json", return_value=images) as aws, \
                contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(hosts.resolve_ami(self.config, "arm64", None), "ami-newer")
        self.assertIn("099720109477", aws.call_args.args)
        self.assertIn("Name=architecture,Values=arm64", aws.call_args.args)

    def test_custom_ami_wrong_architecture_is_rejected(self):
        image = {"Images": [{"ImageId": "ami-explicit", "Architecture": "x86_64", "State": "available",
                              "RootDeviceType": "ebs", "VirtualizationType": "hvm"}]}
        with mock.patch.object(hosts, "session_environment", return_value={}), \
                mock.patch.object(hosts, "aws_json", return_value=image), self.assertRaisesRegex(hosts.Error, "match the requested architecture"):
            hosts.resolve_ami(self.config, "arm64", "ami-explicit")


if __name__ == "__main__":
    unittest.main()
