// Synthetic local PKI/key generator for the real avari-node E2E harness.
// Produces only disposable test keys; never commit output.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

func write(path string, data []byte, mode os.FileMode) {
	if err := os.WriteFile(path, data, mode); err != nil {
		panic(err)
	}
}

func genRSAKey(dir, name string) *rsa.PrivateKey {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		panic(err)
	}
	write(filepath.Join(dir, name+".key"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0600)
	return key
}

func genKey(dir, name string) ed25519.PrivateKey {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		panic(err)
	}
	write(filepath.Join(dir, name+".key"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0600)
	pubDER, err := x509.MarshalPKIXPublicKey(key.Public())
	if err != nil {
		panic(err)
	}
	write(filepath.Join(dir, name+".pub"), pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}), 0644)
	return key
}

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: fixturegen <dir> <node-id> [node-id...]")
		os.Exit(2)
	}
	dir := os.Args[1]
	nodeIDs := os.Args[2:]
	if err := os.MkdirAll(dir, 0700); err != nil {
		panic(err)
	}
	now := time.Now()
	caKey := genKey(dir, "ca")
	caTpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "avari-e2e-ca"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTpl, caTpl, caKey.Public(), caKey)
	if err != nil {
		panic(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		panic(err)
	}
	write(filepath.Join(dir, "ca.crt"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), 0644)

	issueLeaf := func(name string, serial int64, usages []x509.ExtKeyUsage, pub any) {
		tpl := &x509.Certificate{
			SerialNumber:          big.NewInt(serial),
			Subject:               pkix.Name{CommonName: name},
			NotBefore:             now.Add(-time.Hour),
			NotAfter:              now.Add(24 * time.Hour),
			KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
			ExtKeyUsage:           usages,
			BasicConstraintsValid: true,
			DNSNames:              []string{"localhost"},
			IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		}
		der, err := x509.CreateCertificate(rand.Reader, tpl, caCert, pub, caKey)
		if err != nil {
			panic(err)
		}
		write(filepath.Join(dir, name+".crt"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0644)
	}
	leaf := func(name string, serial int64, usages []x509.ExtKeyUsage) {
		key := genKey(dir, name)
		issueLeaf(name, serial, usages, key.Public())
	}
	leaf("operator", 3, []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth})
	for i, nodeID := range nodeIDs {
		base := "node-" + nodeID
		// Chromium rejects Ed25519 server certificates on some platforms, so
		// the node TLS key is RSA while the CA/trust root and signing keys stay
		// Ed25519. The browser now talks to the real node origin directly.
		nodeKey := genRSAKey(dir, base)
		issueLeaf(base, int64(10+i), []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}, &nodeKey.PublicKey)
		genKey(dir, "result-"+nodeID)
		if i == 0 {
			// Backwards compatible aliases for the single-node harness.
			for _, suffix := range []string{".crt", ".key"} {
				data, err := os.ReadFile(filepath.Join(dir, base+suffix))
				if err != nil {
					panic(err)
				}
				write(filepath.Join(dir, "node"+suffix), data, 0644)
			}
			for _, suffix := range []string{".key", ".pub"} {
				data, err := os.ReadFile(filepath.Join(dir, "result-"+nodeID+suffix))
				if err != nil {
					panic(err)
				}
				write(filepath.Join(dir, "result"+suffix), data, 0644)
			}
		}
	}

	// RSA TLS leaf for the test-only same-origin browser proxy (Chrome rejects
	// Ed25519 server certificates on some platforms).
	proxyKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	proxyTpl := &x509.Certificate{
		SerialNumber:          big.NewInt(4),
		Subject:               pkix.Name{CommonName: "proxy"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	proxyDER, err := x509.CreateCertificate(rand.Reader, proxyTpl, caCert, &proxyKey.PublicKey, caKey)
	if err != nil {
		panic(err)
	}
	write(filepath.Join(dir, "proxy.crt"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: proxyDER}), 0644)
	proxyDERKey, err := x509.MarshalPKCS8PrivateKey(proxyKey)
	if err != nil {
		panic(err)
	}
	write(filepath.Join(dir, "proxy.key"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: proxyDERKey}), 0600)

	root := genKey(dir, "root")
	rootPub := root.Public().(ed25519.PublicKey)
	write(filepath.Join(dir, "root_raw.b64"), []byte(base64.StdEncoding.EncodeToString(rootPub)), 0644)
	write(filepath.Join(dir, "node_id.txt"), []byte(nodeIDs[0]), 0644)
}
