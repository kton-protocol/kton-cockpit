// The story of one file on one page: a line per script or session (what went in, what came out,
// what ran), hand edits as lines of their own, and what kton already has greyed out. Details only
// on request. Data comes from the extension (ktonwatch's /api/story plus what kton holds).
(function () {
  const vscode = acquireVsCodeApi();
  const root = document.getElementById("root");
  let S = null, published = {}, sameResult = {}, notes = {}, cockpitRepo = false, open = {}, plan = null, busy = null, result = null, improve = false, wfRepros = [];
  // the story editor (MH 20./21.11.): one step at a time; edited = recorded steps the person corrected
  let editing = null, edited = {}, proposals = null, openNotes = {};

  const esc = (s) => String(s ?? "").replace(/[&<>"]/g, (c) => ({"&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;"}[c]));
  // one form for times and dates, 24 h (userinterface F7): "16:00", "Mon 23.11."
  const two = (x) => String(x).padStart(2, "0");
  const clock = (ns) => { const d = new Date(ns / 1e6); return `${two(d.getHours())}:${two(d.getMinutes())}`; };
  const day = (ns) => { const d = new Date(ns / 1e6); return `${["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"][d.getDay()]} ${two(d.getDate())}.${two(d.getMonth() + 1)}.`; };
  const skey = (s) => s.session + "/" + s.task;
  const base = (p) => p.split("/").pop();
  const short = (p) => (p.startsWith("/") ? base(p) : p);
  const noteOf = (k) => { const n = notes[k]; return typeof n === "string" ? {description: n, rationale: ""} : {description: (n && n.description) || "", rationale: (n && n.rationale) || ""}; };
  const relp = (p) => (p.startsWith(S.repo + "/") ? p.slice(S.repo.length + 1) : p);
  const targetRel = () => relp(S.target.path);

  // chapters: consecutive steps of the same script (or console) in the same session
  function chapters() {
    const out = [];
    for (const s of S.steps) {
      const where = s.where.replace(/^chunk \S+ of /, "");
      const last = out[out.length - 1];
      if (last && !s.hand && !last.hand && !s.declared && !last.declared && last.session === s.session && last.where === where) last.steps.push(s);
      else out.push({session: s.session, where, hand: !!s.hand, declared: s.declared || "", steps: [s]});
    }
    for (const c of out) {
      c.key = c.hand || c.declared ? skey(c.steps[0]) : c.session + "/" + c.where;
      // a line's note: kept per step (session/task, as the MCP tools write it); a line written
      // before that kept it under the line's own key. Read from wherever it is, written back there.
      c.noteKey = [...c.steps.map(skey), c.key].find((k) => notes[k]) || skey(c.steps[0]);
      c.path = c.steps.filter((s) => s.on_path);
      c.when = c.steps[0].when_ns;
    }
    // files: what each chapter took in that it did not make itself, and what it handed on
    const target = targetRel();
    out.forEach((c, i) => {
      const made = new Set(), ins = [], outs = [];
      for (const s of c.path) {
        for (const r of s.reads || []) if (!made.has(r) && !ins.includes(r)) ins.push(r);
        for (const w of s.writes || []) made.add(w);
      }
      const later = new Set(out.slice(i + 1).flatMap((d) => (d.hand ? d.steps[0].reads : d.path.flatMap((s) => s.reads || []))));
      for (const w of made) if ((later.has(w) || w === target) && !outs.includes(w)) outs.push(w);
      c.ins = ins; c.outs = outs;
      c.tools = [...new Set(c.path.flatMap((s) => s.tools || []))].filter((t) => t !== "Rscript");
      c.warn = [...new Set(c.path.flatMap((s) => (s.warnings || []).filter((w) => !/ran but could not/.test(w))))];
      c.failed = c.steps.filter((s) => s.error).length;
      // what the latest reproduction gave for the chapter's steps; a deviation is a warning
      const rs = c.path.map((s) => s.repro).filter(Boolean);
      c.repro = rs.length ? {when: rs[0].when, same: rs.every((r) => r.same),
        different: [...new Set(rs.flatMap((r) => r.different || []))], notProduced: [...new Set(rs.flatMap((r) => r.not_produced || []))]} : null;
      // the deviating outputs of the latest reproduction, with what a diff needs
      const last = (S.reproductions || [])[0];
      const mine = new Set(c.path.map(skey));
      c.devs = last ? (last.steps || []).filter((s) => mine.has(s.session + "/" + s.task))
        .flatMap((s) => (s.outputs || []).filter((o) => !o.same).map((o) => ({...o, dir: last.dir}))) : [];
      if (c.repro) for (const f of c.repro.different) c.warn.push(`${f} came out with other bytes in the reproduction`);
      if (c.repro) for (const f of c.repro.notProduced) c.warn.push(`${f} was not produced in the reproduction`);
      // a file is in kton when the step that wrote it is; the line when all it handed on is
      c.kton = new Set(c.path.filter((s) => published[skey(s)]).flatMap((s) => s.writes || []));
      c.inKton = c.outs.length > 0 && c.outs.every((w) => c.kton.has(w));
      // the same result is in kton, but computed from other inputs: this run of it is not
      c.sameResult = !c.inKton && c.path.some((s) => sameResult[skey(s)]) &&
        c.path.filter((s) => (s.writes || []).length).every((s) => published[skey(s)] || sameResult[skey(s)]);
      c.kton.all = c.inKton;
    });
    return out.filter((c) => c.hand || c.path.length);
  }

  const files = (xs, max, kton) => {
    max = max || 4;
    const shown = xs.slice(0, max).map((x) => `<span class="f" title="${esc(x)}${kton && kton.has(x) ? " – already in kton" : ""}">${esc(short(x))}${kton && kton.has(x) && !kton.all ? " ✓" : ""}</span>`).join("");
    return shown + (xs.length > max ? `<span class="more" title="${esc(xs.slice(max).join("\n"))}">+${xs.length - max}</span>` : "");
  };

  function headline(cs) {
    const v = S.verdict, hands = cs.filter((c) => c.hand).length;
    const scripts = new Set(cs.filter((c) => !c.hand && c.where.startsWith("script ")).map((c) => c.where)).size;
    const consoles = cs.filter((c) => c.where === "console").length;
    const shell = cs.filter((c) => c.where.startsWith("$ ")).length;
    const parts = [];
    if (scripts) parts.push(`${scripts} script${scripts > 1 ? "s" : ""}`);
    if (consoles) parts.push(`${consoles}× console`);
    if (shell) parts.push(`${shell} command${shell > 1 ? "s" : ""} in the shell`);
    if (hands) parts.push(`${hands} change${hands > 1 ? "s" : ""} by hand`);
    const how = {
      "scripts": `Recomputable with <code>${esc(v.command || "")}</code>.`,
      "scripts-with-gaps": hands ? "Recomputable except for the change by hand." : "Recomputable, with gaps.",
      "scripts-need-session": "The script needs what was in the session before.",
      "interactive": "Made in the console, without a script.",
    }[v.kind] || "";
    return `${parts.join(", ")}. ${how}`;
  }

  // what Publish does in improve for this line's steps (cockpit-improve plan): one line under the step
  const planOf = (c) => (plan && plan !== "pending" && !plan.error ? (c.path || c.steps || []).map((s) => plan[skey(s)]).filter(Boolean) : []);
  function planLine(c) {
    if (c.hand) return "";
    return planOf(c).map((p) => (p.action === "exists" ? publishedInfo(p) : `<div class="plan ${esc(p.action)}" title="${esc(p.reason || "")}">${improve ? "improve" : "kton"}: ${esc(p.text)}</div>`) +
      (p.warning ? `<div class="plan-warn">⚠ ${esc(p.warning)}</div>` : "")).join("");
  }
  // beside Publish: what the lines without ✓ will do in improve, counted
  // a published step: what kton holds about it (the person's words with who/when, based-on, marks) and its
  // improve step; with improve, improve holds the identities (MH 12.11.: no signatures there)
  function publishedInfo(p) {
    // who: the person's name; a bare key id (key:…) says nothing to a reader, so only the date shows
    const who = (x) => (x.by && !/^key:/.test(x.by) ? x.by : "");
    const w = (x, label) => x && x.value ? `<div class="pub"><span class="nl">${label}</span> ${esc(x.value)}${who(x) || x.at ? ` <span class="muted" title="${esc([x.by, x.at].filter(Boolean).join(", "))}">· ${esc(who(x))}${who(x) && x.at ? ", " : ""}${esc((x.at || "").slice(0, 10))}</span>` : ""}</div>` : "";
    const label = {"base-model": "BASE", base: "BASE", "final-model": "FINAL", final: "FINAL", "key-step": "KEY", key: "KEY", "not-followed": "NOT FOLLOWED"};
    const marks = (p.marks || []).map((m) => `<span class="mark ${esc((label[m] || m).toLowerCase().replace(/ /g, "-"))}">${esc(label[m] || m.toUpperCase())}</span>`).join(" ");
    const based = p.basedOn ? `<span class="muted">based on ${esc(p.basedOn.run || p.basedOn.path || "")}</span>` : "";
    const id = (e) => String(e || "").split(":").pop(); // <server>-<port>:ST-292174 → ST-292174
    const step = p.step ? (p.step.url ? `<a href="${esc(p.step.url)}" title="${esc(p.step.entity || "")}">${esc(p.step.name || "")} (${esc(id(p.step.entity))})</a>` : `${esc(p.step.name || "")} (${esc(id(p.step.entity))})`) : "";
    return `<div class="plan exists">${improve ? "improve" : "kton"}: ${step || esc(p.text)} ${based} ${marks}</div>${w(p.description, "Description")}${w(p.rationale, "Rationale")}`;
  }
  // a long step (NONMEM: about a minute) shows its seconds, without rendering the story again
  let ticking = null;
  function tick() {
    if (ticking) return;
    ticking = setInterval(() => {
      if (!busy) { clearInterval(ticking); ticking = null; return; }
      const e = document.getElementById("elapsed");
      const s = Math.round((Date.now() - (busy.since || Date.now())) / 1000);
      if (e) e.textContent = s >= 3 ? `${s} s` : "";
    }, 1000);
  }
  function planSummary(todo) {
    if (plan === "pending") return `<span class="plan-sum"><span class="spin"></span> checking ${improve ? "improve" : "kton"} …</span>`;
    if (!improve) { const v = todo.flatMap((c) => planOf(c)).filter((p) => p.action === "version" && !p.unlinked).length; return v ? `<span class="plan-sum">In kton: ${v} new version${v > 1 ? "s" : ""}, based on the previous one</span>` : ""; }
    if (!plan) return "";
    if (plan.error) return `<span class="muted plan-sum" title="${esc(plan.error)}">improve preview not available</span>`;
    const n = {};
    for (const c of todo) for (const p of planOf(c)) n[p.action] = (n[p.action] || 0) + 1;
    const say = { root: "new root step", version: "child of its previous version", derived: "child of the run it is based on", exists: "already in improve", skip: "skipped" };
    const parts = Object.keys(say).filter((a) => n[a]).map((a) => `${n[a]} ${say[a]}${n[a] > 1 && a === "root" ? "s" : ""}`);
    const warned = todo.flatMap((c) => planOf(c)).filter((p) => p.warning).length;
    return (parts.length ? `<span class="plan-sum">In improve: ${esc(parts.join(", "))}</span>` : "") +
      (warned ? `<span class="plan-sum plan-warn" title="the control stream's header and what New run copied disagree; see the steps">⚠ ${warned} to check</span>` : "");
  }

  function line(c) {
    const note = noteOf(c.noteKey);
    const field = (f, ph) => `<div class="note ${note[f] ? "" : "empty"}" contenteditable="true" data-k="${esc(c.noteKey)}" data-f="${f}" data-ph="${ph}">${esc(note[f])}</div>`;
    // the dot: blue, green when in kton, orange for a hand edit, the warning colour when the step
    // has a warning (a file it used was changed or overwritten since), also over green
    const cls = [c.hand ? "hand" : c.declared ? "declared" : c.inKton ? "done" : "", c.warn.length ? "warned" : ""].filter(Boolean).join(" ");
    const what = c.hand
      ? `<span class="f w">${esc(c.steps[0].reads[0])}</span> changed by hand <span class="muted">· not recorded</span>`
      : c.declared ? `${files(c.ins)} <span class="arrow">→</span> ${files(c.outs.length ? c.outs : c.steps[0].writes || [], 4, c.kton)} <span class="badge" title="not recorded: declared afterwards (${esc(c.declared)}); published with that mark">declared</span>`
      : `${files(c.ins)} <span class="arrow">→</span>${c.tools.length ? ` <span class="tool">${esc(c.tools.join(", "))}</span> <span class="arrow">→</span>` : ""} ${c.outs.length ? files(c.outs, 4, c.kton) : '<span class="muted" title="this step wrote no file that a later step of this story read: whatever it handed on stayed in the R session (objects), or nothing at all">no files handed on</span>'}`;
    const rp = c.repro;
    const flags = [c.inKton ? '<span class="ok" title="already in kton">✓ in kton</span>' : "",
      c.sameResult ? '<span class="same" title="kton has these output bytes, but from a run with other inputs: the change upstream did not reach this result. This run is not in kton yet.">= same result as in kton</span>' : "",
      rp ? (rp.same ? `<span class="ok" title="the reproduction of ${esc(stamp(rp.when))} gave the same bytes">✓ reproduced</span>`
        : `<span class="warn" title="reproduction of ${esc(stamp(rp.when))}">≠ ${esc([...rp.different.map(short), ...rp.notProduced.map((f) => short(f) + " missing")].join(", "))}</span>`) : "",
      c.warn.length ? `<span class="warn" title="${esc(c.warn.join("\n"))}">⚠ ${c.warn.length}</span>` : "",
      c.failed ? `<span class="muted" title="failed commands, without effect">${c.failed}× failed</span>` : ""].filter(Boolean).join(" ");
    const details = open[c.key] ? `<div class="details">
        ${c.warn.map((w) => `<div class="warn">⚠ ${esc(w)}</div>`).join("")}
        ${c.steps.map((s) => `<div class="cmd ${s.on_path ? "" : "off"}"><span class="when">${s.published ? "kton" : clock(s.when_ns)}</span> <code>${esc((s.code || s.sentence).split("\n")[0])}</code>${(s.writes || []).length ? ` → ${files(s.writes, 3)}` : ""}${s.error ? ' <span class="warn">fails</span>' : ""}${editable(s) && !c.declared ? ` <button class="link edit" data-s="${esc(s.session)}" data-t="${esc(s.task)}">edit</button>${edited[skey(s)] ? ' <span class="pill muted-pill" title="you corrected this step in the editor">corrected</span>' : ""}` : ""}</div>`).join("")}
      </div>` : "";
    // a recorded line with one step that made something: Edit beside it; a line of several steps: per command (details)
    const writers = c.path.filter(editable);
    const editBtn = c.hand || c.inKton ? "" : c.declared
      ? `<button class="link edit" data-s="${esc(c.steps[0].session)}" data-t="${esc(c.steps[0].task)}">edit</button> <button class="link undeclare" data-id="${esc(c.steps[0].task)}">remove</button>`
      : writers.length === 1 ? `<button class="link edit" data-s="${esc(writers[0].session)}" data-t="${esc(writers[0].task)}">edit</button>${edited[skey(writers[0])] ? ' <span class="pill muted-pill" title="you corrected this step in the editor">corrected</span>' : ""}` : "";
    const editor = editing && c.steps.some((s) => skey(s) === editing.key) ? editorBlock() : "";
    // deviating outputs, each with a diff when both versions exist
    const devs = (c.devs || []).length ? `<div class="devs">${c.devs.map((o, i) => `<div class="dev"><span class="warn">≠</span> <span class="f">${esc(relp(o.path))}</span>
      ${o.reproduced ? `<span class="muted">${esc(o.recorded.slice(0, 8))} → ${esc(o.reproduced.slice(0, 8))}</span> <button class="link diff" data-k="${esc(c.key)}" data-i="${i}">open diff</button>` : '<span class="muted">not produced</span>'}</div>`).join("")}</div>` : "";
    return `<li class="${cls}" data-k="${esc(c.key)}">
      <div class="t" ${c.steps[0].published ? 'title="published in kton, recorded elsewhere (another folder or person): its foton says what ran"' : ""}>${c.hand || c.declared ? "✎" : c.steps[0].published ? "kton" : clock(c.when)}</div>
      <div class="body">
        <div class="head">${c.where.startsWith("$ ") ? `<code class="cmdline">${esc(c.where)}</code>` : `<b>${esc(c.hand ? "by hand" : c.declared ? c.where : c.where.replace(/^script /, ""))}</b>`} ${what} ${flags}
          ${c.hand || c.declared ? "" : `<button class="link tog">${open[c.key] ? "less" : `${c.steps.length} command${c.steps.length === 1 ? "" : "s"}`}</button>`} ${editBtn}</div>
        ${c.declared ? `<div class="muted"><code>${esc(c.steps[0].code || c.steps[0].sentence)}</code></div>` : ""}
        ${valuesRow(c)}
        ${(c.path || []).flatMap((s) => s.derived_from || []).map((o) => `<div class="derived" title="pharmpy calls recorded in the console; Publish signs this step as a child step (pmx/parent-step) of the step that made ${esc(o.from)}"><span class="muted">child step of</span> <span class="f">${esc(short(o.from))}</span> <span class="muted">→ ${esc(short(o.output))}${(o.via || []).length ? " · " + esc(o.via.join(", ")) : ""}</span></div>`).join("")}
        ${editor}
        ${devs}
        ${planLine(c)}
        ${details}
        ${note.description || note.rationale || openNotes[c.noteKey] ? `<div class="notes ${c.inKton && !note.description && !note.rationale ? "quiet" : ""}">
          <span class="nl">Description</span>${field("description", c.hand ? "What did you change?" : "What was done here?")}
          <span class="nl">Rationale</span>${field("rationale", c.hand ? "Why was the change needed?" : "Why this way?")}
        </div>` : `<button class="ghost small addnote" data-k="${esc(c.noteKey)}">Add description and rationale</button>`}
      </div></li>`;
  }

  // a reproduction is an event of the story: its own line, at its date, after the steps
  const stamp = (iso) => { const d = new Date(iso); return `${two(d.getDate())}.${two(d.getMonth() + 1)}. ${two(d.getHours())}:${two(d.getMinutes())}`; };
  function reproLine(r) {
    const bad = (r.steps || []).filter((s) => (s.outputs || []).some((o) => !o.same)).length;
    const what = r.same ? `the same bytes${bad ? `, though ${bad} step${bad > 1 ? "s" : ""} on the way deviated` : ""}`
      : r.reproduced ? `other bytes (${esc(r.reproduced.slice(0, 12))} instead of ${esc(r.recorded.slice(0, 12))}), ${bad} step${bad === 1 ? "" : "s"} deviated`
      : "not produced";
    return `<li class="${r.same && !bad ? "repro" : "repro warned"}">
      <div class="t">${esc(stamp(r.when))}</div>
      <div class="body"><div class="head"><b>Reproduced</b> in an empty folder: ${what} <span class="muted">· ${r.seconds} s</span></div></div></li>`;
  }

  // a reproduction of the workflow in improve (cockpit-improve reproduce --workflow|--all --tree): per step
  // reproduces / differs / failed, the new step beside the original, and where a difference began
  function workflowRepro(r) {
    const steps = r.steps || [];
    const count = (st) => steps.filter((x) => x.state === st).length;
    const sum = r.summary || {reproduces: count("reproduces"), differs: count("differs"), failed: count("failed")};
    const link = (x, label) => (x && x.url ? `<a href="${esc(x.url)}" title="${esc(x.entity || "")}">${esc(label || x.name || String(x.entity || "").split(":").pop())}</a>`
      : x ? esc(label || x.name || String(x.entity || "").split(":").pop()) : "");
    const icon = {reproduces: "✓", differs: "≠", failed: "✗"};
    const how = {bytes: "same bytes", normaliser: "same after NONMEM's normaliser", ofv: "same OFV"};
    const row = (x) => {
      const bad = (x.outputs || []).filter((o) => !o.same);
      // where a difference began: an output whose inputs already differed upstream names them (becauseOf);
      // a differing output without them began here
      const ups = [...new Set([].concat(x.becauseOf || [], ...bad.map((o) => o.becauseOf || [])).map((b) => (typeof b === "string" ? b : (b.call || b.step || b.path || ""))))].filter(Boolean);
      const why = x.state !== "differs" ? "" : ups.length
        ? `<div class="muted">because ${ups.map(esc).join(", ")} already differed upstream</div>`
        : `<div class="warn">differs here, its inputs were the same: this is where it began</div>`;
      const envOf = (e) => (e ? Object.values(e).filter(Boolean).join(" ") : "");
      const env = x.environment && x.state !== "reproduces" ? `<div class="muted">recorded: ${esc(envOf(x.environment.recorded) || "?")} · reproduced: ${esc(envOf(x.environment.reproduced) || "?")}</div>` : "";
      const rerun = !r.local && (x.state === "failed" || x.state === "differs") ? `<button class="secondary small" data-rerun="${x.i}" data-tree="${esc(r.tree)}" ${busy ? "disabled" : ""} title="run this step again in improve (cockpit-improve reproduce --resume ${esc(r.tree)} --step ${x.i})">Re-run</button>` : "";
      const ofv = x.ofv ? `<div class="${x.ofv.same ? "muted" : "warn"}">OFV ${x.ofv.same ? "the same" : "differs"}: ${esc(x.ofv.recorded || "")}${x.ofv.same ? "" : " → " + esc(x.ofv.reproduced || "")}</div>` : "";
      // a difference is a finding: both versions, and the person's decision (MH 12.11.)
      const dec = (o) => (r.decisions || {})[`${x.i}:${o.path}`];
      const finding = (o) => {
        const d = dec(o);
        const btn = (t, label, title) => `<button class="secondary small" data-f="${t}" data-tree="${esc(r.tree)}" data-i="${x.i}" data-path="${esc(o.path)}" title="${esc(title)}">${label}</button>`;
        return `<div class="finding"><span>${esc(o.path)}${o.reproduced ? "" : " (not produced)"}</span>
          ${btn("compareFinding", "Compare", "both versions side by side")}
          ${d && d.decision === "accepted" ? `<span class="ok" title="${esc(d.at || "")}">✓ accepted: ${esc(d.reason)}${d.note ? "" : " <span class=\"muted\">(kept here; not said)</span>"}</span>`
            : `${btn("acceptFinding", "Accept…", "accept it as an environment difference, with your reason (a note about the step)")}
               ${d && d.decision === "investigate" ? `<span class="warn">investigating</span>` : btn("investigateFinding", "Investigate", "mark it to look into, and compare")}`}</div>`;
      };
      const outs = bad.length ? bad.map(finding).join("")
        : (x.outputs || []).length ? `<div class="muted">${esc([...new Set((x.outputs || []).map((o) => how[o.how] || "same bytes"))].join(", "))}</div>` : "";
      return `<tr class="${esc(x.state || "")}"><td>${icon[x.state] || "·"}</td><td><code>${esc(x.call || (x.outputs || []).map((o) => o.path).join(", "))}</code> ${rerun}${why}${env}${ofv}${outs}${x.detail ? `<div class="muted">${esc(x.detail)}</div>` : ""}</td>
        <td>${link(typeof x.step === "object" ? x.step : x.entity ? {entity: x.entity} : null)}</td><td>${link(x.original)}</td></tr>`;
    };
    return `<section class="wfrepro">
      <h2>${r.local ? "Reproduced locally" : "Reproduced in improve"} <span class="muted">· ${r.local ? "" : "tree "}${esc(r.tree || "")}${r.target === "all" || (!r.target && r.all) ? " · everything published" : ""}${r.finishedAt || r.when ? " · " + esc(stamp(r.finishedAt || r.when)) : ""}${r.treeUrl ? ` · <a href="${esc(r.treeUrl)}">open in improve</a>` : ""}</span></h2>
      <div class="${sum.differs || sum.failed ? "warn" : "ok"}">${sum.reproduces || 0} reproduce, ${sum.differs || 0} differ${sum.differsOwn != null && sum.differs ? ` (${sum.differsOwn} where it began)` : ""}, ${sum.failed || 0} failed</div>
      <table><thead><tr><th></th><th>step</th><th>reproduction</th><th>original</th></tr></thead><tbody>${steps.map(row).join("")}</tbody></table>
    </section>`;
  }

  function markdown(cs) {
    let md = `# How ${targetRel()} came about\n\n${headline(cs).replace(/<\/?code>/g, "`")}\n\n`;
    for (const ps of chains()) md += `In ${ps[0].levels.map((l) => l.name).join(" › ")}, from ${ps.map((p) => short(p.path) + " (" + p.foton + ")").join(", ")}\n\n`;
    for (const c of cs) {
      md += c.hand ? `- ✎ **${c.steps[0].reads[0]} changed by hand** (not recorded)`
        : `- ${clock(c.when)} **${c.where.replace(/^script /, "")}**: ${c.ins.join(", ")} → ${c.tools.length ? c.tools.join(", ") + " → " : ""}${c.outs.join(", ") || "–"}${c.inKton ? " ✓ in kton" : c.sameResult ? " = same result as in kton, from other inputs" : ""}`;
      const n = noteOf(c.noteKey);
      md += "\n";
      if (n.description) md += `  - *Description:* ${n.description.replace(/\n/g, "\n    ")}\n`;
      if (n.rationale) md += `  - *Rationale:* ${n.rationale.replace(/\n/g, "\n    ")}\n`;
    }
    for (const r of (S.reproductions || []).slice(0, 1)) {
      md += `- ${stamp(r.when)} **Reproduced** in an empty folder: ${r.same ? "the same bytes" : r.reproduced ? "other bytes" : "not produced"}\n`;
      for (const s of r.steps || []) for (const o of s.outputs || []) if (!o.same) md += `  - ${short(o.path)}: ${o.reproduced ? "other bytes" : "not produced"}\n`;
    }
    if ((S.gaps || []).length) md += `\n**Gaps:**\n${S.gaps.map((g) => "- " + g).join("\n")}\n`;
    return md;
  }

  // where the story's sources reside: per scope chain the sources whose bytes a federated
  // repository published (innermost first); the rest folded into one line
  function chains() {
    const by = {};
    for (const p of S.context || []) if ((p.levels || []).length) (by[p.levels.map((l) => l.name).join(" › ")] = by[p.levels.map((l) => l.name).join(" › ")] || []).push(p);
    return Object.values(by);
  }
  function contextLine() {
    const ctx = S.context || [], ch = chains(), others = ctx.filter((p) => !(p.levels || []).length);
    if (!ctx.length) return "";
    const rows = ch.map((ps) => `<div class="ctx"><span class="muted">in</span> ${ps[0].levels.map((l) =>
      `<span class="lvl" title="scope ${esc(l.scope)}, seed found in ${esc(l.source)}">${esc(l.name)}</span>`).join(' <span class="muted">›</span> ')}
      <span class="muted">· from ${ps.map((p) => `<span title="published by ${esc(p.published_by)} as ${esc(p.foton)}">${esc(short(p.path))}</span>`).join(", ")}</span></div>`);
    if (others.length) rows.push(`<details class="ctx"><summary class="muted">${others.length} source${others.length > 1 ? "s" : ""} not placed in a context</summary>${others.map((p) => `<div class="muted"><span class="f">${esc(short(p.path))}</span> ${esc(p.note || "")}</div>`).join("")}</details>`);
    return rows.join("");
  }

  // the R values a line left (the last state of each name): new or changed and not saved is what may need saving;
  // a value the person's filter skipped says why (MH 21.11.)
  function valuesRow(c) {
    const by = {};
    for (const s of c.path || c.steps || []) for (const v of s.values || []) by[v.name] = v;
    const vs = Object.values(by);
    if (!vs.length) return "";
    const one = (v) => {
      if (v.skip) return `<span class="val skipped" title="not hashed: ${esc(v.skip)} (kton.recorder R value filter)"><code>${esc(v.name)}</code> <span class="muted">${esc(v.skip)}</span></span>`;
      const st = v.state === "same" ? "unchanged" : v.state || "";
      const act = v.saved ? `<span class="pill ok-pill" title="${esc(v.saved)}">saved</span>`
        : v.state === "same" ? "" : `<button class="ghost small savev" data-n="${esc(v.name)}" data-h="${esc(v.hash)}" title="saveRDS in the R console, as objects/${esc(v.name)}-${esc((v.hash || "").slice(4, 12))}.rds; recorded as a step">Save</button>`;
      return `<span class="val ${esc(v.state || "")}" title="${esc(v.desc)} · ${esc(v.hash || "")}"><code>${esc(v.name)}</code> <span class="muted">${esc(st)}</span> ${act}</span>`;
    };
    return `<div class="values"><span class="muted">values</span> ${vs.map(one).join(" ")}</div>`;
  }

  // a step the editor can correct: recorded, it made something, not in kton yet
  const editable = (s) => !s.hand && !s.published && (s.writes || []).length > 0 && !published[skey(s)];

  // the editor: what the step used and made, and what was done. One primary action (Save); the person's
  // correction is kept beside the recording, never in it, and every publish reads the step through it
  function editorBlock() {
    const e = editing;
    if (e.loading) return `<section class="editor"><span class="spin"></span> reading the step …</section>`;
    if (e.error) return `<section class="editor"><div class="warn">The step's draft could not be read: ${esc(e.error)}</div><button class="ghost" id="ed-cancel">Close</button></section>`;
    const list = (field, ph) => {
      const fs = e[field];
      const rows = fs.map((f, i) => `<label class="ed-file ${f.use ? "" : "unused"}"><input type="checkbox" data-field="${field}" data-i="${i}" ${f.use ? "checked" : ""}> <span class="f">${esc(f.path)}</span>${f.note ? ` <span class="muted">· ${esc(f.note)}</span>` : ""}</label>`).join("");
      return `<div class="ed-group"><h4>${field === "inputs" ? "Used" : "Made"}</h4><div class="muted">${ph}</div>
        ${rows || `<div class="empty">${field === "inputs" ? "No input yet. A step may use none; add the files it read." : "No output yet: a step is published by what it made. Add the files it wrote."}</div>`}
        <button class="secondary small" data-pick="${field}">Add files…</button></div>`;
    };
    const head = e.kind === "new" ? (e.declared ? "A reconstructed step" : "A step by hand") : e.kind === "declared" ? "Your declared step" : "Correct this step";
    const sub = e.kind === "recorded" ? "As recorded, with your corrections; the recording itself stays."
      : e.declared ? "Check it; kept, it is published as declared, with the files as they are now."
      : "Not recorded: published as declared by hand, with the files as they are now.";
    const nOut = e.outputs.filter((f) => f.use).length;
    return `<section class="editor" aria-label="${esc(head)}">
      <h3>${esc(head)}</h3><div class="muted">${esc(sub)}</div>
      ${list("inputs", "The files the step read. Unticked ones are left out.")}
      ${list("outputs", "The files the step wrote.")}
      <div class="ed-group"><h4>What was done</h4><textarea id="ed-cmd" rows="2" placeholder="the command, or in words what you did">${esc(e.cmd)}</textarea></div>
      <div class="ed-actions">
        <button id="ed-save" ${nOut && e.cmd.trim() && changedEdit(e) ? "" : "disabled"} title="${!nOut ? "a step needs at least one output" : changedEdit(e) ? "" : "nothing changed yet"}">Save</button>
        ${e.kind === "recorded" && e.wasEdited ? `<button class="secondary" id="ed-reset" title="forget the correction: the step as recorded">Back to the recording</button>` : ""}
        <button class="ghost" id="ed-cancel">Cancel</button>
      </div></section>`;
  }
  // what the editor opened with, to tell whether anything changed (Save stays disabled until it did)
  const editSig = (e) => JSON.stringify([e.inputs, e.outputs, e.cmd]);
  const changedEdit = (e) => e.kind === "new" || editSig(e) !== e.orig;
  function startEdit(session, task) {
    editing = {key: session + "/" + task, session, task, kind: session === "declared" ? "declared" : "recorded", loading: true, wasEdited: !!edited[session + "/" + task]};
    render();
    vscode.postMessage({type: "draft", session, task});
  }
  function startNew(from) {
    const t = targetRel();
    editing = from
      ? {key: "new", kind: "new", prop: from.i, declared: "heuristic:" + from.name, inputs: from.p.inputs.map((x) => ({path: x, use: true})), outputs: from.p.outputs.map((x) => ({path: x, use: true})), cmd: from.p.cmd}
      : {key: "new", kind: "new", inputs: [], outputs: [{path: t, use: true}], cmd: ""};
    render();
  }
  // what a heuristic proposed: each to check in the editor, or a refusal with its reason
  function proposalsBlock() {
    if (!proposals) return "";
    const ok = proposals.list.filter((p) => !p.refused), bad = proposals.list.filter((p) => p.refused);
    const rows = ok.map((p, i) => editing && editing.prop === proposals.list.indexOf(p) ? `<li class="prop">${editorBlock()}</li>` : `<li class="prop">${files(p.inputs)} <span class="arrow">→</span> ${files(p.outputs)} <code>${esc(p.cmd)}</code>${p.note ? ` <span class="muted">· ${esc(p.note)}</span>` : ""}
      <button class="secondary small" data-prop="${proposals.list.indexOf(p)}" ${editing ? `disabled title="${waitEdit}"` : ""}>Check and keep…</button></li>`).join("");
    return `<section class="proposals"><h3>Proposed by <span class="f" title="published as declared: heuristic:${esc(proposals.name)}">${esc(proposals.name)}</span></h3>
      <div class="muted">Reconstructed from the files, not recorded. Check one; kept, it is published as declared.</div>
      ${proposals.error ? `<div class="warn">${esc(proposals.error)}</div>` : ""}
      ${ok.length ? `<ol class="props">${rows}</ol>` : proposals.error ? "" : `<div class="empty">${esc(proposals.name)} found nothing to propose in this workspace.</div>`}
      ${bad.length ? `<details><summary>${bad.length} not offered</summary>${bad.map((p) => `<div class="muted">${esc(p.cmd || "?")}: ${esc(p.refused)}</div>`).join("")}</details>` : ""}
      <button class="ghost" id="props-close">Close</button></section>`;
  }
  function wireEditor() {
    if (!editing || editing.loading) return;
    for (const b of root.querySelectorAll(".ed-file input")) b.onchange = () => { editing[b.dataset.field][+b.dataset.i].use = b.checked; render(); };
    for (const b of root.querySelectorAll("button[data-pick]")) b.onclick = () => vscode.postMessage({type: "pick", field: b.dataset.pick});
    const cmd = document.getElementById("ed-cmd");
    if (cmd) cmd.oninput = () => { editing.cmd = cmd.value; const sv = document.getElementById("ed-save"); if (sv) sv.disabled = !(editing.outputs.some((f) => f.use) && cmd.value.trim() && changedEdit(editing)); };
    const cancel = document.getElementById("ed-cancel");
    if (cancel) cancel.onclick = () => { editing = null; render(); };
    const reset = document.getElementById("ed-reset");
    if (reset) reset.onclick = () => { vscode.postMessage({type: "resetEdit", key: editing.key}); editing = null; };
    const save = document.getElementById("ed-save");
    if (save) save.onclick = () => {
      const used = (f) => editing[f].filter((x) => x.use).map((x) => x.path);
      if (editing.kind === "recorded") vscode.postMessage({type: "saveEdit", key: editing.key, inputs: used("inputs"), outputs: used("outputs"), cmd: editing.cmd});
      else vscode.postMessage({type: "declare", id: editing.kind === "declared" ? editing.task : "", declared: editing.declared || "", inputs: used("inputs"), outputs: used("outputs"), cmd: editing.cmd});
      editing = null;
      busy = {what: "edit", text: "Keeping your step …"}; render();
    };
  }

  const waitEdit = "a step is open in the editor: save or cancel it first";

  function render() {
    const cs = chapters();
    const days = new Set(cs.map((c) => day(c.when)));
    const todo = cs.filter((c) => !c.hand && !c.inKton && (c.declared || c.path.some((s) => (s.writes || []).length)));
    root.innerHTML = `<main class="one">
      <header>
        <h1>${esc(targetRel())}</h1>
        <div class="sub">${headline(cs)} <span class="muted">${[...days].join(" – ")}</span></div>
        ${contextLine()}
        <div class="actions">
          ${busy ? `<span class="busy"><span class="spin"></span> ${esc(busy.text)} <span id="elapsed" class="muted"></span></span>` : result ? `<span class="${result.ok ? "ok" : "warn"}">${result.ok ? "✓" : "⚠"} ${esc(result.text)}</span>` : ""}
          <button class="secondary" id="repro" ${busy || editing ? "disabled" : ""} title="${editing ? waitEdit : "source files and scripts into an empty folder, run there, compare the hash"}">Reproduce</button>
          ${improve ? `<button class="secondary" id="reproimp" ${busy || editing || !cockpitRepo ? "disabled" : ""} title="every step of this file's lineage (or everything published) again in improve, in a new tree you name; the original tree stays untouched">Reproduce in improve…</button>`
            : cockpitRepo ? `<button class="secondary" id="reproimp" ${busy || editing ? "disabled" : ""} title="every step of this file's lineage again, locally in an empty folder (NONMEM in its container), compared step by step">Reproduce the workflow…</button>` : ""}
          ${planSummary(todo)}
          <button id="publish" ${busy || editing || !cockpitRepo || !todo.length ? "disabled" : ""} title="${editing ? waitEdit : cockpitRepo ? "check in every step without ✓ (cockpit publish, in the terminal), with its description and rationale" : "no cockpit repo (cockpit init)"}">Check in ${esc(targetRel().split("/").pop())}${todo.length ? ` (${todo.length} new step${todo.length === 1 ? "" : "s"})` : ""}</button>
          <button class="secondary" id="inkton" ${cockpitRepo ? "" : "disabled"} title="${cockpitRepo ? "kton-web beside the story: what was recorded and what is signed, in one graph, centred on this file (kton-web verifies the records)" : "no cockpit repo (cockpit init)"}">In kton</button>
          ${/\.html?$/i.test(targetRel()) ? `<button class="secondary" id="rendered" title="the page as it renders (Live Preview, beside the story; it only reads the file)">Show rendered</button>` : ""}
          <button class="secondary" id="save">Markdown</button>
          <button class="ghost" id="ed-new" ${cockpitRepo && !editing ? "" : "disabled"} title="a step nobody recorded: you name what it used and made; it is published as declared by hand">Add a step by hand…</button>
          <button class="ghost" id="heur" ${cockpitRepo && !busy && !editing ? "" : "disabled"} title="a script you register reads the workspace and proposes steps nobody recorded; you check each before keeping it">Reconstruct with…</button>
        </div>
      </header>
      ${editing && editing.kind === "new" && editing.prop === undefined ? editorBlock() : ""}
      ${proposalsBlock()}
      <ol class="story">${cs.map(line).join("")}${(S.reproductions || []).slice(0, 1).map(reproLine).join("")}</ol>
      ${wfRepros.slice(0, 1).map(workflowRepro).join("")}
      ${(S.gaps || []).length ? `<details class="gaps"><summary>${S.gaps.length} gap${S.gaps.length > 1 ? "s" : ""} in the recording</summary>${S.gaps.map((g) => `<div class="warn">${esc(g)}</div>`).join("")}</details>` : ""}
    </main>`;
    for (const b of root.querySelectorAll("button.diff")) b.onclick = () => {
      const c = cs.find((x) => x.key === b.dataset.k), o = c && c.devs[+b.dataset.i];
      if (o) vscode.postMessage({type: "diff", path: o.path, recorded: o.recorded, reproduced: o.reproduced, dir: o.dir});
    };
    for (const b of root.querySelectorAll("button.edit")) b.onclick = () => startEdit(b.dataset.s, b.dataset.t);
    for (const b of root.querySelectorAll("button.addnote")) b.onclick = () => { openNotes[b.dataset.k] = true; render(); const n = root.querySelector(`.note[data-k="${CSS.escape(b.dataset.k)}"]`); if (n) n.focus(); };
    for (const b of root.querySelectorAll("button.savev")) b.onclick = () => { b.disabled = true; vscode.postMessage({type: "saveValue", name: b.dataset.n, hash: b.dataset.h}); };
    for (const b of root.querySelectorAll("button.undeclare")) b.onclick = () => vscode.postMessage({type: "undeclare", id: b.dataset.id});
    const nb = document.getElementById("ed-new");
    if (nb) nb.onclick = () => startNew();
    const hb = document.getElementById("heur");
    if (hb) hb.onclick = () => vscode.postMessage({type: "heuristics"});
    for (const b of root.querySelectorAll("button[data-prop]")) b.onclick = () => startNew({name: proposals.name, i: +b.dataset.prop, p: proposals.list[+b.dataset.prop]});
    const pc = document.getElementById("props-close");
    if (pc) pc.onclick = () => { proposals = null; render(); };
    wireEditor();
    for (const b of root.querySelectorAll("button.tog")) b.onclick = (e) => { const k = e.target.closest("li").dataset.k; open[k] = !open[k]; render(); };
    for (const n of root.querySelectorAll(".note")) {
      n.oninput = () => {
        n.classList.toggle("empty", !n.textContent.trim());
        notes[n.dataset.k] = Object.assign(noteOf(n.dataset.k), {[n.dataset.f]: n.innerText.trim()});
        clearTimeout(n._t); n._t = setTimeout(() => vscode.postMessage({type: "note", key: n.dataset.k, note: notes[n.dataset.k]}), 400);
      };
    }
    const rb = document.getElementById("rendered");
    if (rb) rb.onclick = () => vscode.postMessage({type: "showRendered"});
    for (const b of document.querySelectorAll("button[data-rerun]")) b.onclick = () => {
      if (busy) return;
      busy = {what: "reproduce", text: "Re-running step " + b.dataset.rerun + " …", since: Date.now()}; result = null; render(); tick();
      vscode.postMessage({type: "rerunStep", tree: b.dataset.tree, i: Number(b.dataset.rerun)});
    };
    for (const b of document.querySelectorAll("button[data-f]")) b.onclick = () =>
      vscode.postMessage({type: b.dataset.f, tree: b.dataset.tree, i: Number(b.dataset.i), path: b.dataset.path});
    const ri = document.getElementById("reproimp");
    if (ri) ri.onclick = () => {
      if (busy) return; // already running: a second click does nothing
      busy = {what: "reproduce", text: "Reproduce in improve …", since: Date.now()}; result = null; render(); tick();
      vscode.postMessage({type: "reproduceWorkflow"});
    };
    document.getElementById("repro").onclick = () => {
      if (busy) return; // already running: a second click does nothing
      busy = {what: "reproduce", text: "Starting the reproduction …"}; result = null; render();
      vscode.postMessage({type: "reproduce"});
    };
    document.getElementById("save").onclick = () => vscode.postMessage({type: "save", markdown: markdown(cs)});
    document.getElementById("inkton").onclick = () => vscode.postMessage({type: "inkton"});
    document.getElementById("publish").onclick = () => {
      if (busy) return; // already running: a second click does nothing, no second publish
      busy = {what: "publish", text: "Preparing the publish …"}; result = null; render();
      const steps = [];
      for (const c of cs) {
        if (c.inKton) {
          // already in kton (a NONMEM run the improve shim published): the words written here are signed about it
          const n = noteOf(c.noteKey), s = c.path.find((x) => (x.writes || []).length);
          if (s && ((n.description || "").trim() || (n.rationale || "").trim()))
            steps.push({inKton: true, session: s.session, task: s.task, where: s.where, sentence: s.sentence, hashes: s.hashes || [], note: n});
          continue;
        }
        if (c.hand) { steps.push({hand: true, sentence: c.steps[0].sentence, note: noteOf(c.noteKey)}); continue; }
        if (c.declared) { const s = c.steps[0]; if (!published[skey(s)]) steps.push({session: s.session, task: s.task, where: s.where, sentence: s.sentence, note: noteOf(c.noteKey)}); continue; }
        c.path.filter((s) => (s.writes || []).length && !published[skey(s)]).forEach((s, i) =>
          steps.push({session: s.session, task: s.task, where: s.where, sentence: s.sentence, note: i === 0 ? noteOf(c.noteKey) : null}));
      }
      vscode.postMessage({type: "publish", steps});
    };
  }

  window.addEventListener("message", (e) => {
    const m = e.data;
    if (m.type === "story" && !window.__focusWired) { // which step's note has the focus: for an assistant (kton_current_story)
      window.__focusWired = true;
      document.addEventListener("focusin", (e) => { const k = e.target && e.target.dataset && e.target.dataset.k; if (k) vscode.postMessage({type: "focus", key: k}); });
    }
    if (m.type === "story") { S = m.story; published = m.published || {}; sameResult = m.sameResult || {}; notes = m.notes || {}; cockpitRepo = m.cockpitRepo; improve = !!m.improve; wfRepros = m.workflowRepros || []; edited = m.edited || {}; if (busy && busy.what === "edit") busy = null; render(); }
    if (m.type === "draft" && editing && editing.key === m.key) {
      const d = m.draft || {};
      if (d.error) editing = {...editing, loading: false, error: d.error};
      else editing = {...editing, loading: false, inputs: (d.inputs || []).map((f) => ({path: f.path, use: !!f.use, note: f.note || ""})),
        outputs: (d.outputs || []).map((f) => ({path: f.path, use: !!f.use, note: f.note || ""})), cmd: d.cmd || ""};
      editing.orig = editSig(editing);
      render();
    }
    if (m.type === "proposals") { busy = null; proposals = {name: m.name, list: m.proposals || [], error: m.error || ""}; render(); }
    if (m.type === "picked" && editing && !editing.loading) {
      const have = new Set(editing[m.field].map((f) => f.path));
      for (const p of m.paths || []) if (!have.has(p)) editing[m.field].push({path: p, use: true, note: "added by you"});
      render();
    }
    if (m.type === "published") { published = m.published || {}; sameResult = m.sameResult || {}; render(); }
    if (m.type === "plan") { plan = m.plan; render(); }
    if (m.type === "busy") { busy = {what: m.what, text: m.text, since: Date.now()}; render(); tick(); }
    if (m.type === "done") {
      busy = null;
      result = m.cancelled ? null : m.ok
        ? {ok: true, text: m.text || (m.what === "publish" ? (m.inTerminal ? "Publishing runs in the terminal; the story updates when it is done" : m.nothing ? "Nothing to publish" : "Published") : "Reproduced")}
        : {ok: false, text: m.what === "reproduce-workflow" && m.text ? m.text : (m.what === "publish" ? "Publish stopped: " : "Reproduce failed: ") + (m.error || "see the terminal")};
      render();
    }
  });
  vscode.postMessage({type: "ready"});
})();
