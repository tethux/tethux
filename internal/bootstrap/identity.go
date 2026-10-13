package bootstrap

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"net/netip"
	"strings"

	"github.com/tethux/tethux/internal/bootstrap/errs"
)

type runtimeMaterial struct {
	PrivateKey []byte
	CSR        []byte
}

func generateRuntimeIdentity(id string) (runtimeMaterial, error) {
	if identityErr := validateRuntimeID(id); identityErr != nil {
		return runtimeMaterial{}, identityErr
	}
	_, privateKey, keyErr := ed25519.GenerateKey(rand.Reader)
	if keyErr != nil {
		return runtimeMaterial{}, errs.Wrap(
			"generate runtime key", errs.ErrGenerateIdentity, id, keyErr,
		)
	}

	request := &x509.CertificateRequest{
		Subject:  pkix.Name{CommonName: id},
		DNSNames: []string{id},
	}

	csrDER, requestErr := x509.CreateCertificateRequest(
		rand.Reader, request, privateKey,
	)
	if requestErr != nil {
		return runtimeMaterial{}, errs.Wrap(
			"generate runtime CSR", errs.ErrGenerateIdentity, id, requestErr,
		)
	}

	keyDER, encodeErr := x509.MarshalPKCS8PrivateKey(privateKey)
	if encodeErr != nil {
		return runtimeMaterial{}, errs.Wrap(
			"encode runtime key", errs.ErrGenerateIdentity, id, encodeErr,
		)
	}

	return runtimeMaterial{
		PrivateKey: pem.EncodeToMemory(&pem.Block{
			Type:  "PRIVATE KEY",
			Bytes: keyDER,
		}),
		CSR: pem.EncodeToMemory(&pem.Block{
			Type:  "CERTIFICATE REQUEST",
			Bytes: csrDER,
		}),
	}, nil
}

func validateRuntimeID(id string) error {
	if id == "" || len(id) > 253 {
		return errs.New("validate runtime identity", errs.ErrInvalidIdentity, id)
	}
	if _, parseErr := netip.ParseAddr(id); parseErr == nil {
		return errs.New("validate runtime identity", errs.ErrInvalidIdentity, id)
	}
	for label := range strings.SplitSeq(id, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return errs.New("validate runtime identity", errs.ErrInvalidIdentity, id)
		}
		for _, char := range label {
			if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '-' {
				return errs.New("validate runtime identity", errs.ErrInvalidIdentity, id)
			}
		}
	}
	return nil
}
