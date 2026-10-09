# Launch Layer on SP15: reviewer handoff

For an existing modeled-DPU tenant, see the opt-in
[DPU profile corrections](dpu-profile/README.md): scoped guest-network policy,
reserved VF pools and OVN management-device count. Guest CUDN MTU is left to
upstream. These do not replace the software SDN defaults or bootstrap a new
paired DPU deployment.

## September 16 rebuild checkpoint

Current development uses DANTE's shared `dev` branch. The SP15 rebuild sources
NICo from `https://github.com/dsx-ai-factory/infra-controller.git`, the upstream
repository, with the tested `main` commit pinned to
`4088a7dad2bcfe49f575b86743243d6b44ffeb82`. The BMC build applies the compatibility
patches versioned with DANTE; this is an upstream source build with explicit
patches. It does not use a NICo fork.

For a new workspace generated from the latest upstream branch, supply
`--repository https://github.com/dsx-ai-factory/infra-controller.git --revision main`
to the NICo MicroK8s workspace generator and record the resolved commit. Keep
the resolved pin for a test run so a later `main` update does not change its
inputs. Existing directory names containing `fork` do not select a repository;
the configured checkout URL and revision do.

The current VM checkpoint is `qa/testwave-ll-bm-qa.yaml`: all eight
`Test_E2E_BM_Lifecycle` tests, including provisioning, real SSH and deletion.
The profile uses empty security-group lists. It does not cover KubeVirt,
storage, gateways, the permission matrix or the complete NICo QA repository.
The TestWave build and annotation correction are documented under QA below.
The BM profile allows 30 minutes for VPC deletion because NICo's cleanup
validation and host reboot exceeded the earlier 15-minute budget on SP15.
The test still requires the VPC to disappear through the API.

### Inventory cadence for the small QA lab

The upstream site agent discovers inventory every three minutes. REST also uses
that reported interval when deciding whether inventory is old enough to finish
resource deletion. This creates repeated minute-scale waits in API test setup
and cleanup. For the small SP15 lab, configure a 15-second cadence through the
existing site-agent setting:

```yaml
tasks:
  deploy-nico:
    deploy-nico-site-agent:
      values:
        envConfig.TEMPORAL_INVENTORY_SCHEDULE: "@every 15s"
```

Include this setting in the generated DANTE workspace before initial deployment.
The equivalent Helm overlay is `qa/nico-site-agent-fast-values.yaml`. This is a
lab setting; the upstream production default, QA assertions, polling deadlines,
and selected test cases stay unchanged.

Existing Temporal cron executions retain their original schedule across an
agent restart. For an existing installation, `qa/set-inventory-cadence.py`
previews the affected inventory workflows, then reconciles their schedule with
the Helm release when invoked with `--apply`. It stops the site agent, replaces
only `inventory-*` workflows belonging to its cluster namespace, upgrades the
release, and verifies every replacement's actual cron schedule. On failure it
restores the previous Helm revision and cron cadence. Tenant/provisioning
workflows and VMs are not selected.

Run on the Spark with the existing chart checkout:

```bash
python3 qa/set-inventory-cadence.py \
  --kubectl 'microk8s kubectl' --helm 'microk8s helm3' \
  --chart /home/sp15/rebuild-20260916/infra-controller-dante-lab/helm/rest/nico-rest-site-agent
```

Add `--apply` to perform the previewed change. The script uses the Temporal
admin pod's existing mTLS mounts and keeps host verification enabled.

The rebuild uses these task settings to consume locally built source images
and charts. Chart and values paths refer to the Spark filesystem. Values files
are layered after bundled defaults, in the listed order. An explicit chart
reference does not inherit the published chart's version pin.

| Task setting | Default | Purpose |
| --- | --- | --- |
| `apply-event-bus-jetstream-crds.chart` | Published NATS event-bus chart | Select the chart containing the nack CRDs. |
| `deploy-event-bus.releases.<release>` | Bundled release settings | Override a named event-bus release's chart or final values files. |
| `deploy-launch-layer-dh.chart` / `deploy-launch-layer-csc.chart` | Published LL chart | Select the source chart and local image values. |
| `chart.ref` / `chart.version` / `chart.values_files` | Empty | Chart directory, repository/chart or OCI reference; optional version; final values paths. The same fields apply to each event-bus release override. |
| `configure-event-bus-keycloak-realm.frontend_url` | Empty | Set the stable Keycloak base URL used by token issuers. |
| `seed-launch-layer-dh-credentials.local_images` | `false` | Allow empty NGC credentials when local images are configured. |
| `seed-launch-layer-dh-credentials.nico_source_path` | Legacy lab checkout path | Select the actual NICo checkout used to configure its REST chart. |

For example, merge these task settings into the generated workspace, using
paths and values for that deployment:

```yaml
tasks:
  deploy-launch-layer-dh:
    chart:
      ref: /home/sp15/rebuild-20260916/launchlayer/deploy/launch-layer
      values_files:
        - /home/sp15/rebuild-20260916/platform-values/dh-values.json
  seed-launch-layer-dh-credentials:
    local_images: true
    nico_source_path: /home/sp15/rebuild-20260916/infra-controller-dante-lab
```

The September 11 instance IDs, SSH instructions and versions in the historical
handoff below describe that earlier installation. They are not current SP15
inventory after the September 16 rebuild.

## Historical September 11 handoff

This is a working, locally repaired demo, not a verified clean-install recipe.
On September 11, 2026 (UTC), Launch Layer completed a bare-metal request against
Nico in DANTE. Nico's standard installer wrote Rocky Linux 10.2 ARM64 onto a
blank VM disk. Rocky booted, configured both requested SSH keys through
cloud-init, and sent its own successful phone-home request. Launch Layer then
reported `RUNNING` and `SSHReachable=True`. No Machine-a-tron, raw SQL tenant
provisioning, guest key injection, or simulated installation callback was used.

Start with the read-only check below. Do not tear down the existing demo or run
the installation commands just to review it. Kyle's existing tenant VMs remain
in use. This handoff contains no private keys, tokens, or registry credentials.

This directory accompanies the runtime changes on Kyle's private DANTE
`codex/spark-tenant-integration` branch. Use the complete branch rather than
the earlier standalone handoff patch. It includes LL setup, TCP DNS relay,
and simulated DPU EVPN cleanup changes. It does not change LL product code
or the QA test assertions.

## Check the running demo

Use your approved SSH access to `sp15@10.111.74.254`. Copy this directory to the
Spark, then run:

```bash
bash verify.sh
```

The script reads the LL APIs and VM configuration, then SSHes through DPU 3's
tenant VRF. It checks Rocky 10.2, ARM64, `/dev/vda3` as the root filesystem,
Nico's metadata instance ID, and cloud-init's real HTTP 200 phone-home result.
It does not create an instance or change a guest. `TENANT_SSH_KEY` can override
the existing Spark-local management key path; do not copy that key into Git.

For an interactive session, from Spark with this directory as the working directory:

```bash
ssh -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes \
  -o UserKnownHostsFile="$PWD/tenant-known-hosts" \
  -i /home/sp15/ll-source-20260910/secrets/baremetalnode-ssh-key \
  -o 'ProxyCommand=/home/sp15/nico/vm/bin/vm --state-dir /home/sp15/nico/vm/state shell nico-local-dpu-3 -- sudo ip vrf exec vpc_61226 nc %h %p' \
  rocky@7.243.100.1
```

The public host key in `tenant-known-hosts` was checked against the VM serial
console. It is specific to this installation; verify a new console fingerprint
after a reinstall rather than disabling host-key checking.

| Object | ID |
| --- | --- |
| LL request | `01a08eae-5d84-7303-8273-0eefab747931` |
| LL instance | `3672f927-b437-4536-a798-c7275e964f48` |
| Nico instance (metadata returns this) | `72ad5c15-2673-41db-8160-501ce7d91d6e` |
| LL VPC | `01a08e88-bbd4-7b91-b71f-9ef75dc396c0` |
| Tenant / DPU gateway | `7.243.100.1` / `7.243.100.0` |

## Code and exact versions

DANTE base: `cc44e3494d2d6fd11b71a64edeb0d167ba5c23cf` on Kyle's
`codex/spark-tenant-integration` branch, plus the changes accompanying this example. The six setup
fixes discover Keycloak's service IP, tolerate a missing MQTT scope on first
setup, allow local images without an NGC pull secret, explicitly select the
Vault connection, and keep both database password waits from exiting on their
first failed connection under `set -e`.

| Component | Validated version |
| --- | --- |
| LL services | `ncp/vmaas/services` tag `v1.1.0-rc.1`, commit `54078340389e952969b718559ef6e2e8dba12bdf` |
| LL chart | In that same source tree, `deploy/launch-layer`, version `0.2.1` |
| Auth callout | `NVIDIA/dsx-exchange` tag `v2.9.0`, commit `e0ce1b38c831fc107700caef948c35c1debaa262` |
| Nico running image | `10.111.74.254:5000/nico/nico:5dcd69f722834ce2e2624955f85ccfd9ec2361f2` |
| MicroK8s | `1.32.13` on Ubuntu 24.04 ARM64 |
| Vault secrets operator / injector chart | `0.10.0` / `0.25.0` (injector only; existing Vault retained) |
| CNPG operator / cluster chart / PostgreSQL | `0.27.1` / `0.8.1` / `18.1` |
| Envoy Gateway | `1.8.0`, GatewayClass `eg` |

This does not validate the NGC `v1.1.34` distribution. That version has a
different service layout. The source build avoids the unavailable NGC image
credentials, but still needs access to the source repositories and build bases.

## Build the LL images locally

Run on native ARM64 Linux with Docker and MicroK8s. Use clean source checkouts:

```bash
git clone --depth 1 --branch v1.1.0-rc.1 \
  ssh://git@gitlab-master.nvidia.com:12051/ncp/vmaas/services.git services
git clone --depth 1 --branch v2.9.0 https://github.com/NVIDIA/dsx-exchange.git dsx-exchange
bash build-images.sh "$PWD/services" "$PWD/dsx-exchange"
```

The script checks exact commits, uses the upstream Dockerfiles, builds 11 LL
images plus auth-callout, checks ARM64 architecture, and imports them directly
into MicroK8s. `localhost:5000` is an image name here, not a registry push.
It does not deploy or restart services. Shard allocation's image also contains
the nodepool and migration binaries. The existing Spark source directories at
`/home/sp15/ll-source-20260910/` are archive extractions, not Git checkouts;
use fresh clones for the revision-checked build script.

## Reapply the captured LL configuration

These are SP15-specific values, not portable defaults. JSON is accepted by Helm.
`dh-values.json` includes the controller's Multus attachment and route using
the chart's existing `podAnnotations` and `initContainers` fields. No LL chart
source change is needed. Other values capture CSC, both event buses, and the
single-instance PostgreSQL setup. Credentials remain references to existing
Vault/Kubernetes secrets. Service IPs, site ID, organization, and certificates
must be regenerated for a different cluster.

First render without changing the cluster:

```bash
microk8s helm3 dependency build services/deploy/launch-layer --skip-refresh
microk8s helm3 template inventory services/deploy/launch-layer -n launchlayer-dh -f dh-values.json
microk8s helm3 template csc services/deploy/launch-layer -n launchlayer-csc -f csc-values.json
```

Only when intentionally redeploying LL on this existing Spark setup:

```bash
microk8s helm3 upgrade --install inventory services/deploy/launch-layer \
  -n launchlayer-dh -f dh-values.json --wait --timeout 10m
microk8s helm3 upgrade --install csc services/deploy/launch-layer \
  -n launchlayer-csc -f csc-values.json --wait --timeout 10m
microk8s kubectl -n nico-system patch deployment nico-pxe --type=strategic \
  --patch-file pxe-dpu-installer-patch.json
bash apply-network.sh --apply
settings_ip=$(microk8s kubectl -n launchlayer-csc get service settings-internal -o jsonpath='{.spec.clusterIP}')
curl -fsS -X PATCH -H 'Content-Type: application/json' \
  --data-binary @rocky-settings.json "http://$settings_ip:8080/v1/settings"
```

These commands can restart LL/PXE pods and run normal chart database migrations.
They assume the existing namespaces, CRDs, Vault roles, synchronized database
secrets, event buses, Rocky image, and Nico lab are already present. They are
not a substitute for the missing clean-bootstrap validation.

`apply-network.sh` adds the LL controller's service address to the DANTE
router's BGP configuration and a tenant return route to PXE. It preserves the
existing tenant routes. It does not use NAT, a flat tenant network, or changes
inside Rocky. The controller reaches the tenant through the simulated DPU.

## Reproduce the allocation through LL

A new attempt needs another Scout-discovered, initialized, available host and
appropriate quota; the current test host is already allocated. Use DANTE's VM
workflow, which detaches the bootstrap config drive before tenant provisioning.
Do not reuse an allocated machine or submit another request against exhausted
capacity. The API request shape used for the successful allocation is:

```bash
compute_ip=$(microk8s kubectl -n launchlayer-csc get service compute-api -o jsonpath='{.spec.clusterIP}')
jq -n --rawfile key "$HOME/.ssh/id_ed25519.pub" \
  --arg vpc '01a08e88-bbd4-7b91-b71f-9ef75dc396c0' \
  '{instance_type:"spark-arm",num_instances:1,vpc_id:$vpc,
    ssh_public_key:($key|rtrimstr("\n")),fulfillment_strategy:"BEST_EFFORT",
    owner:{org_id:"ncx",user_id:"kfelter",username:"kfelter"},
    security_groups:{primary_network_interface:[],gpu_network_interface:[]},
    host_os_profile:"rocky:10.2"}' |
  curl -fsS -H 'Content-Type: application/json' --data-binary @- "http://$compute_ip:8080/v1/requests"
```

Use the submitting user's approved identity and public key for a new test.
LL creates the Nico instance with a custom iPXE script pointing at Nico's
standard qcow installer; it does not create a Nico OperatingSystem object.
Nico downloads the selected image and cloud-init data, writes the disk, then
boots Rocky. LL waits for Nico and verifies SSH itself.

## Local repairs and remaining limits

1. The first manual VM creation missed DANTE's existing config-drive detach
   step. Cloud-init took bootstrap user-data instead of Nico's SSH keys.
   After detaching it, Nico's supported `instance reboot --custom-pxe` command
   reran the installer. Nothing was injected into the guest. This was not a
   one-shot clean deployment.
2. PXE keeps the normal tenant installer and DANTE's DPU installer separate.
   The live DPU installer is supplied by an additional init container from
   `nico-local-pxe-artifacts@sha256:def6046e6fccece54abe7a13898dfccf0c01c2904782c42a9f09f44ec668a58e`.
   `pxe-dpu-installer-patch.json` preserves its position after the original
   artifact copy. Its build uses only the upstream
   `disk-imaging.service`, avoiding two writers to the DPU disk. The current
   DANTE build script already contains that correction; a rebuilt combined
   artifact still needs clean-deployment validation.
3. The Rocky image is already hosted on Spark. Its SHA256 is
   `457c8375e19496f43a25c4a6169fa11237536c53cef6f85a20ea3c5a751aa0f5`.
   The standard tenant installer SHA256 is
   `18e1f7920b40bb62fccc244a7c90d341eb3bb506702dd6a3a19ec0dc0a5e228e`.
   Installer logs contain GRUB-path and unmount warnings, although Rocky boots.
4. LL's rendered cloud-init data causes a recoverable `tries` warning and uses
   the default ten attempts. Real phone-home succeeded on its first attempt.
   The DPU proxy can print `sudo: unable to resolve host dpu`, and vmctl can
   report an SSH close warning after the outer SSH command succeeds.
5. LL images, Scout, DPU, and tenant OS are ARM64. The simulated BMC helper VMs
   still use x86 emulation. This is not validation of physical DPU hardware,
   all LL features, tenant Internet access, or zero-emulation for every helper.
6. Additional existing lab prerequisites: Calico XDP is disabled; kubelet DNS
   uses the corrected resolver file; Nico's canonical Keycloak issuer uses
   the cluster service name; LL's VNI pool includes 61226-61258. These remain
   lab setup, not a tested empty-Spark bootstrap in this example.

## What to review next

Check the running instance first, then review the DANTE fixes and the lab
values/routes. The automated BM lifecycle subsequently passed on a separate
blank host without manual intervention during that run, including image
installation, SSH, instance deletion, and VPC cleanup. This still does not
prove a clean teardown/rebuild with every latest fix.

Handoff checks passed: `just dante-fmt`, `just dante-build`, focused Go tests
under `tasks/launch-layer` and `tasks/dsx-exchange`, shell syntax checks, both
LL chart renders, the registry-credential flag's two chart branches, and the
new read-only `verify.sh` on SP15. The DPU artifact patch's container order was
checked with Kubernetes client-side dry-run. The new image-build wrapper was
syntax-checked; the 12 image builds were performed during the preceding run,
not repeated for this handoff. No packaged redeployment or clean rebuild was
executed as part of these handoff checks.

## QA coverage and reproduction

The earlier 84 passes came from five selected suites, not either complete QA
repository: Nico site CLI (26), VPC CLI (23), OS CLI (22), LL VPC (5), and LL
bare-metal lifecycle (8). Earlier failed attempts are not included in that
number. Both complete repositories were collected on September 11: 2,017 Nico
tests and 1,669 LL tests. Those counts describe collection, not passing runs.

Exact test sources:

- Nico: `https://gitlab-master.nvidia.com/kfelter/forge-qa-automation`, branch
  `kfelter/sp15-nico-api`, commit
  `5caabc12902f4dce5f1433545769333a1926c216`.
- LL: `https://gitlab-master.nvidia.com/cstockeriv/vmaas-api-test`,
  commit `663c19aaf8103cac1f4216358f0ca204531c6b2a` on
  `task/test-milestone4-with-testwave`.
- TestWave: `https://gitlab-master.nvidia.com/testwave/testwave`,
  commit `bc0c051c6968bd61f210a96dd903fde35d10bb3e`, with the native ARM
  artifact-uploader patch in `qa/testwave-native-arm.patch` and the workflow
  annotation propagation fix in `qa/testwave-workflow-annotations.patch`.
  `qa/build-testwave.sh` applies both to an archive of the pinned upstream
  source before building the images; it leaves the input checkout untouched.

`qa/` contains the original runner Dockerfiles, selected-suite workflows,
complete-suite workflows, TestWave Helm values, QA identity setup, and the
additional Scout service routes. These are captured SP15 settings, not an
automatic empty-cluster installer. Build on ARM64 Linux. For the Nico image,
place the matching native `nicocli` executable at the root of the Nico QA build
context; do not commit that binary. The tested executable reports version
2.0.0 and SHA256 `a7e4ba14a74d36a91bccb544304a6d8df92fb9b21c9ef1d985809bfae7c73173`.
From this directory, with the clean pinned
QA checkouts in `NICO_QA_SOURCE` and `LL_QA_SOURCE`:

```bash
bash qa/build-testwave.sh "$TESTWAVE_SOURCE"
docker build -f qa/Dockerfile.nico-qa -t localhost:5000/nico-qa:5caabc1-sp15-arm "$NICO_QA_SOURCE"
docker build -f qa/Dockerfile.vmaas-qa -t localhost:5000/vmaas-qa:663c19a-arm "$LL_QA_SOURCE"
docker save localhost:5000/nico-qa:5caabc1-sp15-arm localhost:5000/vmaas-qa:663c19a-arm |
  microk8s ctr image import -
```

On the existing lab, `qa/setup-testwave-qa.py` reads
`KEYCLOAK_ADMIN_PASSWORD` from the environment, creates the dedicated QA
client/tenant through APIs, stores credentials in Kubernetes Secrets, and
creates the scoped service account used to exec the deployed NICo admin CLI.
It never prints credentials. Its four scopes support the selected LL demo
tests, not the full role/permission matrix. `qa/testwave-scout-service-routes.sh`
adds the lab DNS routes and restarts the DNS relay. Review these mutations
before using them on another environment.

To launch the full suites against this lab:

```bash
microk8s kubectl apply -f qa/local-only-networkpolicy.json
microk8s kubectl apply -f qa/testwave-full-qa.json
curl -fsS -X POST http://127.0.0.1:18895/taskrun/create -H 'Content-Type: application/json' \
  --data '{"taskName":"nico-full-qa","namespace":"spark-qa"}'
curl -fsS -X POST http://127.0.0.1:18895/taskrun/create -H 'Content-Type: application/json' \
  --data '{"taskName":"launchlayer-full-qa","namespace":"spark-qa"}'
```

The TestWave API must be forwarded to localhost:18895. The LL workflow
definitions declare their Multus attachment. The TestWave source correction
packaged by `qa/build-testwave.sh` propagates that declaration to generated
Tasks and Pods; no separate Task annotation is required. Use the matching
`qa/testwave-spark-values.yaml` image tags when deploying those images. Only one LL BM/full/retained-SSH runner may use the static
address 192.168.49.206 at a time. Keep the existing
`spark-qa-local-only` NetworkPolicy: tests must not reach their default company
environments. JUnit is written to `/artifacts/junit-test-report.xml`, including
failures, errors, and skips. Do not use a pass-only filtered report.

For the focused provisioning and SSH check, apply
`qa/testwave-ll-rocky-ssh.yaml` and trigger `launchlayer-rocky-ssh` through the
same API. It selects the first five lifecycle tests and retains the VM and
VPC for inspection. The full `launchlayer-bm-qa` workflow runs all eight
tests, including deletion. LaunchLayer generates the `ubuntu` SSH account
even for the Rocky image, so both workflows use `LL_BM_SSH_USER=ubuntu`.
Terminate a retained instance through the compute API and wait for it to
disappear before deleting its VPC or starting another single-host run.

The SP15 Nico integration branch uses the local Keycloak client-credentials
flow and renews bearer tokens during long API runs. It discovers the current
tenant and site rather than persisting environment UUIDs, selects the
tenant-derived `launchlayer-allocation` IP block for VPC-prefix tests, and
marks Core-disabled VPC peering as unavailable. Machine-dependent tests still
require the managed-host enrollment flow to complete. Broad LL tests require
additional scopes and services such as block-device that are not deployed.

### Native CLI with no security groups

The CLI source at `fd96e71dc364c1bd349abffb27e3df913098250d` omits both
security-group arrays when no flags are supplied. The compute API rejects that
request with `security_groups is required`. The compatibility patch in
[`patches/cli-required-security-groups.patch`](patches/cli-required-security-groups.patch)
sends explicit empty arrays and includes wire-contract regression cases for
unset, empty, and selected groups. Apply it to that LaunchLayer source revision
before building the native CLI:

```sh
git apply /path/to/dante/docs/examples/dsx/launchlayer-spark/patches/cli-required-security-groups.patch
go test -mod=vendor ./cmd/dsx-os-cli/internal/service/...
go build -mod=vendor -o ./dsx-os-cli ./cmd/dsx-os-cli
```

Use the CLI's own config for service endpoints and authentication. For a local
lab with internal APIs, bind Kubernetes port forwards to loopback and configure
those loopback endpoints. Keep deployment authentication requirements in place
for remote endpoints. The patch changes provisioning requests only; it does not
change update semantics for omitted fields or invent security-group IDs.
