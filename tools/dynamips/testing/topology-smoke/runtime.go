package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/tethux/tethux/internal/integration/ios"
	runtimelab "github.com/tethux/tethux/internal/integration/runtime"
	"github.com/tethux/tethux/topology"
	topologytoml "github.com/tethux/tethux/topology/toml"
	"github.com/tethux/tethux/virt/emulator/dynamips/errs"
)

func runRuntimeTopology(ctx context.Context, binary, example, image string) (resultErr error) {
	lab, startErr := runtimelab.New(ctx, binary)
	if startErr != nil {
		return startErr
	}
	defer func() { resultErr = errors.Join(resultErr, lab.Close()) }()
	file, openErr := os.Open(example) // #nosec G304 -- Operator-selected integration fixture.
	if openErr != nil {
		return openErr
	}
	top, decodeErr := topologytoml.Decode(file)
	if parseErr := errors.Join(decodeErr, file.Close()); parseErr != nil {
		return parseErr
	}
	state := filepath.Join(lab.Dir, "runtime-a", "state")
	if mkdirErr := os.MkdirAll(state, 0o700); mkdirErr != nil {
		return mkdirErr
	}
	var ports []int
	for index, node := range top.Nodes {
		spec, ok := node.Spec.(topology.DynamipsSpec)
		if !ok {
			return errs.New("runtime IOS fixture", errs.ErrConfig, "Dynamips nodes are required")
		}
		// Keep the example unchanged and resolve its image beside the runtime's state.
		if filepath.Base(spec.Image) != spec.Image {
			return errs.New("runtime IOS fixture", errs.ErrConfig, "example image must be a filename")
		}
		target := filepath.Join(state, spec.Image)
		if _, statErr := os.Lstat(target); errors.Is(statErr, os.ErrNotExist) {
			if linkErr := os.Symlink(image, target); linkErr != nil {
				return linkErr
			}
		} else if statErr != nil {
			return statErr
		}
		port := int(spec.ConsolePort)
		if port == 0 {
			port = 20000 + index
		}
		ports = append(ports, port)
	}
	config := lab.Config("runtime-b")
	if _, applyErr := lab.Run(ctx, "", "runtime", "apply", "runtime-a", example, "--config", config); applyErr != nil {
		return applyErr
	}
	inventory, listErr := lab.Run(ctx, "", "runtime", "topologies", "runtime-a", "--config", config)
	if listErr != nil {
		return listErr
	}
	if !strings.Contains(inventory, string(top.ID)) {
		return errs.New("verify runtime IOS inventory", errs.ErrLifecycle, inventory)
	}
	connections, readyErr := ios.Ready(ctx, ports)
	if readyErr != nil {
		return readyErr
	}
	defer func() { resultErr = errors.Join(resultErr, ios.Close(connections)) }()
	if pingErr := pingPair(ctx, connections); pingErr != nil {
		return pingErr
	}
	return lab.Stop()
}
