<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Inkling Codex desktop launcher

Use the dedicated launcher to open an isolated Codex desktop configured for the
requested NVIDIA-hosted Inkling model:

```sh
python3 scripts/codex_inkling.py
```

The first launch creates the `inkling` instance under
`~/.local/share/dsx-codex-plugin/desktop/`. It uses model ID
`nvidia/thinkingmachines/inkling`, API base
`https://inference-api.nvidia.com/v1`, and reads `OPENAI_API_KEY` from
`~/.bashrc`. Later launches reuse the saved instance. The normal Codex desktop
and its configuration remain separate.

Use `--prepare-only` to create the instance without opening a window. The
launcher also accepts the shared launcher's `--app`, `--state-dir`, `--key-file`,
`--env-key`, `--no-auth`, and `--context-window` setup options. Authentication
and context options apply only when creating an instance; use a new state
directory to configure a different one.

The supplied sample endpoint is `/v1/chat/completions`, but current Codex
providers require the Responses API and reject `wire_api = "chat"`. The launcher
therefore gives Codex the `/v1` base, from which Codex calls `/v1/responses`.
Compatibility probes on 2026-09-29 reached both NVIDIA routes, but both returned
HTTP 410 stating that this model version is deprecated. The launcher is preserved
for the requested backend identity, but it cannot complete a model turn until
NVIDIA restores that model or a different active model ID is configured.

The implementation delegates isolation, credential handling, configuration, and
desktop startup to [`codex_desktop.py`](../scripts/codex_desktop.py). See the
[general desktop launcher guide](codex-desktop.md) for instance layout and
platform requirements.
