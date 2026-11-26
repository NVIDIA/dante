---
name: destroy-container-azure-vm
description: Use this skill when the user asks to capture logs and destroy Azure VM deployment resources for a given session id.
disable-model-invocation: true
---

## Dante Skill Source

This bundled skill is maintained in Dante under `src/skills`. Keep the guidance here aligned with the Dante tasks and charts it references.

Capture VM logs for a tagged session, then destroy the tagged Azure resource groups.

> **SHELL: ALWAYS use `bash`. NEVER use `sh`. NEVER use `/bin/sh`. NEVER use `sh -c`.**
>
> Every shell command, every fenced code block, and every Bash-tool / `run_shell` invocation in this skill MUST be executed under `bash`. Running these snippets with `sh` WILL fail — they rely on Bash-only features such as `set -euo pipefail`, `[[ ... ]]`, `$'...'`, arrays, `<(...)` process substitution, and `${var//x/y}` expansion. If a shell script file is written, its shebang MUST be `#!/usr/bin/env bash`. If a subshell is required, use `bash -c`, not `sh -c`. This rule is unconditional and applies even if a tool's default interpreter is `sh` — override it.

Never assume the Azure subscription from the current shell state or prior conversation. Always list subscriptions first and have the user choose.

## Required behavior

1. Prompt for subscription by listing:
   - `az account list --query "[].{name:name,id:id,isDefault:isDefault}" -o table`
   - show the CLI output to the user and ask them to choose explicitly
   - do not auto-select a subscription even if one is marked default or was used in a prior turn
   - stop and wait for the user's choice before continuing
2. Ask for the `session_id` to destroy.
3. Select the subscription:
   - `az account set --subscription <subscription>`
4. Collect tagged VMs:
   - `az resource list --tag session_id=<session_id> --query "[?type=='Microsoft.Compute/virtualMachines']" -o json`
5. For each VM, capture logs with `az vm run-command invoke` before deletion.
6. Delete the tagged resource groups for that session.
7. Print the local log directory and the deleted groups.

## Inline Procedure

```bash
SUBSCRIPTION="<subscription>"
SESSION_ID="<session-id>"
LOGS_DIR="${LOGS_DIR:-/tmp/azure-vm-destroy-logs/$SESSION_ID}"
mkdir -p "$LOGS_DIR"

az account set --subscription "$SUBSCRIPTION"

for VM in $(az resource list --tag "session_id=$SESSION_ID" --query "[?type=='Microsoft.Compute/virtualMachines'].id" -o tsv); do
  VM_NAME="$(basename "$VM")"
  RG="$(echo "$VM" | awk -F/ '{for (i=1;i<=NF;i++) if ($i=="resourceGroups") {print $(i+1); exit}}')"
  az vm run-command invoke \
    --subscription "$SUBSCRIPTION" \
    --resource-group "$RG" \
    --name "$VM_NAME" \
    --command-id RunShellScript \
    --scripts \
      "echo '===NVIDIA-SMI===' " \
      "sudo nvidia-smi || true" \
      "echo '===BOOTSTRAP-STATUS===' " \
      "sudo systemctl status slim-kit-bootstrap --no-pager || true" \
      "echo '===DOCKER-PS===' " \
      "sudo docker ps -a --format 'table {{.Names}}\t{{.Image}}\t{{.Status}}\t{{.Ports}}' || true" \
      "echo '===CONTAINER-LOGS===' " \
      "sudo docker logs --tail 200 slim-kit || true" \
    > "$LOGS_DIR/${VM_NAME}.log"
done

echo "resource_groups:"
az group list --tag "session_id=$SESSION_ID" --query "[].name" -o tsv | tee "$LOGS_DIR/resource-groups.txt"
while read -r RG; do
  [ -n "$RG" ] || continue
  az group delete --subscription "$SUBSCRIPTION" --name "$RG" --yes --no-wait
done < "$LOGS_DIR/resource-groups.txt"

echo "Destroy submitted."
echo "session_id: $SESSION_ID"
echo "logs_dir: $LOGS_DIR"
```
