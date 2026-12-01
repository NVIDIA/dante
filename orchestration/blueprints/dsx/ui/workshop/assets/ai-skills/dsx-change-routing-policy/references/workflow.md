# Change Routing Policy & Plan Rollback

Day 2 · Step 17 of 17

Explain the requirements, impact and reversal of a supported DSX routing-policy change.

## Prerequisites

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Control Tenant Service & External Access. Inspect existing lab state rather than repeating installation.

## Execute this workflow

1. **Save the current DSX and network agreement.** Save the full current values and ownership records. For a supported profile migration, read the authoritative routing-profile endpoint for the active VNI, retained allocation and Core version; ordinary VPC inventory can lag. Record the proposed change, reversal procedure and affected consumers. A Helm snapshot does not restore stored network segments.

2. **Separate Linux changes from release-gated DSX APIs.** The Linux commands can be practiced without changing a DSX routing profile. Newer routing-profile read/change and inactive-VNI release APIs are absent from the pinned course contract. Keep them as reference only until a compatible deployed release is selected; a Linux route or VRF does not apply that DSX configuration.

3. **Plan one DSX routing-policy change.** Identify the DSX setting that must change and the corresponding customer interconnect agreement. Stage one supported change with its current guards and recorded prior state. Explain affected routes and consumers first. This walkthrough does not require a network emulator or a router change.

4. **Plan reversal and retained-VNI checks.** Document the inverse change and the state that must converge before releasing any retained VNI. Reversal rechecks current policy and attachments. On a supported release, check authoritative routing state, agent/applied configuration and affected route withdrawals; keep newer APIs release-gated.

## Operational guidance

Record existing DSX ownership and routing state, match the customer agreement, and plan one change and its inverse. Keep newer profile mutations and inactive-VNI release gated by the deployed contract. The walkthrough explains topology and DSX configuration. Customer routers, switches and firewalls are provided by the network operator. Browser API reads are live; the diagram does not deploy devices or prove forwarding. Running packet tests is optional and requires actual guests and supported networking.

## Completion evidence

A change plan with the DSX setting, customer interconnect dependency, release eligibility and reversal/convergence checks.

The walkthrough explains topology and DSX configuration. Customer routers, switches and firewalls are provided by the network operator. Browser API reads are live; the diagram does not deploy devices or prove forwarding. Running packet tests is optional and requires actual guests and supported networking.
