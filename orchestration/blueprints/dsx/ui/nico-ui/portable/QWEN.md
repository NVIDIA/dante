<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Qwen picker compatibility

For the prepared HQ ZIP, extract it and run:

```bash
bash launch-hq.sh
```

For the Berlin/generic ZIP, supply its Station settings in `demo.env` once, then
run `bash launch-codex.sh`. Both launchers include the same helper.

The script installs or updates the plugin, starts the local compatibility helper,
checks inference and all ten questions' service access, and opens Codex. There is
no separate helper setup, pip dependency, model-template patch or server restart.
Codex desktop, Python 3.10+, Bash, OpenSSH and the organizer's VPN/SSH access must
already be available. A compatible CLI can come from the installed desktop.

## What the local helper changes

Codex delivers picker selections as host-created `untrusted_input` history pairs.
vLLM can merge the synthetic call into the preceding completed assistant answer.
Qwen then sometimes imitates that call, causing rejected calls or repeated answers.
The helper inserts a separate assistant message containing only a newline before
each matched host input pair. The original input, source labels, calls, arguments,
tool definitions and response bytes are preserved. Generated unknown calls are
never hidden or converted into success.

The helper listens only on this computer's loopback interface. It forwards to the
existing NVCF SSH tunnel using the deployment CA with certificate and hostname
verification. It passes Codex's renewable bearer token without saving it, and
keeps conversation content out of logs. Only this profile's configured model and
Responses/model-discovery routes are accepted.

`DSX_CODEX_NVCF_HISTORY_COMPAT=auto` enables this for model IDs containing `qwen`.
Use `1` for a differently named Qwen deployment or `0` to test the direct path.
`DSX_CODEX_NVCF_COMPAT_PORT` defaults to `18436`, distinct from the NVCF SSH port
(`18435`). The launcher starts, reuses and updates its own helper automatically;
`bash launch-hq.sh --stop-tunnel` stops it and this profile's tunnels.

## Rehearse after changing the model or runtime

The tested backend uses vLLM 0.30.0 and the original Qwen3.8-27B-FP8 checkpoint
revision `017b9c7af6b5689d5dd426a76e0bc077eb5ca20a`. The installer makes no server
configuration changes. Keep the existing model, runtime and gateway available.

Open a fresh `$dsx-demo` task and select all ten questions sequentially, then
repeat selections in the same task. Check complete turns for rejected calls,
repeated answers and loops. A passing connectivity or service-access check alone
cannot qualify this history-dependent behavior. See [Station validation](STATION.md).
