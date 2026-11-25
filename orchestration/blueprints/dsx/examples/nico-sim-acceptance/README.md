# NICo simulator acceptance suite

This directory owns Dante's selection, build integration and result contract for existing NICo QA tests. Test implementations remain in the canonical `forgeqa/forge-qa-automation` repository. It contains a reviewed patch bundle against an immutable QA revision, not a copy or fork of the QA repository. Launch Layer tests are outside this suite.

Status: the final original 193-case run completed with **165 passes, 3 failures, 2 errors and 23 skips**, actual pytest exit 1, and exact JUnit membership. The default follow-up selection is `manifests/retained-165.txt`: only the 165 unique final passes. The reduced selection has not been rerun as a separate suite. Both prior API exclusions were restored for the final run; the VPC/security-group case passed and is retained. See `provenance/original-193-result.json` and `manifests/exclusions.json` for evidence and lost coverage.

The 900-second harness limit introduced for that run interrupted the health-deletion test's cleanup. The 23 later host cases skipped because no suitable allowlisted host was Ready. These are harness/environment outcomes, not 23 demonstrated product defects. The 51-minute duration includes those skips.

The default package build reproduces the historical QA r14 source configuration. An optional r15 candidate is included and built as an immutable three-file overlay, with exact offline collection verified. Its live verification against unpatched NICo remains pending. This package does not apply or require the NICo production VPC-prefix inventory patch.

## Files and provenance

- `sources.lock.json` pins the canonical QA develop revision and upstream NICo main revision used to build `nicocli`. It records the historical r14 image digest, binary metadata and source hashes.
- `manifests/original-193.txt` preserves the initial selection. `approved-191.txt` preserves the two original exclusions. `independent-154.txt` and `host-dependent-37.txt` are a scheduling partition whose exact union is 191.
- `manifests/retained-165.txt` is the default build/runner allowlist. An explicit `--scope original-193` selects all original cases for a new run, including previously nonpassing cases. The approved 191-case and 154/37 partition manifests remain historical evidence.
- `manifests/exclusions.json` records exclusions and lost coverage. Future removals require their actual result and reason. Removing a failing test never changes its historical result into a pass.
- `patches/qa-r14.patch.in` contains the full QA integration and fixture changes against the pinned commit. Only the site name, verified OS ID and VNI pool values are rendered for an installation.
- `TEST-CHANGES.md` and `provenance/assertion-changes.json` distinguish setup changes from actual assertion changes.
- `SOFTWARE-CHANGES.md` separates Dante/simulator candidates, deployed recovery behavior, manual interventions and the pending latest-base BMC/IEL work.
- `provenance/package-checks.json` records patch applicability, source comparison and exact manifest checks. These checks are not execution of the selected tests.
- `provenance/independent-154-result.json` records the verified partition result, exact node IDs, source/image identity and JUnit hash without raw logs, runtime resource IDs or credentials. That run used r14 with the production NICo prefix guard still deployed. It does not validate r15 against unpatched NICo.

The portable builder pins `nicocli` to revision `f8d2ea8b6b0693fe43f4656826de5e58ebd47268`, matching the rack-group contract used by the retained Flow mirror test. It builds from a clean checkout and records its binary hash and Go metadata. The earlier CLI revision, dirty-tree marker and observed hash remain under `historical_nico_cli` in the source lock; they do not describe the new build.

The fetched latest repositories and the deployed recovery snapshot are separate facts. These pins describe the executed recovery snapshot, not an assertion that it is today's newest remote head.

## Build on Linux ARM64

Use a worker with Docker, Git and Go 1.26.4. Fill a private copy of `build-config.example.json`. The base image must be a digest-pinned NICo image containing `/opt/carbide/nico-admin-cli`; the workflow service image is configured by the deployment separately. Confirm the configured explicit and automatic-only VNI ranges against the site's real pools.

```sh
python3 scripts/prepare-build.py --config /secure/qa-build.json --directory /scratch/nico-qa-build
python3 scripts/build-image.py --directory /scratch/nico-qa-build
```

Preparation clones both canonical sources at their immutable commits, renders and checks the QA patch, builds `nicocli`, and records provenance. Image building uses locked QA dependencies and performs exact offline collection with networking disabled. It does not execute acceptance tests or push an image. Publish the resulting image to the deployment's registry through the normal build workflow, then record its registry digest in the runtime configuration. A different rendered site configuration produces different source/image hashes from historical r14.

The optional `--qa-overlay r15-candidate` preparation argument also applies `patches/qa-r15-prefix-readiness.patch`. This changes only the shared readiness helper, the VPC-prefix class readiness helper and a new separate unit file. It permits continued polling within the existing deadline only when the latest unambiguous status-history entry is the exact recoverable missing-prefix error. A real Ready response is still required; persistent or different errors do not pass. The candidate preserves all 1,187 existing integration test definitions and decorators. Its 32 focused regressions are separate from the 191 gate cases. The candidate image digest and three-file comparison are recorded in `provenance/qa-r15-build-proof.json`; they do not establish live acceptance or justify claiming the production prefix patch is unnecessary yet.

## Site prerequisites and runtime inputs

Use the normal Dante onboarding and supported APIs to create a registered online site, provider/tenant relationship, tenant network allocation and a real ARM64 Rocky iPXE OS. The runtime OS ID must equal the build configuration's per-site OS-map entry. Verify that the tenant can GET that exact OS and that its iPXE and cloud-init contents match the deployment. CI's existing per-site OS selection guard remains enabled.

The host partition requires a dedicated discovered host that is actually Ready in Core and REST, has no instance, and has no instance-type association. Match its host and DPU using real BMC MAC identity and their Core association, then supply only the dedicated host's NICo ID in `NICO_QA_MACHINE_IDS`. BMC DHCP addresses may change. Preserve every unrelated host, allocation and tenant VM. Do not write Core Ready state or invent BMC metadata to satisfy this gate.

Preparation also applies `patches/qa-machine-filter-fixture.patch` to the two instance-type filter tests. Each uses the existing `ready_machine_with_instance_type` fixture to associate the allowlisted Ready host, then remove its own association and temporary type. This provides real data for the filters while leaving a free host for the later association test. The test bodies and retained manifest are unchanged. Historical results predate this fixture correction; a new image and live run are required to verify it.

Preparation applies `patches/qa-rack-group-fixture.patch` to declare the rack group and all five component identities before creating the rack. Core derives its profile from that group. Configure the matching profile in Core; the default topology is `gb200_nvl72r1_c2g4` with NVIDIA members, which derives `GB200_NVL72R1_C2G4_NVIDIA` on the pinned release. `EXPECTED_RACK_GROUP_TOPOLOGY` can select another configured topology. All original mirror assertions and the retained test identities remain intact. Align Core, REST, the site agent and Flow to compatible versions before running this check.

The selected `test_delete_instance_with_machine_health` also requires NICo's existing automatic repair feature. Persist the following in the QA deployment's complete site TOML, under Helm value `nico-api.siteConfig.nicoApiSiteConfig`, and use the normal API rollout before running this case:

```toml
[auto_machine_repair_plugin]
enabled = true
```

Preserve all other site settings; replacing the whole TOML scalar with this block would discard them. This setting applies to the API's site, not just the test's machine allowlist. It adds a repair request when a regular tenant releases an instance with an issue report. The active recovery run started with the flag disabled, so its observed failure of the original `RequestRepair` assertion remains a failure. The final 193-case run enabled this setting; the assertion passed, but that case is excluded because its teardown timed out. Do not remove the assertion to make a disabled-feature deployment pass.

The independent partition can run while the dedicated host is unavailable, provided Core, REST, Flow, site agent and inventory workers remain available. Its tests create and clean their own resources. It still reads site and inventory metadata, so it is not an offline unit suite. The 37-case partition includes lifecycle cases and cases that can select temporary host/type/instance resources, preventing those cases from racing host recovery.

Fill a private copy of `runtime-config.example.json`. It contains endpoint URLs, organization names, the real machine allowlist, the verified QA OS ID, ARM64 iPXE scripts and cloud-init input. Do not commit that populated configuration. `NICO_TEST_NETWORK_MODEL=fnn` selects the existing FNN fixture for the real single-DPU topology without changing the discovered DPU count. Distinct reboot iPXE input must preserve the existing reboot test's ability to observe a changed boot configuration.

Provide existing Kubernetes Secrets separately:

- The credential Secret contains `NICO_CLIENT_ID`/`NICO_CLIENT_SECRET` plus each `NICO_PROVIDER_`, `NICO_TENANT_`, `NICO_VIEWER_` and `NICO_INVITEE_` client ID/secret pair. These must be actual independently authorized identities; setting the role-separation flag does not create roles.
- The mTLS Secret contains `tls.crt`, `tls.key` and `ca.crt`, valid through the planned run. It mounts read-only at `/qa-mtls`.

Neither example includes SP15 credentials, tenant UUIDs, endpoint addresses or private keys. Placeholders must be replaced before rendering. Keep API services and the selected image immutable while a run is executing.

## Run and collect

To build and run the complete original selection, pass `--scope original-193` to both `prepare-build.py` and `render-workflow.py`, and use `manifests/original-193.txt` for rendering and collection. Each new image carries the selected scope, exact count and manifest SHA256; the runner verifies these before authentication. Use the image built for that scope. Selecting the original scope does not change assertions or erase earlier failures.

The renderer follows the existing `../launchlayer-spark/qa/` TestWave integration shape and requires an explicit `taskrun_timeout` in the private runtime configuration. The example sets 2h50m overall and `test_timeout_seconds: 900` per retained case. The per-case value must be a positive integer; the default remains 900. Set an appropriate larger value explicitly for the original lifecycle cases, whose setup and cleanup can each wait 1800 seconds. Choose limits before launch; timeout outcomes remain errors, and Tekton rejects changing the deadline of an active TaskRun. Render the retained selection:

```sh
python3 scripts/render-workflow.py --config /secure/qa-runtime.json \
  --manifest manifests/retained-165.txt --output /scratch/nico-workflow.json
```

Apply the rendered workflow to the explicit target cluster and start it once through the existing TestWave UI/API. Use a unique workflow/run name and retain the returned TaskRun ID. The renderer itself neither applies resources nor launches a run. Do not launch another copy while the first is active. Repeat the host readiness and ownership checks before running retained host-dependent cases. Historical partition artifacts remain separate from a new retained-suite result.

After TaskRun completion, collect the real artifacts with the actual TestWave endpoint and explicit cluster context:

```sh
python3 scripts/collect-results.py --testwave-url https://testwave.example.invalid \
  --cluster CLUSTER --namespace spark-qa --run TASKRUN_ID \
  --manifest manifests/retained-165.txt --output /scratch/RESULT_DIRECTORY \
  --kubectl 'microk8s kubectl'
```

The runner writes actual pytest exit status and exact requested node IDs. The collector requires these artifacts, exact JUnit membership without omissions or duplicates, pytest exit zero and every requested case passing. It also records the TaskRun condition and each declared step's terminated exit status, requires the TaskRun and pod to have succeeded, and requires all declared steps/containers to have complete, unique zero-exit termination evidence. Missing pod/status evidence, failed or unknown conditions and running/waiting steps cannot pass. Artifact collection and pytest results are retained even when execution checks fail. Collect promptly before the pod expires. TestWave's wrapper exit zero alone is insufficient. Skips and errors remain nonpassing. Historical partition results do not establish a fresh retained-suite pass.

The strict collector was checked against the saved completed 154-case run and 17 deliberately damaged copies covering execution failure/unknown state, missing or nonterminated steps, malformed exit data, duplicate JUnit, teardown error and malformed XML. All 18 checks passed without cluster access or another NICo test run. `provenance/collector-checks.json` records these separate checks; `scripts/check-collector.py` can repeat them against a saved passing result directory.

The historical profile used 7200 seconds per case because lifecycle setup/cleanup helpers can each wait 1800 seconds. The runner defaults to 900 seconds; the rendered configuration can explicitly choose a larger positive per-case limit. Restoring excluded lifecycle cases requires revisiting that budget; shortening their timeout does not make them execute successfully.

The completed independent run had no prefix or subnet cleanup timeout. Its existing helpers emitted a redundant Expected Machine deletion-404 warning, two optional explicit-VNI collision-precheck-404 warnings and a missing `networkVirtualization` response-field warning. These warnings and their evidence limits remain in the sanitized result; they were not suppressed or converted into different test outcomes.

## Coverage limits

Passing OS and SSH-key API tests demonstrates API records, not a guest SSH session. None of these 165 retained test bodies opens an actual Rocky SSH session. Fresh Rocky SSH, actual guest OS identity and packet isolation need their own retained runtime proof. FNN instance fixtures do not establish ETV dataplane coverage. The existing DPU ordering test has a warning branch that does not itself prove deployed workload readiness; retain this limitation when interpreting a pass. No proposed stronger ordering assertion has been silently applied.

If cases are excluded after this run, retain their original failures, document the reason and lost coverage, and report the smaller retained count explicitly. Do not describe a reduced suite as 191 passing tests.

The bootstrap cleanup overlay uses one monotonic timeout across prefix DELETE retries and polling. Its guard keeps the original 900-second total cleanup limit and no longer halves the time available for a normal site drain and REST synchronization.
