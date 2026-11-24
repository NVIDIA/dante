#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Creates an NVKE common-services cluster on the simulated site's csc-host with
# `nvkectl bootstrap site`. Runs on the outer host as the workflow's SSH user
# (passwordless sudo) and drives the guest through the site's vm CLI as the
# operator, inside the dsx-site host container when HOST_CONTAINER is set.
# One phase per call (PHASE):
#   prepare      data volume, kubelet pod limit; prints the guest hostname and TPM EK thumbprint
#   start        stages the bootstrap clients, the site spec and the SPIRE CA; starts the bootstrap detached
#   wait         waits up to WAIT_SECONDS for the bootstrap to end
#   route        routes site CIDRs on the target through the host container's address
#   collect      copies the kubeconfig, the CA and the etcd encryption key to the target
#   report       reports the cluster from the record on the target only: no guest access, no change
#   destroy      resets the node and removes what the other phases created (destroy-nvke-csc)
# Inputs (environment): PHASE, HOST_CONTAINER, OPERATOR, GUEST, GUEST_DIR,
# NVKE_DIR, CLUSTER_NAME, and the phase's own variables (see each phase).
# The last line of each phase is "NVKE_<PHASE>_RESULT <json>".
set -euo pipefail

die() { echo "nvke-provision: $*" >&2; exit 1; }
log() { echo "nvke-provision: $*"; }

: "${PHASE:?}" "${OPERATOR:?}" "${GUEST:?}" "${GUEST_DIR:?}" "${NVKE_DIR:?}" "${CLUSTER_NAME:?}"
command -v python3 >/dev/null || die "python3 is required on the target host"

# vm ARGS...: the site's vm CLI as the operator. Its output goes through pipes the operator owns: vm reopens its
# output through /proc/self/fd, which fails on a pipe that root owns.
vm() {
  local runner=(sudo -n)
  [[ -z ${HOST_CONTAINER:-} ]] || runner=(sudo -n docker exec -i "$HOST_CONTAINER")
  # shellcheck disable=SC2016
  "${runner[@]}" bash -c 'op=$1; shift
    home=$(getent passwd "$op" | cut -d: -f6); uid=$(id -u "$op")
    [[ -x $home/vm ]] || { echo "nvke-provision: $home/vm not found; deploy the dsx-site simulator first" >&2; exit 1; }
    exec sudo -n -u "$op" -H env HOME="$home" XDG_RUNTIME_DIR="/run/user/$uid" \
      DBUS_SESSION_BUS_ADDRESS="unix:path=/run/user/$uid/bus" \
      bash -c '\''set -o pipefail; "$@" 2> >(cat >&2) | cat'\'' vm "$home/vm" "$@"' _ "$OPERATOR" "$@"
}

# guest: runs the script on stdin as root in the guest.
guest() { vm shell "$GUEST" -- sudo -n bash -s; }

# exports NAME...: export lines for a guest script, values quoted for bash.
exports() {
  local name
  for name in "$@"; do printf 'export %s=%q\n' "$name" "${!name-}"; done
}

phase_prepare() {
  : "${MAX_PODS:?}" "${DATA_VOLUME:?}" "${K8S_VERSION:?}" "${CNI_VERSION:?}" "${NODE_IP:?}" "${TRUST_DOMAIN:?}"
  { exports MAX_PODS DATA_VOLUME GUEST_DIR CLUSTER_NAME K8S_VERSION CNI_VERSION NODE_IP TRUST_DOMAIN; cat <<'GUEST'
set -euo pipefail
umask 022
die() { echo "nvke-provision: $*" >&2; exit 1; }
[[ -e /dev/tpmrm0 ]] || die "the guest has no TPM (/dev/tpmrm0)"
command -v get_tpm_pubhash >/dev/null || die "get_tpm_pubhash is missing: csc-host must boot the NVKE node image"
[[ -d /usr/lib/nvke/debs ]] || die "/usr/lib/nvke/debs is missing: csc-host must boot the NVKE node image"
# The SPIRE upstream CA: created once, kept across runs. Its certificate is the nodes' trust bundle, and the
# bootstrap's SPIRE server chains to it (NVKECTL_SPIRE_CA_*).
install -d -m 0700 "$GUEST_DIR" "$GUEST_DIR/private"
if [[ ! -s $GUEST_DIR/private/spire-ca.key || ! -s $GUEST_DIR/private/spire-ca.crt ]]; then
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 3650 \
    -subj "/CN=$CLUSTER_NAME SPIRE upstream CA" -addext "basicConstraints=critical,CA:TRUE" \
    -addext "keyUsage=critical,keyCertSign,cRLSign" -keyout "$GUEST_DIR/private/spire-ca.key" \
    -out "$GUEST_DIR/private/spire-ca.crt" 2>/dev/null
  chmod 0600 "$GUEST_DIR"/private/*
fi
# The node's SPIRE agent attests with its TPM to the bootstrap's SPIRE server, which runs on this node (the bootstrap
# host) on NodePort 30081. The image's nvke-spire-configure renders agent.conf from these two files.
install -d -m 0755 /etc/nke
printf 'SPIRE_SERVER_ADDRESS=%s\nSPIRE_SERVER_PORT=30081\nSPIRE_TRUST_DOMAIN=%s\n' "$NODE_IP" "$TRUST_DOMAIN" >/etc/nke/spire.env.new
chmod 0600 /etc/nke/spire.env.new
install -m 0644 "$GUEST_DIR/private/spire-ca.crt" /etc/nke/trust-bundle.pem
if ! cmp -s /etc/nke/spire.env.new /etc/nke/spire.env 2>/dev/null || ! grep -q "trust_domain = \"$TRUST_DOMAIN\"" /etc/spire-agent/agent.conf 2>/dev/null; then
  mv /etc/nke/spire.env.new /etc/nke/spire.env
  systemctl restart nvke-spire-configure.service || { journalctl -u nvke-spire-configure -n 20 --no-pager >&2; die "nvke-spire-configure failed"; }
  systemctl restart spire-agent.service || true
else
  rm -f /etc/nke/spire.env.new
fi
grep -qE "server_address *= *\"$NODE_IP\"" /etc/spire-agent/agent.conf || die "the SPIRE agent configuration does not name $NODE_IP"
cloud-init status 2>/dev/null | grep -q "status: done" || echo "nvke-provision: cloud-init status is not done; the bootstrap's NodePreflight checks it" >&2
mount_root=/var/lib/nvke-data
if [[ $DATA_VOLUME == true ]] && ! findmnt -n "$mount_root" >/dev/null; then
  # The data volume: the one whole disk of 100 GiB or more, without partitions, that is not the root disk or the
  # config drive. The root file system can be LVM on a partition: -s walks up to the disk under it.
  root_disk=$(lsblk -srno NAME,TYPE "$(findmnt -no SOURCE /)" | awk '$2 == "disk" { print $1; exit }')
  [[ -n $root_disk ]] || die "root disk not found"
  disk=
  while read -r name size type label; do
    [[ $type == disk && $name != "$root_disk" && ${label:-} != CIDATA && ${label:-} != cidata ]] || continue
    ((size >= 100 * 1024 * 1024 * 1024)) || continue
    [[ $(lsblk -no NAME "/dev/$name" | wc -l) == 1 ]] || continue
    [[ -z $disk ]] || die "more than one candidate data disk: $disk $name"
    disk=$name
  done < <(lsblk -bdno NAME,SIZE,TYPE,LABEL)
  if [[ -n $disk ]]; then
    [[ -n $(blkid -o value -s TYPE "/dev/$disk" || true) ]] || mkfs.ext4 -q -L nvke-data "/dev/$disk"
    [[ $(blkid -o value -s LABEL "/dev/$disk") == nvke-data ]] || die "/dev/$disk holds another file system"
    install -d -m 0755 "$mount_root"
    grep -q "^LABEL=nvke-data " /etc/fstab || echo "LABEL=nvke-data $mount_root ext4 defaults,nofail 0 2" >>/etc/fstab
    mount "$mount_root"
  else
    echo "nvke-provision: no data disk found; Kubernetes data stays on the root disk" >&2
  fi
fi
if [[ $DATA_VOLUME == true ]] && findmnt -n "$mount_root" >/dev/null; then
  # Checked on every run, so a node prepared by an older run (packages installed before the volume was mounted)
  # is fixed too. A directory with content moves onto the volume only before a bootstrap: moving a running
  # cluster's containerd or kubelet data would stop its pods.
  bootstrapped=false
  if [[ -e $GUEST_DIR/run/rc || -e /etc/kubernetes/admin.conf ]] || systemctl is-active --quiet dante-nvke-bootstrap.service 2>/dev/null; then
    bootstrapped=true
  fi
  for dir in containerd kubelet etcd; do
    target=/var/lib/$dir
    findmnt -n "$target" >/dev/null && continue
    install -d -m 0755 "$mount_root/$dir"
    if [[ -d $target && -n $(ls -A "$target") ]]; then
      if [[ $bootstrapped == true ]]; then
        echo "nvke-provision: $target of a bootstrapped node is on the root disk; left in place" >&2
        continue
      fi
      [[ -z $(ls -A "$mount_root/$dir") ]] || die "$target and $mount_root/$dir both have content; move one aside"
      service=
      case $dir in containerd | kubelet) service=$dir ;; esac
      restart=false
      if [[ -n $service ]] && systemctl is-active --quiet "$service"; then
        systemctl stop "$service"
        restart=true
      fi
      cp -a "$target/." "$mount_root/$dir/"
      mv "$target" "$target.pre-data-volume"
      echo "nvke-provision: moved $target onto the data volume" >&2
    fi
    install -d -m 0755 "$target"
    grep -q "^$mount_root/$dir $target " /etc/fstab ||
      echo "$mount_root/$dir $target none bind,nofail,x-systemd.requires-mounts-for=$mount_root 0 0" >>/etc/fstab
    mount "$target"
    rm -rf "$target.pre-data-volume"
    [[ ${restart:-false} != true ]] || systemctl start "$service"
    restart=false
  done
fi
# The NVKE node image only stages Kubernetes and the CNI in its local apt repository (nvke docs/operate/prepare-nodes.md):
# install the packages for this cluster's versions, Kubernetes first (the CNI images package loads into its containerd).
pkgs=(nvke-kubeadm-distro-$K8S_VERSION nvke-cni-ovn-images-$CNI_VERSION nvke-cni-ovn-charts-$CNI_VERSION)
missing=()
for p in "${pkgs[@]}"; do dpkg -s "$p" >/dev/null 2>&1 || missing+=("$p"); done
for p in "${missing[@]}"; do
  DEBIAN_FRONTEND=noninteractive apt-get install -y -q "$p" >/dev/null || die "cannot install $p from the image's local repository"
done
[[ $(kubeadm version -o short) == "v$K8S_VERSION" ]] || die "kubeadm is $(kubeadm version -o short), not v$K8S_VERSION"
# The site spec has no pod limit, and a CSC runs more than kubelet's default 110 pods on its one node. A drop-in
# that sorts after the package's 10-kubeadm.conf adds the flag before the bootstrap starts kubelet.
dropin=/etc/systemd/system/kubelet.service.d/90-dante-max-pods.conf
if [[ $MAX_PODS -gt 0 ]]; then
  install -d -m 0755 /etc/systemd/system/kubelet.service.d
  kubelet=$(command -v kubelet || echo /usr/bin/kubelet)
  printf '[Service]\nExecStart=\nExecStart=%s $KUBELET_KUBECONFIG_ARGS $KUBELET_CONFIG_ARGS $KUBELET_KUBEADM_ARGS $KUBELET_EXTRA_ARGS --max-pods=%s\n' \
    "$kubelet" "$MAX_PODS" >"$dropin.new"
  mv "$dropin.new" "$dropin"
  systemctl daemon-reload
elif [[ -e $dropin ]]; then
  rm -f "$dropin"
  systemctl daemon-reload
fi
tpm=
for _ in 1 2 3 4 5 6 7 8; do
  tpm=$(get_tpm_pubhash 2>/dev/null | grep -E '^[0-9a-f]{64}$' | head -n 1 || true)
  [[ -n $tpm ]] && break
  sleep 2
done
[[ -n $tpm ]] || die "cannot read the TPM endorsement key thumbprint"
python3 - "$(hostname -s)" "$tpm" "$(kubeadm version -o short)" <<'PY'
import json, sys
print("NVKE_PREPARE_RESULT " + json.dumps({"hostname": sys.argv[1], "tpm_ek_thumbprint": sys.argv[2], "kubeadm": sys.argv[3]}))
PY
GUEST
  } | guest
}

# stage_tools: fetches each tool on the target with pinned_fetch (SHA-256 checked, cached) and streams bin/ and
# libexec/ into the guest.
stage_tools() {
  local cache="$NVKE_DIR/cache" tree
  sudo -n install -d -o "$(id -u)" -g "$(id -g)" -m 0700 "$NVKE_DIR" "$cache"
  tree=$(mktemp -d "$NVKE_DIR/.stage.XXXXXX")
  mkdir -p "$tree/bin"
  local name url sum archive member file
  # The list is read and checked before the loop: a list this script cannot read stops it.
  python3 -c 'import json, sys
tools = json.loads(sys.argv[1]) or []
if not isinstance(tools, list):
    sys.exit("tools must be a list")
for t in tools:
    print("\t".join([t["name"], t["url"], t["sha256"], t.get("archive") or "-", t.get("member") or "-"]))' "$TOOLS_JSON" >"$tree/.tools" ||
    die "the tool list cannot be read"
  while IFS=$'\t' read -r name url sum archive member; do
    file=$(pinned_fetch "$cache" "$name" "$url" "$sum") || die "$name: the pinned download failed"
    case $archive in
      nerdctl-full)
        # nerdctl and its CNI plugins; the rest of the archive is not used.
        mkdir -p "$tree/x"
        tar -xf "$file" -C "$tree/x" --wildcards --no-wildcards-match-slash 'bin/nerdctl' 'libexec/cni/*' 2>/dev/null ||
          tar -xf "$file" -C "$tree/x" --wildcards --no-wildcards-match-slash './bin/nerdctl' './libexec/cni/*' ||
          die "$name: no nerdctl or CNI plugins in the archive"
        [[ -f $tree/x/bin/nerdctl ]] || die "$name: no nerdctl in the archive"
        install -m 0755 "$tree/x/bin/nerdctl" "$tree/bin/nerdctl"
        mkdir -p "$tree/libexec/cni"
        find "$tree/x/libexec/cni" -maxdepth 1 -type f -exec install -m 0755 -t "$tree/libexec/cni" {} +
        rm -rf -- "$tree/x" ;;
      tar) pinned_member "$file" "$member" "$tree/bin/$name" || die "$name: $member is not in the archive" ;;
      *) install -m 0755 "$file" "$tree/bin/$name" ;;
    esac
    log "staged $name (${sum:0:12})"
  done <"$tree/.tools"
  rm -f -- "$tree/.tools"
  # deploy-dsx-site's NVKE artifacts: nvkectl, unless tools names one.
  if [[ -n ${ARTIFACTS_DIR:-} && ! -e $tree/bin/nvkectl ]]; then
    local nvkectl
    # The site's outputs are root-only (umask 077): read them through sudo.
    nvkectl=$(sudo -n cat "$ARTIFACTS_DIR/nvke.json" | python3 -c 'import json,sys; print(json.load(sys.stdin)["artifacts"]["nvkectl"]["file"])')
    # shellcheck disable=SC2024 # read as root, written as the SSH user
    sudo -n cat "$ARTIFACTS_DIR/$nvkectl" >"$tree/bin/nvkectl"
    chmod 0755 "$tree/bin/nvkectl"
    log "staged nvkectl from $ARTIFACTS_DIR/$nvkectl"
  fi
  printf '%s\n' "mkdir -p $(printf %q "$GUEST_DIR") && chmod 0700 $(printf %q "$GUEST_DIR")" | guest
  # A tar stream on stdin; the guest unpacks it as root.
  tar -C "$tree" -cf - . | vm shell "$GUEST" -- sudo -n tar -xf - --no-same-owner -C "$GUEST_DIR"
  rm -rf "$tree"
}

# load_artifact_images: loads the controller and provider docker archives from ARTIFACTS_DIR into the guest's
# containerd (nerdctl, default namespace) and tags each without a registry (nvke/<name>:<tag>), the form nvkectl
# side-loads into its bootstrap cluster instead of pulling. Fills the image placeholders in BOOTSTRAP_ARGS_JSON.
load_artifact_images() {
  [[ -n ${ARTIFACTS_DIR:-} ]] || return 0
  local component file image local_name
  for component in controller capiProvisioned; do
    read -r file image < <(sudo -n cat "$ARTIFACTS_DIR/nvke.json" |
      python3 -c 'import json,sys; a=json.load(sys.stdin)["artifacts"][sys.argv[1]]; print(a["file"], a["image"])' "$component")
    local_name=${image#localhost/}
    sudo -n cat "$ARTIFACTS_DIR/$file" | vm shell "$GUEST" -- sudo -n env PATH="$GUEST_DIR/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin" \
      sh -c "gzip -dc | nerdctl load >/dev/null && nerdctl tag $image $local_name && nerdctl image inspect $local_name >/dev/null"
    log "loaded $component as $local_name"
    BOOTSTRAP_ARGS_JSON=${BOOTSTRAP_ARGS_JSON//@artifacts:$component@/$local_name}
  done
}

phase_start() {
  : "${SITE_SPEC:?}" "${TOOLS_JSON:?}" "${NVKECTL_ENV_JSON:?}" "${BOOTSTRAP_ARGS_JSON:?}" "${REQUIRED_TOOLS:?}" "${RETRY_FAILED:?}"
  # A finished or running bootstrap is left alone: the state is decided in the guest before anything is staged.
  local state
  state=$({ exports GUEST_DIR RETRY_FAILED; cat <<'GUEST'
set -euo pipefail
run=$GUEST_DIR/run
if [[ -f $run/rc ]]; then
  if [[ $(cat "$run/rc") == 0 ]]; then echo succeeded; exit 0; fi
  if [[ $RETRY_FAILED != true ]]; then echo failed; exit 0; fi
  mv "$run" "$run.failed.$(date +%Y%m%dT%H%M%S)"
elif systemctl is-active --quiet dante-nvke-bootstrap.service 2>/dev/null; then
  echo running; exit 0
elif [[ -d $run ]]; then
  # Started but never recorded an exit code (the guest rebooted or the unit was stopped): start over.
  mv "$run" "$run.stale.$(date +%Y%m%dT%H%M%S)"
fi
echo new
GUEST
  } | guest | tail -n 1)
  # The guest's run directory is this task's own marker: a bootstrap in any state belongs to this cluster's record.
  [[ $state == new ]] || record_state bootstrap
  case $state in
    succeeded | running) log "bootstrap already $state"; echo "NVKE_START_RESULT {\"state\":\"$state\"}"; return ;;
    failed)
      echo "nvke-provision: a previous bootstrap failed; last lines of its log:" >&2
      printf '%s\n' "tail -n 40 $(printf %q "$GUEST_DIR/run/bootstrap.log")" | guest >&2 || true
      echo 'NVKE_START_RESULT {"state":"failed"}'; return ;;
    new) ;;
    *) die "cannot read the bootstrap state in $GUEST (got: $state)" ;;
  esac

  record_state bootstrap
  stage_tools
  load_artifact_images
  [[ $BOOTSTRAP_ARGS_JSON != *@artifacts:* ]] || die "image placeholders left: set the image settings or artifacts_dir"
  { exports GUEST_DIR CLUSTER_NAME SITE_SPEC NVKECTL_ENV_JSON BOOTSTRAP_ARGS_JSON REQUIRED_TOOLS \
      REGISTRY_HOST REGISTRY_USER REGISTRY_TOKEN; cat <<'GUEST'
set -euo pipefail
umask 077
die() { echo "nvke-provision: $*" >&2; exit 1; }
cd "$GUEST_DIR"
install -d -m 0700 private run
printf '%s\n' "$SITE_SPEC" >site.yaml
# nerdctl's own CNI configuration stays apart from the node's.
install -d -m 0755 /etc/nerdctl /etc/containerd-nerdctl/net.d
[[ -e /etc/nerdctl/nerdctl.toml ]] ||
  printf 'cni_netconfpath = "/etc/containerd-nerdctl/net.d"\ncni_path = "%s/libexec/cni"\n' "$GUEST_DIR" >/etc/nerdctl/nerdctl.toml
export PATH=$GUEST_DIR/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
for tool in $REQUIRED_TOOLS; do command -v "$tool" >/dev/null || die "$tool is not in the guest; add it to tools"; done
[[ -s private/spire-ca.key && -s private/spire-ca.crt ]] || die "the SPIRE CA is missing; the prepare phase creates it"
if [[ -n $REGISTRY_USER ]]; then
  printf '%s\n' "$REGISTRY_TOKEN" | nerdctl login --username "$REGISTRY_USER" --password-stdin "$REGISTRY_HOST" >/dev/null
fi
python3 - "$NVKECTL_ENV_JSON" "$BOOTSTRAP_ARGS_JSON" "$GUEST_DIR" "$CLUSTER_NAME" <<'PY'
import json, shlex, sys
env, args, d, name = json.loads(sys.argv[1]) or {}, json.loads(sys.argv[2]), sys.argv[3], sys.argv[4]
lines = ["#!/usr/bin/env bash", "set -uo pipefail", "umask 077", f"cd {shlex.quote(d)}",
         f"export PATH={shlex.quote(d)}/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
         f"export CNI_PATH={shlex.quote(d)}/libexec/cni NETCONFPATH=/etc/containerd-nerdctl/net.d",
         f"export NVKECTL_SPIRE_CA_CERT_FILE={shlex.quote(d)}/private/spire-ca.crt",
         f"export NVKECTL_SPIRE_CA_KEY_FILE={shlex.quote(d)}/private/spire-ca.key"]
lines += [f"export {k}={shlex.quote(v)}" for k, v in sorted(env.items())]
cmd = ["nvkectl", "bootstrap", "site", "-f", "site.yaml", "--kubeconfig-out", f"run/{name}.kubeconfig",
       "--encryption-key-out", f"run/{name}-etcd-encryption-key.json", "--diagnostics-dir", "run/diagnostics"] + args
lines += ['if [ "${1:-}" = --dry-run ]; then exec ' + " ".join(map(shlex.quote, cmd)) + " --dry-run; fi",
          " ".join(map(shlex.quote, cmd)), "echo $? >run/rc.partial && mv run/rc.partial run/rc"]
open("run-bootstrap.sh", "w").write("\n".join(lines) + "\n")
PY
chmod 0700 run-bootstrap.sh
./run-bootstrap.sh --dry-run >run/dry-run.log 2>&1 || { tail -n 40 run/dry-run.log >&2; die "nvkectl rejected the site spec"; }
# Detached under systemd, so a dropped SSH session does not stop the bootstrap.
systemctl reset-failed dante-nvke-bootstrap.service 2>/dev/null || true
systemd-run --unit=dante-nvke-bootstrap --collect --property=WorkingDirectory="$GUEST_DIR" \
  bash -c "exec $GUEST_DIR/run-bootstrap.sh >$GUEST_DIR/run/bootstrap.log 2>&1" >/dev/null
echo started
GUEST
  } | guest
  echo 'NVKE_START_RESULT {"state":"running"}'
}

# container_route_via: prints "<address> <device>" for the host container on this host's bridge.
container_route_via() {
  local cip dev
  cip=$(sudo -n docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$HOST_CONTAINER")
  [[ $cip =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "no IPv4 address for container $HOST_CONTAINER"
  dev=$(ip -4 route get "$cip" | sed -n 's/.* dev \([^ ]*\).*/\1/p' | head -n 1)
  [[ -n $dev ]] || die "no route to $HOST_CONTAINER at $cip"
  echo "$cip $dev"
}

phase_route() {
  : "${HOST_ROUTES:?}" "${HOST_CONTAINER:?}"
  # The site networks live in the host container's network namespace. Host-side clients (deploy-ncpdk,
  # kubectl) reach the cluster through the container, which forwards. Guests already reach the host's
  # bridge address through the container's masquerade, so this is for host-to-guest traffic only. The route is
  # not persistent: a rerun after a host reboot adds it again.
  local via cip dev cidr routes=()
  via=$(container_route_via)
  read -r cip dev <<<"$via"
  for cidr in $HOST_ROUTES; do
    if [[ $(ip -4 route show exact "$cidr") != "$cidr via $cip dev $dev"* ]]; then
      sudo -n ip -4 route replace "$cidr" via "$cip" dev "$dev"
      record_state routes "$cidr via $cip dev $dev"
      log "route $cidr via $cip dev $dev added"
    fi
    routes+=("$cidr via $cip dev $dev")
  done
  python3 -c 'import json,sys; print("NVKE_ROUTE_RESULT " + json.dumps({"routes": sys.argv[1:]}))' "${routes[@]}"
}

# state_file: DANTE's record of what this task created for the cluster. destroy acts only on what it lists.
state_file() { echo "$NVKE_DIR/$CLUSTER_NAME.dante-state.json"; }

# record_state bootstrap | routes ROUTE...: adds to the record (owner-only, atomic).
record_state() {
  sudo -n install -d -o "$(id -u)" -g "$(id -g)" -m 0700 "$NVKE_DIR"
  python3 - "$(state_file)" "$GUEST" "$GUEST_DIR" "$@" <<'PY'
import json, os, sys
path, guest, guest_dir, key, values = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4], sys.argv[5:]
doc = {}
if os.path.exists(path):
    with open(path) as f:
        doc = json.load(f)
doc.update({"schema": "dante-nvke-csc-state/v1", "guest": guest, "guest_dir": guest_dir})
if key == "bootstrap":
    doc["bootstrap"] = True
else:
    doc[key] = sorted(set(doc.get(key, [])) | set(values))
fd = os.open(path + ".new", os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
with os.fdopen(fd, "w") as f:
    json.dump(doc, f)
os.replace(path + ".new", path)
PY
}

phase_destroy() {
  : "${RESET_NODE:?}" "${KUBECONFIG_PATH:?}" "${CA_PATH:?}" "${ENCRYPTION_KEY_PATH:?}"
  local state
  state=$(state_file)
  if ! sudo -n test -e "$state"; then
    log "no record of a cluster $CLUSTER_NAME in $NVKE_DIR; nothing to remove"
    echo 'NVKE_DESTROY_RESULT {"state":"absent"}'
    return
  fi
  local BOOTSTRAP ROUTES
  BOOTSTRAP=$(sudo -n cat "$state" | python3 -c 'import json,sys; print("true" if json.load(sys.stdin).get("bootstrap") else "false")')
  ROUTES=$(sudo -n cat "$state" | python3 -c 'import json,sys; print("\n".join(json.load(sys.stdin).get("routes", [])))')
  local reachable=false reset=false out
  if [[ $BOOTSTRAP == true ]]; then
    if [[ -n ${HOST_CONTAINER:-} && $(sudo -n docker inspect -f '{{.State.Running}}' "$HOST_CONTAINER" 2>/dev/null || true) != true ]]; then
      # destroy-dsx-site ran first: the guest, and what this task put in it, went with the site.
      log "host container $HOST_CONTAINER is not running; the guest's state went with the site"
    else
      reachable=true
      # Each step is checked; the first failure stops destroy with the record kept, so a rerun retries.
      out=$({ exports GUEST_DIR RESET_NODE BOOTSTRAP KUBERNETES_DIR; cat <<'GUEST'
set -euo pipefail
fail() { echo "nvke-destroy: $*" >&2; exit 1; }
export PATH=$GUEST_DIR/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
k8s_dir=${KUBERNETES_DIR:-/etc/kubernetes}
reset=false
if [[ $BOOTSTRAP == true ]]; then
  systemctl stop dante-nvke-bootstrap.service 2>/dev/null || true
  ! systemctl is-active --quiet dante-nvke-bootstrap.service || fail "dante-nvke-bootstrap.service is still active"
  # The seed cluster: without the nerdctl provider kind looks in Docker and deletes nothing.
  if command -v kind >/dev/null && command -v nerdctl >/dev/null; then
    KIND_EXPERIMENTAL_PROVIDER=nerdctl kind delete cluster --name nvkectl-bootstrap >/dev/null 2>&1 || fail "kind delete cluster failed"
    ! KIND_EXPERIMENTAL_PROVIDER=nerdctl kind get clusters 2>/dev/null | grep -qx nvkectl-bootstrap || fail "the seed cluster is still there"
  fi
  if [[ $RESET_NODE == true && -n $(ls -A "$k8s_dir/manifests" 2>/dev/null) ]]; then
    kubeadm reset -f >/dev/null 2>&1 || fail "kubeadm reset -f failed"
    [[ -z $(ls -A "$k8s_dir/manifests" 2>/dev/null) ]] || fail "control-plane manifests remain in $k8s_dir/manifests"
    reset=true
  fi
fi
if [[ $BOOTSTRAP == true ]]; then
  # The staged clients, the site spec, the SPIRE CA and the bootstrap state: the next provision starts over.
  rm -rf -- "$GUEST_DIR"
  [[ ! -e $GUEST_DIR ]] || fail "$GUEST_DIR is still there"
fi
echo "NVKE_GUEST_DESTROYED $reset"
GUEST
      } | guest)
      [[ $out == *"NVKE_GUEST_DESTROYED"* ]] || die "the guest step did not finish"
      [[ $out == *"NVKE_GUEST_DESTROYED true"* ]] && reset=true
    fi
  fi
  local removed=() f
  for f in "$KUBECONFIG_PATH" "$CA_PATH" "$ENCRYPTION_KEY_PATH"; do
    sudo -n test -e "$f" || continue
    sudo -n rm -f -- "$f"
    ! sudo -n test -e "$f" || die "$f is still there"
    removed+=("$f")
  done
  local routes=() route cidr
  while IFS= read -r route; do
    [[ -n $route ]] || continue
    cidr=${route%% *}
    # Only a route that still is exactly the one this task added is removed; anything else is someone else's.
    if [[ $(ip -4 route show exact "$cidr") == "$route"* ]]; then
      sudo -n ip -4 route del "$cidr" || die "cannot remove the route $route"
      [[ $(ip -4 route show exact "$cidr") != "$route"* ]] || die "the route $route is still there"
      routes+=("$cidr")
    else
      log "route $cidr changed since it was added; left in place"
    fi
  done <<<"$ROUTES"
  sudo -n rm -f -- "$state"
  ! sudo -n test -e "$state" || die "$state is still there"
  python3 - "$reachable" "$reset" "${#removed[@]}" "${removed[@]}" "${routes[@]}" <<'PY'
import json, sys
reachable, reset, n = sys.argv[1] == "true", sys.argv[2] == "true", int(sys.argv[3])
files, routes = sys.argv[4:4 + n], sys.argv[4 + n:]
print("NVKE_DESTROY_RESULT " + json.dumps({"state": "removed", "guest_reachable": reachable, "node_reset": reset,
      "removed_files": files, "removed_routes": routes}))
PY
}

phase_wait() {
  : "${WAIT_SECONDS:?}"
  { exports GUEST_DIR WAIT_SECONDS; cat <<'GUEST'
set -euo pipefail
run=$GUEST_DIR/run
deadline=$((SECONDS + WAIT_SECONDS))
next=0
state=running
while ((SECONDS < deadline)); do
  if [[ -f $run/rc ]]; then
    if [[ $(cat "$run/rc") == 0 ]]; then state=succeeded; else state=failed; tail -n 60 "$run/bootstrap.log" >&2 || true; fi
    break
  fi
  if ! systemctl is-active --quiet dante-nvke-bootstrap.service; then
    sleep 3
    [[ -f $run/rc ]] && continue
    state=failed
    echo "nvke-provision: the bootstrap unit stopped without an exit code" >&2
    tail -n 60 "$run/bootstrap.log" >&2 || true
    break
  fi
  # A line of progress every minute keeps the session busy and the log readable.
  if ((SECONDS >= next)); then
    echo "nvke-provision: bootstrap running: $(tail -n 1 "$run/bootstrap.log" 2>/dev/null | cut -c1-200)"
    next=$((SECONDS + 60))
  fi
  sleep 10
done
echo "NVKE_WAIT_RESULT {\"state\":\"$state\"}"
GUEST
  } | guest
}

# phase_report: the cluster as the record in NVKE_DIR describes it, for teardown workflows that may run after the
# site is gone. Without a record the cluster is absent; with one, its kubeconfig and CA must still be there.
phase_report() {
  : "${KUBECONFIG_PATH:?}" "${CA_PATH:?}"
  local record="$NVKE_DIR/$CLUSTER_NAME.dante-state.json"
  if [[ ! -e $record ]]; then
    log "no record $record: the cluster is absent"
    echo 'NVKE_REPORT_RESULT {"state": "absent"}'
    return
  fi
  [[ -s $KUBECONFIG_PATH && -s $CA_PATH ]] || die "the record $record exists, but $KUBECONFIG_PATH or $CA_PATH is missing"
  python3 - "$KUBECONFIG_PATH" "$CA_PATH" <<'PY'
import json, sys
print("NVKE_REPORT_RESULT " + json.dumps({"state": "present", "kubeconfig_path": sys.argv[1], "ca_path": sys.argv[2]}))
PY
}

phase_collect() {
  : "${KUBECONFIG_PATH:?}" "${CA_PATH:?}" "${ENCRYPTION_KEY_PATH:?}"
  sudo -n install -d -o "$(id -u)" -g "$(id -g)" -m 0700 "$NVKE_DIR"
  local run="$GUEST_DIR/run" tmp
  tmp=$(mktemp "$NVKE_DIR/.kubeconfig.XXXXXX")
  printf '%s\n' "cat $(printf %q "$run/$CLUSTER_NAME.kubeconfig")" | guest >"$tmp"
  [[ -s $tmp ]] || die "the guest has no kubeconfig at $run/$CLUSTER_NAME.kubeconfig"
  chmod 0600 "$tmp" && mv "$tmp" "$KUBECONFIG_PATH"
  tmp=$(mktemp "$NVKE_DIR/.key.XXXXXX")
  if printf '%s\n' "f=$(printf %q "$run/$CLUSTER_NAME-etcd-encryption-key.json"); [ ! -f \"\$f\" ] || cat \"\$f\"" | guest >"$tmp" && [[ -s $tmp ]]; then
    chmod 0600 "$tmp" && mv "$tmp" "$ENCRYPTION_KEY_PATH"
  else
    rm -f "$tmp"
    ENCRYPTION_KEY_PATH=
  fi
  local facts
  facts=$({ exports GUEST_DIR CLUSTER_NAME; cat <<'GUEST'
set -euo pipefail
export PATH=$GUEST_DIR/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
k=(kubectl --kubeconfig "$GUEST_DIR/run/$CLUSTER_NAME.kubeconfig")
echo "NODE $("${k[@]}" get nodes -o jsonpath='{.items[0].metadata.name}')"
echo "SERVER $("${k[@]}" config view --raw -o jsonpath='{.clusters[0].cluster.server}')"
echo "CA $("${k[@]}" config view --raw -o jsonpath='{.clusters[0].cluster.certificate-authority-data}')"
GUEST
  } | guest)
  python3 - "$KUBECONFIG_PATH" "$CA_PATH" "$ENCRYPTION_KEY_PATH" "$facts" <<'PY'
import base64, json, os, ssl, sys, urllib.error, urllib.request
kubeconfig, ca_path, key_path, facts = sys.argv[1:5]
values = dict(line.split(" ", 1) for line in facts.splitlines() if line.split(" ", 1)[0] in ("NODE", "SERVER", "CA") and " " in line)
server, ca = values.get("SERVER", "").strip(), base64.b64decode(values.get("CA", "").strip() or b"")
if not server or not ca:
    sys.exit("nvke-provision: the kubeconfig names no server or CA")
fd = os.open(ca_path + ".new", os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o644)
os.write(fd, ca)
os.close(fd)
os.replace(ca_path + ".new", ca_path)
reachable = False
try:
    context = ssl.create_default_context(cafile=ca_path)
    context.check_hostname = False
    urllib.request.urlopen(server.rstrip("/") + "/readyz", timeout=5, context=context)
    reachable = True
except urllib.error.HTTPError:
    reachable = True  # the API server answered (401 or 403 without credentials)
except Exception:
    reachable = False
print("NVKE_PROVISION_RESULT " + json.dumps({"kubeconfig_path": kubeconfig, "ca_path": ca_path, "api_endpoint": server,
      "node_name": values.get("NODE", "").strip(), "encryption_key_path": key_path, "api_reachable": reachable}))
PY
}

case $PHASE in
  prepare) phase_prepare ;;
  start) phase_start ;;
  wait) phase_wait ;;
  route) phase_route ;;
  collect) phase_collect ;;
  report) phase_report ;;
  destroy) phase_destroy ;;
  *) die "unknown phase $PHASE" ;;
esac
