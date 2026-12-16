// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

use std::{
    collections::HashSet,
    env,
    fs::File,
    net::{Ipv4Addr, SocketAddr},
    sync::Arc,
};

use axum::{
    extract::Request,
    http::StatusCode,
    middleware::{self, Next},
    response::{IntoResponse, Response},
};
use axum_server::tls_rustls::RustlsConfig;
use bmc_mock::{HardwareType, HostMachineInfo, injection::InjectionStore, nvue_router_with_identity};
use eyre::{Result, WrapErr, ensure, eyre};
use mac_address::MacAddress;
use nmxc_mock::{
    NmxcMock, NmxcMockConfig, SimComputeNode, SimDomain, SimGpu, SimSwitch, StaticInventory,
};
use serde::Deserialize;
use tokio::net::TcpListener;
use uuid::Uuid;

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct Inventory {
    name: String,
    serial: String,
    mac: MacAddress,
    address: Ipv4Addr,
    version: String,
    #[serde(default)]
    rack: Option<String>,
    #[serde(default)]
    bmc_mac: Option<MacAddress>,
    #[serde(default)]
    fabric: Option<Fabric>,
    #[serde(default)]
    tray_index: Option<u32>,
    #[serde(default)]
    rack_serial: Option<String>,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct Fabric {
    chassis_serial: String,
    slot_number: u32,
    tray_index: u32,
    num_switches: u32,
    compute_nodes: Vec<ComputeNode>,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct ComputeNode {
    chassis_serial: String,
    slot_number: u32,
    tray_index: u32,
    host_id: u32,
    gpus: Vec<Gpu>,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct Gpu {
    uid: u64,
    module_id: u32,
}

impl Inventory {
    fn domain(&self) -> Result<SimDomain> {
        let rack = self.rack.as_deref().unwrap_or(&self.serial);
        ensure!(!rack.is_empty(), "missing rack identity");
        let mut domain = SimDomain {
            key: rack.to_owned(),
            domain_uuid: Uuid::new_v5(&Uuid::NAMESPACE_DNS, rack.as_bytes()),
            nvos_ips: vec![self.address.into()],
            switches: vec![SimSwitch {
                chassis_serial: self.rack_serial.as_ref().unwrap_or(&self.serial).clone(),
                tray_index: self.tray_index.unwrap_or(0),
                num_switches: 2,
                ..Default::default()
            }],
            compute_nodes: Vec::new(),
        };
        if let Some(fabric) = &self.fabric {
            ensure!(
                !fabric.chassis_serial.is_empty() && fabric.num_switches > 0,
                "invalid switch fabric identity"
            );
            domain.key.clone_from(&fabric.chassis_serial);
            domain.domain_uuid = Uuid::new_v5(&Uuid::NAMESPACE_DNS, fabric.chassis_serial.as_bytes());
            domain.switches[0] = SimSwitch {
                chassis_serial: fabric.chassis_serial.clone(),
                slot_number: fabric.slot_number,
                tray_index: fabric.tray_index,
                num_switches: fabric.num_switches,
            };
            let mut guids = HashSet::new();
            for node in &fabric.compute_nodes {
                ensure!(
                    node.chassis_serial == fabric.chassis_serial,
                    "compute node has a different fabric identity"
                );
                let mut gpus = Vec::new();
                for gpu in &node.gpus {
                    ensure!(
                        gpu.uid != 0 && guids.insert(gpu.uid),
                        "missing or duplicate GPU fabric GUID"
                    );
                    gpus.push(SimGpu {
                        uid: gpu.uid,
                        module_id: gpu.module_id,
                    });
                }
                domain.compute_nodes.push(SimComputeNode {
                    chassis_serial: node.chassis_serial.clone(),
                    slot_number: node.slot_number,
                    tray_index: node.tray_index,
                    host_id: node.host_id,
                    gpus,
                });
            }
        }
        Ok(domain)
    }
}

async fn nvue_only(request: Request, next: Next) -> Response {
    // The upstream test router also exposes fault injection controls.
    if request.uri().path().starts_with("/nvue_v1/") {
        next.run(request).await
    } else {
        StatusCode::NOT_FOUND.into_response()
    }
}

#[tokio::main]
async fn main() -> Result<()> {
    let path = env::var_os("DEVLAB_NVOS_INVENTORY")
        .unwrap_or_else(|| "/etc/devlab/nvos.json".into());
    let inventory: Inventory = serde_json::from_reader(File::open(path)?)?;
    ensure!(
        !inventory.serial.is_empty() && !inventory.name.is_empty(),
        "missing switch identity"
    );
    if let Some(bmc_mac) = inventory.bmc_mac {
        ensure!(bmc_mac != inventory.mac, "switch interfaces share a MAC");
    }
    let release = match inventory.version.as_str() {
        "25.02.2553" => "25.02.2553",
        "25.02.4463" => "25.02.4463",
        _ => return Err(eyre!("unsupported GB200 NVOS release")),
    };
    // Keep the existing site-supplied account contract for installed tray images.
    let user = env::var("INFRASIM_NVOS_ADMIN_USERNAME").wrap_err("missing NVOS administrator")?;
    let password = env::var("INFRASIM_NVOS_ADMIN_PASSWORD").wrap_err("missing NVOS administrator password")?;
    ensure!(
        !user.is_empty() && !password.is_empty(),
        "empty NVOS administrator credentials"
    );
    let domain = inventory.domain()?;
    let host = HostMachineInfo {
        hw_type: HardwareType::NvidiaSwitchNd5200Ld,
        rack_placement: None,
        bmc_mac_address: inventory.bmc_mac.unwrap_or(inventory.mac),
        serial: inventory.serial.clone(),
        dpus: Vec::new(),
        non_dpu_mac_address: None,
        nvos_mac_addresses: vec![inventory.mac],
        switch_serial_number: Some(inventory.serial),
        // The stock switch profile allocates two auxiliary management MACs.
        hw_mac_addr_pool: bmc_mock::mac_address_pool::PoolConfig::new(inventory.mac, 2)?,
        delta_psu_power: None,
        initial_host_firmware: None,
        desired_host_firmware: None,
    };
    let nvue = nvue_router_with_identity(
        &host,
        Arc::new(InjectionStore::new()),
        inventory.name,
        release,
        user,
        password,
    )
    .ok_or_else(|| eyre!("switch profile has no NVUE router"))?
    .layer(middleware::from_fn(nvue_only));
    let nmxc = nmxc_mock::router(Arc::new(NmxcMock::new(
        Arc::new(StaticInventory::new(Arc::from([domain]))),
        NmxcMockConfig::default(),
    )));
    if env::var_os("DEVLAB_NVOS_LOCAL_BACKENDS").is_some() {
        let api = TcpListener::bind((Ipv4Addr::LOCALHOST, 18443)).await?;
        let fabric = TcpListener::bind((Ipv4Addr::LOCALHOST, 19370)).await?;
        tokio::try_join!(
            async { axum::serve(api, nvue).await },
            async { axum::serve(fabric, nmxc).await },
        )?;
        return Ok(());
    }
    rustls::crypto::aws_lc_rs::default_provider()
        .install_default()
        .map_err(|_| eyre!("NVOS TLS provider was already configured"))?;
    let tls = RustlsConfig::from_pem_file(
        "/etc/devlab/nvos-tls/tls.crt",
        "/etc/devlab/nvos-tls/tls.key",
    )
    .await?;
    let nvue_address = SocketAddr::from((Ipv4Addr::UNSPECIFIED, 8443));
    let nmx_listener = TcpListener::bind("0.0.0.0:9370").await?;
    tokio::try_join!(
        axum_server::bind_rustls(nvue_address, tls).serve(nvue.into_make_service()),
        async { axum::serve(nmx_listener, nmxc).await },
    )?;
    Ok(())
}
