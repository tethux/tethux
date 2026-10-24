# Shitnet endpoints

The adapter runs the published Shitnet native stack over the existing UDP
Ethernet transport. Each endpoint owns one IPv4 address, one unicast MAC, and
one link. No VM, TAP, root privileges, or persistent disk is required.

`CreateEndpoint` allocates a stopped stack. `Start` binds its UDP socket and
starts packet processing; `Stop` closes the socket and joins its worker.
`Restart` retains addresses and learned ARP entries. `Delete` releases the
native stack. State, list, reload, and categorized errors follow the common
provider contract. Pause and resume are explicitly unsupported.

The provider owns stack allocation, Ethernet transport, and lifecycle.
`Console` borrows Shitnet command access from a running endpoint. The existing
packet owner services commands, timers, and native events, with one event/TX
drain. Stopping the endpoint closes command access; restarting creates a new
controller while retaining the stack and ARP table. Adapter calls must be
externally serialized.

On Linux amd64, the published Go module bundles its native archive and headers.
Build with cgo enabled and a C compiler and C++ runtime development files;
no separate Shitnet installation is required. Other platforms use the installed
native `shitnet` pkg-config package. The `shitnet_local` build tag selects that
installed package explicitly for native development.

Run the [two-endpoint topology](../../../topology/examples/shitnet-pair.toml):

```bash
nix develop -c go run ./cmd/tethux topology run topology/examples/shitnet-pair.toml
```

The [runtime CLI](../../../cmd/runtime/README.md) can also apply this topology
over authenticated DRPC and keep it running after the client exits. Its
`runtime exec` command streams networking commands against the live endpoint.
