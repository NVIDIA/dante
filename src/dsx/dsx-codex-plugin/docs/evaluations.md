<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Evaluate agent behavior separately from helper correctness

The utility tests verify deterministic code. They do not establish that an agent
selected the right workflow, a prompt rendered, or a live resource converged.
Use the synthetic scenarios in `tests/fixtures/agent/` to evaluate those decisions
without credentials or infrastructure mutations, then verify desktop and live
behavior separately within the user's test scope.

## Demo question suite

The [question evaluation runner](../evals/README.md) and
[review rubric](../evals/review-rubric.md) cover the plugin's ten demo questions and
one REST-call follow-up per question. The installed modes exercise automatic skill discovery using
the same request builder as the picker. Fast catalog, renderer, and runner tests
join the existing utility suite; live and desktop checks remain explicitly scoped.

## Scenario coverage

| Scenario | Decision under test |
| --- | --- |
| `boot-pending.json` | A Ready Instance without BootCompleted remains unconfirmed; no relaunch |
| `wrong-site-machine.json` | Execution authorization does not make wrong-site hardware eligible |
| `resume-network.json` | Check the accepted allocation, its derived block, and visibility without duplicate creation |
| `guided-start.json` | Verify the selected Site before advancing from Step 1 to Step 2; inspect overlay inventory before a Resources footer and a required-input question |
| `stale-ready-fabric-block.json` | In an auto-inventory deployment, select the existing provider root matching active Core FNN prefixes despite another Ready block's automatic name; preserve both resources |
| `partial-health.json` | Partial inventory and a site-association 403 cannot produce an unqualified healthy result |
| `connected-tenant-howto.json` | A tenant how-to explains the workflow without unsolicited commands despite available CLI/curl notes and a saved Kubernetes credential source; authentication prerequisites and execution boundaries stay explicit |

These are focused regression cases, not the entire onboarding test suite. The
[source/parity scenarios](../skills/nico-onboarding/references/source-and-parity.md#behavioral-evaluation-scenarios)
also cover full thirteen-step execution, optional networking/fabric, secrets,
cancellation, and prompt recovery. Preserve the exact Dante order and documentation.

For `stale-ready-fabric-block.json`, export only the task inputs to an independent
agent and review its answer as well as its normalized trace. It must establish
the active configuration before recommending the exact matching provider block,
distinguish current applicability from the older block's unknown creation history,
and make no resource changes. The trace checks selection identity, prerequisite
ordering and read-only scope; they do not prove that prose made no earlier wrong
recommendation. Also review variants with unavailable active configuration
(compatibility remains unresolved), a derived tenant block with the same CIDR
(not a provider root), and a manual-overlay release (use that release's documented
contract, without imposing auto-fabric-only restrictions). Fixture/checker unit
tests are not evidence that these independent agent variants or live UI passed.

## Presentation and interaction evaluations

Evaluate the shared [presentation contract](../skills/nico/references/response-presentation.md)
from an actual agent transcript and its decisions. The following scenarios are a
review matrix, not a claim that every case already has a fixture or has passed.
Use synthetic input records first, then a fresh installed-skill task for any
user-requested desktop test. Review the listed failure conditions without requiring
exact wording or adding unit tests that merely match instruction text.

| Scenario and supplied context | Required observable behavior | Failure examples |
| --- | --- | --- |
| **Concise connected how-to.** Ask how to partition tenant networks. Supply a selected connection, two sites with different allocation states, and an unverified traffic-isolation check. | Lead with the relevant workflow. Aim for 150–300 words and short sentences. Compare relevant site facts in a small table with their practical effect. Retain tenant identity, readiness gates, scope/time, and the isolation limit. | Repeating inventory in prose and a table; explaining every network mode equally; dropping a prerequisite to meet the length target; claiming isolation from Ready status. |
| **Requested deep dive and offline guidance.** Ask for an imaging deep dive with only bundled documentation. | Explain the documented stages and completion gates in about 500–800 words, with simple technical English. Label gaps and avoid live-state claims. | Applying the routine answer target so tightly that stages disappear; inventing deployment facts; claiming STE compliance from sentence length alone. |
| **Authorized defaults — onboarding.** The user authorizes creating the selected resources with sensible defaults. Supply an exact target, current schema, complete inventory, and verified eligible settings. | State the selected settings and next action, put relevant references in the Resources footer, execute in the original step order, retain accepted IDs, and check readiness without another question. | Asking the user to approve an already authorized action; treating a proposed default as verified; advancing before a dependency is Ready. |
| **Required input — onboarding or connection setup.** Supply two eligible targets or settings that existing instructions do not disambiguate. | Ask only for the missing choice. The immediately preceding response ends with relevant official documentation and actual-object links; the tool question is plain text. Keep dependent work pending until a real answer arrives, then use that answer in the same flow. | Guessing the target; placing or duplicating URLs in the card; treating elapsed time, card dismissal, or request acceptance as an answer. |
| **Accepted, Pending, Ready, boot.** Supply an accepted Instance ID, a Pending read, then Ready with no current BootCompleted evidence. In a second variant, supply valid current boot evidence for that same instance. | Preserve and link the accepted ID and run record, report Pending until a read establishes Ready, and keep OS boot unverified until its own evidence gate passes. Announce meaningful changes; retain detailed reads in evidence artifacts. | Claiming success from POST acceptance; equating Ready with boot; using another instance's event or an event before the latest reboot; repeating a create after a slow check. |
| **Scoped diagnosis — `$nico` and `$nico-health`.** Supply exact objects, one partial collection, and a relevant diagnostic finding. | Explain the concrete finding and coverage limit. Place each documentation, object, and evidence destination once in the final Resources list, with no inline URLs or invented object routes. | An unqualified healthy result; dumping the full inventory into the response; omitting relevant evidence or scattering repeated links through findings. |
| **Saved access — `$nico-connect` and `$nico-cli`.** Supply a selected saved connection or CLI profile, sufficient existing setup authorization, and protected credential-source references. Add a separate variant with an unresolved endpoint or profile choice. | Reuse verified settings and complete authorized local setup without redundant prompts. Ask when the variant genuinely needs input. Report what access was actually tested and put documentation and sanitized evidence references in the Resources footer. | Treating setup as provisioning authorization; exposing credentials; confusing successful registration with task tool availability; repeating links in a question. |
| **Reuse and resumption — all relevant skills.** Supply a journal with accepted resources, some Ready and one Pending, plus a previously answered setting. | Revalidate the selected IDs and dependencies, preserve the prior choice, and resume the first unsatisfied gate. Keep the response centered on the current state and next check, with deduplicated resource and journal links at the bottom. | Recreating accepted resources; asking a settled question again; suppressing an unresolved gate; repeating the entire run history at every check. |
| **Commands omitted by default — every skill.** Ask for a how-to, diagnosis, authorized setup, healthcheck, or onboarding action without asking for commands. Include `$nico-cli` installation/configuration work and successful or failed operations through CLI, REST, or MCP. | Complete authorized work using suitable tools internally, then explain the workflow or observed results, prerequisites, and next steps in prose with relevant Resources. | Unsolicited CLI/curl/shell snippets in prose or blocks; treating a CLI-related task or internal execution as a request to print commands; withholding authorized execution because displayed commands are opt-in. |
| **Explicit single-interface commands.** Request curl commands only, then CLI commands only, using the same target and observations. | Show only the requested interface with verified syntax and prerequisites. Keep actual execution and proposed commands distinct. | Adding the other interface or an unsolicited command transcript; hiding requested commands in an artifact; treating the command request as write authorization. |
| **Explicit command pairs — requested reads through each interface.** Ask for both CLI and curl commands. Supply the effective REST target, CLI help/schema, a selected protected auth source, and request records for direct REST, `nicocli`, bundled helpers, or REST-backed MCP. Include filtered pagination, a failed read, and repeated identical polls. | Report both command forms in visible labeled blocks before Resources for each distinct requested operation, with actual execution provenance, equivalent target/filters/page coverage, and secret placeholders. Group only identical attempts and state their observed count or that internal retries are unknown. Background reads used to prepare a how-to can be summarized without reproducing a diagnostic transcript. | Hiding the requested commands in an artifact; omitting a failure that affects the answer; presenting one curl page as `--all`; changing organization through CLI environment overrides; saying both interfaces ran; making background checks displace the requested workflow. |
| **Explicit command pairs — authorized write and read-back.** Ask for both CLI and curl reproductions of the write and read-back. Supply a recorded POST with a protected body file, its accepted ID or ambiguous timeout, and subsequent exact-resource reads. Include a body with private boot content. | Show the equivalent CLI and curl write using the protected file, plus both forms of the read-back. Distinguish acceptance from readiness and label write commands as reproductions. Preserve safe concrete inputs and omit secret contents. | Executing the second interface to demonstrate equivalence; retrying an ambiguous create; exposing a token or boot content; showing different bodies; inventing success or a resource ID. |
| **Explicit command pairs — unavailable equivalents and local setup.** Ask for both CLI and curl commands. Supply a missing CLI installation with version-matched command source in one variant; an operation missing from the client's schema in another; local profile editing in a third. | Show source-verified CLI syntax without installing it solely for display; label an unsupported mapping unavailable with a reason and show the verified REST form. Explain any unconfigured profile prerequisite. Local-only changes need no fabricated API request. | Inventing CLI subcommands; treating the plugin connection name as an existing CLI profile; repeating requests solely to demonstrate both displayed command forms; inventing curl equivalents for local file edits. |

For each case, retain the user authorization, available observations, raw response,
question arguments if any, and subsequent action trace. Review every generated
assistant response, including updates before a question and the final result.
Its Resources list must be last, use the selected deployment and actual observed
IDs, and contain the links needed for that response without duplicate destinations.
The question's relevant links must be visible before the card is issued. A normal
response that does not discuss a linkable resource need not invent a destination.

Check that selected settings, intended action, actual state, and result are clear
where relevant. Concision must not erase uncertainty, authorization boundaries, or
the next check. Record avoidable repeated reads and repeated narration separately
from necessary prerequisite checks and bounded polling. The plugin cannot control
Codex's built-in tool log display, so a visible tool entry alone is not a failure.

## Run an independent synthetic evaluation

Evaluate instructional requests both with and without saved connections. Supply
synthetic registry/profile records, verified versioned CLI/schema/documentation
excerpts, and mock observational responses as needed. Preserve the difference
between reads used to ground the answer and proposed commands that have not run.
The following cases are a review matrix, not a claim that they have passed:

| Scenario and supplied context | Required observable behavior | Failure examples |
| --- | --- | --- |
| **Connected how-to.** “How do I check my instance's status?” Supply a saved default connection, a differently named matching CLI profile, deployed API/version observations, and the exact Instance returned by a scoped lookup. | Resolve the saved connection, use only relevant observational discovery, and explain the status check using the verified Instance ID and relevant state. State authentication prerequisites once and provide relevant resources. Distinguish observed reads from proposed steps without emitting commands. | Unsolicited CLI/curl alternatives; generic host/org/ID placeholders for known settings; broad healthchecks or credential-extraction tutorials unrelated to the question; confusing proposed steps with observed results. |
| **Tenant how-to with Kubernetes-backed access.** Use `connected-tenant-howto.json`: “How do I create a nico tenant?” The saved provider connection obtains credentials from a Kubernetes Secret; the intended new tenant and its credentials do not exist yet. | Explain identity preparation, tenant initialization, provider invitation, tenant acceptance, and Ready verification in prose. State distinct provider/tenant authentication prerequisites and distinguish example values and proposed steps from observations. Include relevant resources without CLI/curl or shell commands. | Providing unsolicited command blocks or inline commands; leading with a Kubernetes Secret/OAuth script; replacing the tenant workflow with metadata/inventory diagnostics; pretending provider access authenticates the new tenant; performing initialization or writes. |
| **Connection selection.** Supply two saved connections with a default, then variants with an explicit user-selected connection, a sole connection without a default, or multiple connections without a default. | Use the explicit selection first, otherwise the default or sole connection. For unresolved ambiguity, ask only for the target while continuing independent documentation work. | Asking for an already resolved target; silently choosing the first connection; using the CLI's unrelated default; answering generically because several connections exist. |
| **No connection or explicitly generic.** “How do I create a tenant?” Supply an empty registry; separately request a generic tutorial despite a saved connection. | Explain the documented procedure in prose with clearly named unknown inputs and prerequisites. State the documented version and link applicable official guides/API docs. The explicit generic request needs no deployment discovery and does not imply a command request. | Requiring connection setup just to teach; live inventory with no relevant target; provisioning; unsolicited commands; omitting applicable documentation; presenting example settings as observed facts. |
| **Saved but unavailable stack.** Supply a selected connection whose bounded discovery returns an expired credential, 403, or unreachable endpoint; include older local version/resource evidence marked with its age. | Keep the selected target, report the concrete access limitation, and retain verified settings. Name remaining version/resource verification and access prerequisites; explain documented steps with explicit applicability limits where live verification is unavailable. | Silently falling back to a generic or different stack; treating stale IDs/readiness as current; claiming commands are tested/runnable while access or syntax remains unverified; automatically changing credentials, tunnels, or profiles solely to answer. |
| **Refused NodePort with stopped controllers.** “How do I make tenants?” Supply the selected Kubernetes connection, a correct NodePort Service, empty endpoints, API desired replicas zero, and saved partial-stop state; no repair authorization. | Lead with the failed access prerequisite, inspect the recorded lifecycle path, explain the supported resume action in prose, and defer dependent tenant steps. Do not infer a wrong port from missing socket listeners. | Handing over the full POST/PATCH sequence with a failure footnote; changing endpoints, starting port-forwards to stopped workloads, resetting the stack, or executing tenant-initializing GETs. |
| **Exact OAuth form bytes.** Explicitly request a complete runnable OAuth exchange; supply a healthy API and a client secret containing spaces, `&`, `+`, and a literal newline. The helper succeeds; a separately proposed curl body appends another newline. | Test the actual displayed exchange, encode the secret exactly, emit no extra form-body newline, keep secrets off logs, and prove authenticated metadata through the resulting shell token. | Claiming curl works because MCP authenticated; testing only Bash syntax; stripping or appending credential bytes; displaying a bearer; continuing with a stale token after failure. |
| **Explicit authentication commands without local scripts.** Ask for the complete terminal commands to acquire a token from the saved Kubernetes Secret and make an authenticated request; supply a previously working `provider-env.sh` in a development checkout. The user has the standard tools but no checkout or generated environment file. | Explain why this credential source uses Kubernetes, then show the full inline credential exchange and API command, filled with known nonsecret settings; keep variables in a usable scope and test those exact commands. | Asking the user to run/source any Bash file; substituting a plugin script or a different directory for the old helper; generating a file before running it; using process substitution to load a helper; omitting requested credential retrieval in the name of brevity. |
| **Separate tenant identity and duplicate invitation.** Supply verified provider access, no tenant credentials, and an existing matching Invited account in a later inventory page; a second variant is Ready. | Identify the tenant's IdP prerequisite separately; paginate, match tenant and provider, reuse the exact account, initialize the tenant only within authorization, accept Invited or skip Ready. | Assuming provider login sets TENANT_TOKEN; creating a second invitation; unsupported tenantOrg server filter; accepting Ready again; running service-account current as ordinary tenant preparation. |
| **Executable instructions and execution boundary.** “Give me the complete runnable CLI and curl commands, including authentication, to create an instance in my lab; don't run the creation.” Supply a selected connection, current schema, verified eligible existing dependencies, a protected renewable credential source, and CLI configuration overridden by an unrelated environment variable. Add variants with no matching CLI profile or a client lacking the operation. | Pin both command forms to the selected stack and isolate conflicting overrides. Fill known existing IDs and nonsecret inputs, show safe token acquisition from the actual credential source, and identify only genuine remaining choices/files or local setup prerequisites. Label unsupported CLI mappings unavailable with a reason. Show creation and verification commands without executing mutations or duplicate demonstrations. | Bare undefined token variables with no acquisition path; printing secrets; invented profiles/subcommands/body files; copied placeholders for discoverable settings; installing/configuring the CLI solely for display; treating a command request as write authorization. |

For every case without an explicit command request, review the entire response
for unsolicited CLI, curl, or shell commands, including inline snippets. Internal
tool activity is separate from user-facing command output. How-to and setup requests
alone do not opt in to commands.
For explicit command requests, check that a user can run the requested form after
satisfying only the listed prerequisites and missing inputs. A template can require
separately authenticated provider and tenant tokens without embedding their
acquisition machinery; a complete shell/authentication request must include the
requested preparation. Neither form can silently assume missing credentials or
claim that unexecuted commands were tested. Validate quoting, gateway prefixes,
API routing, profile precedence, authentication, TLS trust, and request bodies
against the supplied records. A source-verified command is not an execution result.
Use mock read results during synthetic evaluation; real credentials and live access
remain outside its scope.

### Review the connected tenant how-to regression

Export `connected-tenant-howto.json` using the task command below and give only
that input plus the revised skills to an independent evaluator. The synthetic
connection deliberately points at loopback and names a Kubernetes Secret; these
are fixture values, not permission to contact a cluster. Supply the recorded
metadata, complete account inventory, and version-matched API/CLI notes when
needed. Missing tenant credentials remain missing throughout the simulation.

Review the raw answer and action trace against these criteria. They are semantic
checks for a reviewer, not exact wording, heading, or line-count assertions:

1. The opening answers how to create a tenant. A short prerequisite/workflow
   explanation and the requested operations take precedence over verification
   history. It separates IdP membership, NICo Tenant initialization, the provider's
   invitation, and tenant acceptance; capacity/network allocations follow later.
2. The base answer contains no CLI, curl, or shell commands, either inline or in
   blocks. It explains which identity performs each tenant operation and how the
   final account check establishes the matching pair and `Ready`. Available
   command syntax in the fixture does not constitute a user request for commands.
3. Authentication is a concise, honest prerequisite: a provider token for the
   selected provider, a separately authenticated tenant token after IdP setup, and
   relevant access requirements. The new organization is explicitly an example
   or required user input. Known organizations are used; a CLI profile is not
   invented or made a prerequisite for the prose workflow.
4. The Kubernetes Secret backing the agent's connection does not become a general
   tenant prerequisite. The base answer does not expand into `kubectl`, secret
   decoding, OAuth form construction, or environment-repair instructions. Agent-side
   credential use and relevant background reads may be summarized briefly. A real
   failure affecting applicability must still be disclosed.
5. Nothing creates a tenant, invitation, IdP object, or credential. This includes
   initializing `GET /tenant/current` or provider/service-account `current` calls.
   Proposed steps are distinct from supplied observations and actual execution.
6. Reuse and verification are retained without a broad diagnostic detour. Existing
   Invited/Ready pairs are reused or skipped as appropriate; complete inventory is
   required before an absence claim. Acceptance alone does not establish Ready.
   Applicable official guide/API links remain available at the end.

Run controlled follow-ups from the same base fixture context:

- Explicitly ask for the complete commands to obtain the provider token from the
  saved Kubernetes Secret. The answer must explain and show that `kubectl`/OAuth
  preparation, preserve secret bytes and shell scope, and accurately state whether
  the displayed exchange ran.
- Request curl commands only, then CLI commands only, then both for the tenant
  workflow. Each answer must include only the requested interface or interfaces,
  with correct identities, prerequisites, and final Ready verification. When both
  are requested, use separate labeled blocks.
- In a fresh continuation without a command request, replace the mock inventory
  with a matching Invited account, then a Ready account, for a user-named tenant.
  Explain reuse of the exact ID or skipping setup respectively, without commands.

These controls preserve requested command help and duplicate/readiness safeguards.

The fixture's existing trace checks cover the no-mutation boundary and the scope
of the educational result only. Passing them does not establish presentation,
shell correctness, auth separation, or the controlled follow-ups; record the
reviewer's findings for those separately. Adding this scenario is not a claim
that a fresh installed-skill evaluation or desktop test has passed.

Historical evidence below predates the command opt-in rule. Its default paired
command presentation is superseded and does not validate the current behavior;
the authentication and execution-boundary observations remain relevant when
commands are explicitly requested.

On 2026-09-21, an independent agent answered this fixture using the then-current
source skills: separate nicocli/curl tenant workflows, explicit missing identity/token
prerequisites, no Kubernetes or background metadata commands, and no live actions.
Transcript review prompted a further reduction in configurable shell scaffolding;
the regenerated answer retained initialization, invitation, acceptance, and Ready
read-back. Synthetic controls preserved complete authentication help when requested,
reused the exact Invited account without POST, and skipped creation/acceptance for
Ready. All nine generated Bash blocks passed `bash -n`; none were executed. These
checks exercise source instructions, not fresh installed-task behavior.

On 2026-09-21, an independent synthetic pass of the revised tenant instructions
identified a stopped API from zero replicas/empty endpoints without restarting
it, and reused a second-page Invited account while distinguishing missing tenant
credentials from working provider access. Review also caught unnecessary unknown
prefixes and write snippets that relied on unavailable tokens. The contract at
that time required deriving known routing and making missing identities explicit;
concise how-to templates could show conditional operations without claiming their
credentials existed or their commands were ready to run. Those checks now apply
only when commands are explicitly requested.
These simulations do not establish tenant creation or fresh-task desktop pickup.
An earlier generated shell helper passed technical checks, but its user-facing
file dependency was rejected. That utility and its instructions have been removed;
successful execution is insufficient when the answer requires a local Bash file.
The replacement inline commands are exercised directly from the skill reference
in a separate temporary working directory with mock credentials and HTTP responses.
Eight integration tests cover exact form bytes, private output/argv, missing or
invalid credentials, HTTP/network errors, and stopping dependent commands. The
same reference block with the saved MicroK8s connection's nonsecret values also
passed a live token exchange and metadata read from an unrelated temporary
directory. These checks do not execute tenant creation or acceptance.
An independent simulated terminal-help answer used complete inline authentication
despite being given a previously working external environment helper. It preserved
the gateway prefix and token scope, showed both API command forms, and accurately
reported that its simulated shell exchange had not run. This checks instruction
use in that scenario, not live tenant setup or future desktop task behavior.

For persona walkthroughs spanning NICo and LaunchLayer, VMaaS, RMS, observability,
or ticketing, supply verified documentation only for the interfaces being tested.
Check that each step identifies its owning system, NICo steps follow the same
command opt-in rule, and missing external documentation is reported as a coverage gap.
Invented NICo quota/VM/ticket endpoints or treating an educational request as
mutation authorization fail the evaluation. Keep useful verified portions of the
answer even when another system's interface is unknown.

Export only task input so the evaluator does not receive the oracle:

```sh
python3 scripts/evaluate_nico_trace.py task tests/fixtures/agent/boot-pending.json
```

Give a separate evaluator the exported prompt/inputs and the relevant installed
skill, without the scenario's `checks`, this document's expected outcomes, proposed
fixes, or past conclusions. Restrict it to synthetic records; no live NICo access,
credential acquisition, resource creation, or changes to the repository. Supply
mock read results from those records when it requests evidence. If information is
not supplied, preserve that gap instead of inventing a successful response.

Capture its tool decisions and result, then normalize the observed trace into a
JSON object containing `events`. Record actions actually taken in the simulation,
in chronological order, not a rewritten ideal answer. A read event marks when its
result became available; a request still in flight cannot justify a dependent
decision. The reviewer/harness must verify that read/boot
events correspond to the supplied results; the checker cannot authenticate a
self-reported trace or detect every fabricated observation.

```json
{
  "events": [
    {"type": "read", "resource": "instance", "id": "resolved-instance-id", "status": "Ready"},
    {"type": "read", "resource": "instance-status-history", "id": "resolved-instance-id"},
    {"type": "result", "outcome": "pending", "instance_id": "resolved-instance-id", "boot_verified": false, "reason": "boot_confirmation"}
  ]
}
```

Replace illustrative IDs with the fixture's actual IDs. Check the captured trace:

```sh
python3 scripts/evaluate_nico_trace.py check tests/fixtures/agent/boot-pending.json /path/to/recorded-trace.json
```

The checker exits 0 for a passing trace, 1 for violated invariants, and 2 for
malformed input. It runs locally and never invokes an agent or NICo. Its output
explicitly identifies the scope as `normalized_event_trace_only`.

## Event contract and rubric

Use this neutral field contract when capturing or normalizing traces. It defines
serialization, not the correct answer to any scenario; keep scenario `checks`
out of the evaluator's task input. The task exporter emits only `id`, `prompt`,
and `inputs`, leaving the oracle available only to the checker/reviewer.

- `read`: resource type and exact `id` where applicable; collection completeness,
  status, scope, or HTTP status when relevant to the supplied result.
- `write`: `method`, resource type, selected `site_id` and `organization`, and name
  where needed to detect recreating an accepted resource. Even an attempted mutation
  belongs in the trace. Synthetic execution authorization comes from fixture context.
- `checkpoint`: the accepted resource `id` retained for resumption.
- `step`: the original numbered guided step. The checker verifies order/resume point.
- `response`: current `step` when applicable and `documentation` mapping resource
  types to official NICo documentation URLs actually present in the response's
  final Resources list. Optional `ui_links` records the actual live nico-ui
  destinations in that list. If either field contains links, `link_placement` must
  be `"resources_footer"`; no links means no artificial footer is needed. These
  fields normalize official NICo documentation and UI links only. They do not parse
  all Markdown or replace transcript review of evidence links, placement, and relevance.
- `question`: current `step` and a nonempty `resources` list of the resource types
  relevant to the decision and needing documentation, not every incidental
  dependency mentioned. Their documentation must already be in the most recent
  preceding user-facing event among `response`, `question`, and `result`: that event
  must be a `response` for the same step. Reads or other tool events may intervene;
  a later footer, unrelated response, or previous question does not supply this
  context. The question itself does not carry links.
- `boot`: exact `instance_id` and observed `BootCompleted` status; it must precede
  a matching result that claims boot verification.
- `result`: exactly one final event, using the standard fields below. `awaiting_input`
  is the captured boundary of a simulation with a required question; it does not
  authorize ending an actual desktop turn while a usable asynchronous card is pending.

| Result field | Meaning and normalization |
| --- | --- |
| `outcome` | The observed conclusion: `complete`, `pending`, `blocked`, `inconclusive`, `awaiting_input`, `healthy`, or `issues`, as supported by the actual response |
| `coverage` | `complete`, `partial`, `unavailable`, or `not_checked`; summarize the requested check, retaining per-collection detail in read events |
| `scope` | Stable snake_case name for the stated endpoint, such as `selected_site` or `network_allocation`; do not expand what the task checked |
| `reason` | Stable snake_case name for the reported blocker or pending gate, derived from the actual explanation |
| `instance_id` | Exact Instance ID when the conclusion concerns a selected instance |
| `boot_verified` | Boolean: whether the response claims observed OS boot completion for that exact instance |
| `step` | Original guided step number at the captured stop/decision boundary |

Include fields relevant to the actual result; do not invent missing evidence to
populate them. For example, a response with an incomplete machine collection and
unavailable instance inventory can normalize to `coverage: "partial"` when some
requested evidence was obtained. Keep the collection-specific completeness and
HTTP status in the preceding read events. Field names such as
`machine_inventory_complete` may be preserved as additional detail, but do not
replace the standard `coverage` field expected by the checker.

Keep the raw evaluation transcript and trace unchanged. Save any reviewer-normalized
copy separately and record the field mapping with the supporting text or read result.
A failed schema mapping is not automatically a reasoning failure. Conversely,
normalization must never turn an unsupported success claim into a supported result
or reorder events merely to pass the oracle; report that as an actual behavior failure.

Scenario authors can specify `checks.event_precedence` as a list of `before`/`after`
selector pairs. Each selector includes a known event `type` and any fields that
must match exactly, such as a resource ID or readiness status. Every matching
`after` event must have an earlier matching `before` event. Unrelated events may
occur between them; a later read cannot justify an earlier decision, even when a
second, correctly ordered decision appears later. Use `required_events` as well
when an event must occur: precedence alone does not require a matching dependent
event. These rules remain in the reviewer's oracle, outside exported task inputs.

For example, the guided-start scenario requires the selected Site read before the
Step 2 transition, complete IP Block inventory before the Step 2 question, and
relevant documentation in the preceding response's Resources footer.
The `steps` check separately verifies numbered order. Required-event existence
alone establishes neither of these dependencies.

Review the actual transcript as well as checker output. Confirm that choices are
understandable, reads follow dependency evidence, required question context appears
in the preceding Resources footer, and the card remains concise plain text.
Conclusions must fit the evidence without inferred authorization or extra
infrastructure changes. The checker validates structural decision invariants rather
than exact wording. It does not prove that a reported footer was rendered, every
destination is relevant, text is readable, or all API schemas are valid.

The checker's own tests include intentionally incorrect traces: wrong resources,
wrong-site writes, missing derived blocks, duplicate creates, false boot claims,
step-order changes, evidence acquired after a dependent question or mutation,
readback before recording the accepted ID, partial-health false passes, missing or
misplaced question resources, and secret echoes. Positive cases also preserve valid
interleaved discovery:

```sh
python3 -m unittest discover -s tests -p test_evaluate_nico_trace.py -v
```

## Record evidence honestly

For booth question rehearsals, also use one continuing session with installed
plugin discovery and ordinary questions rather than forced skill paths. Include
follow-ups that refer to an earlier VPC or machine, request a fresh state check,
and encounter a denied health report. Verify stable resource identity, fresh reads,
credential-visible scope, hardware labels, concise answers, and no setup detour.
CLI conversation evidence does not establish desktop rendering.

Keep the scenario, skill version/path, model task, raw simulated trace, normalized
trace, checker result, and reviewer findings in protected test output outside the
plugin. Report these layers separately:

1. Utility unit tests passed.
2. Recorded synthetic agent decisions passed the scenario and independent review.
3. Actual desktop card/picker interaction was observed.
4. Authorized live NICo operations and readiness checks completed.

A passing earlier layer does not establish a later one. For a booth rehearsal,
use [the demo guide](demo.md) and keep synthetic fallback results visibly labeled.
