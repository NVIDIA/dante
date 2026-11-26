---
name: deploy-container-azure-vm
description: Use this skill when the user asks to deploy a container onto Azure by creating a Linux VM with the Azure CLI and exposing the same public ports as the slim-kit Helm chart.
disable-model-invocation: true
---

## Dante Skill Source

This bundled skill is maintained in Dante under `src/skills`. Keep the guidance here aligned with the Dante tasks and charts it references.

Deploy a single container on an Azure Linux VM using the Azure CLI, with public ports exposed directly on the VM.

> **SHELL: ALWAYS use `bash`. NEVER use `sh`. NEVER use `/bin/sh`. NEVER use `sh -c`.**
>
> Every shell command, every fenced code block, and every Bash-tool / `run_shell` invocation in this skill MUST be executed under `bash`. Running these snippets with `sh` WILL fail — they rely on Bash-only features such as `set -euo pipefail`, `[[ ... ]]`, `$'...'`, arrays, `<(...)` process substitution, and `${var//x/y}` expansion. If a shell script file is written, its shebang MUST be `#!/usr/bin/env bash`. If a subshell is required, use `bash -c`, not `sh -c`. This rule is unconditional and applies even if a tool's default interpreter is `sh` — override it.

Never assume the Azure subscription, region, VNet, resource group, VM name, container image, registry server, registry username, or registry password source from prior conversation state or the currently selected Azure CLI account. Discover current choices from Azure CLI output and ask the user to confirm them before proceeding.

The agent must explicitly prompt the user only for the inputs called out below. It must not guess them, infer them from prior turns, or silently reuse older values.

## Required behavior

1. Prompt for subscription choice first:
   - `az account list --query "[].{name:name,id:id,isDefault:isDefault}" -o table`
   - show the CLI output to the user and ask them to choose explicitly
   - do not silently reuse the current default subscription
   - do not auto-select a subscription even if one is marked default or was used in a prior turn
   - stop and wait for the user's choice before continuing
2. Ask explicitly for only these user inputs before deployment:
   - `session_id`
   - `resource_group`
   - `location`
   - the full `image` reference
   - `registry_username`
   - `registry_password_env_var`
   Do not ask for `name`, `vnet_name`, `subnet_name`, `key_vault_name`, `secret_name`, or CIDR ranges up front.
3. Ask explicitly whether the image is public or private.
   - do not infer this
   - do not default or suggest a registry host
4. Ask explicitly whether to reuse an existing VNet/subnet or create a new one.
   - this is required
   - do not skip this question
   - list existing VNets first with `az network vnet list --subscription <subscription> -o table`
   - if the user wants to reuse one, ask them which VNet and subnet to use
   - if the user wants a new one, do not ask them for names or CIDRs; generate them from the session id
5. If the image is private, collect only:
   - `registry_server`
   - `registry_username`
   - the environment variable name that contains the registry password
   Resolve that password at execution time from the named environment variable.
   Do not ask the user to paste the raw password value into the chat when an env var is available.
   If the user did not explicitly provide `registry_username` and `registry_password_env_var`, stop and ask for them instead of guessing.
6. Generate derived names automatically:
   - VM name from `session_id`
   - if creating a new VNet, VNet name and subnet name from `session_id`
   - Key Vault name from `session_id` and region
   - secret name as a stable internal default
   Do not ask the user for these unless they explicitly want to override them.
7. Always create a Key Vault for the deployment.
   - do not ask the user whether to create one
   - for public images it may remain unused, which is acceptable
8. Tag the resource group and created resources with:
   - `session_id=<session_id>`
   - `managed_by=deploy-container-azure-vm`
   - `vm_name=<name>`
9. Create explicit networking resources:
   - `Standard` public IP
   - NSG with `80/tcp`, `8080/tcp`, `443/udp`, and `22/tcp` unless SSH is disabled
   - NIC attached to the selected subnet
10. Create a Linux VM with:
   - Ubuntu 22.04
   - system-assigned managed identity
   - generated SSH keys
   - cloud-init that installs Docker and a retrying `slim-kit-bootstrap` systemd unit
   - do not start `slim-kit-bootstrap` from cloud-init
11. Never place registry secrets in cloud-init.
12. If private registry auth is needed, store the password in Key Vault, grant the VM identity `get` on that secret before guest bootstrap depends on it, and fetch it from the VM at runtime before `docker login`.
13. Install the Azure NVIDIA GPU driver extension, then wait until both of these are true before starting the container:
   - `nvidia-smi` succeeds
   - Docker reports an `nvidia` runtime in `docker info`
   Configure and verify `nvidia-container-toolkit` as part of that readiness loop.
14. After the runtime setup step, verify on the guest that Docker reports the NVIDIA runtime and that `slim-kit` is actually `running` before reporting success.
15. Run the container with:
   - `-p 80:49100/tcp`
   - `-p 443:47998/udp`
   - `-p 8080:8080/tcp`
16. Print:
   - session id
   - subscription
   - resource group
   - VM name
   - region
   - VNet
   - subnet
   - public IP resource
   - NSG
   - public IP
   - SSH username
   - exact SSH command
   - image
   - ports

## Inputs

- `subscription` required
- `session_id` required
- `resource_group` required
- `name` derived from `session_id` by default
- `location` required
- `vnet_name` required only when reusing an existing VNet
- `subnet_name` required only when reusing an existing VNet
- `reuse_existing_vnet` required
- `image` required
- `registry_username` required
- `registry_password_env_var` required
- `vm_size` optional, default `Standard_D4s_v5`
- `admin_username` optional, default `azureuser`
- `dns_label` optional
- `open_ssh` optional, default `true`
- `create_vnet` derived from `reuse_existing_vnet`
- `vnet_address_prefix` auto-generated when creating a VNet
- `subnet_address_prefix` auto-generated when creating a VNet
- `vnet_resource_group` optional
- `key_vault_name` auto-generated
- `secret_name` auto-generated
- `registry_server` optional
- `registry_username` required for private images
- `registry_password_env_var` required for private images

## Inline Procedure

Run this from a shell after replacing placeholder values:

```bash
python3 - <<'PY'
import json, os, shutil, subprocess, sys, tempfile, textwrap
from pathlib import Path

SUBSCRIPTION = "<subscription>"
SESSION_ID = "<session-id>"
RESOURCE_GROUP = "<resource-group>"
NAME = "<vm-name>"
LOCATION = "<region>"
VNET_NAME = "<vnet-name>"
SUBNET_NAME = "<subnet-name>"
REUSE_EXISTING_VNET = os.environ.get("REUSE_EXISTING_VNET", "").lower()
VNET_RESOURCE_GROUP = os.environ.get("VNET_RESOURCE_GROUP", RESOURCE_GROUP)
CREATE_VNET = os.environ.get("CREATE_VNET", "false").lower() == "true"
VNET_ADDRESS_PREFIX = os.environ.get("VNET_ADDRESS_PREFIX", "")
SUBNET_ADDRESS_PREFIX = os.environ.get("SUBNET_ADDRESS_PREFIX", "")
IMAGE = "<container-image>"
VM_SIZE = os.environ.get("VM_SIZE", "Standard_D4s_v5")
ADMIN_USERNAME = os.environ.get("ADMIN_USERNAME", "azureuser")
DNS_LABEL = os.environ.get("DNS_LABEL", "")
OPEN_SSH = os.environ.get("OPEN_SSH", "true").lower() != "false"
KEY_VAULT_NAME = os.environ.get("KEY_VAULT_NAME", "")
SECRET_NAME = os.environ.get("SECRET_NAME", "")
REGISTRY_SERVER = os.environ.get("REGISTRY_SERVER", "")
REGISTRY_USERNAME = os.environ.get("REGISTRY_USERNAME", "")
REGISTRY_PASSWORD_ENV_VAR = os.environ.get("REGISTRY_PASSWORD_ENV_VAR", "")
REGISTRY_PASSWORD = os.environ.get(REGISTRY_PASSWORD_ENV_VAR, "") if REGISTRY_PASSWORD_ENV_VAR else ""
AZURE_DRIVER_VERSION = "535.161"
UBUNTU_IMAGE = "Canonical:0001-com-ubuntu-server-jammy:22_04-lts:latest"

def fail(msg):
    print(msg, file=sys.stderr)
    sys.exit(1)

def run(cmd):
    return subprocess.run(cmd, text=True, capture_output=True, check=False, env=os.environ.copy())

def run_ok(cmd, msg):
    r = run(cmd)
    if r.returncode != 0:
        fail(f"{msg}:\n{r.stderr.strip() or r.stdout.strip() or 'unknown error'}")
    return r

def json_ok(cmd, msg):
    return json.loads(run_ok(cmd, msg).stdout)

for required in ("az",):
    if shutil.which(required) is None:
        fail(f"Required command not found: {required}")

if run(["az", "account", "show", "-o", "json"]).returncode != 0:
    fail("Azure CLI is not logged in. Run 'az login' first.")

if REUSE_EXISTING_VNET not in {"true", "false"}:
    fail("Set REUSE_EXISTING_VNET to true or false so the VNet choice is explicit.")

if not IMAGE.strip():
    fail("IMAGE is required and must be explicitly provided.")

tags = [f"session_id={SESSION_ID}", "managed_by=deploy-container-azure-vm", f"vm_name={NAME}"]
run_ok(["az", "account", "set", "--subscription", SUBSCRIPTION], "Failed to select Azure subscription")
run_ok(["az", "group", "create", "--name", RESOURCE_GROUP, "--location", LOCATION, "--tags", *tags, "-o", "json"], "Failed to create resource group")

if CREATE_VNET:
    if not VNET_ADDRESS_PREFIX or not SUBNET_ADDRESS_PREFIX:
        fail("Creating a VNet requires VNET_ADDRESS_PREFIX and SUBNET_ADDRESS_PREFIX.")
    run_ok([
        "az", "network", "vnet", "create",
        "--resource-group", VNET_RESOURCE_GROUP,
        "--location", LOCATION,
        "--name", VNET_NAME,
        "--address-prefixes", VNET_ADDRESS_PREFIX,
        "--subnet-name", SUBNET_NAME,
        "--subnet-prefixes", SUBNET_ADDRESS_PREFIX,
        "--tags", *tags, "-o", "json"
    ], "Failed to create VNet and subnet")

subnet_id = run_ok([
    "az", "network", "vnet", "subnet", "show",
    "--resource-group", VNET_RESOURCE_GROUP,
    "--vnet-name", VNET_NAME,
    "--name", SUBNET_NAME,
    "--query", "id", "-o", "tsv"
], "Failed to resolve subnet").stdout.strip()

vault_uri = ""
if REGISTRY_SERVER or REGISTRY_USERNAME or REGISTRY_PASSWORD_ENV_VAR:
    if not all([REGISTRY_SERVER, REGISTRY_USERNAME, REGISTRY_PASSWORD_ENV_VAR, KEY_VAULT_NAME, SECRET_NAME]):
        fail("Private images require REGISTRY_SERVER, REGISTRY_USERNAME, REGISTRY_PASSWORD_ENV_VAR, KEY_VAULT_NAME, and SECRET_NAME.")
    if not REGISTRY_PASSWORD:
        fail(f"Environment variable {REGISTRY_PASSWORD_ENV_VAR!r} is not set or is empty.")
    if run(["az", "keyvault", "show", "--name", KEY_VAULT_NAME, "-o", "json"]).returncode != 0:
        run_ok([
            "az", "keyvault", "create",
            "--name", KEY_VAULT_NAME,
            "--resource-group", RESOURCE_GROUP,
            "--location", LOCATION,
            "--enable-rbac-authorization", "false",
            "--tags", *tags, "-o", "json"
        ], "Failed to create Key Vault")
    vault = json_ok(["az", "keyvault", "show", "--name", KEY_VAULT_NAME, "-o", "json"], "Failed to query Key Vault")
    vault_uri = vault["properties"]["vaultUri"]
    with tempfile.NamedTemporaryFile("w", delete=False, encoding="utf-8") as secret_file:
        secret_file.write(REGISTRY_PASSWORD)
        secret_path = secret_file.name
    try:
        run_ok([
            "az", "keyvault", "secret", "set",
            "--vault-name", KEY_VAULT_NAME,
            "--name", SECRET_NAME,
            "--file", secret_path,
            "--encoding", "utf-8", "-o", "json"
        ], "Failed to write registry secret to Key Vault")
    finally:
        Path(secret_path).unlink(missing_ok=True)

fetch_secret = ""
if REGISTRY_SERVER:
    fetch_secret = textwrap.dedent(f"""\
    get_secret() {{
      for attempt in $(seq 1 30); do
        TOKEN_JSON="$(curl -fsS -H Metadata:true "http://169.254.169.254/metadata/identity/oauth2/token?api-version=2018-02-01&resource=https://vault.azure.net" || true)"
        TOKEN="$(printf %s "$TOKEN_JSON" | python3 -c 'import json,sys; data=sys.stdin.read().strip(); print(json.loads(data)["access_token"] if data else "")' 2>/dev/null || true)"
        if [ -n "${{TOKEN:-}}" ]; then
          SECRET_JSON="$(curl -fsS -H "Authorization: Bearer $TOKEN" "{vault_uri}secrets/{SECRET_NAME}?api-version=7.4" || true)"
          SECRET="$(printf %s "$SECRET_JSON" | python3 -c 'import json,sys; data=sys.stdin.read().strip(); print(json.loads(data)["value"] if data else "")' 2>/dev/null || true)"
          if [ -n "${{SECRET:-}}" ]; then
            printf %s "$SECRET"
            return 0
          fi
        fi
        sleep 10
      done
      return 1
    }}
    SECRET_VALUE="$(get_secret)"
    if [ -z "${{SECRET_VALUE:-}}" ]; then
      echo "registry secret is not available yet; exiting so systemd retries later" >&2
      exit 1
    fi
    printf %s "$SECRET_VALUE" | docker login {REGISTRY_SERVER!r} --username {REGISTRY_USERNAME!r} --password-stdin
    """)

bootstrap = textwrap.dedent(f"""\
#!/usr/bin/env bash
set -euo pipefail
{fetch_secret.rstrip()}
if ! command -v nvidia-smi >/dev/null 2>&1; then
  echo "nvidia-smi is not available yet; exiting so systemd retries later" >&2
  exit 1
fi
if ! docker info 2>/dev/null | grep -qi 'nvidia'; then
  echo "docker nvidia runtime is not available yet; exiting so systemd retries later" >&2
  exit 1
fi
docker rm -f slim-kit >/dev/null 2>&1 || true
docker run -d --restart always --name slim-kit --gpus all \\
  -p 80:49100/tcp \\
  -p 443:47998/udp \\
  -p 8080:8080/tcp \\
  {IMAGE!r}
""").strip() + "\n"

service = textwrap.dedent("""\
[Unit]
Description=Start slim-kit container
After=network-online.target docker.service
Wants=network-online.target

[Service]
Type=oneshot
ExecStart=/usr/local/bin/start-slim-kit.sh
RemainAfterExit=yes
Restart=on-failure
RestartSec=20

[Install]
WantedBy=multi-user.target
""")

cloud_init = "\n".join([
    "#cloud-config",
    "package_update: true",
    "packages:",
    "  - ca-certificates",
    "  - curl",
    "  - docker.io",
    "  - gnupg",
    "  - lsb-release",
    "write_files:",
    "  - path: /usr/local/bin/start-slim-kit.sh",
    '    permissions: "0755"',
    "    content: |",
    textwrap.indent(bootstrap.rstrip("\n"), " " * 6),
    "  - path: /etc/systemd/system/slim-kit-bootstrap.service",
    '    permissions: "0644"',
    "    content: |",
    textwrap.indent(service.rstrip("\n"), " " * 6),
    "runcmd:",
    "  - systemctl enable --now docker",
    "  - systemctl daemon-reload",
]) + "\n"

with tempfile.NamedTemporaryFile("w", delete=False, encoding="utf-8") as ci:
    ci.write(cloud_init)
    cloud_init_path = ci.name

pip_name = f"{NAME}-pip"
cmd = ["az", "network", "public-ip", "create", "--resource-group", RESOURCE_GROUP, "--location", LOCATION, "--name", pip_name, "--sku", "Standard", "--allocation-method", "Static", "--tags", *tags, "-o", "json"]
if DNS_LABEL:
    cmd += ["--dns-name", DNS_LABEL]
run_ok(cmd, "Failed to create public IP")

nsg_name = f"{NAME}-nsg"
run_ok(["az", "network", "nsg", "create", "--resource-group", RESOURCE_GROUP, "--location", LOCATION, "--name", nsg_name, "--tags", *tags, "-o", "json"], "Failed to create NSG")
rules = [("allow-container-tcp-80","300","Tcp","80"),("allow-container-tcp-8080","310","Tcp","8080"),("allow-container-udp-443","320","Udp","443")]
if OPEN_SSH:
    rules.append(("allow-ssh-22","330","Tcp","22"))
for rule_name, priority, protocol, port in rules:
    run_ok([
        "az", "network", "nsg", "rule", "create",
        "--resource-group", RESOURCE_GROUP,
        "--nsg-name", nsg_name,
        "--name", rule_name,
        "--priority", priority,
        "--access", "Allow",
        "--direction", "Inbound",
        "--protocol", protocol,
        "--source-address-prefixes", "*",
        "--source-port-ranges", "*",
        "--destination-address-prefixes", "*",
        "--destination-port-ranges", port, "-o", "json"
    ], f"Failed to create NSG rule {rule_name}")

nic = json_ok([
    "az", "network", "nic", "create",
    "--resource-group", RESOURCE_GROUP,
    "--location", LOCATION,
    "--name", f"{NAME}-nic",
    "--subnet", subnet_id,
    "--network-security-group", nsg_name,
    "--public-ip-address", pip_name,
    "--tags", *tags, "-o", "json"
], "Failed to create NIC")
nic_id = nic["NewNIC"]["id"]

try:
    run_ok([
        "az", "vm", "create",
        "--resource-group", RESOURCE_GROUP,
        "--name", NAME,
        "--location", LOCATION,
        "--image", UBUNTU_IMAGE,
        "--size", VM_SIZE,
        "--admin-username", ADMIN_USERNAME,
        "--generate-ssh-keys",
        "--assign-identity", "[system]",
        "--nics", nic_id,
        "--tags", *tags,
        "--custom-data", cloud_init_path,
        "-o", "json"
    ], "Failed to create VM")
finally:
    Path(cloud_init_path).unlink(missing_ok=True)

if REGISTRY_SERVER:
    principal_id = run_ok([
        "az", "vm", "show",
        "--resource-group", RESOURCE_GROUP,
        "--name", NAME,
        "--query", "identity.principalId",
        "-o", "tsv"
    ], "Failed to resolve VM principal id").stdout.strip()
    run_ok([
        "az", "keyvault", "set-policy",
        "--name", KEY_VAULT_NAME,
        "--object-id", principal_id,
        "--secret-permissions", "get",
        "-o", "json"
    ], "Failed to grant Key Vault access")

run_ok([
    "az", "vm", "extension", "set",
    "--resource-group", RESOURCE_GROUP,
    "--vm-name", NAME,
    "--name", "NvidiaGpuDriverLinux",
    "--publisher", "Microsoft.HpcCompute",
    "--settings", json.dumps({"driverVersion": AZURE_DRIVER_VERSION})
], "Failed to install GPU driver extension")

import time
for _ in range(60):
    extension_state = run_ok([
        "az", "vm", "extension", "show",
        "--resource-group", RESOURCE_GROUP,
        "--vm-name", NAME,
        "--name", "NvidiaGpuDriverLinux",
        "--query", "provisioningState",
        "-o", "tsv"
    ], "Failed to query Azure GPU extension state").stdout.strip()
    if extension_state == "Succeeded":
        break
    if extension_state == "Failed":
        fail("Azure NVIDIA GPU driver extension failed.")
    time.sleep(10)
else:
    fail("Timed out waiting for Azure NVIDIA GPU driver extension to finish.")

run_ok([
    "az", "vm", "run-command", "invoke",
    "--resource-group", RESOURCE_GROUP,
    "--name", NAME,
    "--command-id", "RunShellScript",
    "--scripts",
    "set -euo pipefail",
    "sudo apt-get update",
    "sudo apt-get install -y ca-certificates curl gnupg",
    "curl -fsSL https://nvidia.github.io/libnvidia-container/gpgkey | sudo gpg --dearmor -o /usr/share/keyrings/nvidia-container-toolkit-keyring.gpg",
    \"curl -s -L https://nvidia.github.io/libnvidia-container/stable/deb/nvidia-container-toolkit.list | sed 's#deb https://#deb [signed-by=/usr/share/keyrings/nvidia-container-toolkit-keyring.gpg] https://#g' | sudo tee /etc/apt/sources.list.d/nvidia-container-toolkit.list > /dev/null\",
    "sudo apt-get update",
    "sudo apt-get install -y nvidia-container-toolkit nvidia-container-toolkit-base libnvidia-container-tools libnvidia-container1",
    "for attempt in $(seq 1 30); do",
    "  if command -v nvidia-smi >/dev/null 2>&1 && sudo nvidia-smi >/dev/null 2>&1; then",
    "    break",
    "  fi",
    "  sleep 10",
    "done",
    "for attempt in $(seq 1 30); do",
    "  sudo nvidia-ctk runtime configure --runtime=docker",
    "  sudo systemctl restart docker",
    "  if command -v nvidia-smi >/dev/null 2>&1 && sudo nvidia-smi >/dev/null 2>&1 && command -v nvidia-ctk >/dev/null 2>&1 && sudo test -f /etc/docker/daemon.json && sudo docker info 2>/dev/null | grep -qi nvidia; then",
    "    break",
    "  fi",
    "  sleep 10",
    "done",
    "command -v nvidia-ctk",
    "sudo test -f /etc/docker/daemon.json",
    \"sudo docker info | sed -n '/Runtimes:/,/Default Runtime:/p'\",
    "if ! sudo docker info 2>/dev/null | grep -qi nvidia; then",
    "  echo 'Docker NVIDIA runtime is not ready' >&2",
    "  exit 1",
    "fi",
    "if ! sudo nvidia-smi >/dev/null 2>&1; then",
    "  echo 'nvidia-smi is not ready' >&2",
    "  exit 1",
    "fi",
    "sudo systemctl enable slim-kit-bootstrap",
    "sudo systemctl restart slim-kit-bootstrap",
    "for attempt in $(seq 1 30); do",
    "  if sudo docker inspect slim-kit --format '{{.State.Status}}' 2>/dev/null | grep -qx running; then",
    "    break",
    "  fi",
    "  sleep 10",
    "done",
    "sudo systemctl status slim-kit-bootstrap --no-pager || true",
    "sudo docker ps --filter name=slim-kit",
    "if ! sudo docker inspect slim-kit --format '{{.State.Status}}' 2>/dev/null | grep -qx running; then",
    "  sudo docker inspect slim-kit || true",
    "  exit 1",
    "fi"
], "Failed to configure GPU container runtime")

runtime_check = run_ok([
    "az", "vm", "run-command", "invoke",
    "--resource-group", RESOURCE_GROUP,
    "--name", NAME,
    "--command-id", "RunShellScript",
    "--scripts",
    "set -euo pipefail",
    "command -v nvidia-ctk",
    "sudo test -f /etc/docker/daemon.json",
    \"sudo docker info | sed -n '/Runtimes:/,/Default Runtime:/p'\",
], "Failed to verify GPU container runtime")

runtime_output = runtime_check.stdout
if "nvidia" not in runtime_output.lower():
    fail("GPU container runtime verification failed: Docker does not report an NVIDIA runtime.")

public_ip = run_ok([
    "az", "network", "public-ip", "show",
    "--resource-group", RESOURCE_GROUP,
    "--name", pip_name,
    "--query", "ipAddress",
    "-o", "tsv"
], "Failed to resolve public IP").stdout.strip()

ssh_dir = Path.home() / ".ssh"
ssh_cmd = f"ssh {ADMIN_USERNAME}@{public_ip}"
for key_name in ("id_rsa", "id_ed25519", "id_ecdsa"):
    key = ssh_dir / key_name
    if (ssh_dir / f"{key_name}.pub").exists():
        ssh_cmd = f"ssh -i {key} {ADMIN_USERNAME}@{public_ip}"
        break

print("Deployment completed.")
print(f"session_id: {SESSION_ID}")
print(f"subscription: {SUBSCRIPTION}")
print(f"resource_group: {RESOURCE_GROUP}")
print(f"name: {NAME}")
print(f"location: {LOCATION}")
print(f"vnet: {VNET_NAME}")
print(f"subnet: {SUBNET_NAME}")
print(f"public_ip_resource: {pip_name}")
print(f"nsg: {nsg_name}")
print(f"public_ip: {public_ip}")
print(f"ssh_username: {ADMIN_USERNAME}")
print(f"ssh_command: {ssh_cmd}")
print(f"image: {IMAGE}")
print("ports:")
print("  80/tcp -> 49100/tcp")
print("  443/udp -> 47998/udp")
print("  8080/tcp -> 8080/tcp")
if KEY_VAULT_NAME:
    print(f"key_vault_name: {KEY_VAULT_NAME}")
if SECRET_NAME:
    print(f"secret_name: {SECRET_NAME}")
PY
```

## Guardrails

- Keep this to a single VM. Do not introduce AKS, Helm, ingress, or load balancers.
- Do not change the public ports unless the user explicitly asks.
- Never put registry credentials into user-data.
- Prefer managed identity plus Key Vault over writing secrets onto disk.
- Never infer subscription, region, VNet, resource group, or VM name from the current shell state or a previous turn. List candidates with Azure CLI and have the user choose.
- Do not make container startup depend on a one-shot `nvidia-smi` success. The bootstrap service must be retryable so GPU driver lag does not strand the deployment.
- Do not treat the deploy as successful until the VM has a verified NVIDIA Docker runtime, not just a successful Azure `run-command` wrapper call.
- After deployment succeeds, surface SSH access immediately and ask the user what they want next.
