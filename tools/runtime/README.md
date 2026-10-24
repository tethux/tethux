# Runtime topology integration

Run the rootless runtime-owned topology check on this laptop:

```nu
mise run test:runtime
```

This builds the CLI, runs the focused ownership/authentication race tests, and
executes `testing/topology-smoke`. The driver uses the real CLI to initialize
an offline CA, sign two identities, start two runtime processes, authenticate
both directions, apply/list the Shitnet pair on A, ping both ways through
`runtime exec`, cancel a command, test the real console in a PTY, and stop both
runtimes. It verifies control sockets disappear and the topology's UDP ports
can be bound again. Identities, logs, configs, and state are temporary; existing
`data/` instances are untouched. Failed runtime processes include their logs. The PTY check exercises Backspace,
command history, streamed ping, Ctrl+C cancellation, ARP, Ctrl+D, and reattachment;
a console hang, failed ping, or unsuccessful process exit fails the check.

The endpoints currently live on runtime A. Runtime B is the control peer;
this does not claim to test a distributed Ethernet link. That feature follows
in the next change. The existing physical cross-host container test remains
separate until runtime-to-runtime links and container execution are available.

`mise run test:dynamips` also uses runtime serve/apply for its real IOS topology
phase, using the same bootstrap/process helper. It requires a local IOS image
but no remote hosts or root privileges. Its provider lifecycle checks remain
native because the runtime API does not expose those operations yet.
