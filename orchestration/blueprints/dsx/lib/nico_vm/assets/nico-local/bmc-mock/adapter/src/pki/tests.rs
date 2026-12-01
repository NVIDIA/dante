// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: MIT

use super::*;
use rcgen::{
    BasicConstraints, CertificateSigningRequestParams, CertifiedIssuer, ExtendedKeyUsagePurpose,
    IsCa, KeyUsagePurpose,
};
use tokio::io::{AsyncReadExt, AsyncWriteExt};

fn make_ca() -> CertifiedIssuer<'static, KeyPair> {
    let mut params = CertificateParams::new(Vec::<String>::new()).unwrap();
    params.is_ca = IsCa::Ca(BasicConstraints::Unconstrained);
    params.key_usages = vec![KeyUsagePurpose::KeyCertSign, KeyUsagePurpose::CrlSign];
    CertifiedIssuer::self_signed(params, KeyPair::generate().unwrap()).unwrap()
}

fn leaf(ca: &CertifiedIssuer<'_, KeyPair>, expired: bool) -> (String, String) {
    let key = KeyPair::generate().unwrap();
    let mut params = CertificateParams::new(vec!["localhost".to_owned()]).unwrap();
    params.extended_key_usages = vec![ExtendedKeyUsagePurpose::ClientAuth];
    if expired {
        params.not_before = rcgen::date_time_ymd(2000, 1, 1);
        params.not_after = rcgen::date_time_ymd(2001, 1, 1);
    }
    (
        params.signed_by(&key, ca).unwrap().pem(),
        key.serialize_pem(),
    )
}

fn body(pem: &str) -> Value {
    json!({"CertificateType":"PEM", "CertificateString":pem})
}
fn csr_body() -> Value {
    json!({"CommonName":"127.0.0.1", "AlternativeNames":["IP: 127.0.0.1", "DNS: localhost"],
        "CertificateCollection":{"@odata.id":SERVER_COLLECTION}})
}

fn prepare(path: &Path) -> Arc<Pki> {
    let cert = rcgen::generate_simple_self_signed(vec!["localhost".to_owned()]).unwrap();
    fs::write(path.join("tls.crt"), cert.cert.pem()).unwrap();
    fs::write(path.join("tls.key"), cert.signing_key.serialize_pem()).unwrap();
    Pki::load(&path.join("accounts.json"), path).unwrap()
}

fn signed_csr(pki: &Pki, ca: &CertifiedIssuer<'_, KeyPair>) -> String {
    let result = pki.generate_csr(&csr_body()).unwrap();
    let mut csr =
        CertificateSigningRequestParams::from_pem(result["CSRString"].as_str().unwrap()).unwrap();
    csr.params.extended_key_usages = vec![ExtendedKeyUsagePurpose::ServerAuth];
    csr.signed_by(ca).unwrap().pem()
}

fn replace_body(pem: &str) -> Value {
    let mut value = body(pem);
    value["CertificateUri"] = json!({"@odata.id":format!("{SERVER_COLLECTION}/1")});
    value
}

#[test]
fn enrollment_survives_restart_and_rejects_bad_replacements() {
    let dir = tempfile::tempdir().unwrap();
    let pki = prepare(dir.path());
    let ca = make_ca();
    pki.install(&body(&ca.pem())).unwrap();
    let csr = pki.generate_csr(&csr_body()).unwrap();
    let cert = signed_csr(&pki, &ca);
    drop(pki);
    let pki = Pki::load(&dir.path().join("accounts.json"), dir.path()).unwrap();
    assert_eq!(csr, pki.generate_csr(&csr_body()).unwrap());
    pki.replace(&replace_body(&cert)).unwrap();
    let (client, _) = leaf(&ca, false);
    pki.install(&body(&client)).unwrap();
    pki.enable(true).unwrap();
    let original = fs::read(&pki.path).unwrap();
    let unrelated = rcgen::generate_simple_self_signed(vec!["127.0.0.1".to_owned()]).unwrap();
    assert!(pki.replace(&replace_body(&unrelated.cert.pem())).is_err());
    // Even a valid CA-signed server certificate must match the pending CSR key.
    let key = KeyPair::generate().unwrap();
    let params = CertificateParams::new(vec!["127.0.0.1".to_owned()]).unwrap();
    let wrong_key = params.signed_by(&key, &ca).unwrap().pem();
    assert!(pki.replace(&replace_body(&wrong_key)).is_err());
    assert_eq!(original, fs::read(&pki.path).unwrap());
    let (expired, _) = leaf(&ca, true);
    assert!(pki.install(&body(&expired)).is_err());
    assert_eq!(original, fs::read(&pki.path).unwrap());
    // Replaying every certificate install is harmless and preserves active keys.
    pki.install(&body(&ca.pem())).unwrap();
    pki.replace(&replace_body(&cert)).unwrap();
    pki.install(&body(&client)).unwrap();
    pki.enable(true).unwrap();
    drop(pki);
    let reloaded = Pki::load(&dir.path().join("accounts.json"), dir.path()).unwrap();
    assert!(reloaded.state.lock().unwrap().tls_enabled);
    use std::os::unix::fs::PermissionsExt;
    assert_eq!(
        fs::metadata(&reloaded.path).unwrap().permissions().mode() & 0o777,
        0o600
    );
}

#[test]
fn ca_rotation_revokes_old_client_and_requires_new_signed_server_before_enable() {
    let dir = tempfile::tempdir().unwrap();
    let pki = prepare(dir.path());
    let ca = make_ca();
    pki.install(&body(&ca.pem())).unwrap();
    let cert = signed_csr(&pki, &ca);
    pki.replace(&replace_body(&cert)).unwrap();
    pki.install(&body(&leaf(&ca, false).0)).unwrap();
    pki.enable(true).unwrap();
    let next_ca = make_ca();
    let mut replacement = body(&next_ca.pem());
    replacement["CertificateUri"] = json!({"@odata.id":format!("{INSTALL}/1")});
    assert!(pki.replace(&replacement).is_err());
    pki.enable(false).unwrap();
    pki.replace(&replacement).unwrap();
    assert!(pki.state.lock().unwrap().client.is_none());
    pki.install(&body(&leaf(&next_ca, false).0)).unwrap();
    assert!(pki.enable(true).is_err()); // the old server was signed by the old CA
    let cert = signed_csr(&pki, &next_ca);
    pki.replace(&replace_body(&cert)).unwrap();
    pki.enable(true).unwrap();
    drop(pki);
    let pki = Pki::load(&dir.path().join("accounts.json"), dir.path()).unwrap();
    assert!(pki.state.lock().unwrap().tls_enabled);
}

async fn request(
    port: u16,
    root: &str,
    identity: Option<(&str, &str)>,
    name: &str,
    method: &str,
    path: &str,
    auth: &str,
    value: &Value,
) -> Result<String> {
    let mut store = RootCertStore::empty();
    for cert in certificates(root)? {
        store.add(cert)?;
    }
    let builder = rustls::ClientConfig::builder_with_provider(Arc::new(
        rustls::crypto::aws_lc_rs::default_provider(),
    ))
    .with_safe_default_protocol_versions()?
    .with_root_certificates(store);
    let config = if let Some((cert, key)) = identity {
        builder.with_client_auth_cert(
            certificates(cert)?,
            rustls_pemfile::private_key(&mut key.as_bytes())?.unwrap(),
        )?
    } else {
        builder.with_no_client_auth()
    };
    let stream = tokio::net::TcpStream::connect((std::net::Ipv4Addr::LOCALHOST, port)).await?;
    let mut stream = tokio_rustls::TlsConnector::from(Arc::new(config))
        .connect(ServerName::try_from(name.to_owned())?, stream)
        .await?;
    let body = value.to_string();
    stream.write_all(format!("{method} {path} HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\nContent-Type: application/json\r\nContent-Length: {}\r\n{auth}\r\n{body}",body.len()).as_bytes()).await?;
    let mut bytes = Vec::new();
    stream.read_to_end(&mut bytes).await?;
    Ok(String::from_utf8(bytes)?)
}

#[tokio::test]
async fn real_tls_requires_verified_installed_client_and_preserves_password_auth() {
    let dir = tempfile::tempdir().unwrap();
    let pki = prepare(dir.path());
    let ca = make_ca();
    let bootstrap = pki.bootstrap_cert.clone();
    let (client, client_key) = leaf(&ca, false);
    fs::write(dir.path().join("power"), "running\n").unwrap();
    fs::write(
        dir.path().join("selection"),
        r#"{"pending":{"boot_device":"disk"}}"#,
    )
    .unwrap();
    let state_path = dir.path().join("accounts.json");
    let args = crate::tests::args(
        &[
            "--hardware-profile",
            "dell_poweredge_r750",
            "--redfish-auth",
            "--state-file",
            state_path.to_str().unwrap(),
            "--cert-path",
            dir.path().to_str().unwrap(),
        ],
        dir.path(),
    );
    let stop = tokio_util::sync::CancellationToken::new();
    let mut tasks = tokio::task::JoinSet::new();
    let bmc = crate::start(&args, &mut tasks, stop.clone()).await.unwrap();
    bmc.state
        .account_service_state
        .change_factory_default_password("test-only-rotated");
    let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
    listener.set_nonblocking(true).unwrap();
    let port = listener.local_addr().unwrap().port();
    let live = bmc.pki.as_ref().unwrap();
    let mut server = bmc_mock::CombinedServer::run_router_with_tls_config(
        "test-bmc",
        bmc.router,
        Some(bmc_mock::ListenerOrAddress::Listener(listener)),
        live.tls.clone(),
    );
    // Execute the actual DPF certificate exchange over authenticated HTTPS.
    let basic = "Authorization: Basic cm9vdDp0ZXN0LW9ubHktcm90YXRlZA==\r\n";
    let result = request(
        port,
        &bootstrap,
        None,
        "localhost",
        "POST",
        INSTALL,
        basic,
        &body(&ca.pem()),
    )
    .await
    .unwrap();
    assert!(result.starts_with("HTTP/1.1 200"), "{result}");
    let result = request(
        port,
        &bootstrap,
        None,
        "localhost",
        "POST",
        CSR,
        basic,
        &csr_body(),
    )
    .await
    .unwrap();
    assert!(result.starts_with("HTTP/1.1 200"), "{result}");
    let value: Value = serde_json::from_str(result.split_once("\r\n\r\n").unwrap().1).unwrap();
    let mut csr =
        CertificateSigningRequestParams::from_pem(value["CSRString"].as_str().unwrap()).unwrap();
    csr.params.extended_key_usages = vec![ExtendedKeyUsagePurpose::ServerAuth];
    let cert = csr.signed_by(&ca).unwrap().pem();
    let result = request(
        port,
        &bootstrap,
        None,
        "localhost",
        "POST",
        REPLACE,
        basic,
        &replace_body(&cert),
    )
    .await
    .unwrap();
    assert!(result.starts_with("HTTP/1.1 200"), "{result}");
    let result = request(
        port,
        &ca.pem(),
        None,
        "127.0.0.1",
        "POST",
        INSTALL,
        basic,
        &body(&client),
    )
    .await
    .unwrap();
    assert!(result.starts_with("HTTP/1.1 200"), "{result}");
    let enable = json!({"Oem":{"OpenBMC":{"AuthMethods":{"TLS":true}}}});
    let result = request(
        port,
        &ca.pem(),
        None,
        "127.0.0.1",
        "PATCH",
        ACCOUNT,
        basic,
        &enable,
    )
    .await
    .unwrap();
    assert!(result.starts_with("HTTP/1.1 200"), "{result}");
    let get = Value::Null;
    let result = request(
        port,
        &ca.pem(),
        Some((&client, &client_key)),
        "127.0.0.1",
        "GET",
        "/redfish/v1/Systems",
        "",
        &get,
    )
    .await
    .unwrap();
    assert!(result.starts_with("HTTP/1.1 200"), "{result}");
    let result = request(
        port,
        &ca.pem(),
        None,
        "127.0.0.1",
        "GET",
        "/redfish/v1/Systems",
        "X-Client-Certificate: forged\r\n",
        &get,
    )
    .await
    .unwrap();
    assert!(result.starts_with("HTTP/1.1 401"), "{result}");
    // Basic remains supported after TLS authentication is enabled.

    let result = request(
        port,
        &ca.pem(),
        None,
        "127.0.0.1",
        "GET",
        "/redfish/v1/Systems",
        basic,
        &get,
    )
    .await
    .unwrap();
    assert!(result.starts_with("HTTP/1.1 200"), "{result}");
    let (other, other_key) = leaf(&ca, false);
    let result = request(
        port,
        &ca.pem(),
        Some((&other, &other_key)),
        "127.0.0.1",
        "GET",
        "/redfish/v1/Systems",
        "",
        &get,
    )
    .await
    .unwrap();
    assert!(result.starts_with("HTTP/1.1 401"), "{result}");
    let wrong_ca = make_ca();
    let (wrong, wrong_key) = leaf(&wrong_ca, false);
    let result = request(
        port,
        &ca.pem(),
        Some((&wrong, &wrong_key)),
        "127.0.0.1",
        "GET",
        "/redfish/v1/Systems",
        "",
        &get,
    )
    .await;
    assert!(result.is_err());
    let (expired, expired_key) = leaf(&ca, true);
    assert!(
        request(
            port,
            &ca.pem(),
            Some((&expired, &expired_key)),
            "127.0.0.1",
            "GET",
            "/redfish/v1/Systems",
            "",
            &get
        )
        .await
        .is_err()
    );
    assert!(
        request(
            port,
            &ca.pem(),
            Some((&client, &client_key)),
            "wrong-host.invalid",
            "GET",
            "/redfish/v1/Systems",
            "",
            &get
        )
        .await
        .is_err()
    );
    // Installing a new client leaf revokes the old leaf immediately.
    let result = request(
        port,
        &ca.pem(),
        None,
        "127.0.0.1",
        "POST",
        INSTALL,
        basic,
        &body(&other),
    )
    .await
    .unwrap();
    assert!(result.starts_with("HTTP/1.1 200"), "{result}");
    let result = request(
        port,
        &ca.pem(),
        Some((&client, &client_key)),
        "127.0.0.1",
        "GET",
        "/redfish/v1/Systems",
        "",
        &get,
    )
    .await
    .unwrap();
    assert!(result.starts_with("HTTP/1.1 401"));
    let result = request(
        port,
        &ca.pem(),
        Some((&other, &other_key)),
        "127.0.0.1",
        "GET",
        "/redfish/v1/Systems",
        "",
        &get,
    )
    .await
    .unwrap();
    assert!(result.starts_with("HTTP/1.1 200"));
    // Certificate endpoints and the AccountService switch are authenticated too.
    let result = request(
        port,
        &ca.pem(),
        None,
        "127.0.0.1",
        "POST",
        CSR,
        "",
        &csr_body(),
    )
    .await
    .unwrap();
    assert!(result.starts_with("HTTP/1.1 401"));
    let disable = json!({"Oem":{"OpenBMC":{"AuthMethods":{"TLS":false}}}});
    let result = request(
        port,
        &ca.pem(),
        None,
        "127.0.0.1",
        "PATCH",
        ACCOUNT,
        basic,
        &disable,
    )
    .await
    .unwrap();
    assert!(result.starts_with("HTTP/1.1 200"), "{result}");
    let result = request(
        port,
        &ca.pem(),
        Some((&other, &other_key)),
        "127.0.0.1",
        "GET",
        "/redfish/v1/Systems",
        "",
        &get,
    )
    .await
    .unwrap();
    assert!(result.starts_with("HTTP/1.1 401"));
    server.stop().await.unwrap();
    stop.cancel();
    tasks.shutdown().await;
}
