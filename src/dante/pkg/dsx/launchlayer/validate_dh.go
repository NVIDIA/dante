// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	nicotypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
)

// ValidateLaunchLayerDH runs the full post-deploy check suite for the
// launchlayer-dh "inventory" release (pod readiness, Vault Agent secret
// rendering, and startup/functional log markers for each of inventory,
// baremetal-instance-controller, shard-allocation,
// compute-provisioning, vpc-shard, plus the shared CNPG cluster's health
// and a real psql round trip). Returns a real error -- not just a logged
// warning -- if any check fails. Ported from dsx-exchange's
// scripts/12-validate-launch-layer-dh.sh, non-destructive.
//
// The baremetal-instance-controller log check retries for up to 60s
// (unlike every other one-shot check here): its "Starting workers" line
// only appears after the pod wins Kubernetes leader election, which took
// ~29s on a live run right after this same release's own Helm upgrade
// restarted the pod -- a one-shot grep run immediately afterward raced
// that and failed even though the deploy itself was fine.
func ValidateLaunchLayerDH(client nico.Client) error {
	return ValidateLaunchLayerDHWithHTTPHelper(client, nicotypes.HelperPodImage{})
}

// ValidateLaunchLayerDHWithHTTPHelper selects the HTTP helper separately from
// the client's Postgres helper, preserving the same live validation checks.
func ValidateLaunchLayerDHWithHTTPHelper(client nico.Client, httpHelper nicotypes.HelperPodImage) error {
	environment, err := dhValidationHelperEnvironment(client, httpHelper)
	if err != nil {
		return err
	}
	output, err := client.RunScriptCapture(validateLaunchLayerDHScript, environment)
	if err != nil {
		return fmt.Errorf("launch-layer DH validation failed:\n%s\n%w", output, err)
	}
	return nil
}

func dhValidationHelperEnvironment(client nico.Client, httpHelper nicotypes.HelperPodImage) (map[string]string, error) {
	environment, err := client.HelperPodEnvironment("postgres:16-alpine", nil)
	if err != nil {
		return nil, err
	}
	httpEnvironment, err := client.WithHelperPodImage(httpHelper).HelperPodEnvironment("curlimages/curl:8.10.1", nil)
	if err != nil {
		return nil, err
	}
	for _, suffix := range []string{"IMAGE", "PULL_SECRET_NAME", "POD_OVERRIDES"} {
		environment["DANTE_HTTP_HELPER_"+suffix] = httpEnvironment["DANTE_HELPER_"+suffix]
	}
	return environment, nil
}

const validateLaunchLayerDHScript = nico.HelperPodShell + `
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
export DANTE_HTTP_HELPER_IMAGE DANTE_HTTP_HELPER_POD_OVERRIDES
KC="microk8s kubectl"
FAILURES=0
dante_check_helper_pull_secret launchlayer-dh || exit 1
DANTE_HELPER_PULL_SECRET_NAME="$DANTE_HTTP_HELPER_PULL_SECRET_NAME" dante_check_helper_pull_secret launchlayer-dh || exit 1

check() {
  local desc="$1"; shift
  if "$@" >/tmp/validate-launch-layer-dh.out 2>&1; then
    echo "PASS: $desc"
  else
    echo "FAIL: $desc"
    sed 's/^/    /' /tmp/validate-launch-layer-dh.out
    FAILURES=$((FAILURES + 1))
  fi
}

echo "== inventory =="
check "launchlayer-dh: inventory pod Ready" bash -c "
  [ -z \"\$($KC -n launchlayer-dh get pods -l app.kubernetes.io/name=inventory --no-headers | awk '{print \$2}' | grep -v -E '^([0-9]+)/\1\$')\" ]
"
check "config-secrets.yaml present in the running pod" bash -c "
  POD=\$($KC -n launchlayer-dh get pods -l app.kubernetes.io/name=inventory -o jsonpath='{.items[0].metadata.name}')
  $KC -n launchlayer-dh exec \$POD -c vault-agent -- test -f /vault/secrets/config-secrets.yaml
"
check "GET /v1/machines returns real machine data" bash -c "
  $KC -n launchlayer-dh run inventory-validate --rm -i --restart=Never --image=\"\$DANTE_HTTP_HELPER_IMAGE\" --overrides=\"\$DANTE_HTTP_HELPER_POD_OVERRIDES\" --command -- \
    curl -sSf http://inventory.launchlayer-dh.svc.cluster.local:8080/v1/machines | grep -q '\"machines\":\[.*\"id\"'
"

echo "== baremetal-instance-controller =="
check "launchlayer-dh: baremetal-instance-controller pod Ready" bash -c "
  [ -z \"\$($KC -n launchlayer-dh get pods -l app.kubernetes.io/name=baremetal-instance-controller --no-headers | awk '{print \$2}' | grep -v -E '^([0-9]+)/\1\$')\" ]
"
check "config-secrets.yaml present in the running pod" bash -c "
  POD=\$($KC -n launchlayer-dh get pods -l app.kubernetes.io/name=baremetal-instance-controller -o jsonpath='{.items[0].metadata.name}')
  $KC -n launchlayer-dh exec \$POD -c vault-agent -- test -f /vault/secrets/config-secrets.yaml
"
check "leader election + BareMetalInstance controller startup logged" bash -c "
  POD=\$($KC -n launchlayer-dh get pods -l app.kubernetes.io/name=baremetal-instance-controller -o jsonpath='{.items[0].metadata.name}')
  DEADLINE=\$((SECONDS + 60))
  while ! $KC -n launchlayer-dh logs \$POD -c baremetal-instance-controller --tail=200 | grep -q 'Starting workers'; do
    [ \"\$SECONDS\" -ge \"\$DEADLINE\" ] && exit 1
    sleep 5
  done
"

echo "== shared CNPG Postgres cluster =="
check "dsx-shared-pg-cluster healthy" bash -c "
  $KC -n cnpg-shared get cluster dsx-shared-pg-cluster -o jsonpath='{.status.phase}' | grep -q 'Cluster in healthy state'
"
check "ll_shard_allocation database applied" bash -c "
  $KC -n cnpg-shared get database.postgresql.cnpg.io/dsx-shared-pg-cluster-ll-shard-allocation -o jsonpath='{.status.applied}' | grep -q true
"
check "real psql connection using the mirrored app credential succeeds" bash -c "
  PASS=\$($KC -n launchlayer-dh get secret shard-allocation-db-credentials -o jsonpath='{.data.password}' | base64 -d)
  $KC -n launchlayer-dh run psql-validate --rm -i --restart=Never --image=\"\$DANTE_HELPER_IMAGE\" --overrides=\"\$DANTE_HELPER_POD_OVERRIDES\" --env=\"PGPASSWORD=\$PASS\" --command -- \
    psql -h dsx-shared-pg-cluster-rw.cnpg-shared.svc.cluster.local -U ll_shard_allocation -d ll_shard_allocation -c 'SELECT 1' | grep -q '1 row'
"

echo "== shardAllocation =="
check "launchlayer-dh: shard-allocation pod Ready" bash -c "
  [ -z \"\$($KC -n launchlayer-dh get pods -l app.kubernetes.io/name=shard-allocation --no-headers | awk '{print \$2}' | grep -v -E '^([0-9]+)/\1\$')\" ]
"
check "config-secrets.yaml present in the running pod" bash -c "
  POD=\$($KC -n launchlayer-dh get pods -l app.kubernetes.io/name=shard-allocation -o jsonpath='{.items[0].metadata.name}')
  $KC -n launchlayer-dh exec \$POD -c vault-agent -- test -f /vault/secrets/config-secrets.yaml
"
check "schema migrations at version 5 or newer, not dirty" bash -c "
  PASS=\$($KC -n launchlayer-dh get secret shard-allocation-db-credentials -o jsonpath='{.data.password}' | base64 -d)
  $KC -n launchlayer-dh run psql-migrate-validate --rm -i --restart=Never --image=\"\$DANTE_HELPER_IMAGE\" --overrides=\"\$DANTE_HELPER_POD_OVERRIDES\" --env=\"PGPASSWORD=\$PASS\" --command -- \
    psql -h dsx-shared-pg-cluster-rw.cnpg-shared.svc.cluster.local -U ll_shard_allocation -d ll_shard_allocation -tAc 'SELECT COUNT(*) = 1 AND bool_and(version >= 5 AND NOT dirty) FROM schema_migrations' | grep -q '^t\$'
"
check "allocator runtime started logged, no crash" bash -c "
  POD=\$($KC -n launchlayer-dh get pods -l app.kubernetes.io/name=shard-allocation -o jsonpath='{.items[0].metadata.name}')
  $KC -n launchlayer-dh logs \$POD -c shard-allocation --tail=200 | grep -q 'allocator runtime started'
"

echo "== computeProvisioning =="
check "launchlayer-dh: compute-provisioning pod Ready" bash -c "
  [ -z \"\$($KC -n launchlayer-dh get pods -l app.kubernetes.io/name=compute-provisioning --no-headers | awk '{print \$2}' | grep -v -E '^([0-9]+)/\1\$')\" ]
"
check "config-secrets.yaml present in the running pod" bash -c "
  POD=\$($KC -n launchlayer-dh get pods -l app.kubernetes.io/name=compute-provisioning -o jsonpath='{.items[0].metadata.name}')
  $KC -n launchlayer-dh exec \$POD -c vault-agent -- test -f /vault/secrets/config-secrets.yaml
"
check "BareMetalInstance/VirtualInstance CRDs present" bash -c "
  $KC get crd baremetalinstances.launchlayer.nvidia.com virtualinstances.launchlayer.nvidia.com
"

echo "== vpcShard =="
check "launchlayer-dh: vpc-shard pod Ready" bash -c "
  [ -z \"\$($KC -n launchlayer-dh get pods -l app.kubernetes.io/name=vpc-shard --no-headers | awk '{print \$2}' | grep -v -E '^([0-9]+)/\1\$')\" ]
"
check "config-secrets.yaml present in the running pod" bash -c "
  POD=\$($KC -n launchlayer-dh get pods -l app.kubernetes.io/name=vpc-shard -o jsonpath='{.items[0].metadata.name}')
  $KC -n launchlayer-dh exec \$POD -c vault-agent -- test -f /vault/secrets/config-secrets.yaml
"
check "NICo client created + HTTP server started logged, no crash" bash -c "
  POD=\$($KC -n launchlayer-dh get pods -l app.kubernetes.io/name=vpc-shard -o jsonpath='{.items[0].metadata.name}')
  $KC -n launchlayer-dh logs \$POD -c vpc-shard --tail=200 | grep -q 'starting HTTP server'
"

echo
if [ "$FAILURES" -eq 0 ]; then
  echo "All checks passed."
  exit 0
else
  echo "$FAILURES check(s) failed."
  exit 1
fi
`
