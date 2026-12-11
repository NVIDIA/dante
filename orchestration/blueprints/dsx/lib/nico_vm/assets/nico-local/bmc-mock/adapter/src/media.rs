// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: MIT

//! Media identity and one-time media boot through the vm-bmc-virsh shim.
//!
//! The shim reports an inserted medium's opaque identity as a `vm-media://ID`
//! source in `domblklist --details` and adds `boot-selection`, `boot-once-media`
//! and `boot-default` commands. Planning performs no I/O; execution runs in one
//! bmc-mock libvirt session, so no other backend operation interleaves with it.

use bmc_mock::libvirt::{LibvirtSession, SessionBootOrder};
use bmc_mock::{ActionError, PowerState, ResourceResetType};

const MEDIA_SOURCE_PREFIX: &str = "vm-media://";

/// The backend operations a media boot needs: one libvirt session in production.
pub(crate) trait MediaBackend {
    async fn virsh(&mut self, arguments: &[&str]) -> Result<Vec<u8>, ActionError>;
    async fn power_state(&mut self) -> Result<Option<PowerState>, ActionError>;
    async fn power(&mut self, reset_type: ResourceResetType) -> Result<(), ActionError>;
}

impl MediaBackend for LibvirtSession {
    async fn virsh(&mut self, arguments: &[&str]) -> Result<Vec<u8>, ActionError> {
        Ok(LibvirtSession::virsh(self, arguments.iter().copied())
            .await?
            .stdout)
    }

    async fn power_state(&mut self) -> Result<Option<PowerState>, ActionError> {
        LibvirtSession::power_state(self).await
    }

    async fn power(&mut self, reset_type: ResourceResetType) -> Result<(), ActionError> {
        // `Keep`: this session prepared the boot itself, through the shim's
        // `boot-once-media`, so the start or reset must not reapply the BMC's
        // boot order first. The shim treats a disk-first `define` as a disarm,
        // so `Apply` would cancel the media selection. Because this boot does
        // not use the BMC's boot configuration, a pending Redfish one-time
        // override stays pending for the next boot that applies it.
        LibvirtSession::power(self, reset_type, SessionBootOrder::Keep).await
    }
}

/// Returns the identity of the medium attached at `target`.
///
/// `Ok(None)` means the target is absent or its source is not a VM medium.
pub(crate) fn media_identity(
    block_list: &str,
    target: &str,
) -> Result<Option<String>, ActionError> {
    let mut identity = None;
    for line in block_list.lines() {
        let fields: Vec<_> = line.split_whitespace().collect();
        let [_, _, line_target, source] = fields[..] else {
            continue;
        };
        if line_target != target {
            continue;
        }
        let Some(id) = source.strip_prefix(MEDIA_SOURCE_PREFIX) else {
            continue;
        };
        if id.is_empty() {
            return Err(ActionError::BadRequest(eyre::eyre!(
                "backend reported an empty media identity for {target}"
            )));
        }
        if identity.replace(id.to_owned()).is_some() {
            return Err(ActionError::BadRequest(eyre::eyre!(
                "multiple media identities match {target}"
            )));
        }
    }
    Ok(identity)
}

/// What to do for a media boot request, given the shim's current boot selection.
#[derive(Debug, Eq, PartialEq)]
pub(crate) enum MediaBootPlan {
    /// The same medium is already reserved or its boot has started: do nothing.
    AlreadyAccepted,
    /// Select the medium and start or reset the target. Cancel a pending network
    /// selection first so it cannot run after the media boot.
    Arm { cancel_pending_network: bool },
}

/// Plans a media boot without replaying an accepted one.
///
/// A started attempt for the same medium is never started again. An attempt in an
/// uncertain state, or a pending selection of another medium, needs inspection.
pub(crate) fn plan_media_boot(
    selection: &serde_json::Value,
    media_id: &str,
) -> Result<MediaBootPlan, ActionError> {
    if selection["reserved"]["media_id"].as_str() == Some(media_id) {
        return Ok(MediaBootPlan::AlreadyAccepted);
    }
    if selection["attempt"]["media_id"].as_str() == Some(media_id) {
        return match selection["attempt"]["state"].as_str() {
            Some("started") => Ok(MediaBootPlan::AlreadyAccepted),
            _ => Err(ActionError::BadRequest(eyre::eyre!(
                "previous media boot outcome is uncertain; inspect the target before rearming"
            ))),
        };
    }
    match selection["pending"]["boot_device"].as_str() {
        Some("network") => Ok(MediaBootPlan::Arm {
            cancel_pending_network: true,
        }),
        Some("media") if selection["pending"]["media_id"].as_str() != Some(media_id) => Err(
            ActionError::BadRequest(eyre::eyre!("another media boot selection is pending")),
        ),
        _ => Ok(MediaBootPlan::Arm {
            cancel_pending_network: false,
        }),
    }
}

/// Reads the identity of the medium attached at libvirt `target`.
pub(crate) async fn inserted_identity(
    backend: &mut impl MediaBackend,
    domain: &str,
    target: &str,
) -> Result<Option<String>, ActionError> {
    let listing = backend.virsh(&["domblklist", "--details", domain]).await?;
    let listing = String::from_utf8(listing).map_err(|error| {
        ActionError::Internal(eyre::eyre!(
            "virsh domblklist returned invalid UTF-8: {error}"
        ))
    })?;
    media_identity(&listing, target)
}

/// Boots once from the medium `media_id` attached at `target`.
///
/// The caller holds the drive's lock, so no insert or eject runs meanwhile; the
/// identity is checked again here against the attached medium.
///
/// `before_power` runs right before the start or reset is sent to the backend.
/// A repeated request for an accepted boot sends none and does not call it.
/// `power_refused` gets its value back if the command failed and is known not
/// to have run; see `power_was_refused`.
pub(crate) async fn boot_media_once<T>(
    backend: &mut impl MediaBackend,
    domain: &str,
    target: &str,
    media_id: &str,
    before_power: impl FnOnce() -> T,
    power_refused: impl FnOnce(T),
) -> Result<(), ActionError> {
    if inserted_identity(backend, domain, target).await?.as_deref() != Some(media_id) {
        return Err(ActionError::BadRequest(eyre::eyre!(
            "inserted media identity changed"
        )));
    }
    let selection = backend.virsh(&["boot-selection", domain]).await?;
    let selection: serde_json::Value =
        serde_json::from_slice(&selection).map_err(|error| ActionError::Internal(error.into()))?;
    let MediaBootPlan::Arm {
        cancel_pending_network,
    } = plan_media_boot(&selection, media_id)?
    else {
        return Ok(());
    };
    // Choose the power command before arming, so an unknown or unbootable
    // state leaves no selection behind for a later reset to consume.
    let reset_type = match backend.power_state().await? {
        Some(PowerState::On) => ResourceResetType::ForceRestart,
        Some(PowerState::Off) => ResourceResetType::On,
        _ => {
            return Err(ActionError::BadRequest(eyre::eyre!(
                "target power state is not bootable"
            )));
        }
    };
    if cancel_pending_network {
        backend.virsh(&["boot-default", domain]).await?;
    }
    // This start or reset consumes the selection. If arming or the power
    // command fails, withdraw the selection (a failed arm may still have been
    // recorded) and report the original error.
    let booted = match backend.virsh(&["boot-once-media", domain, media_id]).await {
        Ok(_) => {
            let noted = before_power();
            let booted = backend.power(reset_type).await;
            if booted.is_err() && power_was_refused(backend, domain, media_id).await {
                power_refused(noted);
            }
            booted
        }
        Err(error) => Err(error),
    };
    if let Err(error) = booted {
        // `boot-default` clears only the pending selection; a start or restart
        // the daemon already accepted keeps its own reserved boot source.
        if let Err(cancel) = backend.virsh(&["boot-default", domain]).await {
            tracing::error!(%domain, error = %cancel, "could not cancel the one-time media boot selection after a failed boot");
        }
        return Err(error);
    }
    Ok(())
}

/// Whether a failed start or reset for the armed medium is known not to have
/// run.
///
/// The backend reports every failure the same way, whether the shim refused
/// the command or its outcome is unknown (a lost connection, a stopped
/// backend). The shim's selection tells them apart: a start or reset it accepts
/// consumes the armed selection and leaves a reserved source or an attempt for
/// the medium. Only an armed selection that is still pending, with neither,
/// proves the command did not run. A selection that cannot be read proves
/// nothing.
async fn power_was_refused(backend: &mut impl MediaBackend, domain: &str, media_id: &str) -> bool {
    let Ok(selection) = backend.virsh(&["boot-selection", domain]).await else {
        return false;
    };
    let Ok(selection) = serde_json::from_slice::<serde_json::Value>(&selection) else {
        return false;
    };
    selection["pending"]["boot_device"].as_str() == Some("media")
        && selection["pending"]["media_id"].as_str() == Some(media_id)
        && selection["reserved"]["media_id"].as_str() != Some(media_id)
        && selection["attempt"]["media_id"].as_str() != Some(media_id)
}

#[cfg(test)]
mod tests {
    use std::cell::RefCell;

    use serde_json::json;

    use super::*;

    #[test]
    fn reads_vm_media_identity_and_ignores_ordinary_sources() {
        let vm = "Type Device Target Source\nfile cdrom sdc vm-media://media-1\n";
        assert_eq!(
            media_identity(vm, "sdc").unwrap().as_deref(),
            Some("media-1")
        );
        assert_eq!(media_identity(vm, "sdb").unwrap(), None);
        let libvirt = " Type   Device   Target   Source\n\
            ------------------------------------------\n \
            file   disk     vda      /var/lib/libvirt/images/a.qcow2\n \
            file   cdrom    sdc      /tmp/config.iso\n";
        assert_eq!(media_identity(libvirt, "sdc").unwrap(), None);
        assert_eq!(media_identity("", "sdc").unwrap(), None);
    }

    #[test]
    fn rejects_empty_or_ambiguous_identities() {
        assert!(media_identity("file cdrom sdc vm-media://\n", "sdc").is_err());
        assert!(
            media_identity(
                "file cdrom sdc vm-media://a\nfile cdrom sdc vm-media://b\n",
                "sdc"
            )
            .is_err()
        );
    }

    #[test]
    fn never_replays_an_accepted_media_boot() {
        let arm = |cancel_pending_network| MediaBootPlan::Arm {
            cancel_pending_network,
        };
        for (name, selection, expected) in [
            (
                "nothing pending",
                json!({"pending": {"boot_device": "disk"}}),
                Ok(arm(false)),
            ),
            ("no selection", json!({}), Ok(arm(false))),
            (
                "network pending",
                json!({"pending": {"boot_device": "network"}}),
                Ok(arm(true)),
            ),
            (
                "same media pending",
                json!({"pending": {"boot_device": "media", "media_id": "media-1"}}),
                Ok(arm(false)),
            ),
            (
                "other media pending",
                json!({"pending": {"boot_device": "media", "media_id": "other"}}),
                Err(()),
            ),
            (
                "reserved",
                json!({"pending": {"boot_device": "network"}, "reserved": {"boot_device": "media", "media_id": "media-1"}}),
                Ok(MediaBootPlan::AlreadyAccepted),
            ),
            (
                "started",
                json!({"pending": {"boot_device": "disk"}, "attempt": {"media_id": "media-1", "state": "started"}}),
                Ok(MediaBootPlan::AlreadyAccepted),
            ),
            (
                "uncertain",
                json!({"pending": {"boot_device": "disk"}, "attempt": {"media_id": "media-1", "state": "uncertain"}}),
                Err(()),
            ),
            (
                "another medium's attempt",
                json!({"pending": {"boot_device": "disk"}, "attempt": {"media_id": "old", "state": "uncertain"}}),
                Ok(arm(false)),
            ),
        ] {
            assert_eq!(
                plan_media_boot(&selection, "media-1").map_err(drop),
                expected,
                "{name}"
            );
        }
    }

    /// A shim whose commands are recorded; `failing` commands fail.
    struct FakeShim {
        power: Option<PowerState>,
        selection: RefCell<serde_json::Value>,
        failing: Vec<&'static str>,
        /// The selection a failing start or reset leaves behind, if it changes it.
        after_failed_power: Option<serde_json::Value>,
        log: RefCell<Vec<String>>,
    }

    impl FakeShim {
        fn new(power: Option<PowerState>, selection: serde_json::Value) -> Self {
            Self {
                power,
                selection: RefCell::new(selection),
                failing: vec![],
                after_failed_power: None,
                log: RefCell::default(),
            }
        }

        fn fail(&self, command: &str) -> Result<(), ActionError> {
            self.log.borrow_mut().push(command.to_owned());
            if self.failing.contains(&command) {
                return Err(ActionError::Internal(eyre::eyre!("{command} failed")));
            }
            Ok(())
        }
    }

    impl MediaBackend for FakeShim {
        async fn virsh(&mut self, arguments: &[&str]) -> Result<Vec<u8>, ActionError> {
            self.fail(arguments[0])?;
            Ok(match arguments[0] {
                "domblklist" => {
                    b"Type Device Target Source\nfile cdrom sdc vm-media://media-1\n".to_vec()
                }
                "boot-selection" => self.selection.borrow().to_string().into_bytes(),
                "boot-default" => {
                    *self.selection.borrow_mut() = json!({"pending": {"boot_device": "disk"}});
                    vec![]
                }
                "boot-once-media" => {
                    *self.selection.borrow_mut() =
                        json!({"pending": {"boot_device": "media", "media_id": arguments[2]}});
                    vec![]
                }
                command => panic!("unexpected command {command}"),
            })
        }

        async fn power_state(&mut self) -> Result<Option<PowerState>, ActionError> {
            self.fail("domstate")?;
            Ok(self.power)
        }

        async fn power(&mut self, reset_type: ResourceResetType) -> Result<(), ActionError> {
            let result = self.fail(match reset_type {
                ResourceResetType::On => "start",
                ResourceResetType::ForceRestart => "reset",
                other => panic!("unexpected power command {other:?}"),
            });
            if result.is_err()
                && let Some(left) = &self.after_failed_power
            {
                *self.selection.borrow_mut() = left.clone();
            }
            result
        }
    }

    #[tokio::test]
    async fn media_boot_with_unknown_power_state_arms_nothing() {
        let network = json!({"pending": {"boot_device": "network"}});
        let mut shim = FakeShim::new(None, network.clone());
        let result =
            boot_media_once(&mut shim, "power-target", "sdc", "media-1", || (), |()| ()).await;
        assert!(
            matches!(result, Err(ActionError::BadRequest(_))),
            "{result:?}"
        );
        assert_eq!(
            *shim.log.borrow(),
            ["domblklist", "boot-selection", "domstate"]
        );
        assert_eq!(
            *shim.selection.borrow(),
            network,
            "neither a media nor the network selection changes"
        );
    }

    #[tokio::test]
    async fn failed_media_boot_cancels_the_selection_and_keeps_the_power_error() {
        // What the failed command leaves in the shim, and whether that proves
        // it did not run: only the armed selection, still pending, does.
        let outcomes = [
            (None, true),
            (
                Some(
                    json!({"pending": {"boot_device": "disk"}, "attempt": {"media_id": "media-1", "state": "uncertain"}}),
                ),
                false,
            ),
            (
                Some(
                    json!({"pending": {"boot_device": "media", "media_id": "media-1"}, "reserved": {"boot_device": "media", "media_id": "media-1"}}),
                ),
                false,
            ),
            (Some(json!({"pending": {"boot_device": "disk"}})), false),
            (Some(json!("unreadable")), false),
        ];
        for (power, command) in [(PowerState::Off, "start"), (PowerState::On, "reset")] {
            for (cancel_fails, (left, refused)) in [false, true]
                .into_iter()
                .flat_map(|cancel| outcomes.clone().map(|outcome| (cancel, outcome)))
            {
                let case = format!("{command}, cancel fails: {cancel_fails}, leaves {left:?}");
                let mut shim = FakeShim::new(Some(power), json!({}));
                shim.failing.push(command);
                shim.after_failed_power = left;
                if cancel_fails {
                    shim.failing.push("boot-default");
                }
                let withdrawn = std::cell::Cell::new(false);
                let result = boot_media_once(
                    &mut shim,
                    "power-target",
                    "sdc",
                    "media-1",
                    || "noted",
                    |noted| {
                        assert_eq!(noted, "noted");
                        withdrawn.set(true)
                    },
                )
                .await;
                let Err(ActionError::Internal(error)) = result else {
                    panic!("{case}: {result:?}");
                };
                assert!(
                    error.to_string().contains(&format!("{command} failed")),
                    "{case}: {error}"
                );
                assert_eq!(withdrawn.get(), refused, "{case}");
                assert_eq!(
                    *shim.log.borrow(),
                    [
                        "domblklist",
                        "boot-selection",
                        "domstate",
                        "boot-once-media",
                        command,
                        "boot-selection",
                        "boot-default"
                    ],
                    "{case}"
                );
                if !cancel_fails {
                    assert_eq!(
                        *shim.selection.borrow(),
                        json!({"pending": {"boot_device": "disk"}}),
                        "{case}"
                    );
                }
            }
        }
    }

    #[tokio::test]
    async fn media_boot_cancels_pending_network_and_keeps_its_own_selection() {
        for (power, command) in [(PowerState::Off, "start"), (PowerState::On, "reset")] {
            let mut shim =
                FakeShim::new(Some(power), json!({"pending": {"boot_device": "network"}}));
            let noted = std::cell::Cell::new(false);
            boot_media_once(
                &mut shim,
                "power-target",
                "sdc",
                "media-1",
                || noted.set(true),
                |()| panic!("an accepted power command is not refused"),
            )
            .await
            .unwrap();
            assert!(noted.get(), "the power command is announced");
            assert_eq!(
                *shim.log.borrow(),
                [
                    "domblklist",
                    "boot-selection",
                    "domstate",
                    "boot-default",
                    "boot-once-media",
                    command
                ]
            );
            assert_eq!(
                *shim.selection.borrow(),
                json!({"pending": {"boot_device": "media", "media_id": "media-1"}})
            );
        }
    }

    #[tokio::test]
    async fn media_boot_rejects_a_changed_identity_and_never_replays_an_accepted_boot() {
        let mut shim = FakeShim::new(Some(PowerState::On), json!({}));
        assert!(matches!(
            boot_media_once(&mut shim, "power-target", "sdc", "stale", || (), |()| ()).await,
            Err(ActionError::BadRequest(_))
        ));
        assert_eq!(*shim.log.borrow(), ["domblklist"]);

        let mut shim = FakeShim::new(
            Some(PowerState::On),
            json!({"reserved": {"boot_device": "media", "media_id": "media-1"}}),
        );
        boot_media_once(
            &mut shim,
            "power-target",
            "sdc",
            "media-1",
            || panic!("an accepted boot sends no power command"),
            |()| (),
        )
        .await
        .unwrap();
        assert_eq!(*shim.log.borrow(), ["domblklist", "boot-selection"]);
    }
}
