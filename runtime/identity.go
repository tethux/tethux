package runtime

import (
	"crypto/tls"
	"crypto/x509"
	"os"

	"github.com/tethux/tethux/internal/runtimeid"
	"github.com/tethux/tethux/runtime/errs"
)

func loadIdentity(config *Config) (tls.Certificate, *x509.CertPool, error) {
	pair, loadErr := tls.LoadX509KeyPair(config.Certificate, config.PrivateKey)
	if loadErr != nil {
		return tls.Certificate{}, nil, errs.Wrap("load runtime key pair", errs.ErrIdentity, config.ID, loadErr)
	}
	leaf, parseErr := x509.ParseCertificate(pair.Certificate[0])
	if parseErr != nil {
		return tls.Certificate{}, nil, errs.Wrap("parse runtime certificate", errs.ErrIdentity, config.ID, parseErr)
	}
	if !runtimeid.Valid(config.ID) || leaf.IsCA || len(leaf.DNSNames) != 1 || leaf.DNSNames[0] != config.ID {
		return tls.Certificate{}, nil, errs.New("match runtime certificate identity", errs.ErrIdentity, config.ID)
	}
	data, readErr := os.ReadFile(config.TrustedCA) // #nosec G304 -- The CA path is resolved from the operator-selected config directory.
	if readErr != nil {
		return tls.Certificate{}, nil, errs.Wrap("read trusted CA", errs.ErrIdentity, config.TrustedCA, readErr)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(data) {
		return tls.Certificate{}, nil, errs.New("parse trusted CA", errs.ErrIdentity, config.TrustedCA)
	}
	for _, usage := range []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth} {
		if _, verifyErr := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: config.ID, KeyUsages: []x509.ExtKeyUsage{usage}}); verifyErr != nil {
			return tls.Certificate{}, nil, errs.Wrap("verify runtime certificate", errs.ErrIdentity, config.ID, verifyErr)
		}
	}
	return pair, roots, nil
}

func verifyPeer(state *tls.ConnectionState, peers map[string]Address) error {
	if len(state.VerifiedChains) == 0 || len(state.PeerCertificates) == 0 {
		return errs.New("verify peer certificate", errs.ErrPeer, "missing verified certificate")
	}
	leaf := state.PeerCertificates[0]
	if leaf.IsCA || len(leaf.DNSNames) != 1 || !runtimeid.Valid(leaf.DNSNames[0]) {
		return errs.New("verify peer identity", errs.ErrPeer, "expected one runtime DNS identity")
	}
	if _, exists := peers[leaf.DNSNames[0]]; !exists {
		return errs.New("authorize peer", errs.ErrPeer, leaf.DNSNames[0])
	}
	return nil
}
