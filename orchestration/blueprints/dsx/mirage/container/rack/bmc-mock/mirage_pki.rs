// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//! Direct Redfish certificate enrollment for a BlueField Incus BMC.
//! The endpoint key stays on the device. DPF signs its CSR and supplies the client leaf.
use std::fs;
use std::io::{BufReader, Write};
use std::net::Ipv4Addr;
use std::path::{Path, PathBuf};
use std::process::Command;
use std::sync::{Arc, Mutex, OnceLock};

use axum::{
    Json, Router,
    extract::DefaultBodyLimit,
    http::StatusCode,
    response::{IntoResponse, Response},
    routing::post,
};
use axum_server::tls_rustls::RustlsConfig;
use eyre::{Result, ensure, eyre};
use rustls::{
    RootCertStore, ServerConfig, pki_types::CertificateDer, server::WebPkiClientVerifier,
};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use tempfile::NamedTempFile;

const TRUST: &str = "/redfish/v1/Managers/Bluefield_BMC/Truststore/Certificates";
const HTTPS: &str = "/redfish/v1/Managers/Bluefield_BMC/NetworkProtocol/HTTPS/Certificates";
const KEY: &str = "/etc/mirage/bmc-tls/tls.key";
const FACTORY_CERT: &str = "/etc/mirage/bmc-tls/tls.crt";

#[derive(Clone, Default, Serialize, Deserialize, PartialEq)]
struct Enrollment {
    ip: Option<Ipv4Addr>,
    ca: String,
    server: String,
    client: String,
    enabled: bool,
}

struct Endpoint {
    state: Enrollment,
    path: PathBuf,
    listener: RustlsConfig,
    client: Option<CertificateDer<'static>>,
}

static ENDPOINT: OnceLock<Mutex<Endpoint>> = OnceLock::new();
tokio::task_local! { pub(crate) static PEER: Option<CertificateDer<'static>>; }

pub(crate) fn authorized_peer() -> bool {
    PEER.try_with(|peer| {
        peer.as_ref().is_some_and(|cert| {
            ENDPOINT
                .get()
                .is_some_and(|e| e.lock().unwrap().client.as_ref() == Some(cert))
        })
    })
    .unwrap_or(false)
}

fn certificate(pem: &str) -> Result<CertificateDer<'static>> {
    ensure!(
        pem.trim_start().starts_with("-----BEGIN CERTIFICATE-----")
            && pem.trim_end().ends_with("-----END CERTIFICATE-----")
            && pem.matches("-----BEGIN ").count() == 1,
        "expected one certificate"
    );
    rustls_pemfile::certs(&mut pem.as_bytes())
        .next()
        .ok_or_else(|| eyre!("missing certificate"))?
        .map_err(Into::into)
}

fn temp_pem(pem: &str) -> Result<NamedTempFile> {
    let mut file = NamedTempFile::new()?;
    file.write_all(pem.as_bytes())?;
    Ok(file)
}

fn verify_leaf(ca: &str, leaf: &str, purpose: &str, ip: Option<Ipv4Addr>) -> Result<()> {
    let ca = temp_pem(ca)?;
    let leaf = temp_pem(leaf)?;
    let mut cmd = Command::new("openssl");
    cmd.args(["verify", "-no-CApath", "-no-CAstore", "-CAfile"])
        .arg(ca.path())
        .args(["-purpose", purpose]);
    if let Some(ip) = ip {
        cmd.args(["-verify_ip", &ip.to_string()]);
    }
    ensure!(
        cmd.arg(leaf.path()).output()?.status.success(),
        "certificate did not verify for endpoint or purpose"
    );
    Ok(())
}

fn tls_config(state: &Enrollment) -> Result<(ServerConfig, Option<CertificateDer<'static>>)> {
    let server = if state.server.is_empty() {
        fs::read_to_string(FACTORY_CERT)?
    } else {
        verify_leaf(
            &state.ca,
            &state.server,
            "sslserver",
            Some(state.ip.ok_or_else(|| eyre!("missing CSR identity"))?),
        )?;
        state.server.clone()
    };
    let provider = Arc::new(rustls::crypto::aws_lc_rs::default_provider());
    let builder = ServerConfig::builder_with_provider(provider.clone())
        .with_safe_default_protocol_versions()?;
    let (builder, client) = if state.enabled {
        ensure!(!state.server.is_empty(), "install server certificate first");
        verify_leaf(&state.ca, &state.client, "sslclient", None)?;
        let mut roots = RootCertStore::empty();
        roots.add(certificate(&state.ca)?)?;
        let verifier = WebPkiClientVerifier::builder_with_provider(Arc::new(roots), provider)
            .allow_unauthenticated()
            .build()?;
        (
            builder.with_client_cert_verifier(verifier),
            Some(certificate(&state.client)?),
        )
    } else {
        (builder.with_no_client_auth(), None)
    };
    let key = rustls_pemfile::private_key(&mut BufReader::new(fs::File::open(KEY)?))?
        .ok_or_else(|| eyre!("missing BMC key"))?;
    let mut config = builder.with_single_cert(vec![certificate(&server)?], key)?;
    config.alpn_protocols = vec![b"h2".to_vec(), b"http/1.1".to_vec()];
    Ok((config, client))
}

pub(crate) fn attach(listener: &RustlsConfig) -> Result<()> {
    let Some(dir) = std::env::var_os("MIRAGE_DPU_PKI") else {
        return Ok(());
    };
    let path = Path::new(&dir).join("certificates.json");
    let state = match fs::read(&path) {
        Ok(bytes) => serde_json::from_slice(&bytes)?,
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => Enrollment::default(),
        Err(e) => return Err(e.into()),
    };
    let (config, client) = tls_config(&state)?;
    listener.reload_from_config(Arc::new(config));
    ENDPOINT
        .set(Mutex::new(Endpoint {
            state,
            path,
            listener: listener.clone(),
            client,
        }))
        .map_err(|_| eyre!("duplicate BMC listener"))?;
    Ok(())
}

fn apply(operation: impl FnOnce(&mut Enrollment) -> Result<Value>) -> Result<Value> {
    let mut endpoint = ENDPOINT
        .get()
        .ok_or_else(|| eyre!("missing endpoint"))?
        .lock()
        .unwrap();
    let mut next = endpoint.state.clone();
    let reply = operation(&mut next)?;
    if next != endpoint.state {
        let (config, client) = tls_config(&next)?;
        crate::persistence::atomic_write(&endpoint.path, &serde_json::to_vec(&next)?)?;
        endpoint.listener.reload_from_config(Arc::new(config));
        endpoint.state = next;
        endpoint.client = client;
    }
    Ok(reply)
}

fn respond(reply: Result<Value>) -> Response {
    match reply {
        Ok(body) => Json(body).into_response(),
        Err(err) => {
            tracing::warn!(reason = %err, "BMC certificate enrollment rejected");
            StatusCode::BAD_REQUEST.into_response()
        }
    }
}

async fn csr(Json(body): Json<Value>) -> Response {
    respond(apply(|state| {
        ensure!(
            body["CertificateCollection"]["@odata.id"] == HTTPS,
            "invalid CSR collection"
        );
        let ip: Ipv4Addr = body["CommonName"]
            .as_str()
            .ok_or_else(|| eyre!("missing CN"))?
            .parse()?;
        // Only sign a request for the IP bound to this BMC at initialization.
        verify_leaf(
            &fs::read_to_string(FACTORY_CERT)?,
            &fs::read_to_string(FACTORY_CERT)?,
            "any",
            Some(ip),
        )?;
        let output = Command::new("openssl")
            .args([
                "req",
                "-new",
                "-key",
                KEY,
                "-subj",
                &format!("/CN={ip}"),
                "-addext",
                &format!("subjectAltName=IP:{ip}"),
            ])
            .output()?;
        ensure!(output.status.success(), "CSR generation failed");
        state.ip = Some(ip);
        Ok(json!({"CSRString": String::from_utf8(output.stdout)?}))
    }))
}

fn install(state: &mut Enrollment, body: &Value, replace: bool) -> Result<Value> {
    ensure!(
        body["CertificateType"] == "PEM",
        "unsupported certificate type"
    );
    let pem = body["CertificateString"]
        .as_str()
        .ok_or_else(|| eyre!("missing certificate"))?;
    certificate(pem)?;
    let file = temp_pem(pem)?;
    let details = Command::new("openssl")
        .args(["x509", "-noout", "-ext", "basicConstraints", "-in"])
        .arg(file.path())
        .output()?;
    ensure!(details.status.success(), "invalid certificate");
    let ca = String::from_utf8(details.stdout)?.contains("CA:TRUE");
    let target = body["CertificateUri"]["@odata.id"].as_str();
    if replace && target == Some(&format!("{HTTPS}/1")) {
        ensure!(
            !ca && !state.ca.is_empty() && state.ip.is_some(),
            "missing CSR or CA"
        );
        state.server = pem.into();
    } else if ca {
        ensure!(
            !replace || target == Some(&format!("{TRUST}/1")),
            "invalid trust target"
        );
        if state.ca != pem {
            ensure!(replace || state.ca.is_empty(), "CA already installed");
            state.ca = pem.into();
            state.server.clear();
            state.client.clear();
            state.enabled = false;
        }
    } else {
        ensure!(!replace, "invalid certificate replacement");
        verify_leaf(&state.ca, pem, "sslclient", None)?;
        state.client = pem.into();
    }
    Ok(json!({}))
}

pub(crate) fn routes(router: Router) -> Router {
    if std::env::var_os("MIRAGE_DPU_PKI").is_none() {
        return router;
    }
    router.merge(
        Router::new()
            .route(
                TRUST,
                post(
                    |Json(v): Json<Value>| async move { respond(apply(|s| install(s, &v, false))) },
                ),
            )
            .route(
                "/redfish/v1/CertificateService/Actions/CertificateService.ReplaceCertificate",
                post(
                    |Json(v): Json<Value>| async move { respond(apply(|s| install(s, &v, true))) },
                ),
            )
            .route(
                "/redfish/v1/CertificateService/Actions/CertificateService.GenerateCSR",
                post(csr),
            )
            .layer(DefaultBodyLimit::max(32768)),
    )
}

pub(crate) fn enable() -> Response {
    respond(apply(|s| {
        s.enabled = true;
        Ok(json!({}))
    }))
}
