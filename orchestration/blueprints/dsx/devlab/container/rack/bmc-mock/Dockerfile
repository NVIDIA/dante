# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
ARG BMC_MOCK_IMAGE
ARG BMC_OS_IMAGE=bmc-packages
FROM ${BMC_MOCK_IMAGE} AS upstream-bmc

FROM ubuntu@sha256:261d8cb462e9e7dba34577fd5e443220b1d9cc650157958bbab4523a5c5124e2 AS bmc-packages
ARG APT_SNAPSHOT=20261201T000000Z
COPY --from=upstream-bmc /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
RUN test "$(dpkg --print-architecture)" = arm64 && \
    sed -i -e "s|http://ports.ubuntu.com/ubuntu-ports|https://snapshot.ubuntu.com/ubuntu/${APT_SNAPSHOT}|g" \
        -e 's/^Components:.*/Components: main/' /etc/apt/sources.list.d/ubuntu.sources && \
    apt-get -o Acquire::Retries=10 -o APT::Update::Error-Mode=any -o Acquire::Check-Valid-Until=false update && \
    DEBIAN_FRONTEND=noninteractive apt-get -o Acquire::Retries=10 install -y --no-install-recommends ca-certificates dbus iproute2 openssl systemd-sysv && \
    install -d /etc/devlab/bmc-tls /usr/share/devlab && \
    dpkg-query -W > /usr/share/devlab/packages.tsv && rm -rf /var/lib/apt/lists/* && \
    rm -f /var/lib/dbus/machine-id && truncate -s 0 /etc/machine-id

FROM ${BMC_OS_IMAGE} AS bmc
ARG APT_SNAPSHOT=20261201T000000Z
# Incus supplies the per-tray identities at boot. The inventory-enabled
# infra-controller binary serves Redfish directly for both BMC roles.
COPY --from=upstream-bmc /usr/local/bin/bmc-mock /usr/local/bin/bmc-mock
RUN install -d /etc/devlab/bmc-tls /usr/share/devlab && \
    dpkg-query -W > /usr/share/devlab/packages.tsv && \
    bmc-mock --help >/dev/null && sha256sum /usr/local/bin/bmc-mock > /usr/share/devlab/bmc-mock.sha256
COPY --chmod=0644 endpoint/eth0.network /etc/systemd/network/10-devlab-bmc.network
COPY bmc-mock/bmc-mock.service /etc/systemd/system/
# The workshop BlueField-3 profile has no explicit BMC firmware revision.
# The upstream CLI otherwise emits an empty BMC_Firmware inventory member,
# which makes NICo select legacy iPXE ingestion. Use Devlab's existing DPF
# rack revision and let the Rust implementation render the inventory.
RUN echo 'DPU_BMC_FIRMWARE=BF-25.10-24' > /usr/share/devlab/bmc-firmware
RUN systemctl enable systemd-networkd dbus.socket bmc-mock.service
CMD ["/sbin/init"]

FROM bmc AS host-bmc
# On bare metal the chassis power rail brings the DPU back after its firmware
# reset. Export the Rust BMC's observed transition to the Spark Incus start
# helper. Its initial On state and Redfish requests do not trigger the helper.
RUN install -d /etc/systemd/system/bmc-mock.service.d && \
    printf '%s\n' '[Service]' 'RuntimeDirectory=devlab-power' 'RuntimeDirectoryMode=0700' \
    'Environment=DEVLAB_POWER_OBSERVATION=/run/devlab-power/state.json' > /etc/systemd/system/bmc-mock.service.d/power.conf
RUN echo host-bmc > /usr/share/devlab/role && echo BMC_ROLE=host > /usr/share/devlab/bmc-role

FROM bmc AS dpu-bmc
# DPF can submit the same BFB and bf.cfg twice during reconciliation. The Rust
# BMC returns the active task for that URI so both callers see its outcome.
# The Rust BMC retains the selected DPF BFB name when its flash task completes.
# These BF3 component versions and the SHA-256 were measured from the workshop
# 3.5.0-89 bundle. An unlisted image cannot inherit a prior bundle's versions.
COPY <<'BFB_CATALOG' /usr/share/devlab/bfb-inventory.json
{
  "dpf-operator-system-bf-bundle-82514eeed6da18cb7331b568f001136875d053f7d3e5f71e39e08895f4b71b95.bfb": {
    "sha256": "823958b7fcf9f9354a640a88f0e3b06807204209fa9201c46b6e285202aee243",
    "uefi": "4.16.0-48-g3e1cb60aa0",
    "bsp": "4.16.0.14075"
  }
}
BFB_CATALOG
# Stock DPF installs a CA, requests a per-device CSR and enables client TLS
# through Redfish. Keep the enrolled certificate state private to this BMC.
RUN install -d /etc/systemd/system/bmc-mock.service.d && \
    printf '%s\n' '[Service]' 'StateDirectory=devlab-bmc-pki' 'StateDirectoryMode=0700' \
    'Environment=DEVLAB_BFB_CATALOG=/usr/share/devlab/bfb-inventory.json' 'Environment=DEVLAB_DPU_PKI=/var/lib/devlab-bmc-pki' > /etc/systemd/system/bmc-mock.service.d/pki.conf
RUN echo dpu-bmc > /usr/share/devlab/role && echo BMC_ROLE=dpu > /usr/share/devlab/bmc-role

FROM bmc AS power-shelf
# The shelf uses the upstream Lite-On Redfish model without a BlueField.
RUN echo power-shelf > /usr/share/devlab/role && \
    echo BMC_ROLE=host > /usr/share/devlab/bmc-role && \
    install -d /etc/systemd/system/bmc-mock.service.d && \
    printf '%s\n' '[Service]' 'ExecStart=' \
    'ExecStart=/usr/local/bin/bmc-mock --machine-role host --state-backend internal --hardware-profile liteon_power_shelf --cert-path /etc/devlab/bmc-tls --port 443 --redfish-auth' \
    > /etc/systemd/system/bmc-mock.service.d/profile.conf

FROM bmc AS nvlink-switch-tray
# Keep switch BMC and NVOS listeners separate inside the tray. DANTE routes
# their distinct equipment addresses directly to the corresponding ports.
COPY --from=nvlink-nvos /usr/local/bin/devlab-nvos /usr/local/bin/devlab-nvos
# The public adapter delegates file transfer to a confined OpenSSH service.
# Retained NVOS archives keep their own SSH listener.
# Use the signed ARM64 ports archive for OpenSSH and record the installed versions.
RUN --mount=from=nvlink-nvos,target=/nvos,ro \
    if test -f /nvos/usr/share/devlab/public-nvos; then \
      touch /usr/share/devlab/public-nvos && \
      cp /etc/apt/sources.list.d/ubuntu.sources /tmp/ubuntu.sources && \
      sed -i "s|https://snapshot.ubuntu.com/ubuntu/${APT_SNAPSHOT}|https://ports.ubuntu.com/ubuntu-ports|g" /etc/apt/sources.list.d/ubuntu.sources && \
      apt-get -o Acquire::Retries=10 -o APT::Update::Error-Mode=any update && \
      DEBIAN_FRONTEND=noninteractive apt-get -o Acquire::Retries=10 install -y --no-install-recommends openssh-server && \
      systemctl disable ssh.socket ssh.service && \
      rm -f /etc/ssh/ssh_host_* && \
      dpkg-query -W > /usr/share/devlab/packages.tsv && \
      mv /tmp/ubuntu.sources /etc/apt/sources.list.d/ubuntu.sources && \
      rm -rf /var/lib/apt/lists/*; \
    fi
COPY --chmod=0755 nvlink-switch-tray/configure-ssh /usr/local/libexec/devlab-nvos-ssh
COPY nvlink-switch-tray/devlab-nvos-ssh.service /etc/systemd/system/
COPY nvlink-switch-tray/devlab-nvos.service nvlink-switch-tray/devlab-nvos-control.service /etc/systemd/system/
RUN --mount=from=nvlink-nvos,target=/nvos,ro \
    if test -x /nvos/usr/local/libexec/devlab-nv-control; then \
      install -D -m 0755 /nvos/usr/local/libexec/devlab-nv-control /usr/local/libexec/devlab-nv-control && \
      install -d /etc/systemd/system/devlab-nvos.service.d && \
      printf '%s\n' '[Service]' 'Environment=DEVLAB_NVOS_LOCAL_BACKENDS=1' > /etc/systemd/system/devlab-nvos.service.d/backend.conf && \
      systemctl enable devlab-nvos-control.service; \
    fi
RUN echo nvlink-switch-tray > /usr/share/devlab/role && \
    echo BMC_ROLE=host > /usr/share/devlab/bmc-role && \
    install -d /etc/devlab/nvos-tls /etc/systemd/system/bmc-mock.service.d && \
    printf '%s\n' '[Service]' 'ExecStart=' \
    'ExecStart=/usr/local/bin/bmc-mock --machine-role host --state-backend internal --hardware-profile nvidia_switch_nd5200_ld --cert-path /etc/devlab/bmc-tls --port 443 --redfish-auth' \
    > /etc/systemd/system/bmc-mock.service.d/profile.conf && \
    systemctl enable devlab-nvos.service devlab-nvos-ssh.service
