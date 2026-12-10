# Sourced by seed.sh (in a subshell: a failure here leaves flow G out and breaks nothing else). Flow G: a window that holds the lanes claims ONLY through
# git federation sources (ADR-027): two users, user-a and user-b, each with a checkout of their own (repo-g-user-a, repo-g-user-b: the sidecar reaches
# every repo-* folder) that pushes to a bare repository (gitfed/user-a.git, gitfed/user-b.git); the window's registry, repo-g, has no lanes claims of its
# own, two sources of kind git (file:// remotes, branch master) and the users' keys in tier agent. No hub, no mirror.
#   user-a: two open requests (one qa, one ops), an announcement with its done
#   user-b: one open request (qa), one proposal (qa) with two options
GF="$E2E/gitfed"
G="$E2E/repo-g"
mkdir -p "$GF"
git -c init.defaultBranch=master init -q --bare "$GF/user-a.git"
git -c init.defaultBranch=master init -q --bare "$GF/user-b.git"
# a user's checkout: a registry of its own that pushes to its bare repository (the plain git backend: repo.remote)
user() { # user <name>: prints nothing; the lanes scope's id goes to $GF/<name>.scope
  d="$E2E/repo-g-$1"
  mkdir -p "$d"
  cd "$d"
  git -c init.defaultBranch=master init -q
  git config user.email "$1@example.org"
  git config user.name "$1"
  git commit -q --allow-empty -m "$1's registry"
  git remote add origin "file://$GF/$1.git"
  cockpit init >/dev/null
  cp "$VOCAB"/templates/*.json .kton/templates/
  VOCAB="$VOCAB" node -e '
const fs=require("fs");const p=".kton/cockpit.config.json";const c=JSON.parse(fs.readFileSync(p));
c.persist=Object.assign(c.persist||{},{share:true});
c.query={image:"oci://oxigraph/oxigraph@sha256:10677fb643f8c5a7bfb03dd8f7971c79a84b01e795c24201c8cfa12fd569f1c0"};
c.claims=c.claims||{};
const names=fs.readdirSync(process.env.VOCAB+"/templates").filter(f=>f.endsWith(".json")).map(f=>f.slice(0,-5));
c.claims.allowedTemplates=[...new Set([...(c.claims.allowedTemplates||[]),...names])];
fs.writeFileSync(p,JSON.stringify(c,null,2));'
  cockpit keygen "$1" >/dev/null
  cockpit install "$E2E/vocab-package" --allow --json >/dev/null
  id=$(cockpit scope seed lanes 2>&1 | sed -n 's/.*"lanes": "\(sha256:[0-9a-f]*\)".*/\1/p')
  [ -n "$id" ] || { echo "gitfed: the lanes scope of $1 was not seeded" >&2; exit 1; }
  node -e 'const fs=require("fs");const p=".kton/cockpit.config.json";const c=JSON.parse(fs.readFileSync(p));c.claims=c.claims||{};c.claims.scopes=Object.assign(c.claims.scopes||{},{lanes:process.argv[1]});fs.writeFileSync(p,JSON.stringify(c,null,2));' "$id"
  echo "$id" > "$GF/$1.scope"
}
say_as() { # say_as <template> <subject> <fields...>: in the current user's checkout, into its lanes scope; prints the claim id
  cockpit say "$@" --scope lanes --json | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>console.log(JSON.parse(s).claimId))'
}
publish() { # commit the registry (its keys and claims) and push it to the bare repository
  git add -A .kton
  git commit -q -m "claims" || true
  cockpit sync >/dev/null
}
user user-a
SA=$(cat "$GF/user-a.scope")
GA1=$(say_as requests "$SA" area=qa title="Check the release notes" text="Please check the notes of the next release." why="gitfed seed")
GA2=$(say_as requests "$SA" area=ops title="Rotate the test certificate" text="The test certificate expires next month." why="gitfed seed")
GAN=$(say_as announces "$SA" area=qa title="Already answered" text="This one has a done." why="gitfed seed")
say_as done "$GAN" answers="$GAN" outcome="Read and closed." >/dev/null
publish
user user-b
SB=$(cat "$GF/user-b.scope")
GB1=$(say_as requests "$SB" area=qa title="Confirm the test plan" text="Please confirm the plan." why="gitfed seed")
GP1=$(say_as proposes "$SB" area=qa title="Which build goes to qualification?" text="Two candidates are ready." why="gitfed seed" \
  options='[{"id":"a","label":"Build 39","consequence":"the build the test system runs"},{"id":"b","label":"Build 41","consequence":"newer"}]' recommended=a)
publish

# the window: lanes claims only through the two git sources
mkdir -p "$G"
cd "$G"
git -c init.defaultBranch=master init -q
git config user.email qa@example.org
git config user.name qa
git commit -q --allow-empty -m "the window's registry: no lanes claims of its own"
git remote add origin https://github.com/qa/workbench-e2e-g.git
cockpit init >/dev/null
cp -R "$E2E/repo/.kton/keys/." .kton/keys/
cp "$E2E/repo/.kton/local/identity.json" .kton/local/identity.json
rm -f .kton/keys/agent/qa-decider-claims.pub .kton/keys/agent/qa-decider.pub   # no look-alike here
cp "$VOCAB"/templates/*.json .kton/templates/
GF="$GF" SA="$SA" SB="$SB" VOCAB="$VOCAB" node -e '
const fs=require("fs");const p=".kton/cockpit.config.json";const c=JSON.parse(fs.readFileSync(p));
c.repo={owner:"qa",name:"workbench-e2e-g"};c.persist=Object.assign(c.persist||{},{share:false});
c.query={image:"oci://oxigraph/oxigraph@sha256:10677fb643f8c5a7bfb03dd8f7971c79a84b01e795c24201c8cfa12fd569f1c0"};
c.trust=Object.assign(c.trust||{},{tiers:["self","agent"]});c.claims=c.claims||{};
const names=fs.readdirSync(process.env.VOCAB+"/templates").filter(f=>f.endsWith(".json")).map(f=>f.slice(0,-5));
c.claims.allowedTemplates=[...new Set([...(c.claims.allowedTemplates||[]),...names])];
c.claims.scopes={"lanes-a":process.env.SA,"lanes-b":process.env.SB};
c.federation={sources:[{name:"user-a",remote:"file://"+process.env.GF+"/user-a.git",branch:"master"},{name:"user-b",remote:"file://"+process.env.GF+"/user-b.git",branch:"master"}]};
fs.writeFileSync(p,JSON.stringify(c,null,2));'
cockpit install "$E2E/vocab-package" --allow --json >/dev/null
cockpit federation pull >/dev/null
cockpit trust add agent user-a --yes >/dev/null
cockpit trust add agent user-b --yes >/dev/null
cockpit federation pull >/dev/null
# the window's identity: the person key, as in the other registries
cat > "$E2E/gitfed.json" <<JSON
{"userA": "$E2E/repo-g-user-a", "userB": "$E2E/repo-g-user-b", "scopeA": "$SA", "scopeB": "$SB", "requestsA": ["$GA1", "$GA2"], "announce": "$GAN", "requestB": "$GB1", "proposal": "$GP1"}
JSON
cd "$E2E/repo"
