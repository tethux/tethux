package dynamips

import (
	"context"
	"errors"
	"math"
	"path/filepath"

	native "github.com/tethux/dynamips-downgrade"
	nativeerrs "github.com/tethux/dynamips-downgrade/errs"

	"github.com/tethux/tethux/virt"
	"github.com/tethux/tethux/virt/emulator"
	"github.com/tethux/tethux/virt/emulator/dynamips/errs"
)

var platforms = map[string]native.Platform{
	"c7200": native.C7200, "c3600": native.C3600, "c2691": native.C2691,
	"c3725": native.C3725, "c3745": native.C3745, "c2600": native.C2600,
	"c1700": native.C1700,
}

// CreateRouter configures a stopped router with its cards, UDP links,
// console and state files. Hardware the native core does not model is
// rejected with errs.ErrUnsupported.
func (a *Adapter) CreateRouter(ctx context.Context, cfg *RuntimeConfig) (*emulator.Node, error) {
	contextErr := ctx.Err()
	if contextErr != nil {
		return nil, errs.Wrap("create router", errs.ErrCreate, "", contextErr)
	}
	if a == nil {
		return nil, errs.New("create router", errs.ErrRuntime, "")
	}
	configErr := validateConfig(cfg)
	if configErr != nil {
		return nil, configErr
	}
	stateDirectory := cfg.StateDirectory
	if stateDirectory != "" {
		resolved, resolveErr := filepath.EvalSymlinks(stateDirectory)
		if resolveErr != nil {
			return nil, errs.Wrap("resolve router state", errs.ErrConfig, cfg.ID, resolveErr)
		}
		stateDirectory = resolved
	}
	if _, exists := a.Routers[cfg.ID]; exists {
		return nil, errs.New("create router", errs.ErrDuplicate, cfg.ID)
	}
	for _, existing := range a.Routers {
		if existing.Node.Name == cfg.Name || existing.InstanceID == cfg.InstanceID ||
			(stateDirectory != "" && existing.StateDirectory == stateDirectory) {
			return nil, errs.New("create router", errs.ErrDuplicate, cfg.Name)
		}
	}
	config, mapErr := nativeConfig(cfg, stateDirectory)
	if mapErr != nil {
		return nil, mapErr
	}
	machine, createErr := native.New(config)
	if createErr != nil {
		kind := errs.ErrCreate
		if errors.Is(createErr, nativeerrs.ErrUnsupported) {
			kind = errs.ErrUnsupported
		}
		return nil, errs.Wrap("create router", kind, cfg.ID, createErr)
	}
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, errors.Join(errs.Wrap("create router", errs.ErrCreate, cfg.ID, contextErr), machine.Close())
	}
	router := &Router{
		Node: emulator.Node{Node: virt.Node{
			ID: cfg.ID, Name: cfg.Name, State: virt.NodeStopped,
			Console: virt.Console{Type: virt.ConsoleNone},
		}},
		InstanceID: cfg.InstanceID, Machine: machine,
		EnhancedConsole: cfg.EnhancedConsole,
		StateDirectory:  stateDirectory,
	}
	if cfg.ConsolePort != 0 {
		router.Node.Console = virt.Console{Type: virt.ConsoleTelnet, Host: "127.0.0.1", Port: cfg.ConsolePort}
	}
	if a.Routers == nil {
		a.Routers = make(map[string]*Router)
	}
	a.Routers[cfg.ID] = router
	node := router.Node
	return &node, nil
}

func nativeConfig(cfg *RuntimeConfig, stateDirectory string) (native.Config, error) {
	if cfg.MemoryMB < 0 || uint64(cfg.MemoryMB) > math.MaxUint32 {
		return native.Config{}, errs.New("configure RAM", errs.ErrConfig, cfg.ID)
	}
	config := native.Config{
		Platform:       platforms[cfg.Platform.Name],
		Chassis:        cfg.Platform.Chassis,
		Image:          cfg.Image,
		RAMMegabytes:   uint32(cfg.MemoryMB),
		StateDirectory: stateDirectory,
		ConsolePort:    cfg.ConsolePort,
		StartupConfig:  cfg.StartupConfig,
		PrivateConfig:  cfg.PrivateConfig,
	}
	if specific := cfg.Platform.C7200; specific != nil {
		if specific.NPE != "" {
			config.Chassis = specific.NPE
		}
		config.Midplane = specific.Midplane
	}
	if cfg.Platform.MAC != nil {
		config.MACAddress = cfg.Platform.MAC[:]
	}
	for _, card := range cfg.Cards {
		config.Cards = append(config.Cards, native.Card{Slot: card.Slot, Model: card.Name})
	}
	for _, iface := range cfg.Interfaces {
		config.Links = append(config.Links, native.UDPLink{
			Slot: iface.Slot, Port: iface.Port, LocalPort: iface.UDP.LocalPort,
			RemoteHost: iface.UDP.Remote.Addr().String(), RemotePort: iface.UDP.Remote.Port(),
		})
	}
	return config, nil
}

func cleanupRouter(router *Router) error {
	if router.Machine != nil {
		closeErr := router.Machine.Close()
		if closeErr != nil {
			return errs.Wrap("delete router", errs.ErrCleanup, router.Node.ID, closeErr)
		}
		router.Machine = nil
	}
	return nil
}
