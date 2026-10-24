# Runtime CLI

The shared Cobra command is available through `tethux runtime` or the
standalone entry point:

```nu
mise run run:runtime
mise exec -- go run -tags debug ./cmd/tethux runtime --help
```

The runtime serves DRPC over mTLS on its configured Unix or TCP listener.

Each instance has its own `config.toml` beside its identity files:

```toml
id = "runtime-a"
listen = "runtime.sock"

[peers]
runtime-b = "../runtime-b/runtime.sock"
```

Addresses infer their transport: paths use Unix sockets, and `host:port` uses
TCP. Explicit `unix:` and `tcp:` prefixes are optional. TCP IPv6 addresses
use brackets, for example `[::1]:8401`. Paths resolve relative to the config
directory. The default files are `identity.crt`, `identity.key`, and `ca.crt`;
state belongs in `state/` beside them. Peer names are expected certificate IDs.
Unknown TOML fields, invalid IDs, self-peers, and invalid addresses are rejected.

Validate a config and inspect its resolved endpoints and paths:

```sh
mise exec -- go run ./cmd/runtime/main config --config ./data/runtime-a/config.toml
```

This command reads only the TOML config. It does not load certificates, create
state directories, or open sockets. After initializing the instances, copy the
example configs once from the repository root:

```nu
cp examples/distributed/runtime-a/config.toml data/runtime-a/config.toml
cp examples/distributed/runtime-b/config.toml data/runtime-b/config.toml
```

Keep the serve command running in its own terminal. Client commands do not
start the target runtime; `connection refused` means no listener is accepting
connections at its configured address.

Start an instance and query it using another instance's identity:

```sh
mise exec -- go run ./cmd/tethux runtime serve --config ./data/runtime-a/config.toml
```

In another terminal:

```sh
mise exec -- go run ./cmd/tethux runtime status runtime-a --config ./data/runtime-b/config.toml
```

The status command prints JSON containing the authenticated peer's ID, bound
listener, and configured peer IDs. The peer list describes configuration, not
live connections or reachability. Start runtime B with
its own config to query it in the reverse direction. Each server accepts only
CA-verified identities listed in its `[peers]` table. The local certificate must
match the configured ID and allow both client and server authentication.
Clients verify the expected peer ID independently of its address. Status uses
a five-second timeout, adjustable with `--timeout`.

Apply a TOML topology to a runtime:

```sh
mise exec -- go run ./cmd/tethux runtime apply runtime-a topology/examples/shitnet-pair.toml --config ./data/runtime-b/config.toml
```

This first version supports local Dynamips and Shitnet nodes. It returns the
topology ID and started node IDs. Existing topology IDs are rejected rather
than replaced. Router image paths refer to files on the target runtime host;
use absolute paths. Runtime-owned router state stays under `state/routers/`.
The serve process uses `state/` as its working directory so Dynamips-generated
logs and lookup tables also stay inside the instance's data directory.
Topologies remain running after the client exits and are stopped when the
runtime shuts down. Definitions are held in memory and are not restored on
restart yet. List the runtime's topology registry with:

```sh
mise exec -- go run ./cmd/tethux runtime topologies runtime-a --config ./data/runtime-b/config.toml
```

The response includes topology IDs, declared node IDs, and whether cleanup is
pending after a failed operation. It is sorted by topology ID.

Run commands on a live Shitnet node using the topology and node IDs:

```nu
mise exec -- go run ./cmd/tethux runtime exec runtime-a shitnet-pair a --config ./data/runtime-b/config.toml -- show
mise exec -- go run ./cmd/tethux runtime exec runtime-a shitnet-pair a --config ./data/runtime-b/config.toml -- ping -c 3 10.77.0.2
mise exec -- go run ./cmd/tethux runtime exec runtime-a shitnet-pair a --config ./data/runtime-b/config.toml -- arp
```

For a prompt with line editing and in-memory history:

```nu
mise exec -- go run ./cmd/tethux runtime console runtime-a shitnet-pair a --config ./data/runtime-b/config.toml
```

Enter commands at `shitnet-pair/a>`. Ctrl+C cancels a running command; `exit`,
`quit`, or Ctrl+D detaches while the topology remains running. Each command
uses the same live node, including its learned ARP entries.

`exec` streams output over authenticated DRPC from the existing live endpoint.
Commands include `show`, `arp`, `arp <ipv4>`, `ping [-c N] <ipv4>`, and `help`.
These are Shitnet networking commands. Dynamips console attachment is not yet
exposed by this command. Each stream executes one command; closing it leaves
the node and its learned ARP table running. Ctrl+C cancels the command.
The default command timeout is one minute, adjustable with `--timeout` before
`--`. One ping may run per node at a time. Unanswered pings wait until canceled
or the command timeout expires.

Ctrl+C stops the server and releases its Unix socket. Existing socket paths
are never removed before binding, so a second process cannot replace an active
listener. After an unclean exit, remove a stale socket only after confirming
that its owning runtime has stopped.

The offline authentication commands create a CA, generate runtime keys and
CSRs, and issue runtime certificates:

```nu
mise exec -- go run ./cmd/tethux pki init --dir ./data/pki
mise exec -- go run ./cmd/tethux runtime init --id runtime-a --dir ./data/runtime-a
mise exec -- go run ./cmd/tethux runtime init --id runtime-b --dir ./data/runtime-b
mise exec -- go run ./cmd/tethux pki issue ./data/runtime-a/identity.csr --id runtime-a --ca-dir ./data/pki --out ./data/runtime-a/identity.crt
mise exec -- go run ./cmd/tethux pki issue ./data/runtime-b/identity.csr --id runtime-b --ca-dir ./data/pki --out ./data/runtime-b/identity.crt
cp data/pki/ca.crt data/runtime-a/ca.crt
cp data/pki/ca.crt data/runtime-b/ca.crt
```

Keep the CA private key on the operator's machine. Generate each runtime's private key
and CSR on its host, then transfer only the CSR for signing. Return the issued
`identity.crt` and public `ca.crt` to the runtime directory. Initialization
and issuance refuse to overwrite existing files and remove files created by
a failed operation.

Runtime IDs are lowercase DNS names such as `runtime-a`. The operator's `--id`
selects the issued identity, independently of the CSR's requested names. Issued
certificates permit client and server authentication and expire after 30 days
or when the CA expires, whichever comes first. Runtime initialization currently
creates only `identity.key` and `identity.csr`; write its config and copy the
issued certificate and public CA certificate into that directory before serving.

The protobuf tooling follows the local gns3util setup, using pinned mise tools
and local Buf plugins:

```nu
mise install
mise run fmt:proto
mise run lint:proto
mise run proto
```

Edit `runtime/proto/runtime.proto` and regenerate the checked-in Go and DRPC
bindings in `runtime/pb`. Status, apply, topology listing, and Shitnet command
streaming are implemented; link preparation and deletion remain placeholders.

Run the local runtime CI checks with:

```nu
mise run test:runtime
```

This builds the CLI and checks real native Shitnet networking, authenticated
RPC, exec/console commands, cancellation, and cleanup under the race detector.
It also starts two real runtime processes through the CLI and verifies
bidirectional Shitnet ping, PTY console editing/history, Ctrl+C cancellation,
Ctrl+D/exit, reattachment, and graceful process cleanup.
Test certificates and topology state use temporary directories. No existing
`data/` setup, root privileges, or remote hosts are required. `mise run check`
includes the same checks together with the full repository gate.
