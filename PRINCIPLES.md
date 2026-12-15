# PRINCIPLES — kton-cockpit

> Set by Michael Hackl (MH). These principles override every ADR, the SPEC, the README, AGENTS.md, STATE.md
> and any earlier decision. Where an ADR or a document contradicts them, the ADR or document is wrong.
> Only MH changes this file, by a signed decision. The wording below is MH's own; do not paraphrase it,
> do not "update" it, do not summarize it elsewhere in other words — link to this file.

## The principles (MH, 01.12.2026, as he wrote them)

1. **Modular.** "I want a modular backend. I want a modular design, so we do not get a huge system, so no
   kton packages if you just want to read plankton and nekton, no recorder, ..."
2. **Words can be added.** "Words can be added." The number of verbs is not a design goal: "I do not care if 3 verbs."
3. **Go first.** "We always have Go first, then command line and MCP." MCP stays only "as a thin layer on top of Go".
4. **No built-in vocabulary.** "We do not load up additional vocabulary in the cockpit, if not added by templates."

5. **Kernel logic stays in the kernel.** The cockpit conducts plankton and nekton and does not reimplement
   them; where the kernel lacks something, ask kton for it instead of building a copy.
6. **The index is a cache.** It is rebuilt from signed records and never decides anything; a cockpit without
   an index still reads and writes plankton and nekton.

(5 and 6 follow from the kton charter; added by kton-coordination on MH's delegation, 01.12.2026.)

## What follows from them (enforcement rules, added by kton-coordination on MH's delegation)

- A capability that a plain reader and writer of plankton and nekton does not need is a module that can be left out (MH: "plain reader and writer of plankton"):
  it is not imported by the core, it is chosen at build time (a build lists its modules, ADR-033), and it is active
  only where a repository's configuration turns it on (MH 15.12., kton-coordination 37e76522).
- Every capability is a Go API first. The command line and MCP only parse input, call that Go API and print
  the result; no logic lives only in the CLI or only in MCP.
- The cockpit contains no domain vocabulary: no namespaces, predicates or terms of QM, triage, dry runs,
  lanes, improve, the recorder or any other consumer. Such vocabulary arrives through templates.
- A new word (verb) is allowed when it follows 1, 3 and 4.
- kton-review refuses its go on any PR that
  - violates one of the principles, or
  - changes this file without a signed decision of MH named in the PR.
- A lane that receives a request contradicting these principles answers with the principle and does not
  build it; if it believes a principle should change, it sends MH a proposal — it never changes course on its own.
