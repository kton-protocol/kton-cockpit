# Security

## Reporting

Please report suspected vulnerabilities **privately**, not as a public issue:

- Use GitHub's private vulnerability reporting: **Security → Report a vulnerability** on the
  `kton-protocol/kton-cockpit` repository.

This project is about whether a record can be trusted, and a report that describes how to forge one
is more useful to an attacker than to anyone else until there is a fix.

A useful report says what you did, what the cockpit reported, and what it should have reported. If
you have a record that demonstrates it, the foton or claim id is worth more than a description.

This is a small project with no on-call rotation. You will get an acknowledgement as soon as
someone reads it, and an honest estimate rather than a promised window. If a report turns out to be
a documented limit rather than a defect, you will be told which limit and where it is written down
— several of the interesting cases below are exactly that.

## The stance: traceability by keys, not access control

The cockpit and kton have no tokens, guards or guarded modes. Nothing they serve asks a caller for a
credential. What they give is that what a key signed is traceable to that key, and a reader checks it
against the public keys the repository trusts (SPEC §9.1).

Who may call a local service (asif's dispatcher, `cockpit show`, the index daemon) and who may edit the
trust files (`.kton/keys/<tier>/` and `.kton/cockpit.config.json`) is the operator's fence: OS user
separation, a container, the git host's branch protection and review. It is not the cockpit's (SPEC §13).
A push uses the git host's own credentials; that is the host's access control, passed through.

So "a local process could call the dispatcher" or "someone with push access changed a tier" is not a
vulnerability in this project. A record reported as signed by a key that did not sign it is.

## What the cockpit is responsible for

The cockpit runs no cryptography of its own. Signing, canonicalisation, identity and the registry
are the kton kernel's; the cockpit links the kernels (`kton.dev/plankton`, `kton.dev/nekton`,
`kton.dev/kton`) as Go libraries and calls them for every mutation and query. A flaw in
signature verification, canonical form, or the record format is a **kton** issue — report those to
that project.

What is this project's responsibility:

- **The binding.** Acting against a repository other than the configured one, in either mode
  (SPEC §5). The whole project exists for this.
- **Verified, not declared.** Any way to get a record reported as trusted whose signature does not
  verify against a configured key, or to influence the reported trust tier from inside the record
  (SPEC §9.1).
- **The claim ceiling.** A claim registered outside `claims.allowedTemplates`, or a `reproduces`
  level the caller chose rather than the cockpit computed (SPEC §8).
- **The path denylist.** Getting `publish` to commit a signing key, or to write outside the
  repository (SPEC §7.3).
- **Carried evidence.** A certificate reported as `verified` that does not belong to the key that
  actually signed the record, or that chains to a root the repository did not configure
  (SPEC §11.2).
- **Container isolation.** Escaping the execution sandbox, or reaching the trust base or signing
  keys from inside it (SPEC §10.2).
- **Redaction.** Content from an excluded record reaching the caller by any route (SPEC §9.2).

## Known limits — documented, not defects

These are stated in the spec with their reasoning. A report about one of them is welcome as a
design discussion, but it is not a vulnerability:

- **A duplicated clone passes git mode**, and two directories whose paths both look right pass
  local mode. Neither mode catches everything, and SPEC §5.4 says which one misses what.
- **`cmd`, `environment` and the *selection* of inputs are signer statements, not proofs.** Hashes
  are computed from bytes and are checkable; that a given command produced them is attested
  (SPEC §7.2).
- **A verdict about carried evidence does not travel.** It is a property of the reading, not of the
  record, and a peer re-evaluates against its own roots (SPEC §11.2).
- **A stored transparency-log entry is not re-checked on read.** It was verified when attached and
  never again; its presence is not evidence that anyone checked it (SPEC §14.1).
- **Anchoring publishes the record, permanently.** The whole envelope goes to the log — the
  command, every path and hash, the repository name. That is disclosure by design, it is off by
  default, and it cannot be undone (SPEC §11.3).
- **The configuration and the tier folders are trusted.** The trusted keys of a tier are the `*.pub`
  files in `.kton/keys/<tier>/`; `.kton/cockpit.config.json` names the tiers and the allowed templates.
  Nothing signs either. Anyone who can push to the repository can add a key to a tier (a copied file
  counts the same as `trust add`) or change the templates, and the change shows only in git history.
  Protect both with the git host's branch protection and review; the cockpit cannot and does not police
  them (SPEC §5.6).
- **A claim's time is the signer's clock.** `when` is checked for its format only, git commit times are
  not used, and a carried timestamp token is reported *carried*, not checked. Only an anchor gives a
  time someone else vouches for (SPEC §8.6, SPEC §11.3).
- **No key revocation or rotation.** There is no mechanism for either. Removing a key from a tier drops
  trust in everything it ever signed, past records included. Signed key claims that could date or revoke
  a key (ADR-013, section 5) are designed, not built.
- **asif's dispatcher signs a run of a configured tool for any caller that reaches it.** Over a
  loopback port any local user can call it, and a secret the tool mounts (a licence) is readable by code the caller's inputs carry
  (SPEC §10.4).

## Keys

Private signing keys are kept outside the repository (by default in
`~/.kton-keys`, or `$KTON_KEYS`) and named by the checkout's own `.kton/local/identity.json`, which is never
shared. The cockpit refuses an identity that names a key inside the repository, `keygen` refuses to write
one there, a private key in a tier folder is refused, `publish` refuses any path matching `*.key`
regardless of location, and `material.attach` refuses one too (SPEC §5.6, SPEC §7.3, SPEC §11.1). A key may be
protected by a passphrase (SPEC §5.7). If you find a route that commits a private key anyway, that is a
report worth sending.

**A file mode is a request the platform may decline.** A key created with 0600 lands as 0777 on a
Windows drive mounted into WSL, and on FAT/exFAT and some network mounts — so on those filesystems
every statement above about a private key being unreadable by others is false, and nothing about
the cockpit can make it true. `cockpit doctor` reports the mode it finds rather than the mode that
was asked for, because that is the only way an operator learns it. A repository moved onto such a
mount after its keys were made is announced by nobody else.

That is an environment limitation, not a defect to report — but a route by which the cockpit itself
widens a key's mode, or reports an exposed key as `[ok]`, is one.
