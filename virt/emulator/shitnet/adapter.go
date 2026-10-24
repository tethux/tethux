package shitnet

import (
	"context"
	"errors"
	"net"
	"sort"
	"sync"

	native "github.com/tethux/shitnet"
	"github.com/tethux/shitnet/console"
	nativeerrs "github.com/tethux/shitnet/errs"
	"github.com/tethux/tethux/bridge"
	"github.com/tethux/tethux/virt"
	"github.com/tethux/tethux/virt/emulator/shitnet/errs"
)

// Adapter owns endpoints. Calls must be externally serialized.
// Packet handling serializes native calls within each endpoint.
type Adapter struct{ nodes map[string]*endpoint }

type endpoint struct {
	mu      sync.Mutex
	cfg     Config
	stack   *native.Shitnet
	state   virt.NodeState
	port    bridge.Port
	cancel  context.CancelFunc
	done    chan struct{}
	failure error
	console *console.Controller
}

// Info reports endpoint capabilities.
func (a *Adapter) Info() virt.ProviderInfo {
	return virt.ProviderInfo{Name: "shitnet", DisplayName: "Shitnet", Kind: virt.ProviderKindEmulator}
}

// CreateEndpoint allocates a stopped native stack.
func (a *Adapter) CreateEndpoint(ctx context.Context, cfg *Config) (*virt.Node, error) {
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, contextErr
	}
	if a == nil || cfg == nil || cfg.ID == "" || !cfg.IP.Is4() || cfg.IP.IsUnspecified() ||
		cfg.MAC == (native.MAC{}) || cfg.MAC[0]&1 != 0 || !cfg.Local.IsValid() || !cfg.Remote.IsValid() ||
		!cfg.Local.Addr().Is4() || !cfg.Remote.Addr().Is4() || cfg.Local.Port() == 0 || cfg.Remote.Port() == 0 {
		return nil, errs.New("create endpoint", errs.ErrConfig, "ID, unicast MAC, IPv4 address, and UDP endpoints are required")
	}
	if _, exists := a.nodes[cfg.ID]; exists {
		return nil, errs.New("create endpoint", errs.ErrDuplicate, cfg.ID)
	}
	stack, createErr := native.New(native.Config{IP: cfg.IP, MAC: cfg.MAC})
	if createErr != nil {
		return nil, errs.Wrap("create endpoint", errs.ErrConfig, cfg.ID, createErr)
	}
	if contextErr := ctx.Err(); contextErr != nil {
		stack.Close()
		return nil, contextErr
	}
	if a.nodes == nil {
		a.nodes = make(map[string]*endpoint)
	}
	a.nodes[cfg.ID] = &endpoint{cfg: *cfg, stack: stack, state: virt.NodeStopped}
	return &virt.Node{ID: cfg.ID, Name: cfg.Name, State: virt.NodeStopped, Console: virt.Console{Type: virt.ConsoleNone}}, nil
}

func (a *Adapter) lookup(ctx context.Context, id string) (*endpoint, error) {
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, contextErr
	}
	if a == nil {
		return nil, errs.New("find endpoint", errs.ErrNotFound, id)
	}
	node, exists := a.nodes[id]
	if !exists {
		return nil, errs.New("find endpoint", errs.ErrNotFound, id)
	}
	return node, nil
}

// Start binds the UDP transport and begins packet processing.
func (a *Adapter) Start(ctx context.Context, id string) error {
	node, lookupErr := a.lookup(ctx, id)
	if lookupErr != nil {
		return lookupErr
	}
	node.mu.Lock()
	defer node.mu.Unlock()
	if node.state == virt.NodeRunning {
		return nil
	}
	if node.done != nil {
		select {
		case <-node.done:
		default:
			return errs.New("start endpoint", errs.ErrState, id)
		}
	}
	port, portErr := bridge.NewUDPPort(&bridge.PortOptions{ID: id, LocalAddr: node.cfg.Local.String(), Remote: node.cfg.Remote.String(), MTU: 1500})
	if portErr != nil {
		return errs.Wrap("start endpoint", errs.ErrNetwork, id, portErr)
	}
	runCtx, cancel := context.WithCancel(ctx)
	node.port, node.cancel, node.done, node.state, node.failure = port, cancel, make(chan struct{}), virt.NodeRunning, nil
	node.console = console.New(node.stack, native.Config{IP: node.cfg.IP, MAC: node.cfg.MAC}, id)
	go node.run(runCtx, port, node.done)
	return nil
}

func (node *endpoint) run(ctx context.Context, port bridge.Port, done chan struct{}) {
	var failure error
	defer func() {
		node.mu.Lock()
		if ctx.Err() != nil {
			failure = nil
		}
		node.state, node.failure = virt.NodeStopped, failure
		node.mu.Unlock()
		close(done)
	}()
	frames := make(chan []byte)
	readerErrors := make(chan error, 1)
	readerDone := make(chan struct{})
	readerCtx, cancelReader := context.WithCancel(ctx)
	go func() {
		defer close(readerDone)
		for readerCtx.Err() == nil {
			frame, readErr := port.ReadFrame()
			if readErr != nil {
				var timeout net.Error
				if errors.As(readErr, &timeout) && timeout.Timeout() {
					continue
				}
				readerErrors <- readErr
				return
			}
			select {
			case frames <- frame:
			case <-readerCtx.Done():
				return
			}
		}
	}()
	defer func() {
		cancelReader()
		closeErr := port.Close()
		if !errors.Is(closeErr, net.ErrClosed) {
			failure = errors.Join(failure, closeErr)
		}
		<-readerDone
		node.mu.Lock()
		node.console.Close()
		node.mu.Unlock()
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case readErr := <-readerErrors:
			failure = readErr
			return
		case frame := <-frames:
			if len(frame) < 14 {
				continue
			}
			node.mu.Lock()
			receiveErr := node.stack.Receive(frame)
			if errors.Is(receiveErr, nativeerrs.ErrInvalidPacket) {
				receiveErr = nil
			}
			node.mu.Unlock()
			if receiveErr != nil {
				failure = receiveErr
				return
			}
		case request := <-node.console.Requests():
			node.console.Handle(request)
		case <-node.console.NextPing():
			node.console.Tick()
		case <-node.console.Canceled():
			node.console.Cancel()
		}
		node.mu.Lock()
		outgoing, drainErr := node.drain()
		node.mu.Unlock()
		if drainErr != nil {
			failure = drainErr
			return
		}
		if writeErr := writeFrames(port, outgoing); writeErr != nil {
			failure = writeErr
			return
		}
	}
}

// Console borrows command access until the endpoint stops. Calls must be externally serialized.
func (a *Adapter) Console(ctx context.Context, id string) (*console.Controller, error) {
	node, lookupErr := a.lookup(ctx, id)
	if lookupErr != nil {
		return nil, lookupErr
	}
	node.mu.Lock()
	defer node.mu.Unlock()
	if node.state != virt.NodeRunning {
		return nil, errs.New("open console", errs.ErrState, id)
	}
	return node.console, nil
}

func (node *endpoint) drain() ([][]byte, error) {
	// Forward notifications through the existing event drain.
	for {
		poll, pollErr := node.stack.PollEvent()
		if pollErr != nil {
			return nil, pollErr
		}
		if !poll.Available {
			break
		}
		node.console.Event(poll.Event)
	}
	var frames [][]byte
	for {
		poll, pollErr := node.stack.PollTX()
		if pollErr != nil {
			return nil, pollErr
		}
		if !poll.Available {
			return frames, nil
		}
		frames = append(frames, poll.Frame)
	}
}

func writeFrames(port bridge.Port, frames [][]byte) error {
	for _, frame := range frames {
		if writeErr := port.WriteFrame(frame); writeErr != nil {
			return writeErr
		}
	}
	return nil
}

// Stop closes the transport and joins packet processing, retaining the native stack.
func (a *Adapter) Stop(ctx context.Context, id string) error {
	node, lookupErr := a.lookup(ctx, id)
	if lookupErr != nil {
		return lookupErr
	}
	node.mu.Lock()
	cancel, port, done := node.cancel, node.port, node.done
	node.mu.Unlock()
	if done == nil {
		return nil
	}
	cancel()
	closeErr := port.Close()
	if errors.Is(closeErr, net.ErrClosed) {
		closeErr = nil
	}
	select {
	case <-done:
		return closeErr
	case <-ctx.Done():
		return errors.Join(closeErr, ctx.Err())
	}
}

// Restart rebinds the transport with the current addresses and ARP table.
func (a *Adapter) Restart(ctx context.Context, id string) error {
	if stopErr := a.Stop(ctx, id); stopErr != nil {
		return stopErr
	}
	return a.Start(ctx, id)
}

// Suspend reports that pausing native endpoints is unsupported.
func (a *Adapter) Suspend(ctx context.Context, id string) error {
	if _, lookupErr := a.lookup(ctx, id); lookupErr != nil {
		return lookupErr
	}
	return errs.New("suspend endpoint", errs.ErrUnsupported, id)
}

// Resume reports that pausing native endpoints is unsupported.
func (a *Adapter) Resume(ctx context.Context, id string) error {
	if _, lookupErr := a.lookup(ctx, id); lookupErr != nil {
		return lookupErr
	}
	return errs.New("resume endpoint", errs.ErrUnsupported, id)
}

// State returns packet processing state and any background failure.
func (a *Adapter) State(ctx context.Context, id string) (virt.NodeState, error) {
	node, lookupErr := a.lookup(ctx, id)
	if lookupErr != nil {
		return "", lookupErr
	}
	node.mu.Lock()
	defer node.mu.Unlock()
	if node.failure != nil {
		return node.state, errs.Wrap("read endpoint state", errs.ErrNetwork, id, node.failure)
	}
	return node.state, nil
}

// Reload returns an endpoint node snapshot.
func (a *Adapter) Reload(ctx context.Context, id string) (*virt.Node, error) {
	state, stateErr := a.State(ctx, id)
	if stateErr != nil {
		return nil, stateErr
	}
	return &virt.Node{ID: id, Name: a.nodes[id].cfg.Name, State: state, Console: virt.Console{Type: virt.ConsoleNone}}, nil
}

// List returns endpoint snapshots sorted by ID.
func (a *Adapter) List(ctx context.Context) ([]*virt.Node, error) {
	if a == nil {
		return nil, errs.New("list endpoints", errs.ErrConfig, "nil adapter")
	}
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, contextErr
	}
	ids := make([]string, 0, len(a.nodes))
	for id := range a.nodes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	nodes := make([]*virt.Node, 0, len(ids))
	for _, id := range ids {
		node, reloadErr := a.Reload(ctx, id)
		if reloadErr != nil {
			return nil, reloadErr
		}
		nodes = append(nodes, node)
	}
	return nodes, nil
}

// Delete stops packet processing and releases the native stack.
func (a *Adapter) Delete(ctx context.Context, id string) error {
	if a == nil {
		return nil
	}
	if _, exists := a.nodes[id]; !exists {
		return ctx.Err()
	}
	if stopErr := a.Stop(ctx, id); stopErr != nil {
		return stopErr
	}
	node := a.nodes[id]
	node.mu.Lock()
	node.stack.Close()
	node.mu.Unlock()
	delete(a.nodes, id)
	return nil
}

// Close deletes owned endpoints and joins their workers.
func (a *Adapter) Close() error {
	if a == nil {
		return nil
	}
	var failures []error
	for id := range a.nodes {
		if deleteErr := a.Delete(context.Background(), id); deleteErr != nil {
			failures = append(failures, deleteErr)
		}
	}
	return errors.Join(failures...)
}
