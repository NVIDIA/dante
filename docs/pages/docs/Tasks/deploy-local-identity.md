<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# deploy-local-identity

## Overview

Runs a lab secret store ([OpenBao](https://openbao.org)) and OpenID Connect
provider ([Keycloak](https://www.keycloak.org)) on the workflow's SSH target and
seeds them for a DSX OS site. A site whose rendered applications set
`spec.vault` and `spec.authServices` to these endpoints then has the secret
store and identity provider it needs without any external service. The DSX OS
SBOM only points its applications at a secret store; when the store is the
site's own, the site provisions the mounts, policies and secrets before the
applications sync. This task does that provisioning from a seed plan.

The task:

- Creates a lab certificate authority and a server certificate for the
  configured address, under `data_dir/pki` on the target.
- Starts OpenBao in Docker on host networking. OpenBao serves TLS only, on
  `address` port 8200, and runs as the image's `openbao` user. Its data
  directory, `data_dir/openbao/data`, has mode `0700` and belongs to that user.
- Initializes OpenBao with one key share, unseals it, and keeps the init record
  in a `0600` file on the target. When OpenBao is sealed, for example after a
  host or Docker restart, a rerun unseals it.
- Seeds OpenBao with the `bao` CLI in the OpenBao container: the namespace, KV
  mounts, transit keys, policies and every KV entry of the seed plan, with
  generated values. The root token goes from the init record to the container
  on stdin, and each request body follows it on stdin. Neither appears on a
  command line, and the root token does not leave the target.
- Generates one secret for each Keycloak client and keeps it in OpenBao, in
  the KV v2 mount `dante-local-identity` at `keycloak/<client>`.
- Renders one Keycloak realm file: an ES256 signing key as the realm default
  (the DSX Event Bus accepts only ES256 tokens), the configured client scopes,
  an audience scope, and one confidential client-credentials client for each
  client name, with its secret from OpenBao. The file has mode `0600` and
  belongs to the Keycloak image's user.
- Starts Keycloak (HTTPS on 8543, HTTP on 8580, bound to `address`) with
  `--import-realm`. When the Keycloak image, the rendered realm (its clients,
  scopes, audience or key) or the issuer changes, the task creates the
  Keycloak container again, so that Keycloak imports the new
  realm. Keycloak then signs with a new ES256 key.
- Returns endpoints, names, paths, counts and review notes. Generated values
  never reach logs, results or reports. On the target, they are in the two services and in
  these files under `data_dir`, each with mode `0600` or `0400`: the OpenBao
  init record (unseal key and root token), the Keycloak realm file (client
  secrets), the CA key and the server key. Keycloak's master realm has no
  admin user: the task does not use Keycloak's admin API.

`data_dir` belongs to the task: deploy refuses a directory with other files
that it does not recognize as its own (its `.dante-local-identity` marker, or
the init record of an earlier deployment), and marks its own with the marker. A container that
stopped is started again. When `openbao_image`, the OpenBao user or its
configuration changes, the task creates the OpenBao container again; the data
in `data_dir` stays.

The task is idempotent. A rerun keeps the CA, the OpenBao data, the Keycloak
container (unless its image, realm or issuer changed), the client secrets, the NKeys and every KV entry that already
exists. It writes the settings again: policies, PKI roles, and the JWT auth
configuration and roles. With `overwrite: true` the task writes the KV
entries of the seed plan again, but keeps the client secrets and NKeys, so
that OpenBao and Keycloak hold the same secret.

With `pki_mounts`, `certificates` and `cluster_trust` the task also sets up
the store's trust for a site cluster after the seed. See
[Store trust](#store-trust).

## Requirements

- The workspace SSH connection, with passwordless `sudo` on the target.
- `docker`, `openssl`, `curl`, `ip` and `python3` on the target. Docker must be
  able to start containers on the target: the task starts two and does not
  prepare the host.
- `address` must already be an IPv4 address of the target host, and the site's
  nodes must be able to reach it. See
  [Choosing the address](#choosing-the-address).
- With `seed_cluster`: `helm` on the target, and the rendered site repository
  at `site_repo_dir`.
- With `cluster_trust`: `kubectl` on the target, and a kubeconfig there whose
  API server the target can reach. The cluster publishes at least one RSA
  service-account signing key.
- The target can pull the two pinned images by digest. The Keycloak image runs
  as a numeric user.
- An NGC API key (`ngc.api_key`) only when the seed plan has `ngc_api_key` fields.

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip the deployment. |
| `address` | string | — | Yes | IPv4 address on the target that both services bind to. |
| `data_dir` | string | `/var/lib/dante/local-identity` | No | Absolute directory on the target, at least two levels below `/`, for the CA, the OpenBao data and the Keycloak realm file. |
| `openbao_image` | string | — | Yes | OpenBao image pinned by digest, `repository[:tag]@sha256:<digest>`. |
| `keycloak_image` | string | — | Yes | Keycloak image pinned by digest. |
| `namespace` | string | `""` | No | OpenBao namespace the site's applications use. Empty selects the root namespace. |
| `realm` | string | `dsx` | No | Keycloak realm that issues the site's tokens. |
| `audience` | string | `dsx` | No | Audience added to every client's access tokens through the `<audience>-audience` scope. |
| `client_scopes` | list | `[]` | No | Extra client scopes created in the realm and added to every client, for example `carbide`. Not `<audience>-audience`, which the task creates. |
| `clients` | list | `[]` | No | Clients to create in addition to those the seed plan names. |
| `transit_keys` | list | `[]` | No | Transit keys created when absent, each with `name`, `type` (`rsa-2048`, `rsa-3072`, `rsa-4096`, `ecdsa-p256`, `ecdsa-p384`, `ed25519`, `aes256-gcm96`) and `exportable`. |
| `policies` | map | `{}` | No | ACL policies by name, written on every run. `root` and `default`, in any case, and names that differ only in case are refused. |
| `seed_cluster` | string | `""` | No | Rendered cluster whose secrets-operator objects list the KV entries to seed. The task generates the seed plan from the render. See [Seed plan](#seed-plan). |
| `site_repo_dir` | string | `/var/lib/dante/ncpdk/site` | No | Absolute path on the target of the rendered site's Git repository, for `seed_cluster`. |
| `repo_path` | string | `materialized_files` | No | Folder in the site repository that holds the renders, for `seed_cluster`. |
| `seed_overrides_path` | string | — | No | Local YAML file of seed overrides, applied after the built-in ones. Needs `seed_cluster`. |
| `seed_plan_path` | string | — | No | Local JSON seed plan, instead of `seed_cluster`. |
| `overwrite` | boolean | `false` | No | Replace KV entries that already exist. |
| `http_issuer` | boolean | `false` | No | For private networks only. Makes Keycloak's plain-HTTP listener (8580) its public address, so `issuer_url` and `token_url` are `http://` URLs. See [Issuer over plain HTTP](#issuer-over-plain-http). |
| `wait_timeout_seconds` | integer | `600` | No | Time allowed for both services to answer after start, 30–3600 seconds. |
| `pki_mounts` | list | `[]` | No | PKI mounts, each with `path`, `ca` (`generate` or `lab`), `common_name`, `max_ttl` (default `8760h`) and `roles` (role name to OpenBao role parameters). See [Store trust](#store-trust). |
| `certificates` | list | `[]` | No | Certificates issued into KV v2 entries, each with `pki_mount`, `role`, `common_name`, `alt_names`, `ttl`, `kv_mount` and `kv_path`. |
| `cluster_trust` | object | — | No | A JWT auth mount for a site cluster: `kubeconfig_path`, `cluster_name` or `mount` (default `jwt/k8s/<cluster_name>`), `roles`, `policies` (granted by every role), `audiences`, `ttl` (default `1h`) and `role_bindings`. See [Store trust](#store-trust). |

## Seed plan

The seed plan lists the KV entries that the site's applications read, and how
the task produces each value. Give the plan in one of two ways:

- `seed_cluster`: the task generates the plan from the rendered cluster on
  the target. Use it after the task that renders the site into
  `site_repo_dir`.
- `seed_plan_path`: a JSON file in the format below.

### Generated plan

With `seed_cluster`, the task reads the cluster's rendered Argo CD
Applications under `site_repo_dir/repo_path/<seed_cluster>/apps`. For each
Application source in the site repository, it runs `helm template` on a chart
with the Application's Helm settings, or reads the manifests of a plain
folder. It collects the `VaultStaticSecret` and `VaultDynamicSecret` objects
of these manifests. Then:

1. Each static secret adds its store entry, with type `kv-v1` or `kv-v2`
   from the object. A dynamic secret that the operator reads with `GET`
   adds a `kv-v1` entry only when an override names it; an override can set
   its type. A dynamic secret with another method is left out: the store
   computes its value on each request.
2. Each field that the object's transformation templates read
   (`get .Secrets "<field>"`, `index .Secrets "<field>"` or
   `.Secrets.<field>`) gets the kind `random_password`.
3. The most specific override that matches the entry sets the kind of its
   fields, and adds fields that the templates do not name.
4. An override without `*` that matches no entry adds its entry, as `kv-v2`
   unless it sets `type`.

The task stops with an error when:

- an entry has no fields;
- an object's store path is still a template;
- a `VaultStaticSecret`, `VaultDynamicSecret` or `VaultPKISecret` object has
  an unsupported API version, or a static secret an unsupported KV type;
- an object of an operator kind that the task does not know;
- an object uses shared transformation templates (`transformationRefs`);
- a transformation template does not parse;
- two objects read one entry with different types, or an override sets
  another type than a static secret's object;
- a source in the site repository cannot be read (a Kustomize folder, for
  example), a source names no path, chart or ref, or an Application names
  no source.

A chart that Argo CD fetches from a Helm repository is not in
the render, so the task cannot check its entries: the result's `review` lists
the chart, and an override must add the entries that the chart reads.

An entry that a `certificates` item writes is left to that certificate.

### Seed overrides

An override file is a seed plan whose `mount` and `path` can hold one `*`. In
a kind, `{*}` stands for the text that `*` matched. Among the overrides that
match an entry, the longest pattern wins; an exact pattern wins over a `*`
pattern of the same length, and a later override wins a tie.

```yaml
secrets:
  # Every registry credential holds the NGC API key.
  - {mount: kv/ngc, path: "*", fields: {key: ngc_api_key}}
  # Each client's secret, from its mount name.
  - {type: kv-v1, mount: "services/dsx/clients/*", path: issue/creds,
     fields: {client_id: "literal:{*}", secret: "keycloak_client_secret:{*}"}}
  # An entry that a chart from a Helm repository reads.
  - {mount: kv/components, path: app/db-credentials, fields: {password: random_password}}
```

The task has built-in overrides for the DSX SBOM's entries
(`src/dante/pkg/dsx/site_secrets/seed-overrides.yaml`). `seed_overrides_path`
adds a file after them, for example for the site's registry credentials.

### Plan file

```json
{
  "secrets": [
    {"type": "kv-v2", "mount": "kv/components", "path": "app/db-credentials",
     "fields": {"username": "literal:app", "password": "random_password"}},
    {"type": "kv-v1", "mount": "services/dsx/clients/carbide-event-bus", "path": "client",
     "fields": {"client_id": "literal:carbide-event-bus", "client_secret": "keycloak_client_secret:carbide-event-bus"}},
    {"type": "kv-v2", "mount": "kv/components", "path": "dsx-identity-keys/active-kid",
     "fields": {"active_kid": "transit_kid:dsx-identity-keys", "alg": "literal:RS256"}}
  ],
  "review": []
}
```

### Value kinds

Each field names how its value is produced. A trailing `?` marks a guessed kind
for review and does not change the value.

| Kind | Value |
| --- | --- |
| `literal:<text>` | The text after the colon. |
| `random_password` | 32 random URL-safe characters. |
| `random_hex32` | 32 random bytes, hexadecimal. |
| `random_base64_32` | 32 random bytes, base64. |
| `ngc_api_key` | The workflow's NGC API key. |
| `keycloak_client_secret:<client>` | The secret of that Keycloak client. The realm gets the client. |
| `ssh_host_key[:private\|public]` | One Ed25519 key, kept in OpenBao at `dante-local-identity/ssh-host-key`: the OpenSSH private key or its public line. |
| `nkey:<user\|account\|curve>:<identity>:<seed\|public>` | A NATS NKey, as the Event Bus reads them: the seed or the public key of the key named `identity`. The task generates one key per identity and keeps it in OpenBao at `dante-local-identity/nkeys/<type>/<identity>`, so fields and entries that name the same identity hold the same key, also across runs. |
| `transit_kid:<key>` | The RFC 7638 JWK thumbprint of the transit key's latest public key. |

A mount under `services/dsx/clients/<client>` also adds that client to the
realm.

## Store trust

A DSX OS site's applications do more than read KV entries. cert-manager issuers
sign from PKI mounts, the shared gateway reads its TLS certificate from KV, and
the secrets operator and other services log in with their Kubernetes
service-account tokens. These settings provision that, in this order, after the
seed:

1. `pki_mounts`: each mount is enabled when absent and its maximum lease TTL is
   set. A mount without a CA gets one: `ca: generate` creates a root in
   OpenBao, `ca: lab` imports the task's lab CA, so certificates from that
   mount chain to `ca_path`. An existing CA is kept. Roles are written on every
   run.
2. `certificates`: each certificate is issued from its PKI role and stored as a
   KV v2 entry with the fields `ca.crt`, `chain.crt`, `tls.crt` and `tls.key`.
   An existing entry is kept unless `overwrite` is `true`.
3. `cluster_trust`: the task reads the cluster's service-account issuer and
   public keys from its API server (`/.well-known/openid-configuration` and
   `/openid/v1/jwks`) through `kubeconfig_path`, enables a JWT auth method at
   the mount, configures it with those keys and the issuer, and writes one role
   per name in `roles`. Each role accepts tokens whose audience is the
   cluster's issuer or one of `audiences`, and grants `policies` and the
   role's own `role_bindings.<role>.policies`. The
   configuration and roles are rewritten on every run, so a rerun after the
   cluster's keys change picks up the new keys. A role that an earlier run
   wrote and that is no longer in `roles` is deleted from the mount; the task
   records its roles in `dante-local-identity` before it writes them and
   leaves other roles on the mount alone. `roles` needs at least one role, so
   to turn cluster trust off or move it to another mount, delete the roles
   that the task wrote from the mount in OpenBao.

`cluster_trust.role_bindings` limits each role to the tokens of given service
accounts. Every role in `roles` needs a binding with `bound_subject`, or with
a `sub` pattern in `bound_claims`:

- `bound_subject`: the exact `sub` claim of one service account,
  `system:serviceaccount:<namespace>:<name>`, such as
  `system:serviceaccount:cert-manager:cert-manager`.
- `bound_claims`: claims and the glob pattern that each must match, such as
  `sub: "system:serviceaccount:*:vault-secrets-reader"`. A `sub` pattern
  starts with `system:serviceaccount:` and fixes the namespace or the name.
  Other claims add checks. The task refuses a
  pattern that matches every service account, such as
  `system:serviceaccount:*:*`.

`role_bindings.<role>.policies` lists the policies that only this role
grants, in addition to `cluster_trust.policies`. Give each role a policy that
names the paths its service reads or signs at. Every policy that a role
grants must be in `policies`, so that the task can check it. The task reads
the paths of each such policy, in HCL or JSON syntax, and refuses a policy
with a path that:

- is made only of wildcards, such as `"*"` or `"+/*"`, and so covers every
  mount;
- can match a path under `sys/`, `auth/` or `identity/`, where a token could
  change the store's policies, auth methods, roles or its own entity's
  policies. The token's own
  `auth/token/lookup-self`, `renew-self` and `revoke-self` are allowed.

It also refuses a policy whose paths it cannot read, and a base64-encoded
policy. The roles do not get
OpenBao's `default` policy, which can be changed outside the task: a role
that needs its token's self-service paths, such as `auth/token/renew-self`,
names a policy that grants them.

The task refuses a role without a binding, or with such a policy, before any
task of the workflow runs. Each run writes the bindings and the
policies of each role again.

The cluster must exist before the task runs with `cluster_trust`. In a workflow
that also creates the cluster, run this task after the task that creates it.

## Choosing the address

The site's nodes reach both services at `address`, and the issuer in every
token names it. On a simulated DSX site whose networks run inside a host
container (`deploy-dsx-site` with `host_container.enabled`), the site gateways
such as `10.44.0.1` live in that container's network namespace, not on the
host, so the task cannot bind them. Use the host's Docker bridge address
instead (`172.17.0.1` with Docker's defaults). Guests reach it through their
gateway, the host container, which routes the bridge network out of its own
interface and masquerades guest traffic. No route on the host is needed for
the guests to reach the services. A host-side client that must reach the
guests, such as `kubectl` against a cluster on the site, needs a route to the
site networks through the container.

The server certificate names `address`. To change the address, run
[destroy-local-identity](destroy-local-identity.md) with `purge: true`, then
deploy again; a rerun with another address stops with an error.

## Issuer over plain HTTP

By default Keycloak's public address is its HTTPS listener, whose certificate
comes from the lab CA, and tokens carry that `https://` issuer. A site
application that does strict OpenID Connect discovery must then trust the lab
CA. A client that cannot be given a private CA cannot use the default issuer.

`http_issuer: true` makes the plain-HTTP listener the public address instead.
Every token then carries an `http://` issuer, and clients of the issuer do not
need the lab CA. Clients of OpenBao still need it. Use it only on a private network: tokens and client secrets travel
unencrypted between the cluster and the host, and anything that requires an
`https://` issuer rejects these tokens. In this mode the realm accepts
requests without TLS.

When `http_issuer` changes, the task creates the Keycloak container again
with the new issuer. Keycloak then signs with a new key, and tokens that it
signed before are no longer valid.

## Results

| Field | Description |
| --- | --- |
| `address`, `realm` | The configured address and realm. |
| `vault_address` | OpenBao's TLS URL for `spec.vault.address`. Clients trust `ca_path`. |
| `namespace` | OpenBao namespace for `spec.vault.namespace`. |
| `issuer_url`, `jwks_url`, `token_url`, `audience` | Values for `spec.authServices.oauth`. |
| `ca_path` | Lab CA on the target, for consumers that verify TLS. |
| `clients`, `transit_keys`, `active_kids` | What the seed created or found. |
| `review` | Notes from the seed plan, such as the charts that a generated plan did not read. |
| `kv_written`, `kv_kept` | KV entries written and existing entries kept. |
| `pki_mounts`, `certificates` | PKI mounts and certificate KV entries set up or kept. |
| `cluster_trust_mount`, `cluster_issuer` | The JWT auth mount and the cluster's service-account issuer it trusts. |
| `validation` | `seeded`, or `dry-run`. |

## Example

Add this to a workspace whose SSH connection is configured. Keep runtime
defaults in the workspace YAML.

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888

tasks:
  deploy-local-identity:
    address: 192.0.2.10
    openbao_image: quay.io/openbao/openbao:2.4.1@sha256:<digest>
    keycloak_image: quay.io/keycloak/keycloak:26.4.2@sha256:<digest>
    namespace: dsx
    realm: dsx
    audience: dsx
    client_scopes: [carbide]
    transit_keys:
      - name: dsx-identity-keys
        type: rsa-2048
        exportable: true
    policies:
      site-secrets-read: |
        path "kv/data/components/*" { capabilities = ["read"] }
      site-pki-sign: |
        path "pki/site-example-com/sign/site-backend" { capabilities = ["create", "update"] }
    seed_cluster: site
    pki_mounts:
      - path: pki/site-example-com
        ca: lab
        roles:
          site-backend:
            allowed_domains: site.example.com
            allow_subdomains: true
            allow_bare_domains: true
            max_ttl: 8640h
    certificates:
      - pki_mount: pki/site-example-com
        role: site-backend
        common_name: "*.site.example.com"
        alt_names: [site.example.com]
        ttl: 720h
        kv_mount: kv/ssl-certificate
        kv_path: site-example-com
    cluster_trust:
      kubeconfig_path: /var/lib/dante/site.kubeconfig
      cluster_name: site
      roles: [vault-secrets-reader, cert-manager-pki]
      role_bindings:
        vault-secrets-reader:
          bound_claims: {sub: "system:serviceaccount:*:vault-secrets-reader"}
          policies: [site-secrets-read]
        cert-manager-pki:
          bound_subject: system:serviceaccount:cert-manager:cert-manager
          policies: [site-pki-sign]

workflows:
  deploy-local-identity:
    - deploy-local-identity
```

## Dry run

With `global.exec_mode: dry-run` the task validates the configuration and a
`seed_plan_path` file and reports the planned endpoints, PKI mounts, certificate entries
and cluster trust mount with `validation: dry-run`. It does not connect to the
target, read the render, start containers or generate values. With
`seed_cluster`, the generated plan is not checked, and the planned `clients`
are the configured `clients` only.

## Teardown

[destroy-local-identity](destroy-local-identity.md) removes both containers
and, with `purge: true`, `data_dir`.
