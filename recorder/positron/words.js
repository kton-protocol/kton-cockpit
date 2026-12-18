// The person's words about a step (description and rationale) on their way from the story to the cockpit.
// They become signed claims (templates "describes" and "rationale") about the step's foton. Where they cannot
// be signed (the repository does not admit a template, the draft or the record cannot be read) the publish is
// refused with the reason and the fix: the words are never dropped silently (regression 16.12.: they turned
// into shell comments and the story said "Published").
'use strict';

const sq = (s) => "'" + String(s).replace(/'/g, "'\\''") + "'";

// wordsOf: the note as {description, rationale}, trimmed (a note may be a plain string: the description).
function wordsOf(note) {
  const n = typeof note === 'string' ? { description: note } : (note || {});
  return { description: String(n.description || '').trim(), rationale: String(n.rationale || '').trim() };
}

const TEMPLATES = [['describes', 'description'], ['rationale', 'rationale']];

// claimLines: the `cockpit claim <template> '<json>'` lines for the words the repository admits, and the
// words it does not admit ({template, words}): those must not be published without them.
function claimLines(note, allowed) {
  const w = wordsOf(note);
  const lines = [], refused = [];
  for (const [t, f] of TEMPLATES) {
    if (!w[f]) continue;
    if (allowed && allowed[t]) lines.push(`cockpit claim ${t} ` + sq(JSON.stringify(w[f])));
    else refused.push({ template: t, words: w[f] });
  }
  return { lines, refused };
}

// unsaidOf: the words of one step that cannot be signed, as entries for refusal().
const unsaidOf = (step, refused) => refused.map((r) => ({ step, template: r.template, words: r.words }));

// refusal: what the story says when words would be lost, with the fix. Nothing has run.
function refusal(unsaid, repo) {
  const notAdmitted = [...new Set(unsaid.filter((u) => !u.why).map((u) => u.template))];
  const parts = [];
  if (notAdmitted.length) {
    parts.push(`this repository does not admit the claim template${notAdmitted.length > 1 ? 's' : ''} ${notAdmitted.join(' and ')}, ` +
      `so the words of ${[...new Set(unsaid.filter((u) => !u.why).map((u) => u.step))].join(', ')} would not be signed. ` +
      `Run \`cockpit recorder record on\` in ${repo} (it admits describes and rationale), then publish again`);
  }
  for (const u of unsaid.filter((x) => x.why)) parts.push(`${u.step}: ${u.why}`);
  return `nothing was published: ${parts.join('; ')}`;
}

// unsq: the text a line quotes for the shell ('…', an apostrophe as '\''), as the lines are written (sq);
// anything else is refused: the lines are run without a shell, so no other shell syntax can be meant
function unsq(s) {
  if (!/^'(?:[^']|'\\'')*'$/.test(s)) throw new Error(`kton: not a quoted argument, refused (the lines run without a shell): ${s}`);
  return s.slice(1, -1).replace(/'\\''/g, "'");
}

// sayRequest: the say request for `cockpit claim <template> '<json>'` about foton: a JSON object is the fields
// themselves (based-on names a foton), anything else the field "value"
const sayRequest = (template, v, foton) => JSON.stringify({ template, subject: foton, fields: v && typeof v === 'object' && !Array.isArray(v) ? v : { value: v } });

// steps: the story's publish lines as calls of the cockpit (runsteps.js), run one after the other; a claim and
// model-claims are about the foton the last publish made. c runs publish, cs runs say (a core verb), mc runs
// model-claims: each {exe, args} with the command word last in args (improveCmd), the line's argument after it.
function steps(text, c, cs, mc) {
  const out = [];
  for (const line of String(text).split('\n')) {
    if (line.startsWith('cockpit publish ')) out.push({ kind: 'publish', exe: c.exe, args: [...c.args, unsq(line.slice('cockpit publish '.length))] });
    else if (line.startsWith('cockpit say ')) out.push({ kind: 'say', exe: cs.exe, args: [...cs.args, unsq(line.slice('cockpit say '.length))] }); // about a foton already in kton
    else if (line === 'cockpit model-claims') {
      // not recorded (no shim, no trace log), and its failure stops nothing
      out.push({ kind: 'claim', what: 'model-claims', about: true, none: 'skip', mayFail: true, exe: mc.exe, args: (f) => [...mc.args, f],
        env: (e) => { delete e.LD_PRELOAD; e.KTON_TRACE_LOG = ''; return e; } });
    } else if (line.startsWith('cockpit claim ')) {
      const [, template, t] = line.match(/^cockpit claim (\S+) (.*)$/s);
      const v = JSON.parse(unsq(t));
      // a claim needs the foton the publish made: without one it fails loudly, it does not skip
      out.push({ kind: 'claim', what: template, about: true, none: 'fail', noneSays: `no foton to say ${template} about (the publish gave no answer)`,
        exe: cs.exe, args: (f) => [...cs.args, sayRequest(template, v, f)] });
    } else if (line.trim()) out.push({ kind: 'comment', text: line });
  }
  return out;
}

module.exports = { sq, unsq, wordsOf, claimLines, unsaidOf, refusal, sayRequest, steps };
