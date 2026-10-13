package bootstrap

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"time"

	"github.com/tethux/tethux/internal/bootstrap/errs"
)

type caMaterial struct {
	Certificate []byte
	PrivateKey  []byte
}

func generateCA(now time.Time) (caMaterial, error) {
	publicKey, privateKey, keyErr := ed25519.GenerateKey(rand.Reader)
	if keyErr != nil {
		return caMaterial{}, errs.Wrap(
			"generate CA key", errs.ErrGenerateCA, "", keyErr,
		)
	}

	template := &x509.Certificate{
		Subject: pkix.Name{
			CommonName: "Tethux Root CA",
		},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.AddDate(10, 0, 0),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign |
			x509.KeyUsageCRLSign,
	}

	certificate, certErr := x509.CreateCertificate(rand.Reader, template, template, publicKey, privateKey)
	if certErr != nil {
		return caMaterial{}, errs.Wrap(
			"sign CA certificate", errs.ErrGenerateCA, "", certErr,
		)
	}

	keyDER, encodeErr := x509.MarshalPKCS8PrivateKey(privateKey)
	if encodeErr != nil {
		return caMaterial{}, errs.Wrap(
			"encode CA key", errs.ErrGenerateCA, "", encodeErr,
		)
	}

	return caMaterial{
		Certificate: pem.EncodeToMemory(&pem.Block{
			Type:  "CERTIFICATE",
			Bytes: certificate,
		}),
		PrivateKey: pem.EncodeToMemory(&pem.Block{
			Type:  "PRIVATE KEY",
			Bytes: keyDER,
		}),
	}, nil
}
