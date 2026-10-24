# Command packages

`cmd/tethux` builds the multicall CLI with `bridge`, `virt`, `topology`, `runtime`, and `pki`
subcommands. Invoking it through a symlink named `bridge` or `virt` dispatches
to that component. Nix and CI build this entrypoint.

```bash
mise exec -- go build -tags debug -o ./tethux ./cmd/tethux
./tethux --help
```

The component packages define the shared Cobra commands:

- [`bridge`](bridge/README.md): Ethernet ports, switches, and namespace attachments.
- [`topology`](topology/README.md): TOML and Lua graphs across local providers.
- [`virt`](virt/README.md): container, libvirt, and Dynamips management and tests.
- [`runtime`](runtime/README.md): instance initialization, config validation,
  authenticated serving/status, topology apply/listing, Shitnet exec/console, and protobuf tooling.
- `pki`: offline CA initialization and runtime CSR signing, described in the runtime guide.

For focused deployments, `cmd/bridge/main`, `cmd/virt/main`, and `cmd/runtime/main` build standalone
binaries using the same command constructors:

```bash
mise exec -- go build -o tethux-bridge ./cmd/bridge/main
mise exec -- go build -o tethux-virt ./cmd/virt/main
mise exec -- go build -o tethux-runtime ./cmd/runtime/main
```

Build-time native dependencies are described in the [root README](../README.md#quick-start).
