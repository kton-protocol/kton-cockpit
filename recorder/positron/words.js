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

// claimPy prints the say request for `cockpit claim <template> '<json>'`: about the foton the publish before it
// returned (its JSON answer, in KTON_OUT); a JSON object is the fields themselves (based-on names a foton).
const claimPy = "import json,sys; o=json.loads(sys.argv[1]); v=json.loads(sys.argv[3]); print(json.dumps({'template':sys.argv[2],'subject':o['fotonId'],'fields':v if isinstance(v,dict) else {'value':v}}))";

// shellSteps: the story's publish lines as bash steps, run one after the other with KTON_OUT = the last
// publish's answer. c runs publish, cs runs say (a core verb), mc runs model-claims (quoted prefixes).
function shellSteps(text, c, cs, mc) {
  const steps = [];
  for (const line of String(text).split('\n')) {
    if (line.startsWith('cockpit publish ')) steps.push({ kind: 'publish', cmd: c + line.slice('cockpit'.length) });
    else if (line.startsWith('cockpit say ')) steps.push({ kind: 'say', cmd: cs + line.slice('cockpit'.length) }); // about a foton already in kton
    else if (line === 'cockpit model-claims') steps.push({ kind: 'claim', cmd: `[ -n "$KTON_OUT" ] && env -u LD_PRELOAD KTON_TRACE_LOG= ${mc} model-claims "$(python3 -c ${sq("import json,sys; print(json.loads(sys.argv[1])['fotonId'])")} "$KTON_OUT")" || true` });
    else if (line.startsWith('cockpit claim ')) {
      const [, template, t] = line.match(/^cockpit claim (\S+) (.*)$/s);
      // a claim needs the foton the publish made: without one it fails loudly, it does not skip
      steps.push({ kind: 'claim', cmd: `if [ -z "$KTON_OUT" ]; then echo "kton: no foton to say ${template} about (the publish gave no answer)" >&2; exit 3; fi; ${cs} say "$(python3 -c ${sq(claimPy)} "$KTON_OUT" ${template} ${t})"` });
    } else if (line.trim()) steps.push({ kind: 'comment', cmd: line });
  }
  return steps;
}

module.exports = { sq, wordsOf, claimLines, unsaidOf, refusal, claimPy, shellSteps };
