---
title: "A module may propose a publish's corpus: asked before signing when the caller named none, printed, and off on request"
type: "decision"
project: "kton-cockpit"
date: 2026-12-14
status: "accepted"
tags: [architecture, modules, publish, corpus]
---

# ADR-032: A module may propose a publish's corpus

## Status

Accepted 2026-12-14 (MH). Asked by cockpit-runtime (K3), in a shape agreed with ui-design: the
recorder knows which record a file was based on, and a plain `cockpit publish` of that file should name it as
its basis without the person typing a `--corpus`.

## Context

A publish's corpus (`PublishRequest.Corpus`, `--corpus`, SPEC §7.1) names the records the result stands on.
The cockpit writes it as a manifest, records the manifest as an input of the foton, and refuses an entry that is
no whole id or IRI (#619). Until now it held exactly what the caller typed. The recorder, a module, knows more
than the person does at that moment: the record a file was copied or derived from. Without a way to say so, a
person publishing from the recorder either types ids they never see, or signs a result without its basis, and
the recorder's stories lose the based-on link.

## Decision

1. **A hook on the module door.** `module.Module` gains an optional
   `Corpus func(ctx, module.CorpusAsk) ([]module.CorpusEntry, error)`. `CorpusAsk` is `{Root, Cmd, Inputs,
   Outputs}`: the repository's root, the command as given, the input and output paths relative to the root (a
   `base` already applied; outputs are those the caller named, none for `outputDir`/`outputsIn`, which only a
   run finds). `CorpusEntry` is `{ID, Rule, Says}`: the record it names (a whole id or an IRI), the module's rule
   that found it, and one line saying why, for the person who signs it.
2. **Asked only when the caller named no corpus.** A non-empty `Corpus` (`--corpus`) is signed exactly as given:
   no hook is asked, nothing is added or removed. With `Corpus` empty, publish asks the hooks after the request
   is checked (arguments, base, environment, paths) and before anything runs, is written, committed or signed.
3. **Off on request.** `PublishRequest.NoModuleCorpus` (JSON and MCP `noModuleCorpus`, CLI
   `--no-module-corpus`) asks no hook, so the record's corpus is exactly what the person stated: none without a
   `--corpus`.
4. **Only enabled modules.** A module is asked only where `claims.allowedModules` names it, the gate that already
   admits a module's words (ADR-015 section 1) and its listen actions (ADR-026 A1.2). A linked module the
   configuration does not name proposes nothing.
5. **Order and duplicates.** Modules are asked by name (as `module.All` lists them), entries kept in the order
   each returns them; an id an earlier entry already named is left out, so the first proposal wins.
6. **Checked as a hand-given entry.** Each entry passes `checkCorpusRefs`' rule (SPEC §7.1): one that is no whole
   id in the kernel's normal form and no IRI is refused as `argument`, naming the entry and the module. A rule or
   text that is not one line is refused as `module.corpus`. Then the entries are the corpus: the corroboration
   bar (SPEC §8.4) and the manifest apply to them as to any.
7. **Printed, and answered with their source.** Before signing, publish prints each kept entry on stderr as
   `corpus: <says> · <short id> (<module>)` (`corpus: <short id> (<module>)` without a text; the short id is `sha256:` and 8 hex digits, an IRI whole). The answer (Go
   `PublishResult.CorpusFrom`, `--json` and MCP `corpusFrom`) lists them as `{id, module, rule, says}`. The
   signed record's corpus stays the plain id list; who proposed an entry is not signed.
8. **A module's error stops the publish, before anything is written.** A `*cockpit.Refusal` is passed through
   with its code and reason (the recorder's: two candidates for one based-on, naming them and `--corpus`); any
   other error is refused as `module.corpus`, naming the module. Nothing runs, nothing is written or committed.
9. **Rays and workflows.** A ray (`kind: ray`) records no corpus, so no hook is asked for one. Every other caller
   of `Publish` gets the rule above unchanged: a workflow step, `cockpit run` and serve's `publish` ask the hooks
   exactly where their `PublishRequest.Corpus` is empty and `NoModuleCorpus` false, and print and answer the
   same way.

What a plain publish signs changes only where a configuration names a module with a Corpus hook: there a
`cockpit publish` without `--corpus` signs the corpus that module proposes, and says so before it signs.

## Why printed, and why an off switch

A corpus is part of what the person signs: the manifest is an input of the foton, so it is in the record's
identity. A signature over something the signer was never shown would be the module speaking in the person's
name. Printing each entry before signing, and answering it with the module that proposed it, keeps the person
the one who states it; `--no-module-corpus` lets them sign exactly what they state, and `--corpus` lets them
state something else. This is traceability, not a guard (PRINCIPLES.md): nothing is checked about the module
beyond the corpus rule every entry meets.

## Alternatives

- **The recorder calls Publish itself with the corpus filled in.** It does where the recorder publishes; but a
  person's `cockpit publish`, a workflow step or an agent's `cockpit_publish` does not go through the recorder, so
  the basis would be lost wherever the recorder is not the caller, and each caller would need to know the recorder
  to get it back. The core would still know nothing of the recorder; the hook keeps that, too.
- **No hook.** The person types `--corpus`. The recorder's ids are not something a person sees or remembers, so
  in practice the corpus would stay empty, and the based-on links the recorder shows would never be signed.

## Consequences

- The core imports only `cockpit/module` for this, the door it already consults; it depends on no module.
- A module that proposes a wrong entry makes the person sign it unless they read the printed line; the line and
  `corpusFrom` say which module it was.
- SPEC §7.1 states the rule; `TestPublish_AModuleProposesTheCorpusWhenNoneIsGiven`,
  `TestPublish_AGivenCorpusWinsOverTheModules`, `TestPublish_NoModuleCorpusSignsNoCorpus`,
  `TestPublish_AModulesRefusalOrErrorStopsThePublish`, `TestShellPublish_SignsAndPrintsWhatAModuleProposes` and
  `TestShellPublish_AModulesRefusalStopsIt` check it.
