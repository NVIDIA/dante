// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import "github.com/nvidia/dante/src/dante/pkg/dsx/nico"

// FixNICoVPCVNIPool corrects NICo's vpc-vni resource pool, which this
// lab's site bring-up seeded as a single un-split range with every row
// auto_assign=true. VPC creation always passes an explicit/requested VNI,
// so the allocation query needs matching rows with auto_assign=false --
// with every row seeded true, allocation fails with ResourceExhausted
// regardless of how many rows are actually free. Ported from
// dsx-exchange's scripts/23-fix-nico-vpc-vni-pool.sh.
//
// Idempotent: checks the pool's current declared range before touching
// anything, no-ops if already correct. DESTRUCTIVE ON THE UNDERLYING NICo
// DATABASE if it does need to run -- deletes existing free rows for this
// one pool and its resource_pool_def snapshot so NICo's own
// reconcile_pool_defs re-seeds cleanly, after taking a full backup first.
// Only ever deletes rows in state='free' (never allocated rows) and only
// for the exact pool name "vpc-vni". This is a stopgap for this lab
// instance's own site bring-up; the real fix belongs upstream in that
// bring-up's own config.
func FixNICoVPCVNIPool(client nico.Client) error {
	return client.RunScript(fixNICoVPCVNIPoolScript, nil)
}

const fixNICoVPCVNIPoolScript = `
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"

CORRECT_RANGES='ranges = [
  { start = "61226", end = "61230" },
  { start = "61231", end = "61258", auto_assign = false },
]'

CURRENT=$(microk8s kubectl -n nico-system get configmap nico-api-site-config-files \
  -o jsonpath='{.data.nico-api-site-config\.toml}')

# Idempotency probe MUST be a single, unambiguous line. grep -F treats a
# multiline pattern as a list of alternative fixed strings (match if ANY
# constituent line matches), and CORRECT_RANGES' first line is the generic
# "ranges = [" which appears in every other pool block in this config --
# so grep -qF "$CORRECT_RANGES" always false-positived and this task
# skipped the fix while reporting success (live: pool stayed 60000-60099,
# VPC create failed ResourceExhausted). Match the specific split-range line
# the replacement writes instead.
if echo "$CURRENT" | grep -qF '{ start = "61226", end = "61230" }'; then
  echo "vpc-vni pool already has the correct split range, nothing to do."
  exit 0
fi

echo "vpc-vni pool needs the fix -- backing up current state first."
BACKUP_DIR="/tmp/dante-nico-vpc-vni-backup-$(date +%Y%m%d-%H%M%S)"
mkdir -p "$BACKUP_DIR"
microk8s kubectl -n nico-system get configmap nico-api-site-config-files -o yaml \
  > "$BACKUP_DIR/nico-api-site-config-files.yaml"

DB_USER=$(microk8s kubectl -n nico-system get secret nico-system.nico.nico-pg-cluster.credentials -o jsonpath='{.data.username}' | base64 -d)
DB_PASS=$(microk8s kubectl -n nico-system get secret nico-system.nico.nico-pg-cluster.credentials -o jsonpath='{.data.password}' | base64 -d)

microk8s kubectl -n nico-system run nico-vpc-vni-backup --rm -i --restart=Never --image=postgres:16-alpine --env="PGPASSWORD=$DB_PASS" --command -- \
  psql -h nico-pg-cluster.postgres.svc.cluster.local -U "$DB_USER" -d nico_system_nico \
  -c "COPY (SELECT * FROM resource_pool WHERE name='vpc-vni') TO STDOUT WITH CSV HEADER" \
  < /dev/null > "$BACKUP_DIR/resource_pool_vpc-vni.csv"
microk8s kubectl -n nico-system run nico-vpc-vni-backup2 --rm -i --restart=Never --image=postgres:16-alpine --env="PGPASSWORD=$DB_PASS" --command -- \
  psql -h nico-pg-cluster.postgres.svc.cluster.local -U "$DB_USER" -d nico_system_nico \
  -c "COPY (SELECT * FROM resource_pool_def WHERE name='vpc-vni') TO STDOUT WITH CSV HEADER" \
  < /dev/null > "$BACKUP_DIR/resource_pool_def_vpc-vni.csv"
echo "backed up to $BACKUP_DIR"

python3 - "$CORRECT_RANGES" <<'PYEOF'
import json, subprocess, sys

correct_ranges = sys.argv[1]
old_block_marker = 'ranges = [{ start = "60000", end = "60099" }]'

cm = json.loads(subprocess.check_output([
    "microk8s", "kubectl", "-n", "nico-system", "get", "configmap",
    "nico-api-site-config-files", "-o", "json",
]))

changed = 0
for key in list(cm.get("data", {}).keys()):
    content = cm["data"][key]
    if old_block_marker in content:
        cm["data"][key] = content.replace(old_block_marker, correct_ranges)
        changed += 1

if changed == 0:
    print("WARNING: expected old range marker not found in any config key; "
          "leaving ConfigMap untouched. Check manually.", file=sys.stderr)
    sys.exit(1)

for k in ["resourceVersion", "uid", "creationTimestamp", "managedFields"]:
    cm.get("metadata", {}).pop(k, None)

p = subprocess.run(
    ["microk8s", "kubectl", "apply", "-f", "-"],
    input=json.dumps(cm), text=True, check=True,
)
print(f"patched {changed} config key(s)")
PYEOF

echo "clearing stale vpc-vni pool rows/snapshot so NICo re-seeds from the fixed config"
microk8s kubectl -n nico-system run nico-vpc-vni-reseed --rm -i --restart=Never --image=postgres:16-alpine --env="PGPASSWORD=$DB_PASS" --command -- \
  psql -h nico-pg-cluster.postgres.svc.cluster.local -U "$DB_USER" -d nico_system_nico -c "
DELETE FROM resource_pool WHERE name='vpc-vni' AND state='{\"state\": \"free\"}'::jsonb;
DELETE FROM resource_pool_def WHERE name='vpc-vni';
" < /dev/null

echo "restarting nico-api to trigger reconcile_pool_defs"
microk8s kubectl -n nico-system rollout restart deploy/nico-api
microk8s kubectl -n nico-system rollout status deploy/nico-api --timeout=180s

echo "vpc-vni pool fix complete."
`
