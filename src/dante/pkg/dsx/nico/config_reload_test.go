// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"os/exec"
	"testing"
)

func TestConfigReloadOnlyRollsChangedOwnedDeployments(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	script := reloadConfigScript + `
import copy
deployment = {"metadata": {"name": "nico-api", "annotations": {"meta.helm.sh/release-name": "nico"}},
 "spec": {"selector": {"matchLabels": {"app": "nico-api"}}, "template": {"metadata": {}, "spec": {"volumes": [
 {"configMap": {"name": "site"}}, {"secret": {"secretName": "do-not-read"}}]}}}}
foreign = copy.deepcopy(deployment)
foreign["metadata"]["annotations"]["meta.helm.sh/release-name"] = "another-release"
second = copy.deepcopy(deployment)
second["metadata"]["name"] = "nico-dhcp"
calls = []
config = {"data": {"site.toml": "version = 'old'"}}
def run(args, **kwargs):
    command = args[3:]
    calls.append(command)
    if command[:2] == ["get", "deployments"]:
        return json.dumps({"items": [deployment, second, foreign]})
    if command[:3] == ["get", "configmap", "site"]:
        return json.dumps(config)
    if command[:2] == ["get", "pods"]:
        return json.dumps({"items": [{"metadata": {"name": "old-api", "deletionTimestamp": "pending"}, "spec": {"terminationGracePeriodSeconds": 240}}]})
    if command[0] == "wait":
        assert command == ["wait", "--for=delete", "pod/old-api", "--timeout=300s"]
        return ""
    if command[0] == "patch":
        target = deployment if command[1] == "deployment/nico-api" else second
        target["spec"]["template"]["metadata"].update(json.loads(command[-1])["spec"]["template"]["metadata"])
        return ""
    assert command[:2] == ["rollout", "status"] and command[2] in ("deployment/nico-api", "deployment/nico-dhcp"), command
    return ""
refresh("nico-system", "nico", run)
assert sum(c[0] == "patch" for c in calls) == 2
# Both rollouts start before either is awaited, so they run concurrently.
order = [c[0] for c in calls if c[0] in ("patch", "rollout")]
assert order == ["patch", "patch", "rollout", "rollout"], order
assert any(c[0] == "wait" for c in calls)
calls.clear()
config["metadata"] = {"resourceVersion": "new-metadata-only"}
refresh("nico-system", "nico", run)
assert not any(c[0] == "patch" for c in calls)
assert any(c[0] == "rollout" for c in calls)
calls.clear()
config["data"]["site.toml"] = "version = 'new'"
refresh("nico-system", "nico", run)
assert sum(c[0] == "patch" for c in calls) == 2
`
	// The embedded script's CLI guard is disabled for this fixture invocation.
	script = "__name__ = 'fixture'\n" + script
	if output, err := exec.Command(python, "-c", script).CombinedOutput(); err != nil {
		t.Fatalf("configuration rollout fixture: %v\n%s", err, output)
	}
}
