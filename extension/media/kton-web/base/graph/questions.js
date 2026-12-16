/**
 * The named questions.
 *
 * A depth control is general and useless: nobody walks up to a corpus and asks for depth three.
 * They ask "what was this built from", "what breaks if this is wrong", "what still needs signing
 * off". They are a view configuration's (sketches/*.json `questions`); this module is how they are
 * asked, so the compass and the graph viewer answer them alike, and the switch between viewers can
 * carry the QUESTION rather than a number.
 *
 * Each question says where it stands (`at`) and is WRITTEN IN THE SAME ALGEBRA a sketch writes
 * (base/graph/query.js): from / walk / where / as. Nothing here is special-cased by id, which is the only
 * way "a domain brings its own questions" is a built thing rather than a claimed one. If the algebra
 * cannot express a question, the algebra is wrong - not the question.
 *
 *   at 'node'   needs somewhere to stand      at 'graph'  a whole-corpus question
 *
 * Nothing here renders. A question returns what it found; how that looks is the viewer's business,
 * which is why the same `impact` reads as a tree in the compass and a layered DAG in the graph
 * without either of them owning the answer.
 */

import { run } from "./query.js";
import { WELL_FORMED_REPRODUCES as NAV_WELL_FORMED_REPRODUCES } from "./nav.js";

/**
 * kton SPEC §9's reader rule lives in the base now (nav.js claimMatch applies it to every reproduces
 * claim, whatever a question says); re-exported for configurations and tools that name it.
 */
export const WELL_FORMED_REPRODUCES = NAV_WELL_FORMED_REPRODUCES;

/** How many nodes a cone question reaches - cheap, and what a button needs to show a count. */
export function countFor(G, q, node) {
    if (q.as !== "cone" || !node) return 0;
    return run(G, q, { node, depth: 1 }).count;
}

/**
 * Ask a question.
 *
 * A thin layer over base/graph/query.js: questions are written in the algebra a configuration
 * writes, so nothing here branches on an id. What is left is the shape the viewers already
 * expect - `head` for a worklist, the named tallies for a card - which is presentation vocabulary,
 * not a second way to compute an answer.
 */
export function ask(G, q, { node = null, depth = Infinity, budget = 400 } = {}) {
    const r = run(G, q, { node, depth, budget });

    if (r.as === "card") {
        const c = r.counts || {};
        return { id: q.id, kind: "card", claims: r.claims.length,
                 approve: c.approve || 0, reject: c.reject || 0, reproducedBy: c.reproducedBy || 0,
                 counts: c, byPredicate: r.byPredicate };
    }
    if (r.as === "cone") return { id: q.id, kind: "cone", ...r };
    // a tally is its own shape. Falling through to the list branch handed back `list: undefined`
    // under a list's label, and the reader tripped over it - the same mistake as stamping a cone
    // with `as`, one layer up.
    if (r.as === "count") return { id: q.id, kind: "count", n: r.n, of: r.of };
    return { id: q.id, kind: "list", list: r.list || [], total: r.of,
             head: { missing: r.n, of: r.of, confirmed: r.of - r.n, found: r.n } };
}

/**
 * The catalogue for a view configuration: its questions, and nothing built in (ADR-001 step 5).
 *
 * The five that used to live here (inputs, impact, trust, signoff, repro) are written in the
 * configurations (sketches/*.json) in the same algebra; a domain names its own worklist by naming a
 * predicate, not by writing code. A question without `at`, `from` or `as` is a worklist over fotons.
 */
export function catalogue(spec) {
    const byId = new Map();
    for (const q of (spec && spec.questions) || []) byId.set(q.id, { at: "graph", from: "fotons", as: "list", ...byId.get(q.id), ...q });
    return [...byId.values()];
}
