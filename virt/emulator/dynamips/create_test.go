package dynamips

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"github.com/tethux/tethux/virt"
	"github.com/tethux/tethux/virt/emulator"
	"github.com/tethux/tethux/virt/emulator/dynamips/errs"
)

// testImage writes the smallest MIPS ELF the native loader accepts: one
// executable section holding the entry instruction. It never boots IOS.
func testImage(t *testing.T) string {
	t.Helper()
	const entry, textOffset, namesOffset, sectionsOffset = 0x80008000, 52, 56, 76
	names := []byte("\x00.text\x00.shstrtab\x00") // 17 bytes
	image := make([]byte, sectionsOffset+3*40)
	copy(image, []byte{0x7f, 'E', 'L', 'F', 1, 2, 1})
	be := binary.BigEndian
	be.PutUint16(image[16:], 2) // executable
	be.PutUint16(image[18:], 8) // MIPS
	be.PutUint32(image[20:], 1)
	be.PutUint32(image[24:], entry)
	be.PutUint32(image[32:], sectionsOffset)
	be.PutUint16(image[40:], 52)
	be.PutUint16(image[46:], 40)
	be.PutUint16(image[48:], 3)
	be.PutUint16(image[50:], 2)
	copy(image[namesOffset:], names)
	section := func(index int, fields ...uint32) {
		for i, field := range fields {
			be.PutUint32(image[sectionsOffset+40*index+4*i:], field)
		}
	}
	section(1, 1, 1, 6, entry, textOffset, 4, 0, 0, 4, 0)
	section(2, 7, 3, 0, 0, namesOffset, 17, 0, 0, 1, 0)
	path := filepath.Join(t.TempDir(), "test-ios.bin")
	if err := os.WriteFile(path, image, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func newAdapter(t *testing.T) *Adapter {
	t.Helper()
	a := &Adapter{}
	t.Cleanup(func() {
		if closeErr := a.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	return a
}

func TestCreateRouter(t *testing.T) {
	a := newAdapter(t)
	ctx := context.Background()
	image := testImage(t)
	cfg := &RuntimeConfig{Config: Config{
		Config: emulator.Config{NodeConfig: virt.NodeConfig{
			ID: "router-1", Name: "creation-test", Image: image, MemoryMB: 256,
		}},
		Platform: PlatformConfig{
			Name: "c7200", C7200: &C7200Config{NPE: "npe-400", Midplane: "vxr"},
		},
		InstanceID: 1, ConsolePort: availableTCPPort(t),
		EnhancedConsole: true,
		StartupConfig:   []byte("hostname CreationTest\nend\n"), PrivateConfig: []byte{},
	}}
	node, err := a.CreateRouter(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if node.ID != cfg.ID || node.State != virt.NodeStopped || node.Console.Port != cfg.ConsolePort ||
		node.Console.Type != virt.ConsoleTelnet {
		t.Fatalf("unexpected node: %+v", node)
	}
	router := a.Routers[cfg.ID]
	if !router.EnhancedConsole {
		t.Fatal("enhanced console preference was not retained")
	}
	if state, stateErr := a.State(ctx, cfg.ID); stateErr != nil || state != virt.NodeStopped {
		t.Fatalf("router must remain stopped: state=%v error=%v", state, stateErr)
	}
	startup, _, err := router.Machine.ReadConfig()
	if err != nil || !bytes.Equal(startup, cfg.StartupConfig) {
		t.Fatalf("startup configuration was not applied: data=%q error=%v", startup, err)
	}
	if _, err = a.CreateRouter(ctx, cfg); !errors.Is(err, errs.ErrDuplicate) {
		t.Fatalf("duplicate ID: %v", err)
	}
	if err = a.Delete(ctx, cfg.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = a.CreateRouter(ctx, cfg); err != nil {
		t.Fatalf("retry must reuse the name and console port after delete: %v", err)
	}
	if err = a.Delete(ctx, cfg.ID); err != nil {
		t.Fatal(err)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = a.CreateRouter(canceled, cfg); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation cause was lost: %v", err)
	}
	missing := *cfg
	missing.Image = filepath.Join(t.TempDir(), "missing.bin")
	if _, err = a.CreateRouter(ctx, &missing); !errors.Is(err, errs.ErrCreate) || len(a.Routers) != 0 {
		t.Fatalf("missing image: %v", err)
	}
	t.Run("stored-state", func(t *testing.T) { testStoredState(t, a, image) })
}

// Hardware the native core does not model yet is reported as unsupported,
// never accepted and ignored; modeled hardware creates a stopped router.
func TestNativeHardwareSupport(t *testing.T) {
	a := newAdapter(t)
	ctx := context.Background()
	image := testImage(t)
	instance := int32(10)
	base := func(id string, platform PlatformConfig) *RuntimeConfig {
		instance++
		return &RuntimeConfig{Config: Config{
			Config: emulator.Config{NodeConfig: virt.NodeConfig{
				ID: id, Name: id, Image: image, MemoryMB: 128,
			}},
			Platform: platform, InstanceID: instance,
		}}
	}
	ethernet := base("ethernet", PlatformConfig{Name: "c7200"})
	ethernet.Cards = []Card{{Slot: 1, Name: "PA-FE-TX"}}
	ethernet.Interfaces = []Interface{{
		ID: "eth0", Slot: 1, Port: 0,
		UDP: UDPConfig{LocalPort: availableUDPPort(t), Remote: netip.MustParseAddrPort("127.0.0.1:24001")},
	}}
	mac := base("mac", PlatformConfig{Name: "c7200", MAC: &[6]byte{0x02, 0, 0, 0, 0, 1}})
	platforms := []string{"c1700", "c2600", "c2691", "c3600", "c3725", "c3745"}
	configs := make([]*RuntimeConfig, 0, 2+len(platforms))
	configs = append(configs, ethernet, mac)
	for _, platform := range platforms {
		configs = append(configs, base(platform, PlatformConfig{Name: platform}))
	}
	for _, cfg := range configs {
		t.Run(cfg.ID, func(t *testing.T) {
			_, err := a.CreateRouter(ctx, cfg)
			if errors.Is(err, errs.ErrUnsupported) {
				t.Skipf("not modeled by the native core yet: %v", err)
			}
			if err != nil {
				t.Fatal(err)
			}
			if deleteErr := a.Delete(ctx, cfg.ID); deleteErr != nil {
				t.Fatal(deleteErr)
			}
		})
	}
}

func availableUDPPort(t *testing.T) uint16 {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	address, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		t.Fatal("UDP listener returned an unexpected address type")
	}
	port := address.AddrPort().Port()
	if closeErr := conn.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	return port
}

func availableTCPPort(t *testing.T) uint16 {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatal("TCP listener returned an unexpected address type")
	}
	port := address.AddrPort().Port()
	if closeErr := listener.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	return port
}
