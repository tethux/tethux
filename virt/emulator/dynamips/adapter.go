package dynamips

import (
	native "github.com/tethux/dynamips-downgrade"

	"github.com/tethux/tethux/virt"
	"github.com/tethux/tethux/virt/emulator"
)

// Adapter creates native routers. Each router owns an independent native
// machine. Calls must be externally serialized.
type Adapter struct {
	Routers map[string]*Router
}

var _ Provider = (*Adapter)(nil)

// Info identifies the provider. Optional capabilities remain disabled.
func (a *Adapter) Info() virt.ProviderInfo {
	return virt.ProviderInfo{
		Name: "dynamips", DisplayName: "Dynamips", Kind: virt.ProviderKindEmulator,
		Capabilities: virt.Capabilities{Console: true, Pause: true},
	}
}

// Router groups the native machine owned by one router.
type Router struct {
	Node            emulator.Node
	InstanceID      int32
	EnhancedConsole bool
	StateDirectory  string
	Machine         *native.Machine
}
