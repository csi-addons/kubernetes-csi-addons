/*
Copyright 2026 The Kubernetes-CSI-Addons Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package util

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"
)

// CertKeyAlgorithm is the key (and signature) algorithm used for a
// generated self-signed certificate.
type CertKeyAlgorithm string

const (
	CertKeyAlgorithmRSA2048   CertKeyAlgorithm = "RSA-2048"
	CertKeyAlgorithmRSA3072   CertKeyAlgorithm = "RSA-3072"
	CertKeyAlgorithmRSA4096   CertKeyAlgorithm = "RSA-4096"
	CertKeyAlgorithmECDSAP256 CertKeyAlgorithm = "ECDSA-P256"
	CertKeyAlgorithmECDSAP384 CertKeyAlgorithm = "ECDSA-P384"
	CertKeyAlgorithmECDSAP521 CertKeyAlgorithm = "ECDSA-P521"
	CertKeyAlgorithmMLDSA44   CertKeyAlgorithm = "ML-DSA-44"
	CertKeyAlgorithmMLDSA65   CertKeyAlgorithm = "ML-DSA-65"
	CertKeyAlgorithmMLDSA87   CertKeyAlgorithm = "ML-DSA-87"

	// DefaultCertKeyAlgorithm preserves the legacy behaviour.
	DefaultCertKeyAlgorithm = CertKeyAlgorithmRSA2048

	selfSignedCertValidity = 365 * 24 * time.Hour
)

// SupportedCertKeyAlgorithms lists all accepted CertKeyAlgorithm values.
var SupportedCertKeyAlgorithms = []CertKeyAlgorithm{
	CertKeyAlgorithmRSA2048,
	CertKeyAlgorithmRSA3072,
	CertKeyAlgorithmRSA4096,
	CertKeyAlgorithmECDSAP256,
	CertKeyAlgorithmECDSAP384,
	CertKeyAlgorithmECDSAP521,
	CertKeyAlgorithmMLDSA44,
	CertKeyAlgorithmMLDSA65,
	CertKeyAlgorithmMLDSA87,
}

// ParseCertKeyAlgorithm validates s and returns the matching
// CertKeyAlgorithm. An empty string returns DefaultCertKeyAlgorithm.
func ParseCertKeyAlgorithm(s string) (CertKeyAlgorithm, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return DefaultCertKeyAlgorithm, nil
	}
	algo := CertKeyAlgorithm(s)
	if !slices.Contains(SupportedCertKeyAlgorithms, algo) {
		names := make([]string, len(SupportedCertKeyAlgorithms))
		for i, a := range SupportedCertKeyAlgorithms {
			names[i] = string(a)
		}
		return "", fmt.Errorf("unsupported certificate key algorithm %q, supported values: %s",
			s, strings.Join(names, ", "))
	}
	return algo, nil
}

// RequiresTLS13 reports whether certificates using this algorithm can only
// be used with TLS 1.3 (ML-DSA signature schemes are not defined for TLS 1.2).
func (a CertKeyAlgorithm) RequiresTLS13() bool {
	switch a {
	case CertKeyAlgorithmMLDSA44, CertKeyAlgorithmMLDSA65, CertKeyAlgorithmMLDSA87:
		return true
	}
	return false
}

func (a CertKeyAlgorithm) generateKey() (crypto.Signer, error) {
	switch a {
	case CertKeyAlgorithmRSA2048:
		return rsa.GenerateKey(rand.Reader, 2048)
	case CertKeyAlgorithmRSA3072:
		return rsa.GenerateKey(rand.Reader, 3072)
	case CertKeyAlgorithmRSA4096:
		return rsa.GenerateKey(rand.Reader, 4096)
	case CertKeyAlgorithmECDSAP256:
		return ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	case CertKeyAlgorithmECDSAP384:
		return ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	case CertKeyAlgorithmECDSAP521:
		return ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
	case CertKeyAlgorithmMLDSA44:
		return mldsa.GenerateKey(mldsa.MLDSA44())
	case CertKeyAlgorithmMLDSA65:
		return mldsa.GenerateKey(mldsa.MLDSA65())
	case CertKeyAlgorithmMLDSA87:
		return mldsa.GenerateKey(mldsa.MLDSA87())
	}
	return nil, fmt.Errorf("unsupported certificate key algorithm %q", a)
}

// GenerateSelfSignedCert generates a self-signed server certificate and
// private key using the given algorithm.
func GenerateSelfSignedCert(algo CertKeyAlgorithm) (tls.Certificate, error) {
	key, err := algo.generateKey()
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("failed to generate %s key: %w", algo, err)
	}

	// 128-bit random serial number, as recommended by RFC 5280.
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("failed to generate serial number: %w", err)
	}

	keyUsage := x509.KeyUsageDigitalSignature
	if _, isRSA := key.(*rsa.PrivateKey); isRSA {
		// RSA key exchange in TLS 1.2 uses key encipherment.
		keyUsage |= x509.KeyUsageKeyEncipherment
	}

	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Organization: []string{"k8s-addons-sidecar-server"},
		},
		NotBefore:             now,
		NotAfter:              now.Add(selfSignedCertValidity),
		KeyUsage:              keyUsage,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  false,
	}

	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("failed to create certificate: %w", err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("failed to parse generated certificate: %w", err)
	}

	return tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  key,
		Leaf:        leaf,
	}, nil
}
