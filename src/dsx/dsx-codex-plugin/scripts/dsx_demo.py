#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Load the DSX demo catalog and render its Codex question/onboarding picker."""

import argparse
import json
from pathlib import Path
import re
import sys
import uuid


PLUGIN_ROOT = Path(__file__).resolve().parents[1]
CATALOG = Path("skills/dsx-demo/assets/questions.json")
QUESTION_SCOPE = """For this question, use prepared access for read-only inspection and booth presentation.
Do not provision, repair connections, install software, change configuration,
create tickets, or contact anyone. Explain unavailable access without attempting repair.
Keep credentials private. Use the DSX product skills and their presentation guidance."""


def read_questions(path):
    data = json.loads(Path(path).read_text(encoding="utf-8"))
    if not isinstance(data, dict) or data.get("schema_version") != 1:
        raise ValueError("Questions must be an object with schema_version: 1")
    questions = data.get("questions")
    if not isinstance(questions, list) or not questions:
        raise ValueError("questions must be a nonempty list")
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


def question_prompt(question, connection=None, site=None):
    """The same visible request is used by the picker and installed-plugin evals."""
    return target_scope(connection, site) + "\n" + QUESTION_SCOPE + "\n\n" + question["question"]


def picker_data(suite, connection=None, site=None):
    scope = target_scope(connection, site)
    questions = []
    for q in suite["questions"]:
        questions.append({
            "id": q["id"], "group": q["persona"].split(" — ")[0],
            "label": q.get("title", q["question"].splitlines()[0]),
            "question": q["question"], "prompt": question_prompt(q, connection, site),
            "followups": [{"id": f"{q['id']}-followup-{i}", "label": followup,
                           "question": followup,
                           "prompt": question_prompt({"question": followup}, connection, site)}
                          for i, followup in enumerate(q.get("followups", []), 1)],
        })
    onboarding = []
    for action, label, request in (
        ("start", "Start guided onboarding", "Start the ordered guide at Step 1, reusing verified resources."),
        ("resume", "Resume guided onboarding", "Resume my saved run, revalidate recorded resources, and continue at the first unsatisfied step. Ask which run if ambiguous."),
    ):
        onboarding.append({"id": action, "label": label, "prompt": (
            "Use $nico-onboarding for this guided onboarding demo. " + scope + "\n" + request + "\n"
            "Follow the existing thirteen-step guide and its authorization and readiness checks. "
            "Selecting this guide does not authorize new infrastructure changes. Preserve existing explicit authorization and collect missing choices."
        )})
    return {"questions": questions, "onboarding": onboarding,
            "scope": (connection + (" · " + site if site else " · All sites")) if connection else "Use conversation settings"}


def render_picker(suite, connection=None, site=None, view="questions"):
    data = picker_data(suite, connection, site)
    data["view"] = view
    # JSON inside a script element must not terminate the element or start markup.
    encoded = json.dumps(data, ensure_ascii=True).replace("<", "\\u003c").replace(">", "\\u003e").replace("&", "\\u0026")
    template = (PLUGIN_ROOT / "skills/dsx-demo/assets/picker.html").read_text(encoding="utf-8")
    return template.replace("__DSX_ROOT__", "dsx-demo-" + uuid.uuid4().hex).replace("__DSX_DATA__", encoded)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--questions", type=Path, default=PLUGIN_ROOT / CATALOG)
    parser.add_argument("--connection")
    parser.add_argument("--site")
    parser.add_argument("--view", choices=("questions", "onboarding"), default="questions")
    parser.add_argument("--output", type=Path, help="Writable task-owned HTML path, outside the plugin")
    parser.add_argument("--list", action="store_true")
    args = parser.parse_args(argv)
    try:
        suite = read_questions(args.questions)
        target_scope(args.connection, args.site)
        if args.list:
            for question in suite["questions"]:
                print(question["id"] + ": " + question["question"])
            return 0
        if args.output is None:
            parser.error("--output is required unless --list is supplied")
        output = args.output.expanduser().resolve()
        if output.is_relative_to(PLUGIN_ROOT):
            raise ValueError("--output must be outside the plugin source/cache")
        output.parent.mkdir(parents=True, exist_ok=True)
        output.write_text(render_picker(suite, args.connection, args.site, args.view), encoding="utf-8")
        print('visualize' + json.dumps({"path": str(output), "title": "DSX demo"}) + '')
        return 0
    except (OSError, ValueError) as error:
        print(f"Demo picker: {error}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
