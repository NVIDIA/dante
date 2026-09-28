<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Raw shell authentication

This Kubernetes-backed login recipe supports agent-side authentication work and
explicit requests for authentication commands. Keep credential acquisition internal
and explain user login prerequisites briefly using
[presentation](response-presentation.md#show-commands-only-when-requested).
An authentication setup request, an actual login blocker, or a saved connection
using Kubernetes credentials does not by itself request command output.

When these commands are explicitly requested, present the applicable recipe in a
separate Authentication section.
Never ask the user to source/execute a Bash file or run a local credential helper.
Use existing credential stores and installed tools; explain that `kubectl` reads
an existing client secret and does not create a NICo tenant. This reference's path
is not part of the user's commands.

For a saved `kubernetes_client_credentials` connection, substitute the verified
nonsecret settings in the first block below. Preserve a gateway prefix in the base
URL. Use `kubectl` from PATH after checking it selects the intended cluster; do not
copy the agent's absolute executable path. This requires Bash, kubectl, Python 3,
curl, jq, and existing permission to read the named Secret. Other authentication
methods need their own direct, verified login commands; do not disguise a saved
token-command helper as self-contained authentication.

Run the exact substituted block privately before describing it as verified. It
performs only credential acquisition and a metadata read. The enclosing subshell
keeps tracing off and stops the sequence on failure. Tokens do not survive its
closing parenthesis: keep dependent calls within that scope or explicitly capture
the token for a later guarded block. For two identities, retain separately named
provider and tenant tokens. Do not claim writes are ready while either login is
unavailable; conditional teaching examples must state that prerequisite.

```bash
(
  set +x
  set -euo pipefail
  NICO_BASE_URL='https://nico.example.invalid'
  NICO_ORG='provider-org'
  NICO_API_NAME='nico'
  NICO_KUBE_CONTEXT='selected-context'
  NICO_KUBE_NAMESPACE='selected-namespace'
  NICO_SECRET_NAME='selected-client-secret'
  NICO_SECRET_KEY='client-secret'
  NICO_CLIENT_ID='selected-client'
  NICO_TOKEN_URL='https://issuer.example.invalid/realms/selected-realm/protocol/openid-connect/token'
  P="${NICO_BASE_URL%/}/v2/org/$NICO_ORG/$NICO_API_NAME"

  if ! NICO_FORM=$(
    kubectl --context "$NICO_KUBE_CONTEXT" --namespace "$NICO_KUBE_NAMESPACE" \
      get secret "$NICO_SECRET_NAME" -o json --request-timeout=15s 2>/dev/null |
      python3 -c '
import base64, json, sys, urllib.parse
secret = base64.b64decode(json.load(sys.stdin)["data"][sys.argv[1]], validate=True).decode()
if not secret:
    raise ValueError("Empty client secret")
sys.stdout.write(urllib.parse.urlencode({"grant_type": "client_credentials",
    "client_id": sys.argv[2], "client_secret": secret}))
' "$NICO_SECRET_KEY" "$NICO_CLIENT_ID" 2>/dev/null
  ); then
    printf '%s\n' 'Could not read the configured Kubernetes client credential.' >&2
    exit 1
  fi

  if ! NICO_TOKEN=$(
    printf '%s' "$NICO_FORM" |
      curl -fsS --connect-timeout 5 --max-time 20 \
        -H 'Content-Type: application/x-www-form-urlencoded' \
        --data-binary @- "$NICO_TOKEN_URL" 2>/dev/null |
      jq -er '.access_token | select(type == "string" and length > 0
        and (contains("\n") | not) and (contains("\r") | not))' 2>/dev/null
  ); then
    printf '%s\n' 'Token acquisition failed; no NICo request was made.' >&2
    exit 1
  fi
  unset NICO_FORM

  printf 'Authorization: Bearer %s\n' "$NICO_TOKEN" |
    curl -fsS --connect-timeout 5 --max-time 20 --header @- "$P/metadata" |
    jq -e 'select(type == "object") | {version, buildTime}'
  # Insert dependent API commands here, after the successful metadata check.
)
```

The Python encoder reads the Secret through stdin and emits no trailing newline.
Using `print()` here would append a newline to the final form field and can break
authentication. Form data and bearer headers reach curl through stdin, not process
arguments. Credentials remain in memory; do not print them or enable tracing.
Retain TLS verification and the deployment's configured CA trust.

When `nicocli` is installed and its syntax verified, the metadata read below can
replace the final curl pipeline **inside the same block**. Show only the requested
interface(s). When both alternatives are requested, label them **nicocli** and
**curl** separately, never use an interface switch/dispatcher, and do not require
the user to execute both. This invocation passes
the token through the command environment, without persisting a CLI login file.

```bash
NICO_TOKEN="$NICO_TOKEN" nicocli --base-url "$NICO_BASE_URL" \
  --api-name "$NICO_API_NAME" --org "$NICO_ORG" metadata get --output json |
  jq -e 'select(type == "object") | {version, buildTime}'
```
