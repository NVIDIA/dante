// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func TestVMNodeType(t *testing.T) {
	for input, want := range map[string]string{"": "gpu", "gpu": "gpu", "cpu": "cpu", " cpu ": "cpu"} {
		got, err := vmNodeType(input)
		if err != nil || got != want {
			t.Fatalf("vmNodeType(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	for _, invalid := range []string{"CPU", "cpu,gpu", "cpu; exit 0"} {
		if _, err := ProvisionVM(nico.Client{}, VMRequest{VMNodeType: invalid}); err == nil {
			t.Fatalf("provision accepted invalid node type %q", invalid)
		}
		if err := ValidateTenant(nico.Client{}, ValidateTenantRequest{VMNodeType: invalid}); err == nil {
			t.Fatalf("validation accepted invalid node type %q", invalid)
		}
	}
}

func TestCPUVMPlacementDryRun(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	result, err := ProvisionVM(nico.NewClient(""), VMRequest{VMNodeType: "cpu"})
	if err != nil || result.InstanceType != DefaultVMInstanceType || result.InstanceID != "" || result.Node != "" {
		t.Fatalf("dry-run returned a failure or fabricated placement: %+v, %v", result, err)
	}
	if err := ValidateTenant(nico.NewClient(""), ValidateTenantRequest{VMNodeType: "cpu", ExpectVirtualization: true}); err != nil {
		t.Fatal(err)
	}
}

func candidateNode(role string) map[string]any {
	return map[string]any{
		"metadata": map[string]any{"name": role + "-worker", "labels": map[string]any{"nodeType": role, "kubevirt.io/schedulable": "true"}},
		"spec":     map[string]any{},
		"status":   map[string]any{"conditions": []any{map[string]any{"type": "Ready", "status": "True"}}},
	}
}

func nodeList(t *testing.T, nodes ...map[string]any) string {
	t.Helper()
	if nodes == nil {
		nodes = []map[string]any{}
	}
	data, err := json.Marshal(map[string]any{"items": nodes})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func placementShell(t *testing.T, script, nodes string, env ...string) (string, error) {
	t.Helper()
	for _, executable := range []string{"bash", "python3"} {
		if _, err := exec.LookPath(executable); err != nil {
			t.Skip(executable + " not available")
		}
	}
	cmd := exec.Command("bash", "-c", script)
	cmd.Env = append(os.Environ(), "DANTE_VM_NODE_TYPE=cpu", "TEST_NODES="+nodes)
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestVMPlacementCandidates(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(map[string]any)
		want   string
	}{
		{name: "ready CPU", want: "1 cpu-worker"},
		{name: "wrong role", mutate: func(n map[string]any) { n["metadata"].(map[string]any)["labels"].(map[string]any)["nodeType"] = "gpu" }, want: "0"},
		{name: "cordoned", mutate: func(n map[string]any) { n["spec"].(map[string]any)["unschedulable"] = true }, want: "0"},
		{name: "NoExecute", mutate: func(n map[string]any) {
			n["spec"].(map[string]any)["taints"] = []any{map[string]any{"effect": "NoExecute"}}
		}, want: "0"},
		{name: "NotReady", mutate: func(n map[string]any) {
			n["status"].(map[string]any)["conditions"] = []any{map[string]any{"type": "Ready", "status": "False"}}
		}, want: "0"},
		{name: "not KubeVirt schedulable", mutate: func(n map[string]any) {
			n["metadata"].(map[string]any)["labels"].(map[string]any)["kubevirt.io/schedulable"] = "false"
		}, want: "0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			node := candidateNode("cpu")
			if tc.mutate != nil {
				tc.mutate(node)
			}
			out, err := placementShell(t, `tk() { printf '%s' "$TEST_NODES"; }; `+vmPlacementScript+"\nvm_candidates", nodeList(t, node))
			if err != nil || strings.TrimSpace(out) != tc.want {
				t.Fatalf("candidate result %q, %v; want %q", out, err, tc.want)
			}
		})
	}
	for _, tc := range []struct{ name, nodes, tk string }{
		{"missing nodes", nodeList(t), `printf '%s' "$TEST_NODES"`},
		{"malformed response", "{", `printf '%s' "$TEST_NODES"`},
		{"failed query with partial body", nodeList(t, candidateNode("cpu")), `printf '%s' "$TEST_NODES"; return 1`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := placementShell(t, "tk() { "+tc.tk+"; }; "+vmPlacementScript+"\nvm_require_placement cpu-worker", tc.nodes)
			if err == nil {
				t.Fatalf("unverified placement passed: %s", out)
			}
		})
	}
}

func TestVMRunningPlacementUsesActualNode(t *testing.T) {
	nodes := nodeList(t, candidateNode("cpu"), candidateNode("gpu"))
	for _, tc := range []struct {
		node string
		pass bool
	}{{"cpu-worker", true}, {"gpu-worker", false}, {"missing-worker", false}, {"", false}} {
		out, err := placementShell(t, `tk() { printf '%s' "$TEST_NODES"; }; `+vmPlacementScript+"\nvm_require_placement \"$TEST_VM_NODE\"", nodes, "TEST_VM_NODE="+tc.node)
		if (err == nil) != tc.pass {
			t.Fatalf("node %q placement: %s, %v", tc.node, out, err)
		}
	}
}

func TestTenantValidationCPUOnly(t *testing.T) {
	// Execute the production check suite once with Kubernetes responses. This
	// leaves deployment, storage and operator checks active in CPU mode.
	_, checks, ok := strings.Cut(validateTenantScript, "run_checks() {")
	if !ok {
		t.Fatal("missing tenant checks")
	}
	checks, _, ok = strings.Cut(checks, "# Workloads schedule only once")
	if !ok {
		t.Fatal("missing retry boundary")
	}
	const fixture = `
pass() { echo "PASS: $*"; }
failed() { echo "FAIL: $*"; fail=1; }
microk8s() { echo 'worker-instance RUNNING'; }
tk() {
  case "$*" in
    'get nodes -l '*'-o json') printf '%s' "$TEST_NODES" ;;
    'get nodes -l '*) echo 'cpu-worker=true ' ;;
    'get nodes '*'.metadata.labels.nodeType'*) echo 'cpu ' ;;
    'get nodes '*) echo 'cpu-worker True' ;;
    *'get deployments -o name') printf '%s\n' ovnkube-control-plane reflector coredns longhorn-driver-deployer gpu-operator kyverno-admission-controller kyverno-background-controller ;;
    *'get daemonsets -o name') printf '%s\n' multus frr-k8s ovnkube-node konnectivity-agent longhorn-manager ;;
    *'get deployment '*|*'get daemonset '*) echo 1 ;;
    *'get kubevirt '*) echo "$TEST_KUBEVIRT_PHASE" ;;
    *'get cdi '*) echo Deployed ;;
    'get storageclass '*) echo longhorn ;;
    'get clusterpolicy '*) echo True ;;
    'get namespaces '*|'get pods '*) ;;
    *) echo "unexpected query: $*" >&2; return 90 ;;
  esac
}
`
	env := []string{"DANTE_EXPECT_VIRT=true", "DANTE_EXPECT_GPU_OPERATOR=true", "DANTE_EXPECT_KYVERNO=true", "DANTE_MIN_NODES=1"}
	for _, name := range []string{"DH_NAMESPACE", "MULTUS_NS", "FRR_NS", "OVN_NS", "REFLECTOR_NS", "KUBEVIRT_NS", "CDI_NS", "LONGHORN_NS", "GPU_OPERATOR_NS", "KYVERNO_NS", "KYVERNO_POLICY"} {
		env = append(env, "DANTE_"+name+"=fixture")
	}
	for _, tc := range []struct {
		name, role, phase, expected string
		node                        map[string]any
		pass                        bool
	}{
		{name: "CPU worker and full stack", role: "cpu", phase: "Deployed", node: candidateNode("cpu"), pass: true, expected: "cpu worker is a live VM placement candidate"},
		{name: "default GPU capacity absent", role: "gpu", phase: "Deployed", node: candidateNode("cpu"), expected: "no tenant gpu node passes"},
		{name: "wrong actual role", role: "cpu", phase: "Deployed", node: candidateNode("gpu"), expected: "no tenant cpu node passes"},
		{name: "no workers", role: "cpu", phase: "Deployed", expected: "no tenant cpu node passes"},
		{name: "KubeVirt unhealthy", role: "cpu", phase: "Deploying", node: candidateNode("cpu"), expected: "phase Deploying"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nodes := nodeList(t)
			if tc.node != nil {
				nodes = nodeList(t, tc.node)
			}
			caseEnv := append(append([]string{}, env...), "DANTE_VM_NODE_TYPE="+tc.role, "TEST_KUBEVIRT_PHASE="+tc.phase)
			out, err := placementShell(t, fixture+vmPlacementScript+"\nrun_checks() {"+checks+"\nrun_checks\nexit \"$fail\"", nodes, caseEnv...)
			if (err == nil) != tc.pass || !strings.Contains(out, tc.expected) {
				t.Fatalf("tenant validation: %s\nerror: %v", out, err)
			}
			if tc.pass && (!strings.Contains(out, "/gpu-operator available 1/1") || !strings.Contains(out, "longhorn is the default StorageClass")) {
				t.Fatalf("CPU mode skipped stack acceptance: %s", out)
			}
		})
	}
}
