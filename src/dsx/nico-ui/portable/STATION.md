<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Conference station deployment

Re-audit date: 2026-10-13. Fresh HQ and generic client installations passed their
live checks on Horde against the existing Station. A subsequent installation on
the ARM64 HQ Station passed local model, sandbox and desktop picker checks.
The installer includes a
local Qwen history correction and a one-command HQ launch; client setup is
described in [QWEN.md](QWEN.md). Validation history and limits are recorded below.

The ZIP packages client setup, the web UI and the DSX plugin. It does not install
Codex, serve Qwen or deploy NVCF. New hardware still needs the deployment and
coexistence rehearsal described below.

## Readiness by path

| Path | Verified | Still needed on a new station |
| --- | --- | --- |
| Portable web UI | Extracted-bundle tests, renewable authentication, REST proxy, terminals, Kubernetes collector, reproducible packaging | Bash, Python 3.10+, deployment URLs and service-account credentials; VM helper/SSH and kubectl when enabled |
| Codex → Qwen | Stock CLI 0.159.3 completed a read-only shell call and returned the marker from the existing direct endpoint in this re-audit | Compatible Codex desktop and CLI, Qwen runtime/model cache, fresh custom profile, DSX connection |
| Codex → NVCF → Qwen | Fresh HQ installation, SSH/TLS, streaming, all ten sandbox reads and ten sequential desktop picker answers passed on Station | Stage the runtime/model and gateway; use the local history helper and repeat the desktop rehearsal |
| Codex running on the existing HQ Station | ARM64 desktop/CLI installation, local NVCF/TLS/streaming, all ten sandbox reads, three model-driven questions and rendered desktop picker | Configure access from the Station itself; verify physical-console login, sequential desktop answers and reboot |
| All services on the new station | Not exercised on the new hardware | Architecture-compatible desktop, port allocation, GPU/memory allocation, simultaneous-use and reboot rehearsal |

The earlier live checks used development and Horde clients against the existing
Station. The subsequent same-machine installation below adds coverage for Codex
running on that ARM64 Station. Confirm the shipped station's architecture and
obtain the matching desktop and CLI before relying on a single-computer
demonstration.

## Web UI setup

Extract the complete zip into a fresh directory. Edit its `demo.env`:

| Setting | Station choice |
| --- | --- |
| `NICO_UI_PORT` | `18080` is the proposed station port; verify it is free. Port `8080` was already occupied on the audited station. |
| `NICO_UI_BIND_ADDRESS` | Keep `127.0.0.1` for the station's browser. |
| `NICO_UI_PUBLIC_ORIGIN` | Keep empty for loopback; for LAN access set the actual origin with port `18080` and use bind address `0.0.0.0`. |
| `NICO_REST_URL`, `NICO_TOKEN_URL` | URLs reachable from this computer. Defaults `28388`/`28082` describe forwarded access; confirm the local deployment's mapping. |
| `NICO_ORGANIZATION`, `NICO_CLIENT_ID` | The demo's existing organization and service account. |
| `NICO_CLIENT_SECRET_FILE` | A separately provisioned local secret file; leave `NICO_CLIENT_SECRET` empty when using it. |
| `NICO_VM_MODE` | `local` only when the server runs on the VM host with its helper; otherwise `ssh` or `off`. |
| `NICO_SITE_ID`, `NICO_VM_COMMAND` | Actual site UUID and installed VM helper path. The zip does not contain the helper. |
| `NICO_K8S_MODE` | `local`, `ssh`, or `off`, independently of VM mode. |
| `NICO_K8S_COMMAND`, `NICO_K8S_KUBECONFIG` | Existing kubectl/helper and kubeconfig on the computer or VM where the command runs. |

From the extracted directory:

```bash
bash run.sh --check
bash run.sh
```

Open `http://127.0.0.1:18080/nico-ui/`. The check temporarily binds the configured
port, obtains a token, reads one NICo site-list page, and checks the five Kubernetes
collections when enabled. Run it before starting the UI; it fails if another copy
already owns the port. It does not exercise a VM terminal, all NICo permissions,
model inference, or Codex. Verify those separately in the actual demo flow.

The server's `/healthz` is a process-health check, not an end-to-end readiness test.
Web credentials and Codex saved connections are separate configuration stores.

## Direct Qwen profile

The bundle contains `codex_desktop.py` inside its complete plugin source. Use it
to create a fresh profile on the destination; copying a development `CODEX_HOME`
also copies absolute paths and potentially personal app state.

First make the Qwen server reachable. The current direct profile uses model
`qwen3.8-27b`, context budget `65536`, and `http://127.0.0.1:18434/v1` on the
development client. Port `18434` is a client endpoint, not a promised listening
port on a new station. On the same computer, use the model server's actual bind
address and port. This example assumes an unauthenticated loopback endpoint has
already been made available on `18434`:

```bash
python3 codex-marketplace/plugins/dsx-codex-plugin/scripts/codex_desktop.py \
  custom qwen-conference \
  --base-url http://127.0.0.1:18434/v1 \
  --model qwen3.8-27b \
  --display-name 'Qwen conference' \
  --context-window 65536 \
  --no-auth --dsx-skill-routing --prepare-only
```

Then set this in `demo.env` and install:

```bash
CODEX_HOME="$HOME/.local/share/dsx-codex-plugin/desktop/qwen-conference/codex"
```

```bash
bash install-codex-plugin.sh
bash launch-codex.sh
```

Use `$nico-connect` to save the destination's DSX connection, then relaunch and
use `$dsx-demo`. When importing an existing registry, set both
`DSX_CODEX_CONNECTION` and `DSX_CODEX_CONNECTIONS_FILE` explicitly; its referenced
credential files/commands must also work on the destination. An existing custom
profile's shell-environment registry binding alone is not read by the portable
picker-preparation process. Explicit selection keeps the picker and tools aligned.

Use distinct Codex homes for direct and NVCF demos. The default `demo.env` selects
`~/.codex`; a separate desktop data directory does not isolate that shared Codex
home's model settings, plugins, or sessions. For an authenticated backend, use the
helper's `--env-key`/`--key-file` options instead of `--no-auth`.

The provider must support streaming Responses requests and tool continuation.
An OpenAI-compatible Chat Completions endpoint by itself is insufficient.
See the [Codex configuration reference](https://learn.chatgpt.com/docs/config-file/config-reference)
and [vLLM Codex integration](https://docs.vllm.ai/en/stable/serving/integrations/codex/).

## Native NVCF setup and remaining findings

Follow [NVCF.md](NVCF.md), using a separate `nvcf.env`. Select
`DSX_CODEX_BACKEND=nvcf`, the destination SSH host, existing deployment state
directory and registered model. The bundle creates its own Codex home, copies a
durable credential helper there, discovers the gateway, manages an isolated SSH
tunnel and verifies the deployment CA. For Qwen, the local history helper
separates host-created picker events from completed answers before forwarding
them. It preserves tool definitions and all model output. The older tool-filtering
adapter and guarded backend remain unused.

```bash
bash launch-codex.sh /path/to/nvcf.env
```

The packaged path still requires SSH even when Codex and the model services are
on the same station. Configure a working SSH destination for that station and
verify the account can read the gateway Service and deployment credential source.
The local installation below used an independently prepared existing-provider
profile; it does not add an automatic local transport to the packaged NVCF launcher.

### Installation on the HQ Station: 2026-10-13

The official ARM64 desktop package `26.1007.21434`, including Codex CLI
`0.162.0-alpha.17.2`, was installed on the existing Ubuntu 24.04.4 Station.
The packaged DSX plugin was installed into a separate Codex profile using
`DSX_CODEX_BACKEND=existing` and an explicitly selected Station connection.

The external-client HQ configuration could not be reused unchanged: it required
SSH access back to the same host and tried to bind service ports already occupied
by the Station's forwards. The local setup instead uses a loopback-only Kubernetes
gateway forward, the bundled Qwen history helper, existing local DSX endpoints,
and credential commands that read or renew credentials from their existing
Station sources. A Station-specific launcher starts the required local services
and runs the packaged installer and sandbox checks. This launcher and its
deployment configuration are local installation artifacts, not files in the ZIP.
The application menu entry is **DSX HQ Station — Qwen via NVCF**.

The first sandbox check failed with `bwrap: setting up uid map: Permission denied`.
Installing the distribution's Bubblewrap/AppArmor prerequisites and loading the
documented `bwrap-userns-restrict` profile resolved it; the system-wide
unprivileged-user-namespace restriction remained enabled. See the
[official sandbox setup](https://learn.chatgpt.com/docs/sandboxing).

| Check | Observed result |
| --- | --- |
| Local NVCF transport | Verified TLS, authenticated model discovery and a streaming Qwen response passed. |
| Desktop backend sandbox | All ten prepared question inspections passed, including NICo, LaunchLayer quotas and VMaaS. |
| Model/tool round trips | Tenant, VM inventory and tenant quota questions passed in three fresh CLI sessions; each returned one complete live inspection with no failed commands. |
| Desktop rendering | The workspace opened with the HQ Station Qwen model and Custom permissions; invoking `$dsx-demo` rendered the question picker with `station` selected. |

The desktop check used a temporary virtual display after first-run setup. The
physical-console login, a sequential desktop question rehearsal and reboot were
not tested. The virtual display and test desktop were closed afterward. Raw
checks, model traces and screenshots were retained as local audit artifacts.

### Fresh client re-audit: 2026-10-13

The HQ ZIP was rebuilt, copied to a fresh directory on the Ubuntu 22.04 x64
Horde client, and run against Station using the client's existing SSH alias.
The official desktop package `26.1007.21434`, including Codex CLI
`0.162.0-alpha.17.2`, was installed as a prerequisite. Both `launch-hq.sh --check`
and the desktop launch passed plugin installation, verified TLS, authenticated
model discovery, streaming inference, and all ten sandboxed question inspections.
All ten model-driven catalog questions then completed through the installed
NVCF/Qwen profile, each with a complete live inspection and no reported turn or
tool errors. These were fresh CLI sessions, not sequential desktop picker turns.
The local suites also passed: 71 portable tests, 319 plugin tests, and 184 UI tests.

The first attempt exposed a real access prerequisite: the existing Horde key
permitted only the web API forwarding destinations. Its Station allowlist was
extended to the discovered NVCF gateway and the documented HQ service/UI ports,
preserving its source-address and other restrictions. Fresh SSH tunnels then
passed. [HQ.md](HQ.md) and [NVCF.md](NVCF.md) now document this requirement.

The generic ZIP was also installed into a separate profile, with independent
model ports and a prepared Station connection, and passed the same live checks.
It reused the established HQ service forwards; this validates the generic client
path against Station, not the actual Berlin deployment. The fresh portable web
runtime passed token acquisition, NICo site access, and all five Kubernetes
collection checks using a separate validation configuration.

The desktop window opened and connected to its bundled backend, but the fresh
Linux account displayed a first-run keyring password dialog. The presenter will
complete it separately; a full desktop picker rehearsal on Horde remains
pending. Ubuntu 22.04 ran these checks successfully but is outside the current
[official Linux desktop support list](https://learn.chatgpt.com/docs/linux/linux-app).
Use a supported distribution on new presentation computers. The actual Berlin
hardware, deployment settings, reboot, and simultaneous-use rehearsal are still
unverified. No model server or gateway configuration was changed in this audit.

### Desktop re-audit: 2026-10-12

The HQ installer now passes its native streaming and all-ten-question sandbox
access checks against the Station. Actual desktop tool execution and picker
delivery succeed; the earlier HTTP 400 failures below were not reproduced.

The initial sequential picker rehearsal exposed a model-history failure: after a
correct answer, Qwen generated `untrusted_input`, a host-delivered history entry
that is not an available tool. Codex rejected it and Qwen sometimes repeated its
answer or looped. Prompt guidance did not resolve this.

An initial server-template workaround separated assistant answers from following
tool calls and passed ten sequential picker questions plus three repeats. That
custom template has been removed from the running server and from this installer.
The original checkpoint template, model/runtime pins, GPU, context, concurrency
and existing NVCF registration remain in use.

The client-only replacement inserts a separate newline-only assistant history
item before each matched host input event. It retains the original event, labels,
tools and arguments. Fifteen prompt-only replays failed nine times; the structural
client correction passed three direct and three NVCF replays of the failing history.
The extracted HQ ZIP then passed a full stock-desktop rehearsal through the local
helper: all ten questions in one task, followed by quota, ingestion and network
repeats. All 13 complete turns had one answer, one complete live inspection and
no generated unsupported calls. The quota repeat also passed after automatic
context compaction. Tenant quotas returned two enabled tenants and grant maxima
1/1/3/1; VM output distinguished zero deployed instances from one configured type.

The Berlin/generic ZIP uses the same helper and automatic launcher installation.
Fresh offline installation and relocation are tested; its live rehearsal remains
pending until the actual Berlin Station and access settings are supplied.

The launcher manages the local helper automatically; coworkers need no server
patch. Follow [QWEN.md](QWEN.md) and rehearse complete desktop turns after changing
the model or runtime. Quota and VM inventory reads also require the existing
Station service tunnel described in [HQ.md](HQ.md).

### Historical P1: gateway rejection observed on 2026-10-09

A fresh profile created by the extracted installer passed its live `--check`.
Running stock Codex CLI 0.159.3 against that exact profile then exited with code 1
before executing the requested shell read. The desktop's bundled Codex 0.153.4
reproduced the same failure:

```text
HTTP 400: failed to unmarshal tool at index 4:
`type`: unknown tool type: namespace
```

Separate native Responses probes reproduced both failures:

| Request | Observed result |
| --- | --- |
| `tools` contains a `namespace` declaration | HTTP 400, `unknown tool type: namespace` |
| `function_call_output.output` contains an `input_text` array | HTTP 400, `input: must be string or array of input items` |

The new [connectivity check](codex_nvcf.py) sends no tools and no tool results;
its PASS is accurate for connectivity but cannot certify a working Codex demo.
The same stock CLI completed a shell read through direct Qwen. Resolve native
gateway support and then repeat a real Codex tool round trip before accepting
the NVCF route. This re-audit does not restore the removed compatibility shim.

### Resolved P2: configuration refresh preserves valid TOML

The audit reproduced corruption from line-based configuration updates with both
of these valid TOML inputs:

```toml
  model = "old-model"
```

```toml
[model_providers.nvcf] # deployment provider
name = "Existing provider"
```

The updater now uses bundled TOML Kit to update parsed settings while preserving
comments and unrelated configuration. Regression tests cover indentation,
commented and quoted headers, dotted keys, inline tables and multiline text.
Invalid syntax or invalid provider-table types leave all existing profile files
unchanged. The portable integration test exercises install and refresh with
Python site-packages disabled; destination machines need no package installation.
After this fix, all 50 portable tests and `just dante-build` passed.

### Re-audit validation

47 portable tests and 22 desktop-launcher tests passed. A newly built zip was
extracted outside the checkout, installed into a disposable Codex home, and used
for the live SSH/TLS/discovery/streaming check and stock CLI test. The audit used
a separate tunnel port (`19435`) and did not change the existing model service or
demo profile. Protocol probe bodies contained only synthetic text and tool data.
The earlier web-client tests and DANTE build passed in the first audit; those
components were not changed by the NVCF cleanup.

That re-audit did not verify desktop picker rendering or same-station operation.
The October 12 desktop checks above cover the existing Station through SSH;
the new station's hardware, Codex installation and simultaneous-use rehearsal
remain separate checks. Installer tests do not establish those outcomes.

For a new native NVCF LLM route, match the deployed gateway's routing contract,
authentication and declared `/v1/responses` support. The documented LLM gateway
uses `<function-id>/<model-name>`; aliases/front doors can expose a different
public model name. Do not infer this from `qwen3.8-27b` in the existing profile.
See [NVCF LLM Gateway](https://docs.nvidia.com/nvcf/dev/overview/llm-gateway).

## Coexistence and conference rehearsal

| Service | Port plan |
| --- | --- |
| Portable web UI | `18080` on loopback; check before starting |
| DANTE Visualizer, if running | Its YAML-configured port, commonly `8888` |
| Direct Qwen client endpoint | Existing developer client uses `18434`; confirm server-side bind |
| Native NVCF client tunnel | Default `18435`; use distinct ports for simultaneous profiles. The local Qwen history helper uses `18436` by default; both ports are configurable. |
| NICo REST / token endpoints | Confirm actual local service or tunnel ports; avoid duplicating existing forwards |

The current Qwen container uses host networking and Docker GPU access to all
devices. At audit time the existing station reported roughly 86.5 GiB used of
95.6 GiB on an RTX PRO 6000 and 202.6 GiB used of 250.7 GiB on a GB300. These are
whole-device observations, not Qwen attribution or a capacity requirement. The
new station's capacity remains unverified. Share one qualified Qwen runtime
between clients where possible and allocate GPUs deliberately before adding a
second server. Exercise concurrent requests to measure queueing and context use.

Before shipping:

1. Install architecture-compatible Codex desktop/CLI and provision credentials.
2. Stage the exact working model weights, runtime images and NVCF artifacts;
   verify they are usable without an unplanned conference download.
3. Start DSX/NICo, Qwen and optional NVCF; then start client tunnels,
   run the web preflight, and open the UI and chosen Codex profile.
4. In the actual desktop, confirm the model, `$dsx-demo` picker, selected station,
   a read-only NICo question, tool continuation, and the UI's VM terminal and
   Kubernetes page when enabled.
5. Keep the web UI and DSX demo active while exercising both model routes; check
   latency and memory headroom. Reboot and repeat using the destination launchers.

The web process runs in the foreground and stops with Ctrl+C; this bundle does
not install boot services. A desktop screenshot, API probe, or CLI test alone is
not a successful full rehearsal. The new station and conference network still
need that rehearsal.
