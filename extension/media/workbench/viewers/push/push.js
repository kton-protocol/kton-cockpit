// "Push OK per branch": the commits of a branch that are not on origin/<branch>, each with its review, and the one host act
// that pushes them. The shell reads git and the reviews and hands the block its model in `options.push` (src/push.ts); the
// block only draws it and sends the host act's intent. Answer first: the header says how many commits and how many have no
// review; the act and the reason it is off sit in the header, above the list. At most two lines per commit; nothing scrolls
// sideways. A commit without a review says "no review" in the warning colour and comes first; reviewed ones are muted.
//
// options (set by the shell): push {repo, branch, target, state, header, rows[{sha, short, subject, reviewer?, reviewId?}],
// act?{label, disabled?}}. The use declares one host act (the window maps its command line); its tooltip ends with that line.

const LAST = new Map(); // use key -> the last failure text of the act, kept while the block is drawn anew

const shellQuote = (s) => (s !== "" && /^[A-Za-z0-9_@%+=:,./-]+$/.test(s) ? s : `'${String(s).replace(/'/g, `'\\''`)}'`);
/** The act's line as the window maps it, with the push row's values in, for the tooltip ("CLI: git push origin main"). */
export function cliLine(act, m) {
  if (!Array.isArray(act.argv)) return "";
  // a line that pushes `${sha}` with no sha known would read as a delete (":refs/heads/…"): no line is shown then
  if (!m.headSha && act.argv.some((el) => String(el).includes("${sha}"))) return "";
  const row = { repo: m.repo, branch: m.branch, target: m.target, sha: m.headSha ?? "" };
  const vals = { sha: row.sha }; // `${sha}` is always there: the head commit the block checked
  for (const [name, src] of Object.entries(act.holes ?? {})) vals[name] = typeof src === "string" && src.startsWith("row.") ? String(row[src.slice(4)] ?? "") : String(src);
  return act.argv.map((el) => shellQuote(el.replace(/\$\{([A-Za-z_][A-Za-z0-9_]*)\}/g, (_x, n) => (Object.prototype.hasOwnProperty.call(vals, n) ? vals[n] : "")))).join(" ");
}

export function mount(el, ctx) {
  const esc = ctx.kit.esc;
  const m = ctx.use.options?.push;
  if (!m || typeof m !== "object") {
    el.innerHTML = `<p class="kton-muted" data-push-empty>${esc(ctx.use.options?.emptyText || "Nothing to show yet.")}</p>`;
    return;
  }
  const act = (ctx.use.blockActs ?? ctx.use.acts ?? []).find((a) => a.intent === "host");
  const failed = LAST.get(ctx.use.key);
  const off = m.act?.disabled;
  // the act is the window's to map (.kton/local/host.json): without a mapping there is no button, and the block says so
  const unmapped = m.act && !act ? `Push is not set up in this window: map ${m.actId ?? "the push act"} in .kton/local/host.json` : "";
  const line = act ? cliLine(act, m) : "";
  const tip = [m.act?.label, off, line ? `CLI: ${line}` : ""].filter(Boolean).join("\n");
  const rows = (m.rows ?? [])
    .map((r) => {
      const l2 = r.reviewer === undefined ? `<span class="push-l2 push-missing" data-testid="push-no-review">no review</span>` : `<span class="push-l2 kton-muted">${esc(r.reviewer)}${r.reviewId ? ` · ${esc(r.reviewId)}` : ""}</span>`;
      return `<li class="push-row" data-state="${r.reviewer === undefined ? "missing" : "reviewed"}"><span class="push-l1"><code>${esc(r.short)}</code> ${esc(r.subject)}</span>${l2}</li>`;
    })
    .join("");
  el.innerHTML =
    `<section class="push" data-push data-state="${esc(m.state)}">` +
    `<header class="push-head"><p class="push-title" data-testid="push-header">${esc(m.header)}</p>` +
    (unmapped ? `<p class="push-why push-muted kton-muted" data-testid="push-why">${esc(unmapped)}</p>` : "") +
    (m.act && act ? `<div class="push-act"><button type="button" class="primary" data-push-act data-testid="push-act"${off ? " disabled" : ""} data-tip="${esc(tip)}">${esc(m.act.label)}</button>${off ? `<span class="push-why" data-testid="push-why">${esc(off)}</span>` : ""}<span class="push-out push-missing" data-push-out data-testid="push-out">${failed ? esc(failed) : ""}</span></div>` : "") +
    `</header>${rows ? `<ol class="push-rows">${rows}</ol>` : ""}</section>`;
  const b = el.querySelector?.("[data-push-act]");
  if (!b || !act) return;
  b.addEventListener("click", () => {
    if (b.disabled) return;
    b.disabled = true;
    LAST.delete(ctx.use.key);
    const out = el.querySelector("[data-push-out]");
    if (out) out.textContent = "Pushing…";
    // the host checks again at run time and says what changed; success re-reads the block (a new set), failure is kept here
    ctx.intent({ kind: "host", act: act.id, target: m.target }).then((res) => {
      b.disabled = !!off;
      if (res?.refused) LAST.set(ctx.use.key, String(res.refused.why ?? res.refused));
      else if (res?.result?.host && res.result.host.ok === false) LAST.set(ctx.use.key, `Not pushed: ${res.result.host.line ?? "the command failed"}`);
      const o2 = el.querySelector("[data-push-out]");
      if (o2) o2.textContent = LAST.get(ctx.use.key) ?? "";
    });
  });
}
