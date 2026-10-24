package runtime

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"

	native "github.com/tethux/dynamips-downgrade"

	"github.com/tethux/tethux/internal/cleanup"
	"github.com/tethux/tethux/runtime/errs"
	runtimepb "github.com/tethux/tethux/runtime/pb"
	"github.com/tethux/tethux/topology"
	"github.com/tethux/tethux/topology/local"
	topologytoml "github.com/tethux/tethux/topology/toml"
	"github.com/tethux/tethux/virt/emulator/dynamips"
	"github.com/tethux/tethux/virt/emulator/shitnet"
)

// Manager owns topology lifetimes independently of individual RPC connections.
type Manager struct {
	ctx      context.Context
	stateDir string
	// Native providers require externally serialized lifecycle operations.
	operations  chan struct{}
	runs        map[topology.ID]*managedTopology
	native      *native.Runtime
	closed      bool
	nextUDP     int
	nextConsole int
}

type managedTopology struct {
	running        *local.Running
	routers        *dynamips.Adapter
	endpoints      *shitnet.Adapter
	cancel         context.CancelFunc
	nodes          []string
	cleanupPending bool
}

func NewManager(ctx context.Context, stateDir string) *Manager {
	return &Manager{ctx: ctx, stateDir: stateDir, operations: make(chan struct{}, 1), runs: make(map[topology.ID]*managedTopology), nextUDP: 23000, nextConsole: 20000}
}

func (m *Manager) acquire(ctx context.Context) error {
	if contextErr := ctx.Err(); contextErr != nil {
		return contextErr
	}
	select {
	case m.operations <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Apply starts a TOML topology. Existing IDs are rejected rather than replaced.
func (m *Manager) Apply(ctx context.Context, definition []byte) (*runtimepb.ApplyResponse, error) {
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, contextErr
	}
	top, decodeErr := topologytoml.Decode(bytes.NewReader(definition))
	if decodeErr != nil {
		return nil, errs.Wrap("decode topology", errs.ErrTopology, "", decodeErr)
	}
	if acquireErr := m.acquire(ctx); acquireErr != nil {
		return nil, acquireErr
	}
	defer func() { <-m.operations }()
	if m.closed {
		return nil, errs.New("apply topology", errs.ErrClosed, string(top.ID))
	}
	if contextErr := m.ctx.Err(); contextErr != nil {
		return nil, contextErr
	}
	if _, exists := m.runs[top.ID]; exists {
		return nil, errs.New("apply topology", errs.ErrConflict, string(top.ID))
	}
	var hasRouters, hasEndpoints bool
	for _, node := range top.Nodes {
		switch node.Spec.Kind() {
		case topology.NodeKindDynamips:
			hasRouters = true
		case topology.NodeKindShitnet:
			hasEndpoints = true
		default:
			return nil, errs.New("apply topology", errs.ErrUnsupported, "only Dynamips and Shitnet are supported")
		}
	}
	if m.nextUDP+2*len(top.Links) > 65536 || m.nextConsole+len(top.Nodes) > 65536 {
		return nil, errs.New("allocate topology ports", errs.ErrTopology, "runtime port range exhausted")
	}
	runCtx, cancel := context.WithCancel(m.ctx)
	nodes := make([]string, 0, len(top.Nodes))
	for _, node := range top.Nodes {
		nodes = append(nodes, string(node.ID))
	}
	entry := &managedTopology{cancel: cancel, nodes: nodes}
	options := local.Options{BasePort: m.nextUDP, Logger: slog.Default().With("topology", string(top.ID))}
	if hasRouters {
		if m.stateDir == "" {
			cancel()
			return nil, errs.New("apply topology", errs.ErrConfig, "runtime state directory is required")
		}
		if m.native == nil {
			engine, engineErr := native.New()
			if engineErr != nil {
				cancel()
				return nil, errs.Wrap("initialize Dynamips", errs.ErrTopology, string(top.ID), engineErr)
			}
			m.native = engine
		}
		entry.routers = &dynamips.Adapter{Runtime: m.native}
		options.Dynamips = &local.DynamipsOptions{Provider: entry.routers, StateRoot: filepath.Join(m.stateDir, "routers"), ConsoleBasePort: m.nextConsole}
	}
	if hasEndpoints {
		entry.endpoints = &shitnet.Adapter{}
		options.Shitnet = entry.endpoints
	}
	m.nextUDP += 2 * len(top.Links)
	m.nextConsole += len(top.Nodes)
	stopCancellation := context.AfterFunc(ctx, cancel)
	running, startErr := local.Start(runCtx, top, options)
	stopCancellation()
	entry.running = running
	startErr = errors.Join(startErr, ctx.Err(), m.ctx.Err())
	if startErr != nil {
		cleanupCtx, cleanupCancel := cleanup.NewContext(ctx)
		defer cleanupCancel()
		cleanupErr := entry.close(cleanupCtx)
		if cleanupErr != nil {
			entry.cleanupPending = true
			m.runs[top.ID] = entry
		}
		return nil, errs.Wrap("start topology", errs.ErrTopology, string(top.ID), errors.Join(startErr, cleanupErr))
	}
	m.runs[top.ID] = entry
	return &runtimepb.ApplyResponse{Id: string(top.ID), Nodes: nodes}, nil
}

// Topologies returns a stable snapshot of the runtime's topology registry.
func (m *Manager) Topologies(ctx context.Context) (*runtimepb.TopologiesResponse, error) {
	if acquireErr := m.acquire(ctx); acquireErr != nil {
		return nil, acquireErr
	}
	defer func() { <-m.operations }()
	result := &runtimepb.TopologiesResponse{Topologies: make([]*runtimepb.TopologySummary, 0, len(m.runs))}
	for _, id := range slices.Sorted(maps.Keys(m.runs)) {
		run := m.runs[id]
		result.Topologies = append(result.Topologies, &runtimepb.TopologySummary{Id: string(id), Nodes: slices.Clone(run.nodes), CleanupPending: run.cleanupPending})
	}
	return result, nil
}

// Close stops owned workloads and retains failed cleanup handles for retry.
func (m *Manager) Close(ctx context.Context) error {
	if acquireErr := m.acquire(ctx); acquireErr != nil {
		return acquireErr
	}
	defer func() { <-m.operations }()
	m.closed = true
	var failures []error
	for id, run := range m.runs {
		if closeErr := run.close(ctx); closeErr != nil {
			run.cleanupPending = true
			failures = append(failures, closeErr)
		} else {
			delete(m.runs, id)
		}
	}
	if len(m.runs) == 0 && m.native != nil {
		if closeErr := m.native.Close(); closeErr != nil {
			failures = append(failures, closeErr)
		} else {
			m.native = nil
		}
	}
	return errors.Join(failures...)
}

func (run *managedTopology) close(ctx context.Context) error {
	run.cancel()
	if run.running != nil {
		if closeErr := run.running.Close(ctx); closeErr != nil {
			return closeErr
		}
	}
	var failures []error
	if run.routers != nil {
		failures = append(failures, run.routers.Close())
	}
	if run.endpoints != nil {
		failures = append(failures, run.endpoints.Close())
	}
	return errors.Join(failures...)
}
