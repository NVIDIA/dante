// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

const { test } = require("node:test");
const assert = require("node:assert/strict");
const { execFileSync } = require("node:child_process");
const { buildInstanceSSHCommand } = require("../app.js");

const instance = { siteId: "an-unrelated-site", machineId: "allocated-machine" };
const machine = (name) => ({ id: instance.machineId, siteId: instance.siteId, registration: { name } });
const profiles = { [instance.siteId]: { host: "operator@some-host", vmCommand: "vm" } };

test("quotes inventory names through both shells without executing their contents", () => {
  for (const name of ["a completely different VM", "worker'$(printf INJECTED)'", "worker; printf INJECTED", "worker-α"]) {
    const command = buildInstanceSSHCommand(instance, [machine(name)], profiles);
    // Capture argv with shell functions, so neither test makes an SSH connection.
    const sshArgs = execFileSync("sh", ["-c", `ssh() { for arg do printf '%s\\0' "$arg"; done; }\n${command}`], { encoding: "utf8" }).split("\0").slice(0, -1);
    assert.deepEqual(sshArgs.slice(0, 2), ["-t", "operator@some-host"]);
    const vmArgs = execFileSync("sh", ["-c", `vm() { for arg do printf '%s\\0' "$arg"; done; }\n${sshArgs[2]}`], { encoding: "utf8" }).split("\0").slice(0, -1);
    assert.deepEqual(vmArgs, ["shell", name]);
  }
});

test("does not guess a VM name from an instance name or machine hostname", () => {
  assert.equal(buildInstanceSSHCommand({ ...instance, name: "looks-like-a-vm" }, [{ id: instance.machineId, siteId: instance.siteId, hostname: "also-looks-like-a-vm" }], profiles), "");
});

test("requires an unambiguous machine registration and the matching site's connection", () => {
  const known = machine("vm-a");
  assert.equal(buildInstanceSSHCommand(instance, [known], { "another-site": profiles[instance.siteId] }), "");
  assert.equal(buildInstanceSSHCommand(instance, [{ ...known, siteId: "another-site" }], profiles), "");
  assert.equal(buildInstanceSSHCommand(instance, [known, { ...known, id: "other-machine" }], profiles), "");
  assert.equal(buildInstanceSSHCommand(instance, [{ ...known, expectedOnly: true }], profiles), "");
});
