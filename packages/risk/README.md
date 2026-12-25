# risk@1

A review as a risk assessment with one verdict. Predicates `https://kton.dev/v/risk/<template>`. threads@1's `reviews` stays as
it is, for reviews that say only accept, changes or reject.

## Templates

| template | target, subject | fields |
|---|---|---|
| `assesses` | claim: the thread root | `ref` (`<repo>@<40-hex>`: exactly what was assessed), `severity` (`low`, `medium`, `high`, `critical`), `likelihood` (`low`, `medium`, `high`), `mitigation`, `verdict` (`accept`, `accept-with-conditions`, `reject`, `escalate`) required; `conditions`, `author` (the key id of who made it), `text`, `as` |
| `risk` | claim: the `assesses` | `title`, `severity`, `likelihood`, `mitigation` required: one more risk |

- `severity`, `likelihood` and `mitigation` of an `assesses` are those of the highest risk that remains.
- **`accept-with-conditions` is not an accept.** Once the conditions are met, the assessor says `accept` in a new `assesses` of
  the same `ref`.
- The verdict is about `ref` and nothing else: a later commit has none.

## Queries

| query | binds | columns |
|---|---|---|
| `verdicts` | `REF`, `ASOF` (both optional) | c, ref, verdict, ok (true for `accept` alone), severity, likelihood, mitigation, conditions, text, author, thread, s, by, tier, when, type: the latest verdict of each signer on each ref, newest first. `ASOF` reads them as they stood then, for example at a merge |
| `unsound` | none | rule, focus, claim, message: a finding for an `accept-with-conditions` that names none, and for an assessment signed by the author it names |

Whose verdict counts is the reader's call. `unsound` can find an author's own assessment only where `author` is given.
