<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Normal and custom-provider Codex desktop instances

Use `scripts/codex_desktop.py` to keep your normal Codex desktop with Astra and
the other default models, alongside a separate window using a custom backend.
The custom instance connects directly to the provider. No local model router,
proxy, background service, or modification to the application is involved.

## Launch

From this plugin directory:

```sh
python3 scripts/codex_desktop.py default
python3 scripts/codex_desktop.py nemotron
```

`default` opens or focuses the normal desktop, using its normal app data and
`~/.codex`. It does not change the configuration. `nemotron` opens an independent
desktop using `nvidia/nvidia/nemotron-3-super-v3` at
`https://inference-api.nvidia.com/v1`. It reads `OPENAI_API_KEY` from `~/.bashrc`,
including files with an early non-interactive-shell return. The picker entry is
**Nemotron 3 Super v3 (NVIDIA)**.

To upgrade an existing Lightning instance, close that custom desktop window and run:

```sh
python3 scripts/codex_desktop.py nemotron --update-preset
```

This backs up and replaces the model ID and picker/provider name in the existing
instance. It preserves authentication, context limits, plugins, projects, and task
history. Repeating it is safe. Use a new task after the upgrade; existing tasks
retain their model. The normal desktop can remain open. Use `--prepare-only` to
update files without launching, then restart the custom desktop separately.

On the first launch, complete or skip the new window's welcome flow, then switch
to **Codex** using its upper-left mode selector. Add the desired local project.
Sign in if the application requests it. The launcher does not copy login tokens,
browser profiles, projects, plugins, automations, or task history
from your development instance. OS-level login storage and files outside the two
instance directories may still be shared by the application; this is configuration
isolation, not an OS security boundary.

For another Responses-compatible provider:

```sh
python3 scripts/codex_desktop.py custom demo \
  --base-url https://inference.example.com/v1 \
  --model provider/company/model \
  --display-name 'Demo model' \
  --env-key OPENAI_API_KEY \
  --key-file "$HOME/.bashrc"
```

Use your provider's actual endpoint and model ID. After first setup, relaunch with:

```sh
python3 scripts/codex_desktop.py custom demo
```

Configuration is saved on first launch. Repeating backend identity or authentication
options for an existing instance is rejected, so a running window cannot silently
keep an older provider.
Use a new instance name for a different backend. The app's subsequent settings,
plugin installations, and project choices survive relaunches.

### Enable explicit DSX skill routing

For the dedicated Qwen instance:

```sh
python3 scripts/codex_desktop.py custom qwen --dsx-skill-routing --prepare-only
```

This opt-in adds a short `developer_instructions` routing rule to that instance.
It asks the model to read the selected installed skill before choosing service tools,
and to follow its bundled reader commands. It backs up the previous configuration,
preserves unrelated settings, and is idempotent. Existing user-managed developer
instructions are preserved: the helper stops so the two instructions can be merged
explicitly. The normal desktop and other custom instances are unaffected. Use a
fresh task to evaluate the loaded instructions; verify them in the session trace.

Custom instances have separate plugin installations. Refresh Qwen's installation
from the same prepared source version used by the normal desktop:

```sh
env CODEX_HOME="$HOME/.local/share/dsx-codex-plugin/desktop/qwen/codex" \
  python3 scripts/plugin_dev.py reload --no-bump \
  --plugin-creator-root "$HOME/.codex/skills/.system/plugin-creator" \
  --skill-creator-root "$HOME/.codex/skills/.system/skill-creator"
```

Follow [desktop refresh](development.md#agent-operated-desktop-refresh) in each
running instance and compare the installed file sets. For important direct tasks,
select the product skill with Codex's `$` picker. A skill name embedded in a
visualization message is not proof of native skill injection: the demo handoff now
includes its actual installed skill file paths and asks the model to read them.
The [evaluation runner](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/evals/README.md) compares automatic selection, explicit
mentions, and picker text separately; real visualization transport still requires
a desktop check.

### Increase the Qwen context budget

For a saved custom instance named `qwen`, double the original 32768-token budget
to 65536 tokens:

```sh
python3 scripts/codex_desktop.py custom qwen --context-window 65536 --prepare-only
```

The launcher backs up `backend.json`, `codex/config.toml`, and `codex/models.json`
under `before-context-update-*`, then updates the budget in all three files.
It preserves unrelated settings and task history; repeating the same value makes
no further changes. Restart the Qwen desktop and use a new task to load the
increased budget. For a new custom instance, include `--context-window 65536`
alongside its backend options during setup.

This option also updates other saved custom or Nemotron instances. It changes
the local Codex budget; the provider must support the requested context size.

## Preconfigure a saved DSX connection

Use `--dsx-connection NAME` with any custom model or Nemotron instance. For example,
bind the saved `station` connection to an existing instance named `qwen-station`:

```sh
python3 scripts/codex_desktop.py custom qwen-station --dsx-connection station --prepare-only
```

The same option works during initial instance creation alongside the backend
options. Omit `--prepare-only` to prepare and launch together. This copies only the
selected saved profile into the instance's private `connections.json`, preserving
its NICo, LaunchLayer, VMaaS, site, and renewable credential-source settings. It
selects that profile as the instance default without changing the source registry,
another instance, or the normal Codex default. It makes no service calls and does
not create tunnels or provision infrastructure. Existing endpoint connectivity and
credential sources must remain available on the host.

By default, the source is the plugin's registry, including its existing
`NICO_CONNECTIONS_FILE` override and legacy-registry fallback. Pass
`--dsx-connections-file /absolute/path/connections.json` to select another source.
The option requires `--dsx-connection`. Use `$nico-connect` to create and verify
the source connection once; its saved profile works with any model.

The launcher saves the binding in `backend.json` and in
`codex/config.toml` under `[shell_environment_policy.set]`, so future launches
and new tasks receive `NICO_CONNECTIONS_FILE` automatically. The demo picker and
all bundled readers use that default without a setup prompt. The DSX plugin must
also be installed in the instance. A running task may retain older settings; use
a new task after configuration.

This is an independent copy, not a live synchronization with the source. Repeating
the option refreshes that named profile and selects it as default, preserving other
profiles added inside the instance. `$nico-connect` can subsequently manage the
instance's copy. Existing files are backed up under `before-dsx-connection-*`;
an unchanged repeat creates no additional backup. The launcher preserves unrelated
model, plugin, and shell environment settings. Unrecognized TOML layouts require
an explicit merge rather than replacing the existing environment policy.

Connection setup uses the bundled connection validators, so run this option from
the complete plugin directory. Launches without this option still support a copied
standalone `codex_desktop.py`.

## Options and requirements

Requires Python 3.10+, Codex desktop, and `/bin/bash` when using a key file. The
launcher is a standalone standard-library Python file and can be copied by itself
to a demo machine, or used from a copied plugin directory. Codex and Python must
already be installed. Windows is not supported by this launcher.

| Option | Purpose |
| --- | --- |
| `--app PATH` | Desktop executable or macOS `.app` bundle; do not pass the Codex CLI |
| `--prepare-only` | Create/validate the custom configuration without opening a window; default mode performs no writes |
| `--update-preset` | Nemotron only: back up and upgrade an existing Lightning preset to Super v3, preserving other settings |
| `--state-dir PATH` | Parent directory for custom instances; defaults to `~/.local/share/dsx-codex-plugin/desktop` |
| `--base-url URL` | API base URL, usually ending in `/v1`; omit `/responses` and `/chat/completions` |
| `--model ID` | Provider's exact model identifier |
| `--display-name NAME` | Picker label; defaults to the model identifier |
| `--env-key NAME` | Credential environment variable name; defaults to `OPENAI_API_KEY` |
| `--key-file PATH` | Bash file defining the variable; optional for generic custom instances, defaults to `~/.bashrc` for Nemotron |
| `--no-auth` | Backend requires no authentication; mutually exclusive with `--key-file` |
| `--dsx-skill-routing` | Opt in to DSX skill-loading instructions for this instance, with a backup |
| `--dsx-connection NAME` | Copy a saved DSX profile into this instance and select its default, with backups |
| `--dsx-connections-file PATH` | Source registry for `--dsx-connection`; otherwise resolve the existing plugin registry |
| `--context-window N` | Set or update the local token budget, backing up existing settings; custom default 32768, Nemotron default 1048576 |

With no key file, export the selected variable before launching. With a key file,
the runtime reads the variable through a credential command; startup banners are
excluded from its output. Key values are never saved in launcher configuration,
printed, or included in command-line arguments. Provision the key on each demo
machine separately. Remote providers require HTTPS; HTTP is accepted for loopback
endpoints. The script validates credential availability without making inference
requests.

## Instance layout and compatibility

Each custom name gets:

```text
~/.local/share/dsx-codex-plugin/desktop/NAME/
  backend.json         # Nonsecret endpoint/model and credential-source references
  connections.json     # Optional instance-local DSX registry selected with --dsx-connection
  codex/config.toml    # Independent Codex settings
  codex/models.json    # Named custom-model catalog
  app-data/            # Independent desktop preferences and instance lock
  desktop.log          # Application startup output
```

The launcher passes both `CODEX_HOME` and `CODEX_ELECTRON_USER_DATA_PATH`, plus
`--user-data-dir`. Changing only `CODEX_HOME` is insufficient for two independent
desktop instances. Launching the same name again focuses that instance. Closing
the custom window does not reconfigure the normal instance. `default` clears these
custom overrides, including `NICO_CONNECTIONS_FILE`, even when invoked from a
custom instance's terminal. A custom launch uses its persisted DSX binding;
without one it uses the standard shared registry.

Install the DSX plugin in the custom window if needed, and configure its REST
connections there. A user-level DSX connection registry remains shared unless
`NICO_CONNECTIONS_FILE` selects a different registry. Projects may also have
their own `.codex/config.toml`; check those if a project overrides your model.

The backend must implement the **Responses API**, including streaming and tools.
A Chat Completions endpoint alone is insufficient for the tested Codex runtime.
NVIDIA accepted `/v1/responses` for this exact Nemotron model, including a shell
tool round trip. Other providers need their own compatibility check. The generic
catalog advertises text and function tools; image input, hosted search, adjustable
reasoning, and provider-specific tools are not advertised.

The Nemotron preset records `model_context_window = 1048576` in `config.toml`
and the same value in its local model catalog. NVIDIA documents
[up to 1M context for Nemotron 3 Super](https://research.nvidia.com/labs/nemotron/Nemotron-3-Super/).
The exact `nemotron-3-super-v3` endpoint limit was not measured. This setting
retains the existing local context budget; a different
deployment may impose a smaller server-side limit, in which case pass that verified
value with `--context-window` when creating a new instance.

Linux launch and concurrent windows were checked with desktop `26.901.51231` and
bundled Codex `0.153.4`. macOS command construction is unit-tested; a real macOS
launch has not been tested. These application environment hooks may change in
future desktop builds. The launcher leaves startup logs in the instance directory.

Run the offline launcher tests from the plugin root:

```sh
python3 -m unittest discover -s tests -p test_codex_desktop.py -v
```

## Prepare the question picker before launch

For an instance that already has the DSX plugin installed, enable its demo
workspace once:

```bash
python3 scripts/codex_desktop.py custom qwen-station --dsx-demo
```

Subsequent `custom qwen-station` launches refresh the saved connection choices,
prepare the complete HTML, and open that workspace automatically. Run `$dsx-demo`
there to display it with no model tool call. The ten benchmark questions and
connection selector remain; the REST follow-up and onboarding controls are gone.

`--dsx-demo-workspace /absolute/path` chooses a different workspace and also enables
preparation. Otherwise it uses the instance's `demo-workspace` directory.
`--prepare-only` prepares the page without launching the desktop. Workspace
`AGENTS.md` contains a managed block with the exact display reference; other
instructions are preserved. The page embeds connection names and scoped requests,
never profiles or credentials. Questions refer to the currently installed plugin.

The portable demo installer bundles the same preparation. Edit its `demo.env`,
install once, then use `bash launch-codex.sh`. No source checkout is needed.
