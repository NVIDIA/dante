# DSX API calls for the DANTE vmctl three-host DPF lab

The accompanying PDF explains the topology and source comparison. This collection
declares and observes the hardware after DANTE/vmctl has created the virtual rack.
It does not deploy VMs, configure FRR, create a Kubernetes cluster or run itself.

## Baselines

- DANTE main: `4e48d322018c7d59f8a0aebbdb6b225b7bac5dd5`.
- Integrated DSX REST contract: `29832de0e23bd7d153d38666498b081dcdaa2359`.
- Contract source: `rest-api/openapi/spec.yaml` in `dsx-ai-factory/infra-controller`.
- Check the deployed OpenAPI before sending writes. No live requests were made.

## Before use

1. Deploy or verify the compatible 13-VM DPF runtime and registered DSX Site.
2. Compare the schema/methods in the deployment with the pinned contract above.
3. Supply the actual REST origin, organization and authorized OIDC bearer token.
4. Read the existing Site; replace the example UUID in every JSON payload.
5. Verify the BMC MACs, chassis/DPU serials and current credentials from the
   generated stack and actual BMC inventory. Never infer allocated IDs or IPs.
6. Replace password markers. Keep real tokens and credential files private.

## Execute individually

Open `dsx-vmctl-topology.http` in a compatible HTTP-request editor and send requests
one at a time. Its double-brace variables are templates. Do not execute all requests
as a batch: credential and recovery calls are conditional.

Required order: identity/provider reads, exact Site selection, missing-credential
reconciliation, Expected Machine inventory read, create only missing hosts,
DANTE's Site Explorer gate, association/readiness polling, DPU inspection.
Use the per-host JSON files with curl as described in the PDF. Supply rendered
Site IDs and real current secrets before use. The batch JSON is an alternative
to the three individual creates, not an additional operation.

There are three Expected Machine records, not twelve: Host BMC and DPU/DPU BMC
identities are correlated through discovery and credentials. Do not create a
second Machine for each BMC or force a tenant VPC onto the host admin network.

## Match DANTE's existing ownership

Main's `exercise-nico-machine-flow` can perform this declaration sequence itself.
Use either that stage's reconciliation or the manual collection for the same
resources, with read-before-write matching. Do not independently race both paths.
Keep DANTE's persistent Site Explorer configuration, BMC credential preservation,
trust bootstrap and cleanup snapshots in place. Its dynamic Core request is:

```json
{"setting":"CREATE_MACHINES","value":"true","expiry":"60h"}
```

This calls `forge.Forge/SetDynamicConfig` through an authorized mTLS administrative
connection. DANTE also persists the setting; replaying this one RPC does not.

## Expected outcomes

- Credential PUT: 200 metadata, never a returned password.
- UEFI create: 201; 409 means an existing default, not permission to replace it.
- Expected Machine create: 201 declaration; record returned `id`.
- Expected Machine GET: eventually an associated `machineId`.
- Machine GET: observe actual lifecycle `status`, including final `Ready`.
- Machine DPU GET: an array with DPU state, interfaces, `dpuNetworkConfig` and health.
- Optional power PATCH: 202 accepted; actual guest reboot must be observed.

No response fixtures are represented as live responses. A timeout after a write
requires checking whether it committed before retrying. Poll read operations
with a deadline and page collections until identity matching is complete.

## Outside the minimal topology

`POST /rack/bringup` requires a compatible rack-management inventory/profile.
Current Expected Rack creation requires a unique Expected Rack Group with valid
topology/protocol and compute/switch members. The vmctl FRR Ethernet ToR is not
an NVLink Expected Switch. No fake rack, NVLink or power-shelf payload is supplied.
Tenant VPC/subnet/capacity/OS/Instance operations are a later workload workflow.

`contract-check.json` records checked paths/fields/constraints and the source
digest. This is a static check, not a backend or deployment acceptance result.
