package bootstrap

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"os"
	"path/filepath"
	"time"

	"github.com/tethux/tethux/internal/bootstrap/errs"
)

func loadCA(dir string) (*x509.Certificate, crypto.Signer, error) {
	pair, loadErr := tls.LoadX509KeyPair(filepath.Join(dir, "ca.crt"), filepath.Join(dir, "ca.key"))
	if loadErr != nil {
		return nil, nil, errs.Wrap("load signing CA", errs.ErrInvalidCA, dir, loadErr)
	}
	certificate, parseErr := x509.ParseCertificate(pair.Certificate[0])
	if parseErr != nil {
		return nil, nil, errs.Wrap("parse signing CA", errs.ErrInvalidCA, dir, parseErr)
	}
	signer, isSigner := pair.PrivateKey.(crypto.Signer)
	if !isSigner {
		return nil, nil, errs.New("load CA signer", errs.ErrInvalidCA, dir)
	}
	return certificate, signer, nil
}

func readCSR(path string) (*x509.CertificateRequest, error) {
	data, readErr := os.ReadFile(path) // #nosec G304 -- The CLI intentionally reads the operator-selected CSR path.
	if readErr != nil {
		return nil, errs.Wrap("read CSR", errs.ErrReadFile, path, readErr)
	}
	block, rest := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE REQUEST" || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errs.New("decode CSR", errs.ErrInvalidCSR, path)
	}
	request, parseErr := x509.ParseCertificateRequest(block.Bytes)
	if parseErr != nil {
		return nil, errs.Wrap("parse CSR", errs.ErrInvalidCSR, path, parseErr)
	}
	return request, nil
}

func signRuntimeCertificate(
	ca *x509.Certificate,
	caKey crypto.Signer,
	request *x509.CertificateRequest,
	id string,
	now time.Time,
) ([]byte, error) {
	if identityErr := validateRuntimeID(id); identityErr != nil {
		return nil, identityErr
	}
	if !ca.IsCA || ca.KeyUsage&x509.KeyUsageCertSign == 0 || now.Before(ca.NotBefore) || !now.Before(ca.NotAfter) {
		return nil, errs.New("validate signing CA", errs.ErrInvalidCA, id)
	}
	if signatureErr := request.CheckSignature(); signatureErr != nil {
		return nil, errs.Wrap("verify CSR", errs.ErrInvalidCSR, id, signatureErr)
	}

	expires := now.AddDate(0, 0, 30)
	if ca.NotAfter.Before(expires) {
		expires = ca.NotAfter
	}
	template := &x509.Certificate{
		Subject:               pkix.Name{CommonName: id},
		DNSNames:              []string{id},
		NotBefore:             now,
		NotAfter:              expires,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{
			x509.ExtKeyUsageClientAuth,
			x509.ExtKeyUsageServerAuth,
		},
	}
	certDER, signErr := x509.CreateCertificate(rand.Reader, template, ca, request.PublicKey, caKey)
	if signErr != nil {
		return nil, errs.Wrap("sign runtime certificate", errs.ErrIssueCertificate, id, signErr)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER}), nil
}
