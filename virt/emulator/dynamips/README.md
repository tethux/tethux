# Dynamips provider

`dynamips.Adapter` implements the common workload lifecycle and typed router
creation through the `github.com/tethux/dynamips-downgrade` machine API. Each
router owns one independent native machine running on its own worker thread;
there is no process-wide runtime. Calls must be externally serialized.

Supported families are `c1700`, `c2600`, `c2691`, `c3600`, `c3725`, `c3745`, and
`c7200`. `Config` selects a local IOS image, RAM, platform, chassis, MAC, cards,
UDP-linked card ports, and a Telnet console port, and maps them onto one
native configuration. Hardware the native core does not model yet fails with
`errs.ErrUnsupported` instead of being ignored. Today the core runs the C7200
(C7200-IO-FE in slot 0, PA-FE-TX in slots 1–6, a UDP link on port 0 of each)
and the C3620, C3640 and C3660 without network modules; the two-router
`topology/examples/dynamips-pair.toml` pings over its UDP link.

Construct a `Manager` from a storage manager. `Manager.Create` prepares an
exclusive writable directory and creates a stopped router. Start it through
`Adapter.Start`; state, reload, list, stop, suspend, resume, restart, and delete
use the common provider API. Errors preserve categories and causes in the
`errs` package.

`Manager.Delete` closes the native machine before releasing its storage lease.
The native `nvram` (IOS NVRAM filesystem) and `bootflash` files stay in the
prepared directory, so `write memory` survives deletion and restarts. Nil
startup and private configs reopen saved NVRAM; non-nil values explicitly
provision it. Retain returned resources when creation reports incomplete
cleanup or release, then retry deletion.

The enhanced console uses the native library's exported console client. It
provides local editing and history; automation can use the same TCP endpoint.
Building needs the `dynamips-native` pkg-config package from
`mise run build:native` in the Dynamips checkout:

```sh
export PKG_CONFIG_PATH=/path/to/dynamips-downgrade/build/install/lib/pkgconfig
```

See the [CLI guide](../../../cmd/virt/README.md#dynamips-routers),
[topology example](../../../topology/examples/dynamips-pair.toml), and
[real IOS CI suite](../../../tools/ci/README.md#dynamips-integration).
