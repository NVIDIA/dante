# Register OS Definitions & SSH Key Groups

Day 1 · Step 9 of 10

Register the ARM64 boot definition and a site-associated SSH key group. Keep both IDs for provisioning.

## Prerequisites

A running DSX Simulation Lab, permitted access to its gateway, and the inputs/evidence from earlier steps. Previous course step: Create Tenant VPCs & Networks. Inspect existing lab state rather than repeating installation.

## Execute this workflow

1. **Discover.** Read iPXE templates and their required artifacts and parameters. Check the target architecture and where the booting machine can retrieve those artifacts.

2. **Configure.** Prepare the OS definition, reachable ARM64 artifacts and bootstrap user data. Choose the public keys authorized for operator access.

3. **Register.** Create the OS record, register the public key and create a key group associated with this site. Save the returned OS and key-group IDs.

4. **Verify.** Read the OS and key group. Validate artifact retrieval and architecture, then pass their IDs into the instance request. Verify SSH only after the guest actually boots.

## Operational guidance

Inspect the iPXE template and its required parameters/artifacts first. Supply reachable, bootable ARM64 kernel/initrd artifacts and validated kernel parameters. Verify the OS is Ready and its OS list response has a Synced association with the selected site before creating an instance. Register public SSH keys only; keep private keys outside APIs and reports. Associate the key group with the correct site. For key-group PATCH, use the current version from GET. Verify retrieval from the booting machine network; an OS record alone does not prove boot or SSH.

## Completion evidence

A boot/access bundle: OS ID, template/artifact inputs, bootstrap settings and site-associated SSH key-group ID.

An OS record or key group does not prove that the guest booted or SSH is reachable. Verify those outcomes on the resulting instance.
