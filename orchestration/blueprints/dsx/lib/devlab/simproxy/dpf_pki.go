// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simproxy

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	bmcTrust          = "/redfish/v1/Managers/Bluefield_BMC/Truststore/Certificates"
	bmcHTTPS          = "/redfish/v1/Managers/Bluefield_BMC/NetworkProtocol/HTTPS/Certificates"
	bmcCSR            = "/redfish/v1/CertificateService/Actions/CertificateService.GenerateCSR"
	bmcReplace        = "/redfish/v1/CertificateService/Actions/CertificateService.ReplaceCertificate"
	bmcAccountService = "/redfish/v1/AccountService"
	bmcManagerOEM     = "/redfish/v1/Managers/Bluefield_BMC/Oem/Nvidia"
)

// The BMC owns its server key. DPF owns the CA, client identity and certificate request.
type bmcEnrollment struct {
	Serial                                   string
	CA, Client, Key, PendingKey, CSR, Server string
	BasicPassword                            string
	RShimEnabled                             bool              `json:",omitempty"`
	ImageTask                                *modeledImageTask `json:",omitempty"`
	Enabled                                  bool
}

type provisioningBMC struct {
	mu                   sync.Mutex
	state                bmcEnrollment
	path, ip, accountURL string
	dpuMAC               string
	bootstrap            tls.Certificate
	server               *tls.Certificate
	hardware             http.Handler
	client               *http.Client
}

type bmcMutationKey struct{}

func (b *provisioningBMC) resetEnrollment() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.commit(bmcEnrollment{Serial: b.state.Serial}); err != nil {
		return err
	}
	b.server = nil
	return nil
}

func openProvisioningBMC(dir, ip, serial string, upstream Endpoint, hw http.Handler, bootstrap tls.Certificate) (*provisioningBMC, error) {
	if !filepath.IsAbs(dir) || net.ParseIP(ip).To4() == nil {
		return nil, errors.New("invalid provisioning state directory or device IP")
	}
	b := &provisioningBMC{path: filepath.Join(dir, ip+".json"), ip: ip, hardware: hw, bootstrap: bootstrap,
		accountURL: "https://" + net.JoinHostPort(upstream.Host, strconv.Itoa(upstream.Port)) + "/redfish/v1/AccountService/Accounts/1",
		client:     &http.Client{Transport: deviceTransport(), Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		state:      bmcEnrollment{Serial: serial}}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("DPU certificate state requires a private directory")
	}
	info, err = os.Lstat(b.path)
	if os.IsNotExist(err) {
		return b, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 1<<20 {
		return nil, errors.New("invalid DPU certificate state file")
	}
	raw, err := os.ReadFile(b.path)
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(raw, &b.state) != nil || b.state.Serial != serial {
		return nil, errors.New("stored DPU certificate identity mismatch")
	}
	if b.state.Server != "" {
		pair, err := tls.X509KeyPair([]byte(b.state.Server), []byte(b.state.Key))
		if err != nil {
			return nil, errors.New("invalid stored DPU server certificate")
		}
		b.server = &pair
	}
	return b, nil
}

// Commit only after the private journal is durable. Both published and pod-local
// listeners share this object, including across a certificate replacement.
func (b *provisioningBMC) commit(next bmcEnrollment) error {
	f, err := os.CreateTemp(filepath.Dir(b.path), ".cert-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(next)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Rename(f.Name(), b.path); err != nil {
		return err
	}
	b.state = next
	dir, err := os.Open(filepath.Dir(b.path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func (b *provisioningBMC) tlsConfig() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12, ClientAuth: tls.RequestClientCert,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			b.mu.Lock()
			defer b.mu.Unlock()
			if b.server != nil {
				return b.server, nil
			}
			return &b.bootstrap, nil
		}}
}

func parseCert(encoded string) (*x509.Certificate, error) {
	block, _ := pem.Decode([]byte(encoded))
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, errors.New("invalid PEM certificate")
	}
	return x509.ParseCertificate(block.Bytes)
}

func verifyDeviceCert(cert *x509.Certificate, ca string, purpose x509.ExtKeyUsage, name string) bool {
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM([]byte(ca)) {
		return false
	}
	_, err := cert.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{purpose}, DNSName: name})
	return err == nil
}

func (b *provisioningBMC) authorizedPeer(connection *tls.ConnectionState) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.state.Enabled || connection == nil || len(connection.PeerCertificates) == 0 {
		return "", false
	}
	pin, err := parseCert(b.state.Client)
	peer := connection.PeerCertificates[0]
	if err != nil || !bytes.Equal(pin.Raw, peer.Raw) || !verifyDeviceCert(peer, b.state.CA, x509.ExtKeyUsageClientAuth, "") {
		return "", false
	}
	return b.state.BasicPassword, true
}

// Authenticate local provisioning writes against StratumSIM's BF3 administrator.
// The protected account response supplies the identity and role of account 1.
func (b *provisioningBMC) administrator(ctx context.Context, user, password string) bool {
	if user != "root" || password == "" {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.accountURL, nil)
	if err != nil {
		return false
	}
	challenge, err := b.client.Do(req)
	if err != nil {
		return false
	}
	challenge.Body.Close()
	if challenge.StatusCode != http.StatusUnauthorized && challenge.StatusCode != http.StatusForbidden {
		return false
	}
	req.SetBasicAuth(user, password)
	res, err := b.client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var ac struct {
		UserName, RoleId string
		Enabled          bool
	}
	return res.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&ac) == nil && ac.UserName == user && ac.RoleId == "Administrator" && ac.Enabled
}

type certAction struct {
	CommonName                            string
	CertificateCollection, CertificateUri map[string]string
	CertificateString, CertificateType    string
	Oem                                   struct {
		OpenBMC struct{ AuthMethods struct{ TLS *bool } }
	}
}

func (b *provisioningBMC) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")
	user, password, auth := r.BasicAuth()
	if !auth {
		if pw, ok := b.authorizedPeer(r.TLS); ok {
			r = r.Clone(r.Context())
			user, password = "root", pw
			r.SetBasicAuth(user, password)
		}
	}
	if path == bmcManagerOEM && (r.Method == http.MethodGet || r.Method == http.MethodPatch) {
		b.serveManagerRShim(w, r, user, password)
		return
	}
	if b.dpuMAC != "" && r.Method == http.MethodGet && path == "/redfish/v1/Systems/Bluefield" {
		r = r.WithContext(context.WithValue(r.Context(), modeledBootKey{}, b))
	}
	if b.dpuMAC != "" && b.serveImageTask(w, r, path, user, password) {
		return
	}
	isWrite := r.Method == http.MethodPost && (path == bmcTrust || path == bmcCSR || path == bmcReplace)
	// DPF addresses the BF3 administrator by username. The pinned OpenBMC
	// simulator addresses this account by its numeric Redfish member ID.
	if r.Method == http.MethodPatch && (path == bmcAccountService+"/Accounts/root" || path == bmcAccountService+"/Accounts/1") && user == "root" {
		if path == bmcAccountService+"/Accounts/root" && !b.administrator(r.Context(), user, password) {
			http.Error(w, "BMC administrator authentication required", http.StatusUnauthorized)
			return
		}
		r = r.Clone(r.Context())
		r.URL.Path = bmcAccountService + "/Accounts/1"
		r.URL.RawPath = ""
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if err != nil {
			http.Error(w, "invalid account request", http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(data))
		var change struct{ Password string }
		if json.Unmarshal(data, &change) == nil && change.Password != "" {
			r = r.WithContext(context.WithValue(r.Context(), bmcMutationKey{}, func() error {
				b.mu.Lock()
				defer b.mu.Unlock()
				if !b.state.Enabled {
					return nil
				}
				next := b.state
				next.BasicPassword = change.Password
				return b.commit(next)
			}))
		}
		b.hardware.ServeHTTP(w, r)
		return
	}
	if r.Method == http.MethodPost && strings.HasPrefix(path, "/redfish/v1/Managers/") && strings.HasSuffix(path, "/Actions/Manager.ResetToDefaults") {
		r = r.WithContext(context.WithValue(r.Context(), bmcMutationKey{}, b.resetEnrollment))
	}
	accountPatch := path == bmcAccountService && r.Method == http.MethodPatch
	if !isWrite && !accountPatch {
		b.hardware.ServeHTTP(w, r)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	var action certAction
	if err != nil || json.Unmarshal(raw, &action) != nil {
		http.Error(w, "invalid Redfish certificate request", http.StatusBadRequest)
		return
	}
	if accountPatch && action.Oem.OpenBMC.AuthMethods.TLS == nil {
		r.Body = io.NopCloser(bytes.NewReader(raw))
		b.hardware.ServeHTTP(w, r)
		return
	}
	if !b.administrator(r.Context(), user, password) {
		http.Error(w, "BMC administrator authentication required", http.StatusUnauthorized)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	body, status := b.update(path, action, password)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// The simulated OpenBMC exposes host RShim but lacks the BlueField manager OEM
// resource. Keep its BMC-side setting with this device's other persistent state.
func (b *provisioningBMC) serveManagerRShim(w http.ResponseWriter, r *http.Request, user, password string) {
	if !b.administrator(r.Context(), user, password) {
		http.Error(w, "BMC administrator authentication required", http.StatusUnauthorized)
		return
	}
	var patch struct {
		BmcRShim struct{ BmcRShimEnabled *bool }
	}
	if r.Method == http.MethodPatch {
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&patch) != nil || patch.BmcRShim.BmcRShimEnabled == nil || decoder.Decode(&struct{}{}) != io.EOF {
			http.Error(w, "expected BmcRShim.BmcRShimEnabled boolean", http.StatusBadRequest)
			return
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if enabled := patch.BmcRShim.BmcRShimEnabled; enabled != nil && b.state.RShimEnabled != *enabled {
		next := b.state
		next.RShimEnabled = *enabled
		if err := b.commit(next); err != nil {
			http.Error(w, "could not persist BMC RShim setting", http.StatusInternalServerError)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"@odata.id": bmcManagerOEM,
		"BmcRShim":  map[string]bool{"BmcRShimEnabled": b.state.RShimEnabled},
	})
}

func (b *provisioningBMC) update(path string, a certAction, password string) (any, int) {
	next := b.state
	result := map[string]any{}
	var installed *tls.Certificate
	switch path {
	case bmcTrust, bmcReplace:
		cert, err := parseCert(a.CertificateString)
		if err != nil || a.CertificateType != "PEM" {
			return "invalid Redfish certificate", 400
		}
		switch {
		case path == bmcReplace && a.CertificateUri["@odata.id"] == bmcHTTPS+"/1":
			key := next.PendingKey
			if key == "" {
				key = next.Key
			}
			pair, err := tls.X509KeyPair([]byte(a.CertificateString), []byte(key))
			if err != nil || !verifyDeviceCert(cert, next.CA, x509.ExtKeyUsageServerAuth, b.ip) {
				return "invalid certificate for the DPU request", 400
			}
			installed = &pair
			next.Server, next.Key, next.PendingKey, next.CSR = a.CertificateString, key, "", ""
		case (path == bmcTrust || a.CertificateUri["@odata.id"] == bmcTrust+"/1") && cert.IsCA:
			if !cert.BasicConstraintsValid {
				return "invalid CA", 400
			}
			if next.CA != a.CertificateString {
				next.Enabled = false
				next.Client = ""
				next.BasicPassword = ""
			}
			next.CA = a.CertificateString
		case path == bmcTrust && verifyDeviceCert(cert, next.CA, x509.ExtKeyUsageClientAuth, ""):
			next.Client = a.CertificateString
		default:
			return "unsupported certificate or trust target", 400
		}
	case bmcCSR:
		if a.CommonName != b.ip || a.CertificateCollection["@odata.id"] != bmcHTTPS {
			return "CSR must identify this DPU", 400
		}
		if next.PendingKey == "" {
			key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			if err != nil {
				return "failed to generate device key", 500
			}
			der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: b.ip}, IPAddresses: []net.IP{net.ParseIP(b.ip)}}, key)
			if err != nil {
				return "failed to generate device CSR", 500
			}
			k, err := x509.MarshalPKCS8PrivateKey(key)
			if err != nil {
				return "failed to encode device key", 500
			}
			next.PendingKey = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: k}))
			next.CSR = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der}))
		}
		result["CSRString"] = next.CSR
		result["CertificateCollection"] = map[string]string{"@odata.id": bmcHTTPS}
	case bmcAccountService:
		enabled := *a.Oem.OpenBMC.AuthMethods.TLS
		if enabled && (next.Client == "" || next.CA == "" || next.Server == "") {
			return "install server and client certificates first", 400
		}
		next.Enabled = enabled
		next.BasicPassword = ""
		if enabled {
			next.BasicPassword = password
		}
	default:
		return "unsupported certificate operation", 400
	}
	if next != b.state {
		if err := b.commit(next); err != nil {
			return fmt.Sprintf("could not persist enrollment for DPU %s", b.ip), 500
		}
	}
	if installed != nil {
		b.server = installed
	}
	return result, http.StatusOK
}
