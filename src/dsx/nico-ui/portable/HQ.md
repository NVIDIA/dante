<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Plan B — hosted Station demo

```bash
unzip ~/Downloads/dsx-demo-hq.zip -d ~/Documents/dsx-hq
cd ~/Documents/dsx-hq/dsx-demo
bash setup-hq.sh
bash launch-hq.sh --check
bash launch-hq.sh
```

Connect to the organizer's network/VPN and open their hosted web UI URL.
The prepared ZIP installs the Codex demo on your macOS or Linux computer and
connects it to the existing Station through SSH. The organizer supplies
`hq.env` and `hq-profile-template.json` inside the ZIP. Credential values remain
on the Station.

## Install once

1. Install the desktop application, Codex CLI, Python 3.10+, Bash, and OpenSSH
   using [SETUP.md](SETUP.md). The CLI must support `codex plugin marketplace`.
2. Arrange SSH key access with the Station administrator. Use the destination
   in `DSX_CODEX_NVCF_SSH_HOST` in `hq.env`. Connect once to verify its host key,
   then confirm `ssh -o BatchMode=yes YOUR_STATION_DESTINATION true` succeeds
   without a password prompt. Load a passphrase-protected key into your SSH agent.
3. Download the organizer's HQ ZIP, then run the commands above. Setup installs
   the bundled DSX plugin, generates connection references using paths on your
   computer, and prepares the question picker in a separate Codex profile.
4. `--check` verifies NICo authentication and site inventory, NVCF TLS and model
   discovery, and a streaming response from the configured model.

In the opened demo workspace, confirm the organizer's Qwen/NVCF model is selected,
enter **`$dsx-demo`**, and press Enter. Select **station**, choose a question,
and click **Ask this question**. Rehearse an inventory question on the actual
presentation computer.

## Launch again

```bash
cd ~/Documents/dsx-hq/dsx-demo
bash launch-hq.sh
```

Keep VPN and SSH access available. Use this launcher to establish both the
model and DSX service connections. Keep the extracted folder; rerun `setup-hq.sh`
if you move it so the credential-helper paths are refreshed.

After closing the demo window, stop its tunnels:

```bash
bash launch-hq.sh --stop-tunnel
```

The profile and task history remain under `DSX_CODEX_NVCF_HOME` from `hq.env`.
If a local port is occupied, close the older demo's tunnels before relaunching.
Set `DSX_CODEX_APP` for a desktop outside the standard locations, or
`DSX_CODEX_BIN` for a CLI outside PATH.

## Organizer configuration

Build the prepared ZIP from the repository root:

```bash
./src/dsx/make-dsx-demo-installer \
  --hq-config /absolute/path/to/private/hq-settings \
  --output src/dsx/artifacts/dsx-demo-hq.zip
```

The private directory must contain these two files. Only these named files are
copied; extra files, credential files, and generated connection registries are
excluded. Keep the directory outside tracked source. Distribute the ZIP and its
hosted web UI URL to the presenters through the intended internal channel.

| File | Content |
| --- | --- |
| `hq.env` | Trusted Bash settings for the existing NVCF launcher plus the HQ settings below; contains credential-source references only. |
| `hq-profile-template.json` | One nonsecret DSX profile with `rest` and optional `services`, `description`, and `presentation`. Setup adds the renewable `auth` command with local helper paths. |

Start the env file with these settings, substituting your Station's values:

```bash
DSX_CODEX_BACKEND='nvcf'
DSX_CODEX_NVCF_HOME="$HOME/.local/share/dsx-codex-plugin/desktop/nvcf-hq"
DSX_CODEX_NVCF_SSH_HOST='operator@station.example.com'
DSX_CODEX_NVCF_REMOTE_STATE='/opt/demo/nvcf-state'
DSX_CODEX_NVCF_MODEL='your-registered-model-id'
DSX_CODEX_NVCF_DISPLAY_NAME='Qwen via NVCF — HQ'
DSX_CODEX_NVCF_LOCAL_PORT=18435
DSX_CODEX_NVCF_CONTEXT_WINDOW=65536
DSX_CODEX_NVCF_NAMESPACE='dante-nvcf-stack'
DSX_CODEX_NVCF_SERVICE='llm-api-gateway'
DSX_CODEX_NVCF_SERVICE_PORT='http'
DSX_CODEX_NVCF_KUBECTL='microk8s kubectl'
DSX_CODEX_CONNECTION='station'
DSX_CODEX_CONNECTIONS_FILE='./hq-connections.json'
DSX_CODEX_HQ_AUTH_CONFIG='/opt/demo/console/dante.yaml'
DSX_CODEX_HQ_TOKEN_URL='http://127.0.0.1:28082/realms/nico/protocol/openid-connect/token'
NICO_PYTHON='python3'
```

Confirm the context window and NVCF gateway settings against the deployment.
All NVCF options are documented in [NVCF.md](NVCF.md).

| Additional setting | Requirement |
| --- | --- |
| `DSX_CODEX_HQ_AUTH_CONFIG` | Absolute YAML path on the Station. Its `global.visualizer.nico_ui.development_auth` must contain the existing `client_id` and `client_secret`. |
| `DSX_CODEX_HQ_TOKEN_URL` | Token endpoint reachable from the Station; HTTPS or HTTP on loopback. |

The Station's Python 3 needs PyYAML to read its existing development-auth config.
The presenter needs permission to read that source and the NVCF credential
source over SSH. The token helper emits only the short-lived bearer; it does
not copy the client secret locally or include it in error output.

This handoff uses the following existing Station port layout:

| Local loopback port | Station loopback destination |
| --- | --- |
| `58388` | NICo REST on `28388` |
| `52210`–`52218` | LaunchLayer/VMaaS on the corresponding ports |
| `18931` | Existing web UI on `18815` |

Use `http://127.0.0.1:58388` in the profile's `rest.base_url`, supply its actual
organization, and use the forwarded ports for any configured services. The
optional `presentation.ui_base_url` can point to the hosted URL or
`http://127.0.0.1:18931/nico-ui/` for the SSH-forwarded UI. The launcher forwards
the existing UI; it does not install or start a web server.

The NVCF launcher separately discovers its gateway and manages the TLS model
tunnel. The helpers do not proxy or rewrite model requests.
