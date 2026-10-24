package runtime_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tethux/tethux/internal/bootstrap"
	runtimepkg "github.com/tethux/tethux/runtime"
)

func TestRemoteShitnetCommands(t *testing.T) {
	root := t.TempDir()
	caDir := filepath.Join(root, "pki")
	if initErr := bootstrap.InitCA(t.Context(), bootstrap.CAOptions{Dir: caDir}); initErr != nil {
		t.Fatal(initErr)
	}
	a := testIdentity(t, root, "runtime-a", caDir)
	b := testIdentity(t, root, "runtime-b", caDir)
	a.Listen = runtimepkg.Address{Network: "unix", Address: filepath.Join(root, "runtime.sock")}
	a.Peers = map[string]runtimepkg.Address{"runtime-b": {}}
	server := startServer(t, &a)
	b.Peers = map[string]runtimepkg.Address{"runtime-a": server.Address()}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	definition, readErr := os.ReadFile("../topology/examples/shitnet-pair.toml")
	if readErr != nil {
		t.Fatal(readErr)
	}
	if _, applyErr := runtimepkg.ApplyTopology(ctx, &b, "runtime-a", definition); applyErr != nil {
		t.Fatal(applyErr)
	}
	for _, test := range []struct{ command, expected string }{
		{"show", "10.77.0.1"},
		{"ping -c 2 10.77.0.2", "2 packets transmitted, 2 received"},
		{"arp", "10.77.0.2"},
	} {
		var output bytes.Buffer
		if executeErr := runtimepkg.Exec(ctx, &b, "runtime-a", "shitnet-pair", "a", test.command, &output); executeErr != nil {
			t.Fatal(executeErr)
		}
		if !strings.Contains(output.String(), test.expected) {
			t.Fatalf("%s output: %q", test.command, output.String())
		}
	}
	commandCtx, commandCancel := context.WithTimeout(ctx, 100*time.Millisecond)
	var canceledOutput bytes.Buffer
	executeErr := runtimepkg.Exec(commandCtx, &b, "runtime-a", "shitnet-pair", "a", "ping 10.77.0.99", &canceledOutput)
	commandCancel()
	if executeErr == nil {
		t.Fatal("unanswered ping did not cancel")
	}
	var after bytes.Buffer
	if afterErr := runtimepkg.Exec(ctx, &b, "runtime-a", "shitnet-pair", "a", "ping -c 1 10.77.0.2", &after); afterErr != nil {
		t.Fatal(afterErr)
	}
	if !strings.Contains(after.String(), "1 packets transmitted, 1 received") {
		t.Fatal(after.String())
	}
	if missingErr := runtimepkg.Exec(ctx, &b, "runtime-a", "missing", "a", "show", &after); missingErr == nil {
		t.Fatal("unknown topology accepted")
	}
	if missingErr := runtimepkg.Exec(ctx, &b, "runtime-a", "shitnet-pair", "missing", "show", &after); missingErr == nil {
		t.Fatal("unknown node accepted")
	}
}
