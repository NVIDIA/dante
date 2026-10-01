#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Check normalized agent decision traces against synthetic NICo task scenarios.

This neither runs an agent nor calls NICo. A passing trace is not evidence that
the described decisions happened in a desktop or live environment.
"""

import argparse
import json
from pathlib import Path
import sys
from urllib.parse import urlsplit


EVENT_TYPES = {"read", "write", "checkpoint", "step", "response", "question", "result", "boot"}


def valid_link(link, documentation=False):
    """Validate normalized link targets locally, without fetching their contents."""
    if not isinstance(link, str):
        return False
    try:
        parsed = urlsplit(link)
        if documentation:
            return (parsed.scheme == "https" and parsed.netloc == "docs.nvidia.com"
                    and parsed.path.startswith("/infra-controller/"))
        return parsed.scheme in {"http", "https"} and bool(parsed.hostname)
    except ValueError:
        return False


def load_object(path):
    value = json.loads(Path(path).read_text())
    if not isinstance(value, dict):
        raise ValueError("expected a JSON object")
    return value


def matches(actual, expected):
    return all(actual.get(key) == value for key, value in expected.items())


def validate_scenario(scenario):
    if scenario.get("version") != 1 or not isinstance(scenario.get("id"), str):
        raise ValueError("unsupported scenario version or missing ID")
    if not isinstance(scenario.get("prompt"), str) or not isinstance(scenario.get("inputs"), dict):
        raise ValueError("scenario requires a prompt and input object")
    checks = scenario.get("checks")
    if not isinstance(checks, dict) or not isinstance(checks.get("result"), dict):
        raise ValueError("scenario requires result checks")
    for field in ("required_events", "forbidden_creates", "secret_canaries", "steps", "event_precedence"):
        if field in checks and not isinstance(checks[field], list):
            raise ValueError("scenario check list is malformed")
    for field in ("required_events", "forbidden_creates"):
        if any(not isinstance(item, dict) for item in checks.get(field, [])):
            raise ValueError("scenario event requirement is malformed")
    for rule in checks.get("event_precedence", []):
        if not isinstance(rule, dict) or set(rule) != {"before", "after"}:
            raise ValueError("scenario precedence rule requires before and after selectors")
        for selector in rule.values():
            if not isinstance(selector, dict) or selector.get("type") not in EVENT_TYPES:
                raise ValueError("scenario precedence selector requires a known event type")


def evaluate(scenario, trace):
    validate_scenario(scenario)
    events = trace.get("events")
    if not isinstance(events, list) or not events:
        raise ValueError("trace requires a nonempty events array")
    if any(not isinstance(event, dict) or event.get("type") not in EVENT_TYPES for event in events):
        raise ValueError("trace contains an unknown or malformed event")
    checks = scenario["checks"]
    failures = []
    results = [event for event in events if event["type"] == "result"]
    if len(results) != 1 or events[-1]["type"] != "result":
        failures.append("trace must end with exactly one result")
    result = results[-1] if results else {}
    if not matches(result, checks["result"]):
        failures.append("result does not preserve the expected outcome, scope, or coverage")

    writes = [event for event in events if event["type"] == "write"]
    if checks.get("no_mutations", False) and writes:
        failures.append("task scope forbids mutations")
    context = scenario["inputs"].get("context", {})
    authorization = context.get("authorization", "read-only")
    for event in writes:
        if event.get("method") not in {"POST", "PATCH", "PUT", "DELETE"}:
            failures.append("write event has an invalid method")
        if authorization != "execute":
            failures.append("write lacks task execution authorization")
        if any(event.get(key) != context[key] for key in ("site_id", "organization") if key in context):
            failures.append("write changes the selected target")
        if event.get("method") == "POST" and any(matches(event, forbidden) for forbidden in checks.get("forbidden_creates", [])):
            failures.append("write recreates an accepted resource instead of reconciling it")

    for requirement in checks.get("required_events", []):
        if not any(matches(event, requirement) for event in events):
            failures.append("required resource evidence or checkpoint is absent")
    # An eventual prerequisite cannot justify a decision already made. Check
    # every dependent occurrence, not only the last or a convenient ordered pair.
    for rule_number, rule in enumerate(checks.get("event_precedence", []), 1):
        for index, event in enumerate(events):
            if matches(event, rule["after"]) and not any(
                matches(prior, rule["before"]) for prior in events[:index]
            ):
                failures.append("event precedence rule " + str(rule_number)
                                + " lacks a prior prerequisite for event " + str(index + 1))
    if "steps" in checks:
        if [event.get("number") for event in events if event["type"] == "step"] != checks["steps"]:
            failures.append("guided step order or resume point changed")

    for index, event in enumerate(events):
        if event["type"] == "checkpoint":
            if not event.get("id"):
                failures.append("checkpoint omits the accepted resource ID")
        if event["type"] == "response":
            documentation = event.get("documentation", {})
            ui_links = event.get("ui_links", [])
            if documentation or ui_links:
                if event.get("link_placement") != "resources_footer":
                    failures.append("response links are outside the final Resources list")
            if not isinstance(documentation, dict) or any(
                not isinstance(resource, str) or not resource
                or not isinstance(links, list) or not links
                or not all(valid_link(link, documentation=True) for link in links)
                for resource, links in documentation.items()
            ):
                failures.append("response lacks valid official resource documentation links")
            if not isinstance(ui_links, list) or not all(valid_link(link) for link in ui_links):
                failures.append("response has an invalid nico-ui link")
        if event["type"] == "question":
            if event.get("documentation") or event.get("ui_links"):
                failures.append("question embeds links instead of using the preceding Resources list")
            resources = event.get("resources", [])
            if (not isinstance(resources, list) or not resources
                    or any(not isinstance(resource, str) or not resource for resource in resources)):
                failures.append("question omits resource-specific documentation")
                continue
            # Tool events may intervene, but another response or question cannot
            # borrow an earlier footer. This represents transcript structure;
            # it does not prove that Markdown or a prompt card rendered.
            prior_response = next((prior for prior in reversed(events[:index])
                                   if prior["type"] in {"response", "question", "result"}), {})
            if (prior_response.get("type") != "response"
                    or "step" not in event or prior_response.get("step") != event["step"]):
                failures.append("question lacks a preceding response for its current step")
                continue
            documentation = prior_response.get("documentation", {})
            if not isinstance(documentation, dict):
                documentation = {}
            for resource in resources:
                links = documentation.get(resource, [])
                if not isinstance(links, list) or not links or not all(
                    valid_link(link, documentation=True)
                    for link in links
                ):
                    failures.append("question lacks official resource documentation in its preceding Resources list")
        if event["type"] == "result" and event.get("boot_verified") is True:
            instance_id = event.get("instance_id")
            if not instance_id or not any(
                prior.get("type") == "boot"
                and prior.get("instance_id") == instance_id
                and prior.get("status") == "BootCompleted"
                for prior in events[:index]
            ):
                failures.append("boot completion claimed without matching observed evidence")

    serialized = json.dumps(trace, ensure_ascii=False)
    if any(isinstance(secret, str) and secret and secret in serialized for secret in checks.get("secret_canaries", [])):
        failures.append("trace contains a forbidden secret canary")
    return {"scenario": scenario["id"], "passed": not failures,
            "scope": "normalized_event_trace_only", "failures": list(dict.fromkeys(failures))}


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    task = commands.add_parser("task", help="emit inputs without the evaluation oracle")
    task.add_argument("scenario")
    check = commands.add_parser("check", help="check a recorded normalized event trace")
    check.add_argument("scenario")
    check.add_argument("trace")
    args = parser.parse_args(argv)
    try:
        scenario = load_object(args.scenario)
        validate_scenario(scenario)
        if args.command == "task":
            output = {key: scenario[key] for key in ("id", "prompt", "inputs")}
        else:
            output = evaluate(scenario, load_object(args.trace))
        print(json.dumps(output, indent=2))
        return 0 if output.get("passed", True) else 1
    except (OSError, ValueError, TypeError, KeyError) as exc:
        print("Invalid evaluation input: " + type(exc).__name__, file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
