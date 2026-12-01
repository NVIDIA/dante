# Access AI Factory Lab Instances

Day 0 · Step 1 of 17

Select a chassis to trace its wiring. Open a running component to inspect its root shell in a new tab.

## Prerequisites

A deployed DSX Mirage workshop and access to its local Visualizer. The operator sets up the lab using the setup-dsx-lab skill in the DANTE checkout.

## Execute this workflow

1. **Select a chassis.** Compare its physical equipment with the Incus roles and network interfaces on the right.

2. **Inspect a running instance.** Open a shell, run id -u and inspect processes with ps. Leave the rack open to compare another role.

## Operational guidance

Open the Access AI Factory Lab Instances lesson on the assigned Visualizer. Select a chassis and verify its project, instance name and live interfaces. Open one running role in a new tab. In its shell run id -u and ps, then exit. A stopped or unresolved role has no terminal.

## Completion evidence

Identify a chassis role, its Incus instance and the interfaces visible in its shell.

Incus running state describes the container. Hardware discovery is observed separately in the following lessons.
