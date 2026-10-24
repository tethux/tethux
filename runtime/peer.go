package runtime

import (
	"context"
	"crypto/tls"
	"errors"
	"net"

	"storj.io/drpc/drpcconn"

	"github.com/tethux/tethux/runtime/errs"
	runtimepb "github.com/tethux/tethux/runtime/pb"
)

// PeerStatus authenticates a configured peer and requests its runtime status.
func PeerStatus(ctx context.Context, config *Config, peerID string) (status *runtimepb.StatusResponse, resultErr error) {
	rpc, dialErr := dialPeer(ctx, config, peerID)
	if dialErr != nil {
		return nil, dialErr
	}
	defer func() {
		if closeErr := rpc.Close(); closeErr != nil {
			resultErr = errors.Join(resultErr, errs.Wrap("close peer connection", errs.ErrRPC, peerID, closeErr))
		}
	}()
	response, rpcErr := runtimepb.NewDRPCRuntimeClient(rpc).Status(ctx, &runtimepb.StatusRequest{})
	if rpcErr != nil {
		return nil, errs.Wrap("request peer status", errs.ErrRPC, peerID, rpcErr)
	}
	if response.Id != peerID {
		return nil, errs.New("match status identity", errs.ErrPeer, peerID)
	}
	return response, nil
}

// ApplyTopology sends a TOML definition to one authenticated runtime.
func ApplyTopology(ctx context.Context, config *Config, peerID string, definition []byte) (response *runtimepb.ApplyResponse, resultErr error) {
	rpc, dialErr := dialPeer(ctx, config, peerID)
	if dialErr != nil {
		return nil, dialErr
	}
	defer func() {
		if closeErr := rpc.Close(); closeErr != nil {
			resultErr = errors.Join(resultErr, errs.Wrap("close peer connection", errs.ErrRPC, peerID, closeErr))
		}
	}()
	response, applyErr := runtimepb.NewDRPCRuntimeClient(rpc).ApplyTopology(ctx, &runtimepb.ApplyRequest{Definition: definition})
	if applyErr != nil {
		return nil, errs.Wrap("apply peer topology", errs.ErrRPC, peerID, applyErr)
	}
	return response, nil
}

func dialPeer(ctx context.Context, config *Config, peerID string) (*drpcconn.Conn, error) {
	peer, exists := config.Peers[peerID]
	if !exists {
		return nil, errs.New("find configured peer", errs.ErrConfig, peerID)
	}
	pair, roots, identityErr := loadIdentity(config)
	if identityErr != nil {
		return nil, identityErr
	}
	dialer := tls.Dialer{NetDialer: &net.Dialer{}, Config: &tls.Config{
		Certificates: []tls.Certificate{pair}, RootCAs: roots,
		ServerName: peerID, MinVersion: tls.VersionTLS13,
		VerifyConnection: func(state tls.ConnectionState) error {
			return verifyPeer(&state, map[string]Address{peerID: peer})
		},
	}}
	connection, dialErr := dialer.DialContext(ctx, peer.Network, peer.Address)
	if dialErr != nil {
		return nil, errs.Wrap("connect to peer", errs.ErrPeer, peerID, dialErr)
	}
	return drpcconn.New(connection), nil
}

// PeerTopologies lists topologies owned by one authenticated runtime.
func PeerTopologies(ctx context.Context, config *Config, peerID string) (response *runtimepb.TopologiesResponse, resultErr error) {
	rpc, dialErr := dialPeer(ctx, config, peerID)
	if dialErr != nil {
		return nil, dialErr
	}
	defer func() {
		if closeErr := rpc.Close(); closeErr != nil {
			resultErr = errors.Join(resultErr, errs.Wrap("close peer connection", errs.ErrRPC, peerID, closeErr))
		}
	}()
	response, listErr := runtimepb.NewDRPCRuntimeClient(rpc).Topologies(ctx, &runtimepb.TopologiesRequest{})
	if listErr != nil {
		return nil, errs.Wrap("list peer topologies", errs.ErrRPC, peerID, listErr)
	}
	return response, nil
}
