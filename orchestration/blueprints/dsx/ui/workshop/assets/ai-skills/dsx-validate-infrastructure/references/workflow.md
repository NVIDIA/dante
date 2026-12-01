# Validate Infrastructure Inventory

Day 0 · Step 7 of 17

Use site and rack validation APIs to identify inventory differences and inspect outstanding infrastructure tasks.

## Prerequisites

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Ingest Power Shelves & Control Rack Power. Inspect existing lab state rather than repeating installation.

## Execute this workflow

1. **Find registered racks.** List the racks at the selected site and retain their returned rack IDs. Use the id from the selected discovery result exactly as returned.

2. **Validate the site.** Call site-wide validation. Inspect missingCount, unexpectedCount, mismatchCount, matchCount and the detailed diffs. HTTP 200 means the report was returned; it does not mean the infrastructure matched.

3. **Inspect rack differences.** For a returned rack ID, read its components and request its validation report. Locate each missing, unexpected or mismatched component and its differing identity or placement fields. If no racks were returned, retain the site-wide findings and leave the rack-specific checks unverified.

4. **Review tasks and decide.** Read rack tasks and inspect their actual states and results. Pending or Running work requires further observation with a deadline. An empty task list does not prove successful bringup. Record the remaining differences and a ready/withhold decision using the evidence from this step and earlier component checks.

## Operational guidance

Execute the five read-only guided calls: get-all-rack, validate-racks, get-rack, validate-rack and get-rack-tasks. Earlier guided component steps do not call these APIs. Inspect site validation counts and detailed Missing, Unexpected and Mismatch results. Use a discovered rack ID for rack detail, validation and tasks; pass the id exactly as returned. If discovery returns no racks, record site-wide findings and leave rack-specific checks unverified. Inspect task states and results with a deadline. Empty diffs or an empty task list do not establish full readiness. Reuse earlier component health evidence in the final ready/withhold decision. This step performs no registrations or power actions.

## Completion evidence

A site validation report, rack-specific differences and task observations where available, and an evidence-backed ready/withhold decision.

These read-only reports establish inventory comparisons and task observations. Confirm their coverage and use earlier health evidence; an empty diff or task list alone does not establish infrastructure or application readiness. Rack-specific reads require a discovered rack ID.
