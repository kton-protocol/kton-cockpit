# kton-cockpit — what the cockpit guarantees

### Cockpit release: v0.5.48
### Status: draft

The header names the newest cockpit release. On `main` this document also holds the rules of the changes listed
under `Unreleased` in `CHANGELOG.md`; the CHANGELOG says who decided what and when, this document keeps only
the rules.

## Foreword

This is not a protocol specification. The protocol is [kton](https://github.com/kton-protocol/kton),
and its `spec/SPEC.md` governs fotons, claims, signatures, content addressing and federation. Every
clause here sits on top of that one and adds nothing to it.

What this document specifies is a **cockpit**: the surface one party — a session — is given
onto that protocol, and what may be relied upon when a record arrives through it. A reader who wants
to know what a foton *is* should read the kton spec. A reader who wants to know what it means that
*this* cockpit produced one should read this.

## Introduction

A cockpit is a narrowing. The protocol permits a great deal; a session is given three core verbs
(`publish`, `say`, `ask`) and only the further verbs its configuration turns on (§6). So the interesting
statements here are not about capability but about **refusal** —
what the cockpit declines to do, and what it therefore does not have to be trusted about.

Two distinctions run through the whole document and are worth stating once.

**Proven versus attested.** A record's input and output *hashes* are computed by the substrate from
the bytes, so anyone holding the bytes can check them. The *command*, the *environment*, and *which
files were declared inputs at all* are statements by the signer. The signature makes the signer
accountable for them; it does not make them true. kton says the same of the command: `plankton
author` records it and never runs it.

**Checked versus configured.** The cockpit applies a configuration; it does not decide policy. Which
keys are trusted, which claim shapes are permitted, whether commands are executed — all come from a
file no verb and no MCP tool writes or exposes. Only the operator changes it: by hand, or with the
operator commands at a desk (for example `init`, `keygen`, `trust add` and `trust remove`, `config`, `federation add`
and `federation remove`, `pin`), none of which is reachable over MCP (§6). What the cockpit guarantees is
that it applies that file on every call, and refuses when it cannot.

## 1 Scope

### 1.1 In scope

- The three core verbs and any further verb (§6), their arguments, their results, and what each result may be relied
  upon to mean.
- The binding between a call and the repository it acts on.
- The trust resolution applied to every record before it is returned.
- The optional surfaces: container execution, transparency-log anchoring, publishing the graph.

### 1.2 Out of scope

- Anything the kton spec governs. This document does not restate it and MUST NOT contradict it.
- Who belongs in a trust configuration. The cockpit applies one; composing it is an operator's
  decision about their own participant.
- What a claim *means*. Templates are federated data, not protocol; the cockpit passes a name
  through and never interprets a predicate.

## 2 Normative references

- **kton SPEC** — `spec/SPEC.md` in kton-protocol/kton. Clause references below written as
  "kton §N" refer to it.
- **Model Context Protocol** — the transport the three verbs are exposed over.
- **cockpit.config.schema.json** — in this repository. Normative for the configuration's shape; this
  document is normative for its meaning.

## 3 Terms

- **participant repository** — the directory a cockpit is bound to: a registry, an identity, a
  configuration, and the work being recorded.
- **registry** — a plankton or nekton registry (`.kton/plankton/`, `.kton/nekton/`, §5.6): the records and claims,
  read and written only through the kernel. A participant repository has its own; each federation source has one.
- **store** — a registry as the kernel opens, locks and writes it ("the store refused", "a store's own lock"); a
  *copy of the store* is a repository's `.kton/` copied elsewhere. In §12.4 "the store" is the index's Oxigraph
  store instead, as said there.
- **content store** — `.kton/blobs` and `.kton/local/blobs`: bytes by hash, not a registry.
- **the binding** — the check, performed on every call, that this is the repository the
  configuration was written for.
- **trust tier** — a named set of public keys in the configuration. A record is trusted when one of
  them verifies its signature, never otherwise.
- **covered / carried** — kton §5. A covered value is part of a record's identity; a carried one is
  attached to it. The distinction decides several clauses below and is not restated.

## 4 Conventions

**MUST**, **MUST NOT**, **SHOULD** and **MAY** are used in the usual sense.

Every normative clause carries a **Checked by:** line naming the test or example that exercises it.
This is deliberate and is the reason the document is expected to stay true: a specification nothing
checks drifts from the code, which is a failure this project has already had in its own test suite
and does not intend to repeat at the level of its contract.

Where something is *not* guaranteed, it says so under **Not guaranteed:**. A guarantee without its
limit is the more dangerous half of a true statement.

**Section references.** A bare §N is a clause of *this* document. A clause of the kton protocol
specification is always written **kton §N**. The two numbering schemes collide — this document's §11
is "Carried evidence" where kton's is "Registry, resolution, and completeness", and §13 and §14
differ likewise — so the prefix is not decoration.

**Outside this document the bare form is never used.** In Go comments, commit messages and anything
sent upstream, a clause of this document is written `SPEC §N` and one of the protocol's `kton §N` —
both qualified, always. The bare form only means "this document" to a reader who is holding it, and
a request sent to the protocol's maintainers is read by someone holding the other one. That is not
hypothetical: a request from this repository cited §8.1 and §8.2 meaning the clauses below, and kton
§8.1 is *Attached verification material* while kton has no §8.2 at all.

## 5 The binding

Every tool call MUST re-resolve the configuration and re-check the binding before doing anything
else. A cockpit MUST NOT cache the verdict across calls.

The reason is the incident this project exists for: several participant registries under one parent
directory, and a session cooperating against the wrong one. Nothing failed. The records were signed,
valid, and in the wrong project.

> **Checked by:** `TestAsk_AboutExcludesAClaimThatVerifiesAgainstNoConfiguredTier` and
> `TestAsk_RefusesASelfDeclaredReproductionCount` both rewrite the configuration *between* calls and
> require the next call to act on the new one — which a cached verdict would not.

### 5.1 Locating the configuration

The configuration is `.kton/cockpit.config.json`, and it MUST be found in exactly one of two places:

1. the starting directory, or
2. the root of the git repository containing it, if there is one.

A cockpit MUST NOT search further up. An unbounded walk lets a session in a directory with no
configuration of its own bind to an ancestor's — including out of a repository it is standing in —
which is the incident above, reached by a search.

> **Checked by:** `TestConfigGuard_DoesNotBindToAnAncestorsConfig`,
> `TestConfigGuard_ResolvesFromASubdirectoryOfTheRepo`.

`COCKPIT_REPO_DIR` MAY replace the starting directory. It exists for clients that cannot set a
working directory, is set by the operator alongside the command itself, and answers only *which
repository* — never which paths within it.

> **Checked by:** `TestConfigGuard_CockpitRepoDirEnvOverridesCwd`.

### 5.2 git mode (default)

The configuration names a remote, `repo.remote`, as given: any form git takes (https, ssh, scp-like,
`file://`, a path, relative to the repository root) — a bare repository, Bitbucket and GitHub alike
([ADR-027](../docs/decisions/adr-027-a-plain-git-backend.md)). The cockpit MUST read origin's URL and
every push URL as the repository's own configuration writes them (every `remote.origin.url` entry: a fetch
reads the first, and with no pushurl a push goes to each; `remote.origin.pushurl`; before a machine's `url.<base>.insteadOf` rewrite, which is transport) and
refuse unless each names that remote. Two remotes name the same repository when host (with its port)
and path agree; scheme, user, password, a trailing `/` and `.git` are transports and ignored; a
`file://` URL or a path compares as its absolute, symlink-resolved path. With `repo.branch` set, the
cockpit MUST refuse unless that branch is checked out, with code `binding.branch-mismatch` (not `binding`)
and the branches as fields, `branch: {written, checkout}` (`checkout` is `""` on a detached HEAD), so a frontend
shows them without reading the reason; in Go the refusal is a `*backend.BranchMismatch`, found with `errors.As`
through `config.Load`'s wrapping. `doctor` reports it rather than failing (§6). A write (persist, sync) MUST refuse a detached
HEAD, which has no branch of its own to push. The configuration MUST sit at the repository root. A remote is GitHub's
(the shorthand, raw permalinks, the token) only when its host is exactly `github.com` and its path exactly
`<owner>/<name>`; a mirror elsewhere or a host that merely contains the name is not.

> **Checked by:** `TestBind_RefusesAnotherRemote`, `TestBind_RefusesAPushURLElsewhere`, `TestBind_RefusesAnOriginWithSeveralURLs`,
> `TestBind_RefusesAnotherBranch`, `TestBranchMismatch_IsFoundThroughConfigLoad`,
> `TestBranchMismatch_SayRefusesByCodeAndWritesNothing`, `TestBranchMismatch_OtherBindingFailuresKeepTheirCode` (cockpit),
> `TestVerbs_ABranchMismatchRefusesWithItsCode`, `TestServe_ABranchMismatchCarriesTheCode`,
> `TestBind_AcceptsTheSameRemoteWrittenAnotherWay`, `TestSameRemote`,
> `TestPersist_RefusesADetachedHead`, `TestConformance` (cockpit/backend/git),
> `TestBitbucketRemote_InitBindPersistFederate` (a Bitbucket remote in https and scp form, mapped onto a bare repository),
> `TestGitMode_RefusesAConfigBelowTheRepositoryRoot`, `TestConfigGuard_RefusesOutsideAnyGitRepo`.

The GitHub shorthand, `repo.owner` and `repo.name` instead of `repo.remote`, is served by the GitHub
host (an extension of the git backend, linked into the default binary): origin MUST name that owner
and repository on github.com.

> **Checked by:** `TestConfigGuard_RefusesWhenTheConfigNamesADifferentRepo`, `examples/03-anti-wrong-folder`,
> `TestValidate` (cockpit/backend/git: the shorthand without a host is refused).

This is a cross-check between two independent sources: the configuration's claim about itself, and
git's own metadata.

`cockpit init` in a git working tree without an origin MUST refuse and write nothing, naming the remote to add
(`git remote add origin <url>`): a configuration with no remote fails every later call, `keygen` and `doctor`
included, and local mode would be refused as soon as the origin is added (§5.3).

> **Checked by:** `TestInit_AGitRepositoryWithoutAnOriginIsRefusedAndWritesNothing`.

What a written path's locator is: `git+<remote URL>@<commit>#<path>` (the SPDX VCS form; the remote
as a URL, never with a password; the path percent-encoded), and for a GitHub remote the commit-pinned
`raw.githubusercontent.com` URL. A push sends `GITHUB_TOKEN`/`GH_TOKEN` only when every push URL is on
github.com; any other remote authenticates with git's own setup.

> **Checked by:** `TestLocate_WritesTheRemoteAsAURL`, `TestLocator_ReadsBackWhatItNames`,
> `TestPush_SendsNoTokenUnlessTheGitHubHostAsks`, `TestPushesToGitHub_OnlyWhenEveryPushURLIs`, `TestGitHubOwnerRepo_OnlyOnGitHubItself`.

Beside it, a path a commit holds is also located relative to the repository's root: `./` and the path
percent-encoded, an RFC 3986 relative reference (`backend.TreeLocator`, `backend.InTree`). It needs no remote,
and it MUST name no commit: a copy of the store (a clone, `git archive`, a folder published from either) is found
where it is, not where it came from, so a store copied or published elsewhere still names its files. Both forms
are signed in the one locator statement (kton-locator/v1, kton §8.1); the kernel does not read locators and
specifies no form for them, so the relative one needs nothing of it. The `./` keeps a first segment holding a `:`
from reading as a scheme and sorts the relative locator before every absolute one. A reader MUST accept both
forms: an absolute locator is fetched as it is; a relative one is resolved against the root of the store its
statement was read in (the directory that holds that store's `.kton/`: this repository's root, a `dir`
source's directory, a git source's clone), and against nothing else. It is resolved by name under that root and
MUST NOT name anything outside it (`..`, an absolute path, a query or a fragment resolve to nothing); a symbolic
link there is followed, and only a regular file is read (never a FIFO or a device, which could block the read). The
bytes count only when they hash to the record, as for every locator. A record signed before v0.5.39, which brought the
relative locator, with only its absolute locator, reads as it did.

> **Checked by:** `TestLocateInTree_RelativeToTheTreeOnceACommitHoldsIt`, `TestInTree_IsTheEscapedPathBelowTheRoot`,
> `TestResolveInTree_OnlyInsideTheRoot`, `TestFileURL_ReadsBackAsThePath`,
> `TestFederation_ARelativeLocatorResolvesUnderTheRootOfItsStore`,
> `TestPublish_ACopiedStoreStillYieldsItsFilesByItsRelativeLocators`, `TestFetchVerified_RelativeAndFileLocators`, `TestFetchVerified_AFIFOUnderTheRootIsPassedOverAtOnce`.

### 5.3 local mode

With `repo.mode: "local"` there is no git repository and therefore no remote to disagree with. The
configuration MUST declare its own absolute path, and the cockpit MUST refuse unless that path is
where the configuration actually is.

Local mode MUST be refused inside a git repository that has an origin. Accepting it there would
trade an independent second source for the configuration agreeing with itself, by naming a mode.

> **Checked by:** `TestLocalMode_GuardRefusesAConfigThatWasCopiedElsewhere`,
> `TestLocalMode_RefusesAConfigWithNoDeclaredRoot`, `TestLocalMode_RefusedInsideAGitRepoWithARemote`.

### 5.4 What neither mode catches

| mode | catches | does not catch |
|---|---|---|
| git | acting on a different repository than configured, fetched from or pushed to | a duplicated clone of the right one; with the GitHub shorthand, a `pushurl` elsewhere (only the fetch URL is compared); with `repo.remote`, a machine's `url.insteadOf` that sends the named remote elsewhere |
| local | a directory copied or moved from the one it was written for | two directories whose paths both look right |

Neither is complete, and a cockpit MUST NOT present either as if it were. Local mode is the stricter shape for
the original incident, which was sibling directories under one parent rather than a different remote.

The action `push.commit` (§12.7, ADR-029) pushes only after binding, as every call does, so the guard covers it:
the remote and every push URL are the configured ones, and the branch is `repo.branch` or the one checked out.
What it does not catch: a remote branch rewritten by hand after the push (the action reads the remote's head
before it pushes, not after), and a machine's `url.insteadOf` that sends the named remote elsewhere, as above.

The records push (§12.1, ADR-034) binds first too: it fetches from and pushes to the bound `origin` only, and the
branch it writes is the one `persist.records` names. What it does not catch: that branch rewritten on the host
(a force push, a squash) after the push, and a `url.insteadOf` as above.

Neither mode makes the host executor (§10.5) a sandbox: its copy keeps the trust base out of reach through
the repository, and a command it runs can still read whatever the user can, the original checkout by its
absolute path included. What a reader has is the record naming where it ran and who signed it.

### 5.5 Modes from extensions

The binding is done by the backend `repo.mode` names (ADR-008). The reference backends, git and
local, are the ones §5.2 and §5.3 describe; an extension may add a mode, and its binding MUST meet
the same bar — a second source the configuration did not write, checked on every call.

A cockpit MUST refuse a mode it has no backend for, naming it. Treating an unknown mode as git would
act as one backend against a repository configured for another.

> **Checked by:** `TestAPI_AModeNoBackendProvidesIsRefusedByName`, and the conformance suite every
> backend runs (`cockpit/backend/backendtest`): `TestConformance` in the git and local backends.

### 5.6 The layout (ADR-016)

Everything kton in a repository lives under `.kton/`, and only kton. The layout is fixed, not
configured, so every reader finds the registries and files of any repository at the same names:

| name under `.kton/` | holds | shared |
|---|---|---|
| `cockpit.config.json` | the configuration | yes |
| `plankton/`, `nekton/` | the registries | yes |
| `keys/<tier>/*.pub` | the public keys of each trust tier | yes |
| `blobs/<hh>/<hex>` | bytes by hash | yes |
| `kept/<hh>/<hex>.json` | what a say kept, per claim: the files git tracks (§8) | yes |
| `templates/`, `aliases.json` | the repository's own vocabulary | yes |
| `packages/<name>@<rev>/` | installed packages (`packages/<publisher>/<tool>@<rev>/` for a name `<publisher>/<tool>`); `packages/<name>/`, a ray extracted and not installed (§5.9) | yes |
| `local/` | this checkout's own: `identity.json`, tool-shim streams, the jobs journal, `blobs/` and `kept/` | **never** |
| `.gitignore` | lists `local/` | yes |

These names are reserved. Any other name under `.kton/` belongs to another tool (`.kton/<tool>/`),
which the cockpit MUST NOT read or write.

A package name with a publisher is a folder: ktonpkg names a package `<publisher>/<tool>`, so it is installed
at `packages/<publisher>/<tool>@<rev>/`, and a name without one at `packages/<name>@<rev>/`. Every reader of the
installed packages (`workflow show`, the admitted vocabulary whose query `workflow list` asks) MUST find an
installation at either depth, and names it `<name>@<rev>`, publisher included.

> **Checked by:** `TestWorkflow_APackageUnderItsPublisherFolderIsFound`.

- **Nothing under `local/` is shared.** A cockpit MUST refuse to persist a path under `.kton/local/`,
  or `.kton/` as a whole, through any backend, and the git backend MUST refuse to sync while a commit
  tracks it. `.gitignore` is a convenience, not the guard: tool-shim streams may hold licensed outputs.
- **Private keys are never in a repository.** The identity (`.kton/local/identity.json`) names keys
  outside it (by default `~/.kton-keys`). A cockpit MUST refuse an identity that names a key inside
  the repository, and `keygen` MUST refuse to write one there. `init` MUST NOT choose an identity, also when the
  machine's key folder holds one: it may be another party's. It names what is there, and `keygen <name>` binds that
  key or a new one. A checkout without an identity can
  still ask; the verbs that sign say what is missing. `keygen` is a Go API first — `cockpit.Keygen`, which
  needs no repository and writes a private key through the kernel's `core.WriteKeyFile` (it refuses to
  overwrite one) — with the command line on top: it parses, calls and prints (`PRINCIPLES.md`, principle 3).
  Its refusals carry codes (`keygen.name`, `keygen.ring`, `keygen.pubkey`; for an agent key, §8.7, also
  `keygen.exists` and `keygen.tier`).
- **A tier is its folder.** `trust.tiers` names the tiers; a tier's keys are the `*.pub` files in
  `.kton/keys/<tier>/` and nothing else, never a package's `keys/`. A private key in a tier folder, by
  its extension or by its contents, MUST be refused, since the folders are shared and served. The folder
  is read by listing it: the repository's path is never a pattern, so a checkout at `…/repo*` does not
  read `…/repoEVIL`'s keys, and one whose path holds `\` or `[` does not lose its own. The same holds
  wherever the cockpit lists files by name (key rings, package keys, run journals, query leftovers).
- **`trust add`, `trust list` and `trust remove` are a Go API first** — `cockpit.TrustAdd`, `TrustList` and
  `TrustRemove` on `*Cockpit` — with the command line on top: it parses, calls and prints (`PRINCIPLES.md`,
  principle 3). Tier `self` is refused for both add and remove (`trust.self`), removing a tier that is not
  configured is `trust.unknown`, a tier name the configuration would refuse is `trust.name` before any key is written; `TrustAdd` without `Yes` writes nothing.
- **Anyone who can push can change the tiers.** A tier is a committed folder of public keys, and nothing
  signs the configuration or the folders. `trust add` refuses tier `self`, but a `*.pub` file copied or
  committed into any tier folder counts the same as one `trust add` wrote. The cockpit does not report a
  change to the tiers: it shows in the repository's git history and nowhere else (in local mode, §5.3,
  not even there). An operator SHOULD protect `.kton/keys/` and `.kton/cockpit.config.json` with the git
  host's branch protection and review (§13).
- **Publish never writes `.kton/`**, and a container run sees it masked (§10.2).
- **The public keys go with the first signed write.** `keygen` writes tier `self`'s public keys into
  the working tree only. Every persist, through any backend, MUST take with the paths it was given the regular
  files named `*.pub` directly in `.kton/keys/self/`, and nothing else in that folder (not a symlink so named), so the write that carries
  the first signature by a key also shares the key a peer's `trust add` reads. A private key in the folder is
  refused before anything is written (above). A key the repository's owner keeps out (git: ignored by
  `.gitignore` and not tracked) MUST NOT be taken, forced or not, and MUST NOT fail the write: the write goes
  through and says once that the key was not committed and a peer's `trust add` will not find it until it is,
  naming the file, in the answer's `warnings` where the verb has them (`say`, the first claim of a batch,
  `scope seal`), else on stderr. A key git tracks already is taken as before.

> **Checked by:** `TestInitScaffold_ChoosesNoIdentity`, `TestKeygen_BeforeInitSaysToRunItAgain`, `TestInit_ASecondRepositorySignsAsTheKeyMadeThere`, `TestLayout_TheReservedNamesCoverTheLayout`, `TestPersist_NeverTakesKtonLocal`,
> `TestPersist_ASaySharesTheSelfPublicKeysAPeerTrusts`, `TestPersist_TakesOnlyTheSelfTiersPublicKeys`,
> `TestPersist_AnIgnoredSelfPublicKeyIsLeftOutWithAWarning`, `TestPersist_ASymlinkedSelfPublicKeyIsNotTaken`,
> `TestSync_RefusesWhileKtonLocalIsTracked`, `TestIdentity_AKeyInsideTheRepositoryIsRefused`,
> `TestKeygen_RefusesAKeyFolderInsideTheRepository`,
> `TestKeygen_RefusesARingInsideTheRepository`, `TestKeygen_RefusesToOverwriteAnExistingKey`,
> `TestKeygen_EncryptedIsReadBySSHKeygen`, `TestConfig_RefusesSettingsThatWouldDiscloseOrOverwrite`,
> `TestFixture_CommitsThePublicKeysAndNeverThePrivateOnes`, `TestTrustAdd_TakesThePeersOwnKeysOnly`,
> `TestTrust_AddPreviewsThenWritesThenLists`, `TestTrust_Refusals`, `TestTrust_RemoveDropsTheTierAndKeepsTheFolder`,
> `TestCLI_ThinFilesDoNotHoldLogic`,
> `TestValidatePublishPath_RejectsTheKtonFolder`, `TestContainer_TheTrustBaseIsNotInTheRoom` (`-tags docker`),
> `TestConfig_ATiersKeysAreItsFolderNotAPattern`, `TestDirfiles_NamedListsOneDirectoryByPrefixAndSuffix`.

### 5.7 Signing keys, plain or protected by a passphrase ([ADR-021](../docs/decisions/adr-021-passphrase-protected-keys.md))

A private signing key is a file in one of two forms, with the same seed and the same keyid in both: the
hex seed `keygen` writes, or the OpenSSH form of an Ed25519 key encrypted with a passphrase
(`ssh-keygen -t ed25519`, `cockpit keygen --encrypt`). The cockpit reads a key only through the
kernel's loader and decides where a passphrase comes from; it parses no key of its own (§13).

- **One loader.** Every place that signs (a claim, a foton, a seed or seal, an installed package's
  scope, a workflow package) reads its key through that loader, so an encrypted key works wherever a
  plain one does. The kernel's refusals of a key (not Ed25519, a cipher it does not read, more bcrypt
  rounds than it accepts) are reported as the kernel words them.
- **The public half is read without a passphrase.** `doctor`, a key listing, the keyid of a key, a trust
  check and `say --as`'s checks of a keyring key never ask for one. `doctor` says per key, from the
  file alone, whether it is `encrypted` or `plain` (`form` in `--json`).
- **Where the passphrase comes from**, asked only when a signature needs the key: the controlling
  terminal (never stdin) for a command run by a person, naming the key file and its keyid; else
  `KTON_KEY_PASSPHRASE`, for what runs without a person (CI, tests), which is the weaker source since
  the environment is readable by the process's user. The variable is taken out of the environment first
  thing in `main`, before anything starts a child, so no child the cockpit starts (git, the container
  CLI, a shimmed tool, a workflow step) inherits it, and the held value is dropped when the command ends.
  A process takes a passphrase only when it opts in as a one-shot run, and fails closed otherwise:
  the MCP server, `serve`, the tool shim, any command not known to run to completion and end, a
  module's command whose module does not declare `OneShot`, and a Go program that embeds the cockpit and
  does not opt in drop the held value and never read `KTON_KEY_PASSPHRASE` or a terminal, so an encrypted
  key there is always refused (a lane that signs through MCP keeps a plain agent key). An unlock that
  held in a server would make it a signing oracle for whatever reaches its connection. The command
  line opts in `say`, `publish`, `ask`, `run`, `reproduce`, `install`, `workflow`, `scope` and the
  modules that declare themselves one-shot.
- **Refused as `identity.locked`** when a key is encrypted and no source gave a passphrase, or the one
  given is wrong. The reason names the key file, its keyid (read from the public half) and the ways to
  unlock it. It is refused before anything is signed, read under the claims lock or written: a `say`,
  a `publish` and a `run` (before its command runs), a `workflow run` (before the package's view, the
  jobs journal or a staged file is written), an `install` (before the package folder, the configuration
  or a record is written), a `reproduce` (before it stores a byte), a `scope seed` and a `scope seal`
  open their keys first, and a `say --batch` opens every key it signs with before signing any claim, so
  a wrong passphrase writes none of its claims. For each of these the repository, outside `.git`, and
  its HEAD are as they were.
- **Per process.** A command run by a person is asked once per key: a key unlocked once in that process
  is not asked again in it. The servers keep no unlocked key past one call.
- **Never written.** A passphrase is held as bytes and appears in no file, log, jobs journal,
  `COCKPIT_TRACE` output, answer or error message.

> **Checked by:** `TestKeys_EncryptedClaimKeySignsWithTheRightPassphraseAndNothingElse`,
> `TestKeys_PlainAndEncryptedFormsOfOneSeedSignUnderOneKeyID`,
> `TestKeys_PublicHalfOfAnEncryptedKeyNeedsNoPassphrase`, `TestKeys_MCPRefusesAnEncryptedKeyBeforeSigning`,
> `TestKeys_AServerRefusesAnEncryptedKeyEvenWithTheRightPassphraseInTheEnvironment`,
> `TestKeys_AProgramThatDoesNotOptInRefusesAnEncryptedKey`, `TestKeys_AModuleCommandIsAServerUnlessItDeclaresItselfOneShot`,
> `TestKeys_McpAndServeRefuseAnEncryptedKeyWithTheRightPassphraseInTheEnvironment`,
> `TestKeys_BatchWithAnEncryptedKeyAndAWrongPassphraseWritesNone`, `TestKeys_ThePassphraseIsWrittenNowhere`,
> `TestKeys_PublishOpensTheEncryptedFotonKeyFirst`, `TestKeys_ChildrenNeverSeeThePassphraseAndItIsLoggedNowhere`,
> `TestKeys_WithoutATerminalOrVariableAnEncryptedKeyIsLockedAndAWrongOneRefused`,
> `TestKeys_DoctorSaysPlainOrEncryptedWithoutAskingForAPassphrase`, `TestKeys_KeygenEncryptWritesAKeySSHKeygenReads`,
> `TestKeys_WrongPassphraseWorkflowRunWritesNothing`, `TestKeys_WrongPassphraseRunWritesNothing`,
> `TestKeys_WrongPassphraseInstallWritesNothing`, `TestKeys_WrongPassphraseScopeSeedAndSealWriteNothing`,
> `TestReproduce_AWrongPassphraseWritesNothing`.

### 5.8 Each module's configuration section ([ADR-033](../docs/decisions/adr-033-modules-chosen-at-build-time.md) section 1.2)

The core's schema (`internal/config/core.schema.json`) MUST hold only the core's sections. A module owns its
top-level sections of `cockpit.config.json` and their JSON schema fragments, and the verbs it brings under the
`verbs` ceiling (`"<module>.<word>"`, off unless `true`, as the core's verbs are; ADR-036 section 2): it declares
them when it registers (`module.Config`). One key MUST have one owner: a section or verb two units declare, or one
the core has, MUST be refused. The schema of a build MUST be the core's plus the fragments and verbs of the units
it links; `cockpit config schema` prints it and needs no repository. `cockpit.config.schema.json` in this
repository MUST be the full build's.

> **Checked by:** `TestSchema_IsTheCoresPlusTheLinkedUnits`, `TestSchema_RefusesAUnitTakingACoreKey`,
> `TestConfig_RefusesWhatWouldBeAmbiguous`, `TestConfigs_ListsTheLinkedUnits`, `TestVerbs_ModuleVerbsAreOffUnlessTrue`,
> `TestFragments_AreSchemasTheirSectionsMeet`, `TestRootSchema_IsTheFullBuilds`,
> `TestConfigSections_ConfigSchemaPrintsTheBuildsSchema`.

The build catalog (`cockpit/buildgen/catalog.json`) MUST name each unit's sections and verbs as the unit
declares them, so a binary tells a section of a module it does not link from a typo. Loading the configuration
MUST refuse neither of the two (a cockpit without a module still reads and writes records where the module is
configured; `PRINCIPLES.md`, principle 6):

- a section or verb of a module the binary does not link MUST be refused at use as `module.absent`, its reason
  "module X is not in this build" followed by the presets that hold X and `cockpit build --with X` (also for
  `cockpit X …`), and `doctor` MUST list it with the same reason;
- a key that neither the core nor any unit of the catalog nor a linked unit declares MUST be refused by `doctor`
  (not ready), naming the key and the nearest known key; every other command MUST warn of it once on stderr and run.

> **Checked by:** `TestCatalog_SectionsAreWhatTheUnitsRegister`, `TestCatalog_SectionsAndVerbsHaveOneOwner`,
> `TestCheckKeys_SectionOfAModuleNotInTheBuildIsAbsent`, `TestCheckKeys_AKeyNothingDeclaresIsUnknown`,
> `TestWarnUnknown_OncePerKey`, `TestNotInThisBuild_NamesThePresetsAndTheBuild`,
> `TestConfigSections_DoctorRefusesUnknownKeysAndListsAbsentModules`,
> `TestConfigSections_ACatalogModuleNotLinkedIsModuleAbsent`.

### 5.9 The ray section ([ADR-036](../docs/decisions/adr-036-rays-are-a-backend-neutral-module.md) section 4)

The ray module (§12.11) owns the section `ray`; present, it turns the module on:

```json
"ray": {"sources": ["repo", "<a name of federation.sources>"]}
```

`sources` lists where `--from` may read besides the repository; its schema fragment (`cockpit/raymod/ray.schema.json`)
admits nothing else. Extract writes under `.kton/packages/<name>/` unless `--to` says otherwise; the directory is
not configurable. The verbs `ray.extract`, `ray.install` and `ray.export` are the module's (§5.8).

> **Checked by:** `TestRay_SourcesAreTheListedOnesAndAKindNobodyReadsIsAbsent`, `TestRay_TheToolsAndWhichSign`,
> `TestCatalog_SectionsAreWhatTheUnitsRegister`.

## 6 The surface

A cockpit MUST expose the verbs `publish`, `say`, `ask`. A further verb MAY be added as
[ADR-009](../docs/decisions/adr-009-no-fixed-verb-count.md) allows; this one adds `identity` (§12.8), off unless
`verbs.identity` is `true`. A verb MUST NOT expose the configuration, the signing keys, the registry, or a general
command channel.

Text that a command prints for a person (not `--json`) and that came from data (a claim's field, a
template, package or registry name, a path read from a file, a refusal's reason) MUST be written with
every control, line or paragraph separator and bidi control as a visible escape (`\x1b`, `\n`,
`\u202e`), so a value cannot move the cursor, recolour the screen, start a line the cockpit did not
write or reorder what is read. The renderer's own newlines and tabs are kept; `--json` is unchanged,
JSON escaping the characters itself.

> **Checked by:** `TestGraphicOnly_EscapesEveryControlSeparatorAndBidiRune`,
> `TestTerminal_ClaimStringFieldsAreEscapedInSayAndAskText`, `TestTerminal_DoctorEscapesNamesFromTheRepository`,
> `TestFormatInstall_EscapesTextFromThePackage`.

An id that text a command prints for a person names — a claim, a record, the hash of a file, a seal or a
scope, in `ask`, `say`, `publish`, `run`, `workflow`, `install` and `listen` — MUST be printed whole,
`sha256:` and every hex digit, never cut short (`sha256:1a2b…`): a person copies what is printed into the
next command, and a short id invites completing it by hand, which signs a ref to nothing as readily as to the
claim meant (§8). Two hashes stay short because nobody types them back: a git
commit, and a file that a numbered candidate of `workflow propose` stands for (chosen by its number).

> **Checked by:** `TestShellAsk_AboutPrintsEveryIDWhole`.

A cockpit MAY offer those three verbs over more than one transport — this one offers them as
subcommands, over MCP, and over the frontend protocol (§12.5). Where it does, every transport MUST reach the same implementation: a guard
belongs to the configuration, never to the way a call arrived, and a verb that is stricter over one
transport than another has a ceiling that depends on who is asking.

> **Checked by:** `TestAsk_UnknownQueryIsRejected`,
> `TestSay_RefusesATemplateOutsideTheConfiguredCeiling`,
> `TestVerbs_TheGuardsApplyAtTheCommandLineToo`.

Operator subcommands (for example `init`, `doctor`, `show`, `scope`) MAY exist on the binary. They MUST NOT be
reachable over the tool transport (MCP), which an agent uses, except the read-only `ui list` an operator
MAY give it (§6.2). The frontend protocol (§12.5) serves a
person's editor, and reaches the listings an operator reads (`doctor`, `ui list`, `show`), never one
that changes the repository.

A linked module (ADR-015) adds operator subcommands, as `cockpit <module> <command>`, and MCP tools only as
§6.4 says. Its name
MUST NOT shadow a core command, and two modules MUST NOT claim one name or one package profile. A
package whose profile a linked module claims MUST be installed through that module: plain `install`
MUST refuse it and name the module's command.

> **Checked by:** `TestRegister_RefusesWhatWouldBeAmbiguous`, `TestModule_CommandsAreReachableAndListed`,
> `TestInstall_HandsToolPackagesToTheModule`.

`help` means help in every command. `cockpit <command> help`, `cockpit <command> <subcommand>
help`, `cockpit help <command>` and `--help` or `-h` anywhere after a command, up to a `--`, MUST print that
command's usage on stdout, exit 0 and run nothing; so no key, scope or tier can be named `help` there, and a file
`help` is written `./help`. The usage comes from where the command's arguments are defined: a verb's from the request type its
JSON form is parsed into, a module's from the commands it registered, every other command's from its lines
of the binary's usage, which lists every command the binary runs.

> **Checked by:** `TestHelp_EveryCommandAnswersHelp`, `TestCommandHelp_AnswersBeforeTheCommandRuns`.

`doctor` ends by saying whether the repository is ready for the verbs, and which steps are left. It
MUST say so in its exit code as well as in its text: exit 3 while a step the verbs need is left, so a
script does not have to parse prose to learn it. `doctor --json` MUST print the same readiness and
steps as one JSON object (`ready`, `steps[]{must, text}`, `fields`) and nothing else.

On a checkout the configuration refuses only because a branch other than `repo.branch` is checked out, or
none (§5.2), `doctor` MUST report instead of failing, and exit 3 as not ready: `doctor --json` prints `ready:
false`, one `must` step with the refusal's text, and `refused: {reason: "branch mismatch", code:
"binding.branch-mismatch", written, checkout}` (`checkout` `""` on a detached HEAD); `fields` is `{}`, since
no configuration was loaded and none is read half-loaded. The text says it in one line naming both branches.
Any other configuration that fails to load still fails `doctor` (exit 1 or 2), and every verb still refuses.

> **Checked by:** `TestDoctorJSON_SaysReadyAndWhatIsMissing`, `TestDoctorJSON_ABranchMismatchIsReportedWithBothBranches`.

`doctor --json` names what the checkout has checked out in `repo` (the Go function `RepoState`, read by the
backend): `mode`; in git mode also `remote` (`repo.remote` as written; with a host's shorthand, origin as the
repository writes it), `branch` (`repo.branch` when written, else the branch checked out; `""` on a detached
HEAD), `branchFrom` (`written` or `checkout`; absent without a branch), `head` (HEAD's commit) and `detached`.
A backend with nothing checked out (local mode) gives `mode` alone; what could not be read is said in
`problem`. `doctor`'s text form says the branch and commit in one line.

> **Checked by:** `TestDoctorJSON_SaysTheCheckedOutRepo`.

A program that drives the binary reads stdout. Under `--json`, and for a verb called with its JSON
argument, stdout MUST be one JSON document whatever happens:
- the listings (`say --json`, `ask --json`), `version`, `trust list`, `federation list`, `federation pull`, `config`,
  `index status`, `sync` and `run list` MUST have a `--json` form;
- `version --json` MUST list `features`, stable words for what this cockpit can do (`say.batch`,
  `say.stored-fields`, `identity`, `say.unless-said`, `runs`, `federation.pull`, `publish.claims`,
  `publish.heading`), so a frontend checks a feature rather than a release number, which a build from main
  does not have (it reports `(devel)`); a feature, once listed, stays listed while its behaviour holds;
  a feature's word is tied to its behaviour, so each is held by the tests of that behaviour, not only by the list:
  `say.batch` by the batch tests of §8.9, `say.stored-fields` by the stored-field tests of §6 (#287),
  `identity` by the identity tests of §12.8, `say.unless-said` by the repeat tests of §8.10, `runs` by the run tests of §12.5,
  `federation.pull` by the pull tests of §9.8 and §12.5, `publish.claims` by the claim tests of §7.9,
  `publish.heading` by the heading tests of §7.4.
  > **Checked by:** `TestVersion_TheJSONListsTheFeatures`; `say.batch`: `TestSayBatch_ManyClaimsInOneWriteChainInOrder`,
  > `TestSayBatch_OneBadClaimRefusesTheBatchAndWritesNothing`, `TestServe_SayBatchAnswersInOrderAndRefusesWithStoredFields`;
  > `say.stored-fields`: `TestSay_AnAnchorFailureAfterStoringNamesTheStoredClaim`,
  > `TestSayBatch_AnAnchorFailureAfterStoringListsAllStoredClaims`, `TestSayBatch_AStoreRefusalNamesTheClaimsLeftHanging`,
  > `TestSayBatch_ARefusalBeforeStoringCarriesNoStoredField`; `identity`: `TestIdentity_IsOffUntilConfiguredAndVerifiesTheCheckoutsOwn`,
  > `TestIdentity_TheCommandLineServeAndMCPAnswerAlike`; `say.unless-said`: `TestSay_UnlessSaidSkipsARepeatAndWritesNothing`,
  > `TestSayBatch_RepeatsInAMixedBatch`, `TestSayBatch_ARetryWithAStaleExpectHeadIsAnsweredAsRepeats`;
  > `runs`: `TestEvents_ARunQueuedRightAfterTheStartIsStartedAndFinished`; `federation.pull`:
  > `TestServe_FederationPullBringsAPushedClaimAndItsEvent`,
  > `TestServe_PullMsPullsWithoutARequestAndSaysEachChangeOnce`;
  > `publish.claims`: `TestPublish_ClaimsAboutTheFotonGoInItsCommit`,
  > `TestPublish_ABadClaimRefusesBeforeAnythingIsWritten`;
  > `publish.heading`: `TestPublish_AHeadingHeadsBothCommits`,
  > `TestStepMessage_AHeadingHeadsTheStepAndEveryClaimIsABlock`.
- a linked module MAY add its own feature words (`module.Module`'s `Features`, e.g. `session.open`): `version --json`,
  serve's `initialize` (`cockpit.features`) and serve's `version` MUST list the core's words first, in the order above,
  then the modules' words, the modules ordered by name and each module's words in the order the module declares them.
  A word MUST be lowercase and dotted: parts of `a-z`, `0-9` and `-`, each starting with a letter, joined by `.`.
  Registering a module MUST be refused (a panic from `module.Register`, as for a name or profile taken twice) when one
  of its words is not such a word, is declared twice, is the core's (`module.ReservedFeatures`, kept equal to
  `cockpit.Features()`; the refusal names the word, the core and the module) or is declared by a module already
  registered (the refusal names the word and both modules).
  > **Checked by:** `TestVersion_TheJSONListsAModulesFeaturesAfterTheCores`, `TestServe_ListsAModulesFeaturesAfterTheCores`,
  > `TestRegister_RefusesAFeatureWordTakenOrMalformed`, `TestFeatures_ModulesByNameWordsAsDeclared`,
  > `TestFeatures_TheCoreWordsAreReserved`.
- `version --json` of a cockpit built from a generated main (§6.3) MUST say its `preset` (the preset's name, `custom`
  when the build changed it) and its `modules` (the units it was generated from, sorted by name); a hand-written main
  (an embedder) sets neither and MUST NOT list either. `features` stays as above. The text form prints them on one
  line, `preset <name>: <modules>`. A build generated outside a checkout has no vcs stamp of its own; it MUST say the
  checkout's commit it was generated from as `revision`, and `modified` when the checkout was modified.
  > **Checked by:** `TestVersion_AGeneratedMainSaysItsPresetAndModules`, `TestVersion_TheRevisionAGeneratedBuildWasMadeFrom`,
  > `TestBuild_AGeneratedBuildSaysWhatItHolds`.
- a refusal MUST be `{code, clause, reason}` on stdout with exit 2, and any other error the same
  object with code `error` and exit 1; the reason is on stderr as well; `binding.branch-mismatch` adds
  `branch: {written, checkout}` (§5.2), from a verb and from a command that loads the configuration itself;
- **a refusal that came after a claim was stored MUST say so in fields, not only in prose.** `say` and
  `say --batch` store a claim before they attach evidence (§11), anchor, publish the union, commit and
  confirm, and any of those can refuse with an ordinary code. The refusal then carries, each omitted when
  empty: `stored` (the ids of the claims that *are* stored in this repository's registry), `waiting` (the
  stored claims the registry holds waiting: the predecessor or seed they chain onto is not resolvable
  here now; set where the refusal read the registry), `hanging` (a batch: stored, but chaining onto a
  claim the store refused) and `refused` (a batch: the positions, from 1, of the claims the substrate
  refused while storing). **A refusal with none of them set means nothing was stored**: a caller may say
  again. With `stored` set, a caller MUST NOT say the same claim again: that makes a duplicate or a fork.
  The ids are in the reason too, so a text reader (the command line's stderr, an MCP tool error) sees
  them; the codes `claim.unconfirmed`, `material`, `anchor`, `union`, `store`, `store.busy` and
  `kernel` after the store set them (§8.5, §8.9). Checked by: `TestSay_AnAnchorFailureAfterStoringNamesTheStoredClaim`.
- **once a record or claim is stored, the write MUST run to its end whatever its caller cancels.** Every
  write that stores one holds to it: `say`, `say --batch`, `publish` (a ray's claim too), `scope seed`, `scope seal`, `install`
  and a query run or its reproduction run the rest (the hooks, keeping the files, the union, the commit and push,
  the confirmation) without the caller's cancel, so a cancel never leaves a stored claim uncommitted nor
  kills git mid-commit (a stale `.git/index.lock`); the answer is the normal one, or a refusal with the
  stored fields for a real failure. What goes to the network bounds itself instead: the record hooks
  2 minutes per record (the anchor's Rekor requests 30 s each, in the kernel), `git push` 2 minutes (four
  times the lock wait of §12.1); a push cut off is a push that failed, and the commit stays. Checked by:
  `TestSay_ACancelAfterTheStoreStillCommitsAndAnswers`, `TestSayBatch_ACancelAfterTheStoreStillCommitsAndAnswers`,
  `TestPublish_ACancelAfterTheRecordStillCommitsAndAnswers`, `TestScopeSeed_ACancelAfterTheStoreStillCommitsAndAnswers`,
  `TestScopeSeal_ACancelAfterTheStoreStillCommitsAndAnswers`, `TestRay_ACancelAfterTheClaimIsStoredStillCommitsAndAnswers`,
  `TestInstall_ACancelAfterTheRecordsAreStoredStillCommitsAndAnswers`, `TestQueryRun_ACancelAfterTheRecordStillCommitsAndAnswers`.
- a note for the person, such as what a file or a run folder resolved to, MUST go to stderr.

`doctor --json` names who the checkout signs as in `fields.identity`: the session name, the key
ids of its two keys, and the trust tier its claim key is in. `fields.identity.keys` lists every claim
key it can sign as, its own and each of the keyring (§8.7), each with its key id from the seed,
whether the public half beside it matches, and its trust tier: a configured fact, not a verified
signature.

> **Checked by:** `TestShellJSON_EveryListingAndRefusalIsOneDocument`, `TestDoctorJSON_ListsEveryClaimKey`,
> `TestShellVerbs_JSONAnswerIsAllOfStdout`, `TestSync_TakesInWhatAnotherCloneShared`.

`ui list` (an operator command, on the tool transport only as §6.2 allows) lists the installed packages for a
frontend: each with its name, revision, profile, whether the configuration admits it, and what fails
its check, under `refused`, never hidden. A frontend reads what packages declare from here, never
from package folders. What a package declares for a frontend (its `ui/` entries, blocks and
compositions) is read by ktonpkg, not by the cockpit, and listed as ktonpkg reads it, each under its
file name: an empty list when it declares none, null when the package is not admitted, fails its
check or could not be read, so a frontend uses only what is listed. A package
that is admitted (`allowed`) but fails its check (`refused` not empty) contributes nothing: the
vocabulary of the admitted packages is refused while it fails, and a broken package directory that
is not admitted takes nothing away from the others.

A frontend may use exactly the packages the vocabulary uses: admitted, the latest installed revision
of each package, one package per name, passing its check. An admitted package that is not one of them
is listed with `refused` `package.unusable` and why. An install left unused beside another MUST name the
other in its reason: an identical copy names the directory holding the same revision in use, an earlier
revision the directory of the later one, two revisions of one package whose chains do not meet both
directories (an earlier revision beside them names as later only those whose chain holds it), and a package sharing its name with another the other's directory. `doctor` gives the same
reason, taken from the same place. Each package in `ui list --json` carries `usable`, true
exactly for those, `seal`, the id of its sealed revision's seal claim, and `sealedAt`, that claim's
`when` as signed (RFC 3339; ktonpkg `ClaimInfo.When`), for display only: it is what the signer says, and
nothing is ordered by it. With two revisions of one
package installed, only the installation whose revision chain contains the other's is usable, and two whose
chains do not meet are both unusable, so a frontend loads one installation per package, the one `say` and
named queries use. `workflow run` and a workflow's result MUST pick a package by the same rule, not by
which directory sorts last, and refuse a name whose installations' chains do not meet. A package whose member names a path that leaves
its folder (a `..` segment, an absolute or drive path, a backslash) fails its check, whatever signed it,
and install refuses it.

A composition's act MAY say another package's control, pinned to that package's sealed revision
(`from: {package, at, head}`, ktonpkg v0.9.13). Only the form is checked when the package is built; the
rest is checked here, against the owner revision that would be used, and fails closed: the pinned
revision must be that one, its seal must name the pinned head, the control must be in it and of the kind
the act's intent needs, and every field the act fills must be one of the control's templates' fields.
Install MUST refuse the package (`package.foreign`) unless this holds for the latest installed revision of
the owner; so the owner is installed first, and a later revision installed beside the pinned one fails it.
A frontend MAY use such a package only while it holds for the owner among the packages a frontend may use
(admitted, the latest revision, one per name, passing its check): the act signs with that revision's
template. Otherwise `ui list` refuses it as `package.unusable`, naming the act and what is missing; refusing
one view can take away another's owner, so this is decided until nothing more is refused.

A revision MAY declare the packages it requires (`requires.json`, ktonpkg v0.10.0: `{package, at?, head?,
why?}`). Install MUST refuse the package (`package.requires`) unless each is installed here: a package of
that name, at the revision `at` names, whose seal names the head `head` names, checked by ktonpkg's
`PackageRequireProblems` against the installed revision at that label, else the latest one. The refusal
names every unmet requirement, not only the first, and nothing is written; so a required package is
installed first, and a later revision of it installed beside the one named does not leave it unmet. Neither
ktonpkg nor install looks for cycles: two packages that require each other can never both be installed,
and keeping requires acyclic is the publisher's to do.

For a package a frontend may use, `ui list` also lists its `members` (the sealed revision's parts, each
`{role, name, hash}`), gives each composition its `hash`, and names a `ui` entry by its path
(`ui/<name>.json`). `ui cat <package> <hash>` writes a member's bytes to stdout; `ui cat <package>
<hash>... --json` gives several in one call, `{package, name, dir, members: [{hash, bytes}]}` with the
bytes base64, in the order asked. It MUST refuse a hash that is not a member of that package's sealed
revision (the whole call, with nothing else written), a package a frontend may not use, and a reference
that names two packages, so a frontend never reads a package folder.

Under the same rule as the declarations, `ui list` gives each package as ktonpkg reads its revision
(v0.10.0): `source`, where it was built from (`{repo, commit, path, dirty}`; null for a revision that
records none), `requires`, the packages it declares it needs (`[{package, at?, head?, why?}]`), and
`references`, every place its compositions name another package (`[{where, what, name, package, at?,
head?}]`).

Under the same rule, `ui list` gives each package's host sources (`ui/host/<id>.json`, ktonpkg
`Revision.HostSources`) as `hostSources`, each ktonpkg's own object with its id (`[{id, format,
columns?, read?}]`): an empty list when it declares none. A composition's `options` (`place`, `tree`), a
use's `source` (`{host}`) and a host act (`intent: host`, `id`, `kind`, `holes`, `confirm`, `when`) are
listed in `compositions` as ktonpkg reads them, unchanged. The cockpit interprets none of them and runs
nothing for them: what a host source or a host act runs is mapped in the window's own configuration, which
the frontend alone reads, and never comes from a package or from the cockpit. A `ui` entry's `scopes`
(`{records, reads, narrow?}`, ktonpkg `AreaScopes`) is listed as ktonpkg reads it, the narrowed ask's opt-in
`narrow` included.

> **Checked by:** `TestUIList_ListsInstalledPackagesWithWhatFailsTheirCheck`, `TestUIList_NamesSourceRequiresAndReferences`,
> `TestUIList_PassesHostSourcesAndHostActsThrough`, `TestUIList_PassesAnEntrysNarrowedScopesThrough`,
> `TestUIList_ListsAVerticlesUIBlocksAndCompositions`, `TestAllowed_ABrokenUnadmittedPackageTakesNothingAway`,
> `TestUICat_ServesAMembersBytesAndNothingElse`, `TestUICat_OnlyUsablePackagesAndByNameDirOrID`,
> `TestUICat_AReferenceNamingTwoPackagesIsRefused`, `TestUICat_SeveralMembersInOneCall`,
> `TestUIList_MembersOnlyForUsablePackages`, `TestUIList_APackageWithAClimbingMemberNameIsRefused`,
> `TestForeignControl_TheOwnerMustBeInstalledAsPinned`, `TestForeignControl_ARefusedOwnerRefusesItsViewsToo`,
> `TestInstall_RefusesAPackageWhoseRequiresAreNotMet`, `TestPackages_OneUsableInstallPerPackage`,
> `TestPackages_AnUnusedInstallNamesTheOtherInstall`, `TestUIList_SealedAtIsTheSealClaimsWhen`.

### 6.1 Which kernel

A cockpit MUST NOT reimplement kernel logic, and MUST NOT let which kernel build it runs against be
a question an operator can answer wrongly. Which build wrote a store decides whether that store
reads as populated or as empty-with-exit-0 (kton §11), and a version too old for a surface the
cockpit depends on used to reach a session as a usage error rather than an explanation.

This implementation meets both by **linking** the kernels — `kton.dev/plankton`, `kton.dev/nekton`
and `kton.dev/kton` are compiled in, so a missing surface is a build failure and a mismatched
version cannot exist at run time. That is one way of meeting the clause, not the clause: a cockpit
that invokes binaries meets it by refusing anything but the build its configuration names, never one
from `$PATH`, and by checking the version on the path a session actually takes.

> **Checked by:** `TestKernel_TheBinariesAreTheKernelGoModRequires` (the reference binaries the
> fixture runs are built from the module version go.mod requires), `TestAuthor_MatchesTheReferenceCLI` (the
> linked write path produces the same foton id as the reference binary does).

### 6.2 Vocabulary tools

An operator MAY start the tool transport with the allowed packages' words as tools of their own
(`cockpit mcp --vocabulary`): one tool per query a package brings (`ask_<name>`, run as `ask sparql
--name <name>`, its `$VAR` parameters as arguments) and one per template (`say_<name>`, its fields as
arguments). Each is one of the three verbs with some arguments fixed, never a fourth: it reaches the
same handler, under the same ceilings, as `cockpit_ask` or `cockpit_say` would.

What the operator fixes when starting the server — the identity every claim is signed as (`--as`),
the scope the templates chain into and are about by default (`--scope`), the value of a query
parameter (`--bind VAR=VALUE`) — MUST hold for every call over that server and MUST NOT be in a
tool's arguments. With `--as`, `cockpit_say` signs as that identity too, and a call naming another
identity MUST be refused: a session that cannot choose its key cannot sign as the repository or as
another lane. An argument a tool's schema does not name MUST be refused, so a typed-wrong field is
not a claim saying less than meant. A scope the configuration does not name MUST be refused when the
server starts, not on the first call.

An operator MAY also give the tool transport one listing (`cockpit mcp --ui`): `cockpit_ui_list` answers
what `ui list --json` prints (§12.5), so an agent that draws the repository reads what its packages
declare instead of their folders. It takes no argument, changes nothing, and lists a package's
declarations only where the configuration admits it and it passes its check. It is a listing, not a
verb; without `--ui` it is not there.

> **Checked by:** `TestMCP_VocabularyToolsAreTheVerbsWithArgumentsFixed`,
> `TestMCP_TheVocabularyIsOptInAndItsOptionsAreChecked`, `TestMCP_AQueryToolRunsWithTheServersBinding`,
> `TestMCP_TheUIListIsOptInAndIsTheCommandLinesListing`.

A verticle (ktonpkg profile `verticle`) MAY declare its MCP tools itself (`mcp/<name>.json`: a
description, an input schema, and a `bind` from the query's `$VAR` or the ray's holes to input
fields). The server MUST serve such a tool under the declared name and schema, in place of the tool
it would derive, and MUST NOT serve two tools of one name. A tool bound to a ray runs code, so it
MUST be served only when the operator starts the server with `--runs`, never because the package is
allowed: `--runs` also derives a tool `run_<name>` for an installed workflow that declares none. A
ray tool runs as `workflow run` does — every step a recorded run — in a directory named after its
first required input, and an optional hole left out takes the package's default. A control is not
served yet, and the server says so when it starts.

> **Checked by:** `TestMCP_AVerticlesDeclaredToolsAreServed`, `TestMCP_ADeclaredRayToolRunsItsSteps`.

### 6.3 Builds: which modules a binary holds

Which modules a cockpit binary holds is decided when it is built (ADR-033). One checked-in catalog,
`cockpit/buildgen/catalog.json`, lists every unit (its name, import path, Go module and the units it needs) and the
presets (minimal, recorder, lanes, full). A unit's name is the word everything uses: `--with`, the catalog,
`claims.allowedModules`, `version --json`'s `modules`; a unit that registers a `module.Module` MUST register it under
that name. Every preset's main is generated from the catalog and checked in, at a path that ends in `cockpit`
(`cmd/cockpit` is `minimal`), and MUST be what the generator writes. A unit another unit imports MUST be under that
unit's `needs`, so a build that holds one holds both.

`cockpit build [--preset P] [--with a,b] [--without c] [--file F] [-o FILE] [--version V] [--from DIR] [--goos/--goarch]`
(the `build` module, in the `full` preset) and `go run ./cmd/buildgen …` (the same, from a checkout) build any
combination: the preset (`minimal` when none) plus the units added and removed, and every unit a held unit needs,
which it adds and says. It writes a main and a go.mod into a temporary directory (`--from` replaces the cockpit's
modules with the checkout's folders), builds, and runs the binary. It MUST refuse
- `build.unknown` for a name that is no unit or preset of the catalog, or a unit the catalog names but no build can
  hold yet, before anything is written, naming the catalog's names;
- `build.needs` for a unit left out (`--without`) that a held unit needs;
- `build.nogo` when no Go toolchain is on `PATH`, naming the Go version needed and the released preset binaries;
- `build.check` when the binary does not say exactly the preset and modules asked for, a unit that registers a
  module is not registered under its name, or a module is registered that the build does not hold; the binary
  never reaches the output path, and a file already there stays as it was. A build is put at the output path only
  after its check passed, replacing what was there at once (a rename). A build from a checkout says the checkout's
  commit, with `+dirty` when the checkout is modified.

> **Checked by:** `TestCatalog_PresetMainsAreWhatTheGeneratorWrites`, `TestCatalog_EveryUnitIsAPackageOfItsModuleAndItsNeedsClose`,
> `TestCatalog_RefusesANameTwiceAndWhatItDoesNotKnow`, `TestBuild_EveryPresetMainHoldsItsPreset`, `TestResolve_APresetPlusChanges`,
> `TestResolve_RefusesAnUnknownNameAndAMissingNeed`, `TestParseArgs_AFileThenTheFlags`,
> `TestCheck_RefusesABinaryThatDoesNotHoldWhatWasAsked`, `TestBuild_AGeneratedBuildSaysWhatItHolds`,
> `TestBuild_RefusesABinaryThatDoesNotHoldWhatWasAskedAndKeepsWhatWasThere`, `TestBuild_RefusesWithoutAGoToolchain`,
> `TestRevision_AModifiedCheckoutIsDirty`,
> `TestModule_AOneCommandModuleTakesItsArgumentsWhole`.

### 6.4 Module tools, and a module that is off

A linked module is off in a repository until its configuration turns it on (ADR-033 section 7): by its own section
where it has one (§5.8; the section named in the file), otherwise by its name in `claims.allowedModules`. A module's word that needs it on MUST then be refused `module.off`, its reason naming the
configuration line that turns the module on.

A module MAY bring MCP tools (`module.Module`'s `Tools`, ADR-033 section 8). `cockpit mcp` MUST serve each as
`<module>_<name>` only where the module is on, and MUST ask that again on every call, so a module turned off since
the server started is refused `module.off`. A tool is the module's Go API with a schema: a call's arguments MUST be
decoded strictly into the tool's input, and an argument it does not name, or any argument to a tool that takes
none, MUST be refused. A module tool MUST NOT take a name of the core's tools (`cockpit_…`), and two tools the
server serves (the core's, the vocabulary, run and declared tools of §6.2, the modules') MUST NOT share a name: the
server refuses to start. Registering a module MUST be refused (a panic from `module.Register`) for a tool without a plain name
(lowercase letters, digits, `_`) or a handler, a tool named twice, or an input that is not a struct.

A module tool signs nothing, unless it declares that it signs (`Signs`). Such a tool is a verb in ADR-009's sense
(ADR-036 section 2): it signs through the core with the repository's identity, and it MUST be served only where the
module is on and the configuration's `verbs` names it as `<module>.<name>`; a call once `verbs` no longer names it
MUST be refused `verb.disabled`. A session cannot turn it on: `verbs` is the configuration's. A module's words enter
`verbs` through its own configuration (ADR-033 section 1.2, §5.8): `"<module>.<name>": true`, off otherwise.

A module that turns a verified record into something of its own reads it as `cockpit.Record` (ADR-036 section 3):
the record's id, command, environment and files by path and hash, as the core read them, nothing added.

> **Checked by:** `TestModuleToolOff_OffUntilConfiguredAndASigningToolIsAVerb`,
> `TestModuleToolOff_ItsOwnSectionTurnsAModuleOnAndVerbsTurnsItsSigningToolOn`,
> `TestMCP_AModuleToolIsServedOnlyWhereTheModuleIsOn`, `TestMCP_AModuleToolThatSignsIsAVerbUnderTheCeiling`, `TestMCP_AModulesOwnSectionTurnsItOn`,
> `TestMCP_AModuleToolCannotTakeACoreToolsName`, `TestMCP_NoTwoToolsOfOneNameAcrossVocabularyAndModules`,
> `TestOneToolPerName_RefusesTheCoresNamesAndAnyNameTwice`,
> `TestRegister_ToolsAreNamedAndChecked`,
> `TestRecordOf_IsTheRecordAsRead`.

## 7 publish

Records a result as a signed foton, and commits, pushes and locates the bytes it describes.

### 7.1 What the caller supplies

Repo-relative input paths, repo-relative output paths, the command, and optionally an environment
reference and a corpus. **Nothing else.** The caller MUST NOT supply a signing key, a commit, a
permalink, or a foton id; the cockpit owns all of them.

A step that was not recorded as it ran but declared afterwards says so: `declared` is `hand` (written by a
person) or `heuristic:<name>` (inferred by the named heuristic). Absent, its signer did not declare it; that
alone does not say it was observed (older records and other tools lack the field). It is part of the signed
descriptor, so a declared step is another record than the same step observed. A declared step MUST NOT be
run, also where the cockpit runs commands (§10); it records no environment but one its caller asserts, and
takes no outputs only a run finds (`outputDir`, `outputsIn`); any other value is refused. A declared step is
no reproduction: the count of distinct producers (`ask reproductions`, the corpus check) leaves it out and
says how many it left out (`excludedDeclared`).

> **Checked by:** `examples/01-publish`, `TestPublish_RecordsASignedFotonAndPushesIt`,
> `TestPublish_ADeclaredStepSaysSoInItsRecord`, `TestReproductions_ADeclaredStepIsNoReproduction`,
> `TestContainer_ADeclaredStepIsNotRun`, `TestContainer_ADeclaredStepRecordsNoImageItDidNotRunIn` (`-tags docker`).

A corpus entry names what the result stands on: a record, claim or file by its whole id (`sha256:` and 64 hex
digits), or something named by IRI, as a ref field of `say` takes (§8). The cockpit MUST refuse any other entry
before anything is written, as `argument`, naming the entry: an empty one, bare hex, a short id or other text
would be written into the corpus manifest as given and recorded as a basis that links to nothing. A short id, or
bare hex, that one record or claim of this repository's registry begins with is answered with that whole id, as
`say` answers it, and never completed in its place. Unlike a ref field of `say`, a CURIE is not taken: the corpus
manifest is written as given, and no kernel resolves it through the alias file. For the same reason a whole id
MUST already be in the kernel's normal form (lower-case `sha256:` and hex, nothing around it): one the kernel
would fold into that form (`SHA256:`, upper-case hex, a trailing space) is refused, naming the normal form.

> **Checked by:** `TestPublish_ACorpusEntryIsAWholeIDOrAnIRI`, `TestShellPublish_RefusesACorpusEntryThatIsNoWholeID`.

A linked module MAY propose the corpus ([ADR-032](../docs/decisions/adr-032-a-module-may-propose-a-publishs-corpus.md)):
where the caller gives none and does not turn the proposal off (`noModuleCorpus`, `--no-module-corpus`), the
cockpit MUST ask the `Corpus` hook of every linked module that `claims.allowedModules` names, by module name,
after the request is checked and before anything runs, is written or signed, and MUST NOT ask any where a corpus
is given or the proposal is off: a given corpus is signed as given, and with the proposal off the corpus is exactly
what was given. Each proposed entry is checked as a given one is (`argument`, naming the entry and the module); an
id an earlier entry named is left out. The cockpit MUST print each entry on stderr before it signs, as
`corpus: <says> · <short id> (<module>)`, and answer them as `corpusFrom` (`{id, module, rule, says}`); the record's
corpus stays the list of ids. A hook's refusal stops the publish with its code and reason, any other error of a
hook as `module.corpus` naming the module, and a rule or text of an entry that is not one line as `module.corpus`;
in each case nothing is written or committed. A ray records no corpus, and no hook is asked for one; every other
caller of publish (a workflow step, `run`, serve) follows the same rule.

> **Checked by:** `TestPublish_AModuleProposesTheCorpusWhenNoneIsGiven`, `TestPublish_AGivenCorpusWinsOverTheModules`,
> `TestPublish_NoModuleCorpusSignsNoCorpus`, `TestPublish_AModulesRefusalOrErrorStopsThePublish`,
> `TestShellPublish_SignsAndPrintsWhatAModuleProposes`, `TestShellPublish_AModulesRefusalStopsIt`.

An input MAY be known by hash only: `hashOnly` (Go `PublishRequest.HashOnly`, MCP `cockpit_publish`'s `hashOnly`,
serve's `publish`, `publish --hash-only FILE`, repeatable, which also makes FILE an input) names inputs the record
names by hash that MUST NOT be committed and MUST get no locator, such as a file git ignores or data its owner does
not share. Each MUST be one of the inputs, else `argument`; a ray takes none (`argument`). Nothing about it is written
into the record: its entry is a path and a hash as a committed input's, and the record differs from the one the same
call with the file committed gives only by that file's locator. Unlike `Regenerable` (§7.5, Go only), whose files
anyone holding the repository writes again byte for byte, a hash-only input carries no such claim: whoever checks
the record has to get its bytes some other way, and the store holds nothing of it (`status`: `untracked`, unless it
was committed before). It is on every surface because a person keeping a file out of the repository is as likely
as a module.

> **Checked by:** `TestPublish_AHashOnlyInputIsNamedByHashNeverCommitted`, `TestPublish_ARayWithHashOnlyIsRefused`,
> `TestMCPWire_PublishTakesHashOnly`, `TestShellPublish_HashOnlyIsAnInputNeverCommitted`.

A result that depended on state the record cannot pin (a host, a database, the network) says so with
`conditions`, a list of `{kind, ref}` (`--condition KIND[=REF]`, repeatable, on `publish` and on both forms of
`run`). The cockpit MUST write them as the foton's `protocol.conditions` exactly as `plankton author --statement
v1 --condition` does (kton §6.2), and adds no rule of its own: it hands the kernel the conditions in canonical
order, an empty list as none (the kernel refuses `[]`), and surfaces the kernel's refusal (a condition without a
kind, a duplicate) as `kernel`. They are covered, so a conditional record is another foton with another action key
than the same call without them, and kton counts it as no reproduction. The answer names them (`conditions`) as the
recorded foton holds them. A ray
takes none.

> **Checked by:** `TestPublish_AConditionIsCoveredInTheFoton`, `TestPublish_AnEmptyConditionListIsNoCondition`,
> `TestPublish_TheKernelRefusesADuplicateCondition`, `TestParseCondition_ReadsKindOrKindEqualsRef`,
> `TestMCPWire_PublishTakesConditions`, `TestShellPublish_TakesRepeatedConditions`,
> `TestRun_TakesConditionsAndRefusesOneWithoutAKind`, `TestRun_AStepRecordsItsConditions`,
> `TestRun_ARunFolderRecordsItsConditions` (`-tags docker`).

Where the cockpit runs the command (§10), each of its stdout and stderr is read to the end but only the first
64 KiB (`executor.OutputLimit`) is kept, whatever the executor; the answer's `stdout` is that part and
`stdoutTruncated` says it was cut. Stdout is not part of the record, so the record is unchanged.

> **Checked by:** `TestCapture_ARealChildPrintingMoreThanTheLimitIsBounded`,
> `TestExecutor_StdoutIsBoundedInTheAnswer`, `TestContainer_OutputPastTheLimitIsBounded` (`-tags docker`).

### 7.2 What is proven and what is attested

The output hashes are computed by the substrate from the bytes on disk and may be relied upon.

The command, the environment, and the *selection* of inputs are attested by the signature and must
not be relied upon as proven. An omitted input produces a foton that understates what the result
depended on, and nothing in the record reveals it.

This clause places no requirement on an implementation — there is nothing for a cockpit to do
differently — so it carries no check. It is addressed to whoever reads a record, and it is here
because a guarantee whose limit is left unstated is read as covering more than it does.

> **Not guaranteed:** that the declared inputs are all the inputs. §10.3 narrows this when the
> cockpit runs the command itself, and narrows it only to what *changed*.

### 7.3 Paths the cockpit refuses

A publish MUST refuse, before touching git, the substrate, or any container:

- an absolute path, or one escaping the repository;
- a path that could be read by git as a flag rather than a path;
- anything inside the configured keys directory, or with a `.key` extension anywhere;
- anything inside `.git`;
- the cockpit's own configuration.

Every denied path MUST be reported at once, not just the first.

> **Checked by:** `TestPublish_RefusesToCommitSigningKey`, `TestPublish_RefusesLeadingDashOutput`,
> the `TestValidatePublishPath_*` family.

> **Not guaranteed:** this is a path check, never a content check. Copying a key's bytes into an
> innocuously named file and publishing that is not caught, and closing it needs a different
> mechanism.

### 7.4 Ordering and failure

A publish persists twice: the files, then the registry entry — because the foton embeds locators
that must exist before it is authored. Consequently (in git terms, two commits):

- the returned `revision` is the **second**, the repository's real state after the call;
- the foton's own embedded locators pin the **first**;
- both resolve, since the bytes are identical in either.

One commit is not possible while a locator names the commit that holds the bytes: the foton's id covers its
locators, so it depends on the first commit's id, and a commit cannot hold an object that names that commit.
The second persist carries the foton, its evidence and anchor, the union, and the claims the publish was given
about the foton (§7.9): a step is two commits, its files and then its foton with its words.

Both commits are headed by the step's words: the files commit's message is
`files: <words>`, the record commit's `kton: <words>`, the same text in both. The words are the publish's claims
(§7.9) in the order given, each with its text (§12.1): the first heads the step, its first line escaped and cut at
72 characters (`…` where cut), and every other is a block of the body, `<template> of this step:` over its text,
escaped and indented as §12.1 requires. A heading that was cut, or a first text of more than one line, is in the
body in full before the blocks. The cockpit names no template (§1.2): which claim heads the step is the caller's
order, so a caller that wants the description as the heading and the rationale below sends `describes`, then
`rationale`. A step without words (no claims, or none with text) is headed by its command: `files: <cmd>`,
`kton: <cmd>`, its first line escaped and cut the same way.

A caller MAY name the heading itself: `heading` (Go `PublishRequest.Heading`, MCP `cockpit_publish`'s `heading`,
serve's `publish`, the JSON form, `publish --heading TEXT`). When it is given and not blank, its first line that is not
blank, escaped and cut at 72 characters, heads both commits, and every claim with text is a block of the body, the
first one included; nothing of the heading goes into the body. A step with only a rationale or a based-on is then
headed by what the caller chose (the story editor: the description, else the command), not by that claim. A ray
takes no heading (`argument`). `version --json` and serve's `initialize` list the feature `publish.heading`.

> **Checked by:** `TestPublish_ReturnsTheActualFinalCommitSHA`, `examples/01-publish`,
> `TestPublish_ClaimsAboutTheFotonGoInItsCommit`, `TestPublish_WithoutClaimsTheFotonCommitHasNoBody`,
> `TestStepMessage_HeadsTheStepWithItsFirstWords`, `TestStepMessage_AHeadingHeadsTheStepAndEveryClaimIsABlock`,
> `TestPublish_AHeadingHeadsBothCommits`, `TestMCPWire_PublishTakesClaims`, `TestShellPublish_TakesClaimsWithSet`,
> `TestVersionAndServe_ListThePublishWords`, `TestPublish_ARayWithAHeadingIsRefused`,
> `TestShellPublish_ARayWithAHeadingIsRefused`.

If the repository does not persist (§12.1), there is no revision and the cockpit MUST return no
locators. It MUST NOT pin them to the current head: a locator naming a revision that does not contain
the bytes is the failure locators exist to prevent.

> **Checked by:** `TestPublish_WithCommitsOffTheRecordIsStillMadeButCarriesNoLocators`.

### 7.5 The execution environment

`envRef` names where the work ran: an OCI image digest, a nix store path, a run-server id. Without an
environment class (`environment.spectrum`) it is covered (kton §6.5), so the same command in a different
pinned environment is a different foton.

With a class, the record covers the class and not the image (ADR-010): on `foton/v1` the cockpit MUST leave `envRef` out of the record and attach it as this producer's signed
`kton-env/v1` statement, so runs in images of one class are one record. A class MUST be a content hash in
canonical form, and a blank `envRef` MUST be refused. A reader takes such a statement only through the
kernel's `foton.ReadEnv`: only about that record, only from a key that also signed it, and only under a key
the reader's trust tiers name; `ask` shows each such account.

> **Checked by:** `TestAuthor_WithoutAClassTheImageIsPartOfTheRecord`,
> `TestAuthor_RefusesABlankImageAndAClassThatNamesNothing`, `TestConfig_SpectrumIsACanonicalContentHash`,
> `TestAuthor_MatchesTheReferenceCLI`, `TestAuthor_WithAClassTheImageIsCarriedAndTwoImagesAreOneRecord`.

It is supplied per call, because a session works across many environments and no configured value
could be right for all of them. Like the command, it is attested.

The class MAY be supplied per call too (`environment`), because it belongs to the tool that ran and a
recorder publishes for several tools; omitted, it is `environment.spectrum`. It MUST be a content hash in
canonical form. When the cockpit runs the command itself in a repository that configures a class, a
different one MUST be refused.

> **Checked by:** `TestPublish_TheCallerNamesTheEnvironmentClass`.

An `oci://` reference MUST carry a digest. A tag names whatever it points at today, so a reproduction
committing to "that image" commits to nothing. Other forms are passed through uninterpreted.

> **Checked by:** `TestPublish_TheCallerNamesTheEnvironmentAndItReachesTheFoton`,
> `TestPublish_RefusesASuppliedEnvRefWithoutADigest`, `TestPublish_AcceptsANonOciEnvironmentReference`,
> `TestPublish_TheEnvironmentPinChangesTheFotonIdentity`.

Where the cockpit ran the command itself (§10), it MUST record the environment it ran in and MUST
refuse a supplied value naming a different one.

> **Checked by:** `TestPublish_WillNotRecordAnEnvironmentOtherThanTheOneItRanIn`.

A packaged step that names its image (ktonpkg `Protocol.Image`) MUST run in that image or not at all:
where it differs from `execution.image`, or the repository runs steps with an executor that runs without an
image (§10.5), `workflow run` MUST refuse before staging anything rather than run the step somewhere else.

A folder bound to a folder slot (a slot ending in `/`) MUST reach the step file by file: every regular
file in it is an input under the slot, so the run records each one, and a link in it MUST be refused. An
optional folder left open stages nothing, and what an earlier run left under a folder slot MUST be gone.

> **Checked by:** `TestWorkflowRun_AStepInAnotherImageIsRefused`,
> `TestHost_AWorkflowStepRunsOnTheHostAndOneInAnImageIsRefused`, `TestExpandDirSlots_EveryFileIsAnInput`,
> `TestExpandDirSlots_ALinkInTheFolderIsRefused`, `TestExpandDirSlots_AFolderLeftOpenHasNoFiles`,
> `TestExpandDirSlots_ALastRunsFolderIsCleared`,
> `TestMCP_ADeclaredRayToolRunsItsSteps` (`-tags docker`).

A packaged step that declares conditions (ktonpkg `Step.Conditions`, literal `{kind, ref?}` values such as the
host it must run on or the session it belongs to) MUST record exactly those as its foton's `protocol.conditions`
on every run, `workflow run` and a listener's run alike, handed to the kernel in canonical order
(`core.SortConditions`) as the conditions of `publish` are (§7.1); a step that declares none records none.
`workflow run` takes no conditions of its own, so a step's are its package's and nothing is combined; the
answer names each step's recorded conditions (`conditions`).

> **Checked by:** `TestWorkflowRun_AStepRecordsItsDeclaredConditions`, `TestStepConditions_TheKernelsOrderAsACopy`.

A folder hole MAY be bound to a git range, `range:<since>..<C>` ([ADR-030](../docs/decisions/adr-030-a-git-range-input.md)),
through `workflow run --bind`, the Go bindings and a workflow tool over MCP alike: `workflowmod` reads the form,
not a transport. Bound to a file slot or a parameter, the form MUST be refused (`workflow.range`), so `range:`
never reaches a step as a path or a string. Before anything is staged or journaled, the run MUST refuse with
`workflow.range` a side that is not a full commit hash (40 or 64 hex digits; a ref or a short hash names
something that moves), a side that is not a commit of this checkout, a `since` that is not an ancestor of C, a
`since` equal to C, and a repository whose backend has no `backend.RangeWriter` (`local`, improve).

The backend writes the range into the run's own folder, `<run>/.range/<hole>/`, and the hole is bound to that
folder as to any other (staged file by file, as above). The folder is a shallow bare repository of regular
files, no directory empty: one pack and its index holding every commit, tree and blob of `since..C` and each
boundary commit (`git rev-list --boundary C ^since`: `since`, and any parent outside the range of a commit in
it) with its full tree, root tree included; `shallow` naming the boundary commits; `refs/heads/range` at C,
loose; one `packed-refs` holding `refs/range/since` and one `refs/range/boundary/<hash>` per boundary commit,
sorted by name under git's header `# pack-refs with: peeled fully-peeled sorted `; `HEAD` pointing at
`refs/heads/range`; and `config` with `bare = true`. Every range MUST have the same paths (those five, and the
pack and its index under `objects/`), so a range written where another was replaces it path for path. Its bytes MUST follow from the range alone: pack version 2 without deltas,
objects in hash order, each object zlib-wrapped in stored blocks only, an index version 2 (with the
large-offset table past 2 GiB), the pack named by its checksum, and `packed-refs`, `refs/heads/range`, `shallow`, `HEAD` and
`config` as fixed text, boundary commits in hash order. The git backend writes the pack and its index itself, reading
objects with `rev-list` and `cat-file --batch`, never with `git pack-objects`. The boundary commits are in the
folder only so a diff has a base: the range is `git log range --not --glob='refs/range/boundary/*'`, and a
step MUST exclude every boundary commit, not only `since` (`since..range` also lists the fork point of a
branch merged after `since`). `git diff since range` is the change the range made.

Every file of the folder MUST be recorded by hash. The pack and its index (the files under `objects/`) MUST
NOT be committed or located: their bytes follow from the range, so anyone holding the repository writes them
again byte for byte with the same `RangeWriter` on the same range. The folder's `packed-refs`, `refs/heads/range`,
`shallow`, `HEAD` and `config` MUST be committed like any input: they name the range (`since`, C and every
boundary commit) a reader writes the pack again from, and a later range run in the same folder replaces them. The core takes such files as `PublishRequest.Regenerable` (Go only; each
MUST be one of the inputs, else `argument`). The run MUST remove a step's staged `objects/` once the step is
published, and `<run>/.range/<hole>/` when the run ends, however it ends, so no uncommitted file of a range
stays in the work tree.

Known limit: objects are stored uncompressed, so while a step runs the folder takes about the size of the
range's objects plus one full tree per boundary commit on disk, twice (written, then staged).

> **Checked by:** `TestWorkflowRun_ARangeBindsAFolderHoleAndTheStepReadsIt`,
> `TestWorkflowRun_ASecondRangeInTheSameFolderReplacesTheFirst`,
> `TestPublish_ARegenerableInputIsRecordedNotCommitted`,
> `TestWorkflowRun_ARangeIsRefusedBeforeAnythingIsStaged`, `TestMCP_ADeclaredToolTakesARangeForAFolderOnly`,
> `TestRangeBindings_RebindTheFolderHoleToTheRunsRangeFolder`,
> `TestRangeBindings_RefusedWithoutAWriterAndOutsideAFolderHole`, `TestBinding_TakesTwoFullHashesOnly`,
> `TestWriteRange_TheSlotIsTheRangeAndGitReadsIt`, `TestWriteRange_TheBytesFollowFromTheRange`,
> `TestWriteRange_RefusesWhatIsNotARangeOfThisCheckout`,
> `TestPackIndex_AnOffsetPast2GiBIsInTheLargeOffsetTable`.

A folder hole MAY also be bound to the checkout form `range:@remote..@head` ([ADR-030](../docs/decisions/adr-030-a-git-range-input.md)
item 9, as amended): `since` is the head of the checkout branch's remote-tracking ref as last
fetched (`refs/remotes/origin/<branch>`, the branch `repo.branch` names, else the one checked out), C the checkout's `HEAD`.
These two names are the only ones: any other `@` name, or one mixed with a field, MUST NOT be read as a range.
`workflowmod` MUST resolve the form at the run's start (a listen rule resolves it when it matches, §12.7) to two
full hashes through the backend's optional port `backend.CheckoutRanger`, and MUST then bind exactly
`range:<since>..<C>`, checked and recorded as above; the run's answer names the resolved range. The resolution
MUST NOT fetch or ask the remote (a fetch would move `since` while it is resolved), and MUST be refused
`workflow.range`, naming what is missing, when the backend has no `CheckoutRanger` (`local`, improve), when no
branch is checked out or configured, when there is no remote-tracking ref (never fetched, or no such branch on
the remote), and when `since` equals C (nothing committed since the last push: the empty range).

> **Checked by:** `TestWorkflowRun_TheCheckoutRangeIsTheCommitsSinceTheLastFetch`,
> `TestCheckoutRange_IsTheTrackingHeadAsFetchedAndHEAD`, `TestCheckoutRange_RefusedWithoutATrackingRefOrABranch`,
> `TestCheckoutRange_RepoBranchNamesTheTrackingRefOverTheCheckedOutOne`,
> `TestFields_TheCheckoutFormIsTheOnlyAtName`, `TestRangeBindings_RefusedWithoutAWriterAndOutsideAFolderHole`.

### 7.6 Publishing a ray *(optional)*

Rays are the ray module's (§12.11, [ADR-036](../docs/decisions/adr-036-rays-are-a-backend-neutral-module.md)). `publish`
with `kind: "ray"` is, from v0.5.39 until v0.5.40, an alias of
`cockpit ray extract` that says so on stderr; its rules are §12.11's.

### 7.7 Work that is already a record

The registry may already hold the foton a publish computes: the same inputs, outputs and protocol,
recorded by somebody else (the reference run of an installed package, re-run by its user) or by
this repository at an earlier commit. The id is the same; the carried locators are not, because
each pins its own repository's commit (kton §6.1). The kernel never merges signatures across
differing signed bytes.

- If the stored record does not yet carry this repository's signature, the cockpit MUST sign the
  **stored** payload and add that signature to the record (the kernel's `Registry.CoSign`), and MUST
  report `coSigned: true`. The
  stored record's locators are kept; this repository's are not recorded in it.
- The cockpit MUST NOT report a publish as done when the record it names does not carry its
  signature afterwards. "Already there" is a success to the registry, not to the caller.
- Publishing one's own work again is not a co-signature.

> **Checked by:** `TestAuthor_CoSignsWorkTheRegistryAlreadyHolds`,
> `TestAuthor_RepublishingOwnWorkIsNotACoSignature`, `acceptance/raute-scope`.

### 7.8 Publishing relative to a base *(optional)*

A call MAY name a `base`: a repo-relative directory the work ran in. Its inputs, outputs, `outputDir` and
`outputsIn` are then given relative to `base`, `cmd` is the command as run in it, and the record keys its
paths relative to `base`. The same call in two directories, or two repositories, is then one computation:
one action key (kton §6.3), and with the same outputs one record. Where `base` was is not part of the
record; the locators still say where the bytes live in the repository.

- `base` MUST be a directory inside the repository, and MUST pass the same path checks as a published path
  (§7.3).
- A path that leaves `base` MUST be refused: a record's paths never escape upward (kton §6.1). A call that
  reads above its directory needs a `base` that holds everything it touches; that call depends on the layout
  around it, and its key rightly says so.
- `cmd` MUST NOT reach above `base` either (`..` as a path step, `--data=../x`, `cd ..`), and such a call MUST
  be refused: a file it reads there is in no path of the record, so two repositories with different such files
  would share one action key. The check covers what the command line says; what a program opens on its own is,
  as without a base, what the record's declared inputs vouch for.
- When the cockpit runs the command (§10), it MUST run it in `base`; the record keeps `cmd` as given.

> **Checked by:** `TestPublish_TheSameCallUnderTwoBasesIsOneComputation`,
> `TestPublish_ABaseAndItsPathsStayInsideTheRepository`, `TestPublish_ACommandTheCockpitRunsRunsInItsBase`.

### 7.9 Claims about the published foton *(optional)*

A publish MAY carry claims about the foton it records (`claims`: Go `PublishRequest.Claims`, MCP
`cockpit_publish`'s `claims`, the frontend protocol's `publish`, `publish --claim TEMPLATE --set FIELD=VALUE`
on the command line), such as the step's description and rationale (§8.6), so that a step and its words are
one write. Each is what `say` takes without a subject (`template`, `fields`, `scope`, `as`, `expectTemplate`,
`expectPredicate`, `expectRevision`, `unlessSaid`): its subject is the new foton, which has no id until it is
authored. `version --json` lists the feature `publish.claims`.

- **Every claim MUST be checked before anything runs, is written or committed**, as a batch's are (§8.9): say
  MUST be on (`verb.disabled`), the template allowed, the fields whole ids where they look like ids, `as` a key
  of the keyring, a named scope one this repository knows (`scope.unknown`), the default scope's branch readable
  (`scope.nobranch`), every key open, and each claim built once, unsigned, about a stand-in for the foton, so a
  required field left out or a template that is not the one expected (`template.changed`) refuses too.
  `reproduces` MUST be refused (`argument`): it runs a reproduction. The refusal names the claim (`claim N: …`)
  and nothing is run, written or committed. A ray takes no claims.
- **They are signed once the foton is stored, as one batch** (§8.9: one store, chained in the order given within
  a scope, each with its evidence and anchor), and **committed in the foton's commit** (§7.4), which with the
  files commit is headed by the claims' words or the request's `heading` (`kton: <words>`, `files: <words>`, §7.4). The answer gives them as `claims`, in the order
  asked, each as `say` answers it.
- With `unlessSaid` a claim this key already said about the foton is not signed (§8.10); about a new foton
  there is none, so only a foton that already was a record here (§7.7) or a retried publish can have one.
- **A refusal once the foton is stored** (the store refusing a claim, a claim's evidence or anchor, the commit)
  MUST NOT lose the foton: it is committed, with any claim the batch stored, in the foton's commit, and the
  refusal names it as `foton` beside the batch's stored fields (§6) and says it is signed and stored, so a caller
  says the rest of the claims and does not publish again.

> **Checked by:** `TestPublish_ClaimsAboutTheFotonGoInItsCommit`, `TestPublish_ABadClaimRefusesBeforeAnythingIsWritten`,
> `TestPublish_AFailedFotonCommitNamesTheFotonAndTheStoredClaims`, `TestMCPWire_PublishTakesClaims`,
> `TestShellPublish_TakesClaimsWithSet`.

## 8 say

Binds a claim to a record.

The subject MUST be a record or claim id (`sha256:<hex>`, read in lower case), an IRI, or a file in
the repository, which stands for the hash of its bytes; the answer then reports the path it resolved
(`resolvedFrom`). This holds for every form of say. Anything else MUST be refused, never signed as a
literal: a claim about the text of a path is about nothing a query can find.

A content node, `https://kton.dev/o/<hex>` with 64 hex digits (the IRI the projection gives a record or claim,
§9.11, as the threads and lane queries print a thread), MUST be signed as the id it names, `sha256:<hex>` in lower
case, as the subject and as the value of a `ref` field: said as the IRI, an answer on a thread is about another
subject than the thread's id, and nothing that reads the thread by its id finds it. A field of another type keeps
its text.

> **Checked by:** `TestSay_AContentNodeIsSignedAsTheIDItNames`.

A value that begins as an id (`sha256:`) and is not a whole one MUST be refused, as the subject and in a
field of any type, in every form of say; in a batch, nothing of the batch is written and the refusal names
the line. A short id MUST NOT be signed in place of the whole one; the refusal SHOULD name the one record
or claim the short id is the start of, when there is exactly one.

A value of a `ref` field MUST be a whole record or claim id (`sha256:` and 64 hex digits), an IRI as a
subject may be one, or a CURIE or term the repository's alias file (`.kton/aliases.json`) resolves, which is
signed as the full IRI it resolves to: the kernel's template set resolves it (`Resolve`) and signs the IRI
(`Spec`, kton v0.5.6), the cockpit resolves nothing itself. Anything else — bare hex digits, a short id, a
CURIE whose prefix the alias file does not declare, any other text — MUST be refused in every form of say,
never signed as a literal that names nothing; a refused CURIE's reason SHOULD name its prefix and the alias
file. A refused bare hex value SHOULD be answered as a short id is, with the whole id when exactly one
begins so.

A file is named by where it resolves: a symbolic link in the repository to a file outside it MUST be
refused, since the claim is shared and a small file's hash can be guessed back. A say MUST read
only a regular file; a directory, a FIFO or a device MUST be refused before it is opened, so a say never
waits on a read that does not end. `ask` reads a file the same way, but may read one outside the
repository: it signs nothing.

> **Checked by:** `TestSay_ASubjectThatIsAFileIsItsBytes`, `TestHash_RefusesALinkOutAndAnythingButARegularFile`,
> `TestSay_AShortIDIsRefusedNamingTheWholeOne`, `TestSay_ARefFieldTakesAWholeIDOrAnIRI`,
> `TestSay_ARefFieldTakesACURIETheAliasFileResolves`, `TestSayForms_ARefFieldTakesACURIETheAliasFileResolves`.

**A ref to nothing is said, and named.** When a `ref` field's value is a whole id (`sha256:` and 64 hex
digits) that nothing the say can see holds, the claim MUST be signed and stored as asked, and the answer
MUST carry one line per such field in `warnings` — `field <name>: <id> names no claim, record or file in this
repository's registries or its federation sources; the claim is signed as given — …` — which the command line
prints on stderr (`warning: `, and in a batch `warning: claim <n>: `), in every form of say: `say`, `say
--batch` (each claim its own lines, once per field), `serve` and MCP (the answer as it is). No setting turns
it off and nothing is refused: which ids a claim may name is not the cockpit's to decide. An IRI is not
looked up. The id is held when a registry holds it as a claim (resolved, or waiting for its predecessor), as
something a claim is about, as a record, or as the hash of a file a record names as an input or an output,
or when the content store (`.kton/blobs`, `.kton/local/blobs`) keeps its bytes. Trust plays no part: an
untrusted claim still exists. This repository's own registries are asked first, through the opens the say makes anyway;
only an id they do not hold is looked up in the federation sources, read once for the say or the batch
(claim registries as the kernel's union, plankton registries as held for the process), beside the commit
and push; a source that cannot be read is named in the line. The derived index (§12.4) is not asked: it is
a cache and may not hold what was signed a moment ago.

> **Checked by:** `TestSay_ARefToNothingIsSaidAndNamed`, `TestShellSay_ARefToNothingIsOneLineOnStderr`,
> `TestServeAndMCP_ARefToNothingIsInTheAnswer`.

A say SHOULD keep the bytes of the files it signs about (its subject when that resolved from a file, and
its `file` fields), so the signed version opens after the working copy changed: a file git tracks in the
content store (`.kton/blobs`), committed and pushed with the claim, as it was signed, uncommitted changes
included; any other (untracked, ignored, or git cannot tell) in `.kton/local/blobs`, this checkout's
only, never shared; one larger than `claims.keepMaxBytes` (64 MiB when not set), a link, or anything when
`claims.keep` is `off`, not at all. It MUST NOT put the bytes of a file git does not track into the shared
store, MUST NOT keep a private key in either store (by its content: a PEM or OpenSSH private key, a bare
hex seed, besides any `*.key`), and MUST NOT keep bytes whose hash the stored claim does not carry. The answer MUST say, per file, its hash, its size and where it was kept (`kept`: shared,
local or no, with why).

> **Checked by:** `TestSay_KeepsTheSignedFiles`.

A say that keeps SHOULD record what it kept, per claim, so a reader who did not make the say learns the
files the claim is about: `{"claim", "files": [{path, hash, size, where, why}]}`, as
the answer's `kept`. This checkout's record, `.kton/local/kept/<hh>/<hex>.json`, lists every file; the
shared record, `.kton/kept/<hh>/<hex>.json`, committed and pushed with the claim, lists only the files git
tracks (kept in the shared store, or not kept although git tracks them: over the limit, keeping off). It
MUST NOT name a file git does not track: an untracked file's name stays in this checkout, as its bytes do.
Tracked means in git's index, committed or staged (#442). In local mode, where there is no
git, every file counts as tracked, so the shared record names every file, as the shared store keeps every
byte: nothing is pushed, but a `dir` federation source reading the folder sees both. The shared store and
the record directory are committed by every say that finds them, so what a say whose commit met git's lock
left behind goes with the next say, as its claim does.
A file not kept although its bytes were the signed ones (over the limit, keeping off) carries in the record
the hash it was signed as, where the say knows it (its subject). With `claims.keep` `off` the records are
still written, every file `where: no`. Each record is written once, through a temporary file and a rename;
one already there is left as it is. A record is not signed: what it says is checked against the claim
when it is read (§9.12).

> **Checked by:** `TestSay_RecordsWhatItKeptSharingOnlyTrackedPaths`, `TestSayBatch_RecordsWhatEachClaimKept`,
> `TestSay_ARecordLeftByAPendingSayGoesWithTheNext`.

For a template with `"replace": "previous"`, say MUST fill `replaces`, when the request names none,
with the newest claim of that template about the same subject that the signing key itself signed
and has not replaced since, and the answer MUST name it (`replaces`). It MUST NOT name a claim
another key signed (ADR-013 A1, A5): the signer is the key the signature verifies under, never the
keyid an envelope declares.

> **Checked by:** `TestSay_ReplacePreviousNamesTheSignersOwnLastClaim`,
> `TestSay_ReplacePreviousNeverNamesAClaimThatOnlyDeclaresTheKeyid`, `TestNewestUnreplaced_SkipsAReplacedNewerClaim`.

### 8.1 The claim ceiling

The configuration names the permitted claim templates. A cockpit MUST refuse any other, and MUST NOT
allow a caller to introduce a claim shape.

The configuration MAY also admit installed packages (`claims.allowedPackages`; `cockpit install
<package-dir> --allow`). An admitted package's templates are permitted, and its queries can be run by
name (§9.9). A package that fails its structural check MUST contribute nothing, and the other admitted
packages MUST keep working. A name two admitted sources bring MUST NOT be resolved by order: it is
offered only qualified, as `<package>/<name>`, for each of them, and `doctor` says so, as it says which
admitted package contributes nothing and why. The collision MUST be named wherever a person meets it,
not left to read as a missing name: `say` of the plain template name refuses `template.collision`, and a
named query (`ask sparql --name`, a workflow query) refuses `query.collision`, each naming the name and both
packages (as `<name>@<label>`) and saying that one must be removed from `claims.allowedPackages`; `doctor` and
`say`'s overview list each collision; `ui list --json` carries `collisions: [{with, kind, name}]` on each
colliding package (absent when none) and its text form says so; and `install --allow` of a package that
collides with an already admitted one still installs but prints a warning naming the collision. Which of
the two wins is the configuration's explicit choice, not install order. Checked by:
`TestVocabulary_ACollisionIsNamedByTheRefusal` and `TestCollision_IsNamedWhereAPersonLooks`. Since the qualifier is a package's own name, two admitted
packages of one name MUST both be refused, so a qualified name never means another key's package. A
template MUST declare the name it is filed under, without `/`, or its package is refused; of one package
installed in several revisions, the latest counts. A qualified template's `nk:template` in the query
view is its qualified name; the signed claim names its predicate, which qualifying does not change. The operator fixes the set either way: by template, or
by the package that carries a whole vocabulary.

The report of `cockpit install` MUST say whether a package that brings templates and queries is allowed, for a
verticle as for a templates package: `allowed yes` (with `added to claims.allowedPackages` when `--allow` added it)
or `allowed no`. A workflow package brings no vocabulary of its own, and its report has no such line.

> **Checked by:** `TestFormatInstall_SaysAllowedForEveryPackageThatBringsVocabulary`.

A linked module's templates and queries are compiled into the binary, and so are the same in every
repository. They MUST be admitted the same way, by naming the module (`claims.allowedModules`), and
MUST NOT be in use otherwise. A module the configuration names but the binary does not link MUST be
refused by name. A name that a module and an admitted package both bring MUST be refused, as two
packages bringing it are.

The templates of installed packages (and of linked modules) come to the core from the packages module,
when the binary links it (`cockpit/defaults` does, `cockpit/packagesmod` is the module, catalog name `vocab`); the core itself
reads only the repository's own templates (`PRINCIPLES.md`, principles 1 and 4). A configuration that
admits packages or modules (`claims.allowedPackages`, `claims.allowedModules`) in a binary that links no
such module MUST be refused as `module.absent`, naming the module and how a binary gets it (§5.8); a
configuration that admits none needs no module.

> **Checked by:** `TestSay_ModuleWordsAreAdmittedByName`, `TestWords_ByKindAndName`,
> `TestTemplates_AdmittedPackagesWithNoProviderIsModuleAbsent`, `TestRefuse_AMissingModuleIsModuleAbsent`,
> `TestTemplates_NothingAdmittedNeedsNoProvider`.

A template MUST name its predicate by full IRI, never by a CURIE. An alias file resolves a prefix
before the claim is built, so the signed record carries the full IRI either way — which means two
repositories with different alias files produce *different* records from the same template text, and
nothing in either record says which file decided. Writing the IRI out removes the resolution step
rather than pinning it.

Published vocabulary is reused rather than minted: kton Annex A asks for it, and a term that
already means this is a term a reader may already know.

> **Checked by:** `TestSay_RefusesATemplateOutsideTheConfiguredCeiling`,
> `TestTemplates_NamePredicatesByFullIRI`, `examples/04-claim-ceiling`,
> `TestVocabulary_AnAllowedPackageBringsItsTemplatesAndQueries` (`-tags docker`),
> `TestShellSay_ListsAnAllowedPackagesTemplatesAndPointsFlagsToTheJSONFields`,
> `TestVocabulary_AClashOrAFailingPackageTakesOutOnlyItself`, `TestVocabulary_QualifiedNamesCannotBeSpoofed`.

### 8.2 The reproduction precondition

For a `reproduces` claim the caller MUST NOT supply the level. The cockpit MUST run the comparison
itself and record what the substrate answers.

The level MUST be read from the substrate's verdict, never inferred from whether a normalizer was
offered: byte-identical outputs are L0 even when one was, because the substrate compares before
consulting it (kton §9). Inferring otherwise mislabels a genuine L0 in any repository with a default
normalizer, which an L0 policy then rejects.

> **Checked by:** `TestSay_ReproducesRecordsL0ForIdenticalBytes`,
> `TestSay_ReproducesRefusesWhenTheOutputsDoNotMatch`, `examples/04-claim-ceiling`.

The answer's `level` (and say's `level` line on the command line) MUST be the level say measured for a
`reproduces` claim and nothing else. For any other template it MUST be empty, even when the template has a field
named `level`: that field is the caller's, signed as given, and is not a reproduction.

> **Checked by:** `TestSay_ALevelFieldOfAnotherTemplateIsNotTheReproductionLevel`,
> `TestShellSay_ALevelFieldIsNotPrintedAsMeasured`.

If the outputs do not reproduce, **no `reproduces` claim is written.** Where the repository admits a
`differs` template (steps@1, §8.12: allowed, with the fields `reproducedBy` and `differs`), say MUST sign a
`differs` claim instead (ADR-037 section 4), filled from its own comparison and never from fields a caller
gives: subject the reproduced record, `reproducedBy` the reproducing record, `differs` a JSON array of the
subject's outputs whose bytes the reproduction did not give (the one compared, and every other whose bytes the
reproducing record does not name), `normalizer` the normalizer the comparison was offered when there was one,
no level. The answer's `differs` lists those paths and its `level` is empty; the commit's subject names the
reproduction and the files (`claim: differs on <subject> (its rerun reproduces other bytes: <paths>)`). Where
no such template is admitted, no claim is written at all (`reproduction.not-met`). Only a comparison whose
outputs do not match is a difference: a call that cannot be compared (a field missing, a hash that fails) or a
level the repository's policy does not take stays `reproduction.not-met`. A difference MUST be grounded in the records, never
in what the caller names: the compared hash an output of the subject, the reproducing record one a key of the
trust tiers verified, and the reproduced file's bytes one of its outputs; otherwise say MUST refuse
`reproduction.not-met` naming which, and sign nothing (#754). `say differs` itself, `SayIn` and a
batch refuse the template (`argument`).

> **Checked by:** `TestReproducesFromRun_ARunThatDiffersIsSignedAsDiffers`, `TestSay_DiffersIsSignedOnlyFromSaysOwnComparison`,
> `TestSay_DiffersOnlyComparesTheSubjectsOwnOutput`, `TestSay_DiffersIsGroundedInTheRecords`,
> `TestStepsPackage_AReproductionThatDiffersIsSignedWithItsDiffers`.

`reproduction.requiredLevel` MUST be `L0` (a claim is written only for byte-identical outputs) or `L1`
(normalized ones too); any other value MUST be refused when the configuration is read, naming the key.
Absent, both levels are recorded.

> **Checked by:** `TestConfig_RequiredLevelIsL0OrL1`.

The normalizer comes with the environment. When the call names none, the cockpit MUST offer
the one of the reproduced run's environment class: the subject foton's `descriptor.environment` (or the
one class all producers of the subject's output agree on), found as a spectrum in an installed package's
latest sealed revision, matched by the hash of its manifest or its ktonpkg id computed from the manifest
itself. Only without such a spectrum does `reproduction.normalizer` apply. The answer MUST say which
normalizer was offered and where it came from.

> **Checked by:** `TestSay_ReproducesThroughTheNormaliserOfTheRunsEnvironment`.

A reproduction at L1 MUST carry the normalizer it was compared under (kton §9, kton #362): the claim's
`normalizer` field is the normalizer potential's id the comparison was offered. A conforming reader rejects an
L1 `reproduces` claim without it, so the cockpit MUST NOT sign one: when the reproduction reaches L1 and no
normalizer is known, or the repository's `reproduces` template has no `normalizer` field (a template from
before it), say refuses `reproduces.nonormalizer`. An L0 or L2 claim names no normalizer, even when one was
offered. The template cannot say "required at L1", so `normalizer` is optional in it and the rule is say's.
`SayIn` writes no `reproduces` claim (`argument`): its level and normalizer are what say measures.

> **Checked by:** `TestSay_AnL1ReproductionCarriesItsNormalizer`,
> `TestSay_ReproducesThroughTheNormaliserOfTheRunsEnvironment`, `TestSayIn_WritesNoReproducesClaim`.

A run folder made with `run new --from` is turned into the claim it can make by the Go function
`Cockpit.ReproducesFromRun(ctx, runDir)`, which `say reproduces <folder>` calls and a module may call too: it
MUST fill `Subject` (the record the folder's RUN.md names), `SubjectOutputHash`, `ReproducedOutput` and
`ReproducedFotonID` (the folder's own run's record, `Cockpit.RunFoton`) from an output whose bytes both records
name, sign nothing, and return the line a frontend prints. It MUST refuse a record id or a folder outside the
repository (`argument`), a RUN.md that names no record (`reproduces.norecord`), a folder with no record of its
own run (`run.unrecorded`), and a run none of whose outputs has bytes the record names (`reproduces.nomatch`),
except where the repository admits a `differs` template and an output of the run has the name of one of the
record's: then it MUST fill the claim for those two, set `differs`, and say so in its line (`(<folder> does not
reproduce <id>: <output> has other bytes than its <output>)`); saying it signs the `differs` claim above.
It is Go and the command line only: `cockpit_say` takes the filled fields.

> **Checked by:** `TestReproducesFromRun_FillsTheClaimSaySigns`, `TestReproducesFromRun_RefusesWhatItCannotClaim`, `TestReproducesFromRun_AnotherFoldersRecordIsNotThisRun`, `TestReproducesFromRun_ARecordNotHereIsFotonUnknown`,
> `TestShellSayReproduces_CallsTheGoAPI`.

### 8.3 Registration

A cockpit MUST confirm, by querying the record back, that the claim registered — and MUST NOT report
success on the strength of having written it.

> **Checked by:** `TestSay_RecordsAClaimAndConfirmsItIsQueryable`.

### 8.4 Building on someone else's result

A repository MAY require that a record have been reproduced by distinct producers before it will let that
record be the basis of its own work — the `corpus` of a publish (§7.1).

The count MUST be the verified one (§9.3). A self-declared ↻N would make the threshold satisfiable
by relabelling a keyid, which is the opposite of what a corroboration bar is for.

The check MUST happen before anything is written. A publish that failed it after committing would
leave the basis recorded and the conclusion refused.

> **Checked by:** `TestPublish_RefusesACorpusRecordNobodyElseHasReproduced`.

> **Not guaranteed:** that a corroborated record is correct. Reproduction by distinct producers says several
> parties produced the same bytes, which is a statement about agreement, not about truth.

### 8.5 Chained claims *(optional)*

The configuration names the scopes a claim may be chained under, by name. A cockpit MUST refuse a
name that is not among them, and MUST list the names that are — the same division as the template
ceiling, and refused for the reason §9.2 refuses an unknown filter value: a typo that quietly wrote
somewhere else, or nowhere, reads like a decision.

A claim that names no scope stands on its own, and that stays the common case unless the repository
turns on the branch rule below. One repository
usually runs several scopes: the notes about a result and the review of it are different
conversations, and putting them in one chain would make "show me the review" a filtering problem
instead of a lookup.

A scope is one of kton's two deliberate closed worlds: its **seed fixes membership**, its **head
seals order**. Seeding MUST NOT be a verb — it is an operator action, the same division as
mirroring, and a scope exists before the session does. The one exception is a branch's scope, below: the
operator's act is turning the rule on and creating the branch, and the seed fixes nothing beyond its name and
signer, as `install`'s does.

**A scope per branch, when configured** ([ADR-031](../docs/decisions/adr-031-a-scope-per-branch.md)). With
`claims.defaultScope: "branch"`, a claim that names no scope MUST be chained into the scope named `branch/<b>`,
`<b>` the branch the backend says is written on now (§12.1), read on every write and never cached. It is found
as any scope is, in this order: a `branch/<b>` entry in `claims.scopes`; the seed `branch/<b>` the signing key
made in this registry; the one the checkout's `nekton_key` made. A second signing key in one checkout with no
seed of its own on the branch so joins the checkout key's scope, and a claim of it that chains onto the other
key's head carries the other-writer line below. When there is none, the write seeds it with
the signing key, without a parent, chains the claim onto it, and commits seed and claim together; the answer's
`chain` says `branch` and `seeded: true`, and the command line prints once on stderr
`claims on branch <b> go to its own scope (started now)`. With no branch (a detached HEAD, a backend without
branches, an empty answer) the claim MUST be refused as **`scope.nobranch`** before anything is signed —
"Not on a branch (detached HEAD): name a scope with --scope <name>, or check out a branch." — and MUST NOT fall
back to unscoped. An explicit scope always wins. Absent, the rule is off and a claim that names no scope stands
on its own; another value is refused when the configuration loads. The rule is not a name: no branch's name is
written into the configuration, so it means the same on every branch (on main, `branch/main`, main's own scope,
written on main). Two keys that never shared a seed open two scopes of one name, so their files never collide
under git. A branch's scope stays on its branch: a reader on main, or on another branch, reads it through a `git`
source naming that branch (§9.8), and it is not merged into main. What keeps a branch's `.kton/nekton/` out of a
`git merge` into main is not specified here (open). `cockpit init` writes the
rule for a repository whose backend has branches. Claims already unscoped stay so. The Go API is
`(*Cockpit).DefaultScope` (resolves and, when there is none, seeds and commits the scope ahead of a claim) and
`cockpit.DefaultScopeOf` (the rule and the branch, signing nothing). `scope seed`, `scope seal` and `install`
name the scope they write into and take no default.

> **Checked by:** `TestDefaultScope_OffLeavesAClaimUnscoped`,
> `TestDefaultScope_TheFirstSaySeedsTheBranchScopeAndTheNextChainsOntoIt`,
> `TestDefaultScope_TwoKeysOnOneBranchOpenTwoScopesOfOneName`, `TestDefaultScope_AKeyringKeyJoinsTheCheckoutsBranchScope`, `TestDefaultScope_AKeyringKeyKeepsItsOwnBranchScope`,
> `TestDefaultScope_ASeedThatCannotBeCommittedIsSaid`, `TestDefaultScope_AnExplicitScopeWins`,
> `TestDefaultScope_ADetachedHeadIsRefusedAndNothingIsWritten`,
> `TestDefaultScope_ALocalRepositoryHasNoBranch`, `TestDefaultScope_AConfiguredEntryPinsTheBranchsScope`,
> `TestDefaultScope_TheGoAPIOpensTheScopeAheadOfAClaim`, `TestDefaultScope_ScopeSeedAndSealTakeNoDefault`,
> `TestDefaultScope_AnotherValueIsRefusedAtLoad`,
> `TestShellSay_TheFirstClaimOnABranchSaysItsScopeStartedOnce`, `TestShellSay_ABatchOfTwoKeysSaysTheStartOnce`,
> `TestServeAndMCP_TakeTheBranchScope`, `TestInit_WritesTheBranchRuleForAGitRepository`,
> `TestInstall_TakesNoBranchScope`, `TestRay_TheClaimTakesTheBranchScope`.

`cockpit scope seed <name>` MUST refuse a name this repository opened already with its key
(`scope.exists`), naming the scope that exists: a name that meant two scopes is one `say` and `install`
refuse to write under. When committing or sharing a new seed fails, the scope is still opened; the
answer names its id and says not to seed it again. A seed that is opened, committed and shared MUST exit 0: it
prints the `claims.scopes` line to add and does not edit the configuration, so a scope not yet configured is not a
failure.

> **Checked by:** `TestScopeSeed_ANameIsOpenedOnce`.

`scope seed` MUST refuse a name that starts with `-` (`scope.name`): it reads as a flag, and a seed cannot
be taken back. `--help` or `-h` anywhere after a command, up to a `--`, prints that command's usage and runs
nothing. `scope seed --as <key>` signs the seed with that key of `identity.keyring`, under the same rules
as `say --as` (§8.7, `identity.as`), and the answer names the key that signed it, by name and keyid.

> **Checked by:** `TestScopeSeed_HelpAndFlagLikeNamesSignNothing`, `TestScopeSeed_NamesTheSigningKey`,
> `TestScopeSeed_RefusesAFlagNameAndSignsAsTheNamedKey`, `TestCommandHelp_AnswersBeforeTheCommandRuns`.

`scope seed`, `scope seal` and `scope read` are a Go API first — `cockpit.ScopeSeed`, `ScopeSeal` and
`ScopeRead` on `*Cockpit` — with the command line on top: it parses, calls them and prints (`PRINCIPLES.md`,
principle 3). A refusal they make carries a code (`scope.name`, `scope.exists`, `scope.unknown`,
`scope.noparent`, `scope.parentmissing`, `scope.empty`, `scope.notscope`); a seal's warnings come back in
the result instead of being printed.

> **Checked by:** `TestScopeSeed_OpensOnceAndDoesNotEditTheConfig`, `TestScopeSeal_RatchetsAndRefusesWhereThereIsNoParent`,
> `TestScopeRead_JudgesAForeignFileWithoutIngestingIt`, `TestScopeRead_Refusals`, `TestCLI_ThinFilesDoNotHoldLogic`.

The tip MUST be read from the substrate on every claim, never remembered between them. A cockpit
that cached it would hold mutable state about a chain it does not own, and would be stale the moment
another writer's claim arrived.

`say` reads a scope's head from the kernel, never from the index: `registry.ScopeHeads` over the scope's own
file in the repository's claim registry and in every federation source that exists, which answers what the
union of the registries answers for that scope without opening the rest of the stores. The oxigraph index
(§12.4) is a derived view in a daemon any local user can write to, so what a `say` signs onto MUST NOT depend
on it: a deleted head row would fork the scope, an inserted one would be signed onto. When the kernel's
answer is not the whole scope (an error, no registry holds the seed, a line of the scope's files that does
not parse) the head is read from the union of the registries, which refuses an incomplete store. The trace
says which (`the scope's head (kernel, scope files)` or `(reads the union)`).

> **Checked by:** `TestOxigraph_TheKernelScopeHeadIsTheUnionsHead`,
> `TestOxigraph_TheKernelScopeHeadFollowsTheUnionThroughDeliveries`,
> `TestSay_TheHeadComesFromTheKernelWhetherOrNotTheIndexIsUp`,
> `TestSay_ATeammatesClaimSinceTheViewWasBuiltIsTheHeadWeChainOnto`,
> `TestSay_WithoutAReachableIndexTheHeadComesFromTheKernel`,
> `TestSay_AnUnreadableLineInTheScopeFileFallsBackToTheUnion`,
> `TestSay_AScopeNoRegistryHoldsFallsBackToTheUnionWithTheDaemonUp`,
> `TestSay_AHeadRowDeletedFromTheIndexDoesNotForkTheScope`,
> `TestSay_AForgedHeadRowInTheIndexIsNotSignedOnto`.

**Writing MUST NOT judge the chain.** A claim whose predecessor this registry cannot resolve, and a
chain with more than one head, are both conditions a cockpit MUST record through rather than refuse
on. kton §7.4 makes ingest monotone — a signed scoped statement is accepted "even if its `prev` is
not yet resolvable (it may live in another source)" — and kton §11 forbids generalizing the
closed-world rule to the open substrate. Completeness is a **seal-verification** judgment over the
resolved union of sources, evaluated when the seal is relied upon, which is §9.6.

The position MUST be reported: which statement this claim follows, how long the chain was, every
head the substrate saw, and how many claims had an unresolvable predecessor. A reader must be able
to see the order as it stood rather than infer a clean line that was never there.

**Why refusing was wrong.** An earlier version of this clause refused to write on both conditions.
Besides contradicting the two clauses above, it was exploitable: a scope id is public and the
substrate restricts nobody from chaining under it, so one claim from a key in no configured trust
tier froze writing entirely — a veto over a repository's own records, handed to anyone it mirrors
from. Recorded here because the refusal looked like caution.

**Confirming a chained claim MUST NOT refuse one the federation resolves.** A claim chained onto a
predecessor that only a federation source holds (a teammate's claim as the scope's head, a seed from a
source) is held deferred by this repository's own registry, which waits for it. A cockpit confirms a claim
in this repository's own registry first; only when its own registry holds it deferred does it read the union of its own
registry and every source's, in place and without a copy, and a claim the union resolves is registered. The
answer then names the scope it waits in (`waitingOn`) and says so in `confirmation`. A claim neither
registry resolves is refused as **`claim.unconfirmed`**, naming what it waits for, with `stored` and
`waiting` set to the claim's id: its own registry holds it, so it is stored and resolves once the federation
(a source that vanished between storing and confirming, a predecessor not yet fetched) is readable again, and
it MUST NOT be said again. `claim.not-registered` is only for a claim its own registry holds neither resolved
nor deferred: the claim is not stored, and no stored field is set.
A batch confirms the same way, per claim, and opens the union at most once for all the claims that wait.

> **Checked by:** `TestSay_AFederationSourceLostBetweenStoreAndConfirmIsUnconfirmedNotUnregistered`,
> `TestSayBatch_AFederationSourceLostBeforeConfirmIsUnconfirmed`, `TestSay_ConfirmsAClaimThatChainsOntoAFederationSource`,
> `TestSayBatch_ConfirmsClaimsThatChainOntoAFederationSource`, `TestConfirmSay_RefusesAClaimNoRegistryResolves`, `TestSay_AnOrdinarySayDoesNotReadTheFederation`.

**A caller MAY name the head it saw (`expectHead`).** The claim is then chained onto exactly that
head, and refused if it is no longer one of the scope's heads, with the heads there are now. This does
not judge the chain: it is the caller's own condition, for a program that appends where it read and
must not fork a conversation because another process or an agent wrote first. Any claim that moved the
head refuses it, trusted or not. The caller reads what was written and decides.

**Claims said at the same time in one repository MUST chain one after another.** From reading where a
claim goes (its scope's head, the claim it replaces) until it is stored, no other claim is written to
the repository, in that process or another, so concurrent `say` calls (an MCP client that does not wait)
never take the same head.

> **Checked by:** `TestScope_ClaimsChainInOrderAndAdvanceTheTip`,
> `TestScope_UnconfiguredLeavesClaimsUnchained`, `TestScope_TheAskFilterFindsWhatSayChained`,
> `TestScope_RefusesAScopeThisRegistryDoesNotHold`, `TestScope_RefusesANameTheConfigDoesNotHave`,
> `TestScope_TwoScopesInOneRepoChainIndependently`,
> `TestScope_NeitherABranchNorAGapStopsAClaimBeingRecorded`,
> `TestScope_ExpectHeadAppendsOnlyToTheHeadTheCallerSaw`, `TestScope_ConcurrentSaysChainOneAfterAnother`.

**Another writer's head is named, not refused.** When the claim a `say` chains onto (the scope's head, or
the `expectHead` given) is a claim, not the seed, whose record does not verify under the key signing now,
the answer's `chain` says so: `headSigner` is the keyid of a key whose signature on that record verifies —
the key signing now, else the first trusted key (`trust.tiers`) that verifies — and never the keyid the
record declares, which no signature backs (a head another key signed may declare any keyid, the signing
key's own included); when no trusted key verifies it, `headSigner` is empty. `warning` is one line —
`scope <name>: its head <id> was signed by keyid <x>, not by the key signing now; one writer per scope
keeps its chain whole — a child scope per writer is the pattern` — which the command line prints on
stderr. With no verified signer it says `another key (declared keyid <x>, not verified)`, naming the keyids
the record declares only as declared, or `another key` when it declares none. When this repository's own registry holds the claim waiting for that head (`waitingOn`), the line adds that the
predecessor it waits for is the other writer's. A batch sets it on the first claim of each scope only: the
later ones chain onto the batch's own. `headSigner` is set whenever that record was found and a key
verifies it, the signer's own key included. The claim is signed and stored as any other, and no setting turns the line off: who writes
into a scope is not the cockpit's to police (the seed fixes membership, and §9.6 reports the writers); the
line is there so a person sees two writers in one chain before it holds claims or forks. The record comes
with the head and costs no further read: `registry.ScopeHeads` answers each head with its record (kton
v0.5.6), and the union, when the head is read from it, holds it already.

**A child scope per writer** is the pattern. `cockpit scope seed <name> --parent <scope> [--as <key>]`
opens one per writer under the shared scope, in the writer's own checkout, and `say --scope <name> [--as
<key>]` writes into it: a scope this repository seeded with the key a claim is signed with needs no
`claims.scopes` entry. `cockpit scope seal <name>` records each child's head in the shared scope, and finds
the child the same way: by `claims.scopes`, else by the seed this checkout's key made under that name.
Readers see the children together by their parent: `ask scope <name>` names it (`context`), and each child's
claim graph carries `nk:parent` (docs/sparql.md, docs/scopes.md).

The shared scope may be seeded in another repository that this one reads as a federation source: a seed's
id is its hash, so two seeds of one name in two registries are two scopes, and each writer's own child is
how they meet. `--parent` takes that scope's id, and a seed, a claim or a seal that needs its head reads it
from the union. A claim names its scope by name, never by id: a scope id given as the scope is refused
(`scope.unknown`), and the refusal names both ways to write under it, a name for it in `claims.scopes` or a
child of one's own under it (`scope seed <name> --parent <id>`).

> **Checked by:** `TestSay_AHeadAnotherKeySignedIsNamedAndTheClaimStillStored`,
> `TestSayBatch_AnotherWritersHeadIsNamedOncePerScope`, `TestSay_AHeldClaimSaysItWaitsOnTheOtherWritersHead`,
> `TestReview696_HeadSignerIsNotTheDeclaredKeyID`, `TestSay_AHeadATrustedColleagueSignedNamesThatKey`,
> `TestSayBatch_AnUntrustedWritersHeadIsNamedByItsDeclaredKeyID`, `TestSayBatch_AHeldClaimsWarningNamesTheDeclaredKeyID`,
> `TestShellSay_AnotherWritersHeadIsOneLineOnStderr`, `TestSay_AChildScopePerWriterNamesNoOtherWriter`,
> `TestSay_AScopeIDSeededElsewhereIsRefusedNamingHowToNameIt`,
> `TestScope_AScopeSeededInASourceIsNamedOrHasAChildSealedByName`.

**A caller MAY name the template it showed (`expectTemplate`, `expectRevision`).** `expectTemplate`
is the `hash` `say --json` lists for the template: the sha256 of the template as `say` signs with it
(its canonical JSON with predicate and context resolved, followed by the sha256 of
`.kton/aliases.json`), so a change of the template or of what its words resolve to changes it;
`expectRevision` is the sealed package revision it came from (`say --json`'s and `ui list`'s
`revision`).
`say` refuses `template.changed` when the template it would sign with, read in the same load it signs
from, is another: so a person's consent to what a frontend showed holds through an upgrade of the
package between the showing and the signature. A repository template has no revision, so
`expectRevision` refuses it. `expectPredicate` is the predicate as `say --json` listed it: an alias
file's change alters what is signed without changing a template's bytes. `say --json` lists each
template's `predicate` and `context` as `say` will sign them (resolved through the template's package
aliases and `.kton/aliases.json`), its `hash`, and, for a package template, its `revision` and the
`package` it came from (by name). It lists a template's declared intent as the template states it:
`signerRoles` (role IRIs; a role written as a CURIE resolved like the predicate, through the package's
own alias file for a package template) and `scopes` (seed IRIs, `https://kton.dev/o/` and the seed claim's id),
each left out when the template declares none, an absent `scopes` meaning any scope. They are advice
for a frontend to show; `say` neither checks nor enforces them. `say/templates` answers the same.

> **Checked by:** `TestSay_ExpectTemplateAndRevisionRefuseATemplateThatChanged`, `TestSay_TheListingGivesThePredicateAsSigned`,
> `TestSay_ExpectTemplateHoldsForAQualifiedTemplate`, `TestSay_TheHashCoversTheAliasFile`,
> `TestShellSay_ListsAnAllowedPackagesTemplatesAndPointsFlagsToTheJSONFields`,
> `TestShellSay_ListsATemplatesSignerRolesAndScopesOnlyWhenDeclared`, `TestShellSay_ListsCURIERolesResolved`.

A template whose predicate or context is no IRI once resolved (a CURIE whose prefix no alias file
declares) is refused by `say` and named by `doctor`, never signed as written. An `aliases.json` at the
repository root while `.kton/aliases.json` is absent (where the cockpit read it before v0.5.5, and
nekton's CLI still defaults) makes `say` and `say --json` refuse and `doctor` name it. A template the
kernel's set refuses at load (a role that resolves to no IRI, a scope that is no seed IRI) is left out
of `say --json`, and `doctor` and `say`'s overview name it with the
kernel's reason.

> **Checked by:** `TestShellSay_ARefusedTemplateIsNamedByDoctorAndTheOverview`.

> **Checked by:** `TestSay_AMisplacedAliasFileAndAnUnresolvedPredicateAreRefused`.

### 8.6 Describing a step

`cockpit init` admits two templates beside `working-on` and `reproduces`, so that what a person
writes about a step outlives the script that ran it. Each is a signed claim about a foton or a
potential with one required field, `value`:

| template | predicate | says |
|---|---|---|
| `describes` | `http://purl.org/dc/terms/description` | what was done |
| `rationale` | `https://w3id.org/ep-plan#hasRationale` | why this way |

They are two claims rather than two fields of one, so a query by predicate tells a description from
a reason (ADR-005). Both are published terms; ktonpkg reads packages by the same IRIs and field.

A later claim MUST NOT replace an earlier one. Each is its own claim, and ask returns every included
one with its signer and time; which to read as current is the reader's call. Taking one back is an
explicit supersession in the substrate (nekton's append-only retraction), never an inference the
cockpit draws from order. That would be chain logic §13 rules out, over records from signers it
does not own.

> **Not guaranteed: when it was said.** A claim's `when` is the signer's own clock: the cockpit writes the
> signing machine's time in UTC (RFC 3339), and the kernel checks only that it is a well-formed RFC 3339
> instant, so a backdated or future `when` signs and verifies. The cockpit does not use git commit times.
> A time someone other than the signer vouches for comes only from an anchor (§11.3); a timestamp token a
> record carries (`rfc3161`) is reported *carried*, not checked (§11.2).

> **Checked by:** `TestSay_DescribesAndRationaleAreTwoClaimsAboutAFoton`,
> `TestSay_DescribesRefusesAnEmptyClaim`, `TestTemplates_NamePredicatesByFullIRI`,
> `TestTemplates_KtonpkgReadsWhatDescribesAndRationaleWrite`.

### 8.7 Saying as another identity *(optional)*

A checkout MAY name a `keyring` in its identity (§5.6), a directory outside the repository that holds further claim keys
as `<name>-claims.key` beside `<name>-claims.pub`. A say request MAY then name who it acts as (`as`,
`say --as <name>`), and the claim is signed with that key instead of `nekton_key`. One registry then
carries each writer's own signature, for example one key per lane.

The operator fixes the set by what the trust tiers hold; the request picks one. The cockpit MUST
refuse the request when:
- no keyring is configured;
- the name is not a plain name;
- the public half beside the key is not that key's;
- the key is in no configured trust tier, since such a claim would be excluded from every answer.

Everything else about the call is unchanged, the guard of §5 included. Anchoring (§11.3) does not
support `as` yet and is refused with it.

`cockpit install <dir> --as <name>` (Go: `InstallRequest.As`) signs everything the install signs — the
seed of the scope it opens and its `installed` claim — with that key, under these rules and with the same
refusal (`identity.as`), made before the package is copied or anything is written. Without `as` the
checkout's `nekton_key` signs them, as before. `say` and `say --batch` find an installation's scope by the
seed of the key the claim is signed with, else by the checkout's own, so a claim said `--as` that key goes
into the scope install `--as` opened. `install --as` after an install of the same
`name@label` by another key opens a second scope of that name, seeded by its own key. A claim joins the scope
of that name its signing key seeded, else the one the checkout's key seeded, so such a scope can hold claims
of several signers. A branch's default scope (§8.5) follows the signing key the same way: a key `--as` names
seeds its own `branch/<b>` when neither it nor the checkout's key has one, and joins the checkout key's when
only that one exists; its claims there carry §8.5's other-writer line.

When a template declares a `by-session` field and the request leaves it out, say MUST fill it with
the identity it signs as: the `session_id` of the identity, or the name given as `as`. A value the
request gives is kept. This holds for every form of say: the shell, the JSON argument and the MCP tool.

> **Checked by:** `TestSay_AsAnotherIdentitySignsWithThatKey`, `TestSay_FillsBySessionFromTheIdentityItSignsAs`,
> `TestInstall_AsSignsTheSeedAndTheClaimWithTheNamedKey`,
> `TestInstall_AsAfterAPlainInstallOpensASecondScopeOfThatName`.

`cockpit keygen --agent <name> [--tier <tier>]` (Go: `KeygenRequest.Agent` and `Tier`) makes such a key, its foton
key and its claim key, without a checkout. It MUST write them into the keyring `say --as` reads: the checkout's
`identity.keyring` when it names one, else `KTON_KEYS`, else `~/.kton-keys`. It MUST NOT bind a checkout to the
key. It MUST refuse a name that is not a plain name (`keygen.name`) or that the keyring holds already
(`keygen.exists`), saying the name is taken, before anything is written. It prints both key ids. In a checkout
whose identity names no keyring, it MUST name the key's folder there as `keyring`; in a checkout with no identity yet,
it MUST write an identity that names the keyring alone. Such an identity (no `session_id`, `plankton_key` or
`nekton_key`, only `keyring`) MUST load: the checkout signs as no one of its own, as one with no identity does, and
`say --as` and `listen run --as` find the agent keys in it. In such a checkout `say`, `say --batch`, `scope seed` and
`install` without `as` MUST be refused (`identity.as`), naming `--as`, before anything is written. A `keygen <name>` that later binds the checkout MUST keep
the keyring it names. With `--tier`, it MUST put both
public halves into `.kton/keys/<tier>/` and name the tier in `trust.tiers`. It MUST refuse tier `self`, a tier name
the configuration would refuse, and a tier where there is no repository (`keygen.tier`). It MUST refuse a tier that
holds `<name>.pub` or `<name>-claims.pub` already (`keygen.pubkey`), before a key is written. The key is for knowing
who signed; it grants nothing (§13).

> **Checked by:** `TestKeygenAgent_NeedsNoCheckout`, `TestKeygenAgent_RefusesATakenName`,
> `TestKeygenAgent_ThenSaySignsAsIt`, `TestKeygenAgent_InACheckoutWithNoIdentityNamesTheKeyring`, `TestKeyringOnly_WithoutAsIsRefusedBeforeAnythingIsWritten`, `TestKeygenAgent_Refusals`, `TestKeygenAgent_ATakenTierFileIsRefusedBeforeAKeyIsMade`,
> `TestKeygen_AgentNeedsNoCheckoutAndRefusesATakenName`, `TestKeygen_AgentThenSayAs`.

### 8.8 Where a record lives in improve

`cockpit init` admits two more templates, so that improve's facts about a record are signed claims rather
than carried material, which does not travel on a mirror yet (ADR-015):

| template | about | predicate | fields (required first) |
|---|---|---|---|
| `located-at` | a published foton | `https://kton.dev/v/located-at` | `server` (the API root), `step` (improve's entity id); `url`, `tree` |
| `runs-on` | a tool installation | `https://kton.dev/v/runs-on` | `server`, `runServer`, `instance` (its name), `envRef` (the resolved image, by digest); `instanceId` |

The publishing identity says `located-at` once, at publish time. Facts about a run's environment (the
digest an image tag resolved to) stay carried material (§7.5). A claim without a required field MUST be
refused.

> **Checked by:** `TestSay_LocatedAtAndRunsOnAreClaims`, `TestInitTemplates_MatchTheSkeleton`.

### 8.9 Many claims in one write

`say --batch <file.jsonl>` (one say request as JSON per line, `-` for stdin) and the Go API's `SayBatch`
say many claims in one write. Each claim takes the request and the checks of one `say`.

- **Every claim MUST be checked before any is signed.** A claim that would be refused refuses the whole
  batch, the refusal names its position (`claim N: …`, or `line N` for a line that is no request), and
  nothing is written.
- **Claims into one scope chain one after another, in the order given.** The scope's head is read once.
  The first claim of a scope in the batch chains onto that head, and each later one onto the claim before
  it. With `expectHead`, the first names a head the scope has, and each later one the claim of the batch
  before it.
- **`replace: previous` sees the earlier claims of the same batch.**
- **The claims are stored through one open of the store, committed once, and confirmed once** (§8.3),
  and answered in the order asked, each with its chain position.
- **What a batch reads, it reads once for all its claims, not once per claim:** the template set (the
  repository's templates and the admitted packages', with their checks), each scope's head, the union for
  `replace: previous`, and, after storing, this repository's own claim registry, through which every
  claim's files are kept and every claim is confirmed. One `say` reads each of them once as well. A call
  holds none of it for the next: a template, package or configuration changed between two calls is what
  the second reads.
- **Each claim carries what one `say`'s claim carries:** the configured evidence (§11) and, where the
  repository anchors, its own anchor, reported per claim. No form of `say` is laxer than another (§6).
- `reproduces` runs a reproduction per claim and MUST NOT be in a batch.
- **A claim that names no scope takes the default (§8.5),** resolved once per batch and signing key: the branch
  is read once, a missing branch refuses the whole batch with nothing written, and the batch's first claim in a
  scope it opened says `seeded`. A scope name is resolved per signing key, so claims of two keys that resolve to
  one scope chain in one line, and two that resolve to two scopes do not share a head.

The store is append-only. A claim the substrate refuses while storing is named in the refusal, and the
others are stored. A later claim of the same scope is stored but chains onto the refused claim, so it
hangs: the refusal MUST name it as such, not as stored, and tell the caller to say the refused and the hanging claims
again as a new batch from the scope's current head.

**Every refusal after the first claim is stored carries the stored fields (§6).** Once a claim is stored, the
refusal (the substrate's, evidence, anchor, union, commit, the read-back, `claim.unconfirmed`) sets `stored`
to the ids of all claims the registry holds, `waiting` to those held deferred where it read them, and, for
the substrate's refusal, `hanging` (the later claims of a scope that chain onto a refused one) and `refused`
(the refused positions). A `claim.not-registered` names the claims stored other than the unregistered one.
A refusal before anything is stored (a bad claim, `scope.unknown`, `scope.moved`, `scope.nobranch`, an unlocked key)
carries none and
writes nothing.

> **Checked by:** `TestSay_ResolvesTheTemplatesAndOpensTheOwnRegistryOncePerCall`,
> `TestSay_ATemplateChangedBetweenCallsIsSeenByTheNext`, `TestSay_APackageChangedBetweenCallsIsSeenByTheNext`,
> `TestSay_AClaimStoredDeferredKeepsItsFiles`, `TestOwnClaims_AWriteDropsTheOpenedRegistry`,
> `TestSayBatch_AnAnchorFailureAfterStoringListsAllStoredClaims`,
> `TestSayBatch_ARefusalBeforeStoringCarriesNoStoredField`, `TestServe_SayBatchAnswersInOrderAndRefusesWithStoredFields`,
> `TestSayBatch_ManyClaimsInOneWriteChainInOrder`,
> `TestSayBatch_OneBadClaimRefusesTheBatchAndWritesNothing`,
> `TestSayBatch_ReplacePreviousAndExpectHeadWithinTheBatch`, `TestSayBatch_AnchorsEveryClaimWhereTheRepositoryAnchors`,
> `TestSayBatch_AStoreRefusalNamesTheClaimsLeftHanging`, `TestShellSay_BatchFromAFile`,
> `TestDefaultScope_ABatchTakesTheDefault`, `TestShellSay_ABatchOfTwoKeysSaysTheStartOnce`.

### 8.10 Saying the same thing again

A claim is a **repeat** when the key that signs it said the same statement before in this repository's own
registry, by a claim that is still in force. The same statement is the same statement key (kton §7.5: the
claim's payload without `when`, `prev`, `by` and `replaces`); the cockpit computes no key and judges no sameness of
its own: it builds the claim as for signing, asks the kernel for its key, and asks the kernel which claims of the
registry have that key (`Registry.Said`, the claim's scope loaded first). Of these, only the claims whose signature
verifies under the signing key are this signer's, judged by the signature, never by the keyid a claim declares;
the newest of them still in force is the claim repeated, so an older claim of the statement counts when only a newer one was replaced. A claim
is **in force** when no claim of the signer, of the same predicate, about the subject names it in
`replaces` (ADR-013 A5, the reading of `replace: previous`, §8), in the registry and its federation or earlier in
the same batch. Another `why`, other evidence, another object or another scope is another statement.

- Say MUST ask the registry it writes to, under the claims lock, and MUST NOT count a federation source's claim,
  whoever signed it: only what this repository wrote is repeated by saying it here.
- A claim whose statement was said by a claim that is not in force (replaced: A, then B replacing A, then A's
  statement again; or withdrawn by a claim naming it) is no repeat, and MUST be signed anew.
- **The lookup is opt-in.** Say looks for a repeat only for a claim that asks (`unlessSaid`, `say --unless-said`;
  per claim, or `unlessSaid` of the batch for all its claims). Without it, say MUST NOT look, and the claim is
  signed as asked, with no `repeatOf`. The reason is the cost: the kernel's first lookup on a registry builds its
  statement-key index over every claim of the scope file. Measured, that is +1.6 s per say at 20,000 unscoped claims
  and +3.9 s at 60,000, once per say or batch. A say that does not want to skip repeats should not pay it.
- With `unlessSaid` a repeat MUST NOT be signed: the answer gives the claim in force as `claimId` and `repeatOf`,
  with `skipped`, a batch counts them (`repeated`, `skipped`), the shell says how many in one line on stderr, and
  nothing of it is written: no scope's head moves, nothing is replaced, no file is kept. A say or a batch whose
  every claim is skipped writes and commits nothing.
- Within a batch a claim repeats an earlier claim of the batch the same way.
- With `unlessSaid` the repeat MUST be looked for before `expectHead` is held against the scope's head: a
  retried say or batch whose claims carry the `expectHead` of the first try is answered as repeats, not
  refused `scope.moved`. A claim that is no repeat is held to its `expectHead` as without `unlessSaid` (§8.5).

> **Checked by:** `TestSayBatch_ARetryWithAStaleExpectHeadIsAnsweredAsRepeats`,
> `TestSay_ARetryWithAStaleExpectHeadIsAnsweredAsTheRepeat`, `TestSay_WithoutUnlessSaidARepeatIsSignedAndNotLookedFor`, `TestSay_UnlessSaidSkipsARepeatAndWritesNothing`,
> `TestSay_ARepeatInAScopeIsFound`, `TestSay_ARevertIsSignedAnew`, `TestSay_AWithdrawnClaimSaidAgainIsSignedAnew`,
> `TestSay_AnOlderClaimStillInForceIsRepeatedWhenTheNewerIsReplaced`, `TestSay_AFederationSourceWithTheSameStatementIsNoRepeat`, `TestSay_AnotherObjectOrOtherEvidenceIsNoRepeat`,
> `TestSay_AClaimThatOnlyDeclaresTheKeyidIsNoRepeat`, `TestSayBatch_RepeatsInAMixedBatch`,
> `TestSayBatch_ARevertWithinTheBatchIsSignedAnew`, `TestShellSay_UnlessSaidSkipsARepeatAndSaysSoInOneLine`.

### 8.11 Lanes and decisions *([ADR-035](../docs/decisions/adr-035-lanes-and-decisions-are-neutral-packages-over-threads.md))*

kton-cockpit ships four neutral packages as files in `packages/`, as it ships listen@1 (§12.7): the sources in
`packages/<name>/` and the build sealed with the package key `f0e3240cff7089ab` in `packages/<name>@1/`, admitted with
`claims.allowedPackages` (§8.1) and never built in: `threads@1` (the one message model: templates `opens`,
`takes`, `hands`, `posts`, `waits`, `resumes`, `closes`, `reviews`; queries `messages`, `answers`, `threads`,
`thread`, `addressed` and, from revision 5, `open` and `answers-since`; controls `reply` and `end`), `decisions@1` (`proposes`, `decides`, `withdraws`, a
proposal being a message on a thread; queries `proposals`, `decides`, `open`, `decided`, `withdrawals`), `lane@1` (template
`lane`: a lane's session, key, branch, listen rules and areas; queries `lanes`, `lane`, `routes`, `new-for`) and `member@1`
(template `member`: a member's branch, the read list for recorder users, and from revision 2 `key`, which links one
person's keys; queries `members`, `member` and, from revision 2, `keys`). Each
package's README is normative for its columns. The earlier threads package's `lists` (one team's product lists,
not a thread) is in none of them and stays in that team's own package. No module names their predicates: the session module and the
workbench ask their queries by name (§9.9).

A changed source is a new revision of the same package, built into the same folder, so the package id an operator
allowed stays (threads@1 at revision 6, decisions@1 at 5, member@1 at 2, lane@1 at 5; threads@1's revision 4 is
`sha256:c7b993a8919e7c5825602717490eadd5860dc98ad0bb04fb6d31c6c8adbd20c4`; threads@1's revision 5 is
`sha256:a353e01f1e94dcc62215f8c158e3c29b2b3721987964042b3ee75caa354df706`; its revision 6 is
`sha256:524f6608259036d9cd86223a3a2f709e0861208b594862b12facdb4d0a844052`; decisions@1's revision 5 is
`sha256:c6ff32ff46d00fe3545ca087cdd2d57a732cd09c42c3923670891302a120b5c5`; member@1's revision 2 is
`sha256:f2893fc6363995d1c051753c0d747be97d1e45da51e9ae502f7b16ddf77c680f`; lane@1's revision 5 is
`sha256:3c7ab7d74b5e6a36218df8fba0a9bc5545a7db1bd9810d5c7c5eb49755c294e4`). Each sealed build's latest
revision MUST be its sources byte for byte, every revision sealed by that key alone and carrying only its public
key, and MUST pass ktonpkg's check without a
structural finding; each package MUST install and sign with each of its templates,
and refuse a value outside a template's enum. Their predicates MUST be under `https://kton.dev/v/<package>/`, and
their files MUST NOT carry an IRI outside kton.dev and the standard vocabularies, a company's or a workgroup's
namespace, or a person's name.

decisions@1 MUST declare exactly one control of kind `decision`, `decide`, which signs `decides`; `withdraw`
signs `withdraws` and is of kind `record`. `withdrawals` MUST return every `withdraws` with the proposal it
answers and whether the proposal's own signer signed it (`byProposer`). `proposals` MUST leave out a proposal its own signer withdrew and
only that. A proposal that names a `decider` MUST stay in `open` until that key decides it, whatever other keys
or tiers decide; one that names none, `open` MUST leave out once a signer of the bound `TIER` decided it (any
signer, unbound). `decided` MUST say of each decision whether it is the named decider's (`byDecider`).
From revision 3 a `decides` signed by a key linked to the decider counts as the decider's in `open` and `byDecider`:
linked as member@1's `keys` reads it (the decider's key and the key both signed a current `key` claim about the key
naming the decider's key, neither `withdrawn`, the key not the decider's own). A one-sided, withdrawn or reversed
link MUST NOT count, and without member@1 installed both queries MUST answer as if no key were linked. In revision 3
the link is read as it stands when the query runs. From revision 4 it MUST be read as it stood when the `decides`
was made: both `key` claims created (`dct:created`) no later than the `decides`, neither withdrawn or replaced by a
claim created no later than it. A link withdrawn after the `decides`, by either key, MUST NOT reopen the proposal or
change its `byDecider`; a link withdrawn before the `decides`, or made after it by either key, MUST NOT count.
Claim times are whole seconds, and a claim in the same second as the `decides` counts as made before it.

A lane or member claim MUST replace its signer's previous claim about the same subject, and `lanes`, `lane`,
`members` and `member` MUST return only the current ones, narrowed to the signers of `TIER` when it is bound;
`members` and `member` MUST count a member claim only when its subject is its signer.
member@1's `key` (revision 2) says its subject, a key's agent IRI, is a key of the person its `person` names (a key
id); a `key` claim MUST replace its signer's previous one about the same key. `keys`, bound to a person's key id
(`PERSON`, case-insensitive), MUST return that key first and then each key for which both the person's key and the
key itself signed a current `key` claim about the key naming that person, neither `withdrawn`; a link only one side
signed, or one either side withdrew, MUST NOT be returned. That both keys sign is traceability by keys, nothing more.
threads@1's `reply` signs `posts` with `kind` fixed to `answer` (its input a `const`) and `text` required, and `end`
signs `closes` with `outcome` required, both about the claim in view and, from revision 3, of kind `decision`: a
window signs a `record` with its agent key and a `decision` with the person's key through the sign dialog, and a
person's reply or ending a thread is the person's statement (revision 2 had them as `record`). Their templates MUST
declare no `answers`, so they are the Answer dialog's two choices and never a proposal's decision, which is the
decision control whose template answers the claim's template; a reply MUST be the one kind of message `messages`
sets `answers` on, and an end a row of `answers`.
From revision 2 every query of threads@1 and decisions@1 whose rows are claims MUST return `type`, the predicate IRI
of the row's claim, and decisions@1's `decides` and `withdraws` MUST declare that they answer `proposes` (ktonpkg's
template field `answers`).
threads@1's `messages`, `answers` and `threads` (from revision 4) and decisions@1's `proposals`, `decides`, `open`,
`withdrawals` (from revision 5) and `decided` MUST return their rows newest first (by `when`; `threads` by `opened`),
so an ask cut at its limit (§9.9: default 1000 rows) keeps the newest rows and leaves out the oldest; `thread` stays
oldest first, one thread read in order.
threads@1's `open` (revision 5) MUST return `messages`' columns for exactly the `opens`, `posts` and `waits` that no
`closes` is about, neither the message itself nor its thread's root, newest first, and with `AREA` bound only those
whose thread's area it is. `answers-since` (revision 5), bound to a key (`ME`, a key id or agent IRI,
case-insensitive) and a time (`SINCE`, an `xsd:dateTime`), MUST return every `posts` of kind `answer` on a thread
whose root that key signed and every `closes` about a message that key signed, each created after `SINCE`, newest
first, and nothing when either is unbound. Where decisions@1 is admitted too, both `open` queries are asked qualified
(§8.1: `threads/open`, `decisions/open`).
`routes` MUST match an area as a whole name of the comma-separated `areas` (spaces around a name ignored), leave
out a closed lane, and return a clash as two rows and a gap as none, resolving neither. `new-for` MUST find a
lane's messages from its current, open lane claim alone: those on threads in its areas (whole names) and those
whose `to` names its key, each until the lane's key says something later on that thread, never the lane's own.
From lane@1's revision 2 `new-for` MUST NOT list a listen@1 `listen-ran` (§12.7): it is a listener's record that it
ran a rule for a message, not a message, and a wake would otherwise bring one such row each. From revision 3 a
`listen-ran` signed by the lane's own key MUST NOT count as the lane saying something on the thread: a listener
signing as the lane would otherwise hide the message that woke it. From revision 4 `new-for` MUST also list a claim
by another key on a thread whose root the lane's key signed (`via` `opened`), in any area and without `to`: an
answer on a thread the lane opened, which a listen rule with `on-about-signer` (§12.7) wakes the lane for. From revision 5 each row MUST carry the
message's `title` when it has one: a question asked only in an `opens`'s title has no `text`. From revision 6 a claim of the lane on a
thread MUST NOT hide another message there that it does not handle: a message is handled when a claim of the lane cites
it (`cites`) or is about it, when the lane marked it with lane@1's `read`, or, for a root, when the lane said anything on its
thread. The older rule holds for messages signed before the lane's first `read`, and for a lane that signed none. A `read` MUST NOT be
listed as a message.

> **Checked by:** `TestNeutralPackages_TheSealedBuildsAreTheSourcesSealedWithThePackageKey`, `TestNeutralPackages_InstallAndSignWithEveryTemplate`, `TestNeutralPackages_DecisionsHasOneDecisionControl`,
> `TestNeutralPackages_ThreadsReplyAndEndControls`, `TestNeutralPackages_ThreadsControlsReadBack`, `TestNeutralPackages_DecisionsWithdrawals`,
> `TestNeutralPackages_ClaimRowsSayTheirType`, `TestNeutralPackages_ACutKeepsTheNewest`, `TestNeutralPackages_ThreadsOpen`, `TestNeutralPackages_ThreadsAnswersSince`,
> `TestNeutralPackages_CarryNoNonNeutralIRIAndNoPersonName`, `TestNeutralPackages_ThreadsMessagesAndAnswers`,
> `TestNeutralPackages_DecisionsProposalsDecidesOpenDecided`, `TestNeutralPackages_LaneLanesLaneRoutes`,
> `TestNeutralPackages_MemberMembersAndMember`, `TestNeutralPackages_DecisionsHonourTheDecider`,
> `TestNeutralPackages_MemberOnlyAboutItself`, `TestNeutralPackages_MemberKeysOfOnePerson`, `TestNeutralPackages_MemberKeysAKeyThatNamesItselfIsNoLink`,
> `TestNeutralPackages_DecisionsLinkedKeysDecide`, `TestNeutralPackages_DecisionsDecidedWhileLinked`, `TestNeutralPackages_DecisionsWithoutMember`, `TestNeutralPackages_LaneNewFor`, `TestNeutralPackages_LaneNewForLeavesOutListenRan`, `TestNeutralPackages_LaneNewForListsAnswersOnThreadsTheLaneOpened`, `TestNeutralPackages_LaneNewForListsTheTitle`, `TestNeutralPackages_LaneNewForOneAnswerHidesOneMessage`,
> `TestNeutralPackages_LaneNewForListenRanByTheLaneKeyIsNoAnswer`,
> `TestReview677_AnotherKeyDoesNotRetireListsDecideForTheDeciderOrFileMembers`.

### 8.12 Step words *([ADR-037](../docs/decisions/adr-037-one-neutral-package-for-step-words.md))*

kton-cockpit ships a fifth neutral package, `steps@1`, for the words a recorder and a repository backend use for
steps: `based-on`, `parent-step`, the marks `final-model`, `base-model`, `key-step`, `reference-model`,
`full-model`; `describes`, `rationale`, `reproduces`, `differs` and, from revision 2, `reviews`; queries `marks` and
`edges`. Its sources are in
`packages/steps/` and its README is normative for its fields and columns; its build sealed with the package key
`f0e3240cff7089ab` is in `packages/steps@1/` (package `sha256:3da81c9e1c682d64daf84f961cb8a4683586dd77fd8a2f93d29fc5151f4d681a`,
revision 1 `sha256:d7bda718b9f1d76e6b9a026d6b1df82188175242eafb8c634fae092aa87b27c7`, revision 2
`sha256:d5b86c66a443d54e081a10e52c4d488c640e276e15609141e71cdcfe5cbb294d`), admitted with
`claims.allowedPackages` (§8.1) and never built in. Its sealed build MUST be its sources byte for byte, sealed by that
key alone and carrying only its public key, as §8.11's are. It keeps the predicates
already signed: `https://kton.dev/v/pmx/`, an existing package-style namespace, for `based-on`, `parent-step` and
the marks, and the core's for `describes`, `rationale`, `reproduces`; its new words (`reference-model`,
`full-model`, `differs`, `reviews`) sit beside their siblings under `pmx/`, none in kton's own `https://kton.dev/v/` (`nk:`).
It names no IRI outside kton.dev, the standard vocabularies and the ep-plan term the skeleton signs. Its `describes`, `rationale` and `reproduces` MUST be the core skeleton's byte for
byte, and its `based-on` the recorder's. The sealed build MUST pass ktonpkg's check; each
mark is `replace: previous` and ends with `cleared` `true`, which `marks` leaves out. `differs` is signed by
`say` from its own comparison when the outputs do not reproduce, never with fields a caller fills in (§8.2,
ADR-037 section 4).
`reviews` (a review of a step: `value` required, `why` optional; not a mark, so earlier reviews stand) shares its name
with threads@1's `reviews` (a review on a thread, another predicate); where both packages are allowed, §9.11's rule
holds: neither is offered as `reviews` (`say reviews` refuses `template.collision`, naming both) and each is offered
as `steps/reviews` and `threads/reviews`.

> **Checked by:** `TestNeutralPackages_TheSealedBuildsAreTheSourcesSealedWithThePackageKey`, `TestStepsPackage_TheSourcesBuildAndKeepTheIRIsAlreadySigned`,
> `TestStepsPackage_SharedTemplatesAreTheCoresAndTheRecordersByteForByte`,
> `TestStepsPackage_InstallsBesideTheSkeletonAndSignsEveryStepWord`, `TestStepsPackage_AloneItsReviewsIsThePlainName`,
> `TestStepsPackage_MarksAndLineage`.

### 8.13 Tool words *([ADR-038](../docs/decisions/adr-038-tool-packages.md))*

kton-cockpit ships `tools@1`, the words for tools (ADR-038 section 6): templates `tool`, `used-for`, `normaliser`
(`scope` `tool-wide` or `test`), `comparator`, `installed`, `qualifies-as`, `objects-to`, `composed-of`; queries
`tool-of-run`, `qualification`, `class`, `steps-described`, `parts`; no controls. Its sources are in
`packages/tools/` and its README is normative for its fields and columns; its build sealed with the package key
`f0e3240cff7089ab` is in `packages/tools@1/` (package `sha256:ccaa92f9cfa4b7363c8be4ca76307014d6e2e41bf035c659996b46a4da51690c`, revision 1 `sha256:04430585665701da37bbef1dd91135d052ee4f2bb56a20e32cbc94dccd6dc1aa`), admitted with
`claims.allowedPackages` (§8.1) and never built in. Its sealed build MUST be its sources byte for byte, sealed by that
key alone and carrying only its public key, and MUST pass ktonpkg's check, as §8.11's are. Each template MUST sign,
and a missing required field or a value outside an enum MUST be refused. Its predicates MUST be under
`https://kton.dev/v/tools/`, except `qualifies-as`, which MUST keep kton's `https://kton.dev/v/qualifies-as` with
the required string fields `spectrum`, `check` and `value` and the required `verdict`, an enum of `qualified` and
`withdrawn`; no template MAY carry a `level` or a tolerance
field, and its files MUST NOT carry an IRI outside kton.dev and the standard vocabularies, or a company's or a
person's name. `installed` MUST also take the fields `cockpit install` fills (`package`, `seal`, `head`, `ray`,
`name`, `label`), so a package installs where tools@1 is allowed.

`tool-of-run` MUST read a run's tool from its record alone: the class from `descriptor.environment`, the tool from
`descriptor.envRef` (the digest of `oci://…@sha256:…` or a bare `sha256:…`; none for an envRef that pins no digest).
Its `state` MUST be `trusted` for a standing `qualifies-as` about the tool whose `verdict` is `qualified`, for the
run's class when it has one, objected to by no key of `TIER`, whose `check` names a foton in view that read the
spectrum the claim names (the spectrum id among that foton's inputs), and signed by a key of `TIER` (any tier,
unbound); `untrusted` when such a qualification is signed only by other keys; `check-unread` when a qualification
would count but its check foton, in view, did not read the spectrum it names; `check-missing` when its `check` names
no foton in view; `not-qualified` otherwise. A run whose tool is carried only in a producer's `kton-env/v1` statement
is not yet a row (the README's later steps). A `qualifies-as` with another verdict, whatever template signed it, MUST
NOT count. `qualification` MUST return every `qualifies-as` with whether it is standing and withdrawn, whether its
check foton read the spectrum it names (`checkReads`) and whether it is `qualified` (the verdict `qualified` and
`checkReads`), its check foton's outputs and each `objects-to` about it; `class` every standing `installed` naming a
class, with the class's `composed-of` parts; `steps-described` every standing `normaliser` and `comparator`; `parts`
every standing `composed-of`, and with `SPECTRUM` bound the composed spectra whose parts name it.

> **Checked by:** `TestNeutralPackages_TheSealedBuildsAreTheSourcesSealedWithThePackageKey`,
> `TestNeutralPackages_ToolsInstallAndSignWithEveryTemplate`, `TestNeutralPackages_ToolsCarryNoNonNeutralIRIAndNoPersonName`,
> `TestNeutralPackages_ToolsToolOfRun`, `TestNeutralPackages_ToolsQualification`,
> `TestNeutralPackages_ToolsClassStepsDescribedParts`, `TestNeutralPackages_ToolsCountOnlyTheVerdictQualified`.

### 8.14 Deputy decisions, briefings and risk assessments

kton-cockpit ships three packages for work that a role does for a person, each usable without the others and never built
in: `deputy@1` (templates `holds`, `delegates`, `deputes`, `confirms`, `rewinds`, `carries-out`; queries `deputed`,
`undelegated`, `overdue`, `outward`; controls `confirms`, `rewinds`), `briefing@1` (`item`, `briefs`, `calls`, `hears`; `latest`, `items`, `calling`,
`left-out`, `unbriefed`; control `hears`) and `risk@1` (`assesses`, `risk`; `verdicts`, `unsound`; no controls). Their sources are in
`packages/<name>/`, whose READMEs are normative for fields and columns; the builds sealed with the package key
`f0e3240cff7089ab` are in `packages/<name>@1/`: deputy@1 package `sha256:66255fb3c100ab2023aa31ddf53c9e0b21dbd6f1a938e2107f6578c9b0f7c657`, revision 1 `sha256:6c82e511dedee3990e1a2f80cf12f4ff3dd585d436af5dfcdf8e0beec586ae70`, revision 2 `sha256:109abfdfed58276c299de4423b943280cd34227cb9698b8a9c833259c941851d`; briefing@1
package `sha256:6bc3c0b3b48c2894545e4514fdcbe1c0257e3b49131bf4323daff8c660479447`, revision 1 `sha256:e8bc412b5510933bc0373aa2f39339e5a48f6d646ddd25e757cda9f618732f19`; risk@1 package `sha256:d6eaf132be6f6649a17109e3de4de67ed88809cf0a81ab18819f5bac2ebbf678`, revision 1 `sha256:c419e634d852af56812742c0939b07738122933fabe65932f95990d6543cb646`.
What §8.11 requires of its packages' builds, predicates and names holds for these. Each template MUST sign, and a
missing required field or a value outside an enum MUST be refused.

**deputy@1.** A `deputes` MUST name the `delegates` it rests on, which says the role (its subject) and the person (its
signer). `deputed` MUST give the state by the latest word of that person: `waiting`, `confirmed`, `rewound`, or `undone` once a
key the person gave the role carried the rewind out; in the same second a rewind wins. A word counts from the
person's key or from a key linked to it by member@1 when it was signed (§8.11), and from no other. `undelegated` MUST find a
decision whose delegation is not in view, was signed by another key than `PERSON` (when bound), was not in force when
the decision was signed, or does not list its `kind`, and one whose signer did not hold the role then. A rewind is to be
carried out by the end of the day after it was signed. `overdue` MUST find each standing rewind that a key the person gave
the role did not carry out by then, in the days of `ZONE` and as of `ASOF` as `unbriefed` reads them, with `state` `asked`
when such a key signed a `calls` (briefing@1) about it for the person before then, and `late` otherwise. One that was asked
about MUST stay a finding until it is carried out.

**briefing@1.** A briefing holds the items its signer signed about its IRI no later than its `briefs`. An item that names
another in `under` MUST NOT count as naming its claim. `unbriefed` MUST find a deputy decision that no briefing for its person
named by the end of the day after it was signed, in the days of `ZONE` (UTC when unbound), and MUST NOT read a zone it
does not know as UTC: every decision is then a finding. With `ASOF` bound the same claims MUST give the same rows. `left-out`
MUST return the proposals (decisions@1) naming the person as decider that they have not decided, the deputy decisions
they have not answered and the `calls` they answered with `later`, less what a delivered briefing names; for a call, one delivered after
that answer. `calling` MUST return only the calls that `KEY` signed, and none without `KEY`. `latest` MUST return at most one row.

**risk@1.** `verdicts` MUST return a signer's latest `assesses` of a ref, as of `ASOF` when it is bound, with `ok` true for `accept` alone.
`unsound` MUST find an `accept-with-conditions` without conditions and an assessment signed by the `author` it names.

> **Checked by:** `TestNeutralPackages_TheSealedBuildsAreTheSourcesSealedWithThePackageKey`,
> `TestNeutralPackages_CarryNoNonNeutralIRIAndNoPersonName`, `TestNeutralPackages_DeputyBriefingRiskSignWithEveryTemplate`,
> `TestNeutralPackages_DeputyDeputed`, `TestNeutralPackages_DeputyUndelegatedAndOutward`, `TestNeutralPackages_DeputyOverdue`,
> `TestNeutralPackages_BriefingUnbriefed`,
> `TestNeutralPackages_BriefingLeftOutCallsLatestItems`, `TestNeutralPackages_RiskVerdictsAndUnsound`.

## 9 ask

Queries the graph. Six core queries: `producer`, `uses`, `lineage`, `reproductions`, `about`, `by`; besides them
`record` (§12.3), `scope` (§9.6), `ray` (§9.7, an alias), `sparql` (§9.9), `feed` (§9.10) and `kept` (§9.12).

An `ask` that takes longer than 5 s SHOULD say on stderr, in one line, where its time went: `slow ask: <total>s:`
and its phases that took a hundredth of a second or more, in order, as `COCKPIT_TRACE` names them (the
configuration, the sources, the view's position check or build, a wait for the index, the engine). It does so at
the command line, over MCP and under `serve` (whose log is its stderr), without `COCKPIT_TRACE`; with it set the
trace prints its lines instead.

> **Checked by:** `TestAsk_ASlowAskSaysWhereTheTimeWentInOneLine`, `TestTrace_ASlowLineNamesThePhasesThatTookTime`.

### 9.1 Verified, not declared

Every record a query finds MUST be verified before it is returned: the cockpit resolves its trust
tier by checking the signature against the configured public keys, and MUST NOT take the signer from
the `keyid` the envelope declares about itself, which its author wrote.

A record that no configured key verifies MUST be excluded from the answer, and its **content MUST
NOT appear anywhere in the result.** It MUST still be accounted for as found-and-excluded: "nothing
is there" and "something is there that you do not trust" are different answers.

A verdict about a record MUST NOT be confused with a failure to reach one:

| | handling |
|---|---|
| no configured key verifies the record | exclude it, and account for it as found-and-excluded |
| a configured key cannot be read or parsed | **fail the call** |

The second row is not pedantry, and it is the one this cockpit has already got wrong. A typo'd path
in a trust tier once reported as "this signer is not trusted" — a broken trust configuration wearing
the appearance of a working one. Skipping a key that will not load narrows what the repository
trusts without saying so, and every record that key signed then reads as untrusted. So an unusable
key is refused outright, never skipped.

The first row MUST NOT fail the call, for the mirror-image reason: this cockpit reads stores it did
not write, and one record it cannot place would otherwise deny every answer that touched it.

Which configured keys verify a record is decided per signature, and the `keyid` only selects the key a
signature is checked against (kton §8); it never names the signer:

- a signature whose `keyid` names a configured key MUST be checked against that key and no other; if it
  does not verify, that signature is untrusted;
- a signature whose non-empty `keyid` names no configured key is untrusted, and need not be checked. A
  genuine signature by a configured key whose `keyid` was relabelled therefore reads as untrusted, never
  as another key's;
- a signature with an empty `keyid` MUST be checked against every configured key.

A record's signers are the keys its signatures verify under, in signature order, each once.

> **Checked by:** `TestAsk_ProducerFindsTheJustPublishedFotonAndVerifiesIt`,
> `TestAsk_AboutExcludesAClaimThatVerifiesAgainstNoConfiguredTier`, `examples/05-trust-tiers`,
> `TestTierKeys_AnUnusableKeyIsAnErrorNotASilentNarrowing`,
> `TestTierKeys_IndexesEveryConfiguredKeyByItsKeyid`,
> `TestVerifiedSignerKeyID_AStrangerIsUntrustedNotAnError`,
> `TestSignersOf_EveryTrustedKeyThatVerifiesARecord`,
> `TestSignersOf_AKeyidRelabelledToAnUntrustedIDReadsAsUntrusted`,
> `TestSignersOf_AnEmptyKeyidIsTriedAgainstEveryTrustedKey`,
> `TestSignersOf_AKeyidNamingOneTrustedKeySignedByAnotherReadsAsUntrusted`,
> `TestSignersOf_TwoTrustedKeysWithTheirOwnKeyidsAreBothNamed`,
> `TestSigners_ARelabelledSignatureIsNotTriedAgainstEveryTrustedKey`,
> `TestSigners_EachKeyOnceInSignatureOrder`, `TestSigner_IsTheFirstConfiguredKeyNotTheFirstSignature`.

A checkout whose own signing key no trust tier holds leaves its own records out of every answer it
reads, and an empty answer then looks like "nothing is there". Every `ask` answer
MUST then carry `warnings`, one per such key (its claims key, its fotons key), and the command line
MUST print each on stderr; the answer is otherwise the same, and it is never refused. `index status`
MUST say the same in its text and in `--json`'s `warnings`, whether or not a daemon runs, since the
views hold only what the tiers hold; `doctor` names each such key as a step the verbs need (exit 3, §6).

> **Checked by:** `TestAsk_WarnsWhenTheOwnKeyIsInNoTier`, `TestOwnKeyInNoTier_AskWarnsAndDoctorNamesIt`,
> `TestIndexStatus_WarnsWhenTheOwnKeyIsInNoTier`.

### 9.2 Filtering

A filter MAY narrow. It MUST NOT widen: no dimension can surface a record the trust configuration
would otherwise exclude, and none can reach past the configured tiers.

| dimension | narrows to |
|---|---|
| `trustTier` | records a key in that configured tier verified |
| `signer` | records a specific configured key verified — never a keyid a record declares about itself |
| `level` | claims at a given reproduction level |
| `scope` | claims chained under one scope |
| `minReproductions` | a `reproductions` answer reaching at least that many verified producers |

A value naming something this repository does not have MUST be refused rather than matching
nothing. An unknown tier, level or signer would otherwise empty the answer and read exactly like
"this repository trusts none of this" — a typo presenting as a finding.

A dimension that has nothing to act on is not an error: a foton carries no level and no scope, so a
lineage answer is narrowed by tier and signer only. The report in §9.5 still names what was asked
for, so a reader can see that a filter did not bite rather than assuming it did.

An excluded record's content MUST NOT reach the caller by any route. Not through the decoded
records, and not through the human-readable text returned alongside them: that text MUST be
assembled from included records only, never produced whole and then cleaned up.

That distinction is the clause, not an implementation note. Redacting after the fact requires
knowing which part of a line belongs to which record, and the cockpit did once assume a record's id
was the first hash on its line — an assumption nothing guaranteed and that the substrate's own
documentation now contradicts. Building the answer from records that passed leaves nothing to
redact.

> **Checked by:** `TestAsk_FilterDimensionsNarrowAndAreValidated`,
> `TestAsk_RefusesAnUnknownTrustTierName`, `TestAsk_ReproductionsCountIsScopedToTheRequestedTier`,
> `TestAsk_MinReproductionsSaysTheThresholdWasNotMet`,
> `TestAsk_AboutExcludesAClaimThatVerifiesAgainstNoConfiguredTier` (nothing included),
> `TestAsk_RawCarriesOnlyIncludedRecords` (one included, one filtered out).

### 9.3 Counting reproductions

`reproductions` MUST be answered over the configured trust keys. If the substrate reports a
self-declared count — which it does when it had no trusted key to check against — the cockpit MUST
refuse rather than return it. A forgeable number under a field named for verification is worse than
no number.

A record two trusted keys signed is two producers. The answer MUST carry one `records` entry per producer,
with the tier and the trust file (`key`) of that producer's own signing key in this reader's configuration,
never the record's tier (the tier of its first verifying key). `--tier` (`trustTier`) and `--signer` select
producers by their own key, and a record is excluded only when none of its producers is shown. On the
command line the answer prints one row per producer shown, and each row shows its signer's tier.

> **Checked by:** `TestAsk_RefusesASelfDeclaredReproductionCount`,
> `TestAsk_ReproductionsCountsTheVerifiedProducer`, `TestAsk_ReproductionsEntriesCarryEachProducersOwnTierAndKey`,
> `TestShellAsk_ReproductionsRowsShowEachSignersTier`, `TestShellAsk_ReproductionsFiltersSelectEachProducersOwnKey`,
> `TestAsk_ReproductionsCountsADirSourceInLocalMode`.

A `reproduces` claim (`https://kton.dev/v/reproduces`) without its level, or at L1 without the normalizer it
was compared under, is one a conforming reader rejects (kton §9). Reading warns and never refuses: an
`about` or `by` answer MUST keep such a claim, set `illFormed` on its record to why, mark its line, and name
it in a warning, so it is never taken as a well-formed reproduction in silence.

> **Checked by:** `TestAsk_FlagsAnIllFormedReproduction`,
> `TestSay_ReproducesThroughTheNormaliserOfTheRunsEnvironment`.

### 9.4 Reading structurally

A cockpit MUST NOT parse a value out of text when the substrate offers it as a value. A record's id
in particular MUST come from a field, never from a position in a line.

Where the substrate is a library, this is met by calling it: the lineage queries read the registry
directly and get ids as a `[]string` in its own order, so there is no text and no wire form between
the question and the answer. The rule survives the change of mechanism because it was never about
JSON — it is about not inferring a value that something else already knows.

That is also where this cockpit's reads went wrong twice. A record's id was once assumed to be the
first hash on its line, which held and was guaranteed nowhere. Later the same queries' JSON form
moved the ids into a `summary` object, and the decoder read empty ids for a week's worth of commits
before a test caught it. Both were readings of a projection rather than of the thing.

> **Checked by:** `TestParseClaimsJSON_DecodesTheWholeAxis`,
> `TestAsk_ProducerReturnsAStructuredFotonRecord`, `TestAsk_LineageReturnsStructuredFotonRecords`.

> **Known exception (0.1):** the reproduction level in §8.2 was read from a printed line until the
> substrate gained a verdict for it. Any such exception MUST be named here and raised upstream, not
> left implied.

### 9.5 The active filter travels with the answer

Every answer MUST report which filter was applied. "No trustworthy cleanup was found" and "no
cleanup was found" are different findings, and a reader who cannot see which filter ran cannot tell
them apart.

A threshold that is not met MUST say so rather than return silence: no single record was at fault,
there were simply not enough of them.

> **Checked by:** `TestAsk_MinReproductionsSaysTheThresholdWasNotMet`,
> `TestAsk_FilterDimensionsNarrowAndAreValidated`.

### 9.6 Sealing a scope

A cockpit MUST be able to answer whether a scope's chain reaches its seed without a gap, over the
sources it holds. This is the judgment kton §7.4 assigns to a consumer — "sealing rules are checked
by consumers/aggregators, not the kernel" — and the moment it names: when the seal is relied upon.
The scope is named by its id, or by a name this repository configures under `claims.scopes`, as for
say.

The verdict MUST distinguish two ways of not being sealable, because they call for opposite
responses:

- **A gap** — a claim naming the scope whose predecessor is not held here. The view is *partial*,
  not broken: the missing statement may live in another source, and adding one can only resolve
  more. The remedy is to fetch.
- **A branch** — claims sharing a predecessor, so each head seals only its own branch and none
  seals the whole. A claim carries one `prev`, so nothing rejoins them. The remedy is a decision
  about which branch the scope is, and it is a person's.

Every verdict MUST state what it cannot see, including a complete one: a withheld **last** claim
leaves a shorter chain that is internally valid and points at nothing missing, so no check of the
chain alone finds it.

What closes that is **sealing**: recording the scope's current head in its parent chain. A rewind
behind a sealed head no longer matches what the parent carries, so the seal is the out-of-band
record the chain cannot supply about itself. Sealing is repeatable and is meant to be repeated —
each seal moves the point beyond which a rewind is detectable, and everything added since the last
one is not yet covered. A cockpit MUST say which of the two situations a verdict is in: a scope
with a parent can be checked against a seal, and one without cannot be checked at all.

A scope can only be sealed into a parent it named at birth: the seed covers its `parent`, so this
cannot be added afterwards.

Sealing MUST NOT be reachable from the claim surface. A seal a session could write is worth
nothing, so it is an operator action and is written without a template, which is what the claim
ceiling is expressed in.

The answer MUST report who has written into the scope, resolved from the key that actually verifies
and never from the `by` a statement declares about itself (§9.1). A writer outside this repository's
trust configuration MUST be reported as having written — that is a fact about the chain — while
their claims stay excluded from the answer.

Where a seed names `responsible` identities, they MUST be reported as written and MUST NOT be
enforced: kton §7.4 keeps their meaning a convention for consumers, and the reference implementation
emits none.

The verdict is the answer's `seal`, with the same fields wherever ask is answered (the command line's
`--json`, MCP, `serve`): `complete` (whether it can be sealed), `heads` (more than one is a branch),
`chainLength` (the claims on the chain), `gaps`, `reason`, `limit`, `seedTier`, and `writers`, each
`{keyid, tier, claims}` with `tier` absent for a key no tier holds. A frontend reads these, never `raw`.

> **Checked by:** `TestScope_TheSealVerdictSaysWhetherTheChainIsWhole`, `TestScope_TheVerdictsFieldsAreNamedOnTheWire`,
> `TestScope_TheSealVerdictReportsABranchAsUnsealable`,
> `TestScope_TheSealVerdictReportsAGapAsPartialNotBroken`,
> `TestScope_AnUntrustedWriterIsReportedButExcluded`,
> `TestScope_SealRecordsTheHeadInTheParent`, `TestScope_ASealedScopeSaysWhatItCanBeCheckedAgainst`,
> `TestScope_AskTakesAConfiguredName`.

A scope is read over the union of sources (§9.8), like any record: its seed, its chain and its head,
so the tip a claim chains onto (§8.5) is the head over everything held. The seed MUST be verified
against this repository's tiers, wherever it was read from, and its tier reported. What an
unverified seed says — its name, its signer, its parent, its `responsible` — MUST NOT reach the
answer (§9.1), and its parent MUST NOT be followed.

The answer MUST carry the scope's context: its parents, nearest first, each verified the same way.
The walk ends at a seed with no parent, at one no source holds (reported as missing: the chain goes
on, but not here), at one that does not verify, or at a seed already on the path. The cockpit writes
through the kernel's `Registry.Add` and keeps no store root: a scope it seeds without a named parent
is not registered under a root scope, so the walk ends at that seed; a branch's scope chain is its
record of what it said. A store the kernel's own write path touched (`nekton seed --add`,
`nekton root`) may hold a root (`root/<keyid>`) that knows only part of what the store holds; the
cockpit's stores are not written that way.

> **Checked by:** `TestScope_ASeedFromASourceIsVerifiedAndCarriesItsContext`, `TestScope_ACockpitSeededScopeHasNoRootAbove`,
> `TestScope_AnUntrustedSeedFromASourceSaysNothingItClaims`.

`@` in a scope name is reserved for the scopes `install` opens, `<package>@<label>`: `cockpit scope
seed` MUST refuse a name containing it, so a records scope never shares a name with an installed
package's.

> **Checked by:** `TestScopeSeed_RefusesANameAnInstallScopeCouldHave`.

Every claim an answer carries that names a scope MUST carry, beside `scope` (the seed's id), `scopeLabel`: the
name its seed gives it (`branch/<b>` for a branch's scope, §8.5), wherever ask is answered (Go, the command
line's `--json`, MCP, `serve`), for the scopes of federation sources too. The seed is read and verified as
above, once per scope per answer; a seed no source holds, one that does not read and one no tier holds give no
label, and the claim is answered as before. A label is not an identity: two keys' `branch/<b>` scopes carry
two ids and one label (ADR-018 item 3). An unscoped claim has no `scopeLabel`. The text answer names no scope.
The Go API also answers a scope id's label alone, `(*Cockpit).ScopeLabel`, by the same rule.

> **Checked by:** `TestScopeLabel_AClaimInItsBranchScopeIsLabelled`, `TestScopeLabel_TwoKeysBranchScopesShareTheLabel`,
> `TestScopeLabel_AnUnscopedClaimHasNone`, `TestScopeLabel_AnUntrustedSeedLabelsNothing`,
> `TestScopeLabel_EachSeedIsReadOncePerAnswer`, `TestScopeLabel_ASourcesScopeIsLabelled`,
> `TestScopeLabel_AVerifyFailureIsLoudInAnAnswer`, `TestScopeLabel_RefusesAnUnreadableTrustKeyAndADisabledAsk`,
> `TestShellAsk_JSONCarriesTheScopeLabel`.

### 9.7 Proposing a ray, and the packages module

Rays are the ray module's (§12.11, [ADR-036](../docs/decisions/adr-036-rays-are-a-backend-neutral-module.md)). `ask`
with `query: "ray"` is, from v0.5.39 until v0.5.40, an alias of
`cockpit ray propose` that says so on stderr; so are `workflow propose|extract` of `ray propose|extract`. A binary
without the ray module MUST refuse `ask` with `query: "ray"` and `publish` with `kind: "ray"` as `module.absent`
(its `clause` `ADR-036`), naming the ray module.

`workflow …` (list, show, run, runs, status, trace), the jobs journal of the runs it starts (§12.5: the serve methods
`workflow/run`,
`run/list` and `run/status`, and the events `events/run*`) and the MCP tools that run an installed workflow come from
the packages
module (`cockpit/workflowmod`, linked by `cockpit/defaults`; `PRINCIPLES.md`, principle 1). A binary that does not
link it MUST refuse `cockpit workflow` and those three serve methods as `module.absent` (`clause` `ADR-015`), naming the
module and how a binary gets it, MUST still answer every other `ask`, `say` and `publish`, and serves no run events
and no workflow tools.

The same module brings `cockpit install`, the spectrum an environment class names (§7.5) and the labels of the
build keys of admitted packages (`show --json`, §12.3). Without it `cockpit install` is refused as
`module.absent`, `show --json` answers `"packages": {}`, and `say` with `reproduces` for a run that names an
environment class MUST refuse `module.absent` when the repository has installed packages (one could carry the
class's normalizer, and the reproduction level must not change silently); a repository without any falls back to
`reproduction.normalizer` and `viaFrom` says so. A module's serve methods MUST NOT take a name the core serves
(`module.ReservedMethods`): registering one is refused, as a command named like a core command is.

> **Checked by:** `TestRayAbsent_TheRayAliasesRefuseModuleAbsent`, `TestRay_TheOldSurfacesAreAliasesThatSaySo`,
> `TestPackagesAbsent_RecordsAreStillReadAndWritten`,
> `TestPackagesAbsent_SayFallsBackToTheConfiguredNormalizerWhenNothingIsInstalled`,
> `TestPackagesAbsent_SayRefusesWhereInstalledPackagesCouldCarryTheNormalizer`,
> `TestServe_WithoutThePackagesModuleItsMethodsRefuseModuleAbsent`, `TestRegister_RefusesWhatWouldBeAmbiguous`,
> `TestServe_EveryCoreMethodIsReserved`, `TestTheCoreGainsNoOptionalModule`.

### 9.8 Federated sources *(optional)*

Where a record lives is not something the kernels know, so which other registries are read together
with the own one is said in the configuration, under `federation.sources`. Each source has a
`name` and a `kind`; a kind says how one kind of place is read. The core provides `dir` (a directory
holding `.kton/plankton` and `.kton/nekton`, §5.6) and `git`; an extension MAY register further kinds the same
way a repo backend is registered (§5.5).

A `git` source names a remote and, optionally, a branch: `{"name", "remote", "branch"}` (the kind is
implied by `remote`; `{"kind": "git", "url"}` is the older spelling of the same source; no branch reads
the remote's default branch). Sources on branches of one remote MUST share one bare repository in the
source cache and one fetch per read or pull; each is read in place from a detached worktree at its
branch, so a reader federates others' branches directly (ADR-027). A branch the remote lacks MUST be
refused, not read as empty. A git source's copy MUST change only on a pull: `federation pull`, `sync`, or a
listener's own pull (§12.7), or serve's `federation/pull` and `pullMs` (§12.5), all through the Go function `PullSources`, which pulls every source whose kind
can be pulled (a `dir` source has nothing to pull) and MUST NOT let one that fails keep the others from being
pulled; it names every one that failed. A pull holds the cache's lock, so a remote that does not answer MUST NOT hold it
without end, whoever pulls: a fetch into a copy that is there ends after 60 s, asking for the default branch after 20 s
(the fetch that came before it counts), and a repository whose fetch failed is not asked again in the same pull. The
first fetch of a repository has no such bound. Git MUST NOT prompt while a bound can end it; a person pulling at a
terminal is asked by a second fetch without a bound, when the bounded one failed for another reason than its bound.

Reads of a source cache that holds every source already (its clone, its branch, its stores numbered) MUST NOT
wait for one another: they hold the cache's lock (`fetch.lock`) shared, and a kind that can tell (the Go
interface `source.ReadFetcher`; `git` and `dir`) is fetched for reading only. A read that has to write the cache
(a first clone, a branch not fetched yet, a worktree or a numbering missing) or a kind that cannot tell takes the
lock exclusively, as a pull does, and fetches as before; what a read sees is the same either way.

> **Checked by:** `TestInputs_ReadsOfAClonedSourceShareTheLockAndAFetchExcludes`, `TestGit_FetchReadWritesNothing`,
> `TestGit_FetchReadOfABranchNotFetchedNeedsAWrite`, `TestGit_TwoBranchesOfOneRemoteShareOneFetch`, `TestGit_ABranchTheRemoteLacksIsSaid`,
> `TestGit_ValidateTheBranchShape`, `TestFederation_BranchesOfOneRemoteAreReadDirectly`,
> `TestPullSources_PullsEveryPullableSourcePastAFailure`, `TestFederationPull_PrintsWhatPullSourcesDid`,
> `TestFederationPull_NamesADirSourceAsReadInPlace`, `TestFederationAdd_ADirSourceIsNotToldToPull`,
> `TestAsk_ReproductionsCountsADirSourceInLocalMode`.

Where branches send their records to a plankton branch (§12.1, ADR-034), a source naming that branch,
`{"remote": …, "branch": "main"}`, is how a branch reads the others' records; the union reads a record present in
both once. Locators keep naming the branch commit that holds the bytes.

> **Checked by:** `TestMainline_ABranchReadsOthersRecordsThroughASourceNamingMain`.

`PullSources` records each source's last attempt, `{at, ok, error?, was?, now?, by}`: when (RFC 3339, UTC),
whether it succeeded or why not, where the source was and is now, and who pulled (`pull`, `sync`, `listen`,
`serve`, named by the caller with `PulledBy`). The record MUST be kept in the source cache beside the clones
(`pulls.json`), outside the repository, written whole and renamed into place under the lock the pull holds; a
source no longer configured leaves it at the next pull; it is
cache metadata for a display, so losing it loses nothing else, and nothing decides on it. `federation list --json`
and serve's `federation/list` carry it per source as `pull` (absent when none is recorded), through the Go function
`LastPulls`; the text listing says it in one line.

> **Checked by:** `TestPullSources_RecordsTheLastAttemptOutsideTheRepo`,
> `TestServe_AFailedPullIsAnEventAndTheListingCarriesThePull`, `TestFederationPull_PrintsWhatPullSourcesDid`,
> `TestListen_AFailedPullIsReportedAndThePassRuns`.

`federation pull --json` and serve's `federation/pull` (`{source?}`, §12.5) MUST answer through the Go function
`PullFederation`, which pulls as `PullSources` does (the same lock, the same record) and answers one entry per source
it tried, in the configuration's order: `{source, kind, from?, to?, moved, error?}`, where `from` and `to` are the
revision before and after in the kind's own terms (a git source's commit; no `from` for a first clone) and `error`
is a refusal `{code: "source.pull-failed", clause, reason}` for a source whose pull failed. On the command line the
answer is one JSON document and the exit code is 1 when a source failed, as for the text, which stays as it was;
nothing to pull (no pullable source, or none of that name) is refused, `source.none`.

> **Checked by:** `TestFederationPull_TheJSONFormNamesEachSource`, `TestServe_FederationPullBringsAPushedClaimAndItsEvent`.

- `ask`, the served and published union (§12.2) and search MUST read the union of this repository's own registry
  and every source, joined by record id: the kernels' union (`OpenUnion`), read in place. Writes MUST go
  to its own registry only; a source is never written to, and nothing is copied from a source, neither
  into its own registry nor into a cache. Reading a registry of the union MUST NOT change it either: each
  is opened read-only, so no numbering is persisted into it and no registry is created where it has none.
  A source with no registry at all MUST be refused, not read as an empty one.
- Every record entering the union MUST pass the registry's own checks (the checks the kernel's union read
  applies, and plankton's `CheckAdmissible`, which Add applies). A source holding a record that does not,
  one whose registry reports skipped or refused records, or one whose store has a line that does not parse
  (kton v0.4.2 `Unreadable`), MUST be named in the failure; a partial union MUST NOT pass for a whole one.
- A read MUST NOT fail because one source cannot be read: its branch is not on the remote, it holds no
  registry there, its remote does not answer or a fetch fails. `ask` (every query but a query run, §9.9;
  `feed` keeps the source's place in its cursor, §9.10) MUST answer from this repository's own registry and the sources
  it can
  read, and MUST name each source it did not read, once, with its reason, so a partial answer is never taken for
  a whole one: in the answer as `unreadSources: [{name, code: "source.unreadable", reason}]` (absent when every
  source was read; the Go function `binaries.ReadPast` collects them), and on the command line as one line per source on stderr,
  `source <name> can't be read: <why>`, beside an exit code of 0. Such a source is named, never read as empty,
  and is fetched once per answer. A refusal of an `ask` that went past a source names it in its reason too.
  What reads through `ask` and shows or acts on the answer MUST NOT drop the list: `workflow propose` and
  `run list` print the same lines on stderr, the listener refuses a pass whose rules were read past a source
  (§12.7), and `say`'s overview offers the values used so far of the sources it read (the Go function
  `FieldValues` reads past as `ask` does and returns the unread sources) and prints the same lines, as its
  steps hint in a refusal does; a listener's pass carries them (`unreadSources`) and `listen run` prints the same
  lines, and serve's events say each as an `events/sourcePullFailed` (§12.5). `Cockpit.Foton`,
  `Cockpit.FetchFoton` and `run new --from` read a record past such a source in the same way (§12.3).
  This repository's own registry is never gone past: one that cannot be opened fails the read. A source that was read
  and
  holds a record the union does not take still fails it (the item above), and a source the configuration cannot
  load is refused at load. A query run (`sparql` with `reproducible`, §9.9), the served and published
  union (§12.2) and `federation add` still fail on a source that cannot be read. A record's material read across
  the union (its locators, the environment it ran in) MUST NOT be answered as empty when the union cannot be
  read or a registry that is there cannot be opened: that is an error, or, read past, the source is left out and
  named; an empty answer would read as "this record carries no locators".

  > **Checked by:** `TestFederation_ASourceThatCannotBeReadIsNamedAndTheRestAnswers`,
  > `TestFederation_NoSourceReadableAnswersFromTheOwnAndNamesEach`,
  > `TestFederation_AnOwnRegistryThatCannotBeReadStillFails`, `TestInputs_ReadPastNamesASourceOnceAndFetchesItOnce`,
  > `TestWorkflowPropose_TheTextFormNamesASourceItCouldNotRead`, `TestListen_RulesReadPastASourceRefuseThePass`,
  > `TestSayOverview_ReadsPastASourceItCannotReadAndSaysIt`, `TestFoton_ReadsPastASourceItCannotReadAndNamesIt`,
  > `TestRunNewFrom_ReadsPastASourceItCannotReadAndSaysIt`, `TestSparql_ASourceThatCannotBeReadIsNamedAndTheRestAnswers`,
  > `TestRunList_ReadsPastASourceItCannotReadAndSaysItOnce`, `TestMaterialForFoton_AnUnreadableUnionIsAnErrorNotNoMaterial`,
  > `TestMaterialForFoton_ARegistryThereThatCannotBeOpenedIsAnError`,
  > `TestFeed_ReadsPastASourceItCannotReadAndSaysIt`, `TestFeed_ReadsPastASourceItCannotReadAndKeepsItsPlace`,
  > `TestEvents_FlowPastASourceTheFeedCannotRead`, `TestServe_EventsFlowPastASourceTheFeedCannotRead`,
  > `TestListen_AFeedReadPastASourceIsSaidAndItsClaimsComeLater`.

- A source MAY yield more than one registry — a place holding several participants side by side
  (a site and the packages installed in it, each with its own records). Each is read as it is; none
  is copied into another.
- A source adds records, never signers: the configured trust tiers remain the ceiling (§9.1).
- A source adds the files it loaded too (§12.6), unless its entry says `"loads": false`: they are named
  graphs of this repository's queries, each read from the source and checked against its hash. They are
  content, attributed only by a foton the trust tiers verify, as every loaded file is.
- A source adds records, never vocabulary: a source's claim reads through this repository's templates and
  aliases (§9.11). One predicate, one template: a source's claim whose predicate a template here declares
  reads that template's field terms; one whose predicate no template here declares keeps `lab:<field>`.
  To read a source's own terms, admit its package (`claims.allowedPackages`, §8.1).
- A kind that is not available in the build MUST be refused when the configuration is loaded.
- Readers of one repository MUST be able to run at once — an editor, a watcher and a script are
  separate processes. A union is opened in memory by each reader and written nowhere, so readers do not
  wait for each other to read. Fetching or pulling a source into its cache takes the cache's lock
  exclusively, and a union read holds it shared while it opens the cache in place, so no read sees a
  source half pulled.
- A claim that waits for its seed or prev is not a refused record, however many lines hold it (a
  co-signature, two sources mirroring it).

> **Checked by:** `TestFederation_ReadsTheUnionOfOwnAndSources`, `TestFederation_UnknownKindIsRefusedAtLoad`,
> `TestFederation_ReadingASourceLeavesItAsItWas`, `TestFederation_ConcurrentReadersAllAnswerWhileTheSourceChanges`,
> `TestFederation_ALineASourceCannotParseFailsTheUnion`, `TestFederation_ARecordASourceCannotLoadFailsTheUnion`,
> `TestFederation_ARecordAddWouldRefuseFailsTheUnion`, `TestFederation_TheUnionIsReadInPlace`,
> `TestFederation_AClaimWaitingInTwoSourcesDoesNotFailTheUnion`, `TestFederation_ACoSignedWaitingClaimDoesNotFailTheUnion`,
> `TestFederation_ARefusedLineBesideAWaitingClaimFailsTheUnion`, `TestFederation_APlantedIdBesideAWaitingClaimFailsTheUnion`, `TestFederation_ACorruptObjectInASourceFailsTheUnion`,
> `TestFederation_APullAndAUnionReadTakeTurns`, `TestFederation_APullWaitsForUnionResolves`, `TestFeed_APullWaitsForTheFeed`,
> `TestFetchFoton_ARefusedReadLeavesACheckoutWithoutRegistriesAsItWas`.

### 9.9 A query of one's own *(optional)*

`ask` MAY answer a SPARQL query the caller wrote (`query: "sparql"`, the query in `sparql`). It reads the
dataset a vocabulary query reads (§12.4): every plankton record of the union, attributed only where a
key of the trust tiers verifies it, and the claims such a key signed. A free query adds no signer and
reaches no record outside that dataset, so it is under the same ceiling as every other answer (§9.1).

- A SELECT and an ASK MUST be answered, and any other form (CONSTRUCT, DESCRIBE, an update) MUST be refused
  before it runs. A query that calls an endpoint (`SERVICE`) or names its own
  dataset (`FROM`, `FROM NAMED`) MUST be refused before it runs. The dataset is the cockpit's to
  choose, and a query MUST NOT answer differently by where it is evaluated.
- `ref` and `filter` MUST be refused beside it. The query narrows itself, and a filter that did
  nothing would read as one that did.
- With neither `query.image` nor an index daemon there is no engine, and the query MUST be refused
  `query.not-configured`. `index.url` is a daemon only under `index.kind: "oxigraph"`: under another kind and
  without `query.image` the refusal names `index.kind`, and nothing is started
  (`TestSparql_AnIndexURLWithoutTheOxigraphKindIsNoEngine`). Under `index.kind: "oxigraph"` with neither
  `index.url` nor `query.image` the daemon is the pinned Oxigraph binary run as a process (§12.4); on a machine
  where it is not installed the query MUST be refused `query.not-configured`, naming `cockpit index install`, and
  nothing is downloaded (`TestSparql_TheProcessDaemonWithoutItsBinaryNamesInstall`).
- The answer MUST carry the variables in the query's order, the rows or the ASK's boolean, and where
  it was evaluated (`via`). Rows beyond the limit (default 1000, at most 10000) MUST be cut, and the
  answer MUST say so (`truncated`). Evaluation is bounded by a timeout (default 30 s, at most 120 s).
  Through the index the timeout MUST count only the time the query is with the engine (sent, evaluated, its
  answer read), not a wait for the index: for `busy.lock` while a flush or restart of the daemon holds it, or
  for a restart that dropped the query before it is sent again (§12.4). A query the engine takes longer for
  MUST be refused `query.timeout`; one that waited for the index longer than its timeout before it could be
  sent MUST be refused `index.busy`, not `query.timeout`, and is not sent: a frontend can say the index is
  restarting rather than that the query ran too long. The caller's own context still ends either wait. A query
  `cockpit index rebuild` emptied the store under is refused `index.busy` too (§12.4). A query the engine answers with
  500 and `Resource temporarily unavailable` SHOULD be asked once more after a short pause, which is not counted
  either; a second such answer MUST be given as it is, and a write MUST NOT be sent again for it (checked by
  `TestQuery_AnEngineShortOfAResourceIsAskedOnceMore`).
  One index daemon MUST be sent at most 4 queries (`/query`) at once by every cockpit on the machine together: a
  query holds one of 4 lock slots in the index directory (`query-slot-<i>`) while it is with the daemon, and one that
  finds every slot held waits for one. That wait is a wait for the index too: not counted in the timeout, bounded
  together with the wait for `busy.lock` by the timeout's length, and refused `index.busy` past it. Writes and the
  requests a start or restart makes under the daemon lock take no slot. The number is the daemon's, not a
  repository's (repositories sharing a daemon would disagree about it), so it is no configuration key. A slot
  counts the engine's work, not the caller's wait: a query the cockpit gives up on (its timeout spent, or its
  caller's context ended) is still evaluated by the engine until its answer or its own timeout (#752:
  100 % CPU 8 s after the client left). So its caller MUST be answered at once (`query.timeout`, or its
  context's error), while the request goes on and its answer is read and dropped; its slot MUST stay taken until the
  engine has answered, or for at most 120 s and a grace of 10 s, also when its process ends first (a one-shot
  `cockpit ask` that timed out and exited). A slot is a file lock, which goes with its process, so the slot's file
  also names that deadline from when the query is sent until the engine is done with it; a slot whose lock is free
  but whose file names a deadline still to come is taken. A deadline past, unreadable or further off than the 130 s
  and a minute (for another process's clock) is ignored, so no file keeps a slot taken for longer. Removing the daemon (a start, restart or stop, under the
  daemon lock) ends every evaluation and empties the deadlines. `busy.lock` is let go with the caller, so a flush
  or restart does not wait for an abandoned query.
  The index daemon MUST be started with the engine's own query timeout at the maximum (`serve --timeout-s 120`),
  so a query the cockpit cut off does not run on in the engine past it; a running daemon keeps the arguments it
  was started with, and its next start takes them.

  > **Checked by:** `TestQuery_AWaitForAnothersFlushIsNotTheQuerysTimeout`,
  > `TestQuery_AnIndexBusyLongerThanTheTimeoutIsSaidSo`, `TestQuery_AQueryTheEngineTakesTooLongForIsATimeout`,
  > `TestQuery_TheCallersContextEndsTheWait`, `TestQuery_AWaitForARestartIsNotTheQuerysTimeout`,
  > `TestSparql_AnIndexBusyIsNotAQueryTimeout`, `TestServe_TheDaemonCarriesTheQueryTimeout`,
  > `TestQuerySlots_TheNPlusOnethWaitsUntilOneIsLetGo`, `TestQuerySlots_NeverMoreQueriesAtTheEngineThanSlots`,
  > `TestQuery_AWaitForASlotIsNotTheQuerysTimeout`, `TestQuery_EverySlotHeldLongerThanTheTimeoutIsBusy`,
  > `TestQuerySlots_AQueryGivenUpOnStillCountsAtTheEngine`, `TestQuerySlots_TheCallerIsAnsweredAtOnceAndTheSlotGoesWithTheEngine`,
  > `TestQuerySlots_AnEngineThatNeverAnswersHoldsTheSlotOnlySoLong`,
  > `TestQuerySlots_ASlotOutlivesAProcessThatExitsWithItsQueryAtTheEngine`, `TestQuerySlots_OnlyADeadlineToComeKeepsAFreeSlotTaken`.
- It reads one of two datasets, both chosen for the trust tiers (ADR-013). `claims`, the default:
  the records, and every claim a trusted key signed as one node with its subject, fields, signers,
  scope, position in the scope's chain and whether it is current. `nanopub`: the records, and each
  such claim as the kernel's nanopublication graphs. Position MUST count every claim of a chain;
  only claims a trusted key signed are shown, and only they supersede one another. The answer MUST
  name the dataset it read; any other dataset MUST be refused.
- With `format: "sparql-results+json"` the answer MUST also carry the same rows, or the boolean, as a
  SPARQL 1.1 Query Results JSON document (`results`), each value with its type (`uri`, `literal`,
  `bnode`), datatype and language. Any other format MUST be refused.
- A query MAY be named instead of written (`name`): a query an allowed package brings
  (`claims.allowedPackages`, §8.1). It MUST be read exactly as the same text passed in `sparql`, and the
  answer MUST name the package it came from (`from`). Naming a query no allowed package brings, or
  giving both `name` and `sparql`, MUST be refused.
- `bind` MAY give the query's variables values, each a plain literal in a `VALUES` clause put first into
  the query's outermost group (the `WHERE` clause) and first into the group of every sub-select, so a
  `FILTER` of those groups sees it: a sub-select is evaluated on its own and would not. A group is told
  from the brace of an expression (`EXISTS { }` in a `SELECT`'s expressions) by the parentheses around it.
  A sub-select that uses a bound variable's name for its own purpose is bound too, so one that needs the
  variable free MUST name it otherwise. A `FILTER` in a group nested inside `OPTIONAL` sees the bound
  value only through the join, as SPARQL evaluates such a group on its own. A value MUST NOT
  become query text, a name that is not a variable name MUST be refused, and so MUST a query without a
  group to bind into.
- `bindTerms` MAY give variables typed terms in the same clause: an IRI, or a literal with a datatype
  (`--bind-iri VAR=IRI`, `--bind-typed VAR=VALUE^^xsd:integer`). Each MUST be written as one RDF term:
  an IRI MUST be absolute and contain nothing that ends it, an xsd datatype's lexical form MUST be
  valid for it, and anything else MUST be refused. A variable bound in both MUST be refused. An IRI
  that is a kton id (`sha256:` and 64 hex digits) MUST be bound as the node it names,
  `https://kton.dev/o/<hex>`, and any other `sha256:` value refused
  (`TestBind_AKtonIDIsTheNodeItNames`).
- A federation source that cannot be read MUST be gone past as by every other `ask` (§9.8), over the union and
  through the index alike: the answer MUST leave out everything the source holds, its records, its claims and
  the files its load list brought, and MUST name it in `unreadSources` (`source.unreadable`, with the reason it
  was not read), with one line per source on stderr at the command line. Through the index it MUST NOT be
  answered from the store's last read of the source: the view is the one of the registries read now (a view
  per set of registries, as when a source leaves the configuration), so both ways answer alike and the reason
  never has to say "as last read". Once the source can be read again it is in the answer and not named. The
  same holds for a named query (`name`, `--name`, `bind`), over `serve` and over MCP; a package's query tool
  (`mcp --vocabulary`) answers the query's answer with `unreadSources` beside it. A query run is not gone past:
  it is recorded and kept, and fails on such a source. This repository's own registry is never gone past, and a source
  read
  and holding what the union does not take fails the query (§9.8).

  > **Checked by:** `TestSparql_ASourceThatCannotBeReadIsNamedAndTheRestAnswers`,
  > `TestSparql_ServeAndMCPNameASourceThatCannotBeRead`, `TestSparql_AQueryToolNamesASourceThatCannotBeRead`,
  > `TestSparql_AQueryRunOverASourceThatCannotBeReadStillFails`,
  > `TestSparql_ASourceReadAndWrongAndTheOwnRegistryStillFail`,
  > `TestLoad_ASourceGoneIsLeftOutOfTheIndexsAnswerAndNamedUntilItIsBack`,
  > `TestSparql_ANarrowedQueryLeavesAnUnreadSourcesLoadsOut` (both `-tags docker`).

A query MAY be a **query run** (`reproducible`, `--reproducible`; ADR-020). It MUST be evaluated over the
dataset built fresh in a container of its own (`query.image`), never the index, and MUST be refused
(`query.not-reproducible`) when it calls `NOW`, `RAND`, `UUID`, `STRUUID` or `BNODE`, uses `SAMPLE` or
`GROUP_CONCAT`, has a `LIMIT` or `OFFSET` in a sub-select or without a top-level `ORDER BY` naming every
projected variable (`SELECT *` cannot), answers with a blank node, or has more rows than the limit; these are
decided on the query's words, not inside its strings, IRIs or comments. It is recorded as a foton of kind
`query/sparql` (descriptor: dataset, projection version, engine): inputs the query and a manifest of what it
read (version 2: each registry's sorted record and claim ids, each scope's tips, the trust keys and tiers,
the view it was evaluated with (the signers' names, the templates, the alias files and the row templates),
the admitted package revisions, the projection version, the engine, and in the claims dataset with
`index.derived` on each file loaded for the repository, its own loads and its sources' (§12.6), by its hash and media type), output its result as a sorted multiset
of terms in N-Triples form; it MUST be evaluated with the pinned trust and view, not the repository's
present. Every byte named is put in the content store, and the registry and the content store are persisted.
The answer carries the run (`run`). A second run of the same query is another record: the first is now in
what it reads. A loaded file whose bytes are no longer those it was loaded as MUST refuse the run, named; a source's
such file is left out of the run, as the index leaves it out. Every loaded file
a run reads MUST pass a load's checks, at the run and at each reproduction under the reader's own
configuration (a type a load reads, no XML entities, `index.derived.maxBytes`, and all of them together
within `index.derived.maxTriples`), and the engine MUST run bounded in memory (`query.memory`, 4g by
default), processes and time: a run made elsewhere may list bytes no load here would take. A run that read
loaded files or was narrowed is manifest version 3. A run MAY be narrowed
(`graphs`, `--graph`) to scopes, by configured name or seed, and loaded files, by hash: the claims of
other scopes and the other loaded files MUST then be in neither its rows nor its manifest, which names the
graphs (`graphs`); unscoped claims and the steps stay in. A graph that is no scope or loaded file of the
repository MUST be refused (`argument`).

A plain query (no query run) MAY be narrowed the same way (`graphs`, `--graph`), with the same meaning: scopes
by configured name or seed, loaded files by hash, never an index graph's name. Its default graph is then the
steps, the unscoped claims and the claims of the scopes named (with what those claims assert about other
subjects), and the signers' names and the claim graphs' metadata as for every claims query; its named graphs
are those claim graphs and the loaded files named, and no other. A claim of another scope MUST NOT be in its
rows, and every row MUST come as often as in the whole view's answer restricted to those graphs: a triple that
claims of two scopes named both assert about something else counts once (through the index the side graphs are
listed as one graph written for the query alone and dropped after it;
`TestSparql_ANarrowedAnswerCountsATripleTwoScopesShareOnce`, `TestNarrowUnion_HoldsASharedTripleOnceAndGoes`,
`TestFreeIn_ANarrowedQueryLeavesNoUnionBehind`, `TestSparql_EveryPackageQueryGivesTheSameRowsInEveryLayout`). The answer MUST name what it was narrowed to (`graphs`: the seed ids and file hashes) and exactly the
claim graphs it read (`claimGraphs`, each with its index graph's name, `graph`, when read through the index).
A name that is no scope or loaded file MUST be refused (`argument`), never matched as nothing; through the
index, so MUST a seed that is neither configured (`claims.scopes`) nor a scope the view holds claims of (a
configured scope with no claim yet reads nothing of it). Graphs with the `nanopub` dataset MUST be refused for
a plain query. Without the index it is evaluated in a container over the narrowed union, as a query run is, and
not recorded. Through the index a scope's claims are as the whole view projected them, so a claim another
scope's claim replaces is shown replaced; a query run projects the narrowed claims alone. The reader graph
the index lists (the names and the metadata) describes every claim graph of the view: a narrowed query that
reads another claim graph's metadata is not bounded by its narrowing (§12.5).

`cockpit reproduce <run>` MUST read the run's manifest from the content store (the repository's own, else a
source's), build the dataset again from the registries over exactly the pinned ids, evaluate it with the
pinned trust, view and engine, each pinned loaded file read from the content store into the graph its
hash names, and compare the canonical result's hash with the run's output. A match is
`reproducible`. It MUST be signed (recorded as the run's own foton, signed by the reproducer, so the run's
`reproductions` count it) only when a key of the reproducer's tiers signed the run and every key the run's
trust pinned is in them, or the reproducer asks for it (`--sign-anyway`); otherwise it MUST be answered
reproducible and not signed, saying why (`notSigned`: the run's signer, or the keys not trusted here): a co-signature counts as a reproduction by a distinct
key others may trust. What differs from the reproducer's present (a pinned key not trusted here, a run
signed by no key trusted here, another vocabulary, other packages) MUST be said beside the match (`notes`),
not counted against it. It MUST be refused: `reproduce.missing`
when the record or a pinned byte cannot be found, naming it; `reproduce.unsupported` for another manifest
version or projection version, or an engine not on the machine (never pulled); `reproduce.mismatch` when the
result differs, with the row counts and the first row that differs; `query.not-reproducible` when a pinned id
is in no registry read.

> **Checked by:** `TestCheckReproducible`, `TestQueryRun_IsARecordWithItsManifest`, `TestReproduce_QueryRun`,
> `TestReproduce_ARunOnKeysNotTrustedHereIsNotSigned`,
> `TestReproduce_ARunByAnUntrustedSignerIsNotSigned`, `TestQueryRun_ALoadedFileIsAnInput`,
> `TestQueryRun_GraphNarrowsTheRun`, `TestSparql_GraphsNarrowAPlainAskThroughTheIndex`,
> `TestServe_AnAskNarrowedByGraphsIsNotMovedByAnotherScope`, `TestQueryRun_ALoadedFileALoadWouldRefuseIsRefused`,
> `TestQueryRun_RelativeIRIsResolveAsInTheIndex` (`-tags docker`), `TestToolArgs_TheEngineIsBounded`.

The vocabulary of the projection, with examples, is in [docs/sparql.md](../docs/sparql.md). Every
example there is run by a test.

> **Checked by:** `TestCheckFreeQuery_TakesSelectAndAskOverTheCockpitsDataset`,
> `TestSparql_RefusesWhatItWouldNotAnswer`, `TestSparql_ChecksTheQueryAndNeedsAnEngine`, `TestSparql_AnIndexURLWithoutTheOxigraphKindIsNoEngine`,
> `TestVocabulary_AnAllowedPackageBringsItsTemplatesAndQueries` (`-tags docker`),
> `TestShellSparql_ReadsTheQueryFromAFile`, `TestBind_TypedTermsAreOneTermEach`,
> `TestParseResults_ReadsASelectAndAnAsk`, `TestClaimView_KeepsPositionAndInfersNothing`,
> `TestClaimView_AppliesTheTemplatesTermsAndTypes`, `TestBind_GoesFirstIntoTheWhereClause`, `TestSparql_TheExamplesAnswerOverAFixture` (with its
> standard-results subtests; `-tags docker`).

### 9.10 The feed *(optional)*

`ask` MAY answer `query: "feed"`: the records of the union in the order the kernel's feed numbers
them (kton §12), after a `cursor` the previous answer handed out. It is how a program follows the work
without reading the registry's files.

- Every record MUST come with its verdict: every configured key that verifies it (`signers`, in the
  order of its signatures), each with its tier and the name the trust configuration gives it. A
  signature's declared keyid MUST NOT decide who signed; only verification does. A record no configured key verifies MUST NOT be shown;
  it is counted (`untrusted`), as in every other answer (§9.1).
- The answer MUST carry the cursor to ask from next. Asked from it, a registry that did not move MUST
  give nothing again; one whose numbering changed MUST be read from its start. Records beyond the
  limit (default 1000, at most 10000) MUST be left to the next page, and the answer MUST say so
  (`more`); across pages a record of a registry MUST come once, and a registry's records MUST come in the
  order of their positions, whatever order the kernel holds them in.
- A registry that the configuration names more than once, as two sources at one place, MUST be read once, under the
  first name.
- A registry read from its start although the cursor was not the beginning MUST be named in the answer
  (`reread`: `own`, or the source's name), on every page until it has been read to its end, so a follower
  can tell that its records after the cursor include old ones: one whose numbering changed since the cursor,
  and a source the cursor does not know (it joined the federation since, or held nothing then). The own
  registry unknown to a cursor held nothing then, and is not named. A cursor of `""` names none.
- `ref`, `sparql` and `filter` MUST be refused beside it, and so MUST a cursor this cockpit did not
  hand out.
- A federation source that cannot be read MUST be gone past and named as by every `ask` (`unreadSources`, §9.8),
  and its registries MUST keep their place in the cursor the answer hands out, as they stood in the cursor asked
  from: once it can be read again, its records after that place come, none skipped and none twice. A source that
  could not be read when the cursor was first handed out has no place in it, and is read from its start then,
  as a source that joined.

> **Checked by:** `TestFeed_ReadsPastASourceItCannotReadAndKeepsItsPlace`, `TestFeed_ReadsPastASourceItCannotReadAndSaysIt`,
> `TestFeed_TheRecordsAfterACursorWithTheirSigner`, `TestFeed_RefusesWhatItDoesNotTake`,
> `TestSignersOf_EveryTrustedKeyThatVerifiesARecord`, `TestFeed_ARenumberedRegistryIsNamedReread`,
> `TestFeed_ASourceThatJoinedIsNamedReread`, `TestFeed_PagesGiveEveryRecordOnceAcrossScopes`,
> `TestFeed_APlaceNamedTwiceIsReadOnceAndEnds`.

### 9.11 The query view's vocabulary

The query projection §9.9 answers over (ADR-013) is **cockpit vocabulary, not protocol**. The kernel's one
RDF face is nanopub; query and view conveniences live here, and the kernel keeps what is signed and
verified. The vocabulary is versioned with this specification. Before 1.0 a version need not be read by
the next one: a query written for one view version is rewritten for the next, not translated.

Its terms keep the `nk:` prefix (`https://kton.dev/v/`). Every node is a content IRI,
`https://kton.dev/o/<hex>`: a foton, a file, a claim and a scope's seed alike, so the projection joins
with every other store that names records by hash. Nanopub's Trusty URIs belong to the published form only.

**View vocabulary 1** (cockpit v0.5.0, with kton v0.4.0). Some of its terms are the kernel's: kton names
them in its vocabulary package (`kton.dev/plankton/vocab`, kton's `spec/vocabulary.md` §2), they mean what
the kernel says, and the view writes them as the kernel's projections do (a foton's terms, such as
`nk:declared`, among them). The others are the cockpit's, defined here; the column "whose" says which.

A claim is a node `a nk:Claim` (the cockpit's) with:

| term | whose | value |
|---|---|---|
| `nk:about` | cockpit | what the claim is about, one or more (kton #254); a claim is a subject like any other |
| `nk:template` | cockpit | the template's name |
| `nk:predicate` | cockpit | the claim's predicate IRI |
| `nk:signer` | cockpit | `https://kton.dev/agent/<keyid>`, a trusted key that verifies it; the agent has `rdfs:label` (its name) and `nk:tier` (the cockpit's: the asker's tier for it), in the default graph (§12.4: the index keeps them in a label graph of the view, not in the projection) |
| `dct:created` | Dublin Core | the signed time, `xsd:dateTime`: the signer's own clock, checked for its format only (§8.6) |
| `nk:scope` | kernel | the scope's seed |
| `nk:prev` | kernel | the claim before it in the scope's chain |
| `nk:position` | kernel | its place in the chain; the seed is 0. Unscoped claims are in the root scope's chain (kton #213) in a store that keeps a root; the cockpit's stores keep none (§9.6) |
| `nk:genesis` | kernel | `true` on a seed |
| `nk:parent` | kernel | on a seed: the parent scope's seed (kton #241) |
| `nk:replacedBy` | cockpit | on a claim that a trusted claim names in its `replaces` field, when every signer of the replaced claim also signed the replacing one, with the same template and a shared `nk:about`: that claim (ADR-013 A5) |
| `nk:replaces` | kernel | from a trusted claim to every claim its `replaces` field names, whoever signed either; a rule decides what a name by another signer means (ADR-013 A5) |
| `nk:row` | cockpit | `true` on a claim of a template that says its claims are rows, not versions (`"claims": "rows"`, ADR-018 section 5), so a "latest per subject" query leaves it out; absent otherwise |
| a field | the alias file's | under the term the template's aliases give it, else `lab:<field>` (`https://kton.dev/v/lab/`, the kernel's namespace for fields no alias resolves, no term of its own), typed by the field's type (`docs/sparql.md`); a nested object's fields, at any depth, go through the aliases the same way |

No other state is inferred: nothing is "current", nothing is superseded unless a claim says so. An alias
MUST NOT name a term of this table, nor any other `nk:` term: a field aliased to one stays `lab:<field>`.

The default graph also describes the named graphs a query reads (ADR-018 sections 3 and 4a, `docs/sparql.md`),
in terms that are the cockpit's but for `nk:scope` and `nk:parent`:

| term | on | value |
|---|---|---|
| `a nk:ClaimGraph` | a scope's claim graph | one scope's claims (the seed among them, not counted) |
| `nk:scope`, `rdfs:label`, `nk:parent` | a claim graph | the scope's seed, its name, the parent scope's seed |
| `nk:claims` | a claim graph | how many claims it holds besides the seed, `xsd:integer` |
| `nk:unscoped` | a claim graph | `true` on the one graph of the claims that name no scope (it has no `nk:scope`) |
| `nk:source` | a claim graph | each registry that holds the scope's seed: `own` for this repository's, else the federation source's name |
| `a nk:LoadedGraph` | a loaded graph | a file `cockpit load` loaded (§12.6), named by the file's own IRI |
| `nk:loadedAt` | a loaded graph | when it was loaded, `xsd:dateTime` |
| `nk:path` | a loaded graph | each output path the records of the steps that produced the file give it; absent when none does |
| `nk:loadedAs` | a loaded graph | the name the load gave it (`--label`); absent without one |

`nk:from` and `nk:triples` are not view terms. What the index keeps of a load for itself (the path or hash
it was loaded from, its media type, its triple count, when) is under `urn:kton:loaded#` in a catalogue graph
no query's dataset holds.

> **Checked by:** `TestClaimView_ARowTemplatesClaimsSayNkRow`, `TestClaimView_AnAliasCannotNameATermTheViewWrites`
> (an alias to `nk:signer`, `nk:source` or any other `nk:` term stays `lab:<field>`), `TestScopeGraphs_EachScopesClaimsInAGraphOfItsOwn`,
> `TestScopeGraphs_AGraphNamesItsSource`, `TestLoad_ALoadedGraphIsDescribedForAQuery` (`-tags docker`).

A claim is a node only when its chain resolves in the registries the view reads: its seed and every
predecessor held (ADR-022). A claim the kernel holds waiting for a seed or predecessor that no registry of the
view holds has no node, no signer label, no position and is counted in no scope; its record graph stays in
the store and in the nanopublication dataset (§12.4), as data like any imported graph. A claim whose chain
only the union of the registries settles (its seed in one federation source, the claim in another) is a node.

> **Checked by:** `TestOxigraph_ClaimWhoseChainIsHeldElsewhere`, `TestOxigraph_AFullyResolvedChainBuildsAsBefore`,
> `TestOxigraph_AClaimThatSettlesLaterIsRecordedAsResolved` (`-tags docker`).

An admitted package's templates reach the template set through the packages module (§8.1): the core
merges what the module offers after the repository's own templates, by the rules below, and the merged set,
its origins and its template hashes are the same as when the core read the packages itself
(`TestTemplateSet_MatchesWhatTheCoreOfferedBeforeTheProvider`, `TestTemplates_TheCoreMergesWhatTheProviderOffers`).

A template's aliases are the repository's alias file (`aliases.json`) for the repository's own
templates. An admitted package's own alias file (its prefixes and terms) resolves that package's
templates only: their predicate and context before they join the template set, their fields and enum
values in the view, and an `iri` value written in its prefixes at `say`. What the package leaves as it
is, the repository's alias file resolves. No package alias joins the set the repository's templates
resolve through, so no package changes what another package's, or the repository's, words mean. A
package whose alias file names template short names is refused (`doctor` names it): the kernel prefers
such a name over a real template's, so one package could redirect another's `say`. A
claim whose predicate no template of the set declares (one a federation source signed under a template
this repository does not hold) has no aliases: its fields stay `lab:<field>`, so no alias file renames
another source's words (`TestClaimView_TheAliasFileRenamesOnlyItsOwnTemplatesFields`).

One predicate, one template: the view finds a claim's template, and with it the aliases its fields
resolve through, by its predicate. The repository's own templates come first, then the admitted
packages in the order they were admitted (`claims.allowedPackages`), each package's templates by name;
a package template whose resolved predicate an earlier one declares is not offered, and `doctor` names
it. A second package therefore never changes how the first's claims read. A claim id in `replaces` and in a `ref` field
is named in lower case.
The vocabulary 0 terms `nk:current` and `nk:supersededBy` are gone with v0.5.0, without a compatibility
period.

> **Checked by:** `TestClaimView_KeepsPositionAndInfersNothing`, `TestClaimView_AppliesTheTemplatesTermsAndTypes`,
> `TestClaimView_ARefFieldPointsAtWhatItNames`, `TestClaimView_AnAliasCannotNameATermTheViewWrites`,
> `TestClaimView_ReplacedByOnlyForTheSameSignerTemplateAndSubject`, `TestClaimView_EveryAboutAndASeedsParent`,
> `TestClaimView_ANestedObjectsFieldsGoThroughTheAliases`, `TestClaimView_APackagesFieldsResolveThroughItsOwnAliasesOnly`,
> `TestAliases_APackagesOwnAliasesResolveOnlyItsOwnTemplates`, `TestAliases_ASecondPackageWithTheSamePredicateDoesNotChangeTheFirsts`,
> `TestSparql_TheExamplesAnswerOverAFixture` (`-tags docker`).

### 9.12 What a say kept

`ask` MAY answer `query: "kept"`, `ref` a claim id or a start of one: the files the claim is about, as the
say that signed it recorded them (§8). It is a read of the records and the working copy; it needs no index.

- `record` MUST say which record was read: `local` when this checkout has one, else `shared`, else `none`
  (a claim signed before records were written, or by a checkout that kept nothing git tracks).
- Per file, `current` MUST compare the working copy at the path with the hash: `same`, `changed`, or `gone`
  (missing, not a regular file, a link); `""` when the record has no hash or the path is not one in the
  repository. A path out of the repository MUST NOT be read, neither as written nor through a linked folder.
- Per file, `here` MUST say whether a copy named by the hash is in `.kton/blobs` or `.kton/local/blobs`
  now (its bytes are not hashed by this answer: a reader checks them before it opens them), and `signed`
  whether the claim, in this repository's registry, carries the hash. `signed` covers the hash, never the
  path: the record is not signed, so the path is always the record's word.
- A record MUST be read only as a regular file, never through a link, and only when the claim it names is
  the one asked for.
- A start of an id (at least six hex digits) MUST name exactly one claim of this repository's registry or
  one record here; one that names none or several MUST be refused (`argument`). `filter`, `sparql`, `refs`
  and `cursor` MUST be refused beside it.

> **Checked by:** `TestAskKept_SaysHowEachFileStands`, `TestAskKept_ARecordIsCheckedAgainstTheClaim`,
> `TestAskKept_TakesAUniqueShortIDAndRefusesOthers`, `TestShell_AskKeptPrintsOneLinePerFile`.

## 10 Execution *(optional)*

A repository MAY configure the cockpit to run the published command rather than record one.

### 10.1 What it changes

With execution configured, the string handed to the container runtime and the string pinned into the
foton are the same string, so the environment stops being attested and becomes observed.

> **Checked by:** `TestContainer_PublishRunsTheCommandAndPinsWhatItRanIn`, `examples/07-run-in-container`.

### 10.2 The container

The image MUST be digest-pinned. The run MUST be network-isolated unless the repository opts out,
and a cockpit MUST report when it did not isolate: such a run depended on something the foton does
not pin.

The mount MUST NOT expose the trust base. The configured keys, the substrate binaries, the
registries, `.git` and the configuration itself MUST be masked, because the repository is where they
live and the cockpit executes them **on the host** immediately afterwards. In a git worktree, where `.git` is a file,
that file is masked.

> **Checked by:** `TestContainer_TheTrustBaseIsNotInTheRoom`, `TestContainer_PublishRunsInAWorktree`, `TestContainer_TheDefaultRunHasNoNetwork`,
> `TestContainer_WithNetworkAllowedTheSameCommandReachesOut`, `TestContainer_OutputsAreOwnedByTheInvokingUser`.

A failed run MUST fail the publish and leave no commit.

> **Checked by:** `TestContainer_AFailedRunPublishesNothing`, `TestContainer_ARunThatProducesNoDeclaredOutputFails`.

### 10.3 Undeclared changes

Having run the command, the cockpit knows what changed. It MUST report files the run touched that
the publish did not declare, and MUST NOT adopt them as outputs.

Adopting them would put incidental files — a cache, a log — into the foton's identity, and two
identical runs would stop producing the same record. Reporting them is what makes a forgotten output
visible; it is the only point at which a declaration can be held against anything.

> **Checked by:** `TestContainer_ReportsAFileTheRunWroteButThePublishDidNotDeclare`,
> `TestContainer_AnUndeclaredChangeDoesNotFailThePublish`.

> **Not guaranteed:** inputs. Which files a command *read* is not observable without tracing, so the
> declaration in §7.2 is unimproved on that side — and it is the more consequential side.

### 10.4 asif, the tool shim *(optional, prototype)*

A repository MAY configure `shims`: tools that asif, the cockpit's tool shim (`cockpit-asif`, installed
under a tool's name in a calling environment), hands its calls to (ADR-014). The dispatcher is `cockpit
asif serve`. asif finds the dispatcher in `KTON_ASIF` and only there. The dispatcher MUST treat everything asif sends as untrusted. It MUST refuse a path
that is absolute or contains `..`, `.`, an empty segment or NUL, MUST hash the bytes it is sent
itself, and MUST run the tool on exactly what it staged, in the configured digest-pinned image.

A dispatcher served on a TCP port of the loopback (`asif serve --listen`) MUST refuse, before it reads a
call, a request whose Host is not the loopback (DNS rebinding) or whose `Origin` is another page's: every
browser on the machine reaches the port, and a cross-site `text/plain` POST needs no preflight. So MUST
`cockpit show` when it listens on the loopback (its default).

A run that leaves anything but regular files and directories MUST NOT be read or recorded. A run
MUST NOT be recorded when its exit code is not a result, when it did not write what a result always
has, or when an output contains a configured secret. A call is answered from a record only when this
dispatcher's key signed it and its outputs are in the content store under their hashes.

A call MUST be keyed, staged and recorded relative to its base: the deepest directory that holds its
directory, all its inputs and whatever its arguments reach with a leading `../`. Its outputs MUST go back
under that base. The same call made in another directory is the same call.

A run that leaves more than the tool's `maxOutputBytes` (1 GiB when not set) MUST NOT be read or
recorded. Nothing a run leaves under `.kton/` besides its streams is an output, on a miss or a hit. A
control stream that includes itself MUST be refused, and one included many times MUST be read once. A
link a run leaves MUST NOT be followed when its outputs are read or written back, on every platform the
cockpit builds for (on Windows, which has no `O_NOFOLLOW`, a link found before the open is refused).

**Who can call it.** The dispatcher asks for no token, and asif sends none; `KTON_ASIF` is an address
(`unix:/path` or `http://127.0.0.1:PORT`), not a secret. Over `--listen` it starts only on `127.0.0.1` or
`localhost`, and then every local user and process that can open the port can call it: only a request whose
Host is not the loopback, or whose `Origin` is another page's, is refused. Over `--socket PATH` the cockpit
sets no mode on the socket, so who can connect follows the process's umask and the folder's permissions. A
caller can make it do one thing: run a tool this repository's `shims` configure, in that tool's pinned image,
on inputs the caller sends. A run it records is signed with the operator's key (the identity's fotons key); an
answer from a record signs nothing, and the dispatcher signs nothing else. A secret the shim mounts (a
licence) is readable by whatever the tool runs, including code the caller's inputs carry, and the outputs go
back to the caller whether or not the run is recorded: the secret check above keeps a verbatim copy out of the
record, not out of the caller's hands. Fencing the dispatcher is the operator's (§13).

The dispatcher is an optional module, package `cockpit/asif`; the core package `cockpit` does not import it
(PRINCIPLES.md, principle 1).

> **Checked by:** `TestOpenFile_RefusesALinkAtTheName`, `TestAsif_ACallThatCouldLeaveTheStagingDirectoryIsRefused`,
> `TestAsif_AMissRunsInTheToolsImageAndTheSameCallIsAHit`, `TestAsif_ARunThatLeavesALinkIsNotReadOrRecorded`,
> `TestAsif_ASecretOrAFailureIsNotRecorded`, `TestAsif_ACallIsKeyedRelativeToItsBase`,
> `TestAsif_AnOutputAboveTheCallsDirectoryIsWritten`, `TestAsif_FilesUnderTheStreamsDirectoryNeverComeBack`,
> `TestAsif_ARunThatLeavesTooMuchIsNotRead`, `TestAsifCommand_ShimIsAnUnknownCommand`,
> `TestRun_TakesTheDispatcherFromKTON_ASIFOnly`, `TestSend_CarriesNoToken`, `TestCollect_ARepeatedIncludeIsReadOnce`,
> `TestCollect_NonmemTakesTheControlStreamAndWhatItReads`,
> `TestLoopbackOnly`, `TestLoopbackDoors_RefuseOtherPages`, `TestTheCoreGainsNoOptionalModule`.

### 10.5 The host executor *(optional)*

An executor MAY declare that it runs without an image (`executor.ImageFree`, ADR-028). Naming it in
`execution.executor` turns execution on by itself; a configured `execution.image` or `environment.envRef`
beside it MUST be refused when the configuration is loaded, since the record would name an image nothing ran
in. Where such an executor ran the command, the cockpit MUST record as `envRef` what the executor reports it
ran in, and MUST refuse a supplied value naming something else (§7.5).

> **Checked by:** `TestHost_TheExecutorAloneTurnsExecutionOnAndAnImageIsRefused`,
> `TestHost_PublishRecordsTheConfiguredName`.

The reference one is `host` (package `cockpit/executor/host`, linked by `cockpit/defaults`; the core does not
import it). It runs `Step.Cmd` with `sh -c` on the machine the cockpit runs on and reports
`host:<execution.options.name>`; the name MUST be configured, and MUST NOT be taken from the machine. Its
options are `name` and `env`, the names of variables passed besides `PATH`, `HOME`, `LANG` and `TMPDIR`;
every other variable of the cockpit's environment MUST be withheld.

> **Checked by:** `TestValidate_TakesANameAndEnvNamesOnly`, `TestRun_TheEnvironmentIsTheFourAndTheNamedOnes`,
> `TestRun_WhatTheCommandWroteComesBackAndADeletionIsReported`, `TestHost_ARunIsARecordOfWhereItRan`,
> `TestTheCoreDoesNotImportReferenceModules`.

It MUST run in a temporary directory outside the repository holding only what the step declares
(`Step.Paths`, which the core fills for every executor from the publish request): the declared inputs
copied, its base and output directories created, every hidden directory present and empty and every hidden
file empty. After a successful run it MUST copy back what the command wrote outside the hidden paths and
report what it deleted (`Result.Removed`); a failed run MUST copy nothing back. Links MUST be copied as links
both ways and never followed: in the copy a link into a hidden path resolves to the emptied path, and the
copy-back MUST NOT write through a link. A link to a hidden file MUST NOT bring its content into the copy, and
an absolute link naming the checkout by another spelling (a symlinked parent) MUST be placed into the copy
like one naming it directly.

Known limit: on a case-insensitive file system a write to another case of a hidden path (`.KTON/…`,
`.GIT/config`) is not recognized as hidden and goes back into the checkout.

> **Checked by:** `TestRun_ALinkToAHiddenFileIsNotFollowed`, `TestRun_AnAbsoluteLinkThroughAnotherSpellingIsRetargeted`,
> `TestRun_OnlyWhatTheStepDeclaresIsCopied`, `TestStepPaths_AreTheInputsAndTheDirectoriesTheStepWritesIn`,
> `TestRun_WhatTheCommandWroteComesBackAndADeletionIsReported`, `TestRun_AWriteToAHiddenPathIsDropped`,
> `TestRun_AFailedRunCopiesNothingBack`, `TestRun_ALinkIntoAHiddenPathSeesTheEmptiedPath`,
> `TestRun_LinksComeBackAsLinksAndNothingIsWrittenThroughOne`.

A folder bound to a git range (§7.5) is declared inputs like any other folder: its files are in `Step.Paths`
and the host executor copies them like any input; no executor reads `.git`, and `Step.Hide` is unchanged.
That its pack is recorded by hash and not committed (§7.5) changes nothing for an executor.

> **Checked by:** `TestWorkflowRun_ARangeBindsAFolderHoleAndTheStepReadsIt`.

It cannot keep a command off the network, mount a file read-only or run in an image, so a step with the
network off, a read-only mount or an image MUST be refused before anything runs; a repository that runs on
the host sets `execution.network: true`, and publish reports `networkAllowed`. A host is not something the
cockpit can pin or start again: `cockpit pin` MUST refuse a `host:` reference, and `run new --from` on such a
record says where it ran and offers no pin.

> **Checked by:** `TestRun_RefusesWhatItCannotDo`, `TestHost_NetworkOffIsRefused`,
> `TestHost_ARunIsARecordOfWhereItRan`, `TestWhereItRan_AHostIsNotOfferedAsAPin`.

A ray extracted from host records (§12.11) MUST NOT name `host:<name>` as its steps' image, with or without
`execution.entrypoint`: the steps name no image, so `workflow run` runs them under the host executor, which
records `host:<name>` again, and under the container executor they run in `execution.image` like any step
that names no image.

> **Checked by:** `TestHost_ARayFromHostRecordsRunsAgainOnTheHost`, `TestRay_AHostRecordGivesAStepWithNoImage`.

## 11 Carried evidence *(optional)*

A record MAY carry external evidence about itself: who a signing key belongs to, that the record
existed by a given time, or anything a scheme this cockpit has never heard of expresses. kton §8.1
stores such evidence as opaque bytes under a scheme token the kernel never interprets, and leaves
deciding what any of it is worth to a cockpit. This clause is that decision.

Carrying and anchoring are optional modules (`cockpit/materialmod`, `cockpit/anchormod`, both in `cockpit/defaults`): the core
calls them through hooks and does not import them (PRINCIPLES.md, principle 1). A configuration that asks for
`material.attach` or `anchor.enabled`, or for roots to evaluate evidence against, in a binary that does not link the
module MUST be refused as `module.absent` before anything is written, never skipped.

> **Checked by:** `TestRecordHooks_WithoutTheModulesSayWorksWhereNothingIsAsked`,
> `TestRecordHooks_WhereTheConfigurationAsksForAMissingModuleIsModuleAbsent`,
> `TestRecordHooks_DescribeNeedsTheMaterialModuleOnlyWhereMaterialIsConfigured`.

### 11.1 Carrying

A cockpit MUST attach every piece of evidence its configuration declares to every record it writes,
foton and claim alike. It MUST NOT refuse a scheme for being unfamiliar: the kernel accepts an
unlisted one, and a cockpit that did not would turn its own scheme list into a protocol version.

A cockpit MUST refuse to attach a private key, and MUST refuse a path outside the repository —
evidence is committed with the record it is about, so bytes nobody receiving the record can see are
not evidence. Both MUST be refused when the configuration is loaded, not when a record is written: a
publish that discovered a missing certificate halfway would leave the record registered and its
evidence absent.

Evidence MUST be attached before the record is committed, for the reason §11.3 gives for the anchor:
a record and the evidence about it belong in one commit, because a later one can be missing from a
partial share.

A cockpit MUST NOT let a failure to attach be silent. The record is valid either way — kton §8.1
guarantees material never affects validity — so the caller MUST be told that a record exists and
carries less than was intended, which is a different state from no record at all.

> **Checked by:** `TestMaterial_AnUnknownSchemeIsCarriedNotRejected`,
> `TestValidateMaterial_AnUnlistedSchemeIsAccepted`,
> `TestValidateMaterial_RefusesWhatCannotBeCarriedSafely`,
> `TestCheckMaterialFiles_RefusesEvidenceThatIsNotThere`,
> `TestCheckMaterialFiles_RefusesARootThatIsNotACertificate`, `TestMaterial_ClaimsCarryItToo`.

### 11.2 Evaluating and reporting

A cockpit MUST evaluate the evidence it is able to evaluate, and MUST report, per item, which of
those two happened. Exactly three verdicts, and no fourth:

- **verified** — this cockpit checked it and it holds.
- **carried** — it travels with the record and nothing here evaluated it.
- **failed** — this cockpit checked it and it does not hold.

*Verified* and *carried* MUST NOT be collapsed into one another. Counting unevaluated evidence as
verified overstates it; omitting it understates it; and a reader can tell neither from a record that
says nothing. A *verified* verdict MUST name what produced it.

These three are kton §8.1's own recommendation for a consumer, not a vocabulary invented here: it
asks for *verified here* (naming who checked), *carried* (nobody here evaluated it) and *failed*,
having just forbidden the kernel from reporting any verdict of its own.

Recognition MUST be by what the bytes are, not by what the scheme token claims. A certificate filed
under a house-specific scheme is still a certificate and MUST still be checked. This is the same
rule as §9.1 in a different place: what a record says about itself does not decide what it is.
Certificates are the only evidence this cockpit evaluates: anything else it can read, a timestamp token
(`rfc3161`) among it, is reported *carried*.

A certificate MUST be reported as verified only when it belongs to the key that actually verified
the record. A certificate for some other key may be impeccable and still says nothing here, and
accepting it would reintroduce "declared, not verified" by another route.

A cockpit MUST NOT fall back to the host's root store when a repository configures no trust anchor.
The answer a reader gets MUST NOT depend on which machine ran the query; with no configured root the
correct verdict is *carried*.

A *failed* item MUST NOT on its own exclude the record. Whose word counts is a trust decision, and
trust here is §9.1 plus the configuration, not the evidence judging itself.

A failure MUST say which failure it is, in a machine-readable field rather than in prose. Damaged or
forged bytes and a perfectly good certificate wired to the wrong record are both *failed*, and they
demand opposite responses — one is investigated, the other is a line in the configuration. Leaving
that difference in a sentence would make a caller parse prose to act, which is the mistake this
project removed from `say`'s reproduction level.

Evidence attached to a record that was excluded MUST NOT be reported. It is content from a record
the caller was not given, and §9.2 already forbids that content reaching them by any route; material
is one more route.

A cockpit MUST make the same verdict available to the operator before any record is written.
Evidence that will never verify — a certificate for the wrong key, or one with no configured root to
judge it against — otherwise produces valid records that report *carried* indefinitely while the
operator believes an identity was established. Nothing fails, so nothing says so.

> **Not guaranteed: the verdict does not travel.** A cockpit MUST NOT store a verdict alongside the
> evidence. What is attached is the evidence and only the evidence, so a peer that mirrors the record
> receives bytes and re-evaluates them against its own configured roots — and may legitimately reach
> a different answer about identical bytes.
>
> This is stated rather than implied because operators reliably assume the opposite. *Verified* reads
> like a property of the record; it is a property of the reading. A record is not "a verified record"
> anywhere but in the repository whose configuration produced that word, which is the same shape as
> §9.1: a trust tier is this repository's judgment, not a label the record carries.

> **Checked by:** `TestEvaluate_CertificateBoundToSigningKeyAndChainingToAConfiguredRoot`,
> `TestEvaluate_CertificateForAnotherKeyIsFailed`, `TestEvaluate_ExpiredCertificateIsFailed`,
> `TestEvaluate_RecognisesTheArtifactNotTheSchemeToken`,
> `TestEvaluate_NoConfiguredRootsIsCarriedNotVerified`,
> `TestEvaluate_UnreadableEvidenceIsCarriedAndSaysSo`,
> `TestEvaluate_RekorEntrySaysItWasVerifiedWhenAttached`,
> `TestX509Roots_NoConfiguredRootsIsNilNotTheSystemPool`,
> `TestMaterial_ACertificateForTheSigningKeyIsAttachedAndReportedVerified`,
> `TestMaterial_ACertificateForSomebodyElseIsReportedFailed`,
> `TestMaterial_EvidenceOnAnExcludedRecordIsNotReported`,
> `TestMaterial_NoConfiguredMaterialMeansNoneReported`,
> `TestMaterial_PreflightReportsTheVerdictBeforeAnythingIsPublished`,
> `TestEvaluate_EveryFailureNamesWhichOne`, `TestEvaluate_OnlyFailuresCarryAReason`,
> `TestMaterial_TheVerdictIsNeverStored`.

### 11.3 Anchoring

A repository MAY have every record witnessed in a transparency log. An anchor is one kind of carried
evidence — the kind that answers *when* — and everything in §11.1 and §11.2 applies to it.

A signature says who signed. It does not say when, and it does not prevent a signer from later
producing a different record and calling that one the original. An anchor adds an independent,
append-only witness, stored beside the record as verification material (kton §8.1). It is the only
source of a time for a record that someone other than the signer vouches for: a claim's own `when` is the
signer's clock (§8.6). The log's signed timestamp is checked when the entry is attached, not on read (§14.1).

The cockpit MUST verify inclusion and the log's signed timestamp, and MUST verify that the entry
binds to this record — a hostile endpoint replaying a real but unrelated entry MUST be refused, not
reported as anchored. A failed anchor MUST fail the call: a witness reported but not recorded is
worse than none.

A custom log MUST have a pinned public key. A log that issues its own signed timestamp and is then
checked against its own key verifies nothing.

> **Checked by:** `TestAnchor_TheProofIsAttachedToTheRecordAndCommittedWithIt`,
> `TestAnchor_AFailedAnchorFailsThePublish`, `TestAnchor_RefusesACustomLogWithNoPinnedKey`,
> `TestAnchorLive_TheEntryTheCockpitReportsIsInThePublicLog` (against the public log).

**A record already written.** `cockpit anchor <record id> [--json]`, the anchor module's command (moved from
`kton anchor --store`, kton #103/#104; a Go function `anchormod.Anchor`, CLI only, not on MCP), anchors a record
this repository's own registries hold and stores the proof beside it as the hook does, then persists the registry
it wrote. It finds a claim the nekton registry holds, in its index or deferred (kton §11), and otherwise a foton the
plankton registry holds; a record in neither MUST be refused before anything is submitted. What is submitted MUST be
the envelope the store holds, byte for byte: two signed envelopes can share an id and differ in bytes (a claim id is
the canonical hash; a foton id leaves `uri` out), and the entry binds the bytes it was handed. A record this
repository's key for its kind did not sign MUST be refused before anything is submitted. The command signs nothing,
so it is no verb; anchoring publishes, so the module is off until `anchor.enabled` or `claims.allowedModules` naming
`anchor` turns it on, and the command MUST be refused `module.off` before that (§6.4). The submission is the
cockpit's (`internal/sigstore`); the checks are the kernel's (`kton.dev/kton/sigstore`).

> **Checked by:** `TestAnchor_OffUntilConfigured`, `TestAnchor_StoresWhatTheProofNeeds`,
> `TestAnchor_RoutesADeferredClaim`, `TestAnchor_AClaimIsAnchoredWithTheBytesTheStoreHolds`,
> `TestAnchor_RefusesARecordThisRepositoryDidNotSign`, `TestTrustedRekorPubRefusesUnpinnedCustom`, `TestVerifyBinds`,
> `TestAnchor_SubmitsTheWholeEnvelopeAsADSSEEntry`, `TestRekorLiveAnchor` (against the public log, `-tags live`).

**Disclosure.** Anchoring submits the whole envelope, not a digest of it. The log receives the
command, every input and output path and hash, the environment, and the locators — which name the
repository. For a private repository its name, file layout and commands become public and stay
public. File contents do not: only their hashes. A cockpit MUST state this where the setting is
configured, and MUST default to off.

## 12 Optional surfaces

### 12.1 Persisting and sharing

What a verb wrote is made durable and shared by the backend (`persist.commit`, `persist.share`; in
git: commit and push). Both MAY be turned off. Signing and registration are unaffected; what goes away
is the locators (§7.4). The binding (§5) MUST be unaffected — turning off writing to the store MUST NOT
turn off checking which repository this is. The cockpit itself MUST NOT call a backend's tools (git):
everything it needs from the store goes through the backend (ADR-011). With sharing off, a verb MUST
NOT share at all, not even a revision an earlier call left unshared.

Several verbs MAY write to one working tree at once, for example many writers saying into one
registry. Each MUST make what it wrote durable exactly once and succeed. One MUST NOT fail because
another holds the store's lock: the cockpit's own writes take turns, and a lock held by a tool
outside the cockpit is waited out for a bounded time (30 s), as is a store's own lock or temporary file that
another writer removes while it is being added. A lock still held when that time runs out is
`store.busy`, never `store`: the repository is busy, not broken. What exists afterwards decides the
answer. A write that met the lock before anything was signed MUST be refused with code `store.busy`:
nothing exists, and the same write can be tried again. An extract (a ray, a workflow) removes the
package folder it wrote, so a retry does not meet the folder. A write whose record or claim is already
signed and stored MUST NOT be refused: it answers with the record's id and `pending`
`{code: store.busy, reason}` (and `persisted: false` where it says so), the next write commits it, and
a caller MUST NOT sign it again.

> **Checked by:** `TestConfigGuard_StillRefusesTheWrongRepoWithCommitsOff`,
> `TestPublish_WithPushOffItCommitsLocallyAndSaysSo`, `TestCommitAndPush_NeverPushesWhenNotSharing`,
> `TestSay_ParallelProcessesEachCommitTheirClaim`, `TestCommitAndPush_WaitsOutALockAnotherGitHolds`,
> `TestCommitAndPush_TriesAgainWhenAFileVanishesUnderAdd`, `TestCommitAndPush_ALockHeldPastTheWaitIsBusy`,
> `TestSay_ALockedRepositoryLeavesTheClaimPendingNotRefused`,
> `TestRay_ABusyCommitLeavesNoFolderAndTheSameExtractWorksAgain`.

A commit's message says what it carries. The subject line names the write (`files: …` for a step's files,
`kton: …` for its record, both headed by the caller's heading, the step's words or its command (§7.4), `claim: <template> on <subject>` for a say, `claims: N said in one batch`
for a batch, `claim: <template> on <ray>` for a ray's provenance claim) and MUST NOT change with what follows,
so a reader of subject lines keeps working. A commit that carries claims MUST have the claims' text as its body
after a blank line: a claim's text is the fields of its template of type `string` (or untyped), as
the caller gave them, never a field the cockpit fills (the identity field) nor a ref, file, IRI, enum, date or
number; one such field is its value, several are `<field>: <value>` lines in field-name order. A say's body is
its claim's text; a batch's holds one block per claim with text, a blank line between them, headed
`<template> on <subject>:`; a step's commits are §7.4's. A claim without
text adds nothing, and a commit without any has no body. The cockpit names no template (§1.2): any template's
string fields are its text.

A claim's text is someone else's words, and a message is read by people (`git log` prints bodies raw) and by
programs (`git interpret-trailers`, a host's co-author attribution, which read the last paragraph). So every line
of a claim's text MUST go into the body with every control, format and bidi character written as an escape
(`termsafe.Graphic`, as the command line prints data) and indented by two spaces, so that no line of it is a
trailer: git reads an indented line only as the continuation of a trailer before it, and no line the cockpit
writes before it reads as one (each block's head has a space before its colon). The parts of a subject line (a
template name, a subject, a command) are escaped the same way.

> **Checked by:** `TestSay_TheCommitBodyIsTheClaimsText`, `TestSayBatch_TheCommitBodyHasABlockPerClaim`,
> `TestClaimText_IsTheStringFields`, `TestPublish_ClaimsAboutTheFotonGoInItsCommit`,
> `TestCommitBody_AClaimsTextCarriesNoControlAndNoTrailer`, `TestClaimMessage_EscapesAndIndentsTheText`.

`persist.share: false` is commit without push ([ADR-029](../docs/decisions/adr-029-push-exactly-a-commit.md)):
every write commits on the checkout's own branch, nothing pushes, and locators are built against the commit,
resolving once it is pushed (`cockpit sync` takes in without sharing). The one way such a checkout shares is
the rule action `push.commit` (§12.7), which pushes exactly the commit a trusted claim names and nothing
committed after it; it MUST NOT commit, sync or merge.

> **Checked by:** `TestPublish_WithPushOffItCommitsLocallyAndSaysSo`, `TestCommitAndPush_NeverPushesWhenNotSharing`,
> `TestListen_APushRulePushesExactlyTheNamedCommit`.

`cockpit sync` takes in what others shared and then shares what is durable here only. It MUST NOT
rewrite a local revision — records already signed pin it in their locators — and where both sides
changed the same file it MUST refuse and leave the repository as it was.

> **Checked by:** `TestSync_TakesInTheirsKeepsOursAndRefusesAConflict`.

In git the stores' numbering (`.kton/plankton/.seq`, `.kton/nekton/.seq`), their `peers.json` and lock files
are this checkout's own and MUST NOT be committed: `.kton/.gitignore` names them.
plankton's material file (`plankton/objects/material.jsonl`) is append-only lines in no order and gets git's
union merge in `.kton/.gitattributes`, so two branches' publishes merge into main. `init` writes both files.
The git backend brings a repository made before up to date with its next commit (any write) and before `sync`
merges: it adds the lines either file lacks and takes a committed local-only file out of the index, in that
commit, keeping the file in the working tree, and says so once (`Revision.Notes`, on stderr). A git federation
source's checkout is the cache's own: after every move of it, and wherever a store there has no `.seq`, the
kernel's writing open numbers its stores, so a reader following it from a cursor (`ask feed`, the listener,
§12.7) keeps every position handed out. A store without `.seq` elsewhere (this repository's own registry in a fresh
clone) is
read numbered in the order of its files, with its files' stat as the numbering's epoch: a change to its files
reads it again from the start.

> **Checked by:** `TestRegistryFiles_TheGlobsMatchTheStoresFiles`, `TestInitScaffold_WritesTheRegistrysGitFiles`,
> `TestRegistryFiles_AFreshRepositoryNeverCommitsTheLocalFiles`,
> `TestRegistryFiles_AnExistingRepositoryIsBroughtUpToDateWithItsNextWrite`,
> `TestRegistryFiles_SyncBringsAnOlderRepositoryUpToDateFirst`, `TestKeepRegistryMergeable_CommitsTheChangeAlone`,
> `TestRegistryFiles_TwoBranchesPublishesMergeCleanly`, `TestRegistryFiles_TheFeedReadsAStoreWithoutItsNumbering`,
> `TestListen_PullsGitSourcesOnItsOwn`, `TestGit_ASourceWithoutItsNumberingIsNumberedInTheCache`.

What the store holds of a path is a Go API, `Cockpit.Status(paths)` (`cockpit.StatusOf` over a loaded
configuration): per repo-relative path, in the order asked, `untracked`, `durable` or `changed`, as the backend's
Inspector says it (ADR-011 section 2a). It MUST go through the backend and never ask git itself; a backend
without an Inspector (local mode) MUST be refused with `status.unsupported`, never answered in another
backend's way, and a path outside the repository with `argument`. `doctor` reads it through this API. It reads
no registry, so a federation source that cannot be read (§9.8) does not touch it.

> **Checked by:** `TestStatus_PerPathAndRefusedWithoutAnInspector`.

Which branch a repository writes on is the backend's to say, through the optional port `backend.BranchNamer`
(`CurrentBranch`, ADR-031 item 4), asked on every write that takes the branch rule (§8.5) and never cached. The
git backend MUST answer `repo.branch` when the configuration names it, else the branch checked out, an unborn
one included, and MUST answer an error on a detached HEAD. `local` and improve have no branches and no such
port; the rule there is refused as `scope.nobranch`.

> **Checked by:** `TestCurrentBranch_TheWrittenBranchElseTheCheckedOutOne`, `TestDefaultScope_ALocalRepositoryHasNoBranch`.

**The records push** ([ADR-034](../docs/decisions/adr-034-plankton-goes-to-main.md)). With `persist.records`
(`{"branch": "main"}`, the branch default `main`), every record a branch checkout persists also goes to the
plankton branch of the bound remote; nothing is merged. Absent, nothing goes anywhere else. It is the module
`mainline` (`cockpit/mainlinemod`, linked by `cockpit/defaults`, never imported by the core), run after the
branch's own persist of every write that holds a registry (publish, say, a batch, a seal, a module's write) and
by `cockpit sync`. It MUST take the plankton branch's head and its `.kton/plankton` without checking that branch
out, add this checkout's records the head lacks through the plankton kernel's union (`Registry.Add`,
`CarryMaterial`), never by copying files; the union and the blob copy are the core's (`cockpit.CopyRecords`,
`cockpit.CopyRecordBlobs`), and the module opens no kernel store itself; commit onto that head with only `.kton/plankton` and the blobs below
changed, and push without force. A push refused because the branch moved MUST be redone on the new head, a
bounded number of times. A record whose twin is on the plankton branch with another payload stays there as it
is (the first there wins) and does not count as lacking; the same payload signed again reaches it with every
signature. A store's numbering, `peers.json`, lock and temporary files MUST NOT be written into that branch.
The blobs a record names whose bytes exist only as blobs (it carries no locator: an index query run, a
reproduction), and the lists and view its `manifest.json` pins, go in the same commit under `.kton/blobs/`; no other
hash inside a blob is followed (a result naming a work file's hash does not carry that file), and a blob whose bytes
are not what its name says is never sent and is named; nekton, kept notes,
`say`'s blobs and work files stay on the checkout's branch. An installed package's records go like any other;
its folder and seal stay. On the plankton branch itself nothing more is pushed or reported: its own persist is its
records push; with `persist.commit: false` nothing goes either. With `persist.share: false` only records whose locators' commits some branch of the remote already holds go
(ADR-029's gate); the rest wait for `push.commit`.

A write MUST NOT fail because of the records push: the record is signed, stored and committed on its branch.
Where the plankton branch still lacks records afterwards (the remote cannot be reached, it refused the push, it
kept moving, or records wait for their commits) the answer carries `pending` `{code: records.pending, reason}`
with git's answer, as `store.busy` does; `persisted` and `shared` keep speaking of the branch. Nothing is kept
about what was sent: what the plankton branch lacks is computed afresh each time, and the next write or `sync`
sends it. `doctor` says how many records the plankton branch lacks and why. The git work is the optional port
`backend.RefWriter` (`Base`, `Write`, `Unshared`); `local` and improve have none, and `persist.records` there
MUST be refused `records.unsupported` before anything is written; in a binary without the module,
`module.absent`. Readers are unchanged: a branch reads its own records from its own store and others' through a
source naming the plankton branch (§9.8).

> **Checked by:** `TestMainline_EveryRecordAWriteMakesGoesToTheMainBranch`, `TestMainline_OffUntilConfigured`,
> `TestMainline_OnThePlanktonBranchItselfTheOwnPushIsTheRecordsPush`, `TestMainline_OnThePlanktonBranchWithShareOffNothingMoreIsSaid`,
> `TestMainline_WithCommitsOffNothingGoes`, `TestMainline_TheConfiguredBranchIsThePlanktonBranch`,
> `TestMainline_AMovedBranchIsWrittenAgainOnItsNewHead`, `TestMainline_ConcurrentWritersAllReachMain`,
> `TestMainline_ADifferingTwinLeavesMainsRecordAndACoSignatureIsKept`,
> `TestMainline_WithShareOffARecordWaitsForItsCommitsToBeShared`, `TestMainline_TheBlobsOfABlobOnlyRecordGoWithIt`,
> `TestMainline_AResultNamingAWorkFilesHashDoesNotCarryItToMain`, `TestCopyRecordBlobs_ABlobWhoseBytesAreNotItsNameIsNotCopied`,
> `TestMainline_ImportsNoKernelStorePackage`,
> `TestMainline_AnInstalledPackagesFotonGoesItsNektonStays`, `TestMainline_OfflineLeavesRecordsPendingAndSyncSendsThem`,
> `TestMainline_DoctorSaysWhatMainLacks`, `TestMainline_AStoresLocalFilesNeverTravel`,
> `TestMainline_LocalModeRefusesRecordsUnsupported`, `TestMainline_TheBranchMustBeABranchName`,
> `TestRecordHooks_WhereTheConfigurationAsksForAMissingModuleIsModuleAbsent`,
> `TestRefWriter_WritesOntoAnotherBranchWithoutCheckingItOut`, `TestRefWriter_AMovedBranchIsRefusedMovedAndNeverForced`,
> `TestRefWriter_UnsharedIsWhatNoBranchOfTheRemoteHolds`, `TestRefWriter_OnlyGitHasIt`.

### 12.2 Publishing the graph

A repository MAY commit its aggregate for a viewer to read. The files MUST be regenerated and
committed **in the same commit as the record that caused them**; an aggregate published a commit
later means every reader is one record behind with no way to tell.

The key ring MUST be built from the configured trust tiers, not from whatever public keys are in the
registry. A viewer re-verifying against a wider ring than §9.1 uses would display as trusted exactly
what a query excludes.

> **Checked by:** `TestUnion_PublishedAlongsideTheRecordThatCausedIt`, `TestShow_TheRingIsTheConfiguredTrustTiers`,
> `TestShow_KeysAreFiledUnderTheKeyidASignatureCarries`, `examples/08-union-and-show`.

### 12.3 Reading records

A cockpit MUST obtain records through the substrate and MUST NOT parse the registry's files. The
registry's layout is the substrate's, and a consumer that assumes one shape loses records silently
rather than failing (kton §11).

A viewer MAY ask for a portion instead of the whole union (`cockpit show`, `/data/select`): the
pedigree of a content hash N hops up, what was built on one N hops down, a scope's seed and chain,
or records by id. A foton comes with the claims about it. The selection is read through the index
(§12.4) over the union of sources (§9.8), and a page that was cut MUST say so with a cursor for the
next; the same request MUST return the same page while the registries are unchanged.

A selection decides only what is shown, and MAY come from an index nobody signed. Every selected
record MUST therefore carry its signed envelope, and the answer MUST carry the ring of §12.2, so the
viewer verifies each record as it verifies a union; a selection can show less, never pass a record
that does not verify.

> **Checked by:** `TestShow_ASelectionIsThePortionAskedForWithEnvelopesAndACursor`,
> `TestShow_ASelectedScopeIsItsSeedAndChain`.

A caller that works with a record's files (a recorder checking a step out, `run new --from`) reads them
through the Go API:

- `Cockpit.Foton(id)` is one foton: its id, command, environment, the key of the trust tiers that verified
  it, every file with its record path, role (`in`, `out`), hash and locators (the record's own, then those a
  key of the trust tiers signed beside it, kton-locator/v1, a relative one as the `file:` URL it names under the
  root of each store the statement was read in, §5.2), and the corpus the publish named
  (`PublishRequest.Corpus`), read from the manifest it recorded as an input and only from bytes that hash to
  the record. An id the union does not hold is `foton.unknown`.
- `Foton`, `FetchFoton` and `FetchFotons` read the union as `ask` does (§9.8): a federation source that cannot be read MUST NOT
  fail them. A foton found in this repository's own registry or a source that was read is answered, and the answer MUST
  name
  each source not read in `unreadSources`, the same field and shape as `ask`'s (`[{name, code:
  "source.unreadable", reason}]`, absent when every source was read). A foton found in none of what was read is
  `foton.unknown`, and with a source unread its reason MUST name each such source, one `source <name> can't be
  read: <why>` line each: the foton may be in one, so "not there" is told apart from "maybe there". Every other
  refusal keeps its code, and names the unread sources the same way. `run new --from` reads its record past such a
  source too and prints the same lines on stderr.
- `cockpit.FetchVerified(hash, locators)` gives the bytes of the first locator whose bytes hash to the record;
  a locator that fails or yields other bytes is passed over, and when none is left it MUST refuse with
  `fetch.unverified`. A `file:` locator is read only when it names a regular file (checked before it is opened,
  so a FIFO cannot block the fetch), a symbolic link followed; a relative one no root resolved is passed over,
  saying so. `run new --from` fetches each input with it, and the run.sh it writes for a record that is not a
  run folder MUST make the parent folders of the record's outputs before the command runs, so an output in a
  folder none of its inputs are in is written; a record whose input or output path leaves the run folder is
  refused before anything is written.
- A record no key of the trust tiers verified is read by `Foton` (its `signerKeyId` empty, `signers` the
  keyids its signatures declare, `source` the federation source it came from), but `FetchFoton` MUST refuse it
  before anything is fetched or written, with `trust.untrusted`, naming who signed it, the source, and the
  command that trusts it (`cockpit trust add <tier> <source>`): nothing is trusted silently.
- A read MUST NOT create a registry: this repository's own registry, when it is not there yet (a clone that never stored
  a
  record; git keeps no empty folder) reads as empty, so `Foton`, a refused `FetchFoton` and `ask`
  leave the checkout as they found it: an untrusted check-out writes nothing. Only a write makes it.
- `Cockpit.FetchFoton` fetches a foton's files (optionally only some roles or record paths) with it and writes
  each at its record path, in the checkout (under a repo-relative base) or under a directory. It MUST be all
  or nothing: a file no locator yields (`fetch.unverified`, naming the file), a target publish never touches
  or one reached through a symbolic link (`path.denied`), and a different file already at a target
  (`fetch.exists`) refuse the call before anything is written. A different existing file MUST NOT be
  replaced unless the caller names its path in `Replace`; a file that already holds the recorded bytes is left
  as it is. A record's paths are whatever its signer wrote, so a path that leaves the directory, one inside
  `.git/` or `.kton/` (anything publish never touches), and one under a symbolic link MUST be refused, as MUST a
  target that is not a regular file. Each file is fetched, checked and written to a temporary file beside its
  target one at a time, so one file's bytes are held at once; all are renamed into place only when every file
  is checked, and a refusal removes the temporary files, leaving every target as it was. It
  persists nothing: that is the caller's (`Persist`, §12.1). There is no content store of published outputs
  to try besides the locators: publish keeps none, so an output's bytes are its commit-pinned locators.
- `Cockpit.FetchFotons` fetches the files of several fotons in one act (a check-out of several steps): per
  foton the files `FetchFoton` takes (roles, record paths, `Replace`), and one `Dir` or `Base` for all. It MUST
  read every foton and refuse an untrusted one (`trust.untrusted`), and make every refusal `FetchFoton` makes
  before fetching, for every foton, before anything is fetched. A path two fotons name with different bytes
  MUST be refused as `fetch.clash`, naming the path and both fotons: which step's bytes go there is the caller's
  choice, made by leaving the path out of the other's record paths; one they name with the same bytes is
  fetched once and listed under each, with that foton's own role. Every file is checked against its record's
  hash by the kernel's hash of the bytes fetched; one no locator yields with them (tampered or missing)
  MUST refuse the whole act with `fetch.unverified`, naming the file and its foton, and nothing of any foton
  is placed. No foton, the same foton twice, or a foton's own `Dir` or `Base` is `argument`. The answer is per
  foton, in the request's order. It persists nothing: one commit per step or one for all is the caller's.
  The bytes come from the locators by the backend that made them (`backend.FetcherFor`, a `Fetcher` per
  backend mode), so a backend whose records carry locators its `Fetcher` handles needs nothing more.

These are Go only: they are what a program that embeds the cockpit composes, and the command line already
reaches them through `run new --from` and `doctor`; `ask record` stays the record query of the command line
and MCP (`PRINCIPLES.md`, principle 3: Go first, and no logic only in a transport).

> **Checked by:** `TestFoton_FilesRolesLocatorsCommandAndCorpus`,
> `TestFetchFoton_IntoADirAndAtItsPathsTheBytesAreTheRecords`, `TestFetchFoton_ADifferentFileIsReplacedOnlyWhenNamed`,
> `TestFetchFoton_RolesAndPathsChooseTheFiles`, `TestFetchFoton_WrongBytesFallToTheNextLocatorAndNoneLeftWritesNothing`,
> `TestFetchFoton_ARecordPathThatLeavesTheDirIsRefused`, `TestFetchFoton_GitAndKtonPathsAreRefusedInTheCheckout`,
> `TestFetchFoton_NothingIsWrittenThroughALinkedFolder`, `TestFetchFoton_ADirectoryWhereAFileGoesIsRefused`,
> `TestFetchFoton_AnUntrustedRecordIsRefusedWithWhoSignedItAndTheTrustCommand`,
> `TestFetchFoton_ARefusedReadLeavesACheckoutWithoutRegistriesAsItWas`, `TestReads_AnAbsentOwnRegistryIsNotCreated`,
> `TestFetchFotons_SeveralStepsInOneActAtTheirPathsTheBytesAreTheRecords`, `TestFetchFotons_ATamperedOrMissingBlobRefusesTheWholeAct`,
> `TestFetchFotons_AClashBetweenStepsIsRefusedAndPathsChoose`, `TestFetchFotons_RefusesWhatIsNotOneAct`,
> `TestFetchFotons_AnUntrustedStepRefusesTheWholeActFirst`,
> `TestReads_AnOwnRegistryNotThereIsEmptyAndNotMade`,
> `TestFetch_GitAtThePinnedCommitAndOnlyTheRecordedBytes`, `TestRunNewFrom_ARecordsInputsAreFetchedAndChecked`,
> `TestFoton_ReadsPastASourceItCannotReadAndNamesIt`, `TestFoton_NotFoundPastAnUnreadSourceNamesIt`,
> `TestRunNewFrom_ReadsPastASourceItCannotReadAndSaysIt`, `TestRunNewFrom_AnOutputInAFolderNoInputIsInReproduces`,
> `TestRunNewFrom_APathOutsideTheRunFolderIsRefused`, `TestRunNewFrom_TheCommandRefusesAClimbingPathAndWritesNothing`.

`cockpit show` MUST mark everything it serves, the data and the viewer's files, for revalidation
(`Cache-Control: no-cache`). The data changes with every record and the viewer with its checkout; a
browser that reused its cached modules would show an old viewer over new data, and a forced reload
does not reliably refetch ES modules or wasm.

> **Checked by:** `TestShow_TheBrowserRevalidatesWhatItCached`.

`show --json` prints the same snapshot a viewer fetches, `{union, keys, names}`, as one JSON document on
stdout, so a frontend that reads everything through the command line need not start a server.

An admitted package's build key (its seal's signer) is labelled in `packages`, keyid to the key itself
and every admitted package it signed (`{key, packages: [{package, id, dir}]}`), so a viewer can
re-check what it signed (`/data/packages.json`, and in `show --json`).
The label MUST be a key the package's seal verifies under, among the public keys in its `keys/`,
never the keyid an envelope declares. A package that fails its check MUST NOT be labelled, and a key
of the trusted ring MUST NOT be labelled as a package's: the ring wins, and `doctor` names the
collision. The build key MUST NOT be in `keys`, the ring of the configured
tiers: admitting a package admits its words, not its key, so a record it signed is shown as an admitted
package's, never as trusted.

> **Checked by:** `TestShowJSON_PrintsTheSnapshotAViewerFetches`, `TestShowJSON_LabelsAnAdmittedPackagesKeyOutsideTheRing`,
> `TestShowJSON_LabelsOnlyTheVerifyingKeyAndNeverARingKey`, `TestShowJSON_LabelsEveryPackageOfAKeyAndNothingUnverified`.

### 12.4 A derived index *(optional)*

The index, `ask`'s `sparql` (§9.9), `cockpit load` (§12.6), `cockpit reproduce`, `workflow list`, the index
events and `cockpit index …` come from the index module (`cockpit/indexmod`, linked by `cockpit/defaults`;
`PRINCIPLES.md`, principles 1 and 6). A binary that does not link it MUST refuse each of them as
`module.absent` (`clause` `ADR-012`), naming the module and how a binary gets it, and MUST still answer every
other `ask`, `say` and `publish` by reading and writing the registries.

> **Checked by:** `TestIndexAbsent_WhatNeedsTheIndexRefusesModuleAbsent`,
> `TestIndexAbsent_RecordsAreStillReadAndWritten`, `TestTheCoreGainsNoOptionalModule`.

A cockpit MAY keep what it read between calls (`index.kind`, ADR-012). Such an index is derived: it
MUST answer exactly as reading the registries would, it MUST be rebuildable from them alone, and it
MUST NOT hold a trust tier as a fact about a record, nor decide by one. Tiers come from the calling repository's
configuration at answer time: `oxigraph` writes the names and tiers that configuration gives the signers into a
reader graph of the view the query reads (below, ADR-025 D1), which no other configuration's answer reads.
It MUST NOT answer from what it holds after a registry it was built from changed. An answer read
through it MUST say so (`ask`'s `index`: the kind, whether the registries were the ones it held, and
since when).

`memory` holds the opened registries for as long as the process runs. Before each answer it compares
the path, size and modification time of every file under those registries (with `stat`, without
reading them, following symbolic links), leaving out only the store's bookkeeping, which opening rewrites
(`.seq`, `.format`, `*.lock`, `.tmp-*`), and reads them again on any difference. When only the nekton
registries differ and the same ones exist, it MAY bring what it holds up to date with the kernel's
`Registry.Refresh`, which reads what was appended; a store the kernel refuses to refresh (rewritten before
the point it was read to), a plankton registry that differs, or a nekton registry that appeared or went away
MUST be opened again. An answer MUST NOT read what it holds while it is refreshed. A refreshed union is not
`kept`.

> **Checked by:** `TestStamp_MovesWithWhatTheStoreReadsNotWithItsBookkeeping`, `TestStamp_ALinkLoopEnds`,
> `TestMemory_KeepsTheUnionAcrossCallsWhileNothingChanged`,
> `TestMemory_AnswersAsNoneAfterAnyChange`, `TestMemory_AnUnknownKindIsRefusedAtLoad`,
> `TestMemory_AnAppendIsReadByRefreshNotByAnOpen`, `TestMemory_ARewrittenSourceIsOpenedAgain`,
> `TestMemory_ConcurrentAnswersDuringRefreshes`, `TestMemory_ASourcesFirstClaimIsAnswered`,
> `TestMemory_ARefreshedUnionIsRefusedAsAnOpenedOne`,
> `TestIndex_AnAnswerSaysItCameFromTheMemoryIndex`.

A start of the daemon on a store whose write-ahead log exceeds 256 MiB first flushes it with the image's `optimize` (the daemon is stopped without a flush, and replaying the log delays the next start by a minute or more); if that fails the daemon starts on the store as it is (`TestOxigraph_AStartFlushesALargeWriteAheadLog`, `-tags docker`).
The `optimize` runs in the daemon's memory limit unless the log needs more to replay (about its own size, and
somewhat more): its limit is then twice the log plus 256 MiB, for that one flush, and
the daemon then starts in its own limit on a store with nothing to replay. Otherwise a daemon killed for its memory
left a log its own limit cannot replay, and every start after was killed the same way.

> **Checked by:** `TestOptimizeMemory_ALogTheDaemonCannotReplayGetsMore`,
> `TestOxigraph_AStartFlushesALogLargerThanTheDaemonsMemory` (`-tags docker`).

A daemon that does not answer a query's first ping (2 s) is not taken for dead while its container runs on the
store: it is busy (one long query is enough) or still replaying its write-ahead log, and the query waits for it, up
to the start's wait (3 minutes), with pings of up to 30 s, and then uses it. Past that wait it is waited for on
while its container works (the engine's `stats` gives it more than 5 % CPU: a replay of a large log, or a heavy
query), up to 15 minutes in all. Only a daemon whose container does not run is replaced at once; one that runs but
has not answered within the start's wait and does not work, or has not answered by the 15 minutes, is stopped with
the engine's `stop` and a grace of 10 s (the pinned image ignores SIGTERM, so the grace flushes nothing; the start after it flushes a
large log, above) and then replaced. Replacing a busy daemon killed it unflushed, and the next one replayed the same
log, which grew each round, while every ask timed out (seen in use: a 1.48 GB log, one extension host's
four startup asks, asks hanging 135–147 s). The wait is made under the daemon lock, so every other query waits for it
instead of deciding for itself, and queries that come at once start at most one daemon. A query waits for the
daemon lock only while its own context lasts: one whose context ends while another holds the lock (waiting for a
busy daemon, minutes perhaps) returns then. A query whose context ends while it waits for the daemon itself returns
its error and leaves the daemon as it is: no stop, no removal, no start. A daemon the engine restarted on another
port is found where the engine publishes it, used, and recorded there in `daemon.json`.

> **Checked by:** `TestEnsure_ARunningButBusyDaemonIsWaitedForNotReplaced`,
> `TestEnsure_ADaemonHeldByOneLongQueryIsNotReplacedByTheNextAsk`, `TestEnsure_AStoppedDaemonIsReplacedAtOnce`,
> `TestEnsure_ARunningDaemonThatNeverAnswersIsStoppedGracefullyThenReplaced`,
> `TestEnsure_ConcurrentCallersWaitTogetherAndStartAtMostOne`, `TestEnsure_ADaemonStillWorkingPastStartWaitIsWaitedForUpToTheCap`,
> `TestReview681_AQueuedCallerReturnsWhenItsContextEnds`, `TestReview681_ACallerThatGivesUpLeavesTheBusyDaemonAlone`,
> `TestReview681_ADaemonOnANewPortIsFoundNotReplaced`.

The daemon runs with the engine's restart policy `no`: one that dies (killed for its memory, or by a reboot) stays
down, and the next query that needs it starts it through the start above, which flushes a large log first. The
engine MUST NOT start it again by itself: started by the engine, it replays its whole log inside the same limit
and is killed again, in a loop no cockpit sees (seen with a 1g window's index: `die 137` and
`start`, over and over). A daemon an older cockpit started with `unless-stopped` (its `daemon.json` has no
`restart`) is changed to `no` in place by the next query, with the engine's `update --restart no`, once; where the
engine cannot, `daemon.json` says `"restart": "unchanged"` and `cockpit index stop` once gives a daemon started anew.
A `daemon.json` that names another policy than `no` is changed the same way, and so is a daemon a flush finds running.
Every container the cockpit creates for an index (the daemon, and the one-off `optimize`) is created with
`--restart no` and the label `kton.index.store` naming the store's id: a random id the index directory keeps in
`store.id`, written the first time a container is named or created for it, with the canonical path it was
written at. A copy of the directory (its `store.id` copied along) whose original is still there with that id gets
an id of its own, so clearing the copy never removes the original's daemon; a directory that moved keeps its id.

A store has one daemon. Its containers' names are of the store's id, not of a path: one directory under two
spellings names one container, and one path that is two stores (two windows that each see their own directory
there) names two. Which container to stop is never a name alone: a start, a flush's restart and `cockpit index
stop` remove every container on the store, which is every container of the cockpit's (`kton-cockpit-index-…`)
that carries the store's id, or, carrying no store label (an older cockpit's), mounts the store at `/data`,
whatever spelling of the directory started it. A container that carries another store's id is never removed,
changed (`update`) or used (its port), whatever name `daemon.json` records or this cockpit computes; a start whose
`run` is refused because the name is taken leaves the container that has it. Only then is the store optimized or a daemon started on it; when one of them cannot be
removed, nothing is (the daemon goes on serving, unflushed, and `flush.log` says the flush was refused). A start
whose daemon does not come up (it fails, does not answer within its wait, or its store cannot be marked) removes
the container it created, and `daemon.json` is written only for a daemon that answers. The first time a cockpit
finds a running daemon an older cockpit started (its `daemon.json` does not say `"restart": "no"`), the other
containers on its store go: while that daemon holds the store's lock none of them can serve (seen in use: a
v0.5.24 daemon named after one spelling of the directory kept serving while a flush under another spelling,
which removed only the name it computed, failed on `/data/LOCK` and left a second container, `unless-stopped`,
in a restart loop beside it; and the same build, in another window whose spelling of its own directory was
the same, removed that container and started one of that name on its own store). Containers on another store are
never touched.

> **Checked by:** `TestOxigraph_ADaemonIsNotRestartedByTheEngineAndAnOldOneIsChanged`,
> `TestOxigraph_ATestDaemonIsLabelledAndNotRestarted`,
> `TestOxigraph_ADaemonKilledInAReadIsStartedAgainAndTheReadResumes`,
> `TestOxigraph_AFlushStopsTheDaemonAnOlderCockpitStartedUnderAnotherSpelling`,
> `TestOxigraph_EnsureChangesAnOldDaemonAndRemovesTheContainerLoopingBesideIt`,
> `TestOxigraph_AFlushThatFailsLeavesNoContainer`, `TestOxigraph_AFlushOfOneStoreLeavesAnotherStoresDaemon` (`-tags docker`),
> `TestClearStore_NeverTouchesAnotherStoresContainerOfTheSameName`, `TestRun_EveryContainerItCreatesIsNamedAndLabelledForItsStore`,
> `TestClearStore_RemovesTheDaemonOfAnotherSpellingAndNoOtherStoresContainer`,
> `TestRun_RefusesWhenADaemonOnTheStoreCannotBeRemoved`, `TestMigrateRestart_RemovesTheLeftoversOfAnOldDaemonOnce`,
> `TestContainerArgs_EveryContainerRunsWithRestartNo`, `TestContainerName_IsOneStoresOwn`,
> `TestStoreID_ACopyBesideItsOriginalGetsItsOwnAndAMovedOneKeepsIts`, `TestStoreID_ACopyOfADirectoryWhosePathHasASpaceGetsItsOwn`.

Nothing stops a daemon nobody uses: a scratch index directory (`COCKPIT_INDEX_DIR`), a deleted home or a killed test
keeps its container (seen in use: 26 containers on one host, at least three whose directories were gone). `cockpit index
ls [--json]` lists every container of the cockpit's on the engine's host, by the whole name prefix
`kton-cockpit-index-` (the engine's name filter matches anywhere in a name; a name that only contains the prefix is
not listed): its name, state, when it was started, its store label, whether it is a test's (`kton.test`), its index
directory (its `/data` mount's source less `/store`), whether that directory is there, whether its `store.id` names
the label's store, whether its `daemon.json` names this container, its last use (the later of `busy.lock`'s time, which
every request touches when it ends, and its start), whether the directory is this cockpit's own, and a verdict:
`leftover: dir gone` (the directory is not there, or it mounts no store), `leftover: store.id differs`, `leftover:
daemon.json names another` (or none, unless it is the container a start names for its store and was started within the
start's wait: `starting`), `optimize` (a start's one-off flush of the stopped store, running), `stopped` (the
container `daemon.json` names, not running), `idle <N>h` (running, unused for an hour or more) or `current`. A
directory that cannot be read gives `unknown`, never a leftover. `ls` MUST only read: it asks the engine `ps` and
`inspect` and nothing else, and writes nothing. `--json` gives the same as data. The containers are read from
the engine `execution.engine` names (the default without a configuration), and the directories on this machine: an
engine whose containers mount another machine's paths makes every directory look gone, and is not one to prune from.

`cockpit index prune [--idle <duration>] [--dry-run]` MUST remove only the containers `ls` calls leftovers and, with
`--idle`, the running daemons (`daemon.json` names them) unused for at least that long, and never an idle one whose
index directory is this cockpit's own (a leftover there goes like any other). Each is printed before it is acted on.
It removes them with the engine's `rm -f` by their full name, never with the engine's `prune`; it MUST NOT remove an
index directory or anything in it, except the `daemon.json` of an idle daemon it removed, as `cockpit index stop`
does. A container whose directory is there is removed only while that directory's daemon lock is free (no start or
flush on it), after its verdict is read again under the lock, and an idle one only while no request to it is in
flight (`busy.lock`); one left is said so with why. `--dry-run` MUST act on nothing: it lists what would go.

> **Checked by:** `TestIndexLs_TheVerdictOfEachContainer`, `TestIndexPrune_RemovesOnlyTheLeftovers`,
> `TestIndexPrune_IdleRemovesUnusedDaemonsButNeverTheOwn`, `TestIndexPrune_ADryRunActsOnNothing`,
> `TestIndexPrune_LeavesAContainerWhoseDaemonLockIsHeld`, `TestIndexLs_TheTable`, `TestIndexPrune_RefusesWrongArguments`.

A registry is written into the store in bounded steps: at most 2000 records (a record with its attribution, or the
attribution a newly trusted key adds to a record held already) or 8 MiB of their quads per step, a record larger
than that a step of its own. The store applies one load as one transaction it holds in memory until it commits; a
registry of 63,763 records written in one load took a 4g daemon past its limit, and since nothing said how far the
read had come, each start read it from the first record again. Each step
writes what the registry holds of the step's records (the holds, layers and arrival numbers), then their quads
together with a marker `<urn:kton:reg:<id>> urn:kton:applied "<read> <n>"` in `urn:kton:index`, in one load, so
the marker never says more than the store holds. `<read>` names everything that decides what the read writes
and in what order (the registry's position, the cursor read from, the counter, Held, keys and epoch the index holds,
and the records). A read whose name has a marker starts after the highest one, and numbers the steps before it
again without writing them; a kill between a step's two loads writes that step again, the same holds with the same
numbers. A graph the registry lists with an arrival number past the counter the index holds was listed by a read
that died before its mark, and counts as new to the registry (numbered, and folded into its attestation digests
and its expected Held) until a read writes the mark. The registry stays stale until its mark, which removes its
markers: a query in between reads a superset of what the registry held before, as during any read. A read
resumed after any step holds, once done, what one uninterrupted read writes.

> **Checked by:** `TestOxigraph_AReadStoppedAfterAStepResumesThere`, `TestOxigraph_AStepIsBoundedByBytesToo`,
> `TestOxigraph_ADaemonKilledInAReadIsStartedAgainAndTheReadResumes` (`-tags docker`).

A read writes only what the registry does not list yet: a record's quads, its holds and its chain links where the
registry does not list the record's graph, its attribution to a key where it does not list that attribution graph
(a graph a read that died listed counts as not listed, above). A record's quads and its attribution to a key are
functions of the record and the key, and a graph a registry lists stays in the store while it lists it, so what
it lists is there already. A read from 0 is what every pull of a federation source through git gets (git brings
objects, never their numbering, so the source's position moves with its numbering unchanged); it used to write
the whole registry again, ~22 KB of write-ahead log per claim the source held, a quarter of a gigabyte per pull
of a source of 11,000 claims (seen with v0.5.28: the log refilled to 0.5 GB within minutes of a few
posts and pulls, and every query after waited for the flush). It still reads the whole registry, and still
removes what the registry no longer lists; what its kernel says of the claims (resolved, waiting) is written
where it changed. The store and the view a refresh leaves answer as a full build of the same registries in an
empty store.

> **Checked by:** `TestOxigraph_AnIncrementalRefreshAnswersAsAFullRebuild` (`-tags docker`).

Such a read projects only the lines the index has not taken in. The index keeps, per nekton registry, the kernel's
key of every line its reads took in (`core.EnvelopeKey`, a hash of the whole envelope, its signatures included), as
`<urn:kton:lines:<id>> urn:kton:line "<key>"` in `urn:kton:index`, and `<urn:kton:reg:<id>> urn:kton:lined "1"`
while that list is every line the registry's last read took in; both are written with the read's mark and leave with
the registry when it is evicted (below). A read from 0 of a lined registry whose list it still finds whole projects only the
lines the list lacks (a new claim, or a co-signature, which is a line of its own), and, for a key trusted since,
only that key's attribution of the lines taken in. The kernel still opens and admits every claim (its own
verification), and is still asked what it says of each; what the cockpit no longer does is project every record
again, check every signature under every trusted key and parse every envelope for its chain, to keep the few
graphs it did not list (at 25,000 claims, a read of 42 s became one of 4.5 s on the same machine, nearly all of it
the kernel's open). A line the list has and the registry no longer returns (a reset checkout, a rewritten
file) makes the read project every line and remove what left, as before. A registry read before the list existed
is read in full once, which writes it. Either way the store and the view answer as a full build of the same
registries in an empty store.

> **Checked by:** `TestOxigraph_AMovedSourceProjectsOnlyItsNewLines`, `TestEvict_ARegistrysLineListLeavesWithIt`
> (`-tags docker`).

Bounding each transaction does not bound the daemon: its memory grows with the log written since it started (a
512m daemon held 0.97 GB, part of it swapped, after 0.78 GB of log written in loads of 4 MB). And a view was
put in place by one update that copied every record into the view's records graph and every scope graph into
the union of the claims, a transaction of several times the view's size; for a 63,769-record registry no 1g or
2g daemon held it, and since a build keeps nothing until its mark, every query after built the view from the
start and was killed at the same point, with the same 1.47 GB of log. So:

- A registry read, and the first build of a view, flush between their steps once the log is above the flush
  threshold of the daemon's memory (above), and above half its limit at most: the same restart, done where
  nothing of the read or build is in flight. A read or build that writes less never flushes.
- The first build of a view (its slot has no mark, so no query reads any graph of it) writes the records graph,
  each scope graph it projects (with its side graph) and the same quads into the union, and the chain graph in
  steps of at most 2000 record graphs or 8 MiB of quads, before the update that marks the view, which then holds
  only the reader graph, registrations, an adopted graph's addition to the union and the mark. The scope graphs
  are listed in a staging graph of the slot before any of them is written, so the sweep never collects one as
  unlisted, and that listing goes in the update that marks the view. A first build killed midway leaves the
  listing and partly written graphs; the next build of the slot drops its staging, and empties the records,
  union and chain graphs, in chunks, before it writes them again. Its view is the same, triple for triple, as one
  put in place in one update. Staging is dropped in chunks too.
- A build over a view that has a mark still puts it in place in one update, since a query may read the view
  meanwhile; it is not bounded yet.

> **Checked by:** `TestOxigraph_AFirstBuildWritesTheViewInBoundedSteps`,
> `TestOxigraph_AReadFlushesBetweenItsStepsOnceTheLogIsLarge`,
> `TestOxigraph_ADaemonKilledInAFirstBuildIsStartedAgainAndTheBuildCompletes` (`-tags docker`).

A running daemon never flushes its write-ahead log, and its memory grows with the log, not with what the store
holds (1.6–2.0 GB after a join of ~93 lanes, 0.1 GB after a restart). So the daemon the cockpit
started is restarted in two cases. A build (whole or patch) restarts it before it writes when the log was over the
threshold already as its ask opened the index (what the asks before it left), whether or not the sweep's eviction
is due or another build runs. `cockpit index sweep` restarts it when the log is over the threshold now. The
threshold is a write-ahead log of 512 MiB at a memory limit of 2 GB or less, and as much more as the limit is
larger (1 GiB at 4g: the daemon's memory grows to about twice its log, and the limit is what it has to stay
under). The end of a build restarts nothing: no ask waits for the flush of what it wrote itself (its build, or the
graphs a derived index
loads again; a flush takes about as long as the writing it flushes), and a query whose view is kept never waits for one. The restart: under the daemon lock that every start takes, the container goes, `optimize` flushes the log, and
the daemon starts again on the same store, port, image and memory limit. Nothing in the store changes, so no view,
mark or epoch moves. It is not done for `index.url`, for a daemon that does not answer, or while another cockpit
holds the daemon lock. A request the daemon drops meanwhile (the connection fails, not its own deadline) MUST wait
for the daemon lock and be sent once more, to where `daemon.json` says the daemon answers, when it cannot have
changed the store: it never reached the daemon (the connection was refused), or it is a query. An answer cut off while it is
read (the daemon killed between a query's first and last rows) is a dropped request too. A write dropped after it was sent
MUST NOT be sent again (it may have been applied, and a second `MOVE` or `DROP ALL` does something else): it fails
once the daemon lock is free, so the restart is done, and the build it was part of, which leaves no mark until it is whole, is done again from the start, as a build the
store was emptied under is. The build done again MUST take in what the dropped one had listed for a registry before
its write failed (what a registry holds and its arrival numbers are written before the records' quads) as new to that
registry, so long as the registry's arrival counter in the index is not past it: it numbers it again, the view is
patched with it, and the registry is not taken to have lost it. Otherwise the answer leaves out a record the
registries hold. One made under the daemon lock is not
sent again either. A restart that fails leaves the daemon down, as a crash would, and no container of it behind
(above); the next query starts it.
`index sweep` prints the flush, and its report carries it (`flushed`: the log flushed, in bytes, and the seconds the
daemon was away).

No restart of a daemon that answers (a flush before a build, between a build's steps or by `index sweep`, and a
raise of its memory) is made under a request in flight: every request to the daemon holds the index directory's
`busy.lock` shared while it is sent and read, and a restart takes it exclusively and holds it until the daemon answers
again, so a request made meanwhile waits rather than be dropped. While a request is in flight, or a build of another
process runs, a flush is put off (the idle flush, or a later build, does it; `flush.log` says `flush deferred`) as long
as the log is under 1.5 times its threshold: the daemon's memory grows to about twice the log, so it stays under the
limit there (4g: 1.5 GiB of log). Above, it waits for the requests in flight to end, up to 2 minutes, and then
flushes; one still in use then is put off. A configuration asking for more memory than the daemon runs with
restarts it only while it is unused; in use, the daemon is kept and used, stderr says once that the raise waits
(`cockpit index stop` makes it now). Asks for one view that come together build it once: a build takes the view's
build lock (waited for while the ask's context lasts), and an ask that waited finds the view kept and builds
nothing. A request waits for a restart that holds `busy.lock` only while its context lasts (a free query's timeout does not
count that wait, §9.9), and one the daemon
dropped waits for the daemon lock (the restart) out of flight, without `busy.lock`, so a restart waiting for the
requests in flight to end never waits for it. Restarting under the asks it served cut their answers off and dropped their writes, whose builds were done
again, and four asks at once each built the same view (seen in use: the log past 1 GB within
minutes, a restart with a 1–2 minute `optimize` in each round, 7 minutes per ask).

> **Checked by:** `TestEnsure_AMemoryRaiseNeverRestartsADaemonInUse`, `TestFlush_NeverRestartsUnderARequestInFlight`,
> `TestLockViewBuild_OneBuildOfAViewAtATime`, `TestBusy_ARequestWaitsForARestartOnlyWhileItsContextLasts`,
> `TestDo_ADroppedRequestWaitsForTheRestartOutOfFlight`, `TestFlock_TrySharedIsRefusedOnlyByAnExclusiveHolder`,
> `TestOxigraph_ConcurrentAsksBuildAViewOnceAndAWarmAskWritesNothing`, `TestOxigraph_QueriesDuringAFlushAreAnswered`,
> `TestOxigraph_LargeAnswersDuringAFlushAreAnswered` (`-tags docker`).

An index that builds and then sits idle MUST NOT keep that log until its next build. A build that leaves the log above
the threshold starts a waiter and is answered without waiting for it: the command line, for a command that ends after
its answer, starts `cockpit index flush` detached (a session of its own, none of the command's input or output, so a
caller that waits for the command to end does not wait for it); a process that stays (`mcp`, `serve`, `listen run`, a
Go program) waits in a goroutine. One waiter per index directory. It restarts the daemon flushed, as above, only when
the index is idle: no request to the daemon in flight (each holds `busy.lock` in the index directory shared while it
is sent and its answer read), none ended within a minute (the time of `busy.lock`), and no build running. It holds
`busy.lock` through the restart, so a request made meanwhile waits before it is sent and is not dropped; a request
made under the daemon lock does not take it, and the waiter only tries the daemon lock. It ends after the flush, when
the log is below the threshold, when the daemon or the index directory is gone, or after an hour (then the next build
flushes), and writes one line saying which to `flush.log` in the index directory. `cockpit index flush` is that
waiter; where `index.kind` is not `oxigraph`, or for `index.url`, it does nothing.

> **Checked by:** `TestOxigraph_ASweepFlushesALargeWriteAheadLog`, `TestProcessDaemon_AnIdleOneIsFlushedWithoutAnAsk`,
> `TestOxigraph_ABuildFlushesALargeWriteAheadLogBeforeItWrites`,
> `TestOxigraph_AnIdleIndexAboveTheThresholdIsFlushedWithoutAnAsk`, `TestOxigraph_AnIndexWithAQueryInFlightIsNotRestartedByTheIdlePath`,
> `TestOxigraph_ABuildRunningIsNotRestartedByTheIdlePath` (`-tags docker`), `TestIndexFlush_TheCommandAnAskLeavesIsDetached`,
> `TestIndexFlush_DoesNothingWithoutAnOxigraphIndex`,
> `TestOxigraph_ABuildDoesNotFlushWhatItsOwnAskLoadedBeforeIt`, `TestOxigraph_ABuildAt4gDoesNotFlushWhatItsOwnAskLoadedBeforeIt`,
> `TestFlushAbove_FollowsTheMemoryLimit`,
> `TestOxigraph_QueriesDuringAFlushAreAnswered` (`-tags docker`),
> `TestAfterRestart_ResendsADroppedRequestButNotOneUnderTheLock`, `TestAfterRestart_AWriteDroppedAfterSendingIsNotSentAgain`,
> `TestOxigraph_ABuildWhoseWriteWasDroppedIsDoneAgain`, `TestOxigraph_BuildsDuringAFlushAreAnswered`,
> `TestOxigraph_ARecordWhoseQuadsWereDroppedIsAnsweredWhenTheBuildIsDoneAgain` (`-tags docker`),
> `TestDo_AnAnswerCutOffIsSentAgain`, `TestDo_ADroppedWriteWaitsForTheRestart`,
> `TestOxigraph_LargeAnswersDuringAFlushAreAnswered` (`-tags docker`).

A daemon a v0.5.17 cockpit started (its `daemon.json` also has `token` and `guarded`, and store schema 2) is
refused for its schema, and its next start removes the index directory's `token` file
(`TestOxigraph_ADaemonFromV0517IsRefusedForItsSchema`;
`TestOxigraph_AStartRemovesTheTokenFileOfV0517`, `-tags docker`). A daemon that answers 401 or 403 to the
cockpit's check is not up, and is started again on its store (`TestOxigraph_ADaemonThatRefusesEveryRequestIsNotUp`).

`oxigraph` reads records as `memory` does and evaluates vocabulary queries on one Oxigraph per machine,
which the first such query starts, and the first query after it died starts again (restart policy `no`, above;
`cockpit index stop` removes it). One the engine restarted all the same (started before that policy, or by hand)
is used where it answers now, on its store, rather than another started
(`TestOxigraph_ADaemonTheEngineRestartedIsFoundAgain`, `-tags docker`). It stores every record once, as the kernel projects it apart from any
key (kton#232), with one attribution graph per key that verifies it; no trust tier is stored with a record (the names and tiers
a configuration gives the signers are in the view's reader graph, below). Before a query
it reads into the store what changed in each registry of the union, by the kernel's position (kton#233):
an equal position reads nothing, otherwise the records since its cursor, or all of them when the epoch
changed, when records arrived unnumbered, or when the kernel's `Held` digest of the record keys the registry holds differs from the
index's own (what it stored at the last read, plus the keys that read brought): a registry that lost a record
behind the kernel's back (a checkout or merge) is read again from 0, even when its numbering grew meanwhile
(`Held` detects loss, not a forger who cancels it; `TestOxigraph_ARecordRemovedWhileTheNumberingGrowsIsForgotten`, `-tags docker`); a read only adds until it is done, so a concurrent answer never lacks a record the registry
held. A query that trusts a key the registry was not yet attributed under reads from the cursor as for a move
and adds, of the records before it, only the attribution graphs of the keys added, for the records they signed;
the store then holds what a read from 0 under the same keys writes
(`TestKeyJoin_ANewKeyAttributesWhatItSignedWithoutARereadFromZero`, `-tags docker`). A registry is read under
its own lock, one cockpit at a time; a query MUST NOT wait for a registry another holds while others of its union
are free: it reads those first and comes back to the held one, which another cockpit has then usually made
current, and waits only when every registry it has left is held
(`TestConvoy_ABuildGoesOnPastAHeldRegistry`, `-tags docker`). Whether a registry moved is decided first by a stat of its files, which parses no record: its numbering
and the path, size, modification time and status-change time (ctime) of every object file, stored beside
the position when the index last found the registry current. A write to a file moves its ctime, which,
unlike the modification time, cannot be set back, so a line overwritten with bytes of the same length and
its modification time reset is still a move (#322,
`TestOxigraph_ALineOverwrittenWithItsSizeAndTimeKeptIsStillALoss`, `-tags docker`). A stat read while a
file's ctime is within 50 ms of it is read again once that has passed (a second write in the same ctime
tick would leave it equal; one still that recent is neither trusted nor stored), and where the platform gives no ctime the stat is the full position. A view
built under such a stat (one read that recently) is not kept under it; the next query takes that view as it stands,
without a
patch, only when every registry is current by its full position and none brought anything since the view was built,
so a write in that tick is read then, and so is one another reader brought into the store meanwhile
(`TestOxigraph_AViewBuiltUnderARacyStatIsKeptOnceTheStatSettles`,
`TestOxigraph_AWriteInTheTickOfARacyStatIsStillRead`, `TestOxigraph_ARecordAnotherReaderBroughtIsNotLostToARekey`, `-tags docker`). A registry whose
stat moved, or that has none stored, is read as above: its full position, `Held` through its kernel, and
only that position is stored as the position (`TestStat_MovesWithEveryChangeToTheRecords`,
`TestStat_ASameSizeSameTimeRewriteMovesIt`, `TestStat_ReadRightAfterAWriteIsRacy`). What the index holds of the registries is asked
in one request for all of them, and a query writes nothing for a registry that did not move
(`TestOxigraph_OneStateRequestForAllRegistriesAndNoWritesForTheUnmoved`,
`TestOxigraph_TheBatchedStateIsThePerRegistryState`, `-tags docker`). Attribution is kept per registry, as its own copy of a record carries it. A query's dataset is chosen
per query: the default graph holds every plankton record of the union and its attribution to the keys the
configuration trusts; the named graphs hold the claims such a
key signed, and that attribution. So what one configuration trusts never reaches another's answer, and the
rows are the rows a container started for that query alone would return, which reads the same dataset. The
dataset of the request is the only wall between repositories, so a query that calls an endpoint
(`SERVICE`, found as a SPARQL parser tokenizes the query) MUST be refused, on either path. `query.image`
MUST be pinned by digest; a running daemon from another image or store schema is not used, and a store
written under another schema is emptied first.

> **Checked by:** `TestOxigraph_RecordsAreStoredOnceAndTrustIsChosenPerQuery`,
> `TestOxigraph_AttributionIsTheRegistrysOwn`, `TestOxigraph_AReaderNeverSeesARegistryHalfRead`,
> `TestCheckQuery_RefusesServiceAndOnlyService`, `TestConfig_QueryImageIsPinnedByDigest`,
> `TestQuery_TheIndexAnswersAsAContainerForTheQueryDoes` (both `-tags docker`).

**The pinned Oxigraph binary** (MH 18.12.). The cockpit compiles in one list of pins: the Oxigraph version the
daemon runs (0.5.11) and, for each platform a cockpit is released for, upstream's asset name and its sha256 as
upstream's release lists it (`internal/index/oxibin`). `cockpit index install` places that platform's binary in the
machine's cache (`<user cache>/kton-cockpit/oxigraph/<version>/`). With `--from FILE` it takes the file; without,
it tries the asset `oxigraph-<version>-<os>-<arch>` of the running cockpit's own release (when the cockpit is a
release), then upstream's release. Every source MUST be checked against the same compiled-in sha256, and bytes that
differ MUST be refused and not placed, from whichever source; the next source is tried only for one that could not
be fetched. A platform with no pin MUST be refused, naming what to do instead (`index.url`, `query.image`). The pin
is for traceability, not a guard: it names which bytes run, however they arrived. Network access is the cockpit's
own (Go's HTTP client); a binary already there with the pinned bytes is kept.

> **Checked by:** `TestPins_EveryReleasedPlatformIsPinned`, `TestInstall_TheReleaseAssetFirst`,
> `TestInstall_FallsBackToUpstream`, `TestInstall_AMismatchIsRefused`, `TestInstall_FromAFile`,
> `TestInstalled_ChecksTheBytes`, `TestInstall_AnUnknownPlatformIsRefused`, `TestIndexInstall_AWrongFileIsRefused`.

**The daemon as a process** (MH 18.12.). Under `index.kind: "oxigraph"` with neither `index.url` nor `query.image`,
the daemon MUST be the installed pinned binary run as a process: `serve --location <store> --bind
127.0.0.1:<port> --timeout-s 120`, in a session of its own so it outlives the command that started it. It is the
same daemon as a container: one per machine, the same index directory, store, lock and schema, and the same life
cycle (started by the first query that needs it, `index stop` and `start`, a flush's restart on its store and port
with the binary's `optimize` first, `sweep`, `rebuild`). Its lock names the engine `process`, the process id and the
binary, and as its image the binary's id (`oxigraph-<version>@sha256:<pin>`): two configurations share the daemon
exactly when they run the same bytes, and one that names `query.image` meets it as a daemon from another image
(refused as above until `cockpit index stop`). The binary MUST be checked against its pin at each start; one that is
not installed, or is other bytes, MUST be refused naming `cockpit index install`, and nothing is downloaded at a
start. A process the lock names MUST be stopped only while it serves that store: its command line is `serve` with
`--location <store>`, or, where the platform cannot read a command line (Windows), the lock's daemon answers, so a
pid that is another process's after a reboot or reuse is left alone. The configuration is accepted on every machine, the binary or not (a cockpit without an index still
reads and writes, PRINCIPLES.md 6); `cockpit doctor` says where it is missing. What a process does not have: the
container's memory ceiling. `index.memory` is recorded and scales the flush thresholds, but nothing holds the
process to it, and a raised `index.memory` restarts nothing; the engine's `--timeout-s` still bounds each query. A
query run (`--reproducible`, ADR-020) still runs in a container from `query.image`.

> **Checked by:** `TestProcessDaemon_ServeArgsCarryTheQueryTimeout`, `TestProcessDaemon_TheBinaryIsTheDaemonsImage`,
> `TestProcessDaemon_AMissingBinaryIsRefusedNamingInstall`, `TestConfig_OxigraphNeedsNeitherImageNorURL`,
> `TestSparql_TheProcessDaemonWithoutItsBinaryNamesInstall`, `TestProcessDaemon_AReusedPidIsNotStopped`,
> `TestProcessDaemon_WhichPidServesTheStore`; with the binary (`-tags docker`, `KTON_TEST_OXIGRAPH` or
> an installed one; CI fetches it with `cmd/oxipins`), `TestProcessDaemon_StartsStopsAndStartsAgainOnItsStore`,
> `TestProcessDaemon_OneDaemonForTwoConfigurations`, `TestProcessDaemon_AFlushRestartsItOnItsStore`,
> `TestSparql_TheProcessDaemonAnswersAPackageQuery`, `TestProcessDaemon_AnotherPlatformsPinIsRefused`.

In `oxigraph`, the names and tiers a claims query reads (`rdfs:label` and `nk:tier` of a signer, §9.11) are written from
the calling configuration into the view's reader graph (`urn:kton:view:<slot>:labels`), listed as one more
default graph beside the records and the union of the claims, and only for the keys that sign a claim node of
the view; they are in no other graph of the view and not in what decides whether it is current (ADR-025 D1).
A renamed key file or a key moved to another tier MUST change the next answer and MUST NOT build or patch
the view: a new generation of the reader graph (`urn:kton:view:<slot>:labels:<gen>`, the mark names the current one
and the digest of the names and tiers it was written from) is written in one update. A query in a container (§9.9,
ADR-020) writes the same triples into its default graph, so both answer alike.

Two configurations can read one view with different names or tiers (two processes on one repository root, one with
an edited `cockpit.config.json` or a renamed key file). A generation MUST NOT be relabelled in place: a query reads
the generation its view named when it prepared, whose names and tiers are its own configuration's, whatever another
configuration writes meanwhile, so `$TIER`, `?byTier` and a signer's name in an answer are always the asking
configuration's. A generation a relabel replaced is let go as a build's (ADR-025 D2): emptied once no query of the
view is in flight, or by the sweep, which leaves one a query still reads.

> **Checked by:** `TestClaimView_NamesAndTiersAreNotInTheFingerprint`, `TestClaimView_LabelsOnlyForSignersOfAClaimNode`,
> `TestOxigraph_ARenamedKeyFileIsOneLabelUpdate`, `TestOxigraph_LabelsOnlyForSignersInTheView`,
> `TestShared_TwoConfigurationsOfOneViewReadTheirOwnNamesAndTiers`,
> `TestQuery_TheIndexAnswersAsAContainerForTheQueryDoes` (`-tags docker`).

A view's union of the claims (`urn:kton:view:<slot>:claims`, what a query over the claims reads) MUST hold
exactly what the scope graphs it lists and their side graphs hold (the chain and reader graphs are not in it), however
the view got there: assembled whole, or patched by what arrived (ADR-022), its scope graphs adopted, derived or kept
(ADR-025 D2). An incremental edit MUST equal a full build whether or not two graphs share a triple: what a graph gave
up, or what a graph the view no longer lists held, leaves the union only where no graph the view lists after the edit
still holds it, and what came is added after every deletion. Every query an allowed package brings MUST therefore
give the same rows, each as often, over the union, over the scope graphs and their side graphs as the default graph
in its place, and narrowed to every scope (§9.9; [ADR-018](../docs/decisions/adr-018-claims-in-a-graph-per-scope.md)). A
build or patch MUST then check its view before any query reads it, once per build and never on a
warm query: the claim nodes (`a nk:Claim`) of the union and of its claim graphs are counted, and a difference
(a node the union lost, a node in two graphs, a node in the union alone) unmarks the view, which is built
again whole; a view that still differs fails the query (`ErrPartialView`, naming both counts and
`cockpit index rebuild`) rather than answer partially. The same check MUST hold the view's records graph against
itself: a plankton record it attributes (`prov:wasAttributedTo`) without the record's own triples (its
`prov:Activity` node) is a record graph the view lost or never took beside its attribution, and is handled as a
difference in the counts; it is one query over the records graph's attribution, run with the counts
(#466). The check holds the union against the view's own graphs, and the records graph against itself,
only: it cannot see records the store lacks (a registry marked current without what it holds), since both
counts then come out short alike, nor a record whose attribution the view lacks too; only the epoch below closes that.

> **Checked by:** `TestOxigraph_AnIncrementalUnionIsTheUnionOfItsGraphs`, `TestOxigraph_APartialViewIsRebuiltOrRefused`,
> `TestOxigraph_AViewMissingARecordBesideItsAttributionIsRebuiltOrRefused`,
> `TestOxigraph_APatchedViewIsAFullBuild`, `TestOxigraph_AViewAfterASourceLeftIsAFullBuild`,
> `TestShared_ARepeatedOtherQuadStaysInTheUnion`, `TestSparql_EveryPackageQueryGivesTheSameRowsInEveryLayout`
> (`-tags docker`).

A view does not own its scope graphs: it lists shared ones (ADR-025 D2). A scope graph (`urn:kton:sg:<n>`, its name
opaque and found by its metadata, never derived) holds one scope's claim nodes, its side graph (`…:side`) what those
claims assert about something else; the view's reader graph holds their metadata (`nk:ClaimGraph`, `nk:scope`,
`nk:claims`, label, `nk:parent`, `nk:source`) beside the labels, and the records graph, the union, the chain graph
and the mark stay the view's own. A reader computes each scope graph's identity from the projection's fingerprint
(the view version and templates, not the signers' names), the index directory, the cockpit build, the scope's seed,
its heads among the claims that resolve in the reader's registries, and, per registry, a digest of the attributions
by each trusted key of the scope's claims that the registry attests (`urn:kton:att:…` in `urn:kton:index`, written
when a registry is read). No registry path is in it. Equal identities MUST mean equal graphs: a reader lists a graph
registered under the identity it computed (adopt), else derives it from the graph it lists (patched in place only
while no other reader's mark lists it, on a copy otherwise), else builds it; every listed graph MUST equal what a
full build of the reader's own inputs puts there, and every `nk:signer` in it MUST be one of the reader's trusted
keys. A graph whose scope receives a replacement from another scope, or that a reader derives on a copy because
another reader's mark lists the graph it derives from (its scope grew), carries the reader's slot in its identity
and is its own, patched in place from then on; the other reader, left the only one to list the graph, patches it in
place too. A growing scope is so copied once per reader, never once per claim: shared, each claim copied the whole
scope graph for the other readers to adopt and then emptied the old one, twice the graph in the store's
write-ahead log per claim (about 9 MB for a scope of 1,000 claims, 1.3–1.8 GB between flushes for a workbench window
asking every 30 s beside another view of the same keys). What a build projects is still shared, as is a copy made
because a query of a reader that released the graph still reads it; a later claim in
another scope that replaces a claim of a scope touches that scope. A replaced claim's `nk:replacedBy` follows the
replacer's signers (a co-signature by the replaced claim's signer retires it), so the identity of a graph whose
scope is replaced into from other scopes also names, for each of them, its heads and attestation digests. Before adopting, a reader asks whether a graph has
a signer outside its trusted keys; on yes it builds its own and names the graph in the answer's `index` section
(`refused`). Graphs are shared on every daemon of store schema 3, with no mode, and only between readers that keep
their bookkeeping in one index directory (an `index.url` daemon's readers keep theirs apart). A reader takes its
view's lock, then the identity locks of what it adopts, derives or releases in sorted order, and holds them until
its mark lists the result. A shared graph no reader's mark lists any more is unregistered by the update in which its
last reader lets it go (nobody adopts it from then on); a view that is dropped lets its graphs go the same way. A
query that prepared its view before MUST still read every graph its dataset names: such a graph is emptied only once
no query of any reader that listed it is in flight (each reader's readers' lock taken exclusively), after the
releasing query's answer, at the next release or at a sweep; and a graph a reader released is patched in place by
another only under the same condition, else on a copy. A build that moves a scope to another graph writes a new
generation of the reader graph (`…:labels:<gen>`, the mark names the current one), so such a query still finds
each graph it lists by its metadata; the old generation goes by the same rule. The union of the claims is the
reader's own and is edited in place: a query in flight may read its newer state beside the graphs it listed, as it
could before the graphs were shared.

> **Checked by:** `TestShared_TwoReadersAdoptWhatIsBuiltAndOwnWhatGrows`, `TestShared_AGrowingScopeOfReadersOfOtherKeysStaysEachOnesOwn`,
> `TestShared_AGrowingSharedScopeIsNotCopiedPerClaim`, `TestShared_InPlaceOnlyWhenNoOtherReaderListsIt`,
> `TestShared_AReaderNeverListsAGraphWithAnUntrustedSigner`, `TestShared_TheSignerCheckRefusesAGraphWithAnUntrustedSigner`,
> `TestShared_ALaterCrossScopeReplacementTouchesItsTarget`, `TestShared_AnAdoptedGraphIsNotPatchedBeforeTheMarkListsIt`,
> `TestShared_EveryDaemonShares`, `TestShared_AQueryInFlightKeepsTheGraphsItsViewListed`,
> `TestShared_AQueryInFlightFindsItsGraphsByTheirMetadata`, `TestShared_AGraphAQueryInFlightReadsIsNotPatchedInPlace`, `TestOxigraph_AWholeBuildKeepsNoGraphAReplacersCoSignatureChanged`,
> `TestOxigraph_APatchedViewNeedsEachNeighbourAndEachArrival` (seed 211594's co-signature into another scope), `TestOxigraph_APatchedViewIsAFullBuild` (three readers, each held against a full build
> of its own with nothing shared, every identity with one content), `TestSparql_TheExamplesAnswerOverAFixture` (a copy of
> the checkout, its registries at other paths, lists the same graphs and answers every example alike) (`-tags docker`),
> `TestViewState_ScopeGraphIsTheListedGraph`.

`cockpit index rebuild` (and a store emptied for another schema) MUST lose nothing for a query that reads the
store meanwhile. The store carries an epoch (`urn:kton:epoch` in `urn:kton:index`), replaced in the same
update that empties it; a build reads it before it reads any registry, and writes a registry's position,
cursor and keys, what its kernel said (resolved, waiting, and the claims settled under its arrival counter),
and a view's mark, only in an update conditional on that epoch still standing. A read or a
build the store was emptied under so leaves no registry current and no view marked: the build is done again
from the start, its registries read in full. A rebuild takes no lock a query takes.

A rebuild empties the views of every configuration, so it can land while another configuration's query is in
flight, its view prepared and not yet answered. Such a query MUST NOT answer from what the rebuild left, an empty or
partly emptied view, as if that were the answer: it reads the epoch with its view (in the request that finds a kept
view, before a build), and its answer stands only if that epoch still stands after the engine answered. One the
store was emptied under is asked once more, which builds the view again; one emptied under again MUST be refused
`index.busy` ("the index was rebuilt while this query read it; ask again").

> **Checked by:** `TestOxigraph_ARebuildDuringAReadLosesNothing`, `TestOxigraph_ARebuildBeforeTheKernelsWordLeavesNoSettledNumber`,
> `TestShared_AQueryInFlightWhileAnotherConfigurationRebuildsGetsItsRowsOrARefusal` (`-tags docker`),
> `TestSparql_AnIndexBusyIsNotAQueryTimeout`.

`index registries` lists what the daemon holds, per registry: its `id`, `dir`, `records`, the `keys` it was
attributed under (keyids), `position`, `cursor`, whether it is `stale` (moved since it was read), and
`readBy`, the repository roots whose queries read it with the minute one last did (`lastRead`); and, per
such root, the packages it admits, read from that root's own configuration. Where a registry's directory
and readers come from is observation, not record: a query notes them in `urn:kton:index` at most once a
minute per repository and view (a warm query in the same minute writes nothing), no answer reads them,
and a rebuild drops them. It starts no daemon. It is machine-wide by choice: it lists every registry and
every reading root the daemon holds, not only this repository's view, because it is the operator's picture
of the machine's index (architecture view G10); unlike `ask`, it answers no question about records, so the
per-view confinement of the index's queries does not apply. On a shared daemon (`index.url`) that shows every
user's repository roots to whoever runs it.

> **Checked by:** `TestOxigraph_ListsItsRegistriesAndWhoReadsThem` (`-tags docker`),
> `TestServe_ListingsAreTheCommandLinesJSON`.

The index is a cache ([`PRINCIPLES.md`](../PRINCIPLES.md), principle 6), so it MAY forget a registry no view reads any
more. A registry is evicted when it is not among the registries of the build or configuration that sweeps and
no repository read it within `evictAfter` (seven days; a read is the note above). A registry with no read
note, one read before notes were kept, is first marked `urn:kton:unreadSince` and kept; it is evicted once
that mark is older than `evictAfter` and no read note has appeared, so an absent note never means "evict
now". Eviction removes the record graphs and attribution graphs no other registry holds, the registry's own
triples in `urn:kton:index` (its line list included) and the chain links of claims no other registry holds, and takes the key mark
off every view that listed it, so such a view is built whole (or seeded from its root's current view when
that view never listed the registry, ADR-025 D3) and the registry read from 0 at its next query. It MUST NOT touch `urn:kton:observed:*`, loaded graphs (§12.6), the views, or a graph another
registry still holds. A build sweeps after it finishes, at most once an hour per index directory and never
on a warm query, and never while another build runs. The same sweep drops a view (the graphs of one set of
registries, trusted keys and templates, with its mark and kept file, and the shared scope graphs it listed that no
other view lists) that no repository read within `evictAfter`,
by the read notes kept per view, with the same first-sight mark for a view without a note; it never drops
the view of the build that sweeps (for `index sweep`, the view the current configuration and trusted keys name) or one that
is being built. `cockpit index sweep [--older <duration>]` sweeps now and prints what it evicted.

The same sweep collects what no view lists any more and nothing else empties (ADR-025 D2.6): what a crash, a store
emptied under a build, or a view gone without letting its graphs go leaves behind. A shared scope graph that is in the
store or registered in `urn:kton:shared` and that no view's mark lists goes, with its side graph and the edit it was
derived by, so a side graph whose scope graph went and a registration of a graph that is not there go too; and a
reader graph generation its view's mark does not name goes. The sweep MUST NOT empty a graph a mark lists or a query
in flight may read: it marks such a graph pending as its last reader would have (`urn:kton:dropPending`), and it is
emptied by the same rule as a graph a reader released (once the readers' lock of every view that released it, and for
a generation of its own view, can be taken). It reads what is in the store before what the marks list, so a graph
written after that is no candidate (a graph is written in the update that lists it). A registered graph can still be
adopted after that read; an adopter holds the graph's identity lock from before it reads the registry until its mark
lists the graph, so the sweep marks a registered graph only under that lock, and only inside an update that looks
again that no mark lists it and that the store's epoch is the one the sweep read. A view's readers' lock file goes
with the view (not on Windows, where a held file cannot be removed and the lock file stays, harmlessly), removed while the drop holds it exclusively, and the sweep removes the lock files of views that went
before, except one somebody holds: a lock is kept only while its file is still the one at its path, so a query that
waited on a removed file takes the one made there next, which a later drop sees.

> **Checked by:** `TestEvict_ASharedGraphNoReaderListsIsDropped`, `TestEvict_ASharedGraphAnotherReaderListsStays`,
> `TestEvict_ASweepRacingAnAdoptionKeepsTheGraph`, `TestEvict_ASweepUnderAnotherEpochLeavesTheGraphs`,
> `TestOxigraph_APatchedViewIsAFullBuild` (random sweeps between the steps) (`-tags docker`),
> `TestFlock_AWaiterOnARemovedLockFileHoldsTheOneAtThePath`, `TestFlock_AWaiterOnAReplacedLockFileHoldsTheNewOne`.

A view is **superseded** when no repository reads through it any more. Every query notes which view its
repository root reads through now (`<urn:kton:reader:…> urn:kton:root "<root>" ; urn:kton:current <view>` in
`urn:kton:index`), replaced when the root's federation or trust changes or a source joins or leaves. A view is
superseded when it carries read notes, no root's current view is it, and every root that noted reading it has
gone on: its current view is another, or, for a root that read before current views were noted, it read another
view in a later minute. A superseded view SHOULD be dropped right after the query that moved its last root off
it, and `index sweep` MUST drop every superseded view whatever its age (reported as `superseded`); the
`evictAfter` rule above stays for views and registries no repository reads. A view another root still reads
through MUST stay. A query holds its view's readers' lock (shared) from before it asks whether its view is
kept until its answer is read, and a view is dropped only under that lock taken exclusively, after asking again
whether it is superseded; so a drop never takes a view a query is reading, and such a view stays for the next
sweep. Answers are the same: a dropped view is built again by the next query that wants it. A pinned query run
(ADR-020) never reads a view of this index.

> **Checked by:** `TestEvict_*` in `internal/index/oxigraph` (`-tags docker`),
> `TestSuperseded_AViewItsRootMovedOffIsDroppedRightAway`, `TestSuperseded_AViewAnotherRootStillReadsStays`,
> `TestSuperseded_AViewAQueryStillReadsStaysUntilTheSweep`, `TestSuperseded_AViewOfARootWithoutACurrentNoteNeedsALaterRead`,
> `TestSuperseded_ConcurrentReadersOfTheOldSlotAnswerTheSame` (`-tags docker`).

A view is brought up to date by what arrived since it was built (ADR-022), and a view whose inputs only grew
is too (ADR-025 D3): when a registry joins a repository's federation or a key joins its trust, the new view is
its predecessor's (the view the same repository root reads through now) plus a delta, not a full build. The
predecessor's own graphs (records, union, chain, reader graph) are copied into the new view inside the store and its
mark lists the same shared scope graphs (ADR-025 D2), then the view is patched in one update: a registry
that joined is read as a delta from 0, a key that joined brings every attestation by it that one of the view's
registries holds with its record, a claim waiting on what arrived is admitted, and the claims a new signature
touches and the claims replacing them are projected again. The new view MUST equal, as sets of triples, a full
build of its inputs. A view is built whole when there is no predecessor, when the templates' fingerprint or the
view version differ, when a key or a registry was removed (a swap, adding one and removing another in one
change, included), when a source was renamed or moved in the order, and when a registry lost records. The
predecessor stays while it is copied and goes, when superseded, only after the query on the new view has
noted that view as current. The copied mark and the patch's mark are written only under the store epoch the
build read, and a view seeded from a predecessor that changed between its kept file and the copy is built whole. A changed name or tier that arrives with new records is written in the same
update as the records, so that query's answer names the signers by the new names. A patch's cost SHOULD NOT grow
with requests per registry or statements per graph: what every moved registry brought since the view was built is
read in one request for all of them (one more for the claims a kernel settled), not one per registry; the patch's
update edits the union and the mark with one statement per kind of change, the graphs named in it, not one per
graph or line; and a scope graph adopted in place of another writes into the union only what its predecessor did
not hold (the union holds the predecessor whole until then). A patch that reads the moved registries in several
requests or in one MUST give the same view.

> **Checked by:** `TestOxigraph_APatchReadsWhatEveryMovedRegistryBrought`, `TestOxigraph_AnIncrementalUnionIsTheUnionOfItsGraphs`,
> `TestOxigraph_APatchedViewIsAFullBuild`, `TestOxigraph_APatchedViewNeedsEachNeighbourAndEachArrival`,
> `TestOxigraph_AJoinOfOneRegistryIsAPatch`, `TestOxigraph_ARenameAndANewClaimInOneQueryGiveTheNewName`,
> `TestOxigraph_ARebuildBetweenTheSeedAndThePatchBuildsAgain`, `TestOxigraph_APredecessorPatchedDuringTheSeedIsBuiltWhole`,
> `TestOxigraph_ARegistryThatLostRecordsIsBuiltWholeNotPatched` (`-tags docker`), `TestJoin_OnlyAGrowthIsAPatch`.

A build of a view SHOULD say so while it runs: `index status --json` lists this repository's builds
(`building`: slot, since, phase), and a build whose process ended is not listed, so a frontend waiting on
an answer shows the build instead of guessing from timeouts.

> **Checked by:** `TestBuilding_AMarkerWhileABuildRuns`, `TestOxigraph_ABuildIsListedWhileItRuns` (`-tags docker`).

### 12.5 The frontend protocol *(optional)*

`cockpit serve --stdio` answers JSON-RPC 2.0 on stdin and stdout, for an editor extension or a viewer
(ADR-011, section 6). Messages are framed as a language server frames them: a `Content-Length` header,
a blank line, the JSON body. stdout MUST carry protocol messages and nothing else.

A connection serves one workspace folder. `initialize` MUST come first: it names the folder (`root`), and
optionally the identity every `say` signs as (`as`, as `mcp --as`) and a timeout for every request
(`requestTimeoutMs`). It answers the repository the folder belongs to (`repoRoot`). Any other method before
it MUST be answered with error `-32002`. `initialize` MUST refuse a folder the configuration does not bind
(`binding`; `binding.branch-mismatch` with `branch: {written, checkout}` in the error's data when another
branch than `repo.branch` is checked out, §5.2), an identity this checkout cannot sign as (`identity.as`), a second `initialize` on one
connection, and a folder that `COCKPIT_REPO_DIR` would redirect elsewhere (§5.1). A request sent after `initialize`, before its
answer, runs in the folder `initialize` named. The binding guard runs again on every request.

The methods reach the same implementation as the command line:
- `publish`, `say` and `ask` take the request types of the Go API, MCP and the JSON argument, and answer
  their result types;
- `say/batch` takes `{claims: [...]}` (the Go API's `SayBatchRequest`, §8.9) and answers `{claims, pending?}`;
  each claim is checked against the connection's identity as a `say` is, an encrypted key is `identity.locked`
  as for `say`, and a refusal after storing carries `stored`, `waiting`, `hanging`, `refused` (§6);
- `say/templates`, `ask/questions`, `ui/list`, `doctor` and `version` answer what the command line prints
  under `--json`; so do `federation/list`, `trust/list`, `config/get`, `index/status` and
  `index/registries` (`federation list`, `trust list`, `config`, `index status`, `index registries`),
  for a frontend that draws the repository's setup;
- `ui/cat` (`{package, hashes}`) answers what `ui cat … --json` prints, with the bytes base64;
- `show/snapshot` answers what `show --json` prints;
- `identity` (`{as?}`) answers what `identity --json` prints (§12.8), an empty `as` being the connection's;
- `federation/pull` (`{source?}`) pulls one federation source, or every one that can be pulled, and answers what
  `federation pull --json` prints, by the same Go function (`PullFederation`, §9.8): one entry per source, a failed
  one with its error; the pull takes the same lock as the command line's and is recorded as `serve`'s; git never
  prompts over serve.

A `say` that names an identity other than the connection's MUST be refused (`identity.as`).

A frontend MUST NOT forward a request that comes from content it hosts (a package's viewer, a composition)
to anything but the verbs it mediates for that content: never to `doctor`, `show`, `ui/*`, or the setup
listings (`federation/list`, `trust/list`, `config/get`, `index/*`).

A connection MAY ask for events: `initialize` with `events: true` or `{since, intervalMs, pullMs}`. They are
notifications (no id), of what changed in the registries this repository reads, whoever changed them:
- `events/published {ids, cursor, truncated?}`: steps new in the repository's own registry;
- `events/said {ids, claims, cursor, truncated?}`: claims new in it, each entry `{id, scope: {seed, label},
  template, predicate, about, signers}`. `label` is the scope's label by the rule an answer's `scopeLabel` follows
  (§9.6: the seed read over the union and verified against this repository's tiers), empty when the seed is not
  held, does not read or is no tier's, so what an unverified seed says reaches no event; `seed` is named either way.
  A seed whose verification fails does not stop the events: its claim is sent with `seed` and an empty `label`, and
  an ask in that scope says why (§9.6 refuses it). A label read is kept for the connection and named again by
  `indexMoved`'s `scopes`, so a trust change while a connection lasts relabels nothing until the next connection; one
  whose verification failed is not kept, and the scope's next claim reads it again
  (`TestEvents_AnUntrustedSeedLabelsNoSaidClaim`, `TestEvents_ATrustedSeedLabelsASaidClaim`,
  `TestEvents_AVerifyFailureLeavesTheLabelUnreadNotTheEvent`);
- `events/sourcePulled {source, newIds, head?, from?, to?, cursor}`: a federation source holds records it did not
  hold, `newIds` of them; `from` and `to` say where the pulls recorded since the source's last `sourcePulled` moved it
  (whoever pulled; `to` absent when no recorded pull moved it, `from` also for a first clone). Only each source's last
  attempt is kept, so pulls between two looks show as the last of them: one that moved the source and was replaced by
  one that found nothing new still counts, from where the last attempt looked at left the source
  (`TestEvents_AMoveALaterPullReplacedIsStillSaid`, `TestServe_PullMsPullsWithoutARequestAndSaysEachChangeOnce`). Sent
  once per change: a pull that brings nothing a key of the trust tiers signed sends nothing;
- `events/sourcePullFailed {source, error, at}`: a pull of a federation source failed, whoever pulled it
  (`federation pull`, `sync`, a listener, serve): read from the pulls `PullSources` records
  (§9.8), each failed attempt recorded after the connection started sent once, and the same failure of a source again
  (the same error, with no successful pull of it in between) not again; which attempts are new is fixed when
  the connection starts (`StartEvents`), and only each source's last attempt is kept, so a connection resuming with
  `since` is not sent the failures recorded while it was away, only those after it resumed; a display reads them from
  `federation/list`'s `pull` (`TestEvents_AFailedPullIsSentOnce`, `TestEvents_TheStartFixesWhichFailedPullsAreNew`,
  `TestServe_AFailedPullIsAnEventAndTheListingCarriesThePull`, `TestServe_PullMsReportsAFailingSourceOnce`). The
  events read the feed past a source that cannot be read (§9.10), so they keep flowing, and say such a source
  with the same event, `error` the reason `unreadSources` gives: once, again only for another reason or after
  it was read in between; `initialize` is not refused for it (`TestEvents_FlowPastASourceTheFeedCannotRead`,
  `TestServe_EventsFlowPastASourceTheFeedCannotRead`);
- `events/indexMoved {slot, key?, graphs?, removed?, all?, scopes}`: after any of these, once a query sees
  what they named (the index is brought up to date first), the view `slot` and the scopes whose claims
  changed (`{seed, label, graph?}`; in an event without `graphs`, an empty list means everything; in one
  with `graphs`, `graphs`, `removed` and `all` say what changed and `scopes` only names). With the index it also names the
  view's dataset `key` as it now stands, and `graphs` and `removed`: the view's graphs (its record graph
  `urn:kton:view:<slot>`, its reader graph `…:labels` or the generation of it the view names (the signers' names
  and tiers and the scope graphs' metadata, §12.4), and each scope graph it lists, `urn:kton:sg:<n>`, which a
  scope's `graph` names) whose content changed or that came, and that went, since the connection's last
  `indexMoved`, compared by the hash the view keeps of each graph, whoever built it (ADR-022: a view patched by what
  arrived keeps, for a graph the patch changed, the hash of its state before and of the triples the patch deleted and
  inserted, so the state changes when the graph does and not otherwise; a view built whole keeps the hash of each
  graph's content, which a patched graph's state never equals, so the first `indexMoved` after a full build names every
  graph a patch had changed, and every graph of a new view. The view's chain graph
  `…:chain`, the index's own bookkeeping that is in no dataset, is never named. Nor is the view's union of the claims
  `…:claims`, which a claims query also reads: the view keeps no hash of it, and it holds exactly what the scope
  graphs it lists and their side graphs hold (§12.4), so a change to it is named as the scope graph that
  changed. Checked by: `TestOxigraph_ASayIntoALargeViewIsOnePatch` and
  `TestPatch_AGraphsStateChangesWithItsContentAndOtherwiseNot`). `all: true` says
  they cannot be named (another view, a view without those hashes, a connection without an earlier
  state: one resuming from `since`, or whose view did not exist when it started): re-ask everything. A
  connection without `since` compares with the view as it stood when it started, read before its
  cursor is fixed, so a record landing in between is named in its first `indexMoved`.
  An event without `graphs` (no index, or the view could not be read) means only that something
  changed. A frontend re-asks a query only when it reads a graph named in `graphs` or `removed`; a
  query over the default graph or `GRAPH ?g` reads every graph. A query narrowed by `graphs` (§9.9)
  reads only the record graph, the claim graphs its answer lists (`claimGraphs[].graph`, with what their
  claims assert about other subjects), the loaded files it names and the reader graph; the reader graph changes with every scope's metadata, so a frontend re-asks a narrowed query
  when `all`, when `graphs` or `removed` names the record graph or one of its claim graphs, or when
  `scopes` is empty or names one of its scopes (`graphs` of its answer), and not for the reader graph
  alone. An event for a claim in another scope then names nothing it read
  (`TestServe_AnAskNarrowedByGraphsIsNotMovedByAnotherScope`).
The cursor is the feed's (§9.10): a connection that starts from `since` gets everything after it, so a
frontend that restarts `serve` loses nothing; without `since` it starts at the present, fixed before
`initialize` answers; a `since` that is no cursor the events handed out is refused (`events.cursor`).
`truncated` says more arrived than one event carries: query again. An `indexMoved` that is owed (the
index could not be brought up to date) is sent at the next tick that can, whatever that tick brings. Only records a
key of the trust tiers signed are named, and nothing withheld is counted. Events look every `intervalMs`
(2000 by default, at least 500).

`pullMs` makes the connection pull its federation sources itself, in the background, at once and then every
`pullMs` while the connection lasts, through `PullSources` (§9.8) under the same lock as `federation pull`, recorded as
`serve`'s, with git never prompting and each pull bounded (20 s); it is off unless asked (0 or absent), and a
`pullMs` under 10000 is raised to 10000. What a pull brought reaches the connection as `events/sourcePulled`, and a
failed pull as `events/sourcePullFailed`, by the rules above; a connection without `pullMs` pulls nothing, so a push to
a source's remote is not read until something pulls it (`TestServe_PullMsPullsWithoutARequestAndSaysEachChangeOnce`,
`TestServe_PullMsIsOffByDefault`, `TestServe_PullMsReportsAFailingSourceOnce`,
`TestServe_FederationPullBringsAPushedClaimAndItsEvent`).

Requests run concurrently. Every request the connection accepted MUST be answered: `shutdown` takes no
new request (one sent after it is error `-32600`) and answers once every request accepted before it is
answered; `exit` and the end of the input end the connection after the same wait. `$/cancelRequest`
cancels a running request, which is answered with error `-32800` whose `data` is what the request's error
maps to: a refusal's `data` below, with `stored` and `waiting` where it stored something, so a client reads
them, not the message. A write past its store is not cancelled (§6) and answers as without the cancel. A number id matches by its value (`1`
and `1.0`); a string id is another id (`"1"` is not `1`), as JSON-RPC keeps them. A refusal MUST be answered as error `-32001` whose `data` is the command line's JSON refusal,
`{code, clause, reason}` and, after a claim was stored, `stored`, `waiting`, `hanging`, `refused` (§6); any other failure as error `-32000` with `data.code` `error`. An unknown method is
error `-32601`, and params with a field the method does not take are error `-32602`.

A workflow run is a job in the checkout's jobs journal (`.kton/local/jobs/<writer>.jsonl`, ADR-016: local,
never shared): one JSON line per state change, `{id, kind, ray?, origin?, state, at, steps?, plan?, result?,
error?}`, states `queued`, `running`, `succeeded`, `failed`, `cancelled`, folded per id by its readers; the
cockpit writes under `cockpit`, the machine's jobs runner under its own name, a writer's file is moved aside
past 16 MiB, and a line that does not parse is skipped. `workflow run` takes an `origin` (one JSON object, at
most 4 KiB, opaque: where a frontend started it) and answers the run's `runId`; a run is recorded from its
first step to its end, however it ends, and one refused before it ran records nothing (over `serve`: `failed`,
since it was queued). `workflow/run` over `serve` answers the id at once and runs in the background, for
as long as the connection lasts: when it ends, its runs are cancelled and waited for (at most 10 s), and one
that has not ended is recorded `cancelled` before the process exits;
`run/list {origin?, limit?}` and `run/status {id}` read the journal (CLI: `workflow runs`, `workflow status`).
An origin filter of kind `act` MUST name a prefix of `package`, `composition`, `part`, `act`, so a subtree is
one filter; another filter matches on every key it names. With events, `events/runStarted`, `events/runState`
and `events/runFinished {id, kind, ray, origin, state, start, end?, error?}` name what changed in the journal since the
connection started watching, whoever runs it; `start` and `end` are the journal's, so a list built from the events needs no
`run/status` per run (`TestEvents_ARunQueuedRightAfterTheStartIsStartedAndFinished`). The run record is the cockpit's account, not a signed claim;
the step records it names are signed.

A body that is not JSON, in intact framing, MUST be answered with error `-32700` under id `null`, and the
connection goes on: the next message starts where the framing says. The answer cannot name the request the
body was, so a frontend fails what it is waiting for; it never sends a `say` again, since the registry decides
whether it was signed (the others may still be running). Lost framing (no or an
invalid `Content-Length`, a header without its blank line) ends the connection, since where the next message
starts is no longer known; every request accepted before it is answered first.

> **Checked by:** `TestServe_InitializeNamesTheWorkspaceFirst`, `TestServe_ListingsAreTheCommandLinesJSON`,
> `TestServe_VerbsAnswerAndRefuseAsTheCommandLine`, `TestServe_RefusesAWorkspaceTheEnvironmentWouldRedirect`,
> `TestServe_TheBinaryKeepsStdoutForTheProtocol`, `TestServe_ASayRunningAtShutdownIsAnswered`,
> `TestServe_EventsNameWhatWasSaidAndResumeFromTheirCursor`, `TestServe_IndexMovedComesOnceTheIndexHoldsTheClaim`,
> `TestEvents_AnIndexMovedOwedIsSentOnceTheIndexIsBack`, `TestEvents_ASinceThatIsNoCursorIsRefused`,
> `TestEvents_IndexMovedNamesTheGraphsThatChanged`, `TestViewState_DiffNamesChangedAndRemovedGraphs`,
> `TestServe_AWorkflowRunIsAJobWithItsOrigin`, `TestServe_ARunEndsWhenTheConnectionDoes` (`-tags docker`), `TestJournal_FoldsRunsAcrossWritersAndRotations`,
> `TestJournal_AnActFilterIsAPrefix`,
> `TestServer_AnswersRequestsAndErrorsAndGoesOn`, `TestServer_CancelsARunningRequest`, `TestServe_ACancelledRequestKeepsTheRefusalsStoredFields`,
> `TestServer_AnswersWhatIsRunningWhenTheInputEnds`, `TestServer_ShutdownAnswersWhatItAcceptedFirst`,
> `TestServer_ExitWaitsForWhatIsRunning`, `TestServer_CancelMatchesANumberIDByValue`, `TestReadMessage_Framing`,
> `TestServer_ABodyThatIsNotJSONIsAnsweredAndTheConnectionGoesOn`, `TestServer_LostFramingEndsTheConnectionAfterAnsweringWhatRuns`.

### 12.6 Loading derived RDF *(optional)*

`cockpit load <file|sha256:hex>... [--as TYPE]` puts a file's RDF into the index as a named graph, for this
repository's queries ([ADR-017](../docs/decisions/adr-017-derived-rdf-in-graphs-per-hash.md)). It is an
operator command, not a verb: it signs nothing and writes no record.

- It MUST be refused unless `index.kind` is `oxigraph` and `index.derived.enabled` is true.
- The graph's name MUST be the file's own IRI, `https://kton.dev/o/<sha256 of the bytes loaded>`. A path is
  read inside the repository, judged where it leads after symbolic links (never a signing key or `.kton/local/`);
  a `sha256:` is read from the content store (`.kton/blobs`), judged where it leads too (never outside the
  repository), and its bytes MUST hash to it. One request loads
  one file, so no two files' blank nodes meet.
- A load MUST NOT take a record's graph name: a file whose hash is the id of a record of the repository's
  union, or whose graph the index holds without any catalogue listing it, MUST be refused (`derived.clash`),
  and so MUST a load that yields no triples. Whether a graph is loaded already is decided from the
  catalogues, never from a graph of that name existing.
- The media type comes from `--as`, or from the extension (`.ttl`, `.nt`, `.rdf`, `.owl`, `.jsonld`); anything
  else MUST be refused (`derived.type`), and so MUST N-Quads and TriG (`derived.quads`), RDF/XML that declares
  entities, content the engine cannot read (`derived.refused`), a file past `index.derived.maxBytes`
  (`derived.too-large`, default 64 MiB), a load that takes the repository past
  `index.derived.maxTriples` (default 50 million), and a load into the machine's shared index (its
  directory, however `COCKPIT_INDEX_DIR` names it, or `index.url` at its daemon's address) whose files
  together are past `index.derived.maxBytesShared`
  (`derived.shared-too-large`, default 16 MiB, 0 for none), before the index is asked anything: several
  repositories read that daemon, and one large load can restart it under them. An index of the
  repository's own is not bound by it, nor is a directory shared on purpose under another name.
- The shared daemon starts with the larger of its index directory's `memory` file (one limit, like `4g`)
  and the starting repository's `index.memory`; a file that is no limit is named by `doctor` and not used.
  `doctor` says what the shared daemon runs with and where that came from.
- The index keeps a catalogue per repository (a digest of its resolved root), and per repository one for each
  federation source whose loads come along (below). A query's named graphs MUST be the graphs in those
  catalogues of its own repository, listed in the request, and nothing else: another repository's on this
  machine, and a source's it does not read, never; its default graph is the view as in §12.4. So a loaded fact
  is reached only through `GRAPH`, never in the claim view, and every answer that uses one can name its graph,
  which is its hash.
- `--drop <sha256>` takes a graph out of the repository's catalogue and off its load list, and out of the store
  only when no catalogue lists it. `--list` names what is loaded, by which source if not by the repository,
  and what a load list names that could not be loaded, with the source whose list it is.
- The repository keeps a load list (`.kton/loaded.json`: each hash, the path in the repository or `sha256:` it
  was loaded from, its media type), unsigned, written by a load and a drop and shared as every write of the
  repository is (a commit and a push in git mode). A list in `.kton/local/loaded.json` (v0.5.21 and earlier) is
  read while there is no shared one, and removed when it is written. When a query finds a hash of it missing
  from the catalogue (after a rebuild, a schema change, a cleared cache), it MUST read the file again, check it
  against the hash and load it. One that is gone or changed is not loaded, and the answer MUST count it
  (`loadMissing`).
- **A federation source's loads come along** (§9.8, ADR-017 section 6): for every source whose entry does not
  say `"loads": false`, a query and `--list` MUST read the source's load list as the source is here (a
  directory in place, a git source's clone as last pulled; never the network), read each file it names from
  the source (a path inside the source's tree, never its `.kton/local/` or a key; a `sha256:` from its
  `.kton/blobs`; either judged where it leads after symbolic links, never outside the source), and load it into the source's catalogue only when its bytes hash to the hash listed and it
  passes this repository's checks and limits (`index.derived.maxBytes`, and `maxTriples` over all the
  repository's catalogues together), as its own load would. One that does not is not loaded, and is counted
  (`loadMissing`) and named. A hash the repository's own catalogue, or an earlier source's, holds is loaded once,
  into the first. What the source's list no longer names, and every graph of a source no longer configured or
  whose loads no longer come along, MUST leave the source's catalogue, and the store when no catalogue lists it.
  Nothing about a source's load is trusted: the hash is what the bytes are, and who produced them is said only
  by a foton the trust tiers verify.
- A loaded graph is derived content, not a claim: a check for the foton that produced a file reads the view,
  never the file's own triples.

> **Checked by:** `TestLoad_AFileIsAGraphNamedByItsHash`, `TestLoad_Refuses`,
> `TestLoad_TheIndexLoadsAgainFromTheLoadList`, `TestLoad_AFileCannotNameItsOwnProducer`,
> `TestLoad_AGraphTwoRepositoriesLoadedStaysUntilBothDropIt`, `TestLoad_AFileThatHashesToARecordIsRefused`,
> `TestLoad_ADirSourcesLoadsComeAlong`, `TestLoad_AGitSourcesLoadsComeAlong`, `TestLoad_ASourceWithLoadsOffBringsNone`,
> `TestLoad_ASourcesChangedFileIsRefusedAndNamed`, `TestLoad_ARemovedSourcesGraphsLeave`,
> `TestLoad_ASourcesFilesAreUnderTheReadersLimits`, `TestLoad_ABlobLinkLeavingTheRepositoryIsNotRead`,
> `TestLoad_APathIsCheckedWhereItLeads`, `TestLoad_TheTripleLimitAndAChangedFile`,
> `TestLoadGraph_NeverWritesOverARecordsGraph`, `TestLoad_AnOwnIndexIsNotBoundByTheSharedLimit` (all `-tags docker`),
> `TestLoad_TheSharedIndexTakesABoundedLoad`, `TestWanted_TheMemoryFileIsTheFloor`, `TestSharedIndex_ByDirectoryAndAddress`.

### 12.7 A listener *(optional)*

The module `listen` ([ADR-026](../docs/decisions/adr-026-a-listener-runs-a-workflow-on-a-claim.md)) runs an
installed workflow when a trusted claim matches a rule, with one hole filled from that claim. It knows
templates, fields, workflows and holes, and no consumer's vocabulary.

- It MUST do nothing until `listen.rules` names at least one scope (a name in `claims.scopes` or a scope id):
  `listen run`, `listen rules` and their Go functions MUST refuse with `listen.off`, except that `listen run` starts
  when a module registered work after a pass (`AfterPass`, below). An entry that is neither
  MUST be refused when the configuration loads.
- The module MUST bring no template of its own. A rule is a claim of the template named `listen-rule` that
  this repository's templates offer, which an installed package brings (`claims.allowedPackages`), under the
  predicate that package gives it; it MUST declare `on` and `value` (`id` | `about` | `claim` | `field:NAME` |
  `range:FROM..TO` | `range:@remote..@head`), and with them `workflow` and `hole`, or `action` (amendment A1
  below), or all three; it MAY declare `on-field` (NAME=VALUE), `on-signer`, `on-about-signer`,
  `on-about-field` (NAME=VALUE), `not-signer`, `state` and `replaces`. Where no
  such template is offered, or it lacks `on` or `value`, or lacks `action` and one of `workflow` and `hole`, there
  MUST be no rules, and `listen rules`, the Go function `Rules` and every pass MUST say why (`note`) rather than
  refuse (checked by `TestListen_ARuleTemplateWithoutTheFieldsGivesNoRules`). Where rules count but no template
  `listen-ran` is offered, a pass MUST refuse with `listen.template` before anything runs. (kton-cockpit ships
  one such package, kton-neutral: listen@1, its sources in `packages/listen/` and its sealed build in
  `packages/listen@1/` as for the packages of §8.11 (checked by
  `TestNeutralPackages_TheSealedBuildsAreTheSourcesSealedWithThePackageKey`), predicates under
  `https://kton.dev/v/listen/`, used by `examples/13-listen`; it is not built in, and any package may bring the two
  templates instead.) A rule SHOULD be about the workflow it runs (a
  URI the operator chooses for it), since a replacement must share what it is about. A rule MUST count only
  when a key of the trust tiers verifies it and it stands in a scope `listen.rules` names; a rule no trusted
  key signed MUST NOT run anything. A rule MUST stop when replaced as §9.11 defines `nk:replacedBy` (every
  signer of it signed the replacing rule, and both are about the same thing), and a rule with `state off`
  MUST NOT run anything. A claim of the template `listen-ran` MUST NOT run anything, and a rule whose `on`
  names it MUST NOT count: the listener would run on the link of its own run, without end. A rule that does
  not read MUST be listed by `listen rules` with why.
- `listen run` MUST follow the feed (§9.10) from `--since` or, without it, from the feed's beginning,
  and print one JSON line per pass with the cursor to resume from; the cockpit MUST NOT keep the
  cursor. A rule MUST apply to every matching claim after where the listener started, also a rule that
  appears while it listens: a pass that finds a rule no earlier scan read from the start with MUST read from
  the start again, with only the rules it has not read with; only a scan with every rule MUST move the
  cursor, so a claim that arrives during such a catch-up still reaches the older rules. A pass MUST run on every
  rule or on none: when the read of the rules goes past a source it cannot read (§9.8), `listen rules`, `Rules`
  and the pass MUST refuse with `source.unreadable`, naming each such source, so the pass runs nothing and moves
  no cursor, and the next pass reads the rules again (checked by `TestListen_RulesReadPastASourceRefuseThePass`).
  A match whose run the jobs journal already holds
  MUST run nothing and MUST be counted (`ranBefore`), not listed, so a listener started again from the
  beginning runs nothing twice. A replacement is a new rule, so replacing a rule runs its workflow again on
  every matching claim since the listener's start. A claim matches a rule when
  `on` is its template (as this repository's templates name its predicate) or its predicate, `on-field`'s
  field has that value, and `on-signer` is a keyid or name of a key that verifies it. With `on-about-signer` (a
  keyid or name, compared as `on-signer` is) a claim MUST match only when a claim it is about (a subject id, such
  as the thread's root a `posts` is about, or that id's node `https://kton.dev/o/<hex>` as the projection and the
  threads queries name it) is held here and verified by that key of the trust tiers, and that key
  does not verify the claim itself: an answer by someone else on a thread the key opened matches, the key's own
  posts on its own threads do not, nor does a claim about one the key did not sign, or about one no trusted key
  verifies or that is not held here. It names the key by keyid or by name, and with `on-signer` both must hold
  (checked by `TestListen_OnAboutSignerMatchesAnswersOnWhatTheKeySaid`,
  `TestListen_OnAboutSignerNeedsATrustedClaimItIsAbout`, `TestListen_OnAboutSignerByKeyIDAndWithOnSigner` and
  `TestListen_OnAboutSignerTakesTheThreadAsTheProjectionNamesIt`). With `on-about-field` a claim MUST match only
  when a claim it is about, named either way as above, is held here, verified by a key of the trust tiers, and
  signed with that value in that field: a post on a thread whose `opens` names the area matches `area=<area>`,
  although the post does not repeat it. With `on-about-signer` too, both MUST hold of the same claim. With
  `not-signer` (a keyid or name, compared as `on-signer` is) a claim that key verifies MUST NOT match. An
  `on-field` or `on-about-field` that is not NAME=VALUE makes a rule that does not read (checked by
  `TestListen_OnAboutFieldMatchesPostsOnTheThreadsOfAnArea`, `TestListen_OnAboutFieldNeedsATrustedClaimItIsAbout`
  and `TestListen_OnAboutFieldWithOnAboutSignerAndNotSignerAlone`).
- A match MUST run the workflow as `workflow run` does, the hole bound to the value (the claim's id, its first
  subject, or the field as signed), in `<runs.dir>/<workflow>/<claim12>-<rule12>`. A run that recorded a step
  MUST end with one claim of the template `listen-ran` about its last step, naming the rule, the claim, the
  workflow and whether the run succeeded. A claim without the value MUST run nothing and be reported skipped.
- With `value` `claim` the hole MUST be bound to a file in the run's folder (`<run>/.claim.json`) that holds the
  matched claim's signed envelope as the kernel records it (`FeedRecord.Envelope`), a federated source's too,
  never rebuilt from its fields. It is the store line's bytes when the claim is one line written by nekton; a
  claim co-signed on separate lines gives the merged envelope, and another writer's formatting is not kept. Its
  signatures verify either way. The hole stages it into its slot as
  any bound file, so the step's record names those bytes by hash among its inputs, and the step can check the
  claim's signatures and template without reading that registry. Such a rule MUST
  count only when its hole takes one file: a rule naming an action, or a hole of the installed workflow that is
  a parameter, a folder or no hole at all, MUST be listed by `listen rules` with why; a workflow not installed
  fails its run as for any rule. Checked by: `TestListen_AClaimValueStagesTheStoredEnvelope`,
  `TestListen_AClaimValueNeedsAFileHole`.
- With `value` `range:FROM..TO` ([ADR-029](../docs/decisions/adr-029-push-exactly-a-commit.md) item 3) the value
  is the matched claim's fields FROM and TO as signed, joined as `<FROM's value>..<TO's value>`; a claim lacking
  either MUST run nothing and be reported skipped, as for `field:NAME`. The form parses at the first `..`: FROM
  and TO MUST be non-empty field names without `..`, and a rule whose value does not parse so (`range:..x`,
  `range:a..`, `range:a..b..c`) MUST NOT count. A rule that runs a workflow MUST bind its hole to
  `range:<FROM's value>..<TO's value>` (§7.5, [ADR-030](../docs/decisions/adr-030-a-git-range-input.md) item 6),
  and MUST count only when that hole of the installed workflow is a folder slot; otherwise `listen rules` MUST
  list it with why, as for `value: claim`. Checked by: `TestListen_ARangeValueBindsAFolderHole`,
  `TestFields_ParsesAtTheFirstSeparator`.
- With `value` `range:@remote..@head` ([ADR-030](../docs/decisions/adr-030-a-git-range-input.md) item 9, as
  amended) the value names no field: it MUST be resolved when the rule matches a claim, once per
  rule and claim, to `<since>..<C>`, `since` the checkout branch's remote-tracking head as last fetched and C the
  checkout's `HEAD`, both full hashes, nothing fetched (§7.5). A workflow rule MUST bind its folder hole to
  `range:<since>..<C>` (counting as for `range:FROM..TO`); an action rule (`push.commit`) MUST receive
  `<since>..<C>`. A form that does not resolve (§7.5: no `CheckoutRanger`, no branch, no remote-tracking ref, an
  empty range) MUST end the run or the call failed with the reason, before anything is staged or pushed. A value
  with any other `@` name (`range:@origin..@head`, `range:@remote..x`) MUST NOT count. Checked by
  `TestListen_ACheckoutRangeBindsTheCommitsSinceTheLastPush`, `TestListen_ACheckoutRangePushesHEADFromTheTrackingHead`,
  `TestListen_ACheckoutRangePushOnAMovedRemoteIsRefused`, `TestListen_ACheckoutRangeThatDoesNotResolveEndsFailed`.
- Each rule MUST run at most once per claim: the run's journal line carries the origin `{kind: listen, rule,
  claim}`, and a run of that origin already in the jobs journal MUST be skipped; of two listeners that queued
  it, only the oldest run (by the time of its first line, then its id) MUST go on. A failed run MUST end failed
  in the journal and MUST NOT be retried.
- `listen run --as NAME` MUST sign the listener's own claims (`listen-ran`, a workflow's declared result) with
  that key of `identity.keyring`, under the rules of `say --as` (§8.7), and MUST open that key before the first
  pass: a name it cannot sign as is refused `identity.as`, a key it cannot open `identity.locked` (ADR-021 section 4), so
  no run is made whose `listen-ran` the key could not sign. `listen run` is not a one-shot command (ADR-021 section 2.4):
  it takes no passphrase, so its `--as` key is a plain agent key. Without `--as` the listener's claims are signed
  with the checkout's nekton key. A checkout whose identity is a person runs its listener under an agent's key,
  so a run record never says the person acted. Checked by
  `TestListen_AsSignsTheListenersClaimsWithThatKey`, `TestListen_AsSignsAWorkflowsResult`,
  `TestListen_AsSignsAnActionsListenRan`, `TestListen_AsWithALockedKeyIsRefusedBeforeAnyRun`,
  `TestListenRun_TakesAs`.
- The listener's own claims (`listen-ran`, a workflow's declared result) name no scope, so they MUST take the
  default as any `say` does (§8.5, ADR-031): unscoped while `claims.defaultScope` is off, else the scope of the
  branch written on, signed with the listener's key. On a detached checkout with the rule on they are refused
  `scope.nobranch`, as a `say` is. Checked by: `TestListen_TheListenersClaimsTakeTheBranchScope`.
- A listener MUST pull the federation sources that can be pulled (git, §9.8) on its own: before its first pass,
  and then before a pass once `PullEvery` has gone by since its last pull (Go `ListenRequest.PullEvery`: `0` is
  the default, 30 s; a negative value never pulls; `listen run --pull-every DURATION|off`, which refuses `0`).
  `--once` pulls once, then makes its pass. The pull MUST happen before the pass, never during it, so it takes
  the source cache's lock while no read of the pass holds it. A pull that fails MUST NOT stop the listener: the
  pass MUST read what the source's copy holds and say why in `pullError`; `pulled` lists the sources the pull
  moved. Without a pull, a claim pushed to a git source never reaches a listener.
  One pull MUST end within `PullTimeout` (20 s), and the listener's git MUST NOT prompt (no terminal prompt, ssh
  in batch mode): a remote that stalls or wants a password fails that pull (`pullError` says it timed out) and
  the passes go on (#447).
  Checked by: `TestListen_PullsGitSourcesOnItsOwn` (and its negative control, pulling off),
  `TestListen_PullsAtMostOncePerPullEvery`, `TestListen_AFailedPullIsReportedAndThePassRuns`,
  `TestListenRun_TakesPullEvery`, `TestListen_AStalledRemoteFailsThePullNotThePasses`,
  `TestNonInteractive_TurnsPromptsOff`.
- A module MAY register work the host listener does after a pass, from its `init`, with the Go function
  `listenmod.AfterPass(name, every, f func(ctx) error)`. `listen run` (Go `Listen`) MUST call each registered `f`
  after a pass (also one that failed), at most once per `every` per name, the first time after its first pass, one
  after the other in the order registered, and never two calls of one name at once (a call still running is not
  called again, also by a second listener of the process). A call MUST run under the listener's context, bounded
  by `min(every, AfterPassCap)` (20 s); a call that does not return within the bound and a short grace after it is
  reported and left to end on its own, and the passes go on. An error or a panic of `f` MUST be reported in that
  pass's line (`afterPass`: `{name, error}` for each call made; on stderr `listen: after the pass, NAME failed:
  ERROR`; a failed pass's error names them) and MUST NOT stop the listener. Nothing is called once the listener's
  context has ended. An empty or duplicate name, a non-positive `every`, no `f`, or a registration after a
  listener started MUST panic (a programming error, as `module.Register`). No other listen command runs them, and
  the core registers none. Without `listen.rules`, `listen run` MUST still start when at least one registration
  exists (and refuse `listen.off` when none does), and then only drive that work: its passes MUST read no rule,
  pull no source, run nothing and keep the cursor, and their line says `rules: 0` with a `note` saying why; the
  configuration is not read again while it runs. Every pass line carries `rules`, the number of rules the pass
  followed. Checked by: `TestListen_AfterPassRunsAfterAPassAtMostOncePerEvery`,
  `TestListen_WithoutRulesAfterPassWorkStillRuns`, `TestListen_OffUntilConfigured`,
  `TestListen_AfterPassErrorsAndPanicsAreReportedAndTheListenerGoesOn`,
  `TestListen_AfterPassIsBoundedAndNeverRunsTwiceAtOnce`, `TestListen_AfterPassStopsWithTheListenersContext`,
  `TestAfterPass_RefusesWhatIsAProgrammingError`, `TestListen_AfterPassRunsAfterAFailedPassToo`.
- A module MAY instead register work that says what it did, with `listenmod.AfterPassResult(name, every,
  f func(ctx) (string, error))`; `AfterPass` is this form with no result, and everything above holds for both.
  The result MUST show in the pass's line as `afterPass`'s `result`, trimmed and cut at `AfterPassResultRunes`
  (200) characters, the last of them `…`, so a module cannot flood the line; an empty result MUST be left out. A
  result `f` returns with an error MUST be kept beside the error; a panic or a call that did not return has none.
  On stderr a call that succeeded with a result writes `listen: after the pass, NAME: RESULT`, and one that failed
  with a result `listen: after the pass, NAME failed: ERROR (result: RESULT)`, the values terminal-safe (every
  control, format and bidi character escaped). Checked by: `TestListen_AfterPassResultShowsInThePassLine`.
- `listen run --since now` MUST start at the feed's end as the listener's first pull that works leaves it (until one
  works, each pass MUST fail and the next MUST pull again), so a listener whose
  jobs journal is new (a second machine's lanes) runs nothing for what was said before it started. That end is where
  it started: a rule that appears later MUST read from there again, not from the feed's beginning. When the end
  cannot be read, the pass MUST fail and the next MUST try again. Checked by:
  `TestListen_SinceNowRunsNothingOfThePast`, `TestListen_SinceNowWithAFailedFirstPullRunsNothingOfThePast`.
- A listener that started at a cursor (`--since`) MUST NOT run a match from a registry the feed names
  `reread` (renumbered, or a source that joined after the cursor) in that pass; it MUST be reported skipped.
  A source's claims that arrive after it was read to its end run as any other. A listener that started at the
  beginning MUST run such a match like any other, once: from the beginning every claim runs once, whatever
  registry it came from.

- *(ADR-026 amendment A1, accepted)* A rule MAY name a module's action (`action`: `<module>.<name>`,
  `module.Module.Actions`) instead of a workflow, and MUST name exactly one of the two; a rule that names a
  workflow MUST name its hole. A rule naming an action MUST count only when a linked module brings the action,
  `claims.allowedModules` names that module, and the template `listen-ran` takes either target, declares
  `action` and `joined`, and offers the states `succeeded`, `queued` and `failed`; otherwise `listen rules` MUST list it with why. A match MUST call the action once per
  rule and claim, with the rule's and the claim's ids, the value, and the claim's template and field values as the
  listener decoded them, under a jobs-journal line of kind
  `action` and the same origin, so once per claim, the oldest of two listeners and no retry hold as for a
  workflow. Two rules whose calls for one claim would be the same (the same action, hole and value) MUST make it
  once: the later rule MUST be skipped, naming the rule that made the call, also when that call ran in an earlier
  pass, whatever order the rules come in (checked by `TestListen_TwoRulesMakeOneCallForAClaim` and
  `TestListen_ALaterRuleWithTheSameCallIsSkippedOnReRead`). An answer `done` or `queued` MUST end the call
  succeeded (`queued`: the module delivers later);
  an error MUST end it failed. Every call MUST end with one `listen-ran` about the triggering claim, naming
  the rule, the claim, the action, the state (`succeeded`, `queued` or `failed`) and, when the action names
  one, what the call joined. An action MUST NOT say or publish (a contract for the module: the port offers
  neither), and SHOULD answer quickly, queuing what takes time, since calls run one at a time in the pass.

- *(ADR-029, accepted)* The module `push` (`cockpit/pushmod`, linked by `cockpit/defaults`, never imported by the
  core) brings one action, `push.commit`, and no template, word or command; a rule naming it counts only when
  `claims.allowedModules` names `push`, as for any action. Its value is `<since>..<C>`: a rule gives it as
  `range:<field holding since>..<field holding C>` (above), and an action rule receives the joined value as it
  is, a claim lacking either field skipped. It calls the Go function `(*Cockpit).PushCommit(ctx,
  since, C)`, which MUST bind as every call does (§5) and hand the push to the backend's optional port
  `backend.CommitPusher`. It MUST refuse, in this order: `push.unsupported` when the backend has no
  `CommitPusher` (`local`, improve); `push.value` when the value is not `<since>..<C>` with both full commit
  hashes of one length (40 or 64 hex; a ref or a short hash is refused); `push.commit` when either is not a commit of this
  checkout; `push.range` when `since` is not an ancestor of C or C is not on the branch (an ancestor of its
  head); `push.moved` when the remote branch's head is not `since`; `push.rejected` when the remote refuses for
  its own reasons. The git backend pushes to the bound `origin`'s branch (`repo.branch`, or the one checked out)
  with `git push --force-with-lease=refs/heads/<branch>:<since> origin <C>:refs/heads/<branch>`, after reading
  the remote's head: the lease MUST make the head check and the update one step on the remote, so a head someone
  pushed meanwhile is never overwritten and nothing after C is sent; a GitHub host's token is sent under the same
  rule as for a write's push (ADR-027). With several push URLs the head is read at each, and the push MUST go
  only when every one is at `since` (one that is not is `push.moved`, and none is written); a remote counts as
  already at C only when every URL is. The lease, though, is per URL: a URL that moves between the read and the
  push refuses its own update while the others may already be at C, and the action answers `push.moved` with
  those left at C. A remote branch already at C MUST NOT be refused: the action answers
  `done` and pushes nothing. The action signs and says nothing; its call ends with the listener's `listen-ran`
  (`succeeded` means the remote branch ended at C, pushed by this call or not), and its `Detail` carries
  `pushed`, `remote`, `branch`, `since` and `commit`, a refusal its code and reason, in the pass's line and the
  jobs journal. `push.moved` is final for that claim, as any failed call: a consumer makes a new claim. Checked
  by `TestPushCommit_PushesExactlyTheNamedCommit`, `TestPushCommit_TakesOnlyFullHashes`,
  `TestPushCommit_ALocalRepositoryCannotPush`, `TestPushCommit_BindsFirst`,
  `TestPushCommit_PushesExactlyTheCommitFromSince`, `TestPushCommit_ARemoteThatMovedIsRefused`,
  `TestPushCommit_TheLeaseStopsAPushOntoAHeadPushedMeanwhile`,
  `TestPushCommit_ARangeThatIsNotAFastForwardOnTheBranchIsRefused`,
  `TestPushCommit_ARemoteAtSinceIsNotReplacedByACommitThatLacksIt`, `TestPushCommit_AnUnknownCommitIsRefused`,
  `TestPushCommit_ARemoteAlreadyAtTheCommitPushesNothing`, `TestPushCommit_OnePushURLThatMovedRefusesThePush`,
  `TestPush_TheValueIsSinceDotDotCommit`,
  `TestListen_APushRulePushesExactlyTheNamedCommit`, `TestListen_ARefusedPushEndsFailed`,
  `TestListen_APushRuleNeedsTheModuleAllowed`, `TestListen_AClaimWithoutARangesFieldIsSkipped`.

- *(ADR-026 amendment A2, accepted)* An installed workflow MAY declare a result: the member
  `content/listen-result.json` of its package, a JSON object `{"template": T, "output": F}` with no other field,
  F a path inside the last step's folder; a declaration that does not read MUST be refused (`workflow.package`).
  After a run that succeeded, the listener MUST read F from the last step's recorded outputs, and only if its
  bytes still hash to the recorded output and hold one JSON object, MUST say one claim of template T about the
  claim that started the run, with that object's fields, through `Say` (template ceiling, trust and allowed
  packages apply as for any say), and the run's `listen-ran` MUST name it in the field `result` when its template
  declares that field. A run that failed MUST say no result. When there is no result for another reason (F
  missing or changed, not an object, the say refused), the run MUST stay recorded as it ended, MUST NOT be
  retried, and its `listen-ran` MUST say why in the field `result-note` when its template declares it; the
  pass's line MUST say why (`resultError`) in any case. A rule whose `on` names the result template its own
  workflow declares (by name or predicate) MUST NOT count, and `listen rules` MUST list it with why; a rule on a
  result running another workflow or an action counts as any rule.

> **Checked by:** `TestListen_OffUntilConfigured`, `TestListen_AMatchRunsTheWorkflowWithTheHoleFilled`,
> `TestListen_EachMatchRunsOnce`, `TestListen_TheFirstRunOfAnOriginIsOrderedAcrossWriters`,
> `TestListen_OnFieldAndOnSignerNarrowTheMatch`, `TestListen_OnAboutSignerMatchesAnswersOnWhatTheKeySaid`,
> `TestListen_OnAboutSignerNeedsATrustedClaimItIsAbout`,
> `TestListen_OnAboutSignerByKeyIDAndWithOnSigner`, `TestListen_OnAboutSignerTakesTheThreadAsTheProjectionNamesIt`,
> `TestListen_OnAboutFieldMatchesPostsOnTheThreadsOfAnArea`, `TestListen_OnAboutFieldNeedsATrustedClaimItIsAbout`,
> `TestListen_OnAboutFieldWithOnAboutSignerAndNotSignerAlone`,
> `TestListen_AnUntrustedRuleDoesNothing`,
> `TestListen_ReplacedOffAndUnreadableRules`, `TestListen_AFailedRunIsReportedAndNotRetried`,
> `TestListen_ARenumberedRegistryRunsNothing`, `TestListen_ItsOwnLinksRunNothing`,
> `TestListen_ASourceThatJoinedRunsNothingOfItsPast`, `TestListen_TheRuleTemplateComesFromAPackage`,
> `TestListen_StartsAtTheBeginning`, `TestListen_FromTheBeginningAJoinedSourcesPastRunsOnce`,
> `TestListen_ARuleTemplateWithoutTheFieldsGivesNoRules`, `TestListen_ACatchUpRunsOnlyTheNewRule`,
> `TestListen_AClaimDuringACatchUpReachesTheOldRules`,
> `TestListen_ARuleRunsAModulesAction`, `TestListen_AFailedActionIsNotRetried`,
> `TestListen_TwoRulesMakeOneCallForAClaim`,
> `TestListen_ALaterRuleWithTheSameCallIsSkippedOnReRead`,
> `TestListen_AnActionRuleNeedsTheModuleAllowed`, `TestModule_AnActionNeedsAPlainNameAndRun`,
> `TestListen_AnActionNeedsAListenRanThatCanLinkIt`, `TestListen_TwoListenersCallAnActionOnce`,
> `TestListen_AnActionsUnknownAnswerFails`, `TestListen_AWorkflowRuleNeedsAHole`,
> `TestListen_TheShippedListenPackageServesBothKinds`, `examples/13-listen`,
> `TestListen_ASucceededRunSaysItsResult`, `TestListen_AFailedRunSaysNoResult`,
> `TestListen_AMissingResultIsSaidInListenRan`, `TestListen_ARuleOnItsOwnWorkflowsResultDoesNotCount`,
> `TestListen_ARuleOnAResultRuns`,
> `TestListen_AClaimRunsARealWorkflow` and `TestListen_ARealRunSaysItsResult` (`-tags docker`).

### 12.8 Who signs here: the identity verb *(optional)*

The verb `identity` answers who this checkout signs as, or a key of its keyring (§8.7), with its name, the
trust tier its keys are in and both of its keys, each fact checked when asked. It is
the Go API `Cockpit.Identity`, the command `cockpit identity [--as NAME] [--json]`, the MCP tool
`cockpit_identity` and serve's method `identity`, one implementation (§6).

- It MUST be off unless `verbs.identity` is `true`: the command line, the Go API and serve MUST refuse it with
  `verb.disabled`, and MCP MUST NOT offer the tool. It reads only: it MUST sign nothing, write nothing and keep
  nothing, and every call MUST read the key files again and check the trust tiers again (their files through the
  stamp-checked read every reader shares), so a change shows at the next call.
- Without `as` it answers the checkout's own identity (`session_id`, `nekton_key` as the claims key,
  `plankton_key` as the fotons key); with `as` the keyring's `<as>-claims.key` and `<as>.key`. A name that is
  not a key name, or `as` where no keyring is configured, MUST be refused with `identity.as`. Over serve and MCP
  an empty `as` is the connection's own (`initialize`'s `as`, `mcp --as`).
- For each key it MUST give its role (`claims`, `fotons`), its path and the `.pub` beside it, its key id read
  from the key, whether it is encrypted (from the file alone), the tier and the tier file holding it and the
  name that file gives it (its file name without `.pub`, the signer's name a reader's view shows), and these
  facts, each `{fact, ok, why}`: `key` (the file is a signing key; its public half is read without a
  passphrase, an encrypted key's too), `public` (the `.pub` beside it is its public half), `tier` (a configured
  tier holds it) and `name` (that tier file is `<name>-claims.pub` for the claims key, `<name>.pub` for the
  fotons key). For the identity it MUST give `configured` (an identity is configured; a checkout without
  `.kton/local/identity.json` is answered, not refused, with no keys) and `one-tier` (both keys are in one tier,
  then `tier`).
- The fact words are a fixed set, `configured`, `one-tier`, `key`, `public`, `tier`, `name` (Go `IdentityFacts`), and
  every answer MUST carry exactly these, the identity's two and each key's four, in that order: a frontend maps
  them to its own words, so a word MUST NOT be renamed or reused for another check (a new check is a new word).
  A fact that does not hold MUST say in `why` what was found and what to do about it (run `cockpit keygen`, copy
  the `.pub` into a tier folder, rename the tier file, …).
  A `why` MUST NOT say where a file is: a key is named by its file name, a tier file relative to the
  repository; the paths are in `path`, the `.pub`'s path and the tier file's (a window shows `why` to people).
- `verified` MUST be true only when every fact holds, the identity's and both keys'; each key carries its own
  `verified` too. A fact that does not hold is an answer with its `why`, not a refusal; the command line then
  exits 3 after printing it, as `doctor` does for a step left.
- It decides nothing beyond applying the configuration: a key's public half is the kernel's
  (`kton.dev/plankton/keys`), its tier is the tier file holding it. `say --as` and `doctor --json` check a key
  by the same function (`CheckKey`). `version --json` lists the feature `identity`.

> **Checked by:** `TestIdentity_IsOffUntilConfiguredAndVerifiesTheCheckoutsOwn`, `TestIdentity_AKeyInNoTierIsNotVerified`,
> `TestIdentity_AMismatchedPublicHalfIsNotVerified`, `TestIdentity_AnEncryptedKeyNeedsNoPassphrase`,
> `TestIdentity_AsNamesAKeyOfTheKeyring`, `TestIdentity_ACheckoutWithoutAnIdentityIsNotVerified`,
> `TestIdentity_TheCommandLineServeAndMCPAnswerAlike`, `TestIdentity_TheFactWordsAreAFixedSet`,
> `TestIdentity_AWhyNamesFilesWithoutTheirDirectories`,
> `TestVersion_TheJSONListsTheFeatures`.

### 12.9 Sessions: the session module *(optional)*

The module `session` (`cockpit/sessionmod`, [ADR-033](../docs/decisions/adr-033-modules-chosen-at-build-time.md)
section 1.4) keeps named sessions on one machine: each a program running in a folder in its own tmux session, with
one owner at a time, and wakes kept while the session is busy, held or watched. It speaks the program's hook
protocol through an `Adapter`; the command line uses Claude Code's (`ClaudeAdapter`). It signs, says and
publishes nothing, and knows no order: the text a rule's wake types is the instance's own configuration. A
session's lane it reads from signed lane@1 claims, only where its configuration says so (**Lanes**, below).
"Session" here is this module's word; ADR-019's withdrawn idea of a session as a signing actor is called an actor
(as [ADR-019](../docs/decisions/adr-019-sessions-as-actors.md) is amended).

- It MUST be a module that can be left out: the core MUST NOT import it (checked by
  `TestTheCoreDoesNotImportReferenceModules`); the build catalog lists it as the unit `session`, a package that
  registers a module and whose needs close over what it imports (checked by
  `TestCatalog_EveryUnitIsAPackageOfItsModuleAndItsNeedsClose`), and the `lanes` preset links it. A build that
  links it MUST list the feature
  `session.open` in `version --json` (checked by `TestTheLanesPresetSaysSessionOpen`), and the module MUST declare
  the features `session.take-refresh` and `session.take-conversation` among its features (checked by
  `TestTakeRefreshIsAFeature`, `TestTakeConversationIsAFeature`).
- **The instance.** Its state lives in a home folder, `--home` or else `$KTON_SESSION_HOME`, else
  `~/.local/state/kton-session`: `config.json` (the sessions, each a name, a folder, the program's session id and
  the ids it had before; `protected`; `look`; `tree`; `env`; `tmux`, the tmux server, default `kton-session`; `lanes` and `lanesTier`,
  below),
  and under `state/` the owner marker `<name>.json`, the kept wakes `<name>.pending` (one JSON line each) and their
  lock `<name>.pending.lock`, the lock `<name>.typing` a wake holds while it types, the deliveries `<name>.delivered`, the trace `<name>.opening` that `open` ended its program, the takes `takes.json`, the list a reader shows `list.json` and the sweep's log
  `sweep.log`. These are machine-local and unsigned. Its verbs and its hook MUST write nothing outside the home
  but the program's own files (the trust flag adopt sets, the program's transcript) and the window config
  `host-config` is run for (**The window's host config**, below) (checked by
  `TestTheVerbsWriteNothingOutsideTheSessionHome`).
- **Adopt and start.** `session adopt <name> <dir> [id]` MUST refuse a name that is not plain (letters, digits,
  `_`, `-`) with `session.name` (checked by `TestPlainNamesAndFlatWakes`); without an id it MUST take the folder's
  newest conversation (checked by `TestStartRefusesUnknownConversationsAndUntrusted`). It MUST make the folder
  trusted in the program's own settings, keeping everything else there, and MUST refuse a folder that cannot be
  trusted with `session.untrusted` and not adopt it (checked by `TestAdoptTrustsTheFolder`). `adopt --hooks` MUST
  write the hook settings into the session's folder, and MUST refuse a `.claude/settings.local.json` that exists,
  leaving it as it was and carrying the settings to add by hand (checked by
  `TestAdoptHooksRefusesAnExistingSettingsFile`). `session start` MUST refuse a
  folder that has conversations the session does not know (`session.conversations`), a folder the program would ask
  to trust (`session.untrusted`) and a session that runs already (`session.running`) (checked by
  `TestStartRefusesUnknownConversationsAndUntrusted`, `TestStartWakeArrives`). `session attach` and `session who`
  MUST refuse a name the instance does not have with `session.unknown` (checked by `TestAttachArgv`,
  `TestReadOnlyReaderShowsTheHostsList`). The program MUST run with the home's `env` in tmux, and `open` MUST hand
  that env to the window (checked by `TestTheHomesEnvGoesToTheSession`); where the home's env sets `HOME`, the
  adapter MUST look for the program's transcript under it (checked by `TestReview655_AHomesHOMEIsWhereTheAdapterLooks`).
  `session fresh` MUST start it over with a new program session id and keep the old one in `previous` (checked by
  `TestFreshKeepsOldID`).
- **Config.** `session config [<key> [<value>|--unset]]` MUST read and set `config.json`'s settings, so that no
  setup step edits the file by hand (MH 18.12.): without a key it prints every setting, with a key its value as JSON,
  with a value it sets it. A key is a path of the JSON names the module reads (`tmux`, `look`, `lanes`, `lanesTier`,
  `protected`, `env`, `env.<name>`, `tree`, `tree.<field>`), and of a session only `sessions.<name>.args`, of a
  session the home has (`session.unknown` otherwise); its folder and ids stay adopt's, start's and fresh's and MUST
  be refused. A key the module does not read MUST be refused naming the keys there are, and a value that does not
  decode into the setting's type MUST be refused, both before anything is written; a text setting takes the value
  as written (checked by `TestSessionConfigSetsAndPrintsEachTextKey`, `TestSessionConfigTakesListsAndObjectsAsJSON`,
  `TestSessionConfigRefusesAnUnknownKey`, `TestSessionConfigRefusesAWrongType`,
  `TestSessionConfigKeepsSessionsToTheModule`). It MUST write the file atomically and keep the other keys, their
  order and keys the build does not know as they were, and MUST create the file in a fresh home (checked by
  `TestSessionConfigKeepsTheOtherKeys`, `TestSessionConfigInAFreshHome`); what it sets MUST be what the module then
  reads (checked by `TestSessionConfigRoundTripsThroughTheLoader`).
- **Wake.** When the session's program does not run, `session wake <name> <text>` MUST start it first, also a
  session a person stopped, and type the wake once its `SessionStart` hook has written the marker (checked by
  `TestAWakeStartsAStoppedSession`); when that start is refused, the wake MUST be kept and answered
  `queued: could not start: …` (checked by `TestAWindowNeverStartsASession`). It MUST type the text, flattened to
  one line, only into a session that runs
  idle in tmux at an empty prompt, also one a terminal is attached to, and answer `arrived` only when the text shows in the program's transcript (the
  path its hook reported); otherwise the wake MUST be kept for the session's next turn and the answer says why
  (`queued: …`) (checked by `TestStartWakeArrives`, `TestPlainNamesAndFlatWakes`, `TestWakeNotArrivedIsKept`,
  `TestArrivalUsesTheProgramsTranscript`). It MUST type into a session a terminal is attached to when its program shows an empty input line with no turn
  running (the readiness `handover` waits for: a closed editor window keeps its terminal attached), and MUST NOT
  type into one with typed input in its input line, which keeps the wake for the person's turn, nor into one a panel
  holds, one with no pane, one in a turn (a turn the screen shows counts before its hook marked it; a busy marker
  with an idle, empty prompt on screen does not), or one at a dialog a person must answer, and into a dialog it MUST
  press nothing (checked by `TestWakeTypesIntoAnAttachedSessionAtAnEmptyPrompt`,
  `TestWakeKeptWhileAttachedWithTypedInput`, `TestWakeKeptWhileAttachedInATurn`, `TestWakeKeptWhenPanelOrNoPane`,
  `TestBusyKeepsWakeUntilTurnOrFlush`, `TestWorkingScreenIsBusy`, `TestStaleBusyIsNotBusy`,
  `TestDialogGetsNothingTypedOrPressed`, `TestRetryPressesNothingIntoADialog`). Ghost text is not input: what the
  program draws dim or grey in its input line (Claude Code's placeholder, its suggested next prompt, a completion
  after typed text), also cut at the last column of a terminal narrower than it, MUST NOT count as typed, so a prompt
  showing only ghost text is an empty input line and a wake into an attached idle session at it is typed; text in
  normal intensity there is typed and keeps the wake, also with a ghost completion after it, in a colour, or a
  pasted text's placeholder (checked by `TestColourNumbersAreNotReadAsGhost`,
  `TestAPastedTextPlaceholderIsTypedInput`, `TestTheRealCapturesReadAsAnEmptyInputLine`, `TestWakeTypesIntoAnAttachedSessionWhoseSuggestionReachesTheEdge`,
  `TestGhostTextIsNotTypedInput`, `TestWakeTypesIntoAnAttachedSessionShowingASuggestion`,
  `TestWakeKeptWhileAttachedWithTypedTextAndAGhostCompletion`).
  Two wakes MUST NOT type at once; a lock older than two minutes is taken over (checked by `TestOneWakeTypesAtATime`). A retry MUST NOT press Escape
  into a turn that started meanwhile; text left in the input line gets one Enter, is never typed twice, and is kept
  as not sent when it still does not go (checked by `TestRetryNeverInterruptsATurn`, `TestUnsentTextGetsOneEnter`,
  `TestStillUnsentIsKeptNotRetyped`).
- **Flush.** `session flush` MUST deliver the kept wakes as one, only to a session that runs idle, a terminal attached
  or not (the wake's rule above decides whether it is typed), and
  is not held by a take; a stopped session MUST keep them for its next start (a flush, and so a rule's wake, never
  starts a session a person stopped; only `session wake` does), and a flush that fails MUST keep them again (checked by `TestBusyKeepsWakeUntilTurnOrFlush`,
  `TestFlushKeepsForStopped`, `TestFlushKeepsWakesOnError`, `TestTakeHoldsBelowAndRelease`). A flush typed into a
  turn that starts without visible arrival MUST be recorded as delivered, typed and unconfirmed, not kept again
  (checked by `TestFlushRecordsTypedUnconfirmed`).
- **Kept wakes are never lost.** Every write of a session's kept wakes MUST hold its lock `<name>.pending.lock`
  (an exclusive `flock`, so it holds between processes and within one): keeping a wake (a wake, a rule's look, a
  flush keeping them again), taking them (a flush, the hook's hand-over) and rewriting them (a call that joins a
  rule's look). The lock is held only for the file's own work, never while a wake types. A wake kept while another
  path takes or rewrites the kept wakes MUST be among what is taken or stay kept (checked by
  `TestKeptWakesAreNotLostToATake`, `TestKeptWakesAreNotLostToSetAbout`), and MUST wait for the lock another
  process holds (checked by `TestAKeptWakeWaitsForAnotherProcesssLock`). A flush MUST deliver what its take
  removed, so a wake kept while it waits for the prompt goes with it (checked by
  `TestAWakeKeptWhileAFlushSettlesIsDeliveredWithIt`). Only on unix machines: elsewhere the module builds and the
  lock does nothing.
- **Stop.** `session stop` MUST refuse a protected session (`session.protected`, as `fresh` does), one in a turn
  (`session.busy`) and one with typed input (`session.input`), and MUST leave running a program that asks whether to
  stop background tasks (`session.tasks`) (checked by `TestStopRefusesAndStops`, `TestStopLeavesBackgroundTasks`).
- **The hook.** `session hook` reads the program's hook event on stdin. It MUST NOT fail the program's turn:
  whatever goes wrong, it ends 0, says why on stderr and prints nothing on stdout (checked by
  `TestTheHookNeverFailsTheTurn`). For a
  session the instance does not know it MUST do nothing. `SessionStart` and `UserPromptSubmit` MUST write the owner
  marker for this process; a second live owner MUST get a warning naming both processes, this one first, and the
  marker MUST stay, except that a panel opening a session that runs in the terminal ends the terminal side and owns
  it (checked by `TestHookConflictAndUnknown`, `TestPanelTakesBack`). The wakes kept for the session MUST be handed
  over as the hook's context at the first `UserPromptSubmit`, once (a turn starts with it) (checked by
  `TestAStartOutsideTmuxKeepsTheWakeForItsFirstPrompt`, `TestBusyKeepsWakeUntilTurnOrFlush`). `SessionStart` MUST
  NOT hand them over as context, since that starts no turn: for a session that runs in a tmux pane it MUST start
  `session flush <name> --settle` in the background, which types them as one once the program shows an empty prompt
  with no turn running (the readiness `handover` waits for), recorded as delivered, typed; when no such prompt comes
  within 10 seconds they MUST stay kept, untouched, and `session list` shows them waiting; a session outside tmux
  keeps them for its first prompt (checked by `TestAWakeKeptDuringATakeIsTypedOnceTheRestartedPromptIsDrawn`,
  `TestAWakeAtARestartThatNeverSettlesStaysKept`, `TestAStartOutsideTmuxKeepsTheWakeForItsFirstPrompt`,
  `TestTheFlushSettleCommandWaitsForThePrompt`). `Stop` and `StopFailure` from the process the
  marker names MUST mark the session idle and, when wakes that wait for a turn are kept, start a flush in the
  background; a wake typed that did not arrive MUST NOT be typed again from a `Stop`, and goes as context at the
  next prompt (checked by `TestStopHookFlushesKept`,
  `TestATurnEndingOnAnAPIErrorFreesTheSession`, `TestNotArrivedIsNotRetypedEachTurn`). A panel's `SessionEnd` MUST
  remove its marker and, for a session with a turn in it, run `session handover <name> --wait-pid <the panel's pid>`
  in the background (checked by `TestAPanelsSessionEndHandsBackWithItsPid`). The hook
  settings `adopt
  --hooks` writes MUST ask for `StopFailure` (checked by `TestATurnEndingOnAnAPIErrorFreesTheSession`). tmux's detach
  hook MUST pass paths with `$`, `"` and `` ` `` unchanged, and a path with a single quote gets no hook (checked by
  `TestDetachHookQuoting`).
- **Open and hand back.** `session open <name>` MUST hand the session's conversation to a window: it ends the tmux
  side at a clean point and answers the folder, the id and the command line that resumes the conversation, with the
  home's env; it MUST refuse a session in a turn or with typed input, one a person has in a terminal
  (`session.attached`), one a panel holds (`session.held`) and one with no program session id (`session.noid`); a
  protected session can be opened. `session handover` MUST continue it in tmux, and with `--wait-pid P` only after the
  process P has ended; it MUST return only once the resumed program shows an empty prompt with no turn running (the
  readiness `open` checks: a pane still drawing reads as typed input, a dimmed suggestion does not), or after at most
  10 seconds, still with success and a `session.notready` warning on stderr (checked
  by `TestHandoverWaitsForThePanelsProcess`,
  `TestOpenHandsTheConversationToAWindow`, `TestOpenRefusesAttachedHeldAndNoID`, `TestOpenAnswersTheResumingCommand`,
  `TestHandoverReturnsOnceThePromptIsDrawn`, `TestHandoverWaitsBoundedForAProgramThatNeverSettles`,
  `TestHandoverDoesNotCountAnEmptyPromptUnderARunningTurnAsReady`, `TestHandoverSaysWhenTheProgramEndsAsItResumes`,
  `TestHandoverCommandPrintsTheNotReadyWarning`,
  `TestInputEmptyReadsTheDrawnPromptsSuggestionAsEmpty`).
- **In a window.** With `KTON_SESSION_NO_START` set (not `0`), the cockpit runs in a window: `start`, `fresh` and
  `handover` MUST refuse with `session.nostart` unless the host's tmux server is up, and then MUST start the session
  in that server; a refused fresh start MUST leave the session's id as it was; a wake there is kept for the host's
  next start (checked by `TestAWindowNeverStartsASession`, `TestAWindowHandsTheLaneBackWhileTheHostsServerRuns`,
  `TestReview654_AFreshStartInAWindowKeepsTheSessionsID`). A marker written there MUST record the container
  `KTON_SESSION_CONTAINER` names and that container's id, and none on the host or in an unnamed window; a panel's
  marker written on the host (without `KTON_SESSION_NO_START`) MUST record `host` (checked by
  `TestMarkerRecordsTheWindowContainer`, `TestMarkerRecordsTheContainerID`, `TestContainerIDFromMountinfo`,
  `TestMarkerRecordsAHostPanel`).
- **The action `session.wake`** (§12.7, ADR-026 amendment A1). The module MUST register it; a rule names the session
  in its hole, and the claim's value is not used. It MUST keep the instance's `look` line for that session and start
  one flush in the background, answering `queued` with the wake's id as `joined`; a call while that look is still
  kept MUST join it (the same id, nothing kept twice). It MUST fail for a rule with no session, an unknown session
  and an instance with no `look` line (checked by `TestRuleWakeJoinsAndQueues`, `TestWakeActionRegistered`).
- **Where a wake stands.** `session wakes [<id>]` MUST list each wake with an id as kept (with why and when) or
  delivered (when, and how: `typed`, `typed, unconfirmed` or `context`); a flush whose text did not arrive keeps it
  under its id; an id no session of the instance kept or delivered MUST be refused with `session.wake-unknown`
  (checked by `TestWakesTraceContext`, `TestWakesTraceTyped`, `TestWakesKeepIDWhenNotArrived`).
- **List.** `session list` and `session who` MUST give each session one state word, `stopped`, `held`, `prompt`,
  `attached`, `busy` or `idle`, with `waiting` and `wakes` (`N waiting`) when wakes are kept (checked by
  `TestListState`). `session list` prints a short table by default, the sessions that wait for a person first, then
  busy, running, held and stopped, each kind by name, every line within 80 columns and no control character of a
  name reaching the terminal; `--json` MUST be the list byte for byte as before the table, and `[]` for none (checked
  by `TestListTableShapeAndOrder`, `TestListTableOrderIsByKindFirst`, `TestListTableFits80Columns`,
  `TestListTableEmpty`, `TestListJSONUnchanged`, `TestCmdListTableByDefaultJSONWithFlag`). The table MUST show a
  running session a take holds (**Takes**, below), itself or through a node above it, as held, and as before once
  released; its state word in `--json` and `who` stays what the program does, and `session tree` names the take
  (checked by `TestListTableShowsATakenSessionAsHeld`). Where `status` (below) is `conversation` (the panel, or a
  take marked conversation, also with a terminal attached) the table MUST say `● conversation` in running's
  place in the order, and `● running · held` only where `status` is `held`. One word per state, the same as a pane
  and `status` say (ui-design 21.12.): `● running · waiting for you` (state `prompt`), `● running · busy`,
  `● running`, `● conversation`, `● running · held`, and `— stopped` for every session that does not run; the module
  cannot tell one never started from one that ran and stopped (List has only configured sessions, and the host's
  `state/list.json` keeps no conversation id), so the table MUST NOT say `not started`; attached stays its own
  column, and `--json` stays as it is (checked by `TestListTableSaysConversationWhereStatusIsConversation`,
  `TestListTableShapeAndOrder`, `TestListTableOrderIsByKindFirst`,
  `TestATakeMarkedConversationSaysConversationAPlainTakeHeld`). For a Sessions pane (MH 19.12.), `--json`, `who` and the
  host's `state/list.json` MUST also give each session `status`, one of `stopped`, `conversation` (a window's conversation
  view runs it: the panel, or a take marked conversation holds it, below; before held and before attached: its wakes
  are kept either way, and the pane must show the view), `held` (any other take holds it, a take or hold by a person;
  before attached: its wakes are kept),
  `attached`, `running` (in tmux, in a turn or at a dialog) or `idle`; `pending` counts its kept wakes; and `newest`,
  the `area`, `subject` and `thread` its newest kept wake's line carries, left out when there are no kept wakes or the
  line carries none of them. These fields are added: every existing field stays byte for byte (checked by
  `TestStatusIsTheWordAPaneRenders`, `TestListCarriesStatusPendingAndNewest`, `TestListTableShowsATakenSessionAsHeld`,
  `TestListJSONUnchanged`). `newest` MUST be filled from the matched claim's fields: `session.wake` keeps on its look
  the claim's `area`, `subject` and `thread`, each only when it is a string (a missing field, or a number, list or
  object, says nothing); a later call that joins the look MUST give it its own, so `newest` says what the latest
  call is about (a call without them leaves it out); and a flush that keeps the wakes again as one MUST keep the
  newest one's (checked by `TestWakeActionFieldsAreTheNewest`, `TestTwoWakesNewestIsTheSecond`,
  `TestWakeWithoutThemOmitsNewest`, `TestWakeIgnoresNonStringFields`, `TestAFlushThatKeepsAgainKeepsTheNewest`).
- **A lane whose conversation is open.** A wake to a session a panel holds MUST be kept, never typed, and counted in
  `pending`; the panel's next `UserPromptSubmit` MUST carry it as context, once (checked by
  `TestAWakeToAnOpenViewIsKeptAndGivenAtTheNextPromptOnce`). Closing the view (`SessionEnd`) MUST hand the session
  back to tmux with its conversation, and the wakes kept meanwhile MUST be typed once the resumed program shows its
  empty prompt (the `SessionStart` hook's `flush --settle`) (checked by
  `TestClosingTheViewHandsBackAndTypesTheKeptWakes`). A hand-back MUST NOT start the session beside a live view:
  `handover` waits up to 30 s for the process `--wait-pid` names and refuses with `session.held` while a live panel
  marker holds the session (checked by `TestHandoverNeverStartsBesideALiveView`).
- **A reader that cannot write the instance** (a window mounting it read-only) MUST answer `list` and `who` from
  the host's `state/list.json`, with `seen`, and without folder, conversation id, owner or pid; it MUST NOT write the
  list; a list the host has not written yet MUST answer no sessions (`[]`, exit 0; a person's machine with no
  session host has none), and one that cannot be read or is not JSON refuses with `session.listing`. The host MUST write the list after every
  hook event and every operation that changes it, so that a reader always finds a whole list (checked by
  `TestReadOnlyReaderShowsTheHostsList`, `TestWritableInstance`, `TestTwoWritersOneReader`).
- **serve** MUST offer `session/list`, `session/tree` and `session/wakes`, read only, on the serve process's own
  instance, as module methods, not core ones, with the JSON the commands print (checked by `TestServeMethods`).
- **The window's host config.** `session host-config [--home H] [--cockpit P] [--dir D] [--print]` MUST write the
  window config `.kton/local/host.json` of the kton checkout at or above D (the nearest folder with
  `.kton/cockpit.config.json`), mapping the workgroup package's host source `workgroup/sessions` to
  `P session list --json` and its acts `workgroup/start`, `workgroup/stop`, `workgroup/attach` to
  `P session start|stop|attach ${name}`, each as argv with `KTON_SESSION_HOME` = H in its env; P is the running
  cockpit unless named, H and a P with a path are written absolute. It MUST keep every other entry of the file, MUST
  NOT rewrite a file that already says so, MUST refuse a file that is not a JSON object (or whose `sources` or
  `actions` is not one) and a folder outside a kton checkout, writing nothing; `--print` prints the file and writes
  nothing. It needs no script: the window's acts need only the cockpit, the extension, git and tmux (checked by
  `TestHostConfig_WritesTheWorkgroupLines`, `TestHostConfig_KeepsForeignEntries`,
  `TestHostConfig_SecondRunChangesNothing`, `TestHostConfig_PathsWithSpaces`, `TestHostConfig_Refuses`,
  `TestHostConfig_TheMappedLinesRun`).
- **The control tree.** `session tree` MUST print the root first, parents before their children in the
  configuration's order, and the sessions no node names under the root; without a `tree` the root `local` and the
  sessions; a session node MUST carry the folder `open` answers, a group none; `attrs` pass through as given. Every
  bad node MUST be ignored and listed in `problems` with its reason, and the rest MUST stand (checked by
  `TestTreeShape`, `TestTreeWithoutConfigIsRootAndSessions`, `TestTreeProblems`,
  `TestTreeSessionNodesCarryTheirFolder`).
- **Takes.** `session take <node>` MUST hold the node and everything below it; a node already held, itself or
  through one above, stays under that take, and takes below MUST merge into the new one; an unknown node MUST be
  refused with `session.node-unknown`. While held, a flush MUST keep the wakes of the sessions below. `session
  release <node>` MUST refuse a node not held or held through another (`session.not-held`), and MUST hand each
  session free again its kept wakes as one look, flushed in the background. A take whose node left the tree holds
  nothing, is listed in `problems` and stays on disk until released (checked by `TestTakeHoldsBelowAndRelease`,
  `TestTakeOfAGoneNode`).
- **The take of a conversation view** (MH 21.12.: open in a conversation is its own state, not a hold). `session take
  <node> --conversation` MUST record `"conversation": true` on the take it makes, and on a take of exactly that node
  by the same person that it answers; a take that covers the node and is another person's, or one of a node above,
  MUST be answered as it is, unmarked; a group node MUST be refused with `session.not-session`, nothing taken. A
  refresh MUST keep the mark, and `--refresh --conversation` by the take's owner MUST set it (`session.not-session` on
  a group, the take unchanged). A running session a marked take holds MUST have `status` `conversation`, also with a
  terminal attached, and one any other take holds `held`, in `--json`, `who` and the table (checked by
  `TestATakeMarkedConversationSaysConversationAPlainTakeHeld`, `TestStatusIsTheWordAPaneRenders`). The status order
  MUST put a marked take first, before stopped (MH/bb3 21.12.: Open conversation ends the lane's tmux pane before its
  view runs, and the row must not say stopped meanwhile): a session a marked take holds MUST say `conversation` also
  while it does not run, in `--json`, `who`, the host's `state/list.json` and the table (`● conversation`,
  not `— stopped`), from the take until its release or lapse (the sweep's release); then, as one a plain take
  holds and a panel's marker without a take whose pid is gone (a stale view the sweep hands back), a session that does
  not run MUST say `stopped` (checked by `TestAMarkedTakeSaysConversationBeforeTheViewRuns`,
  `TestAPanelWithoutATakeAndADeadPidIsStopped`, `TestStatusIsTheWordAPaneRenders`,
  `TestListTableSaysConversationWhereStatusIsConversation`).
- **Refreshed takes and the sweep.** `session take <node> --refresh [--ttl S]` MUST set the take's `refreshedAt` and
  `ttl` (default 90 s; without `--ttl` the take keeps its own), only on a take of exactly that node held by the
  same person (`session.not-held`, `session.take-other`), and MUST refuse a negative TTL (`session.ttl`), a refused
  refresh changing nothing (checked by `TestRefreshSetsRefreshedAtAndTTL`, `TestRefreshRefusesNotHeldAndAnotherOwner`,
  `TestRefreshTake_RefusesANegativeTTL`). `session sweep` MUST release a refreshed take not refreshed within its TTL:
  end the window's process of each session below it in its container, remove its marker, release the take and hand
  back to host tmux only the sessions whose window process it ended, with one line in `state/sweep.log` (checked by
  `TestSweepEndsReleasesAndHandsBack`, `TestSweepHandsBackOnlyTheWindowsSessions`, `TestSweepContainerGoneIsGone`,
  `TestSweepEndsALapsedConversationTakeInAContainer`). It MUST also hand back a session whose running program `session open` ended
  and that no program has run since, so that a window closed before its view started does not leave the lane stopped;
  `open` MUST leave that trace before it ends the program, and a start, a view's or terminal's `SessionStart`, a turn that starts and
  `session stop` MUST remove it, so that a session stopped before `open`, or by a person after it, stays stopped
  (checked by `TestSweepHandsBackALaneOpenedForAWindowThatNeverShowedIt`, `TestSweepLeavesAStoppedLaneStoppedAfterOpen`,
  `TestTheTraceOfOpenGoesWhenTheSessionRunsAndWhenOpenIsRefused`, `TestOpenLeavesItsTraceBeforeItEndsTheProgram`,
  `TestSweepLeavesALaneWhoseViewWasSeenToItsMarker`, `TestATurnRemovesTheTraceOfAnOpenThatWasKilled`). A window on the host records no container: a panel process of
  this machine that resumes the session's conversation MUST be ended there, and with a `host` marker a pid that is
  gone or another process's MUST count as gone, never signalled; the take is released and the session handed back
  as above (checked by `TestSweepEndsAHostViewOfALapsedConversationTake`, `TestSweepHostViewAlreadyGone`,
  `TestSweepHostViewOfAnotherSession`). It
  MUST leave held a take never refreshed, a fresh one, one whose window process has no container nor `host` recorded
  and is not found live on this machine, one whose
  process cannot be ended, and one where docker cannot tell whether the container was recreated; a container recreated
  under the same name MUST NOT have its process signalled (checked by `TestSweepLeavesATakeNeverRefreshed`,
  `TestSweepLeavesAFreshTake`, `TestSweepSkipsAPanelWithoutContainer`,
  `TestSweep_AProcessThatCannotBeEndedLeavesTheTakeHeld`, `TestSweepAnInspectThatFailsLeavesTheTakeHeld`,
  `TestSweepRecreatedContainer`). `session take <node> --ttl S` without `--refresh` MUST start that lease with the
  take, and a refresh by its owner extends it; a take with `--ttl 300` lapses only after 300 s without a refresh, and
  then the sweep ends the view's process, hands the session back and its kept wakes are typed once settled (checked
  by `TestATakeWithTTL300LapsesIntoAHandback`); `--ttl` on a node held through a take above answers that take as it
  is, unrefreshed (checked by `TestTakeTTLUnderATakeAboveAnswersThatTakeUnrefreshed`). The sweep MUST also hand back a session whose panel marker records a
  container and whose process is gone there (no `SessionEnd`: killed, or its window removed), when no take holds it:
  the marker goes, `handover` resumes it in tmux and the kept wakes are typed once settled; a panel whose process
  still runs, one with neither a container nor `host` recorded and one a take holds MUST be left as they are; a
  `host` marker's process is gone when no process of this machine has its pid or another one has it; `--json`
  lists these as `gone` (checked by `TestTheSweepHandsBackAViewWhoseProcessIsGone`, `TestSweepGoneHandsBackAHostView`). The sweep MUST also type the kept wakes of each
  session that is ready for them, through `flush` (typed under the typing lock and recorded as delivered): one that
  runs in its tmux pane as the terminal's, no take holds and no panel owns, with a kept wake that waits for a turn,
  no dialog, no turn running and an empty input line, a terminal attached or not; a session not ready MUST keep its
  wakes untouched. Nothing flushes when a person clears a half-typed input line or detaches, so a wake kept at their
  typed input waited for ever before. `--json` lists the sessions it typed to as `delivered` (checked by
  `TestTheSweepTypesAWakeKeptAtTypedInputOnceTheInputIsEmpty`, `TestTheSweepTypesAKeptWakeToADetachedIdleSession`,
  `TestTheSweepKeepsWakesOfASessionNotReady`). Where the sweep (ending a view, or finding one gone) or a
  `SessionEnd` hook removes a marker, it MUST remove only the marker it acted on (the same owner, pid and container,
  read again just before it goes): the view's own `SessionEnd` may hand the session back to tmux while the sweep waits
  for the view to end, and the terminal marker its `SessionStart` writes MUST stay. A handover the sweep finds refused
  because the session runs in its tmux pane already, with no live panel owning it, MUST count as handed back, not as
  an error. A session that runs in its tmux pane with no marker, its pane's process this session's program (its
  command line names the session's id, not a panel) and its tmux session older than 60 s, MUST get its terminal marker
  back from the sweep when a kept wake waits for a turn (linked into place, never replacing a marker written
  meanwhile), and its wakes are then typed as above (checked by
  `TestTheSweepKeepsTheTerminalMarkerAHandoverWroteWhileTheViewEnded`,
  `TestTheSweepCountsAViewGoneIntoTmuxAsHandedBack`, `TestSweepRestoresAMissingTerminalMarker`,
  `TestMarkersAreRemovedAndRestoredOnlyAsRead`, `TestHandBackCountsOnlyALaneInTmux`). The sweep MUST also release a
  take marked conversation that holds nothing any more, refreshed or not (rc2 FAULT 5.9, ui-dryrun bb7: a window took
  its lane with `--conversation` and no TTL, its view's `SessionEnd` handed the lane back to tmux, the window's release
  never ran, and the lane said conversation and kept every wake for ever; closing the window must never keep a lane
  held): when the take was made or last refreshed more than 60 s ago (never during the switch from tmux to the view),
  its session has no panel marker, and it runs in its own tmux pane with a live terminal marker. It is released as
  `session release` does (the kept wakes flushed as one, and typed by the same pass when the session is ready), logged
  to `state/sweep.log` with its `why`, and listed in `--json` as `heldNothing`. A take not marked conversation, one
  within the 60 s, one whose session a panel marker names, and one whose session has no live terminal marker, runs
  outside tmux or has no pane up MUST be left held (checked by `TestSweepReleasesAnEmptyConversationTake`,
  `TestSweepKeepsAConversationTake`). In a window the sweep MUST be refused with
  `session.sweep-window` (checked by `TestSweepRefusedInAWindow`).
- **After a listener's pass** (§12.7) the module MUST register the sweep with a result (`listenmod.AfterPassResult`)
  as `session.sweep`, every 30 s, so that the pass line says `released N, left held M` (and `, views gone G, handed
  back B` when it found a view gone, `, released a conversation take that held nothing: <nodes>` when it released
  one, `, delivered kept wakes to <names>` when it typed kept wakes); the listener runs it at most
  once per that interval (checked by `TestSweepIsRegisteredWithItsResultEvery30s`, `TestSweepIsRegisteredAfterAPass`,
  `TestAfterPassSweepResultText`, `TestListen_AfterPassRunsAfterAPassAtMostOncePerEvery`). It MUST sweep the home
  `$KTON_SESSION_HOME` names, else `~/.local/state/kton-session`, and a home that does not exist MUST be swept as
  nothing, without creating it (checked by `TestAfterPassSweepReleasesAnExpiredTake`,
  `TestHostSweepWithoutASessionHomeCreatesNothing`). A sweep that fails, or one that leaves an expired take held,
  MUST be reported as the pass's error, with the counts and why; it never panics, keeps a fresh take, and in a window
  does nothing (checked by `TestAfterPassSweepReportsTheSweepsError`, `TestAfterPassSweepReportsATakeLeftHeld`,
  `TestAfterPassSweepNeverPanics`, `TestAfterPassSweepKeepsAFreshTake`, `TestAfterPassSweepDoesNothingInAWindow`).

- **Lanes** ([ADR-035](../docs/decisions/adr-035-lanes-and-decisions-are-neutral-packages-over-threads.md)
  section 2). Without `lanes` in `config.json` the module MUST ask nothing and run every session from
  `config.json` alone (checked by `TestLane_NoPointerAsksNothing`). `lanes` names the repository (relative: the
  home's) whose lane@1 claims say each session's lane, and `lanesTier` the lead's tier in that repository's trust
  configuration. Only claims a key of the lead tier signed count: start, wake and fresh MUST read the
  session's current claim at every call through lane@1's `lane` query with `$SESSION` and `$TIER` bound, so a claim
  another trusted tier signed MUST be ignored, and a session no lead-tier claim names MUST run from `config.json`
  (checked by `TestLane_NoClaimRunsFromConfig`, `TestLane_OnlyTheLeadTierCounts`,
  `TestLane_SignedClaimsInARepository`); a claim no key of the trust tiers verifies is not read (checked by
  `TestLane_SignedClaimsInARepository`). The module MUST ask lane@1's queries qualified by its package, `lane/lane`
  and `lane/lanes` (§8.1's `<package>/<name>`), so another admitted package bringing a query of the same plain name
  neither makes them ambiguous nor is read in their place; where the cockpit offers a query under its plain name
  alone (no other source brings it), the plain name's answer counts only when it came from package `lane` (checked
  by `TestLane_QueriesAskedByPackage`; the fake reader of the other lane tests knows only the qualified
  names). The claim gives the session's key, branch, rules scope, areas (split at
  commas, spaces ignored) and state (checked by `TestLane_ClaimCounts`, `TestLane_SplitAreas`). `start` and `fresh`
  MUST refuse a folder that is not on the claim's branch with `session.branch` and MUST NOT check it out; a wake
  that has to start such a session keeps the wake (checked by `TestLane_BranchDisagrees`). For a closed lane,
  start, wake, a rule's wake and fresh MUST refuse with `session.closed`, and a running session is not stopped
  (checked by `TestLane_Closed`, `TestLane_SignedClaimsInARepository`). Start, wake and fresh MUST refuse with
  `session.lane`, never falling back to `config.json`, when the claims cannot be read (the repository's cockpit
  refuses the query, as a build without the index module does, or `COCKPIT_REPO_DIR` names another repository),
  when two current claims name the session (the module does not pick), and when `lanes` is set without
  `lanesTier`: ADR-035 fixes no lead tier, so the module does not guess one and asks nothing; a wake refused for
  unreadable claims is not kept (checked by `TestLane_UnreadableRefuses`, `TestLane_WithoutTheIndexModuleRefuses`,
  `TestLane_TwoClaimsRefuse`, `TestLane_MissingTierRefuses`). A claim whose key is not the key the session's folder
  signs claims with (the claims key its `.kton/local/identity.json` names, `<name>-claims.pub`, not the records
  key), or a folder whose identity cannot be read, MUST be reported and never
  refused: start goes ahead with the warning `session.key: <name>: …; started anyway`, `session list`
  marks the session `⚠ key` with a line below the table saying why, and `session lanes` reports it (checked by
  `TestLane_KeyMismatchReported`, `TestLane_SignedClaimsInARepository`). `session lanes` MUST list each session with
  where its lane comes from (`claim`, `config.json` or `refused`), its claim, the branch its folder is on and the key
  it signs as, and in `problems`: each claim another tier signed (`signed by tier X, not the lead tier Y: ignored`,
  also under the session's `ignored`), a session no lead-tier claim names, a closed lane, a branch or key the folder
  does not match, areas the tree node gives otherwise (the claim's count), a claim naming a session `config.json`
  does not have, two current claims, and claims that cannot be read or a missing `lanesTier` (checked by
  `TestLane_NoClaimRunsFromConfig`, `TestLane_ClaimCounts`, `TestLane_OnlyTheLeadTierCounts`,
  `TestLane_BranchDisagrees`, `TestLane_Closed`, `TestLane_KeyMismatchReported`, `TestLane_ConfigDisagrees`,
  `TestLane_TwoClaimsRefuse`, `TestLane_UnreadableRefuses`, `TestLane_MissingTierRefuses`,
  `TestLane_SignedClaimsInARepository`). `TestLane_SignedClaimsInARepository` runs with `-tags docker`, over the
  shipped lane@1 and real signed claims.
- **Other machines** (MH 22.12.: a person's own machine shows and opens the lanes of every machine; feature word
  `session.machines` in `version --json`, checked by `TestMachinesIsAFeature`). The machines are the instance's:
  `config.json` `machines`, a list of `{name, ssh, cockpit, home}` (the ssh host as the person's own ssh reaches it,
  the cockpit there, default `cockpit`, and the session home there, default the one that cockpit finds), set by
  `session machine add <name> --ssh <host> [--cockpit P] [--home H]`, `session machine remove <name>` and listed by
  `session machine list [--json]` on the instance of `KTON_SESSION_HOME`; `add` of a name it has MUST change it in
  place, keeping the order, and MUST refuse a bad name, `local` or this machine's own name, and an ssh host that is
  empty, starts with `-` or holds a blank or quote, and a `--cockpit` that starts with `-` (ssh reads options after
  its host too); every other key of the file stays (checked by `TestMachineConfigAddRemoveList`,
  `TestAMachinesCockpitIsNeverAnSSHOption`). `session list --json --machines [--timeout S]` MUST answer
  `{"machines": […], "problems": […]}`: one group per machine, this machine's first (`machine`: `tree.machine`, else
  the host name; `local: true`), then each configured machine's in config order (`dest`: its ssh host; `stale`),
  each with `asOf` (RFC 3339, UTC) and `sessions`, the rows as that machine's `session list --json` gives them,
  unchanged (`dir` is the folder there); the module MUST ask the machines in parallel, each by
  `ssh -o BatchMode=yes <host> [env KTON_SESSION_HOME=<home>] <cockpit> session list --json`, each word quoted for a
  POSIX shell, for at most S seconds (default 15). A machine that fails, answers no list of objects or runs out of
  time MUST NOT fail the rest: it is one entry of `problems` (`machine`, `why` in one line), and its group is its
  last good read (kept in the instance's `state/machines/<name>.json`) with that read's `asOf` and `stale: true`,
  or no sessions and no `asOf` when it was never read; `problems` is `[]` when all answer (checked by
  `TestListMachinesMergesInOrder`, `TestListMachinesUnreachableStaleAndTimeout`, `TestListMachinesAskedInParallel`,
  `TestFakeSSHOnPath`). Without
  `--machines`, `--json` MUST stay byte for byte and ask no machine (checked by `TestListJSONUnchanged`,
  `TestListJSONWithoutMachinesAsksNoMachine`). `start`, `stop`, `attach` and `open` MUST take `--machine <name>`:
  without it, with `local` or with this machine's name they run here as before; with another configured machine
  they MUST run that verb there over ssh as list does (`--home`, this instance's, taken out), `attach` with `-t`
  so the terminal is a tmux client there like any other (`attach --print` prints that ssh command line), and the
  exit status of ssh MUST be the command's; an unknown machine is refused with `session.machine` (checked by
  `TestAttachRemoteArgv`, `TestStopRemoteArgvAndExitStatus`, `TestTheVerbsThatTakeMachine`, `TestFakeSSHOnPath`). The person's ssh configuration and
  keys are their own: the module MUST NOT write outside the instance's home.
  `session list` on a home that does not exist yet MUST answer no sessions and make nothing (checked by
  `TestListOfAHomeNotMadeYetIsEmpty`). With machines in the home's `config.json`, `session host-config` MUST map
  `workgroup/sessions` to `list --json --machines` and mark it and the `start`, `stop` and `attach` lines
  `"machines": true` (on such an act the window adds `--machine <name>` after the argv on another machine's row);
  without machines the lines stay as they were (checked by `TestHostConfig_WithMachinesTheMarkedLinesRun`,
  `TestHostConfig_WritesTheWorkgroupLines`). **Opening another machine's conversation** (feature word
  `session.open-request`, checked by `TestMachinesIsAFeature`): `session open-request <name> [--machine M]` MUST record in that machine's home
  (`state/open-requests/<name>.json`) `{session, dir, at}` and print it; `session open-request --claim --dir D
  [--json]` MUST print and remove the request for the session whose folder is D when it is at most 120 s old, else
  `{}`, exit 0 either way; of claims at once only one gets it; an older request is removed unclaimed (checked by
  `TestOpenRequestRecordAndClaimOnce`, `TestOpenRequestExpires`, `TestOpenRequestOnlyOneClaimWins`,
  `TestOpenRequestCommandAndForwarding`, `TestTheVerbsThatTakeMachine`).
- **A start that does not start.** `start` MUST run the program by its path: a name without a folder is looked up
  on the session's PATH (`env.PATH`, else the caller's), then in `~/.local/bin` of the session's HOME (a command
  over ssh gets a PATH without it), and the session's PATH gets that folder; a program found nowhere MUST be refused
  with `session.program` before tmux starts anything. A program that ends within 2 s of its start MUST fail the start
  with `session.start: <name> ended as it started: <its last lines>` and its tmux session removed, never
  `started`, also when it ends after the first look within those 2 s (checked by
  `TestStartFindsTheProgramInLocalBin`, `TestStartRefusesAProgramNotFound`, `TestStartFailsWhenTheProgramEndsAtOnce`,
  `TestStartFailsWhenTheProgramEndsWithinTheWatch`).

What a machine needs to run sessions, and the settings of `config.json` that `session config` sets, are in
[`cockpit/sessionmod/README.md`](../cockpit/sessionmod/README.md). The session module's tests run tmux, and fail where it is not installed. They drive the program through a stand-in
adapter; `TestClaudeAdapter`, `TestClaudeWorkingIdle` and `TestClaudeDialog` check what Claude Code's adapter reads
from a pane and writes to its settings.

> **Checked by:** `TestTheCoreDoesNotImportReferenceModules`, `TestCatalog_EveryUnitIsAPackageOfItsModuleAndItsNeedsClose`,
> `TestTheLanesPresetSaysSessionOpen`, `TestTakeRefreshIsAFeature`, `TestPlainNamesAndFlatWakes`,
> `TestStartRefusesUnknownConversationsAndUntrusted`, `TestStartWakeArrives`, `TestAttachArgv`,
> `TestTheHomesEnvGoesToTheSession`, `TestReview655_AHomesHOMEIsWhereTheAdapterLooks`, `TestFreshKeepsOldID`,
> `TestWakeNotArrivedIsKept`, `TestArrivalUsesTheProgramsTranscript`, `TestWakeTypesIntoAnAttachedSessionAtAnEmptyPrompt`,
> `TestWakeKeptWhileAttachedWithTypedInput`, `TestWakeKeptWhileAttachedInATurn`, `TestGhostTextIsNotTypedInput`,
> `TestTheRealCapturesReadAsAnEmptyInputLine`, `TestWakeTypesIntoAnAttachedSessionWhoseSuggestionReachesTheEdge`,
> `TestColourNumbersAreNotReadAsGhost`, `TestAPastedTextPlaceholderIsTypedInput`,
> `TestWakeTypesIntoAnAttachedSessionShowingASuggestion`, `TestWakeKeptWhileAttachedWithTypedTextAndAGhostCompletion`,
> `TestWakeKeptWhenPanelOrNoPane`, `TestBusyKeepsWakeUntilTurnOrFlush`, `TestWorkingScreenIsBusy`,
> `TestStaleBusyIsNotBusy`, `TestDialogGetsNothingTypedOrPressed`, `TestRetryPressesNothingIntoADialog`,
> `TestOneWakeTypesAtATime`, `TestRetryNeverInterruptsATurn`, `TestUnsentTextGetsOneEnter`,
> `TestStillUnsentIsKeptNotRetyped`, `TestFlushKeepsForStopped`, `TestFlushKeepsWakesOnError`,
> `TestFlushRecordsTypedUnconfirmed`, `TestKeptWakesAreNotLostToATake`, `TestKeptWakesAreNotLostToSetAbout`,
> `TestAKeptWakeWaitsForAnotherProcesssLock`, `TestAWakeKeptWhileAFlushSettlesIsDeliveredWithIt`, `TestStopRefusesAndStops`, `TestStopLeavesBackgroundTasks`,
> `TestHookConflictAndUnknown`, `TestPanelTakesBack`, `TestAWakeKeptDuringATakeIsTypedOnceTheRestartedPromptIsDrawn`,
> `TestAWakeAtARestartThatNeverSettlesStaysKept`, `TestAStartOutsideTmuxKeepsTheWakeForItsFirstPrompt`,
> `TestTheFlushSettleCommandWaitsForThePrompt`, `TestStopHookFlushesKept`,
> `TestATurnEndingOnAnAPIErrorFreesTheSession`, `TestNotArrivedIsNotRetypedEachTurn`, `TestDetachHookQuoting`,
> `TestOpenHandsTheConversationToAWindow`, `TestOpenRefusesAttachedHeldAndNoID`, `TestOpenAnswersTheResumingCommand`,
> `TestAWindowNeverStartsASession`, `TestAWindowHandsTheLaneBackWhileTheHostsServerRuns`,
> `TestReview654_AFreshStartInAWindowKeepsTheSessionsID`, `TestMarkerRecordsTheWindowContainer`,
> `TestMarkerRecordsTheContainerID`, `TestContainerIDFromMountinfo`, `TestRuleWakeJoinsAndQueues`,
> `TestWakeActionRegistered`, `TestWakesTraceContext`, `TestWakesTraceTyped`, `TestWakesKeepIDWhenNotArrived`,
> `TestListState`, `TestListTableShapeAndOrder`, `TestListTableOrderIsByKindFirst`, `TestListTableFits80Columns`,
> `TestListTableEmpty`, `TestListJSONUnchanged`, `TestCmdListTableByDefaultJSONWithFlag`, `TestListTableShowsATakenSessionAsHeld`,
> `TestReadOnlyReaderShowsTheHostsList`, `TestWritableInstance`, `TestTwoWritersOneReader`, `TestServeMethods`,
> `TestTreeShape`, `TestTreeWithoutConfigIsRootAndSessions`, `TestTreeProblems`, `TestTreeSessionNodesCarryTheirFolder`,
> `TestTakeHoldsBelowAndRelease`, `TestTakeOfAGoneNode`, `TestRefreshSetsRefreshedAtAndTTL`,
> `TestRefreshRefusesNotHeldAndAnotherOwner`, `TestRefreshTake_RefusesANegativeTTL`,
> `TestSweepEndsReleasesAndHandsBack`, `TestSweepHandsBackOnlyTheWindowsSessions`, `TestSweepContainerGoneIsGone`,
> `TestSweepLeavesATakeNeverRefreshed`, `TestSweepLeavesAFreshTake`, `TestSweepSkipsAPanelWithoutContainer`,
> `TestSweep_AProcessThatCannotBeEndedLeavesTheTakeHeld`, `TestSweepAnInspectThatFailsLeavesTheTakeHeld`,
> `TestSweepRecreatedContainer`, `TestSweepRefusedInAWindow`, `TestSweepIsRegisteredAfterAPass`,
> `TestAfterPassSweepReleasesAnExpiredTake`, `TestAfterPassSweepKeepsAFreshTake`, `TestAfterPassSweepResultText`,
> `TestAfterPassSweepReportsATakeLeftHeld`, `TestAfterPassSweepNeverPanics`, `TestAfterPassSweepDoesNothingInAWindow`,
> `TestSweepIsRegisteredWithItsResultEvery30s`, `TestAfterPassSweepReportsTheSweepsError`,
> `TestHostSweepWithoutASessionHomeCreatesNothing`, `TestListen_AfterPassRunsAfterAPassAtMostOncePerEvery`,
> `TestTheVerbsWriteNothingOutsideTheSessionHome`, `TestAdoptTrustsTheFolder`,
> `TestAdoptHooksRefusesAnExistingSettingsFile`, `TestAWakeStartsAStoppedSession`, `TestTheHookNeverFailsTheTurn`,
> `TestAPanelsSessionEndHandsBackWithItsPid`, `TestHandoverWaitsForThePanelsProcess`,
> `TestClaudeAdapter`, `TestClaudeWorkingIdle`, `TestClaudeDialog`, `TestLane_NoPointerAsksNothing`,
> `TestLane_NoClaimRunsFromConfig`, `TestLane_OnlyTheLeadTierCounts`, `TestLane_ClaimCounts`, `TestLane_SplitAreas`,
> `TestLane_BranchDisagrees`, `TestLane_Closed`, `TestLane_UnreadableRefuses`, `TestLane_WithoutTheIndexModuleRefuses`,
> `TestLane_TwoClaimsRefuse`, `TestLane_MissingTierRefuses`, `TestLane_KeyMismatchReported`,
> `TestLane_ConfigDisagrees`, `TestLane_SignedClaimsInARepository` (`-tags docker`),
> `TestSessionConfigSetsAndPrintsEachTextKey`, `TestSessionConfigTakesListsAndObjectsAsJSON`,
> `TestSessionConfigRefusesAnUnknownKey`, `TestSessionConfigRefusesAWrongType`,
> `TestSessionConfigKeepsSessionsToTheModule`, `TestSessionConfigKeepsTheOtherKeys`, `TestSessionConfigInAFreshHome`,
> `TestSessionConfigRoundTripsThroughTheLoader`, `TestMachinesIsAFeature`, `TestMachineConfigAddRemoveList`,
> `TestListMachinesMergesInOrder`, `TestListMachinesUnreachableStaleAndTimeout`, `TestFakeSSHOnPath`,
> `TestListJSONWithoutMachinesAsksNoMachine`, `TestAttachRemoteArgv`, `TestStopRemoteArgvAndExitStatus`,
> `TestListMachinesAskedInParallel`, `TestTheVerbsThatTakeMachine`, `TestListOfAHomeNotMadeYetIsEmpty`,
> `TestHostConfig_WithMachinesTheMarkedLinesRun`, `TestOpenRequestRecordAndClaimOnce`, `TestOpenRequestExpires`,
> `TestOpenRequestOnlyOneClaimWins`, `TestOpenRequestCommandAndForwarding`, `TestStartFindsTheProgramInLocalBin`,
> `TestStartRefusesAProgramNotFound`, `TestStartFailsWhenTheProgramEndsAtOnce`,
> `TestStartFailsWhenTheProgramEndsWithinTheWatch`, `TestAMachinesCockpitIsNeverAnSSHOption`.

### 12.10 The recorder *(reserved)*

This number is reserved for the recorder module ([ADR-033](../docs/decisions/adr-033-modules-chosen-at-build-time.md)),
which is specified here only in part: the watcher's name, and how a shell, a program and R are recorded.

**The watcher's name.** The watcher is the verb `cockpit ktonwatch serve|prune` of the module
`ktonwatch` (`recorder/ktonwatch`, which the recorder needs). A cockpit started under the name `ktonwatch` (the base
name of argv[0] exactly that) MUST run as `cockpit ktonwatch` with the same arguments; under every other name its
arguments MUST be read as they came. A build without the module MUST refuse it as `module.absent`, as it refuses
`cockpit ktonwatch`. `cockpit recorder install` MUST place `<prefix>/bin/ktonwatch` as a link to the running cockpit's
own path (links resolved), not a script, replacing only a link or the script an earlier install wrote; any other file
there MUST be refused, named, and left as it is.

> **Checked by:** `TestStartedAs_KtonwatchIsTheKtonwatchVerb`, `TestStartedAs_KtonwatchWithoutTheModuleIsModuleAbsent`,
> `TestInstallLinksKtonwatchReplacingOnlyOurs`, `TestInstallKtonwatchLinkRunsTheVerbWithoutAShell`.

**Recording a shell, a program and R.** The recorder's variables come from the cockpit itself; no script is
sourced or started for them. Below, `<prefix>` is `--prefix`, else `$KTON_PREFIX`, else `~/.local`, and `<cache>`
is the user's cache folder. Two of the variables are lists that go in front of what is there: `<prefix>/bin` is put
at the front of `PATH` unless it is an entry of `PATH` already (then `PATH` is kept as it is), and the shim
(`<prefix>/lib/kton/libktontrace.so`) at the front of `LD_PRELOAD`, its other entries kept after it, unless an
entry of `LD_PRELOAD` is a `libktontrace` already, ours or another's (then `LD_PRELOAD` is kept as it is). `env`,
`exec` and `r` find the shim before anything else and create `<cache>/kton-cockpit/trace` when it is there.

- (a) `cockpit recorder env [--prefix DIR]` MUST print only `export NAME=value` lines on stdout: `LD_PRELOAD` and
  `PATH` as above, and `KTON_TRACE_LOG=<cache>/kton-cockpit/trace/shell-%p.tsv`,
  `KTON_TRACE_HASH=@<cache>/kton-cockpit/watched`, `R_PROFILE_USER` (`<prefix>/share/kton/r/Rprofile-kton.R`) and
  `KTON_R_HOME` (`<prefix>/share/kton/r`), these four replacing any value the shell had. Evaluating its output
  twice MUST change nothing more. Without an installed shim it MUST print nothing and fail, naming `cockpit recorder
  install`. It MUST create the trace folder (checked by `TestRecorderEnvPrintsOnlyExports`,
  `TestRecorderEnvTwiceChangesNothing`, `TestRecorderEnvKeepsForeignLDPreload`).
- (b) `cockpit recorder exec [--prefix DIR] -- <cmd> [args]` MUST replace itself with `<cmd>`, found on the `PATH`
  so built, with the variables `env` prints and no shell (checked by `TestRecorderExecRecordsUnderShim`).
- (c) `cockpit recorder r [--prefix DIR] [-- args]` MUST replace itself with `$KTON_R` (default `R`), found on the
  `PATH` so built, with the same variables except that `KTON_TRACE_LOG` is `<cache>/kton-cockpit/trace/r-%p.tsv`;
  a variable the caller already set (not empty) is kept, except `PATH` and `LD_PRELOAD`, which are built as above.
  So R hashes under the recorded folders (`KTON_TRACE_HASH=@<cache>/kton-cockpit/watched`) unless the caller set
  `KTON_TRACE_HASH`. Without a shim it MUST refuse and build nothing (checked by `TestRecorderRExecsRWithProfile`,
  `TestRecorderRHonoursKTON_R`, `TestRecorderRKeepsGivenTraceHash`, `TestRecorderRRefusesWithoutShim`).
- (d) `cockpit recorder install --profile` MUST write the line
  `[ -x <cockpit> ] && eval "$(<cockpit> recorder env)" # kton recorder (cockpit recorder install)`, with
  `--prefix <dir>` after `env` for a prefix other than `~/.local`. `<cockpit>` is the path the cockpit was started
  as (`argv[0]` looked up as a shell finds it, made absolute) when that is the same file as the running cockpit,
  else the running cockpit's path with links resolved. The `ktonwatch` link points to the same `<cockpit>`, except
  that when `<cockpit>` is that link itself it points to the resolved path. The line MUST go into the shell's rc
  file (`~/.zshrc` when `$SHELL` is zsh, else `~/.bashrc`) and, for bash, also into the first of
  `~/.bash_profile` and `~/.bash_login` that exists, when that file sources neither `.bashrc` nor `.profile`; for
  zsh only `~/.zshrc` is written. An rc file that is a link MUST be followed: the line is written into its target
  and the link stays. Install MUST replace a line carrying that mark by rename, keeping the other lines and the
  file's mode; it MUST NOT write `share/kton/recorder.sh`; it MUST remove an earlier install's `recorder.sh` (known
  by its header) only once no shell file names it, and MUST NOT remove one it did not write; it MUST remove an
  earlier install's `share/kton/r/kton-R` only when it carries that header. Without `--profile` it MUST NOT change
  any rc file and MUST report a shell file that still names `recorder.sh` (checked by
  `TestInstallPlacesTheRecordingLayerOnceAndThenNothing`, `TestInstallReplacesOldRcLine`,
  `TestInstallRemovesOnlyOurRecorderSh`, `TestInstallRemovesOldKtonR`, `TestInstallFollowsALinkedRcFile`,
  `TestInstallProfileReachesABashLoginFile`, `TestInstallBashProfileMentionIsNotSourcing`,
  `TestInstallNamesTheCockpitAsItWasStarted`, `TestStartedAsIsOnlyThisProgram`).
- A build that links the module MUST list the features `recorder.env` and `recorder.r` in `version --json`
  (checked by `TestVersionListsTheRecorderFeatures`).

### 12.11 Rays *(optional)* ([ADR-036](../docs/decisions/adr-036-rays-are-a-backend-neutral-module.md))

The module `ray` (`cockpit/raymod`, in the presets `recorder` and `full` with `packages` and `vocab`, which it needs)
brings four words, each a Go function in `cockpit/raymod`, a command line and an MCP tool, the same on every
backend: `cockpit ray propose <end>… [--from SOURCE] [--cut EXECUTION]…` (`ray_propose`), `cockpit ray extract
<end>… --name N --reference R --proposal FP [--hole N=K]… [--param N=K]… [--from SOURCE] [--cut …] [--to DIR]`
(`ray_extract`), `cockpit ray install <package-dir> [--allow] [--as KEY] [--into repo] [--dry-run]` (`ray_install`)
and `cockpit ray export <ref> --name N [--from SOURCE] [--to DIR]` (`ray_export`); `--json` prints the answer whole.
`version --json` lists `ray.propose`, `ray.extract`, `ray.install`, `ray.export` and `ray.source.<kind>` for each
kind its built-in source reads (`git`, `local`, `dir`).

- The module is off until the configuration's `ray` section (§5.9) or `claims.allowedModules` naming `ray` turns
  it on; every word MUST be refused `module.off` before that, naming the line that turns it on (§6.4).
- `extract`, `install` and `export` sign (through the core, with the repository's identity), so each is a verb:
  `verbs` MUST name it (`"ray.extract": true`, `"ray.install": true`, `"ray.export": true`), or it is refused
  `verb.disabled`, naming the key; on the MCP door the three tools declare that they sign (§6.4). `propose` signs
  nothing and is on with the module.
- The module reads and writes only the scope format (`ktonpkg/scope`): `install` MUST refuse an old Bundle
  (`kton-package/1`) as `package.format`, naming the conversion. `install --dry-run` reads and checks a package and
  writes nothing; `install` is `cockpit install` plus the target's place, `--into` naming only the
  repository. `export` from the repository copies an installed revision out unchanged, its seal verified, never
  over a directory (`ray.exists`), under its own name and revision only; it records no claim.
- For one release `ask {query: "ray"}`, `publish {kind: "ray"}` and `workflow propose|extract` are aliases of
  `ray propose|extract` and MUST say so on stderr (§7.6, §9.7).

> **Checked by:** `TestRay_OffUntilConfiguredAndEachSigningWordUnderVerbs`, `TestRay_TheToolsAndWhichSign`,
> `TestRay_InstallTheScopeFormatAndExportItUnchanged`, `TestRay_ADryRunNeedsTheInstallVerbToo`,
> `TestRay_ExportRefusesAnInstalledRevisionThatFailsItsCheck`, `TestRay_TheOldSurfacesAreAliasesThatSaySo`,
> `TestNotInThisBuild_NamesThePresetsAndTheBuild`, `TestResolve_RefusesAnUnknownNameAndAMissingNeed`.

#### Sources

A word reads its end points from a source (`RaySource`: `Resolve` maps end points to record ids, `Fetch` gives a
file's bytes by hash) and installs into a target (`RayTarget`); a unit registers them by the repository mode or
federation kind they serve (`raymod.RegisterSource`, `RegisterTarget`). The built-in source `records` serves `git`,
`local` and `dir`: an end point is a foton id, a unique start of one, an output hash or a repository file. A source
adds a mapping and bytes, never trust: a record a source resolves an end point to that does not verify against
the trust tiers MUST NOT reach the proposal (`ray.empty` when none does).

- An end point no record produced MUST be refused `ray.unrecorded`: a ray is read only from recorded runs.
- `--from` names the repository (`repo`, the default, always allowed) or a source `ray.sources` lists; any other
  MUST be refused `ray.source.off`, naming what is listed. A name in `ray.sources` that is neither `repo` nor a
  name of `federation.sources` is refused (`binding`).
- A source or target whose kind no linked unit serves MUST be refused `ray.source.absent`, naming the kind (and
  cockpit-improve for `improve`).
- The module reads each execution from its verified record (`cockpit.Record`): itself for the person's form, and
  with a registered `RecordForm` (`raymod.RegisterForm`) for the tool's form (`<command-file>`); a record no reader
  takes MUST be refused `ray.form`, naming it.

> **Checked by:** `TestRay_SourcesAreTheListedOnesAndAKindNobodyReadsIsAbsent`,
> `TestRecords_ResolveTakesAnIdAPrefixAHashOrAFile`, `TestReadExecution_ARecordNoReaderTakesIsRayForm`,
> `TestRay_AnEndRecordThatDoesNotVerifyIsNotRead`.

#### Proposing a ray (moved from §9.7)

`ray propose` returns what `ktonpkg.Propose` observes in the executions behind one or more end points: runs,
steps, wiring, file candidates and parameter candidates. It decides nothing.

- Executions MUST be selected by the same path as `lineage`. Only records that verify against a
  configured trust tier, and pass the filter, reach the proposal; that includes federated records.
- A parameter candidate MUST come only from runs of the same step that differ at the same position
  of the command line, never from a rule about what looks like a parameter.
- With `execution.entrypoint` configured, a recorded command line MUST start with that word, which
  is dropped, and the image from the record's `envRef` comes first. This is the form a package
  carries. A command line that does not start with it is refused, not rewritten. A record whose `envRef` is
  `host:<name>` (§10.5) is not translated: there is no image for the first line, so its command line MUST be
  kept as it ran.
- The lineage links an input to an earlier output by its bytes alone, and cannot tell a fixed file that
  happens to carry those bytes from one that came out of that step. `cut` (`ray propose|extract --cut
  EXECUTION`, a foton id or unique prefix) leaves the named executions out of the ray, with every execution
  that reaches the end points only through them; their outputs then reach the rest as plain inputs, fixed or
  holes. A cut that names no execution of the ray, or several, is refused; `cut` beside another query is
  refused. extract computes the proposal again with the cuts it is given, so it is given the cuts propose
  was given; numbered picks against other cuts are refused (`proposal.changed`, below).
- A pick by number names a candidate of one proposal. propose prints that proposal's fingerprint (its
  numbered candidate list), and extract MUST be given it with numbered picks: without it the picks are refused
  (`proposal.unpinned`), against another proposal (another cut, records that moved) too (`proposal.changed`), so a
  number never binds another candidate.
- An input whose bytes came out of more than one execution, none of them in the input's own run, has no origin
  the proposal can pick (ktonpkg v0.12.0, `Proposal.Ambiguous`): ktonpkg leaves it without an edge and extract
  refuses while it stands. The proposal MUST carry it as `ambiguous: [{step, run, execution, slot, hash,
  producers}]` (absent when there is none), and `ray propose`'s text form MUST print one line per such
  input naming the input, its run and execution, and the executions it could have come from, so a proposal
  that is not unique is not read as one. `cut` of the executions it did not come from leaves it one origin.

> **Checked by:** `TestRay_TheProposalOffersWhatTheRunsShowAndDecidesNothing`,
> `TestRay_TheAdapterTranslatesOnlyTheNamedEntrypoint`, `TestCutLineage_LeavesOutTheCutProducerAndWhatOnlyItLeadsTo`,
> `TestAsk_CutBesideAnotherQueryIsRefused`, `TestPicks_NeedTheFingerprintOfTheProposalTheyWereReadFrom`,
> `TestWorkflowPropose_ShowsAnInputOfAmbiguousOrigin`, `TestWorkflowPropose_TheTextFormNamesASourceItCouldNotRead`, `TestWorkflowPropose_AnUnambiguousProposalSaysNoAmbiguity`.

#### Extracting a ray (moved from §7.6)

`ray extract` (formerly `publish` with `kind: "ray"`) writes a potential extracted from executions that already ran
as a package in the scope format, sealed, and records where it came from (ADR-006).

- The cockpit MUST compute the proposal again from the end points it is given, and MUST NOT take one
  from the caller. A proposal passed in could name candidates that do not exist.
- A hole or a parameter MUST be one the proposal offers; anything else is refused, and nothing is
  written. Whatever is not chosen stays fixed.
- The target directory MUST NOT exist. An extracted package is written new, never over an old one.
- The package MUST be recorded by a signed claim from the ray to the executions of the reference
  run (`prov:wasDerivedFrom`), under a template the configuration admits (§8.1).

> **Checked by:** `TestRay_PublishWritesThePackageAndRecordsWhereItCameFrom`,
> `TestRay_PublishRefusesWhatWasNotOffered`, `TestRay_PublishNeedsTheTemplateAdmitted`.

### 12.12 Fetching content by its location claims *(optional)*

The module `fetch` (`cockpit/fetchmod`, in `cockpit/defaults` and the preset `full`; moved from `kton fetch`, kton
#103/#104) resolves a content hash to its bytes: `cockpit fetch <sha256:…> --trust-keys <dir> [--allow-local]
[--json]`, a Go function `fetchmod.Fetch`, CLI only, not on MCP. It reads the location claims about the hash in
this repository's own claim registry, dereferences the locations a trusted key signed, and pins in the blob store
(`.kton/blobs`) the first whose bytes hash to the hash asked for. It signs nothing, so it is no verb; it is off until `claims.allowedModules`
names `fetch`, and MUST be refused `module.off` before that (§6.4).

- Which claims are locations MUST come from the installed claim templates, never from a term built into the
  cockpit (PRINCIPLES.md 4): every installed template that declares a field `url` describes a location, under its
  own predicate (resolved as `say` signs it), and a claim's `url` value is the location; a `url` field of type
  `file` (bytes, not a place) and a seed template do not count. The located-at template
  (`https://kton.dev/v/located-at`) is one; several such templates are each read. Where no installed template
  declares one, the command MUST refuse, naming what is missing. A claim whose predicate no installed template
  describes is not a location — `kton fetch`'s `dcat:downloadURL` claims among them, unless a template brings it.
- A location is dereferenced only when a key in `--trust-keys` (a directory of `*.pub` keys) verifies the claim
  that names it; the signer reported is the verifying key, never the envelope's declared keyid. Without
  `--trust-keys` the claims are listed and nothing is dereferenced; a directory holding no key MUST be refused.
- The hash is read as it is spelled: surrounding whitespace is trimmed, bare hex gets `sha256:`, hex is lowercased.
- Bytes that do not hash to the hash asked for MUST NOT be pinned; the next location is tried.
- An http(s) location MUST be refused when its host, or the host of any redirect, resolves to a loopback,
  link-local, private or unspecified address, unless `--allow-local`; the check MUST be made again by the dialer on
  the addresses it connects to, so a name that resolves differently the second time (DNS rebinding) is refused.
  A request MUST time out after 120 s, follow at most 5 redirects and read at most 512 MiB.
- A `file://` location MUST be refused without `--allow-local`: a signature about content cannot vouch for a path
  on this host. Any other scheme is refused.

> **Checked by:** `TestFetch_OffUntilConfigured`, `TestFetch_TheLocationPredicateComesFromTheInstalledTemplates`,
> `TestFetch_AURLFieldOfTypeFileIsNoLocation`, `TestFetch_ASeedTemplateIsNoLocation`,
> `TestFetch_AHashWithAStrayNewlineIsTheSameHash`,
> `TestFetch_OnlyATrustedSignersLocationIsOpenedAndOnlyMatchingBytesArePinned`,
> `TestDerefRefusesWhatASignatureCannotVouchFor`, `TestFetchDoesNotFollowADNSRebind`, `TestGuardedDialPolicy`.

The cockpit's other fetching, of a foton's kton-locator/v1 locations (§12.3, `run new --from`), is separate and
unchanged by this module.

## 13 What a cockpit does not do

From the governing design, restated normatively:

- No canonicalization, hashing, signing, registry or chain logic of its own. Every mutation and query
  goes through the substrate.
- No trust logic beyond applying the configuration.
- No **authoritative** state of its own beyond that static configuration. Derived caches (the index
  of §12.4, source clones) are allowed when they are rebuildable from the substrate alone, are never
  consulted for the binding verdict or the trust tier, and deleting them changes no answer. What `cockpit
  load` put in (§12.6) is loaded again from the load lists (the repository's and its sources') and the files they name; a file no
  longer there is counted in the answer, never silently missing. (The
  former "no fourth verb" is lifted by [ADR-009](../docs/decisions/adr-009-no-fixed-verb-count.md): a
  verb may be added; each one has a single implementation for every transport, sits under the
  configuration ceiling and is specified here.)
- **No access control of its own: traceability by keys.** The cockpit and kton have no tokens, guards or
  guarded modes; nothing either serves asks a caller for a credential. What they give is that what a key
  signed is traceable to that key (§9.1). Who may call a local service (the dispatcher of §10.4, `show`,
  the index daemon) or edit the trust files (`.kton/keys/`, `.kton/cockpit.config.json`, §5.6) is fenced by
  the operator (OS user separation, a container, the git host's branch protection), not by the cockpit. A
  push uses the git host's own credentials (git's, or `GITHUB_TOKEN`/`GH_TOKEN` for GitHub); that is the
  host's access control, passed through.
- **Deletable:** every operation MUST remain performable by hand with the substrate binaries. A
  cockpit that made something reachable only through itself would have become the thing it narrows.

A capability gap in the substrate MUST be raised against the protocol, not worked around here.

## 14 Open questions

Recorded here rather than left implied, and phrased as what is missing rather than what is planned.

### 14.1 Keyless identity is not wired

A record signed by this cockpit carries an ed25519 key, and §11.2 lets a repository bind that key to
a person: an X.509 identity certificate rides with every record and is reported as verified when it
belongs to the key that actually signed and chains to a root the repository configured. That is the
organizational-PKI route, and it is built. What §9.1 establishes is still only *which key* signed;
what §11.2 adds is a checkable statement about whose key that is.

The keyless route (Fulcio/OIDC) is not wired, and exactly one thing is missing: obtaining an OIDC
token and exchanging it at Fulcio for a certificate. Nothing below that is blocked.
`sigstore.Anchor(url, env, verifierPEM)` takes an arbitrary verifier PEM, so the log would accept a
Fulcio certificate today; the hex-ed25519 narrowing sits only in `kton anchor`'s argument parsing,
and a cockpit is not obliged to reach the library through another cockpit's CLI. That is a
dependency decision to make when there is a token to exchange, and `kton anchor` has moved into
this cockpit (`cockpit anchor`, kton #103/#104), which is the moment to make it — not a protocol
request, and it was raised as one in error.

Re-verifying a *stored* transparency-log entry is a separate matter and is deliberately not done.
Nothing re-checks one, and kton §8.1 now states that as a property rather than leaving it to be
discovered: a kernel verifies material neither when it stores it nor when it hands it back, and
"presence is not a check". `cockpit anchor` verifies before attaching and never again. Doing that check on the read path would be this cockpit
growing its own transparency-log cryptography, which §13 forbids. So a stored entry reports as
*carried*, with a detail saying it was verified when attached and is not re-checked now — the
presence of an entry is not evidence that anyone ever checked it.

The two routes also answer different questions. A short-lived certificate over an ephemeral key fits
an open federation, where signers are not known in advance and the certificate is what carries the
identity. A durable key with a durable certificate fits an internal sign-off, where the signers are
known and a list of keys is the point. The kernel's own note reaches the same split. A deployment
picks one; the cockpit does not pick for it.

### 14.2 Determinism is possible, not required

§10 lets a repository pin the environment by running the command itself. Nothing requires it: a
record that becomes the basis of a claim may have been produced anywhere. A repository that needs
that guarantee currently configures it and is trusted to have done so.

## 15 Conformance

An implementation conforms if every MUST above holds. Because each clause names its check,
conformance is demonstrable rather than asserted:

```bash
go test ./...                 # every check named without a tag
go test -tags docker ./...    # also the checks marked -tags docker (§10, many of §9 and §12): a container runtime
go test -tags live ./...      # §11's public-log half
examples/run-all.sh           # one property per directory, end to end over the tool surface
```

The default suite does not skip for want of a container runtime: a check that needs one is built only under
`-tags docker`. A suite that degrades to skips reports success having exercised
nothing, which is how the property in §5 went unverified for months in this implementation's own
history.
