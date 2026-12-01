// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: MIT

//! Durable Redfish certificate enrollment for the modeled BlueField BMC.
//! Management requests remain inside upstream's authenticated router. TLS peer
//! identities come only from the TLS transport, never a caller-supplied header.

use std::fs;
use std::io::Write;
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex};

use axum::Router;
use axum::body::{Body, to_bytes};
use axum::extract::{Json, Request};
use axum::http::{Method, StatusCode};
use axum::middleware::Next;
use axum::response::{IntoResponse, Response};
use axum::routing::post;
use axum_server::tls_rustls::RustlsConfig;
use bmc_mock::{ClientCertificateAuthorizer, VerifiedClientCertificate};
use eyre::{Result, bail, eyre};
use rcgen::{CertificateParams, DistinguishedName, DnType, KeyPair};
use rustls::client::{WebPkiServerVerifier, danger::ServerCertVerifier};
use rustls::pki_types::{CertificateDer, ServerName, UnixTime};
use rustls::server::{WebPkiClientVerifier, danger::ClientCertVerifier};
use rustls::{RootCertStore, ServerConfig};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use x509_parser::prelude::FromDer;

const INSTALL: &str = "/redfish/v1/Managers/Bluefield_BMC/Truststore/Certificates";
const CSR: &str = "/redfish/v1/CertificateService/Actions/CertificateService.GenerateCSR";
const REPLACE: &str =
    "/redfish/v1/CertificateService/Actions/CertificateService.ReplaceCertificate";
const SERVER_COLLECTION: &str =
    "/redfish/v1/Managers/Bluefield_BMC/NetworkProtocol/HTTPS/Certificates";
const ACCOUNT: &str = "/redfish/v1/AccountService";

// BlueField's existing-CA response is the signal DPF uses to switch from
// InstallCertificate to ReplaceCertificate. Retried identical installs are 200.
#[derive(Debug)]
struct ExistingCa;
impl std::fmt::Display for ExistingCa {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str("CA already exists; use ReplaceCertificate")
    }
}
impl std::error::Error for ExistingCa {}

// Keys intentionally have no Debug implementation. One atomic, owner-only file
// keeps the CSR key and active certificate consistent across process failures.
#[derive(Clone, Default, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
struct State {
    ca: Option<String>,
    client: Option<String>,
    server: Option<String>,
    server_key: Option<String>,
    pending_key: Option<String>,
    csr: Option<String>,
    csr_request: Option<Value>,
    server_name: Option<String>,
    tls_enabled: bool,
}

pub(crate) struct Pki {
    path: PathBuf,
    bootstrap_cert: String,
    bootstrap_key: String,
    state: Mutex<State>,
    pub(crate) tls: RustlsConfig,
}

impl std::fmt::Debug for Pki {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("Pki")
            .field("path", &self.path)
            .finish_non_exhaustive()
    }
}

fn certificates(pem: &str) -> Result<Vec<CertificateDer<'static>>> {
    let certs = rustls_pemfile::certs(&mut pem.as_bytes()).collect::<std::io::Result<Vec<_>>>()?;
    if certs.is_empty() {
        bail!("certificate PEM is empty");
    }
    Ok(certs)
}

fn roots(state: &State) -> Result<Arc<RootCertStore>> {
    let mut store = RootCertStore::empty();
    for cert in certificates(
        state
            .ca
            .as_deref()
            .ok_or_else(|| eyre!("CA is not installed"))?,
    )? {
        store.add(cert)?;
    }
    Ok(Arc::new(store))
}

fn client_verifier(state: &State) -> Result<Arc<dyn ClientCertVerifier>> {
    Ok(WebPkiClientVerifier::builder_with_provider(
        roots(state)?,
        Arc::new(rustls::crypto::aws_lc_rs::default_provider()),
    )
    .allow_unauthenticated()
    .build()?)
}

fn validate_client(state: &State, pem: &str) -> Result<()> {
    let certs = certificates(pem)?;
    client_verifier(state)?.verify_client_cert(&certs[0], &certs[1..], UnixTime::now())?;
    Ok(())
}

impl Pki {
    pub(crate) fn load(state_path: &Path, bootstrap_path: &Path) -> Result<Arc<Self>> {
        let path = state_path.with_extension("pki.json");
        let state: State = match fs::read(&path) {
            Ok(data) => serde_json::from_slice(&data)?,
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => State::default(),
            Err(e) => return Err(e.into()),
        };
        let bootstrap_cert = fs::read_to_string(bootstrap_path.join("tls.crt"))?;
        let bootstrap_key = fs::read_to_string(bootstrap_path.join("tls.key"))?;
        let tls = RustlsConfig::from_config(Arc::new(Self::config(
            &state,
            &bootstrap_cert,
            &bootstrap_key,
        )?));
        Ok(Arc::new(Self {
            path,
            bootstrap_cert,
            bootstrap_key,
            state: Mutex::new(state),
            tls,
        }))
    }

    fn config(state: &State, bootstrap_cert: &str, bootstrap_key: &str) -> Result<ServerConfig> {
        let certs = certificates(state.server.as_deref().unwrap_or(bootstrap_cert))?;
        let key_pem = state.server_key.as_deref().unwrap_or(bootstrap_key);
        let key = rustls_pemfile::private_key(&mut key_pem.as_bytes())?
            .ok_or_else(|| eyre!("private key is missing"))?;
        let builder = ServerConfig::builder_with_provider(Arc::new(
            rustls::crypto::aws_lc_rs::default_provider(),
        ))
        .with_safe_default_protocol_versions()?;
        let builder = if state.ca.is_some() {
            builder.with_client_cert_verifier(client_verifier(state)?)
        } else {
            builder.with_no_client_auth()
        };
        let mut config = builder.with_single_cert(certs, key)?;
        config.alpn_protocols = vec![b"h2".to_vec(), b"http/1.1".to_vec()];
        // Fresh configs invalidate resumptions; policy is also checked on each
        // request so existing keepalive connections cannot retain revoked access.
        config.session_storage = Arc::new(rustls::server::NoServerSessionStorage {});
        Ok(config)
    }

    fn update(&self, change: impl FnOnce(&mut State) -> Result<Value>) -> Result<Value> {
        let mut current = self.state.lock().expect("PKI mutex poisoned");
        let mut next = current.clone();
        let response = change(&mut next)?;
        let config = Self::config(&next, &self.bootstrap_cert, &self.bootstrap_key)?;
        if let Some(client) = &next.client {
            validate_client(&next, client)?;
        }
        if next.tls_enabled && (next.server.is_none() || next.client.is_none()) {
            bail!(
                "server and client certificates must be installed before enabling TLS authentication"
            );
        }
        // NamedTempFile uses owner-only permissions and atomic replacement;
        // crashes cannot leave a predictable temporary path blocking recovery.
        let parent = self
            .path
            .parent()
            .ok_or_else(|| eyre!("PKI state directory is missing"))?;
        fs::create_dir_all(parent)?;
        let mut file = tempfile::NamedTempFile::new_in(parent)?;
        file.write_all(&serde_json::to_vec(&next)?)?;
        file.as_file().sync_all()?;
        file.persist(&self.path)?;
        fs::File::open(parent)?.sync_all()?;
        self.tls.reload_from_config(Arc::new(config));
        *current = next;
        Ok(response)
    }

    fn install(&self, body: &Value) -> Result<Value> {
        let pem = pem_body(body)?.to_owned();
        let certs = certificates(&pem)?;
        if certs.len() != 1 {
            bail!("install one certificate at a time");
        }
        let (_, cert) = x509_parser::certificate::X509Certificate::from_der(certs[0].as_ref())
            .map_err(|_| eyre!("invalid X509 certificate"))?;
        if !cert.validity().is_valid() {
            bail!("certificate is outside its validity period");
        }
        let is_ca = cert.is_ca();
        self.update(|state| {
            if is_ca {
                if state.ca.as_ref().is_some_and(|existing| existing != &pem) {
                    return Err(ExistingCa.into());
                }
                state.ca = Some(pem);
            } else {
                validate_client(state, &pem)?;
                state.client = Some(pem);
            }
            Ok(json!({}))
        })
    }

    fn generate_csr(&self, body: &Value) -> Result<Value> {
        if body
            .pointer("/CertificateCollection/@odata.id")
            .and_then(Value::as_str)
            != Some(SERVER_COLLECTION)
        {
            bail!("unsupported certificate collection");
        }
        let cn = body["CommonName"]
            .as_str()
            .filter(|s| !s.is_empty())
            .ok_or_else(|| eyre!("CommonName is required"))?;
        let mut sans = vec![cn.to_owned()];
        if let Some(names) = body["AlternativeNames"].as_array() {
            for name in names {
                let name = name
                    .as_str()
                    .ok_or_else(|| eyre!("invalid alternative name"))?;
                let (kind, value) = name
                    .split_once(':')
                    .ok_or_else(|| eyre!("invalid alternative name"))?;
                let value = value.trim();
                match kind.trim() {
                    "IP" => {
                        value.parse::<std::net::IpAddr>()?;
                    }
                    "DNS" if !value.is_empty() => {}
                    _ => bail!("unsupported alternative name"),
                }
                sans.push(value.to_owned());
            }
        }
        self.update(|state| {
            if state.csr_request.as_ref() == Some(body)
                && let Some(csr) = &state.csr
            {
                return Ok(json!({"CSRString": csr}));
            }
            let key = KeyPair::generate()?;
            let mut params = CertificateParams::new(sans)?;
            params.distinguished_name = DistinguishedName::new();
            params.distinguished_name.push(DnType::CommonName, cn);
            for (field, kind) in [
                ("Country", DnType::CountryName),
                ("State", DnType::StateOrProvinceName),
                ("City", DnType::LocalityName),
                ("Organization", DnType::OrganizationName),
                ("OrganizationalUnit", DnType::OrganizationalUnitName),
            ] {
                if let Some(value) = body[field].as_str() {
                    params.distinguished_name.push(kind, value);
                }
            }
            let csr = params.serialize_request(&key)?.pem()?;
            state.pending_key = Some(key.serialize_pem());
            state.csr = Some(csr.clone());
            state.csr_request = Some(body.clone());
            state.server_name = Some(cn.to_owned());
            Ok(json!({"CSRString": csr}))
        })
    }

    fn replace(&self, body: &Value) -> Result<Value> {
        let pem = pem_body(body)?.to_owned();
        let uri = body
            .pointer("/CertificateUri/@odata.id")
            .and_then(Value::as_str)
            .ok_or_else(|| eyre!("CertificateUri is required"))?;
        self.update(|state| {
            if uri == format!("{INSTALL}/1") {
                let certs = certificates(&pem)?;
                if certs.len() != 1 {
                    bail!("one CA certificate is required");
                }
                let (_, cert) =
                    x509_parser::certificate::X509Certificate::from_der(certs[0].as_ref())
                        .map_err(|_| eyre!("invalid CA"))?;
                if !cert.is_ca() || !cert.validity().is_valid() {
                    bail!("valid CA certificate is required");
                }
                // Reject a rotation that would silently break existing clients.
                // A matching CA replacement remains idempotent.
                if state.tls_enabled && state.ca.as_ref() != Some(&pem) {
                    bail!("disable TLS authentication before replacing its CA");
                }
                if state.ca.as_ref() != Some(&pem) {
                    // Explicitly disabled authentication plus a new trust root
                    // revokes the old client. Enrollment must install its new
                    // server/client certificates before TLS can be re-enabled.
                    state.client = None;
                }
                state.ca = Some(pem);
            } else if uri == format!("{SERVER_COLLECTION}/1") {
                let certs = certificates(&pem)?;
                let name = state
                    .server_name
                    .clone()
                    .ok_or_else(|| eyre!("generate a CSR first"))?;
                let name = ServerName::try_from(name)?;
                WebPkiServerVerifier::builder_with_provider(
                    roots(state)?,
                    Arc::new(rustls::crypto::aws_lc_rs::default_provider()),
                )
                .build()?
                .verify_server_cert(
                    &certs[0],
                    &certs[1..],
                    &name,
                    &[],
                    UnixTime::now(),
                )?;
                state.server_key = Some(
                    state
                        .pending_key
                        .clone()
                        .ok_or_else(|| eyre!("CSR key is missing"))?,
                );
                state.server = Some(pem);
                // config() also checks that the certificate matches the CSR key.
            } else {
                bail!("unsupported certificate URI");
            }
            Ok(json!({}))
        })
    }

    fn enable(&self, enabled: bool) -> Result<Value> {
        self.update(|state| {
            if enabled {
                let certs = certificates(
                    state
                        .server
                        .as_deref()
                        .ok_or_else(|| eyre!("server certificate is missing"))?,
                )?;
                let name = ServerName::try_from(
                    state
                        .server_name
                        .clone()
                        .ok_or_else(|| eyre!("server name is missing"))?,
                )?;
                WebPkiServerVerifier::builder_with_provider(
                    roots(state)?,
                    Arc::new(rustls::crypto::aws_lc_rs::default_provider()),
                )
                .build()?
                .verify_server_cert(
                    &certs[0],
                    &certs[1..],
                    &name,
                    &[],
                    UnixTime::now(),
                )?;
            }
            state.tls_enabled = enabled;
            Ok(json!({"Oem":{"OpenBMC":{"AuthMethods":{"TLS":enabled}}}}))
        })
    }
}

impl ClientCertificateAuthorizer for Pki {
    fn authorize(&self, peer: &VerifiedClientCertificate) -> bool {
        let state = self.state.lock().expect("PKI mutex poisoned");
        if !state.tls_enabled {
            return false;
        }
        let Some(client) = &state.client else {
            return false;
        };
        let Ok(certs) = certificates(client) else {
            return false;
        };
        certs[0].as_ref() == peer.leaf_der() && validate_client(&state, client).is_ok()
    }
}

fn pem_body(body: &Value) -> Result<&str> {
    if body["CertificateType"] != "PEM" {
        bail!("CertificateType must be PEM");
    }
    body["CertificateString"]
        .as_str()
        .ok_or_else(|| eyre!("CertificateString is required"))
}

fn response(result: Result<Value>) -> Response {
    match result {
        Ok(value) => (StatusCode::OK, Json(value)).into_response(),
        Err(error) => {
            // Validation errors never contain the certificate or private key.
            tracing::warn!(%error, "Redfish certificate operation rejected");
            let status = if error.downcast_ref::<ExistingCa>().is_some() {
                StatusCode::INTERNAL_SERVER_ERROR
            } else {
                StatusCode::BAD_REQUEST
            };
            (status, Json(json!({"error":{"code":"Base.1.0.GeneralError", "message":"Certificate operation rejected"}}))).into_response()
        }
    }
}

pub(crate) fn extend<S: Clone + Send + Sync + 'static>(
    router: Router<S>,
    pki: Arc<Pki>,
) -> Router<S> {
    let install = pki.clone();
    let csr = pki.clone();
    let replace = pki.clone();
    router
        .route(
            INSTALL,
            post(move |Json(body): Json<Value>| async move { response(install.install(&body)) }),
        )
        .route(
            CSR,
            post(move |Json(body): Json<Value>| async move { response(csr.generate_csr(&body)) }),
        )
        .route(
            REPLACE,
            post(move |Json(body): Json<Value>| async move { response(replace.replace(&body)) }),
        )
        .layer(axum::middleware::from_fn(
            move |request: Request, next: Next| account_layer(request, next, pki.clone()),
        ))
}

async fn account_layer(request: Request, next: Next, pki: Arc<Pki>) -> Response {
    if request.uri().path().trim_end_matches('/') != ACCOUNT {
        return next.run(request).await;
    }
    if request.method() == Method::PATCH {
        let (mut parts, body) = request.into_parts();
        let Ok(bytes) = to_bytes(body, 64 * 1024).await else {
            return StatusCode::BAD_REQUEST.into_response();
        };
        let Ok(value) = serde_json::from_slice::<Value>(&bytes) else {
            return StatusCode::BAD_REQUEST.into_response();
        };
        if let Some(enabled) = value.pointer("/Oem/OpenBMC/AuthMethods/TLS") {
            return match enabled.as_bool() {
                Some(enabled) => response(pki.enable(enabled)),
                None => StatusCode::BAD_REQUEST.into_response(),
            };
        }
        parts.headers.remove(axum::http::header::CONTENT_LENGTH);
        return next
            .run(Request::from_parts(parts, Body::from(bytes)))
            .await;
    }
    let mut result = next.run(request).await;
    if result.status() == StatusCode::OK {
        let (mut parts, body) = result.into_parts();
        if let Ok(bytes) = to_bytes(body, 64 * 1024).await {
            if let Ok(mut value) = serde_json::from_slice::<Value>(&bytes) {
                value["Oem"]["OpenBMC"]["AuthMethods"]["TLS"] =
                    json!(pki.state.lock().expect("PKI mutex poisoned").tls_enabled);
                parts.headers.remove(axum::http::header::CONTENT_LENGTH);
                result = Response::from_parts(parts, Body::from(value.to_string()));
            } else {
                result = Response::from_parts(parts, Body::from(bytes));
            }
        } else {
            return StatusCode::INTERNAL_SERVER_ERROR.into_response();
        }
    }
    result
}

#[cfg(test)]
mod tests;
