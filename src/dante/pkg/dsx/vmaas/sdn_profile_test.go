// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSoftwareSDNRejectsDPUHostsBeforeMutation(t *testing.T) {
	for _, mode := range []string{"software", "dpu", "api-error"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			stub := `#!/bin/sh
set -eu
if [ "$1" = kubectl ]; then
  shift
  case "$*" in
    *'get secret '*) printf 'ZHVtbXk='; exit 0 ;;
    'config view '*) echo https://management.invalid; exit 0 ;;
  esac
fi
[ "$1" = --kubeconfig ] || exit 90
shift 2
case "$*" in
  'config view '*) echo https://tenant.invalid ;;
  'get --raw /readyz') echo ok ;;
  'get nodes -l k8s.ovn.org/dpu-host -o name')
    case "$TEST_MODE" in
      dpu) echo node/paired-worker ;;
      api-error) echo 'node listing denied' >&2; exit 1 ;;
    esac ;;
  'create namespace '*|'apply -f -'*) echo "$*" >> "$MUTATIONS" ;;
  *'get secret '*) exit 0 ;;
  *) echo "unexpected kubectl call: $*" >&2; exit 91 ;;
esac
`
			for _, name := range []string{"microk8s", "kubectl"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(stub), 0700); err != nil {
					t.Fatal(err)
				}
			}
			mutations := filepath.Join(dir, "mutations")
			cmd := exec.Command("bash")
			cmd.Stdin = strings.NewReader(tenantKubeconfigAndNamespacesScript)
			cmd.Env = append(os.Environ(), "HOME="+dir, "PATH="+dir+":"+os.Getenv("PATH"),
				"TEST_MODE="+mode, "MUTATIONS="+mutations,
				"DANTE_MIRROR_NAMESPACE=management", "DANTE_MIRROR_SECRET=tenant-admin",
				"DANTE_SDN_NAMESPACES=ovn-kubernetes", "DANTE_PULL_SECRET_NAME=existing",
				"DANTE_NGC_LAUNCHLAYER_API_KEY=", "DANTE_REFLECT_SOURCE_NS=launchlayer")
			output, err := cmd.CombinedOutput()
			if mode == "software" {
				if err != nil || !strings.Contains(string(output), "DANTE_TENANT_API_SERVER=https://tenant.invalid") {
					t.Fatalf("software bootstrap failed: %v\n%s", err, output)
				}
				if _, err := os.Stat(mutations); err != nil {
					t.Fatalf("software bootstrap did not reach namespace creation: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("%s must stop the software installer\n%s", mode, output)
			}
			if _, err := os.Stat(mutations); !os.IsNotExist(err) {
				t.Fatalf("%s reached namespace mutation: %v\n%s", mode, err, output)
			}
			if mode == "dpu" && !strings.Contains(string(output), "OVN DPU-host nodes") {
				t.Fatalf("missing actionable refusal: %s", output)
			}
		})
	}
}
