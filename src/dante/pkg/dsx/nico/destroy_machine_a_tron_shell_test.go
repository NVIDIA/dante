// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"os"
	osExec "os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

type machineATronShellFixture struct {
	root       string
	binDir     string
	stateDir   string
	cleaner    string
	cleanupLog string
}

func newMachineATronShellFixture(t *testing.T) machineATronShellFixture {
	t.Helper()

	root := t.TempDir()
	fixture := machineATronShellFixture{
		root:       root,
		binDir:     filepath.Join(root, "bin"),
		stateDir:   filepath.Join(root, "state"),
		cleaner:    filepath.Join(root, "nico", "helm-prereqs", "cleanup-machine-a-tron.sh"),
		cleanupLog: filepath.Join(root, "state", "cleanup.args"),
	}
	assert.NilError(t, os.MkdirAll(fixture.binDir, 0o755))
	assert.NilError(t, os.MkdirAll(fixture.stateDir, 0o755))
	assert.NilError(t, os.MkdirAll(filepath.Dir(fixture.cleaner), 0o755))

	fixture.writeState(t, "cluster", "reachable\n")
	fixture.writeState(t, "releases", "")
	fixture.writeState(t, "namespaces.json", `{"items":[]}`+"\n")
	fixture.writeState(t, "cleanup_exit", "0\n")
	fixture.writeState(t, "cleanup_mutation", "full\n")
	fixture.writeState(t, "helm_list_mode", "normal\n")
	fixture.writeState(t, "namespace_get_mode", "normal\n")
	fixture.writeState(t, "namespace_get_after_delete_mode", "normal\n")
	fixture.writeState(t, "namespace_delete_mode", "remove\n")
	fixture.writeState(t, "namespace_managed", "true\n")
	fixture.writeState(t, "namespace_uid", "11111111-1111-4111-8111-111111111111\n")
	fixture.writeState(t, "namespace_uid_after_cleanup", "")
	fixture.writeState(t, "namespace_appears_after_cleanup", "false\n")
	fixture.writeState(t, "cleanup_marker", "")
	fixture.writeState(t, "wait_mode", "normal\n")
	fixture.writeState(t, "certificate_secret", "present\n")
	fixture.writeState(t, "database_counts", "0/0/0/0/0/1\n")
	fixture.writeState(t, "dpf_resources", "")
	fixture.writeState(t, "dpf_deployments", "deployment.apps/dpf-sim-controller\n")
	fixture.writeState(t, "core_config.json", `{"data":{"site-explorer.yaml":"log_level: info\\n"}}`+"\n")
	fixture.writeState(t, "core_rollout", "ready\n")
	fixture.writeState(t, "core_generation_current", "41\n")
	fixture.writeState(t, "core_observed_generation", "41\n")
	fixture.writeState(t, "core_generation_mode", "advance\n")
	fixture.writeState(t, "vault_credentials", "absent\n")
	fixture.setDependencyNamespaces(t,
		machineATronNicoSystemNamespace,
		machineATronPostgresNamespace,
		machineATronVaultNamespace,
		machineATronDPFNamespace,
	)

	writeExecutable(t, filepath.Join(fixture.binDir, "helm"), fakeMachineATronHelm)
	writeExecutable(t, filepath.Join(fixture.binDir, "kubectl"), fakeMachineATronKubectl)
	writeExecutable(t, fixture.cleaner, fakeMachineATronCleaner)
	return fixture
}

func (f machineATronShellFixture) writeState(t *testing.T, name, contents string) {
	t.Helper()
	assert.NilError(t, os.WriteFile(filepath.Join(f.stateDir, name), []byte(contents), 0o644))
}

func (f machineATronShellFixture) setInventory(t *testing.T, releases, namespaces string) {
	t.Helper()
	f.writeState(t, "releases", releases+"\n")
	f.writeState(t, "namespaces.json", namespaces+"\n")
}

func (f machineATronShellFixture) setDependencyNamespaces(t *testing.T, namespaces ...string) {
	t.Helper()
	f.writeState(t, "dependency_namespaces", strings.Join(namespaces, "\n")+"\n")
}

func (f machineATronShellFixture) run(t *testing.T, req DestroyMachineATronRequest) (string, error) {
	return f.runWithPath(t, req, f.binDir+":"+os.Getenv("PATH"))
}

func (f machineATronShellFixture) runWithPath(t *testing.T, req DestroyMachineATronRequest, executablePath string) (string, error) {
	t.Helper()

	script := "set -euo pipefail\n" + buildDestroyMachineATronScript(req, filepath.ToSlash(f.cleaner), req.Namespace)
	command := osExec.Command("bash", "-c", script)
	command.Dir = f.root
	command.Env = append(os.Environ(),
		"PATH="+executablePath,
		"MAT_TEST_STATE="+f.stateDir,
		"MAT_NAMESPACE="+req.Namespace,
		"NICO_SYSTEM_NS="+machineATronNicoSystemNamespace,
		"POSTGRES_NS="+machineATronPostgresNamespace,
		"VAULT_NS="+machineATronVaultNamespace,
		"DPF_NAMESPACE="+machineATronDPFNamespace,
		"KUBECONFIG="+filepath.Join(f.root, "kubeconfig"),
	)
	output, err := command.CombinedOutput()
	return string(output), err
}

func (f machineATronShellFixture) cleanupArguments(t *testing.T) string {
	t.Helper()
	contents, err := os.ReadFile(f.cleanupLog)
	assert.NilError(t, err)
	return string(contents)
}

func (f machineATronShellFixture) kubectlCalls(t *testing.T) string {
	t.Helper()
	contents, err := os.ReadFile(filepath.Join(f.stateDir, "kubectl.calls"))
	assert.NilError(t, err)
	return string(contents)
}

func (f machineATronShellFixture) operationCalls(t *testing.T) string {
	t.Helper()
	contents, err := os.ReadFile(filepath.Join(f.stateDir, "operations.calls"))
	assert.NilError(t, err)
	return string(contents)
}

func (f machineATronShellFixture) cleanupEnvironment(t *testing.T) string {
	t.Helper()
	contents, err := os.ReadFile(filepath.Join(f.stateDir, "cleanup.env"))
	assert.NilError(t, err)
	return string(contents)
}

func (f machineATronShellFixture) readState(t *testing.T, name string) string {
	t.Helper()
	contents, err := os.ReadFile(filepath.Join(f.stateDir, name))
	assert.NilError(t, err)
	return strings.TrimSpace(string(contents))
}

func (f machineATronShellFixture) assertCleanerNotCalled(t *testing.T) {
	t.Helper()
	_, err := os.Stat(f.cleanupLog)
	assert.Assert(t, os.IsNotExist(err), "cleanup script was called unexpectedly")
}

func writeExecutable(t *testing.T, path, contents string) {
	t.Helper()
	assert.NilError(t, os.WriteFile(path, []byte(contents), 0o755))
}

func TestDestroyMachineATronShellRejectsReleaseInDifferentNamespace(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"nico-machine-a-tron\tnico-mat-actual",
		`{"items":[{"metadata":{"name":"nico-mat-actual"}}]}`,
	)
	fixture.writeState(t, "cleanup_mutation", "none\n")

	output, err := fixture.run(t, DestroyMachineATronRequest{Namespace: "nico-mat-typo"})
	assert.Assert(t, err != nil, "wrong release namespace unexpectedly succeeded: %s", output)
	assert.Assert(t, strings.Contains(output, "nico-mat-actual"), "error does not identify the actual release namespace: %s", output)
	fixture.assertCleanerNotCalled(t)
}

func TestDestroyMachineATronShellDoesNotCleanOrdinaryNicoCluster(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"",
		`{"items":[{"metadata":{"name":"nico-system"}},{"metadata":{"name":"postgres"}},{"metadata":{"name":"vault"}},{"metadata":{"name":"dpf-operator-system"}}]}`,
	)

	output, err := fixture.run(t, DestroyMachineATronRequest{Namespace: "nico-mat"})
	assert.NilError(t, err, output)
	fixture.assertCleanerNotCalled(t)
	assert.Assert(t, strings.Contains(output, "postconditions verified"),
		"no-release path did not verify the shared cleanup postconditions: %s", output)
}

func TestDestroyMachineATronShellRequiresCanonicalDependencyNamespaces(t *testing.T) {
	tests := []struct {
		name       string
		namespaces []string
		message    string
	}{
		{
			name: "NICo Core", namespaces: []string{"postgres", "vault", "dpf-operator-system"},
			message: "NICo Core namespace is absent",
		},
		{
			name: "PostgreSQL", namespaces: []string{"nico-system", "vault", "dpf-operator-system"},
			message: "PostgreSQL namespace is absent",
		},
		{
			name: "Vault", namespaces: []string{"nico-system", "postgres", "dpf-operator-system"},
			message: "Vault namespace is absent",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newMachineATronShellFixture(t)
			fixture.setDependencyNamespaces(t, test.namespaces...)

			output, err := fixture.run(t, DestroyMachineATronRequest{Namespace: "nico-mat"})
			assert.Assert(t, err != nil, "missing canonical %s namespace passed cleanup: %s", test.name, output)
			assert.Assert(t, strings.Contains(output, test.message),
				"missing %s namespace failure is not actionable: %s", test.name, output)
			fixture.assertCleanerNotCalled(t)
		})
	}
}

func TestDestroyMachineATronShellAcceptsAbsentCanonicalDPFNamespace(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"nico-machine-a-tron\tnico-mat",
		`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
	)
	fixture.setDependencyNamespaces(t, "nico-system", "postgres", "vault")

	output, err := fixture.run(t, DestroyMachineATronRequest{Namespace: "nico-mat"})
	assert.NilError(t, err, output)
}

func TestDestroyMachineATronShellRejectsRealDPFOperatorBeforeCleanup(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"nico-machine-a-tron\tnico-mat",
		`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
	)
	fixture.writeState(t, "dpf_deployments", "deployment.apps/dpf-operator-controller-manager\n")

	output, err := fixture.run(t, DestroyMachineATronRequest{Namespace: "nico-mat"})
	assert.Assert(t, err != nil, "a real DPF operator did not stop simulation cleanup: %s", output)
	assert.Assert(t, strings.Contains(output, "real DPF operator"),
		"real-operator failure is not actionable: %s", output)
	fixture.assertCleanerNotCalled(t)
}

// Residual machine rows are reported and not fatal. NICo re-explores the
// simulated BMCs once the destroy restarts nico-api, which refills the graph
// after the reset has already emptied it, so requiring empty tables here fails
// runs that cleaned up correctly. The counts still have to reach the log.
func TestDestroyMachineATronShellNoReleaseReportsResidualSharedState(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.writeState(t, "database_counts", "1/0/0/0/0/1\n")

	output, err := fixture.run(t, DestroyMachineATronRequest{Namespace: "nico-mat"})
	assert.NilError(t, err, output)
	assert.Assert(t, strings.Contains(output, "machine database is not clean"),
		"residual database counts were not reported: %s", output)
	assert.Assert(t, strings.Contains(output, "1/0/0/0/0/1"),
		"residual database report omits the observed counts: %s", output)
	fixture.assertCleanerNotCalled(t)
}

func TestDestroyMachineATronShellNoReleaseReportsCleanSharedState(t *testing.T) {
	fixture := newMachineATronShellFixture(t)

	output, err := fixture.run(t, DestroyMachineATronRequest{Namespace: "nico-mat"})
	assert.NilError(t, err, output)
	assert.Assert(t, strings.Contains(output, "machine database is clean"),
		"clean database state was not reported: %s", output)
}

func TestDestroyMachineATronShellRejectsKeptStateWithoutNamespaceMarker(t *testing.T) {
	fixture := newMachineATronShellFixture(t)

	output, err := fixture.run(t, DestroyMachineATronRequest{
		Namespace:    "nico-mat",
		KeepDatabase: true,
	})
	assert.Assert(t, err != nil, "kept state without a durable namespace marker succeeded: %s", output)
	assert.Assert(t, strings.Contains(output, "cannot retain Machine-a-Tron shared state"),
		"missing-marker failure is not actionable: %s", output)
	fixture.assertCleanerNotCalled(t)
}

func TestDestroyMachineATronShellRejectsGenericManagedNamespaceAsOwnership(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"",
		`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
	)
	fixture.writeState(t, "namespace_managed", "true\n")
	fixture.writeState(t, "certificate_secret", "absent\n")

	output, err := fixture.run(t, DestroyMachineATronRequest{Namespace: "nico-mat"})
	assert.Assert(t, err != nil, "a generic managed label authorized cleanup: %s", output)
	assert.Assert(t, strings.Contains(output, "force_cleanup_without_release"),
		"unowned namespace failure does not explain explicit recovery: %s", output)
	fixture.assertCleanerNotCalled(t)
}

func TestDestroyMachineATronShellRefusesUnprovenNamespaceDeletion(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"",
		`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
	)

	output, err := fixture.run(t, DestroyMachineATronRequest{
		Namespace:       "nico-mat",
		DeleteNamespace: true,
	})
	assert.Assert(t, err != nil, "unproven namespace deletion unexpectedly succeeded: %s", output)
	assert.Assert(t, strings.Contains(output, "force_cleanup_without_release"),
		"error does not explain the explicit recovery acknowledgement: %s", output)
	fixture.assertCleanerNotCalled(t)
	assert.Assert(t, !strings.Contains(fixture.kubectlCalls(t), "--field-selector=metadata.name=nico-mat"),
		"an unproven Machine-a-Tron namespace was deleted")
}

func TestDestroyMachineATronShellForceAcknowledgesInterruptedSetupNamespaceDeletion(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"",
		`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
	)

	output, err := fixture.run(t, DestroyMachineATronRequest{
		Namespace:                  "nico-mat",
		ForceCleanupWithoutRelease: true,
		DeleteNamespace:            true,
	})
	assert.NilError(t, err, output)
	assert.Assert(t, strings.Contains(fixture.cleanupArguments(t), "--yes"))
	assert.Assert(t, strings.Contains(fixture.kubectlCalls(t), "--field-selector=metadata.name=nico-mat"),
		"explicit interrupted-setup recovery did not delete the acknowledged namespace")
}

func TestDestroyMachineATronShellRefusesToDeleteReplacedNamespace(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"nico-machine-a-tron\tnico-mat",
		`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
	)
	fixture.writeState(t, "namespace_uid_after_cleanup", "22222222-2222-4222-8222-222222222222\n")

	output, err := fixture.run(t, DestroyMachineATronRequest{
		Namespace:       "nico-mat",
		DeleteNamespace: true,
	})
	assert.Assert(t, err != nil, "a replacement namespace was deleted: %s", output)
	assert.Assert(t, strings.Contains(output, "replaced Machine-a-Tron namespace"),
		"replacement failure is not actionable: %s", output)
	assert.Assert(t, !strings.Contains(fixture.kubectlCalls(t), "--field-selector=metadata.name=nico-mat"),
		"delete was sent for a replacement namespace")
}

func TestDestroyMachineATronShellDoesNotDeleteNamespaceCreatedDuringCleanup(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.writeState(t, "namespace_appears_after_cleanup", "true\n")

	output, err := fixture.run(t, DestroyMachineATronRequest{
		Namespace:                  "nico-mat",
		ForceCleanupWithoutRelease: true,
		DeleteNamespace:            true,
	})
	assert.Assert(t, err != nil, "a namespace created during cleanup was deleted: %s", output)
	assert.Assert(t, strings.Contains(output, "namespace did not terminate"),
		"new-namespace failure is not actionable: %s", output)
	assert.Assert(t, !strings.Contains(fixture.kubectlCalls(t), "--field-selector=metadata.name=nico-mat"),
		"delete was sent for a namespace that did not exist at authorization time")
}

func TestDestroyMachineATronShellRetriesFromCleanupMarker(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"",
		`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
	)
	fixture.writeState(t, "cleanup_marker", "true\n")

	output, err := fixture.run(t, DestroyMachineATronRequest{Namespace: "nico-mat"})
	assert.NilError(t, err, output)
	assert.Assert(t, strings.Contains(fixture.cleanupArguments(t), "--yes"))
	assert.Equal(t, fixture.readState(t, "cleanup_marker"), "true")
	assert.Equal(t, fixture.readState(t, "core_generation_current"), "42")
	assert.Assert(t, strings.Contains(fixture.kubectlCalls(t), "rollout restart deployment/nico-api"),
		"a clean-config retry did not create a fresh NICo Core rollout")
}

func TestDestroyMachineATronShellForcePermitsNoReleaseCleanup(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"",
		`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
	)

	output, err := fixture.run(t, DestroyMachineATronRequest{
		Namespace:                  "nico-mat",
		ForceCleanupWithoutRelease: true,
	})
	assert.NilError(t, err, output)
	assert.Assert(t, strings.Contains(fixture.cleanupArguments(t), "--yes"))
	assert.Equal(t, fixture.readState(t, "cleanup_marker"), "true")
}

func TestDestroyMachineATronShellKeptStateAuthorizesLaterFullCleanup(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"nico-machine-a-tron\tnico-mat",
		`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
	)
	fixture.writeState(t, "database_counts", "2/1/0/0/0/1\n")

	output, err := fixture.run(t, DestroyMachineATronRequest{
		Namespace:    "nico-mat",
		KeepDatabase: true,
	})
	assert.NilError(t, err, output)
	assert.Equal(t, fixture.readState(t, "cleanup_marker"), "true")
	assert.Equal(t, fixture.readState(t, "database_counts"), "2/1/0/0/0/1")
	assert.Assert(t, strings.Contains(fixture.cleanupArguments(t), "--keep-db"))

	output, err = fixture.run(t, DestroyMachineATronRequest{
		Namespace:       "nico-mat",
		DeleteNamespace: true,
	})
	assert.NilError(t, err, output)
	assert.Equal(t, fixture.readState(t, "database_counts"), "0/0/0/0/0/1")
	assert.Equal(t, strings.Count(fixture.operationCalls(t), "cleaner "), 2)
	assert.Assert(t, strings.Contains(fixture.kubectlCalls(t), "--field-selector=metadata.name=nico-mat"),
		"later full cleanup did not delete the proven Machine-a-Tron namespace")
}

func TestDestroyMachineATronShellAcceptsUnavailableClusterWithoutSource(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.writeState(t, "cluster", "unavailable\n")
	assert.NilError(t, os.Remove(fixture.cleaner))

	output, err := fixture.run(t, DestroyMachineATronRequest{Namespace: "nico-mat"})
	assert.NilError(t, err, output)
	assert.Assert(t, strings.Contains(output, "Kubernetes is unavailable; Machine-a-Tron is already clean"), output)
	fixture.assertCleanerNotCalled(t)
}

func TestDestroyMachineATronShellAcceptsUnavailableClusterWhenSourceRemains(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.writeState(t, "cluster", "unavailable\n")

	output, err := fixture.run(t, DestroyMachineATronRequest{Namespace: "nico-mat"})
	assert.NilError(t, err, output)
	assert.Assert(t, strings.Contains(output, "Kubernetes is unavailable; Machine-a-Tron is already clean"), output)
	fixture.assertCleanerNotCalled(t)
}

func TestDestroyMachineATronShellAcceptsMissingKubernetesTooling(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	assert.NilError(t, os.Remove(filepath.Join(fixture.binDir, "kubectl")))

	output, err := fixture.runWithPath(t, DestroyMachineATronRequest{Namespace: "nico-mat"}, fixture.binDir)
	assert.NilError(t, err, output)
	assert.Assert(t, strings.Contains(output, "Kubernetes tooling is unavailable; Machine-a-Tron is already clean"), output)
	fixture.assertCleanerNotCalled(t)
}

func TestDestroyMachineATronShellRejectsReachableInventoryErrors(t *testing.T) {
	for _, test := range []struct {
		name  string
		state string
		value string
	}{
		{name: "Helm", state: "helm_list_mode", value: "error\n"},
		{name: "Kubernetes", state: "namespace_get_mode", value: "rbac\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newMachineATronShellFixture(t)
			fixture.writeState(t, test.state, test.value)

			output, err := fixture.run(t, DestroyMachineATronRequest{Namespace: "nico-mat"})
			assert.Assert(t, err != nil, "inventory failure unexpectedly succeeded: %s", output)
			fixture.assertCleanerNotCalled(t)
		})
	}
}

func TestDestroyMachineATronShellRejectsNamespaceRBACError(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"nico-machine-a-tron\tnico-mat",
		`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
	)
	fixture.writeState(t, "wait_mode", "error\n")
	fixture.writeState(t, "namespace_get_after_delete_mode", "rbac\n")

	output, err := fixture.run(t, DestroyMachineATronRequest{
		Namespace:       "nico-mat",
		DeleteNamespace: true,
	})
	assert.Assert(t, err != nil, "RBAC failure was mistaken for namespace absence: %s", output)
	assert.Assert(t, strings.Contains(output, "Forbidden"), "RBAC failure is not actionable: %s", output)
	assert.Assert(t, strings.Contains(fixture.cleanupArguments(t), "--yes"),
		"cleanup did not run before the final namespace probe")
	assert.Assert(t, strings.Contains(fixture.kubectlCalls(t), "--field-selector=metadata.name=nico-mat"),
		"namespace deletion was not requested before the final probe")
}

func TestDestroyMachineATronShellAcceptsNamespaceNotFoundAfterWaitError(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"nico-machine-a-tron\tnico-mat",
		`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
	)
	fixture.writeState(t, "wait_mode", "error\n")

	output, err := fixture.run(t, DestroyMachineATronRequest{
		Namespace:       "nico-mat",
		DeleteNamespace: true,
	})
	assert.NilError(t, err, output)
}

func TestDestroyMachineATronShellPropagatesUpstreamFailure(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"nico-machine-a-tron\tnico-mat",
		`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
	)
	fixture.writeState(t, "cleanup_exit", "23\n")

	output, err := fixture.run(t, DestroyMachineATronRequest{Namespace: "nico-mat"})
	assert.Assert(t, err != nil, "upstream failure unexpectedly succeeded: %s", output)
	assert.Equal(t, fixture.readState(t, "cleanup_marker"), "true")
}

func TestDestroyMachineATronShellRejectsFailedPostcondition(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"nico-machine-a-tron\tnico-mat",
		`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
	)
	fixture.writeState(t, "cleanup_mutation", "none\n")

	output, err := fixture.run(t, DestroyMachineATronRequest{
		Namespace:       "nico-mat",
		DeleteNamespace: true,
	})
	assert.Assert(t, err != nil, "remaining Helm release was reported as removed: %s", output)
	assert.Assert(t, !strings.Contains(fixture.cleanupArguments(t), "--delete-namespace"),
		"upstream received namespace deletion before postcondition verification")
	assert.Assert(t, !strings.Contains(fixture.kubectlCalls(t), "--field-selector=metadata.name=nico-mat"),
		"namespace sentinel was deleted after a failed postcondition")
	assert.Equal(t, fixture.readState(t, "cleanup_marker"), "true")
}

func TestDestroyMachineATronShellRejectsRemainingCertificate(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"nico-machine-a-tron\tnico-mat",
		`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
	)
	fixture.writeState(t, "cleanup_mutation", "release-only\n")

	output, err := fixture.run(t, DestroyMachineATronRequest{Namespace: "nico-mat"})
	assert.Assert(t, err != nil, "remaining certificate was reported as removed: %s", output)
	assert.Assert(t, strings.Contains(output, "certificate secret remains"),
		"certificate failure is not actionable: %s", output)
	assert.Equal(t, fixture.readState(t, "cleanup_marker"), "true")
}

func TestDestroyMachineATronShellRequiresCoreGenerationAdvance(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"nico-machine-a-tron\tnico-mat",
		`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
	)
	fixture.writeState(t, "core_config.json",
		`{"data":{"site-explorer.yaml":"site_explorer:\\n  bmc_proxy: http://machine-a-tron:8080\\n"}}`+"\n")
	fixture.writeState(t, "core_generation_mode", "stagnant\n")

	output, err := fixture.run(t, DestroyMachineATronRequest{Namespace: "nico-mat"})
	assert.Assert(t, err != nil, "unchanged NICo Core generation passed cleanup: %s", output)
	assert.Assert(t, strings.Contains(output, "generation"),
		"unchanged-generation failure is not actionable: %s", output)
	assert.Equal(t, fixture.readState(t, "cleanup_marker"), "true")
}

func TestDestroyMachineATronShellAcceptsAppliedCoreGenerationAdvance(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"nico-machine-a-tron\tnico-mat",
		`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
	)
	fixture.writeState(t, "core_config.json",
		`{"data":{"site-explorer.yaml":"site_explorer:\\n  bmc_proxy: http://machine-a-tron:8080\\n"}}`+"\n")

	output, err := fixture.run(t, DestroyMachineATronRequest{Namespace: "nico-mat"})
	assert.NilError(t, err, output)
	assert.Assert(t, strings.Contains(fixture.kubectlCalls(t), "metadata.generation"),
		"Core cleanup did not verify the deployment generation")
}

func TestDestroyMachineATronShellRequiresObservedCoreGeneration(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"nico-machine-a-tron\tnico-mat",
		`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
	)
	fixture.writeState(t, "core_config.json",
		`{"data":{"site-explorer.yaml":"site_explorer:\\n  bmc_proxy: http://machine-a-tron:8080\\n"}}`+"\n")
	fixture.writeState(t, "core_generation_mode", "unobserved\n")

	output, err := fixture.run(t, DestroyMachineATronRequest{Namespace: "nico-mat"})
	assert.Assert(t, err != nil, "an unobserved NICo Core generation passed cleanup: %s", output)
	assert.Assert(t, strings.Contains(output, "has not observed"),
		"unobserved-generation failure is not actionable: %s", output)
}

func TestDestroyMachineATronShellCoreGenerationProofSurvivesRetry(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"nico-machine-a-tron\tnico-mat",
		`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
	)
	fixture.writeState(t, "core_config.json",
		`{"data":{"site-explorer.yaml":"site_explorer:\\n  bmc_proxy: http://machine-a-tron:8080\\n"}}`+"\n")
	fixture.writeState(t, "core_generation_mode", "stagnant\n")

	firstOutput, firstErr := fixture.run(t, DestroyMachineATronRequest{Namespace: "nico-mat"})
	assert.Assert(t, firstErr != nil, "first cleanup accepted an unchanged Core generation: %s", firstOutput)
	assert.Equal(t, fixture.readState(t, "cleanup_marker"), "true")
	assert.Assert(t, !strings.Contains(fixture.readState(t, "core_config.json"), "bmc_proxy"),
		"first cleanup did not reproduce the clean-config/failed-rollout retry state")

	secondOutput, secondErr := fixture.run(t, DestroyMachineATronRequest{Namespace: "nico-mat"})
	assert.Assert(t, secondErr != nil, "retry forgot the failed Core rollout: %s", secondOutput)
	assert.Assert(t, strings.Contains(secondOutput, "generation"),
		"retry generation failure is not actionable: %s", secondOutput)
	assert.Equal(t, strings.Count(fixture.operationCalls(t), "cleaner "), 2)
}

func TestDestroyMachineATronShellRejectsPostCleanupAPIFailures(t *testing.T) {
	for _, test := range []struct {
		name  string
		state string
		value string
	}{
		{name: "Helm release verification", state: "helm_list_mode", value: "error-after-cleanup\n"},
		{name: "namespace verification", state: "namespace_get_mode", value: "error-after-cleanup\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newMachineATronShellFixture(t)
			fixture.setInventory(t,
				"nico-machine-a-tron\tnico-mat",
				`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
			)
			fixture.writeState(t, test.state, test.value)

			output, err := fixture.run(t, DestroyMachineATronRequest{
				Namespace:       "nico-mat",
				DeleteNamespace: true,
			})
			assert.Assert(t, err != nil, "post-cleanup API failure was reported as success: %s", output)
			assert.Assert(t, !strings.Contains(fixture.kubectlCalls(t), "--field-selector=metadata.name=nico-mat"),
				"namespace deletion ran after an unverifiable cleanup")
			assert.Equal(t, fixture.readState(t, "cleanup_marker"), "true")
		})
	}
}

func TestDestroyMachineATronShellRejectsStuckNamespaceDeletion(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"nico-machine-a-tron\tnico-mat",
		`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
	)
	fixture.writeState(t, "namespace_delete_mode", "stuck\n")

	output, err := fixture.run(t, DestroyMachineATronRequest{
		Namespace:       "nico-mat",
		DeleteNamespace: true,
	})
	assert.Assert(t, err != nil, "stuck namespace deletion was reported as success: %s", output)
	assert.Assert(t, strings.Contains(output, "namespace did not terminate"),
		"stuck namespace failure is not actionable: %s", output)
}

func TestDestroyMachineATronShellChecksEveryRequestedPostcondition(t *testing.T) {
	tests := []struct {
		name     string
		state    string
		residual string
		keepFlag string
		keep     func(*DestroyMachineATronRequest)
		// Reported instead of enforced: see
		// TestDestroyMachineATronShellNoReleaseReportsResidualSharedState.
		reportOnly bool
	}{
		{
			name: "database", state: "database_counts", residual: "1/0/0/0/0/1\n",
			keepFlag: "--keep-db", keep: func(req *DestroyMachineATronRequest) { req.KeepDatabase = true },
			reportOnly: true,
		},
		{
			name: "DPF custom resources", state: "dpf_resources", residual: "dpudevice.provisioning.dpu.nvidia.com/test-device\n",
			keepFlag: "--keep-dpf-crs", keep: func(req *DestroyMachineATronRequest) { req.KeepDPFCustomResources = true },
		},
		{
			name: "NICo Core config", state: "core_config.json",
			residual: `{"data":{"site-explorer.yaml":"site_explorer:\\n  bmc_proxy: http://machine-a-tron:8080\\n"}}` + "\n",
			keepFlag: "--keep-nico-core-config", keep: func(req *DestroyMachineATronRequest) { req.KeepNicoCoreConfig = true },
		},
		{
			name: "NICo Core readiness", state: "core_rollout", residual: "failed\n",
			keepFlag: "--keep-nico-core-config", keep: func(req *DestroyMachineATronRequest) { req.KeepNicoCoreConfig = true },
		},
		{
			name: "Vault site credential", state: "vault_credentials", residual: "site-residual\n",
			keepFlag: "--keep-vault-cred", keep: func(req *DestroyMachineATronRequest) { req.KeepVaultCredential = true },
		},
		{
			name: "Vault factory credential", state: "vault_credentials", residual: "factory-residual\n",
			keepFlag: "--keep-vault-cred", keep: func(req *DestroyMachineATronRequest) { req.KeepVaultCredential = true },
		},
		{
			name: "Vault per-MAC credential", state: "vault_credentials", residual: "mac-residual\n",
			keepFlag: "--keep-vault-cred", keep: func(req *DestroyMachineATronRequest) { req.KeepVaultCredential = true },
		},
		{
			name: "Vault access", state: "vault_credentials", residual: "forbidden\n",
			keepFlag: "--keep-vault-cred", keep: func(req *DestroyMachineATronRequest) { req.KeepVaultCredential = true },
		},
	}

	for _, test := range tests {
		t.Run(test.name+" rejected", func(t *testing.T) {
			if test.reportOnly {
				t.Skip("reported rather than enforced; see TestDestroyMachineATronShellNoReleaseReportsResidualSharedState")
			}
			fixture := newMachineATronShellFixture(t)
			fixture.setInventory(t,
				"nico-machine-a-tron\tnico-mat",
				`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
			)
			fixture.writeState(t, test.state, test.residual)
			fixture.writeState(t, "cleanup_mutation", "release-only\n")

			output, err := fixture.run(t, DestroyMachineATronRequest{
				Namespace:       "nico-mat",
				DeleteNamespace: true,
			})
			assert.Assert(t, err != nil, "%s residual unexpectedly passed: %s", test.name, output)
			assert.Assert(t, !strings.Contains(fixture.kubectlCalls(t), "--field-selector=metadata.name=nico-mat"),
				"namespace deletion ran before the %s postcondition passed", test.name)
		})

		t.Run(test.name+" kept", func(t *testing.T) {
			fixture := newMachineATronShellFixture(t)
			fixture.setInventory(t,
				"nico-machine-a-tron\tnico-mat",
				`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
			)
			fixture.writeState(t, test.state, test.residual)
			request := DestroyMachineATronRequest{Namespace: "nico-mat"}
			test.keep(&request)

			output, err := fixture.run(t, request)
			assert.NilError(t, err, output)
			assert.Assert(t, strings.Contains(fixture.cleanupArguments(t), test.keepFlag),
				"cleanup did not receive %s", test.keepFlag)
			assert.Equal(t, fixture.readState(t, "cleanup_marker"), "true")
		})
	}
}

func TestDestroyMachineATronShellCompletesFullCleanup(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"nico-machine-a-tron\tnico-mat",
		`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
	)

	output, err := fixture.run(t, DestroyMachineATronRequest{
		Namespace:       "nico-mat",
		DeleteNamespace: true,
	})
	assert.NilError(t, err, output)
	assert.Assert(t, !strings.Contains(fixture.cleanupArguments(t), "--delete-namespace"),
		"DANTE must keep its namespace sentinel until all upstream postconditions pass")
	assert.Assert(t, strings.Contains(fixture.kubectlCalls(t), "--field-selector=metadata.name=nico-mat"),
		"DANTE did not delete the namespace after successful postcondition checks")
	operations := fixture.operationCalls(t)
	deleteIndex := strings.LastIndex(operations, "kubectl delete namespace --selector=")
	assert.Assert(t, deleteIndex >= 0, "namespace deletion is absent from operation log: %s", operations)
	for _, lateCheck := range []string{
		"helm list --all --all-namespaces",
		"kubectl get secret nico-machine-a-tron-certificate -n nico-mat",
		"kubectl exec -n postgres",
		"kubectl get configmap nico-api-site-config-files -n nico-system",
		"kubectl get dpudevices.provisioning.dpu.nvidia.com -n dpf-operator-system",
		"kubectl exec -n vault",
	} {
		checkIndex := strings.LastIndex(operations, lateCheck)
		assert.Assert(t, checkIndex >= 0, "postcondition %q is absent from operation log: %s", lateCheck, operations)
		assert.Assert(t, checkIndex < deleteIndex,
			"namespace deletion ran before postcondition %q: %s", lateCheck, operations)
	}
}

func TestDestroyMachineATronShellDefaultCleanupOmitsKeepFlags(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"nico-machine-a-tron\tnico-mat",
		`{"items":[{"metadata":{"name":"nico-mat"}}]}`,
	)

	output, err := fixture.run(t, DestroyMachineATronRequest{Namespace: "nico-mat"})
	assert.NilError(t, err, output)
	arguments := fixture.cleanupArguments(t)
	for _, keepFlag := range []string{"--keep-db", "--keep-nico-core-config", "--keep-vault-cred", "--keep-dpf-crs"} {
		assert.Assert(t, !strings.Contains(arguments, keepFlag), "default cleanup contains %s: %s", keepFlag, arguments)
	}
}

func TestDestroyMachineATronShellKeepsDependencyNamespacesInternal(t *testing.T) {
	fixture := newMachineATronShellFixture(t)
	fixture.setInventory(t,
		"nico-machine-a-tron\tmat-custom",
		`{"items":[{"metadata":{"name":"mat-custom"}}]}`,
	)
	request := DestroyMachineATronRequest{Namespace: "mat-custom"}

	output, err := fixture.run(t, request)
	assert.NilError(t, err, output)
	environment := fixture.cleanupEnvironment(t)
	for _, expected := range []string{
		"MAT_NAMESPACE=mat-custom",
		"NICO_SYSTEM_NS=nico-system",
		"POSTGRES_NS=postgres",
		"VAULT_NS=vault",
		"DPF_NAMESPACE=dpf-operator-system",
	} {
		assert.Assert(t, strings.Contains(environment, expected), "upstream environment does not contain %s", expected)
	}
	calls := fixture.kubectlCalls(t)
	for _, namespace := range []string{"nico-system", "postgres", "vault", "dpf-operator-system"} {
		assert.Assert(t, strings.Contains(calls, namespace), "postconditions do not use namespace %s: %s", namespace, calls)
	}
}

const fakeMachineATronHelm = `#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >> "${MAT_TEST_STATE}/helm.calls"
printf 'helm %s\n' "$*" >> "${MAT_TEST_STATE}/operations.calls"

case "${1:-}" in
list)
	[[ "$*" == 'list --all --all-namespaces --filter ^nico-machine-a-tron$ --no-headers' ]] || {
		echo "unexpected Helm inventory command: $*" >&2
		exit 64
	}
	helm_list_mode="$(<"${MAT_TEST_STATE}/helm_list_mode")"
    if [[ "$helm_list_mode" == "error" ]] ||
        [[ "$helm_list_mode" == "error-after-cleanup" && -f "${MAT_TEST_STATE}/cleanup.args" ]]; then
        echo 'Helm inventory failed' >&2
        exit 1
    fi
    cat "${MAT_TEST_STATE}/releases"
    ;;
status)
    release="${2:?missing release}"
    shift 2
    namespace=""
    while (($#)); do
        case "$1" in
            -n|--namespace) namespace="${2:?missing namespace}"; shift 2 ;;
            *) shift ;;
        esac
    done
    grep -Eq "^${release}[[:space:]]+${namespace}([[:space:]]|$)" "${MAT_TEST_STATE}/releases"
    ;;
*)
    echo "unsupported fake helm command: $*" >&2
    exit 64
    ;;
esac
`

const fakeMachineATronKubectl = `#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >> "${MAT_TEST_STATE}/kubectl.calls"
printf 'kubectl %s\n' "$*" >> "${MAT_TEST_STATE}/operations.calls"

namespace_exists() {
    grep -Fq "\"name\":\"$1\"" "${MAT_TEST_STATE}/namespaces.json" || \
        grep -Fxq "$1" "${MAT_TEST_STATE}/dependency_namespaces"
}

namespace_argument() {
    local previous="" argument
    for argument in "$@"; do
        if [[ "$previous" == "-n" || "$previous" == "--namespace" ]]; then
            printf '%s\n' "$argument"
            return 0
        fi
        previous="$argument"
    done
    return 1
}

require_namespace() {
    local expected="$1"
    shift
    local actual
    actual="$(namespace_argument "$@")" || {
        echo "missing namespace ${expected}: $*" >&2
        exit 64
    }
    [[ "$actual" == "$expected" ]] || {
        echo "wrong namespace ${actual}; expected ${expected}: $*" >&2
        exit 64
    }
}

case "${1:-}" in
cluster-info)
	[[ "$*" == "cluster-info" ]] || { echo "unexpected cluster-info command: $*" >&2; exit 64; }
	[[ "$(<"${MAT_TEST_STATE}/cluster")" == "reachable" ]]
    ;;
wait)
    if [[ "$(<"${MAT_TEST_STATE}/wait_mode")" == "error" ]]; then
        echo 'wait failed' >&2
        exit 1
    fi
    resource=""
    for argument in "$@"; do
        [[ "$argument" == namespace/* ]] && resource="${argument#namespace/}"
    done
    [[ -n "$resource" ]] || { echo 'missing namespace resource' >&2; exit 64; }
    ! namespace_exists "$resource"
    ;;
get)
    resource="${2:-}"
	if [[ "$resource" == "pods" ]]; then
		require_namespace "postgres" "$@"
        [[ " $* " == *" -l application=spilo "* ]] || {
            echo "missing Patroni selector: $*" >&2
            exit 64
        }
        if [[ "$*" == *"range"* ]]; then
			printf 'postgres-0 master\n'
        else
            printf 'postgres-0\n'
        fi
        exit 0
    fi
	if [[ "$resource" == "cm" || "$resource" == "configmap" || "$resource" == "configmaps" || "$resource" == "configmap/nico-api-site-config-files" ]]; then
		[[ "$resource" == "configmap" && "${3:-}" == "nico-api-site-config-files" ]] || {
			echo "unexpected NICo Core ConfigMap command: $*" >&2
			exit 64
		}
		require_namespace "nico-system" "$@"
        if [[ " $* " == *" -o name "* || " $* " == *" --output name "* ]]; then
            printf 'configmap/nico-api-site-config-files\n'
        else
            cat "${MAT_TEST_STATE}/core_config.json"
        fi
        exit 0
    fi
	if [[ "$resource" == "deployments" ]]; then
		require_namespace "dpf-operator-system" "$@"
		cat "${MAT_TEST_STATE}/dpf_deployments"
		exit 0
	fi
	if [[ "$resource" == "deploy" || "$resource" == "deployment" || "$resource" == "deployment/nico-api" ]]; then
		[[ "$resource" == "deployment" && "${3:-}" == "nico-api" ]] || {
			echo "unexpected NICo Core deployment command: $*" >&2
			exit 64
		}
        require_namespace "nico-system" "$@"
		if [[ "$*" == *".status.observedGeneration"* ]]; then
			printf '%s/%s\n' "$(<"${MAT_TEST_STATE}/core_generation_current")" "$(<"${MAT_TEST_STATE}/core_observed_generation")"
		elif [[ "$*" == *".metadata.generation"* ]]; then
			cat "${MAT_TEST_STATE}/core_generation_current"
        else
            printf 'deployment.apps/nico-api\n'
        fi
        exit 0
    fi
    if [[ "$resource" == "crd" || "$resource" == customresourcedefinition* ]]; then
        printf 'customresourcedefinition.apiextensions.k8s.io/%s\n' "${3:-dpf-test}"
        exit 0
    fi
	if [[ "$resource" == *"dpu"* ]]; then
		require_namespace "dpf-operator-system" "$@"
		cat "${MAT_TEST_STATE}/dpf_resources"
        exit 0
    fi
	if [[ "$resource" == "secret" && "${3:-}" == "nico-machine-a-tron-certificate" ]]; then
        require_namespace "${MAT_NAMESPACE}" "$@"
        if [[ "$(<"${MAT_TEST_STATE}/certificate_secret")" == "present" ]]; then
            printf 'secret/nico-machine-a-tron-certificate\n'
            exit 0
        fi
        if [[ " $* " == *" --ignore-not-found "* ]]; then
            exit 0
        fi
        echo 'Error from server (NotFound): secret not found' >&2
        exit 1
    fi
	if [[ "$resource" == "secret" || "$resource" == "secret/nico-vault-token" ]]; then
		[[ "$resource" == "secret" && "${3:-}" == "nico-vault-token" ]] || {
			echo "unexpected NICo Vault token command: $*" >&2
			exit 64
		}
        require_namespace "nico-system" "$@"
        printf 'dGVzdC10b2tlbg=='
        exit 0
    fi
    if [[ "$resource" == "namespace" || "$resource" == "ns" ]]; then
        namespace="${3:?missing namespace}"
        if [[ "$(<"${MAT_TEST_STATE}/namespace_get_mode")" == "rbac" ]]; then
            echo "Error from server (Forbidden): namespaces \"${namespace}\" is forbidden" >&2
            exit 1
        fi
        if [[ "$(<"${MAT_TEST_STATE}/namespace_get_mode")" == "error-after-cleanup" && -f "${MAT_TEST_STATE}/cleanup.args" ]]; then
            echo "Error from server (ServiceUnavailable): namespace inspection unavailable" >&2
            exit 1
        fi
        if [[ -f "${MAT_TEST_STATE}/namespace_delete_called" ]] && \
            [[ "$(<"${MAT_TEST_STATE}/namespace_get_after_delete_mode")" == "rbac" ]]; then
            echo "Error from server (Forbidden): namespaces \"${namespace}\" is forbidden" >&2
            exit 1
        fi
        if namespace_exists "$namespace"; then
            if [[ "$*" == *"dante\\.nvidia\\.com/machine-a-tron-cleanup"* ]]; then
                cat "${MAT_TEST_STATE}/cleanup_marker"
                exit 0
            fi
            if [[ "$*" == *"nico\\.nvidia\\.com/managed"* ]]; then
                cat "${MAT_TEST_STATE}/namespace_managed"
                exit 0
            fi
            if [[ "$*" == *".metadata.uid"* ]]; then
                cat "${MAT_TEST_STATE}/namespace_uid"
                exit 0
            fi
            if [[ " $* " == *" -o name "* || " $* " == *" --output name "* ]]; then
                printf 'namespace/%s\n' "$namespace"
            else
                printf 'namespace/%s\n' "$namespace"
            fi
            exit 0
        fi
        if [[ " $* " == *" --ignore-not-found "* ]]; then
            exit 0
        fi
        echo "Error from server (NotFound): namespaces \"${namespace}\" not found" >&2
        exit 1
    fi
    echo "unsupported fake kubectl get command: $*" >&2
    exit 64
    ;;
exec)
	if [[ " $* " == *" psql "* ]]; then
		require_namespace "postgres" "$@"
		for expected in "postgres-0" "su postgres -c" "psql -d nico_system_nico" \
			"FROM machines)" "FROM machine_interfaces)" "FROM expected_machines)" \
			"FROM explored_endpoints)" "FROM explored_managed_hosts)" \
			"FROM machine_interfaces_deletion WHERE id = 1"; do
			[[ "$*" == *"$expected"* ]] || {
				echo "incomplete NICo machine database verification command; missing ${expected}: $*" >&2
				exit 64
			}
		done
		cat "${MAT_TEST_STATE}/database_counts"
        exit 0
    fi
	if [[ " $* " == *" vault "* ]]; then
		require_namespace "vault" "$@"
		[[ " $* " == *" vault-0 -c vault -- env VAULT_TOKEN="* ]] || {
			echo "unexpected Vault execution contract: $*" >&2
			exit 64
		}
        if [[ "$*" == *"vault token lookup"* || "$*" == *"vault status"* ]]; then
            printf '{"data":{"id":"test-token"}}\n'
            exit 0
        fi
        case "$(<"${MAT_TEST_STATE}/vault_credentials")" in
        absent) echo 'No value found at the requested path' >&2; exit 2 ;;
        site-residual)
            [[ "$*" == *"secrets/machines/bmc/site" ]] && { echo '- root'; exit 0; }
            echo 'No value found at the requested path' >&2; exit 2 ;;
        factory-residual)
            [[ "$*" == *"secrets/machines/all_hosts/factory_default/bmc-metadata-items" ]] && { echo '- dell'; exit 0; }
            echo 'No value found at the requested path' >&2; exit 2 ;;
        mac-residual)
            [[ "$*" == *"secrets/machines/bmc" ]] && { echo '- aa:bb:cc:dd:ee:ff/'; exit 0; }
            echo 'No value found at the requested path' >&2; exit 2 ;;
        forbidden) echo 'permission denied' >&2; exit 2 ;;
        *) echo 'unknown Vault state' >&2; exit 64 ;;
        esac
    fi
    echo "unsupported fake kubectl exec command: $*" >&2
    exit 64
    ;;
rollout)
    require_namespace "nico-system" "$@"
    [[ " $* " == *" deployment/nico-api "* ]] || {
        echo "wrong rollout target: $*" >&2
        exit 64
    }
    if [[ "${2:-}" == "restart" ]]; then
        generation_mode="$(<"${MAT_TEST_STATE}/core_generation_mode")"
        if [[ "$generation_mode" == "advance" || "$generation_mode" == "unobserved" ]]; then
            current_generation="$(<"${MAT_TEST_STATE}/core_generation_current")"
            next_generation="$((current_generation + 1))"
            printf '%s\n' "${next_generation}" > "${MAT_TEST_STATE}/core_generation_current"
            if [[ "$generation_mode" == "advance" ]]; then
                printf '%s\n' "${next_generation}" > "${MAT_TEST_STATE}/core_observed_generation"
            fi
        fi
        exit 0
    fi
    [[ "${2:-}" == "status" ]] || { echo "unsupported rollout action: $*" >&2; exit 64; }
    if [[ "$(<"${MAT_TEST_STATE}/core_rollout")" == "ready" ]]; then
        exit 0
    fi
    echo 'nico-api rollout failed' >&2
    exit 1
    ;;
label)
    resource="${2:-}"
    namespace="${3:-}"
    label="${4:-}"
    [[ "$resource" == "namespace" && -n "$namespace" ]] || {
        echo "unsupported fake kubectl label command: $*" >&2
        exit 64
    }
    case "$label" in
    dante.nvidia.com/machine-a-tron-cleanup=true)
        printf 'true\n' > "${MAT_TEST_STATE}/cleanup_marker"
        ;;
    dante.nvidia.com/machine-a-tron-cleanup-)
        : > "${MAT_TEST_STATE}/cleanup_marker"
        ;;
    *)
        echo "unsupported fake namespace label: $label" >&2
        exit 64
        ;;
    esac
    ;;
delete)
    resource="${2:-}"
    if [[ "$resource" == "namespace" || "$resource" == "ns" ]]; then
		namespace=""
		selector=""
		if [[ -n "${3:-}" && "${3:-}" != -* ]]; then
			namespace="$3"
		fi
		for argument in "$@"; do
			case "$argument" in
			--field-selector=metadata.name=*) namespace="${argument#--field-selector=metadata.name=}" ;;
			--selector=*) selector="${argument#--selector=}" ;;
			esac
		done
		[[ -n "$namespace" ]] || { echo "missing namespace selector: $*" >&2; exit 64; }
		if [[ -n "$selector" ]]; then
			[[ "$selector" == "dante.nvidia.com/machine-a-tron-cleanup=true" ]] || {
				echo "unexpected namespace ownership selector: $selector" >&2
				exit 64
			}
			[[ "$(<"${MAT_TEST_STATE}/cleanup_marker")" == "true" ]] || exit 0
		fi
        printf 'true\n' > "${MAT_TEST_STATE}/namespace_delete_called"
        if [[ "$(<"${MAT_TEST_STATE}/namespace_delete_mode")" == "remove" ]]; then
            printf '{"items":[]}\n' > "${MAT_TEST_STATE}/namespaces.json"
            : > "${MAT_TEST_STATE}/cleanup_marker"
        fi
        exit 0
    fi
    echo "unsupported fake kubectl delete command: $*" >&2
    exit 64
    ;;
*)
    echo "unsupported fake kubectl command: $*" >&2
    exit 64
    ;;
esac
`

const fakeMachineATronCleaner = `#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" > "${MAT_TEST_STATE}/cleanup.args"
printf 'cleaner %s\n' "$*" >> "${MAT_TEST_STATE}/operations.calls"
printf 'MAT_NAMESPACE=%s\nNICO_SYSTEM_NS=%s\nPOSTGRES_NS=%s\nVAULT_NS=%s\nDPF_NAMESPACE=%s\n' \
    "${MAT_NAMESPACE}" "${NICO_SYSTEM_NS}" "${POSTGRES_NS}" "${VAULT_NS}" "${DPF_NAMESPACE}" \
    > "${MAT_TEST_STATE}/cleanup.env"

exit_code="$(<"${MAT_TEST_STATE}/cleanup_exit")"
[[ "$exit_code" == "0" ]] || exit "$exit_code"

case "$(<"${MAT_TEST_STATE}/cleanup_mutation")" in
full)
    core_was_dirty=false
    if grep -Eq 'bmc_proxy|override_target_(host|ip|port)' "${MAT_TEST_STATE}/core_config.json"; then
        core_was_dirty=true
    fi
    : > "${MAT_TEST_STATE}/releases"
    printf 'absent\n' > "${MAT_TEST_STATE}/certificate_secret"
    if [[ " $* " != *" --keep-db "* ]]; then
        printf '0/0/0/0/0/1\n' > "${MAT_TEST_STATE}/database_counts"
    fi
    if [[ " $* " != *" --keep-nico-core-config "* ]]; then
        printf '{"data":{"site-explorer.yaml":"log_level: info\\n"}}\n' > "${MAT_TEST_STATE}/core_config.json"
        generation_mode="$(<"${MAT_TEST_STATE}/core_generation_mode")"
        if $core_was_dirty && [[ "$generation_mode" == "advance" || "$generation_mode" == "unobserved" ]]; then
            current_generation="$(<"${MAT_TEST_STATE}/core_generation_current")"
            next_generation="$((current_generation + 1))"
            printf '%s\n' "${next_generation}" > "${MAT_TEST_STATE}/core_generation_current"
            if [[ "$generation_mode" == "advance" ]]; then
                printf '%s\n' "${next_generation}" > "${MAT_TEST_STATE}/core_observed_generation"
            fi
        fi
    fi
    if [[ " $* " != *" --keep-dpf-crs "* ]]; then
        : > "${MAT_TEST_STATE}/dpf_resources"
    fi
    if [[ " $* " != *" --keep-vault-cred "* ]]; then
        printf 'absent\n' > "${MAT_TEST_STATE}/vault_credentials"
    fi
    ;;
release-only)
    : > "${MAT_TEST_STATE}/releases"
    ;;
none)
    ;;
*)
    echo 'unknown cleanup mutation' >&2
    exit 64
    ;;
esac

if [[ -s "${MAT_TEST_STATE}/namespace_uid_after_cleanup" ]]; then
    cp "${MAT_TEST_STATE}/namespace_uid_after_cleanup" "${MAT_TEST_STATE}/namespace_uid"
fi
if [[ "$(<"${MAT_TEST_STATE}/namespace_appears_after_cleanup")" == "true" ]]; then
    printf '{"items":[{"metadata":{"name":"%s"}}]}\n' "${MAT_NAMESPACE}" > "${MAT_TEST_STATE}/namespaces.json"
fi
`
