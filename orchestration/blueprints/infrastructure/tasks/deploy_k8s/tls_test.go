// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_k8s

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

// This test is a little bit extreme
// Let's:
// 1. Create a self-signed CA (I guess all CAs are self-signed - a local CA, then)
// 2. Create a cert signed by this CA
// 3. Start a web server using this cert
// 4. Create an HTTP client that has this CA in its trust store
// 5. Make a GET request over HTTPS
// 6. ??
// 7. I'm president now
func TestSelfSignedCertValidity(t *testing.T) {
	key, ca, err := createCA()
	assert.NilError(t, err)

	servKey, cert, err := createCert(ca, key, []string{"localhost"})
	assert.NilError(t, err)

	td, err := os.MkdirTemp("/tmp", "dante-")
	assert.NilError(t, err)
	defer os.RemoveAll(td)

	caPem, err := certToPem(ca)
	assert.NilError(t, err)

	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{
			{
				Certificate: [][]byte{cert},
				PrivateKey:  servKey,
			},
		},
	})
	assert.NilError(t, err)
	defer listener.Close()

	go func() {
		http.Serve(listener, nil)
	}()

	addr := listener.Addr().String()
	parts := strings.Split(addr, ":")
	assert.Assert(t, len(parts) == 2)

	t.Run("Trust CA", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%s", parts[1]), nil)
		assert.NilError(t, err)

		pool := x509.NewCertPool()
		assert.Assert(t, pool.AppendCertsFromPEM([]byte(caPem)))
		conf := &tls.Config{
			RootCAs: pool,
		}
		trans := &http.Transport{
			TLSClientConfig: conf,
		}
		c := &http.Client{Transport: trans}

		resp, err := c.Do(req)
		assert.NilError(t, err)
		assert.DeepEqual(t, resp.StatusCode, http.StatusNotFound)
	})

	t.Run("Dont Trust CA", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%s", parts[1]), nil)
		assert.NilError(t, err)

		c := http.Client{}
		_, err = c.Do(req)
		assert.Assert(t, err != nil)
	})
}
