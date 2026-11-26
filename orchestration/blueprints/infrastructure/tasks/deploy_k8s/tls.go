// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_k8s

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_k8s/types"
)

const (
	TLSKeyFile  = "tls.key"
	TLSCertFile = "tls.cert"
)

func (t Task) validateTLSOptions(conf tasks.WorkflowConfig) {
	c := &conf.Tasks.DeployK8s
	if c.TLS.Type == types.TLSTypeLiteral {
		if c.TLS.ChainPath == "" {
			log.Suggestion("TLS fullchain path required when using 'literal' for tls type", &conf, &conf.Tasks.DeployK8s.TLS.ChainPath, "<path to tls fullchain.pem>")
		}
		if c.TLS.KeyPath == "" {
			log.Suggestion("TLS key path required when using 'literal' for tls type", &conf, &conf.Tasks.DeployK8s.TLS.KeyPath, "<path to tls key.pem>")
		}
		if c.TLS.CertPath == "" {
			log.Suggestion("TLS cert path required when using 'literal' for tls type", &conf, &conf.Tasks.DeployK8s.TLS.CertPath, "<path to tls cert.pem>")
		}
	}
}

func generateTLSSecretCommand(c types.Config) kubectl.CreateSecretRequest {
	return kubectl.CreateSecretRequest{
		Name:       c.TLS.SecretName,
		Namespace:  c.TLS.Namespace,
		SecretType: "tls",
		Args: map[string]string{
			"key":  c.TLS.KeyPath,
			"cert": c.TLS.ChainPath,
		},
	}
}

const (
	rsaKeySize = 4096
)

func generateTLSCertFiles(names []string) (chainPath, keyPath, caPath string, err error) {
	caKey, caCert, err := createCA()
	if err != nil {
		return "", "", "", err
	}
	certKey, cert, err := createCert(caCert, caKey, names)
	if err != nil {
		return "", "", "", err
	}

	td, err := os.MkdirTemp("/tmp", "dante-")
	if err != nil {
		return "", "", "", err
	}

	// Write server RSAKey file
	skeyPem, err := rsaKeyToPem(certKey)
	if err != nil {
		return "", "", "", err
	}
	keyFile := filepath.Join(td, "key.pem")
	err = os.WriteFile(keyFile, []byte(skeyPem), 0600)
	if err != nil {
		return "", "", "", err
	}

	// Write ca cert to file
	caPem, err := certToPem(caCert)
	if err != nil {
		return "", "", "", err
	}
	caFile := filepath.Join(td, "ca.pem")
	err = os.WriteFile(caFile, []byte(caPem), 0600)
	if err != nil {
		return "", "", "", err
	}

	// Write server cert file
	certPem, err := certToPem(cert)
	if err != nil {
		return "", "", "", err
	}

	// Write our cert as a fullchain
	certPem = fmt.Sprintf("%s%s", certPem, certPem)
	chainFile := filepath.Join(td, "fullchain.pem")
	err = os.WriteFile(chainFile, []byte(certPem), 0600)
	if err != nil {
		return "", "", "", err
	}

	return chainFile, keyFile, caFile, nil
}

func rsaKeyToPem(key *rsa.PrivateKey) (string, error) {
	keyPem := new(bytes.Buffer)
	err := pem.Encode(keyPem, &pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(key),
	})
	if err != nil {
		return "", err
	}
	return keyPem.String(), nil
}

func certToPem(cert []byte) (string, error) {
	certPem := new(bytes.Buffer)
	err := pem.Encode(certPem, &pem.Block{
		Type:  "CERTIFICATE",
		Bytes: cert,
	})
	if err != nil {
		return "", err
	}
	return certPem.String(), nil
}

func createCA() (key *rsa.PrivateKey, cert []byte, err error) {
	key, err = rsa.GenerateKey(rand.Reader, rsaKeySize)
	if err != nil {
		return nil, nil, err
	}

	ca := &x509.Certificate{
		SerialNumber:          big.NewInt(0x01),
		Subject:               pkix.Name{},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().AddDate(365, 0, 0),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		PublicKeyAlgorithm:    x509.RSA,
	}

	cert, err = x509.CreateCertificate(rand.Reader, ca, ca, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}

	return key, cert, nil
}

func createCert(ca []byte, caKey *rsa.PrivateKey, names []string) (key *rsa.PrivateKey, cert []byte, err error) {
	key, err = rsa.GenerateKey(rand.Reader, rsaKeySize)
	if err != nil {
		return nil, nil, err
	}

	caCert, err := x509.ParseCertificate(ca)
	if err != nil {
		return nil, nil, err
	}

	c := &x509.Certificate{
		SerialNumber:          big.NewInt(0x01),
		Subject:               pkix.Name{},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().AddDate(365, 0, 0),
		IsCA:                  false,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		PublicKeyAlgorithm:    x509.RSA,
		DNSNames:              names,
	}

	cert, err = x509.CreateCertificate(rand.Reader, c, caCert, &key.PublicKey, caKey)
	if err != nil {
		return nil, nil, err
	}

	return key, cert, nil
}
