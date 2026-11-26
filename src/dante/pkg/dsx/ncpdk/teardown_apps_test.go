// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ncpdk

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A delete of argocdApps passes only once no Application is left in argocd:
// the collection's role returns when the root Application is gone, while the
// children's cascade still runs.
func TestDeleteOfArgocdAppsWaitsUntilNoApplicationIsLeft(t *testing.T) {
	h := newDeployHarness(t)
	// The stub cluster lists the Applications in $STUB_STATE/apps; each list removes one.
	kubectl := `#!/usr/bin/env bash
echo "kubectl $*" >> "$STUB_STATE/kubectl.log"
case "$*" in
  *"get crd applications.argoproj.io"*) [ -e "$STUB_STATE/no-crd" ] && { echo 'Error from server (NotFound): customresourcedefinitions "applications.argoproj.io" not found' >&2; exit 1; }; echo customresourcedefinition.apiextensions.k8s.io/applications.argoproj.io ;;
  *"-n argocd get applications.argoproj.io"*)
    [ -s "$STUB_STATE/apps" ] || exit 0
    sed 's#^#application.argoproj.io/#' "$STUB_STATE/apps"
    [ -e "$STUB_STATE/stuck" ] || sed -i 1d "$STUB_STATE/apps" ;;
esac
`
	if err := os.WriteFile(filepath.Join(h.bin, "kubectl"), []byte(kubectl), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Join(h.dir, "site-config/inventory/group_vars"), 0o755)
	_ = os.WriteFile(filepath.Join(h.dir, "site-config/.vault-password"), []byte("p"), 0o600)
	apps := func(names string) {
		if err := os.WriteFile(filepath.Join(h.state, "apps"), []byte(names), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	extra := func(selector string, more ...string) []string {
		return append([]string{"INVENTORY_GENERATE=false", "MANIFESTS_JSON=[]", "REPOSITORIES_JSON=[]", "SELECTOR=" + selector, "FORCE_BULK=false"}, more...)
	}

	apps("nico-core\ndpf\n")
	out, err := h.run(t, ActionDelete, extra("argocdApps")...)
	if err != nil || !strings.Contains(out, "no Argo CD Application left in argocd") {
		t.Fatalf("cascade finishing: %v\n%s", err, out)
	}
	if log, _ := os.ReadFile(filepath.Join(h.state, "kubectl.log")); strings.Count(string(log), "get applications.argoproj.io") != 3 {
		t.Fatalf("expected three lists:\n%s", log)
	}

	apps("nico-core\ndpf\n")
	_ = os.WriteFile(filepath.Join(h.state, "stuck"), nil, 0o644)
	out, err = h.run(t, ActionDelete, extra("argocdApps", "APPS_GONE_TIMEOUT=1")...)
	if err == nil || !strings.Contains(out, "Argo CD Applications still in argocd after 1s: nico-core dpf") || strings.Contains(out, "NCPDK_DEPLOY_RESULT") {
		t.Fatalf("stuck cascade: %v\n%s", err, out)
	}

	// Without the Application definition there is nothing left to wait for.
	_ = os.WriteFile(filepath.Join(h.state, "no-crd"), nil, 0o644)
	if out, err := h.run(t, ActionDelete, extra("argocdApps")...); err != nil || !strings.Contains(out, "no Argo CD Application definition left") {
		t.Fatalf("no CRD: %v\n%s", err, out)
	}

	// Other components do not wait.
	_ = os.Remove(filepath.Join(h.state, "kubectl.log"))
	if out, err := h.run(t, ActionDelete, extra("argocd")...); err != nil || strings.Contains(out, "Argo CD Application") {
		t.Fatalf("delete argocd: %v\n%s", err, out)
	}
	if log, _ := os.ReadFile(filepath.Join(h.state, "kubectl.log")); len(log) != 0 {
		t.Fatalf("delete argocd listed Applications:\n%s", log)
	}
}
