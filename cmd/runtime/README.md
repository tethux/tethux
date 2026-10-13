# Runtime CLI scaffold

The shared Cobra command is available through `tethux runtime` or the
standalone entry point:

```bash
mise run run:runtime
mise exec -- go run -tags debug ./cmd/tethux runtime --help
```

Serving, configuration loading, and client commands are not implemented yet.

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
