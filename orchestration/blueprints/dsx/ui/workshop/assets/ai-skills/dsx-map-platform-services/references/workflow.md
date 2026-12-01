# Map Your Platform to DSX Services

Day 1 · Step 8 of 17

Connect your Platform to the available rack infrastructure through DSX Services.

## Prerequisites

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Validate Infrastructure Inventory. Inspect existing lab state rather than repeating installation.

## Execute this workflow

1. **Discover.** Inspect the available racks and machines. Identify the site, host capabilities, current health and capacity your platform can offer.

2. **Configure.** Define the service your user needs: CPU and memory, GPU requirements if applicable, an OS image and network connectivity. Map those requirements to the infrastructure available at the site.

3. **Register.** Associate the request with the correct tenant and organization. Keep the platform request ID and the DSX Services resource IDs together so your platform can track, update and release the resources.

4. **Verify.** Check infrastructure readiness, then test guest connectivity, runtime health and the application endpoint. Show the service as ready only when the checks relevant to that service pass.

## Operational guidance

Translate one platform request into its customer/tenant mappings stored in the Platform Database. Discover provider and tenant identities, site capabilities and eligible compute. Record which resources DSX Services reconcile and which platform integrations own runtime, DNS and storage. Do not call the service ready until its applicable connectivity, runtime and application checks pass.

## Completion evidence

A service-to-infrastructure map: user request → tenant → compute → network → OS → ready service.

A successful infrastructure request is one step toward a usable service. Your platform also checks connectivity, runtime health and the application endpoint before offering the service to its user.
