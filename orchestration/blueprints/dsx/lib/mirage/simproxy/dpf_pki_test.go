// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simproxy

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProvisioningBMCEnrollmentAndRestart(t *testing.T) {
	ctx := t.Context()
	var hardwarePassword atomic.Value
	hardwarePassword.Store("fixture-password")
	up := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pw, _ := r.BasicAuth()
		if user != "root" || pw != hardwarePassword.Load().(string) {
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/redfish/v1/AccountService/Accounts/1" {
			if r.Method == http.MethodPatch {
				var update struct{ Password string }
				if json.NewDecoder(r.Body).Decode(&update) != nil || update.Password == "" {
					w.WriteHeader(400)
					return
				}
				hardwarePassword.Store(update.Password)
			}
			io.WriteString(w, `{"UserName":"root","RoleId":"Administrator","Enabled":true}`)
			return
		}
		io.WriteString(w, `{"Id":"Bluefield"}`)
	}))
	defer up.Close()
	host, port, _ := net.SplitHostPort(up.Listener.Addr().String())
	n, _ := strconv.Atoi(port)
	endpoint := Endpoint{Host: host, Port: n}
	const device = "198.18.0.13"
	state := t.TempDir()
	if err := os.Chmod(state, 0700); err != nil {
		t.Fatal(err)
	}
	bootstrap, err := certificate()
	if err != nil {
		t.Fatal(err)
	}
	open := func() *provisioningBMC {
		b, err := openProvisioningBMC(state, device, "test-bf3", endpoint, Handler(endpoint, Identity{Kind: "bluefield-dpu"}), bootstrap)
		if err != nil {
			t.Fatal(err)
		}
		b.dpuMAC = "02:00:00:00:00:13"
		return b
	}
	b := open()
	send := func(method, path string, body any, password string, status int) map[string]any {
		t.Helper()
		data, _ := json.Marshal(body)
		req := httptest.NewRequestWithContext(ctx, method, path, bytes.NewReader(data))
		req.SetBasicAuth("root", password)
		rec := httptest.NewRecorder()
		b.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s returned %d: %s", method, path, rec.Code, rec.Body.String())
		}
		var doc map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &doc)
		return doc
	}
	rshim := map[string]any{"BmcRShim": map[string]bool{"BmcRShimEnabled": true}}
	send("PATCH", bmcManagerOEM, rshim, "incorrect", 401)
	send("PATCH", bmcManagerOEM, map[string]int{"other": 1}, "fixture-password", 400)
	if send("GET", bmcManagerOEM, nil, "fixture-password", 200)["BmcRShim"].(map[string]any)["BmcRShimEnabled"] != false {
		t.Fatal("BMC RShim must start disabled")
	}
	send("PATCH", bmcManagerOEM, rshim, "fixture-password", 200)
	b = open()
	if send("GET", bmcManagerOEM, nil, "fixture-password", 200)["BmcRShim"].(map[string]any)["BmcRShimEnabled"] != true {
		t.Fatal("BMC RShim setting did not survive reopen")
	}
	image := map[string]any{"Targets": []string{osTarget[1:]}, "TransferProtocol": "HTTP", "ImageURI": "registry:30085/bfb/??example.bfb,bfcfg/ns_node-a-device-02-00-00-00-00-12_abcd1234-0000-0000-0000-000000000000?/bfb-to-install"}
	send("POST", simpleUpdate, image, "fixture-password", 400)
	image["ImageURI"] = strings.Replace(image["ImageURI"].(string), "00-12_", "00-13_", 1)
	send("POST", simpleUpdate, image, "incorrect", 401)
	accepted := send("POST", simpleUpdate, image, "fixture-password", 202)
	b = open()
	again := send("POST", simpleUpdate, image, "fixture-password", 202)
	if again["Id"] != accepted["Id"] || send("GET", accepted["@odata.id"].(string), nil, "fixture-password", 200)["PercentComplete"] != float64(100) || send("GET", osTarget, nil, "fixture-password", 200)["Version"] != "example.bfb" {
		t.Fatal("simulated image task did not persist across restart and retry")
	}
	b.state.ImageTask.UEFI, b.state.ImageTask.BSP = "uefi-test", "bsp-test"
	for id, version := range map[string]string{"DPU_UEFI": "uefi-test", "DPU_BSP": "bsp-test"} {
		path := firmwareCollection + "/" + id
		member := send("GET", path, nil, "fixture-password", 200)
		if member["Id"] != id || member["Name"] != id || member["Version"] != version || member["@odata.id"] != path {
			t.Fatalf("incomplete installed firmware inventory for %s", id)
		}
	}
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test-issuer"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	sign := func(template *x509.Certificate, public any) string {
		t.Helper()
		der, err := x509.CreateCertificate(rand.Reader, template, ca, public, caKey)
		if err != nil {
			t.Fatal(err)
		}
		return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	}
	caPEM := sign(ca, &caKey.PublicKey)
	payload := func(cert string) map[string]any {
		return map[string]any{"CertificateString": cert, "CertificateType": "PEM"}
	}
	send("POST", bmcTrust, payload(caPEM), "incorrect", 401)
	send("POST", bmcTrust, payload(caPEM), "fixture-password", 200)
	csrBody := map[string]any{"CommonName": device, "CertificateCollection": map[string]string{"@odata.id": bmcHTTPS}}
	csr := send("POST", bmcCSR, csrBody, "fixture-password", 200)["CSRString"].(string)
	b = open()
	if send("POST", bmcCSR, csrBody, "fixture-password", 200)["CSRString"] != csr {
		t.Fatal("new CSR issued on retry")
	}
	block, _ := pem.Decode([]byte(csr))
	cr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil || cr.CheckSignature() != nil {
		t.Fatal("invalid signed CSR")
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: cr.Subject, NotBefore: ca.NotBefore, NotAfter: ca.NotAfter, IPAddresses: cr.IPAddresses, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	serverPEM := sign(leaf, cr.PublicKey)
	serverBody := payload(serverPEM)
	serverBody["CertificateUri"] = map[string]string{"@odata.id": bmcHTTPS + "/1"}
	send("POST", bmcReplace, serverBody, "fixture-password", 200)
	clientKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf.SerialNumber = big.NewInt(3)
	leaf.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	clientPEM := sign(leaf, &clientKey.PublicKey)
	send("POST", bmcTrust, payload(clientPEM), "fixture-password", 200)
	send("PATCH", bmcAccountService, map[string]any{"Oem": map[string]any{"OpenBMC": map[string]any{"AuthMethods": map[string]bool{"TLS": true}}}}, "fixture-password", 200)
	b = open()
	external := httptest.NewUnstartedServer(b)
	external.Listener = tls.NewListener(external.Listener, b.tlsConfig())
	external.Start()
	defer external.Close()
	keyDER, _ := x509.MarshalPKCS8PrivateKey(clientKey)
	clientCert, err := tls.X509KeyPair([]byte(clientPEM), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM([]byte(caPEM))
	c := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{ServerName: device, RootCAs: roots, Certificates: []tls.Certificate{clientCert}, MinVersion: tls.VersionTLS12}}}
	res, err := c.Get("https://" + external.Listener.Addr().String() + "/redfish/v1/Systems/Bluefield")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || !strings.Contains(string(raw), "Bluefield") {
		t.Fatalf("post-restart authenticated Redfish read: %d", res.StatusCode)
	}
	c.Transport.(*http.Transport).CloseIdleConnections()
	send("PATCH", bmcAccountService+"/Accounts/root", map[string]string{"Password": "rotated-fixture"}, "fixture-password", 200)
	b = open()
	if hardwarePassword.Load() != "rotated-fixture" || b.state.BasicPassword != "rotated-fixture" {
		t.Fatal("device account rotation did not reach both the simulator and the certificate session")
	}
	// A second leaf from the same CA has no device grant.
	leaf.SerialNumber = big.NewInt(4)
	other, err := parseCert(sign(leaf, &clientKey.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := b.authorizedPeer(&tls.ConnectionState{PeerCertificates: []*x509.Certificate{other}}); ok {
		t.Fatal("an unregistered client certificate was accepted")
	}
	if err := b.resetEnrollment(); err != nil {
		t.Fatal(err)
	}
	b = open()
	registered, err := parseCert(clientPEM)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := b.authorizedPeer(&tls.ConnectionState{PeerCertificates: []*x509.Certificate{registered}}); ok {
		t.Fatal("factory reset preserved the previous certificate grant")
	}
}
