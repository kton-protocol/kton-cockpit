# ktonpkg JS mirror

`plan.js`, `sparql.js` and `packages.js` are the JavaScript mirror of ktonpkg's composition library
(`compose` -> query -> fill, `bindVars`, `checkValue`, `varValuesOf`; the package loader stands in for
ktonpkg's member list and install checks). `base/compose/compose.js` uses only `bindVars`, `checkValue` and
`varValuesOf`; the test shell (`tests/shell/`) plans with `plan` and loads packages with `loadPackages`.

**Source:** the composition prototype's `core/` (now kton-web's `base/plan/`; round 5, 19.11.2026): plan.js
ed00b89d…, packages.js bc11e05c…, sparql.js c6238589…. Since 19.11. kton-web carries the mirror, because
the renderer that binds through it lives here and hosts vendor both from one kton-web commit. Changes
since the source, each to match ktonpkg (the prototype's review, findings 3-5; tests/mirror.test.mjs):

- plan.js: the closed set has `subject.kind`, `subject.type`, `subject.path`, `subject.scope` (C2.1);
  `subject.type` binds as an IRI when it is an absolute http(s) IRI, otherwise as a literal (no aliases.json here).
- plan.js: layout as ktonpkg v0.9.5 "Layout": on a composition or on any part that holds parts; stack,
  columns, grid (areas by part id, "." for an empty cell, rectangles, every part placed once), tabs (headings,
  `active`), split (two parts, 0 < ratio < 1, row|column), `narrow` stack|tabs, sizes fr/px/%/auto; refused
  on a report or deck. The plan carries it as `compositions[].layout` and `sections[].layout`, and each
  section has `pid`, the part id before an `every` numbered it.
- packages.js: a block option is checked against the viewer's `accepts` (ktonpkg), not a separate
  `options` list; a viewer.json names its viewer with the key `viewer` (as ktonpkg's pins do) and is
  refused without it.
- plan.js, sparql.js: optional query params as ktonpkg v0.9.10 (15e444e, `Use.Optional`): a use's
  `optional` lists $VARs of its query that may stay unbound. Checked like ktonpkg's build: each a $VAR of
  the query, named once, not refined, only with a query; any other unbound $VAR is still refused. The plan
  carries the list as `uses[].queryOptional` (`uses[].optional` already holds the viewer's optional
  capabilities). `bindVars` leaves an optional param unbound while its var has no value (unset, or `""`,
  a cleared pick), and the use does not wait for it; `bindQuery(text, params, optional)` leaves an unbound
  optional `$name` as it is, a free SPARQL variable. The area's `optional` is the workbench's: the mirror
  has no area.
- plan.js: `subject.scope` in a query param is the scope's seed, `{type: "uri", value: "https://kton.dev/o/<hex>"}`,
  the node its id names, as kton-cockpit's `--bind-iri` binds a kton id. A composition finds the scope's claim
  graph by it (ADR-018: `?g a nk:ClaimGraph ; nk:scope $scope`). An act field keeps the id itself
  (`sha256:<hex>`), since it goes into a signed claim. A value that is not a scope id is refused.

| file | sha256 |
|---|---|
| plan.js | 7a57a4e31b2ebd5e69e5a9c1ce4c8ef8ffa5186e20933a75d4dbefbb1a8919c1 |
| packages.js | 06c211e684e3e4fdc4dca78d13e08dd9086b3018ac4feebde7d69b76a27df368 |
| sparql.js | 16d88eff8eb7ff42dff074ad37a38b2127c2a82235b9216b9ffbb7d6830b4f28 |

When ktonpkg v0.10.0 ships `compose`/`Fill`/`ValidateState`, this folder is replaced by that release's
binding.
- plan.js: `subject.scope` hands an act field its id as `sha256:` + lower-case hex, whatever case the caller
  gave (kton-cockpit review N1 of #268): kton ids are lower-case, and the id goes into a signed claim.
  `contentIri` also takes the `sha256:` prefix in any case. ktonpkg binds no act field from `subject.scope`.
- plan.js, packages.js: host sources, host acts and the side-bar placement as ktonpkg v0.11.2 (#14 and #17)
  and PR #21 (eb56a37, scope/host.go) admit them for the workbench. A package names ids and shapes only; the
  window's own config maps what they run, and plan runs nothing.
  - `ui/host/<id>.json` (role `host-source`): `{id?, format: rows|text, columns?, read?}`, decoded strictly; a
    rows source declares its columns, a text source has none; `read` is open|focus|afterAct|refresh or
    `{interval: N}` with N >= 10. Checked when the package loads.
  - a use's `source: {host: <id>}` reads a host source instead of a query, an every or a file; its block (or,
    in kton-web's test packages, its viewer) names `host@1` in requires or optional. The plan carries
    `uses[].host` = `{package, id, format, columns?, read?}` and adds `host@1` to the use's requires.
  - an act with intent `host`: `{id, label, kind: plain|terminal, holes?, confirm?, when?: {column, in}}`, and
    no control, ray, from or fields. A `row.<column>` hole and `when` need rows (a host rows source, a query
    or an every) and, on a host rows source, one of its columns. One id is declared the same way everywhere
    in the package. The plan carries it as `{intent: "host", label, package, id, kind, holes?, confirm?, when?}`.
    `id`, `kind`, `holes`, `confirm` and `when` on any other act are refused.
  - a composition's `options: {place: "sidebar", tree: {key?, label, description?, tooltip?, parent?,
    bySurface?, count?, badge?: {count: "rows", where?}}}`: only on a view, and the tree reads the columns
    of its one use with a source. `key` is the column that names a row; `bySurface` the column that holds a
    row's session name; `count` what the window counts per parent node, one of `waiting`; `description` is a
    column or a list of columns, each a column of the source, and the plan always carries it as a list. The
    plan carries the options on `compositions[]` and on `root`.
  - `host` is never wirable, and a block may not emit an act.
  - `host@1` follows ktonpkg's name: it clashes with verticle-core's `host@1`, so ktonpkg
    may rename it before #14 lands, and this mirror will follow.
  The mirror stops at the first problem where ktonpkg lists them all; for an unknown host source under a
  tree it names the unknown source first. Tests: tests/mirror-host.test.mjs on tests/packages/kton-web-host,
  ported from ktonpkg's host_test.go.
