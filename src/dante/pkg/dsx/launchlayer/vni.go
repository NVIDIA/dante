// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// FixNICoVPCVNIPool rewrites an already-deployed NICo site's `[pools.vpc-vni]`
// ranges to the canonical nico.VPCVNIPoolRangesTOML and makes NICo re-seed
// the pool from it. Fresh sites brought up by pkg/dsx/nico_lab already get
// that declaration at source; this task exists for sites deployed before
// that (which were seeded as a single 60000-60099 range, every row
// auto_assign=true) and for the intermediate 61226-61230/61231-61258 split,
// both of which make LaunchLayer's explicit-VNI VPC creates fail (see the
// constant's doc comment for the allocator semantics).
//
// Idempotent: structurally compares the pool's current ranges declaration in
// every site-config key against the canonical one and no-ops when they all
// already match, so a partially-fixed ConfigMap (one key correct, one stale)
// is still repaired. DESTRUCTIVE ON THE UNDERLYING NICo DATABASE when it does
// run: deletes this one pool's free rows and its resource_pool_def snapshot
// so NICo's own reconcile_pool_defs re-seeds cleanly (it treats a changed
// declaration as drift and only warns), after taking a full backup. Only ever
// deletes rows in state='free' (never allocated rows) and only for the exact
// pool name "vpc-vni". Ends by asserting the postconditions -- the live
// ConfigMap re-probes as correct and the live resource_pool rows match
// nico.VPCVNIPoolExpectedRows -- so "completed successfully" means the pool
// is really fixed, not just that the commands ran.
func FixNICoVPCVNIPool(client nico.Client) error {
	return client.RunScript(fixNICoVPCVNIPoolScript(), nil)
}

func fixNICoVPCVNIPoolScript() string {
	script := strings.ReplaceAll(fixNICoVPCVNIPoolScriptTemplate, "__PYTHON__", vpcVNIPoolPython)
	script = strings.ReplaceAll(script, "__CANONICAL_RANGES__", nico.VPCVNIPoolRangesTOML)
	return strings.ReplaceAll(script, "__EXPECTED_ROWS__", strings.Join(nico.VPCVNIPoolExpectedRows, "\n"))
}

// vpcVNIPoolPython is the ConfigMap transform, kept free of kubectl so it can
// be unit-tested on fixture ConfigMaps. Usage:
//
//	python3 -c "$PY" probe <configmap.json> <canonical-ranges>
//	python3 -c "$PY" apply <configmap.json> <canonical-ranges>
//
// Both modes locate the `[pools.vpc-vni]` table in every site-config key and
// structurally compare its `ranges = [...]` declaration (comments and
// whitespace ignored) to the canonical one. probe exits 0 when every key is
// already correct and 3 when at least one needs the fix; apply prints the
// patched ConfigMap JSON on stdout (ready for `kubectl apply -f -`). Either
// mode exits 1 if no key declares the pool at all, or a key declares it
// without a ranges assignment -- those are not shapes this task knows how to
// repair and must be looked at by hand rather than silently skipped.
const vpcVNIPoolPython = `
import json, re, sys

mode, path, canonical = sys.argv[1], sys.argv[2], sys.argv[3]
if mode not in ("probe", "apply"):
    sys.exit(f"unknown mode {mode!r}")

# [pools.vpc-vni] up to (not including) the next TOML table header.
SECTION = re.compile(r'^\[pools\.vpc-vni\][^\n]*\n(.*?)(?=^\[|\Z)', re.M | re.S)
# The ranges assignment inside that table, one-line or multi-line. The
# array holds inline tables ({...}) only, so its first "]" closes it.
RANGES = re.compile(r'^ranges\s*=\s*\[.*?\]', re.M | re.S)

def normalize(decl):
    decl = re.sub(r'#[^\n]*', '', decl)
    decl = re.sub(r'\s+', '', decl)
    return decl.replace(',]', ']')

want = normalize(canonical)

with open(path) as fh:
    cm = json.load(fh)

seen = 0
stale = []
for key in sorted(cm.get("data", {})):
    content = cm["data"][key]
    section = SECTION.search(content)
    if not section:
        continue
    seen += 1
    decl = RANGES.search(section.group(1))
    if not decl:
        sys.exit(f"{key}: [pools.vpc-vni] has no ranges assignment; refusing to guess")
    have = decl.group(0)
    if normalize(have) == want:
        print(f"{key}: vpc-vni ranges already canonical", file=sys.stderr)
        continue
    stale.append(key)
    print(f"{key}: vpc-vni ranges need the fix (currently {normalize(have)})", file=sys.stderr)
    if mode == "apply":
        start = section.start(1) + decl.start()
        end = section.start(1) + decl.end()
        cm["data"][key] = content[:start] + canonical + content[end:]

if seen == 0:
    sys.exit("no site-config key declares [pools.vpc-vni]; refusing to guess")

if mode == "probe":
    sys.exit(3 if stale else 0)

for k in ("resourceVersion", "uid", "creationTimestamp", "managedFields"):
    cm.get("metadata", {}).pop(k, None)
json.dump(cm, sys.stdout)
print(f"patched {len(stale)} config key(s): {' '.join(stale)}", file=sys.stderr)
`

const fixNICoVPCVNIPoolScriptTemplate = `
set -euo pipefail
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"

CANONICAL_RANGES=$(cat <<'EOF'
__CANONICAL_RANGES__
EOF
)
EXPECTED_ROWS=$(cat <<'EOF'
__EXPECTED_ROWS__
EOF
)
PY=$(cat <<'PYEOF'
__PYTHON__
PYEOF
)

WORK=$(mktemp -d /tmp/dante-nico-vpc-vni.XXXXXX)
fetch_cm() {
  microk8s kubectl -n nico-system get configmap nico-api-site-config-files -o json > "$WORK/cm.json"
}
probe() {
  fetch_cm
  python3 -c "$PY" probe "$WORK/cm.json" "$CANONICAL_RANGES"
}

if probe; then
  echo "vpc-vni pool already declares the canonical ranges in every site-config key, nothing to do."
  exit 0
fi

echo "vpc-vni pool needs the fix -- backing up current state first."
BACKUP_DIR="/tmp/dante-nico-vpc-vni-backup-$(date +%Y%m%d-%H%M%S)"
mkdir -p "$BACKUP_DIR"
microk8s kubectl -n nico-system get configmap nico-api-site-config-files -o yaml \
  > "$BACKUP_DIR/nico-api-site-config-files.yaml"

DB_USER=$(microk8s kubectl -n nico-system get secret nico-system.nico.nico-pg-cluster.credentials -o jsonpath='{.data.username}' | base64 -d)
DB_PASS=$(microk8s kubectl -n nico-system get secret nico-system.nico.nico-pg-cluster.credentials -o jsonpath='{.data.password}' | base64 -d)

# Helper pods attach stdin (-i), and this whole script arrives on stdin via
# "bash -s" -- redirect each one from /dev/null or it eats the rest of the
# script.
psql_run() {
  local name=$1; shift
  microk8s kubectl -n nico-system run "$name" --rm -i --restart=Never --quiet \
    --image=postgres:16-alpine --env="PGPASSWORD=$DB_PASS" --command -- \
    psql -h nico-pg-cluster.postgres.svc.cluster.local -U "$DB_USER" -d nico_system_nico -At "$@" \
    < /dev/null
}

psql_run nico-vpc-vni-backup \
  -c "COPY (SELECT * FROM resource_pool WHERE name='vpc-vni') TO STDOUT WITH CSV HEADER" \
  > "$BACKUP_DIR/resource_pool_vpc-vni.csv"
psql_run nico-vpc-vni-backup2 \
  -c "COPY (SELECT * FROM resource_pool_def WHERE name='vpc-vni') TO STDOUT WITH CSV HEADER" \
  > "$BACKUP_DIR/resource_pool_def_vpc-vni.csv"
echo "backed up to $BACKUP_DIR"

python3 -c "$PY" apply "$WORK/cm.json" "$CANONICAL_RANGES" > "$WORK/cm-fixed.json"
microk8s kubectl apply -f "$WORK/cm-fixed.json"

echo "clearing stale vpc-vni pool rows/snapshot so NICo re-seeds from the fixed config"
psql_run nico-vpc-vni-reseed -c "
DELETE FROM resource_pool WHERE name='vpc-vni' AND state='{\"state\": \"free\"}'::jsonb;
DELETE FROM resource_pool_def WHERE name='vpc-vni';
"

echo "restarting nico-api to trigger reconcile_pool_defs"
microk8s kubectl -n nico-system rollout restart deploy/nico-api
# nico-api uses a Recreate strategy and can take a few minutes to come back;
# the rollout wait is advisory -- the database postcondition below is what
# actually decides whether the re-seed happened.
microk8s kubectl -n nico-system rollout status deploy/nico-api --timeout=300s \
  || echo "WARNING: nico-api rollout still in progress after 300s, checking the pool anyway" >&2

echo "verifying postconditions"
if ! probe; then
  echo "POSTCONDITION FAILED: live ConfigMap still does not declare the canonical vpc-vni ranges" >&2
  exit 1
fi
ROWS_QUERY="SELECT auto_assign, min(value::int), max(value::int), count(*) FROM resource_pool WHERE name='vpc-vni' GROUP BY auto_assign ORDER BY 1"
ACTUAL=""
for attempt in $(seq 1 24); do
  ACTUAL=$(psql_run "nico-vpc-vni-verify-$attempt" -c "$ROWS_QUERY" | tr -d '\r' | sed '/^$/d') || true
  if [ "$ACTUAL" = "$EXPECTED_ROWS" ]; then
    break
  fi
  sleep 5
done
if [ "$ACTUAL" != "$EXPECTED_ROWS" ]; then
  echo "POSTCONDITION FAILED: resource_pool vpc-vni rows (auto_assign|min|max|count) are:" >&2
  echo "$ACTUAL" >&2
  echo "expected:" >&2
  echo "$EXPECTED_ROWS" >&2
  exit 1
fi
echo "resource_pool vpc-vni rows re-seeded as expected:"
echo "$ACTUAL"
rm -rf "$WORK"
echo "vpc-vni pool fix complete."
`
