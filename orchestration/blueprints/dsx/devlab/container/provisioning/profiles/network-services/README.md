# Spark software DHCP and metadata services

The registration profile can run NICo's ARM64 `forge-dhcp-server` and `carbide-fmds` images on Spark for one containerized DPU. Each service has its own network namespace and restart policy. Spark accounts for their memory outside the DPU's 2 GiB limit. The worker keeps its stock NICo agent and its existing tenant network.

Run `deploy.py` as root on the Spark that owns the runtime project. Select the running DPU by its container name, fleet, chassis and project, after its agent has obtained its machine certificate. Use two stock OCI image digests from the selected NICo revision and the IPv4 address of the site's external NICo API. Select a dedicated private /29 outside the tenant cluster's Flannel pod pool and the site's other address ranges.

```sh
python3 deploy.py \
  --project "$container_project" --node "$dpu_node" --chassis "$chassis" --fleet "$fleet" \
  --name "$tray_compose_project" --control-subnet "$control_subnet" --api-ip "$nico_api_ip" \
  --dhcp-image "$dhcp_image_digest" --fmds-image "$fmds_image_digest"
```

The command prints the DHCP and FMDS endpoint addresses. Bind each address to the selected tenant node with the adjacent `bind-network-service.py` tool. The gRPC ports are 10079 for DHCP and 50052 for FMDS. Address offsets in the /29 are 2 for DHCP, 3 for the worker, 4 for HBN and 5 for FMDS. The worker's systemd unit translates pod traffic on the dedicated link so Docker's internal bridge admits it.

Use the Compose project's `-metadata-l2` network for the HBN metadata peer. The stock FMDS process configures 169.254.169.254/30 on its private metadata interface and sends replies via HBN at 169.254.169.253. Separate link-layer segments let each tray use the same hardware metadata addresses.

FMDS mounts the worker's `/opt/forge` directory read-only. It sees atomically republished credentials when its NICo client opens the files. The runner uses directory-backed container storage. Rerun the command if the worker's root filesystem is replaced so Docker picks up the new credential directory.

Verify the DHCP gRPC handler with `GetDhcpTimestamps`. Check FMDS's `carbide_fmds_config_updates_total{outcome="ok"}` and read `/latest/meta-data/hostname` after NICo supplies instance metadata. With no allocated instance the agent can report success after connecting, while FMDS has received zero payloads. The DHCP service opens d_pf0hpf_if after the agent supplies the address configuration. Its explicit interface argument also allows it to reopen that socket from the persisted configuration after a restart. During a full HBN tenant handoff, the Devlab wire-tenant helper moves this serving interface onto the selected host PF segment.
