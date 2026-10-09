#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Run editable NICo questions through Codex; Python 3.10+, standard library only."""

from __future__ import annotations

import argparse
from contextlib import nullcontext
import hashlib
import json
import math
import os
from pathlib import Path
import re
import shutil
import signal
import subprocess
import sys
import tempfile
import time
from datetime import datetime, timezone
from urllib.parse import urlsplit


ROOT = Path(__file__).resolve().parent
# Saved runner.py resolves its helpers from the recorded plugin snapshot.
PLUGIN_ROOT = ROOT.parent if (ROOT.parent / "scripts/dsx_demo.py").is_file() else ROOT / "plugin"
if (ROOT / "demo-helper.py").is_file():
    import importlib.util
    spec = importlib.util.spec_from_file_location("dsx_demo", ROOT / "demo-helper.py")
    helper = importlib.util.module_from_spec(spec)
    sys.modules["dsx_demo"] = helper
    spec.loader.exec_module(helper)
else:
    sys.path.insert(0, str(PLUGIN_ROOT / "scripts"))
from dsx_demo import CATALOG, QUESTION_SCOPE, QUESTION_PRESENTATION, question_prompt, question_skills, skill_read_command, inspection_routing, read_questions

SCHEMA_VERSION = 1
PROMPT_VERSION = 22
EFFORTS = ("default", "none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra")
PROMPT = """Answer the question below as an infrastructure assistant using the DSX plugin.

The plugin is at {plugin_root}. Use this supplied path directly; do not search
the filesystem for it. Load the product skills and shared guidance in one tool call:
{skill_read_command}
Load only references relevant to this question, batching independent reads.
{inspection_routing}
{environment}
Do not provision, change settings, repair authentication, install software,
create tickets, or contact anyone. Do not inspect unrelated files.
Do not read other benchmark answers or reports.
{sources}
No interactive user is available. Explain necessary prerequisites rather than
asking a follow-up question or attempting setup. Use the plugin's guidance for
presentation and product-specific workflows. Do not invent features, commands,
interfaces, or successful operations. Include useful source references.
Return ordinary, human-readable Markdown. The filesystem is read-only. Use reader
stdout without --output or temporary files; the caller captures tool evidence and
your final response. Finish when the explanation and requested inspection are complete.
{presentation}

Context: {context}
Products / scope: {products}

Question: {question}
"""

OFFLINE_ENVIRONMENT = """This is a documentation-only question, not a request to operate infrastructure.
Do not inspect live NICo environments, saved connections, credentials, or local
deployment configuration."""

CONNECTED_ENVIRONMENT = """Answer for the currently running stack selected by saved deployment connection
{connection}. Use this explicit connection directly in the bundled readers;
do not change the default or substitute another deployment. This is an explanation
with read-only live inspection, not authorization to operate infrastructure.
Use the product's bundled reader with --connection {connection}:
- Follow the loaded skill's focused nico_read.py inspect command when applicable.
  It composes NICo reads and, for VM/quotas topics, the real service readers.
- launchlayer_read.py and vmaas_read.py support additional targeted service reads
  only when the focused report lacks a requested fact. Each preserves its saved scope.
A NICo allocation is not a substitute for another service's state. Mention
unavailable services only when they affect the requested answer.
Use only each reader's supported observational endpoints; do not bypass its read allowlist,
initialize provider/tenant identities, or execute provisioning/validation actions.
Existing renewable authentication may be used privately by the helpers. Do not
print credentials or dump the raw connection registry. Do not configure new access or set up tunnels during the run. Local deployment documentation may be read
only as needed to resolve this connection's context; do not read other
benchmark runs or answers. Kubernetes/controller reads outside these helpers are not included.
Use bounded reads for relevant live examples, following the plugin guidance.
Do not run a full environment audit for each how-to. If a relevant read fails,
state its consequence without presenting documented guidance as live-tested."""

SITE_SCOPE = """NICo site scope: {site}. Resolve this site by name or ID within the selected
connection. Use its ID for site-filterable NICo resource lists and stay within
that site for live examples. Organization-level accounts and quotas may be read
when relevant. Do not assume deployment-wide LaunchLayer/VMaaS results belong to
this NICo site; preserve their actual tenant or deployment scope."""

CONVERSATION_SETUP = """We are rehearsing a booth conversation about the operational NICo/DSX environment.
Use saved connection {connection}{site}. Use prepared access for read-only inspection.
Do not provision, repair connections, install software, change configuration,
create tickets, contact anyone, or inspect other benchmark answers or reports.
Do not print credentials or read the raw connection registry into the conversation.
No interactive operator is available; state any missing required choice and continue
only with independent read-only work. The filesystem is read-only. Use reader stdout
without --output or temporary files; the runner captures tool evidence and replies.
{sources}

{question}
"""


def utc_now():
    return datetime.now(timezone.utc).isoformat(timespec="seconds")


def digest(data):
    return hashlib.sha256(data).hexdigest()


def json_bytes(value):
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode()


def save_json(path, value):
    """Replace reports atomically so a stopped run leaves readable checkpoints."""
    save_text(path, json.dumps(value, ensure_ascii=False, indent=2) + "\n")


def save_text(path, text):
    tmp = path.with_suffix(path.suffix + ".tmp")
    tmp.write_text(text, encoding="utf-8")
    tmp.replace(path)


def conversation_questions(questions):
    turns = []
    for question in questions:
        turns.append(question)
        for index, prompt in enumerate(question.get("followups", []), 1):
            turns.append({**question, "id": f"{question['id']}-followup-{index}",
                          "question": prompt, "parent_id": question["id"], "followups": []})
    if len({turn["id"] for turn in turns}) != len(turns):
        raise ValueError("Follow-up IDs collide with question IDs")
    return turns


def installed_plugin(args, snapshot):
    """Require the actual enabled installation to match the recorded source snapshot."""
    output = subprocess.run([args.codex, "plugin", "list", "--json"],
                            capture_output=True, text=True, check=True, timeout=30)
    entries = [entry for entry in json.loads(output.stdout).get("installed", [])
               if entry.get("name") == "dsx-codex-plugin" and entry.get("enabled")]
    if len(entries) != 1:
        raise ValueError("Installed evaluation requires one enabled dsx-codex-plugin installation")
    entry = entries[0]
    for key in ("marketplaceName", "name", "version"):
        if not isinstance(entry.get(key), str) or not re.fullmatch(r"[A-Za-z0-9_.+-]+", entry[key]) or entry[key] in (".", ".."):
            raise ValueError("Invalid installed plugin identity")
    home = Path(os.environ.get("CODEX_HOME", "~/.codex")).expanduser()
    cache = home / "plugins/cache" / entry["marketplaceName"] / entry["name"] / entry["version"]
    if any(not (cache / item["path"]).is_file() or digest((cache / item["path"]).read_bytes()) != item["sha256"]
           for item in snapshot["files"]):
        raise ValueError("Installed plugin differs from --plugin source; reload it before an installed evaluation")
    return {"id": entry["pluginId"], "version": entry["version"], "path": str(cache)}


def git_output(path, *args):
    try:
        result = subprocess.run(["git", "-C", str(path), *args], capture_output=True, timeout=15)
        return result.stdout.decode("utf-8") if result.returncode == 0 else None
    except (OSError, subprocess.TimeoutExpired, UnicodeError):
        return None


def snapshot_plugin(source, destination):
    """Copy working-tree contents, preserving the plugin's relative reference paths."""
    tracked = git_output(source, "ls-files", "--cached", "--others", "--exclude-standard", "-z")
    if tracked is not None:
        candidates = [source / p for p in set(tracked.split("\0")) if p]
    else:
        candidates = list(source.rglob("*"))
    excluded = {".git", ".agents", ".codex", "__pycache__", ".venv", "node_modules", ".pytest_cache"}
    manifest = []
    for path in sorted(candidates):
        rel = path.relative_to(source)
        if any(part in excluded for part in rel.parts) or not path.is_file():
            continue
        if path.name.startswith(".env") or path.suffix in {".pem", ".key", ".pyc"}:
            continue
        if not path.resolve().is_relative_to(source):
            raise ValueError(f"Plugin symlink escapes source directory: {rel}")
        content = path.read_bytes()
        target = destination / rel
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_bytes(content)
        target.chmod(path.stat().st_mode & 0o777)
        manifest.append({"path": rel.as_posix(), "sha256": digest(content)})
    if not (destination / "skills/nico/SKILL.md").is_file():
        raise ValueError("Plugin snapshot must contain skills/nico/SKILL.md")
    return {
        "source": str(source),
        "git_commit": (git_output(source, "rev-parse", "HEAD") or "").strip() or None,
        "git_status": git_output(source, "status", "--porcelain", "--", "."),
        "sha256": digest(json_bytes(manifest)),
        "files": manifest,
    }


def make_prompt(question, web_search, connection=None, site=None, plugin_root=Path("plugin")):
    if web_search == "disabled":
        sources = ("Use the supplied plugin skills and local documentation for workflow claims.\n"
                   "Do not fetch external documentation. Do not invent missing product details.")
    else:
        sources = ("You may use web search to read public, authoritative product documentation.\n"
                   "Prefer primary sources.")
    environment = (CONNECTED_ENVIRONMENT.format(connection=connection)
                   if connection else OFFLINE_ENVIRONMENT)
    if site:
        environment += "\n" + SITE_SCOPE.format(site=site)
    return PROMPT.format(environment=environment, sources=sources, plugin_root=plugin_root,
                         presentation=QUESTION_PRESENTATION,
                         skill_read_command=skill_read_command(question, plugin_root),
                         inspection_routing=inspection_routing(question, connection, site, plugin_root),
                         skills=", ".join(str(plugin_root / "skills" / name / "SKILL.md") for name in question_skills(question)),
                         context=question["context"] or "Not specified",
                         products=", ".join(question["products"]) or "Not specified",
                         question=question["question"])


def command_for(args, workspace, final_path, thread_id=None):
    command = [args.codex, "exec", "--ignore-rules",
               "--json", "--color", "never", "--skip-git-repo-check",
               "--model", args.model, "--cd", str(workspace),
               "--output-last-message", str(final_path)]
    if not args.installed:
        command.append("--ignore-user-config")
    settings = {
        "approval_policy": "never",
        "project_root_markers": [],
        "project_doc_max_bytes": 0,
        "web_search": args.web_search,
        "features.plugins": args.installed,
        "features.apps": False,
        "features.hooks": False,
        "skills.include_instructions": args.installed,
    }
    # Installed runs inherit their desktop provider/catalog and instructions.
    if args.base_url or not args.installed:
        settings["model_provider"] = "benchmark" if args.base_url else "openai"
    if args.connection:
        # A read-only filesystem with networking for the existing REST connection.
        # Do not pass --sandbox: legacy modes override named permission profiles.
        settings.update({
            "default_permissions": "nico-benchmark",
            "permissions.nico-benchmark.extends": ":read-only",
            "permissions.nico-benchmark.network.enabled": True,
        })
    else:
        command.extend(["--sandbox", "read-only"])
    if args.reasoning_effort != "default":
        settings["model_reasoning_effort"] = args.reasoning_effort
    if args.base_url:
        settings.update({
            "model_providers.benchmark.name": "Benchmark endpoint",
            "model_providers.benchmark.base_url": args.base_url,
            "model_providers.benchmark.wire_api": "responses",
            "model_providers.benchmark.requires_openai_auth": False,
        })
        if args.api_key_env:
            settings["model_providers.benchmark.env_key"] = args.api_key_env
    for key, value in settings.items():
        # These values are only TOML-compatible strings, booleans, [] and {}.
        command.extend(["-c", f"{key}={json.dumps(value)}"])
    if thread_id:
        command.extend(["resume", thread_id])
    command.append("-")
    return command


def stop_process(process):
    """Stop Codex and spawned shell processes on timeout or Ctrl-C."""
    if os.name == "posix":
        try:
            os.killpg(process.pid, signal.SIGTERM)
        except ProcessLookupError:
            return
    else:
        process.terminate()
    try:
        process.wait(timeout=3)
    except subprocess.TimeoutExpired:
        pass
    if os.name == "posix":
        try:
            os.killpg(process.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
    elif process.poll() is None:
        process.kill()
    process.wait()


def parse_events(path):
    usage = None
    thread_id = None
    completed = False
    failures = []
    event_errors = []
    malformed = 0
    messages = []
    skill_reads = []
    reader_calls = []
    other_commands = []
    with path.open(encoding="utf-8", errors="replace") as stream:
        for line in stream:
            try:
                event = json.loads(line)
                if not isinstance(event, dict):
                    raise ValueError("Event is not an object")
            except ValueError:
                malformed += 1
                continue
            kind = event.get("type")
            item = event.get("item", {})
            if kind == "item.completed" and item.get("type") == "command_execution":
                command = item.get("command", "")
                # Observed execution signals, not an answer-correctness verdict.
                if re.search(r"\b(cat|sed|head|read_text)\b", command):
                    skill_reads.extend(re.findall(r"skills/([a-z-]+)/SKILL\.md", command))
                readers = re.findall(r"\b(?:python[0-9.]*)\s+[\"']?[^\s\"']*/?(nico_read|launchlayer_read|vmaas_read)\.py\b", command)
                if readers:
                    try:
                        evidence = json.loads(item.get("aggregated_output", ""))
                    except ValueError:
                        evidence = None
                    observed = isinstance(evidence, dict) and "data" in evidence and (
                        isinstance(evidence.get("observation"), dict) or "observed_at" in evidence)
                    reader_calls.append({"readers": readers, "command": command,
                                         "exit_code": item.get("exit_code"),
                                         "evidence_observed": observed,
                                         "complete": evidence.get("complete") if observed else None,
                                         "error": evidence.get("error") if observed else None})
                else:
                    other_commands.append(command)
            if kind == "item.completed" and event.get("item", {}).get("type") == "agent_message":
                messages.append(event["item"].get("text", ""))
            elif kind == "thread.started":
                thread_id = event.get("thread_id")
            elif kind == "turn.completed":
                completed = True
                usage = event.get("usage")
            elif kind == "turn.failed":
                failures.append(event.get("error", "Codex turn failed"))
            elif kind == "error":
                event_errors.append(event.get("message", event))
    return {"usage": usage, "thread_id": thread_id, "turn_completed": completed,
            "turn_failures": failures, "event_errors": event_errors,
            "malformed_event_lines": malformed, "agent_messages": messages,
            "behavior": {"observed_shell_skill_reads": sorted(set(skill_reads)),
                         "reader_calls": reader_calls, "other_commands": other_commands,
                         "answer_grounding": "requires review of answer against successful reader output",
                         "skill_loading_note": "Shell reads only; native skill injection requires session/UI evidence."}}


def run_question(args, result, output, snapshot, shared_workspace=None, thread_id=None):
    artifact_dir = output / result["artifacts"]
    artifact_dir.mkdir(parents=True)
    if args.installed:
        prompt = question_prompt(result["question"], args.connection, args.site,
                                 invocation=args.invocation, plugin_root=result["installed_plugin_path"])
        if thread_id is None:
            prompt = CONVERSATION_SETUP.format(
                connection=args.connection, site=f", NICo site {args.site}" if args.site else "",
                sources="Do not fetch external documentation." if args.web_search == "disabled" else "Use primary public sources when needed.",
                question=prompt)
    else:
        prompt = make_prompt(result["question"], args.web_search, args.connection, args.site,
                             plugin_root=snapshot.resolve())
    (artifact_dir / "prompt.md").write_text(prompt, encoding="utf-8")
    result["prompt_sha256"] = digest(prompt.encode())
    final_path = artifact_dir / "answer.md"
    with nullcontext(None) if shared_workspace else tempfile.TemporaryDirectory(prefix="nico-benchmark-") as tmp:
        workspace = shared_workspace or Path(tmp) / "workspace"
        if shared_workspace is None:
            workspace.mkdir()
            (workspace / "plugin").symlink_to(snapshot, target_is_directory=True)
        result["workspace"] = str(workspace)
        result["resumed_from"] = thread_id
        command = command_for(args, workspace, final_path, thread_id)
        save_json(artifact_dir / "command.json", command)
        if args.dry_run:
            result["status"] = "dry_run"
            return
        result["started_at"] = utc_now()
        started = time.monotonic()
        process = None
        with (artifact_dir / "events.jsonl").open("wb") as stdout, (artifact_dir / "stderr.log").open("wb") as stderr:
            try:
                # Do not inherit an enclosing Codex desktop session's tool routing or permissions.
                child_env = os.environ.copy()
                for key in ("CODEX_THREAD_ID", "CODEX_SESSION_ID", "CODEX_APP_TOOLS_PIPE_PATH",
                            "CODEX_PERMISSION_PROFILE", "OPENAI_BASE_URL"):
                    if key != args.api_key_env:
                        child_env.pop(key, None)
                process = subprocess.Popen(command, stdin=subprocess.PIPE, stdout=stdout, stderr=stderr, env=child_env, cwd=workspace,
                                           start_new_session=(os.name == "posix"))
                process.communicate(input=prompt.encode(), timeout=args.timeout)
                result["exit_code"] = process.returncode
            except subprocess.TimeoutExpired:
                stop_process(process)
                result.update(status="timeout", error=f"Exceeded {args.timeout:g} seconds")
            except KeyboardInterrupt:
                if process is not None:
                    stop_process(process)
                result.update(status="interrupted", error="Interrupted by user")
            except OSError as exc:
                result.update(status="error", error=str(exc))
        result["duration_seconds"] = round(time.monotonic() - started, 3)
        result["finished_at"] = utc_now()
        events = parse_events(artifact_dir / "events.jsonl")
        result["usage"] = events["usage"]
        result["thread_id"] = events["thread_id"]
        messages = events.pop("agent_messages")
        result["event_summary"] = events
        answer = final_path.read_text(encoding="utf-8", errors="replace").strip() if final_path.exists() else ""
        # CLI agent_message events include commentary and the final answer.
        # Remove only the final matching event; preserve earlier identical text.
        if messages and messages[-1].strip() == answer:
            messages.pop()
        result["commentary"] = messages
        result["commentary_words"] = sum(len(message.split()) for message in messages)
        save_text(artifact_dir / "commentary.md", "\n\n---\n\n".join(messages) + "\n")
        result["answer_markdown"] = answer or None
        result["answer_words"] = len(answer.split()) if answer else None
        if result["status"] == "pending":
            if result["exit_code"] != 0:
                result.update(status="error", error=f"Codex exited with code {result['exit_code']}; see stderr.log")
            elif events["turn_failures"]:
                result.update(status="error", error=json.dumps(events["turn_failures"], ensure_ascii=False))
            elif not events["turn_completed"]:
                result.update(status="error", error="No turn.completed event; see events.jsonl and stderr.log")
            elif not answer:
                result.update(status="error", error="Codex returned no final answer")
            else:
                result["status"] = "ok"
        if args.conversation and result["status"] == "ok" and (
                not result["thread_id"] or thread_id and result["thread_id"] != thread_id):
            result.update(status="error", error="Conversation session identity is missing or changed")


def render_answers(results):
    lines = ["# NICo benchmark answers", ""]
    for result in results:
        q = result["question"]
        lines.extend([f"## {q['id']}", "", f"**Persona:** {q['persona']}", ""])
        if q["context"]:
            lines.extend([f"**Context:** {q['context']}", ""])
        if q["products"]:
            lines.extend([f"**Products:** {', '.join(q['products'])}", ""])
        lines.extend([f"**Question:** {q['question']}", "", f"**Status:** {result['status']}", ""])
        if result["error"]:
            lines.extend([f"**Run error:** {result['error']}", ""])
        answer = result["answer_markdown"] or "_No answer captured._"
        # Keep raw answers unchanged; make local citations usable in retained reports.
        if result.get("workspace"):
            answer = answer.replace(result["workspace"] + "/plugin/", "plugin/")
        if result.get("installed_plugin_path"):
            answer = answer.replace(result["installed_plugin_path"] + "/", "plugin/")
        # Codex's :line suffix is not a filename in ordinary Markdown viewers.
        answer = re.sub(r"(\]\(<?plugin/[^)\n]+?):\d+(?::\d+)?(>?\))", r"\1\2", answer)
        lines.extend([answer, "", "---", ""])
    return "\n".join(lines)


def save_reports(output, data):
    save_json(output / "results.json", data)
    answers = render_answers(data["results"])
    save_text(output / "answers.md", answers)
    run = data["run"]
    backend = run["base_url"] or (
        "inherited from the selected CODEX_HOME" if run.get("installed")
        else "Codex built-in OpenAI provider")
    session_mode = ("All turns resume one Codex session." if run.get("conversation")
                    else "Each question uses a fresh Codex session.")
    skill_mode = (f"Installed skills; invocation: `{run.get('invocation', 'picker-text')}`. "
                  "This is a CLI rehearsal, not desktop rendering verification."
                  if run.get("installed") else "Each session uses the same plugin snapshot.")
    lines = ["# NICo benchmark review", "", f"- Label: {run['label']}",
             f"- Model: `{run['model']}`; reasoning: `{run['reasoning_effort']}`",
             f"- Backend: `{backend}`",
             f"- Codex: `{run['codex_version']}`",
             f"- Environment: `{run['environment']}`; connection: `{run['connection'] or 'none'}`",
             f"- NICo site scope: `{run.get('site') or 'connection-wide'}`",
             f"- Started: {run['started_at']}; state: **{run['status']}**",
             f"- Plugin SHA-256: `{run['plugin']['sha256']}`",
             f"- Question set SHA-256: `{run['questions_sha256']}`",
             f"- Prompt version: {PROMPT_VERSION}; web search: `{run['web_search']}`", "",
             f"{session_mode} {skill_mode}",
             "Answers are preserved as returned by the model. Status measures execution, not correctness.", "",
             "Answer words are approximate whitespace counts of the raw final Markdown, including markup and links.",
             "They measure length, not STE compliance. Output tokens can include reasoning and tool activity.", "",
             "| Question | Status | Answer words | Commentary words | Seconds | Input tokens | Cached input | Output tokens | Artifacts |",
             "| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | --- |"]
    for result in data["results"]:
        usage = result["usage"] or {}
        tokens = [str(usage.get(k, "—")) for k in ("input_tokens", "cached_input_tokens", "output_tokens")]
        lines.append(f"| {result['question']['id']} | {result['status']} | "
                     f"{result['answer_words'] if result['answer_words'] is not None else '—'} | "
                     f"{result['commentary_words'] if result['commentary_words'] is not None else '—'} | "
                     f"{result['duration_seconds'] if result['duration_seconds'] is not None else '—'} | "
                     + " | ".join(tokens) + f" | [Trace]({result['artifacts']}/events.jsonl) |")
    lines.extend(["", "For human review, check correctness, essential coverage, source quality, brevity,",
                  "clear commentary, and whether live examples help answer the question.",
                  "Short answers must still state prerequisites, completion checks, and material evidence limits.",
                  "Word counts and execution status do not establish STE compliance or answer quality.", "", "---", "",
                  answers])
    save_text(output / "report.md", "\n".join(lines))


def parser():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.ArgumentDefaultsHelpFormatter)
    p.add_argument("--questions", type=Path, help="Question suite; defaults to the selected plugin catalog")
    p.add_argument("--plugin", type=Path,
                   default=PLUGIN_ROOT,
                   help="DSX plugin source directory to evaluate")
    p.add_argument("--output", type=Path, help="New run directory; existing directories are never overwritten")
    p.add_argument("--label", default="baseline", help="Human-readable run label")
    p.add_argument("--connection", help="Saved deployment connection for product-specific live reads; omitted means offline")
    p.add_argument("--site", help="NICo site name or ID to scope live examples; requires --connection")
    p.add_argument("--installed", action="store_true",
                   help="Test automatic installed-plugin discovery in fresh sessions; requires --connection")
    p.add_argument("--conversation", action="store_true",
                   help="Use the matching installed plugin and resume one session, including question followups; requires --connection")
    p.add_argument("--invocation", choices=("implicit", "explicit", "picker-text"), default="picker-text",
                   help="Installed runs: automatic discovery, explicit skill mentions, or exact picker text (default); CLI cannot reproduce visualization transport")
    p.add_argument("--model", default="gpt-6-astra", help="Exact Codex/backend model ID")
    p.add_argument("--reasoning-effort", choices=EFFORTS, default="ultra", help="default omits the reasoning override")
    p.add_argument("--base-url", help="Custom OpenAI Responses-compatible API base URL (usually ends /v1)")
    p.add_argument("--api-key-env", help="Environment variable holding the custom backend key; never the key itself")
    p.add_argument("--web-search", choices=("disabled", "cached", "live"), default="disabled",
                   help="disabled uses only the plugin snapshot's local documentation")
    p.add_argument("--timeout", type=float, default=900, help="Maximum seconds per question")
    p.add_argument("--only", action="append", default=[], metavar="ID", help="Select a question ID; repeatable")
    p.add_argument("--codex", default="codex", help="Codex CLI executable")
    p.add_argument("--dry-run", action="store_true", help="Write snapshots, prompts and commands without model calls")
    p.add_argument("--list", action="store_true", help="List questions and exit")
    return p


def main(argv=None):
    p = parser()
    args = p.parse_args(argv)
    try:
        args.installed = args.installed or args.conversation
        args.plugin = args.plugin.expanduser().resolve()
        args.questions = args.questions or args.plugin / CATALOG
        suite = read_questions(args.questions)
        if args.list:
            for q in suite["questions"]:
                print(f"{q['id']}: {q['question']}")
            return 0
        unknown = set(args.only) - {q["id"] for q in suite["questions"]}
        if unknown:
            raise ValueError("Unknown --only ID(s): " + ", ".join(sorted(unknown)))
        selected = [q for q in suite["questions"] if not args.only or q["id"] in args.only]
        if args.installed and not args.connection:
            raise ValueError("--installed/--conversation requires --connection")
        if args.conversation:
            selected = conversation_questions(selected)
        if not math.isfinite(args.timeout) or args.timeout <= 0:
            raise ValueError("--timeout must be a positive finite number")
        if args.connection and not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.-]*", args.connection):
            raise ValueError("--connection must be a saved connection name using letters, digits, _, . or -")
        if args.site is not None:
            if not args.connection:
                raise ValueError("--site requires --connection")
            if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.-]{0,199}", args.site):
                raise ValueError("--site must be a site name or ID using letters, digits, _, . or -")
        if args.base_url:
            url = urlsplit(args.base_url)
            if url.scheme not in {"http", "https"} or not url.hostname or url.username or url.password or url.query or url.fragment:
                raise ValueError("--base-url must be an HTTP(S) URL without credentials, query or fragment")
        if args.api_key_env:
            if not args.base_url:
                raise ValueError("--api-key-env requires --base-url")
            if not re.fullmatch(r"[A-Za-z_][A-Za-z0-9_]*", args.api_key_env):
                raise ValueError("--api-key-env must be an environment variable name")
            if not args.dry_run and not os.environ.get(args.api_key_env):
                raise ValueError(f"Environment variable {args.api_key_env} is empty or unset")
        source = args.plugin.expanduser().resolve()
        if not (source / "skills/nico/SKILL.md").is_file():
            raise ValueError(f"No skills/nico/SKILL.md in plugin directory: {source}")
        resolved_codex = shutil.which(args.codex)
        if not resolved_codex:
            raise ValueError(f"Codex executable not found: {args.codex}")
        args.codex = resolved_codex
        version = subprocess.run([args.codex, "--version"], capture_output=True, text=True, timeout=15)
        if version.returncode:
            raise ValueError("Could not read Codex version: " + version.stderr.strip())
        stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%S.%fZ")
        safe_label = re.sub(r"[^A-Za-z0-9_-]+", "-", args.label).strip("-") or "run"
        state = Path(os.environ.get("XDG_STATE_HOME", "~/.local/state")).expanduser()
        output = (args.output or state / "dsx-codex-plugin/evals" / f"{stamp}-{safe_label}").expanduser().resolve()
        if output.is_relative_to(source):
            raise ValueError("--output must be outside the plugin source directory")
        output.mkdir(parents=True, exist_ok=False)
        snapshot = output / "plugin"
        plugin = snapshot_plugin(source, snapshot)
        installation = installed_plugin(args, plugin) if args.installed else None
        save_json(output / "questions.json", suite)
        shutil.copyfile(__file__, output / "runner.py")
        shutil.copyfile(sys.modules["dsx_demo"].__file__, output / "demo-helper.py")
        run = {
            "label": args.label, "started_at": utc_now(), "finished_at": None,
            "status": "running", "model": args.model, "reasoning_effort": args.reasoning_effort,
            "base_url": args.base_url, "api_key_env": args.api_key_env,
            "web_search": args.web_search, "timeout_seconds": args.timeout,
            "environment": "connected-read-only" if args.connection else "documentation-only",
            "connection": args.connection,
            "site": args.site,
            "conversation": args.conversation, "installed": args.installed, "installation": installation,
            "invocation": args.invocation if args.installed else "source",
            "codex_version": version.stdout.strip(), "python_version": sys.version.split()[0],
            "prompt_version": PROMPT_VERSION,
            "prompt_template_sha256": digest((PROMPT + OFFLINE_ENVIRONMENT + CONNECTED_ENVIRONMENT + SITE_SCOPE + CONVERSATION_SETUP + QUESTION_SCOPE).encode()),
            "runner_sha256": digest(Path(__file__).read_bytes()),
            "demo_helper_sha256": digest(Path(sys.modules["dsx_demo"].__file__).read_bytes()),
            "questions_sha256": digest(json_bytes(suite)),
            "selected_ids": [q["id"] for q in selected], "plugin": plugin,
            "skill_loading": ("automatic installed catalog; " + args.invocation + " request" if args.installed
                              else "explicit product-scoped SKILL.md; host skill catalog disabled"),
        }
        results = [{"question": q, "skills": None if args.installed else question_skills(q), "question_sha256": digest(json_bytes(q)), "status": "pending",
                    "installed_plugin_path": installation["path"] if installation else None,
                    "answer_markdown": None, "answer_words": None, "commentary": [], "commentary_words": None,
                    "error": None, "usage": None,
                    "started_at": None, "finished_at": None, "duration_seconds": None,
                    "exit_code": None, "thread_id": None, "prompt_sha256": None,
                    "event_summary": None, "workspace": None, "artifacts": f"questions/{q['id']}"} for q in selected]
        data = {"schema_version": SCHEMA_VERSION, "run": run, "results": results}
        save_reports(output, data)
        print(f"Run directory: {output}", flush=True)
        try:
            with tempfile.TemporaryDirectory(prefix="nico-conversation-") as tmp:
                workspace = Path(tmp) if args.conversation else None
                thread_id = None
                for index, result in enumerate(results, 1):
                    print(f"[{index}/{len(results)}] {result['question']['id']} ...", flush=True)
                    run_question(args, result, output, snapshot, workspace, thread_id)
                    save_reports(output, data)
                    print(f"  {result['status']} ({result['duration_seconds']} seconds)", flush=True)
                    if args.conversation:
                        if result["status"] not in ("ok", "dry_run"):
                            for remaining in results[index:]:
                                remaining.update(status="skipped", error="Prior conversation turn failed; session was not restarted")
                            break
                        thread_id = result["thread_id"] or "DRY-RUN-SESSION-ID"
                    if result["status"] == "interrupted":
                        break
        except KeyboardInterrupt:
            run["status"] = "interrupted"
        finally:
            statuses = {r["status"] for r in results}
            if "interrupted" in statuses or "pending" in statuses or run["status"] == "interrupted":
                run["status"] = "interrupted"
            elif statuses == {"dry_run"}:
                run["status"] = "dry_run"
            elif statuses == {"ok"}:
                run["status"] = "complete"
            else:
                run["status"] = "failed"
            run["finished_at"] = utc_now()
            save_reports(output, data)
        print(f"Review: {output / 'report.md'}", flush=True)
        return 130 if run["status"] == "interrupted" else (1 if run["status"] == "failed" else 0)
    except (ValueError, OSError, subprocess.SubprocessError) as exc:
        print(f"Error: {exc}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
