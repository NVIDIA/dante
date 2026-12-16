# Ingest Power Shelves & Control Rack Power

Day 0 · Step 5 of 10

Match a shelf to its rack slot. For an authorized power action, compare its requested and observed states.

## Prerequisites

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Ingest NVLink Switches. Inspect existing lab state rather than repeating installation.

## Execute this workflow

1. **Discover.** Identify power shelves in the selected dataset and their BMC and rack relationships. Inventory busbars, backup power and cooling as capability questions.

2. **Configure.** Declare shelf serial, BMC MAC, manufacturer, and rack placement. Keep electrical limits and thermal models outside this browser exercise.

3. **Register.** Create the Expected Power Shelf. Credentials must be supplied securely in the real deployment; none are collected by this page.

4. **Verify.** Read expected shelf inventory and rack validation. For a power operation, record acceptance, task completion and subsequent observed state separately.

## Operational guidance

First confirm that the backend has the shelf and a registered rack with an appropriate profile. If absent, report the unsupported extension and stop before shelf/power writes. For supported equipment, use its real BMC MAC and shelf serial. A rack power action affects the whole rack: run it only when that action and affected workloads are within the user-authorized task. Record task completion and the subsequent observed state separately.

## Completion evidence

A shelf identity record and a facilities capability/gap table.

No electrical safety, power efficiency, battery behavior, liquid cooling or thermal performance conclusions follow from simulated power-state changes.
