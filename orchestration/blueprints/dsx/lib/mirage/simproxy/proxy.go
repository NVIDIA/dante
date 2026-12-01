// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package simproxy adapts simulation-only Redfish contracts without modifying
// either NICo or the upstream simulator. Power and lifecycle state stay upstream.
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
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"
)

type Endpoint struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

type Identity struct {
	ChassisPower    bool `json:"chassis_power,omitempty"`
	dpfProvisioning bool
	ProductName     string `json:"product_name,omitempty"`
	Kind            string `json:"kind"`
	Serial          string `json:"serial"`
	MAC             string `json:"mac"`
	OOBMAC          string `json:"oob_mac,omitempty"`
	HostPFMAC       string `json:"host_pf_mac,omitempty"`
}

type dpuOEMProjectionKey struct{}

const dpuEthernet = "/redfish/v1/Systems/Bluefield/EthernetInterfaces"
const bf3Card = "/redfish/v1/Chassis/Card1"
const bf3PF0 = bf3Card + "/NetworkAdapters/NvidiaNetworkAdapter/NetworkDeviceFunctions/eth0f0"
const dpuOOB = dpuEthernet + "/oob_net0"

const dpuOEMPath = "/redfish/v1/Systems/Bluefield/Oem/Nvidia"
const hostRshimSet = dpuOEMPath + "/Actions/HostRshim.Set"

// DeviceIngress separates the public transport into Incus from the adapted
// backend served on the mapped simulator port of the Mirage pod.
type DeviceIngress struct {
	Address       string `json:"address"`
	PublishedPort int    `json:"published_port"`
}

type Config struct {
	LocalRedfish   map[string]string     `json:"local_redfish,omitempty"`
	DeviceIngress  map[int]DeviceIngress `json:"device_ingress,omitempty"`
	DPFStateDir    string                `json:"-"`
	PublishOn      string                `json:"-"`
	NMXCHelloMinor uint32                `json:"nmxc_hello_minor,omitempty"`
	Routes         map[string]Endpoint   `json:"routes"`
	SSH            map[string]Endpoint   `json:"ssh_routes"`
	NMXC           map[string]Endpoint   `json:"nmxc_routes"`
	Identities     map[string]Identity   `json:"identities"`
}

func (c Config) Validate() error {
	if c.PublishOn != "" {
		ip := net.ParseIP(c.PublishOn)
		if ip == nil || ip.To4() == nil || !ip.IsGlobalUnicast() {
			return fmt.Errorf("published simulator ports require the pod IPv4 address")
		}
	}
	if c.NMXCHelloMinor != 0 && c.NMXCHelloMinor != 4 && c.NMXCHelloMinor != 5 && c.NMXCHelloMinor != 20 {
		return fmt.Errorf("unsupported explicit NMX-C Hello minor version")
	}
	if len(c.Routes) == 0 || len(c.Routes) > 8192 {
		return fmt.Errorf("proxy requires 1 to 8192 fixed routes")
	}
	published := map[int]bool{}
	for _, routes := range []map[string]Endpoint{c.Routes, c.SSH, c.NMXC} {
		for ip, e := range routes {
			a := net.ParseIP(ip)
			if a == nil || a.To4() == nil || a.IsUnspecified() || a.IsMulticast() || a.IsLoopback() || e.Host == "" || strings.ContainsAny(e.Host, "/\\ \t\r\n:@") || e.Port < 1 || e.Port > 65535 {
				return fmt.Errorf("invalid fixed simulator route")
			}
			if c.PublishOn != "" {
				if e.Port < 1024 || published[e.Port] || ip == c.PublishOn {
					return fmt.Errorf("published device ports must be distinct unprivileged ports on a separate pod IP")
				}
				published[e.Port] = true
			}
		}
	}
	for public, upstream := range c.LocalRedfish {
		endpoint, ok := c.Routes[public]
		ip := net.ParseIP(upstream)
		_, loop := c.Routes[upstream]
		_, relayed := c.DeviceIngress[endpoint.Port]
		if _, hasID := c.Identities[public]; !hasID || !ok || ip.To4() == nil || !ip.IsPrivate() || upstream == c.PublishOn || loop || relayed {
			return fmt.Errorf("invalid or conflicting local Redfish backend for %s", public)
		}
	}
	for backendPort, ingress := range c.DeviceIngress {
		addr := net.ParseIP(ingress.Address)
		if !published[backendPort] || addr.To4() == nil || !addr.IsPrivate() || ingress.Address == c.PublishOn ||
			ingress.PublishedPort < 1024 || ingress.PublishedPort > 65535 || published[ingress.PublishedPort] {
			return fmt.Errorf("invalid Incus device ingress for backend port %d", backendPort)
		}
		if _, ok := c.Routes[ingress.Address]; ok {
			return fmt.Errorf("Incus ingress points back to a modeled listener")
		}
		published[ingress.PublishedPort] = true
	}
	for ip, id := range c.Identities {
		_, ok := c.Routes[ip]
		mac, e := net.ParseMAC(id.MAC)
		if !ok || e != nil || len(mac) != 6 || len(id.Serial) == 0 || len(id.Serial) > 32 {
			return fmt.Errorf("proxy identity must match an authored route, MAC and serial")
		}
		if id.OOBMAC != "" {
			mac, err := net.ParseMAC(id.OOBMAC)
			if err != nil || len(mac) != 6 || id.Kind != "bluefield-dpu" {
				return fmt.Errorf("invalid DPU OOB MAC")
			}
		}
		if id.HostPFMAC != "" {
			pf, err := net.ParseMAC(id.HostPFMAC)
			if id.Kind != "bluefield-dpu" || err != nil || len(pf) != 6 {
				return fmt.Errorf("host PF MAC requires an authored DPU identity")
			}
		}
		switch id.Kind {
		case "gb200-compute-tray", "gb200-nvl-switch-tray", "gb200-power-shelf-33kw", "bluefield-dpu":
		default:
			return fmt.Errorf("unsupported proxy device profile %q", id.Kind)
		}
	}
	return nil
}

// Handler uses a fixed upstream, never a client-supplied Host or redirect.
// The lab upstream serves self-signed device certificates. This transport is
// used only for explicitly configured simulator endpoints inside the cluster.
func Handler(endpoint Endpoint, id Identity) http.Handler {
	u := &url.URL{Scheme: "https", Host: net.JoinHostPort(endpoint.Host, fmt.Sprint(endpoint.Port))}
	p := httputil.NewSingleHostReverseProxy(u)
	director := p.Director
	p.Director = func(r *http.Request) {
		director(r)
		path := strings.TrimSuffix(r.URL.Path, "/")
		if id.dpfProvisioning && bf3Profile(id) && r.Method == http.MethodPost && path == hostRshimSet {
			// DPF sends a JSON string body as text/plain. StratumSIM validates
			// the JSON and applies the requested state to the selected device.
			if media := r.Header.Get("Content-Type"); media == "" || strings.EqualFold(strings.TrimSpace(strings.SplitN(media, ";", 2)[0]), "text/plain") {
				r.Header.Set("Content-Type", "application/json")
			}
		}
		if r.Method == http.MethodGet && id.Kind == "bluefield-dpu" && path == dpuOOB && id.OOBMAC != "" {
			// Authenticate the projected resource against the same upstream device.
			*r = *r.WithContext(context.WithValue(r.Context(), dpuOEMProjectionKey{}, path))
			r.URL.Path = "/redfish/v1/Systems/Bluefield"
		}
	}
	p.Transport = deviceTransport()
	p.ErrorHandler = func(w http.ResponseWriter, r *http.Request, e error) {
		http.Error(w, "simulator upstream unavailable", http.StatusBadGateway)
	}
	p.ModifyResponse = func(r *http.Response) error {
		if id.dpfProvisioning && bf3Profile(id) && r.Request.Method == http.MethodPost && r.Request.URL.Path == hostRshimSet && r.StatusCode == http.StatusNoContent {
			// DPF requires HTTP 200 and decodes the successful action as JSON.
			r.Body.Close()
			r.StatusCode, r.Status = http.StatusOK, "200 OK"
			r.Body = io.NopCloser(strings.NewReader("{}"))
			r.ContentLength = 2
			r.Header.Set("Content-Length", "2")
			r.Header.Set("Content-Type", "application/json")
			return nil
		}
		if applied, ok := r.Request.Context().Value(bmcMutationKey{}).(func() error); ok && r.StatusCode >= 200 && r.StatusCode < 300 {
			if err := applied(); err != nil {
				return fmt.Errorf("persist DPU enrollment state: %w", err)
			}
		}
		if expandGB200(r, id) {
			return expandMembers(r, p.Transport, id)
		}
		// The pinned simulator has no DPU EthernetInterfaces collection. Authorize
		// a missing collection against the upstream system before projecting it.
		path := strings.TrimSuffix(r.Request.URL.Path, "/")
		fallbackPath := ""
		if path == bf3Card && bf3Profile(id) {
			fallbackPath = "/redfish/v1/Chassis/BlueField_0"
		}
		if path == bf3PF0 && bf3Profile(id) && id.HostPFMAC != "" {
			fallbackPath = "/redfish/v1/Systems/Bluefield"
		}
		if path == dpuOEMPath && id.Kind == "bluefield-dpu" && id.HostPFMAC != "" {
			fallbackPath = "/redfish/v1/Systems/Bluefield"
		}
		if path == dpuEthernet && id.OOBMAC != "" {
			fallbackPath = "/redfish/v1/Systems/Bluefield"
		}
		if _, ok := bf3FirmwareMember(path, id); ok {
			fallbackPath = firmwareCollection
		}
		if r.StatusCode == 404 && r.Request.Method == http.MethodGet && fallbackPath != "" {
			req := r.Request.Clone(r.Request.Context())
			u := *req.URL
			u.Path = fallbackPath
			req.URL = &u
			req = req.WithContext(context.WithValue(req.Context(), dpuOEMProjectionKey{}, path))
			fallback, err := p.Transport.RoundTrip(req)
			if err != nil {
				return err
			}
			r.Body.Close()
			*r = *fallback
		}
		if r.StatusCode < 200 || r.StatusCode >= 300 || r.Request.Method != http.MethodGet || (r.Request.URL.Path != "/redfish/v1" && !strings.HasPrefix(r.Request.URL.Path, "/redfish/v1/")) || !strings.Contains(r.Header.Get("Content-Type"), "json") {
			return nil
		}
		const limit = 8 << 20
		b, e := io.ReadAll(io.LimitReader(r.Body, limit+1))
		if e != nil {
			return e
		}
		if len(b) > limit {
			return fmt.Errorf("Redfish response exceeds proxy limit")
		}
		_ = r.Body.Close()
		var doc map[string]any
		if json.Unmarshal(b, &doc) != nil {
			return fmt.Errorf("invalid upstream Redfish document")
		}
		resource, _ := r.Request.Context().Value(dpuOEMProjectionKey{}).(string)
		if resource != "" {
			switch resource {
			default:
				member, ok := bf3FirmwareMember(resource, id)
				if !ok {
					return fmt.Errorf("unexpected DPU projection path")
				}
				existing, valid := doc["Members"].([]any)
				if !valid || len(existing) != 0 {
					r.StatusCode = http.StatusNotFound
					r.Status = "404 Not Found"
					doc = map[string]any{"error": map[string]any{"code": "Base.1.0.ResourceMissingAtURI", "message": "Upstream firmware component unavailable"}}
				} else {
					doc = member
				}
			case bf3Card:
				// Resolve the BF3 card through its authenticated simulator chassis.
				if doc["Id"] != "BlueField_0" || doc["Model"] != "BlueField" {
					return fmt.Errorf("unexpected upstream BF3 card")
				}
				doc["Id"] = "Card1"
				doc["@odata.id"] = bf3Card
				doc["Model"] = id.ProductName
				doc["SerialNumber"] = id.Serial
			case bf3PF0:
				doc = map[string]any{"@odata.id": bf3PF0, "@odata.type": "#NetworkDeviceFunction.v1_9_0.NetworkDeviceFunction", "Id": "eth0f0", "NetDevFuncType": "Ethernet", "Ethernet": map[string]any{"MACAddress": id.HostPFMAC, "PermanentMACAddress": id.HostPFMAC}}
			case dpuOOB:
				doc = map[string]any{"@odata.id": dpuOOB, "@odata.type": "#EthernetInterface.v1_6_0.EthernetInterface", "Id": "oob_net0", "Name": "DPU out-of-band network interface", "MACAddress": id.OOBMAC, "PermanentMACAddress": id.OOBMAC}
			case dpuEthernet:
				doc = map[string]any{"@odata.id": dpuEthernet, "@odata.type": "#EthernetInterfaceCollection.EthernetInterfaceCollection", "Name": "Ethernet Interfaces", "Members": []any{map[string]any{"@odata.id": dpuOOB}}, "Members@odata.count": 1}
			case dpuOEMPath:
				doc = map[string]any{"@odata.id": dpuOEMPath, "@odata.type": "#NvidiaComputerSystem.v1_0_0.NvidiaComputerSystem", "BaseMAC": id.HostPFMAC}
				project(resource, doc, id, time.Now().UTC())
			}
			b, e = json.Marshal(doc)
			if e != nil {
				return e
			}
			r.Header.Del("ETag")
			r.Header.Del("Content-MD5")
			r.Header.Del("Digest")
		}
		bootChanged := false
		if bmc, ok := r.Request.Context().Value(modeledBootKey{}).(*provisioningBMC); ok && resource == "" {
			bootChanged = bmc.projectBoot(r.Request.Context(), doc)
		}
		if resource == "" && (project(r.Request.URL.Path, doc, id, time.Now().UTC()) || bootChanged) {
			b, e = json.Marshal(doc)
			if e != nil {
				return e
			}
			r.Header.Del("ETag")
			r.Header.Del("Content-MD5")
			r.Header.Del("Digest")
		}
		r.Body = io.NopCloser(bytes.NewReader(b))
		r.ContentLength = int64(len(b))
		r.Header.Set("Content-Length", fmt.Sprint(len(b)))
		return nil
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/redfish/v1/") && r.URL.Path != "/redfish/v1" {
			http.NotFound(w, r)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
		p.ServeHTTP(w, r)
	})
}

func deviceTransport() *http.Transport {
	return &http.Transport{Proxy: nil, DisableCompression: true, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}, DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext, ResponseHeaderTimeout: 20 * time.Second, IdleConnTimeout: 30 * time.Second, MaxIdleConnsPerHost: 8, MaxConnsPerHost: 32}
}

func project(path string, doc map[string]any, id Identity, now time.Time) bool {
	if path == firmwareCollection && bf3Profile(id) {
		if members, ok := doc["Members"].([]any); ok && len(members) == 0 {
			for _, f := range bf3Baseline {
				members = append(members, map[string]any{"@odata.id": firmwareCollection + "/" + f.name})
			}
			doc["Members"] = members
			doc["Members@odata.count"] = len(members)
			return true
		}
	}
	changed := false
	set := func(key string, value any) { doc[key] = value; changed = true }
	if path == "/redfish/v1" || path == "/redfish/v1/" {
		switch id.Kind {
		case "bluefield-dpu":
			set("Vendor", "Nvidia")
			set("Product", "BlueField-3 DPU")
		case "gb200-nvl-switch-tray":
			set("Vendor", "NVIDIA")
			set("Product", "P3809")
		}
	}
	root := map[string]string{"gb200-compute-tray": "HGX_Baseboard_0", "bluefield-dpu": "Bluefield", "gb200-nvl-switch-tray": "GBNvlinkSwitch_0", "gb200-power-shelf-33kw": "PowerShelf_0"}[id.Kind]
	if path == "/redfish/v1/Systems/"+root || path == "/redfish/v1/Chassis/"+root {
		set("SerialNumber", id.Serial)
	}
	if id.Kind == "bluefield-dpu" && id.OOBMAC != "" {
		if path == "/redfish/v1/Systems/Bluefield" && doc["EthernetInterfaces"] == nil {
			set("EthernetInterfaces", map[string]any{"@odata.id": dpuEthernet})
		}
		if strings.TrimSuffix(path, "/") == dpuEthernet {
			members, _ := doc["Members"].([]any)
			found := false
			for _, m := range members {
				link, _ := m.(map[string]any)
				if link["@odata.id"] == dpuOOB {
					found = true
				}
			}
			if !found {
				set("Members", append(members, map[string]any{"@odata.id": dpuOOB}))
				set("Members@odata.count", len(members)+1)
			}
		}
	}
	if path == dpuOEMPath && id.Kind == "bluefield-dpu" && id.HostPFMAC != "" {
		// Preserve device-reported RShim state and native Redfish actions.
		set("BaseMAC", id.HostPFMAC)
		if id.dpfProvisioning && bf3Profile(id) && doc["Mode"] == nil {
			set("Mode", "DpuMode")
		}
	}
	if path == "/redfish/v1/Systems/Bluefield" && id.Kind == "bluefield-dpu" && id.HostPFMAC != "" {
		oem, _ := doc["Oem"].(map[string]any)
		if oem == nil {
			oem = map[string]any{}
		}
		nvidia, _ := oem["Nvidia"].(map[string]any)
		if nvidia == nil {
			nvidia = map[string]any{}
		}
		nvidia["@odata.id"] = dpuOEMPath
		oem["Nvidia"] = nvidia
		set("Oem", oem)
	}
	if id.Kind == "gb200-power-shelf-33kw" && path == "/redfish/v1/Chassis/PowerShelf_0" {
		set("Manufacturer", "LITE-ON TECHNOLOGY CORP.")
	}
	if id.Kind == "bluefield-dpu" && (path == "/redfish/v1/Managers/bmc" || path == "/redfish/v1/Managers/BMC_0") {
		set("DateTime", now.Format(time.RFC3339))
		set("DateTimeLocalOffset", "+00:00")
		links, _ := doc["Links"].(map[string]any)
		if links == nil {
			links = map[string]any{}
		}
		links["ManagerForChassis"] = []any{map[string]any{"@odata.id": "/redfish/v1/Chassis/Bluefield"}}
		set("Links", links)
	}
	// Project only the authored BMC interface, preserving host/DPU boot NICs.
	if strings.HasSuffix(path, "/EthernetInterfaces/eth0") && strings.HasPrefix(path, "/redfish/v1/Managers/") {
		set("MACAddress", id.MAC)
		set("PermanentMACAddress", id.MAC)
	}
	return changed
}

func certificate() (tls.Certificate, error) {
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		return tls.Certificate{}, e
	}
	serial, e := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if e != nil {
		return tls.Certificate{}, e
	}
	now := time.Now()
	t := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "DSX simulated BMC proxy"}, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(365 * 24 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, DNSNames: []string{"localhost"}}
	der, e := x509.CreateCertificate(rand.Reader, t, t, &key.PublicKey, key)
	if e != nil {
		return tls.Certificate{}, e
	}
	priv, e := x509.MarshalPKCS8PrivateKey(key)
	if e != nil {
		return tls.Certificate{}, e
	}
	return tls.X509KeyPair(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: priv}))
}

// Run binds the same Pod-local device IPs used by the source-interface bridge.
// One process serves the entire fleet; no per-host Pods or VMs are needed.
func Run(ctx context.Context, c Config) error {
	if e := c.Validate(); e != nil {
		return e
	}
	cert, e := certificate()
	if e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var listeners []net.Listener
	var wg sync.WaitGroup
	defer func() {
		cancel()
		for _, l := range listeners {
			_ = l.Close()
		}
		wg.Wait()
	}()
	errors := make(chan error, 1)
	slots := make(chan struct{}, 8192)
	listen := func(ip string, port, protocolPort int, endpoint Endpoint, handler http.Handler, serverTLS *tls.Config) error {
		l, e := net.Listen("tcp4", net.JoinHostPort(ip, fmt.Sprint(port)))
		if e != nil {
			return e
		}
		listeners = append(listeners, l)
		wg.Add(1)
		go func() {
			defer wg.Done()
			if handler != nil {
				s := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 64 << 10}
				stop := context.AfterFunc(ctx, func() { _ = s.Close() })
				defer stop()
				e = s.Serve(tls.NewListener(l, serverTLS))
			} else if protocolPort == 9370 && c.NMXCHelloMinor != 0 {
				server := &http.Server{Handler: NMXCHandler(endpoint, c.NMXCHelloMinor), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 64 << 10}
				stop := context.AfterFunc(ctx, func() { _ = server.Close() })
				defer stop()
				e = server.Serve(l)
			} else {
				for {
					var conn net.Conn
					conn, e = l.Accept()
					if e != nil {
						break
					}
					select {
					case slots <- struct{}{}:
						wg.Add(1)
						go func() { defer wg.Done(); defer func() { <-slots }(); relay(ctx, conn, endpoint) }()
					default:
						_ = conn.Close()
					}
				}
			}
			if ctx.Err() == nil && e != nil {
				select {
				case errors <- fmt.Errorf("simulator proxy listener failed"):
				default:
				}
			}
		}()
		return nil
	}
	start := func(ip string, port int, endpoint Endpoint, id *Identity) error {
		if host, ok := c.LocalRedfish[ip]; ok && port == 443 && id != nil {
			backend := Endpoint{Host: host, Port: 443}
			if err := listen(ip, 443, 0, backend, nil, nil); err != nil {
				return err
			}
			if c.PublishOn != "" {
				return listen(c.PublishOn, endpoint.Port, 0, backend, nil, nil)
			}
			return nil
		}
		var handler http.Handler
		serverTLS := &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}
		if id != nil {
			id.dpfProvisioning = c.DPFStateDir != ""
			handler = Handler(endpoint, *id)
			if id.ChassisPower {
				system := map[string]string{"gb200-compute-tray": "HGX_Baseboard_0", "bluefield-dpu": "Bluefield"}[id.Kind]
				if system == "" || c.DPFStateDir == "" {
					return fmt.Errorf("chassis power requires a supported system and durable proxy state")
				}
				handler = (&chassisPower{dir: c.DPFStateDir, ip: ip, serial: id.Serial, system: system}).wrap(handler)
			}
			if id.Kind == "bluefield-dpu" && c.DPFStateDir != "" {
				bmc, err := openProvisioningBMC(c.DPFStateDir, ip, id.Serial, endpoint, handler, cert)
				if err != nil {
					return err
				}
				if bf3Profile(*id) {
					bmc.dpuMAC = id.MAC
				}
				handler, serverTLS = bmc, bmc.tlsConfig()
			}
		}
		if ingress, ok := c.DeviceIngress[endpoint.Port]; ok {
			device := Endpoint{Host: ingress.Address, Port: endpoint.Port}
			// protocolPort zero selects byte-for-byte TCP forwarding, including NMX-C.
			if err := listen(ip, port, 0, device, nil, nil); err != nil {
				return err
			}
			if err := listen(c.PublishOn, ingress.PublishedPort, 0, device, nil, nil); err != nil {
				return err
			}
			return listen(c.PublishOn, endpoint.Port, port, endpoint, handler, serverTLS)
		}
		if err := listen(ip, port, port, endpoint, handler, serverTLS); err != nil {
			return err
		}
		if c.PublishOn != "" {
			return listen(c.PublishOn, endpoint.Port, port, endpoint, handler, serverTLS)
		}
		return nil
	}
	for ip, endpoint := range c.Routes {
		var id *Identity
		if v, ok := c.Identities[ip]; ok {
			copy := v
			id = &copy
		}
		if e := start(ip, 443, endpoint, id); e != nil {
			return e
		}
	}
	for _, entry := range []struct {
		routes map[string]Endpoint
		port   int
	}{{c.SSH, 22}, {c.NMXC, 9370}} {
		for ip, endpoint := range entry.routes {
			if e := start(ip, entry.port, endpoint, nil); e != nil {
				return e
			}
		}
	}
	health, e := net.Listen("tcp4", ":8089")
	if e != nil {
		return e
	}
	listeners = append(listeners, health)
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = (&http.Server{ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/healthz" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"ready":true}`)
		})}).Serve(health)
	}()
	select {
	case <-ctx.Done():
		return nil
	case e := <-errors:
		return e
	}
}

func relay(ctx context.Context, down net.Conn, e Endpoint) {
	defer down.Close()
	up, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(e.Host, fmt.Sprint(e.Port)))
	if err != nil {
		return
	}
	defer up.Close()
	stop := context.AfterFunc(ctx, func() { _ = down.Close(); _ = up.Close() })
	defer stop()
	_ = down.SetDeadline(time.Now().Add(5 * time.Minute))
	_ = up.SetDeadline(time.Now().Add(5 * time.Minute))
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(up, down)
		if tcp, ok := up.(*net.TCPConn); ok {
			_ = tcp.CloseWrite()
		}
		close(done)
	}()
	_, _ = io.Copy(down, up)
	_ = down.Close()
	_ = up.Close()
	<-done
}
