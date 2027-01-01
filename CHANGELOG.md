# Changelog

## Unreleased

### Added

- **Check-in can leave a data file out of the store.** `cockpit recorder check-in <result> --hash-only <file>` records
  the hash of a file the steps read and does not store the file. It is repeatable and counts for this one
  check-in. Files git ignores were kept out before; this is for the others. Check-in now also says which files it did not
  store. Only where the project is kept in git: on improve the flag is refused, since a step there takes in every file
  it read. Checked by `recorder/recordermod/hashonly_test.go`.

- **`cockpit recorder status` and `checkout --list` cover the steps you ran yourself.** Both knew only what a check-out
  had brought. Status now also looks at every step whose results are in the folder, so after new source data it names the
  step that read the old data, and after that step's rerun the ones that read its result. `checkout --list` names each
  such file with its step, in lines that start with `result`; in `--json` they are in a new list `results`, and `files`
  is as before. A step run in a subfolder is found when it was checked in here with this version or a later one: its
  record does not say the folder, so check-in notes it beside the recordings. The same work in two folders is looked at
  in both. Checked by `recorder/recordermod/resultshere_test.go`.

- **Over SSH or in a container, a conversation whose window does not answer opens again with one click.** A session
  whose conversation window was closed or lost its connection says *window not answering* in the Sessions list, and
  *Open conversation* opens it again, in this window's place or on another computer. An idle conversation is ended and
  handed over; one that works on is left alone, and that is said. The old window says so when it is back: its tab is no
  longer live. It speaks of *this tab* only when it is sure which one that was. With several chat tabs, or one closed
  since, it speaks of the window, so that nobody closes another conversation by mistake. A second copy that a message
  there starts is ended at once, and that is said; the message may be missing in the conversation that goes on. *Open
  conversation* makes the tab live again there while that window is still open. A window that was open before the
  conversation was opened elsewhere shows the same and can open it again too. After a lost connection VS Code can come
  back without its extensions: if the buttons of the kton views do nothing then, use *Developer: Reload Window*. In a
  browser and in a window of this machine it is as before.

- **A rewind is carried out by the end of the next day.** deputy@1 says so now (revision 2), in its words and its README,
  so nobody has to ask the person when. Its new query `overdue` lists each rewind that the role did not carry out by then,
  in the person's time zone (`ZONE`). When the role told the person in time that it needs longer, the row says `asked` in
  place of `late`, until it is carried out. Install `packages/deputy@1` again to get it; what is signed already stays as
  it is. Checked by `TestNeutralPackages_DeputyOverdue`.

### Changed

- **`cockpit init` no longer chooses who signs.** When the key folder held exactly one key, `init` bound the checkout to
  it and put its public keys into tier `self`. In a second party's repository on the same computer that was the first
  party's key, and the `keygen` after it did not change that. `init` now names the key it finds; `cockpit keygen <name>`
  binds that key, or makes and binds a new one. Who relied on `init` alone runs `keygen` with the key's name once.
  The same after a `keygen` before `init`, which makes the keys only and says so. A checkout that signs already is as
  before. SPEC §5.6. Checked by `TestInitScaffold_ChoosesNoIdentity`, `TestKeygen_BeforeInitSaysToRunItAgain` and
  `TestInit_ASecondRepositorySignsAsTheKeyMadeThere`.
- **A decision's page shows things in the order that helps to decide.** On a page with Sign…, the conditions stand
  after the options and the recommendation.
- **The buttons on a claim's page are secondary**, and the words beside them stand clear of the focus ring.
- **The page of a proposal claim shows its options as a list**, with label and consequence, in place of raw JSON. An
  option with more than the list can show keeps its whole value.
- **Two notices say what matters first**, because VS Code cuts long ones: *Waiting for the cockpit to open <session> on
  <machine>* and *Read only, for another to decide: <title>*.
- **The workbench names a proposal's decider instead of showing the key**, when the name is certain; the key is in the
  tooltip. The status bar text for a window that stopped answering is shorter, and Remove stands apart from its condition
  on the decision page.
- **On improve, the recorder shows the id a step was published under.** A folder set up from improve holds records
  rebuilt from the steps, each with an id nobody else has, and check-in, check-out, status, restore and the story showed
  those. Now they show the published id, which its publisher and everybody else use, in text and in `--json`. In `--json`
  the step's object also has `record`, the id in this folder: `cockpit ask record` and `ask lineage` read a record by that
  one. A note, a description or a rationale about such a step is signed about the published id, and a new step names
  what it is based on by it, so others can follow both; earlier notes stay in the story. **This needs a cockpit whose
  improve module reads the published ids there (its main of 30.12.2026 or later).** With an older one, a new step based on a
  rebuilt record gets no parent in improve. Nothing changes in git. Checked by
  `recorder/recordermod/publishedids_test.go`.

### Removed

- **Three old acceptance tests** (`raute-zwei-backends`, `raute-scope`, `workflow-bedienung`): they needed files that
  are not in this repository, so nobody else could run them. The decision records that named them say so. The example
  template `reviewed` of `uat/participant-skeleton` has an `example.org` predicate.

### Fixed

- **A window no longer waits for slow queries at its start.** On a large registry the inbox waited for the query that looks
  for the answers to your requests, up to 30 seconds for each key. It is now read in the background and its answers
  appear when they are there; if it fails, it is asked again after ten minutes or on Refresh. Which lane an area or a
  signer belongs to comes from one query instead of one for each.
- **The answers to your requests are found in about a second in a large registry.** In a registry of a few thousand claims
  the query `answers-since` of threads@1 ran into the limit of 30 seconds. Every window asks it once for each key when it
  reads the inbox, so after a reload the other views waited for it. Its rows are the same. It is revision 6 of
  threads@1: install `packages/threads@1` again in the registry the windows read.
- **The editor's *Reproduce* starts a script with its arguments.** Without docker it ran `fit.R` where the recording says
  `Rscript fit.R run1`, so a script that needs its arguments made nothing. It now starts in the same folder of the copy
  too, and an argument that names a path in the project names the copy's, so it does not make the script write
  over the original. *Recomputable with* has the arguments of a script started by `system("Rscript …")` as well. kton-recorder
  0.7.6. Checked by `recorder/watch/recomputable_test.go` and `recorder/positron/noshell.test.js`.
- **`cockpit recorder checkout --list` finds newer versions in a registry of more than 1000 records.** The second
  thousand was asked for in a way the core refuses, so versions there were missing and the list said the records could
  not be read.
- **A clock that steps back no longer hides an edit from check-in.** Under WSL the clock can step back by seconds, as
  often as twice a minute. A run started just before such a step then seemed later than the next one, and check-in took a
  result edited by hand between the two without a word. The recorder's library now also notes the time since the machine
  started, which does not step, and check-in orders the runs by it. It counts for what is recorded from now on, once
  `cockpit recorder install` has put the new library in place. The Positron story still orders by the clock. Checked by
  `recorder/recordermod/clocksteps_test.go`.
- **A refusal of a recorder command says all of it.** The command line printed only the inner reason, so what the recorder
  said around it was lost: which step was not checked in, that the files are written but not committed, what was brought
  before the failure, that `cockpit recorder record on` adds a missing template, and the branch of a colleague that has the
  record. All of it is printed now, also in `--json`; codes and exit codes are as before.
- **On improve, an id the folder does not know says what to do.** Check-out, restore, select, note and review answered
  "no foton … in this repo's registry" for a step that was published after the folder was last brought up to date. The
  improve module can now add what to do about it (`UnknownHinter`, optional). Until it does, the message is as before. Checked by `recorder/recordermod/unknownhint_test.go`.
- **`session stop` says when it kept a session from coming back.** For a session that a window had opened and closed again
  at once it said "not running", as if nothing was done, though it had stopped the sweep from starting the session again.
  Now it says "not running; it stays stopped".
- **On improve, check-in names the other files that changed.** `check-in --json` lists them in `notPart`. It asked git
  alone, so in a folder set up from improve the list was empty, and when that folder lay inside a git repository it named
  that repository's files. Now the folder's own store says which files it does not hold as they are here. Folders of
  tools (`node_modules`, `renv`, `.venv`, `__pycache__`) are left out, and a deleted file is not listed. When it cannot
  be known, `notPartNote` says why. Nothing changes in git. Checked by `recorder/recordermod/notpart_test.go`.
- **Check in in the recorder's extension signs the whole story or says what is missing.** In a git project it went on after
  a step that failed, signed the later ones and ended with *kton: done*; and a step with an input or a result that had
  changed since was signed without that file. A step that cannot be signed, because one of its files is not as it was or
  its command is not known, now stops the check-in before anything is signed, and the message names it and what to do. A
  file that a correction in the story had ticked, or that came in through an R object, was signed with its new content;
  now it counts as changed too. When the cockpit refuses a step, the ones after it are not signed, and the terminal says
  how many were. The question before the check-in also names changes by hand, which are not signed. It needs the
  `ktonwatch` of this version. Checked by `words.test.js` and `runsteps.test.js` in `recorder/positron` and by
  `recorder/watch/draft_test.go`.
- **Programs joined by a pipe in a terminal are one step.** `sort a | uniq > b` typed into a terminal was two
  steps: one that read `a` and made nothing, one that made `b` from nothing, so check-in of `b` left out `a`. Now it is
  one step, `sort a | uniq`, with both files. The same holds for `tee`, for `<(…)` and `>(…)`, for `{ …; }` and `( … )`
  in a pipeline and for a loop that reads from one; what the shell did itself there stands in the command as
  `(shell commands)`. A loop is one step with all its rounds, so each of its results has the inputs of every round. What
  a terminal's own output goes into (`exec > >(tee log)`) joins nothing. A redirect is still not in the command. It works
  in Positron's terminals and where recording was switched on with `eval "$(cockpit recorder env)"` or by
  `install --profile`. There the shell itself is not recorded, so what it does itself in a pipeline
  (`while read x; do echo $x; done > b`) is not seen. This needs the new shim: run `cockpit recorder install` after the
  update and open new terminals. What was recorded before stays as it was. Checked by `recorder/recordermod/pipelines_test.go`.
- **The same bytes under the same file name in two folders are two steps again.** When one command had written `a/x.csv`
  and another `b/x.csv` with the same content from the same inputs, and the step of `a/x.csv` was published by another
  way than a check-in (`cockpit improve run`), check-in of `b/x.csv` showed it as checked in and published nothing: its
  own step was left out without a word. Check-in compared the file's name only; now it compares its path, and names only
  the step that wrote this file. Checked by `recorder/recordermod/samebytes_test.go`.
- **Check-in says when a program was started with a pipe as its input and what wrote into it was not recorded.** In
  `while read x; do echo $x | sort > b; done` the shell's own `echo` feeds `sort`, and a static program in a pipeline
  records nothing; the step of `b` then lacked that input without a word about it. Now the step has a note that names the
  program, in the list and in `--json`. It says nothing where the program that started this one, or its shell, feeds
  it itself, as an editor or `docker run -i` does, and nothing when at least one of several programs that write into
  the pipe was recorded. Nor is it said of the commands a shell reads from a pipe (`bash -s <<EOF`, `echo … | bash`):
  those are recorded. It is said of the shell's own step, as `sh` is where it is dash, because that step does not name
  the commands. A command that reads data standing among the commands themselves gets no note. This needs the new
  shim: run `cockpit recorder install` after the update and open new terminals. Checked by
  `recorder/recordermod/pipelines_test.go` and `recorder/shimtest/shim_test.go`.
- **`cockpit recorder story` asks improve about each step once.** It asked twice, each time with several requests to the
  server; the story of one file with four steps took about 25 seconds in a trial run. It also asks about up to four
  steps at the same time now. A backend's `Story` must allow that (`StoryReader`). Checked by
  `recorder/recordermod/storyasks_test.go`.
- **A story on improve no longer names the reader as the one who signed somebody else's step.** The records improve
  rebuilds in a folder are signed with that folder's key, so a colleague's story said *signed by* and the reader's own
  name. Now the line says that it is this folder's record, rebuilt here, and above it stands whose step it is in improve.
  `story --json` has `owner` for each step: `id`, `name`, `mine`, and `from`, which is `key` where the signature says it
  (git) and `backend` where improve does; it is left out when nobody can say. In git `mine` is true for the key this
  checkout signs with, not for a colleague's key that is trusted as well. `signerName` is as before. A check-out of
  several steps names the same owner. The name needs an improve module that gives it (`StepWords.Owner`). Checked by
  `recorder/recordermod/storyowner_test.go`.
- **A file that is not checked in, and one changed by hand: the recorder says more.** `cockpit recorder story` said *not
  known here* for a result that a recorded step had just made; it names that step now, and the command that checks the
  file in. When check-in refuses a result that was changed by hand, it names the step that wrote it, and how to keep the
  change or drop it. In the text, a record that improve rebuilt in this folder says *record here rebuilt and signed by*;
  *signed by* under a colleague's step was easily misread. Checked by `recorder/recordermod/notcheckedin_test.go` and
  `storyowner_test.go`.
- **The editor's story says how a result can be computed again with the arguments and the steps before.** *Recomputable
  with* left out a script's arguments (`run1 run2`), and the steps that came from kton. A run based on another stands
  below that one, and the file in which kton notes it is no longer shown as an input. The line runs as it stands, from
  the project; when a step before was typed in a console, there is none and the story names that gap. Checked by
  `recorder/watch/published_test.go`, `recomputable_test.go` and `scriptrun_test.go`.
- **The editor's story opens for a file a colleague recorded, and on improve sooner.** *kton: Story of this file* said
  *no recorded step wrote …* for a file that came with a check-out, though kton had its story. It shows that story now,
  with whose step each one is. On improve the editor no longer waits for one answer before it asks for the next, and it
  asks once for the story of a file and the steps behind it, where it asked for each step's file. The table of a
  reproduction in improve names the files and the reproduction's step when one step was run again; both places were
  empty. A tab without a story looks again when *Story of this file* is chosen again. kton-recorder 0.7.5. Checked by
  `recorder/positron/storystate.test.js`.
- **Check in, in the editor's story, signs a script run as the run.** In a terminal set up with `recorder env` each
  line of an R script is marked. The editor took the last line for the step: for `Rscript summary.R` it would have
  signed `write.csv(…)` as the command, without the files earlier lines read, and on improve it said *no tool for
  write.csv(…)*. Now the draft of any line of such a run is the whole run: the command as typed, with its arguments,
  and all it read and wrote; it is published once. A correction made on one of its lines holds for the run. `cockpit
  recorder check-in` did this already. In the same view, a step taken from kton's own record counts as checked in, so
  *Check in (1 new step)* no longer stands over a file that has none, and a single step reproduced in improve is shown
  with the files it made, not with every file. What was checked in from the editor earlier stays as it was signed.
  Checked by `recorder/watch/scriptrun_test.go` and `recorder/positron/storystate.test.js`.
- **`cockpit recorder doctor` no longer says *works* for a `ktonwatch` that does not keep this folder's recordings.** An
  older one that still runs read the list of recorded folders at its start; a folder added later is not in it, and it
  deletes what is recorded there. Doctor asked only whether it answers. Now it asks which folders it has and, when this
  one is missing, says so and what to do; `record on` says it too. Checked by `recorder/recordermod/servicefolder_test.go`.
- **A check-out that stops at a file it cannot fetch names `restore`.** A check-out brings a step with the steps it rests
  on, so it stops when one of those read a file that was kept out with `--hash-only`. When the files the step itself read
  can be had, the message now names the command that brings only them. Checked by `recorder/recordermod/review_test.go`.
- **A lane no longer stays stopped when its conversation window is closed right away.** *Open conversation* ends the
  lane's terminal program before the view starts. A window closed in between left the lane stopped until someone started
  it. Now the host's sweep starts it again when the window's hold on the lane has lapsed, after about 2 to 3 minutes. A
  lane that a person stopped stays stopped. *Open conversation* opens a session only when the cockpit can bring it back
  by itself; else the session stays as it is and the reason is said. The machine the lane runs on needs the new cockpit.
  Checked by `cockpit/sessionmod/openclosed_test.go`.
- **Status stays fast when many inputs are missing**, as in a clone without the files between: the steps that made them
  are read at once, not file by file.
- **`checkout --remove` and `--list` on improve no longer ask git** when the folder lies inside a git repository that has
  nothing to do with it. Removed files could be left out of what was saved, and that repository's branch was taken for the
  project's.
- **On a decision's page, a new condition no longer takes over the owner of the one before.**
- **Text fields and lists have the colours of the theme.** The field you type in has a visible line around it, and a
  field that is switched off looks switched off.
- **The focus ring of a button stands a little off the button**, so it can be seen in light themes, and has the theme's
  colour. Two package views on a claim's page stand apart, so the ring of the upper button is whole.
- **Open conversation on another machine says after 2 seconds that it waits for the cockpit.** A second click meanwhile
  asks nothing.
- **A conversation window for another machine that is closed or cut off gives the session back.** The session returns
  to its terminal. Before its conversation is up (for another machine, or in a browser), that takes about a minute; after
  that, it takes `kton.sessions.leftOpenMinutes` (3) without an answer, once the conversation is idle. A running turn is
  not cut short. Before, the session could stay stopped for as long as VS Code keeps the window's process, 3 hours by
  default. A chat that a restored tab started in such a window is ended first.
- **A usual window over SSH that is cut off gives the sessions of its conversations back too**, by the same rule. A turn
  that runs in such a window is not cut short, also when nobody uses the window for a while. A conversation that is open
  and fine in another window goes on. One whose window is gone for good goes back to its terminal also while somebody is
  in another window; the window that hands it back says so in its status bar. That message stays until the window is in
  front again, as does the one about a conversation that was closed because nobody was there. Several sessions whose
  windows stopped answering are one message with their number, and another window that showed *window not answering* for
  the session says it too.
- **A conversation opened in a window where VS Code restores its old chat tab keeps its session.** The session was
  released after 2 minutes although the chat ran on.
- **Opening a decision by its id no longer calls it decided when it is for another decider.** It says whose it is and
  opens the page for reading only. The page says whose it is too.
- **The lanes page says to stop and start the listener after an update** (5.6.1). It said that the running listener uses
  the new cockpit; it keeps running the old program until it is started again.
- **A push over SSH no longer hangs for two minutes on an address that does not answer.** A host such as Bitbucket has
  several addresses. When one did not answer, ssh waited longer than the two minutes the cockpit gives a push, so the push
  was ended (`signal: killed`) before the next address was tried. Now ssh goes on after 10 seconds, and after 8 where
  the cockpit reads other registries unattended. An ssh command you set yourself, in `GIT_SSH_COMMAND` or git's
  `core.sshCommand`, is used as it is. Checked by `TestRemoteGit_SSHLeavesAnAddressThatDoesNotAnswer`.
- **A command that runs in an image works in a git worktree.** `publish` with an image, `recorder reproduce --sign` and
  what else runs a step in one failed there with *error mounting tmpfs … /work/.git: not a directory*: in a worktree
  `.git` is a file, not a folder. The command sees that file empty now, as it sees the folder in a clone. A submodule has
  such a file too. Checked by `TestContainer_PublishRunsInAWorktree`.

## v0.5.48 — 2026-12-28

For lanes and for presentations from a briefing. A listen rule can follow the threads of an area, so a lane is woken
for every post others write there. A view can play sound that its package brought, and a table can open the view of
another installed package. A window reads the index far less while nothing happens. A conversation tab no longer
starts a second program after VS Code was restarted, and installing the recorder no longer keeps an old shim. It
carries kernel v0.5.7 (kton, plankton and nekton), as v0.5.47 did, and ktonpkg v0.12.2.

**After the update:**

- **Replace the recorder's shim too, once more by hand** (Linux and WSL): download the new
  `libktontrace-linux-<arch>.so` and run `cockpit recorder install --shim ./libktontrace-linux-<arch>.so`. The line
  for `libktontrace.so` says `placed`, or `unchanged` when this same shim was there already. If it also says that the
  shim does not belong to this cockpit, the file is from another release: download it again. Open new terminals and
  restart the consoles: programs that are running keep the old shim. From this version on, `cockpit recorder doctor`
  and `cockpit recorder record on` say when the shim is not the cockpit's.
- **Close open conversation tabs once and open them again:** a tab opened by an older version still starts a second
  program at every restart of VS Code.
- **On a machine reached over SSH, install the extension in the terminal of the window over SSH**, and in the VS Code
  profile that window uses. Installed elsewhere, the old version keeps running and nothing says so. The first line of
  **Output**, channel **kton cockpit workbench**, names the version and folder that run.
- **Stop and start every running listener after you replaced the cockpit.** A listener that keeps running still uses the
  old program, although the file is new.
- **Do this for every listener before you sign a rule with `on-about-field` or `not-signer`** (below); an old one wakes a
  lane for every post. These rules need listen@1 revision 4: `cockpit install <folder of listen@1> --allow`, on a second
  machine with `--as <listener key>`. Before you sign a new rule, start the listener with `--since now`, or it also
  wakes for older posts; keep `--since now` at later starts.

### Added

- **A listen rule can follow the threads of an area** (listen@1 revision 4, SPEC §12.7): `on-about-field=area=X` matches
  a post on a thread that was opened in area X, although the post does not repeat the area, and `not-signer=KEY` leaves
  out what a key signed itself. With both, a lane is woken for every post others write on a thread of its area. Update
  every listener before you sign such a rule: an older cockpit does not know the two fields and wakes on every post.
- **A view of a package can play sound** from files that installed packages brought, such as an mp3 beside the view's
  script, and from no other place. It needs a click first; after it, a view can go on to the next file by itself.
  Checked by `extension/test/composition.test.ts`.
- **A table in a package's view can open a view of another installed package:** the row names `view:<package>`, and it
  opens in a tab of its own. An unknown name opens nothing and says why in the row.

### Changed

- **ktonpkg v0.12.2** (ADR-041): its package format knows where each capability and slot works (web or an editor only),
  the capability `identity@1`, a file as the subject of an entry, and five slots for files and setup: `explorer-item`,
  `editor-action`, `panel-view`, `setup-step` and `drop-target`. The workbench does not show entries of these slots yet.
- **The lanes page after its run on v0.5.47:** what `problems` names on a second machine (6.6), a second wake that comes
  as `context` (5.5), installing a package on a second machine with `--as` (6.6), and how to see which workbench a
  window over SSH runs (5.6.4).

### Fixed

- **A conversation's tab no longer starts a second program after VS Code was restarted.** The tab came back and ran
  its command line again, so two programs worked on one conversation, one in tmux and one in the tab.
- **A window whose connection to the cockpit was up before it listened counts as live.** It still counted as polling:
  every new claim asked all open views again, and every timed tick read the inbox. Now a new claim asks only the views
  it concerns, and a quiet window sends no queries at the usual tick; it reads the inbox again every two minutes for
  safety.
- **A window opened from another machine for a conversation that is refused shows the reason** and no longer names a
  conversation to hand back. A conversation tab that VS Code brought back there is closed, so that nobody types into a
  conversation that runs elsewhere.
- **The Archive's lists keep their filter, Show all and the place on the page** when their tab was hidden or is drawn
  again. A decision signed from the side bar brings no view to the front, and the open list shows it as taken at once.
- **On a decision's page whose package takes conditions**, a condition typed but not added goes with the choice (it
  was left out without a word), and conditions stay when the sign dialog is cancelled. The package decisions@1 takes
  none.
- **The feed ends when two sources name the same place** (SPEC §9.10). With more records than one page holds, the second
  name put the cursor back to where the page had begun, so `ask feed` and a listener got the same page again without
  end; with fewer, every record came twice. The place is now read once, under the first name.
- **After an update of the cockpit, `cockpit recorder install` no longer keeps the shim of the version before.** It
  said `unchanged` and `L1 works`, and the fixes in the shim were missing. It now takes the shim that belongs to the
  cockpit, or builds it; when it can do neither, it keeps the old one, says so and fails. `doctor` and `record on`
  name a shim or hook of another version, and the command.
- **A query the index engine had no resources for is asked once more.** Oxigraph can answer a right query with 500
  `Resource temporarily unavailable` when the machine is short for a moment (seen once, in CI). The cockpit now waits
  half a second and asks again; a second such answer is shown as before, and a write is never sent again for it.

## v0.5.47 — 2026-12-25

From the first days of real use of v0.5.46. The window shows the inbox sooner after a start and logs where the time goes;
a window can be calm, with the briefings, decisions and messages in an Archive, and a decision is answered on its page.
Three packages bring words for work a role does for a person, and lane@1 revision 6 no longer hides messages a lane has
not seen. The recorder reads consoles and shell commands as the steps they were, and refuses results that rest on files
changed by hand. An idle index is flushed also when it runs as a plain process. It carries kernel v0.5.7 (kton, plankton
and nekton) and ktonpkg at a217d9a, as v0.5.46 did.

**After updating the cockpit, replace the recorder's shim too** (Linux and WSL): replacing the cockpit alone leaves the
installed one in place, and part of the fixes below is in it. Download the new `libktontrace-linux-<arch>.so` and run
`cockpit recorder install --shim ./libktontrace-linux-<arch>.so`. The line for `libktontrace.so` must say `placed` or
`replaced`; `unchanged` means that this same shim was there already. Programs that are running keep the old shim: open
new terminals and restart the consoles.

### Added

- **Three packages for work a role does for a person** (SPEC §8.14), installed only where wanted, nothing built in.
  `deputy@1`: who holds a role, what a person lets it decide, the decision, and the person's sign-off or rewind of it.
  `briefing@1`: a briefing that names its items by claim id, a call that cannot wait for one, and the queries for what a
  briefing left out and for a decision that reached no briefing by the end of the next day, in a named time zone.
  `risk@1`: a review as severity, likelihood, mitigation and one verdict. Checked by `TestNeutralPackages_Deputy…`,
  `TestNeutralPackages_Briefing…` and `TestNeutralPackages_Risk…`.
- **The window can open the newest view by itself** (`kton.home.openViewOnStart`, off by default): a package name
  pattern such as `report-*`. On start the view of the newest matching package (first sealed last) opens, only the first
  time this window shows it; a reload does not open it again. It then takes the place of the one waiting decision's view
  (`kton.home.openOnStart`). An older package that is corrected and sealed again does not count as new.
- **A new message of a session can stay quiet** (`kton.sessions.notifyNewMessages`, on by default): switched off, a new
  message shows in the Inbox and on the session's row, without a notification, also for a conversation open in the
  window ("N new, type check"). Messages about the window itself still show.
- **A calm window with an Archive** (`kton.briefing.key`, off by default): a window that names the key of the one who
  briefs its person has an Archive pane, closed at first, in place of the Inbox and Decisions panes. It holds the
  briefings (the views named by `kton.home.openViewOnStart`, newest first), all decisions and all messages. Closed
  threads and taken decisions open there, read only. Home and the status bar show no count of messages; the waiting
  decisions and their badge stay on Home.
- **A decision is answered on its page** in a window with an Archive (`kton.briefing.key`): the options to choose from,
  none chosen beforehand, a comment, and one Sign, off until an option is chosen. The sign dialog shows the choice and
  the comment again. "Answer differently" signs the comment as the answer. A comment that is not signed yet is kept,
  also over a reload, and is back when the decision is opened again; the choice is made again.
- **An open view of a package comes back after a window reload**, in the same tab and column, without taking the
  keyboard. It is read afresh, so a place inside it (a tab, a filter) starts again. A tab whose view is no longer
  installed closes. Other pages of the workbench still close on a reload.

### Fixed

- **A view of a package shows its tables also in a desktop window that runs its extensions on the same computer.** Every
  block was empty there ("1 block hidden: no viewer rows"): VS Code names the extension's storage by an address of its own
  kind in such a window, and refused the page the viewers written there. Windows over SSH or WSL and in the browser were
  not affected. Checked by `extension/test/viewer-store.test.ts`.
- **Open conversation opens the lane's own chat, also with several lanes running** (v0.5.47-rc1): the tmux server keeps the
  command line of the first lane started in it, and the window took it for that lane's chat. The conversation did not open, or
  its row stayed "open in a tab here". The server, and what runs below it, is never taken for a chat now, and the clean-up of
  conversations a closed window left never ends it.
- **A remote that does not answer no longer blocks a folder without end** (v0.5.47-rc1, SPEC §9.8): one hanging git call of
  `cockpit federation pull` held every read of the folder for more than two minutes. A fetch into a copy that is there now ends
  after 60 s, the question for the default branch after 20 s, and a repository that failed is not asked again in the same
  pull. A person pulling at a terminal is still asked for a password, without a limit. A fetch that really needs longer
  is refused with the command to run by hand. Checked by `TestGit_ARemoteThatDoesNotAnswerIsBounded` and
  `TestGit_ABoundedGitNeverPrompts`.
- **`ktonwatch` no longer deletes the recording of a terminal opened at home that went into the project.** It kept a session by
  the folder its first command ran in, and deleted the log of any other when it ended, with the project's steps in it. Now a log
  that names a recorded folder stays, and so does one that cannot be read. A log deleted before cannot be brought back.
- **`cockpit recorder record off` no longer costs a project its recordings.** The next start of `ktonwatch` took the project's logs for
  those of a folder nobody records and deleted them. What was recorded until then now stays, also in a terminal still open, until `prune` deletes it by age.
- **`cockpit recorder record on` is enough for the first recording.** The folder the recordings go to was made only by `recorder env`,
  `exec` and `r`; a shell or editor started with the recorder's variables alone recorded nothing, without a word.
- **More than about 80 recorded folders.** The recorder read only the first 4 kB of their list, so projects late in the alphabet were not
  recorded although `record on` said so. It reads 64 kB now, and a folder that does not fit any more is refused.
- **The recorder names a file redirected into a program** (`sort < raw.txt > sorted.txt`) also when the shell is not
  recorded itself. The step was checked in without that input and without a word about it. Typed pipes are still missing.
- **The recorder no longer writes into a program's own file.** After a program had closed all handles it does not know, the next
  file it opened could get the log's number, and trace lines went into that file. For the same reason a program that Python's
  `subprocess` starts was missing in the log.
- **The recorder does not log reads below `/proc`.** Positron's supervisor reads there about once a second: one log grew to 918 MB in three days.
- **A program that logs nothing itself (a static one), typed in a terminal opened elsewhere after `cd` into the project, counts as run in
  the project.** One that names a folder whose name only begins like the project's (`trial-2`, `trial`) does not, and one started
  elsewhere that does not name the project no longer explains a file changed there: check-in asks about an edit by hand.
- **A window shows the inbox and the waiting decisions sooner after a start.** They waited until every package's files
  were read, and behind doctor, the listing and the first pull of the sources. Now they are asked as soon as the window
  knows which package brings their queries; then the packages, the view that opens, and the rest.
- **A changed setting no longer lets the replaced window draw over the new one.** The workbench is built again then; the
  old one finished its reads, and could show its own answers, or an error, in the new one's place.
- **The output channel says where the time of a start goes**: each command the window sent, how long it waited in the
  window's queue and how long the cockpit took, when the inbox was shown, and a sum at the end. It names queries and
  packages, no values.
- **An idle index is flushed also when its daemon is a process** (v0.5.46, real use): the wait for an idle index looked
  for a container, so with the pinned Oxigraph binary it ended with "no daemon of this index". The write-ahead log grew
  until a build or a start flushed it, and every query then waited (20 to 39 s for about 0.5 GB). `cockpit index flush`
  works there too.
- **After a decision is signed the window shows it.** The decision's page still offered its options, and closing the
  sign dialog led back to it. Now, in every window, the page shows the decision (option, signer, time) as soon as it is
  signed; when the dialog closes, the view the decision was opened from is in front; and in a window that polls, the
  open views ask again.
- **An option clicked on a decision's page in the first moment after a start is no longer refused** ("outcome is required").
- **The sign dialog shows a text of several lines with its line breaks**, as it is signed; it ran the lines together. In
  a narrow tab the labels stand above their values, so a value has the whole width. The confirmation and its buttons
  stand in line with the text above them, and a button's label never breaks inside a word.
- **A program the recorder cannot see into excuses less**: check-in lets a changed file pass, with a note, when such a
  program (a static one: pandoc, docker) may have written it. One that was the last line of its log, or was typed into a
  recorded terminal, excused every later edit by hand, also in other recorded folders. When its end is not known it now
  counts for 10 s after its start, and only where it ran; a later change is refused, and the refusal names the program.
  Positron's own R is no longer taken for one when Positron was started from a recorded terminal.
- **Check-in reads a shell command as one step also when its programs log into files of their own.** With a log name
  that holds `%p`, as the README has it, bash hands the name on as it is, and each program it starts writes its own log.
  `sed … > t; mv t a` under `bash -c` was several steps, one of which had written `t` empty; `nmfe75 … && Rscript gof.R`
  was two. The logs are now read together, in the order things happened, also when the clock stepped back. What is typed
  into a terminal stays one step per program, with the files the shell opened for it (`< a > b`). A script that starts
  a console or a shell to type into is not joined with what is done there; a shell fed from the script's own text
  (`bash <<X`, `echo … | sh`) looks the same in the log and stays apart too. The editor's story still shows them apart.
  A part of such a command that was checked in before does not stand for the whole.
- **`R -e` as the last command of a `sh -c` line is one step**, not one for each line it ran.
- **A view whose own layout is tabs shows one tab bar** (v0.5.46, real use): once four of its tabs had been opened, the
  workbench drew its section bar above them, a second bar with the same names. A section inside tabs is no longer in
  the section bar, and the bar goes when a wide layout turns into tabs.
- **Two packages with a query of the same name can both show it** (v0.5.46, real use): in a folder where no package
  brings workflows, `cockpit workflow list` is refused, and the window dropped the templates and queries it had read with
  it. It then asked the bare name, which the cockpit refuses ("neither is offered under that name"), and the tables could not
  be read. Such a folder now has no workflows and keeps the rest. The name is asked as `<package>/<name>` also when the
  listing could not be read but both packages were. The architecture view lists that folder's templates and queries again,
  without those of a package the window refuses.
- **The recorder sees what `sed -i` wrote.** The shim did not log a file made with `mkstemp` and its kin, the temporary
  file `sed -i` and other tools rename onto the real one: the change was in no story. Folders recorded before keep
  their gap; the shim of a new install records it. The version `sed -i` read is not in the signed step yet, as for any
  script that rewrites its input.
- **Check-in reads an R or Python console command by command, as the editor shows it.** The whole session was one step:
  its files were those of everything run that day, dead ends included, its command was the console's own, in Positron
  with this machine's paths in it, and a script edited between two runs made it refuse. Now each command is a step, with
  the files it read, those it used through objects of earlier commands, and the command line the editor shows. R running
  a script (`Rscript`, `R -f`, `R -e`) stays one step. A console checked in before as one step can be checked in anew.
  A line typed in Positron is published with its text; the command was empty. Checked by
  `TestAConsoleIsCheckedInCommandByCommand` and `TestTheStepsOfAConsole`.
- **Check-in refuses a result that rests on a data file edited by hand after a recorded step wrote it.** The file was
  listed as one from outside, like delivered data, and nothing told that a step here had written it otherwise. The
  refusal names that step and how to keep the change. An edited script or control stream is not refused, since the
  record has it as it ran; check-in says so. It also says when a step rewrote a file in place (`sed -i`) and the version
  before, with the step that made it, is not in the record, or when a program that the recorder cannot see into (pandoc)
  may have changed the file. Checked by `TestAResultFromAnEditedFileIsRefused` and
  `TestCheckInSaysThatAVersionRewrittenInPlaceIsNotInTheRecord`. Which version came first is told by
  the file's own times too, since the clock can step back while a step runs (WSL). Checked by
  `TestWhatChangedAFileWhenTheClockSteppedBack`.
- **Check-in orders steps by their files, not only by the clock.** A step comes after the ones that made what it read,
  also when the clock stepped back between them. Checked by `TestCheckInOrdersByFilesWhenTheClockSteppedBack`.
- **Check-in refuses a step during which a file changed under it.** A step can meet a file in two versions: a script that
  reads a file, and reads it again after it was edited by hand. When the step wrote the file again afterwards, or
  the edit was undone, check-in signed it with one version and nothing told of the change; it is refused now. Where the
  edit is still there check-in refused already; it now says what happened. Checked by
  `TestAStepThatMetTwoVersionsOfAFileIsRefused`.
- **A step that deletes a file and writes it again can be checked in.** It was refused after it was signed, with the file
  named twice. Checked by `TestAFileDeletedAndWrittenAgainChecksIn`.
- **Check-in no longer advises a rerun that would overwrite a correction without saying so.** When a step's result was
  changed after it ran, the refusal names the recorded command that changed it, or says that none here did, and how to
  keep the change. Checked by `TestCheckInSaysWhatChangedAResultAndThatARerunOverwritesIt`.
- **lane@1 revision 6: an answer no longer hides messages the lane has not seen** (SPEC §8.11; found in real use). Anything
  a lane said on a thread made every earlier message there handled in `new-for`, so a message that arrived while the
  lane was working was lost to it. Now a message is handled when the lane cites it (`say posts … cites=<c>`), says something
  about it, or marks it read (`cockpit say read <c>`, a new template); a root also by any word on its thread. A lane takes
  this up with its first `read`; until then, and for older messages, the old rule holds. The wake line on the lanes page
  says so (`session config look`). After installing revision 6
  (`sha256:71099db8ed57d8c9faa9d08da8e84dcda8c040dc0e78b6cef2103591ae4ea7e7`), first let every lane sign one `read` in
  its own folder, about its own lane claim (`cockpit say read <the c of the query lane>`, lanes page 2.14), then change
  your wake line: a lane that only cites and never signed a `read` still loses messages.
  Checked by `TestNeutralPackages_LaneNewForOneAnswerHidesOneMessage`.
- **A recorder command honours a flag or refuses it, before it does anything.** `recorder checkout --remove`,
  `select`, `restore` and `base-on` took `--dry-run` and wrote anyway, and `select`, `base-on`, `open`,
  `checkout --remove` and a single `checkout` took `--json` and answered text. Each command now has the list of flags
  it acts on, and refuses any other by name with nothing written; a real `checkout --json` is refused for one step as
  it was for several (`--json` goes with `--dry-run` or `--list`). Checked by
  `TestAFlagACommandDoesNotActOnIsRefusedAndNothingIsWritten`.
- **A rerun after `base-on` is based on the step base-on was given, also after a `select`.** With another version of
  the same step selected before, the rerun was signed as based on the selected version, because its outputs lay in the
  checkout. A `restore` or a `checkout --inputs-only` of another version was passed over the same way. The version
  brought last by select, check-out, restore or base-on now counts: the check-out list
  (`.kton/local/checkouts.json`) numbers its acts. One case is still wrong: when two versions differ only in an input
  another step made, and after a `restore` of one of them a third step that reads the same input is checked out or
  based on, the rerun names the version brought before that restore.
  Checked by `TestARerunIsBasedOnTheStepBaseOnWasGivenAlsoAfterASelect`,
  `TestWhatWasBroughtLastIsTheBaseInEveryOrder` and `TestInputsBroughtAfterACheckOutAreTheBase`.
- **`recorder restore` takes the backend's name of a step** (improve's `ST-n`), as `select`, `base-on` and `checkout`
  do. It took the name for a missing file's, said "nothing to restore" and exited 0. A lookup that fails is now an
  error. Checked by `TestRestoreTakesTheBackendsNameOfAStep`.
- **Open conversation on a working session opens no window on the desktop** (first real use of v0.5.46): the window
  on the session's folder opened before the take, got a refused hand-off and closed again after 3 s, while the
  reason showed only in the window that was now behind it. On the desktop the window now opens once the module
  opened the session; a refused open (working, unsent input, held) opens none and says why in the person's window.
  In a browser the second tab still opens at the click, as a browser allows a new tab only then.
- **The conversation window gets the opening window's cockpit and chat settings**: a window opened on a session's
  folder may lack `kton.cockpit.path` and `kton.sessions.chat.*` (set for the person's own folder, or another
  profile), and then ran the cockpit on PATH with no chat. The opening marker carries the opening window's values,
  and the new window uses each one where its own is empty (its own always wins); its log names the ones it took.
  A `kton.sessions.chat.settleMs` of 0 or null (no wait) counts as set, in the new window and when carried.
- **Compose offers the folder's scopes for about** (first real use of v0.5.46): the compose form's about field was
  required and empty, so a person had to look up the scope id in `cockpit config claims.scopes`. The field's list
  now offers the folder's scopes by name, and a line under it names them. Nothing is prefilled (a template that may
  be about a foton also covers claims about an IRI that is no scope); a claim-target template gets no list.
- **lane@1 revision 5: `new-for` lists the message's title** (SPEC §8.11; v0.5.46 in real use). A person asked only
  in an `opens`'s title, `new-for`'s `text` came back empty, and the lane had to read the claim itself. Each row now
  carries the message's `title` (optional, before `text`). Built with `scope verticle` onto `packages/lane@1` and
  sealed with the package key `f0e3240cff7089ab`: revision
  `sha256:3c7ab7d74b5e6a36218df8fba0a9bc5545a7db1bd9810d5c7c5eb49755c294e4`. The lanes page says so in 2.14. Checked by
  `TestNeutralPackages_LaneNewForListsTheTitle`.
- **A checkout whose identity names only a keyring refuses to sign without `--as`, before writing** (kton-review,
  v0.5.46): `install` there printed "open .pub: no such file or directory" after it had copied the package and its
  revision claim, leaving the checkout dirty; `say` and `scope seed` failed the same way. All three now refuse
  (`identity.as`) up front and name `--as`; `install --as <agent key>` installs there.
- **`say` signs a content node as the id it names** (v0.5.46, real use): a lane answered on a thread named as
  `new-for` prints it, `https://kton.dev/o/<hex>`, and say signed that IRI as the subject, so the thread view said
  "No answer yet" and listed the answer as a thread of its own. As the subject and in a `ref` field,
  `https://kton.dev/o/<64 hex>` is now signed as `sha256:<hex>`; a field of another type keeps its text.

### Docs

- **Lanes page 3.5: the lane folder's own settings** (v0.5.46, real use): in a person's own VS Code, whose user
  settings serve other projects too, the window Open conversation opens on a lane's folder ran the `cockpit` on
  `PATH` and opened no conversation view. 3.5 now says to put `kton.cockpit.path` and the `kton.sessions.chat.*`
  keys into each lane folder's `.vscode/settings.json`, kept out of git.
- **Lanes page 6.8: a lane added later reaches every checkout that reads the lanes** (v0.5.46, real use): the
  person's checkout takes its sources and trust from `main` at the clone, so a lane the lead added later never
  showed its answers in the person's window ("No answer yet"). 6.8 adds the lane in each such checkout, and 5.2
  says so; 6.7's and 5.6.4's long lines are rewrapped.
- **Lanes page 5.6.4 names the third trust prompt** (ui-dryrun's v0.5.46-rc2 run): a `.code-workspace` file opened
  over SSH asks **Trust Workspace & Continue**, besides the two forms the page named.

## v0.5.46 — 2026-12-23

For MH's test of v0.5.45 on his Windows PC: `cockpit keygen` takes a key folder outside the checkout on Windows, and
the lanes page's 5.2 says what a person whose git reaches the host over HTTPS does. Lanes run on a second machine from
the lanes page's section 6 (`listen run --since now`, an agent key in a checkout with no identity), and Open
conversation works from a window that is remote itself and with the folder's session home (MH's 23.12. list before the
lane switch). The workbench log names its build first. It carries kernel v0.5.7 (kton, plankton and nekton) and
ktonpkg at a217d9a, as v0.5.45 did.

### Added

- **`cockpit listen run --since now`** (MH 23.12., lanes on a second machine): the listener starts at the feed's end
  as its first pull that works leaves it (until one works, each pass fails), so a listener whose jobs journal is new
  on its machine wakes nobody, and signs no `listen-ran`, for what was said before it started; a rule said later reads
  from that start, not from the beginning. SPEC §12.7. Checked by `TestListen_SinceNowRunsNothingOfThePast` and
  `TestListen_SinceNowWithAFailedFirstPullRunsNothingOfThePast`.
- **`keygen --agent` in a checkout with no identity yet** (MH 23.12.): it writes an `identity.json` that names the
  keyring alone, which now loads (the checkout signs as no one of its own), so `say --as` and `listen run --as` find
  the agent key with no hand edit. A later `keygen <name>` there keeps the keyring. SPEC §8.7. Checked by
  `TestKeygenAgent_InACheckoutWithNoIdentityNamesTheKeyring`.

### Fixed

- **Open conversation on another machine works from a window that is remote itself** (over WSL, SSH or in a container):
  such a window does not see the local VS Code's Remote - SSH, and the pane refused with "the Remote - SSH extension is
  needed" although it was installed. Now only a window that can tell refuses; a desktop window that cannot opens the
  window, and VS Code says if Remote - SSH is missing. A browser window (code-server) still refuses: it cannot open one.
- **Open conversation on a local session finds it when the session home is the folder's** (the guide's 5.6.3
  layout, `KTON_SESSION_HOME` in `.kton/local/host.json`): the window's own session calls (take, open, release, the
  take's refresh, the session tree and wakes) ran without that home, so a session the pane listed was "not a node of
  the tree". Every `session` command now runs with the home host.json names, read at each call; `cockpit serve` gets
  it at its start.
- **A recorded tool call run outside the repository is drafted as outside on Windows too** (kton-review on #981, the
  bug class of keygen's): `CallDraft` tested the raw `filepath.Rel` answer for `../`, which on Windows is `..\x`, so
  such a call was drafted as `cd '..\x' && ...` without the "ran outside the repo" note. The test is now made on the
  slash form, and the drafted `cd` uses it. Checked by `TestCwdInRepo` and, on Windows, `TestCwdInRepoOnWindows`.
- **keygen on Windows takes a key folder outside the checkout** (MH's test of v0.5.45 on Windows, the lanes page's
  5.2): every key folder was refused as "inside the repository", because the check that a path stays in a folder
  tested for `../` while Windows gives `..\`. It now splits on the platform's separator. The same test named a file
  outside the repository by a `..\` path in a tool call's argv on Windows; it now counts as the environment there.
  Checked by `TestRelInside_EitherSeparator`.
- **The workbench log names its build at the start**: `kton workbench <version> from <folder>`, so a window that runs an
  older copy (two versions installed side by side, as a remote server can keep) shows it in its first line.
- **`cockpit listen` lists `run [--since CURSOR|now]`**: the module's command list still named `--since CURSOR` only
  and "from the beginning unless --since"; it now names `now` and where it starts, as `listen run`'s usage does.

### Docs

- **Lanes page section 6: lanes on a second machine** (MH 23.12.): its own lanes checkout on a branch of its own with
  the listener's agent key, its own rules scope `lanes-2` so each machine's listener follows only its own lanes'
  rules, the lane folder, the lead's lane claim and rules for it, the session home with its own `look` line, the
  listener from `--since now`, and the workflow to check across both machines.
- **Lanes page 5.2: a person whose git reaches the host over HTTPS** (MH's Windows PC): the checkout keeps the ssh
  address as written, so the cockpit's remote check holds, and git rewrites it to HTTPS in that checkout only
  (`url.<https>.insteadOf`); `federation add` takes the HTTPS address.
- **Lanes page: no open fault** (ui-dryrun's recheck on v0.5.45-rc3): the faults section becomes "Faults fixed in
  v0.5.45", names the PR that fixed each, and says the recheck passed. 5.6.1 installs v0.5.45, not v0.5.45-rc2,
  which lacks the fixes for FAULT 14e and 5.9, and the note that 5.6 needs a release candidate is gone.
- **Lanes page 6.6: the second machine reads and trusts lane-c itself** (ui-dryrun's run of section 6 on
  v0.5.46-rc2, FAULT 6.3/6.5): sources and trust are a checkout's own configuration, and the second machine's
  `~/lanes` was cloned before the lead added lane-c, so the rules on what lane-c signed woke nobody there and
  `new-for` kept listing what lane-c had answered. 6.6 now adds lane-c's source and trust on the second machine;
  6.7 names `to=lane-c-claims` as 4's item 14 does (a rule on `to` compares the field's text, so a post that
  named the key id woke nobody).

## v0.5.45 — 2026-12-22

Lane asks lane (MH's bb4 and bb6 on v0.5.44 and v0.5.45-rc1): an answer on a thread wakes the lane that opened it,
whether it names the thread by id or as the queries print it (`on-about-signer`, listen@1 revision 3), and the woken
lane finds it (lane@1 revision 4's `new-for`). The lanes page gives every lane its rule for posts addressed to it and
its answer rules, and a message for a lane open in a terminal at an idle prompt is typed even when Claude Code shows a
suggestion there. Closing the browser with a lane in a conversation no longer keeps its wakes for ever. For a person
on their own machine (MH's next test): the lanes page's section 5, and the Sessions pane over every machine (`cockpit
session machine`, `--machines`, `--machine`, open requests; section 5.6). `session list` says one word per state, and
a lane opened in a conversation says so before its view runs. A claim two rules of one lane match wakes it once, and a
conversation's take is released when its window closes, also over SSH or in a browser, with the sweep as a safety net.
It carries kernel v0.5.7 (kton, plankton and nekton) and ktonpkg at a217d9a, as v0.5.44 did.

### Added

- **The workbench's Sessions pane lists the sessions of every machine the session module knows, and acts on them**:
  with a cockpit whose version words include `session.machines`, the pane reads `session list --json --machines`
  (an older cockpit is never sent the flag and the pane stays as it was). With more than one machine each has a group,
  the other machines first in the module's order and this machine last, open by default: `5 sessions · 1 waiting for you`,
  or `cannot be reached · as of HH:MM` with the module's reason in the tooltip. The rows of a machine that cannot be
  reached keep their last state, say `as of HH:MM, <machine> cannot be reached` first in the tooltip and have no click
  and no buttons. Start, Stop (still asked first), Open in terminal and the click pass `--machine <name>` on another
  machine's row (the module does the ssh); this machine's rows pass nothing. Open in terminal also works on Windows
  (the attach line runs as the terminal's own process there). Open conversation on another machine's row, with a
  cockpit whose version words include `session.open-request`, first asks that machine to open it
  (`session open-request <name> --machine <m>`), then opens a new VS Code window on the session's folder there
  (`vscode-remote://ssh-remote+<dest><dir>`); that window claims the request at its start
  (`session open-request --claim --dir <folder> --json`), stays quiet as a conversation window, opens the lane's
  conversation there and hands it back when it is closed. A request that fails opens no window and the error gives the
  module's reason. A cockpit without the word still opens the window, as a full workbench, and the status bar says to
  open the conversation there by hand. Without the Remote - SSH extension, or without a destination or folder in the
  list, nothing opens and an error says why. A `.kton/local/host.json` written by `session host-config` gets the
  machine flags too: a source or act marked `"machines": true` is read as the list of every machine, or takes
  `--machine <name>` on another machine's row; an unmarked mapped act is not offered there, and a `machines` that is
  not true or false leaves its entry out with a log line. A session of the same name on two machines is two rows, and
  another machine's row never reads this window's tabs, takes or terminals of the local session. With one machine the
  rows stay flat as before. Checked by the extension's unit tests (side-bar, session-host-default, session-attach,
  open-tabs, open-request).
- **The session module shows and drives the sessions of other machines over ssh** (MH 22.12., for a person's own
  machine: VS Code there shows and opens the lanes of every machine; feature word `session.machines`). `cockpit
  session machine add <name> --ssh <host> [--cockpit P] [--home H]`, `remove`, `list [--json]` keep the machines in
  the instance's `config.json` (`machines`), never in user settings or the ssh configuration. `session list --json
  --machines` answers `{"machines": [...], "problems": [...]}`: one group per machine, this one first, each with
  `asOf` and the rows as that machine's `session list --json` gives them; the machines are asked in parallel with a
  timeout, and one that does not answer is a problem with its last good rows marked stale. `start`, `stop`,
  `attach` and `open` take `--machine M` and run there over ssh (`attach` with `-t`, a tmux client there), the exit
  status passed through. `session list --json` without the flag is unchanged byte for byte.
  With machines configured, `session host-config` maps the list with `--machines` and marks its lines
  `"machines": true`, so the window adds `--machine` on another machine's row. `session open-request <name>
  --machine M` leaves a request on M that the Remote-SSH window there claims with `session open-request --claim --dir
  D --json` (feature word `session.open-request`).
- **`session start` runs the program by its path and says when it did not start**: a program not on the session's
  PATH is found in `~/.local/bin` (a start over ssh gets a PATH without it) or refused with `session.program`, and a
  program that ends within 2 s fails the start with its last lines instead of printing `started`. `session list` on a
  home not made yet lists no sessions.
- **A listen rule wakes the lane that opened a thread on an answer by another key: `on-about-signer`** (MH's bb4
  run on v0.5.44: lane-a asked lane-b on a thread, lane-b answered with a `posts` on it, and lane-a was never woken;
  an answer usually carries no `to`). A rule with `on-about-signer=<keyid or key name>` (compared as `on-signer`)
  matches a claim only when a claim it is about, such as the thread's root a `posts` is about, is held here and
  verified by that trusted key, and that key does not verify the claim itself: the lane's own posts on its own
  threads do not wake it, and a claim about an untrusted or unknown claim matches nothing. `listen rules` prints it
  ("about what K signed, by another key"). listen@1's `listen-rule` declares the field from revision 3, built with
  `scope verticle` onto `packages/listen@1` and sealed with the package key `f0e3240cff7089ab`: revision
  `sha256:4bf0dff0b696b2fff86f8e63e712a9ecb3976ef2c9879a923c746bd396d53fd3`. SPEC §12.7. Checked by
  `TestListen_OnAboutSignerMatchesAnswersOnWhatTheKeySaid`, `TestListen_OnAboutSignerNeedsATrustedClaimItIsAbout`,
  `TestListen_OnAboutSignerByKeyIDAndWithOnSigner`,
  `TestListen_TheShippedListenPackageServesBothKinds`, `TestRuleLine_NamesTheActionOrTheWorkflow`,
  `TestNeutralPackages_TheSealedBuildsAreTheSourcesSealedWithThePackageKey`, `examples/13-listen`.

### Changed

- **The table `session list` prints says one word per state** (cockpit-runtime; ui-design 21.12.), the same as the
  Sessions pane and `status`: a session open in a conversation says `● conversation` (was `● running · conversation`:
  nothing may run yet) and goes with running in the order (was with held); a session that does not run says
  `— stopped` (was `— not started`): the module cannot tell a lane never started from one that ran and stopped, so
  every such row says stopped. `● running · waiting for you`, `● running · busy`, `● running` and `● running · held`
  stay; `--json` is unchanged. **A caller that parses the table must take the new words.** SPEC §12.9. Checked by
  `TestListTableShapeAndOrder`, `TestListTableOrderIsByKindFirst`,
  `TestListTableSaysConversationWhereStatusIsConversation`.

### Fixed

- **A window opened by Open conversation on another machine refreshes its take**: it called the cockpit's refresh
  detached from the transport, so every refresh failed, the take never got its 300 s ttl and stayed after the window
  closed (the lane kept saying conversation and its wakes were kept). The refresh is now called on the transport.
- **A closed browser hands a conversation view's lane back within a few minutes, not on the take's ttl**: the window
  refreshes the take until `kton.sessions.leftOpenMinutes` without a client have passed, then ends the idle view,
  releases the take and hands it back at once (it looks as soon as a refresh notices the absence). The default is now
  3 minutes (it was 10), which is when code-server's heartbeat counts the client gone; before, the take lapsed on its
  300 s ttl about 8 minutes after the close. A busy view is still ended once it is idle, and its take lapses as before.
- **A claim that two rules of one lane match wakes the lane once** (ui-dryrun's bb7 on v0.5.45-rc2, FAULT 14e): a
  post to lane-b on a thread lane-b opened matched both its `to` rule and its `on-about-signer` rule, and lane-b was
  woken twice, the second time after it had answered. Rules whose calls for one claim would be the same (the same
  action, hole and value) now make it once; the later rule is skipped and names the first, also when the first ran in
  an earlier pass, whatever order the rules come in. Workflows are not joined. SPEC §12.7. Checked by
  `TestListen_TwoRulesMakeOneCallForAClaim` and `TestListen_ALaterRuleWithTheSameCallIsSkippedOnReRead`.
- **Closing a window no longer keeps its lane in a conversation for ever** (ui-dryrun's bb7 on v0.5.45-rc2, FAULT
  5.9): Open conversation over Remote-SSH took lane-a with `session take --conversation` and no TTL; the window
  closed, the view's `SessionEnd` hook handed lane-a back to tmux, but the window's release never ran. A take without a
  TTL never lapses, so lane-a said conversation for 15 min and more and every wake was kept. The host's sweep now
  releases a conversation take that holds nothing any more: made or last refreshed over 60 s ago, no panel marker on
  its session, and the session running in its own tmux pane with a live terminal marker. It is released as `session
  release` does (the kept wakes are typed once), logged to `state/sweep.log`, listed as `heldNothing` in `session
  sweep --json`, and the pass line says `released a conversation take that held nothing: <nodes>`. A plain take, one
  in the switch from tmux to the view and one whose view may be live stay held. SPEC §12.9. Checked by
  `TestSweepReleasesAnEmptyConversationTake` and `TestSweepKeepsAConversationTake`.
- **A read-only instance whose host has written no list yet lists no sessions instead of an error** (ui-dryrun bb5,
  a person's machine with no session host: the Sessions pane showed `session.listing … no list yet` as its one row).
  `session list` answers `[]` with exit 0; `who` says the session is not in the host's list yet; a list there but not
  readable or not JSON still refuses with `session.listing`. SPEC §12.9. Checked by
  `TestReadOnlyReaderShowsTheHostsList`.
- **An answer on a thread wakes the lane that opened it when the answer names the thread as the queries print it**
  (v0.5.45-rc1 run bb6, kton-coordination #960): lane-b read lane-a's thread from `new-for`, whose `thread` column
  is the projection's node `https://kton.dev/o/<hex>`, and said its `posts` about that IRI. The threads queries
  count it as an answer (it is the same node), but `on-about-signer` looked the IRI up as a record id, found
  nothing, and lane-a was never woken. A subject `https://kton.dev/o/<hex>` is now looked up as `sha256:<hex>`
  (SPEC §12.7, `TestListen_OnAboutSignerTakesTheThreadAsTheProjectionNamesIt`).
- **lane@1 revision 4: `new-for` lists answers on threads the lane opened** (SPEC §8.11; v0.5.45-rc1 run bb6, #960).
  The listener woke lane-a for lane-b's answer on the thread lane-a opened to area-b, but `new-for` listed only
  messages on threads in the lane's areas or naming its key in `to`, so the woken lane found nothing. A claim by
  another key on a thread whose root the lane's key signed is now the lane's, in any area and without `to` (`via`
  `opened`); the lane's own posts stay out, as does `listen-ran`. Built with `scope verticle` onto `packages/lane@1`
  and sealed with the package key `f0e3240cff7089ab`: revision
  `sha256:e950db61eb25c84fff6f4419a7715d1ee11ef00fa6a9ae0b60365bbf219c0cae`. The lanes page lists it as FAULT 14d and
  says what `new-for` lists in 2.14. Checked by `TestNeutralPackages_LaneNewForListsAnswersOnThreadsTheLaneOpened`.
- **Closing the browser with a lane open in a conversation no longer leaves its wakes kept for ever** (ui-dryrun bb3
  on v0.5.45-rc1, item 11). The sweep ended the lapsed take's view on the host; while it waited for the view to go,
  the view's own `SessionEnd` hook handed the lane back to tmux and its `SessionStart` wrote a terminal marker. The
  sweep then removed the marker without reading it again (the new terminal one) and reported its own handover as an
  error (`session.running`). The lane ran in tmux with no marker, and no flush or sweep types to a session without
  one. Now the sweep and the `SessionEnd` hook remove a marker only while it is still the one they acted on (same
  owner, pid and container); a handover refused because the lane runs in tmux already counts as handed back; and a
  lane that runs in its tmux pane with no marker for over 60 s, its pane's process this session's program, gets its
  terminal marker back from the sweep when a kept wake waits for a turn, which is then typed. SPEC §12.9. Checked by
  `TestTheSweepKeepsTheTerminalMarkerAHandoverWroteWhileTheViewEnded`,
  `TestTheSweepCountsAViewGoneIntoTmuxAsHandedBack`, `TestSweepRestoresAMissingTerminalMarker`,
  `TestMarkersAreRemovedAndRestoredOnlyAsRead`, `TestHandBackCountsOnlyALaneInTmux`.

- **The sign dialog's Cancel has the focus once the dialog shows** (ui-shell, #969, #962): the dialog focused Cancel
  once at load, while VS Code still kept the frame hidden, so on a slow machine nothing had the focus. It now gives
  Cancel the focus until it holds (the page focused, visible and drawn), never taking it from what the person chose.
  This was the cause of the extension end-to-end run's S2.3 failures.
- **The sweep tells a lapsed take by the host's clock** (cockpit-runtime, #958): a take refreshed just past its TTL
  could be read as not lapsed when the wall clock was stepped between two readings (seen on WSL); the sweep and its
  tests now take one reading of the host's clock.
- **A wake into an attached terminal at an idle prompt showing a suggestion is typed** (cockpit-runtime; MH's bb4 on
  v0.5.44): with a lane attached at an idle prompt, the wake was kept ("a wake-up waits for your next turn") and typed
  only once the terminal detached. An attached terminal narrower than the window the session was started in (200
  columns) makes Claude Code cut a suggestion that does not fit with "…" at the last column; tmux's `capture-pane -e`
  then writes no reset on that line, and the input-line check, which removed only `\x1b[2m…\x1b[0m` within a line,
  read the ghost as typed. Detached, the window was wide again and the suggestion fitted. The check now reads the
  input line's style code by code, to the end of the line: text drawn dim or grey is ghost text and not typed (also
  dim merged with another attribute, `\x1b[2;7m`); text in normal intensity is typed and keeps the wake as before
  (#918), also with a ghost completion after it, in a colour (a colour's own numbers are not read as attributes),
  or a pasted text's placeholder (`[Pasted text #1 +5 lines]`, drawn in normal intensity). SPEC §12.9. Checked by
  `TestColourNumbersAreNotReadAsGhost`, `TestAPastedTextPlaceholderIsTypedInput`,
  `TestTheRealCapturesReadAsAnEmptyInputLine`,
  `TestWakeTypesIntoAnAttachedSessionWhoseSuggestionReachesTheEdge`, `TestGhostTextIsNotTypedInput`,
  `TestWakeTypesIntoAnAttachedSessionShowingASuggestion`, `TestWakeKeptWhileAttachedWithTypedTextAndAGhostCompletion`.
- **A lane opened in a conversation says conversation before its view runs** (cockpit-runtime; ui-shell's bb3 on
  v0.5.44): after Open conversation `session list` said idle, then stopped for about 10 s, then conversation, because a
  session that did not run was stopped before anything else. A session a take marked conversation holds now says
  `conversation` from the take until its release or lapse, also while its tmux pane has ended and the view is not up
  yet, in `status` and in the table (`● running · conversation`, no longer `— not started`); a plain take, a released
  or lapsed one, and a panel marker without a take whose pid is gone stay stopped. The table of a read-only reader
  now carries the take's mark too. SPEC §12.9. Checked by `TestAMarkedTakeSaysConversationBeforeTheViewRuns`,
  `TestAPanelWithoutATakeAndADeadPidIsStopped`, `TestStatusIsTheWordAPaneRenders`,
  `TestListTableSaysConversationWhereStatusIsConversation`.

### Docs

- **Lanes page 5.4 and 5.6.4: the words the window shows** (ui-dryrun's bb8 on v0.5.45-rc2): the person window's
  status bar says `person/p as person-p · not checked` and `TEST MODE`, not what 5.4 quoted; the window over SSH asks
  for trust with **Trust Folder & Continue** (at the latest on its first terminal), which 5.6.4 and 5.6.5 now name.
- **docs/lanes-from-a-fresh-machine.md, section 5.6: the lanes of every machine** (MH 22.12., for bb5): the person's
  Sessions pane lists the lead's machine beside their own and opens, stops and starts its lanes over ssh, from #965
  (`session machine add`, `session host-config` marking its lines `"machines": true`, `session list --json
  --machines`, `--machine` on the session verbs, `session open-request`) and #964 (the pane's groups per machine,
  Open conversation as a Remote - SSH window that claims the request). v0.5.45-rc2 on both machines, ssh checks with
  what each answer means, the machine kept in a session home inside the person's folder (`KTON_SESSION_HOME` in one
  shell, then `host-config`), VS Code on the lead's machine set up once (its extensions and remote settings), what the
  pane shows at each step with the module's messages, and five more steps to check (6 to 10).
- **Lanes page 5.4: trusting the workspace when VS Code does not ask** (bb5): the window opened in Restricted Mode and
  the workbench did not run. The page now says what to do then (the status bar's Restricted Mode, or Workspaces:
  Manage Workspace Trust, then Trust) and how the status bar shows it is trusted; a workspace setting cannot do it.
- **docs/lanes-from-a-fresh-machine.md, section 5: a person on their own machine** (MH, for bb5): the released
  cockpit (`lanes` preset, checked against `SHA256SUMS`), the checkout, fresh keys (`KTON_KEYS` inside the folder,
  never `~/.kton-keys`) and a VS Code workspace file in one folder the person picks; a branch `person/p` with
  repo-local git identity; the lead's federation source and tier `personas` for it; the workbench extension in a
  VS Code profile of its own with workspace settings only; and five steps to check (send, the answer arrives, lane
  asks lane, the asker answers, the person signs a decision). Every command block has a Windows PowerShell twin.
- **The lanes page is for v0.5.45** and names bb4's FAULT 14a-c fixes (#960, #959); they stay listed until the
  recheck of item 14 passes.
- **CI** (ui-shell, #951, #954, #956): the extension's end-to-end run tried a 10 s poll (#951), which made main red,
  and went back to 30 s (#956); its waits keep their 30 s ceilings and only its sleeps follow the poll (#954). No
  change to what ships.
- **The lanes page wakes a lane on posts to it and on answers on its threads** (MH's bb4 run on v0.5.44). 2.11 gave
  lane-b no rule for posts addressed to it, so lane-a's posts with `to=lane-b-claims` did not wake it; it now has
  one, and each lane has `on-about-signer` rules for a post on and the closing of a thread it opened (`listen rules`
  says "9 rule(s) in force", was 4). Open faults lists bb4's FAULT 14a-c until the recheck passes. Section 4 gains item 14, **Lane asks lane**: lane-a asks lane-b, lane-b is woken and
  answers on the thread, the answer wakes lane-a, checked with lane-a in a terminal, in the conversation view and in
  the background.
- **The lanes page has no open faults on v0.5.44** (ui-dryrun's bb3 recheck on v0.5.44-rc1, the commit v0.5.44
  is tagged on): every item of section 4 passed.

## v0.5.44 — 2026-12-21

bb3 FAULT 11 on v0.5.43 (MH 21.12.): closing the whole window while a lane's conversation is open hands the lane back
to its own session, from a browser's second tab (#948) and from a host view whose take lapsed (#950). The window
opened by Open conversation stays quiet (#944); a stopped lane is called stopped everywhere (#946). The lanes page
sets code-server's `ignore-last-opened: true`. Releases are now tested as a release candidate before they are tagged.
It carries kernel v0.5.7 (kton, plankton and nekton) and ktonpkg at a217d9a, as v0.5.43 did.

### Fixed

- **Closing the window hands a lane back from a host conversation view** (cockpit-runtime, #950; bb3 FAULT 11 on
  v0.5.43): a window on the host writes a panel marker with no container, so when its take lapsed the sweep left the
  lane held for good. The marker now records `host`; the sweep ends a live host view that resumes the lane's
  conversation (TERM, then KILL), removes the marker, releases the take and hands the lane back, and counts a gone or
  reused pid as gone without signalling it. A marker from before `host` is ended only when its view is found live
  here. SPEC §12.9. Checked by `TestSweepEndsAHostViewOfALapsedConversationTake`, `TestSweepHostViewAlreadyGone`,
  `TestSweepHostViewOfAnotherSession`, `TestSweepEndsALapsedConversationTakeInAContainer`,
  `TestSweepGoneHandsBackAHostView`, `TestMarkerRecordsAHostPanel`.
- **A closed browser hands a lane back from the conversation view in a second tab too** (ui-shell, #948): with no window client for
  `kton.sessions.leftOpenMinutes`, the window ends its idle conversation view's process and hands the lane back. The
  agent extension's chat starts that process with `--resume=<id>` in one word, but the end only knew `--resume <id>`
  in two words, so it left the process running (and logged it as ended); the take was released while the chat kept
  the lane, and `session list` said conversation for ever. The end and the process check now also take an option's
  value in one word (`--<option>=<id>`, never a word that only contains the id), and the log says when a process was
  not ended (the hand back refused, session.held, because the view's process was still alive). A view the window ends
  itself now releases its take, then hands the lane back once its process is gone.
- **A stopped lane is called stopped everywhere** (ui-shell, #946): the toast of a message for a stopped lane says `<lane> is stopped`
  (with Start), a click on its row says `<lane> is stopped: nothing to open`, and a row from a cockpit without
  `status` says `— stopped`, as `cockpit session list` and the rows with a status do (#940). Before, these said
  "not started".
- **A window opened by Open conversation stays quiet** (#944): the second window (in a browser, the second
  tab) on the lane's folder ran a full workbench, because it opens at the click and the hand-off comes only after the
  take: the identity check's error toast, the poll status and the trees showed there too, and a late stop left a build
  and a poll in flight. Now the opening window writes an opening marker for the folder right before it opens the
  window (used once, fresh for 120 s, for that folder only); the new window takes it first and runs no workbench. Its
  status bar says `<lane> conversation · close this tab to hand it back`, and Home, Inbox and Decisions show `<lane>
  conversation. The workbench runs in your first tab; close this tab to hand it back.` without buttons; no toast,
  poll or badge. A window opened by hand on the folder stays a full workbench; a marker with no hand-off within the
  wait starts the workbench after all.

### Docs

- **Releases are tested before they are tagged** (MH 21.12.; AGENTS.md, "Releasing"): a release candidate
  `vX.Y.Z-rcN` (a GitHub pre-release with the same assets) is what the lane rechecks run on, and the release tag goes
  on the same commit once they pass; the release prep goes into the release's last PR; the tag goes on the commit CI
  passed on, without waiting for main CI again, only when that commit is exactly the one tagged.
- **The lanes page is for v0.5.44** and names FAULT 11's fix (#948, #950); it stays listed until the bb3 recheck
  passes it.
- **The lanes page's Open faults after the bb3 recheck on v0.5.43** (ui-dryrun): FAULT 9, 10 and 13 are off (fixed
  in v0.5.43 and passed); FAULT 10/11 (the window's address, fixed on the page by #947) and FAULT 11 (closing the
  whole window with a conversation open never hands the lane back) are on.
- **The lanes page sets code-server's `ignore-last-opened: true`** (ui-shell; ui-dryrun's bb3 recheck on v0.5.43,
  items 10 and 11): code-server sends its bare address to the last folder any tab opened, so after Open
  conversation's second tab on a lane's folder the window's address opened that lane instead of `~/lanes`.

## v0.5.43 — 2026-12-21

The fixes for bb3 on v0.5.42 (MH 21.12.): a message kept while a person typed is typed once the input line is empty
(item 9); in a browser, Open conversation opens the Claude Code conversation view in a second tab on the lane's
folder (item 10); a session row says the module's status word (item 13). The lanes page installs the Claude Code
extension and sets the conversation view's settings, and three recorder lines are reworded. It carries kernel v0.5.7
(kton, plankton and nekton) and ktonpkg at a217d9a, as v0.5.42 did.

### Fixed

- **A session row says the module's status word** (ui-shell, #940; bb3 item 13): `● <status>` as `cockpit session
  list` gives it (idle, running, attached, conversation, held; `— stopped`), with `· open in a tab here` beside
  conversation, held and stopped while this window's view holds the lane, and `· N new` for kept wakes. Before,
  conversation, attached and held read `● running · …` and stopped read `— not started`. A cockpit without `status`
  keeps the old words.
- **Open conversation in a browser opens a second tab on the lane's folder** (ui-shell, #943; bb3 item 10): the
  agent extension resumes a conversation only in a window on its folder, so code-server's window on another folder
  fell back to a terminal tab. The tab opens at the click, then the take, the open and the hand-off follow as on the
  desktop's second window; closing it hands the session back. A window already on the folder opens the chat in
  place; with no chat set, or a tab that does not open, the terminal tab stays.
- **A wake kept at a person's typed input is typed once the input line is empty** (cockpit-runtime; ui-dryrun bb3
  on v0.5.42, item 9). A wake that came while a person was attached with half-typed text was kept, rightly; but
  when they then cleared the line (C-u) and their terminal detached, nothing flushed (neither runs a hook), and
  `session list` showed the lane idle with the wake waiting for ever. The host's sweep (every 30 s after a
  listener's pass, and `session sweep`) now also flushes the kept wakes of each session that is ready for them: in
  its tmux pane as the terminal's, no take or panel holding it, a kept wake that waits for a turn, no dialog, no
  turn running, an empty input line, attached or not. They are typed and recorded as `flush` does; a session not
  ready keeps them untouched, and only sessions with kept wakes have their screen read. `session sweep --json` adds
  `delivered` (the sessions it typed to), and the pass line adds `, delivered kept wakes to <names>` when there are
  any. Checked by `TestTheSweepTypesAWakeKeptAtTypedInputOnceTheInputIsEmpty`,
  `TestTheSweepTypesAKeptWakeToADetachedIdleSession`, `TestTheSweepKeepsWakesOfASessionNotReady`.
- **Three recorder lines say what happens** (cockpit-runtime; comms on v0.5.40, examples #151/#152). Words only;
  what is signed is unchanged.
  - The corpus line for a run after `cockpit recorder base-on` said "(this run read inputs base-on brought of that
    step, unchanged: any such run is a rerun of it until checkout --remove …)", which read as contradicting "based
    on". The record is a new step whose corpus names that step, not a claim that it reproduces it; the line now says
    "based on <short> (it read, unchanged, inputs that base-on brought from that step; every such run is based on it
    until checkout --remove <id>)", and the rule's comments say the same.
  - Counts of steps are said in the singular for one: check-in's "it comes from 1 step already checked in", "Checked
    in <file> with 1 new step", the plan's "<file> comes from 1 step: …", and reproduce's "1 of 1 step reproduced".
  - `cockpit recorder status` named who kept an input as is (`recorder select … --keep-as-is`) by git's author name
    whenever the identity verb was off; it now names the key the checkout signs with, as check-in does (the
    identity's session_id, read from the configuration). A new keep records it (`key` in
    `.kton/local/inputs-changed.json`); a keep from before still shows the name it stored.
  Checked by `TestTheBaseOnLineSaysTheRunIsBasedOnTheStep`, `TestCheckInCountsStepsInTheSingularAndThePlural`,
  `TestCheckInCountsTwoNewSteps`, `TestReproLineCountsOneStep`, `TestStatusNamesTheKeyThatKeptAnInputAsIs`.

### Docs

- **docs/lanes-from-a-fresh-machine.md is for v0.5.43**, and its Open faults section names the v0.5.43 fix of
  FAULT 9, 10 and 13; they stay listed until the bb3 recheck passes them.
- **The lanes page sets the conversation view's settings** (ui-shell, ui-dryrun's bb3 pre-check): 3.5 sets
  `kton.sessions.chat.extension` and `kton.sessions.chat.openCommand`, without which Open conversation opens a
  terminal tab; 3.1 says why Claude Code does not ask to trust a lane's folder.
- **The lanes page installs the Claude Code extension in code-server and lists bb3's faults** (ui-dryrun, bb3 on
  v0.5.42): 3.1 adds `code-server --install-extension Anthropic.claude-code`, for item 10's conversation view; the
  Open faults section names FAULT 9 (session module), FAULT 10 and FAULT 13 (extension), each with what fixes it.

## v0.5.42 — 2026-12-21

The lane states, finished for the bb3 run (MH 21.12.): a lane open in a window's conversation says `conversation`, not
`held`, in `session list` and in the row, and the window's `<lane>: N new, type check` notice comes for it; kept wakes
are never lost. Reading trust is faster: a signature's keyid picks the one trusted key it is checked against (`ask
feed` on a 38-branch hub from 49.5 s to 1.3 s). ADR-040 (identity per branch) is accepted, to be built after the
freeze. It carries kernel v0.5.7 (kton, plankton and nekton) and ktonpkg at a217d9a, as v0.5.41 did.

### Changed

- **A signature's keyid picks the one trusted key it is checked against** (SPEC §9.1; kton lane, 21.12.): a
  signature whose keyid names a trusted key is checked against that key alone, one whose non-empty keyid names no
  trusted key is untrusted without a check, and one with an empty keyid is still tried against every trusted key. A
  relabelled but genuine signature now reads as untrusted, never as another key's. Reading a store full of
  strangers' records no longer costs one check per record and trusted key (`ask feed` on a 38-branch hub: 4,356
  untrusted records × 182 keys). One helper, `internal/verify/signedby`, used by `SignersOf`, `ResolveTier`,
  `Tiers`, `FotonByID`, the federation status, `say`'s subject and other-writer checks, `fetch` and `reproduce`.
  A package's labels keep checking every key in its own `keys/`: those are not trusted keys. No cache. Checked by
  `TestSignersOf_AKeyidRelabelledToAnUntrustedIDReadsAsUntrusted`,
  `TestSignersOf_AnEmptyKeyidIsTriedAgainstEveryTrustedKey`,
  `TestSignersOf_AKeyidNamingOneTrustedKeySignedByAnotherReadsAsUntrusted`,
  `TestSignersOf_TwoTrustedKeysWithTheirOwnKeyidsAreBothNamed`,
  `TestSigners_ARelabelledSignatureIsNotTriedAgainstEveryTrustedKey`,
  `TestSigner_IsTheFirstConfiguredKeyNotTheFirstSignature`
  (a record's signer is still the first trusted key, in `trust.tiers` order, that verifies it).
### Fixed

- **Kept wakes are no longer lost to a concurrent take or rewrite** (cockpit-runtime; kton-review on #927). A
  session's kept wakes, `state/<name>.pending`, were read and then removed by a take (a flush, the hook's hand-over)
  and, since #927, read, changed and renamed into place by a call that joins a rule's look; a wake another process
  kept in between (a `session wake`, a rule's look, a flush keeping them again) was removed unseen or written to the
  file the rename replaced. Every append, take and rewrite now holds an exclusive `flock` on
  `state/<name>.pending.lock`, only for the file's own work (unix; elsewhere the lock does nothing). A flush also
  delivered what it had read before waiting for the prompt (up to 10 s with `--settle`) and then removed whatever
  was kept by then: a wake kept during that wait was lost. It now delivers what its take removed, and keeps them
  again in one write when the wake fails. SPEC §12.9 (**Kept wakes are never lost**). Checked by
  `TestKeptWakesAreNotLostToATake`, `TestKeptWakesAreNotLostToSetAbout`, `TestAKeptWakeWaitsForAnotherProcesssLock`,
  `TestAWakeKeptWhileAFlushSettlesIsDeliveredWithIt`.
- **The notice and the row also for a conversation held in a terminal tab** (ui-shell, #932): `<lane>: N new, type
  check` comes while this window's own tab holds the lane, whether the module says `conversation` or `held`; the row
  says `● running · open in a tab here` (plus `· N new`).
- **The conversation view takes the lane as a conversation** (ui-shell, #934): Open conversation's take and its
  refresh pass `--conversation` where `version --json` lists `session.take-conversation`, so `session list` says
  `conversation` (#933); an older module is not asked.
- **A lane open in a window's conversation says conversation, not held** (MH 21.12.; SPEC §12.9):
  `session take <node> --conversation` marks the take a window's conversation view holds (`"conversation": true` on
  the take; a session node only, else `session.not-session`; a refresh keeps it, `--refresh --conversation` sets it),
  and `status` says `conversation` for a session such a take holds, before `held` and `attached`; any other take is
  still `held`. The table `session list` prints says `● running · conversation` where `status` is `conversation`
  (a panel's view, too, which it called held before), and `● running · held` only where `status` is `held`. The module lists the feature `session.take-conversation`; ui-shell passes `--conversation` with its
  take when it sees it. Checked by `TestATakeMarkedConversationSaysConversationAPlainTakeHeld`,
  `TestStatusIsTheWordAPaneRenders`, `TestTakeConversationIsAFeature`,
  `TestListTableSaysConversationWhereStatusIsConversation`.

### Docs

- **docs/lanes-from-a-fresh-machine.md is for v0.5.42**: every v0.5.41 on it now names this release; nothing on the
  release path (assets, lane@1, workgroup@1, the kernels) changed.
- **ADR-040 accepted: identity per branch** (`docs/decisions/adr-040-identity-per-branch.md`, MH 21.12.): `cockpit
  branch <name> [--as <key>]` in the git backend maps a branch to the key the checkout signs with there
  (`.kton/local/identity.json`, never committed), so switching branch switches the signer, `publish` included. There is
  no `publish --as`. The build comes after the freeze; until then, a git worktree per signer.

## v0.5.41 — 2026-12-21

The lane states (MH 19.12.): how a lane behaves in each state of the Sessions pane. A message for a lane that is idle
or open in a terminal is typed in; "Open conversation" is back next to "Open in terminal" and opens the lane in the
conversation view, where the window says what is new ("lane-a: 2 new, type check") and `check` hands it over; closing
a view or the window, even with the extension host kept alive, hands the lane back to its own session; only Stop, asked
first, ends one; `session list` names each state (`idle`, `running`, `attached`, `conversation`, `held`, `stopped`).
A listen-rule's action gets the matched claim decoded, so `session.wake` says what the newest wake is about. The guide
docs/lanes-from-a-fresh-machine.md is for v0.5.41, and its section 4 checks each state. ADR-039 (everyone works on
their branch) is proposed. It carries kernel v0.5.7 (kton, plankton and nekton) and ktonpkg at a217d9a, as v0.5.40 did.

### Added

- **tools@1, the words for tools** (ADR-038 section 6, build step B1; SPEC §8.13): a neutral package in
  `packages/tools/`, sealed into `packages/tools@1/` with the package key `f0e3240cff7089ab` (package `sha256:ccaa92f9cfa4b7363c8be4ca76307014d6e2e41bf035c659996b46a4da51690c`,
  revision 1 `sha256:04430585665701da37bbef1dd91135d052ee4f2bb56a20e32cbc94dccd6dc1aa`). Templates `tool` (name; version, type, description, the tool-wide `normaliser`),
  `used-for`, `normaliser` (description, rationale, `scope` tool-wide or test), `comparator` (description,
  rationale, verdicts), `installed`, `qualifies-as` (kton's `https://kton.dev/v/qualifies-as`, with the
  qualified-environments example's fields `spectrum`, `check`, `verdict`, `value`; `verdict` is an enum of
  `qualified` and `withdrawn`, and only `qualified` counts, as kton-review asked on #65), `objects-to`, `composed-of`;
  every other predicate under `https://kton.dev/v/tools/`; no `level` and no tolerance anywhere. Queries
  `tool-of-run` (the tool from the record's `envRef`, the class from its `environment`, and whether a key of `TIER`
  qualifies it with a check foton in view that read the spectrum it names: trusted, untrusted, check-unread,
  check-missing, not-qualified), `qualification` (with the check foton's report and each
  objection), `class`, `steps-described`, `parts` (one level). `installed` also takes the six fields `cockpit
  install` fills, so installing any package still signs where tools@1 is allowed; ADR-038's required `class`,
  `identity` and `programs` are left to `tool install` (B3). What the index does not hold yet (a tool carried only
  in a producer's `kton-env/v1` statement, the report's rows, parts of parts) is listed in the package README as
  later steps. Checked by `TestNeutralPackages_ToolsInstallAndSignWithEveryTemplate`,
  `TestNeutralPackages_ToolsCarryNoNonNeutralIRIAndNoPersonName`, `TestNeutralPackages_ToolsToolOfRun`,
  `TestNeutralPackages_ToolsQualification`, `TestNeutralPackages_ToolsClassStepsDescribedParts`,
  `TestNeutralPackages_ToolsCountOnlyTheVerdictQualified`, and the sealed-bytes test.

- **Lane states for the Sessions pane** (MH 19.12.; SPEC §12.9): `session list --json`, `who` and the host's
  `state/list.json` add `status` (`stopped`, `conversation`, `held`, `attached`, `running`, `idle`) and `newest` (the
  `area`, `subject` and `thread` the newest kept wake carries), beside `pending`; every
  existing field stays byte for byte. `session take <node> --ttl S` starts the lease with the take. The sweep also
  hands back a session whose view (a panel with a container) is gone without a `SessionEnd` and no take holds; its
  kept wakes are typed once the prompt is drawn; `sweep --json` lists these as `gone`. Checked by
  `TestStatusIsTheWordAPaneRenders`, `TestListCarriesStatusPendingAndNewest`,
  `TestAWakeToAnOpenViewIsKeptAndGivenAtTheNextPromptOnce`, `TestClosingTheViewHandsBackAndTypesTheKeptWakes`,
  `TestHandoverNeverStartsBesideALiveView`, `TestTheSweepHandsBackAViewWhoseProcessIsGone`,
  `TestATakeWithTTL300LapsesIntoAHandback`, `TestTakeTTLUnderATakeAboveAnswersThatTakeUnrefreshed`.

- **`newest` says what the newest wake is about** (SPEC §12.9): the action `session.wake` keeps the matched claim's
  `area`, `subject` and `thread` (string fields only) on its look, so `session list --json`, `who` and the host's
  `state/list.json` show them as `newest`; a later call that joins the look gives it its own (the latest call's), and
  a flush that keeps the wakes again keeps the newest's. Checked by `TestWakeActionFieldsAreTheNewest`,
  `TestTwoWakesNewestIsTheSecond`, `TestWakeWithoutThemOmitsNewest`, `TestWakeIgnoresNonStringFields`,
  `TestAFlushThatKeepsAgainKeepsTheNewest`.

- **The Sessions pane's rows say the module's status** (ui-shell, #928): idle, running, attached, `conversation` here
  or elsewhere, held with its take, stopped; `· N new` while wakes are kept; a lane open in this window's
  conversation view gets one toast `<lane>: N new, type check` each time the count rises. An older cockpit without
  `status` shows its `state`.
- **Open conversation opens the conversation view again** (ui-shell, #926), next to Open in terminal. Closing a view
  or the window hands the lane back to its session; the watchdog says on the status bar when it ended a view left
  without a window client.
- **Open in editor attaches like Open in terminal, and no row action takes a lane** (ui-shell, #919).
- **Stop on a running session row, always asked first** (ui-shell, #921).

### Changed

- **A listen-rule's action gets the matched claim decoded** (`module.ActionInput.Template` and `Fields`; SPEC §12.7,
  ADR-026 amendment A1): its template and its field values, as the listener read them, next to the rule's and the
  claim's ids and the value. An action such as `session.wake` can name what arrived (area, subject, thread) without
  reading the claim again (cockpit-runtime, for the lane notice, MH 19.12.).
- **`federation pull` and `federation add` say that a `dir` source is read in place** (from comms' identity guide,
  which read the bare "no source to pull" as a failure). With nothing to pull but `dir` sources configured, the text
  form of `federation pull` names each, `<name> (dir): read in place, nothing to pull`, and its refusal says why;
  the exit code, the refusal code `source.none` and the `--json` output are unchanged, and with no source at all the
  text is as before. `federation add` of a `dir` source no longer points at `federation pull`; it says the folder is
  read in place. No behaviour changes (SPEC §9.8 as it is). A new test checks that `ask reproductions` counts a `dir`
  source in `repo.mode local`, signing with its own keys, also for what it publishes after `federation add` with
  no pull (SPEC §9.3).
- **A shell, a program and R are recorded through the cockpit; `recorder.sh` and `kton-R` are gone** (cockpit-runtime;
  MH 19.12., step 5, D1–D4 (a)). `cockpit recorder env [--prefix DIR]` prints only `export` lines (the shim in
  `LD_PRELOAD`, `KTON_TRACE_LOG`, `KTON_TRACE_HASH=@<cache>/kton-cockpit/watched`, `R_PROFILE_USER`, `KTON_R_HOME`,
  `<prefix>/bin` on the `PATH`), computed in Go; evaluated twice it changes nothing more, and a library already in
  `LD_PRELOAD` stays after the shim. `cockpit recorder exec [--prefix DIR] -- <cmd> [args]` becomes the program with
  the same variables, no shell in between. `cockpit recorder r [--prefix DIR] [-- args]` replaces `kton-R`: it becomes
  R (`$KTON_R`, radian say), keeps a variable the caller set, and refuses without an installed shim ("run cockpit
  recorder install", nothing is built). R now hashes under the folders `record on` lists, like every recorded
  program (not under `$PWD`), so record on and off control R too. One builder sets these variables for `env`,
  `exec`, `r` and the doctor's probes. `install --profile` writes `[ -x '<cockpit>' ] && eval "$('<cockpit>'
  recorder env)" # kton recorder (cockpit recorder install)` (the cockpit as it was started, a link on the `PATH`
  such as `~/.local/bin/cockpit` say, so an upgrade that repoints the link keeps it working; else its resolved path;
  the `bin/ktonwatch` link now names the same; `--prefix` added for another prefix) in place of the line that sourced `share/kton/recorder.sh`, by rename,
  keeping the file's other lines and mode, also in the `~/.bash_profile` it writes to; it no longer writes
  `recorder.sh`, and removes an earlier install's once no shell file names it (kept and said while one does; one it
  did not write is never removed). Without `--profile` no rc file is touched, and install says which file still has
  an old `recorder.sh` line. Install removes an earlier install's `share/kton/r/kton-R` (only ours, by its header).
  The kton-recorder extension runs a reproduction's R as `<kton.recorder.cockpitPath> recorder r -- …`; the
  `kton.recorder.ktonRPath` setting is retired (kton-recorder 0.7.3). Feature words `recorder.env`, `recorder.r`.
- **docs/lanes-from-a-fresh-machine.md was made for v0.5.40, and is for v0.5.41 since this release** (MH 18.12.):
  every step is a released command of the release it names.
  The cockpit, the package tarballs (`package-<name>-<n>.tar.gz`) and the workbench VSIX are downloaded from the
  release and checked against its `SHA256SUMS`; the packages are installed from the extracted tarballs (#866);
  `cockpit index install` fetches Oxigraph (#896, #897); the listener's and the window's keys are `keygen --agent`
  (#868); the session home is `cockpit session config` (#876); `new-for` leaves out `listen-ran` (lane@1
  revisions 2 and 3, #867, #887); the Sessions pane's host config is `cockpit session host-config` (#875). The
  open faults table is empty, and the v0.5.39 ways are gone. One command per line.

### Fixed

- **A wake kept while a session was held is typed when the session starts again, not handed over as context**
  (cockpit-runtime; ui-dryrun run bb2 on v0.5.40). A take held lane-a while a window ran the program outside tmux,
  and a wake was kept. When that process ended, the session module started lane-a again in tmux, and its
  `SessionStart` hook handed the look line over as context and recorded it as delivered (`how: context`). Context
  at `SessionStart` starts no turn: the resumed program sat at an empty prompt, the wake went unanswered, and
  `session list` showed nothing open. Now `SessionStart` hands over nothing. A session in a tmux pane gets a
  background `session flush <name> --settle`, which waits up to 10 s for an empty prompt with no turn running (the
  readiness `handover` already waits for), then types the kept wakes as one (`how: typed`); when that prompt does not
  come, they stay kept and `session list` shows them waiting. A session outside tmux keeps them for its first prompt,
  where they go as context with the turn that starts. `session flush` takes `--settle`. SPEC §12.9 (the hook).
- **A wake is typed into a session with a terminal attached when its program is idle at an empty prompt**
  (cockpit-runtime; ui-dryrun and ui-shell, run bb2 on v0.5.40, fault S4; MH 19.12.: closing a window leaves lanes
  running and woken). `session wake` typed only when nobody was attached, but a closed code-server window keeps its
  attach terminal (persistent terminals), so every wake to that lane was kept for good. Now an attached session gets
  the wake typed when no turn runs and its input line is empty (the readiness `handover` waits for); with typed
  input it is kept as before (`queued: a person is attached`) and goes with the person's next prompt as context, or
  is typed by the next flush at an empty prompt (the `Stop` hook's, a detach's, a release's). `session flush` no
  longer keeps wakes only because a terminal is attached. SPEC §12.9 (Wake, Flush).

### Docs

- **ADR-039 proposed: everyone works on their branch** (`docs/decisions/adr-039-everyone-works-on-their-branch.md`,
  MH 19.12.). A git source reads every branch of its remote; bringing chosen fotons to a branch (to `main` or any
  other) brings their files, without a merge and without their claims; ADR-034's records push becomes optional
  policy. The build waits for MH's go.
- **docs/lanes-from-a-fresh-machine.md after the v0.5.40 runs** (MH's finish line): `index status` after the first query
  (#906); workspace trust off for the window, else the workbench does not run (#908); the `look` line says how a
  woken lane answers (`posts` with `kind=answer`, #909) and proposes (`proposes` with the asker's 16-hex key id as
  `decider`, #910); the personas on a second machine, one branch prefix on a shared remote, and 2.1's group for the
  local bare repository only (#911), and 2.7 creates the personas without it, adding them only with that repository
  (#915). Section 4 checks how a lane behaves in each state of the Sessions pane (MH 19.12.): idle and
  open nowhere, a message is typed in; Open in terminal, typed in too; Open conversation, the conversation view, where
  the window says what is new and `check` hands it over; opening or closing a view or the window never stops or
  holds a lane; only Stop ends one; and the row's state is right after each step.
- **The recorder's shell, program and R in the docs and SPEC, after #905.** docs/BETA.md section 1 says
  `eval "$(cockpit recorder env)"` for a shell, the line `cockpit recorder install --profile` writes for it (with the
  cockpit that ran install; it replaces an earlier such line), `cockpit recorder exec -- <cmd>` for one program and
  `cockpit recorder r` (`KTON_R=radian`) for R in a terminal, in place of `recorder.sh` and `kton-R`. SPEC §12.10
  adds clauses (a)–(d) for `recorder env`, `exec`, `r` and `install --profile`, each with its tests, and the feature
  words `recorder.env` and `recorder.r`. The recorded-flow acceptance checks the rc line `install --profile` writes
  and that no `share/kton/recorder.sh` is there. cockpit-asif's comment no longer names `kton-R` as current.

## v0.5.40 — 2026-12-19

The lane-system finish line (MH 18.12.): `cockpit keygen --agent`, `cockpit session config` and `session
host-config`, `cockpit index install` with the pinned Oxigraph and the index daemon as a process, the packages (now
with workgroup@1) and the Oxigraph binaries as release assets, lane@1 revision 3, the shared-index fixes, and
`install.sh` and `fetch-release.sh` gone (a test now keeps scripts off the install and run paths). The guide that sets
lanes up from a fresh machine with these released commands, docs/lanes-from-a-fresh-machine.md, follows on main. It
carries kernel v0.5.7 (kton, plankton and nekton) and ktonpkg at a217d9a, as v0.5.39 did.

### Added

- **The index daemon as a process from the pinned Oxigraph binary** (MH 18.12.: "daemon as a process"). Under
  `index.kind: oxigraph` with neither `query.image` nor `index.url`, the cockpit starts the binary `cockpit index
  install` placed (`serve --location <store> --bind 127.0.0.1:<port> --timeout-s 120`, in a session of its own): the
  same shared daemon per machine, store, lock and life cycle (start, stop, flush with the binary's `optimize`, sweep,
  rebuild), with no container engine. Its lock records engine `process`, the pid, the binary and the binary's id
  (version and pinned sha256) as its image; the binary is checked against the pin at each start. The configuration is
  accepted without the binary (a cockpit without an index still reads and writes); a query is then refused
  `query.not-configured` naming `cockpit index install`, and `cockpit doctor` says so. `index status` shows the
  process and binary. No memory ceiling for a process (`index.memory` recorded, not enforced). `query.image` works as
  before, and a query run still needs it. SPEC §9.9 and SPEC §12.4; ADR-012 amendment to section 4; docs/sparql.md; README, Install.
- **The pinned Oxigraph binaries are release assets** (MH 18.12.: "pinned Oxigraph from the release asset"):
  release.yml attaches `oxigraph-0.5.11-<os>-<arch>[.exe]` for every release platform and upstream's
  `oxigraph-0.5.11-LICENSE-MIT` and `-LICENSE-APACHE`, listed in the same `SHA256SUMS`. The new `cmd/oxipins`
  reads the one pin list the cockpit compiles in (`internal/index/oxibin`): `print` lists it, `fetch -o DIR`
  downloads each file from upstream's release, refuses one whose sha256 is not its pin, and writes it under the
  asset name, and `verify DIR` checks a folder against it. So a release carries only the bytes `cockpit index
  install` accepts, and that command takes them from the release first.
- **`cockpit index install [--from FILE]`: the pinned Oxigraph binary** (MH 18.12.: "pinned Oxigraph from the release
  asset, else upstream, one compiled-in sha256 list"). One list of pins in the source (`internal/index/oxibin`):
  Oxigraph 0.5.11, and per release platform upstream's asset name and its sha256 as upstream's release page lists it.
  The command places this platform's binary in `<user cache>/kton-cockpit/oxigraph/0.5.11/`: from `--from FILE`,
  else the running cockpit's release asset `oxigraph-0.5.11-<os>-<arch>`, else upstream's release, each checked
  against the same compiled-in sha256; other bytes are refused from any source, and an unknown platform is refused
  naming `index.url` and `query.image`. Go's HTTP client, no curl. SPEC §12.4. The daemon does not use it yet; the
  process daemon follows in its own PR.
- **No new script outside tests, examples and docs: `internal/noscripts`** (MH 18.12.: go on the no-scripts
  order, step 1). A Go test, stdlib only, reads the repository from the git index (or walks the directory when
  there is no git) and fails on a script outside `.github/`, `acceptance/`, `docs/`, `examples/`,
  `extension/test/`, `recorder/demo/`, `recorder/shimtest/`, `uat/`, `testdata/` folders and test files. A file
  is a script by its extension, a shebang, git's executable mode on a text file, a JSON `argv` that runs a shell or
  interpreter (past `env`, `sudo` and other wrappers; or a `sh -c` string outside prose keys), or a make file. A
  name exempts only test-runner files (`*_test.go`, `test_*.py`, `*.test.js|ts|mjs|cjs`); any other script needs
  an exempt place, `test/` and `tests/` folders included. The 13 scripts still elsewhere
  on `main` are listed with the reason each is there (install path, R and Python hooks, maintainer tooling, the
  retired workgroup extension); an entry whose file is gone or no script any more fails too, so the list only
  shrinks. Each rule has a mutant test on a fixture tree. The rule is in `CONTRIBUTING.md`.
- **`cockpit session config`** (cockpit-runtime; MH 18.12.: a setup step that needs a hand-edited file is a fault of
  the cockpit): the session home's `config.json` read and set one setting at a time, as `cockpit config` does for
  `cockpit.config.json`. `session config` prints every setting, `session config <key>` one as JSON, `session config
  <key> <value>` sets it, `--unset` removes it; `--home H` as the other session commands. Keys: `tmux`, `look`,
  `lanes`, `lanesTier`, `protected`, `env` (and `env.<name>`), `tree` (and its fields), and `sessions.<name>.args` for
  a session the home has; a session's folder and ids stay adopt's, start's and fresh's. A key the module does not
  read is refused naming the ones it has, a value of the wrong type is refused, both before anything is written;
  the file is changed atomically, keeping the other keys, their order and unknown keys, and is created in a fresh
  home. `cockpit/sessionmod/README.md` and SPEC §12.9 (**Config**) say so.
- **docs/lanes-from-a-fresh-machine.md** (MH 18.12.): the lane system set up from a clean ubuntu:24.04 machine,
  step by step, as run with release v0.5.39 (lead, two lanes with Claude Code sessions, two persona users, the
  listener, a VS Code window), plus the workflow a run has to show. Steps that need more than the released cockpit,
  git, tmux and the documented installers are listed as open faults with the PR that fixes each (#866, #867, #868,
  #875, #876);
  a fix to a fault changes this page in the same PR. Linked from the README.
- **The sealed packages are release assets** (MH 18.12., from cockpit-runtime's fresh-container run, finding 1):
  release.yml attaches each folder `packages/<name>@<n>/` (lane, threads, listen, decisions, steps, member) as
  `package-<name>-<n>.tar.gz`, listed in the same `SHA256SUMS`, so installing lane@1 no longer needs a clone of
  kton-cockpit at the tag. The new `cmd/pkgtar` packs them reproducibly (sorted entries, zero times, owner 0,
  fixed modes, a gzip header without name or time); its tests build them twice and compare the sha256, and check
  that extracting each gives back its folder. `cockpit install` still takes a folder: download, check the
  `SHA256SUMS` line, extract, install (README, Install; `packages/README.md`). No `@` in the asset name, since
  GitHub renames such an asset.
- **`cockpit keygen --agent <name> [--tier <tier>]`: an agent's key without a checkout** (MH 18.12., from
  cockpit-runtime's fresh-container run, finding 4; SPEC §8.7). A listener's or a lane's key for `say --as` used to
  take a throwaway checkout, since keygen always binds one, and a hand edit of `identity.keyring`. `keygen --agent`
  writes the foton key and the claim key into the keyring `say --as` reads (the checkout's `identity.keyring`, else
  `KTON_KEYS`, else `~/.kton-keys`), binds no checkout, prints both key ids and refuses a name the keyring holds
  already (`keygen.exists`) or a tier holds already (`keygen.pubkey`), before a key is written. In a checkout whose identity names no keyring it names that folder as `keyring`. With
  `--tier` it puts the public halves into `.kton/keys/<tier>/` and names the tier in `trust.tiers` (not `self`:
  `keygen.tier`). Go: `KeygenRequest.Agent` and `Tier`; `KeygenKey.KeyID`. A flag of an existing command, not a
  new verb (ADR-009).
- **workgroup@1 sealed in `packages/`, installable from a clone** (cockpit-runtime; ADR-033 1.3): the workbench's
  Sessions view needs the workgroup package's revision 4 (the Sessions composition with `tree.bySurface`), which a
  tag had only as sources (`recorder/workgroup/package/workgroup@4`, "nekton is missing" on install). Its sources move
  to `packages/workgroup/` and the sealed build is `packages/workgroup@1/` (package
  `sha256:cb15ffca3000e3a33f2a53b15ca267f198640d2e40e4770e110fb34c99923618`, revision 4
  `sha256:4ea2e09b601a9e2449202560184b2b648f888054aba86c7be8e9148ea0e9678e`), sealed with the package key
  `f0e3240cff7089ab` like every package there: `cockpit install packages/workgroup@1 --allow`. The sealed-builds test
  covers it, its composition and host source byte for byte. A window that allowed a workgroup build sealed elsewhere
  allows this package id instead.
- **`cockpit anchor <record id>` and `cockpit fetch <sha256:…> --trust-keys <dir> [--allow-local]`, moved here
  from kton** (kton #103/#104, MH 17.12.): the kernel repository imports no network package any more and keeps
  only the verification halves. `cockpit anchor` is a command of the anchor module (`cockpit/anchormod`, now a
  module with the record hook in `cockpit/anchormod/anchorhook`): it anchors a record this repository already
  holds, by id, submits the envelope the store holds, attaches the verified entry as the hook does and persists
  it; off until `claims.allowedModules` names `anchor` or `anchor.enabled` (SPEC §11.3). `cockpit fetch` is the new
  fetch module (`cockpit/fetchmod`, in `cockpit/defaults` and the preset `full`), with kton's guards unchanged: a
  120 s timeout, the destination check on the URL, every redirect and again in the dialer, a 512 MiB cap,
  `--trust-keys` before anything is dereferenced and `file://` only with `--allow-local`; off until
  `claims.allowedModules` names `fetch` (SPEC §12.12). Unlike kton's, it builds in no location term: which claims
  are locations comes from the installed templates (each with a `url` field, such as located-at), and without one
  it refuses. Rekor submission is `internal/sigstore`; the checks stay
  the kernel's (`kton.dev/kton/sigstore`). Both are CLI and Go, not MCP, and sign nothing.
- **threads@1: open threads and recent answers, so the window reads only what it shows** (SPEC §8.11; MH 17.12.).
  `open` (optional bind `AREA`) returns `messages`' columns for the messages no `closes` ends, neither about the
  message nor about its thread's root, newest first: msg, kind, thread, area, title, text, why, to, postKind, from,
  fromTier, s, when, about, answers, closes (empty), evidence, type. `answers-since` (binds `ME`, a key id or agent
  IRI, and `SINCE`, an `xsd:dateTime`) returns the replies (`posts` of kind answer) on threads `ME` opened and the
  `closes` about messages `ME` signed, made after `SINCE`, newest first: d, answers, closes, from, fromTier, s,
  when, text, area, thread, kind. A window can read these instead of every message and every closing claim. With
  decisions@1 admitted too, the two `open` queries are asked as `threads/open` and `decisions/open` (SPEC §8.1).
  threads@1 revision 5 (`sha256:a353e01f1e94dcc62215f8c158e3c29b2b3721987964042b3ee75caa354df706`), built with
  `scope verticle` onto `packages/threads@1` and sealed with the package key `f0e3240cff7089ab`. Checked by `TestNeutralPackages_ThreadsOpen` and `TestNeutralPackages_ThreadsAnswersSince`.

### Changed

- **The recorder VSIX is packed in Go, and `recorder/build.sh` and `recorder/positron/pack.py` are gone**
  (cockpit-runtime; MH 18.12.: no scripts, step 4). `go run ./cmd/packvsix` in `recorder/` (or
  `go run ../cmd/packvsix .` in `recorder/positron/`) writes `.build/kton-recorder-<version>.vsix` and prints its
  absolute path: the same entries in the same order, each with the same bytes, date (1980-01-01) and mode (0644) as
  pack.py's; only the compressed bytes differ (Go's deflate). Still byte-reproducible (its test packs twice with a
  touch between). `ci.yml` and `release.yml` call it (pack.py only for a tag from before it). `build.sh` ran two
  lines: the shim is built by `cockpit recorder install`, ktonwatch is `cockpit ktonwatch`; the demos run the gcc
  and `go build` lines themselves, and `kton-R` without a shim says to run `cockpit recorder install` (or set
  `KTON_SHIM`) instead of building one. `internal/noscripts` allows neither file any more.
- **`~/.local/bin/ktonwatch` is a link to the cockpit, no longer a script** (cockpit-runtime; MH 18.12.: no scripts
  on the install or run path). A cockpit started under the name `ktonwatch` (argv[0]'s base name exactly that) runs
  its `ktonwatch` verb, so `ktonwatch serve …` is `cockpit ktonwatch serve …`; under every other name nothing
  changes, and a build without the ktonwatch module refuses it as `module.absent`, as `cockpit ktonwatch` would be.
  `cockpit recorder install` places `<prefix>/bin/ktonwatch` as a link to its own path (resolved), replacing the
  two-line script an earlier install wrote and an earlier link; any other file there is refused, named, and left as
  it is. The shim no longer records an `sh` exec each time the watcher starts. SPEC §12.10, `recorder/README.md`.
- **The recorder's Positron extension runs no shell and no python3** (cockpit-runtime; MH 18.12.: no scripts, step 3;
  kton-cockpit's inventory rows 18–21). kton-recorder 0.7.2. The story's publish no longer types lines into a bash
  terminal: each line is one `execFile` of the cockpit with its arguments, in a "kton cockpit" terminal the extension
  drives (as improve mode already did), which shows each call, the say requests it sends and what the cockpit says.
  The words' claims and model-claims take the foton id from the publish's JSON answer in JS, not through inline
  `python3 -c`; a say batch gets its requests on stdin. What is published is the same requests; a git-mode publish
  still goes on past a failing line as the typed lines did, and improve mode still stops at the first. A line that
  is not the extension's own quoting is refused, not run. The local reproduction of a lineage (`reprolocal.js`)
  runs each recorded call as its program and arguments (the recorder writes the call as its argv joined for the
  shell, which is read back), and the project's NONMEM normaliser as the program it is; a call that needs a shell
  (`|`, `>`, `$` …, edited by hand) is a failed step that says so. The recipe's reproduction runs kton-R itself
  (installed executable) instead of `sh kton-R`. `noshell.test.js` watches every child process of these paths.
  `cockpit recorder reproduce` runs the normaliser the same way (its copy in the folder, made executable; no `sh` in
  front): one without a `#!` line is not run in either place, and the step says so ("has no #! line, so it cannot
  run as a program") instead of a silent byte comparison.
- **The cockpit writes the window's host config: `cockpit session host-config`** (cockpit-runtime; MH 18.12.: no
  scripts in the lane system). It writes `.kton/local/host.json` of the kton checkout it runs in, mapping the
  workgroup package's `workgroup/sessions` source and `workgroup/start`, `workgroup/stop`, `workgroup/attach` acts
  to `<cockpit> session list --json` and `<cockpit> session start|stop|attach ${name}` with `KTON_SESSION_HOME` set
  (`--home`, default the module's own; `--cockpit`, default the running cockpit), the same lines
  `packages/workgroup/host-config.sh` printed. It keeps the file's other entries, rewrites nothing when the file
  already says so, refuses a file that is not a JSON object and a folder outside a kton checkout; `--print` shows the
  file without writing it (SPEC §12.9, The window's host config). `packages/workgroup/host-config.sh` (bash with inline
  python3) and the old copies in `recorder/workgroup/package/workgroup@2` and `@3` are removed; the sealed
  `packages/workgroup@1` never carried the script and is unchanged. workgroup@2's `--kw` and `--status` lines are
  not written by the command: a window that still wants them maps them by hand.
- **The SPEC's header names the cockpit release** (MH 17.12., from comms-review's editorial review): `### Cockpit
  release: vX.Y.Z` instead of a document version of its own; who decided what and when stays in this CHANGELOG.
  `TestSpec_TheHeaderNamesTheNewestRelease` fails when the header and the newest release heading here differ,
  so a release sets both.

### Fixed

- **recorder check-in: `--describe`/`--rationale` take the key `--json` prints for a step** (examples
  git-and-kton, recorder step 2, v0.5.39). After `cp ../edits/plot.sh scripts/plot.sh`, `sh scripts/plot.sh …` and
  a report that reads `out/plot.txt`, check-in listed the plot step with key `scripts/plot.sh` but refused
  `--describe scripts/plot.sh=…` ("several new steps answer to it"), since the cp step names and writes that file,
  and refused `out/plot.txt` too, since the report's command names it. A key that is a new step's own (its id,
  its key, its command) now selects that step; any other key is a file and selects the new step that wrote it,
  never one that only reads it; a file two new steps wrote is still refused, naming both with their keys; a file
  no step of the result wrote but a new step only reads is refused with "a new step only reads it; to describe
  that step use its key <k>" (a checked-in step that wrote it still takes the words). Keys
  are each step's own: a script run twice gives each run its command as key (its id where the commands are the
  same too). `TestCheckInDescribeSelectsAStepByItsKeyAndAFileByItsWriter`,
  `TestCheckInDescribeRefusesAFileTwoNewStepsWroteAndKeysAreOwn`.
- **workflow show, workflow list and the admitted vocabulary see a package under its publisher's folder**
  (SPEC §5.6; tool-gap 8 of 18.12., part of the tool-package build). ktonpkg names a package `<publisher>/<tool>`, so
  install puts it at `.kton/packages/<publisher>/<tool>@<label>/`, but the listing of installed packages read one
  folder level only: such a package was installed and then found by nothing (`workflow show` said nothing is
  installed, its queries and templates were never offered). The listing now also reads the publisher's folder;
  a template's or query's source and `ray export`'s `<name>@<revision>` name it with the publisher.
  `TestWorkflow_APackageUnderItsPublisherFolderIsFound`.
- **say prints a level only for a reproduction it measured** (SPEC §8.2; tool-gap 9 of 18.12., part of the
  tool-package build). The answer's `level` was read from the claim's fields, so any template with a field named
  `level` made say answer that level and print "level L1 (measured here, not stated)". It now comes only from
  the reproduction say ran; the claim's own field is signed as given and not echoed as measured.
  `TestSay_ALevelFieldOfAnotherTemplateIsNotTheReproductionLevel`, `TestShellSay_ALevelFieldIsNotPrintedAsMeasured`.
- `cockpit config` no longer tells you to commit `.kton/cockpit.config.json` in local mode, where there is no git (SPEC §5.3; a reader test found it, 18.12.). Checked by `TestConfig_LocalModeDoesNotSayCommit`.
- **`cockpit index rebuild` no longer makes another configuration's query in flight answer 0 rows** (MH 18.12., audit
  of the shared index, weak point 1). The rebuild's `DROP ALL` takes no lock a query takes, so a query whose view
  was prepared could be evaluated over the emptied store and answer nothing, or part of its view, with exit 0. A
  query now reads the store's epoch with its view and keeps its answer only if that epoch still stands after the
  engine answered; one the store was emptied under is asked once more (the view is built again), and refused
  `index.busy` ("the index was rebuilt ... while this query read it; ask again") if that one is emptied under too
  (SPEC §12.4, SPEC §9.9). Checked by `TestShared_AQueryInFlightWhileAnotherConfigurationRebuildsGetsItsRowsOrARefusal`.
- **Two configurations of one view no longer read each other's names and tiers** (MH 18.12., audit of the shared
  index, weak point 2). The signers' names and tiers live in the view's reader graph, which a changed configuration
  rewrote in place on its next ask; two processes on one repository root with different tiers or key names (an
  edited `cockpit.config.json`, a renamed key file) could make a query run with the other's tiers (decisions@1
  `$TIER`/`?byTier`, lane@1 `new-for` and `?from`). A changed digest now writes a new generation of the reader
  graph and never relabels one in place, so a query reads the labels of the configuration it prepared under; the
  replaced generation is emptied once no query of the view reads it, or by the sweep (SPEC §12.4, ADR-025 D1
  amended). SPEC §12.4 and ADR-012 section 1 no longer say the index stores no trust tier: it stores none as a fact
  about a record, and the asking configuration's tiers as labels of its view. Checked by
  `TestShared_TwoConfigurationsOfOneViewReadTheirOwnNamesAndTiers`.
- **recorder check-in: a run on a renamed copy of its input is a new step** (seen in the examples world's recorder
  variant and comms-review's reader test). `sh scripts/summarise.sh data/data.csv out/summary.txt`, checked in,
  then the same script on `data/measurements.csv` (the same bytes under another name) wrote the same output bytes,
  and check-in said "0 new, 1 already checked in": a published step of another command holding the output's
  bytes was taken as the run itself, whatever it had read. A foton names its files by path and hash, so such a
  published step now counts only when the run read each of its inputs by path and hash; the run on the copy is
  offered as new. And a run that is the same step as one checked in from this folder (the same command, run where
  it ran, reading and writing the same files by path and hash) is now shown as that checked-in step instead of
  new. Tests with the real shim: `TestCheckInOffersTheRunOnARenamedCopyAsNew`,
  `TestCheckInTakesTheSameRunAgainAsCheckedIn`.
- **A rerun after `cockpit recorder base-on` with other arguments is based on the step** (cockpit-runtime, from
  the federation-branches example, step 5): the check-in linked it to nothing, since the recorder's rerun rule
  matched only the step's own command, so `normalise.R --exclude-columns 1,12` after base-on of the normalise step
  had no corpus and the story no "based on". A run that reads, unchanged, inputs base-on brought (the mark
  `BaseOf` reads) now rests on that step whatever its arguments and output paths; a run not after a base-on, or
  after a plain check-out with another command, stays unlinked. A newer local version of the call still wins after
  the base-on, an older one does not (the base-on's own place in the feed). The line check-in shows says why: any
  run reading those inputs unchanged is a rerun of the step until `checkout --remove`. Tests:
  `TestARerunAfterBaseOnWithOtherArgumentsIsBasedOnTheStep`, `TestTheSameRunNotAfterBaseOnIsBasedOnNothing`,
  `TestARerunAfterBaseOnIsNotBasedOnALocalVersionOlderThanTheBaseOn`, `TestASecondRerunAfterBaseOnIsBasedOnTheFirst`,
  `TestARerunAfterBaseOnIsPlacedByItsOwnBaseOn`.
- **Docs: running the lanes preset on a fresh machine** (cockpit-runtime's run of v0.5.39 in a fresh ubuntu:24.04
  container). The README's Install names tmux, which the session module runs each session in, and the index's
  SPARQL engine for the `lanes` preset. `docs/sparql.md` says where a query runs (a container from `query.image`,
  the daemon started from it, or the server `index.url` names) and how to run without Docker: an Oxigraph you
  start yourself, with `index.url` set before `index.kind oxigraph`, since `cockpit config` loads the whole
  configuration after each key and refuses `oxigraph` with neither `query.image` nor `index.url`.
  `packages/listen/README.md` describes `on-field` as it is read (`NAME=VALUE`, the field's exact value; it said
  "carrying this field") and gives the rules that wake a lane's session by area (`on=opens on-field=area=<area>`)
  and by addressee (`on=posts on-field=to=<label>`). `packages/lane/README.md` says that a lane claim's `key` is
  the claims key (`<name>-claims.pub`, as `cockpit trust list` prints it), not the records key, and what `new-for`
  and the session module do otherwise; SPEC §12.9 names the claims key where it said "the key the folder signs as".
- **`cockpit init` in a git repository without an origin refuses and writes nothing** (SPEC §5.2, ADR-027 amended).
  It wrote git mode with an empty `repo.remote`, which no later call loads: `keygen`, `doctor` and `cockpit config`
  all refused, and adding the origin afterwards did not repair it. init now names the remote to add
  (`git remote add origin <url>`). Local mode is not proposed instead, since it is refused once the origin is added
  (SPEC §5.3). Found by cockpit-runtime in a fresh ubuntu:24.04 container (18.12.). Checked by
  `TestInit_AGitRepositoryWithoutAnOriginIsRefusedAndWritesNothing`.
- **`cockpit install` says whether a verticle is allowed** (SPEC §8.1). The `allowed` line, and the note that an
  unallowed package's templates are not in use, were printed for a templates package only, so threads@1 (a verticle)
  printed none although `--allow` had added it. Checked by `TestFormatInstall_SaysAllowedForEveryPackageThatBringsVocabulary`.
- **A free SPARQL query with `index.url` but not `index.kind: "oxigraph"` is refused `query.not-configured`**
  (SPEC §9.9), naming `index.kind`. It counted the URL as an engine, then started a container with no image.
  Checked by `TestSparql_AnIndexURLWithoutTheOxigraphKindIsNoEngine`.
- **Not a fault: `cockpit scope seed` exits 0 when it seeded** (SPEC §8.5 now says so). The exit 1 in the fresh
  container was the `grep` for `"scopes"` after it, which finds nothing because the seed prints the
  `claims.scopes` line and leaves the configuration to the person. Checked by `TestScopeSeed_ANameIsOpenedOnce`.
- **`session list` shows a session a take holds as held** (SPEC §12.9, cockpit-runtime): after `session take`, the
  table still said `● running` for the sessions below the taken node, while their wakes were kept. A running one
  now reads `● running · held` and sorts with the held ones until released; `--json`, `who` and the host's list
  are unchanged (`session tree` names the take). `TestListTableShowsATakenSessionAsHeld`.
- **The session module's setup is written down** (`cockpit/sessionmod/README.md`): tmux, the program it runs
  (`claude --session-id` for a new conversation, `--resume` for one that exists), its hook, transcript and folder
  trust, and the `config.json` settings set by hand: `look`, `lanes`, `lanesTier`.
- **lane@1 revision 2: `new-for` leaves out the listener's `listen-ran`** (SPEC §8.11). A listener records each rule
  it ran with a `listen-ran` about the message, so on a thread's root it counted as a claim about the root, and a lane
  reading `new-for` saw one bookkeeping row per wake (cockpit-runtime's fresh container, 18.12.). The query now
  leaves out the predicate `https://kton.dev/v/listen/listen-ran`. The sources are changed; revision 2 is built with
  `scope verticle` onto `packages/lane@1` and sealed with the package key `f0e3240cff7089ab`: revision `sha256:c0912849e65cf7692e616e526d3bbfaa5a92d29c9b7809a2935ea162719b7670`.
  Checked by `TestNeutralPackages_LaneNewForLeavesOutListenRan`.
- **lane@1 revision 3: a `listen-ran` by the lane's own key is no answer in `new-for`** (SPEC §8.11). `new-for`
  took any claim the lane's key signed on a thread as the lane answering, so a listener signing as the lane
  (`say --as`) hid the message that woke it with its own `listen-ran` (kton-review's N1 on #867). The lookup of
  what the lane's key said now leaves out `listen-ran`; a real answer by the lane's key still hides the message.
  Built with `scope verticle` onto `packages/lane@1` and sealed with the package key `f0e3240cff7089ab`: revision
  `sha256:73418ffdf3b96ff6e3c8c490fe47e51e544cdcc2c8e7412db442dad8ac6a8ca4`. Checked by `TestNeutralPackages_LaneNewForListenRanByTheLaneKeyIsNoAnswer`.
- **`module.Reserved` is the core's commands.** The names a module cannot take had fallen behind the core's
  command table: `serve`, `identity`, `asif`, `load` and `reproduce` were missing, so a module registering one of
  them was accepted and then shadowed by the core's command. The list now holds exactly the words the core
  dispatches itself, and `help`; `index` stays out, as `anchor`, `fetch` and every module's own name do, since the
  core hands it to the index module. `TestMain_EveryCoreCommandIsReserved` keeps it whole both ways.
- **threads@1 and decisions@1: newest first, so a cut keeps the newest** (SPEC §8.11). An ask is cut at 1000 rows
  by default (at most 10000, SPEC §9.9), and `messages`, `answers`, `threads` (threads@1) and `proposals`, `decides`,
  `open`, `withdrawals` (decisions@1) ordered oldest first, so a registry past the limit lost its newest messages,
  threads and decisions. They now order `DESC(?when)` (`threads`: `DESC(?opened)`) with the same secondary keys,
  as `decided` already did; `thread` stays oldest first. threads@1 revision 4 and decisions@1 revision 5 of the same
  packages, built with `scope verticle` onto the existing folders and sealed with the package key
  `f0e3240cff7089ab` (threads@1 revision 4 `sha256:c7b993a8919e7c5825602717490eadd5860dc98ad0bb04fb6d31c6c8adbd20c4`,
  decisions@1 revision 5 `sha256:c6ff32ff46d00fe3545ca087cdd2d57a732cd09c42c3923670891302a120b5c5`); a repository that
  installed them installs the folder again to read the new order.
  `TestNeutralPackages_ACutKeepsTheNewest` asks each of the seven with a limit of 2 over three rows.
- **`run new --from`: run.sh makes its outputs' parent folders** (SPEC §12.3). The run.sh written for a record ran
  its command in inputs/ without making the folders its outputs go in, so a step writing into a folder none of its
  inputs are in (`out/penguins.csv`, `figures/….svg`) failed. It now runs `mkdir -p` for each output's folder
  first; a record whose input or output path leaves the run folder is refused before anything is written.
- **Each `ask reproductions` producer carries its own signer's tier** (SPEC §9.3). A record two trusted keys
  signed is two producers, but each producer took the record's one tier and key, those of the first key that
  verifies it: a foton the reader's own key and a `lab` key both signed read `self` twice on the command line,
  each `records` entry named the reader's key, and `--tier lab` or `--signer <lab keyid>` answered "nothing
  verified answers this" because the filter was applied to that first key. Each producer's `records` entry now
  carries the tier and trust file of the key the kernel counted it under (`verify.SignersOf`), `--tier` and
  `--signer` select producers by it, a record is listed as excluded only when none of its producers is shown,
  and each command-line row shows its signer's tier. The JSON shape is unchanged; Go gains
  `AskFilter.KeepsProducer`, which the command line uses to pick the rows.

### Removed

- **The `shim` alias** (decision 10 kept it for one release; MH 17.12.). `cockpit shim …` is now an unknown
  command and prints the usage; the dispatcher is `cockpit asif serve` (SPEC §10.4, ADR-014). `cockpit-asif`
  no longer answers to the binary name `cockpit-shim`, and `shim` is no longer a reserved module name.
- **`recorder/install.sh` and `recorder/fetch-release.sh`** (cockpit-runtime; MH 18.12.: no scripts on an install
  or run path; rows 4 and 5 of kton-cockpit's scripts inventory). A source checkout installs with two commands in
  `recorder/`: `go build -o ~/.local/bin/cockpit ./presets/recorder/cockpit` (or `full`), then
  `cockpit recorder install --profile`, which builds the shim with `cc` from the C source the cockpit carries
  (recorder/README.md, Install and use). A release installs with `cockpit recorder install` as before. Not placed
  by it yet, as install.sh did: kton-call and its tool-name links, the VSIX (a release asset) and the kton-web path
  (`KTON_WEB`); the README says how by hand. The download of a released cockpit checked against `SHA256SUMS`
  goes with fetch-release.sh, until a Go release fetch exists. Their tests go too; the shell-setup test is now
  `TestInstallFromACheckoutBuildsTheShimAndANewLoginShellRecords` (recordermod: no shim given, built with cc, a new
  login shell of a fresh account has the shim preloaded and the trace variables set, one rc line after two runs).
- **`recorder/workgroup/`, the retired workgroup window** (cockpit-runtime; MH 18.12., 0a8007d7: no scripts, step
  2; rows 2, 3 and 23 of kton-cockpit's scripts inventory). Gone with it: the `kton-workgroup` extension
  (`extension.js`, `model.js` and its test, `package.json`), `pack.py` that packed it, the owner-wake
  `package/walkthrough.sh`, and the unsealed workgroup@2 and @3 package sources. The window was no longer installed
  (since #877) nor built in CI; its Sessions view is the workbench's, from the sealed `packages/workgroup@1`
  (sources in `packages/workgroup`), with `.kton/local/host.json` written by `cockpit session host-config`. Its two
  lines in the `internal/noscripts` allowlist go too.

### Docs

- **ADR-038 accepted (MH 18.12.): tool packages** (`docs/decisions/adr-038-tool-packages.md`). A tool is anything a
  run is made with that a content hash names (image, binary, closure, install manifest); a run's tool is
  `descriptor.envRef`, else the trusted producer's `kton-env/v1` statement, and its class is
  `descriptor.environment`. Each test is a ray whose last foton's output is compared by bytes: no tolerances and no
  `level` in a spectrum, a package or a claim; a tolerance is a fixed input of a comparator foton, and L0/L1/L2 are a
  reader's names for how a ray ends. A tool-wide normaliser runs in every member ray and in say's reproductions, no
  member opting out; a test-specific one stays in its ray. A candidate ray must start with a run in the identity
  being qualified, each step reading the previous one's output, and its comparator must compare against the
  reference's bytes; `tool qualify` refuses otherwise and a reader re-checks both. The per-test result is a
  `spectrum-check` foton over every candidate ray's fotons, which `qualifies-as` names. The words go into a neutral package `tools@1`; composed spectra are flattened files with a
  `composed-of` claim. ADR-015 sections 2 and 4 carry amendment notes. Nothing is built yet: the SPEC follows with
  the build steps B1–B14 the ADR lists.

## v0.5.39 — 2026-12-17

Relative locators (#815), the one exception to the feature freeze (MH 16.12.), and the cleanup rows since v0.5.38:
module configuration sections, the ray module, listen@1 under `packages/`, and no company image names in the
code. It carries kernel v0.5.7 (kton, plankton and nekton) and ktonpkg at a217d9a, as v0.5.38 did.

### Added

- **Locators that a copied store still resolves** (SPEC §5.2, SPEC §12.3). A publish in git mode signs each file's
  locator relative to the repository's root, `./<path>` (percent-encoded), beside its commit-pinned
  `git+<remote>@<commit>#<path>` or GitHub permalink, in the same kton-locator/v1 statement. A store copied or
  published elsewhere (examples-done, built from `git archive` of stores under `/tmp/kton-examples`) therefore still
  names its files; the absolute `git+file:///tmp/…` locators it held so far named a folder that is gone. Readers
  take both: `Foton`, `FetchFoton(s)` and `run new --from` resolve a relative locator under the root of each store
  its statement was read in (own repository, `dir` source, git source's clone), by name and never above it (a
  symbolic link there is followed), and hand it on as a `file:` URL, which `FetchVerified` reads only when it names a
  regular file; the bytes still count only when they hash to the record. Records
  signed before keep only their absolute locators and read as they did. The kernel specifies no locator form and
  does not read locators, so it needs no change.
- **Each module owns its configuration section** (SPEC §5.8, ADR-033 section 1.2, MH's cleanup decision 6):
  `module.Module.Config` (`module.Config{Sections, Verbs}`, and `module.RegisterConfig` for a unit on another
  port) declares the top-level sections of `cockpit.config.json` a unit owns with their JSON schema fragments, and
  the verbs it brings under the `verbs` ceiling (`"<module>.<word>": true`, off otherwise, ADR-036 section 2;
  `config.Verbs.Modules`, `Verbs.On`). `listen`, `index`, `query`, `anchor`, `material` and `shims` moved out of
  the core's schema (`internal/config/core.schema.json`) into their units' fragments; what a repository writes is
  unchanged. `cockpit config schema` (Go `config.Schema`) prints the schema of this build, the core's plus its
  units'; `cockpit.config.schema.json` is the full build's, generated, and a test holds it equal. The catalog names
  each unit's `sections` and `verbs`, so a binary tells a section of a module it does not link from a typo:
  `doctor` lists such a section or verb (`configured but absent: …`) and refuses a key nothing declares, naming
  the nearest known one; every other command warns once on stderr and runs (loading refuses neither).
  `module.absent`'s reason is now "module X is not in this build", the presets that hold X and
  `cockpit build --with X`, also for `cockpit <module>` of a catalog module the binary does not link.
- **The ray module** (SPEC §12.11, SPEC §5.9, ADR-036, MH's cleanup decision 9): `cockpit/raymod`, in the presets
  `recorder` and `full`, brings `cockpit ray propose|extract|install|export` as Go functions, command lines and MCP
  tools (`ray_propose`, `ray_extract`, `ray_install`, `ray_export`), the same on every backend. It is off until a
  `ray` section (`{"sources": [...]}`) or `claims.allowedModules` turns it on (`module.off`); the three words that
  sign are verbs, each off until `verbs` names `ray.extract`, `ray.install` or `ray.export`. A word reads from a
  source (`RaySource{Resolve, Fetch}`) and installs into a target (`RayTarget{Install, Export}`), registered by repo
  mode or federation kind (`RegisterSource`, `RegisterTarget`; a form reader for records in the tool's form with
  `RegisterForm`); the built-in `records` source serves `git`, `local` and `dir`. New refusals `ray.unrecorded`,
  `ray.source.off`, `ray.source.absent`, `ray.form` and `package.format` (an old Bundle). Extract now writes the scope
  format, sealed; export copies an installed revision out unchanged. The rays left the packages module and the core
  (`cockpit.Packages` lost `Ray` and `PublishRay`): `ask {query: "ray"}`, `publish {kind: "ray"}` and
  `workflow propose|extract` stay for one release as aliases that say so on stderr; without the ray module the
  first two refuse `module.absent` naming it.
  The `derived-from` claim's field `bundle` now holds the package's seal (it held the Bundle id): the field name
  says less than it holds.
- **Module tools under the verbs ceiling, and a module's own section turns it on** (SPEC §6.4, ADR-033 section 7):
  `cockpit.ModuleVerbOn` reads `verbs` (`config.Verbs.On`), so a module tool that signs is served where `verbs`
  names `<module>.<name>` true; until now every signing module tool was off. A module is on by its name in
  `claims.allowedModules` or by its own configuration section in the file (`config.Config.Sections`).

- **Lanes are read from the lead tier only** (SPEC §12.9, cockpit-runtime, #821): `config.json` names the tier
  (`lanesTier`, beside `lanes`), and the lane query is asked with it bound; a lane claim another trusted tier signed
  is ignored and `session lanes` lists it as a problem. Without `lanesTier` the lane reading refuses `session.lane`
  (ADR-035 fixes no lead tier, so nothing is guessed).

### Changed

- **The MCP token lives in the cockpit's configuration folder** (cockpit-runtime, #803):
  `<UserConfigDir>/kton-cockpit/mcp-token` (ADR-016 section 2; honours `XDG_CONFIG_HOME`). The old
  `~/.config/kton/mcp-token` is still read, and left in place, when the new file is missing.
- **`reproduce --unpublished` has no built-in image** (cockpit-runtime, #828): `-image-r` and `-image-nonmem` name
  the images, else `KTON_REPRO_IMAGE_R` and `KTON_REPRO_IMAGE_NONMEM`; a flag wins. A call whose image is not named
  is not run, and the output and the error name the flag and the variable. The recorder extension then reproduces
  from the recipe, as when docker is down. The defaults named a company's private images and were in the release
  binaries; no preset binary names one now (#829 and #830 did the same for two tests and a comment).
- **listen@1 moved to `packages/listen`** (SPEC §12.7, ADR-033 section 1.3, ADR-035 section 4): its sources from
  `examples/13-listen/listen/` to `packages/listen/`, its sealed build from `examples/13-listen/listen@1/` to
  `packages/listen@1/`, with a README listing both templates' fields and a row in `packages/README.md`. The sealed
  objects are unchanged, byte for byte: same package, revisions and seals (`scope inspect` before and after).
  `examples/13-listen` installs it from there; `TestNeutralPackages_TheSealedBuildsAreTheSourcesSealedWithThePackageKey`
  now checks listen@1 too. Install it with `cockpit install packages/listen@1 --allow`.
- **The workbench takes decision words from the package** (ui-shell, #820, ADR-035): a field's `oneOf`/`anyOf`
  entries `{const, title}` give its values' labels and a string `default` is kept; a decision's option outcome is the
  decide control's `default` if the template lists it, else the first allowed value (AcceptAction today); the note
  field is the template's one prose field the act does not fill. The reject and own-answer acts are offered only
  where the template lists their values; until the package format can label them, "accepted" and "rejected" stay
  the words for the two schema.org outcomes.
- **A workbench problem is logged** (ui-shell, #809): `workbench problem (<kind>, <where>): <message>` in the
  extension log when a problem appears or its message changes; a repeat is not logged again, an end is silent.

### Fixed

- **No MCP tool replaces another** (SPEC §6.4): `cockpit mcp` checks the vocabulary, run, declared and module tools
  in one names map at start and refuses a name of the core's (`cockpit_…`) or any name twice; before, only a
  package-declared tool was checked, and a module tool added last could replace a vocabulary tool of its name.

### Docs

- **SPEC §12.9 corrected after cockpit-runtime's reading** (SPEC §12.9): `session wake` starts a stopped session
  (only a flush and a rule's wake leave it alone); the sweep after a pass is registered with its result every 30 s
  and sweeps `$KTON_SESSION_HOME`, else `~/.local/state/kton-session`, creating no home; `Stop` marks idle the
  marker of its own process; `session.unknown`, `session.take-refresh` and a home's `HOME` cite what their tests
  check; the instance's files name the typing lock.
- **SPEC §12.9 names what #818's tests check** (cockpit-runtime): the hook never fails the program's turn; the verbs
  and the hook write nothing outside the home but the program's own files; adopt trusts the folder or refuses
  `session.untrusted`; `adopt --hooks` refuses an existing settings file; `session wake` starts a stopped session;
  a panel's `SessionEnd` hands back with its pid; `handover --wait-pid` waits for that process.

## v0.5.38 — 2026-12-16

The first tag from `main` since v0.5.31 (MH 16.12.): v0.5.32 to v0.5.37 were cut from commits beside `main`, and
their entries are in this section too. It carries kernel v0.5.7 (kton, plankton and nekton), ktonpkg at a217d9a
(v0.12.2 once tagged), and the first release assets per preset (`cockpit-<preset>-<os>-<arch>`, #680).

### Added

- **Several steps' files in one act** (SPEC §12.3, K1a of the recorder's check-out, T24): Go
  `Cockpit.FetchFotons(ctx, FetchFotonsRequest{Fotons: []FetchFotonRequest{…}, Dir, Base})` fetches the files of
  several fotons, checks each against its record's hash and places them all or nothing, as `FetchFoton` does for
  one; a path two fotons name with different bytes is refused as `fetch.clash` (the caller chooses by the record
  paths it asks per foton), a tampered or missing blob of any foton refuses the whole act (`fetch.unverified`,
  naming the file and its foton). `FetchFoton` is the same code with one foton.
- **A reproduction that differs is signed** (SPEC §8.2, ADR-037 section 4, the recorder's T37): where the
  repository admits a `differs` template (steps@1 installed and allowed), `say reproduces` whose outputs do not
  match signs a `differs` claim (`https://kton.dev/v/pmx/differs`) instead of nothing: `reproducedBy` the
  reproducing record, `differs` the subject's outputs whose bytes the reproduction did not give (a JSON array),
  `normalizer` when one was offered, no level. The answer carries `differs` (Go `SayResult.Differs`), the
  command line prints `says differs` and a `differs` line, and the commit's subject names the reproduction and
  the files. `ReproducesFromRun` fills such a claim for a run folder whose output has the record's name and other
  bytes (`ReproducesFromRunResult.Differs`), so `say reproduces <folder>` and a module's `reproduce --sign` sign
  it. A difference is grounded in the records: the compared hash is an output of the subject, and the
  reproducing record is verified by a trust tier and names the reproduced file's bytes, else `reproduction.not-met`.
  `say differs`, `SayIn` and a batch refuse the template: it is say's measurement. Without the template,
  nothing changes (`reproduction.not-met`, `reproduces.nomatch`).
- **`docs/BETA.md`**: one page for a beta tester of the cockpit with the improve backend (the recorder preset plus
  the improve module, built with `buildgen --with improve=…`): install with the checksum, `cockpit improve login`,
  `cockpit improve setup`, `cockpit recorder doctor` and its fix lines, a published step and its check-out in a
  second folder, and the six things the tester is given.
- **After-pass work says what it did** (SPEC §12.7): `listenmod.AfterPassResult(name string, every time.Duration,
  f func(ctx context.Context) (string, error))` registers work whose result ("released 2, left held 1") shows in
  the pass's line (`afterPass: [{name, error, result}]`, `result` left out when empty, trimmed and cut at
  `AfterPassResultRunes`, 200 characters) and on stderr (`listen: after the pass, NAME: RESULT`, escaped); a
  result returned with an error is kept beside it. `AfterPass` is unchanged and is this form with no result.
- **`cockpit index ls` and `cockpit index prune`** (SPEC §12.4, MH 16.12.). `ls [--json]` lists every
  `kton-cockpit-index-*` container on the engine's host with its index directory (from its `/data` mount), whether
  that directory, its `store.id` and its `daemon.json` still claim it, its last use (`busy.lock`), whether it is a
  test's, and a verdict: `current`, `idle <N>h`, `stopped`, `starting`, `optimize`, `unknown`, or `leftover: dir
  gone` / `store.id differs` / `daemon.json names another`. Read only. `prune [--idle <duration>] [--dry-run]`
  removes (`rm -f` by name) only the leftovers and, with `--idle`, daemons unused that long, never this cockpit's own
  idle one and never an index directory; each is printed first, and one whose daemon lock is held is left.
- **At most 4 queries at once per index daemon** (SPEC §9.9, MH 16.12.), across processes, by lock slots in the
  index directory (`query-slot-<i>`). A query that finds every slot held waits; the wait is not counted in its
  timeout and is refused `index.busy` past the same bound as the wait for a flush or restart. A query the
  cockpit gives up on answers its caller at once but keeps its slot until the engine has answered (at most 130 s):
  the engine evaluates it either way, also when its process exits first: the slot's file names the deadline while
  the query is at the engine, a slot whose file names one to come is taken, and a start, restart or stop of the
  daemon empties them.
- **`ask`: a verified record names the key that verified it** (`RecordVerification.Key`, JSON `key`): the trust
  file whose signature verified the record, never a keyid the record declares (that is not covered by the
  signature). Set for record, producer, lineage and claim answers; empty in a scope's answer.
- **Modules run work after a listener's pass** (SPEC §12.7): `listenmod.AfterPass(name string, every time.Duration,
  f func(ctx context.Context) error)`, called from a module's `init`. `listen run` calls each `f` after a pass, at
  most once per `every` (the first time after its first pass), one after the other, never two calls of one name at
  once, under the listener's context bounded by `min(every, AfterPassCap)` (20 s). An error or panic shows in the
  pass's line (`afterPass: [{name, error}]`, and a stderr line) and never stops the listener; a duplicate name or
  a registration after a listener started panics. Without `listen.rules`, `listen run` starts anyway when work is
  registered, and its passes only do that work (no rules read, no pull, nothing run; `rules: 0` and a note); with
  neither it refuses `listen.off` as before. Every pass line now carries `rules`, the number of rules it followed.
  No module registers any work yet.
- **A slow ask says where its time went** (SPEC §9). An `ask` taking longer than 5 s prints one line on stderr,
  `slow ask: <total>s: <phase> <s>; …`, with the phases `COCKPIT_TRACE` measures (configuration, sources, view
  check or build, a wait for the index, the engine), at the command line, over MCP and under `serve`, without
  `COCKPIT_TRACE`.
- **Inputs known by hash only** (SPEC §7.1): `publish` takes inputs the record names by hash that are never committed
  and get no locator (Go `PublishRequest.HashOnly`, MCP `cockpit_publish`'s `hashOnly`, serve's `publish`,
  `publish --hash-only FILE`, repeatable, which is also an input; `--in FILE --hash-only FILE` names it once): a file git ignores, data not to be shared. The
  record is the one a committed input gives, less the locator; unlike `Regenerable` (ADR-030, Go only) nothing claims
  anyone holding the repository writes the bytes again, so whoever checks the record gets them some other way. A path
  that is no input is refused `argument`, and so is `hashOnly` on a ray.
- **Module tools on the MCP door, and `module.off`** (ADR-033 sections 7 and 8, ADR-036 section 2, SPEC §6.4):
  `module.Module.Tools` (`module.Tool`: name, description, input type, a handler that calls the module's Go API),
  served by `cockpit mcp` as `<module>_<name>` only where the module is on (`claims.allowedModules`), asked again on
  every call; arguments decoded strictly. A tool that declares `Signs` is a verb (ADR-009): served only where
  `verbs` names `<module>.<name>`, else `verb.disabled`; no configuration can name one until modules own their
  configuration sections, so every signing tool is off for now. `cockpit.ModuleOff` is the shared `module.off`
  refusal, naming the line that turns a module on; `cockpit.ModuleToolOff` the ceiling. `cockpit.Record` is the
  public view of a verified record a module reads (ADR-036's `RecordForm`); the packages module's ray adapter reads it.
  No module brings tools yet.
- **Test fixture: `COCKPIT_TEST_KTON`** overrides the kton binary as `COCKPIT_TEST_PLANKTON`/`_NEKTON` do; nothing
  overridden is built, so a test from another module (its root the read-only module cache) can use the fixture.
- **ADR-037 (proposed): one neutral package for step words; ingest signed by a per-machine key** (SPEC §8.12). The
  sources of `packages/steps/` (not sealed until the ADR is accepted): `based-on`, `parent-step`, the marks
  `final-model`, `base-model`, `key-step`, `reference-model`, `full-model` (`replace: previous`, optional `value`,
  `cleared`), `describes`, `rationale`, `reproduces` (byte for byte the core skeleton's) and `differs`; queries
  `marks` and `edges`. The IRIs already signed are kept (`https://kton.dev/v/pmx/…`, the core's), so adopting the
  package is a change of source, not a translation; the new words (`reference-model`, `full-model`, `differs`) go
  under `pmx/` beside their siblings, none into kton's own namespace. The ADR's ingest signs with a per-machine key
  in tier `ingest`, measures reproductions through say's comparison on fetched bytes and never lets ingested
  claims travel. Changed after MH 16.12.: the ingest is incremental (the steps the backend's audit trails show
  changed, cut at the backend's own clock at the start of the last round, kept in a round claim; a full rebuild
  only on demand and at the switch), and a changed step's old `located-at` and marks are retired by the ingest
  key's own replacement with `cleared: true` (ADR-013 A5); for a tree like mh2 (18 steps) about 25 requests when
  nothing changed and 56 for one new run, against ≈470 for the full walk (scaled from 2,037 requests / 171 s
  measured on a 78-record tree; ADR-037 section 7.4). Nothing in the core changes yet.
- **A step's words in its foton's commit** (SPEC §7.9, SPEC §7.4, MH 15.12.): `publish` takes `claims` about the
  foton it records (Go `PublishRequest.Claims` of `PublishClaim{template, fields, scope, as, expectTemplate,
  expectPredicate, expectRevision, unlessSaid}`, MCP `cockpit_publish`'s `claims`, serve's `publish`,
  `publish --claim TEMPLATE --set FIELD=VALUE …`), checked before anything runs or is written, signed as one batch
  once the foton is stored, and committed in the foton's commit: a step is two commits, its files and then its
  foton with its description, rationale and any other claim about it (before: one more commit per say or batch).
  One commit is not possible while locators name the files' commit. The answer's `claims` answer them in order; a
  refusal once the foton is stored names it as the refusal's new field `foton`. Feature word `publish.claims`.
  Both commits of a step are headed by its words (MH 15.12.): `files: <words>` and `kton: <words>` (were
  `publish: <cmd>` and `foton: <cmd>`), the words being the first claim's first line (cut at 72 characters) and
  the other claims below as `<template> of this step:` blocks; without words, `files: <cmd>` / `kton: <cmd>`.
  The caller may name the heading: `heading` (Go `PublishRequest.Heading`, MCP/serve/JSON `heading`, `publish --heading
  TEXT`), its first line escaped and cut at 72 characters; every claim is then a block of the body. Feature word
  `publish.heading`.

- **Neutral packages, revision 2 of threads@1 and decisions@1** (ADR-035, SPEC §8.11; the workbench shell's gaps
  G1 and G3): threads@1 revision 2 declares two controls of kind record about the thread in view, `reply` (signs
  `posts`, `kind` fixed to `answer` as a `const` of its input, `text` required) and `end` (signs `closes`, `outcome`
  required), so a window needs no template or field name for Reply and End the thread. decisions@1 revision 2
  brings the query `withdrawals`: every `withdraws` with the proposal it answers, its title and `byProposer` (only
  the proposer's own withdrawal counts), and declares that `decides` and `withdraws` answer `proposes` (ktonpkg's
  template field `answers`), so a window can find a proposal's decision control from the package rather than from a
  review view that applies to every claim (ui-shell F1). Every query of both packages whose rows are claims returns
  `type`, the row's claim's predicate, which a slot entry's `when.type` matches (ui-shell F2). Both are built into their existing folders with the same package key, so
  the package ids stay and installing one installs revision 2. lane@1 and member@1 are unchanged.

- **Neutral conversation packages: threads@1, decisions@1, lane@1, member@1**
  ([ADR-035](docs/decisions/adr-035-lanes-and-decisions-are-neutral-packages-over-threads.md), SPEC §8.11): sources in
  `packages/`, predicates under `https://kton.dev/v/<package>/`, no person, company or workgroup in them. threads@1 is
  the neutral revision of the threads package (`opens` … `closes`, `reviews`; queries `messages`, `answers`,
  `threads`, `thread`, `addressed`; `lists` stays in its team's own package); decisions@1 brings
  `proposes`/`decides`/`withdraws`, one control of kind decision (`decide`) and a `withdraw` control of kind record,
  and the queries `proposals`, `decides`, `open` (`TIER`; a named `decider` alone decides) and `decided`
  (`byDecider`); lane@1 brings the lane claim (`replace: previous`) and `lanes`, `lane` (`SESSION` or `KEY`),
  `routes` (`AREA`, whole names: a clash is two rows, a gap none) and `new-for` (what is new for a lane, from its
  claim's areas and key); member@1 brings the member claim, the read list for recorder users, counted only about
  its own signer, and `members`, `member` (`KEY`). Each README lists the columns. They read
  only their own predicates. Sources in `packages/<name>/`, the builds sealed with the kton-cockpit package key `f0e3240cff7089ab` beside them in
  `packages/<name>@1/` (as listen's): threads `fe5e01c3…`, decisions `8c860c9a…`, lane `758de84f…`, member `435734c0…`.
- **Plankton goes to main** ([ADR-034](docs/decisions/adr-034-plankton-goes-to-main.md), SPEC §5.4, SPEC §9.8,
  SPEC §12.1): with `persist.records` (`{"branch": "main"}`, default `main`) every record a branch checkout
  persists also goes to the plankton branch of the bound remote, with no merge: the module `mainline`
  (`cockpit/mainlinemod`, in `cockpit/defaults`, off until configured) takes that branch's head and store without
  checking it out, adds this checkout's records it lacks through the plankton kernel's union (a co-signature of
  the same payload is kept; a twin with another payload leaves the branch's record as it is), commits and pushes
  without force, and redoes on a moved branch. The blobs of a record that has only blobs (an index query run, a
  reproduction) go with it, with the lists and view its manifest pins and nothing else a blob names; nekton, kept notes, say's blobs, work files, a store's `.seq`, `peers.json` and locks
  stay on the branch. With `persist.share: false` a record goes once its commits are shared (ADR-029's gate). A
  write never fails on it: what the plankton branch still lacks is answered `pending` `{code: records.pending}`,
  recomputed each time, sent by the next write or `cockpit sync` (a `records` line), and named by `doctor`.
  `local` and improve refuse `records.unsupported`; a binary without the module `module.absent`. Go:
  `cockpit.PersistRecords`, `cockpit.SendRecords`, `cockpit.CopyRecords` and `cockpit.CopyRecordBlobs` (the union and the
  blob copy are the core's; the module opens no kernel store), and the optional backend port `backend.RefWriter` (`Base`,
  `Write`, `Unshared`), which the git backend implements.
- **Modules chosen at build time: the catalog, presets, one generator** ([ADR-033](docs/decisions/adr-033-modules-chosen-at-build-time.md),
  phase 1; SPEC §6, SPEC §6.3). `cockpit/buildgen/catalog.json` lists every unit (name, import path, Go module,
  needs) and the presets `minimal` (git, local, container), `recorder` (+ recorder, asif, mainline), `lanes`
  (+ session, listen, index, mainline, and vocab and packages, which listen needs) and `full` (every unit; `ray` is named and not
  buildable until ADR-036's module is built). The presets' mains are generated from it and checked in: `cmd/cockpit`
  (minimal), `presets/lanes/cockpit` (in the root module, with `cockpit/sessionmod`) and
  `recorder/presets/{recorder,full}/cockpit` (in the recorder's Go module); `go generate ./cockpit/buildgen` writes them and a test fails when one differs.
  `cockpit build [--preset P] [--with a,b] [--without c] [--file F] [-o FILE] [--version V] [--from DIR] [--goos/--goarch]`
  (the `build` module, in `full`) and `go run ./cmd/buildgen …` (the same from a checkout) build any combination
  in a temporary directory, check what the binary says it holds, and only then put it at `-o` (a rename, so a
  failed build leaves the cockpit that was there); refusals `build.unknown`, `build.needs`,
  `build.nogo`, `build.check`. Go: `cockpit/buildgen` (`Load`, `Resolve`, `Build`, `Check`).
- **`version --json` says the preset and the modules** (SPEC §6): `preset` (`custom` when a build changed it) and
  `modules` (sorted), absent for a hand-written main; the text form adds `preset <name>: <modules>`. A build
  generated outside a checkout says the checkout's commit as `revision` (`modified` with `+dirty`). `features` is
  unchanged.

- **A scope per branch, opt-in** ([ADR-031](docs/decisions/adr-031-a-scope-per-branch.md), SPEC §8.5, SPEC §8.7,
  SPEC §8.9, SPEC §12.1, SPEC §12.7): with `claims.defaultScope: "branch"` in `cockpit.config.json`, a claim that names no scope goes
  into the scope `branch/<b>` of the branch written on (`repo.branch`, else the branch checked out), found as any
  scope by name (a `branch/<b>` entry in `claims.scopes`, else the seed the signing key made, else the one the
  checkout's key made, so a second key of one checkout joins the checkout key's scope and its claims carry the
  other-writer warning) and seeded with the signing key on first use, seed and claim in one commit. The answer's
  `chain` says `branch` and `seeded`; the command line prints once on stderr
  `claims on branch <b> go to its own scope (started now)`. A detached HEAD, or a backend without branches
  (`local`), is refused `scope.nobranch` before anything is signed; an explicit scope always wins. It applies
  to `say`, `say --batch`, serve's `say` and `say/batch`, MCP `cockpit_say`, the listener's claims and a ray's
  provenance claim; `scope seed`, `scope seal` and `install` take no default. Go: `(*Cockpit).DefaultScope`
  (resolve, and seed ahead of a claim), `cockpit.DefaultScopeOf`, and the optional backend port
  `backend.BranchNamer` (the git backend implements it). **Opt-in:** without the switch nothing changes, and
  existing unscoped claims stay where they are; `cockpit init` writes the switch for a new git repository.
- **A claim's scope label beside its scope** (SPEC §9.6): every claim in an ask answer that names a scope
  carries `scopeLabel`, the name its seed gives it (`branch/<b>`, a configured scope's name), in Go
  (`ClaimAxis.ScopeLabel`), `--json`, MCP and serve, for federation sources' scopes too. The seed is read over
  the union and verified as `ask scope` verifies it, once per scope per answer; a seed not held, not readable
  or no tier's gives no label. Two keys' `branch/<b>` carry two ids and one label. An unscoped claim has no
  `scopeLabel`; the text answer is unchanged. Go: `(*Cockpit).ScopeLabel(ctx, id)` answers one scope id's label.

### Changed

- **ktonpkg is pinned at a217d9a, v0.12.2 once tagged** (was v0.12.1; root and `recorder/`): ktonpkg's naming error texts use `com.example` as their example publisher, so no company domain is in a cockpit binary.
- **decisions@1 revision 3: a decider's linked keys decide** (SPEC §8.11, decided 16.12.): in `open` and `decided`
  (`byDecider`) a proposal naming its `decider` is decided by a `decides` of that key or of any key linked to it by
  member@1 revision 2 (both keys signed the link, neither withdrew it); a one-sided, withdrawn or reversed link and an
  unrelated key decide nothing, and without member@1 installed the queries answer as before. The decides and
  withdraws exclusions of `open` are MINUS (the decided proposals found once) instead of a per-row FILTER NOT EXISTS.
  Revision `sha256:eb31b34490fdfa1beeaad17749225b6a1b744437a04212cb7c94fa94349e6d4d` of the same package (`sha256:8c860c9a…`), sealed with the package key `f0e3240cff7089ab`, built
  with `scope verticle` onto the existing folder.
- **decisions@1 revision 4: decided while linked** (SPEC §8.11, decided 16.12.): in `open` and `decided`
  (`byDecider`) a linked key's `decides` counts when the link stood as the decides was made: both `key` claims created
  no later than the decides, neither withdrawn or replaced by a claim created no later than it. A later withdrawal
  (by the person or by the key) no longer reopens a proposal or turns `byDecider` false; a link withdrawn before the
  decides, or made after it by either key, decides nothing. Claim times are whole seconds: a claim in the decides'
  second counts as before it. Revision 3's other rules stay (the decider's own key, `TIER` for a proposal naming no
  decider, no member@1 installed). Revision `sha256:158b13733bbc5eddf266802a0b90f434e66b8a3c9c29b813495091860d15fae9` of the same package
  (`sha256:8c860c9a…`), sealed with the package key `f0e3240cff7089ab`, built with `scope verticle` onto the existing
  folder.
- **steps@1 revision 2: reviews** (SPEC §8.12, ADR-037): the template `reviews` (target foton, predicate
  `https://kton.dev/v/pmx/reviews`, fields `value` required and `why`), a review of a step, which stands beside the
  earlier ones (not a mark). Revision `sha256:d5b86c66a443d54e081a10e52c4d488c640e276e15609141e71cdcfe5cbb294d` of the same package
  (`sha256:3da81c9e…`), sealed with the package key `f0e3240cff7089ab`, built with `scope verticle` onto the existing
  folder. threads@1 also has a `reviews` (another predicate): where both packages are allowed, `say reviews` refuses
  `template.collision` naming both (SPEC §9.11), and each is said as `steps/reviews` or `threads/reviews`.
- **member@1 revision 2: the keys of one person** (SPEC §8.11): the template `key` (target either, predicate
  `https://kton.dev/v/member/key`, `replace: previous`; fields `person` required, the key id of the person's key,
  `state` `active`/`withdrawn` and `note`), whose subject is a key's agent IRI, and the query `keys` (`PERSON`, a key
  id): the person's own key first, then every key linked to it by two current `key` claims, one the person's key
  signed and one the key itself signed, neither withdrawn. A one-sided claim is no link. A window reads it with
  `ask sparql --name keys --bind PERSON=<keyid>` and counts every key of the answer as that person, instead of
  extra key ids in a window setting. Revision `sha256:f2893fc6363995d1c051753c0d747be97d1e45da51e9ae502f7b16ddf77c680f` of the same package (`sha256:435734c0…`), sealed with the
  package key `f0e3240cff7089ab`, built with `scope verticle` onto the existing folder.
- **`session list` prints a short table by default; `--json` is the listing as before, byte for byte** (session
  module). A first line `<local date time> · N sessions · K waiting for you`, then one line per session: its name
  (cut with `…` past 28 columns), `● running`, `● running · busy`, `● running · waiting for you` (state `prompt`),
  `● running · held` or `— not started` (state `stopped`), `attached` when a terminal has it, `N open` for its
  pending wakes. Those waiting for you first, then busy, running, held, not started, each by name; every line fits
  80 columns. Go: `sessionmod.WriteTable(w, states, at)`. **A caller that parses `session list` must add
  `--json`**; serve's `session/list` and the read-only `list.json` are unchanged.
- **ADR-037 accepted (MH 16.12.), steps@1 sealed** (SPEC §8.12): open questions 1 (`differs` its own template
  `pmx/differs`, agreed by kton-review and the backend lane) and 3 (the name `steps@1`, agreed by the ktonpkg lane)
  are settled. `packages/steps@1/` is `packages/steps/` built and sealed with the package key `f0e3240cff7089ab`:
  package `sha256:3da81c9e1c682d64daf84f961cb8a4683586dd77fd8a2f93d29fc5151f4d681a`, revision 1
  `sha256:d7bda718b9f1d76e6b9a026d6b1df82188175242eafb8c634fae092aa87b27c7`. The sealed-build test checks it with the
  four others; the steps tests install the sealed build instead of one built with a throwaway key.
- **threads@1 revision 3: reply and end ask the person** (ADR-035 section 5, SPEC §8.11): the controls `reply` and
  `end` are of kind `decision` (were `record` in revision 2). A window picks the key by a control's kind: a `record`
  is signed with the window's agent key and no dialog, a `decision` with the person's key through the sign dialog,
  and a person's reply or ending a thread is the person's statement. `posts` and `closes` declare no `answers`, so
  the two controls stay the Answer dialog's choices and never decide a proposal (that is still decisions@1's
  `decide`, whose template answers `proposes`). Revision `sha256:2b38fec0cd93800a44795539d76b3095fe93768608271c2afc39d72adc52d180`
  of the same package (`sha256:fe5e01c3…`), sealed with the package key `f0e3240cff7089ab`.
- **A growing shared scope is patched in place, not copied per claim** (SPEC §12.4, ADR-025 amended 16.12.). With
  two views of the same keys (a workbench window asking every 30 s beside another), every new claim in a scope
  copied the whole scope graph for the other view to adopt and emptied the old one: about twice the scope graph in
  the store's write-ahead log per claim (~9 MB at 1,000 claims, 1.3–1.8 GB between flushes) and 0.5–1 s of "patch
  the view". A reader that derives a scope another reader lists now copies it once into a graph of its own and
  patches that in place from then on; the other reader patches the old one in place. What a build projects is still
  shared; readers of equal inputs each hold their own copy of a scope once it grew. Views of different trusted keys
  never list one graph. Measured with two readers of a 3,000-claim source in 3 scopes: 9.2 MB of log per claim
  (5.8 MB copy + 3.4 MB adoption) → 0.11 MB once each scope's first claim gave the copy (the reader's read of the
  source included).
- **A moved federation source projects only its new lines** (SPEC §12.4). A source read through git has no
  numbering, so every pull is a read from 0, which projected every record again (and checked every signature
  under every trusted key) to write the few graphs the pull brought: about 80% of the 3.3 s a workbench window's
  ask spent in "delta projection" against a source of 25,000 claims gaining one claim every 15–30 s. The index now
  keeps per nekton registry the kernel's key of every line it took in (`urn:kton:lines:<id>`, `urn:kton:lined`) and
  projects only the lines it lacks; a key trusted since is attributed over the lines taken in alone (as for a
  numbered registry); a listed line gone (a reset checkout) projects every line and removes what left, as before.
  The kernel still opens and admits every claim. The store and the view are what a full build writes. A registry
  read before is read in full once, which writes its list. Measured on a 25,081-line source without `.seq`, one claim
  pulled per ask (a loaded test machine, so read the ratio): 42 s → 4.5 s per ask, of which the kernel's open and
  position are 2.6 s and the cockpit's own share of the read 0.2 s; the log per ask 250 KB → 63 KB.
- **kton v0.5.7** (plankton, nekton, kton; root and `recorder/`): `vocab.Reproduces`, `vocab.QualifiesAs` and
  `vocab.ConventionTerms()` (the IRIs the cockpit wrote already), and kton SPEC §9's reproduction claim (subject,
  reproducedBy, level, and at L1 normalizer). No validity, store-format or API change the cockpit meets.
- **The release: one binary per preset** (ADR-033 section 5): `cockpit-<preset>-<os>-<arch>` for `minimal`,
  `recorder`, `lanes` and `full` on the five platforms, built from the checked-in mains, each saying the tag and its
  preset in `version --json`. The unqualified `cockpit-<os>-<arch>` is **going**: in this release it is the same
  bytes as `full` (a superset of the binary it named before, so nobody loses a command), and the release after drops
  it; pick a preset. The recorder's Go module is tagged `recorder/vX.Y.Z` on the same commit as each release
  (AGENTS.md, Releasing), and release.yml checks it by building the recorder preset from the tags.
- **`go install …/cmd/cockpit` installs the `minimal` preset** (ADR-033 section 3): git, local and container, no
  github, index, listen, packages, tool, push, anchor or material. For what it installed before, install a preset
  binary (`full` holds all of it) or `cockpit build --with …`. The repository's own tests, examples, `uat/cli.sh` and
  the extension's e2e build `internal/devbuild/cockpit` (cockpit/defaults and cockpit/tool, the combination
  `cmd/cockpit` was).
- **`cockpit/defaults`** stays for one release with its import list unchanged, for embedders; the catalog is the
  source of what a build holds. Then it goes.

- **`ask reproductions` says "distinct", as plankton does** (was "independent verified signer(s)"); the guide's
  heading in `docs/sparql.md` and its example test say "two distinct signers". Wording only.

- **asif** (MH 15.12., ADR-014, SPEC §10.4): the cockpit's tool shim is called asif. The dispatcher is
  `cockpit asif serve`, the binary `cockpit-asif` (`cmd/cockpit-asif`; no release or install script built
  `cmd/cockpit-shim`, so the directory moved with the name), the Go package `cockpit/asif` (was
  `cockpit/toolshim`), its tests `TestAsif_*`. `cockpit shim` still runs the dispatcher for one release and says
  on stderr that the word is now asif. The binary reads `KTON_ASIF` and `KTON_ASIF_COLLECTOR`; `KTON_SHIM`,
  which is also the recorder tracer's library path, is no longer read, and the refusal names `KTON_ASIF`.
  `KTON_SHIM_TOKEN` is gone: no dispatcher asks for a token (ktonwatch no longer mounts it; MH 02.12.). The
  configuration block keeps its name `shims` and the refusal codes `shim.*`.
- **`help` means help in every command** (MH 15.12., SPEC §6): `cockpit <command> help`, `cockpit <command>
  <subcommand> help` and `cockpit help <command>` print the command's usage on stdout and exit 0, as `--help`
  does, and run nothing. `cockpit show help`, `publish help` and `say help` failed before; `keygen help` made a
  key named "help" and `init help` scaffolded the current directory. The verbs answer with their fields from
  the request types their JSON form is parsed into, a module with the commands it registered, every other
  command with its lines of the usage; the commands run from one table, which the usage lists whole.
- **The `.kton/.gitignore` that `init` writes** names what `local/` holds now (`identity.json`, `kept/`,
  `blobs/`, `loaded-marks.json`, `jobs/`), not "tool-shim streams", which nothing writes there.

### Removed

- **The guard door** (ADR-019, amended 15.12. by MH): `module.Module.Guard` and `module.Decide`, with
  `module.Request`, `Decision`, `Resource`, `Session`, `Action`, `Guarded` and `GuardTimeout`, are gone. Nothing
  called them. ADR-019 is withdrawn: kton makes who signed what traceable by keys; access control belongs to the
  improve integration. Its unbuilt sections (the key at the door, the guard, `session check`, `session.required`,
  `KTON_SESSION*`, the session templates) will not be built. A module that set `Guard` no longer compiles; none
  in this repository did.

### Fixed

- `cockpit build --from` (buildgen) no longer writes the checkout's absolute path into the binary: the build module sits in a directory inside the checkout and replaces its modules by `..`-relative paths, so `go version -m` names no machine folder (`-trimpath` does not cover replace targets). The revision is read before that directory exists, so it is not marked dirty.
- **`cockpit recorder doctor` gives hints a released binary can follow.** The ktonwatch and shim rows no longer
  send a person to `recorder/install.sh` as if every user had a source checkout: the released builds do not carry
  them yet, so the fix says none is needed for publish and check-out and names install.sh for a source checkout.
  The cockpit row names the program that runs (`os.Executable`, so `cockpit-improve` or a download's own name
  counts) instead of requiring one called `cockpit` on the path, and says whether it is the cockpit the
  kton-recorder extension runs: `<prefix>/bin/cockpit` (`~/.local/bin/cockpit` by default), unless `kton.recorder.cockpitPath`
  is set; the extension never looks at PATH, so neither does the row.
- **An ask's query timeout counts the query, not a wait for another's flush** (SPEC §9.9, SPEC §12.4). A free query
  through the index waited for `busy.lock` (another process's flush or restart of the daemon) and for a restart that
  dropped it inside its own timeout, and was then refused as "the query ran longer than its timeout" though it never
  reached the engine (a window's poll of four asks at load 5.6, its daemon idle). The timeout now runs only while the
  query is with the engine; a wait for the index longer than the timeout is refused `index.busy` (new code), the
  query not sent. `query.timeout` stays the engine's overrun.
- **The index daemon stops a query at the ask's maximum itself** (SPEC §9.9). A query whose request the cockpit cut
  off kept evaluating in oxigraph to its end (92 % CPU for 170 s after the client was gone; three such 283 %). The
  daemon is now started with `serve --timeout-s 120` (oxigraph 0.5.11, the pinned image; the Go constant
  `oxigraph.MaxQueryTimeout`, which is also the ask's maximum). A running daemon keeps its arguments (the lock
  compares image and schema only, so nothing restarts for it); its next start (a flush's restart, `index stop`)
  takes the flag. An `index.image`/`query.image` whose oxigraph lacks `--timeout-s` no longer starts.
- **Parallel asks share `fetch.lock`** (SPEC §9.8). Every read of a federated repository took the source cache's
  lock exclusively, though the clone was there and nothing was fetched, so a window's parallel asks queued there.
  A read of a cache that holds every source now takes it shared and fetches for reading only (`source.ReadFetcher`:
  `git`, `dir`); a first clone, a branch not fetched yet or a missing worktree or numbering takes it exclusively and
  fetches as before. What is read does not change: a git source still moves only on a pull.
- **A head's signer is the key that verifies, not the keyid it declares** (SPEC §8.5): `say`'s `chain.headSigner`
  was built from the keyids the head record's signatures declare, which no signature backs, so a head another key
  signed that declared the signing key's own keyid was named as the own key's, and a declared colleague's keyid
  as theirs. `headSigner` now names only a key whose signature verifies (the signing key's own, else a trusted
  key from `trust.tiers`), and is empty when none does; the warning then says `another key (declared keyid <x>,
  not verified)` (`TestReview696_HeadSignerIsNotTheDeclaredKeyID`,
  `TestSay_AHeadATrustedColleagueSignedNamesThatKey`, kton-review on #696).
- **A git source read cut off by its context keeps its clone** (SPEC §12.7): when a read's context ended while it
  checked the source's clone (a listener's pass stopped at its deadline), the failed check was taken for a clone
  that is not this source and the clone was removed with its numbering (`.seq`). The next read numbered the
  source under a new epoch, so `ask feed` from a cursor read all of it again as renumbered and a listener started
  at a cursor ran none of its claims (`TestListen_PullsGitSourcesOnItsOwn`, flaky under load). Such a read now
  fails and leaves the clone alone.
- **A query queued on the index daemon lock returns when its context ends** (SPEC §12.4; kton-review F1 on #681):
  while one query waits for a busy daemon under the daemon lock (up to 3, or 15, minutes), another waited in the
  lock until that wait was over, whatever its own timeout. The lock is now waited for only while the query's
  context lasts. Tests now also pin that a query that gives up leaves the busy daemon alone, and that a daemon on a
  new port is found there and not replaced.
- **No restart of the index daemon under the asks it serves; one build per view** (SPEC §12.4): a flush before a
  build or between its steps restarted the daemon whenever its write-ahead log was over the threshold, under the
  other asks' requests, cutting their answers off and dropping their writes, whose builds were then done again;
  and asks that came together each built the same view (cockpit-runtime, 15.12., ai1: a window's four startup
  asks, the log past 1 GB within minutes, an `optimize` of 1-2 minutes per round, 7 minutes per ask). Now a
  restart takes `busy.lock` exclusively and is made only while no request is in flight and no other process
  builds; otherwise a flush is put off below 1.5 times its threshold, and above it waits up to 2 minutes for the
  requests in flight to end. A memory raise waits for an unused daemon (stderr says so once). A view's build takes
  a per-view lock, and an ask that waited for it reads the view built. A request waits for a restart only while
  its context lasts, and one the daemon dropped waits for the restart without holding `busy.lock`. The "5998m" in `flush.log` is the one-off
  `optimize`'s memory for a 2.8 GB log, not the daemon's.
- **A busy index daemon is waited for, not replaced** (SPEC §12.4): a daemon that did not answer a query's 2 s ping
  was removed (`rm -f`) and started again, so one long query, or a log still being replayed, got the daemon replaced
  by the next ask, the new one replayed the unflushed write-ahead log, and asks hung or timed out (cockpit-runtime,
  15.12.: 1.48 GB of log, asks of 135-147 s). Now a daemon whose container runs on the store is waited for, under
  the daemon lock, up to the start's wait (3 minutes, pings of up to 30 s), past it while its container uses CPU
  (`stats`, a replay or a heavy query) up to 15 minutes, and used once it answers; only one that does not run is
  replaced at once, and one that has not answered by then (at the 3 minutes when it does not work) is stopped with
  a 10 s grace (`stop`), then replaced.
- **`reproduction.requiredLevel` is checked** (SPEC §8.2): a value other than `L0` or `L1` is refused when
  the configuration is read. `say` restricts only on `L0`, so `l0` or `L2` let every level through unnoticed.
  `cockpit config` showed an absent value as `L0`, though absent records both levels; it says so now.
- **An L1 reproduction names its normaliser** (kton SPEC §9, kton #362; SPEC §8.2, SPEC §9.3): kton's reader
  rule rejects a `reproduces` claim without its level, or at L1 without the normaliser it was compared under,
  and an L1 claim the cockpit signed named none. The `reproduces` template gains an optional `normalizer` ref
  (the template cannot say "required at L1"; `cockpit init`, `uat/participant-skeleton`), and `say` writes the
  via it compared through there at L1 — for `say reproduces <folder>`, `cockpit_say`, `ReproducesFromRun`, a
  recorder's `reproduce --sign` and a workflow's reproductions alike, which all go through `Say`. At L1 with no
  normaliser known, or with a repository's `reproduces` template from before the field, `say` refuses
  `reproduces.nonormalizer` rather than sign a claim a reader rejects: add
  `"normalizer": {"type": "ref", "required": false}` to `.kton/templates/reproduces.json`. L0 is unchanged.
  `SayIn` refuses `reproduces` (`argument`). Reading warns, never refuses: an `about`/`by` answer keeps an
  ill-formed reproduction, sets `illFormed` on its record, marks its line and names it in `warnings`.
  `cockpit.ReproducesPredicate` is kton's `vocab.Reproduces`; the cockpit mints no IRI for it.
- **serve's events label a scope only from a verified seed** (SPEC §12.5): `events/said` (and `indexMoved`'s
  `scopes`) took a scope's `label` from its seed's name without verifying the seed against this repository's
  tiers, so an untrusted seed's name reached the events. The label now follows the rule of an answer's
  `scopeLabel` (SPEC §9.6): empty when the seed is not held, not readable or no tier's; the seed is still named. A seed
  whose verification fails does not stop the events: its claim goes out without a label, the label is not kept,
  and the scope's next claim reads it again.
- **The stores' local files are no longer committed; plankton merges into main** (P4 finding G1; kton 15.12.;
  SPEC §12.1): the stores' numbering (`.kton/plankton/.seq`, `.kton/nekton/.seq`), `peers.json` and `*.lock` are
  ignored (`.kton/.gitignore`), and plankton's `objects/material.jsonl` merges with git's `merge=union`
  (`.kton/.gitattributes`, new; `cockpit init` writes it), so two branches' publishes merge into main without a
  conflict. A git federation source's cached checkout gets its own numbering after every pull (the kernel's
  writing open, `.seq` only), so `ask feed` and the listener follow it from a cursor as before; `ask feed` reads
  any other store that has no `.seq` (a fresh clone) numbered in the order of its files. Go:
  `backend.Revision.Notes`. **Migration:** none by hand. An existing repository is brought up to date by its next
  write or `cockpit sync`: the missing lines are added to `.kton/.gitignore` and `.kton/.gitattributes`, a
  committed `.seq`, `peers.json` or lock file leaves the index (the file stays in the checkout), both in that
  commit, and one stderr line says so once. Until every checkout has written once with this version, a merge with
  one that has not may still conflict in `.seq`: take it out with `git rm --cached .kton/plankton/.seq
  .kton/nekton/.seq`.

### Changed

- **Commit messages carry the claims' text** (SPEC §12.1, MH 15.12.): the subject lines are unchanged
  (`claim: <template> on <subject>`, `claims: N said in one batch`); a commit that carries claims
  has their text as its body: a claim's string fields as given (not the identity field), one block per claim in a
  batch (`<template> on <subject>:`) and in a step's commits (`<template> of this step:`). Every line of the text is
  escaped (`termsafe.Graphic`) and indented by two spaces, so it can neither drive a terminal reading `git log` nor
  form a trailer (`Co-authored-by:`); the command in a step's subject line is escaped likewise. Applies to `say`, `say --batch`, serve's
  `say` and `say/batch`, MCP `cockpit_say`, the listener's claims and a ray's provenance claim.

- **ktonpkg is pinned at v0.12.1** (was v0.12.0; root and `recorder/`): a composition's `tree` may say what it
  `count`s (closed set: `waiting`), and `ui list` passes it through with the tree; a package using it was refused
  by the strict decode before (ui-shell).

### Docs

- **The security stance, stated plainly** (SPEC §13, SPEC §5.6, SPEC §8.6, SPEC §9.11, SPEC §10.4, SPEC §11.2, SPEC §11.3, `SECURITY.md`): no
  tokens, guards or guarded modes; what a key signed is traceable, and who may call a local service or edit the
  trust files is the operator's fence. SPEC §10.4 says who can call asif's dispatcher and what a caller can make
  it do; SPEC §5.6 that anyone who can push can change the tiers; SPEC §8.6 that `when` is the signer's clock. `SECURITY.md`
  names the tier folders as trusted, the private keys outside the repository, the kernels as linked libraries,
  GitHub's private vulnerability reporting as the route, and that keys have no revocation or rotation.

- **SPEC §12.9: the session module** (`cockpit/sessionmod`, ADR-033 section 1.4, planned there "after acceptance"):
  what is built and tested, each statement naming its test: the instance and its files, adopt, start, wake, flush,
  stop, the hook, open and hand-back, a cockpit in a window, the action `session.wake`, `session wakes`, the list and
  its read-only reader, serve's three methods, the control tree, takes, refreshed takes, the sweep and the sweep
  after a listener's pass. Reading lane@1's `lane` query (ADR-035 section 2) is not built and not in it.
  `TestTheCoreDoesNotImportReferenceModules` now also refuses a core that imports `cockpit/sessionmod`.

- **Cleanup of 15.12.:** ADR-007 and ADR-024 withdrawn (text kept); ADR-005 and ADR-032 accepted; ADR-016's
  `.kton/local/` tree and machine cache list match what is written; the SPEC intro and the configuration
  schema say no verb and no MCP tool writes the configuration, the operator commands do; SPEC §9.11 names
  `nk:row`, the graph descriptions (`nk:ClaimGraph`, `nk:claims`, `nk:unscoped`, `nk:source`, `nk:LoadedGraph`,
  `nk:loadedAt`, `nk:path`, `nk:loadedAs`) and which terms are the kernel's; SPEC §12.7's rule template needs
  `on` and `value`, plus `workflow` and `hole` or `action`.

## v0.5.37 — 2026-12-16

v0.5.36 plus #722, #727, #729 and #730, for the workbench window's slow polls (MH 16.12.). kton stays pinned at
v0.5.6, ktonpkg at v0.12.0. #727's numbering checks are left out: this line numbers no checkout's stores. Each PR
reviewed by kton-review.

### Added

- **A slow ask says where its time went** (#727): an `ask` over 5 s prints one stderr line with its phases.

### Changed

- **Closing a chat tab in a window hands the session back to tmux on the host** (#722, session module).
- **The query timeout counts only the engine** (#727): a wait for another process's flush or restart is not the
  query's time; past the same bound the refusal is `index.busy`, not `query.timeout`. The index daemon starts with
  `serve --timeout-s 120`, so a query the cockpit gave up on no longer keeps running (from the daemon's next start).
  Parallel asks share `fetch.lock` when nothing has to be fetched.
- **A moved federation source projects only its new lines** (#729): a source read through git (every pull a read
  from 0) no longer re-projects and re-checks every record; 42 s → 4.5 s per ask at 25,000 claims on a test machine.
- **A growing shared scope is patched in place, not copied per claim** (#730): index write-ahead log per claim with
  two views of the same keys 9.2 MB → 0.11 MB.

## v0.5.36 — 2026-12-16

v0.5.35 plus #713 only: the recorder's graph embeds (the editor extension and the watch UI) name the pmx sketch
(`&sketch=pmx`), so the graph keeps its pmx view once the graph viewer serves sketches from files. kton stays
pinned at v0.5.6, ktonpkg at v0.12.0. Reviewed by kton-review (#713).

### Changed

- The recorder's graph embeds add `&sketch=pmx` (#713).

## v0.5.35 — 2026-12-15

v0.5.34 with the session module as main has it, for a window that must never start a session itself. Only
`recorder/sessionmod` changes: it is main's `cockpit/sessionmod` at 1b98e584, file for file. kton stays pinned at
v0.5.6, ktonpkg at v0.12.0. Each change was reviewed by kton-review in its PR.

### Added

- `KTON_SESSION_NO_START`: a cockpit in a window never starts a session; the handover refuses at once too (#654).
- A session home's env, for tmux starts and for the window that opens a session; its `HOME` is where claude's
  transcripts and trust are read (#655).

### Fixed

- A turn that ends on an API error (`StopFailure`) frees the session (#639).

## v0.5.34 — 2026-12-15

v0.5.33 plus #697 only, for a window that opens sessions from the session tree: a session's node in the tree
carries its folder (`dir`), as `session open` answers it, so a window can open it at the click. The session module
is in `recorder/sessionmod` in this line (on main it moved to `cockpit/sessionmod`). kton stays pinned at v0.5.6,
ktonpkg at v0.12.0. Reviewed by kton-review (#697).

### Added

- The session tree's session nodes carry their folder, `dir` (#697).

## v0.5.33 — 2026-12-15

Fixes on top of v0.5.32, nothing else of main: v0.5.32 kept a busy daemon, but an ask that built or patched a view
still restarted the daemon to flush its log under the asks it served, so their answers were cut off and their
builds redone (7 minutes per startup ask in one window). Now no restart of an answering daemon, for a flush or a
memory raise, happens while a request is in flight or another build runs: below 1.5× the flush threshold the flush
is put off, above it the flush waits for the requests in flight to end; a request that meets a restart waits for
it, out of flight, while its context lasts. Concurrent asks for one view build it once (#689). A caller queued on
the daemon lock returns when its context ends (#688). A git source read cut off by its context keeps its clone, so
a listener no longer skips that source's claims as renumbered (#693). SPEC §12.4. kton stays pinned at v0.5.6,
ktonpkg at v0.12.0. Reviewed by kton-review.

### Fixed

- The index daemon is never restarted under the requests it serves; one build per view (SPEC §12.4, #689).
- A caller queued on the daemon lock returns when its context ends (SPEC §12.4, #688).
- A git source read cut off by its context keeps its clone and numbering (#693).

## v0.5.32 — 2026-12-15

One fix on top of v0.5.31, nothing else: the index daemon is no longer replaced while it is busy (#681). A daemon
that did not answer a 2 s ping was removed and started again, which replayed its whole write-ahead log; one long
query was enough, and the replacement then hung every ask. Now a daemon whose container runs on the store is
waited for under the daemon lock, up to 3 minutes, and past that while its container still works (CPU), up to 15
minutes; only one that does not run is replaced at once, and one that never answers is stopped and then replaced.
SPEC §12.4. kton stays pinned at v0.5.6, ktonpkg at v0.12.0. Reviewed by kton-review.

### Fixed

- The index daemon is waited for while it runs instead of being replaced when a ping times out; a caller that
  gives up never stops it (SPEC §12.4, #681).

## v0.5.31 — 2026-12-14

Modules and reading past. A module may propose a publish's corpus when none is given (ADR-032, proposed; #633),
a module declares feature words that `version --json` and serve list after the core's (#617), and the reproduces
claim of a run folder is the Go function `Cockpit.ReproducesFromRun`, which `say reproduces <folder>` calls (#635).
`publish`
refuses a corpus entry that is no whole id or IRI (#619). `ask feed` and serve's events read past a federation
source that cannot be read and name it in `unreadSources` (#608), and a record's material is never answered as
empty when the union can't be read (#602). Tests pin that a symlink named `.pub` in tier self is not taken by a
write (#600) and that a source registry that is there but cannot be opened fails the material read (#606). kton
stays pinned at v0.5.6, ktonpkg at v0.12.0. The session build gains `cockpit recorder restore`, `reproduce` and
`doctor` and the session module `session open`, and the workbench opens a session as a tab (below). Reviewed by
kton-review.

### Migrating from v0.5.30

- **`ask feed` past an unreadable source exits 0** (#608): an `ask feed` (CLI, JSON, MCP, Go `Ask`) that exited 2
  because one federation source could not be read now answers from the rest, exits 0, and names the source in
  `unreadSources` and once on stderr. serve's events keep flowing and send one `events/sourcePullFailed` per such
  source. A caller that relied on the failure reads `unreadSources`.
- **A corpus entry is a whole id or an IRI** (#619): `publish --corpus` with a short id, bare hex, a CURIE, a path
  or free text is refused as `argument` (exit 2), an empty entry too; pass the whole id or an IRI.
- **A publish with no corpus asks the linked modules' corpus hooks** (#633): a module `claims.allowedModules` names
  that declares `Corpus` may propose the corpus of a publish given none; `--no-module-corpus` (JSON and MCP
  `noModuleCorpus`) keeps the corpus exactly what was given.

- **`say reproduces <folder>` refuses with exit 2** (#635): its errors (no record named, the folder not run, no
  matching output, a folder outside the repository) are refusals now and exit 2 where they exited 1, with the same
  reasons; the folder is named relative to the repository root. So does a run folder with no record of its own run
  given to another `say` or to `ask`.

### Session build (recorder/)

- **`cockpit recorder restore`** puts back what a step read (#623); `restore --json` names the publisher ids
  (`publishedAs`, #626).
- **`cockpit recorder reproduce <foton> [--into DIR] [--json]`** reruns a step and every step it rests on in a
  folder of its own and compares the outputs by hash (#634).
- **`cockpit recorder doctor`, step 1**: how work can be recorded here (place, install checks, readiness, presence,
  count, writability; `--json`) (#614).
- **The check-out with a backend**: a backend `Resolver` for the publisher id and the manifest's `step`/`call`/`tree`
  (#599); undo puts replaced files back from a copy, not from git (#601); an undone check-out says so when the
  cause was a refusal (#629); `checkout --list` says where a file is from now, and its newer and other versions
  (#620).
- **The story**: reads a step's words from the backend (`StoryReader`, #605), names the publisher id of every
  record it mentions (#610), and shows signed descriptions and rationales, matched by the template predicate
  (#615).
- **The session module**: `session open` hands a conversation to a window and `session release` says the wakes
  kept (#613); it declares the feature word `session.open` (#622).
- **Acceptance**: recorder-checkout's improve variant and its cases (#604, #609), T17 claims in the branch scope
  (#624), improve results 14.12. (#616, #627), git results 14.12. (#621, #632), and recorder-project's
  whole-project tests P1, P2, P6 on git (#631).

### Workbench (extension/)

- A session opens as a tab: "Open in a tab" in a session row's Actions…, closing the tab or "Hand back to tmux"
  gives it back (#611); detection against the session module's `session help` on main and its refusals shown in
  words (#618); e2e W.25 for a session opened in a tab, refused, open and handed back (#628), with a positive
  control for its window log check (#630).
- Side-bar lane counts: lanes folded, oldest first, the age in the tooltip and on commit rows (#607); kton-web
  re-pinned to 137dcb0 (tree.count), and e2e W.24 seals and checks the side-bar lane counts (#603).
- Lane counts L4: a lane with only unreadable repositories is a leaf (#612).

### Added

- **A module may propose a publish's corpus** (SPEC §7.1, ADR-032): `module.Module` gains an optional
  `Corpus func(ctx, module.CorpusAsk) ([]module.CorpusEntry, error)` (`CorpusAsk{Root, Cmd, Inputs, Outputs}`,
  `CorpusEntry{ID, Rule, Says}`). A publish with no corpus asks the hooks of the linked modules
  `claims.allowedModules` names, by name, before anything runs, is written or signed, and signs what they propose:
  each entry checked as a `--corpus` one is, an id named twice once (the first wins), each printed on stderr as
  `corpus: <says> · <short id> (<module>)` and answered as `corpusFrom` (`{id, module, rule, says}`, Go
  `PublishResult.CorpusFrom`, `--json`, MCP); the record's corpus stays the list of ids. A given `--corpus` is
  signed as given and no hook is asked; `--no-module-corpus` (Go, JSON and MCP `noModuleCorpus`) asks none, so
  the corpus is exactly what was given. A hook's refusal stops the publish with its code and reason, another
  error as `module.corpus` naming the module; nothing is written or committed. A ray asks no hook. `publish`'s
  usage now names `--corpus` and `--no-module-corpus`.
- **A module declares feature words** (SPEC §6): `module.Module` gains `Features []string`, stable words for what
  the module can do (e.g. `session.open`), so a frontend offers a module's command only where the module is linked.
  `version --json`, serve's `initialize` (`cockpit.features`) and serve's `version` list the core's words as before,
  then the linked modules' words: modules by name, each module's words in the order it declares them.
  `cockpit.Features()` stays the core's fixed list; `module.Features()` returns the modules'. `module.Register`
  refuses (panics) a word that is not lowercase and dotted, is declared twice, is the core's
  (`module.ReservedFeatures`) or is another module's, naming the word and both claimants.
- **`Cockpit.ReproducesFromRun(ctx, runDir)`** (SPEC §8.2): the reproduces claim of a run folder made with
  `run new --from` is a Go function, so a module (a recorder's `reproduce --sign`) fills it as `say reproduces
  <folder>` does. It returns `ReproducesFromRunResult{Say, Line}`: a `SayRequest` with `Subject`,
  `SubjectOutputHash`, `ReproducedOutput` and `ReproducedFotonID` filled, and the line the command line prints;
  it signs nothing. `runDir` is absolute or relative to the repository root. It refuses a record id or a folder
  outside the repository (`argument`), a RUN.md naming no record (`reproduces.norecord`), a folder with no record
  of its own run (`run.unrecorded`, also from the new `Cockpit.RunFoton`) and a run with no output whose bytes the
  record names (`reproduces.nomatch`). `cockpit.RunReproduces` reads the record a RUN.md names
  (`cockpit.ReproducesLine`). `say reproduces <folder>` calls it; its refusals now exit 2 (a refusal) where they
  exited 1, with the same reasons, a folder now named relative to the repository root, and so does a run folder
  without a record of its own run given to another `say` or to `ask`. Not on MCP:
  `cockpit_say` takes the filled fields.

### Changed

- **`ask feed` and serve's events read past a federation source that cannot be read** (SPEC §9.8, SPEC §9.10, SPEC §12.5):
  `ask feed` (CLI, `--json`, the JSON argument, MCP and Go `Ask`) failed, exit 2, when one source could not be read
  (a `dir` source gone, a git source whose remote or branch is not there before its first clone). It now answers
  the own registry's and the readable sources' records, exits 0, and names the source in `unreadSources` and once
  on stderr (`source <name> can't be read: <why>`), as every `ask` since #554. The unread source keeps its place
  in the cursor, so once it can be read again its records after that place come, none skipped and none twice.
  serve's events read the feed the same way: before, `initialize` with `events` was refused when a source could not
  be read, and a source that became unreadable during a connection stopped every event, the own registry's
  `published` and `said` included, without a word. Now the events keep flowing, and each such source is one
  `events/sourcePullFailed {source, error, at}` (`error` the reason `unreadSources` gives), sent again only for
  another reason or after the source was read in between; when it can be read again, what it holds is a
  `sourcePulled`. A listener's pass carries `unreadSources` and `listen run` prints the same lines; the source's
  claims run in the pass that can read them. The session build's `/v1/watch`, which reads the feed through `Ask`,
  no longer ends with an `error` event on such a source. A `sparql` query run, `show` and `federation add` still fail on an
  unreadable source.
  **Migration:** a feed caller that relied on the failure reads `unreadSources`; a window that treated
  `sourcePullFailed` as a failed pull only reads it as "this source gives nothing now, and why".

### Fixed

- **`publish` refuses a corpus entry that is no whole id or IRI** (SPEC §7.1): `publish --corpus ""` (and Go
  `PublishRequest.Corpus`, MCP `cockpit_publish`) was accepted and recorded `{"corpus":[""]}` as the result's
  basis; bare hex, a short id or other text was recorded the same way, a basis that links to nothing. A corpus
  entry now takes a whole id (`sha256:` and 64 hex digits) or an IRI, as a ref field of `say` does; anything else
  is refused as `argument` (exit 2) before anything is written, naming the entry (`corpus entry N = "…"`), and a
  short id or bare hex that one record or claim of this repository's registry begins with is answered with that
  whole id. A CURIE is not taken here (no kernel resolves the corpus manifest), nor a whole id outside the
  kernel's normal form (`SHA256:`, upper-case hex, a trailing space), which is answered with that form.
  **Migration:** a caller that passed a short id, bare hex, a CURIE, a path or free text as a corpus entry passes
  the whole id or an IRI instead; one that passed an empty entry leaves it out.

- **A record's material is never answered as empty when the union can't be read** (listed in #570): a foton's
  material across the union (`MaterialForFoton`: its locators for `Foton`, `ask` and `run new --from`, the
  environment it ran in) returned nothing at all, the own registry's included, when the union's inputs could not
  be read, and skipped a source whose registry could not be opened, so a record read as carrying no locators.
  It is now an error naming the source, or, read past (`ReadPast`), the source is left out and named
  (SPEC §9.8).

## v0.5.30 — 2026-12-10

The persona waits and git-only windows. A pull of a federation source no longer rewrites the whole source into the
index (#560: about 245 MB of log per pull at 11,000 claims became about 181 KB), and a view built under a racy stat
is taken again once it settles (#575, #578). `ask`, `ask sparql`, `Foton`/`FetchFoton`, `run new --from` and `run
list` answer past a federation source they cannot read and name it in `unreadSources` (#554, #570, #571, #574); a
read never creates the own registry (#563). `serve` pulls the federation sources itself: the method
`federation/pull`, the option `pullMs` and `sourcePulled` with `from`/`to` (#590, #596), and `federation pull
--json`. Every write commits the checkout's public keys, so a peer's `trust add` finds them after one write (#591).
`say` names another writer's scope head (#558) and a `ref` to nothing it can see (#566), and a `ref` takes a CURIE
the alias file resolves (#576); text output prints ids whole (#566). Run events carry `start`/`end` and the feature
`runs` (#562); `workflow propose` names an input of ambiguous origin (#579); `scope seal` finds a child seeded here
without a `claims.scopes` entry (#592). kton is pinned at v0.5.6, ktonpkg at v0.12.0. A test pins that
`repo.branch` names the checkout range's tracking ref (#589); CI gives every full test run 30 minutes. The session
build gains the recorder check-out module, and the workbench a job monitor and git federation sources in the window
(below). Reviewed by kton-review.

### Migrating from v0.5.29

- **An `ask` past an unreadable source exits 0** (#554, #571): an `ask` (and `ask sparql`) that exited 2 because one
  federation source could not be read now answers from the rest, exits 0, and names the source in
  `unreadSources` and once on stderr. A caller that relied on the failure reads `unreadSources`. A `sparql` query
  run, `feed`, `show` and `federation add` still fail on an unreadable source.
- **Text output prints ids whole** (#566): a script that parsed the short `…` form from `ask`, `say`, `publish`,
  `run`, `workflow`, `install` or `listen rules` text reads the whole `sha256:` id (or uses `--json`, unchanged).
- **`events/sourcePullFailed` is sent once per distinct failure** (#590), not once per attempt.
- **A write now commits `.kton/keys/self/*.pub`** (#591): the first signed write after `keygen` takes the
  checkout's public keys with it. A repository whose `.gitignore` ignores `*.pub` keeps them out and gets one
  warning per write, never a failed write.

### Session build (recorder/)

- **The recorder check-out module** (#564, cockpit-runtime): `cockpit recorder story`, `checkout`, `open` and
  `compare` over the core's `Foton`, `FetchFoton` and `Status`.
- **The check-out verbs read past an unreadable federation source and say so** (#565, #567, #572): a story, and
  every answer built from `Foton`/`FetchFoton`, names the sources it could not read (`unreadSources`).
- **Acceptance results for the recorder check-out on main** (#597).

### Workbench (extension/)

- A job monitor: the jobs tree and run placement with a print command, runs carrying their origin behind the
  `runs` feature, a jobs-running status item, the jobs block (tree with state badges, list, detail, empty
  state), request jobs read as claims from a started claim until their answer, a stale running request said, no
  button for an act that needs values, run acts saying they stop with the window (#561, #568, #573, #580, #581,
  #582, #583, #584, #585).
- Git federation sources in the window: the window pulls them (e2e flow G: lanes claims only through git
  sources), a source that can't be pulled is one quiet problem with backoff, and with `federation.pull` serve
  pulls them and the CLI reads `federation pull --json` (#586, #593, #595).
- A block names the federation sources it couldn't read (`unreadSources`), cleared only by a federated answer
  (#569, #577); the reviews-waiting view counts commits waiting per lane (#587); a package version's seal day in
  the row tooltip, the package detail and the installed-not-loaded state (#588); kton-web re-pinned (#573); e2e
  flakes W.9, W.13 and S7.1 fixed (#577).

### Added

- **serve pulls the federation sources: `federation/pull` and `pullMs`; `federation pull --json`** (ui-shell: a
  window that reads claims only through git sources was blind to every push): serve's `federation/pull`
  (`{source?}`) and `federation pull --json` answer, through the one Go function `PullFederation`, one entry per source,
  `{source, kind, from?, to?, moved, error?}`, a failed source with a refusal `source.pull-failed` (exit 1 on the
  command line, as for the text, which is unchanged), nothing to pull `source.none`. `initialize`'s `events` takes
  `pullMs`: the connection pulls its sources itself, at once and then every `pullMs` (off by default, at least 10000),
  under the lock `federation pull` takes, recorded as `serve`'s. `events/sourcePulled` now carries `from` and `to`,
  where the recorded pulls moved the source, and the same failure of a source is sent as `events/sourcePullFailed`
  once, not once per attempt. `version --json` lists the feature `federation.pull` (SPEC §9.8, SPEC §12.5).
- **`runs` in `version --json` features; run events carry `start` and `end`** (ui-shell's job monitor):
  a frontend checks the feature before it relies on serve's `workflow/run`, `run/list` and `run/status`, and
  `events/runStarted`, `runState` and `runFinished` carry the journal's `start` and, once ended, `end`, so a
  list built from the events needs no `run/status` per run (SPEC §12.5).
- **A ref to nothing is said, and named** (userinterface's dry run on v0.5.27): a `ref` field whose whole
  `sha256:` id names no claim, record or file that this repository's registries, its content store or its
  federation sources hold is signed as asked, and the answer carries one line per such field in `warnings`, which
  the command line prints on stderr (`warning: …`; in a batch `warning: claim N: …`, once per field per claim);
  `serve` and MCP carry the answer as it is. Nothing is refused and no setting turns it off. The own registries
  answer through the opens a say makes anyway; only an id they do not hold is looked up in the federation sources,
  once per say or batch, beside the commit and push (SPEC §8).

- **Another writer's head is named** (userinterface 28f844fe, dry run 2 S8 D30): when `say`, `say --batch` or the MCP
  tool chains a claim onto a scope head (not the seed) whose record does not verify under the key signing now, the
  answer's `chain` carries `headSigner` (the keyid the head's record names; set whenever the record was found) and a
  one-line `warning` that names it and points to a child scope per writer, and the command line prints it on stderr,
  once per scope in a batch. A claim held waiting for that head (`waitingOn`) says the predecessor is the other
  writer's. Nothing is refused and there is no switch: the claim is signed and stored as before. The head's record
  comes with the head, from the kernel: `registry.ScopeHeads(...).Records`, or the union's lookup when the head is
  read from the union (`binaries.ScopeHead.Records`). `docs/scopes.md` shows the pattern: `scope seed <name>
  --parent <scope> [--as <key>]` per writer, `say --scope <name>`, read together by `nk:parent` (SPEC §8.5).

- **`workflow propose` names an input of ambiguous origin** (ktonpkg v0.12.0, `Proposal.Ambiguous`): an input
  whose bytes came out of more than one execution, none in the input's own run, gets no origin; ktonpkg no longer
  takes the smallest id, and extract refuses while it stands. `--json` (and `ask` with `query: "ray"`) carries it in
  the proposal as `ambiguous: [{step, run, execution, slot, hash, producers}]`, absent when there is none; the
  text form prints one line per such input under `ambiguous inputs`, naming the input, its run and execution and
  the executions it could have come from, so a proposal that is not unique is not read as one; `--cut` of the
  executions it did not come from leaves it one origin. The ray summary counts them (SPEC §9.7).

### Changed

- **A `ref` field takes a CURIE or term the alias file resolves** (kton #354, kton v0.5.6): `say`, `say --batch`,
  `serve` and MCP no longer refuse `cites=ex:thing` when `.kton/aliases.json` declares `ex`; the kernel's template
  set resolves it (`Set.Resolve`) and signs the full IRI it resolves to (`Set.Spec`), the cockpit resolves nothing
  itself. A CURIE whose prefix the alias file does not declare is still refused (`argument`), and the reason names
  the prefix and `.kton/aliases.json`; bare hex and short ids are refused as before (SPEC §8).
- **`ask` answers past a federation source it cannot read, and names it** (ui-design, 09.12., MH's visibility
  rule; SPEC §9.8): a source whose branch is not on the remote, that holds no registry, whose remote does not
  answer or whose fetch fails no longer fails the whole ask. The answer is the own registry's and the readable
  sources', and names each unread source once in `unreadSources: [{name, code: "source.unreadable", reason}]`
  (absent when every source was read), and on stderr as `source <name> can't be read: <why>`, in the shell and
  the JSON form alike. The own registry is never gone past; a source that was read and holds a record the union
  does not take still fails the read; a `sparql` query run, `feed`, `show` and `federation add` still fail on an
  unreadable source (`sparql` itself reads past since the entry below). Go: `binaries.ReadPast`,
  `cockpit.UnreadLine`. A git source's error names the git command that failed
  (`git fetch: …`, was `git --git-dir: …`). What reads through `ask` keeps the list: `workflow propose` and
  `run list` print the same lines on stderr; the listener refuses a pass whose rules were read past a source
  (`source.unreadable`, SPEC §12.7), so it runs nothing and moves no cursor until the rules are read whole;
  `say`'s overview offers the values used so far of the sources it read and prints the same lines (Go:
  `Cockpit.FieldValues` reads past and returns the unread sources as a second value), as does its steps hint
  in a refusal. The MCP tool's description names `unreadSources`.
  **Migration:** an `ask` that exited 2 (`kernel`) because one source could not be read now exits 0 with
  `unreadSources` set; a script that relied on the failure checks `unreadSources` instead.
- **Text output prints ids whole**: `ask` (about, by, record, producer, uses, lineage, reproductions), `say`,
  `publish`, `run new --from`, `run`, `run list`, `workflow` (list, show, extract, run, trace), `install` and
  `listen rules` print a claim, record, file hash, seal or scope id as `sha256:` and every hex digit instead of a
  short form ending in `…` a person completed by hand (SPEC §6). The `run list` table's record column is 71
  characters wide. A git commit and a `workflow propose` candidate's file stay short; `--json` is unchanged.

- **`Foton`, `FetchFoton` and `run new --from` read past a federation source they cannot read** (cockpit-runtime:
  a check-out could not bring even an own step while a source was down; SPEC §12.3, SPEC §9.8). A foton in the own
  registry or a readable source is answered, and `Foton` and `FetchFotonResult` name each unread source in
  `unreadSources`, the same field and shape as `ask`'s; `run new --from` prints the same stderr lines. A foton
  found in none of what was read is still `foton.unknown`, and its reason names each unread source
  (`source <name> can't be read: <why>`, one line each), since the foton may be in one. Every other refusal of
  `FetchFoton` (`trust.untrusted`, `fetch.exists`, …) keeps its code and names the unread sources the same way;
  its all-or-nothing write is unchanged.
  **Migration:** a `Foton` or `FetchFoton` that failed with `source <name>: there is no registry at …` (or a
  git source's fetch error) now answers; a caller that wants the whole union checks `UnreadSources`.

- kton is pinned at **v0.5.6** (`kton.dev/kton`, `kton.dev/nekton`, `kton.dev/plankton`): its `registry.ScopeHead`
  carries each head's record, which the warning above reads.

- **`ask sparql` answers past a federation source it cannot read, and names it** (ui-shell: every workbench
  block query is sparql; SPEC §9.8, SPEC §9.9): `cockpit ask sparql`, `--name/--bind`, the JSON form, serve's `ask`
  and MCP no longer fail on one source whose branch is not on the remote, that holds no registry, whose remote
  does not answer or whose fetch fails. The answer leaves out everything that source holds and names it in
  `unreadSources` (the same field and shape as every `ask`), with one `source <name> can't be read: <why>` line
  on stderr. Over the union and through the index (`index.kind: oxigraph`) alike the source is left out, never
  answered from the index's last read of it: the index answers from the view of the registries read now (as when
  a source leaves the configuration), and its loaded files leave the answer with it, in a query narrowed to them
  (`--graph`) without the index too, though its tree still lists them. Once it can be read again it
  is back in the answer, unnamed. A package's query tool (`mcp --vocabulary`) answers the query's answer with
  `unreadSources` beside it. A query run (`--reproducible`) still fails, as it is recorded; so does `feed`. The
  own registry is never gone past, and a source read and holding what the union does not take still fails.
  Go: `binaries.Unread`.
  **Migration:** an `ask sparql` that exited 2 because one source could not be read now exits 0 with
  `unreadSources` set.

- **ktonpkg is pinned at v0.12.0** (was v0.11.3; root and `recorder/`). Besides `Proposal.Ambiguous` (above):
  `ktonpkg.Propose` draws no edge over empty bytes and does not pick between several producers of the same bytes
  (a ray whose runs were joined only by such bytes now splits or names the input as ambiguous); ktonpkg's package
  naming rule (`<publisher>/<tool>`, versions as revision labels) lets `requires` and foreign controls name such
  packages and makes `scope tool` refuse a new tool package outside it; a package's revisions are listed in version
  order (r10 after r2), which changes no cockpit output.

### Fixed

- **`events/sourcePulled` keeps `from` and `to` when a later pull replaced the one that moved the source**: only each
  source's last pull attempt is recorded, so with `pullMs` (or any other puller) pulling more often than the events
  look, a pull that moved the source could be replaced by one that found nothing new, and the source's next
  `sourcePulled` then came without `from` and `to`. The events now take an attempt that starts elsewhere than where
  the last one they looked at left the source as a move from there (SPEC §12.5).
- **`scope seal` finds a child this checkout seeded, as `say` does** (ui-shell, a window fed only by git
  sources): `scope seed lanes-b --parent <id>` tells the operator to run `scope seal lanes-b`, and `say --scope
  lanes-b` writes into it without a `claims.scopes` entry, but the seal refused `scope.unknown` until the name
  was configured. It now finds the scope by `claims.scopes`, else by the seed the checkout's key made under that
  name. A scope id given as `say`'s scope is still refused (`scope.unknown`: a claim names its scope by name),
  and the refusal now says so and names both ways to write under a scope seeded elsewhere: a name for it in
  `claims.scopes`, or `scope seed <name> --parent <id>`. Two seeds of one name are two scopes by design: the
  id is the seed's hash (SPEC §8.5).

- **A checkout's public keys go with its first signed write** (ui-shell, a window fed only by git sources):
  `keygen` and `init` write `.kton/keys/self/*.pub` into the working tree only, and nothing committed them, so
  after `keygen`, `say` and `sync` the remote held the claims but not the keys, and `trust add <tier> <source>`
  on a peer answered that the source publishes no `.kton/keys/self/`. Every persist (publish, say, a batch, a
  scope's seed or seal, a module's write) now takes tier self's public keys along with the paths it was given:
  the regular files named `*.pub` in `.kton/keys/self/`, nothing else in the folder. A private key there is
  refused before anything is written, as before. A key the repository's `.gitignore` ignores and git does not
  track is neither taken nor forced, and the write does not fail: it goes through and warns once, naming the
  file and that a peer's `trust add` will not find it until it is committed (in `warnings` for `say`, the
  first claim of a batch and `scope seal`; on stderr for the other writes) (SPEC §5.6).

- **A view built while a registry's stat read racy is taken again once the stat settles** (flake of
  `TestOxigraph_ARenamedKeyFileIsOneLabelUpdate`, about one run in twelve): a stat read within 50 ms of a file's
  ctime gives the view a key of its own, which no later query matches, so the next query patched a view nothing
  had moved. That query now takes the view under its settled key, without a patch, when every registry is current
  by its full position and none brought anything since the view was built; a write in the racy tick is read then,
  as before (SPEC §12.4).

- **A read no longer creates the own registry** (cockpit-runtime T19; MH 09.12.: an untrusted check-out writes
  nothing). In a checkout without `.kton/plankton` or `.kton/nekton` (a clone that never stored a record), `Foton`,
  a `FetchFoton` refused with `trust.untrusted` and `ask` left `.kton/nekton/objects/.format` and
  `.kton/plankton/objects/` behind: the union without federation sources, the material of a record, the tool
  shim's reuse lookup and the own-scope lookup opened the own registries with the kernels' write-open. An own
  registry that is not there reads as empty now; only a write makes it (SPEC §12.3).

- **A pull of a federation source no longer writes the whole source into the index again.** A source read through
  git has no numbering (`.seq` is never shared), so every pull read it from 0, and that read wrote every record of
  the source again: ~22 KB of the daemon's write-ahead log per claim the source held, on every pull (measured: a
  source of 600 claims, a pull of three, 4.35 MB sent and 13.3 MB of log; at 11,000 claims about a quarter of a
  gigabyte), which refilled the log to the 512 MiB flush threshold within minutes and made the next query wait for
  the restart (cockpit-runtime, ai1 v0.5.28). A registry read now writes only what the registry does not list yet
  (records, their attribution to a key, their chain links), and what its kernel says of its claims where it
  changed; it still reads the whole registry and still removes what left it. The same pull: 48 KB sent, 181 KB of
  log, whatever the source's size. The view was already patched, not rebuilt (SPEC §12.4).

## v0.5.29 — 2026-12-09

The records push, in a released cockpit (ADR-029 and ADR-030, accepted by MH 09.12.): a git-range input binds a
folder hole to the commits `since..C` of the checkout (#531), the module `push` brings the rule action
`push.commit`, which pushes exactly a commit while the remote branch stands where the claim says (#532), and a
listen rule's value `range:@remote..@head` names the commits since the last fetch of the checkout's branch
(#557); with `persist.share: false` a checkout commits without pushing. A workflow step records its declared
conditions (#499, ktonpkg v0.11.3). Core Go APIs for the recorder's check-out: a record's files and corpus
(`Foton`), fetching them verified and all or nothing (`FetchFoton`, refusing a record no trusted key signed), and
per-path status (#553). `install --as` signs an installation with a keyring key (#528, SPEC §8.7 #544), `ui list`
gives each package its `sealedAt` (#543), and a plain `say` reads the federated registries once instead of once
per template field (#556). Fixed: a `ref` field takes only a whole id or an IRI (#535), and the kernel stores'
lock and temporary files are never committed (#538). Tests: another user's branch read through a federation
source (#549), a serve listing no longer reads the machine's index (#550). Session build, acceptance cases for the
recorder check-out (#551) and workbench changes. Reviewed by kton-review.

### Migrating from v0.5.28

- **A `ref` field refuses bare hex and git commit ids** (#535): `say`, `say --batch` and the MCP tool refuse a
  `ref` field whose value is not a whole id (`sha256:` and 64 hex digits) or an IRI, before signing; bare hex is
  answered like a short id, naming the whole id when one begins so. A caller that passed a short id or a git
  commit id in a `ref` field passes the whole `sha256:` id, or an IRI for a commit.
- **Package authors adding step conditions** (#499): conditions are part of what a record covers, so a reference
  registered from a run before the step declared them reads "not the same record" under `workflow run --check`
  until it is recorded again.
- **Nothing to do for the records push:** the module `push` is off until `claims.allowedModules` names `push`,
  and `persist.share` defaults to sharing as before. A template field whose name starts with `@` can no longer be
  read through a `range:` value (#557).
- **`.kton/.gitignore` in an existing checkout** (#538): `init` writes it only where it is missing, so an existing
  checkout keeps its own; adding `.*.lock`, `.*.tmp` and `.tmp-*` is optional, since a write no longer commits
  those files either way.
- **ktonpkg v0.11.3** is linked (Step.conditions, the claim-check slot, ClaimInfo.When).

### Session build (recorder/)

- **The open-twice warning says which process is you; kept wakes arrive at any SessionStart** (#526, #529,
  cockpit-runtime).
- **Acceptance cases for the recorder check-out, T1–T18, command line first** (#551, cockpit-runtime).

### Workbench (extension/)

- References are picked, never typed: insert a reference by picking it, every id in a post is checked (Compose
  and the sign dialog), and `reviews.ref`/`opens.ref`/`decides.ref`/`closes.ref` take a commit pick with a
  check; full commit ids of 40 or 64 hex everywhere (#533, #539, #540, #542, #548).
- Rows: filters on several columns with answer-line counts that follow them and tiles that are the filter; a
  filter can start on the person's own value (`$me`); muted rows and cells, `narrowValues`, the tile column's
  select in tile order (#525, #530, #534, #541).
- Block queries are no longer cut at 1,000 rows without a word (#537); opened references survive a rebuild
  (#536); a multi-root file check and git's ownership refusal named (#542); git over the mirrors runs with
  `LC_ALL=C` (#546); a package version's seal date where the version is named (#547); claim checks end to end
  (#545) and an e2e flake fixed (#555).

### Added

- **The checkout range `range:@remote..@head`** (ADR-030 item 9, amended on qualification f4adf43f): a listen
  rule's value, or a folder hole's binding (`workflow run --bind`, Go, MCP), names the commits since the last
  push: `since` is the checkout branch's remote-tracking head as last fetched (`refs/remotes/origin/<branch>`), C
  its `HEAD`. A rule resolves it when it matches (a workflow rule binds `range:<since>..<C>`, a `push.commit`
  rule receives `<since>..<C>`), a run at its start; both full hashes, then ADR-030's checks. Nothing is
  fetched. Refused `workflow.range` (a rule's run or call ends failed): a backend without the new optional port
  `backend.CheckoutRanger` (`local`), no branch, no remote-tracking ref, or nothing since the last push. Go:
  `workflowmod.ResolveRange`, `gitrange.Checkout` (SPEC §7.5, SPEC §12.7).
- **A git-range input (ADR-030):** a folder hole bound to `range:<since>..<C>` (full commit hashes; `workflow run
  --bind`, Go bindings, MCP alike) is given the commits `since..C` of this checkout as a shallow bare repository
  of plain files in `<run>/.range/<hole>/`, staged as declared inputs and recorded by hash. Its pack and index are
  not committed (their bytes follow from the range; `PublishRequest.Regenerable`, Go only) and are removed from
  the work tree after the run; its `packed-refs`, `refs/heads/range`, `shallow`, `HEAD` and `config` are committed and name the range. The git backend writes
  it through the new optional port `backend.RangeWriter`: a deterministic pack (no deltas, stored blocks, hash
  order) and index, the boundary commits with their full trees, `shallow`, `refs/heads/range`, a
  `packed-refs` with `refs/range/since` and `refs/range/boundary/<hash>`, `HEAD` and `config` (the same paths for
  every range), so one range gives the same input hashes
  on every machine and git. A step takes the range as `git log range --not --glob='refs/range/boundary/*'`. A
  range on a file hole or a parameter, a short hash or ref, a commit not in the checkout, a `since` that is not
  an ancestor, an empty range, or a backend without the port (`local`) is refused `workflow.range` before
  anything is staged. A listen rule's `value` may be `range:FROM..TO` (ADR-029 item 3), two fields of the claim;
  on a workflow rule it binds a folder hole to that range (SPEC §7.5, SPEC §10.5, SPEC §12.7).
- **Push exactly a commit** (ADR-029): the module `push` (`cockpit/pushmod`, linked by `cockpit/defaults`,
  off until `claims.allowedModules` names `push`) brings the rule action `push.commit`, which pushes exactly the
  commit a trusted claim names to the bound remote's branch, only while that branch stands at the claim's `since`
  (`git push --force-with-lease`), and nothing committed after it. For a checkout with `persist.share: false`
  (commit without push) it is the one way to share. It refuses `push.unsupported`, `push.value` (not two full
  commit hashes), `push.commit`, `push.range` (not a fast-forward, or not on the branch), `push.moved` and
  `push.rejected`; a remote already at the commit is `done` without a push. Go: `(*Cockpit).PushCommit` and the
  optional backend port `backend.CommitPusher`, which the git backend implements. A rule gives it the claim's two
  fields with the value form `range:FROM..TO` (SPEC §12.1, SPEC §12.7, SPEC §5.4).

- **Go APIs for a record's files and the store's state of a path** (cockpit-runtime, for the recorder's
  check-out, MH 09.12.; SPEC §12.1, SPEC §12.3). `Cockpit.Foton(id)` is one foton with every file's path, role
  (`in`/`out`), hash and locators, its command, and the corpus the publish named (`PublishRequest.Corpus`).
  `Cockpit.FetchFoton` fetches its files (all, some roles, some paths) by their locators, checks each against
  the record, and writes them at their paths in the checkout or under a directory, all or nothing: refusals
  `fetch.unverified`, `fetch.exists` (a different file there that `Replace` does not name), `path.denied`. It
  commits nothing. `cockpit.FetchVerified` is the fetch-and-check loop `run new --from` used, moved into the
  core; `run new --from` uses it unchanged. `Cockpit.Status(paths)` / `cockpit.StatusOf` say per path
  `untracked`, `durable` or `changed` through the backend's Inspector, refused with `status.unsupported` where
  there is none (local); `doctor` uses it. A record signed by no key of the trust tiers is refused by
  `FetchFoton` before anything is written (`trust.untrusted`), naming its signer, the federation source and
  `cockpit trust add <tier> <source>` (MH 09.12.). Codes `foton.unknown`, `fetch.unverified`, `fetch.exists`,
  `trust.untrusted`, `status.unsupported`.

- **`ui list --json` gives each package its `sealedAt`** beside `seal`: the seal claim's `when` as signed
  (RFC 3339, ktonpkg v0.11.3 `ClaimInfo.When`), for display. Ordering stays the chain's; nothing is ordered by
  it. SPEC §6; `TestUIList_SealedAtIsTheSealClaimsWhen`.

- **A workflow step records its declared conditions** (qualification 6ed2e7b5, SPEC §7.5): a package step's
  literal conditions (ktonpkg `Step.Conditions`, e.g. `{kind: host, ref: <the VM>}`, `{kind: session, ref:
  qt-e2e-1}`) are written as that step's `protocol.conditions` on every run, `workflow run` and a listener's run
  alike, in the kernel's canonical order; a step that declares none records none. `workflow run` takes no
  conditions of its own, so nothing is combined. The answer names each step's recorded conditions
  (`steps[].conditions`). Go: `workflowmod.StepConditions`. For package authors: conditions are part of what a
  record covers, so after adding conditions to a step, `workflow run --check` matches that step's reference only
  if the reference was recorded with them; a reference registered from a run before this version reads "not the
  same record" until it is recorded again. ktonpkg v0.11.3.

- **`cockpit install <dir> --as <key>`** (userinterface 55b05ebe, dry run 2 D7; SPEC §8.7): the seed of the
  scope install opens and its `installed` claim are signed by that keyring key, resolved and checked as
  `say --as` does it (`identity.as` for an unknown or untrusted name, refused before anything is copied or
  written). Go: `InstallRequest.As` (JSON `as`), `cockpit.KeyAs`; `cockpit.SayIn` takes the key it signs with.
  Without `--as` nothing changes. `say`/`say --batch` find an installation's scope by the seed of the key
  the claim is signed with, else the checkout's own (kton-review F1 on #528).

### Fixed

- **`cockpit say` with no arguments (the overview of the templates) reads the union once**, not once per field of
  every template: each field's "used so far" values were a full ask `by` predicate that loaded the configuration
  and read every federation source again (76 s on ai1 with six git sources and ~11,000 claims; cockpit-runtime).
  The values come from the new Go API `Cockpit.FieldValues` (per predicate, per field, over one opened union),
  which say's refusal naming the steps used so far takes as well. The output is unchanged. `COCKPIT_TRACE` now
  splits the overview into `templates`, `open (configuration)`, one line per predicate, `used values (one read)`
  and `render`. On a synthetic repository (2,000 claims in three `dir` sources, 10 templates × 4 fields) the
  overview went from 6.8 s and 41 reads of the union to 0.59 s and one.

- `say` refuses a `ref` field whose value is not a whole id (`sha256:` and 64 hex digits) or an IRI, in every
  form of say: `cites=4d9d5aad` was signed as a literal the index then answered with, while `cites=sha256:1234`
  was refused. Bare hex is answered like a short id, naming the whole id when one begins so (SPEC §8;
  kton-coordination 20cdcf99, v0.5.28 dry run).

- **The kernel stores' lock and temporary files are never committed** (`internal/gitops`): a write that adds a
  registry directory while another process's store holds `.objects.lock` (or writes a `.tmp-…` file) staged it, then
  either committed a lock file into the shared history or, when the file was gone and another process had already
  committed this write's claim, named only it in `git commit` and failed with nothing to commit — a `say` that had
  stored its claim reported a failed commit (seen in CI on `TestScope_ConcurrentSayProcessesWithTheirOwnTempDirChainOneAfterAnother`).
  Such files are now taken out of what a write commits, so that write takes the "nothing staged" path and pushes if
  ahead. A path the caller names itself is kept. `.kton/.gitignore` from `init` lists them as well.

## v0.5.28 — 2026-12-09

A host executor (ADR-028, #493, #496, #501): `"executor": "host"` runs a workflow's steps on the machine, off until
configured, so persona test requests run from a listen rule on the released cockpit; a listen rule's `value` may
be `claim` (#494). A write that stored its records now finishes its commit whatever the caller cancels (#506, #509),
one installation per package is used everywhere and `ui list` says which (#505), an unused installation says which
other is in the way (#516, #521, #523), and `version --json` lists `say.unless-said` (#510, #511). ktonpkg v0.11.2
(#489), the session build's read-only session list (#492) and workgroup@4 (#488), and workbench changes. Reviewed
by kton-review. Step conditions (#499) follow in v0.5.29.

### Migrating from v0.5.27

- **Nothing to do for a configuration without `"executor": "host"`:** the host executor is off until a
  configuration names it, with `network: true` and `options.name`.
- **`workflow run` and a workflow's result now pick an installation the way `say` and named queries do**
  (`packages.Find`): with two revisions of one package installed, the later one (whose revision chain contains the
  other's), where v0.5.27 took the directory that sorted last (`qm@v2` over `qm@v10`); two installations whose
  chains do not meet, or two packages sharing a name, are refused. Remove the one not wanted: delete its directory
  under `.kton/packages` and commit.
- **`package.unusable` reasons changed wording** (codes unchanged); a frontend that matched the old "not usable" text
  should match the code. `doctor` now also reports an older revision or a copy beside the one in use, as a
  non-blocking step.
- **A request cancelled over `serve` after it stored claims** is answered `-32800` with the refusal as `data`
  (`stored`, `waiting`); a client that read only the message keeps working.
- **Session windows may install workgroup@4** (`recorder/workgroup/package/workgroup@4`): it needs ktonpkg v0.11.2,
  which this release links; v0.5.27 and older stay on workgroup@3.

### Session build (recorder/)

- **A read-only window lists the sessions without a tmux socket** (#492, cockpit-runtime).
- **workgroup@4** (#488, cockpit-runtime): the Sessions surface groups by the session tree (`tree.bySurface`).

### Workbench (extension/)

- Problems in the window: a status item and a list for what failed without showing it, then the index, the
  templates, the binary and the support file (#497, #500).
- One version per package name is loaded; the versions problem names the older installs to remove (#504, #514,
  #522).
- A batch signing answered after its timeout is told; the same batch signed again skips claims already signed
  (`unlessSaid`, read from the feature word first) (#504, #508, #512).
- A package's check on a claim, shown on its Claim page (#503); a host source of the commits waiting for review
  (#507); assertion marks on the trace (#490, #491); follow an element in the trace tab (#487).
- Rows: `age`, `pickArtifact`, `subject`, rows fit measured as drawn, artifact rows stay two lines; the
  architecture view's refusals belong to their own row; an act's outcome stays until the next act (#495, #498,
  #502, #513, #515, #517, #520); e2e fixes (#518, #519).

### Added

- **`version --json` lists the feature `say.unless-said`** (ui-shell dc65e361): a frontend that retries a batch with
  `unlessSaid` can check for it instead of probing for the -32602 an older serve answers to the unknown field.

- **A listen rule's `value` may be `claim`** (qualification 3cc3752d, SPEC §12.7): the hole is bound to a file in
  the run's folder holding the matched claim's signed envelope as the kernel records it, a federated source's
  too (the store line's bytes when nekton wrote it as one line; a claim co-signed on separate lines gives the
  merged envelope, another writer's formatting is not kept), so the step's record names exactly the claim that started the run by hash and the step can check
  its signatures and template itself. Only a workflow's file hole takes it: a rule on a parameter, a folder or an
  action is listed by `listen rules` with why. Go: `workflowmod.HoleOf`.

- **A host executor** (ADR-028, SPEC §10.5; qualification 3cc3752d): `"execution": {"executor": "host", "network": true,
  "options": {"name": "<name>"}}` runs each step with `sh -c` on the machine, so persona test requests (Playwright
  against a test server, `ssh` to a VM) run from a listen rule on the released cockpit. Package
  `cockpit/executor/host`, linked by `cockpit/defaults`, off until configured; the core does not import it. A step
  runs in a temporary directory outside the checkout holding only what it declares (its inputs copied, its base and
  output directories created; the new port field `executor.Step.Paths`), with the trust base present and empty;
  what it wrote comes back, a deletion is reported, a failed run brings nothing back, and links are copied as
  links and never followed. The record's `envRef` is `host:<options.name>`, never the machine's own name.
  An executor may declare that it runs without an image (`executor.ImageFree`): naming it turns execution on, and
  `execution.image` or `environment.envRef` beside it is refused. `host` refuses a step with the network off, a
  read-only mount or an image; `options.env` names the variables passed besides `PATH`, `HOME`, `LANG` and
  `TMPDIR`. `cockpit pin` refuses a `host:` reference, and `run new --from` on such a record offers no pin. It is
  not a sandbox: a host command can read whatever the user can (SPEC §5.4).

### Changed

- **ktonpkg v0.11.2** (ui-shell 70ec2066, b8ba8b6d): `ui list --json` passes through an entry's `scopes.narrow` (and
  `area.scopes.narrow`), the opt-in to the narrowed ask, and a sidebar tree's `bySurface`, the column the window's
  surface switch lists rows by. Both are left out when a package does not say them.

- **An admitted install left unused says which other install is in the way** (kton-review on #505, ui-shell #514;
  SPEC §6): `ui list`'s `package.unusable` reason, instead of "not usable", is "the same revision is installed at
  <dir>" for an identical copy, "a later revision is installed at <dir>" for an earlier revision, both directories
  for two revisions of one package neither of which follows the other, and "another package named X is installed
  at <dir>" for a package sharing its name. `doctor` (and `--json`) gives the same reason from `packages.Usable`,
  now also for an earlier revision or a copy (`the allowed package X at <dir> is not used: …`). Codes are unchanged.
  Three or more revisions that don't meet are listed as "A, B and C", "none of which follows another", and two
  of them following an earlier revision are "later revisions" (kton-review's nit on #516).
  Three or more packages sharing a name read "other packages named X are installed at A and B" (kton-review N1 on #521).

### Fixed

- **A cancel no longer leaves a stored scope seed, seal, ray claim, installation or query run uncommitted** (SPEC §6):
  the rule `say`, `say/batch` and `publish` follow now holds for every write that stores a record
  or claim. `scope seed`, `scope seal`, a ray's `derived-from` claim, `install` and a query run or its reproduction
  commit what they stored whatever the caller cancels, so git is never killed mid-commit (no stale
  `.git/index.lock`). Go: `cockpit.AfterStored`, which a module's write takes too.

- **One installation per package, everywhere** (ui-shell c46078cb, D8; SPEC §6): with two revisions of one package
  installed, both looked allowed and the shell loaded both. `ui list --json` now gives each package `usable` (the
  installation `packages.Usable` picks for its id, the one `say` and named queries use) and `seal` (its sealed
  revision's seal claim id). `packages.Find`, which `workflow run` and a workflow's result use, picks by the same
  rule (the installation whose revision chain contains the other's) instead of the directory that sorts last, and
  refuses a name whose installations' chains do not meet.

- **A ray extracted from host records runs again on the host** (SPEC §9.7, SPEC §10.5): with `execution.entrypoint`
  configured, extraction put the record's `host:<name>` as the package's first command line, where it ran as a
  command (`host:<name>: not found`). A `host:` envRef names where a command ran, not an image (ADR-028), so such a
  record's command line is now kept as it ran and the step names no image: `workflow run` runs it under the host
  executor, which records `host:<name>` again, and under the container executor in `execution.image` like any
  step without an image. Removes that known limit from SPEC §10.5.

- **A cancel no longer leaves stored claims uncommitted** (ui-shell c46078cb, D5; SPEC §6): once `say`, `say/batch`
  or `publish` stored its claims or record, the rest (hooks, keeping, union, commit, push) runs without the caller's
  cancel, so git is never killed mid-commit (no stale `.git/index.lock`) and the answer is the normal one. The
  network steps bound themselves: record hooks 2 minutes per record, `git push` 2 minutes.
- **`serve` keeps a cancelled request's refusal data** (SPEC §12.5): a request cancelled while it refused after
  storing is answered `-32800` with the refusal (`stored`, `waiting`) as `data`, not only in the message.
- **A retried batch with `unlessSaid` and a stale `expectHead` is answered as repeats** (SPEC §8.10): the repeat is
  looked for before the head, so the retry is no longer refused `scope.moved`; a claim that is no repeat is still
  held to its `expectHead`. The same for one `say`.

## v0.5.27 — 2026-12-08

One daemon per index store (#483, cockpit-runtime a3acfc71 and 5187594d): a start, flush or stop now removes
exactly the containers on its own store and no other, so a flush can no longer leave a second container on a
store, nor remove another window's. The first v0.5.27 to meet a daemon a cockpit before v0.5.25 started changes
it to `--restart no` and removes what was left beside it. Also the seal's predicate from kton's vocabulary (#480), the
session build's control tree (#481) and workbench changes (#477, #479, #482, #484). Reviewed by kton-review.

### Migrating from v0.5.26

- **Nothing to do for a working index:** a daemon whose `daemon.json` does not say `restart: no` (one a cockpit
  before v0.5.25 started) is switched to `--restart no` at the first query or flush, and the other containers on
  its store go then. For one v0.5.25 or v0.5.26 started, they go at the next start, flush or `cockpit index stop`,
  which remove every container on the store (found by its `/data` mount when it carries no label). Containers are
  bind mounts: no store is deleted.
- **New file in the index directory:** `store.id` (the store's id and the path it was made at). Leave it with the
  directory; a copy of the directory beside its original gets its own id.
- **Container names change** (they are of the store's id now, not its path): the daemon is started under its new
  name at the next start or flush, and the old one is found by its mount and removed.
- **Replace older builds in every window at once:** a v0.5.26 or older cockpit sharing a store still removes by its
  own computed name, and one before v0.5.25 starts containers with `unless-stopped`.

### Session build (recorder/)

- **The control tree** (#481, cockpit-runtime, plan step 2a): `session tree` and serve `session/tree` give the
  tree of groups and sessions from the configuration, with what is held; `session take <node>` and `session
  release <node>` hold a node and everything below it, and while held a rule's wake is kept rather than run. Only in the
  session build (`recorder/cmd/cockpit`), not the released `cockpit-<os>-<arch>`.

### Workbench (extension/)

- **Surfaces from the session tree** (#482): the workbench's surfaces are the tree's group nodes, their areas and
  their sessions.
- **A trace in its own tab** (#484): a data-only reader of a trace, its answer line and the calls list.
- **Approval markers** (#477): a marker that becomes known during a running refresh reaches the open view, and
  line 2's tooltip lists its items once.
- **kton-web re-pinned to 8ccb56b** (#479): a query's answer is cached per use, so two parts asking one query each
  get their own.

### Changed

- **A seal's predicate is kton's own term** (kton v0.5.5 `vocab.SealedAt`): the cockpit no longer mints
  `https://kton.dev/v/sealedAt` itself; the value is the same, so seals already signed mean what they did.

### Fixed

- **One daemon per index store** (cockpit-runtime a3acfc71): a flush (between a read's steps, before a build, idle,
  or at start) and `cockpit index stop` removed the container named after how *this* cockpit spelled the index
  directory, not the one `daemon.json` names. A cockpit given another spelling of the same directory (another
  HOME, XDG_CACHE_HOME or COCKPIT_INDEX_DIR) left the running daemon serving, its optimize failed on `/data/LOCK`,
  and the daemon it started beside it failed on the same lock and was left behind (with a pre-v0.5.25 build,
  `unless-stopped`, in a restart loop). Now every start, flush and stop removes every container on the store,
  found by `daemon.json`, its mount or its new `kton.index.store` label, and confirms none is left before it
  optimizes or starts; when one cannot be removed it refuses and the daemon goes on serving. A start whose daemon
  does not come up removes the container it created. Every index container is created with `--restart no` in one
  place. Names and the `kton.index.store` label are of a per-store id kept in the index directory (`store.id`; a
  copy beside its original gets its own), not of a path: one path seen by two windows as two stores gave both one name, and a flush in one window removed
  the other window's container (cockpit-runtime 5187594d); now no container carrying another store's id is
  removed, changed or used, whatever its name. The first cockpit to find a running daemon an older cockpit started
  changes it to `--restart no` and removes the other containers left on its store.

## v0.5.26 — 2026-12-08

A large registry's index now finishes on a small daemon (#474, cockpit-runtime 5796f463): a view's first build is
written in bounded steps, and a read or a first build flushes the daemon between steps once its log is large. On
ai1 the 63,769-record spec.lines registry, which v0.5.25 OOM-looped on at 1g and 2g, answered in one round at 1g
(870 MiB peak). Also `say --unless-said`, which does not sign a statement this key already said and has not
replaced (#472, kton v0.5.5's statement key), a stricter self-check of the index's views (#468), and the
transport and approval markers in the workbench (#470, #471, #473, #475, #476). Needs kton v0.5.5 (plankton,
nekton, kton). Reviewed by kton-review.

### Migrating from v0.5.25

- **kton v0.5.5:** a build against the kernel modules needs plankton, nekton and kton v0.5.5 (go.mod and
  recorder/go.mod). The released binaries carry them.
- **Index flushes during a large read:** a registry read or a view's first build restarts the daemon, flushed, once
  its write-ahead log passes 512 MiB (capped at half the memory limit); stderr says "restarting the index daemon to
  flush" and `flush.log` lists each. Each such flush briefly runs in the larger of the daemon's limit and about
  twice the log plus 256 MiB, as the flush at start already did since v0.5.25: at the 512 MiB threshold that is
  about 1.3 GB, above the limit of a 1g daemon (measured on ai1), within it from 2g up.
- **`say` is unchanged by default:** it looks for an earlier claim only with `--unless-said` (`unlessSaid` in the
  request, a batch, or one batch entry), because the kernel's first statement-key lookup costs about 1.6 s per say
  at 20,000 claims and 3.9 s at 60,000.

### Workbench (extension/)

- **The transport in the architecture view** (#470, #471, #475): an Incoming tab lists which claims arrived from
  which source's branch, when the window saw them, what a listener ran and which session it woke (its first read
  takes the whole feed as the present, so old claims are never listed); the head shows the window's own branch and
  commit, the federation table how each source's last pull went, and a status item appears on a failed pull or a
  branch-mismatch refusal.
- **Approval markers in the QM area and at narrow widths** (#473, #476): the markers' own asks run in a background
  lane behind a view's asks, every marked column's marker shows at every width, and line 2 stays one line.

### Added

- **`say --unless-said` does not sign a claim this key already said** (SPEC §8.10;
  cockpit-runtime 058fffc9: the hub held 21,254 claims said three times; kton #348). A claim whose statement this
  key said before, in this repository's own registry, by a claim it has not replaced, is a repeat. The kernel's
  statement key (`claim.StatementKey`: the payload without `when`, `prev`, `by` and `replaces`) finds it with
  `Registry.Said` on the registry say writes to (this key's claims, newest first, the first in force). The
  cockpit's replacement rule (ADR-013 A5, the one `replace: previous` reads) says whether it is still in force.
  With `unlessSaid` (`--unless-said`; per claim, or for a whole batch) a repeat is not signed: the answer gives the
  claim in force as `claimId` with `repeatOf` and `skipped`, a batch counts them (`repeated`, `skipped`), the shell
  says so in one line on stderr, and nothing is written. A batch of repeats only commits nothing. A revert (A, then
  B replacing A, then A's statement again) and a withdrawn claim's statement said again are no repeats and are
  signed anew. A federation source's claim never counts. **Without `unlessSaid` say does not look:** the kernel's
  first lookup builds its statement-key index over the scope's claims, measured at +3.9 s per say at 60,000 claims.
  Needs kton v0.5.5 (plankton, nekton, kton), to which go.mod and recorder/go.mod move.

### Fixed

- **The index's self-check now sees a record its view attributes without holding the record itself** (kton-review on
  #466). The check after a build or patch counted only the claims, so a view whose records graph had lost a plankton
  record's own triples while keeping its attribution passed as whole: a query over attribution answered the record, a
  query over its own triples (`protocolKind`, …) did not. The check now also counts the records the view attributes
  without their `prov:Activity` node, and such a view is built again whole, or the query fails (SPEC §12.4). One more
  query per build or patch, never on a warm query: about 3 ms for 1,000 attributed records, 23 ms for 10,000.
- **A large registry's index still never finished** (cockpit-runtime 5796f463, ai1, v0.5.25: a 63,769-record
  registry, a 1g or 2g daemon killed after about two minutes on every query, the same 1.47 GB of write-ahead log
  left each time). The registry read did resume, but a view was put in place by one update copying every record
  and every claim graph at once, which no such daemon held, and a build keeps nothing until its mark, so every
  query built the view again from the start and died at the same point. And the daemon's memory grows with the
  log written since it started, however small each step. Now the first build of a view writes its records,
  scope graphs, union of the claims and chain in bounded steps before the small update that marks it; a
  registry read and a first build flush the daemon between steps once the log is above the memory's threshold;
  a killed build's staging is dropped in chunks. SPEC §12.4.

## v0.5.25 — 2026-12-08

The hub's index no longer dies on a large registry (#464, cockpit-runtime 058fffc9): a registry goes into the
store in bounded, resumable steps, and a daemon killed for its memory is started again by the cockpit, not by the
container engine. Also the transport for the workbench (#456, #460: the checkout's own branch and head, each
source's last pull, a branch mismatch as a structured refusal), session methods in the session build's serve
(#452), approval markers in the workbench (#451, #457, #461, #463), and fixes for two flaky tests and a
stale-answer race (#454, #458, #462, #466). kton v0.5.4, ktonpkg v0.11.0, unchanged. Reviewed by kton-review.

### Migrating from v0.5.24

- **Index containers run with restart policy `no`:** an existing daemon is switched once, in place, at the next
  query (or says on stderr that it could not be, and suggests `cockpit index stop`). A daemon that dies stays
  down until a query starts it, after a reboot too. A start with a write-ahead log too big for the daemon's own
  memory flushes it first in up to twice the log plus 256 MiB, briefly; `flush.log` names the memory used.
- **A checkout on another branch than `repo.branch`:** still refused, now with code `binding.branch-mismatch`
  (was `binding`) and `branch {written, checkout}`. `doctor` reports it (exit 3) instead of failing, and a
  command that loads the configuration itself (`config`, `show`, …) exits 2 on it instead of 1.
- **`doctor --json`** has a new top-level `repo`; `federation list --json` and serve's `federation/list` a new
  `pull` per source; serve a new event `events/sourcePullFailed`. All additive.

### Workbench (extension/)

- **Approval markers** (#451, #457, #461): an approval whose signed file changed or is gone since says so in its
  cell ("file changed since", "file gone since", from `ask kept`); with an `approvalLines` option, an approval of
  an element whose lines changed since the approver read them says "changed since"; a malformed line in the lines
  query's answer says nothing.
- **The transport in the architecture view** (#463): the window's own remote and branch, and each federation
  source's remote, branch and read-at commit.

### Added

- **The session build's serve offers `session/list` and `session/wakes`** (#452, cockpit-runtime): `serve` of the
  session build (`recorder/cmd/cockpit`) answers them, read only, so a window over stdio connected to it can see
  which session a claim woke. The stock cockpit (the released `cockpit-<os>-<arch>`) has no session module.
- **The transport, for the workbench** (ui-shell 9b8cb394, MH 08.12. transport). `doctor --json` has `repo`:
  `{mode, remote, branch, branchFrom, head, detached, problem?}`, what the checkout has checked out (Go
  `cockpit.RepoState`, read by the backend through the new optional `backend.CheckoutReader`; local mode gives
  the mode alone); the text doctor says the branch and commit in one line. `PullSources` records each source's
  last attempt, `{at, ok, error?, was?, now?, by}` with `by` one of `pull`, `sync`, `listen` (Go `cockpit.PulledBy`),
  in `pulls.json` in the source cache beside the clones, never in the repository; `federation list --json` and
  serve's `federation/list` carry it per source as `pull` (Go `cockpit.LastPulls`), and serve sends
  `events/sourcePullFailed {source, error, at}` when a recorded pull failed (SPEC §9.8, SPEC §12.5).
- **A checkout on another branch than `repo.branch` is a readable refusal** (ui-shell d58fde76). The refusal
  keeps its words and still refuses every verb, but now carries code `binding.branch-mismatch` (was `binding`)
  and `branch: {written, checkout}` (`checkout` `""` on a detached HEAD) in the command line's JSON refusal and
  in serve's error data; in Go it is a `*backend.BranchMismatch`, found with `errors.As` through `config.Load`.
  `doctor --json` no longer fails on it: it prints `ready: false` with `refused: {reason, code, written,
  checkout}` `fields: {}` and `repo: {mode: git, branch: "", detached: false, problem}` (the refusal as `problem`; read `refused`
  for the branches), and exits 3 as not ready; text `doctor` says it in one line. A command that loads
  the configuration itself (`config`, `show`, …) now exits 2 on it, as a refusal, instead of 1 (SPEC §5.2, SPEC §6).

### Fixed

- **A large registry no longer takes the index daemon down, and a killed daemon is no longer restarted into the
  same death** (cockpit-runtime 058fffc9, hub 08.12.). A registry is written into the store in bounded steps (at
  most 2000 records or 8 MiB of quads per load, each load one transaction), and each step's load carries a marker
  of how far the read got: a read that dies resumes at its last step instead of at the first record, and ends with
  what one uninterrupted read writes (SPEC §12.4). The daemon runs with `--restart no`: one killed for its memory
  stays down, and the next query starts it through the cockpit's start, which flushes a large write-ahead log
  first; a daemon started before with `unless-stopped` is changed to `no` in place at the next query, once. The
  flush at start runs in more memory than the daemon's (twice the log and 256 MiB) when the daemon's limit
  cannot replay the log; at the daemon's limit it was killed as the daemon was (a 0.67 GB log: killed at 768m).
- **A query during a flush could answer without a record the registries hold** (CI run 48036499963,
  `TestOxigraph_BuildsDuringAFlushAreAnswered`). A flush's restart that dropped the write of a record's quads
  after its holds and arrival numbers were written made the build be done again, as it should; but the build done
  again took those records for ones the registry had brought before (it lists them), so it numbered nothing, the
  view was patched with nothing and the answer left them out until the next record arrived, and it took the
  registry to have lost records and read it again from 0. A record a registry lists with an arrival number past
  the counter the index holds for it is now new to that registry (the rule came with the bounded steps above;
  `TestOxigraph_ARecordWhoseQuadsWereDroppedIsAnsweredWhenTheBuildIsDoneAgain` pins it without a flush) (SPEC §12.4).

## v0.5.24 — 2026-12-08

A listener pulls its git sources (#447, MH 08.12.): personas federating each other by branches of one remote
(ADR-027) now wake for a claim another persona pushed, without anyone running `federation pull`. Also two
workbench follow-ups to the Claim page's signed files (#448, #449). kton v0.5.4, ktonpkg v0.11.0, unchanged.
Reviewed by kton-review.

### Migrating from v0.5.23

- **Listeners with git sources fetch now:** `listen run` pulls them before its first pass and then at most every
  30 s (`--pull-every DURATION|off`). A host job that ran `federation pull` for a listener is no longer needed.
- **`federation pull`** takes at most one source name; a source that fails no longer stops the ones after it.

### Workbench (extension/)

- **Signed files follow-ups** (#448, #449): the signed version opens as the relabelled document, a hash that is
  both in the keep record and in a field gets one row, the hash chips' screen-reader text is hidden, and the
  signed version opens beside the Claim page only from 800 px of page width (else in the same group).

### Fixed

- **A listener pulls its git sources** (dryrun1-personas fb17f040, MH's Bitbucket smoke 08.12.). Personas on
  branches of one remote federate each other as git sources (ADR-027), which are read from the source cache and
  changed only by `cockpit federation pull`; `listen run` never pulled, so a claim another persona pushed never
  reached a waiting listener and no rule fired (with `dir` sources, read in place, it did). `Listen` now pulls
  every pullable source before its first pass and then at most every `ListenRequest.PullEvery` (Go `0`: 30 s;
  negative: never; `listen run --pull-every DURATION|off`). A failed pull does not stop the listener: the pass
  reads what the cache holds and says why in `pullError`. One pull ends within 20 s and the listener's git never
  prompts (prompts off; ssh in batch mode unless an ssh command is configured, which is kept as it is), so a stalled
  remote or a password prompt fails the pull, not the passes. The sources a pull moved are in `pulled` (both
  additive in the pass's JSON line; `listen run` also writes a line to stderr). Pulling is a Go API now,
  `cockpit.PullSources` / `Cockpit.PullSources`, which `federation pull`, `sync` and the listener call; a source
  that fails no longer keeps the sources after it from being pulled (the error still names it, exit 1)
  (SPEC §9.8, SPEC §12.7).

## v0.5.23 — 2026-12-08

Brings the workbench work since v0.5.22 to the windows (MH 08.12.): no Lanes view and no surfaces file (#424),
side-bar trees that re-read in an open window (#428), a push block (#432-#434), Home's decisions waiting
and answers to your requests (#436, #438), opening a claim by id (#439) and the Claim page's signed files
(#441, #443, #445). In the cockpit: `say` records per claim what it kept and `ask kept` reads it (#442,
#444), and flush.log names every flush (#421). kton v0.5.4, ktonpkg v0.11.0, unchanged. Reviewed by
kton-review.

### Migrating from v0.5.22

- **Workbench settings:** `kton.surfaces.file` and `kton.surfaces.folderPattern` are gone; the surface switch
  is hidden until the session module's control tree can be read through the cockpit.
- **Keep records:** a say from this version on writes `.kton/kept/<hh>/<hex>.json` (committed with the claim;
  files git tracks only) and `.kton/local/kept/` (every file). Claims signed earlier have none: `ask kept`
  answers `record: none` and the Claim page shows what it showed before. `kept` is now a reserved name under
  `.kton/`.
- **Narrowed views (#430)** still need ktonpkg #16's tag in the cockpit; until then a package whose entry says
  `narrow` is refused.


### Added

- **Keep records and `ask kept`** (ui-shell 45490f23 (B11, W8)). A say (and a batch) records per claim what it kept:
  `.kton/local/kept/<hh>/<hex>.json` with every file, and `.kton/kept/<hh>/<hex>.json`, committed and pushed with
  the claim, with only the files git tracks (an untracked file's name is never shared). Written once, also with
  `claims.keep` off (every file `where: no`). `cockpit ask kept <claim-id>` (Go `Ask` query `kept`, `cockpit_ask`,
  serve's `ask`) reads this checkout's record, else the shared one, and says per file whether the working copy is
  `same`, `changed` or `gone`, whether the signed bytes are `here`, and whether the claim `signed` the hash
  (SPEC §8, §9.12).

### Workbench (extension/)

- **No Lanes view, no surfaces file** (#424; MH 07.12.: no kw in the workbench). The surface switch waits until the
  session module's control tree can be read through the cockpit (planned: `cockpit session tree --json`): until
  then the switch is hidden and the inbox shows every area. `kton.surfaces.file` and `kton.surfaces.folderPattern`
  are gone: a setting that names them does nothing.
- **A filter block takes typed text** (#423): `input: "text"` feeds the typed value to a query variable (W9's ask
  form).
- **An open query-sourced side-bar tree and its badge re-read** (#428) on timed ticks without events, on events
  without graphs, and on focus.
- **Commands the shell may kill run in their own process group** (#429), so a timeout leaves no orphans.
- **Opt-in narrowed views** (#430): an entry whose scopes say `narrow` asks for its scopes only, and its read set
  follows the claim graphs of its answers. It needs ktonpkg #16 (`scopes.narrow`) in the cockpit, which comes with
  that ktonpkg's tag. Until then a package whose entry says `narrow` is refused (unknown field), so package
  authors wait for that cockpit release.
- **Wording** (#427): an admitted package's other installed versions read "N other versions installed, not
  admitted" (one: "another version installed, not admitted").
- **A push block** (#432, #433, #434): a branch's commits not yet on `origin/<branch>`, each with its signed review,
  and one push act, enabled only when every commit has a review and checked again when the push starts. A
  missing origin, an unfetched `origin/<branch>` or a branch never pushed is said, never guessed. The block
  re-reads on each tick and after any push, and its header names the block. In general, a host now answers an
  intent before its side effects re-plan, so a refusal ("Not pushed: …") is always shown.
- **Home waits for the person** (#436, #438): decisions waiting are oldest first, each with its age and signer;
  an optional `decider` column in the proposals query shows a proposal only to the person it names (the agent
  key never matches). A new "Answers to your requests" keeps an answer until a signed claim says it was acted
  on (Noted), with an `announces` from whichever package offers one that can answer.
- **Open a claim by id** (#439, #440): any claim this window can read, from 8 hex digits, `sha256:<hex>` or
  its IRI, opens as a read-only Claim page.
- **The Claim page's Signed files** (#441, #445): each file the claim signed opens in the version that was
  signed, from the kept copy and checked against its hash, never from the working copy. For a claim said with
  this cockpit, the rows take their path and "changed since" from its keep record (`ask kept`, above; only
  files the claim signed), not only for files the window signed; for other claims, and with an older cockpit,
  the page is as before.
- **Claim page fixes** (#443, #437): no sideways scroll at narrow widths, untitled references read "<template>
  by <signer>", a file subject shows only under Signed files, a withdrawal shows once; muted text is muted in
  Light Modern too; a signing dialog says why it holds back a re-plan.

### Fixed

- **flush.log names every flush, and a waiter says when another flushed first** (cockpit-runtime e06d9c27). On
  ai1 a waiter logged "nothing flushed: the write-ahead log is 0 bytes" while the store was seen at ~700 MB. A
  waiter starts only when a build leaves the log above the threshold (1.5 GB at 6g), so the log had been
  flushed during its wait, by a start or another build's restart, and had refilled before the next sample;
  only waiters wrote to flush.log, so nothing said so. Every flush of the store at a start (a start, a
  build's restart, a waiter's own) now adds a line `flush at start (pid N): flushed X GB … in S s`, and a
  waiter that finds the log gone says `flushed meanwhile by a start or a build (X GB when the wait began)`.
  The "waited 30 s" was not a short idleAfter: idleAfter counts from the last request's end, and the
  waiter stops as soon as the log is below the threshold. A flush at start that fails says so there too.

## v0.5.22 — 2026-12-07

Brings the plain git backend (ADR-027, MH 07.12.; #418 the decision, #420 the build): git mode binds a checkout of
any remote as given (Bitbucket, a bare repository, GitHub alike), commits and pushes its own branch, and federation
sources name a remote and a branch, so branches of one repository (persona branches) federate each other with one
fetch. GitHub is a host on top: the `{"owner", "name"}` shorthand, raw permalinks and the token, which now goes
only to github.com itself. Also: a federation source's loaded files come along (#413, on by default), and an
identity fact's `why` names files without their directories (#415); the workbench shows the identity it
speaks as (#417; below). kton v0.5.4, ktonpkg v0.11.0, unchanged.
Reviewed by kton-review.

### Workbench (extension/)

The workbench VSIX attached to this release carries version 0.5.22.

- **The window says who it speaks as, and whether that was verified** (#417): it asks the identity verb (#410) for
  each key, only when the cockpit lists it, and shows one of three states in the status bar and the architecture
  view's head: `as <name> · <tier>` (verified), `as <name> · not verified` in the warning tone (with
  `· agent key not verified` when only the agent key fails), or `as <name> · not checked` (the verb is off, the
  cockpit is older, or the ask failed). The tooltip has one line per key, without file paths. Without the verb
  the status item now reads `as <name> · not checked` instead of the earlier key line; test mode keeps its own
  item.
- **Home lists a package that is not admitted once per name** (#416), with its number of installed versions;
  versions installed next to an admitted one no longer give "Element with id na:<name> is already registered".
- **workgroup@3** (#419, recorder packages): the Sessions tree from the session module only (Start, Stop,
  Attach); @2's lanes tree over an outside session tool and its status text are gone. @2 is marked superseded,
  not removed; `host-config.sh` takes only `<session home> <cockpit-session>`.

### Migrating from v0.5.21

- **Repository block:** existing `{"owner", "name"}` configurations bind as before through the GitHub host. A new
  checkout on another remote takes `{"remote": "<origin as given>", "branch": "<optional>"}` (`cockpit init`
  writes it for a non-GitHub origin); never both forms.
- **Changed behaviour:** `cockpit sync` merges origin's branch of the checked-out branch's name (git pull merged
  the configured upstream); a detached HEAD is refused for commit and push, in the shorthand too; every
  `remote.origin.url` entry must name the configured remote, the first being the one fetched; a remote that only
  mentions github.com (a mirror, a lookalike host) is not GitHub, so it gets no token and no raw permalinks.
- **Federation sources:** `{"name", "remote", "branch"}` is the new form; `{"kind": "git", "url"}` still reads. A
  per-source clone left in the source cache is replaced on first read (one fetch).
- **Loads of a source (#413):** a source's loaded files are read from its `.kton/loaded.json`, which is shared
  from this version on: files a source loaded with an earlier version are shared only after its next
  `cockpit load` (or `load --drop`) there. `federation.sources[].loads: false` turns it off per source.

### Added

- **A plain git backend for any remote; GitHub is an extension on top of it** (MH 07.12. a50f0e51, ADR-027).
  `cockpit/backend/git` is mode `git` (the default): `"repo": {"remote": "<origin as given>", "branch": "<optional>"}`
  binds a checkout of any remote: a bare repository, a `file://` URL or a path, Bitbucket, GitHub. The guard
  compares origin's URL and every push URL, as the repository writes them (before `url.insteadOf`), with `remote`
  (host and path; transport, user and password ignored)
  and, with `branch` set, the checked-out branch. Persist commits and pushes the checkout's own branch with git's
  own credentials. A detached HEAD is refused. Locators are `git+<remote URL>@<commit>#<path>` (SPDX VCS form),
  and the backend fetches them back from a cached bare clone. `cockpit init` writes `{"remote": …}` for a
  non-GitHub origin. `cockpit/backend/github` is now a host of the git backend: the `{"owner", "name"}` shorthand,
  raw.githubusercontent.com permalinks and their fetch, and the `GITHUB_TOKEN`/`GH_TOKEN` push header, which is now
  sent only when every push URL is on github.com. Existing configurations keep binding and reading as before, with two changes in behaviour (kton-review P1 on
  #420): `cockpit sync` now merges origin's branch of the checked-out branch's name (git pull used to merge the
  configured upstream), and a checkout on a detached HEAD is refused for commit and push in the owner/name
  shorthand too. A remote that merely mentions github.com (a mirror, a lookalike host) is no longer GitHub, and
  every `remote.origin.url` entry must name the configured remote. SPEC §5.2, SPEC §5.4.
- **A federation source names a remote and a branch** (ADR-027): `{"name": "b", "remote": "<remote>", "branch":
  "persona/b"}` (`kind` implied; `{"kind": "git", "url"}` still reads). Sources on branches of one remote share one
  bare repository in the source cache and one fetch per read or `federation pull`; each is read in place from a
  detached worktree at its branch. `cockpit federation add <name> <remote> --branch <b>` writes one. A per-source
  clone left in the cache from earlier versions is replaced on first read. SPEC §9.8.

### Fixed

- **The GitHub fetch fallback finds a commit on another branch made after its clone** (kton-review R2 on #418): the
  bare clone had no fetch refspec, so a fetch brought only the remote's HEAD.

- **A federation source's loaded files come along** (comms cad061ea, MH 07.12.; ADR-017 amended, section 6).
  `cockpit federation add b <B>` brought B's records and claims but none of the files B had loaded with
  `cockpit load`: a query from A answered nothing from them. A side effect of ADR-017's same-day amendment of
  20.11. (`8bb4ddce`), which dropped the accepted per-source switch along with the foton's media-type declaration.
  Now a reader reads each source's load list as the source is here (a `dir` source in place, a `git` source's clone
  as last pulled), reads each file from the source, checks it against its hash and under the reader's own limits
  (`maxBytes`, `maxTriples` over all its catalogues), and loads it into a catalogue it keeps for that source: its
  queries, query runs and `load --list` read it as they read their own loads. A file that is gone or changed is
  not loaded, and is counted and named with the source. What the source drops leaves at the reader's next query;
  a source removed, or set to `"loads": false` (`federation.sources[].loads`, on by default), takes its graphs
  with it. Nothing about it is trusted: the producer is still only a foton the tiers verify. **The load list
  moves to `.kton/loaded.json` and is shared** (a load and a drop commit and push it in git mode; ADR-016
  amended); `.kton/local/loaded.json` is read while there is no shared list and removed when it is written: a repository
  that loaded before shares its list at its next `cockpit load` or `--drop` (loading an already loaded file again
  is enough; it changes nothing in the index).
  SPEC §9.8, SPEC §9.9, SPEC §12.6, SPEC §13.
- **An identity fact's `why` names files without their directories** (kton-review on ui-shell's #414). A key is
  named by its file name, a tier file relative to the repository; the paths stay in `path`, the `.pub`'s path and
  the tier file's. A window shows `why` in a tooltip, where ui-design's architecture view allows no file paths.
  SPEC §12.8.

## v0.5.21 — 2026-12-07

Brings the identity verb, `cockpit identity` (architecture view G5; #410, off until `verbs.identity: true`), so the
workbench can show who a window speaks as and whether that was verified. Also: `ask` and `index status` warn
when this checkout's own key is in no trust tier (#405); `install` refuses a package whose `requires` are not met
(#406); an idle index gives its write-ahead log and memory back about a minute after its last ask (#397); release
assets (versioned binaries, the workbench VSIX with the release's version, `SHA256SUMS`) are built and attached
by CI (#400, #401); and the test kton-review's R5 asked for: every package query gives the same rows over the
whole view, the scope graphs and a narrowed ask (#407). The recorder's workgroup@2 package changes come from
cockpit-runtime (#399, #403). The workbench extension (its VSIX is attached to this release with version 0.5.21)
shows the own-key warning, picks a tree row's actions from one menu and judges a refused say the same on both
transports (#395, #404, #408, #409; below). kton v0.5.4, ktonpkg v0.11.0, unchanged. Reviewed by kton-review.

### Migrating from v0.5.20

- **Datasets kept by v0.5.19 or earlier** have no claim-graph names (#386, `datasetcache.go`), so the first ask
  per configuration after upgrading from v0.5.19 reads them in once. Views and the index daemon are reused.
- **Identity:** `cockpit identity` is off until `verbs.identity: true` in `cockpit.config.json`; a window that
  finds no `identity` method or feature shows the identity as not checked.
- **Install:** a package whose declared `requires` are not installed at the required label is now refused
  (`package.requires`, exit 2); install the required packages first.
- **Index:** an `ask` that leaves a write-ahead log above the flush threshold flushes it once the index is idle,
  without waiting: from the command line through a detached `cockpit index flush`, in `mcp`, `serve` and
  `listen run` in a goroutine; it exits after its flush, after an hour, or when the index is gone, and logs to `flush.log` in
  the index directory.

### Workbench (extension/)

- **The command line keeps the cockpit's feature list** (#395), so a `say` refused by a build without a release
  tag reads the same ("Not signed") over the command line as over `serve`.
- **Host sources and tree rows** (#408): a host source that no package maps is not shown; a tree row's actions
  open from one "Actions…" pick that shows the command line, with a confirm whose first choice is Cancel; "Done"
  stays 8 s across re-renders.
- **The own-key warning** (#409): when an ask's answer carries `warnings` (#405), the window shows one status-bar
  line and one line atop the view.
- **Tests** (#404): the end-to-end suite runs the host-action and tree checks by default, and a hanging test fails
  after 5 s.

### Added

- **The identity verb** (MH 25.11. 8a2c8f53, 07.12. c05dcf83; architecture view G5). `cockpit identity [--as NAME]
  [--json]`, the MCP tool `cockpit_identity`, serve's `identity` and the Go API `Cockpit.Identity` answer who this
  checkout signs as, or a key of its keyring: the name, the trust tier, both keys (claims and fotons: key id, path,
  the `.pub` beside it, whether encrypted, the tier file holding it and the name it gives) and the facts `key`,
  `public`, `tier`, `name`, `configured` and `one-tier` (a fixed set of words), each checked on every call, with
  `verified` and, for each fact that does not hold, a `why` that says what to do (the command line exits 3 then). The first verb after the three (ADR-009): off
  unless `verbs.identity` is `true` in `cockpit.config.json`; reads only, no passphrase. `say --as` and `doctor
  --json` check a key by the same function (`cockpit.CheckKey`); `version --json` lists the feature `identity`.
  SPEC §12.8.

- **Release assets** (ui-shell 356d73aa): when a release is published, `.github/workflows/release.yml` builds
  `cockpit-<os>-<arch>` for linux, darwin (amd64, arm64) and windows (amd64) with the release's version stamped
  (so `cockpit version` says the tag, not `(devel)`) and the workbench `kton-workbench.vsix` after its unit tests,
  and attaches them with `SHA256SUMS`. `workflow_dispatch` with a tag rebuilds them for an existing release. The VSIX carries the
  release's version (`npm version` from the tag), so two releases' VSIX files say which is which. The binaries are built
  outside the checkout and the job fails if one says `vcs.modified=true` or `+dirty`: v0.5.20's first assets had
  four binaries stamped "(uncommitted changes)" because `dist/` sat in the tree (kton-review, post-merge on #400).

- **A warning when this checkout's own key is in no trust tier** (userinterface f65774e5). A clone that trusted
  only another lane's keys got 0 rows from `ask` and no word why: its own claims verified into no tier, so every
  answer left them out. Now every `ask` answer carries `warnings` naming each own key (claims, fotons) that no tier
  holds, printed on stderr by the command line; `index status` (text and `--json`) says the same. `doctor` already
  named it as a step the verbs need (exit 3). A warning: nothing is refused. SPEC §9.1.
- **Install checks a package's `requires`** (cockpit-verticleformat f66e37b8). A revision that declares the
  packages it needs (`requires.json`, ktonpkg v0.10.0) was installed whether or not they were here; `requires`
  only showed in `ui list` (#254). Now install refuses it as `package.requires`, naming every requirement that
  is not met (not installed, installed at another revision, or sealed at another head), and writes nothing;
  installed first, the required package lets it install. SPEC §6.

### Fixed

- **An idle index gives its write-ahead log and memory back** (cockpit-runtime 5206edf7). Since #365 the flush
  ran only before the next build, so an index that built once and went idle kept the build's log and the daemon's
  memory until a restart (ai1: ~450 MB of log, 736 MiB-1.02 GiB per daemon, 72 % of a 1g limit, nothing running).
  Now a build that leaves the log above the threshold starts a waiter without waiting for it (`cockpit index flush`,
  detached, for a command line ask; a goroutine in `mcp`, `serve`, `listen run`), which restarts the daemon flushed
  once nothing is in flight, nothing was asked for a minute and no build runs, and says so in `flush.log` in the
  index directory. Every request to the daemon holds `busy.lock` there, shared, while it is in flight. SPEC §12.4.
  (Merged after v0.5.20 was tagged, so not in it.)

## v0.5.20 — 2026-12-04

The first release after the freeze of 01.12. (lifted by MH 04.12.). It brings kton-cockpit's part of the
workbench MVP: `ui list --json` carries a package's host sources, host uses, host acts and side-bar/tree options
from ktonpkg v0.11.0 (#377), and a plain `ask sparql` can be narrowed to a view's scopes by `graphs`, so a
scoped workbench view is re-asked only when one of its own graphs moves (#386); the extension's workbench gains
host and terminal actions (#390) and host sources in side-bar trees (#394). The persona windows and ui-dryrun's
parity run can use this released cockpit. The
listener (ADR-026) gains a workflow's result claim (amendment A2, MH 03.12.; #368, #369), `listen run --as` for an
agent key (#384), `listen rules` naming an action (#364), and a kton-neutral template package `listen@1` with
`examples/13-listen` (#366). Ask: a cold index read no longer waits for the daemon's write-ahead-log flush, back at
v0.5.15 times on ai1 (spec-lines 147 → 78 s, persona mh 276 → 149 s; #365, #374, #375), and "patch the view" is
30–55 % cheaper (first ask in a normal round 1.63–2.52 → 1.15–1.92 s on ai1; #371, #373). Say: a batch no longer
pays the history once per claim (+29.8 → +0.55 s per 1,000 claims; #362); a single say still grows with history
(about 0.3–0.5 s per 1,000 claims of its scope, kernel admission, `docs/growth-findings.md`, #379). `scope seed`
prints usage on `--help`, refuses a flag-like name and takes `--as` (#372). kton v0.5.4 (#392), and the cockpit's own copies of kernel
functions give way to kton's, with the MCP server's held union refreshing instead of reopening (#393; refactor
step 4 done). ktonpkg v0.11.0. Reviewed by kton-review.

### Migrating from v0.5.19

- **kton v0.5.4** (was v0.5.3): the kernel side of a `say` is about a third cheaper at 10k claims of history, and
  a whole-store `Open` keeps a snapshot in the user cache directory (`KTON_NO_CACHE=1` turns it off).
- **ktonpkg v0.11.0** (was v0.10.2): its `scope seal` refuses a head that is already sealed (a builder treats it as
  done), claims are written in batches, and a verified chain is cached by scope file and keys
  (`KTONPKG_CHAIN_CACHE`, a directory or `off`).
- **Index:** store schema 3 and view version 13 are unchanged, so a v0.5.19 daemon and its views are used as they
  are. The write-ahead-log flush now runs before a build writes, and only for the log the ask found; its
  threshold grows with `index.memory` above the 2g default (1 GiB at 4g, 1.5 GiB at 6g). A view of today's
  35k-record size needs `index.memory` above 2g (it did in v0.5.15 too).
- **Listener:** a workflow may declare its result in `content/listen-result.json`; `listen-ran` gains the optional
  fields `result` and `result-note` (`listen@1` revision 2). `listen run --as NAME` takes a plain keyring key: it
  opens the key before the first pass and refuses an encrypted one (`identity.locked`), because `listen run`
  takes no passphrase.
- **CLI:** `--help`/`-h` anywhere after a command, up to `--`, prints its usage and runs nothing (free text of
  exactly `-h` is no longer passed on). A scope name starting with `-` is refused (`scope.name`).

### Added

- **`ui list --json` carries a package's host sources, and its host uses, host acts and side-bar options
  (workbench MVP, MH 03.12.; ui-shell 57405acb).** Each package a frontend may use lists `hostSources`
  (`ui/host/<id>.json`, ktonpkg `Revision.HostSources`): `[{id, format, columns?, read?}]`, as ktonpkg reads
  them. A composition's `options` (`place: sidebar`, `tree`), a use's `source: {host}` and an act with
  `intent: host` (`id`, `kind`, `holes`, `confirm`, `when`) are passed through in `compositions` unchanged.
  The cockpit runs nothing for them: the command lines are the window's own (`.kton/local/host.json`, read by
  the shell only). ktonpkg moves to v0.11.0, which brings them (also its scope invocation, a seal that refuses an
  already sealed head, batched claim writes and the verified-chain cache, `KTONPKG_CHAIN_CACHE`). SPEC §6; `TestUIList_PassesHostSourcesAndHostActsThrough`.
- **A plain `ask sparql` narrowed by `graphs`** (`--graph`; ui-shell 8737c129, kton-review on #385). The field a query
  run already took (ADR-020 section 1) now narrows a plain query of the claims dataset too, with the same meaning:
  scopes by configured name or seed, loaded files by hash, never an index graph's name. The query reads the steps,
  the unscoped claims and the claims of the scopes named, and only their graphs are named graphs; a claim of another
  scope is in no row, and a triple two named scopes share counts once, as in the whole view (their side graphs are
  listed as one graph written for the query and dropped after it; kton-review F1). The answer names what it was narrowed to (`sparql.graphs`) and exactly the claim graphs it
  read, each with its index name (`claimGraphs[].graph`), so a workbench view that declares its scopes re-asks only
  when an `indexMoved` names one of them, the record graph or one of its scopes (SPEC §9.9, SPEC §12.5), not on a claim
  in another scope. An unknown name is refused (`argument`); through the index so is a seed neither configured nor
  held by the view. Without the index it runs in a container over the narrowed union, as a query run does, and is
  not recorded; a query run's answer names its narrowing too. `graphs` on a plain `nanopub` query is refused.
  serve's `ask` takes it as the Go API does.
- **`cockpit listen run --as NAME`** (cockpit-runtime e5cf1f64): the listener signs its `listen-ran` and result
  claims with that keyring key, as `say --as` does, and opens it before its first pass: a name it cannot sign as
  is refused `identity.as`, an encrypted key `identity.locked` (`listen run` takes no passphrase; use a plain
  agent key).
  Without it they are signed by the checkout's identity, which in a person's checkout said the person acted.
- **listen@1, a kton-neutral package with the listener's two templates, and `examples/13-listen`**
  (cockpit-runtime 962b1a4b, kton-review P1 on #363). The listener brings no templates (ADR-026, SPEC §12.7);
  until now the only package that brought `listen-rule` and `listen-ran` was cockpit-runtime's workgroup@1,
  under predicates that are not kton's. listen@1 brings both under `https://kton.dev/v/listen/listen-rule` and
  `https://kton.dev/v/listen/listen-ran`, with the fields the listener reads, A1's included (`listen-ran`
  takes either target and declares `action` and `joined`, states `succeeded`, `queued`, `failed`). It is
  shipped built and sealed in `examples/13-listen/listen@1/` (package
  `sha256:09d72a545103e3958182a1e9024136f9dc7e23dd660bc232bf2d1e8bc15cc9de`, revision 1
  `sha256:5d73fe1d2911c1afa14e6a901a1bb7a713766ff52832ee09ba764d1a75174466`), from the sources in
  `examples/13-listen/listen/templates/`. The example installs and allows it, says a rule, says a matching
  claim, runs one `listen run --once` (the workflow's step in a pinned image, so it needs docker) and checks
  the `listen-ran` link; `TestListen_TheShippedListenPackageServesBothKinds` installs the shipped package and
  follows a workflow rule and an action rule with it. The cockpit itself still brings no template, and any
  package may bring its own.

- **A workflow's result, said by the listener (ADR-026 amendment A2, MH 03.12., asked by qualification).** An
  installed workflow may declare a result in its package's member `content/listen-result.json`:
  `{"template": "<template>", "output": "<file of its last step>"}`. After a run that succeeded, the listener reads
  that output (as its step recorded it) as one JSON object of field values and says one claim of the template about
  the claim that started the run, through `Say`; its `listen-ran` names it (`result`), or says why there is none
  (`result-note`: output missing or changed, the say refused). A failed run says no result. A rule may fire on a
  result (a wake to the requester, another workflow); a rule on its own workflow's result does not count and
  `listen rules` says why. `workflow show` prints the declaration. Go: `workflowmod.Result`, `WorkflowResult`,
  `ResultOf`; the pass's `Ran.Result` / `Ran.ResultError`. SPEC §12.7. listen@1 gains revision 2
  (`sha256:7fd6fd989c6cf9ed1aabf25f19c83e51478996fa2280d3e2e4522afdebd73330`): `listen-ran` declares `result` and
  `result-note`; `examples/13-listen`'s greet declares a result and the example checks it.

### Fixed

- **`cockpit scope seed --help` prints usage instead of signing a scope named `--help`** (userinterface
  da39fdd8). `--help`/`-h` anywhere after a command, up to `--`, prints its usage and runs nothing; a scope
  name starting with `-` is refused (`scope.name`), in the Go API too.
- **`scope seed --as <key>` and the signing key in its answer** (userinterface d7df2da7): seed signs with a
  keyring key like `say --as`, and prints `signed by <key> (keyid …)`; `ScopeSeedResult` gains `key` and
  `keyId`.
- **`cockpit listen rules` names the action a rule calls** (cockpit-runtime, workgroup@1 walkthrough): a rule that
  names a module action (ADR-026 A1) printed as `run , hole …`, with the empty workflow name; it now reads
  `call <module>.<name>, hole … <- …`. A workflow rule reads as before; `--json` is unchanged.

### Changed

- **Kernel asks now come from kton v0.5.4; the held union refreshes (standing goal step 4, kton 4d08fda7).**
  The cockpit's copies of kernel logic are gone: a publish of work the registry already holds co-signs through
  plankton's `Registry.CoSign`; a pinned query run and `cockpit reproduce` read the pinned dataset through the
  kernels' `OpenUnionKeep` in place, with no filtered copy of the registries under `.kton/local/tmp`;
  `keygen` writes each keypair with plankton's `keys.Generate` (no trailing newline in the key files any more;
  an orphaned `.pub` without its `.key` is refused, not overwritten); the query projection names the kernel's
  terms (`nk:scope`, `prev`, `genesis`, `parent`, `replaces`, `position`, `Scope`) from `kton.dev/plankton/vocab`;
  a container's view takes claim positions from nekton's `ChainPositions`; the feed relies on the kernels'
  `Records` in sequence order. The memory index (MCP server, a held `cockpit.Open`) brings its held union up
  to date with nekton's `Registry.Refresh` when only the nekton registries moved (a say, a pull that
  appended) instead of opening every registry again; a plankton registry that moved, a nekton registry that
  appeared or went away, or a rewritten store (`ErrNeedsReopen`) opens it again as before, and an answer reads
  the held union under its read lock. A refreshed union answers `kept: false`. Answers are unchanged.

- **kton v0.5.4** (kton.dev/plankton, nekton and kton; root and recorder modules), released 04.12. after the
  freeze. It brings the kernel side of a `say` (#338–#340: about a third less per call at 10k claims of history),
  `Registry.Refresh`, the Open snapshot, and the kernel asks 1–4b; the cockpit's own copies of those give way in
  a following PR.

- **A cheaper "patch the view"** (MH 03.12., ask speed fix (a); PLAN findings 32-35). Profiled with the new
  `TestScale_PatchProfile` (30 lanes, each reading every other, a request hook naming each daemon request's call
  site), a patch spent most of its time on two SELECTs per moved registry, sent one after the other (1800 of 2612
  requests in a round, 7.0 of 13.3 s summed over the readers), and on its one update, whose cost was its number of
  statements: four per listed scope and one per moved registry and graph hash. Now what every moved registry brought
  is read in one request (one more for the claims a kernel settled); the union and the mark are edited with one
  statement per kind of change, the graphs named in `VALUES`; a scope graph adopted in place of another writes into
  the union only what its predecessor did not hold instead of the whole graph again; the listings, reader graph and
  graph hashes come from the mark the patch reads anyway; reads that do not depend on each other go out together;
  and a seed from the predecessor lists the store's graph names once instead of twice. Answers are unchanged: the
  patched view still equals a full build (`TestOxigraph_APatchedViewIsAFullBuild` and
  `TestOxigraph_AViewAfterASourceLeftIsAFullBuild` over seeds 1-200), and
  `TestOxigraph_APatchReadsWhatEveryMovedRegistryBrought` (one, two and 200 registries per request) and three more
  steps of `TestOxigraph_AnIncrementalUnionIsTheUnionOfItsGraphs` fail if the cheaper path drops a change
  (SPEC §12.4). Locally a round's patch requests went from 13.3 to 3.6 s summed over the readers (2612 -> 572 requests),
  the join round's from 30.5 to 10.1 s. lanes-scale u6x15 (join, restart), main 2a9da20 -> this, "patch the view"
  median (p95) s: ai1 rounds 2-3 1.14-1.88 -> 0.56-1.30, join 4.82 (14.66) -> 3.51 (14.08), after the restart
  2.19 -> 0.92; PC rounds 2-3 0.94-1.25 -> 0.51-0.73, join 3.61 -> 2.50. First ask median: ai1 rounds 2-3 1.63-2.52
  -> 1.15-1.92 s, join 6.15 -> 4.97 s; PC 1.80-2.05 -> 1.31-1.63 s, join 5.84 -> 4.43 s. The p95 tails are flush
  restarts (finding 26) and the join round's seed and update, which still copy and rewrite in proportion to the view.

- **A cold index read no longer waits for the daemon's write-ahead-log flush** (cockpit-runtime df51959f). Since
  #346 the sweep after every build restarted the daemon with `optimize` once its log passed 512 MiB, and a cold build
  always writes more than that (0.7-3.1 GB), so the reader that built waited for the flush of its own writes: the whole
  v0.5.15 -> v0.5.19 cold-read regression on ai1. The build phases themselves are unchanged (same records uploaded,
  same log, the assembling update within a second). Now a build flushes, before it writes, only the log its ask found
  when it opened the index (what the asks before it left), so no ask waits for the flush of what it wrote itself (its
  build, or the graphs a derived index loads again: 1.8 GB for dryrun1-coverage), and a kept view never waits; the
  threshold grows with the daemon's memory limit above the 2g default (1 GiB at 4g, 1.5 GiB at 6g) and is unchanged
  at 2g. `cockpit index sweep` flushes as before (SPEC §12.4). Cold read in a fresh HOME on ai1, today's data,
  v0.5.15 / v0.5.19 / now: kton-coordination lanes 17.3 / 19.3 / 17.3 s; dryrun2-items 30.4 / 41.3 / 25.4 s;
  dryrun2-spec-lines 79.8 / 147.1 / 82.1 s; dryrun2-assign-items (4g) 101.2 / 125.8 / 102.2 s; dryrun1-coverage
  (6g) 110.4 / 133.4 / 112.3 s; the persona window workbench-dryrun1-mh (12 registries) 158.6 / 275.7 / 148.9 s.
  The smaller stores v0.5.19 showed were its flushed log, not store schema 3. dryrun2-assign-items (35k records,
  up 45 % since 01.12.) does not build at 2g with v0.5.15 either: its one assembling update writes ~1.2 GB of log in
  one transaction on top of 1.5 GB; it needs `index.memory` above 2g. The lanes scale run (u6x15, join, restart)
  flushes as often and as long as before (PC 2, ai1 4 flushes of 9-26 s), now paid by the next ask that builds
  instead of the one that crossed the threshold, with the daemon under 1 GB throughout (after the join ai1 762 MiB,
  PC 423 MiB; v0.5.19 627 / 457 MiB).

- **A `say --batch` no longer pays the history once per claim, and a `say` reads its vocabulary and its
  own registry once** (coordination fc81aa89, MH 03.12.). Per call, a say resolved the template set (the
  admitted packages through `packages.Allowed`, with ktonpkg's chain checks) four times and opened this
  repository's whole claim registry twice after storing; a batch resolved the template set once per claim
  and opened the whole own registry once per claim to keep its files. Now one call resolves the template
  set once (on its `binaries.Runner`, which lives for that call only, so a template or package changed
  between two calls is what the next one reads) and opens the own registry once, after the store, for both
  the keeping of every claim's files and the read-back (SPEC §8.9). Refusals and answers are unchanged.
  Measured with the new `TestScale_SayGrowth` (PC, git mode, a package template said into a lane scope, one
  process per call; `go test -tags scale`, `COCKPIT_SAY_SCALE=1`): a batch of 200 at 200 / 1,000 / 5,000 claims of history took
  17.7 / 41.0 / 160.7 s and now takes 0.41 / 0.77 / 2.68 s (11.3 s at 20,000): +29.8 s per 1,000 claims of
  history before, +0.55 s after, so a batch costs one say plus ~2 ms a claim. One say with the history in
  its own scope: 0.28 / 0.83 / 3.50 s before, 0.21 / 0.61 / 2.59 s after (10.5 s at 20,000; +0.67 → +0.52 s
  per 1,000). With the history in an earlier scope (scope rotation): 0.25 / 0.68 / 1.74 s before, 0.20 /
  0.36 / 1.04 s after (3.3 s at 20,000; +0.31 → +0.16 s per 1,000). What still grows per call is the
  kernel's: `ScopeHeads` and the write registry each settle the whole scope file (3.6 s and 2.9 s at
  20,000 claims in one scope), the read-back opens the whole own registry, and git hashes the grown files;
  not re-verifying what was verified is asked of kton and ktonpkg (coordination 262604f4).

## v0.5.19 — 2026-12-03

A performance release (MH, 03.12., the third exception to the release freeze), measured by MH's company test T4
(23 people, 128 sessions, PC + ai1, `experiments/lanes-scale --profile profiles/T4-company-23.json`) on main
64c71c4 against main 5348b06: the cold first round 259 → 100 s (PC) and 116 → 45 s (ai1), its slowest ask 110 → 50 s
and 62 → 37 s, and its index errors on ai1 3 → 0; steady rounds unchanged (11–26 s), no ask errors. The lanes scale
test on main 71f2561: waiting on registry locks p95 ≤ 0.3 s in every round (was up to 17 s on ai1, 65 s on the PC),
ai1's cold round 1 15.3 → 2.4 s, its join round 16.4 → 7.7 s. Readers no longer queue behind one another on the
registries and a new key no longer reads a registry from 0 (#355, #357); the index daemon's memory is flushed back
when its write-ahead log passes 512 MiB (#346, #351: 1.97 GB → 391 MiB after a join on ai1), and an ask no longer
fails while that flush restarts the daemon (#356). Added: a listener that runs an installed workflow or a module's
action on a matching claim (ADR-026 with amendment A1, accepted by MH; #349, #350, #352, #353), `COCKPIT_TRACE` for
`ask` (#348). Fixed: a scope graph replaced into from other scopes (#354) and `ask feed` paging (#352). The
recorder's own module gains a session module (cockpit-runtime #358, #359), linked only in `recorder/cmd/cockpit`. Not
solved: the join round's "patch the view" tail and the PC's cold-round p95 (49 s in T4). kton v0.5.3. Reviewed by
kton-review.

### Migrating from v0.5.18

- **Every registry is read into the index from 0 once** on the first query after the upgrade: a registry's mark now
  carries `urn:kton:digested`, and one without it has its attestation digests written again (#357). The store
  schema (3) and the view version (13) are unchanged, so a daemon v0.5.18 started is used as it is; no
  `cockpit index stop` is needed. On ai1 the first round after the install costs that read once.
- **The listener is off until configured.** It needs `listen.rules` (scopes) and an installed, allowed package
  that brings the templates `listen-rule` and `listen-ran`; a rule naming an action needs that action's module in
  `claims.allowedModules`.

### Added

- **A listen-rule may run a module's action** (ADR-026 amendment A1, accepted by MH 03.12.).
  `module.Module.Actions` registers `module.RuleAction`s; a rule names exactly one of `workflow` or `action`
  (`<module>.<name>`), and an action counts only when its module is linked and in `claims.allowedModules`. The
  call has the rule's origin in the jobs journal (kind `action`), runs once per rule and claim, is not retried
  when it fails, may answer `queued` (delivered later by the module), and ends with a `listen-ran` about the
  triggering claim naming the action, the state and what the call joined. A session module's wake is the first
  intended user (cockpit-runtime). Go: `module.RuleAction`, `module.ActionInput`, `module.ActionResult`,
  `module.LookupAction`.
- **A listener: a claim runs an installed workflow** (MH, 03.12.; ADR-026, SPEC §12.7). The optional module
  `listen` (linked in `cockpit/defaults`, off until `listen.rules` names scopes) follows the feed and, when a
  trusted claim matches a rule, runs the rule's installed workflow as `workflow run` does, with one hole filled
  from the claim: its id, its `about`, or a field. A rule is a signed claim of the template `listen-rule` in a
  `listen.rules` scope, read with the reader's trust; a rule no trusted key signed does nothing. The module brings
  no template (MH, 03.12.): an installed, allowed package brings `listen-rule` and `listen-ran`, under its own
  predicates; without one there are no rules, and `listen rules` and each pass say why (`note`). Each rule runs once per claim (the jobs journal's origin), a failed
  run is not retried, and a run that recorded a step ends with one signed `listen-ran` claim linking its last step
  to the rule and the claim (a `listen-ran` itself never runs anything). `cockpit listen run [--since CURSOR]
  [--interval D] [--once]` starts at the beginning unless `--since` says otherwise (MH, 03.12.), so a claim said
  before the listener started runs too, once: what the jobs journal holds is counted (`ranBefore`), not run again,
  and a rule said later applies from the listener's start as well. It prints one JSON line per pass with the
  cursor to resume from; `cockpit listen rules` (and serve's `listen/rules`) lists the rules in force
  and why others are not. Go: `listenmod.Rules`, `Listener.Pass`, `listenmod.Listen`.
- **`ask feed` names a registry it read from its start** (`reread`, SPEC §9.10): one whose numbering changed
  since the cursor, or a source that joined the federation since, on every page until it is read to its end, so
  a follower can tell old records from new ones. A listener started at a cursor runs nothing from such a
  registry in that pass.

- **`COCKPIT_TRACE=1` traces an `ask`** as it traces a `say` (MH, 03.12.): `trace ask: <phase> <s>s` on stderr for
  opening the configuration, resolving the query, opening the index, the position check (the view's key from a
  stat per source, the kept view, the index's states of the registries), the delta projection with a line
  `· <layer> <source>` per source read (and `· waited for …` when another cockpit held its lock), the counters,
  patching or building the view, the sweep after a build, the engine's query, letting the view go and assembling
  the answer, then the total. Without the variable nothing is printed and nothing is timed. The trace moved to
  `internal/trace`, carried through the context, so the index marks its own phases. For the lanes scale test, to
  choose the next speed fix from where an ask spends its time.

### Fixed

- **A co-signature of a claim that replaces into another scope reaches the replaced claim's `nk:replacedBy`**
  (kton-review on #351: `COCKPIT_PROP_SEED=211594` failed `TestOxigraph_APatchedViewIsAFullBuild` on main). When
  the replaced claim's signer co-signed a replacer from another scope, the replaced claim gained `nk:replacedBy`
  in its scope's graph, the reader's own (ADR-025 Q8), while that graph's identity (heads and attestations of its
  own scope) stayed: the patch refused the view, and the full build it fell back to kept the graph listed under
  that identity, without the `nk:replacedBy`. The identity of a scope graph replaced into from other scopes now
  names their heads and attestation digests too, so such a co-signature moves it (SPEC §12.4).
- **An ask no longer fails when a WAL flush restarts the index daemon under it** (finding 27 of the lanes
  measurement: 1–3 first asks per run failed in the join round with `unexpected EOF`). A query whose answer was cut
  off while it was read, because the restart killed the daemon between its first and last rows, now counts as a
  dropped query: it waits for the restart and is sent again, as a query refused at the connection already was. A
  write dropped by the restart fails only once the restart is done, so the build that is done again from the start
  no longer meets the daemon still away (SPEC §12.4).
- **`ask feed` pages no longer lose records** of a registry that holds scoped and unscoped claims: the kernel
  hands a registry's records in the order it holds them, not by position, and a page that stopped inside it
  kept a position past records still to come. The feed now gives a registry's records in the order of their
  positions (SPEC §9.10).

### Changed

- **Readers no longer queue behind one another on the registries, and a newly trusted key no longer reads a
  registry from 0** (MH 03.12., d43c83f7 (a); findings 21-22 of the lanes measurement: the join round's tail and
  ai1's cold round 1 were lock waits, readers walking the same registries in the same order). A build reads a
  moved registry only if nobody else holds its lock; a held one is left for later, its state asked again once the
  others are done, and waited for only when everything left is held. A key the registry was not attributed under
  reads from the cursor and adds, of the records before it, only the attribution graphs of what the key signed (the
  same graphs, arrivals and attestation digests a read from 0 writes; the records' own quads are not loaded again).
  Local scale test (`TestScale_ConvoyJoin`, 20 readers with their own repositories, 82 registries, docker, one
  machine, two runs): cold round median 7.6 → 3.6 s and 3.1 → 2.1 s, the round in which a key and a registry join
  6.0 → 4.1 s and 3.3 → 1.7 s; 80 registries read from 0 again → 0. SPEC §12.4. A registry's attestation digest (ADR-025 D2.1) now counts each
  attribution graph once: a claim's co-signature is a line of its own in the feed, and a read from 0 that met the
  same claim and key on two lines XORed the graph out again. A registry whose rows were written before that
  (no `urn:kton:digested` mark) is read from 0 once, which writes them again: a read from the cursor only XORs in
  what is new, and since a new key no longer reads from 0, a row that lost a graph would otherwise stay as it is
  and could give two different contents of a scope one identity (kton-review N1 and note on #355).
- **The index daemon's memory is flushed back when its write-ahead log passes 512 MiB** (MH 03.12., finding 17 of
  the lanes measurement). A running Oxigraph never flushes its write-ahead log, and its memory follows the log,
  not the store (1.6-2.0 GB after a join of ~93 lanes; 0.1 GB after a restart). The sweep, after every build
  (whether or not its hourly eviction is due) and on `cockpit index sweep`, now restarts the daemon the cockpit
  started when the log is above 512 MiB: under the daemon lock, the container goes, the image's `optimize` flushes
  the log, and the daemon starts again on the same store, port, image and memory limit. Nothing in the store
  changes. A request the daemon drops meanwhile waits for the restart and is sent once more when it cannot have
  changed the store (it never reached the daemon, or it is a query), so queries in flight are answered (a little
  later); a write dropped after it was sent is not sent again, and the build it was part of is done again from the
  start (kton-review F1). `index sweep` prints the flush and its report gains `flushed`; `daemon.json` records the
  engine that started the daemon. No configuration. SPEC §12.4.

## v0.5.18 — 2026-12-03

A performance release (MH, 03.12.), measured on a build of #342 at 89fd893 (before its reader-graph generations and
#343/#344) by the lanes scale test (93 lanes, 6 rounds, `experiments/lanes-scale/runs/20261203-0240-u6x15-pc2`): the
first `ask` of a normal round 1.4–2.1 s median (3.2–7.2 s on 733a2b6), delivery 120–128 s (170 s), no errors. The
index's scope graphs are shared between the readers of a daemon (ADR-025 D2), a registry or key that joins is a
patch (D3), signer names left the projection (D1), a superseded view goes right away (optimisation 7), and a
federated read uses the kernels' `OpenUnion` in place instead of copying every source. Fixed: `cockpit index
rebuild` while lanes ask no longer leaves the index partial (the ai1 loss of 02.12.). Removed: the index token (MH,
02.12., no security infrastructure). Not solved: the join round's tail, ai1's cold first round and the daemon's
memory after a join (≈1.6–2.0 GB). The store schema moves to 3: the index is rebuilt once (see Migrating). kton
v0.5.3. Reviewed by kton-review.

### Migrating from v0.5.17

- **The index is rebuilt once: store schema 2 → 3** (ADR-025 D2). The first query of this cockpit against a store a
  v0.5.17 or earlier cockpit wrote empties it and reads every registry again (a cache, PRINCIPLES.md principle 6); the
  first round after the upgrade costs that rebuild, not a normal ask. A running daemon an older cockpit started under
  schema 2 is not used (`ErrMismatch`): `cockpit index stop`, and the next query starts it under schema 3. Cockpits
  on one machine upgrade together; there are no two layouts side by side. **On ai1, tell the people who run the lanes'
  daemon and the persona daemons before installing it** (through kton-coordination).

- **A daemon v0.5.17 started is not used** (it runs store schema 2, above). Its next start, after
  `cockpit index stop`, removes the index directory's `token` file and starts it without the mount.
- **Old `union-*` directories** under `<user cache>/kton-cockpit/<repo hash>/` can be deleted; this cockpit no
  longer reads or removes them (only an older cockpit sweeps them, after an hour unread).

### Removed

- **The index token (#308, #319) is removed** (MH 02.12.: no security infrastructure in kton or the cockpit;
  "It is better to have no security at all than to pretend to have security. For secure multi-user setups,
  use improve, or create the fences yourself."). The cockpit writes no `token` file, mounts nothing at
  `/run/kton-index/token`, sets no `KTON_INDEX_TOKEN_FILE`, sends no `Authorization` header to the index
  daemon and no longer probes it without one. `daemon.json` has no `token`/`guarded`, `doctor` has no
  `index unguarded` line, and SPEC §12.4 loses the paragraph.
- **JSON / Go API:** `cockpit index status --json` no longer has `daemon.guarded` (it was an added field);
  `indexmod.IndexDaemon.Guarded`, `oxigraph.TokenFile` and `oxigraph.UnguardedNote` are removed.

### Fixed

- **The feed and a say's union check read the sources only while no pull rewrites them** (kton-review, follow-up
  on #328): `ask feed` and `UnionResolves` open the sources' clones in place, like a union read, and now hold
  the sources shared while they do; a `federation pull` waits for them, and they wait for a pull under way.

- **`cockpit index rebuild` while other queries read the index no longer leaves it partial** (cockpit-runtime
  on ai1, 02.12.: after an index rebuild at 06:10Z while lanes asked, views answered about a fifth of their
  claims, `index registries` showed every cursor complete, and only a second rebuild helped). The rebuild
  emptied the store between a query's write of what a registry holds and its write of the records and the
  registry's position: the registry was then current with nothing held, and every view lacked its claims
  until the next rebuild; a view built over the emptied store was marked and kept the same way. The store now
  carries an epoch that a rebuild replaces in the same update that empties it; a registry's position, what its
  kernel said (resolved, waiting, settled under its arrival counter) and a view's mark are written only while
  the epoch the build began under stands, and a build the store was
  emptied under is done again with its registries read in full. A rebuild still waits for no query; a warm
  query is unchanged, a build reads the epoch twice. `TestOxigraph_ARebuildDuringAReadLosesNothing` fails on
  the previous code (0 of 8 claims for the query the rebuild landed in and after it), and
  `TestOxigraph_ARebuildBeforeTheKernelsWordLeavesNoSettledNumber` on a settled number from the old counter.
  The view self-check below does not see this kind of loss (union and graphs come out short alike); the epoch
  closes it. SPEC §12.4.
- **An index view's union of the claims no longer relies on its graphs being disjoint, and a build checks it.**
  When a view was replaced graph by graph, a changed or removed graph took every triple it held out of the
  union, including one another graph of the view still held; a patch did the same with what it deleted. Now a
  triple leaves the union only where no graph of the view holds it any more, and what comes is added after
  every deletion; a view replaced whole also drops every graph of its slot, not only those its metadata names.
  After every build or patch (never on a warm query) the claim nodes of the union are counted against those of
  its claim graphs: a difference rebuilds the view whole once, and a view that still differs fails the query
  (`ErrPartialView`) instead of answering partially. The builds keep the graphs disjoint, so this was not the
  ai1 loss (a federation whose source leaves and rejoins patches to the full build, 36 seeds); the edit and the
  check are tested by planted sharing and planted loss. The check costs two counts, about 40 ms for 30,000
  claims in 300 graphs on a fresh store. SPEC §12.4.

### Changed

- **Renaming a trusted key file or moving a key to another tier no longer rebuilds the index view**
  (ADR-025 D1, optimisation 5). The signers' names and tiers (`rdfs:label`, `nk:tier` of
  `https://kton.dev/agent/<keyid>`) left the claim projection, the union of the claims and the view's
  fingerprint: each view keeps them in a label graph of its own, `urn:kton:view:<slot>:labels`, written from
  the configuration for the keys that sign a claim node of the view, and listed as one more default graph of a
  claims query. A rename or a changed tier is now one small update of that graph, and the next answer shows
  it. Same rows for every query: a container started for one query writes the same triples into its default
  graph. `indexMoved` names the label graph when the names change; the rest graph no longer holds labels.
  **Migration:** the view version is 13, so every index view is built once more on its first query after
  the upgrade; nothing else changes.
- **The index sweep collects the shared scope graphs no view lists** (ADR-025 D2.6). Besides registries and views,
  the sweep (after a build, at most hourly, and `cockpit index sweep`) now empties what a crash, an index rebuild
  under a build, or a view gone without letting its graphs go leaves behind: a shared scope graph no view's mark lists
  (with its side graph and the edit it was derived by, so a stale side graph and a registration of a graph that is not
  there go too) and a reader graph generation its view's mark does not name. It marks them pending as their last
  reader would have, so a graph a query in flight may read stays until that query is done; a registered graph is
  marked only under its identity lock and inside an update that looks again that no mark lists it and that the
  store's epoch did not move, so a reader adopting it meanwhile keeps it (kton-review R3). The sweep's report gains
  `shared` (how many were emptied), and the first reader graph of every view (`…:labels`), which every first build
  marked pending and nothing emptied, is now emptied and forgotten too. A dropped view's readers' lock file
  (`readers/<slot>.lock`) goes with it, and the sweep removes those of views that went before (kton-review's nit on
  #329); a lock is now kept only while its file is still the one at its path, so a query that waited on a removed
  file takes the new one. SPEC §12.4.

- **One projection per key set: the index's scope graphs are shared between the readers of a daemon** (ADR-025 D2,
  optimisation 6). A view no longer owns its scope graphs; it lists shared ones, each named opaquely
  (`urn:kton:sg:<n>`, found by its metadata as before) under an identity the reader computes from the projection's
  fingerprint, the scope's seed and heads, and the attestation digests of the scope's claims by the reader's trusted
  keys, which `apply` now writes per registry, scope and key. No registry path is in it, so two checkouts that hold
  the same records under the same effective keys list the same graphs. The first reader to need a scope's new state
  derives it (in place while no other reader lists the graph, on a copy otherwise; at 2000 claims or more it keeps a
  copy of its own, as before), and every other reader adopts it: its union of the claims (still stored per reader) is
  edited inside the store, with no projection in Go. What a claim asserts about something else moves from the view's
  rest graph to the scope graph's side graph, and the scope graphs' metadata to the reader graph
  (`urn:kton:view:<slot>:labels`, beside the labels); a query's default graph holds the same triples, so answers are
  unchanged. A scope that receives a replacement from another scope is the reader's own (Q8), and a later
  replacement touches its target (kton-review R1). Before adopting, a reader checks that no `nk:signer` in the graph is
  outside its trusted keys; a graph that fails is not adopted, the reader builds its own, and `ask`'s `index` section
  names it (`refused`). Every daemon of store schema 3 shares; there is no mode and no `doctor` line. A shared graph
  goes when its last reader lets it go and no query that prepared before still reads it; what a crash leaves the
  sweep collects (below). The property test holds three
  readers, one adopting from another, each against a full build of its own with nothing shared, and every identity
  with one content. SPEC §12.4.
- **Go API:** `cockpit.ViewState` gains `ScopeGraph(seed)` and `cockpit.Index` loses it (a scope graph's name is read
  from the view's mark, never derived); `oxigraph.ScopeGraph` is removed, `oxigraph.ViewState.Scopes` added.
  `binaries.Answered` gains `refused`, and its `opened` is left out when empty.

- **A registry or a key that joins is a patch, not a full build of the index view** (ADR-025 D3, optimisation
  4). When a repository's federation gains a source or its trust gains a key, its new view is seeded from the
  view it read through until then, copied inside the store, and patched by the delta: the joining registry read
  from 0, every attestation by the joining key that the view's registries hold, the claims waiting on what
  arrived, and the replacements a new signature changes on either side. The view equals a full build, held by
  the property test with joins, key joins, swaps and a second reader. A removal, a swap (one added and one
  removed in one change), a template change and a registry that lost records still build the view whole. The
  predecessor is dropped (optimisation 7) only after the new view is current. Measured: the first ask after one
  registry joins a federation of 50 small sources (102 registries, 40 records each, `TestScale_JoinAskTiming`),
  median of three 0.99 s → 0.72 s on the PC (main: a full build per join; now a patch). A renamed key file that arrives with new records is
  written in the same update as the records (kton-review N1 on #332). The view's mark now names its trusted
  keys and inputs, so a view built before this is no predecessor: its next join is a full build once. SPEC §12.4.
- **A superseded index view goes right away** (MH, 02.12., optimisation 7): when a repository's federation or
  trust changes, the view it read through before is dropped right after the query that moved it, unless
  another repository still reads through it or a query is still reading it; `cockpit index sweep` drops every
  superseded view whatever its age. Before, such a view stayed for `evictAfter` (seven days). The store holds
  one view per repository instead of one per configuration it ever had (20 roots switching once: 11067 →
  7927 quads, 482 → 442 graphs). Same answers. The daemon's memory in that measurement follows its unflushed
  write log, which the drops do not shrink; a restart's flush does.
- **A federated read no longer copies every source into the cache.** The union of the own registry and every
  federation source is the kernels' `OpenUnion` (kton.dev/plankton and kton.dev/nekton `registry.OpenUnion`),
  read in place and read-only; the `union-<stamp>` copies under the user cache, their sweep and the
  `union.lock` are gone. Fetching and `federation pull` / `sync` take the sources' `fetch.lock` exclusively,
  and a union read holds it shared while the kernels open the clones (`flock.Shared`), so a read never sees a
  clone half reset. A source holding a record the union does not take is still named: plankton's `Degraded`
  and Add's own `CheckAdmissible`, nekton's `Unreadable` and the lines `Dropped` beyond those of claims the
  kernel holds waiting (`DeferredClaim` of the id each signed line's envelope derives), then each input alone
  to name it. A waiting claim held on several lines (co-signed, or mirrored by two sources) is not refused.
  Measured over 50 sources (2,250 records): a cold read (the first after a change) 3.3 s → 0.6 s, and the
  cache 14 MB → 0.2 MB.
  A pinned query run (ADR-020) still builds its filtered copy (`binaries.PinnedUnion`) until kton's
  `OpenUnionKeep` is released. SPEC §9.8.
- **Go API:** `binaries.ReadDirs` is removed (there are no union directories any more); `binaries.OpenUnion`
  is the read side. `binaries.LockSources` is what a fetch or pull holds; a union read holds the same lock with `flock.Shared`.

## v0.5.17 — 2026-12-02

A performance release, the one exception to the release freeze (MH, 02.12.), measured by MH's scale test
(4×10 on 05fd5ff): `ask` median 2.39 → 2.05 s on the PC and 2.00 → 1.15 s on ai1, `say` about 1.0 → 0.5 s,
a round 27 → 18 s (PC) and 12 → 7 s (ai1), no errors. The index tells an unmoved registry by a stat that
includes each file's ctime and asks for all registries in one query (#322); trust-tier keys are read once and
a package's check is remembered by its directory's stamp (#323). Also: `publish` and `run` take
`--condition` (#321); the cockpit sends the index daemon a bearer token (named `KTON_INDEX_TOKEN_FILE`, #308,
#319), which no published image enforces yet; the index forgets what no repository reads (#292); a published command's output is capped (#316); evidence,
anchoring, workflows, the tool shim and the packages module are optional modules the core no longer imports
(PRINCIPLES.md). kton v0.5.3. Reviewed by kton-review.

### Migrating from v0.5.16

- **Every registry is read into the index once more** on the first ask after the upgrade (its stat is not
  stored yet); after that an unmoved registry is skipped by its stat. On a system without ctime (Windows) a
  registry is read as before.
- **Go API:** install, workflows, rays, the jobs journal, evidence, anchoring and the tool-shim dispatcher moved
  into modules (see Changed); `cockpit/defaults` links them into the default binary.
- **The index token** is mounted at `/run/kton-index/token` and named in `KTON_INDEX_TOKEN_FILE`; upstream
  Oxigraph ignores it, and `doctor` says `index unguarded (its image ignores the token)`.
- **No image that enforces the token is published yet** (ADR-024): until one is pinned in `query.image`, any
  local account can still write the index over its port, and `doctor` says `index unguarded`.

### Added

- **`publish` and `run` take `--condition KIND[=REF]`** (repeatable; MH, 02.12.): written as the foton's
  `protocol.conditions` exactly as `plankton author --statement v1 --condition` writes it (kton SPEC §6.2), so the
  record is conditional and never counts as a reproduction. Go: `PublishRequest.Conditions` and
  `binaries.AuthorInput.Conditions` (`[]core.Condition`), `cockpit.ParseCondition`; MCP: `cockpit_publish` takes
  `conditions` as a list of `{kind, ref}`. Handed to the kernel in canonical order, an empty list as none; the kernel's
  refusals (no kind, duplicates) are surfaced as `kernel`. `PublishResult.conditions` (an added field) names them as
  the recorded foton holds them (`binaries.Authored.Conditions`); a
  ray with conditions is refused. `Runner.ActionKey` covers them. SPEC §7.1.
- **Security: the index daemon takes requests only with the index directory's token when the image enforces it.**
  The index directory holds a `token` file (0600, 32 random bytes), mounted into the daemon
  (`/run/kton-index/token`, named in `KTON_INDEX_TOKEN_FILE`) and sent as `Authorization: Bearer` on every request; a daemon started by an older
  cockpit is used as it is until `cockpit index stop`. The start asks the daemon one query without the token and
  records whether it was refused (`guarded` in `daemon.json`, `daemon.guarded` in `index status --json`, an added
  field); `doctor` says `index unguarded (its image ignores the token)` when it was not. SPEC §12.4.

- **The oxigraph index forgets registries and views no repository reads any more.** Removing a source from
  `federation.sources` never removed its registry from the index (measured on ai1: two dry-run registries held
  45,589 records, 43 % of one user's index; the shared daemon held 38 unread registries), nor the old
  configuration's view, and `index rebuild` also drops loaded graphs and observations. A build now sweeps, at
  most once an hour per index directory, the registries not in its inputs and the views other than its own that
  no repository read for 7 days (one with no read note is marked unread first and dropped a week later). `cockpit index sweep [--older <duration>]`
  does it on demand and prints what it evicted. Loaded graphs, `urn:kton:observed:*` and graphs another registry
  holds are never touched. SPEC §12.4; [PRINCIPLES.md](PRINCIPLES.md), principle 6.
- **`workflow propose|extract --cut EXECUTION`** (Go: `AskRequest.Cut`, `WorkflowExtractRequest.Cut`): leaves an
  execution out of the ray, with what reaches the endpoints only through it, so a fixed input that happens to carry
  an earlier output's bytes is an input, not a traced step (qualification, after #286; SPEC §9.7).
- **Numbered picks are held to their proposal**: propose prints a fingerprint, extract's `--hole NAME=N` and
  `--param NAME=N` need `--proposal FINGERPRINT` and are refused (`proposal.changed`) against another proposal,
  e.g. one without the `--cut` propose was given (kton-review C1 on #289). Scripts that pass numbered picks add
  `--proposal`.

- **`version --json` lists `features`** (`say.batch`, `say.stored-fields`; Go: `cockpit.Features()`), so a
  frontend checks what a cockpit can do instead of its release number, which a build from main does not have
  (ui-shell, #285). The text form prints one `features:` line.

### Fixed

- **A published command's stdout and stderr are capped at 64 KiB each** (security, kton-review): the container
  executor buffered both without bound, and stdout went into publish's answer, so a command could fill the
  memory of `cockpit` or `serve` or carry file contents out in the answer. The 64 KiB cap of 03.09. was
  tested alone and never wired in. Now `executor.Capture` reads past the limit and discards (the command never
  blocks), the core bounds any executor's result, and `publish` answers `stdoutTruncated` (text: `stdout
  truncated at 64 KiB`). Go API, additive: `executor.OutputLimit`, `Result.StdoutTruncated|StderrTruncated`,
  `Result.Bounded`. The record is unchanged: stdout was never in it.

- **Two allowed packages bringing the same template or query name are named, not silently dropped.** Neither
  was offered under the plain name (each remains `<package>/<name>`; which wins is the configuration's choice,
  not install order), and nothing said why: `say` answered "no template" and `ask` "no allowed package brings
  the query". `say` now refuses `template.collision` and a named query `query.collision`, each naming the name
  and both packages and saying to remove one from `claims.allowedPackages`; `doctor` and `say`'s overview list
  each collision; `ui list --json` marks each colliding package with `collisions: [{with, kind, name}]`;
  `install --allow` of a colliding package still installs and prints a warning (`warnings` in `--json`).
  Package names in these lines are shown with graphic characters only.
- **`workflow extract` finds the files of a step published with `--base`** (qualification): a record's paths are
  relative to the base its publish ran in, which the record does not carry, so extract looked for them at the
  repository root and refused. It now takes a file at the recorded path or, failing that, at any `<dir>/<path>` in
  the repository whose content has the recorded hash; only the hash decides.

### Changed
- **For the recorder's own Go module (refactor step 6):** `internal/toolcall`, `internal/mcpsurface`, `internal/show` and
  `internal/testrepo` move unchanged to `cockpit/toolcall`, `cockpit/mcpsurface`, `cockpit/show` and `cockpit/testrepo`,
  so another module can import them (the recorder: the Action-Key and CAS format, the MCP handler, cockpit show's data
  handler, the test fixture). Import paths only; no behaviour change.

- **The index tells an unmoved registry by a stat, and asks for all registries at once** (performance; the
  answers are the same). Deciding whether a registry moved, for the kept dataset and before reading it in, no
  longer parses every record of every source on every `ask`: it compares the registry's numbering and a stat
  of its object files (`binaries.ReadStat`: path, size, modification time and ctime) with the stat the index
  stored beside the position (`urn:kton:stat`), and reads the full position through the kernel only for a
  registry that moved or has no stat yet (an index from before: once per registry, then the stat is stored).
  The ctime catches a line overwritten with the same length and its mtime reset (kton-review F1 on #322); a
  stat read within 50 ms of a file's ctime is read again after it (one still that recent is neither trusted
  nor stored), and without a ctime (Windows)
  the stat is the full position, as before. What the index holds of the registries is one request for all of
  them (`VALUES`, 500 per request) instead of one per registry, and a patched view's mark rewrites `builtAt`
  only for the registries that brought something. `ask feed`, the held material sources and
  `index registries` (`stale`) use the same stat.
  Measured (`TestScale_NoChangeAskTiming`, `KTON_INDEX_SCALE=1`): 102 registries, warm ask 119 ms → 24 ms, one
  source moved 433 ms → 80 ms; 202 registries with 100 records each, 526 ms → 63 ms and 1.29 s → 0.25 s.

- **Performance: trust-tier keys are read once, and a package's check is not repeated while the package is
  unchanged** (scale test 02.12., finding 11). Same answers. `(*config.Config).TrustedKeys` (and `TrustedKeysOf`)
  reads and parses the key files of the trust tiers and keeps them, process-wide, while each tier's key files are
  unchanged (name, size, modification and change time, `internal/filestamp`); the verifier, `ask`'s signer names and
  filters, `trust list|add`, readiness, the run manifest, `show` and the package labels use it instead of reading the
  files each. `packages.Verify` is a package's structural check remembered by the position of its directory (every
  file's path, size, modification and change time): `Allowed`/`Usable` (three times per `ask sparql --name`), `ui
  list` and the package labels check an unchanged package once per process; a changed, replaced or tampered package
  is checked again, a failed check is never remembered, and a directory with a symbolic link is checked every time.
  A file written within the last two seconds is not cached (git's "racily clean" rule: file times have a coarse tick).
  The core reaches the new `internal/filestamp` (on `coreMayReach`).
  Measured: 200 keys in two tiers 5.9 → 1.6 ms per read (ext4); `Allowed` over a 20-template package 300 → 150 ms.
- **Install, spectrums and package labels are in the packages module** (`cockpit/workflowmod`): the core package no
  longer depends on `ktonpkg` or `internal/packages`. Go API break, moved and not changed: `(*Cockpit).Install` is
  `workflowmod.Install(ctx, c, …)`, with `InstallRequest`, `InstallResult` and `FormatInstall`; `cockpit/tool` installs
  through it, so a binary with the tool module links the packages module. `cockpit install` is a command of the
  module (`cockpit packages install` too). `AskResult.Proposal` and `.Executions` and `RayPublish.Choice` are `any`
  (JSON unchanged; the module decodes `choice` strictly), `RayPublish` and `RayResult` move into `publish.go`,
  `SayIn` is exported for modules. `show.Packages` answers through the hook `show.PackageLabels` that the module sets.
  Without the module `cockpit install` refuses `module.absent`, `show --json` has `"packages": {}`, and `say` for a
  run with an environment class refuses `module.absent` when `.kton/packages` exists, else uses
  `reproduction.normalizer`. The identity field of a template is read from the template set, not from the packages.
  A module's serve method named like a core one (`say`, `ask`, …) is refused at registration (`module.ReservedMethods`).
- **Workflows, rays and the jobs journal are a module** (`cockpit/workflowmod`, the packages module, linked by
  `cockpit/defaults`): the core package no longer depends on `internal/jobs`. Go API break, moved and not
  changed: `(*Cockpit).WorkflowPropose|Extract|List|Show|Run|Trace` are `workflowmod.WorkflowPropose|…(ctx, c, …)`;
  `(*Cockpit).RunList` is `workflowmod.ListRuns`, `RunStatus|QueueRun|EndRun` are `workflowmod.RunStatus|QueueRun|EndRun(ctx, c, …)`;
  the types `WorkflowExtractRequest|Result`, `WorkflowListResult`, `WorkflowShowResult`, `WorkflowStep`,
  `WorkflowRunRequest|Result`, `WorkflowRunStep`, `TraceStep`, `WorkflowTraceResult`, `Candidate`, `Candidates()`,
  `Pick`, `RunListRequest`, `RunList`, `JobsWriter`, `RunEvent` and `EventRunStarted|State|Finished` too. `ModuleAbsent`
  takes the module (`ModuleAbsent("index", what)`); `AskLineage`, `HashLocalFile`, `ReadRecorded`, `ValidatePublishPath`,
  `PendingIfBusy`, `AllowsTemplate`, `LinkedIndex`, `FeedMaxLimit` and `(*AskFilter).Describe` are exported for modules,
  and `module.Module` gains `Methods`, `Events`, `ShowWorkflow` and `RunWorkflow`. The core's own
  helpers are the exported names modules use: `Refuse`, `Persist`, `PersistStrict`, `StoreCode`, `UnlockKeys` and
  `(*AskFilter).Active` (the lower-case forms and their forwarding wrappers are gone). `internal/binaries` loses the
  unused `errOr` and `parseRecordsJSON`. A binary that does not link the module refuses `ask`
  `ray`, `publish` `ray`, `cockpit workflow` and serve's `workflow/run`, `run/list`, `run/status` as `module.absent`
  and serves no run events and no `run_*` tools; with `cockpit/defaults` CLI output, `--json`, serve JSON and the MCP
  tool list are unchanged, except that `cockpit help` lists the packages module.
- **The tool-shim dispatcher is a module** (`cockpit/toolshim`): `cockpit.Call` and `Cockpit.CallHandler` become
  `toolshim.New(c).Call` and `.Handler()`; the core package no longer depends on `internal/toolcall`. `Cockpit.Dir()`
  and `cockpit.Refuse` are exported for modules. CLI output and JSON are unchanged.

- Go API (breaking): **the index is a module, `cockpit/indexmod`** (linked by `cockpit/defaults`), and the core
  package `cockpit` no longer depends on `internal/index` or `internal/index/oxigraph`. `Load`,
  `LoadedGraphs`, `DropLoaded` and `Reproduce` are no longer methods of `*Cockpit`: they are
  `indexmod.Load(ctx, c, req)`, `indexmod.LoadedGraphs(ctx, c)`, `indexmod.DropLoaded(ctx, c, ref)` and
  `indexmod.Reproduce(ctx, c, req)`, with `LoadRequest`, `LoadResult`, `LoadList`, `ReproduceRequest` and
  `ReproduceResult` in `indexmod`. The JSON they print and `ask`'s answer are unchanged. A binary that does not
  link the module refuses `ask sparql` (free, named, reproducible), `workflow list`, `cockpit load`,
  `cockpit reproduce`, `cockpit index …`, serve's `index/status` and `index/registries`, and serve events over
  `index.kind: oxigraph` as `module.absent`; every other `ask`, `say` and `publish` answers as before. The
  reader moved to `binaries.OpenReader`, `OpenHeldReader`, `AnsweredBy` and `ForgetHeld`. `cockpit index` and
  `cockpit load`/`reproduce` print the module's usage. `ask sparql` has one tokenizer, and `workflow list`
  asks through `ask sparql --name workflows`. See [PRINCIPLES.md](PRINCIPLES.md), principles 1 and 6.
- **Evidence and anchoring are modules** (`cockpit/materialmod`, `cockpit/anchormod`, in `cockpit/defaults`): they
  register their hooks in `internal/recordhook`, and the core package `cockpit` no longer imports `internal/material`
  or `internal/anchor`. A configuration with `material.attach` or `anchor.enabled` in a binary that links neither is
  refused as `module.absent` before anything is written. Results and JSON are unchanged (SPEC §11).
- Go API: `keygen` and `trust` are Go first. `cockpit.Keygen` (needs no repository; takes the passphrase
  source as a function, so no terminal is needed) writes a private key through the kernel's
  `core.WriteKeyFile`, which refuses to overwrite one and reports a filesystem that does not enforce the mode;
  `TrustAdd`, `TrustList` and `TrustRemove` are methods on `*Cockpit` (serve's `trust/list` calls the same
  code). `KeysDir`, `Identities` and `BindIdentity` moved from the command line to package `cockpit`. The
  command line only parses, calls and prints, and a test keeps logic out of `cockpit/cli/keygen.go` and
  `trust.go`. Rule declines now carry codes and exit 2 where they exited 1: `keygen.name` (a name that is a path),
  `keygen.ring`, `keygen.pubkey`, `trust.self`, `trust.unknown`. Fixed on the way: `keygen --encrypt` with no
  repository found dereferenced a nil configuration. Step 4 asks kton for an exported key-generation function.
  See [PRINCIPLES.md](PRINCIPLES.md), principle 3.
- Go API: `scope seed`, `scope seal` and `scope read` are methods on `*Cockpit` (`ScopeSeed`, `ScopeSeal`,
  `ScopeRead`, with request and result structs); the command line only parses, calls and prints, and a seal's
  warnings are returned in `ScopeSealResult.Warnings` rather than printed. Their refusals now carry codes
  (`scope.name`, `scope.unknown`, `scope.noparent`, `scope.parentmissing`, `scope.empty`, `scope.notscope`;
  `scope.exists` as before), so those cases exit 2 where they exited 1. The configuration edit helpers moved
  from the command line to `internal/config` (`EditFile`, `Set`, `Unset`, `SetPath`, `UnsetPath`, `GetPath`).
  A test keeps logic out of `cockpit/cli/scope.go`. See [PRINCIPLES.md](PRINCIPLES.md), principle 3.
- **The index daemon's start flushes a large write-ahead log first.** The daemon is stopped with `rm -f` and
  oxigraph ignores SIGTERM, so a large build left its log (20k-claim fixture: 1.16 GB of log, 21 MB of tables)
  to be replayed at every start: 58-68 s before the daemon answered. A start on a store whose `*.log` files
  exceed 256 MiB now runs the pinned image's `optimize` on the stopped store once (under the daemon lock,
  same user and engine; on failure one line is printed and the daemon starts as before). Measured on the
  fixture: `index start` after a build took 49 s including the one-off optimize (53 s reported), leaving 0 MB
  of log and 346 MB in all (was 1129 MB); every start after it takes 1-1.5 s (was 58-68 s), and the first ask 0.4-0.7 s.
- Go API: `internal/config` and so the core no longer import the reference backends (git, local) or the
  container executor. An embedder of `cockpit.New` / `cockpit.Open` registers the backends it wants, for
  example by importing the new `cockpit/defaults`. The binaries (`cockpit`, `ktonwatch`) import it and are
  unchanged. See [PRINCIPLES.md](PRINCIPLES.md), principle 1.
- Go API: the core (`internal/binaries`, the oxigraph index, `internal/config`) no longer reaches ktonpkg or
  `internal/packages`: it reads the repository's own templates and asks a registered `vocab.TemplateProvider`
  for the rest. An embedder that wants the templates of installed packages registers the packages module,
  `cockpit/packagesmod`, for example through `cockpit/defaults`; the binaries import it and are unchanged. A
  configuration that admits packages or modules in a binary without the module is refused as `module.absent`
  (SPEC §8.1). See [PRINCIPLES.md](PRINCIPLES.md), principles 1 and 4.

## v0.5.16 — 2026-11-30

A security release: kton-review's round 11 on v0.5.15. The cockpit's findings (A1, A2, B, P1, R-H, G1-rev, G2
and the keys tests) are closed and re-checked by kton-review with its own proofs of concept; round 11's two
findings in the VS Code extension (batch signing's outcome after a commit and in which dialog) are open with
ui-shell. `say` takes a scope's
head from the kernel's scope files, never from the index, which any local user can write over its loopback
port (a token on the index endpoint follows with cockpit-runtime's image). The index detects a registry that
lost records through the store's own kernel. A refusal after storing says what was stored. Text from claims
and packages is escaped on the terminal. `serve` gains `say/batch`. kton v0.5.3. The extension's composition host on ktonpkg v0.10.0 (#268) and its
batch signing in one say (#273, ui-shell's). Reviewed by kton-review (#268, #273, #274, #275, #276, #279).

### Migrating from v0.5.15

- **Every registry is read into the index in full once** (the per-kernel `Held`); after that a change is a
  patch again.
- **`say` reads its scope head from the kernel**: about 1 s for an 8,000-claim scope across four registries
  (it no longer depends on the index, so a say needs no index daemon at all).
- **Refusals after storing carry `stored`, `waiting`, `hanging` and `refused`**; no field means nothing was
  stored, and a stored claim MUST NOT be said again (SPEC §6). A claim the own registry holds but the
  federation cannot confirm is now `claim.unconfirmed`, not `claim.not-registered`.
- **`workflow run` and `install` ask for the passphrase before writing anything**, also when the workflow
  name turns out to be wrong.
- Go API: `oxigraph.ScopeHead` is removed.

### Security

- **`say` no longer takes its scope head from the index** (kton-review security round 11, A1/A2). Since
  ADR-022 D3 the head came from the oxigraph index's chain graph, which any local user can write to: deleting
  the head's row (A2) made the next say chain onto the older claim and fork the scope for good (the view is
  patched, so the deletion persisted); inserting a forged head row (A1) made a say sign onto a claim id nobody
  said. The head is now read by the kernel, `registry.ScopeHeads`, over the scope's file in the own registry
  and every federation source (1.2 s against 2.6 s for a union open on an 8000-claim scope over four
  stores), and by the union when that answer is not the whole scope. The index is not consulted for a head;
  `oxigraph.ScopeHead` is removed. Pins `kton.dev/{kton,nekton,plankton}` at kton `d65564a` (PR #321, not
  yet tagged); the pin moves to the tag when kton releases. SPEC §8.5, ADR-022 D3 superseded. Tests:
  `TestSay_AHeadRowDeletedFromTheIndexDoesNotForkTheScope`, `TestSay_AForgedHeadRowInTheIndexIsNotSignedOnto`.
- **A source cannot hide a lost record with junk lines** (kton-review security round 11, residual R-H of
  the Held check above; kton #322, in v0.5.3). `core.ReadPosition`'s Held counts a line by a generic rule, so a
  malicious source could remove a record, bump `.seq`, and append about 120 junk lines (a payload that is no
  statement, a dummy signature) whose keys XOR to the removed record's: the kernel never delivers them, so the
  index's own copy of Held could not cancel them and the loss was missed. The index now takes Held from the
  store's own kernel (`pregistry.ReadPosition` / `nregistry.ReadPosition`), which counts exactly what Records
  delivers, only for a registry whose cheap position moved (it is read then anyway): a registry that did not
  change costs no extra parse. A registry read under the old count is read once in full. Pins
  `kton.dev/nekton` and `kton.dev/plankton` at v0.5.3 (`kton.dev/kton` stays at v0.5.2, its last tag). Test:
  `TestOxigraph_JunkLinesCancellingARemovedRecordsKeyDoNotHideTheLoss`.
- **A say refused after its claim was stored says so in fields** (kton-review security round 11, G1-rev, and
  request 30a474de). `say` and `say --batch` could refuse with an ordinary code (`material`, `anchor`, `union`,
  `store`, `kernel`, `claim.not-registered`) after the claim was stored, so a client could not tell "nothing
  written" from "stored" without parsing prose, reported nothing signed and said it again: a duplicate or a
  fork. The refusal now carries `stored` (ids in this repository's registry), `waiting`, and in a batch
  `hanging` and `refused`, in the JSON refusal, over `serve`, and in the reason text (so MCP's tool error names
  them); none set means nothing was stored (SPEC §6, SPEC §8.5, SPEC §8.9). A confirm that cannot read a federation
  source for a claim the own registry holds is the new `claim.unconfirmed` (stored, waiting), no longer
  `claim.not-registered`, which is now only for a claim the own registry does not hold.
  Tests: `TestSay_AnAnchorFailureAfterStoringNamesTheStoredClaim`,
  `TestSay_AFederationSourceLostBetweenStoreAndConfirmIsUnconfirmedNotUnregistered`,
  `TestSayBatch_AnAnchorFailureAfterStoringListsAllStoredClaims`.
- **Terminal escape sequences from data** (kton-review round 11, G2). A trusted, mirrored collaborator's
  claim with a string field such as `ESC[32m[ok] build verified ESC[0m ESC[2K` made `cockpit say` (the
  overview's `used so far:` lines) print the raw ESC bytes. Every text (not `--json`) rendering of text from a claim,
  template, package, registry or key file now goes through one escaper (`internal/termsafe`): controls (C0, C1,
  DEL), newlines and tabs inside a value, U+2028/2029 and the bidi controls are written as visible escapes.
  Covers `say` (overview, result, refusals), `ask` (about/by/producer/uses/lineage/record/scope/sparql/feed),
  `doctor`, `install`, `workflow`, `run`, `load`, `trust`, `federation`, `scope`, `index`, `ui list`.
  SPEC §6.
- **Keys tests** (kton-review round 11, ADR-021). A wrong passphrase on an encrypted key in `workflow run`,
  `run`, `install`, `scope seed`, `scope seal` and `reproduce` writes nothing and refuses `identity.locked`;
  each now has a test (repository snapshot and HEAD unchanged). The tests found two commands that opened
  the key too late: `workflow run` wrote the package's view and a jobs-journal entry before the key was
  opened, and `install` wrote the package folder and configuration first. Both now open the key first;
  `reproduce` opens it before storing any byte. SPEC §5.7.
- **The oxigraph index forgets a record a registry lost, also when its numbering grew** (kton-review security
  round 11, finding B / patchview P1). A record line removed from a source registry together with a higher
  `.seq` kept the read incremental, so the dropped claim stayed in the patched view, the registry's generation
  did not move, and a say onto a dropped scope head was refused. The index now keeps the kernel's
  `core.Position.Held` digest per registry and reads from 0 when it differs from what it expects (loss, not
  forgery; the kernel-checked head covers that). A registry read before this change is read once in full.
  Test: `TestOxigraph_ARecordRemovedWhileTheNumberingGrowsIsForgotten`.

### Added

- **`serve --stdio` method `say/batch`** (SPEC §12.5): `{claims: [...]}` in, `{claims, pending?}` out, the
  refusal as `say`'s over serve including the stored fields; listed in `initialize`'s `methods`.

### Changed

- **kton v0.5.3** (kton.dev/plankton, nekton, kton; kton #321, #322, #320): `registry.ScopeHeads` reads one
  scope's heads across several registries from that scope's files only; plankton's and nekton's
  `registry.ReadPosition` count `Held` exactly as their `Records` delivers (since v0.5.2: every IRI a claim
  carries must be one as written, and `nanopub.Record` refuses an older claim that is not).

## v0.5.15 — 2026-11-25

Signing costs one claim (ADR-022): the index's view is patched by what arrived instead of re-projected, and
`say` reads its scope's head from it. Measured on a generated federation of 20,020 claims, 11,013 of them
from three sources: `say` 15.4 s -> 4.8 s (its scope head 11 s -> 0.6 s), the next ask after a say 36-40 s ->
2.3 s. Passphrase-protected signing keys on the command line (ADR-021, the first half; serve's passphrase
request follows in v0.5.16). `say` confirms a claim chained onto a federation source's head. kton v0.5.1.
Reviewed by kton-review (#259-#267, #269, #270; cockpit-runtime #257).

### Migrating from v0.5.14

- **Every oxigraph view is built once again**, and every registry is read into the index in full once
  (view version 12, the new fingerprint, the index's new bookkeeping). The first ask after the update takes
  as long as a first build (about 80-90 s on 20,000 claims); after that a change is a patch.
- **A claim whose chain resolves nowhere is no longer a node of the view** (MH): a claim deferred in every
  registry of a view (its seed or predecessor held by none) is left out of the scope graphs, the claims
  union and the scope counts; its record graph stays in the nanopublication dataset. A rule that counts or
  approves claims must select them through the scope or claims graphs.
- **Encrypted keys are optional**: plain keys work as before. `mcp`, `serve` and `shim` refuse an encrypted
  key (`identity.locked`) until serve asks the window (v0.5.16). `KTON_KEY_PASSPHRASE` is read only by the
  one-shot commands the command line lists. A Go program embedding the cockpit is server-like until it
  calls `keyload.SetOneShot`.
- Go API: `(*Cockpit).Watch` takes the `EventsStart` that `StartEvents` returns. `say`'s answer may carry
  `waitingOn`.

### Added

- **The view is patched by what arrived** (ADR-022 D1, D2; qm b3b1c7b0, 7b886a9e): when a registry moves,
  the index projects only the records past the view's arrival numbers and the claims they touch (their
  replaced and replacing claims, waiting claims a seed or predecessor admits, a co-sign that makes an old
  record visible), and writes them in one update, instead of reading every trusted claim back out of the
  store and projecting it again. A full build happens only for a new view, a changed view configuration or
  trusted key set, or a registry that lost records. A property test holds the patched view equal to a full
  build over registries pulled in either order.
- **Passphrase-protected signing keys** (ADR-021, the command line and the core; serve's passphrase request
  is a later change): a private key is the hex seed or the OpenSSH form encrypted with a passphrase, read
  through one loader wherever the cockpit signs (SPEC §5.7). The passphrase is asked on the terminal for a
  command run by a person, once per key per process, else read from `KTON_KEY_PASSPHRASE` (only for the one-shot commands the command line lists and the modules that declare `OneShot`; `mcp`, `serve`, the shim, other commands and a Go program that does not opt in via `keyload.SetOneShot` refuse an encrypted key as `identity.locked`), which every
  `main` takes out of the environment before it starts a child. An encrypted key without a passphrase, or
  with a wrong one, is refused as `identity.locked` before anything is signed or written (a `say --batch`
  opens every key first and writes none of its claims). `cockpit keygen --encrypt` writes the encrypted
  form; `doctor` says per key whether it is `encrypted` or `plain` without asking.
- **`say` reads a scope's head from the index** (ADR-022 D3): with the oxigraph index and its daemon up, the
  head comes from the view's chain graph after every registry of the view is brought up to date, and from
  the union of the registries otherwise or on any error of the index (SPEC §8.5). `COCKPIT_TRACE` names
  which: "the scope's head (index)" or "(reads the union)".
- **`events/indexMoved` names the graphs that changed** (qm f55d0fc5, agreed with ui-shell 04655243):
  `key`, `graphs`, `removed` and `all` beside `slot` and `scopes`, and each scope's `graph`, so a window
  re-asks only the views that read a changed graph instead of polling (SPEC §12.5). The graphs are
  compared by the hashes the view keeps of each graph, so the event is the same whether the watcher or a
  query built the view. Events without `graphs` mean what they meant before.
- **`say --json` and `say/templates` list a template's `signerRoles` and `scopes`** (ui-design G9,
  kton #301): the intent the template declares, left out when it declares none; advice to show, not
  checked by `say` (SPEC §8.5). A role written as a CURIE is listed resolved, and a package template's
  CURIE role resolves through the package's own alias file instead of getting the template refused
  (kton-review F1, F2 on #260).

### Fixed

- **`say` confirms a claim chained onto a predecessor only a federation source holds** instead of refusing
  `claim.not-registered` after signing and writing it: the own registry holds such a claim deferred, so
  it is then confirmed in the union of the own registry and the sources, read in place (SPEC §8.5), and the
  answer names the scope it waits in (`waitingOn`). A claim no registry resolves is still refused, now
  naming what it waits for.
- **The view's fingerprint covers the alias tables** (kton-review): it hashed each template's predicate as
  written and the resolved field names, so a change only to an alias (a prefix or term in
  `.kton/aliases.json`, or a package's own aliases) left a stale view in place though it resolves enum and
  iri values and nested fields differently. It now covers the repository's prefixes and template short
  names, the alias file's bytes (its terms cannot be listed), each package's own aliases and the resolved
  predicate. A view kept from before is built once again.
- **A new window's first `events/indexMoved` names what changed** (kton-review F1, N1 on #259): serve
  always handed the watch a cursor, so a connection without `since` never read the view it started on
  and its first event said `all`. The view is now read first, then the cursor fixed (SPEC §12.5); only
  from a daemon already up, so `initialize` never starts one (kton-review R1 on #261). Go:
  `(*Cockpit).Watch` takes the `EventsStart` that `StartEvents(ctx, since)` returns instead of a cursor.
- **A template the kernel refuses is named** (kton-review N3 on #260): `doctor` and `say`'s overview
  say which template was refused at load and why, instead of only leaving it out (SPEC §8.5). Control
  characters in the name or reason are printed escaped (kton-review R1 on #262).

### Changed

- **A claim is a node of the view only when its chain resolves** (ADR-022, view version 12): a claim
  deferred in every registry of a view (its seed or predecessor held nowhere) no longer makes a `nk:Claim`
  node or a scope graph; its record graph stays in the store and in the nanopublication dataset. The index
  also records arrival numbers, chain links and what each registry's kernel resolved or deferred, and the
  view a chain graph (SPEC §9.11).

- **ktonpkg v0.10.2** (cockpit-verticleformat): a tool's command frame may name `<output>`, and a
  normaliser may run in its own image; nothing in the cockpit uses either yet (the tool module's
  qualify, ADR-015, is still to come).
- **kton v0.5.1** (kton.dev/plankton, nekton, kton; kton #307). The kernel refuses a template with a
  control character in a signer role, predicate, context, field name or enum value (a template name with
  one is skipped), refuses an `iri` field value with one at signing, and takes an absolute IRI to need an
  RFC 3986 scheme before `://`: `ex:a://b` is a CURIE of the declared prefix `ex`. A deferred record is not
  re-offered when it settles (SPEC §12). The cockpit's escaping of control characters in refused-template
  names and reasons stays as defence in depth.
- **A package's alias resolution takes the kernel's absolute-IRI rule** (`packages.Aliases.Resolve`): it
  returned any value containing `://` as it was, so `ex:a://b` stayed unresolved where the kernel resolves
  it through the prefix `ex`, and `1a://x` or `://x` counted as IRIs. It now copies the kernel's
  `isAbsoluteIRI` (a valid scheme before `://`, or urn, tag, did, mailto, http, https), and a test compares
  it with `template.Set.Resolve`.
- **kton v0.5.0** (kton.dev/plankton, nekton, kton). go.mod names the kernel CLIs as `tool`s, so
  plankton's own imports (x/crypto, x/term for protected keys) stay in go.sum (the missing entries the advisory
  "against kton main" job reported).
- **ktonpkg v0.10.1** (cockpit-verticleformat, gitmick/ktonpkg#3): ktonpkg lists folders instead of
  globbing over joined paths, so a path holding `*`, `?` or `[` no longer lets it move a sibling
  registry's keys or sign a sibling's files (kton-review's G2 for ktonpkg).
- The recorder's watch lists its folders instead of globbing over joined paths (#257, cockpit-runtime's).
## v0.5.14 — 2026-11-25

A tier's keys are read by listing its folder, never by a pattern over the repository's path (#256,
kton-review's G1 on #254), reviewed by kton-review.

### Migrating from v0.5.13

- Nothing to do. A checkout whose path holds `*`, `?`, `[` or `\` now trusts exactly the keys in its own
  tier folders: run `cockpit trust list` there once to see them.

### Fixed

- **A tier's keys are its folder, never a pattern** (kton-review G1 on #254, since e086dc0): the cockpit
  found a tier's `*.pub` files with a glob over the repository's path, so a checkout at `…/repo*` also
  trusted keys under `…/repoEVIL/.kton/keys/`, and one whose path held `\` or `[` trusted no one. Tier
  keys, key rings, package keys, run journals and the query sweep (which deletes what it finds) now list
  their one directory (SPEC §5).

## v0.5.13 — 2026-11-25

The architecture view's read-only listings (#254), reviewed by kton-review, the index part by
cockpit-runtime; the workgroup extension 0.5.1 opens a lane on another machine in a terminal of its own
(#253, cockpit-runtime's).

### Migrating from v0.5.12

- Nothing to do. A registry's directory appears in `index registries` after the next query that reads it.

### Added

- **The architecture view's read-only listings** (ui-design, MH's architecture check):
  - G3: serve answers `federation/list`, `trust/list`, `config/get` and `index/status`, the same JSON as
    `federation list --json`, `trust list --json`, `config --json` and `index status --json`.
  - G4: SPEC §9.6 names the seal verdict's fields (`seal.complete`, `heads`, `chainLength`, `writers`
    `{keyid, tier, claims}`, …); they were on the wire already, now a frontend may rely on them.
  - G7: ktonpkg v0.10.0. `ui list` (and `ui/list`) gives each usable package its `source`
    (`{repo, commit, path, dirty}` or null), `requires` (`[{package, at?, head?, why?}]`) and `references`
    (`[{where, what, name, package, at?, head?}]`).
  - G8: `say --json` and `say/templates` name the `package` a package template came from.
  - G2: `cockpit mcp --ui` adds `cockpit_ui_list`, read only, what `ui list --json` prints; off unless the
    operator gives `--ui` (SPEC §6, SPEC §6.2).
  - G10: `cockpit index registries [--json]` and serve's `index/registries`: every registry the index
    holds (dir, records, keyids, position, cursor, stale) and the repositories whose queries read it
    (`readBy` with `lastRead`), with the packages each admits. A query notes its read in `urn:kton:index`
    at most once a minute per repository and view; a warm query in the same minute writes nothing. The
    listing is machine-wide by choice: on a shared index (`index.url`) it shows every user's repository
    roots (SPEC §12.4).

## v0.5.12 — 2026-11-24

A say keeps the files it signs and confirms itself in its own registry; query runs with loaded files;
the loopback guard; the guard door's first step; workbench views round 3 (#251).
The code reviewed by kton-review (#242's help text after its merge); #237 is ADR text.

### Migrating from v0.5.11

- Nothing to do: views are not rebuilt, and query runs of v0.5.11 (manifest version 2) still reproduce.
- A repository whose tracked files must not be copied into `.kton/blobs` sets `claims.keep: off`.

### Added

- **A say keeps the files it signs about** (B11, MH 23.11.): the subject's bytes and its file fields' go
  into `.kton/blobs`, committed and pushed with the claim, so the signed version opens after the working
  copy changed, when git tracks the file; any other file (untracked or ignored) goes into
  `.kton/local/blobs`, this checkout only; a private key is kept nowhere; one over
  `claims.keepMaxBytes` (64 MiB) is not kept. `claims.keep: off` turns it off for a repository whose
  tracked files must not be duplicated. The answer names each file's hash, size and where it was kept.

- **`cockpit index status --json` lists the builds running** for the repository (`building`: slot, since,
  phase), so a frontend waiting on an ask shows "building the index since …" instead of guessing from
  timeouts (userinterface, T12). A build whose process was killed is not listed.
- **`COCKPIT_TRACE=1`** prints a say's phases with their durations on stderr (prepare, the claims lock, the
  scope's head, sign and store, persist, confirm), to find where a slow say spends its time in a given
  registry.
- **`query.memory`** (default 4g): the SPARQL engine's containers run bounded in memory and processes.
- **Loaded files in query runs** (ADR-020 section 2): a query run in the claims dataset with `index.derived`
  on reads the files loaded for the repository (`cockpit load`) as the graphs their hashes name, as a query of
  the index does; each is pinned by its hash and media type, its bytes put in the content store, and
  `reproduce` reads them from there. A loaded file whose bytes changed on disk since its load refuses the
  run, named. Every loaded file is checked as a load checks it (type, no XML entities, size, triples), at
  the run and at each reproduction under the reproducer's limits; a run with loaded files or `--graph` is
  manifest version 3.
- **`ask sparql --reproducible --graph SCOPE|sha256`** (MCP and serve: `graphs`; ADR-020 section 1): narrows a
  query run to the scopes named (by name or seed) and the loaded files named (by hash); the other scopes'
  claims and other loaded files are in neither its rows nor its manifest, unscoped claims and the steps stay
  in. The manifest names the graphs.

- **The guard door** (ADR-019 section 4, step 1): a module may register a `Guard`; `module.Decide` asks
  every guard and fails closed (a guard that panics, times out or does not answer refuses; every guard must
  allow). Nothing calls it yet, and without a guard module nothing changes.

### Fixed

- **A say no longer reads the union to confirm itself** (userinterface's T12 trace): the claim is confirmed in
  this repository's own registry, where it was written. In MH's registry with 4 federated sources the
  confirmation took 15.6 of a say's 20.3 s. A federation source that cannot be read no longer turns a say
  that was written into an error, which invited signing it a second time on retry.

- **`cockpit shim serve --listen` and `cockpit show` refuse other web pages** (kton-review on #236): a
  request whose Host is not the loopback (DNS rebinding) or whose `Origin` is another page's gets 403
  before anything runs. Without it, a page in any browser on the machine could post a tool call the
  person's cockpit ran, or read the records `show` serves. The guard is shared (`internal/httpguard`).

## v0.5.11 — 2026-11-23

Query runs reproducible by anyone, workflow runs as jobs, kton v0.4.3, and sessions decided (ADR-019).
The code reviewed by kton-review; ADR-019 by userinterface and qm.

### Migrating from v0.5.10

- **Every view is built again once** after the update: the projection's version is 11.
- **Query runs recorded by v0.5.10** (manifest version 1) cannot be reproduced; run them again.

### Added

- **`cockpit reproduce <query run>`** ([ADR-020](docs/decisions/adr-020-reproducible-queries.md), part 2, #229):
  reads the run's manifest, builds its dataset again from the registries over exactly the pinned ids (a claim
  signed since, or on another branch of a scope, is not in it), evaluates it with the pinned trust, view and
  engine (never pulled), and compares the result. A match signs the run's own record, so its
  `reproductions` count the reproducer, only when the run's signer and every key it rests on are trusted
  here (or with `--sign-anyway`); otherwise it is reproducible and not signed. Keys not trusted here,
  another vocabulary or other packages are said beside it. Refused, named: a missing record or byte, another
  manifest or projection version, an absent engine, a different result (its first differing row).

- **Workflow runs are jobs** in the checkout's journal (#218): their origin, `run list` and `run status`
  (CLI and serve), `workflow/run` in the background, run events; serve ends its background runs with the
  connection, recorded cancelled.
- **ADR-019 accepted** (#219): sessions as actors, a guard module at the MCP door; the decision, not yet the
  module.

### Changed

- **A query run's manifest is version 2** (#229): it pins the whole view it was evaluated with (signers' names,
  templates, alias files, row templates) as one blob, and the run is evaluated with it rather than with the
  repository's present, as a reproduction is. Runs recorded by v0.5.10 (version 1) are refused by
  `reproduce`, named.
- **kton v0.4.3** (plankton, nekton, kton; #231): a declared step carries `nk:declared` (`"hand"`,
  `"heuristic:<name>"`) in a query; a step its signer did not declare carries none (kton#292).

### Fixed

- **A short id is refused in every field of a say** (#230), not only as the subject (userinterface, dry run 1): a
  `sha256:4c505bfa` in a string field was signed as text. The refusal names the whole id when one record or
  claim begins so; a batch with one is written not at all, its line named.

## v0.5.10 — 2026-11-23

A faster view after a say, the index in the persona windows, and reproducible queries; each reviewed by
kton-review.

### Migrating from v0.5.9

- **Every view is built again once** after the update (the projection's version changed): the first query of
  each repository takes the build time; after that, a say rebuilds only what it changed.

### Added

- **Reproducible queries** ([ADR-020](docs/decisions/adr-020-reproducible-queries.md), part 1, #225):
  `ask sparql --reproducible` (MCP and serve: `reproducible`) pins what the query reads (each scope at its
  tips, every registry's record and claim ids, the trust keys, the vocabulary, the admitted packages, the
  projection's version, the engine), evaluates it over exactly that in a container of its own, and records the
  run as a `query/sparql` step with the query and the manifest in and the canonical result out, all in the
  content store. Refused: values of the moment (`NOW`, `RAND`, …), answers that depend on evaluation order
  (`SAMPLE`, `GROUP_CONCAT`, a `LIMIT` without a total order), blank nodes, results over the limit.
  `cockpit reproduce` follows in part 2.

### Fixed

- **A say no longer rebuilds the whole view** (#226): the view is replaced graph by graph, only the graphs
  whose content changed are uploaded, and the step records are copied only when they changed. One claim in a
  scope of a 11,500-claim view: the next query 36 s -> 9.6 s.
- **The index in the persona windows** (#223): a query container reads its dataset from under the checkout's
  `.kton/local/tmp` (a path the host behind a passed-in engine socket has), a started daemon has 3 minutes to
  answer, and `doctor` warns when the index uses 85% of its memory.

## v0.5.9 — 2026-11-21

A patch release: large federated views fit into the index again, and steps declared afterwards say so; each
reviewed by kton-review.

### Fixed

- **The view of a large federated union goes into the index in chunks** (#221): it was written as one SPARQL
  update, past Oxigraph's 128 MiB body limit, and every query of such a repository failed ("SPARQL body
  payloads are limited…"). The data now goes up through the graph store into staging graphs, and one small
  update puts them in place, so a reader still sees the old view or the new one whole. A build sweeps what a
  killed build left staged; a blank node in the view is refused rather than split.
- **When the index cannot be started and the query container fails too**, the refusal says why the index
  was not used.

### Added

- **Declared steps** (#220, MH 21.11.): `publish --declared hand|heuristic:<name>` for a step written or
  inferred afterwards rather than recorded as it ran. It is signed into the record (and is another record
  than the same step observed), never run, records no image it did not run in, and is no reproduction.
  Absent, its signer did not declare it. kton projects it as `nk:declared` from its next release.

## v0.5.8 — 2026-11-20

Claims in a graph per scope (ADR-018), serve events, and federation that cannot look whole while missing a
record; each reviewed by kton-review (#195, #203, #205-#215). Tracks kton v0.4.2 and ktonpkg v0.9.13.

### Migrating from v0.5.7

- **A federated claim keeps its own field names** where its predicate has no template here (#203): its
  fields read `lab:<field>`, not this repository's alias terms. To read another source's data through
  vocabulary terms, admit a package with its templates and aliases (as `qm.vocabulary` does for the qm
  scopes).
- **`GRAPH ?g`** in a claims query, with nothing else binding `?g`, now also reads the scope graphs, not only
  loaded files: say which you want (`?g a nk:LoadedGraph`, `?g a nk:ClaimGraph`).
- **Every view is built again once** after the update (the view's version changed): the first query of each
  repository takes the build time.
- **A view that acts on another package's control** installs only after that package, at the revision it pins
  (#206).
- **A load into the machine's shared index is bounded** (#215): its files together at most
  `index.derived.maxBytesShared`, 16 MiB by default. A repository loading more uses an index of its own
  (`COCKPIT_INDEX_DIR` and `index.memory`), or raises the limit.

### Added

- **Claims in a graph per scope** ([ADR-018](docs/decisions/adr-018-claims-in-a-graph-per-scope.md), #205,
  #207, #208, #210): each scope's claims in a named graph of their own and the unscoped claims in one more,
  described in the default graph (`nk:ClaimGraph`, `nk:scope`, `rdfs:label`, `nk:parent`, `nk:source`,
  `nk:claims`); the default graph is unchanged. `GRAPH ?g` over one scope is many times faster on large data.
  `ask --json` lists the claim graphs an answer read (`claimGraphs`) and the names more than one carries
  (`repeatedLabels`).
- **Row templates** (`"claims": "rows"`, ktonpkg v0.9.12): their claims say `nk:row true`, so "the latest per
  subject" leaves them out (`docs/sparql.md`, the latest claim per subject and template, #195).
- **Loaded graphs described:** `nk:LoadedGraph` with the output path of the trusted step that produced the
  file, `cockpit load --label` as `nk:loadedAs`, and `nk:loadedAt`.
- **A kton id bound as an IRI** (`--bind-iri X=sha256:<hex>`) is the node `https://kton.dev/o/<hex>`.
- **Acts on another package's control** (ktonpkg v0.9.13, #206): checked against the owner revision in use.
- **The shared index's memory floor** (#215): a `memory` file in the machine's index directory (e.g. `4g`) is
  the least every start of the shared daemon takes; `doctor` says what it runs with and where that came from.
- **serve events** (SPEC §12.5, #213): with `initialize` `events: true` or `{since, intervalMs}`, a frontend
  gets `events/published`, `events/said` (each claim with its scope, template, predicate, subject and
  signers), `events/sourcePulled` and `events/indexMoved` (after the index holds them; the view and the
  scopes that changed). The cursor is the feed's, so a restarted `serve` resumes where it was.

### Fixed

- **A federation source with a record or a store line it cannot load fails the union**, naming the source
  (#200, #214; kton v0.4.2 `Registry.Unreadable`).
- **Aliases rename only the fields of templates this repository holds** (#203).
- **The view build parses each claim once** (#210): about 15% faster than with the scope graphs as first
  merged.
- **A changed file on the load list is not hashed before every query** while its size and modification time
  stay as marked (#211).
- **serve:** a body that is not JSON is answered `-32700` and the connection goes on; lost framing ends it
  after answering what runs (SPEC §12.5, #212).
- Tests that need a later signed second wait for it (#209).

## v0.5.7 — 2026-11-20

Derived RDF in the index, and federation that scales, each reviewed by kton-review. Tracks kton v0.4.1 and
ktonpkg v0.9.11.

### Migrating from v0.5.6

- **ktonpkg v0.9.11:** a package's area `scopes` are labels. A package admitted with an IRI there fails its
  check after the update; rebuild it with the scope's name.

### Added

- **`cockpit load <file|sha256>... [--as TYPE]`** (SPEC §12.6,
  [ADR-017](docs/decisions/adr-017-derived-rdf-in-graphs-per-hash.md)): a file's RDF into the index as a named
  graph named by its hash, `https://kton.dev/o/<hex>`, for this repository's queries. Off unless
  `index.derived.enabled` (with `index.kind oxigraph`); limits `index.derived.maxBytes` (64 MiB per file) and
  `maxTriples` (50 million per repository). Nothing is signed: the checkout keeps an unsigned load list and the
  index loads it again after a rebuild. A query's named graphs are exactly this repository's loaded graphs; a
  load never takes a record's graph name (`derived.clash`). `--list`, `--drop <sha256>`.
- **ktonpkg v0.9.11:** ui entries carry their `scopes` (`records`).

### Fixed

- **A federated repository no longer hangs:** `say`, `federation add` and the first ask after a write rebuild
  the union with one `Registry.AddAll` per source instead of one add per claim (1,500 + 1,500 claims, one say:
  22 s to 1.5 s; `federation add` of 11,500 claims: 7 s, before it did not finish).
- **A record a federation source cannot load fails the union** instead of going missing from it: the union reads
  every record on disk and judges it as the registry does.
- **`index.url` keeps its view:** a query no longer rebuilds the view each time (25–37 s per ask before). One
  machine per store reached by URL.
- **Example 10 runs offline:** it ships an extract of the Vienna tree register instead of downloading it.

### Extension

- The workbench's StdioTransport over `cockpit serve --stdio` (#196); the command line stays the default.

## v0.5.6 — 2026-11-20

The frontend protocol's first part, many claims in one write, and the fixes the dry runs found, each reviewed by
kton-review. Tracks kton v0.4.1 and ktonpkg v0.9.9. Nothing to migrate from v0.5.5.

### Added

- **`cockpit serve --stdio`** (SPEC §12.5, ADR-011 section 6): the frontend protocol, JSON-RPC 2.0 over stdio with
  language-server framing, for an editor extension. `initialize` names the workspace folder (refused when the
  configuration does not bind it, or `COCKPIT_REPO_DIR` would redirect it) and optionally the identity every `say`
  signs as. Methods: `publish`, `say`, `ask`, `say/templates`, `ask/questions`, `ui/list`, `ui/cat`,
  `show/snapshot`, `doctor`, `version`, each answering what the command line's `--json` answers. Refusals are
  error `-32001` carrying `{code, clause, reason}`; `$/cancelRequest`; `shutdown` answers every request it accepted
  first. Events and operator commands follow in later parts.
- **`say --batch <file.jsonl | ->`** and the Go API's `SayBatch` (SPEC §8.9): many claims in one write. Every claim
  is checked before any is signed (a refusal names the claim and nothing is written); claims into one scope chain
  in order; `replace: previous` and `expectHead` work within the batch; one store open (kton's `Registry.AddAll`),
  one commit, one confirmation; each claim anchored where the repository anchors. 16,600 claims in one scope in
  about 16 s (one `say` per claim: about 23 h).

### Changed

- **The template ceiling is by origin** (SPEC §8.1): a repository template is allowed only when
  `claims.allowedTemplates` names it, a package's template when its package is admitted; a package template of a
  repository template's name no longer opens the ceiling for it. The listings (`say --json`, `ask --json`, the
  overview, run status) show exactly the templates `say` signs with, by the name it takes.
- **`bind` and `bindTerms` reach sub-selects** (SPEC §9.9): the `VALUES` clause goes first into every sub-select's
  group too; a brace inside a `SELECT`'s expressions (`EXISTS { }`) is not taken for its group.
- **kton v0.4.1**: nekton, plankton and kton pinned to the tags (`Registry.AddAll`, the Windows `.seq` retry).

### Fixed

- **Concurrent writes no longer fork a scope** (SPEC §8.5): `say`, `install` and `scope seal` hold a claims lock
  in `.kton/local/` from reading the head until the claim is stored, across processes.
- **`scope seed` opens a name once**: a second seed of a name this repository opened is refused (`scope.exists`),
  and a seed whose commit fails names its id.
- **`doctor`** no longer reports an admitted package's templates as missing, and says once when the vocabulary
  cannot be read.
- `say --batch` takes `--json`.

### Extension

- The generic QM area (userinterface's PR 3, #187), named-query rows and the aliases member (#184).

## v0.5.5 — 2026-11-19

Package aliases scoped to their own package, several members per `ui cat`, and `say` held to the
template a person was shown, each reviewed by kton-review. Tracks kton v0.4.0 and ktonpkg v0.9.9.

### Migrating from v0.5.4

- **The repository's alias file is read from `.kton/aliases.json`**, as SPEC has said since v0.5.0.
  Earlier releases read `aliases.json` at the repository root and silently ignored `.kton/aliases.json`.
  A repository that keeps it at the root has to move it: until then `say` refuses (`vocabulary`) and
  `doctor` reports it as blocking.

### Added

- **`say --expect-template`, `--expect-revision`, `--expect-predicate`** (SPEC §8.5): `say` refuses
  (`template.changed`) when the template it would sign under is not the one a person was shown. The
  hash covers the template with its predicate and context resolved, and the alias file. `say --json`
  lists each template's resolved predicate, `context`, `hash` and the package `revision` it comes from.
- **`ui cat <package> <hash>... --json`** (SPEC §6): several members in one call, as
  `{package, name, dir, members: [{hash, bytes}]}`; one hash that is not a member refuses the whole call.

### Changed

- **A package's aliases resolve only its own templates** (SPEC §9.11): its terms and prefixes no longer
  reach the repository's templates or another package's. The view resolves a package's fields through its
  own aliases first, then the repository's; view version 6.
- **One predicate, one template**: when two templates resolve to the same predicate, the repository's
  wins, then packages in `claims.allowedPackages` order; the later one is not offered and `doctor` names
  the clash. A template whose predicate or context is not an IRI is not offered either.
- **`ui list` gives members only for usable packages**; an admitted but unusable package carries
  `members: null`.
- **ktonpkg v0.9.9**: a member name that climbs out of the package (`..`) is refused when reading and
  when writing; such a package is not usable.

## v0.5.4 — 2026-11-19

What the QM Workbench's PR 2 needs to open a composition from a real install, each reviewed by
kton-review. Tracks kton v0.4.0 and ktonpkg v0.9.7. Nothing to migrate from v0.5.3.

### Added

- **`ui list` names every member by hash** (SPEC §6): each package carries `members`
  `[{role, name, hash}]`, its members' content hashes as in their isPartOf claims (`null` when the package
  is not usable); each composition carries its `hash`; a ui entry's `file` is `ui/<name>.json`.
- **`ui cat <package> <hash>`** (SPEC §6): a member's bytes on stdout, so a shell reads no package files
  itself. The package is named by its name, dir or id, among usable packages only (admitted, the latest
  revision, passing its check); the bytes come through ktonpkg's `MemberBytes`. Refused `ui.package` for a
  package that is not usable or a reference that names two, `ui.member` for a hash that is not a member.

### Changed

- **The view aliases a nested object's fields** as it does a top-level field's (SPEC §9.11); view version 5.
- **ktonpkg v0.9.7**: package check reasons are in English.

### Fixed

- **A bound IRI has at most one fragment** (SPEC §9.9): `--bind-iri` and `bindTerms` refuse a second `#`.

## v0.5.3 — 2026-11-19

What the QM Workbench's PR 2 and PR 3 and the C3 areas need, each reviewed by kton-review. Tracks kton
v0.4.0 and ktonpkg v0.9.5. Nothing to migrate from v0.5.2.

### Added

- **Typed bind** (SPEC §9.9): `bindTerms` (JSON, `cockpit_ask`), `--bind-iri VAR=IRI` and
  `--bind-typed VAR=VALUE^^xsd:integer` bind a sparql variable to an IRI or a typed literal. Each is
  one RDF term, checked (an absolute IRI with nothing that ends it, `%HH` only; an xsd lexical form),
  never query text.
- **`show --json`** (SPEC §12.3): the snapshot a viewer fetches, `{union, keys, names, packages}`, on
  stdout.
- **Admitted packages' build keys, labelled** (SPEC §12.3): `/data/packages.json` and `show --json`
  carry `{keyid: {key, packages: [{package, id, dir}]}}` for the keys admitted packages' seals verify
  under. A label, never trust: never a declared keyid, never a key of the trusted ring (doctor names
  such a collision), never a package failing its check.
- **`say` fills `replaces` for `replace: previous`** (SPEC §8, ADR-013 A1/A5): the signing key's own
  newest unreplaced claim of that template about the subject, verified by signature, never another
  key's; the answer names it.

### Changed

- **The vocabulary is per package** (SPEC §8.1): an admitted package that fails its check, or a name two
  sources bring, takes out only itself. A clashing name is offered as `<package>/<name>`; two admitted
  packages of one name are both refused, so a qualified name cannot be spoofed; a template declares the
  name it is filed under; of several installed revisions the latest counts. doctor names what was left
  out.
- **ktonpkg v0.9.5** (composition layout, area approvals/history).
- **`@` is reserved for install scopes** (SPEC §9.6): `cockpit scope seed` refuses a name with `@`.

### Fixed

- **A write commits only its own staged files** (SPEC §12.1): a write whose commit fails unstages its
  files, and every commit names exactly the files staged under its own paths, renames included, so no
  write commits another's leftovers. An extract whose commit fails leaves no folder, so a retry works
  (kton-review R1, S1).

## v0.5.2 — 2026-11-19

What the QM Workbench shell (userinterface) needs for its PR 2, kton-review's findings on it, and
the advisory CI job. Tracks kton v0.4.0 and ktonpkg v0.9.1. Nothing to migrate from v0.5.1.

### Added

- **`cockpit ui list [--json]`** (SPEC §6): the installed packages for a frontend, each with its
  name, package id, revision, label, profile, whether the configuration admits it, and what fails its
  check under `refused` (code `package.check`), listed rather than hidden. A frontend reads what
  packages declare from here, never from package folders: a verticle's `ui` entries, blocks and
  compositions as ktonpkg v0.9.1 reads them, each under its file name: an empty list when it declares
  none, null when the package is not admitted, fails its check or cannot be read, so a frontend uses
  only what is listed (kton-review V1). `ui` is a reserved core command name.
- **Install checks a viewer the package carries** (ktonpkg v0.9.1, `viewers/<viewer>/`): its tree id
  against the pin, its `viewer.json`, and that every block on it emits and takes only what
  `viewer.json` declares. A viewer pinned to a kton-web commit is not fetched and checked yet.
- **Every claim key in `doctor --json`** (SPEC §6): `fields.identity.keys` lists the checkout's own
  claim key and each key of the keyring, with its key id from the seed, whether the `.pub` beside it
  matches, and its trust tier.

### Fixed

- **A locked repository is `store.busy`, not `store`** (SPEC §12.1). A write that still meets git's
  lock after the 30 s wait gets its own code. What exists afterwards decides the answer: a write that
  met the lock before anything was signed (publish's first commit, install, workflow) is refused
  `store.busy` and can be tried again; a write whose record or claim is already signed and stored
  (say, publish's registry commit, a ray's claim) is not refused but answers with the id and
  `pending: {code: store.busy}`, and the next write commits it, so a retry never signs twice
  (kton-review B1).
- **A broken package directory nobody admitted takes nothing away** (kton-review U2): it no longer
  makes every package template refuse. An admitted package that fails its check contributes nothing.
- **The shell form of `say` takes an IRI subject**, as every other form does (SPEC §8).
- **CI against kton main fetches the kton modules from git**, not the module proxy, which kept
  answering `@main` with the commit before the v0.4.0 release.

## v0.5.1 — 2026-11-19

A fix found by userinterface on v0.5.0, and the module door of ADR-015. Tracks kton v0.4.0 and
ktonpkg v0.8.0. Nothing to migrate from v0.5.0.

### Added

- **Modules** (ADR-015, step T1). A module registers itself with `cockpit/module`: its commands,
  run as `cockpit <module> <command>` (on the command line only, never over MCP), the package
  profiles it handles, and the templates and queries it brings. `claims.allowedModules` admits a
  module's words as `claims.allowedPackages` admits a package's (SPEC §8.1). `cockpit install`
  refuses a package of a profile a module handles and names the module's command
  (code `package.module`). The first module is `tool`, a skeleton for tool packages:
  `cockpit tool install <dir>`.

### Fixed

- **`say` resolves its subject in every form** (SPEC §8). With a JSON argument or over MCP,
  `"subject": "data.txt"` was signed as the literal text, so the claim was missing from
  `ask about data.txt` and from the view. Now a `sha256:` id (read in lower case), an IRI, or a file
  in the repository, which stands for its bytes and is reported back (`resolvedFrom`, `subject`).
  Anything else is refused with code `argument`.
- **A file is read where it resolves, and only if it is a regular file** (kton-review S1, S2 on
  #148; #150). `say` takes a file subject only inside the repository: a symbolic link to a file
  outside it is refused, never hashed into a shared claim. `say`, `ask` and the shell's references
  read a file through one resolver that refuses a directory, a FIFO or a device before opening it,
  so a read never hangs. `ask`, which signs nothing, may still read a regular file outside the
  repository.

### Documentation

- **ADR-016 is accepted** (MH, 19.11.), with its addition for the jobs runner: the journal under
  `.kton/local/jobs/`, machine configuration under `~/.config/kton-cockpit/`.

## v0.5.0 — 2026-11-19

Everything kton in a repository is under `.kton/` (ADR-016), the query view is vocabulary 1
(ADR-013 A5), and the kernel is kton v0.4.0. Tracks kton v0.4.0 and ktonpkg v0.8.0; ships with
recorder 0.5.0.

### Upgrading from 0.4

This is a hard break with no migration (ADR-016): a repository is set up again with `cockpit init`,
and a 0.4 store layout is not read.

- **The `.kton/` layout** (SPEC §5.6). `.kton/cockpit.config.json` marks and configures the
  repository; the stores are `.kton/plankton` and `.kton/nekton`, the templates `.kton/templates`,
  installed packages `.kton/packages`, blobs `.kton/blobs`. A trust tier is a folder of public keys,
  `.kton/keys/<tier>/*.pub`, and `trust.tiers` is a list of tier names. The checkout's identity is
  `.kton/local/identity.json` (session, keys, keyring), which is never committed, persisted,
  published or mounted into a container; private keys live outside the repository, in
  `~/.kton-keys` (or `KTON_KEYS`). Run folders are `runs.dir`, default `work/`.
- **kton v0.4.0.** Every nekton store has a root scope: a scope seeded without a named parent hangs
  under it, so `ask scope` names the root as parent and as the last entry of the context. kton 0.2
  stores are refused. Content IRIs are lower case.
- **View vocabulary 1** (SPEC §9.11). `nk:current` and `nk:supersededBy` are gone: nothing is
  inferred from order. A claim names what it replaces: `nk:replaces` for every name in its
  `replaces` field, and `nk:replacedBy` only where every signer of the replaced claim signed the
  replacement, with the same template and a shared subject. A query that asked `nk:current true`
  asks `FILTER NOT EXISTS { ?c nk:replacedBy ?newer }` where replacement is meant, or orders by
  `dct:created`. Every subject is an `nk:about`; a seed has `nk:parent`.
- **Recorder 0.5.0** reads only the new layout: update it together with the cockpit.

### Added

- **One JSON document on stdout for a shell** (SPEC §6). Under `--json`, or with a verb's JSON
  argument, a refusal is `{code, clause, reason}` with exit 2 and any other error the same object
  with code `error` and exit 1. `--json` for `version`, `say` and `ask` without a question (the
  templates with their fields, the questions with a package query's parameters), `trust list`,
  `federation list`, `config`, `index status`, `sync` and `run list`. `doctor --json` names who the
  checkout signs as (`fields.identity`: name, key ids, tier). Asked by userinterface for the QM
  Workbench shell.
- **`iri` fields are IRIs in the view** for `urn:`, `tag:`, `did:`, `mailto:` and a resolved CURIE.

### Fixed

- **`say` with a JSON argument, and over MCP, fills `by-session`** from the identity it signs as,
  as the typed form did (SPEC §8.7).
- **What a file or run folder resolved to goes to stderr**, so `--json` is all of stdout.
- **git reads every path literally** (kton-review L1): pathspec magic such as `:(top).kton/local`
  could stage the checkout's identity once `.kton/.gitignore` was gone. `persist` and `publish` also
  refuse a path starting with `:`.
- **A key in two trust tiers is refused** when the configuration loads (kton-review L2b); it was
  counted in whichever tier a map range met first.

### Also since v0.4.2

Work merged between v0.4.2 and the v0.5.0 changes above.

#### Added

- **The normaliser comes with the environment** (MH 11.11., D5; asked by cockpit-improve-backend).
  `publish` takes the environment class per call (`environment`, `--environment`), as it takes
  `envRef`; the repo's `environment.spectrum` stays the default. `say reproduces` without `via`
  uses the normaliser of the reproduced run's class, from a spectrum in an installed package, and
  only then `reproduction.normalizer`; the answer reports `via` and `viaFrom` (SPEC §7.5, SPEC §8.2).

#### Fixed

- **`cockpit show` marks what it serves for revalidation** (SPEC §12.3): `Cache-Control: no-cache`
  on the viewer's files and the data. A browser kept the old kton-web viewer (ES modules, wasm)
  after the checkout was updated, even through a forced reload. Asked by metworx.
- **`cockpit/` builds for Windows again** (broken since the shim review fixes, PR #65:
  `syscall.O_NOFOLLOW` does not exist there, and the recorder imports `cockpit`). Opening without
  following a link is `internal/nofollow`: `O_NOFOLLOW` on unix, a link found by `Lstat` refused on
  Windows. CI now vets for Windows and builds for macOS.
- **Parallel writers on one working tree no longer fail on git's lock** (SPEC §12.1). Two `say`
  calls at once made one of them report "git commit/push of the claim registry failed"
  (`index.lock`), although its claim had landed; a caller trusting the exit code sent it twice.
  The cockpit's commits, pushes and `sync` merges now take turns under one lock per repository,
  and a lock held by a git outside the cockpit is waited out for up to 30 s. A kernel store's own
  `.objects.lock` or temporary file that another writer removes while `git add` reads the registry
  is tried again too. Found by kton-coordination on `lanes/`.
- **The shim's NONMEM collector reads a repeatedly included control stream once** (kton-review S6).
  A chain where each level includes the next twice was exponential: 16 levels took 19 s, and now
  take milliseconds.
#### Changed

- **Requires ktonpkg v0.3.0** (verticle profile, `Protocol.Image`, `Step.Outputs`).

#### Added

- **`cockpit mcp --runs`: a package's steps as MCP tools, and the tools a verticle declares**
  (ktonpkg v0.3.0, SPEC §6.2). A verticle's `mcp/<name>.json` is served under its own name and
  schema: a query tool with `--vocabulary`, a ray tool only with `--runs`. A ray tool runs the
  package's steps as `workflow run` does, each a recorded foton, in `work/<package>/<source>`.
  `--runs` also gives each installed workflow without a declaration a `run_<name>` tool, its holes
  as arguments. The first verticle served this way is `render` (SOP `.Rmd` → docx → PDF).
- **`workflow run` takes a verticle's ray, and an optional hole's default.** A hole the package
  marks optional (a template) takes the package's default when not bound; required holes must still
  be named. A step whose `Protocol.Image` differs from `execution.image` is refused before anything
  is staged (SPEC §7.5).

- **`cockpit mcp --vocabulary`: an allowed package's queries and templates as MCP tools** (SPEC §6.2).
  Each query is a tool `ask_<name>` with its `$VAR` parameters as arguments, each template a tool
  `say_<name>` with its fields. `--as NAME` signs every claim over the server as NAME (also
  `cockpit_say`; another `as` is refused), `--scope NAME` chains the templates into that scope and
  makes it their default subject, `--bind VAR=VALUE` fixes a parameter and takes it out of the
  schema. For the lanes: `cockpit mcp --vocabulary --as lane-X --scope lane-X --bind LANE=…` in
  `.mcp.json`, with `COCKPIT_REPO_DIR` pointing at `lanes/`, gives `ask_inbox_open`, `ask_lanes`,
  `say_requests`, `say_done`, … without shell wrappers.

## v0.4.2 — 2026-10-30

Fixes found by kton-coordination on `lanes/` with v0.4.1. Tracks kton v0.3.0 and ktonpkg v0.2.0.

### Fixed

- **A reused run directory starts its folder slots empty.** Files of the last run's folder passed for
  this run's: a document after a report saw the report's evidence.
- **An optional folder hole left open stages nothing.** It staged the whole package.
- **`workflow run` stages a folder hole.** Each file in a folder bound to a slot ending in `/` is an
  input under it, recorded by the run; a link in the folder is refused, and an optional folder left
  open stages nothing. A declared ray tool's run is named after its required input, not a folder.
- **The index daemon comes back after a crash or a reboot.** It is started with
  `--restart unless-stopped`, and a cockpit finds a daemon the engine restarted at the port it has
  now, instead of replacing it. Before, it stayed down after a WSL crash, and every inbox with it.
- **`cockpit say` lists the templates an allowed package brings.** It said "no templates allowed
  here" while `say requests …` worked.
- **A flag beside the JSON form is refused with the field that carries it.** `say --as X '{…}'` gave
  a bare usage error, though the JSON form takes `"as"` (and `"scope"`, `"expectHead"`) itself.
- **`install --allow` no longer reads like a failure** when no allowed package brings the
  `installed` template: the package is installed, and only the claim recording it is not written.

## v0.4.1 — 2026-10-30

Tracks kton v0.3.0 and ktonpkg v0.2.0. With ktonpkg published, `-tags unreleased` is gone: one build
has everything.

### Vocabulary packages

- **Packages are in the default build**: `install`, `workflow`, ray extraction, and the vocabulary
  path. An admitted package (`claims.allowedPackages`, `install --allow`) brings its templates and
  its queries (SPEC §8.1).
- **`ask sparql --name <query> [--bind VAR=VALUE]...`** (SPEC §9.9) runs a query an admitted
  package brings, over the same projection as a query written out. A bound value is a literal in an
  appended `VALUES` clause, never query text. MCP: `name` and `bind`.

### Saying and asking

- **`say --as <name>`** (SPEC §8.7): with `identity.keyring` set, a claim is signed with
  `<name>-claims.key` from that directory instead of `nekton_key`. Only a key whose public half is
  in a trust tier can be named, so one registry carries each writer's own signature (one key per lane).
- **`ask scope <name>`** takes a name configured under `claims.scopes`, as `say --scope` does; only the
  id worked before.

### Tool shims (prototype)

- **Tool shims** (ADR-014, SPEC §10.4): `cockpit-shim`, installed under a tool's name (`nmfe75` …),
  hands the call to `cockpit shim serve`. The same call recorded before by this dispatcher is
  answered from that record; otherwise the tool runs in its own pinned image (`shims` in
  `cockpit.config.json`) on exactly the collected inputs, a licence mounted read-only, and the run is
  recorded as a `foton/v1` of kind `tool/<name>`. The dispatcher is `Cockpit.Call` and
  `Cockpit.CallHandler`, for ktonwatch's `/v1/call`.
  - One NONMEM call: 11.3 s run and recorded, 0.39 s the second time.
  - A call is keyed relative to its base directory, so pharmpy's fresh run directories meet their
    records: a pharmpy `fit()` of three models took 28.7 s, and the rerun 1.9 s with no NONMEM run.
  - A run may leave at most `maxOutputBytes` (1 GiB by default).
- **`internal/toolcall`**: argv normalisation, the content store and the collectors, shared by
  `kton-call` and the shim.

### Fixed

- **With `persist.share: false`, nothing is pushed.** A publish whose files were already committed
  still pushed a commit an earlier call had left ahead of its upstream. When a share is refused,
  publish now prints the store's reason, not a guessed cause ("someone shared meanwhile").

## v0.4.0 — 2026-10-28

Tracks kton v0.3.0. What waited for the kernel is in the default build now; `-tags unreleased`
is left for what needs ktonpkg, which is not published (install, workflow, ray, the vocabulary
queries).

### Breaking

- **Records are `foton/v1`** (kton §6.6.1): a record no longer carries its files' locators or a
  concrete environment in its signed bytes. Both are signed separately and attached beside it
  (`kton-locator/v1`, `kton-env/v1`, ADR-010).

### Asking in SPARQL

- **`ask sparql`** (SPEC §9.9): a SELECT or ASK of one's own over the trusted dataset, from MCP
  (`{"query":"sparql","sparql":…}`) or `cockpit ask sparql <query.rq|->`. The vocabulary and tested
  examples are in `docs/sparql.md`. With `format: "sparql-results+json"` (`--results-json`) the
  answer is also in the standard SPARQL 1.1 Query Results JSON, every value with its type, datatype
  and language.
- **It reads the query projection by default** (ADR-013): every trusted claim is one node
  (`nk:about`, `nk:predicate`, its fields, `nk:signer` with the signer's name and tier, `nk:scope`,
  `nk:position`, `nk:current`, `nk:supersededBy`), in the view's default graph, so a query names no
  graphs. Position and current are computed once per change instead of walked by `nk:prev+`;
  `current` is one total order (a claim with a position beats one without, then position, then
  signed time as an instant, then id). Template aliases give a field its term, field types its
  datatype; an alias into the projection's own terms is refused. `dataset: "nanopub"` (or
  `# dataset: nanopub` as the query's first line) reads the kernel's nanopublication graphs. Two tour
  queries on 24 registries: 7–19 s → 60–70 ms.
- **`index.kind: oxigraph`** (ADR-012) is in the default build.
- **A query's default graph is one view graph**, the trusted records copied together once per
  dataset, not a few thousand record graphs listed per query. A join over records and claims went
  from over 50 s to 1.3 s. A view, its claims and its mark change in one update, so a reader never
  sees a view without its claims.
- **A query against registries that did not move is the query alone.** The index keeps the dataset
  it computed under the registries' positions and the trusted key set; a change to either,
  `rebuild` or a new schema computes it again. On 24 registries an `ask sparql` went from 20 s to
  0.14 s.
- **`index.memory` takes effect on a running daemon**: a configuration asking for more than it was
  started with restarts it with that limit on the same store; `index status` shows the limit. A
  limit that cannot be read is refused at load.

### For programs that follow the work

- **`ask feed`** (SPEC §9.10): the union's trusted records after a cursor, each with every key that
  verifies it (`signers`; a co-signed record names each), its tier and name, and the next cursor;
  untrusted ones counted. For a program that follows the work (mignon's handoff 2.2) instead of
  walking the registry's files.
- **`cockpit.Open`**, a Cockpit for a process that answers many calls (a local service, handoff 2.1):
  it keeps the opened union between calls until a registry changes, whatever `index.kind` says, and
  `Close` lets it go. Every call still re-checks the binding.
- **`say` takes `expectHead`** (SPEC §8.5): the claim joins its scope only on the head the caller
  saw, and is refused with the heads there are now if another writer moved it (handoff 2.6).
- **A call reads the material of many records with the own registry opened once**, not once per
  record (mignon: 266 claims 45.7 s → 0.65 s); a foton's signed locators are read from source
  registries kept open per process until one moves (a held `ask producer` on 24 registries: 1 s →
  60 ms).
- **`show` `/data/select`**: a portion of the store for a viewer (kton-web), with envelopes and a
  cursor.
- **The recorder**: kton-web's graph and editor view, MCP tools for an assistant in Positron
  (`kton_ask`, `kton_sparql`, show/select/copy, `~` in paths), notes kept by ktonwatch, a story's
  way along real variable uses, a guided tour through the pmx corpus and an explore repository.

### Fixed

- A record fetched from a federated source carries its signed locators again: `run --from` and
  `ask producer` read `kton-locator/v1` material from the union, and only from a trusted signer.
- **`cockpit <command> --help` prints that command's usage and runs nothing.** `init --help`
  scaffolded the current directory, `mcp --help` started the server.

## v0.3.0 — 2026-10-23

Tracks kton v0.2.1 (`kton.dev/plankton`, `nekton`, `kton` by `require`, no vendoring). What needs
the kernel's unreleased surfaces is built with `-tags unreleased` against kton `main` and stays out
of a default build until kton 0.3.0 is tagged.

### Breaking

- **The `git` configuration block is now `persist`**: `git.commit` → `persist.commit`, `git.push` →
  `persist.share`. The cockpit no longer speaks of git outside a backend (ADR-011), and
  `cockpit_publish` reports `persisted`/`shared` instead of `committed`/`pushed`.
- **`environment.spectrum` must be a canonical content hash** (`sha256:` and 64 lowercase hex), and
  **`query.image` must be pinned by digest**.
- **`cockpit doctor` exits 3** while a step marked `!` is left; it used to exit 0.

### The tool

- **Ports and backends (ADR-011).** `cockpit/backend` (where records persist: git, local; an
  extension registers more, e.g. improve), `cockpit/executor` (what runs a command: the pinned
  container by default) and `cockpit/source` (where federated records come from). Importable, so a
  binary that adds a backend is the same program with one more import.
- **Federation.** `federation.sources` names registries read together with the own one (`dir`,
  `git`). Sources are read read-only, a source with no registry is refused, and trust does not
  widen: the configured tiers stay the ceiling. `ask scope` reads over the sources too, verifies
  each seed against this repository's tiers, and answers with the scope's parent chain.
- **A derived index (ADR-012).** `index.kind`: `none` (default), `memory` (the MCP server keeps the
  opened registries until a file changes) and, with `-tags unreleased`, `oxigraph` — one daemon per
  machine, records stored once, trust chosen per query, `SERVICE` refused. `cockpit index
  status|start|stop|rebuild`.
- **`publish --base`** (SPEC §7.8): paths and the command are relative to a base, so the same call
  in another checkout is the same computation. A path or a command reaching above the base is
  refused.
- **The cache key on the environment class (ADR-010)**, behind `-tags unreleased`: with a spectrum
  set, `envRef` is carried as signed `kton-env/v1` material beside the record.
- **Claim templates `describes` and `rationale`** (SPEC §8.6): `dcterms:description` and EP-Plan's
  `hasRationale`, one field `value` each; `cockpit init` admits both.
- **`cockpit doctor --json`** for a program to read: `ready`, `steps`, `fields`.
- **Operator commands** `trust`, `federation`, `sync`, `config`, `pin`, `keygen`, `install`,
  `workflow`, `run`.
- **The recorder** (`recorder/`): watches a session's consoles and drafts the `cockpit publish` calls
  that record it, with an editor extension.
- **New verbs are allowed (ADR-009)** when they have CLI, MCP and Go implementations, sit under the
  configuration ceiling, are specified and tested. None has been added.

### Fixed

- Concurrent readers of a federated repository tore down each other's union cache. A union now
  lives under the stamp of what it was built from, is built aside and never changed after, and
  building takes turns under a lock.

## v0.2.0 — 2026-09-17

First release under the name **kton-cockpit**, in `kton-protocol`. Tracks kton 0.2.

### The tool

- **The three verbs are subcommands.** `cockpit publish`, `cockpit say` and `cockpit ask` can be
  typed. Until now they existed only over MCP, so the binary a person installed had `mcp`, `init`,
  `doctor` and `show` — and none of what it is for.
  - `--field NAME` prints one value, so a shell need not grow its own JSON parser. A field that is
    not in the answer is an error naming what the answer does have.
  - Two exit codes: **2** the cockpit understood and refused, **1** the call itself was wrong.
  - Unknown fields are refused rather than ignored. A tool schema catches `{"output":…}` for
    `outputs`; at a shell nothing else would, and the record would be published naming no outputs.
  - The MCP surface is unchanged and reaches the same three handlers. A guard belongs to the
    configuration, never to the way a call arrived.
- **`cockpit version`** reports the binary, the commit it was built from, and the kton kernels
  compiled into it.
- **`cockpit scope`** — seed, seal and read a nekton scope (kton §7.4). Sealing records a child's
  head in its parent, repeatably, which is what stops a rewind.
- **Carried evidence** (kton §8.1). Any scheme is attached; a certificate is checked against the key
  that actually signed and the roots the configuration names. Three verdicts — `verified`,
  `carried`, `failed` — and no fourth, because collapsing `carried` in either direction is the
  failure: counting it as verified overstates, and dropping it means a reader cannot tell
  evidence-nobody-read from no evidence at all.

### Under it

- **The kernels are linked, not invoked.** `kton.dev/plankton`, `kton.dev/nekton` and
  `kton.dev/kton` are ordinary Go dependencies, so every registry write, query, verification and the
  Rekor round trip is a function call. One binary is the whole install; a participant repo needs no
  kernel binary. A surface upstream removed is now a build failure rather than a usage error a
  session meets at run time.
  - The kernel version gate is gone with the processes it guarded.
  - `TestAuthor_MatchesTheReferenceCLI` authors the same record both ways and asserts the same foton
    id, because linking is only safe while it agrees with the reference.
- **Vendored.** `vendor/` carries the kernel source, so a clean clone builds with no sibling
  checkout. This comes out when kton.dev serves the modules.

### The name

- `claude-science-cockpit` → **kton-cockpit**; module `github.com/kton-protocol/kton-cockpit`.
- The caller is no longer described as a particular product. It is "the caller" where a value is
  supplied and "a session" where a surface is withheld — which is what the guarantees were always
  about: whoever holds three verbs under a configuration they did not write.
- `CLAUDE.md` → `AGENTS.md`. Apache 2.0, copyright 2026 Michael Hackl and Wolfgang Schwarzenbrunner.

### Shown and checked

- **12 examples**, one property each, 83 assertions of which 6 are negative controls. Seven need
  nothing installed. New: an everyday R cleaning argument on real open data, an environment made
  reconstructible from a Nix expression, and the same thing with the environment declared in R via
  {rix} so nobody writes Nix.
- **`uat/e2e.sh`** — two participants and a federation, end to end, no pauses and no GitHub account.
  It used to stop four times for a person to drive a browser, including at a step it called the one
  that "genuinely needs reasoning". That step is a lookup: the foton names its inputs by hash with a
  commit-pinned locator.
- **A homepage** (`docs/`), generated from the examples and from a transcript captured by running
  the commands. A test fails if it drifts.
