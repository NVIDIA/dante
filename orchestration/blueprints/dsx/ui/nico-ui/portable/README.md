<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# DSX demo

For the Berlin installation and the hosted HQ alternative, start with
[Install the DSX web UI and Codex demos](SETUP.md).

Extract the zip and open a terminal in `dsx-demo/`. Requires **Bash and Python
3.10+** on Linux or macOS (Windows: WSL). No DANTE, Docker, Node or pip install.

## Run the web app

Edit **`demo.env`** in the extracted directory. It contains every supported
setting, with comments and defaults:

- Set the NICo REST URL, token URL, organization, client ID, and one secret source.
- For instance terminals, set `NICO_SITE_ID` and the VM helper path.
  Set `NICO_VM_MODE=local` when running on the VM host, or `ssh` with
  `NICO_VM_HOST=user@host` when running elsewhere. Leave `off` to skip terminals.
- For the Kubernetes page, set `NICO_K8S_MODE=local` or `ssh`, the kubectl
  command, and kubeconfig path. In SSH mode also set `NICO_K8S_HOST`.
  `demo.env` includes examples for a cluster inside a VM. Leave `off` to skip it.

```bash
bash run.sh --check
bash run.sh
```

Run `--check` before starting the server: it verifies the listen port, token
acquisition, NICo site-list access, and enabled Kubernetes collections. Stop an
already running copy first. For a station sharing the DSX and Qwen services, see
[STATION.md](STATION.md) for the port plan and the current Codex/NVCF deployment gaps.

Open **http://127.0.0.1:8080/nico-ui/** (or your configured port). Stop with Ctrl+C.
For a shell, open **Tenant → Instances → Terminal**. VM names come from NICo.
**Open all terminals** opens a grid for the site's eligible instances. Each shell
has its own reconnect and close buttons; **Close all terminals** disconnects all.
For more than 16 simultaneous shells, raise `NICO_TERMINAL_MAX_SESSIONS` in
`demo.env` and restart the server.
Remote mode uses OpenSSH; connect once from a normal terminal to trust the host
key. The demo computer must already be able to reach the API and token URLs.
The server handles tokens. The zip contains no deployment credentials.
To share the running demo with other computers, set `NICO_UI_BIND_ADDRESS=0.0.0.0`
and `NICO_UI_PUBLIC_ORIGIN=http://your-demo-computer:8080` in `demo.env` (use your
actual IP/name and configured port), then restart. Share the printed URL.
Everyone who can reach it uses the demo identity, including resource actions and
terminals. The default remains localhost only.
Kubernetes status needs `kubectl` where the command runs (on the demo computer,
remote host, or inside its VM). Kubeconfig credentials stay there. No DANTE is
required. `--check` checks all five Kubernetes collections when enabled.

No shell exports or JavaScript edits are needed. `demo.env.example` is a clean
copy of the template. To keep your configuration outside the bundle, pass its
path: `bash run.sh /path/to/demo.env`. Relative local paths resolve beside that
file. On upgrades, extract to a fresh directory and reuse your existing env file.

## Install the Codex plugin

With Codex desktop installed, configure **`demo.env`** once and run:

```bash
bash launch-codex.sh
```

The launcher installs or updates the bundled plugin automatically. It uses a
compatible CLI on PATH or the CLI bundled with the desktop. No separate plugin
installation or local-helper command is needed. For an external configuration,
run `bash launch-codex.sh /path/to/demo.env`. The prepared HQ ZIP uses
`bash launch-hq.sh` instead and supplies its Station settings.

If this computer already has a saved connection, set
`DSX_CODEX_CONNECTION='station'` (or its name) in **demo.env**. The installer copies
that profile into this Codex profile and selects it; existing credential sources
stay in place. On a new computer, use `$nico-connect` in the regular Codex app
to save a connection before launching, or use the prepared HQ ZIP.

In the opened demo workspace, use **`$dsx-demo`**. The launcher prepares the ten
questions and connection selector before the model runs. Displaying the picker
requires no connection lookup or HTML-generation tool call. It has one **Ask this
question** action; onboarding and REST follow-up controls have been removed.
The launch command refreshes saved choices each time and verifies credential
renewal and all ten questions’ live reads in the desktop’s Codex sandbox before opening the
window. Setup enables networking in this demo workspace while retaining
filesystem restrictions; unrelated workspaces keep their permissions. Keep using this workspace
for the demo; other workspaces do not have its prepared page reference.

The default workspace is `CODEX_HOME/dsx-demo/workspace`. Set
`DSX_CODEX_WORKSPACE` to choose another location, or `DSX_CODEX_APP` if the desktop
is not found automatically. The demo gets its own desktop window and app data,
using the model already configured in `CODEX_HOME`. A Qwen profile works the same
way: set `CODEX_HOME` to that profile. No model server is installed or started.

To use **Codex → NVCF → Qwen** with an existing station deployment, select
`DSX_CODEX_BACKEND=nvcf` and follow [NVCF.md](NVCF.md). This creates a separate
profile with SSH forwarding, verified TLS and runtime authentication. Run
`bash launch-codex.sh /path/to/nvcf.env --check` to verify the connection.

Keep the extracted bundle for these launchers. The installed plugin, saved profile,
and prepared workspace remain usable independently. Run the launcher from a
newer zip to update automatically. `bash launch-codex.sh --prepare-only`
refreshes the picker without opening a window.

## Build a fresh zip

On the development computer, from the repository root (Node + Python required):

```bash
./src/dsx/make-dsx-demo-installer
```

Output: `src/dsx/artifacts/dsx-demo-installer.zip` and its SHA-256 checksum.
Every run rebuilds the current web client and bundles the current plugin.

To rebuild the prepared HQ ZIP with nonsecret settings kept outside Git:

```bash
./src/dsx/make-dsx-demo-installer \
  --hq-config /absolute/path/to/private/hq-settings \
  --output src/dsx/artifacts/dsx-demo-hq.zip
```

The settings directory supplies `hq.env` and `hq-profile-template.json`.
Reusable setup, launch, and credential-helper scripts are included from source;
other files in the settings directory are excluded. See [HQ.md](HQ.md) for the
settings and prepared-ZIP instructions.

More settings, SSH tunnel examples and troubleshooting: [CONFIGURATION.md](CONFIGURATION.md).
