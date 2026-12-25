# briefing@1

A briefing for one reader as claims: what it names, that it was delivered, and what cannot wait for it. Predicates
`https://kton.dev/v/briefing/<template>`. It reads decisions@1, deputy@1 and member@1 where they are installed and needs none of
them.

## Templates

| template | target, subject | fields |
|---|---|---|
| `item` | either: the briefing's IRI, e.g. `urn:kton:briefing:<name>` | `section` required; `claim` (the claim it names, by id), `order` (integer), `topic`, `text`, `under` (the item it belongs under) |
| `briefs` | either: the briefing's IRI | `for` (the reader's agent IRI `https://kton.dev/agent/<keyid>`), `title` required; `text`, `area` |
| `calls` | claim: what it is about | `for`, `title`, `why` (why now), `otherwise` (what happens if the reader does nothing) required |
| `hears` | claim: the `calls` | `outcome` `opened` or `later` required; `text` |

- **Items first, `briefs` last.** A briefing holds the items its signer signed about its IRI no later than the `briefs`.
  A half-written briefing is therefore not delivered, and nothing can be added to one afterwards.
- **An item names one claim, or none.** A line of a plan can be `text` alone.
- **`under` puts backing below an item**: the records and files it rests on, in order. Such an item does not count as
  naming its claim to the reader, so a decision hidden among the backing is still left out.
- **A corrected briefing has an IRI of its own** and names all its items again; the query `latest` then returns it.
- **`area` routes the answer.** With the area of the briefing's author, a `posts` about the `briefs` claim is a new message
  for that lane (lane@1's `new-for`).
- **Anyone can sign a `calls`.** A window shows only those of the key its reader named in their own settings: the query
  `calling` needs that key and returns nothing without it. Keep the key in a personal setting, not in the repository's,
  so that no repository names its own interrupter.
- **Delivered is not read.** A `briefs` says that the briefing was signed.

## Controls

`hears`, of kind `decision`, on the claim in view (the `calls`).

## Queries

`PERSON` and `KEY` are key ids (16 hex, case-insensitive): the reader, and the author whose briefings and calls count.

| query | binds | columns |
|---|---|---|
| `latest` | `PERSON`, `KEY` (optional) | briefing, title, text, area, s, by, when, c (the `briefs`): the newest briefing for the person, one row or none |
| `items` | `BRIEFS` (the `briefs` claim, `c` of `latest`) | i, section, order, topic, text, claim, title and claimType (of the claim named), under, when: by `order`, those without one last |
| `calling` | `PERSON`, `KEY` | c, about, title, why, otherwise, s, when: the calls not answered yet, newest first |
| `left-out` | `PERSON`, `KEY` (optional) | claim, kind (`decision`, `sign-off`, `call`), title, thread, s, when: what waits for the person and no delivered briefing names, oldest first. A call answered `later` stays until a briefing delivered after that answer names it or the claim it is about |
| `unbriefed` | `KEY`, `ASOF`, `ZONE` (all optional) | rule, focus, claim, when, due, briefed, message: a finding for each deputy decision (deputy@1) that no briefing for the person named by the end of the next day |

`unbriefed` counts days in `ZONE`, a name such as `Europe/Vienna`, summer time included, or in UTC when it is unbound. It knows the
zones its file lists. Any other name makes every decision a finding, so a misspelt zone cannot pass as UTC. `ASOF` (such as
`2026-12-26T12:00:00Z`) fixes the moment it is asked for: the same claims then always give the same answer.
