#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Prepare the DSX question picker before a Codex conversation starts."""

import argparse
import json
from pathlib import Path
import re
import shlex
import sys
import uuid


PLUGIN_ROOT = Path(__file__).resolve().parents[1]
CATALOG = Path("skills/dsx-demo/assets/questions.json")
PRODUCT_SKILLS = ("nico", "launchlayer", "vmaas", "rms")
QUESTION_SKILLS = PRODUCT_SKILLS + ("nico-health",)
QUESTION_INSPECTIONS = ("tenants", "network", "capacity", "vms", "quotas", "ingestion",
                        "maintenance", "bringup", "health", "failures")
QUESTION_PRESENTATION = """Return exactly two parts:
1. Main answer: start with the report's workflow bullets, preserving their meaning
and embedded public-documentation Markdown links. No introductory sentence.
2. **Live data**: the smallest bullet list or table that covers the requested facts.
Keep live results here. End after the last result, with no recap or source footer.
Use at most 180 prose words (350 for a deep dive), plus requested table rows.
No standalone limitations or generic disclaimers. Qualify a fact inline only when
needed for accuracy. Local skill files, query mechanics and internal checks stay
out of the answer. The public documentation links belong in part 1.
Stay within the requested inventory and the selected skill's inspection scope;
product alternatives in the context do not require querying every service.
For an ordinary question, collect the focused report once, then answer. Only a
specific requested fact missing from that report justifies a targeted follow-up;
do not reread complete inventory, discover other readers or reconfirm zero counts.
Exact APIs and commands belong only in an explicit request for them."""
QUESTION_SCOPE = """For this question, use prepared access for read-only inspection and booth presentation.
Do not provision, repair connections, install software, change configuration,
create tickets, or contact anyone. Explain unavailable access without attempting repair.
Keep credentials private."""


def read_questions(path):
    data = json.loads(Path(path).read_text(encoding="utf-8"))
    if not isinstance(data, dict) or data.get("schema_version") != 1:
        raise ValueError("Questions must be an object with schema_version: 1")
    questions = data.get("questions")
    if not isinstance(questions, list) or not questions:
        raise ValueError("questions must be a nonempty list")
    followup = data.get("followup")
    if followup is not None and (not isinstance(followup, dict) or any(
        not isinstance(followup.get(key), str) or not followup[key].strip()
        for key in ("label", "question")
    )):
        raise ValueError("Shared follow-up needs a label and question")
    seen = set()
    for q in questions:
        if not isinstance(q, dict):
            raise ValueError("Each question must be an object")
        for field in ("id", "persona", "question"):
            if not isinstance(q.get(field), str) or not q[field].strip():
                raise ValueError(f"Each question needs a nonempty {field}")
        if not re.fullmatch(r"[a-z0-9][a-z0-9_-]*", q["id"]):
            raise ValueError("Invalid question id; use lowercase letters, digits, - or _")
        if q["id"] in seen:
            raise ValueError(f"Duplicate question id: {q['id']}")
        seen.add(q["id"])
        if "title" in q and (not isinstance(q["title"], str) or not q["title"].strip()):
            raise ValueError(f"{q['id']}: title must be nonempty text")
        q.setdefault("context", "")
        q.setdefault("products", [])
        if not isinstance(q["context"], str) or not isinstance(q["products"], list):
            raise ValueError(f"{q['id']}: context must be text and products a list")
        if not all(isinstance(p, str) for p in q["products"]):
            raise ValueError(f"{q['id']}: products must contain strings")
        if "skills" in q and (not isinstance(q["skills"], list) or not q["skills"] or
                              any(s not in QUESTION_SKILLS for s in q["skills"])):
            raise ValueError(f"{q['id']}: skills must name supported question skills")
        if "inspection" in q and q["inspection"] not in QUESTION_INSPECTIONS:
            raise ValueError(f"{q['id']}: inspection must name a supported question report")
        if followup is not None:
            q.setdefault("followups", [q["question"] + "\n\n" + followup["question"]])
        if not isinstance(q.get("followups", []), list) or any(
            not isinstance(item, str) or not item.strip() for item in q.get("followups", [])
        ):
            raise ValueError(f"{q['id']}: followups must be nonempty strings")
    ids = [q["id"] for q in questions]
    ids += [f"{q['id']}-followup-{i}" for q in questions
            for i, _ in enumerate(q.get("followups", []), 1)]
    if len(set(ids)) != len(ids):
        raise ValueError("Follow-up IDs collide with question IDs")
    return data


def check_access(suite, connection=None, site=None):
    """Exercise each prepared question's actual read path without a model call."""
    from dsx_inspect import Inspector
    from nico_read import Reader, ReadError, load_connection

    try:
        name, profile = load_connection(connection)
    except ReadError as error:
        return {"connection": connection, "complete": False, "checks": [
            {"question": q["id"], "topic": q.get("inspection"), "complete": False, "error": str(error)}
            for q in suite["questions"]]}
    reader = Reader(profile)
    checks = []
    for question in suite["questions"]:
        topic = question.get("inspection")
        if not topic:
            raise ValueError("Access checks require an inspection topic for every question")
        check = {"question": question["id"], "topic": topic, "complete": False}
        try:
            report = Inspector(reader, name, site).run(topic)
            check.update(complete=report["complete"], coverage=report["coverage"])
        except ReadError as error:
            check["error"] = str(error)
        checks.append(check)
    return {"connection": name, "complete": all(c["complete"] for c in checks), "checks": checks}


def target_scope(connection=None, site=None):
    if connection is not None and not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.-]*", connection):
        raise ValueError("Invalid saved connection name")
    if site is not None and not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.-]{0,199}", site):
        raise ValueError("Invalid site name or ID")
    if site and not connection:
        raise ValueError("--site requires --connection")
    scope = (f"Use saved connection {connection}." if connection else
             "Use the connection already selected in this conversation; otherwise resolve the saved default or sole connection. Ask if ambiguous.")
    if site:
        scope += (f" NICo site scope: {site}. Resolve its name or ID and use site filters where supported."
                  " Relevant organization-level reads remain allowed. Preserve the actual tenant/deployment scope of LaunchLayer and VMaaS results.")
    elif connection:
        scope += " NICo scope is connection-wide."
    else:
        scope += " Preserve the conversation's selected site scope."
    return scope


def question_skills(question):
    """Select the installed product skills named by a catalog question."""
    if question.get("skills"):
        return list(dict.fromkeys(question["skills"]))
    products = " ".join(question.get("products", [])).lower()
    skills = [name for name in PRODUCT_SKILLS
              if re.search(r"\b" + name + r"\b", products)]
    return skills or ["nico"]


def skill_routing(question, plugin_root=None):
    skills = ["$" + name for name in question_skills(question)]
    names = skills[0] if len(skills) == 1 else ", ".join(skills[:-1]) + " and " + skills[-1]
    root = Path(plugin_root or PLUGIN_ROOT).resolve()
    return (f"Use {names} to answer this question.\n"
            f"Load the full skill files and shared guidance in one call: {skill_read_command(question, root)}\n"
            "Then execute their documented bundled readers before answering live-state questions. "
            "Resolve scripts from that plugin root; do not guess tools, MCP resources, or HTTP routes.")


def skill_read_command(question, plugin_root):
    root = Path(plugin_root).resolve()
    paths = [root / "skills" / name / "SKILL.md" for name in question_skills(question)]
    paths.append(root / "skills/nico/references/response-presentation.md")
    return "cat " + " ".join(shlex.quote(str(path)) for path in paths)


def inspection_routing(question, connection=None, site=None, plugin_root=None):
    """Prepared picker questions already know their report; avoid model-side routing."""
    topic = question.get("inspection")
    if not topic or not connection:
        return ""
    if topic not in QUESTION_INSPECTIONS:
        raise ValueError("Unsupported question inspection")
    target_scope(connection, site)
    root = Path(plugin_root or PLUGIN_ROOT).resolve()
    command = ["python3", str(root / "scripts/nico_read.py"), "--connection", connection,
               "inspect", topic]
    if site:
        command += ["--site", site]
    return ("After loading the skills, run this report once: " + shlex.join(command) + "\n"
            "Use its workflow bullets, public documentation URLs and requested data to answer. "
            "This report handles the question's selection and joins; do not repeat those reads.\n")


def question_prompt(question, connection=None, site=None, *, invocation="picker-text", plugin_root=None):
    """The same visible request is used by the picker and installed-plugin evals."""
    if invocation == "implicit":
        routing = ""
    elif invocation == "explicit":
        routing = "Use " + ", ".join("$" + s for s in question_skills(question)) + " to answer this question.\n"
    elif invocation == "picker-text":
        routing = skill_routing(question, plugin_root) + "\n" + inspection_routing(question, connection, site, plugin_root)
    else:
        raise ValueError("Unknown invocation mode")
    return (target_scope(connection, site) + "\n" + routing + QUESTION_SCOPE + "\n" + QUESTION_PRESENTATION + "\n\n" + question["question"])


def picker_data(suite, connection=None, site=None):
    target_scope(connection, site)
    questions = []
    for q in suite["questions"]:
        questions.append({
            "id": q["id"], "group": q["persona"].split(" — ")[0],
            "label": q.get("title", q["question"].splitlines()[0]),
            "question": q["question"], "prompt": question_prompt(q, connection, site),
        })
    return {"questions": questions,
            "scope": (connection + (" · " + site if site else " · All sites")) if connection else "Use conversation settings"}


def saved_connections(path=None):
    """Read only connection names/default; never embed profiles or acquire auth."""
    # Lazy imports keep the recorded evaluation helper independently reusable.
    from nico_common import registry_path
    from nico_connections import load

    try:
        registry = load(Path(path) if path else registry_path())
        names = sorted(registry["connections"])
        for name in names:
            target_scope(name)
        default = registry.get("default")
        if default is not None and default not in names:
            raise ValueError("Missing default")
        return names, default
    except (OSError, ValueError, TypeError):
        raise ValueError("Cannot read saved connection names. Check the plugin connection registry.") from None


def render_picker(suite, connection=None, site=None, *, connections=None, default=None):
    names = list(connections) if connections is not None else ([connection] if connection else [])
    for name in names:
        target_scope(name)
    if len(names) != len(set(names)):
        raise ValueError("Duplicate connection name")
    if connection and connection not in names:
        raise ValueError("The selected connection is not saved")
    if default is not None and default not in names:
        raise ValueError("The default connection is not saved")
    selected = connection or default or (names[0] if len(names) == 1 else None)
    target_scope(selected, site)
    data = picker_data(suite, selected, site)
    data["connection"] = selected
    data["connections"] = [{"name": name, **picker_data(suite, name, site if name == selected else None)}
                           for name in names]
    # JSON inside a script element must not terminate the element or start markup.
    encoded = json.dumps(data, ensure_ascii=True).replace("<", "\\u003c").replace(">", "\\u003e").replace("&", "\\u0026")
    template = (PLUGIN_ROOT / "skills/dsx-demo/assets/picker.html").read_text(encoding="utf-8")
    return template.replace("__DSX_ROOT__", "dsx-demo-" + uuid.uuid4().hex).replace("__DSX_DATA__", encoded)


def prepare_workspace(workspace, connections_file=None, connection=None, site=None):
    """Bake the page and its display reference during setup/launch, without auth."""
    from codex_desktop import private_write

    workspace = Path(workspace).expanduser().resolve()
    if workspace.is_relative_to(PLUGIN_ROOT):
        raise ValueError("Demo workspace must be outside the plugin source/cache")
    output = workspace / "dsx-demo-picker.html"
    if any(c in str(output) for c in ('"', '\n', '\r')):
        raise ValueError('Demo workspace cannot contain double quotes or line breaks')
    names, default = saved_connections(connections_file)
    html = render_picker(read_questions(PLUGIN_ROOT / CATALOG), connection, site,
                         connections=names, default=default)
    reference = f'::codex-inline-vis{{path="{output}"}}'
    start, end = '<!-- dsx-demo:begin -->', '<!-- dsx-demo:end -->'
    block = (start + '\n# Prepared DSX demo\n\n'
             'When asked to show the DSX demo question picker, return this exact line alone:\n\n'
             + reference + '\n\n'
             'The page and saved connection choices are already prepared. Opening the picker '
             'requires no tool call, connection lookup, file read, HTML generation or copying. '
             'The user selects a connection inside the picker. Only a submitted question '
             'requires the relevant DSX skills and live reads. Relaunch the demo to refresh '
             'saved connection choices. These instructions apply only to showing the picker.\n'
             + end + '\n')
    instructions = workspace / 'AGENTS.md'
    original = instructions.read_text() if instructions.exists() else ''
    if start in original or end in original:
        if original.count(start) != 1 or original.count(end) != 1 or original.index(start) > original.index(end):
            raise ValueError('Cannot update the managed DSX block in workspace AGENTS.md')
        updated = re.sub(re.escape(start) + r'.*?' + re.escape(end) + r'\n?',
                         lambda _: block, original, flags=re.S)
    else:
        updated = original.rstrip() + ('\n\n' if original else '') + block
    private_write(output, html)
    if updated != original:
        private_write(instructions, updated)
    return workspace


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--questions", type=Path, default=PLUGIN_ROOT / CATALOG)
    parser.add_argument("--connection")
    parser.add_argument("--site")
    parser.add_argument("--output", type=Path, help="Writable task-owned HTML path, outside the plugin")
    parser.add_argument("--prepare-workspace", type=Path, help="Prepare HTML and workspace instructions before opening Codex")
    parser.add_argument("--connections-file", type=Path, help="Saved registry to read during preparation")
    parser.add_argument("--list", action="store_true")
    parser.add_argument("--check-access", action="store_true", help="Read every question's live dependencies; exit nonzero on incomplete coverage")
    args = parser.parse_args(argv)
    try:
        if args.prepare_workspace:
            workspace = prepare_workspace(args.prepare_workspace, args.connections_file, args.connection, args.site)
            print(f"Prepared DSX demo: {workspace}")
            return 0
        suite = read_questions(args.questions)
        target_scope(args.connection, args.site)
        if args.check_access:
            report = check_access(suite, args.connection, args.site)
            print(json.dumps(report, indent=2))
            return 0 if report["complete"] else 1
        if args.list:
            for question in suite["questions"]:
                print(question["id"] + ": " + question["question"])
            return 0
        if args.output is None:
            parser.error("--output is required unless --list or --check-access is supplied")
        output = args.output.expanduser().resolve()
        if output.is_relative_to(PLUGIN_ROOT):
            raise ValueError("--output must be outside the plugin source/cache")
        if any(character in str(output) for character in ('"', '\n', '\r')):
            raise ValueError('--output cannot contain double quotes or line breaks')
        names, default = saved_connections(args.connections_file)
        html = render_picker(suite, args.connection, args.site, connections=names, default=default)
        output.parent.mkdir(parents=True, exist_ok=True)
        output.write_text(html, encoding="utf-8")
        print(f'::codex-inline-vis{{path="{output}"}}')
        return 0
    except (OSError, ValueError) as error:
        print(f"Demo picker: {error}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
