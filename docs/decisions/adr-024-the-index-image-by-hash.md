---
title: "The guarded index image is a kton tool package built with Nix, and the cockpit pins it by its config digest"
type: "decision"
project: "kton-cockpit"
date: 2026-12-02
status: "accepted"
tags: [architecture, index, oxigraph, security, environment, nix]
---

# ADR-024: The guarded index image, by hash

## Status

Accepted by MH (02.12.: "yes"), proposed 2026-12-02. Asked by MH (02.12.): "use first kton package to build an image, ideally build it with
nix and have a spectrum, therefore tests … as nix have a hash ident build we can use and reference. and just
reference by hash", and "I cannot make kton things to depend on scinteco things". The reuse of cockpit-runtime's guard source is discussed with kton-coordination (MH 02.12.).

## Context

The index daemon takes a bearer token (SPEC §12.4, #308). Upstream Oxigraph ignores it, so only an image with a
guard in front of the engine makes the token mean anything. The only guarded image so far is
`scinteco/qms-sparql`: private, and a scinteco product, which kton must not depend on. #318, which pinned it,
is closed; #319 gives the token neutral names (`KTON_INDEX_TOKEN_FILE`, `/run/kton-index/token`).

Every image the cockpit runs is pinned today as `oci://<registry>/<name>@sha256:<manifest digest>` (ADR-003).
A manifest digest exists only once an image is pushed to a registry, and it depends on how the layers were
compressed for that push. An image built with Nix and loaded locally has no manifest digest. It does have a
**config digest**: the digest of its config, which names its layers by their uncompressed digests. The config
digest is the same whether the image was pulled or built and loaded, and a reproducible build gives the same one
again.

`docker image inspect .Id` is **not** that digest on every engine. With Docker's classic store (ai1, Engine
29.1.3) it is the config digest; with the containerd image store (the default for new installs; checked here on
Engine 29.6.2) it is the image index or manifest digest: upstream Oxigraph's `.Id` is `sha256:7532c1f9…`, its
config digest `sha256:e3483733…` (cockpit-runtime, kton-review D3/F1). On both stores `docker save --platform
<p>` writes Docker's `manifest.json`, whose `Config` names the config digest (0.75 s for the Oxigraph image here).

The ktonpkg lane confirmed (02.12.) that this content address is the right identity: two identical Nix builds give the
same one (`r@4.5.1`, builds A and B), `docker run` accepts it locally without a registry, while a manifest digest
depends on how layers were compressed for a push, and a Nix store path is input-addressed (it names the
derivation's inputs, not the bytes). They also pointed out that ktonpkg's own `r@4.5.1` already writes
`oci://docker.io/kton/r@sha256:<config digest>`: that looks like a pullable registry reference but is not one, since
nothing is pushed and the hex is a config digest. It works only because the image is loaded from a tar and the
signed build record binds the id.

The kernel already describes the shape (plankton SPEC §6.5): an environment as `EnvData := [{ kind, ref,
locators? }]`, with `nix` as one kind, and a spectrum (Clause 10) defines an environment class by reference runs.
`EnvData` is reserved at kernel 0.1: the kernel does not read it, and this ADR only borrows its shape for a
cockpit setting. ktonpkg already builds `tool` packages with a spectrum and a Nix flake as
build record (`spectra/nonmem`). Nothing here needs a new kernel concept (PRINCIPLES.md 5).

## Decision

1. **The guarded index image is a kton tool package** (`kton-package/1`, kind `tool`), owned by this lane
   (`index-code`), with the format and its tooling from the ktonpkg lane:
   - **build:** a Nix flake with its lock: `dockerTools` around nixpkgs' `oxigraph` and a small guard written
     for kton (Apache-2.0) that answers 401 to any request without the token the file `KTON_INDEX_TOKEN_FILE`
     names. cockpit-runtime offered its guard source (stdlib Go, four tests, reviewed) for reuse; taking it into
     a kton repository under Apache-2.0 needs MH's ok, otherwise the guard is written anew. Either way it fails
     closed as the reviewed qms-sparql guard does: with a token set it refuses `serve-read-only` and
     `serve-secondary` (they would listen unguarded) and checks the first non-option argument; a token file that
     is missing, readable by others or shorter than 16 bytes stops the start; SIGTERM reaches the engine and the
     container exits 0 (stop, start and a clean write-ahead log depend on it). The image also holds
     `sh` and a minimal HTTP client (busybox `wget`) for the member frame: test tooling inside the image under test.
   - **spectrum** (members as ktonpkg's `tool` frame runs them: a command file in the package image, network
     none, writing a transcript of status line, relevant headers and body): a query with the token answers 200
     and the result; one without answers 401; an update without the token, then a query with it, answers 401 and
     an unchanged result; each fail-closed case above is a member too. Counter member (measured, not part of fulfilment): the unguarded `oxigraph` binary in
     the same image serves without the token. A normaliser in the pinned busybox drops Date, Server and timing
     headers and orders the result bindings, as the NONMEM normaliser does.
   - the signed build record carries the config digest, the tar's sha256 and the store path as outputs.
   - CI builds it twice with `nix build --rebuild` (a second plain build would only substitute the first) and
     fails if the two config digests differ; then runs the oxigraph suite against it with
     `KTON_GUARDED_INDEX_IMAGE`, on an engine with the classic store and one with the containerd store.
   - Network-none members cannot see what the guard exists for. A `-tags docker` test in the cockpit checks it
     from outside: the daemon's published port reaches only the guard; the engine's own port is not reachable.

2. **`query.image` may pin an image by its config digest**, in the shape `{kind, ref, locators}`. Only
   `query.image`: `execution.image` and the shim images are pinned into a foton's covered `envRef`, where one
   image pinned two ways would give two action keys; extending them needs its own decision on which string is
   recorded. `query.image` accepts, besides today's `oci://…@sha256:`, an explicit form whose `ref` is the config
   digest and whose `locators` say where to get it: a registry reference to pull, the
   tar by its sha256, or a flake to build and `docker load`. ktonpkg accepts the same form beside `oci://`
   (the ktonpkg lane proposes that change once this is decided), so no pin pretends to be a registry reference. Whatever was fetched, the cockpit reads its config digest from `docker save`'s `manifest.json` (on both
   stores; cached per engine `.Id`), runs it only if that equals the pin, and refuses otherwise, naming both. It
   then runs the image by the engine's `.Id` it just checked, never by the locator's tag. `daemon.json` records
   the config digest the daemon was started from.

3. **Where to get it** is a locator, not identity: the flake for anyone with Nix; for machines without Nix
   (Windows, Mac, and ai1, which has no Nix), the same image pushed to a public kton registry
   (`ghcr.io/kton-protocol/…`), checked against the same config digest. Pushing, and restarting ai1's daemons,
   need MH (outside the repo). Open for that locator: Docker Desktop shows bind mounts as 0777, which the token
   file check (0600) would refuse (the reviewed guard's open W1).

## Consequences

- kton names no scinteco image; qms-sparql can still be used by a deployment that pins it, and must read
  `KTON_INDEX_TOKEN_FILE` to stay guarded.
- A pin of `query.image` no longer depends on a registry: the hash identifies the image, the locators only fetch it.
- The cockpit gains a fetch path (build, load or pull, then compare the config digest) in a package of its own
  that only the index module imports. It does not go into `internal/container`, which the core imports
  (`cockpit/publish.go`) and which is on the ratchet's `coreMayReach`: the core does not gain it (PRINCIPLES.md 1).
- Building needs Nix and, cold, time; nixpkgs' binary cache covers Oxigraph, so only the guard layer builds.
- For the implementation (reviews of c196532): hash the config blob from the save stream and compare that, not
  its file name; `manifest.json` can hold more than one entry (ai1 wrote an untagged second one), so take the
  entry whose config or tag matches what was asked for and refuse unless exactly one does.
- A different Oxigraph version may not open an existing store; the index is a cache (PRINCIPLES.md 6), so the
  migration is rebuilding it.
- Open: whether nixpkgs' `oxigraph` is the version the index needs (today `ghcr.io/oxigraph/oxigraph@sha256:7532c1f9…`);
  if not, the flake pins Oxigraph's own release.

## Alternatives

- **Keep only registry digests and push the Nix-built image to ghcr:** works without a cockpit change, but the pin
  stays a registry's hash; a rebuild can't be checked against it unless the push is byte-reproducible.
- **Pin the tool package id and resolve the image through it:** strongest link to the spectrum, but the index
  module would then depend on the packages module to start its daemon.
- **A guard inside the cockpit** (the cockpit proxies the engine): no image to build, but the daemon would again
  answer anyone on the loopback port unless the engine itself is hidden, which upstream Oxigraph can't do.
