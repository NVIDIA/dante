<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# DSX demo configuration

This directory runs independently of DANTE. The demo computer needs **Bash and
Python 3.10 or newer**, network access to NICo REST and its token endpoint, and an
existing service-account client ID and secret. No Go, Node, npm, Docker, pip
packages, repository checkout, or browser token copy is needed at runtime.
Use macOS or Linux; on Windows, run it inside WSL with Python and Bash installed.

## Start a demo

1. Extract `dsx-demo-installer.zip` and open its `dsx-demo` directory.
2. Edit the included **`demo.env`**. All supported settings, including optional
   defaults, are listed there. `demo.env.example` is a clean copy of the template.
3. Run `bash run.sh`. The launcher always loads `demo.env` beside itself.

Open the printed URL, normally <http://127.0.0.1:8080/nico-ui/>. The application
also works at `/`. Stop with Ctrl+C. Run from any directory using the full path
to `run.sh`; it still finds the configuration beside the script.

To use an existing configuration outside the extracted bundle:

```bash
bash run.sh /absolute/path/to/demo.env
```

Both launchers load the same file; use the same optional file argument with
`install-codex-plugin.sh`. Relative local paths, including secret and CA files,
resolve relative to that file. The file is sourced as trusted Bash. Ambient
`NICO_*` and `DSX_CODEX_BIN` values are cleared before loading it, so stale shell
exports cannot change deployments or silently supply omitted settings. No shell
exports, YAML files or JavaScript edits are required. The shared launcher does
not replace normal OS settings such as PATH, HOME or SSH agent access.

Keep your configured `demo.env` private. When updating, extract to a fresh
directory and pass the existing config path; do not overwrite your edited file
with the blank template from a new zip. Packaging always uses the clean public
template, never your local configuration or credentials.

To verify configuration and token acquisition without starting the server:

```bash
bash run.sh /absolute/path/to/demo.env --check
```

The launcher runs a small Python server with bundled WebSocket libraries that serves `web/`,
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
| `NICO_CLIENT_SECRET_FILE` | One secret source required | Path to a private UTF-8 file containing only the client secret, absolute or relative to demo.env. Trailing whitespace is trimmed. |
| `NICO_CLIENT_SECRET` | Alternative to the file | Client secret set directly in demo.env. Leave the unused secret source empty. |
| `NICO_UI_PORT` | `8080` | Local browser port. Server always binds to loopback. |
| `NICO_VM_MODE` | `off` | `off` disables VM access buttons; `local` runs the helper on this server; `ssh` runs it on a remote VM host. |
| `NICO_SITE_ID` | Required for `local` / `ssh` | NICo site UUID. Copy the `site=` value from the web UI URL. |
| `NICO_VM_COMMAND` | `vm` | Executable path/name for the VM helper, evaluated on the VM host. Use an absolute path when possible. |
| `NICO_VM_HOST` | Required for `ssh` | `user@host` or SSH alias. Ignored in `local` mode. |
| `NICO_VM_PROXY_JUMP` | Empty | Optional SSH jump host or comma-separated chain. Ignored in `local` mode. |
| `NICO_SSH_ACCESS_JSON` | `{}` | Advanced multi-site map. A nonempty map overrides the simple site/mode/VM fields above. |
| `NICO_TERMINAL_ENABLED` | `true` | Enable browser terminals for configured sites; `false` keeps only command copying. |
| `NICO_TERMINAL_MAX_SESSIONS` | `16` | Maximum simultaneous terminals across all browser tabs (1–64). Increase for larger demos; restart the server after changing. |
| `NICO_CA_FILE` | System trust | Optional PEM CA bundle for HTTPS NICo and identity endpoints. Certificate verification remains enabled. |
| `NICO_REQUEST_TIMEOUT` | `30` | Network timeout in seconds; greater than zero and at most 300. |
| `NICO_PYTHON` | `python3` | Python executable used by the Bash launcher. |

Remote VM host settings in `demo.env`:

```bash
NICO_VM_MODE='ssh'
NICO_SITE_ID='your-site-uuid'
NICO_VM_HOST='operator@demo-host'
NICO_VM_COMMAND='/opt/demo/vm'
NICO_VM_PROXY_JUMP='operator@bastion'
```

Leave `NICO_VM_PROXY_JUMP` empty if no bastion is needed. Each VM name is resolved from that
instance's live Expected Machine registration. Changing deployment requires
changing the endpoint, identity and optional per-site connection profile; the
bundle contains no fixed hostnames or VM names.

### Browser terminal (remote or local VM host)

In **Tenant → Instances**, click **Terminal** beside a Ready instance. The Python
server runs the VM helper in a pseudo-terminal and streams it to the browser.
Keyboard input, Ctrl+C, window resizing and reconnect are supported. Closing the
dialog, navigating away or stopping the server disconnects its shell. Copy SSH
remains available for connecting from your own terminal.

When the web server runs **on the VM host**, use:

```bash
NICO_VM_MODE='local'
NICO_SITE_ID='your-site-uuid'
NICO_VM_COMMAND='/opt/demo/vm'
```

This executes `/opt/demo/vm shell <registered-vm-name>` locally, under the user
running `run.sh`. It makes no outer SSH connection. The helper may itself use
SSH to reach the guest. **Copy shell** copies the equivalent local command.
Local mode is explicit; the server does not guess from hostnames or SSH aliases.
Switching to `local` ignores the remote host and jump fields; you do not need to
clear them. Use `NICO_VM_MODE=off` to hide both VM access buttons. Set
`NICO_TERMINAL_ENABLED=false` to keep command copying but hide browser terminals.

On **Tenant → Instances**, **Open all terminals** opens every eligible Ready
instance at the selected site in a grid. Each shell has independent input,
reconnect and close controls. Narrow windows use one column; larger windows use
two. Closing the grid or navigating away disconnects all its shells. If the
server limit is reached, the affected tile explains how to free a slot or change
`NICO_TERMINAL_MAX_SESSIONS` in `demo.env`.

For multiple sites, set `NICO_SSH_ACCESS_JSON` in the same `demo.env`:

```bash
NICO_SSH_ACCESS_JSON='{
  "site-uuid-one": {"mode":"local","vmCommand":"/opt/demo/vm"},
  "site-uuid-two": {"mode":"ssh","host":"operator@vm-host","vmCommand":"vm"}
}'
```

This nonempty map takes precedence over the simple `NICO_SITE_ID` and `NICO_VM_*`
settings. Set it back to `'{}'` to use the simple settings. Profile fields:

| Profile field | Default / required | Purpose |
| --- | --- | --- |
| `mode` | `ssh` | `ssh` for a remote VM host; `local` when this server is running on the VM host. |
| `host` | Required for `ssh` | SSH destination or alias in the server user's SSH config. Omit for `local`. |
| `vmCommand` | `vm` | Executable path/name for a helper implementing `shell <vm-name>`. A path may contain spaces; this is one executable, not a shell command string. |
| `proxyJump` | Optional, `ssh` only | SSH bastion or comma-separated jump chain. |

For remote mode, install OpenSSH on the demo computer. The server uses that
user's SSH config, keys and agent; key passphrase/password prompts appear in the
terminal. Connect to the configured host once in a normal terminal to verify
and trust its host key. Browser sessions require an already trusted key. If
started as a service, its SSH agent environment may differ from your login shell.
For local mode, run the server as the user who can run the VM helper. If vmctl
needs `--state-dir` or special environment settings, make `vmCommand` point to
your existing executable wrapper that supplies those settings. Guest readiness
and helper/SSH errors appear directly in the terminal output.

A fresh NICo read checks the tenant, Ready instance, current machine allocation,
and unique Expected Machine registration before each connection. Hosts and
helper paths come only from the environment profile; VM names come from NICo.
The browser cannot supply a command or connection destination. Terminal access
uses the local demo server's identity and OS permissions. It is for the local
operator, not a multi-user remote shell service. By default, 16 sessions can be open;
they close after 30 minutes without input or eight hours total.

The zip contains xterm.js, its fit addon, wsproto and h11, including their licenses
and pinned source versions. No pip/npm install or network download is needed.
The current bundled wsproto requires Python 3.10+.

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
separate from the VM shell access for instances. When moving the zip to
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
Bash and Python (plus OpenSSH for remote VM hosts). Installing the bundled plugin additionally requires the Codex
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

Run `bash install-codex-plugin.sh` as the user who runs Codex, without sudo. It
loads the same `demo.env` as the web launcher. Set these installer options in that
file. An external config can be passed as `bash install-codex-plugin.sh /path/to/demo.env`.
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
