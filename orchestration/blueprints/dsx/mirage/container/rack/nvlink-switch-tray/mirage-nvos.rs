// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

use std::{env, error::Error, fs::File, net::Ipv4Addr, path::PathBuf};

use nvos::management_interface::NvosManagementInterfaceState;
use nvos::model::{NvosRuntimeProfile, NvosSwitchIdentity};
use nvos::{NvosGnmiRuntimeConfig, NvosRuntime, NvosRuntimeConfig, NvosTlsConfig};
use serde::Deserialize;
use tokio::signal::unix::{SignalKind, signal};

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct Inventory {
    name: String,
    serial: String,
    mac: String,
    address: Ipv4Addr,
    version: String,
}

#[tokio::main]
async fn main() -> Result<(), Box<dyn Error>> {
    let mut terminate = signal(SignalKind::terminate())?;
    let inventory: Inventory = json::from_reader(File::open("/etc/mirage/nvos.json")?)?;
    for key in ["INFRASIM_NVOS_ADMIN_USERNAME", "INFRASIM_NVOS_ADMIN_PASSWORD",
                "INFRASIM_NVOS_HOST_USERNAME", "INFRASIM_NVOS_HOST_PASSWORD"] {
        if env::var(key).unwrap_or_default().is_empty() {
            return Err(format!("missing tray credential setting {key}").into());
        }
    }
    let platform = "gb200-nvl-switch-tray".to_owned();
    let runtime = NvosRuntime::start(NvosRuntimeConfig {
        address: Ipv4Addr::UNSPECIFIED.to_string(),
        nvue_port: 8443,
        ssh_port: 22,
        nmxc_port: 9370,
        nvue_listener_enabled: true,
        identity: NvosSwitchIdentity {
            hostname: inventory.name,
            serial_number: inventory.serial,
            management_mac: inventory.mac.clone(),
            platform: platform.clone(),
            model: "NVLink Switch Tray".to_owned(),
        },
        chassis_location: None,
        management_interface: Some(NvosManagementInterfaceState {
            address: Some(inventory.address),
            ..NvosManagementInterfaceState::new("eth0", inventory.mac)
        }),
        profile: NvosRuntimeProfile::new(inventory.version, platform),
        tls: NvosTlsConfig {
            generated_self_signed: false,
            cert_pem_path: Some(PathBuf::from("/etc/mirage/nvos-tls/tls.crt")),
            key_pem_path: Some(PathBuf::from("/etc/mirage/nvos-tls/tls.key")),
        },
        nmxc_enabled: true,
        gnmi: NvosGnmiRuntimeConfig {
            listener_configured: false,
            enabled: false,
            port: 0,
            public_port: None,
        },
        nv_bridge_seed: None,
        remote_transfer_enabled: false,
        remote_transfer_allowed_schemes: Vec::new(),
    }).await?;
    terminate.recv().await;
    runtime.stop().await?;
    Ok(())
}
