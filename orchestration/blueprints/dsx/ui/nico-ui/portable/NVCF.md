<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Codex through NVCF

The installer can open a separate Codex desktop using an existing NVCF deployment
and its registered model, including Qwen. Normal Codex and direct-model instances
remain available. Qwen uses **stock Codex → local history helper → NVCF → Qwen**.
Other model IDs use the direct NVCF path by default. The optional helper corrects
a picker history boundary; it preserves tool definitions and response bytes.
No model-server configuration change is required. See [QWEN.md](QWEN.md).

## Configure and install

Copy `demo.env.example` to a private `nvcf.env`. Set these fields:

```bash
DSX_CODEX_BACKEND='nvcf'
DSX_CODEX_NVCF_SSH_HOST='operator@model-station'
DSX_CODEX_NVCF_REMOTE_STATE='/absolute/path/to/existing/nvcf-deployment'
DSX_CODEX_NVCF_MODEL='your-registered-model-id'
```

Keep any existing direct-Qwen configuration in its own env file. The NVCF mode
uses `DSX_CODEX_NVCF_HOME/codex` as its isolated `CODEX_HOME`; it does not replace
the `CODEX_HOME` chosen for the existing backend. To prepare the DSX question
picker with saved service access, also set `DSX_CODEX_CONNECTION` and, if needed,
`DSX_CODEX_CONNECTIONS_FILE` as described in the main installer guide. NICo
credentials and NVCF inference credentials are separate.

```bash
bash launch-codex.sh /path/to/nvcf.env
```

Installation and `--prepare-only` save configuration and prepare the picker
without contacting the station. Setup enables network access only in the generated
demo workspace, while retaining workspace filesystem restrictions and approval
settings. Every launch discovers the gateway, checks TLS, authentication and model
discovery, then runs all ten prepared question inspections inside the desktop’s
own Codex sandbox. NICo inventory, LaunchLayer tenant quotas, and VMaaS reads
must all succeed before the desktop opens. Failed checks name the question, service
and original read failure. Every launch also verifies a complete streaming
`/v1/responses` answer; `--check` stops before opening a desktop window. This checks
connectivity, not compatibility with every Codex tool or input type. Use the
desktop to test the NVCF team's native protocol support; backend errors are
returned unchanged and no tools are disabled to accommodate them.
The inference check distinguishes an interrupted or incomplete stream, an
unexpected tool call, and a completed response missing the probe text, without
printing the response body. A passing check does not qualify the sequential
picker flow; see the [desktop re-audit](STATION.md#desktop-re-audit-2026-10-12).

The computer needs Codex desktop, a Codex CLI with plugin support, Python 3.10+,
Bash and OpenSSH. SSH authentication and host-key trust must already work without
an interactive prompt. On the station, the configured kubectl command needs read
access to the gateway Service, and Python 3 must be able to read the credential
file. The deployment must already expose HTTPS `/v1/models` and `/v1/responses`,
allow the chosen API key, and route the selected model to a ready server. This
installer does not deploy, upgrade or patch NVCF or the model server.

SSH login alone does not establish forwarding access. If the presenter key or
SSH server restricts forwarding with `permitopen` or `PermitOpen`, the organizer
must allow the gateway Service's actual ClusterIP and named API port. Discover
them with the configured kubectl command, namespace and Service; the forwarding
destination is not the presenter's local port `18435`. Recheck that allowlist if
the Service is recreated and its ClusterIP changes. A denied forward can bind a
local port successfully and then reset the TLS connection during `--check`.

Qwen's local compatibility helper is installed and started automatically.
`DSX_CODEX_NVCF_HISTORY_COMPAT=0` keeps the direct connection for diagnostics.

## Connection settings

| Variable | Default / required | Purpose |
| --- | --- | --- |
| `DSX_CODEX_BACKEND` | `existing` | Choose `nvcf` to enable this separate model profile. |
| `DSX_CODEX_NVCF_HOME` | `~/.local/share/dsx-codex-plugin/desktop/nvcf-demo` | Independent profile root. Use separate roots and ports for simultaneous NVCF profiles. |
| `DSX_CODEX_NVCF_SSH_HOST` | Required | Existing SSH alias or `user@host` for the model station. SSH configuration can supply ports and jump hosts. |
| `DSX_CODEX_NVCF_REMOTE_STATE` | Required absolute path | Remote directory containing the deployment's `ca.crt` and `credentials.json`, whose `api_key` field supplies authentication. |
| `DSX_CODEX_NVCF_MODEL` | Required | Exact model ID advertised by NVCF. |
| `DSX_CODEX_NVCF_DISPLAY_NAME` | `<model ID> via NVCF` | Model-picker label. |
| `DSX_CODEX_NVCF_LOCAL_PORT` | `18435` | Local forwarding port, bound only to `127.0.0.1`; range 1024–65535. |
| `DSX_CODEX_NVCF_HISTORY_COMPAT` | `auto` | Enable the local history correction for model IDs containing `qwen`; `1` forces it on, `0` uses the direct path. |
| `DSX_CODEX_NVCF_COMPAT_PORT` | `18436` | Loopback helper port, distinct from the SSH forwarding port; use a separate port for each simultaneous profile. |
| `DSX_CODEX_NVCF_CONTEXT_WINDOW` | `65536` | Codex's context budget; must match the model server's supported capacity, minimum 4096. |
| `DSX_CODEX_NVCF_NAMESPACE` | `dante-nvcf-stack` | Kubernetes namespace containing the gateway. |
| `DSX_CODEX_NVCF_SERVICE` | `llm-api-gateway` | Gateway Service with a ClusterIP. |
| `DSX_CODEX_NVCF_SERVICE_PORT` | `http` | Named API port on that Service. The DANTE chart calls it `http` even when it serves HTTPS; TLS verification is always required. |
| `DSX_CODEX_NVCF_KUBECTL` | `microk8s kubectl` | Remote kubectl executable and arguments, parsed as an argument list without shell expansion. |

## What SSH, TLS and authentication do

- **SSH transport:** each launch reads the gateway's current ClusterIP and Service
  port, then creates or reuses this profile's own SSH control connection. It
  forwards `127.0.0.1:<local port>` directly to the gateway. A changed gateway
  address causes this profile's old tunnel to be replaced. Existing tunnels for
  other profiles are untouched; a local port conflict stops the launch.
- **TLS:** the helper copies the public deployment CA over SSH. Codex receives
  `CODEX_CA_CERTIFICATE` for this process only and connects to
  `https://127.0.0.1:<local port>/v1`. Certificate and hostname verification remain
  enabled. With history compatibility active, Codex connects over local loopback
  HTTP to the helper, which verifies TLS on the gateway connection. The gateway
  certificate must cover `127.0.0.1` for this transport.
- **Authentication:** Codex's native provider-auth command reads the existing
  `api_key` from the station over SSH at runtime. The API key is not written to the
  profile, logs, repository or ZIP. Saved configuration contains only source
  references; normal requests carry the bearer token over the verified TLS link.

The installer keeps a durable copy of the credential helper inside the isolated
profile, so the auth command does not depend on a plugin cache version or on the
original extracted directory. Keep the extracted bundle for its launch scripts.
Rerun installation from a newer ZIP to update the helper and plugin. Reusing the
same env file preserves the isolated profile and task history.
Configuration updates preserve TOML comments, formatting and unrelated settings.
Invalid TOML or a provider field that should be a table is rejected before the
configuration, helper or model catalog is changed. The TOML editor is bundled;
no pip installation is needed on the destination.

Close the NVCF window, then stop its local helper and tunnels with:

```bash
bash launch-codex.sh /path/to/nvcf.env --stop-tunnel
```

A native NVCF protocol error remains a gateway issue. A sandbox, credential or
NICo failure stops launch with a service-access error instead of opening a demo
that cannot read live data. Existing conversations can retain old permission
choices: use **Custom** permissions (the generated workspace configuration) in
the demo window, rather than overriding it with another preset. No full-filesystem
access setting is required.
