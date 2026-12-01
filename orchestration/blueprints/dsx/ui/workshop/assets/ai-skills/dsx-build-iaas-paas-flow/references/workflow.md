# Provision Tenant Instances & Integrate Your Platform

Day 1 · Step 12 of 17

Design an adapter that turns a user request into verified infrastructure and an application service.

## Prerequisites

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Register OS Definitions & SSH Key Groups. Inspect existing lab state rather than repeating installation.

## Execute this workflow

1. **Discover.** Resolve the tenant, allocation, type, VPC, prefix/subnet, OS and key-group IDs. Verify that the inputs belong to the intended site and tenant.

2. **Configure.** Build the instance request using the chosen network model and bootstrap data. Record the platform request ID and ownership links before submitting it.

3. **Register.** Create the instance, persist its returned ID and poll with a deadline/backoff. Inspect its interface records and underlying machine. Reconcile ambiguous timeouts before retrying creation.

4. **Verify.** Check guest SSH and peer connectivity, then runtime health and the application endpoint. Verify storage mounts/persistence and service DNS through their owning integrations. Clean up resources recorded as owned in the Platform Database in reverse dependency order.

## Operational guidance

Validate all prerequisite ownership and Ready states using live reads. Before POST, persist the Platform request identity, desired spec and resource ownership in the Platform Database. Create the instance using the selected network model, then persist the returned ID and poll with a deadline. After a lost response, reconcile the existing instance before another POST. Read interfaces and inspect assigned IP/MAC addresses. Only an executable guest backend can establish SSH, runtime and application readiness. Check DNS and storage through their owning integrations; there are no invented DSX volume/DNS endpoints.

## Completion evidence

A resource plan, adapter ownership/retry design, and separate infrastructure/application acceptance evidence.

The workshop uses StratumSIM host and DPU agents for the DSX Services lifecycle. The plan builder exports a design scaffold. Verify instance lifecycle states through DSX Services; verify guest boot, tenant connectivity and application readiness separately. A simulator acknowledgement does not establish a running guest or application.
