# Virtualization packages

`virt` defines the common lifecycle model for workloads. `virt/container`
adds OCI container configuration and implementations for Docker, Podman, and
containerd; `virt/domain` defines virtual-machine configuration, storage
preparation, and the optional serial-console contract. The
[libvirt provider](hypervisor/libvirt/README.md) connects to an externally
managed daemon and reports normalized lifecycle events.

`virt/emulator` defines emulated workloads. The
[Dynamips provider](emulator/dynamips/README.md) owns router VMs within a shared
native runtime and prepares persistent NVRAM/disks through the storage API.
[Shitnet](emulator/shitnet/README.md) runs native ARP/ICMP endpoints over UDP
Ethernet links.

```go
image := container.ParseImage("docker.io/library/alpine:3.22")
provider, err := docker.New()
info := provider.Info()
```

Import these packages beneath `github.com/tethux/tethux/virt`. Provider
operations require their corresponding runtime socket and may require elevated
host privileges. The command workflows are documented in
[`cmd/virt`](../cmd/virt/README.md).

API reference: [virt](https://pkg.go.dev/github.com/tethux/tethux/virt) ·
[virt/container](https://pkg.go.dev/github.com/tethux/tethux/virt/container) ·
[virt/domain](https://pkg.go.dev/github.com/tethux/tethux/virt/domain) ·
[libvirt](https://pkg.go.dev/github.com/tethux/tethux/virt/hypervisor/libvirt) ·
[Docker](https://pkg.go.dev/github.com/tethux/tethux/virt/container/docker) ·
[Podman](https://pkg.go.dev/github.com/tethux/tethux/virt/container/podman) ·
[containerd](https://pkg.go.dev/github.com/tethux/tethux/virt/container/containerd) ·
[Dynamips](https://pkg.go.dev/github.com/tethux/tethux/virt/emulator/dynamips) ·
[Shitnet](https://pkg.go.dev/github.com/tethux/tethux/virt/emulator/shitnet)

The libvirt Go binding uses cgo. Building applications that import the provider
requires libvirt headers and `pkg-config`; running it also requires access to a
libvirt daemon. The provider does not start or configure that daemon.

Container exec operations preserve stdout/stderr and return a categorized
`container/errs.ErrExecFailed` with `ExecExitError` for nonzero process exits.
Docker and Podman inspect the exec result after its output stream closes;
containerd reports the same typed status. The provider lifecycle suite verifies
this with a real command that writes both streams and exits with status 7.
