---
title: "One extension in three layers; capabilities say where they work; the recorder joins it"
type: "decision"
project: "kton-cockpit"
date: 2026-12-23
status: "proposed"
tags: [architecture, extension, packages, capabilities, slots, recorder, web]
---

# ADR-041: One extension in three layers

## Status

Proposed 2026-12-23. Carries out a plan MH agreed on 23.12. (kton-coordination). One point is open for MH: which new
slots there are (section 6). No code is written before MH accepts this ADR.

## Context

There are two extensions for one editor:

- **kton-workbench** (`extension/`, TypeScript, VS Code 1.90 or later): the shell, slots, compositions, sessions,
  decisions and host actions. Its slots, compositions and host-action logic already run without VS Code; `vscode` is
  imported in three files.
- **kton-recorder** (`recorder/positron/`, plain JavaScript): 21 commands for recording, stories, reproducing, basing
  on a step and signing in to improve. `positron` is already optional there: without it the extension records, but a
  run carries no code origins.

A person who records and reviews installs both, and each has its own side bar and settings. The recorder's work
itself is already in the cockpit as `cockpit recorder` verbs (ADR-033), so most of the second extension is a second
user interface over them.

Packages already bring data that the shell renders, and blocks already name the capabilities they need (`query@1`,
`host@1`). What is missing is a rule for which capabilities exist where. The same packages are shown on kton-web
pages, which have no key, no cockpit and no local files.

## Decision

### 1. Three layers

| layer | holds | may not |
|---|---|---|
| **shell core** | slots, planning, checks of intents and acts, view state; pure TypeScript | import `vscode` or `positron`, start a process, name a package's words |
| **host adapter** | what VS Code gives: views, menus, terminals, the sign dialog, running the cockpit | decide what is allowed; the core and the cockpit do |
| **packages** | viewers, compositions, queries, controls, slot entries | bring code that runs outside a viewer's frame |

A package is data. The only package code that runs is a viewer's JavaScript, in a sandboxed frame. It reaches
anything outside the frame only through the capabilities its block declares; an undeclared one is refused, as today.
A test fails when a file of the core imports `vscode`, `positron` or `node:child_process`.

Every action is a cockpit verb first (PRINCIPLES 3). The extension shows, asks and runs the verb, and its tooltip
gives the command line.

### 2. Each capability is web-safe or host-only

The class is part of the capability's declaration in ktonpkg, beside its name, so every host reads the same list. A
capability without a class counts as host-only.

| class | capabilities | why |
|---|---|---|
| **web-safe** | `query@1`, `content@1`, `product@1`, `graph@1`, `open@1` | they read signed records and package bytes, or move to another view |
| **host-only** | `sign@1`, `record@1`, `run@1`, `host@1`, `identity@1` (new, section 5) | they need a key, a cockpit, a process or a sign-in on this machine |

`communication@1` is declared in ktonpkg and provided by no host; it is host-only until its owner says otherwise.
Web-safe means a page can offer it, not that everything it reads is public: a page shows what it was given.

Web means kton-web pages. A page provides no host-only capability. The rule works per block, as the renderer does
today:

- a block that **requires** a capability the page lacks is replaced by the reason ("needs `host@1`"), and the rest
  of the view is rendered;
- a block for which it is **optional** is rendered without it. ktonpkg lets no block require an act, so a review
  view is still readable, without its buttons;
- an entry is **"listed, not rendered"**, with the reason, when none of its blocks can be shown or when its slot is
  host-only.

A slot has a class too, because an entry without a block names no capability. `run-action` is host-only, and so are
the file slots of section 6. The other slots are web-safe.

**The recorder is host-only** and is not offered on pages. Its stories and lineage are shown there read-only by the
same story viewer. The story comes from published, signed records, on a page and in the editor alike. In the editor
the viewer can also show the steps not published yet, which `cockpit recorder check-in <file> --json` lists. A page
never shows an unpublished step.

### 3. No vocabulary in the shell; a module's ui only where the module is on

- Names come from packages or the window's configuration (ADR-035). The core has no word of the recorder or improve.
- A module's ui appears only when the build has the module **and** the repository configures it (ADR-033 section 7).
  Otherwise it is not shown at all: no greyed-out entry, no hint. The one exception is setup (section 6).
- The recorder's views are a ui package, admitted like any other. The lines its buttons run are mapped as the
  Sessions acts are today: the host adapter maps them to this window's cockpit when the module is there, and
  `.kton/local/host.json` overrides them.

### 4. Plain VS Code is the target, Positron is optional

Every stage works in plain VS Code. The extension does not depend on Positron, in `engines` or in
`extensionDependencies`. In Positron the adapter also uses two things: code origins (which lines of a script ran) and
running R in its console. In plain VS Code, R runs in a terminal through `cockpit recorder r`, and recordings
without origins are accepted. A story says that a step has no origins and does not treat it as an error.

### 5. Identity is a shared capability, and the command line comes first

- A sign-in is a cockpit verb, and it lives in the module of the backend that needs it. For improve these are
  `cockpit improve login`, `logout` and `whoami`. They come with the improve backend's module, which is built outside
  this repository (ADR-005). No preset released here has it; a build that includes it has the verbs, and any other
  build shows no sign-in (section 3). Login uses the device flow: it prints an address and a code, which can be
  confirmed in a browser on any machine.
- The core gets no sign-in verb of its own. It gets the way a module declares one.
- The cockpit holds the token. The extension runs the same verb and shows its result. It never reads, stores or
  passes on a token, and neither does a frame.
- `identity@1` answers who is signed in, where, and whether the sign-in still works. It is a data capability, so a
  block can require it. Signing in and out are acts. The shell offers what the module declares and does not know
  improve's name. A repository in plain git mode needs only keys and shows no sign-in.
- This is the account at a server, not the signing key. The key stays with `cockpit identity` (SPEC §12.8) and ADR-040.

### 6. Slots: open for MH

The slots stay as they are: `activity`, `home-tile`, `status-item`, `review-view`, `record-view`, `run-action`,
`claim-check`, and `finding-source` and `material-editor`. The plan names five more. What each would need:

| candidate | what it is for | finding |
|---|---|---|
| `explorer-item` | marks on recorded and checked-out files | new: no slot puts a mark on a file |
| `editor-action` | actions on the open file | new: `run-action` runs a ray, not an act on a file. The Explorer's menu needs the same actions |
| `panel-view` | the story beside the editor | `record-view` already opens a panel for a record. It lacks a file as its subject and a "beside" position |
| `setup-step` | a step of first-run setup | cannot come from a package: a folder without `.kton/` has admitted none |
| `drop-target` | a file or link dropped in | a gesture for an action that also needs a button, for the keyboard and the command palette |

All options need one change first: **`file` becomes a subject kind** beside claim, foton and scope. Its value is a
path in the checkout and the hash of its bytes. A `record-view` today needs a `when` with a type, which a file does
not have, so ktonpkg also needs a rule for that.

- **A. All five slots.** Each place has its own name. ktonpkg, the shell and kton-web carry five more, `setup-step`
  stays empty in a new folder, and one action on a file is declared up to three times (menu, editor, drop).
- **B. Two slots (recommended).** `explorer-item` for marks, and `file-action` for actions on a file. An
  `explorer-item` entry gives one list that answers for many files (path, short badge, colour, tooltip), so marks
  cost one query and not one per file. The shell offers a `file-action` in the Explorer menu, in the editor title
  and, if the entry says it accepts a drop, on the drop area of the kton side bar. The story is a `record-view` on a
  file, with `beside`. Setup belongs to the host adapter: it shows the checks of `cockpit recorder doctor --json`,
  each with its fix. In a build without the recorder it offers `cockpit init` in a folder that is not set up, shows
  `cockpit doctor` in one that is, and has no recorder step.
- **C. No new slot.** `run-action` and `record-view` accept a file. Marks on files show only in the kton side bar,
  not in the Explorer.

B covers every stage of the plan with the fewest names. A slot can be added later without breaking a package, but
one that packages use cannot be taken away. C loses the marks where people look for their files.

Two limits hold for every option. VS Code menus are fixed in `package.json`, so the menu has one kton entry that opens
the list of actions for the file; a package cannot add a menu line of its own. An extension can take a drop on its
own views and on a text editor, but not on the Explorer. The drop area is the side bar, because a drop on an editor
normally inserts text.

### 7. kton-recorder is retired once its stages pass

The stages are the plan's thirteen, from install to hand-on. A stage passes when it works in the one extension from
a fresh install, on git and on improve, in plain VS Code and in Positron, and from the command line alone. When all
have passed, kton-recorder leaves the releases and the install instructions. Until then it is still released and
gets fixes only.

While both are installed, only one may show the recorder: the one extension leaves its recorder ui off and says why.
It uses command ids of its own, because two extensions cannot register the same one.

## Consequences

- One install, one side bar and one place for settings. VS Code settings hold display options only; everything else
  is `.kton/` configuration, changed through verbs.
- ktonpkg changes first (cockpit-verticleformat): the classes of capabilities and slots, `identity@1`, the subject
  kind `file` and the new slots. It refuses a package whose slot it does not know, so no package can use one earlier.
  A shell older than a package lists its unknown slots, as today.
- A page and the editor share the plan and the viewers. kton-web gives the reason for each block or entry it does not
  render.
- Capability names already in use do not change, and existing packages stay valid.
- SPEC gets a section on hosts and capability classes when this is built.

## Who builds what, after acceptance

| part | lane |
|---|---|
| capability and slot classes, `file`, slots, `identity@1` in ktonpkg | cockpit-verticleformat |
| core and adapter split, slots, setup view | ui-shell |
| recorder ui package and the recorder's part of the adapter, missing verbs | cockpit-runtime |
| `identity@1` on the module interface (a module declares its sign-in verbs), SPEC | kton-cockpit |
| "listed, not rendered" with the reason, story viewer on pages | kton-web |
| each stage on throwaway repositories, git and improve | ui-dryrun |

## Alternatives

- **Keep two extensions.** Two user interfaces over the same verbs, and every shared part (identity, host actions,
  stories) built twice.
- **Let packages bring extension code.** A package would then run with the editor's rights, and admitting one would
  mean trusting a program. Refused: packages stay data.
- **Decide per page what works.** Without a class on the capability, every host keeps its own list and they drift.
- **Require Positron.** It would give origins everywhere, but leaves out everyone on plain VS Code.
