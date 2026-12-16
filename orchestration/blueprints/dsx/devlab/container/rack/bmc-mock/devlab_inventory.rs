// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

use std::collections::BTreeMap;
use std::ffi::OsString;
use std::fs::File;

use bmc_mock::{DpuMachineInfo, HardwareType, MachineInfo, MachineRouterOptions, RackInfo, RackType, TrayPlacement};
use eyre::{Result, ensure};
use mac_address::MacAddress;
use serde::Deserialize;

#[derive(Default, Deserialize)]
struct Firmware {
    #[serde(default)]
    managers: BTreeMap<String, String>,
    #[serde(default)]
    inventory: BTreeMap<String, String>,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct Inventory {
    host_serial: String,
    host_bmc_mac: MacAddress,
    #[serde(flatten)]
    dpu: CardInventory,
    #[serde(default)]
    cards: Vec<CardInventory>,
    #[serde(default)]
    firmware: Firmware,
    #[serde(default)]
    rack_position: Option<u8>,
    #[serde(default)]
    rack_serial: Option<String>,
    factory_user: String,
    factory_password: String,
}

#[derive(Deserialize)]
struct CardInventory {
    dpu_serial: String,
    dpu_bmc_mac: MacAddress,
    host_pf_mac: MacAddress,
    dpu_oob_mac: MacAddress,
    #[serde(default)]
    dpu_firmware: Firmware,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct ShelfInventory {
    shelf_serial: String,
    shelf_bmc_mac: MacAddress,
    factory_user: String,
    factory_password: String,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct SwitchInventory {
    switch_serial: String,
    switch_bmc_mac: MacAddress,
    switch_nvos_mac: MacAddress,
    factory_user: String,
    factory_password: String,
}

impl CardInventory {
    fn bind_dpu(&self, dpu: &mut DpuMachineInfo) {
        dpu.serial.clone_from(&self.dpu_serial);
        dpu.bmc_mac_address = self.dpu_bmc_mac;
        dpu.host_mac_address = self.host_pf_mac;
        dpu.oob_mac_address = self.dpu_oob_mac;
        let versions = &mut dpu.settings.firmware_versions;
        let source = &self.dpu_firmware.inventory;
        if let Some(bmc) = source
            .get("BMC_Firmware")
            .or_else(|| self.dpu_firmware.managers.get("bmc"))
        {
            versions.bmc = Some(bmc.clone());
        }
        for (id, field) in [
            ("DPU_UEFI", &mut versions.uefi),
            ("DPU_NIC", &mut versions.nic),
            ("DPU_BSP", &mut versions.bsp),
            ("Bluefield_FW_ERoT", &mut versions.cec),
        ] {
            if let Some(value) = source.get(id) {
                *field = Some(value.clone());
            }
        }
    }
}

pub(super) fn bind(
    info: &mut MachineInfo,
    options: &mut MachineRouterOptions,
    path: OsString,
) -> Result<()> {
    if let MachineInfo::Host(host) = info
        && host.hw_type == HardwareType::NvidiaSwitchNd5200Ld
    {
        let input: SwitchInventory = serde_json::from_reader(File::open(path)?)?;
        ensure!(!input.switch_serial.is_empty(), "empty switch serial");
        ensure!(input.switch_bmc_mac != input.switch_nvos_mac, "switch interfaces share a MAC");
        ensure!(
            !input.factory_user.is_empty() && !input.factory_password.is_empty(),
            "empty factory account"
        );
        host.serial.clone_from(&input.switch_serial);
        host.switch_serial_number = Some(input.switch_serial);
        host.bmc_mac_address = input.switch_bmc_mac;
        host.nvos_mac_addresses = vec![input.switch_nvos_mac];
        options.factory_account = Some((input.factory_user, input.factory_password));
        return Ok(());
    }
    if let MachineInfo::Host(host) = info
        && host.hw_type == HardwareType::LiteOnPowerShelf
    {
        let input: ShelfInventory = serde_json::from_reader(File::open(path)?)?;
        ensure!(!input.shelf_serial.is_empty(), "empty shelf serial");
        ensure!(
            !input.factory_user.is_empty() && !input.factory_password.is_empty(),
            "empty factory account"
        );
        host.serial = input.shelf_serial;
        host.bmc_mac_address = input.shelf_bmc_mac;
        options.factory_account = Some((input.factory_user, input.factory_password));
        return Ok(());
    }
    let input: Inventory = serde_json::from_reader(File::open(path)?)?;
    ensure!(
        !input.host_serial.is_empty() && !input.dpu.dpu_serial.is_empty(),
        "empty hardware serial"
    );
    ensure!(
        !input.factory_user.is_empty() && !input.factory_password.is_empty(),
        "empty factory account"
    );
    match info {
        MachineInfo::Host(host) => {
            if let Some(position) = input.rack_position {
                let placement = RackInfo { rack_type: RackType::WiwynnGb200Nvl72 }.placement(position);
                ensure!(matches!(placement.tray(), Some(TrayPlacement::Compute { .. })),
                        "invalid NVL72 compute tray position");
                host.rack_placement = Some(placement);
                let serial = input.rack_serial.as_deref().ok_or_else(|| eyre::eyre!("missing NVL72 rack serial"))?;
                ensure!(serial.parse::<i64>().is_ok_and(|value| value > 0), "invalid NVL72 rack serial");
                host.rack_chassis_serial = Some(serial.to_owned());
            }
            host.serial.clone_from(&input.host_serial);
            host.system_serial = Some(input.host_serial.clone());
            host.bmc_mac_address = input.host_bmc_mac;
            let cards = if input.cards.is_empty() {
                std::slice::from_ref(&input.dpu)
            } else {
                input.cards.as_slice()
            };
            ensure!(host.dpus.len() >= cards.len(), "profile has too few PCIe slots");
            host.dpus.truncate(cards.len());
            for (card, dpu) in cards.iter().zip(&mut host.dpus) {
                card.bind_dpu(dpu);
            }
            for (source, manager) in [("bmc", "BMC_0"), ("hmc", "HGX_BMC_0")] {
                if let Some(version) = input.firmware.managers.get(source) {
                    options
                        .manager_versions
                        .insert(manager.to_string(), version.clone());
                }
            }
        }
        MachineInfo::Dpu(dpu) => {
            input.dpu.bind_dpu(dpu);
            if let Some(version) = input.firmware.managers.get("bmc").or(dpu
                .settings
                .firmware_versions
                .bmc
                .as_ref())
            {
                options
                    .manager_versions
                    .insert("Bluefield_BMC".to_string(), version.clone());
            }
        }
    }
    options.firmware_inventory = input.firmware.inventory;
    options.factory_account = Some((input.factory_user, input.factory_password));
    Ok(())
}

/// The stock internal backend keeps account rotations and BFB state in RAM.
/// Persist its own snapshot format before acknowledging subsequent requests.
pub(super) fn durable_router<C: bmc_mock::Callbacks>(
    router: axum::Router,
    state: std::sync::Arc<bmc_mock::BmcState<C>>,
) -> Result<axum::Router> {
    use axum::response::IntoResponse;
    use bmc_mock::persistence::{PersistedBmcState, atomic_write};
    use std::sync::{Arc, Mutex};
    let Some(dir) = std::env::var_os("DEVLAB_BMC_STATE") else {
        return Ok(router);
    };
    let path = std::path::PathBuf::from(dir).join("state.json");
    let saved: Option<PersistedBmcState> = match std::fs::read(&path) {
        Ok(bytes) => {
            Some(serde_json::from_slice(&bytes).map_err(|_| eyre::eyre!("invalid BMC snapshot"))?)
        }
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => None,
        Err(e) => return Err(e.into()),
    };
    if let Some(prior) = &saved {
        state.restore_persisted(prior)?;
    }
    let last = Arc::new(Mutex::new(saved));
    Ok(router.layer(axum::middleware::from_fn(
        move |req, next: axum::middleware::Next| {
            let (state, last, path) = (state.clone(), last.clone(), path.clone());
            async move {
                let reply = next.run(req).await;
                let mut previous = last.lock().unwrap();
                let current = state.persisted();
                if previous.as_ref() != Some(&current) {
                    let result = serde_json::to_vec(&current)
                        .map_err(bmc_mock::persistence::PersistenceError::from)
                        .and_then(|bytes| atomic_write(&path, &bytes));
                    if let Err(e) = result {
                        tracing::error!(error = %e, "failed to persist BMC state");
                        return axum::http::StatusCode::INTERNAL_SERVER_ERROR.into_response();
                    }
                    *previous = Some(current);
                }
                reply
            }
        },
    )))
}
