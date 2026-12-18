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
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseCertKeyAlgorithm(t *testing.T) {
	t.Parallel()

	algo, err := ParseCertKeyAlgorithm("")
	must(t, assert.NoError(t, err))
	assert.Equal(t, DefaultCertKeyAlgorithm, algo)

	algo, err = ParseCertKeyAlgorithm(" ML-DSA-65 ")
	must(t, assert.NoError(t, err))
	assert.Equal(t, CertKeyAlgorithmMLDSA65, algo)

	for _, a := range SupportedCertKeyAlgorithms {
		got, err := ParseCertKeyAlgorithm(string(a))
		must(t, assert.NoError(t, err))
		assert.Equal(t, a, got)
	}

	_, err = ParseCertKeyAlgorithm("RSA-1024")
	must(t, assert.Error(t, err))
	assert.Contains(t, err.Error(), "unsupported certificate key algorithm")
}

func TestRequiresTLS13(t *testing.T) {
	t.Parallel()

	for _, a := range SupportedCertKeyAlgorithms {
		want := a == CertKeyAlgorithmMLDSA44 || a == CertKeyAlgorithmMLDSA65 || a == CertKeyAlgorithmMLDSA87
		assert.Equal(t, want, a.RequiresTLS13(), a)
	}
}

func TestGenerateSelfSignedCert(t *testing.T) {
	t.Parallel()

	tests := []struct {
		algo      CertKeyAlgorithm
		sigAlgo   x509.SignatureAlgorithm
		checkKey  func(t *testing.T, key any)
		keyUsages x509.KeyUsage
	}{
		{CertKeyAlgorithmRSA2048, x509.SHA256WithRSA, rsaBits(2048), x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment},
		{CertKeyAlgorithmRSA3072, x509.SHA256WithRSA, rsaBits(3072), x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment},
		{CertKeyAlgorithmRSA4096, x509.SHA256WithRSA, rsaBits(4096), x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment},
		{CertKeyAlgorithmECDSAP256, x509.ECDSAWithSHA256, ecCurve(elliptic.P256()), x509.KeyUsageDigitalSignature},
		{CertKeyAlgorithmECDSAP384, x509.ECDSAWithSHA384, ecCurve(elliptic.P384()), x509.KeyUsageDigitalSignature},
		{CertKeyAlgorithmECDSAP521, x509.ECDSAWithSHA512, ecCurve(elliptic.P521()), x509.KeyUsageDigitalSignature},
		{CertKeyAlgorithmMLDSA44, x509.MLDSA44, mldsaParams(mldsa.MLDSA44()), x509.KeyUsageDigitalSignature},
		{CertKeyAlgorithmMLDSA65, x509.MLDSA65, mldsaParams(mldsa.MLDSA65()), x509.KeyUsageDigitalSignature},
		{CertKeyAlgorithmMLDSA87, x509.MLDSA87, mldsaParams(mldsa.MLDSA87()), x509.KeyUsageDigitalSignature},
	}

	for _, tt := range tests {
		t.Run(string(tt.algo), func(t *testing.T) {
			t.Parallel()

			cert, err := GenerateSelfSignedCert(tt.algo)
			must(t, assert.NoError(t, err))
			must(t, assert.Len(t, cert.Certificate, 1))
			must(t, assert.NotNil(t, cert.Leaf))

			leaf, err := x509.ParseCertificate(cert.Certificate[0])
			must(t, assert.NoError(t, err))
			assert.Equal(t, tt.sigAlgo, leaf.SignatureAlgorithm)
			assert.Equal(t, tt.keyUsages, leaf.KeyUsage)
			assert.Equal(t, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, leaf.ExtKeyUsage)
			assert.False(t, leaf.IsCA)
			assert.True(t, leaf.NotAfter.After(leaf.NotBefore))
			// CheckSignatureFrom would require the parent to be a CA, so
			// verify the self-signature directly.
			must(t, assert.NoError(t, leaf.CheckSignature(leaf.SignatureAlgorithm, leaf.RawTBSCertificate, leaf.Signature)))
			tt.checkKey(t, cert.PrivateKey)

			minVersion := uint16(tls.VersionTLS12)
			if tt.algo.RequiresTLS13() {
				minVersion = tls.VersionTLS13
			}
			assertHandshake(t, cert, minVersion)
		})
	}
}

func TestGenerateSelfSignedCertUnsupported(t *testing.T) {
	t.Parallel()

	_, err := GenerateSelfSignedCert("RSA-1024")
	must(t, assert.Error(t, err))
}

func TestGenerateSelfSignedCertUniqueSerials(t *testing.T) {
	t.Parallel()

	a, err := GenerateSelfSignedCert(CertKeyAlgorithmECDSAP256)
	must(t, assert.NoError(t, err))
	b, err := GenerateSelfSignedCert(CertKeyAlgorithmECDSAP256)
	must(t, assert.NoError(t, err))
	assert.NotEqual(t, a.Leaf.SerialNumber, b.Leaf.SerialNumber)
}

// assertHandshake runs a TLS handshake against a server using cert, with a
// client configured like the CSI-Addons controller (InsecureSkipVerify).
func assertHandshake(t *testing.T, cert tls.Certificate, minVersion uint16) {
	t.Helper()

	serverConn, clientConn := net.Pipe()
	defer func() { _ = serverConn.Close() }()
	defer func() { _ = clientConn.Close() }()

	server := tls.Server(serverConn, &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   minVersion,
	})
	client := tls.Client(clientConn, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // mirrors controller client

	errCh := make(chan error, 1)
	go func() { errCh <- server.Handshake() }()

	must(t, assert.NoError(t, client.Handshake()))
	must(t, assert.NoError(t, <-errCh))

	state := client.ConnectionState()
	must(t, assert.Len(t, state.PeerCertificates, 1))
	assert.Equal(t, cert.Certificate[0], state.PeerCertificates[0].Raw)
}

func rsaBits(bits int) func(t *testing.T, key any) {
	return func(t *testing.T, key any) {
		k, ok := key.(*rsa.PrivateKey)
		must(t, assert.True(t, ok, "expected *rsa.PrivateKey, got %T", key))
		assert.Equal(t, bits, k.N.BitLen())
	}
}

func ecCurve(curve elliptic.Curve) func(t *testing.T, key any) {
	return func(t *testing.T, key any) {
		k, ok := key.(*ecdsa.PrivateKey)
		must(t, assert.True(t, ok, "expected *ecdsa.PrivateKey, got %T", key))
		assert.Equal(t, curve, k.Curve)
	}
}

func mldsaParams(params mldsa.Parameters) func(t *testing.T, key any) {
	return func(t *testing.T, key any) {
		k, ok := key.(*mldsa.PrivateKey)
		must(t, assert.True(t, ok, "expected *mldsa.PrivateKey, got %T", key))
		assert.Equal(t, params, k.PublicKey().Parameters())
	}
}

// must stops the test immediately if a preceding assertion failed.
func must(t *testing.T, ok bool) {
	t.Helper()
	if !ok {
		t.FailNow()
	}
}
