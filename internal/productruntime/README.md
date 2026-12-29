# Product runtime supervisor

This package is the first IDIOS-side runtime-supervision slice for Phase 1 of
the integrated product roadmap.

## Implemented here

- Restrict runtime identities to the independently owned Shelf and Viraz products.
- Connect/start once per product/profile through an injected Connector.
- Share concurrent local acquisitions and one remote host lease.
- Validate product identity, profile identity, contract compatibility, build
  metadata, and the capabilities required by the caller.
- Check readiness and renew active leases using the 10-second heartbeat cadence
  and 30-second fail-safe lease TTL.
- Release the remote lease on the final local handle and close only the IPC
  connection. The product owner remains responsible for its five-minute idle
  process shutdown.
- Isolate unavailable or incompatible product states so one product failure
  does not disable the other.

The package uses a fake Connector/Runtime in its tests. It is not wired into the
IDIOS server composition root yet.

## Not implemented by this package

- Windows named-pipe transport or Unix-domain-socket transport.
- OS peer authentication, socket/pipe ACLs, atomic cross-process profile locks,
  runtime process discovery, or process launching.
- The concrete product descriptor/RPC codec and streaming API adapters.
- Same-origin browser routes, product UI assets, migration or backup flows.

A production Connector must use only the private OS IPC transports defined in
the Product Integration Contract. It must authenticate the peer, atomically
attach to an existing standalone runtime or start one only when absent, and
must never fall back to TCP or start a second writable runtime for a profile.
Its Runtime.Close method closes the host's IPC connection only; it must not
terminate a process that may be serving the standalone product UI.

Do not enable real Nodecode turns or host automation as a result of this
supervisor package. Viraz platform isolation gates remain independent and
mandatory.
