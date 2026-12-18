# One writer per scope

A scope is one chain: every claim names the claim before it (`prev`). Two writers in one scope (two
checkouts, or two keys of one checkout) each chain onto the head *their* registry sees. When one writer's
head lives only in the other's registry, the claims chained onto it are held, waiting for a predecessor
this registry does not have yet; when both write before seeing each other, the chain forks. Neither is
an error (SPEC §8.5), but neither is what a review scope is for.

`say` names it when it happens. A claim that chains onto a head another key signed is still signed and
stored, and the answer's `chain` carries `headSigner` and a `warning`, which the command line prints:

```text
$ cockpit say working-on results/fit.csv step=review --scope review
scope review: its head sha256:66c3… was signed by keyid 3f9a81e81eb73b3c, not by the key signing now; one writer per scope keeps its chain whole — a child scope per writer is the pattern (SPEC §8.5)
```

`headSigner` and the keyid in the line name a key whose signature verifies: the trusted keys
(`trust.tiers`) are tried. When none verifies, `headSigner` is empty and the line says `another key
(declared keyid <x>, not verified)`: a record's declared keyid is a hint no signature backs.

A batch prints it once per scope. Nothing refuses the claim, and nothing turns the line off.

## A child scope per writer

Each writer opens a scope of its own under the shared one, in its own checkout, and says into it:

```sh
# MH's checkout
cockpit scope seed review-mh --parent review
cockpit say working-on results/fit.csv step=review --scope review-mh

# the lane's checkout, signing with its keyring key (made once: cockpit keygen --agent lane-a --tier lanes)
cockpit scope seed review-lane-a --parent review --as lane-a
cockpit say working-on results/fit.csv step=review --scope review-lane-a --as lane-a
```

`--parent` names the shared scope (a name in `claims.scopes`, or its id); the seed covers it, so it is
named at birth or not at all. A scope a checkout seeded with the key a claim is signed with needs no
`claims.scopes` entry; `scope seed` prints the line to add for one the configuration should list.
`cockpit scope seal review-mh` records the child's head in `review`, which makes a later rewind of the
child detectable.

## A scope per branch

With `"claims": { "defaultScope": "branch" }` (which `cockpit init` writes for a git repository), a claim
that names no scope goes into the scope `branch/<b>` of the branch written on, opened with the key that
signs on its first claim ([ADR-031](decisions/adr-031-a-scope-per-branch.md), SPEC §8.5):

```text
$ git switch -c fit-review
$ cockpit say working-on results/fit.csv step=review
claims on branch fit-review go to its own scope (started now)
```

A keyring key (`--as`) with no `branch/<b>` of its own joins the one the checkout's key opened, and its claims
there carry the line above about another writer's head. Each writer's branch scope is its own file.

A branch's scope stays on its branch: it is not merged into main. A reader on main (or on another branch)
reads it through a `git` source naming the branch (`{"name", "remote", "branch"}`, SPEC §9.8), in place,
without committing it. Main's own scopes (`branch/main`, or a configured publish or review scope) are written
on main. A branch is a user's or lane's work and stays; deleting it deletes that work's claims on purpose.
What keeps a branch's `.kton/nekton/` out of a `git merge` into main is still open: today a merge carries it.

On a detached HEAD the claim is refused (`scope.nobranch`): name `--scope`, or check out a branch. A
`branch/<b>` entry in `claims.scopes` pins a branch to a configured scope.

## A shared scope seeded in another repository

A scope's id is its seed's hash, so `scope seed lanes` in two registries opens two scopes, both called
`lanes`. When the shared scope lives in a repository this one reads as a federation source, take its id
from there and open the child under it; its head is read from the union:

```sh
cockpit scope seed lanes-b --parent sha256:<the id of user-a's lanes>
cockpit say working-on results/fit.csv step=review --scope lanes-b
cockpit scope seal lanes-b
```

`say --scope sha256:…` is refused: a claim names its scope by name. To write into the shared scope itself,
give it a name here (`"claims": { "scopes": { "lanes": "sha256:…" } }`), and expect the line above about
another writer's head.

## Reading the children together

`cockpit ask scope review-mh` names its parent (`context`). Over the index, each child's claim graph
carries its parent, so one query reads every writer's claims under `review` (docs/sparql.md):

```sparql
PREFIX rdfs: <http://www.w3.org/2000/01/rdf-schema#>
PREFIX nk:   <https://kton.dev/v/>
SELECT ?writer ?claim ?subject ?predicate WHERE {
  ?g a nk:ClaimGraph ; nk:parent <https://kton.dev/o/PARENT> ; rdfs:label ?writer .
  GRAPH ?g { ?claim nk:about ?subject ; nk:predicate ?predicate }
}
```

with `--bind-iri PARENT=sha256:<the id of review>`.
