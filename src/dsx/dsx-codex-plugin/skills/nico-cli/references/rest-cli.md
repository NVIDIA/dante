<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Set up the REST CLI (`nicocli`)

Read the shared [CLI/auth reference](../../nico/references/cli-and-auth.md) for
operational flag placement and authorization troubleshooting. This procedure adds
installation, configuration creation, and verification.
Command examples below support agent execution and explicit command requests.
Summarize setup and verification in prose by default; installing or repairing the
CLI does not itself request command output. Show only the requested interface(s)
under [presentation](../../nico/references/response-presentation.md#show-commands-only-when-requested).

## Install or reuse

Inspect `command -v nicocli`, the resolved binary's `--version` and `--help`, and
the chosen deployment release. The reviewed source reports the embedded OpenAPI
version through `--version`; record the source commit as well for a source build.
Reuse a compatible client. Do not overwrite a managed installation just because
another version is available.

For a new source build, inspect the matching `rest-api/go.mod` and build target.
At the revision below, Go 1.26.4 is required; Git and make support the documented
path. Keep a new checkout in a user-owned build directory outside the plugin, using
`https://github.com/dsx-ai-factory/infra-controller.git` and the selected release/ref.
Do not assume `go install ...@latest` works: the monorepo has local replacements.

From the checkout's **`rest-api/` directory**, after creating the destination:

```sh
make nico-cli INSTALL_DIR="$HOME/.local/bin"
"$HOME/.local/bin/nicocli" --version
"$HOME/.local/bin/nicocli" --help
```

The default destination without `INSTALL_DIR` is `$(go env GOPATH)/bin`. If make is
unavailable but the correct Go toolchain is present, the reviewed target is just:

```sh
go build -o "$HOME/.local/bin/nicocli" ./cli/cmd/cli
```

Build natively for the execution host. Check inherited Go target overrides if the
binary has the wrong format. Preserve an existing binary until the new build has
succeeded. Verify PATH in a fresh shell, including collisions with older clients.
Do not run `make kind-reset`, `make clean`, or a deployment target to install a CLI.

Some REST API images include `/app/nicocli`; this is an alternative for an existing
authorized container/pod, not a reason to deploy one. Verify the selected image and
explicit Kubernetes context/namespace first. Distroless images may have no shell;
execute the binary directly. Pod-local localhost and credentials are not workstation
configuration. Avoid putting bearer values on an `exec` command line.

## Create or select an environment

Prefer an existing matching config. Default is `~/.nico/config.yaml`; use a distinct
`~/.nico/config.<environment>.yaml` for a new environment or identity. Names under
`config*.yaml` are also discoverable by the TUI. Provider and tenant organizations
can need separate configs.

`nicocli --config <absolute-config-path> init` creates a sample and refuses an
existing file in the reviewed implementation. Use it only for a new file, then
replace development endpoint, organization, and auth defaults before any network
call. Alternatively write the selected fields directly with a YAML serializer.
Preserve existing configurations instead of copying another environment's tokens.

Minimal nonsecret shape, with every illustrative value replaced before use:

```yaml
api:
  base: https://nico.example.invalid
  org: chosen-organization
  name: nico
```

`api.base` is the REST server base (including a real gateway prefix if needed), not
the full `/v2/org/.../nico` resource URL or UI address. The CLI appends operation
paths. Use the actual deployment path segment for `api.name`.

Before authentication and verification, resolve flags > environment > config for
connection fields. `--config` overrides `NICO_CONFIG`, but selecting a file does
not neutralize `NICO_BASE_URL`, `NICO_ORG`, `NICO_TOKEN`, or other auth overrides.
Inspect their presence and nonsecret routing values; never dump all `NICO_*` values.
Isolate conflicting overrides in the child process for this profile, preserving
the user's shell and the intentionally selected credential source. Login may save
effective environment values into the selected file, making this check necessary
before login as well as API calls.

Keep this isolation in every later invocation and the onboarding handoff. For
example, when only the inherited base URL and bearer conflict with a config that
uses the chosen token command, the Unix invocation starts with
`env -u NICO_BASE_URL -u NICO_TOKEN nicocli --config <path>`. Extend the unset list
only for other observed conflicts; don't strip variables needed by the trusted
helper. Verify with that isolation and report the effective target and readiness.
When commands are requested, include the necessary isolation in the raw invocation;
a bare `--config` command would silently reintroduce the wrong environment. Do not
make a local launcher a prerequisite for commands shown to the user.

## Configure the selected authentication method

Use one intended auth path and preserve credentials outside chat. Store secret
material via protected config, inherited environment from a trusted launcher, or
an existing trusted token command. These YAML keys contain values, not arbitrary
secret-file references: when a user supplies a credential file path, consume its
value privately in a process or use a trusted helper rather than storing the path
as the token. Do not assume `${VAR}` in YAML expands.

| Method | Configuration and action |
| --- | --- |
| Existing bearer | `auth.token` or inherited `NICO_TOKEN`; make the verification request directly. `login` is not needed for a valid bearer. |
| Token command | `auth.token_command` or `NICO_TOKEN_COMMAND` (`NICO_AUTH_SCRIPT` alias). The command returns the bearer on stdout to the CLI; never run it bare into tool output. `nicocli --config <path> login` can acquire and persist it. |
| OIDC client credentials | `auth.oidc.token_url`, `client_id`, `client_secret`, and required `scopes`, `client_auth_method`, `token_parameters`. Use the real issuer settings, with no stale username/password selecting another grant. Run `nicocli --config <path> login`. |
| OIDC user login | Use the supported deployment login flow. The reviewed CLI supports a password grant and refresh tokens; it does not imply browser/PKCE support. An interactive password prompt requires the user's own terminal; when they request the command, use `nicocli --config <path> login --username <user>`. If the issuer needs SSO/MFA, use its approved external login/token helper instead. |
| NGC key | `auth.api_key.key`, with `authn_url` for legacy keys. `nvapi-` keys are accepted as bearers by this client; legacy keys require exchange. Use only when supported by the deployment and run the selected config's `login`. |

OIDC client-credentials extras are supported at the reviewed revision: scopes are a
list, token parameters a map of nonsecret fields such as audience, and client auth
method is `client_secret_post` or `client_secret_basic`. Do not assume the sample
`nico-dev` realm, `nico-api` client, or `openid` scope is correct for the deployment.
Check installed help/source before using these fields with an older binary.

Login persists bearer/refresh tokens in the selected file. Ensure permissions are
0600 before and after login; existing permissions may not be tightened by a write.
A stale `auth.token` can take precedence over a newly acquired OIDC/API-key token;
resolve conflicting methods in the selected profile without clearing unrelated
environments. A configured OIDC login may be noninteractive; do not expect a bare
`login` to always prompt for a missing password. Use the explicit username path or
the supported external credential source.

## Verify and troubleshoot

Inspect installed `site list --help`, then use the selected profile for an authorized
read, for example:

```sh
nicocli --config <absolute-config-path> site list --all --output json
```

Bound subprocess runtime; auth helpers/login may wait even when API requests have
timeouts. A successful response establishes access to that operation in the selected
organization; an empty list is not a connection failure. If this identity cannot
list sites, use another known authorized inventory read. Do not probe
provider/tenant/service-account `current` initialization endpoints merely as a
connectivity check, or create a Site to make the list nonempty. Do not claim provider
or write permissions from a successful tenant read.

- Wrong binary or flags: resolve PATH and matching CLI help/schema before rebuilding.
- Wrong target or 404: check base URL, gateway prefix, organization and API segment.
- DNS, refused connection, timeout: check the selected route/VPN/tunnel and proxy;
  keep any port forward scoped to the intended context and local listener.
- TLS failure: use the valid server hostname and configured platform trust/CA
  mechanism. Use only certificate options supported by the installed CLI; do not
  invent `--root-ca` or disable verification.
- 401/403: inspect method, expiry, effective org/issuer/audience/scopes and role mapping
  through nonsecret evidence. Refresh only the selected credential source; do not
  change issuer policy or cycle through organizations.

Avoid `--debug` as the default diagnostic path. Older guidance warns of full secret
output; the reviewed code now redacts recognized fields but that is version- and
field-dependent. Keep config, token-command output, and raw auth errors private.

## Sources and version notes

Reviewed 2026-09-16 against upstream commit
`57a219e5f425376c0556b94a8f8469a8a149d855`. Match the deployment rather than requiring
this revision. Sources:

- [Installation guidance](https://github.com/dsx-ai-factory/infra-controller/blob/57a219e5f425376c0556b94a8f8469a8a149d855/rest-api/cli/INSTALL.md), [build target](https://github.com/dsx-ai-factory/infra-controller/blob/57a219e5f425376c0556b94a8f8469a8a149d855/rest-api/Makefile), [Go requirement](https://github.com/dsx-ai-factory/infra-controller/blob/57a219e5f425376c0556b94a8f8469a8a149d855/rest-api/go.mod).
- [CLI guide](https://github.com/dsx-ai-factory/infra-controller/blob/57a219e5f425376c0556b94a8f8469a8a149d855/rest-api/cli/README.md).
- [Config schema/persistence](https://github.com/dsx-ai-factory/infra-controller/blob/57a219e5f425376c0556b94a8f8469a8a149d855/rest-api/cli/pkg/config.go), [login/init](https://github.com/dsx-ai-factory/infra-controller/blob/57a219e5f425376c0556b94a8f8469a8a149d855/rest-api/cli/pkg/auth.go), [environment overrides](https://github.com/dsx-ai-factory/infra-controller/blob/57a219e5f425376c0556b94a8f8469a8a149d855/rest-api/cli/pkg/env.go).
- [Flags/version/debug](https://github.com/dsx-ai-factory/infra-controller/blob/57a219e5f425376c0556b94a8f8469a8a149d855/rest-api/cli/pkg/app.go), [command credential resolution](https://github.com/dsx-ai-factory/infra-controller/blob/57a219e5f425376c0556b94a8f8469a8a149d855/rest-api/cli/pkg/commands.go).
