<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# DSX demo

Extract the zip and open a terminal in `dsx-demo/`. Requires **Bash and Python
3.9+** on Linux or macOS (Windows: WSL). No DANTE, Docker, Node or pip install.

## Run the web app

```bash
cp demo.env.example ../demo.env
```

Edit `../demo.env`: set the NICo REST URL, token URL, organization, client ID,
and path to a file containing your service-account secret. The demo computer
must be able to reach both endpoints; start your SSH tunnel if needed.

```bash
bash run.sh ../demo.env
```

Open **http://127.0.0.1:8080/nico-ui/**. Stop with Ctrl+C.
The server handles tokens. Credentials are not included in the zip.

## Install the Codex plugin

With a recent **Codex CLI** installed and `codex` on PATH:

```bash
bash install-codex-plugin.sh
```

Start a **new Codex task**, use `$nico-connect` to set up your deployment, then
`$dsx-demo` to open the demo picker. The installer keeps the plugin under
`~/.codex` (or `CODEX_HOME`); it works after you delete the extracted bundle.
Run the installer again from a newer zip to update it.

## Build a fresh zip

On the development computer, from the repository root (Node + Python required):

```bash
./src/dsx/make-dsx-demo-installer
```

Output: `src/dsx/artifacts/dsx-demo-installer.zip` and its SHA-256 checksum.
Every run rebuilds the current web client and bundles the current plugin.

More settings, SSH tunnel examples and troubleshooting: [CONFIGURATION.md](CONFIGURATION.md).
