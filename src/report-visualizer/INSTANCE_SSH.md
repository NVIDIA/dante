# Instance SSH

DANTE owns SSH credentials, public-key setup through NICo, simulator routing and
the browser terminal. Open **Instance SSH** from DANTE's header or Managed VMs.
The page is served at `/instance-ssh/` by the existing DANTE process. NICo UI
only displays a generic SSH command and named key-group choices at launch.

Configure `global.visualizer.nico_ui.instance_terminal` in DANTE. This existing
configuration location is retained for compatibility; the terminal is not part
of NICo UI. The NICo REST proxy must be enabled; the NICo UI itself may be disabled. See `docs/examples/dsx/dante-ssh-profiles.yaml` for profile examples.

| Setting | Purpose |
| --- | --- |
| `enabled` | Enable DANTE SSH endpoints; default false |
| `profiles` | Named connections with site, tenant, guest user and address scope |
| `public_origin` | Exact external HTTPS origin behind a trusted TLS reverse proxy |
| Profile `private_key_file` | DANTE-hosted noninteractive SSH key, owner-only permissions |
| Profile `known_hosts_file` | Operator-provisioned pinned guest host trust |
| Profile `user_ids` | Allowed NICo user IDs for normal bearer authentication |
| Profile `allow_development_identity` | Explicitly allow the shared lab identity |
| Profile `bastion` | Optional jump host with its own key and host trust |
| Profile `route: simulator` | Use the packaged simulator helper and its configured credential paths |

**Register with NICo** derives the public key from the configured private key,
registers it using `POST sshkey`, and creates a site-associated SSH key group.
It reuses an existing matching key by fingerprint. Retrying after a partial
failure reuses completed API records rather than replacing credentials. The
private key is never sent to NICo or the browser. **Copy public key** is an
optional manual fallback and works through selectable text on HTTP deployments.

For a new instance, register the key first and select its named group in NICo's
launch form. For an existing Ready instance, **Configure SSH** performs the same
registration and adds the group using `PATCH instance/{id}` while preserving
existing groups. It does not reboot, reinstall, or directly edit the guest.
NICo's guest metadata/provisioning path must install the key: a successful API
association alone does not prove the guest accepts it. **Open SSH terminal**
verifies the actual connection. The guest account must already exist.

Public keys and groups are scoped to the authenticated NICo tenant. Profile
access additionally checks configured sites and users. Shared development auth
is explicitly a trusted lab mode, not individual-user authentication. DANTE must
be accessible only to the intended operators; moving SSH out of NICo UI does
not create a new authentication boundary on the same host.

DANTE requires network reachability, OpenSSH, private-key and known-hosts files.
For simulator profiles, the packaged Linux helper supplies the namespace route
from its JSON configuration. It requires Python 3, configured Kubernetes and
container-runtime access, and the existing noninteractive sudo permissions.
Missing credentials produce an actionable error; there is no fallback to a
user's local SSH agent or unknown host-key acceptance. The page and xterm assets
are packaged by `npm ci && npm run build` in `src/report-visualizer`.

Legacy helper configuration still connects, but automatic key registration
requires its `helper_config_file` to declare `private_key_file`. Profile changes
require restarting DANTE. Existing onboarding terminal commands remain usable
outside the UI, but NICo no longer generates simulator-specific commands.

Validation: report-visualizer browser tests, NICo browser/unit tests, Go race
tests for `pkg/report_visualizer`, and real SSH against the retained guest.
