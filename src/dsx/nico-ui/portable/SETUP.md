<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Install the DSX web UI and Codex demos

Use Plan A to install both demo interfaces for the Berlin Station. Use Plan B
when the web UI is already hosted against the HQ Station and presenters only
need to install Codex on their own computers. In both plans, Codex uses
**NVCF → Qwen on the selected Station** and the bundled **dsx-codex-plugin**.

| | Plan A — DGX Station at Berlin | Plan B — DGX Station at HQ |
| --- | --- | --- |
| Web UI | Install from the ZIP on the Station or a connected host. | Open the organizer's hosted URL over NVIDIA VPN. |
| Codex | Install desktop and supply Station settings; the launcher installs the plugin. | Same client installation, using the prepared HQ configuration. |
| Backend | Confirm the new Station's DSX, NVCF, Qwen, and access settings when it arrives. | Reuse the existing HQ services. |

The ZIP installs the web UI and Codex integration. The Station must already have
NICo/DSX, NVCF, and a Responses-compatible Qwen server. It does not provision those
services, download model weights, or install the Codex desktop application.

## Install Codex on the presentation computer

These launch scripts support **macOS and Linux**, with **Bash, Python 3.10+,
OpenSSH, Codex desktop, and a Codex CLI with plugin marketplace support**. A
browser alone is enough for a hosted web UI. Native Windows desktop launch from
WSL is not established by this guide.

1. Install the desktop app using the [official desktop installation guide](https://learn.chatgpt.com/docs/app).
   Current OpenAI documentation calls it the ChatGPT desktop app; choose Codex
   inside the app. The launchers also recognize an existing Codex desktop install.
   On Linux, follow the [Linux installation guide](https://learn.chatgpt.com/docs/linux/linux-app)
   for the computer's architecture. Set `DSX_CODEX_APP` in the demo env file if the
   app is installed outside the launcher's standard locations.
2. Install Python 3.10+, Bash, and OpenSSH if absent. The launcher uses a compatible
   Codex CLI on PATH or the CLI bundled with the desktop; no separate CLI install
   is needed when the bundled CLI supports plugins. For a custom installation,
   set `DSX_CODEX_BIN` to the CLI executable and `DSX_CODEX_APP` to the desktop.
3. On Linux, install the distribution's `bubblewrap` package and follow the
   [Codex sandbox prerequisites](https://learn.chatgpt.com/docs/sandboxing).
   Ubuntu 24.04 may also require the distribution's `bwrap-userns-restrict`
   AppArmor profile. A failure such as `bwrap: setting up uid map: Permission denied`
   prevents the demo's sandbox checks from running even when model access works.
   Load the documented profile and rerun the checks with sandboxing enabled.
4. On a fresh Linux desktop account, complete any first-run keyring setup in the
   graphical session using the presenter's own password. The launcher can finish
   its checks while a desktop keyring dialog still blocks the window; verify the
   actual workspace opens before handing off the computer.

The NVCF launcher creates a separate Codex profile, reads inference credentials
from the Station over SSH, and starts the local Qwen compatibility helper itself.
There is no pip install, helper command, or Qwen server patch.

## Plan A — DGX Station at Berlin

```bash
unzip ~/Downloads/dsx-demo-installer.zip -d ~/Documents/dsx-berlin
cd ~/Documents/dsx-berlin/dsx-demo
cp demo.env.example berlin-codex.env
nano demo.env
nano berlin-codex.env
bash run.sh --check
bash launch-codex.sh berlin-codex.env
bash run.sh
```

The Berlin Station is not yet available. Fill the following handoff fields from
that machine when it is configured; HQ addresses and paths are not Berlin defaults.
The generic ZIP includes the same automatic plugin installation, local helper,
model check, and ten-question service checks as the HQ ZIP. Its live Berlin
rehearsal must wait for the actual machine and connection settings.

| Handoff field | Required value |
| --- | --- |
| Station SSH destination | Account and hostname/IP, with working key authentication. |
| Web UI computer | The Station or another host that can reach NICo and its token endpoint. |
| NICo access | REST URL, OAuth token URL, organization, service-account client ID, and separately supplied client-secret file. |
| Instance terminals | Site UUID, VM helper path, and whether the helper runs locally or over SSH. |
| Kubernetes view | Local/SSH mode, kubectl command, kubeconfig, and optional VM helper settings. |
| NVCF access | Remote deployment directory containing `ca.crt` and `credentials.json`, gateway namespace/Service, and kubectl command. |
| Qwen | Exact model ID advertised by NVCF and supported context window. |
| Codex connection | A saved DSX connection whose endpoint and renewable credential helper work on the presentation computer. |

### Install and start the web UI

1. Extract `dsx-demo-installer.zip` on the web UI computer. Open a terminal in
   the extracted `dsx-demo` directory. The runtime needs Bash and Python 3.10+;
   no repository checkout, DANTE build, Docker, Node, or pip install is needed.
2. Edit the supplied `demo.env`. Populate NICo access and select a free web port:

   ```bash
   NICO_REST_URL='REPLACE_WITH_BERLIN_NICO_REST_URL'
   NICO_TOKEN_URL='REPLACE_WITH_BERLIN_OAUTH_TOKEN_URL'
   NICO_ORGANIZATION='REPLACE_WITH_BERLIN_ORGANIZATION'
   NICO_CLIENT_ID='REPLACE_WITH_BERLIN_CLIENT_ID'
   NICO_CLIENT_SECRET=''
   NICO_CLIENT_SECRET_FILE='./client-secret'
   NICO_UI_PORT=18080
   NICO_UI_BIND_ADDRESS='127.0.0.1'
   NICO_UI_PUBLIC_ORIGIN=''
   ```

   Place the separately supplied secret in `client-secret` and restrict its
   permissions with `chmod 600 client-secret`. For browser access from another
   computer, use `NICO_UI_BIND_ADDRESS='0.0.0.0'` and set
   `NICO_UI_PUBLIC_ORIGIN='http://ACTUAL_BERLIN_UI_HOST:18080'`. That origin must
   match the address visitors open. Everyone using the shared UI uses its demo
   service account.
3. Enable the optional demo features in the same env file. Use `NICO_VM_MODE=local`
   on the VM host, or `ssh` with `NICO_VM_HOST` from another computer; supply
   `NICO_SITE_ID` and `NICO_VM_COMMAND`. Configure the Kubernetes view separately
   with `NICO_K8S_MODE` and the command/kubeconfig fields. All fields and working
   examples are in [CONFIGURATION.md](CONFIGURATION.md). Leave a feature `off`
   only if it is not part of this demo.
4. Validate, then run:

   ```bash
   bash run.sh --check
   bash run.sh
   ```

5. Keep that terminal open. On that computer, open
   [the local web UI](http://127.0.0.1:18080/nico-ui/), or use the configured public
   origin plus `/nico-ui/` from another computer. Verify live inventory and any
   enabled instance terminal/Kubernetes views. Ctrl+C stops the web server.

### Install and launch Codex through the Berlin Station

1. Complete the Codex installation above. Extract the ZIP on the presentation
   computer too, if it is different from the web UI computer.
2. Verify SSH login to the actual Berlin destination, then verify
   `ssh -o BatchMode=yes YOUR_BERLIN_SSH_DESTINATION true` succeeds without a
   password prompt. Even same-Station Codex operation uses SSH with this launcher.
3. Copy `demo.env.example` to `berlin-codex.env`. Edit these fields:

   ```bash
   DSX_CODEX_BACKEND='nvcf'
   DSX_CODEX_NVCF_HOME="$HOME/.local/share/dsx-codex-plugin/desktop/nvcf-berlin"
   DSX_CODEX_NVCF_SSH_HOST='REPLACE_WITH_BERLIN_SSH_DESTINATION'
   DSX_CODEX_NVCF_REMOTE_STATE='/REPLACE/WITH/BERLIN/NVCF/DEPLOYMENT'
   DSX_CODEX_NVCF_MODEL='REPLACE_WITH_ADVERTISED_MODEL_ID'
   DSX_CODEX_NVCF_DISPLAY_NAME='Qwen via NVCF — Berlin'
   DSX_CODEX_NVCF_LOCAL_PORT=18435
   DSX_CODEX_NVCF_CONTEXT_WINDOW=65536  # Confirm against the server.
   ```

   Also confirm the namespace, Service, named port, and kubectl settings against
   [NVCF.md](NVCF.md). For a prepared DSX registry, set both
   `DSX_CODEX_CONNECTION='berlin'` and `DSX_CODEX_CONNECTIONS_FILE` to its local
   file. The registry's credential helpers and service tunnels must work on this
   computer; copying a developer's registry alone does not install them.
4. Run the single Codex entry point. It installs or updates the plugin, starts the
   local helper and model tunnel, checks streaming inference and all ten live
   inspections, and opens the desktop:

   ```bash
   bash launch-codex.sh berlin-codex.env
   ```

5. A working saved DSX connection is required before demo launch. If the organizer
   has not supplied one, use `$nico-connect` in the regular Codex app first, then
   set the connection name and registry in `berlin-codex.env` and rerun the launcher.
   Launch stops if credentials or live reads fail.
6. Start a new task in the opened workspace, enter **`$dsx-demo`**, and select a
   question for Berlin. Confirm the model is **Qwen via NVCF — Berlin**, the
   selected connection is Berlin, and the answer includes a successful live
   DSX tool read.

## Plan B — DGX Station at HQ

```bash
unzip ~/Downloads/dsx-demo-hq.zip -d ~/Documents/dsx-hq
cd ~/Documents/dsx-hq/dsx-demo
bash launch-hq.sh
```

The organizer supplies the hosted web UI URL and a prepared HQ ZIP with its
Station settings and renewable DSX credential helper. The generic ZIP has blank
deployment settings; use the prepared HQ handoff to avoid manual configuration.

1. Connect to **NVIDIA VPN**.
2. Open the organizer's **hosted web UI URL**. No local web server installation
   is needed for Plan B.
3. Install Codex desktop, Python, and OpenSSH using the instructions above.
4. Extract the prepared HQ ZIP under a convenient directory such as
   `~/Documents`. Follow its **HQ.md** for the exact SSH check, setup, and launch
   commands. SSH access must be granted to the presenter; VPN access alone does
   not provide Station credentials.
5. In the launched demo workspace, confirm **Qwen via NVCF — HQ** and enter
   **`$dsx-demo`**. Select **station**, select a question, and choose **Ask this
   question**.

## Rehearse before handing off

Every launch establishes the configured tunnels and verifies all ten prepared
question inspections using the installed plugin inside the desktop’s Codex sandbox.
Checks cover NICo credential renewal and inventory, LaunchLayer tenant quotas,
and VMaaS collections; a working NICo connection alone is insufficient. Setup enables network access only for the generated demo
workspace, preserving filesystem restrictions. A failed check stops before the
desktop opens. Every NVCF launch also verifies a streaming answer; `--check` stops before opening Codex.

In the demo workspace use its configured **Custom** permissions; an older task
can retain a previously selected preset. Then display `$dsx-demo` and run an inventory question
against the selected Station to rehearse the full presentation flow.

Keep the extracted directory for repeat launches. On an update, extract to a
fresh directory, preserve the selected configuration, and run the same launcher again. The plugin and NVCF profile persist separately from the ZIP.
