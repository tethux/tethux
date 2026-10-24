// Command topology-smoke verifies runtime-owned networking through the real CLI.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	runtimepb "github.com/tethux/tethux/runtime/pb"
	"google.golang.org/protobuf/encoding/protojson"

	runtimelab "github.com/tethux/tethux/internal/integration/runtime"
	"github.com/tethux/tethux/runtime/errs"
)

type report struct {
	Name    string   `json:"name"`
	Passed  bool     `json:"passed"`
	Checks  []string `json:"checks"`
	Seconds float64  `json:"seconds"`
	Error   string   `json:"error,omitempty"`
}

func main() {
	if runErr := mainCommand(); runErr != nil {
		fmt.Fprintln(os.Stderr, runErr)
		os.Exit(1)
	}
}

func mainCommand() error {
	binary := flag.String("tethux", "", "built tethux CLI")
	example := flag.String("example", "topology/examples/shitnet-pair.toml", "two-endpoint topology")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	result := report{Name: "runtime-topology"}
	started := time.Now()
	runErr := run(ctx, *binary, *example, &result)
	result.Passed, result.Seconds = runErr == nil, time.Since(started).Seconds()
	if runErr != nil {
		result.Error = runErr.Error()
	}
	return errors.Join(runErr, json.NewEncoder(os.Stdout).Encode(result))
}

func run(ctx context.Context, binary, example string, result *report) (resultErr error) {
	if binary == "" {
		return errs.New("test runtime topology", errs.ErrConfig, "--tethux is required")
	}
	lab, startErr := runtimelab.New(ctx, binary)
	if startErr != nil {
		return startErr
	}
	defer func() { resultErr = errors.Join(resultErr, lab.Close()) }()
	record := func(check string) {
		result.Checks = append(result.Checks, check)
		fmt.Fprintln(os.Stderr, "Runtime topology:", check)
	}
	record("CLI CA/CSR signing and two independent authenticated runtime processes")
	config := lab.Config("runtime-b")
	if _, applyErr := lab.Run(ctx, "", "runtime", "apply", "runtime-a", example, "--config", config); applyErr != nil {
		return applyErr
	}
	record("runtime apply owns the topology after the client exits")
	if duplicateOutput, duplicateErr := lab.Run(ctx, "", "runtime", "apply", "runtime-a", example, "--config", config); duplicateErr == nil || !strings.Contains(duplicateOutput, "topology already exists") {
		return errs.New("reject duplicate topology", errs.ErrConflict, "apply unexpectedly succeeded")
	}
	inventory, inventoryErr := lab.Run(ctx, "", "runtime", "topologies", "runtime-a", "--config", config)
	if inventoryErr != nil {
		return inventoryErr
	}
	var listing runtimepb.TopologiesResponse
	if decodeErr := protojson.Unmarshal([]byte(inventory), &listing); decodeErr != nil {
		return decodeErr
	}
	if len(listing.Topologies) != 1 || listing.Topologies[0].Id != "shitnet-pair" || !slices.Equal(listing.Topologies[0].Nodes, []string{"a", "b"}) || listing.Topologies[0].CleanupPending {
		return errs.New("verify topology inventory", errs.ErrTopology, inventory)
	}
	empty, emptyErr := lab.Run(ctx, "", "runtime", "topologies", "runtime-b", "--config", lab.Config("runtime-a"))
	if emptyErr != nil {
		return emptyErr
	}
	var other runtimepb.TopologiesResponse
	if decodeErr := protojson.Unmarshal([]byte(empty), &other); decodeErr != nil {
		return decodeErr
	}
	if len(other.Topologies) != 0 {
		return errs.New("verify runtime isolation", errs.ErrTopology, empty)
	}
	record("exact node inventory on A and independent empty registry on B")
	for _, probe := range [][2]string{{"a", "10.77.0.2"}, {"b", "10.77.0.1"}} {
		output, pingErr := lab.Run(ctx, "", "runtime", "exec", "runtime-a", "shitnet-pair", probe[0], "--config", config, "--", "ping", "-c", "3", probe[1])
		if pingErr != nil {
			return pingErr
		}
		if !strings.Contains(output, "3 packets transmitted, 3 received") {
			return errs.New("verify bidirectional ping", errs.ErrConsole, output)
		}
	}
	record("bidirectional real UDP Ethernet ping through runtime exec")
	if cancelOutput, cancelErr := lab.Run(ctx, "", "runtime", "exec", "runtime-a", "shitnet-pair", "a", "--config", config, "--timeout", "200ms", "--", "ping", "10.77.0.99"); cancelErr == nil || !strings.Contains(cancelOutput, "deadline exceeded") {
		return errs.New("cancel unanswered ping", errs.ErrConsole, "command unexpectedly succeeded")
	}
	if consoleErr := consoleTerminal(ctx, lab); consoleErr != nil {
		return consoleErr
	}
	record("real PTY console: editing, history, streamed ping, Ctrl+C, ARP, Ctrl+D and reattachment")
	if _, showErr := lab.Run(ctx, "", "runtime", "exec", "runtime-a", "shitnet-pair", "a", "--config", config, "--", "show"); showErr != nil {
		return showErr
	}
	if stopErr := lab.Stop(); stopErr != nil {
		return stopErr
	}
	for _, id := range []string{"runtime-a", "runtime-b"} {
		if _, statErr := os.Stat(filepath.Join(lab.Dir, id, "runtime.sock")); !errors.Is(statErr, os.ErrNotExist) {
			return errs.Wrap("verify socket cleanup", errs.ErrListen, id, statErr)
		}
	}
	for _, address := range []string{"127.0.0.1:23000", "127.0.0.1:23001"} {
		var listenConfig net.ListenConfig
		port, listenErr := listenConfig.ListenPacket(ctx, "udp4", address)
		if listenErr != nil {
			return errs.Wrap("verify UDP cleanup", errs.ErrListen, address, listenErr)
		}
		if closeErr := port.Close(); closeErr != nil {
			return closeErr
		}
	}
	record("SIGINT joins runtimes and releases control sockets and UDP ports")
	return nil
}
