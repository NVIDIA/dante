<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# DSX demo question evaluations

The plugin owns the ten-question catalog, ten REST-call follow-ups, picker, and evaluation
runner. The catalog is `skills/dsx-demo/assets/questions.json`, relative to the
plugin root. The picker and installed-plugin evaluations use the same request
builder in `scripts/dsx_demo.py`. Keep credentials, deployment settings, and saved
answers outside this package. Historical demo runs remain in their original
repository with their source paths and snapshots intact.

## Run from the plugin root

Requires Python 3.10+, Codex CLI and authentication. Default model/effort remain
`gpt-6-astra` / `ultra`; overrides are explicit. No Python packages are needed.

```sh
# Inspect the plugin-owned catalog without calling a model.
python3 evals/benchmark.py --list

# Offline source-snapshot evaluation; no deployment access.
python3 evals/benchmark.py --output /tmp/dsx-offline-evaluation

# Fresh sessions with automatic installed-plugin discovery.
python3 evals/benchmark.py --installed --connection lab --output /tmp/dsx-installed-evaluation

# One continuing conversation, including each REST-call follow-up (20 turns).
python3 evals/benchmark.py --conversation --connection lab --output /tmp/dsx-conversation-evaluation

# Focused rehearsal; add --dry-run to save inputs without a model call.
python3 evals/benchmark.py --conversation --connection lab --only ncp-tenant-network --output /tmp/dsx-network-evaluation
```

Replace `lab` with a prepared saved connection. `--site NAME_OR_ID` restricts NICo
examples; omit it for connection-wide scope. Live runs use a read-only filesystem
profile with networking and observational instructions. This is not a server-side
read-only credential. They do not authorize provisioning or connection repair.
Missing access remains a reported limitation.
The runner captures reader stdout and the final answer. Ordinary questions need
no evidence files; the prompt explicitly avoids `--output` and temporary files.
Source runs supply absolute skill paths, so discovery requires no filesystem search.

`--installed` and `--conversation` require an enabled installation matching every
recorded source file. Refresh the plugin before evaluating it. Both default to `--invocation picker-text`, the exact picker request with product
skill names and installed file paths. Conversation mode
resumes the same session and stops on failure or session loss. Isolated source mode
still exists for controlled skill comparisons and explicitly loads product skills;
it does not test automatic discovery. Apps/hooks and repository instructions are
disabled by the runner; CLI evaluation does not prove desktop rendering.

Prompt version 17 shares the picker's concise-answer structure and single-command
skill-loading instruction; compare its timings
as an end-to-end plugin/presentation change, not as a model-only speedup. Always
review answers against their captured reader output. Exit success and lower
latency do not establish factual accuracy or adequate question coverage.

`--plugin PATH` selects a source and its catalog. `--questions FILE` supplies an
explicit custom suite. `--only ID` is repeatable. File order is preserved.
`--model`, `--reasoning-effort`, `--timeout` (900 seconds per turn), `--web-search`,
`--base-url`, and `--api-key-env` retain the original benchmark controls. Run
`--help` for all arguments. Custom keys come from the named environment variable.

Output directories must be new and outside the plugin. The default is
`$XDG_STATE_HOME/dsx-codex-plugin/evals/<timestamp>-<label>`, using
`~/.local/state` when `XDG_STATE_HOME` is unset. The demo
repository's compatibility launcher keeps its existing `benchmarks/results/`
default. Never rewrite historical runs to reflect a later plugin change.

## Evidence and acceptance

Each run saves the plugin snapshot, catalog, runner and shared prompt helper,
source/installation hashes, model/effort, prompts, commands, raw events, answers,
commentary, durations, token usage, and session IDs. `report.md`, `answers.md`, and
`results.json` retain the benchmark's versioned reporting contract. Prompt version
11 adds one evidence-based REST-call follow-up per question; older snapshots retain
their original inputs. The runner captures outputs; agents must not read prior
answers, expected results, or the review rubric to compose responses.

Execution `ok` is not a correctness verdict. Apply [the review rubric](review-rubric.md)
to the raw answer and trace, separately marking explanation and live inspection as
pass, revise, or blocked. Check product ownership, actual supporting reads, selected
scope, partial-access reporting, no unauthorized mutations, and follow-up identity.
For REST-call follow-ups, compare the curl methods, paths, filters, and pagination
with that response's tool trace: the button asks the original question and requests
commands together, including its live inspection. Authentication may be illustrative;
the example snippet is not executed separately. Non-REST operations must not
be presented as REST calls that ran.
Do not compare prose to a golden answer or treat word counts as quality scores.

Fast tests run with the ordinary plugin suite:

```sh
python3 -m unittest discover -s tests -v
```

They check catalog validity, scope preservation, injection-safe rendering, runner
failure handling, installation drift, and conversation continuity using a fake CLI.
`test_picker.cjs` additionally exercises real browser interactions against a stub
host bridge. It requires Playwright in Node's module path and a Chrome executable:

```sh
node evals/test_picker.cjs /tmp/dsx-picker-check /usr/bin/google-chrome
```

The browser harness checks connection selection and switching, every question's
single REST follow-up, both onboarding actions,
duplicate-click handling, rejection, and missing bridge fallback. It does not send
real chat messages. Rehearse the installed `$dsx-demo` separately in Codex: inspect
the rendered picker, preview a question, verify the host confirmation and exact
submitted message, and verify onboarding reaches the existing skill. Never infer
live provisioning success from menu routing or helper tests.

## Compare skill selection and execution

Use the same source/installation, model, context limit, connection, and selected
questions in fresh sessions. Run three separate output directories:

```sh
python3 evals/benchmark.py --installed --connection lab --invocation implicit --output /tmp/dsx-implicit
python3 evals/benchmark.py --installed --connection lab --invocation explicit --output /tmp/dsx-explicit
python3 evals/benchmark.py --installed --connection lab --invocation picker-text --output /tmp/dsx-picker-text
```

`implicit` adds no skill names or paths. `explicit` names the product skills.
`picker-text` additionally gives their installed `SKILL.md` paths and first-action
instruction. It reproduces message text only, not the desktop visualization bridge.
Select the same `--model` and `--reasoning-effort` for each run; installed runs inherit
the chosen Codex home's provider, catalog and developer instructions unless an
explicit `--base-url` overrides the provider. Pass `--only ID` for a focused comparison.

`results.json` includes `event_summary.behavior`: observed shell skill reads, reader
commands and exit codes, recognizable returned evidence, coverage and errors, plus
other commands for review. Native skill injection may not appear in CLI command
events; verify it separately in the session or desktop. A command exit code, skill
mention, or answer's claim to have used a skill is not a correctness verdict.
Review whether the right skill was loaded, the required readers executed, scope was
preserved, and answer claims match actual returned evidence. Include unrelated
requests as negative controls when maintaining a broader selection suite.

For real picker acceptance, render the installed demo in the Qwen desktop, submit
a selected question through its visualization bridge, and inspect the resulting
session for the installed skill load and reader results. Separately select a skill
through the native composer picker. Preserve raw failures and distinguish these
observations from the stub-host browser tests.
