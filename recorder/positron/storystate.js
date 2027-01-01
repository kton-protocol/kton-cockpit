// The story view's published state, from the cockpit the CLI story uses (`cockpit recorder check-in <file> --json`
// and `cockpit recorder story <file> --json`), so the editor and the terminal say the same after a check-in
// (beta run 16.12., run 4: the editor offered "Check in nm_data.csv (1 new step)" for a step checked in with its
// words, and showed no words; the story of a run `cockpit improve nmfe75` published did not open at all).
'use strict';
const path = require('path');
const fs = require('fs');
const crypto = require('crypto');

// hashNow: the sha256 of a file as it is now (hex), '' when it cannot be read.
const hashNow = (f) => { try { return crypto.createHash('sha256').update(fs.readFileSync(f)).digest('hex'); } catch (e) { return ''; } };
const bare = (h) => String(h || '').replace(/^sha256:/, '');

const first = (v) => (Array.isArray(v) ? v.filter(Boolean)[0] : v) || '';
const short = (id) => String(id || '').replace(/^sha256:/, '').slice(0, 12);

// fromCheckIn: per story step (key session/task) whether the CLI counts it checked in, and what the story shows
// under it (a plan entry of action "exists": the step and the person's words, as kton holds them).
//   steps:    ktonwatch's story steps ({session, task, writes: project-relative paths, hashes: their sha256 as written})
//   project:  the folder those paths are relative to; repo: the cockpit repository
//   checkIn:  check-in --json ({checkedIn: [{id, command, path}], new: [...]})
//   made:     per checked-in id, the CLI story's step that made its path ({id, cmd, description[], rationale[]})
function fromCheckIn(steps, project, repo, checkIn, made) {
  const done = {}, plan = {};
  const byPath = new Map();
  for (const c of (checkIn && checkIn.checkedIn) || []) byPath.set(c.path, c);
  for (const s of steps || []) {
    if (s.hand) continue;
    const key = s.session + '/' + s.task;
    if (s.published && s.published.foton) { // taken from kton's record, not from a recording: check-in's list need not reach up to it
      done[key] = true;
      plan[key] = { action: 'exists', text: `checked in as ${short(s.published.foton)} (${s.published.cmd || ''})`, foton: s.published.foton };
    }
    for (const [i, w] of (s.writes || []).entries()) {
      const rel = path.relative(repo, path.resolve(project, w)).split(path.sep).join('/');
      const c = byPath.get(rel);
      if (!c) continue;
      // check-in names the file as it is now: a step that wrote other bytes to that path (an earlier run) is not
      // the checked-in one (ktonwatch's hashes[i] is the hash of writes[i]); unreadable or no hash: by the path
      const h = hashNow(path.resolve(project, w));
      if (h && s.hashes && s.hashes[i] && bare(s.hashes[i]) !== h) continue;
      done[key] = true;
      const m = (made && made[c.id]) || {};
      const d = first(m.description), r = first(m.rationale);
      plan[key] = { action: 'exists', text: `checked in as ${short(c.id)} (${m.cmd || c.command || ''})`, foton: c.id,
        ...(d ? { description: { value: d } } : {}), ...(r ? { rationale: { value: r } } : {}) };
      break;
    }
  }
  return { done, plan };
}

// reproductionsFor: of the kept reproductions in improve ({tree, target, steps: [{outputs: [{path}]}]}), those about the
// file rel: of its lineage, of everything ("all"), or, where one step was run again and no target is named, of a step
// that made it.
const reproductionsFor = (all, rel) => all.filter((r) => (r.target ? r.target === rel || r.target === 'all'
  : r.all || (r.steps || []).some((s) => (s.outputs || []).some((o) => o.path === rel))));

// mergePlan: the backend's preview (improve: cockpit improve plan) with what the CLI says is checked in; a step the
// preview does not know as published takes the CLI's entry, so it shows as in kton with its words.
function mergePlan(plan, cli) {
  const keys = Object.keys((cli && cli.plan) || {});
  if (!keys.length) return plan;
  const base = plan && !plan.error && typeof plan === 'object' ? { ...plan } : {};
  for (const k of keys) if (!base[k] || base[k].action !== 'exists') base[k] = cli.plan[k];
  return base;
}

const esc = (s) => String(s == null ? '' : s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

// roleLabel: what a step of `cockpit recorder story --json` is to the file: it made it, made one of its inputs
// further up the chain (upstream), or read it.
const roleLabel = { made: 'made by', upstream: 'upstream: made an input, by', read: 'read by' };

// cliStoryHtml: the story of a file ktonwatch has no recording of (a run a `cockpit improve` call published, a
// colleague's check-out), as `cockpit recorder story --json` gives it: each published step with its words and
// inputs. Read-only; check-in and reproduce stay in the terminal.
function cliStoryHtml(s, why) {
  const steps = (s && s.steps) || [];
  const rows = steps.map((st) => `<section class="step">
  <h3>${esc(roleLabel[st.role] || 'read by')} <code>${esc(st.cmd || '')}</code> <span class="muted">${esc(short(st.id))}</span></h3>
  ${st.owner && !st.owner.mine && (st.owner.name || st.owner.id) ? `<div class="pub"><span class="nl">Step of</span> ${esc(st.owner.name || st.owner.id)}</div>` : ''}
  ${(st.description || []).map((d) => `<div class="pub"><span class="nl">Description</span> ${esc(d)}</div>`).join('')}
  ${(st.rationale || []).map((d) => `<div class="pub"><span class="nl">Rationale</span> ${esc(d)}</div>`).join('')}
  <ul>${(st.inputs || []).map((i) => `<li>in <code>${esc(i.path)}</code>${i.used ? ` used ${esc(short(i.used))}` : ''}${i.hereHash && i.hereHash === i.hash ? ' (same here)' : i.hereHash ? ' (differs here)' : ' (not here)'}</li>`).join('')}</ul>
</section>`).join('\n');
  return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline';">
<style>body{font-family:var(--vscode-font-family,sans-serif);padding:16px}.muted{opacity:.7}.nl{font-weight:600;margin-right:.5em}.step{margin:12px 0}</style></head><body>
<h2>How ${esc(s && s.path)} came about <span class="muted">· ${esc(short(s && s.hash))}</span></h2>
<p class="muted">From kton (cockpit recorder story): ${esc(why || 'this machine has no recording of it')}.</p>
${rows || '<p>No published step made or read it as it is now.</p>'}
</body></html>`;
}

module.exports = { fromCheckIn, reproductionsFor, mergePlan, cliStoryHtml, esc };
