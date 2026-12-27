// Package pairing manages device identities and password registration records.
package pairing

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/zalando/go-keyring"
)

const DNSName = "workstation.pact.local"

func Fingerprint(der []byte) string {
	b := sha256.Sum256(der)
	return fmt.Sprintf("%X-%X-%X-%X", b[:4], b[4:8], b[8:12], b[12:16])
}

func DeviceID(cert []byte) string { return fmt.Sprintf("%x", sha256.Sum256(cert))[:24] }

func Identity(key string) (tls.Certificate, error) {
	v, e := keyring.Get(Vault, key)
	if errors.Is(e, keyring.ErrNotFound) {
		cert, err := MakeIdentity()
		if err != nil {
			return cert, err
		}
		payload := append(cert.PrivateKey.(ed25519.PrivateKey).Seed(), cert.Certificate[0]...)
		err = keyring.Set(Vault, key, base64.StdEncoding.EncodeToString(payload))
		if err != nil {
			return tls.Certificate{}, fmt.Errorf("cannot securely save device key: %w", err)
		}
		return cert, nil
	}
	if e != nil {
		return tls.Certificate{}, e
	}
	raw, e := base64.StdEncoding.DecodeString(v)
	if e != nil || len(raw) <= ed25519.SeedSize {
		return tls.Certificate{}, errors.New("invalid saved identity")
	}
	return tls.Certificate{Certificate: [][]byte{raw[ed25519.SeedSize:]}, PrivateKey: ed25519.NewKeyFromSeed(raw[:ed25519.SeedSize])}, nil
}

func MakeIdentity() (tls.Certificate, error) {
	pub, key, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		return tls.Certificate{}, e
	}
	t := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{DNSName}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(5, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}}
	der, e := x509.CreateCertificate(rand.Reader, t, t, pub, key)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, e
}
