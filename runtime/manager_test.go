package runtime

import (
	"context"
	"errors"
	"net"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/tethux/tethux/internal/cleanup"
	"github.com/tethux/tethux/runtime/errs"
	"github.com/tethux/tethux/virt"
)

func TestApplyOwnsTopologyUntilShutdown(t *testing.T) {
	definition, readErr := os.ReadFile("../topology/examples/shitnet-pair.toml")
	if readErr != nil {
		t.Fatal(readErr)
	}
	manager := NewManager(t.Context(), t.TempDir())
	manager.nextUDP = freeUDPBase(t)
	base := manager.nextUDP
	t.Cleanup(func() {
		ctx, cancel := cleanup.NewContext(t.Context())
		defer cancel()
		if closeErr := manager.Close(ctx); closeErr != nil {
			t.Error(closeErr)
		}
	})
	requestCtx, cancel := context.WithCancel(t.Context())
	empty, listErr := manager.Topologies(t.Context())
	if listErr != nil || len(empty.GetTopologies()) != 0 {
		t.Fatalf("initial inventory: %v, %v", empty, listErr)
	}
	response, applyErr := manager.Apply(requestCtx, definition)
	cancel()
	if applyErr != nil {
		t.Fatal(applyErr)
	}
	if response.Id != "shitnet-pair" || len(response.Nodes) != 2 {
		t.Fatalf("apply response: %v", response)
	}
	inventory, inventoryErr := manager.Topologies(t.Context())
	if inventoryErr != nil {
		t.Fatal(inventoryErr)
	}
	if len(inventory.Topologies) != 1 || inventory.Topologies[0].Id != response.Id || len(inventory.Topologies[0].Nodes) != 2 || inventory.Topologies[0].CleanupPending {
		t.Fatalf("applied inventory: %v", inventory)
	}
	inventory.Topologies[0].Nodes[0] = "changed-by-caller"
	snapshot, snapshotErr := manager.Topologies(t.Context())
	if snapshotErr != nil || snapshot.GetTopologies()[0].Nodes[0] != "a" {
		t.Fatalf("inventory snapshot was mutable: %v, %v", snapshot, snapshotErr)
	}
	timer := time.NewTimer(250 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-t.Context().Done():
		t.Fatal(t.Context().Err())
	}
	for _, id := range []string{"a", "b"} {
		node, nodeErr := manager.runs["shitnet-pair"].endpoints.Reload(t.Context(), id)
		if nodeErr != nil || node.State != virt.NodeRunning {
			t.Fatalf("node %s after client disconnect: %v, %v", id, node, nodeErr)
		}
	}
	if _, duplicateErr := manager.Apply(t.Context(), definition); !errors.Is(duplicateErr, errs.ErrConflict) {
		t.Fatalf("duplicate topology: %v", duplicateErr)
	}
	if closeErr := manager.Close(t.Context()); closeErr != nil {
		t.Fatal(closeErr)
	}
	if len(manager.runs) != 0 {
		t.Fatal("topology handles retained after successful cleanup")
	}
	closedInventory, closedListErr := manager.Topologies(t.Context())
	if closedListErr != nil || len(closedInventory.GetTopologies()) != 0 {
		t.Fatalf("closed inventory: %v, %v", closedInventory, closedListErr)
	}
	for port := base; port < base+2; port++ {
		var listenConfig net.ListenConfig
		connection, listenErr := listenConfig.ListenPacket(t.Context(), "udp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if listenErr != nil {
			t.Fatalf("topology UDP port was not released: %v", listenErr)
		}
		if closeErr := connection.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
	}
	if _, closedErr := manager.Apply(t.Context(), definition); !errors.Is(closedErr, errs.ErrClosed) {
		t.Fatalf("closed manager: %v", closedErr)
	}
}

func TestApplyRollsBackStartupFailure(t *testing.T) {
	definition, readErr := os.ReadFile("../topology/examples/shitnet-pair.toml")
	if readErr != nil {
		t.Fatal(readErr)
	}
	manager := NewManager(t.Context(), t.TempDir())
	manager.nextUDP = freeUDPBase(t)
	base := manager.nextUDP
	t.Cleanup(func() {
		ctx, cancel := cleanup.NewContext(t.Context())
		defer cancel()
		if closeErr := manager.Close(ctx); closeErr != nil {
			t.Error(closeErr)
		}
	})
	var listenConfig net.ListenConfig
	blocker, blockErr := listenConfig.ListenPacket(t.Context(), "udp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(base+1)))
	if blockErr != nil {
		t.Fatal(blockErr)
	}
	t.Cleanup(func() {
		if closeErr := blocker.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	if _, applyErr := manager.Apply(t.Context(), definition); applyErr == nil {
		t.Fatal("expected occupied UDP port to reject startup")
	}
	if len(manager.runs) != 0 {
		t.Fatal("failed topology retained after successful rollback")
	}
	probe, probeErr := listenConfig.ListenPacket(t.Context(), "udp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(base)))
	if probeErr != nil {
		t.Fatalf("first node leaked its UDP port: %v", probeErr)
	}
	if closeErr := probe.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
}

func freeUDPBase(t *testing.T) int {
	t.Helper()
	var listenConfig net.ListenConfig
	for base := 32000; base < 32200; base += 2 {
		a, firstErr := listenConfig.ListenPacket(t.Context(), "udp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(base)))
		if firstErr != nil {
			continue
		}
		b, secondErr := listenConfig.ListenPacket(t.Context(), "udp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(base+1)))
		if closeErr := a.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		if secondErr != nil {
			continue
		}
		if closeErr := b.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		return base
	}
	t.Fatal("no free test UDP port pair")
	return 0
}
