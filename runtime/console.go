package runtime

import (
	"context"
	"errors"
	"io"

	"github.com/tethux/shitnet/console"
	"github.com/tethux/tethux/runtime/errs"
	runtimepb "github.com/tethux/tethux/runtime/pb"
	"github.com/tethux/tethux/topology"
)

func (m *Manager) nodeConsole(ctx context.Context, topologyID, nodeID string) (*console.Controller, error) {
	if acquireErr := m.acquire(ctx); acquireErr != nil {
		return nil, acquireErr
	}
	defer func() { <-m.operations }()
	if m.closed {
		return nil, errs.New("open console", errs.ErrClosed, topologyID)
	}
	run, exists := m.runs[topology.ID(topologyID)]
	if !exists {
		return nil, errs.New("open console", errs.ErrNotFound, topologyID)
	}
	if run.cleanupPending || run.endpoints == nil {
		return nil, errs.New("open console", errs.ErrUnsupported, topologyID+"/"+nodeID)
	}
	return run.endpoints.Console(ctx, nodeID)
}

func (s *statusService) Console(stream runtimepb.DRPCRuntime_ConsoleStream) error {
	request, receiveErr := stream.Recv()
	if receiveErr != nil {
		return receiveErr
	}
	controller, consoleErr := s.manager.nodeConsole(stream.Context(), request.Topology, request.Node)
	if consoleErr != nil {
		return consoleErr
	}
	exit, executeErr := controller.Execute(stream.Context(), request.Command, consoleOutput{stream: stream})
	if executeErr != nil {
		return errs.Wrap("execute node command", errs.ErrConsole, request.Node, executeErr)
	}
	return stream.Send(&runtimepb.ConsoleData{Exit: exit})
}

type consoleOutput struct {
	stream runtimepb.DRPCRuntime_ConsoleStream
}

func (w consoleOutput) Write(data []byte) (int, error) {
	if sendErr := w.stream.Send(&runtimepb.ConsoleData{Output: data}); sendErr != nil {
		return 0, sendErr
	}
	return len(data), nil
}

// Exec streams a Shitnet networking command from an authenticated runtime.
func Exec(ctx context.Context, config *Config, peerID, topologyID, nodeID, command string, output io.Writer) (resultErr error) {
	rpc, dialErr := dialPeer(ctx, config, peerID)
	if dialErr != nil {
		return dialErr
	}
	defer func() { resultErr = errors.Join(resultErr, rpc.Close()) }()
	stream, streamErr := runtimepb.NewDRPCRuntimeClient(rpc).Console(ctx)
	if streamErr != nil {
		return streamErr
	}
	if sendErr := stream.Send(&runtimepb.ConsoleData{Topology: topologyID, Node: nodeID, Command: command}); sendErr != nil {
		return sendErr
	}
	if closeErr := stream.CloseSend(); closeErr != nil {
		return closeErr
	}
	for {
		response, receiveErr := stream.Recv()
		if errors.Is(receiveErr, io.EOF) {
			return nil
		}
		if receiveErr != nil {
			return errs.Wrap("execute peer command", errs.ErrRPC, nodeID, receiveErr)
		}
		if len(response.Output) > 0 {
			written, writeErr := output.Write(response.Output)
			if writeErr != nil {
				return writeErr
			}
			if written != len(response.Output) {
				return io.ErrShortWrite
			}
		}
	}
}
