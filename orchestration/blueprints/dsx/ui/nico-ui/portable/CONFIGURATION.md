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

To verify configuration, listen-port availability, token acquisition, NICo REST
site-list access, and enabled Kubernetes collections without serving requests:

```bash
bash run.sh /absolute/path/to/demo.env --check
```

The launcher runs a small Python server with bundled WebSocket libraries that serves `web/`,
generates public `config.js` in memory, and proxies NICo REST on the same origin.
It exchanges client credentials for a short-lived token and renews it before
expiry. Tokens and the client secret stay in server memory. A rejected GET may
be retried once with a fresh token; create, update and delete requests are never
automatically replayed. API errors and pagination headers reach the UI unchanged.

This demo server defaults to `127.0.0.1`. For shared access, set
`NICO_UI_BIND_ADDRESS=0.0.0.0` and `NICO_UI_PUBLIC_ORIGIN=http://your-demo-host:8080`
in `demo.env`, using the actual IP/name and matching `NICO_UI_PORT`. Restart and
share the printed URL. The server accepts only the configured public Host or
localhost and rejects cross-origin requests. It exposes only the configured organization's NICo API. Everyone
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
| `NICO_UI_PORT` | `8080` | Browser port. |
| `NICO_UI_BIND_ADDRESS` | `127.0.0.1` | IPv4 listen address; `0.0.0.0` allows other computers to connect. |
| `NICO_UI_PUBLIC_ORIGIN` | Empty | Required for non-loopback binding: `http://hostname:port` with the same port as NICO_UI_PORT and no path. Use the address visitors open. |
| `NICO_VM_MODE` | `off` | `off` disables VM access buttons; `local` runs the helper on this server; `ssh` runs it on a remote VM host. |
| `NICO_SITE_ID` | Required for `local` / `ssh` | NICo site UUID. Copy the `site=` value from the web UI URL. |
| `NICO_VM_COMMAND` | `vm` | Executable path/name for the VM helper, evaluated on the VM host. Use an absolute path when possible. |
| `NICO_VM_HOST` | Required for `ssh` | `user@host` or SSH alias. Ignored in `local` mode. |
| `NICO_VM_PROXY_JUMP` | Empty | Optional SSH jump host or comma-separated chain. Ignored in `local` mode. |
| `NICO_SSH_ACCESS_JSON` | `{}` | Advanced multi-site map. A nonempty map overrides the simple site/mode/VM fields above. |
| `NICO_TERMINAL_ENABLED` | `true` | Enable browser terminals for configured sites; `false` keeps only command copying. |
| `NICO_TERMINAL_MAX_SESSIONS` | `16` | Maximum simultaneous terminals across all browser tabs (1–64). Increase for larger demos; restart the server after changing. |
| `NICO_CA_FILE` | System trust | Optional PEM CA bundle for HTTPS NICo and identity endpoints. Certificate verification remains enabled. |
| `NICO_REQUEST_TIMEOUT` | `30` | Network and Kubernetes command timeout in seconds; greater than zero and at most 300. |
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
uses the demo server's identity and OS permissions. When network access is enabled,
all visitors share that identity and access; there are no individual logins. By default, 16 sessions can be open;
they close after 30 minutes without input or eight hours total.

The zip contains xterm.js, its fit addon, wsproto and h11, including their licenses
and pinned source versions. No pip/npm install or network download is needed.
The current bundled wsproto requires Python 3.10+.

NICo inventory, resource creation/deletion, guided onboarding and Copy SSH use the
same client as the DANTE UI. Optional Kubernetes status uses this Python server's
read-only proxy, configured below, with no DANTE dependency.
The server does not run NICo, start VMs, or create an SSH tunnel. Root-level
configuration and secret files cannot be fetched as static assets; only files
inside `web/` are served. Use HTTPS for remote identity/API endpoints, or HTTP
through a local SSH tunnel. Connections are direct; HTTP proxy environment
variables are not used.

## Kubernetes workload status

Configure these settings in **demo.env**, then restart `bash run.sh` and reload
the browser. No JavaScript edits, DANTE process, pip package or separate web
proxy is needed. `kubectl` must already be installed where the command runs,
and its kubeconfig identity must have cluster-wide **list** access to
Deployments, StatefulSets, DaemonSets, Jobs and Pods. Existing RBAC permissions
are used; the server does not grant access or modify Kubernetes resources.

| Variable | Default / required | Purpose |
| --- | --- | --- |
| `NICO_K8S_MODE` | `off` | `off` disables collection; `local` runs the command on the demo computer; `ssh` runs it on the configured host. Independent of VM terminal mode. |
| `NICO_K8S_COMMAND` | `kubectl` | Executable and optional arguments, split using shell quoting. Supports a VM helper prefix or `microk8s kubectl`. No shell expansion, pipes or redirects. |
| `NICO_K8S_KUBECONFIG` | Required when enabled | Explicit kubeconfig path **where kubectl executes**; inside the VM if using a helper. Use an absolute path for remote commands. Ambient KUBECONFIG is ignored. |
| `NICO_K8S_CONTEXT` | Empty | Context within that kubeconfig; empty uses its current context. |
| `NICO_K8S_HOST` | Required for `ssh` | SSH alias or `user@host`. Ignored in local mode. |
| `NICO_K8S_PROXY_JUMP` | Empty | Optional SSH jump host or comma-separated chain. Ignored in local mode. |
| `NICO_K8S_CACHE_SECONDS` | `10` | Successful results are cached separately per collection for this many seconds; 0 disables caching, maximum 300. Refresh may reuse a result within this interval. |
| `NICO_REQUEST_TIMEOUT` | `30` | Total deadline for each Kubernetes command, including SSH and any VM hop, as well as the existing API timeout. |

For a directly accessible cluster on the demo computer:

```bash
NICO_K8S_MODE='local'
NICO_K8S_COMMAND='kubectl'
NICO_K8S_KUBECONFIG="$HOME/.kube/config"
NICO_K8S_CONTEXT='your-context'
```

For a cluster **inside a VM** on a remote host:

```bash
NICO_K8S_MODE='ssh'
NICO_K8S_HOST='operator@vm-host'
NICO_K8S_COMMAND='/opt/demo/vm shell your-control-plane-vm -- /usr/local/bin/kubectl'
NICO_K8S_KUBECONFIG='/home/vm/.kube/config'
NICO_K8S_CONTEXT='your-context'
NICO_K8S_PROXY_JUMP=''
```

When running **on that VM host**, change only `NICO_K8S_MODE` to `local` to skip
outer SSH. For Kubernetes installed directly on a remote host, use mode `ssh`
with `NICO_K8S_COMMAND='kubectl'` and the kubeconfig path on that host. Set
`NICO_K8S_PROXY_JUMP` if a bastion is required. SSH uses existing keys/config and
strict host-key checking, without password prompts. Test and trust the host
from a normal terminal before running the server. The command must emit only
kubectl JSON on stdout. Quote paths containing spaces within the command value.
Additional kubectl options such as `--server=https://127.0.0.1:16443` can be
included in `NICO_K8S_COMMAND` when needed; TLS verification remains enabled.

Run `bash run.sh --check` before starting the web server to check its listen port,
NICo authentication and REST site-list access, and all five Kubernetes
collections. Errors identify the failed collection without returning raw command
output or credentials. To diagnose command failures, run the configured command
in your terminal with `--kubeconfig=<path>`, optional `--context=<context>`, and
`get deployments.apps --all-namespaces --output=json`; check cluster reachability,
certificate trust and list permissions. One unavailable collection does not hide
the others; the UI reports partial coverage. Healthy empty collections show zero.

One demo server displays one configured cluster across the Kubernetes page;
select the cluster corresponding to the NICo deployment being demonstrated.
NICo site selection does not switch kubeconfigs. Only workload metadata,
readiness and restart counts are returned to the browser. Pod environment,
annotations, volume configuration and credentials are omitted. Secrets, exec,
logs, arbitrary API paths, query parameters and mutations are not proxied.
Kubectl handles collection pagination; a truncated response is rejected.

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
`--check` validates port availability, authentication, NICo REST site-list access,
and enabled Kubernetes collections. Stop an already running web server first.
It does not establish NICo resource readiness. An empty or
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
manifest in the development checkout. Open the prepared demo workspace after installation
or updates; if the desktop app still shows the old plugin, restart the app.
Web app configuration is separate from the plugin's saved NICo connections;
use `$nico-connect` in Codex to configure the deployment.

To uninstall, run `codex plugin remove dsx-codex-plugin@dsx-demo`, then
`codex plugin marketplace remove dsx-demo`. The installer-owned source directory
can then be removed. Saved NICo connections remain in your user configuration.

## Prepared Codex demo

After installing, run `bash launch-codex.sh` and invoke `$dsx-demo` in the opened
workspace. Launch prepares the complete picker and reads saved connection choices
locally; opening it in conversation only emits the prepared display reference.
Relaunch to refresh choices or after updating the plugin. Use `--prepare-only` to
refresh without opening the desktop.

All options belong in `demo.env`:

| Setting | Default | Purpose |
| --- | --- | --- |
| `DSX_CODEX_CONNECTION` | Empty | Copy this existing saved connection into the demo profile and select it. For example, `station`. |
| `DSX_CODEX_CONNECTIONS_FILE` | Plugin registry | Source registry for the named connection; existing credential sources must remain available. |
| `DSX_CODEX_WORKSPACE` | `CODEX_HOME/dsx-demo/workspace` | Location for the prepared page and managed instructions in `AGENTS.md`; unrelated instructions are preserved. |
| `DSX_CODEX_APP` | Auto-detected | Desktop executable or macOS `.app` directory. |

The launcher uses the model configured in `CODEX_HOME` and isolated desktop data
under `CODEX_HOME/dsx-demo/app-data`. Set `CODEX_HOME` to an existing Qwen profile
to use it. `DSX_CODEX_BIN` selects the CLI; `DSX_CODEX_APP` selects the desktop.
Neither setting starts a model server or creates an SSH tunnel.
If no connections are saved, use `$nico-connect` once and relaunch. API credentials
in the web app's configuration are not automatically copied into a Codex profile.

The generated demo workspace has a trusted `.codex/config.toml` with
`workspace-write` filesystem isolation and network access for SSH credential
renewal and REST reads. These permissions apply only to that workspace. Every
launch runs every prepared question inspection through the desktop’s bundled
app-server sandbox and stops if authentication or required collections fail,
including LaunchLayer quotas and VMaaS. Failures identify the affected question
and service without replacing transport errors with response-shape errors.
`--check` performs the same checks without opening a window; for NVCF it also
checks a native streaming model response. `--prepare-only` remains offline.
