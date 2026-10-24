package runtime_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"storj.io/drpc/drpcconn"

	"github.com/tethux/tethux/internal/bootstrap"
	runtimepkg "github.com/tethux/tethux/runtime"
	"github.com/tethux/tethux/runtime/errs"
	runtimepb "github.com/tethux/tethux/runtime/pb"
)

func TestAuthenticatedStatus(t *testing.T) {
	for _, network := range []string{"unix", "tcp"} {
		t.Run(network, func(t *testing.T) {
			root := t.TempDir()
			caDir := filepath.Join(root, "pki")
			if initErr := bootstrap.InitCA(t.Context(), bootstrap.CAOptions{Dir: caDir}); initErr != nil {
				t.Fatal(initErr)
			}
			a := testIdentity(t, root, "runtime-a", caDir)
			b := testIdentity(t, root, "runtime-b", caDir)
			a.Peers = map[string]runtimepkg.Address{"runtime-b": {}}
			b.Peers = map[string]runtimepkg.Address{"runtime-a": {}, "runtime-d": {}}
			for _, config := range []*runtimepkg.Config{&a, &b} {
				address := "127.0.0.1:0"
				if network == "unix" {
					address = filepath.Join(root, config.ID+".sock")
				}
				config.Listen = runtimepkg.Address{Network: network, Address: address}
			}
			serverA := startServer(t, &a)
			serverB := startServer(t, &b)
			a.Peers["runtime-b"] = serverB.Address()
			b.Peers["runtime-a"] = serverA.Address()
			if network == "unix" {
				info, statErr := os.Stat(serverB.Address().Address)
				if statErr != nil {
					t.Fatal(statErr)
				}
				if info.Mode().Perm() != 0o600 {
					t.Fatalf("socket permissions: %o", info.Mode().Perm())
				}
			}
			for _, test := range []struct {
				config          *runtimepkg.Config
				peer            string
				configuredPeers []string
			}{
				{config: &a, peer: "runtime-b", configuredPeers: []string{"runtime-a", "runtime-d"}},
				{config: &b, peer: "runtime-a", configuredPeers: []string{"runtime-b"}},
			} {
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				status, statusErr := runtimepkg.PeerStatus(ctx, test.config, test.peer)
				cancel()
				if statusErr != nil {
					t.Fatal(statusErr)
				}
				if status.Id != test.peer {
					t.Fatalf("status identity: %q", status.Id)
				}
				endpoint := test.config.Peers[test.peer]
				if status.Listen == nil || status.Listen.Network != endpoint.Network || status.Listen.Address != endpoint.Address {
					t.Fatalf("status listener: %v", status.Listen)
				}
				if !slices.Equal(status.ConfiguredPeers, test.configuredPeers) {
					t.Fatalf("configured peers: %v", status.ConfiguredPeers)
				}
				listCtx, listCancel := context.WithTimeout(t.Context(), 5*time.Second)
				inventory, listErr := runtimepkg.PeerTopologies(listCtx, test.config, test.peer)
				listCancel()
				if listErr != nil || len(inventory.GetTopologies()) != 0 {
					t.Fatalf("empty remote inventory: %v, %v", inventory, listErr)
				}
			}

			t.Run("wrong-server-identity", func(t *testing.T) {
				wrong := a
				wrong.Peers = map[string]runtimepkg.Address{"wrong-runtime": serverB.Address()}
				expectStatusFailure(t, &wrong, "wrong-runtime")
			})
			t.Run("unconfigured-client", func(t *testing.T) {
				c := testIdentity(t, root, "runtime-c", caDir)
				c.Peers = map[string]runtimepkg.Address{"runtime-b": serverB.Address()}
				expectStatusFailure(t, &c, "runtime-b")
			})
			t.Run("untrusted-client-CA", func(t *testing.T) {
				otherCA := filepath.Join(root, "other-pki")
				if initErr := bootstrap.InitCA(t.Context(), bootstrap.CAOptions{Dir: otherCA}); initErr != nil {
					t.Fatal(initErr)
				}
				d := testIdentity(t, root, "runtime-d", otherCA)
				trusted, trustedErr := os.ReadFile(filepath.Join(caDir, "ca.crt")) // #nosec G304 -- The certificate was generated under t.TempDir.
				if trustedErr != nil {
					t.Fatal(trustedErr)
				}
				other, otherErr := os.ReadFile(filepath.Join(otherCA, "ca.crt")) // #nosec G304 -- The certificate was generated under t.TempDir.
				if otherErr != nil {
					t.Fatal(otherErr)
				}
				d.TrustedCA = filepath.Join(root, "client-trust.crt")
				if writeErr := os.WriteFile(d.TrustedCA, append(trusted, other...), 0o600); writeErr != nil {
					t.Fatal(writeErr)
				}
				d.Peers = map[string]runtimepkg.Address{"runtime-b": serverB.Address()}
				expectStatusFailure(t, &d, "runtime-b")
			})
			t.Run("local-identity-mismatch", func(t *testing.T) {
				wrong := a
				wrong.ID = "wrong-runtime"
				server, identityErr := runtimepkg.NewServer(t.Context(), &wrong)
				if server != nil {
					t.Cleanup(func() {
						if closeErr := server.Close(); closeErr != nil {
							t.Error(closeErr)
						}
					})
				}
				if !errors.Is(identityErr, errs.ErrIdentity) {
					t.Fatalf("identity error: %v", identityErr)
				}
			})
			t.Run("missing-client-certificate", func(t *testing.T) {
				data, readErr := os.ReadFile(filepath.Join(caDir, "ca.crt")) // #nosec G304 -- The certificate was generated under t.TempDir.
				if readErr != nil {
					t.Fatal(readErr)
				}
				roots := x509.NewCertPool()
				if !roots.AppendCertsFromPEM(data) {
					t.Fatal("invalid test CA")
				}
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				dialer := tls.Dialer{NetDialer: &net.Dialer{}, Config: &tls.Config{RootCAs: roots, ServerName: b.ID, MinVersion: tls.VersionTLS13}}
				address := serverB.Address()
				connection, dialErr := dialer.DialContext(ctx, address.Network, address.Address)
				if dialErr != nil {
					return
				}
				rpc := drpcconn.New(connection)
				_, statusErr := runtimepb.NewDRPCRuntimeClient(rpc).Status(ctx, &runtimepb.StatusRequest{})
				closeErr := rpc.Close()
				if statusErr == nil {
					t.Fatalf("client without certificate was accepted (close: %v)", closeErr)
				}
			})
			t.Run("listener-collision", func(t *testing.T) {
				duplicate := b
				duplicate.Listen = serverB.Address()
				server, listenErr := runtimepkg.NewServer(t.Context(), &duplicate)
				if server != nil {
					t.Cleanup(func() {
						if closeErr := server.Close(); closeErr != nil {
							t.Error(closeErr)
						}
					})
				}
				if !errors.Is(listenErr, errs.ErrListen) {
					t.Fatalf("listener error: %v", listenErr)
				}
			})
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if _, statusErr := runtimepkg.PeerStatus(ctx, &a, "runtime-b"); statusErr != nil {
				t.Fatalf("server failed after rejecting clients: %v", statusErr)
			}
		})
	}
}

func testIdentity(t *testing.T, root, id, caDir string) runtimepkg.Config {
	t.Helper()
	dir := filepath.Join(root, id)
	if initErr := bootstrap.InitRuntime(t.Context(), bootstrap.RuntimeOptions{ID: id, Dir: dir}); initErr != nil {
		t.Fatal(initErr)
	}
	certificate := filepath.Join(dir, "identity.crt")
	if issueErr := bootstrap.IssueCertificate(t.Context(), bootstrap.IssueOptions{
		ID: id, CSRPath: filepath.Join(dir, "identity.csr"), CADir: caDir, OutPath: certificate,
	}); issueErr != nil {
		t.Fatal(issueErr)
	}
	return runtimepkg.Config{ID: id, Certificate: certificate, PrivateKey: filepath.Join(dir, "identity.key"), TrustedCA: filepath.Join(caDir, "ca.crt")}
}

func startServer(t *testing.T, config *runtimepkg.Config) *runtimepkg.Server {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	server, startErr := runtimepkg.NewServer(ctx, config)
	if startErr != nil {
		cancel()
		t.Fatal(startErr)
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		if serveErr := <-done; serveErr != nil {
			t.Error(serveErr)
		}
		if closeErr := server.Close(); closeErr != nil {
			t.Error(closeErr)
		}
		if config.Listen.Network == "unix" {
			if _, statErr := os.Lstat(config.Listen.Address); !errors.Is(statErr, os.ErrNotExist) {
				t.Errorf("socket cleanup: %v", statErr)
			}
		}
	})
	return server
}

func expectStatusFailure(t *testing.T, config *runtimepkg.Config, peer string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, statusErr := runtimepkg.PeerStatus(ctx, config, peer); statusErr == nil {
		t.Fatal("unauthenticated peer was accepted")
	}
}
