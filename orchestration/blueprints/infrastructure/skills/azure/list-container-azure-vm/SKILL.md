---
name: list-container-azure-vm
description: Use this skill when the user asks to list Azure VM deployment resources for a given session id.
disable-model-invocation: true
---

## Dante Skill Source

This bundled skill is maintained in Dante under `src/skills`. Keep the guidance here aligned with the Dante tasks and charts it references.

List all Azure resource groups and resources tagged with a session id.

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
2. Ask for the `session_id` to list.
3. Select the subscription:
   - `az account set --subscription <subscription>`
4. Print tagged resource groups first:
   - `az group list --tag session_id=<session_id> -o table`
5. Print tagged resources second:
   - `az resource list --tag session_id=<session_id> -o table`

## Inline Procedure

```bash
SUBSCRIPTION="<subscription>"
SESSION_ID="<session-id>"

az account set --subscription "$SUBSCRIPTION"
echo "session_id: $SESSION_ID"
echo "resource_groups:"
az group list --tag "session_id=$SESSION_ID" --query "[].{name:name,location:location,state:properties.provisioningState}" -o table
echo
echo "resources:"
az resource list --tag "session_id=$SESSION_ID" --query "[].{name:name,type:type,resourceGroup:resourceGroup,location:location}" -o table
```
