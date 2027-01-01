# deputy@1

A decision a role takes for a person, and what the person says to it afterwards: sign it off or take it back.
Predicates `https://kton.dev/v/deputy/<template>`. The package names no role, no kind of decision and no person; whoever
sets it up chooses them.

It is not a `decides` of decisions@1. A `decides` answers a proposal, and it is the decider's own word. A `deputes` is
a role's word, given under a delegation, before the person has said anything. They have different predicates, so a
reader of a person's own decisions cannot take a delegated one for theirs.

## Templates

| template | target, subject | fields |
|---|---|---|
| `holds` | either: the agent IRI of the key that acts in the role, `https://kton.dev/agent/<keyid>` | `role` (IRI) required; `state` `held` (absent) or `ended`, `note`. Signed by the person. The signer's latest word about one key and one role stands, so a key can hold several roles and a role several keys |
| `delegates` | either: the role's IRI | `may` required: the kinds of decision the role may take, comma-separated names; `state` `open` (absent) or `ended`, `note`. The signer is the person. `replace: previous` |
| `deputes` | claim: the thread root | `delegatedUnder` (the `delegates` it rests on), `kind` (one name of its `may`), `title`, `text`, `why`, `undo`, `reach` (`internal` or `outside`) required; `ref` |
| `confirms` | claim: the `deputes` | `text`, `via` |
| `rewinds` | claim: the `deputes` | `text`, `thread` (the thread root), `to` (the key id that decided) required; `via` |
| `carries-out` | claim: a `deputes` or a `rewinds` | `text` required; `ref`, `thread` |

- **The role and the person are not fields of a `deputes`.** The delegation it names says both: the role is its subject,
  the person its signer. The person signs `holds` and `delegates` with the same key.
- **Times are the claims' own.** A role counts from when its `holds` was signed, and a delegation likewise. There is no field
  for an earlier date, so nobody is given a role backwards.
- **The later word stands.** A person may take back what they signed off, or sign off what they took back. In the same
  second a rewind wins. Only the person's key counts, or a key linked to it by member@1 when it signed.
- **A rewind is a message, a sign-off is not.** `rewinds` names the thread and the key that decided, so lane@1's `new-for`
  lists it for that key's lane. `confirms` names no thread.
- **A rewind is carried out by the end of the next day.** That is the rule of this package, so nobody has to ask the person
  when. The role that decided does it and says so with `carries-out`. If it needs longer, the role tells the person before
  then, with a `calls` of briefing@1 about the `rewinds`. `overdue` finds the ones that are late.
- **Decided is not done.** `carries-out` says done, for the decision or for its rewind. It counts from a key the person
  gave the role.

## Controls

`confirms` and `rewinds`, both of kind `decision`, on the claim in view (the `deputes`).

## Queries

| query | binds | columns |
|---|---|---|
| `deputed` | none | d, thread, role, person, kind, title, text, why, undo, reach, ref, state (`waiting`, `confirmed`, `rewound`, `undone`), done, rewind (the standing `rewinds`), s, by, when, type: every deputy decision, newest first |
| `undelegated` | `PERSON` (16 hex, optional) | rule, focus (the thread), claim, message: a finding for each decision that rests on no delegation in force when it was signed. Bind `PERSON` in an audit: unbound, a delegation a key gave itself passes |
| `overdue` | `ZONE` (the person's time zone, for example `Europe/Vienna`; else days are UTC's), `ASOF` (a full `xsd:dateTime`), both optional | rule, focus (the thread), claim (the `rewinds`), d, when, due, carried, state (`late`, or `asked` when the role told the person in time), message: a finding for each standing rewind not carried out by the end of the next day. One carried out too late stays a finding; an `asked` one is none once it is carried out |
| `outward` | none | rule, focus, claim, message: a finding for each decision whose `reach` is `outside`. It sees only what the signer wrote |

A finding query returns one row per finding; no row is no finding among the claims in view.
