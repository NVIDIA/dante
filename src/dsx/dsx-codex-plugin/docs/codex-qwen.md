<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Qwen Codex desktop preset

Use the Qwen preset in the shared launcher to open an isolated Codex desktop
configured for the requested NVIDIA-hosted model:

```sh
python3 scripts/codex_desktop.py qwen
```

The first launch creates the `qwen` instance under
`~/.local/share/dsx-codex-plugin/desktop/`. It uses model ID
`nvidia/qwen/qwen3.6-35b-a3b`, API base
`https://inference-api.nvidia.com/v1`, and reads `OPENAI_API_KEY` from
`~/.bashrc`. Later launches reuse the saved instance. The normal Codex desktop
and its configuration remain separate.

Use `--prepare-only` to create the instance without opening a window. The
Qwen preset also accepts the shared launcher's `--app`, `--state-dir`, `--key-file`,
`--env-key`, `--no-auth`, and `--context-window` setup options. Authentication
and context options apply only when creating an instance; use a new state
directory to configure a different one.

The supplied sample endpoint is `/v1/chat/completions`, but current Codex
providers require the Responses API and reject `wire_api = "chat"`. The preset
therefore gives Codex the `/v1` base, from which Codex calls `/v1/responses`.
Codex therefore requires this model to be available through NVIDIA's Responses
API compatibility route as well as its documented Chat Completions route.
Compatibility probes on 2026-09-29 returned HTTP 200 from both routes for this
exact model ID.

Isolation, credential handling, configuration, and startup are implemented by
[`codex_desktop.py`](../scripts/codex_desktop.py). See the [general desktop
launcher guide](codex-desktop.md) for instance layout and platform requirements.
