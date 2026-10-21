# Runtime CLI scaffold

The shared Cobra command is available through `tethux runtime` or the
standalone entry point:

```bash
mise run run:runtime
mise exec -- go run -tags debug ./cmd/tethux runtime --help
```

Serving and peer connections are not implemented yet.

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
state directories, or open sockets. Copy `examples/distributed/runtime-a/config.toml`
and `examples/distributed/runtime-b/config.toml` to their respective instance
directories under `data/` for local use.

The offline authentication commands create a CA, generate runtime keys and
CSRs, and issue runtime certificates:

```bash
tethux pki init --dir ./pki
tethux runtime init --id runtime-a --dir ./runtime-a
tethux pki issue ./runtime-a/identity.csr --id runtime-a --ca-dir ./pki --out ./runtime-a/identity.crt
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
creates only `identity.key` and `identity.csr`; configuration and listeners are
not implemented yet.

The protobuf tooling follows the local gns3util setup, using pinned mise tools
and local Buf plugins:

```bash
mise install
mise run fmt:proto
mise run lint:proto
mise run proto
```

Edit `runtime/proto/runtime.proto` and regenerate the checked-in Go and DRPC
bindings in `runtime/pb`. The message payloads are placeholders; the generated
interfaces do not implement the runtime service.
