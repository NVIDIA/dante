# Spark HBN registration harness

This ARM64 image runs DOCA HBN 3.5.0's NVUE, nginx/PAM, ifupdown2 and FRR in a dedicated network namespace on Spark. A second FRR instance peers with it across two private Linux links. NICo sends the desired network configuration to NVUE over HTTPS. The containerized DPU keeps its 2 GiB limit. The external HBN container has a 6 GiB limit and the peer has a 512 MiB limit.

Build the Dockerfile on Spark and push it to the site's registry. Select the resulting registry digest for deployment. The Dockerfile pins the upstream ARM64 HBN image selected by the GB200 DPUServiceTemplate.

```sh
docker build --platform linux/arm64 -t "$registry/nico/devlab-qualification-hbn:3.5.0" .
docker push "$registry/nico/devlab-qualification-hbn:3.5.0"
```

Deploy the selected tray's DHCP and FMDS networks first. Use a separate Compose project name for HBN. Address offset 4 on the service control network belongs to HBN. The peer router ID must be a valid distinct IPv4 BGP identifier. Its private ASN must differ from the ASN that NICo assigns to this DPU.

```sh
export COMPOSE_PROJECT_NAME="${tray_project}-hbn"
export HBN_CONTROL_NETWORK="${tray_project}-control"
export HBN_METADATA_NETWORK="${tray_project}-metadata-l2"
export HBN_QUALIFICATION_IMAGE="$image_digest"
export HBN_IP="$control_address_4"
export HBN_PEER_ROUTER_ID="$peer_router_id"
export HBN_PEER_ASN=65181
install -d -m 0700 "$state_dir"
export HBN_PASSWORD_FILE="$state_dir/hbn-password"
export HBN_VIRTUAL_VENDOR_FILE="$state_dir/virtual-platform-vendor"
printf 'QEMU\n' > "$HBN_VIRTUAL_VENDOR_FILE"
(umask 077
 kubectl --kubeconfig "$tenant_kubeconfig" -n dpf-operator-system get secret hbn-user-password \
   -o go-template='{{index .data "password" | base64decode}}' > "$HBN_PASSWORD_FILE.new")
test -s "$HBN_PASSWORD_FILE.new" && mv "$HBN_PASSWORD_FILE.new" "$HBN_PASSWORD_FILE"
docker compose -f compose.yaml up -d
```

The DMI vendor file selects the pinned package's virtual BlueField branch for this HBN sandbox. That branch skips hardware CoPP programming. The supervisor runs NVUE in the foreground and its stock PAM authenticator on loopback. Linux capabilities apply inside the service namespace. The peer's BGP sessions carry actual packets. The metadata link uses 169.254.169.253/30 and the host PF has a separate passthrough MACVLAN that NVUE can add to its tenant bridge. For a paired Debian tenant, run `wire-tenant` with the Docker tray and chassis names after NICo assigns the instance and use the returned bridge for the tenant NIC. The helper attaches the stock DHCP listener to the same host PF segment. For an FNN allocation it places the private FMDS link in the assigned tenant VRF and routes 169.254.169.254/32 through that link. Check the DHCP ACK against the allocated MAC and address, then read the instance ID from FMDS inside Debian.

Bind the resulting HTTPS address and port 8765 to the selected DPU's service name using the tenant deployment's node-specific routing. After the agent applies its desired configuration, check its API revision, both neighbor states and the host PF's VLAN membership.

```sh
docker compose -f compose.yaml exec hbn nv config revision
docker compose -f compose.yaml exec hbn nv show vrf default router bgp neighbor
docker compose -f compose.yaml exec hbn bridge vlan show dev pf0hpf_if
docker compose -f compose.yaml exec peer vtysh -c 'show bgp summary'
```

For each NVL72 DPU, run `wire-uplinks.py --managed-chain` with its Incus project, fleet, chassis, worker node, Compose project and both equipment switches (`--switch-p0` and `--switch-p1`). Apply `uplink-chain.yaml` to the management cluster. The stock SFC controller pairs each physical rack uplink with the patch interface on its HBN bridge. Verify the three per-node ServiceChains are Ready and both neighbors on each HBN report Established.

For a dual-DPU NVL72 tray, pass `--node`, `--compose-project`, `--switch-p0` and `--switch-p1` for each DPU. Use the switch names from the selected equipment file. The helper verifies both container links before attaching the HBN interfaces.

For an allocated NVL72 tenant, pass the primary DPU's Compose project, the exact NVL72 chassis name and the allocated IPv4 address to `wire-tenant`. The helper checks the primary DPU's uplink, moves the DHCP listener to the tenant segment and routes FMDS replies back through HBN.

The helper permits IPv4 and IPv6 traffic within the private host PF and metadata bridges when Docker's forwarding policy would otherwise block DHCP or FMDS. Each rule matches the same verified bridge on input and output. Before removing the Compose networks, retire those exact rules with `wire-tenant --remove-forwarding <tray>`. This cleanup also works after the rack containers have been removed, while Docker still retains the network ownership labels.

When the tenant uses the workshop's stateless security group, allow requests from the allocated tenant prefix to `169.254.169.254/32` on TCP port 80 and replies from that address and source port through the NICo Network Security Group API. Verify the instance ID via FMDS and the cloud-init result inside the guest.
