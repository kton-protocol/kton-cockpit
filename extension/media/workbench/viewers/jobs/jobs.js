// "Jobs": what the window knows of runs and requests, as a tree of the places that start them (packages, compositions, parts), each node with the badge of
// its strongest job, and the list of jobs at the picked node. ui-design's layout go (09.12.): a mark and a word for every state (never colour alone),
// failed > waiting for answer > running > queued > cancelled > done; nothing for a node without jobs. At a narrow width (container < 720 px) the tree folds
// into the path line "a › b › c ▾" once a node is picked, the list sits under the answer line, the kinds filter is behind a "Filter" button, and a job's
// detail replaces the list ("< Back"). The shell reads the runs and hands the block its model in `options.jobs` (src/jobs/model.ts); the block only draws
// it. What the person picked stays in this module (by use key) while the shell sends a new model.

const UI = new Map(); // use key -> {node, job, kinds, unfolded, filterOpen}

const MARKS = {
  running: '<path class="stroke" d="M13 8a5 5 0 0 1-8.6 3.4M3 8a5 5 0 0 1 8.6-3.4"/><path class="stroke" d="M12.6 2.8v3H9.6M3.4 13.2v-3h3"/>',
  queued: '<circle class="stroke" cx="8" cy="8" r="5.5"/>',
  done: '<path class="stroke" d="M3.5 8.6l3 3 6-7"/>',
  failed: '<circle class="fill" cx="8" cy="8" r="6"/><path class="cut" d="M5.6 5.6l4.8 4.8m0-4.8l-4.8 4.8"/>',
  cancelled: '<circle class="stroke" cx="8" cy="8" r="5.5"/><path class="stroke" d="M4.2 11.8l7.6-7.6"/>',
  // a watch (a static clock): a running request that has had no update past its limit; not a failure, not a spinner
  stale: '<circle class="stroke" cx="8" cy="8" r="5.5"/><path class="stroke" d="M8 4.8V8l2.2 1.6"/>',
  waiting: '<circle class="stroke" cx="8" cy="8" r="5.5"/><path class="stroke" d="M6.3 6.4a1.8 1.8 0 1 1 3.1 1.2c-.7.6-1.4.9-1.4 1.9"/><circle class="fill" cx="8" cy="11.5" r=".8"/>',
};
const WORDS = { running: "running", queued: "queued", done: "done", failed: "failed", cancelled: "cancelled", waiting: "waiting for answer" };

/** The codicon's shape as an inline SVG (the webview carries no icon font): the mark of a state. */
export function mark(state) {
  // the class comes from the fixed table: a state this table does not know is drawn as queued, never written raw into the markup
  const s = Object.prototype.hasOwnProperty.call(MARKS, state) ? state : "queued";
  return `<svg class="jobs-mark jobs-mark-${s}" viewBox="0 0 16 16" width="14" height="14" aria-hidden="true" focusable="false">${MARKS[s]}</svg>`;
}

/** A generated run id (run-<time>-<hex>) shows its last 8 hex; any other id shows whole (the chip cuts at the end, never at the left). */
export function chipOf(id) {
  const m = /^run-\d{8}T\d{6}Z-([0-9a-f]{8,})$/.exec(String(id));
  return m ? m[1].slice(-8) : String(id);
}

const hexOf = (id) => /^(?:sha256:|https:\/\/kton\.dev\/o\/)([0-9a-f]{64})$/.exec(String(id ?? ""))?.[1] ?? "";
const short = (id) => (hexOf(id) || String(id ?? "")).slice(0, 8);
const clock = (iso) => {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? "" : d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hour12: false });
};

/** The nodes at or below `id`, as a set of ids (the list of a node shows its jobs and those below it). */
function below(model, id) {
  const out = new Set([id]);
  for (const n of model.nodes) if (n.parent && out.has(n.parent)) out.add(n.id);
  return out;
}

/** The block's markup for a model and what the person picked (st: {node, job, kinds, unfolded, filterOpen}); pure, so it is tested without a page. */
export function html(m, st, options, esc) {
  const kinds = st.kinds ?? m.kinds;
  const nodeById = new Map(m.nodes.map((n) => [n.id, n]));
  const picked = st.node ? nodeById.get(st.node) : undefined;
  const scope = below(m, picked ? picked.id : m.nodes[0]?.id ?? "");
  const rows = m.jobs.filter((j) => scope.has(j.node) && kinds.includes(j.kind));
  const job = st.job ? m.jobs.find((j) => j.id === st.job) : undefined;

  const badge = (n) => (n.badge ? `<span class="jobs-badge" data-testid="jobs-badge" data-state="${esc(n.badge.state)}" title="${esc(`${n.badge.count} ${n.badge.word}`)}">${mark(n.badge.state)}<span class="jobs-count">${esc(n.badge.count)}</span><span class="jobs-word">${esc(n.badge.word)}</span></span>` : "");
  const tree = m.nodes
    .map(
      (n) =>
        `<li role="treeitem" aria-level="${n.depth + 1}"><button type="button" class="jobs-node${picked && picked.id === n.id ? " picked" : ""}" data-testid="jobs-node" data-node="${esc(n.id)}"${n.hidden ? ` title="${esc(`${n.hidden} more ${n.hidden === 1 ? "place" : "places"} below, not drawn at this depth`)}"` : ""} data-depth="${Math.min(n.depth, 8)}" aria-current="${picked && picked.id === n.id ? "true" : "false"}"><span class="jobs-name">${esc(n.name)}</span>${badge(n)}</button></li>`,
    )
    .join("");
  const pathLine = picked
    ? `<button type="button" class="jobs-pathline ghost" data-testid="jobs-path" aria-expanded="${st.unfolded ? "true" : "false"}">${esc(picked.path.join(" › "))} <span aria-hidden="true">${st.unfolded ? "▴" : "▾"}</span></button>`
    : "";
  const kindBox = ["ray", "request"]
    .map((k) => `<label class="jobs-kind"><input type="checkbox" data-kind="${k}"${kinds.includes(k) ? " checked" : ""}> ${k === "ray" ? "Runs" : "Requests"}</label>`)
    .join("");
  const filter = `<div class="jobs-filter-wrap"><button type="button" class="ghost jobs-filter-btn" data-testid="jobs-filter-btn" aria-expanded="${st.filterOpen ? "true" : "false"}">Filter</button><div class="jobs-filter${st.filterOpen ? " open" : ""}" data-testid="jobs-filter">${kindBox}</div></div>`;

  const row = (j) => {
    // line 1 is state · when (right) · target; line 2 is who, then the reason of a cancelled or failed job (the whole text is the tooltip)
    const by = [j.by ? `${esc(j.by)}${j.other ? ' <span class="kton-muted">· other window</span>' : ""}` : "", j.why ? `<span class="kton-muted">${esc(j.why)}</span>` : ""].filter(Boolean).join(" · ");
    const tip = [j.word, j.when, j.target, j.by, j.whyRaw ?? j.why].filter(Boolean).join(" · ");
    return `<li><button type="button" class="jobs-row${job && job.id === j.id ? " picked" : ""}" data-testid="jobs-row" data-job="${esc(j.id)}" data-state="${esc(j.state)}" title="${esc(tip)}"><span class="jobs-l1">${mark(j.stale ? "stale" : j.state)}<span class="jobs-state">${esc(j.kind === "request" && j.why === "declined" ? "declined" : (WORDS[j.state] ?? j.word))}${j.stale ? ` · <span class="jobs-stale" data-testid="jobs-stale">no update for ${esc(j.stale.for)}</span>` : ""}</span>${j.when ? `<span class="jobs-when">${esc(j.when)}</span>` : ""}${j.target ? `<span class="jobs-target">${esc(j.target)}</span>` : ""}</span>${by ? `<span class="jobs-l2">${by}</span>` : ""}</button></li>`;
  };
  const acts = picked ? picked.acts : (m.nodes[0]?.acts ?? []);
  // only the acts this node can start get a button (the first primary); an act that needs values is a muted line under the empty line, never a button
  const empty = () => {
    const startable = acts.map((a, i) => ({ a, i })).filter((x) => !x.a.needs);
    const needing = acts.filter((a) => a.needs);
    return (
      `<div class="jobs-none" data-testid="jobs-none"><p class="jobs-none-text">${esc(options?.emptyText || "No jobs from here yet.")}</p>` +
      needing.map((a) => `<p class="jobs-needs kton-muted" data-testid="jobs-needs">${esc(a.label)} needs values: start it where the act is shown</p>`).join("") +
      (startable.length ? `<div class="jobs-acts">${startable.map((x, k) => `<button type="button" class="btn ${k === 0 ? "primary" : "secondary"}" data-testid="jobs-act" data-act="${x.i}">${esc(x.a.label)}</button>`).join("")}</div>` : "") +
      `<p class="jobs-act-out kton-muted" data-testid="jobs-act-out" aria-live="polite"></p></div>`
    );
  };
  const list = rows.length ? `<ol class="jobs-rows">${rows.map(row).join("")}</ol>` : empty();

  const claimLink = (id, label) => (id ? `<button type="button" class="ghost jobs-claim" data-testid="jobs-claim" data-claim="${esc(id)}">${esc(label)} ${esc(short(id))}</button>` : "");
  const detail = job
    ? `<section class="jobs-detail" data-testid="jobs-detail" data-state="${esc(job.state)}"><button type="button" class="ghost jobs-back" data-testid="jobs-back">&lt; Back</button>` +
      `<p class="jobs-answer" data-testid="jobs-answer">${mark(job.stale ? "stale" : job.state)} ${esc(job.answer)}</p>` +
      (job.startedClaim ? `<p class="jobs-links" data-testid="jobs-started">${claimLink(job.startedClaim, "Started")}</p>` : "") +
      `<p class="jobs-meta kton-muted">${job.runId ? `<code class="jobs-chip" data-testid="jobs-run-id" title="${esc(job.runId)}">${esc(chipOf(job.runId))}</code> ` : ""}${job.start ? `started ${esc(clock(job.start))}${job.when ? ` (${esc(job.when)} ago)` : ""}` : job.when ? `${esc(job.when)} ago` : ""}${job.startedBy ? ` by ${esc(job.startedBy)}` : job.by ? ` ${esc(job.by)}` : ""}${job.slug ? ` · run <code class="jobs-chip" data-testid="jobs-slug">${esc(job.slug)}</code>` : ""}${job.other ? " · other window" : ""}${job.act ? ` · act ${esc(job.act)}` : ""}${job.history ? ` · ${esc(job.history)} earlier run${job.history === 1 ? "" : "s"}` : ""}</p>` +
      (job.request || job.answered ? `<p class="jobs-links" data-testid="jobs-links">${claimLink(job.request, "Request")}${job.request && job.answered ? " → " : ""}${claimLink(job.answered, "Answer")}</p>` : "") +
      (job.result ? `<p><button type="button" class="btn primary" data-testid="jobs-open-result" data-claim="${esc(job.result)}">Open result</button></p>` : "") +
      (job.cli ? `<p class="jobs-cli kton-muted" data-testid="jobs-cli">CLI: ${esc(job.cli)}</p>` : "") +
      `</section>`
    : "";

  const out =
    `<section class="jobs" data-jobs data-testid="jobs-block"${picked ? " data-picked" : ""}${st.unfolded ? " data-unfolded" : ""}${job ? " data-detail" : ""}>` +
    `<header class="jobs-head"><h3 class="jobs-title" data-block-title>${esc(options?.title || `Jobs · ${m.title}`)}</h3><p class="jobs-header" data-testid="jobs-header">${esc(m.header)}</p>${m.elsewhere ? `<p class="jobs-else kton-muted" data-testid="jobs-elsewhere">${esc(m.elsewhere)} not started from a view (command line, schedule)</p>` : ""}</header>` +
    filter +
    pathLine +
    `<nav class="jobs-tree" data-testid="jobs-tree" aria-label="Where jobs start"><ul role="tree">${tree}</ul></nav>` +
    `<div class="jobs-main"><div class="jobs-list" data-testid="jobs-list">${list}</div>${detail}</div>` +
    `</section>`;
  return { html: out, picked, job, rows, kinds };
}

export function mount(el, ctx) {
  const esc = ctx.kit.esc;
  const m = ctx.use.options?.jobs;
  const key = ctx.use.key;
  if (!m || typeof m !== "object" || m.ok === false) {
    el.innerHTML = `<p class="kton-muted" data-testid="jobs-empty-model">${esc(m?.why ? `No jobs view: ${m.why}.` : ctx.use.options?.emptyText || "No jobs view yet.")}</p>`;
    return;
  }
  const st = UI.get(key) ?? { node: null, job: null, kinds: null, unfolded: false, filterOpen: false };
  UI.set(key, st);
  // a node that is gone (the packages changed) is no pick
  if (st.node && !m.nodes.some((n) => n.id === st.node)) st.node = null;
  if (st.job && !m.jobs.some((j) => j.id === st.job)) st.job = null;
  const { html: markup, picked } = html(m, st, ctx.use.options ?? {}, esc);
  el.innerHTML = markup;
  const kinds = st.kinds ?? m.kinds;
  const again = () => mount(el, ctx);
  const on = (sel, fn) => {
    for (const b of el.querySelectorAll(sel)) b.addEventListener("click", (ev) => fn(b, ev));
  };
  on("[data-node]", (b) => {
    st.node = b.dataset.node;
    st.job = null;
    st.unfolded = false;
    again();
  });
  on(".jobs-pathline", () => {
    st.unfolded = !st.unfolded;
    again();
  });
  on(".jobs-filter-btn", () => {
    st.filterOpen = !st.filterOpen;
    again();
  });
  for (const c of el.querySelectorAll("input[data-kind]")) {
    c.addEventListener("change", () => {
      const now = new Set(st.kinds ?? m.kinds);
      if (c.checked) now.add(c.dataset.kind);
      else now.delete(c.dataset.kind);
      st.kinds = now.size ? [...now] : m.kinds;
      again();
    });
  }
  on("[data-job]", (b) => {
    st.job = b.dataset.job;
    again();
  });
  on(".jobs-back", () => {
    st.job = null;
    again();
  });
  on("[data-claim]", (b) => void ctx.intent({ kind: "open", uri: `https://kton.dev/o/${hexOf(b.dataset.claim)}`, claimPage: true }));
  on("[data-act]", (b) => {
    const out = el.querySelector("[data-testid=jobs-act-out]");
    if (out) out.textContent = "…";
    ctx.intent({ kind: "jobs", node: picked ? picked.id : m.nodes[0]?.id, act: Number(b.dataset.act) }).then((res) => {
      if (out) out.textContent = res?.refused ? String(res.refused.why ?? res.refused) : String(res?.result?.message ?? "");
    });
  });
}
