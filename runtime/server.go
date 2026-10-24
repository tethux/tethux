package runtime

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net"
	"os"
	"slices"

	"storj.io/drpc/drpcmux"
	"storj.io/drpc/drpcserver"

	"github.com/tethux/tethux/runtime/errs"
	runtimepb "github.com/tethux/tethux/runtime/pb"
)

// Server owns an authenticated DRPC listener.
type Server struct {
	id       string
	listener net.Listener
	rpc      *drpcserver.Server
}

// NewServer validates the local identity and binds the configured endpoint.
func NewServer(ctx context.Context, config *Config) (*Server, error) {
	pair, roots, identityErr := loadIdentity(config)
	if identityErr != nil {
		return nil, identityErr
	}
	peers := maps.Clone(config.Peers)
	tlsConfig := &tls.Config{
		Certificates: []tls.Certificate{pair}, ClientCAs: roots,
		ClientAuth: tls.RequireAndVerifyClientCert, MinVersion: tls.VersionTLS13,
		VerifyConnection: func(state tls.ConnectionState) error { return verifyPeer(&state, peers) },
	}
	mux := drpcmux.New()
	service := &statusService{id: config.ID, configuredPeers: slices.Sorted(maps.Keys(peers))}
	if registerErr := runtimepb.DRPCRegisterRuntime(mux, service); registerErr != nil {
		return nil, errs.Wrap("register runtime service", errs.ErrServe, config.ID, registerErr)
	}
	var listenConfig net.ListenConfig
	listener, listenErr := listenConfig.Listen(ctx, config.Listen.Network, config.Listen.Address)
	if listenErr != nil {
		return nil, errs.Wrap("bind runtime listener", errs.ErrListen, config.Listen.Address, listenErr)
	}
	if config.Listen.Network == "unix" {
		if modeErr := os.Chmod(config.Listen.Address, 0o600); modeErr != nil {
			return nil, errs.Wrap("protect runtime socket", errs.ErrListen, config.Listen.Address, errors.Join(modeErr, listener.Close()))
		}
	}
	service.listen = Address{Network: listener.Addr().Network(), Address: listener.Addr().String()}
	rpc := drpcserver.NewWithOptions(mux, drpcserver.Options{Log: func(clientErr error) {
		if !errors.Is(clientErr, io.EOF) && !errors.Is(clientErr, net.ErrClosed) && !errors.Is(clientErr, context.Canceled) {
			slog.WarnContext(ctx, "Runtime connection failed", "error", clientErr)
		}
	}})
	return &Server{id: config.ID, listener: tls.NewListener(listener, tlsConfig), rpc: rpc}, nil
}

// Address returns the bound endpoint, including the selected port for TCP port zero.
func (s *Server) Address() Address {
	return Address{Network: s.listener.Addr().Network(), Address: s.listener.Addr().String()}
}

// Serve handles connections until ctx is canceled or the listener fails.
func (s *Server) Serve(ctx context.Context) error {
	slog.InfoContext(ctx, "Runtime listening", "id", s.id, "network", s.Address().Network, "address", s.Address().Address)
	if serveErr := s.rpc.Serve(ctx, s.listener); serveErr != nil {
		return errs.Wrap("serve runtime", errs.ErrServe, s.id, serveErr)
	}
	return nil
}

// Close releases the listener; cancel the Serve context to stop active connections.
func (s *Server) Close() error {
	if closeErr := s.listener.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
		return errs.Wrap("close runtime listener", errs.ErrListen, s.id, closeErr)
	}
	return nil
}

type statusService struct {
	runtimepb.DRPCRuntimeUnimplementedServer
	id              string
	listen          Address
	configuredPeers []string
}

func (s *statusService) Status(context.Context, *runtimepb.StatusRequest) (*runtimepb.StatusResponse, error) {
	return &runtimepb.StatusResponse{
		Id:              s.id,
		Listen:          &runtimepb.Endpoint{Network: s.listen.Network, Address: s.listen.Address},
		ConfiguredPeers: s.configuredPeers,
	}, nil
}
