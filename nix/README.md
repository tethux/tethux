# Nix test hosts

This directory defines disposable NixOS hosts used for privileged provider,
bridge, and topology tests. Woodpecker runs on the NAS and reaches the test
hosts over SSH.

## Hosts

| Configuration | Address | Purpose |
| --- | --- | --- |
| `test-host-10-0-0-100` | `10.0.0.100` | Docker integration |
| `test-host-former-10-0-0-12` | `10.0.0.78` | Podman integration |
| `test-host-proxmox-vm-9901` | `192.168.0.107` through the configured jump host | Optional remote integration |

Discover and inspect hosts with:

```console
mise run host:discover
HOST=ci@10.0.0.100 mise run host:audit
mise run host:audit:proxmox-vm-9901
```

Installation is deliberately guarded by an explicit whole-disk path and
confirmation:

```console
go run ./tools/ci host install \
  --host ci@10.0.0.100 \
  --flake-host test-host-10-0-0-100 \
  --disk /dev/nvme0n1 \
  --yes
```

Use `--expect-size` and `--expect-virtualization` for remote or virtual targets.
The installer stops before mutation when an assertion fails.

## Tests

The everyday foundation is:

```console
mise run check
mise run test:runtime
```

Privileged suites are explicit:

```console
mise run test:host:providers
mise run test:host:libvirt
mise run test:host:topology
mise run test:mixed
RUNTIME=podman mise run test:integration:local
```

The `integration` shell supplies the pinned Alpine Tiny Cloud image through
`TETHUX_LIBVIRT_IMAGE` together with libvirt, QEMU, and xorriso. This is also
the environment used after Woodpecker copies a commit to a host over SSH, so
the libvirt suite does not depend on interactive shell initialization.
Test-host firewalls allow reverse-path-filter traffic only on the suite's
short-lived `tx*` bridges; strict filtering remains in place elsewhere.

Each test host provides a loopback OCI fixture registry. Provider tests use
those deterministic images and never silently substitute public images.

GitHub Actions runs the normal checks on Blacksmith. Woodpecker runs one NAS
integration chain for pull requests and for pushes to `master`: Docker, Podman,
then the cross-host workflow. Feature-branch pushes do not start a duplicate
physical-host run. Proxmox integration is not part of CI yet.

Both laptop workflows run the real Dynamips IOS topology suite and the
all-provider Ethernet graph: IOS, Docker, Podman, containerd,
Alpine/libvirt, and Shitnet. See [CI commands](../tools/ci/README.md#all-provider-integration)
for probe and lifecycle checks. Each host needs an unpacked C7200 image at
`~/.local/share/tethux/images/cisco/c7200-a3jk9s-mz.124-25g.bin`. Images are local
fixtures and are never uploaded with the source. Run only that suite with
`go run ./tools/ci run remote-dynamips --host ci@10.0.0.100 --archive` or the same
command targeting `ci@10.0.0.78`.

The development shells export explicit libpcap, libelf, and libnsl linker paths
through `CGO_LDFLAGS` and `LD_LIBRARY_PATH`. They supply the checksum-pinned
Dynamips v0.2.28 Linux amd64 native release and build Shitnet from the same
revision consumed by Go, exposing both through pkg-config. Linux amd64 Go
consumers use Shitnet's bundled archive by default. Dynamips source builds can
depend on compiler register allocation at its legacy JIT assembly boundary;
the package uses the verified release artifact. The CI runner preserves the
native build environment when rebuilding the multicall binary for privileged
provider tests.

## Test archives

Archive-aware runs write:

```text
/var/cache/tethux-ci/archive/<commit>/<workflow>/<uuidv7>.tar.zst
```

Archives are opt-in operator artifacts. Set `TETHUX_TEST_ARCHIVE_ROOT` when a
run needs durable exact bytes; ordinary CI uses Dagger traces instead.

The writer first creates `.partial`, atomically renames the validated archive,
then writes `<archive>.done` containing its SHA-256.

```console
go run ./tools/ci run normal --archive
mise run archive:nas:inventory
```

See [test-archive/README.md](test-archive/README.md) for the file contract.

## Recovery

Disk mounts use `/dev/disk/by-partlabel/disk-main-root` and
`/dev/disk/by-partlabel/disk-main-ESP`. If a test host enters emergency mode,
boot its previous NixOS generation, restore SSH, and deploy the corrected
generation.
