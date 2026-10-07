<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# DSX demo configuration

This directory runs independently of DANTE. The demo computer needs **Bash and
Python 3.9 or newer**, network access to NICo REST and its token endpoint, and an
existing service-account client ID and secret. No Go, Node, npm, Docker, pip
packages, repository checkout, or browser token copy is needed at runtime.
Use macOS or Linux; on Windows, run it inside WSL with Python and Bash installed.

## Start a demo

1. Extract `dsx-demo-installer.zip` and open its `dsx-demo` directory.
2. Copy `demo.env.example` to a private location, edit the endpoint and identity
   settings, and point `NICO_CLIENT_SECRET_FILE` at a file containing the existing
   service-account secret. Keep both files outside the extracted bundle.
3. Run the launcher with that trusted environment file:

```bash
bash run.sh /absolute/path/to/demo.env
```

Open the printed URL, normally <http://127.0.0.1:8080/nico-ui/>. The application
also works at `/`. Stop with Ctrl+C. Run from any directory using the full path
to `run.sh`. Alternatively, export the variables in your shell and run
`bash run.sh` without a file. File values override previously exported values.
The selected environment file is sourced as Bash and must be trusted.

To verify configuration and token acquisition without starting the server:

```bash
bash run.sh /absolute/path/to/demo.env --check
```

The launcher runs a small Python standard-library server that serves `web/`,
generates public `config.js` in memory, and proxies NICo REST on the same origin.
It exchanges client credentials for a short-lived token and renews it before
expiry. Tokens and the client secret stay in server memory. A rejected GET may
be retried once with a fresh token; create, update and delete requests are never
automatically replayed. API errors and pagination headers reach the UI unchanged.

This is a local demo server: it binds only to `127.0.0.1`, rejects other Host and
Origin values, and exposes only the configured organization's NICo API. Everyone
using that local UI acts as the configured service account. The account must
already have the deployment's organization-scoped roles; this server does not
create identities or grant roles. Like DANTE demo auth, provider and tenant admin
views are enabled only when their canonical current-context endpoints succeed.
Bulk onboarding needs both admin permissions. A viewer-only account is not
supported by this server-managed demo identity mode.

## Configuration

| Variable | Default / required | Purpose |
| --- | --- | --- |
| `NICO_REST_URL` | Required | Reachable NICo REST base URL, including any gateway prefix. HTTP or HTTPS; no embedded credentials. A trailing slash is optional. |
| `NICO_ORGANIZATION` | Required | NICo organization used in `/v2/org/<organization>/nico/` requests. |
| `NICO_TOKEN_URL` | Required | Full OAuth token endpoint, commonly `https://identity.example/realms/nico/protocol/openid-connect/token`. |
| `NICO_CLIENT_ID` | Required | Existing service-account client with the client-credentials grant enabled. |
| `NICO_CLIENT_SECRET_FILE` | One secret source required | Absolute path to a private UTF-8 file containing only the client secret. Trailing whitespace is trimmed. |
| `NICO_CLIENT_SECRET` | Alternative to the file | Client secret supplied through the process environment. Do not set both secret sources. |
| `NICO_UI_PORT` | `8080` | Local browser port. Server always binds to loopback. |
| `NICO_SSH_ACCESS_JSON` | `{}` | Optional JSON map of NICo site IDs to `host`, `vmCommand` and `proxyJump` for Copy SSH. No SSH passwords or keys belong here. |
| `NICO_CA_FILE` | System trust | Optional PEM CA bundle for HTTPS NICo and identity endpoints. Certificate verification remains enabled. |
| `NICO_REQUEST_TIMEOUT` | `30` | Network timeout in seconds; greater than zero and at most 300. |
| `NICO_PYTHON` | `python3` | Python executable used by the Bash launcher. |

Copy SSH example:

```bash
NICO_SSH_ACCESS_JSON='{"your-site-id":{"host":"operator@demo-host","vmCommand":"/opt/demo/vm","proxyJump":"operator@bastion"}}'
```

Omit `proxyJump` if no bastion is needed. Each VM name is resolved from that
instance's live Expected Machine registration. Changing deployment requires
changing the endpoint, identity and optional per-site connection profile; the
bundle contains no fixed hostnames or VM names.

NICo inventory, resource creation/deletion, guided onboarding and Copy SSH use the
same client as the DANTE UI. Kubernetes workload status is disabled in this
bundle because it requires a separate authenticated Kubernetes status proxy.
The server does not run NICo, start VMs, or create an SSH tunnel. Root-level
configuration and secret files cannot be fetched as static assets; only files
inside `web/` are served. Use HTTPS for remote identity/API endpoints, or HTTP
through a local SSH tunnel. Connections are direct; HTTP proxy environment
variables are not used.

## Reaching a remote NICo deployment

If the REST and identity endpoints are directly reachable, use their addresses.
If they are exposed only on a remote machine's loopback interface, create an SSH
tunnel in another terminal and keep it running. Replace these example remote
ports with the ports actually exposed by that deployment:

```bash
ssh -N -o ExitOnForwardFailure=yes \
  -L 127.0.0.1:28388:127.0.0.1:18388 \
  -L 127.0.0.1:28082:127.0.0.1:18082 \
  operator@demo-host
```

Use `NICO_REST_URL=http://127.0.0.1:28388/` and
`NICO_TOKEN_URL=http://127.0.0.1:28082/realms/nico/protocol/openid-connect/token`.
SSH configuration and `-J` can provide additional hops. This network tunnel is
separate from the optional Copy SSH command for instances. When moving the zip to
a new demo computer, configure its network access and credential files separately.

## Rebuild the zip after changing the UI

On the development computer, from the repository root:

```bash
./src/dsx/make-dsx-demo-installer
```

This always regenerates `dist/` from the current source before packaging. It
produces `src/dsx/artifacts/dsx-demo-installer.zip` and the matching
`.zip.sha256` checksum. The development computer needs Node and Python; no npm
dependency installation is needed for this build. The demo computer only needs
Bash and Python. Installing the bundled plugin additionally requires the Codex
CLI. Packaging uses a fixed runtime file list, freshly generated static assets,
and the plugin's scripts, skills, documentation and test sources. It excludes
deployment environment files, saved connections and credentials, and gives
identical zip bytes for identical inputs. Keep the checksum with the zip.
Use `--output /path/to/demo.zip` to choose a different output path.
`npm --prefix src/dsx/nico-ui run package:portable` is an alias for the same builder.

If startup fails, check the named missing setting, the endpoint/tunnel, the
service-account credentials, or whether the chosen local port is already in use.
`--check` validates authentication, not NICo resource readiness. An empty or
forbidden resource collection remains an API result, never mock data.

## Codex plugin installation

Run `bash install-codex-plugin.sh` as the user who runs Codex, without sudo.
The script copies the bundled marketplace to
`${CODEX_HOME:-~/.codex}/dsx-demo/marketplace`, registers that local source with
`codex plugin marketplace add`, and installs `dsx-codex-plugin@dsx-demo` with
`codex plugin add`. It verifies the installed version is enabled. This uses
Codex's [local marketplace support](https://developers.openai.com/plugins/build/plugins).
Codex manages its cache and configuration; the installer preserves unrelated
plugins, personal marketplace entries and saved NICo connections.

| Variable | Default | Purpose |
| --- | --- | --- |
| `CODEX_HOME` | `~/.codex` | The Codex profile to install into. Use the same profile as the Codex app. |
| `DSX_CODEX_BIN` | `codex` on PATH | Absolute path to a Codex CLI executable with `plugin add` and `plugin marketplace` support. |
| `NICO_PYTHON` | `python3` | Python executable used by the installer. |

The installer needs no repository, npm dependencies or plugin download. Codex
must already be installed; signing in and running Codex are separate from this
local installation. If `codex` is missing or its plugin commands are unavailable,
install/update the Codex CLI and rerun. If the plugin is already enabled from a
different marketplace, the installer stops and prints how to remove that copy
before switching to the bundled version. It never silently removes another
installation or replaces a conflicting marketplace.

The packaged plugin version includes a hash of its source files. Rebuilding
after plugin edits and rerunning the installer refreshes Codex's cache; identical
plugin contents keep the same version. This does not edit the plugin's source
manifest in the development checkout. Start a new Codex task after installation
or updates; if the desktop app still shows the old plugin, restart the app.
Web app configuration is separate from the plugin's saved NICo connections;
use `$nico-connect` in Codex to configure the deployment.

To uninstall, run `codex plugin remove dsx-codex-plugin@dsx-demo`, then
`codex plugin marketplace remove dsx-demo`. The installer-owned source directory
can then be removed. Saved NICo connections remain in your user configuration.
