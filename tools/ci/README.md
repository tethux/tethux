# Tethux CI command

`tools/ci` is the single operator-facing command for repository checks,
privileged integration suites, remote test hosts, and Test Archive Format
artifacts. Its workflow engine remains private in `internal/ci`.

```console
go run ./tools/ci help
```

## Repository tasks

The Go command owns the monorepo quality gates:

```console
go run ./tools/ci task format
go run ./tools/ci task lint
go run ./tools/ci task lint-architecture
go run ./tools/ci task test
go run ./tools/ci task test-runtime
go run ./tools/ci task build
go run ./tools/ci task check
```

The matching `mise run fmt`, `lint`, `test`, `build`, and `check` tasks are
short aliases. Add repository-wide behavior to `repository.go`, not to
`mise.toml`.

The lint gate runs the pinned repolint release against `.repolint.toml` and
`.repolint-architecture.toml` before golangci-lint. Architecture checks require
all six configured policy rules to remain enabled and nonempty in scope;
unknown required rules also fail. `mise run lint:architecture` selects only
that step. Local checks, GitHub Actions, and Dagger share these declarations,
so normal CI needs no sibling repolint checkout.

The complete gate also checks protobuf formatting and lint, builds the standalone
runtime binary, and runs the runtime/Shitnet integration tests under the race
detector. `mise run test:runtime` selects that focused build-and-test path.
The race tests cover native ownership and authentication. The topology driver
then runs the actual CLI end to end: CA initialization and CSR signing, two
independent `runtime serve` processes with separate state, mutual authenticated
status, apply/listing, bidirectional ping through `runtime exec`, console
reattachment, command cancellation, and SIGINT socket/UDP cleanup. Test-owned
runtime logs are included on process failure. No VPN, root privileges,
containers, or IOS image are needed. The nodes currently share runtime A;
runtime B is its authenticated control peer. Runtime-to-runtime Ethernet links
are a separate next change.

The console check uses a real PTY, including Backspace, history, streamed ping,
Ctrl+C cancellation, ARP, Ctrl+D, and reattachment. See the
[runtime integration driver](../runtime/README.md).

The same `task check` declaration runs locally, in GitHub Actions, and through
`dagger call normal --source=.`. The Nix CI shell supplies Buf as well as Go and
native development dependencies. The shell clears inherited Go toolchain paths
so a mise-managed compiler cannot override Nix's compiler. Dagger tests a source
snapshot without VCS metadata or local `data/` credentials. To reproduce GitHub
Actions locally:

```nu
nix develop .#ci -c mise run check
```

## Dagger and SigNoz

Dagger is the privileged integration boundary. GitHub Actions runs ordinary
repository checks directly on Blacksmith. The Go CLI remains useful locally and
on test hosts, while Woodpecker calls the hardware workflows through traced
Dagger functions:

```console
dagger call normal --source=.
dagger call laptop-100 --source=. \
  --ssh-key=file:$HOME/.ssh/id_rsa \
  --known-hosts=file:$HOME/.ssh/known_hosts
```

Point Dagger at SigNoz with the standard OTLP variables. Self-hosted SigNoz
accepts gRPC on port 4317 without a token:

```console
export OTEL_EXPORTER_OTLP_ENDPOINT=http://nas:4317
export OTEL_EXPORTER_OTLP_PROTOCOL=grpc
export OTEL_EXPORTER_OTLP_INSECURE=true
```

Woodpecker only schedules the physical-host functions. Their steps, output,
failures, and timings are inspected in SigNoz; there is no separate ingestion
database or CI viewer. The Dagger engine resolves Docker Hub images through the
NAS registry configured in `.config/dagger/engine.json`.

## Workflows

Run ordinary checks locally:

```console
go run ./tools/ci run normal --archive
```

Run all privileged integration suites on a disposable local lab host:

```console
go run ./tools/ci laptop --runtime podman
```

Run the same laptop workflow remotely. The remote `ci` user needs
non-interactive sudo as configured by the NixOS test-host module.

```console
go run ./tools/ci run remote-laptop \
  --host ci@10.0.0.78 \
  --runtime podman \
  --archive
```

Available workflow names are `normal`, `laptop`, `local`, `remote-laptop`,
`remote-dynamips`, `remote-mixed`, `cross-laptop`, `provider`, `topology`, `bridge`, `libvirt`,
`dynamips`, and `mixed`.

The Docker laptop runs the Lua chain and TOML pair on Docker, Podman, and
containerd. The Podman laptop runs those graphs on Podman. Cross-laptop CI
keeps the managed container link test until distributed topology execution exists.
The cross-laptop workflow stages this checkout and builds the CLI in the Nix
integration shell on both hosts. It never substitutes their installed `tethux` binaries. Both
endpoints stay alive in a stdin-controlled probe session until both directions
have received three ICMP replies; EOF then joins cleanup. The endpoint adds
`NET_ADMIN` and `NET_RAW` for its interface and ICMP operations. Artifacts
include the actual ping output, and nonzero exec status fails the probe.

```nu
nix develop .#ci -c go run ./tools/ci run cross-laptop --host-a ci@10.0.0.100 --host-b ci@10.0.0.78 --archive
```

Remote source staging excludes local credentials, caches, and build artifacts.
Provider lifecycle tests also run a command that exits with status 7 and verify
the typed exit error and preserved stdout/stderr for every provider.


The laptop workflow also boots three Alpine domains through libvirt. Two
isolated host bridges force endpoint traffic through the middle Alpine domain,
which runs as an Ethernet switch; the test passes only after endpoint A reports
a successful ping of endpoint B over its serial console. Test hosts receive the
pinned Alpine image through `TETHUX_LIBVIRT_IMAGE`. The `integration` Nix shell
sets that variable directly, including for non-interactive SSH runs, and provides
libvirt, QEMU, and xorriso. A manual image override remains supported.
Tiny Cloud seed images are attached as read-only CD-ROM media. The test-host
module admits bridged IPv4 traffic from the suite's short-lived `tx*` devices
through NixOS's reverse-path filter while leaving the filter enabled globally.

## Bridge integration

The `bridge` group is the supported entrypoint for the private drivers under
`tools/bridge`:

```console
go run ./tools/ci bridge list
go run ./tools/ci bridge test --archive
go run ./tools/ci bridge topology --runtime podman --n 4
go run ./tools/ci bridge all --runtime podman
```

The container topology driver uses `topology/local`, shared with
`tethux topology run`, and checks pings in both directions through the generated
chain and TOML pair. The embedded `chain.lua` script generates nodes, ports,
links, and guest setup, and `pair.toml` supplies the declarative test topology.
The Go driver handles execution and connectivity checks. Normal CI also
executes the Lua pair, ring, and chain tests and TOML pair test without starting containers.
Container and bridge lifecycle handling uses the shared runner.

These workflows create real network interfaces and containers. CI uses
passwordless `sudo -n`; interactive local runs print a copyable `sudo` command
instead of prompting unexpectedly.

## Archives and hosts

```console
go run ./tools/ci archive inventory --host nas
go run ./tools/ci host discover --subnet 10.0.0
go run ./tools/ci host audit --host ci@10.0.0.100
```

See [`nix/test-archive/README.md`](../../nix/test-archive/README.md) for the
archive contract and [`nix/README.md`](../../nix/README.md) for test-host
installation, privilege, and recovery details.

## Dynamips integration

The Go module and native library use Dynamips v0.2.28. The Nix integration
shell supplies the matching native release and exposes `dynamips-bindings` through
pkg-config. Outside Nix, install the matching [native release](../../README.md)
before running the suite. No sibling checkout is required. IOS images remain
local fixtures and are not included in source archives. When switching native
installations, use a fresh `GOCACHE` so cgo relinks the native archives.

```bash
TETHUX_DYNAMIPS_IMAGE=/absolute/path/to/c7200.bin mise run test:dynamips
mise exec -- go run ./tools/ci run remote-dynamips --host ci@10.0.0.100 --archive
mise exec -- go run ./tools/ci run remote-dynamips --host ci@10.0.0.78 --archive
```

The remote default image is
`~/.local/share/tethux/images/cisco/c7200-a3jk9s-mz.124-25g.bin`. The suite
starts a runtime through the real CLI and applies the two-router example,
checks bidirectional IOS
pings, suspend/resume/restart/stop, saved NVRAM, and signal cleanup. It is also
included in the laptop workflow. The runtime topology phase uses the same
bootstrap/process helper as the rootless Shitnet check. Direct provider checks
remain for pause/resume/restart/NVRAM operations not yet exposed by runtime RPC.
Routers use temporary leased directories
that are removed after the test.

## All-provider integration

Both laptops run [provider-matrix.toml](../../topology/examples/provider-matrix.toml):
IOS → Docker → Podman → containerd → Alpine/libvirt → Shitnet. Each intermediate
workload forwards Ethernet between two isolated links. The driver checks all six
providers are running, bidirectional ICMP, loss of connectivity while the guest is
suspended, recovery on resume and Shitnet restart, and CLI shutdown on SIGINT.
No provider is skipped or replaced when unavailable. Output is captured as JSONL.

```bash
mise run test:mixed
mise exec -- go run ./tools/ci run remote-mixed --host ci@10.0.0.100 --archive
mise exec -- go run ./tools/ci run remote-mixed --host ci@10.0.0.78 --archive
```

The integration shell supplies Shitnet's native pkg-config library, Alpine,
QEMU, and xorriso. IOS remains an operator-owned local fixture selected by
`TETHUX_DYNAMIPS_IMAGE`; its path is resolved before sudo. The test creates a
Tiny Cloud seed ISO that bridges `eth0` and `eth1` inside the guest. Domain overlays,
interfaces, sockets, containers, and temporary fixture files are released after
both API and CLI phases. Router state uses the test's temporary storage root.
