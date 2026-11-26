# Dante Skills

This is the canonical location for bundled Dante skills.

- `aws/` contains AWS and EKS skills.
- `azure/` contains Azure and AKS skills.
- `csp/` contains provider-agnostic cloud skills.
- `dsx/` contains DSX and NICo workspace skills.
- `nvcf/` contains local NVCF and Qwen lifecycle skills.

Use [use-ngc-bundle](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/use-ngc-bundle/SKILL.md) when a workspace should use
images, charts, and artifacts from a named published NGC bundle. It resolves the
exact bundle manifest before selecting component versions and compatible source
inputs, including requests such as "use artifacts from NGC tag bundle-1.0.3".

Use [manage-qwen-nvcf](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/infrastructure/skills/nvcf/manage-qwen-nvcf/SKILL.md) to run the six NVCF/Qwen lifecycle tasks on an existing MicroK8s host. Its [combined workflow example](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/infrastructure/skills/nvcf/manage-qwen-nvcf/assets/dante-qwen-nvcf.yaml) is bundled with the skill for export.

The [`manage-ec2-test-environment`](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/manage-ec2-test-environment/SKILL.md) skill
manages isolated EC2 hosts and prepares modeled DPF tests. See the
[EC2 environment guide](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/docs/guides/ec2-test-environment.md).

The installable [DSX Codex plugin](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/README.md) lives under
`src/dsx/dsx-codex-plugin`, alongside the NICo UI. Its skills, Python utilities,
and Codex manifest ship together; they are separate from this CLI-exported catalog.

Use `dante skills list` to inspect the catalog, `dante skills path` to locate it, and `dante skills export --dest <dir>` to copy the bundled skills for use outside the repository. Use `dante skills export nemoclaw --workspace <workspace>` to copy the NemoClaw skill collection into `<workspace>/skills`.

Keep these skills aligned with the Dante tasks they reference. The old task-local copies under `src/dante/tasks/deploy_slim_kit_task/skills` are deprecated forwarding notes and should not be updated as independent sources of truth.

## Kit Slim LoadBalancer Notes

The EKS and AKS Kit Slim skills adapt Dante's embedded Kit Slim chart for public `LoadBalancer` validation. Keep these details consistent across prep, deploy, validate, and destroy skills:

- Public service ports must stay aligned with Dante's embedded chart: signaling `TCP/443 -> 49200`, media `UDP/80 -> 47998`, and health `TCP/8080 -> 8080`.
- Scratch workspaces can seed `./vendor/kit-slim` from `<dante-repo>/src/dante/tasks/deploy_slim_kit_task/chart` when the source chart is not already vendored.
- The `ngc-secret` Docker username must be the literal `$oauthtoken`. An escaped username such as `\$oauthtoken` creates an invalid secret and can cause `401 Unauthorized` image pulls.
- Baseline DANTE stream validation should set `compare_to_golden: false`; otherwise a successful stream can fail because `golden.png` is absent.
- Local Dante binary validation requires embedded streamer assets under `src/dante/pkg/streamer/build/`. Build `src/web-client/web` and copy `dist/*` there before `go build` if the assets are missing.
- No-TLS signaling exposed on public port `443` may make the Omniverse web client attempt WSS. The validation skills document a local TCP proxy workaround that points DANTE signaling at `127.0.0.1:<proxy-port>` while leaving media pointed at the LoadBalancer.
- For `generic-k8s` validation, `performance-test` may be skipped; `validate-kas` success is the primary stream pass criterion.
- AKS clusters may have NVIDIA-labeled nodes without `nvidia.com/gpu` allocatable or an `nvidia` `RuntimeClass`. The AKS deploy skill documents a smoke-test-only fallback that omits GPU requests and runtime class in the prepared scratch chart.
