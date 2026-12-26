# Bug Log

Found-and-fixed issues, with the regression test that locks each fix in.

---

## 2026-12-26 — The inspector's content did not start at the top of the pane (vbx-v5n5)

**Symptom:** reported on 0.45.0: the bead detail pane's content did not start at the top. **Cause:** the inspector's
`ScrollView` had no identity per bead, so selecting another bead reused it with the previous bead's scroll offset,
and a short bead chosen after a long one opened part-way down; nothing pinned the content to the top edge either.
**Fix:** the content frame is `.topLeading` with an unbounded height, and the `ScrollView` is `.id(issue.id)`, so each
bead gets a fresh scroll position. **Regression test:** `InspectorTopAlignmentTests`, which asserts the header's ink in
the top band (`inkCoverage(in:)`). It guards the alignment; the offset carry-over cannot be reproduced headless, so
that half is held by the `.id` alone.

## 2026-12-26 — Bead links outside Markdown showed the arrow, not the pointing hand (vbx-1jeo)

**Symptom:** reported on 0.45.0: a bead id that is a link — in the inspector's dependency rows, Alerts, History,
Sprints, Triage, Plan, Insights and the risk panels — kept the arrow cursor, so it did not look clickable. **Cause:**
only Markdown links got the hand (`BeadLinkCursors`); `BeadLink` is a plain `Button` and set no cursor, and neither
did the export wizard's URL `Link`s. **Fix:** `BeadLink` applies `.linkCursor()`, a background `LinkCursorView` adding
a pointing-hand cursor rect, so no call site can forget it; the wizard's `Link`s apply it too. **Regression test:**
`BeadLinkPointerTests`.

---

## 2026-12-22 — `--export-pages` ignored `--label`, `--recipe` and `--graph-root` (vbx-3faz)

**Symptom:** `vbx-cli --export-pages DIR --label engine` on the demo fixture wrote all 18 beads where bv's bundle
holds the label's 6, and likewise under a recipe or a `--graph-root`. **Cause:** `exportPagesRequest` sent no scope,
and `export_site` read the unscoped view throughout; `parity-check.py` compared the bundle on no scoped run, so
nothing saw it. Under a scope `data/diff.json` also carried the unscoped envelope, in the agent brief as well.
**Fix:** the request carries the scope, and `export_site` builds bv's export context from it (see the work log).
**Regression test:** `TestExportSiteCarriesOnlyTheScope` (`site_test.go`), which fails on the old code for every
scope; `parity-check.py` compares the bundle under each scope, file by file.

## 2026-12-22 — `robotNow()` read the real clock in the local zone, where bv reads it in UTC (vbx-izvu)

**Symptom:** with `SOURCE_DATE_EPOCH` unset, every `generated_at` vbx wrote — `history.json`'s included — carried
the machine's zone offset (`2026-12-22T14:03:00+01:00`) where bv writes UTC (`2026-12-22T13:03:00Z`), and the pages
bundle's README footer named the local zone instead of `UTC`. No parity run saw it, because every one pins the clock.
**Cause:** `robotNow()` fell back to `time.Now()`; bv v0.30.0's falls back to `time.Now().UTC()`. **Fix:** the
fallback is `time.Now().UTC()`. The instant is unchanged, so no metric moves. **Regression test:**
`TestRobotNowIsUTCWithoutSourceDateEpoch` (`robot_test.go`), which fails on the old code in any zone, UTC included,
because a local time reports `time.Local` as its location.

## 2026-12-22 — `--graph-root` beside `--recipe` was rooted after the recipe in triage, next and the briefs (vbx-amqi)

**Symptom:** on the history fixture `--robot-triage --graph-root hist-1 --recipe actionable` exited 1 with "Root
issue not found: hist-1" where bv answers, and on the demo `--graph-root vbx-3 --recipe actionable` gave a different
triage `scope_hash`, and the priority and agent briefs a different capacity section and hygiene suggestions.
**Cause:** `triagePlan` kept bv's older triage-only root handling: it took the recipe-scoped view and graph scope,
checked the root against the beads the recipe credits unblocks to — which leaves out a closed root such as hist-1 —
and cut the subgraph out afterwards. bv v0.30.0's `scopeLoadedIssues` extracts the root's descendants *before* the
recipe, for every robot command, so handleRobotTriage's own extraction never runs. **Fix:** under a root,
`triagePlan` builds the rooted view and graph scope (the request's scope with its `--graph-root`), and triage, next,
drift and both briefs read that; the briefs name no root to the analysis, as bv's do. The subgraph-narrowing helpers
it made dead (`velocityWithinSubgraph`, `rootInScope`, `graphScope.rootSource`) are gone. **Regression test:**
`TestGraphRootUnderARecipeIsExtractedBeforeTheRecipeInTriage` (`data_hash_test.go`); `parity-check.py` compares
`--robot-triage`, `--robot-next`, `--priority-brief` and `--agent-brief` with `--graph-root` and `--recipe` over the
demo and history fixtures.

## 2026-12-21 — TOON nested an object under an anyOf list item one level too deep (vbx-qhsr)

**Symptom:** `vbx-cli --robot-schema --format toon` differed from bv's by 106 bytes: under an `anyOf` list of
objects the properties of an object that was an item's first field sat two levels under the key instead of one, and
JSON-schema refs such as `#/$defs/top_pick` were quoted where bv prints them bare. **Cause:** `writeToonListObject`
indented every continuation line of a list item's first field past the hyphen, which is right for an array's rows but
double-counts for an object's children; and `toonNeedsQuoting` treated a leading `#` as a trigger, which the TOON
spec and bv's `toon-go` do not. **Fix:** the extra indent applies to a first-field array only, and `#` no longer
quotes. **Regression test:** `TestTOONAnyOfListOfObjectsNesting` and the `#hash` case of `TestTOONQuotingRules`
(`toon_test.go`); `parity-check.py` now compares `--robot-schema --format toon` byte for byte.

## 2026-12-21 — HistoryView tests failed when run alone (vbx-8vr9)

**Symptom:** under `swift test --filter HistoryViewTests`, "The fixture inside this repository has a history of events"
and "A reload marks the correlation report stale" failed with `historyLoaded == false` and no error; both passed in the
full suite. **Cause:** `open` starts the correlation walk in the background, and the public `loadHistory()` returned
at its `historyLoading` guard while that walk was still running, so a caller that awaited it still saw an unloaded
report. The full suite's timing let the background walk finish first. **Fix:** `loadHistory()` awaits an in-flight
background walk before its own check. **Regression test:** `loadHistory waits for the walk the open started rather than
returning early` (`Tests/VBXUITests/HistoryViewTests.swift`), plus the two tests above, now stable under `--filter`.

## 2026-12-21 — Saving a recipe from the app deleted its bv 0.30 filters and export defaults (vbx-v71u.6)

**Symptom:** a `.beads/recipes/*.yaml` recipe using bv 0.30's `type`, `assignee` or `repo` filters, or an `export`
block, lost them the first time it was saved from the recipe editor — even saved untouched — so the recipe then selected
more beads than it was written to. Nothing reported it. **Cause:** the editor saves through the Swift model
(`Recipe`, `RecipeFilters`), which decoded only the keys bv 0.25 knew; `recipe_save` writes exactly the object it is
given, so every key the model did not hold was gone from the file. The editor's sort picker also lacked bv 0.30's
`status`, `assignee`, `impact`, `triage`, `risk`, `eta`, `slack` and `kcore`. **Fix:** the model carries the three
filters and a `RecipeExport`; the editor offers them as multi-select pickers drawn from the workspace (keeping any value
the workspace does not hold), and `RecipeSort.fields` is bv's `knownSortFields`. **Regression test:** `Saving a recipe
keeps every bv 0.30 key it did not touch` (`Tests/VBXUITests/RecipeTests.swift`), which writes a recipe using every key
in the engine's own YAML form and requires the file byte-identical after an untouched save, and changed in one line
after an edit.

## 2026-12-20 — Exporting a report took minutes on a large workspace (vbx-m39s.3)

**Symptom:** `export_report` took 34 s at 1,000 beads and over five minutes at 3,000. **Cause:** the report's suggestions
come from bv v0.30.0's `GenerateAllSuggestionsAt`, whose dependency branch lifts the detector's cap to `MaxInt` whenever
`CandidateIDs` is set — the report always sets it — then runs `GetCycleFreeSuggestions` over every match: one
depth-first search per suggestion, each clearing a map the size of the workspace, to keep the first twenty. The audit's
`bv --export` at 0.1 s was bv v0.29.1, which renders no decision intel and never reaches that path; v0.30.0's export
calls the same function. **Fix:** the engine's `generateSuggestions` runs bv's other detectors through bv's function and
the dependency branch itself, detecting under a growing cap and stopping the cycle filter once it holds the cap — both
forward-only over a total order, so the prefix is bv's. 3,000 beads now export in about five seconds, nearly all of it
bv's own detectors. **Regression tests:** `TestExportReportOnALargeWorkspaceIsFast` bounds the 3,000-bead export, and
`TestGenerateSuggestionsMatchesBV` holds the result byte-equal to bv's
(`Engine/bridge/engine/report_large_test.go`).

## 2026-12-20 — Selecting Alerts froze the app on a large workspace (vbx-m39s.2)

**Symptom:** on a 3,000-bead workspace, choosing the Alerts surface held the main actor for five seconds. **Cause:** the
list was a `LazyVStack` whose children were one `VStack` per severity, each holding every alert of that severity — so
the lazy stack had three children and every row, buttons and all, was laid out before the first frame. **Fix:** a
`Section` per severity, so the rows are the lazy stack's own children and only the visible ones are built: 0.06 s.
**Regression test:** `Selecting List or Alerts on a large workspace does not hold the main actor`
(`Tests/VBXUITests/MainActorStallAuditTests.swift`), which measures the stall with `MainActorStallProbe`.

## 2026-12-20 — A merge-commit PR labelled semver:minor was tagged a patch (vbx-6jt3)

**Symptom:** PR #207, merged as a merge commit (`7b4bc5d`) with five commits including two `feat:`, carried
`semver:minor` and was tagged 0.41.3, each commit listed `Change: patch`. **Cause:** `version-bump.sh` walked
`git log --no-merges` and read the PR number from a `(#N)` subject suffix. A merge-commit PR's own commits carry no
suffix (`no-pr-reference`, patch) and its `Merge pull request #N` commit, the only place the number is, was excluded.
Confirmed against 7b4bc5d's real history. **Fix:** the walk is `--first-parent`, so a PR is one entry however it
landed; a merge is read from `Merge pull request #N`, titled from its body, judged beads-only against its first
parent, and a merge with no PR number is skipped. 0.41.3 was left as tagged. **Regression test:** `test_version_bump`
in `scripts/test-packaging.py` ("a merge-commit PR's label sets the level").

## 2026-12-20 — A two-finger swipe did not pan the graph (vbx-81d6)

**Symptom:** in the Graph pane (⌘3) a two-finger trackpad swipe did nothing; drag-to-pan, the zoom buttons and the
pinch worked. **Cause:** the scroll reached the camera through an `NSEvent` local monitor that re-derived, from
`event.window` and `locationInWindow`, which window and rectangle a scroll belonged to — a second copy of AppKit's own
dispatch, which drops the event silently whenever the two disagree. In-process, every link after that match (the
camera, the redraw) was shown to work; the real swipe could not be injected here (no Accessibility permission), so the
exact disagreement was not observed. **Fix:** `GraphScrollCatcher`'s view takes the scroll through the window's
dispatch: `hitTest(_:)` answers only while `NSApp.currentEvent` is a scroll, and `scrollWheel(with:)` pans. Clicks,
hover and the pinch still fall through to SwiftUI. In the built app a scroll dispatched by the window over the graph
now moves the camera. **Regression tests:** `scrollReachesTheCatcherThroughTheWindow` and `catcherTakesOnlyScrolls`
(`Tests/VBXUITests/GraphGestureTests.swift`); the first fails on the monitor.

## 2026-12-20 — Selecting Flow froze the app on a large workspace (vbx-m39s.1)

**Symptom:** choosing the Flow surface on a workspace with a few hundred labels held the window for minutes. **Cause:**
not the engine — the label flow is read with the workspace — but the view: a `Grid` of one `Button` per cell, laid out
eagerly, and each cell's colour asked `LabelFlow.peakCount`, a walk of the whole matrix. O(N⁴) on the main actor; 240
labels took 7.5 s to lay out and about 150 s before a test rendering it returned. **Fix:** the peak is computed once
per body, rows sit in a `LazyVStack`, and each row's cells are one `Canvas`; clicks and a hover readout (the old
per-cell tooltip) map a point to a cell through `FlowMatrixGeometry`. A progress indicator replaces "No cross-label
flow" while the workspace is still loading. 240 labels now lay out in 0.05 s. **Regression tests:** `Selecting Flow on
240 labels lays out in well under a second`, `The large matrix still draws its heat map` and `A point maps to the cell
drawn under it` (`Tests/VBXUITests/FlowMatrixPerformanceTests.swift`).

## 2026-12-19 — A recipe's unblock credit ignored its type, assignee and repo filters (vbx-n8pu)

**Symptom:** under a recipe filtering on type, assignee or repo, a pick was credited with unblocking beads the recipe
excludes, so `--robot-plan`, `--robot-priority` and `--robot-triage` differed from bv v0.30.0. **Cause:** the engine's
unblock recipe copied only tags, exclude-tags and id prefix. **Fix:** it copies type, assignee and repo too.
**Regression tests:** `TestRecipeUnblockCreditHonoursTypeAssigneeAndRepoFilters` (`Engine/bridge/engine/data_hash_test.go`)
and the `mine.yml` recipe scope in `scripts/parity-check.py`.

## 2026-12-19 — `vbx-cli` exports ignored `--graph-root` (vbx-8051)

**Symptom:** `vbx-cli --export r.md --graph-root ID` exported every bead with exit 0, where bv v0.30.0 exports the
root's descendant subgraph (one bead for a leaf), and the `--diff-since` summary beside it described the whole project.
**Cause:** `exportRequest` sent no `graph_root` and the engine's `reportRequest` had no field for one. **Fix:** the
export takes the root: `reportSelection` runs bv's `scopeLoadedIssues` through `scopeSelection`, the analysis, drift and
diff read the same `scopeRequest`, the envelope's data hash is the subgraph's, and a root outside the scope is bv's
`Error: Root issue not found: ID`, exit 1. **Regression tests:** `TestGraphRootScopesTheExport`
(`Engine/bridge/engine/post_load_scope_test.go`) and eleven `--graph-root` export cases in `scripts/parity-check.py`
(demo and history fixtures, 0 diffs against bv v0.30.0).

## 2026-12-19 — Alerts, drift and diff analysed a recipe's selection alone, and stamped the wrong times (vbx-987b.1.7)

**Symptom:** against bv v0.27.0, `--robot-alerts` and `--robot-drift` under `--recipe` raised other alerts, `--robot-drift`
under `--label` or `--recipe` exited with another status, `--robot-diff` read `from_timestamp` as `0001-01-01T00:00:00Z`,
named no `to_revision`, and moved its metric deltas under a scope. **Cause:** bv 0.27 analyses the topology a recipe
selected from and lets only the selection be reported (`GraphIssues()` with `CandidateIDs` and `RecipeUnblockIDs`), counts
status from the analyzer's dependency-aware partition, takes betweenness from the active subgraph, compares a baseline
only with the scope it was saved under (`baseline_scope_mismatch` in `skipped_checks`), and stamps a diff's from side
with the revision's committer time; vbx kept the 0.26 reading of each. **Fix:** `graphscope.go` holds the one reading
(`graphScopeOf`, `measureScope`) that alerts, drift, `baseline_save` and `diff` share; drift answers in bv's envelope
with `summary.total`, `skipped_checks` and the filters including `--robot-max-results`. **Regression tests:**
`TestRecipeScopeKeepsTheGraphAndNarrowsTheCandidates`, `TestDriftCountsOnlyTheScopesCandidatesAsActionable`,
`TestAlertAndDriftFiltersAndMaxResults`, `TestDriftIsBvsCheckDrift`, `TestDiffScopesBothSidesAlike`
(`Engine/bridge/engine/forecast_diff_drift_test.go`) and `TestAlertLabelsMatchBV`.

**Not followed, on purpose:** bv 0.27 also compares the beads file with a `beads.db` beside it and raises
`source_inconsistency` alerts (`attachSourceDiffsForContext`). That reads bv's `internal/datasource`, which another
module cannot import, and vbx reads exactly one source, so the alert is never raised. No parity fixture holds two
disagreeing sources, so the harness shows no diff; a workspace that has them would.

## 2026-12-18 — Uncommitted marks stayed empty after "Return to now" (vbx-dma)

**Symptom:** a change during time travel left the gutter without marks after returning to now; a failed travel showed
nowhere the user was looking. **Cause:** `refreshDirtyState()` sets the marks unknown while travelling and
`returnToNow()` did not recompute; the failure went to `historyError`. **Fix:** `returnToNow()` recomputes; failure goes
to `timeTravelError`, shown in the banner. **Regression tests:** `returnToNowRecomputesMarks` and
`unresolvableRevision` (`Tests/VBXUITests/TimeTravelTests.swift`).

## 2026-12-18 — `--robot-graph` carried no `generated_at`, and parity-check could not see it (vbx-cofd)

**Symptom:** `vbx-cli --robot-graph` (every format) omitted `generated_at`, which bv leads the payload with.
**Cause:** `graphExport` used `envelopeProvenance`; and `generated_at` is in `VOLATILE_KEYS`, which strips the key from
both sides, so a key absent on one was indistinguishable from one whose value differed. **Fix:** `envelopeFull`, and
`volatile_presence_differences` compares `PRESENCE_CHECKED_KEYS` (`generated_at`) on the whole outputs, before any
subtree is taken. **Regression tests:** `TestGraphExportLeadsWithGeneratedAtInEveryFormat`
(`Engine/bridge/engine/provenance_test.go`) and the presence checks in `scripts/test-parity-check.py`.

## 2026-12-18 — A malformed engine request was swallowed or misreported (vbx-o9e4)

**Symptom:** `insights` ran with its defaults on unparseable JSON, and `recipe_resolve` / `recipe_delete`
answered "requires a name". **Cause:** each method restated its own "decode if non-empty" and two of them
dropped the error. **Fix:** one `decodeInto`/`decode[T]` helper; a malformed request is a `malformed
request` error everywhere. **Regression test:** `TestMalformedRequestIsAnErrorEverywhere`
(`Engine/bridge/engine/decode_test.go`).

## 2026-12-18 — Unblocks and causality went stale after a reload (vbx-5ug)

**Symptom:** with a bead selected that plan and triage do not cover, a dependent added outside the
app updated "Blocks" but left "Unblocks" and "Closing this unblocks" on the old answer. **Cause:** the
two `.task(id:)` modifiers keyed on the bead id only, and a reload rebuilds `unblocksCache`
without changing the id. **Fix:** key on `BeadReportKey(id:reload:)` with `reloadStamp`.
**Regression test:** `A reload moves the stamp, so the per-bead reports refetch`
(`UnblocksCacheTests`).

## 2026-12-18 — The next header click toggled the wrong way after the sort moved elsewhere (vbx-cnv)

**Symptom:** sort by Title from the header, pick Priority with the `s` key or the Sort menu, click Title
and it toggled to descending. **Cause:** `applySortIndicator` drew the chevron from the store but left
`NSTableView.sortDescriptors` at the old value (and a refused sort left the refused one), and AppKit
decides first-click versus toggle from its own descriptors. **Fix:** `syncSortDescriptors` writes the
store's sort into the table on every sync, behind a flag so the write is not read as a click; a refusal
also clears the indicator cache. **Regression test:** `BeadTable update churn` /
`descriptorsFollowStoreSort` and `refusedSortRestoresDescriptors`.

## 2026-12-18 — The repo badge changed colour on every launch (vbx-d3s)

**Symptom:** a repository's badge colour differed between launches. **Cause:** `RepoBadge.tint` indexed
the palette with `abs(name.hashValue)`, and `String.hashValue` is seeded per process (`abs(Int.min)`
would also trap). **Fix:** `RepoBadge.paletteIndex(for:)` is FNV-1a 64 over the UTF-8 bytes, unsigned.
**Regression test:** `Repositories` / `badgePaletteIndexIsStable` pins names to palette indices.

## 2026-12-18 — The Tree dropped unrooted cycles and listed non-blocking dependents (vbx-tit)

**Symptom:** two beads blocking each other, and anything reachable only through them, were missing
from the Tree with no hint; under the Open filter an expanded root listed closed beads and `related`
ones as "waiting on" it. **Cause:** a root needed no visible blocker, which no cycle member with no
outside entry satisfies, and children were `store.dependents(of:)` — any dependency row, visible or
not. **Fix:** `TreeOutline` (VBXAppCore) promotes one cycle member to a root, flagged with a cycle
icon, and takes children from visible beads with a blocking dependency (`blockingDependencies`, the
one copy of the rule). **Regression tests:** `TreeOutlineTests`.

## 2026-12-18 — A directly opened data file took its grandparent as the project directory (vbx-1ueu)

**Symptom:** opening `/Users/x/exports/issues.jsonl` read and wrote recipes, the baseline, the search
index and sprints under `/Users/x/.bv` and `/Users/x/.beads` — possibly another workspace's — while
feedback and history used the file's own directory. **Cause:** `Session.projectDir` was
`Dir(Dir(source))`, true only for `<project>/.beads/<file>`. **Fix:** a non-workspace source has a
project directory only when its parent is named `.beads` (a workspace's, `.bv`); otherwise those
reports and writes fail with `errNoProjectDir`, and feedback and history agree. **Regression test:**
`project_dir_test.go`.

---

## 2026-12-18 — A refused rename left the typed text in the Title cell (vbx-bfk)

**Symptom:** double-click a title, delete it, press Return: the row showed a blank title while the
bead and Inspector kept the real one. **Cause:** `controlTextDidEndEditing` ignored `setTitle`'s
result; a refusal changes no bead, so nothing reloaded. Also `EditableCell.configure` left the field
editable always, bypassing the gate in `handleDoubleClick`. **Fix:** `commitText` is `async -> Bool`
and `Coordinator.commitEdit` resets the field from the row on refusal; the field is editable only
between the double-click and the commit. **Second bug, found by CI:** the first attempt failed
macOS CI on `TitleAccessoriesTests` while passing locally. A non-editable `NSTextField` has an
intrinsic width and an editable one does not, so once the field stayed non-editable it hugged its
text and the gravity-area stack parked the trailing badge right after the title. The test asserted
only `> 0` ink at the trailing end, and at 2x the row separator alone is 0.02 there, so it passed
on a Retina Mac and failed on CI's 1x capture. The stack now uses `.fill`, and the test requires
the marker's own coverage (`> 0.25`). **Regression tests:** `TitleEditingTests` "A refused rename
puts the row's title back in the field", and `TitleAccessoriesTests` "A badge in the Title column
is drawn by the real table".

---

## 2026-12-18 — export_preview leaked servers and consumed SIGTERM (vbx-qfd1)

**Symptom:** each Preview Locally left a listener in 8787-8887 and a live-reload file watcher for
the life of the process; 101 previews exhausted the range; closing the window left them up; while
one lived, Go's `signal.Notify` took the app's first SIGTERM. **Cause:** `previewSite` ran bv's
`StartPreviewWithConfig` on a goroutine, which returns only on a signal or serve error, with no
handle kept. **Fix:** vbx serves the bundle from its own `http.Server` (`preview.go`, files through
`os.Root`, bv's live-reload hub reused), keyed by bundle path in the session, reused on a repeat
preview, stopped by `Session.Close` and by the new `export_preview_stop`, which the wizard's Stop
Preview button and `resetSiteExport` call. No signal handling is installed. **Regression tests:**
`preview_test.go` (reuse, stop, close, symlink escape) and `ExportWizardTests`, "A preview is
reused on a repeat and gone after Stop Preview". The SIGTERM effect was not observed at runtime.

---

## 2026-12-18 — A bad boolean `--flag=value` and a non-numeric `--relations-threshold` exited 2 (vbx-a7h5)

**Symptom:** `--robot-triage=maybe` and `--relations-threshold high` exited 2 with an "Error:" line, where
bv's pflag parse failure is cobra's bare line and exit 1. **Cause:** both were hand-built
`UsageError`s at the default status, outside the `intValue`/`doubleValue` path. **Fix:** `boolValue`
joins them (Go's `ParseBool` text) and `--relations-threshold` uses `doubleValue`. **Regression test:**
two refused comparisons in `parity-check.py`, which hold the status and message to bv's.

## 2026-12-18 — export_deploy created the Pages repository under the token's user, not the named owner (vbx-farq)

**Symptom:** `repo: "acme/dashboard"` with `acme` an organisation and no such repository created
`<user>/dashboard`, then failed the push to `acme/dashboard` and left the stray repository behind.
**Cause:** `ensureRepository` always POSTed `/user/repos`. **Fix:** bv runs `gh repo create
owner/name`, which creates under the owner, so the engine does the same: `/user/repos` when the owner
is the token's login (case-insensitive), `/orgs/{owner}/repos` otherwise, and a 404/403 there names
the owner in the error. **Regression test:** `TestEnsureRepositoryCreatesUnderTheNamedOwner`.

---

## 2026-12-18 — Alert menus, empty state and notifications were built from the filtered report (vbx-6g9)

**Symptom:** picking Type = "Stale issue" left only that type in the menu; a severity filter with
no match said "Nothing looks wrong"; changing a filter and back re-announced every standing
critical, a filter that excluded criticals hid new ones, and one failed fetch re-announced all;
tapping a notification selected nothing. **Cause:** everything was derived from `store.alerts`,
which the engine filters, and no `UNUserNotificationCenterDelegate` existed. **Fix:**
`unfilteredAlerts` is read beside the displayed report; the menus, the empty state ("No alerts match
these filters") and the announced-criticals set use it, a failed read leaves that set alone, and
`AlertNotificationDelegate` selects the tapped bead. **Regression tests:** `AlertFilterTests`
(round trip, new critical under a filter, failed read, menus, bead id). Tapping a real
notification needs a bundled app and was not exercised.

---

## 2026-12-18 — objgit ignored diff.renameLimit and diff.algorithm (vbx-6xk2)

**Symptom:** with a local `diff.renameLimit=1`, `show --name-status` printed three `R095` where
git prints three `D` and three `A`; with `diff.algorithm=histogram`, `show --numstat` printed
`15\t15` where git prints `25\t25`. **Cause:** `rename.go` fixed the limit at git's default of
1000, and `linediff.go` is always Myers; `open` read only `core.quotePath` and `diff.renames`.
**Fix:** `diff.renameLimit` is read and applied as git's `too_many_rename_candidates` (unlimited
at zero, the `-C -C` degrade for `--follow`); a non-Myers `diff.algorithm` refuses `--numstat`
command lines, and a value git rejects fails `log` and `show`. **Regression test:**
`TestRenameLimitMatchesGit`, `TestFollowUnderARenameLimitMatchesGit`,
`TestDiffAlgorithmRefusesLineCounts`, `TestRejectedDiffConfigFailsAsGitDoes`, all against real
git.

---

## 2026-12-18 — The generated docs site linked to pages it never rendered (vbx-4hmx)

**Symptom:** nine links in `docs/html/` (`project_notes/BUGS.html`, `WORK_LOG.html`,
`DECISIONS.html` x7) pointed at pages that do not exist. **Cause:** `build-docs.py` renders only
`docs/*.md`, but `rewrite_links` turned every relative `.md` href into `.html`; `--check` compared
bytes, so it passed. **Fix:** a link to a rendered page becomes `.html`; any other Markdown link
stays Markdown, re-rooted with `../`. `--check` now fails on a relative href whose target is
missing. **Regression test:** `scripts/test-build-docs.py`.

## 2026-12-18 — Settings toggles were lost on quit and never applied to the first open (vbx-nmm)

**Symptom:** "Skip expensive metrics on open" could not affect the open it names, and all three
Settings toggles reset on quit and differed between windows. **Cause:** plain `@Published` fields
on a per-window store, never written to `UserDefaults`. **Fix:** persisted through an injected
`UserDefaults`, read in `init`. **Regression test:** `newStoreSeesStoredValues`.

---

## 2026-12-18 — The graph export read PageRank before Phase 2 finished (vbx-h61l)

**Symptom:** `parity-check.py` once saw no `pagerank` on the demo's `--robot-graph` on the vbx-cli
side, then passed three reruns. **Cause:** `graphExport` handed the session's statistics to bv's
exporter without waiting for Phase 2, which runs in the background; `stats.PageRank()` is empty
until it completes, so under load (parity runs 8 jobs at once) the nodes came out without one.
bv's export computes synchronously. Every other report that reads Phase-2 metrics already waits.
**Fix:** `graphExport` calls `WaitForPhase2` first. **Regression test:**
`TestGraphExportCarriesPageRankOnEveryNode`.

---

## 2026-12-18 — A relative gitdir pointer was resolved against the working directory (vbx-avq)

**Symptom:** a workspace inside a submodule, or a worktree made with relative paths, had no
`gitHeadPath`, so no git watch was installed and uncommitted marks never followed a commit.
**Cause:** `gitHeadPath` built a `URL(fileURLWithPath:)` from the `gitdir:` value, which resolves
a relative value against the process's working directory (`/` from Finder); the engine's
`gitDirOf` joins it to the `.git` file's directory. **Fix:** the Swift walk resolves against the
`.git` file's directory. **Regression test:** `aRelativeGitdirPointerIsFollowed`.

---

## 2026-12-18 — Go's zero time decoded as a year-1 date (vbx-fb7q)

**Symptom:** a record without `created_at` / `updated_at` showed a year-1 date in the Created and
Updated columns, got a year-1 Spotlight date, and its `--if-unchanged` token was
`0001-01-01T00:00:00Z`. **Cause:** bv's timestamps are not pointers and carry no `omitempty`, so
a missing field is emitted as Go's zero time, which parsed as a real `Date`. **Fix:**
`decodeRecordDate` treats the zero time as absent for the issue, comment and dependency
timestamps, and `updatedAtStamp` is nil with it. **Regression test:** `ZeroTimeTests` and
`recordWithoutTimestampsHasNoDates` (end to end).

---

## 2026-12-18 — objgit --follow searched for an origin when git would not (vbx-ij3o)

**Symptom:** a followed path that turned from a directory into a file printed
`R100 dir/sub/d.txt e` and followed another file's history from there; git prints `A e` and
`D e/inner.txt` and keeps following `e`. **Cause:** `followDiff` started the rename/copy search
when any pair was a creation; git's `diff_might_be_rename` needs the limited diff to be exactly
one pair. **Fix:** the search starts only for a single creation pair. **Regression test:**
`TestFollowDoesNotSearchWhenADirectoryBecomesTheFile`, which compares objgit with real git.

---

## 2026-12-18 — a window's scene value froze at its first workspace (vbx-500)

**Symptom:** the workspace `WindowGroup` is keyed on a path, written once after launch
discovery. Switching a window from `/a` to `/b` with Open…, Choose Workspace… or a `vbx://`
link left it keyed `/a`: relaunch restored `/a`, Recent ▸ a raised the window showing `/b`,
and Recent ▸ b opened a second store on `/b`. Separately, File ▸ New Window opened by id
alone, so its nil value was the launch window's and it reopened the most recent workspace
instead of presenting the open panel its comment promised. **Fix:** `open(path:)` publishes
`openedPath`, standardised as Recent Workspaces records it, and the window writes it into
its scene value on every change; New Window passes a unique token that
`WorkspaceWindowScene.launch(for:)` maps to presenting the panel. **Regression test:**
`WorkspaceWindowSceneTests` (switch, recents match, failed open, launch action per value).
SwiftUI's raise and restore are not observable headless; the tests assert the value fed to them.

---

## 2026-12-18 — objgit's show printed a TREESAME merge under a pathspec (vbx-jidq)

**Symptom:** `show --numstat --format= <merge> -- . ':(exclude,glob)vendor/**'` printed the
first-parent diff where git prints nothing, for a merge that matches its second parent on the
pathspec. **Cause:** the TREESAME rule lived only in `log`; `showDiff` never asked it. Latent: no
caller reached it. **Fix:** `hiddenByPaths` is the one rule, used by `log --no-walk` and `show`.
**Regression test:** `TestShowOfAMergeTreesameUnderAPathspecMatchesGit`.

---

## 2026-12-18 — a branch named like a hash resolved to a commit (vbx-rw5p)

**Symptom:** a branch or tag named `42`, `2025` or `beef` resolved to whichever commit's hash
began that way; an ambiguous short SHA resolved silently; `rev-parse <annotated-tag>` printed the
commit. **Cause:** go-git's `ResolveRevision` tries a hash prefix before a ref, has no
four-character minimum and takes the first match. **Fix:** `objgit.ResolveCommit` /
`ResolveObject` follow git's order. **Regression tests:** `TestARefIsResolvedBeforeAHashPrefix`,
`TestANumericBranchNameIsABranch`, `TestAShortPrefixIsRefused`, `TestAnAmbiguousPrefixIsRefused`,
`TestAnAnnotatedTagIsTheTagObject` (each against real git) and
`TestSnapshotResolvesARefBeforeAHashPrefix`.

---

## 2026-12-18 — a hidden-column marker kept a stale run (vbx-7oq)

**Symptom:** hide "Blocks", then the adjacent "Blocked by": a double-click on the rule
restored one column, not both. **Cause:** `refresh()` compared marker x positions and count
only; the rule does not move when its run grows, so the titles stayed stale. **Fix:** markers
are compared whole and carry column identifiers. **Test:** `HiddenColumnMarkerTests`,
"Hiding a column next to a hidden one changes what the marker restores".

---

## 2026-12-18 — the gutter-mark tests measured whichever row the edit sorted to (vbx-irnd)

**Symptom:** widening the Open filter failed "The mark sits next to the ID, and cannot reach
it" on CI, twice, while it passed locally. **Cause:** the two tests that measure the
uncommitted mark's pixels edited the first visible bead to P3, and the re-sort sent it to the
last row — row 14 of 15 once Open kept blocked and deferred beads, at the bottom edge of the
400pt host, where CI's table drew more than the row. **Fix:** `editNearTop` raises an open P1+
bead to P0 so the measured row is among the first, whatever the filter keeps.
**Regression test:** `requireNearTop` fails both tests if the edited row is ever in the
bottom half of the table again.

---

## 2026-12-18 — workspace-scoped state survived a switch (vbx-thv)

**Symptom:** the alert label filter, sprint selection, sprints, burndown, capacity, engine search
results and site-export state were carried into the next workspace (so its alerts were narrowed by
a label it may not have, and a stale `selectedSprintID` made its burndown throw); the failed-open
branch left labels, triage, alerts, repos and history populated; a reload never refreshed sprints.
**Fix:** `resetWorkspaceScopedState()` beside `resetWorkspaceFilters()` (now clearing the label
filter) is called on a source switch and on a failed open; `open` and `reload` load the sprints;
sprint, capacity, alert and search loaders check `workspaceGeneration` before publishing.
**Regression test:** `FilterResetTests` (label filter, sprint selection, sprints follow a reload).
Not done: one struct holding all per-workspace state; the helper keeps a single list instead.

---

## 2026-12-18 — objgit printed an encoded commit's raw bytes (vbx-b5lq)

**Symptom:** a commit with an `encoding` header (`i18n.commitEncoding=ISO-8859-1`) printed
`caf\xe9 subject` where git prints `café subject`, and invalid UTF-8 reached the JSON payload.
**Fix:** `reencode` in `objgit/format.go` converts author, email and message to UTF-8 through
`x/text`'s IANA table, and refuses (129, unsupported) a charset it does not know or bytes invalid
in it. **Regression test:** `TestEncodedCommitsMatchGit`, `TestUnknownCommitEncodingIsRefused`.

---

## 2026-12-18 — a failed gh label lookup was reported as an unlabelled PR (vbx-kauk)

**Symptom:** `version-bump.sh` ran `gh pr view … || true`, so an expired token, rate limit or
outage read as "no labels" and a `semver:minor` PR was tagged as a patch. **Fix:** gh's exit
status is checked; a failure reports `gh-failed`, and under `GITHUB_ACTIONS` the bump fails
rather than tag a guess. **Regression test:** `test-packaging.py`, "Version bump", with a
failing `gh` stub on the PATH.

---

## 2026-12-18 — view-switcher tooltips shifted outside git (vbx-lo3)

**Symptom:** in a workspace with no git repository every segment after the missing History one
carried its neighbour's tooltip. **Cause:** tooltips were a static table over
`ViewSurface.allCases`, applied by segment index to a picker iterating
`store.availableSurfaces`. **Fix:** `ContentView.surfaceTooltips(for:)` is built from the
picker's own list. **Regression test:** `tooltipsFollowThePickersList`.

---

## 2026-12-18 — a deleted bead stayed in Spotlight, and windows clobbered each other (vbx-kbr)

**Symptom:** a deleted or tombstoned bead stayed findable and did nothing when opened; one
window switching workspace deleted the shared domain, including another window's items; the
same id in two workspaces overwrote itself; every reload awaited a full re-index. **Cause:**
`indexSearchableItems` upserts and never removes, one domain was shared by every window's own
indexer, and items were keyed by bare bead id. **Fix:** see WORK_LOG.md, 2026-12-18 (vbx-kbr).
**Regression tests:** `spotlightPlan`, `spotlightWorkspacesDoNotCollide`, `spotlightSelects`.

---

## 2026-12-18 — CRLF bead prose read every line break as a blank line (vbx-h1mh)

**Symptom:** a description with CRLF endings rendered each numbered-list item as
"1.", never recognised a table, double-spaced fenced code and split soft-wrapped
paragraphs. **Cause:** `components(separatedBy: .newlines)` splits `\r` and `\n`
separately, so `"a\r\nb"` became `["a", "", "b"]`. **Fix:** the three sites share
`MarkdownParser.splitLines`, which splits on `Character.isNewline` (Swift treats
`\r\n` as one Character) and keeps empty lines. **Regression tests:**
`crlfNumberedList`, `crlfTable`, `crlfFence` and `crlfParagraph` in
`MarkdownTests.swift`.

## 2026-12-18 — the graph kept drawing the old filter, and sat at the left edge (vbx-rjp)

**Symptom:** switching from one label filter to another with the same number of
beads left the graph drawing the first filter's nodes; a graph narrower than the
pane sat at the left edge; a slow layout from an earlier search could land after
a newer one. **Cause:** `GraphView.layoutKey` was counts plus filter text, so
equal-sized sets were equal keys; `rebuild()` wrote its result without checking
cancellation; and `centred` ran in `onAppear` while the layout was still empty,
with nothing calling it afterwards. **Fix:** the key is `GraphLayoutKey`, a hash
of the visible ids and edges; a cancelled rebuild returns before writing; the
camera is centred through `GraphCamera.centred` when the first layout lands (or
the pane is first measured) and on Reset view. **Regression test:**
`Graph gestures` — "The layout key follows the visible ids and edges" and
"Reset view centres through the camera". The cancellation guard is
timing-dependent and has no test.

---

## 2026-12-18 — the first CI run failed two checks that pass on a Mac (vbx-cbhs)

**Symptom:** the first `verify.yml` run failed `beads` (125 of 215 records
"stamped with another repository") and `test-parity-check` ("bv's rules were
read from its source"). **Cause:** `beads-check.py` judged `source_repo_path`
against the runner's checkout, `/home/runner/work/vbx/vbx`, so every record
stamped on a Mac failed; and the parity harness's tests run `go list` on bv's
module in parallel with `go test`, before anything has downloaded it. **Fix:**
a path is judged only where it exists on this machine (the name still catches a
worktree stamp), and both jobs run `go mod download` first. **Regression test:**
`test_beads_source_repo_check` in `test-packaging.py` ("a path on another machine
is not judged").

The macOS job then failed two more ways the Mac it was written on could not
show. The runner has no `br`, so every write-path test found nothing to write
with; the job now installs br 0.7.6 from its release. And
`version-bump.sh` used `mapfile`, which macOS's own bash 3.2 lacks, so every bump
in `test-packaging.py` failed there; it reads into the array with a loop, and
"no script needs bash 4" in `test_version_bump` keeps Bash 4 builtins out.

With br there, seven tests still failed on time alone: the three `BeadWriter`
tests that bound a child's lifetime took 23–38 s against 15, and three watch
tests missed their `eventually`. A three-core runner under the parallel suite
starves the main actor. CI now passes `--no-parallel` through
`VBX_SWIFT_TEST_FLAGS`, which `verify.sh` hands to `swift test`. And the
runner's first `brew style` installs its gems, so the cask lint read the
install log instead of the verdict; the job installs them first.
The verdict was still missed after that: on the runner Homebrew colours "no
offenses" even into a pipe, so `no offenses detected` never matched. The test
strips ANSI escapes before matching, and fails as it did on CI under
`HOMEBREW_COLOR=1` without that.

---

## 2026-12-18 — --as-of and --diff-since answered for the present (vbx-xthd)

**Symptom:** `vbx-cli --robot-triage --as-of v1.0` (and plan, insights, alerts…)
exited 0 with the present's answer, where bv answers for that revision;
`--robot-diff --diff-since A --as-of B` diffed against B alone. **Cause:** the
two flags and `--revision` were aliases for one option slot that only
`--robot-snapshot` and `--robot-diff` read. **Fix:** separate slots, and a
refusal through `ModifierRules.unhonouredViolation` beside every command that
does not read the flag. **Regression tests:** `ModifierRuleTests`
(`unhonouredRefused`, `diffWithBothFlagsRefused`, `exportRefusesRevision`).

---

## 2026-12-18 — the History patch paired unrelated files as a rename (vbx-1lpv)

**Symptom:** a commit deleting `old.go` and adding an unrelated `new.md` showed a
rename `old.go → new.md`. **Cause:** `patch()` passed `DiffTreeOptions` with
`DetectRenames` but no `RenameScore`; go-git defaults to 60 only for nil options,
and 0 pairs every added file with some deleted one. **Fix:** `RenameScore: 50`,
git's default. **Test:** `TestPatchDoesNotPairUnrelatedFilesAsARename`.

## 2026-12-18 — six numeric flags took a bad value as the default or nothing (vbx-c7ga)

**Symptom:** `--robot-priority --robot-max-results ten` returned the unbounded
list, `--agents four` simulated one agent, `--min-confidence high` applied no
threshold; all exit 0, where bv fails the parse. **Cause:** a bare `Int(...)` /
`Double(...)` with `?? 1` or nil. **Fix:** `intValue` and `doubleValue`, which
refuse as bv does: exit 1 (bv's flag-parse failure is `os.Exit(1)`, not 2) and
cobra's `invalid argument "x" for "--f" flag: strconv.ParseInt: ...` line.
**Regression test:** the "numeric flag's value that does not parse" entries in
`scripts/parity-check.py` (an integer and a float flag, six in all).

## 2026-12-18 — objgit failed log and show at a shallow clone's boundary (vbx-pdig)

**Symptom:** in a `git clone --depth` checkout (CI's usual shape) every `log`
or `show` with a diff format that reached the boundary commit returned
`object not found` and no output, so history was unavailable. **Cause:** the
walk skips a parent whose object is absent, but `firstParent` then read it
with `CommitObject` and failed; go-git applies no shallow grafts, where git
treats the boundary as a root. **Fix:** an absent first parent is no parent, so
the boundary is diffed against the empty tree. **Regression test:**
`TestShallowCloneBoundaryIsARoot` in `objgit_test.go`, against real git on a
`--depth 2` clone.

## 2026-12-18 — `--format=toon`, `--label=x` and `--robot-triage=true` were unknown flags (vbx-k5ng)

**Symptom:** a script written for bv failed on its first `--flag=value` with
`unknown flag`, exit 2. **Cause:** the inline-value split applied only to
`--export*` and `--id-pattern=`. **Fix:** it applies to every `--` argument; a
flag with no value takes `=true`/`=false` as pflag does. **Regression test:**
the `=` runs in `MODIFIER_RUNS` in `scripts/parity-check.py` (vbx-cli against
bv 0.26.0; `vbx-cli` is an executable, so its argument parsing has no unit
test target).

## 2026-12-18 — a recovered engine panic returned nil, and three goroutines did not recover (vbx-gwsb)

**Symptom:** none observed; found by audit. `vbx_open` and `vbx_call`
recovered a panic into a local `err` but returned through an unnamed result, so
the `engine panic` envelope was built and discarded and Swift saw only "no
response"; `vbx_probe` had no recover; and the triage history, `gitCmd.Start`
and preview goroutines had none, so a panic there killed the host app.
**Fix:** the exported functions run through `guarded`, whose named results let
the deferred recover set the envelope; each goroutine recovers into the error
it already reports. **Regression tests:** `TestGuardedReturnsPanicEnvelope`
(`cbridge/bridge_test.go`) and `TestStartRecoversRunnerPanic`
(`correlation/vbx_gitcmd_panic_test.go`).

## 2026-12-18 — objgit's log --follow failed on a control character in any path (vbx-nhg1)

**Symptom:** with the beads file created in a non-root commit and a path such as
`tab\tname` or `Icon\r` anywhere in the repository, `log --follow` returned
`invalid path ...: contains control character` and no output, so the history
report failed; git prints the history. **Cause:** the rename search listed the
parent tree with go-git's `Tree.Files()`, whose walker validates every path.
**Fix:** one manual walk over `Tree.Entries` (`unchangedSides`), which also
drops the blob read per file and the second `gitlinks` walk. **Regression
test:** `TestFollowSurvivesControlCharacterPaths` in `objgit_test.go`.

## 2026-12-18 — vbx-cli printed Foundation's JSON, not the engine's (vbx-kp8c)

**Symptom:** `vbx-cli --robot-priority` gave different bytes on each run of an
unchanged workspace — keys in a per-process order, `/` escaped as `\/`, `0.1`
printed as `0.10000000000000001` — and `--format toon` a different field order
per run. **Cause:** `BeadsEngine.invoke` decoded every envelope's `data` into an
`AnyCodable` tree and rebuilt it with `JSONSerialization`; the TOON path then
rebuilt it twice more. Every response was parsed three times — 0.2 s for 2,000
beads against 0.008 s for one parse. `parity-check.py` reads with `json.loads`,
so it saw none of it. **Fix:** `EngineEnvelope.parse` slices `data` out of the
envelope as the engine's bytes; vbx-cli prints them, and `BeadsEngine.toon`
hands them to the engine, whose `toon` method restamps `output_format` in place.
**Regression tests:** `envelopeDataIsVerbatim`, `enginePayloadIsGoSpelling`
and `toonRestampsOutputFormat` in `EngineTests.swift`;
`TestTOONMethodRestampsOutputFormatInPlace`; and the parity harness's byte
stability check (`test_byte_stability` in `scripts/test-parity-check.py`).

## 2026-12-18 — a hand edit of the query did nothing while a recipe was applied (vbx-53i)

**Symptom:** with the "actionable" recipe applied, choosing "Closed" in the
sidebar highlighted the row and left the list alone; a Title header click moved
the chevron, not the order; "Show in list" from Labels showed the recipe's
beads; a bead closed with `br` stayed listed until the recipe was clicked
again. **Cause:** `visibleIssues` ignores the filter, labels and sort while
`recipeIDs` is set, and only `toggleLabelFilter` cleared the recipe — every
other writer of `query` left it; and `recipeIDs` was computed once, in
`applyRecipe`. **Fix:** `query`'s `didSet` clears the recipe when anything but
the search text changes (`IssueQuery.sameIgnoringSearch`), and `reload()`
re-applies an active recipe. **Prevention:** a new writer of `query` needs no
recipe handling of its own. **Regression tests:** `RecipeHandEditTests.swift`.

## 2026-12-18 — beads.db label, dependency and comment read failures loaded as empty (vbx-ak4z)

**Symptom:** a failed or truncated read of `dependencies` (I/O error, a column
named differently) loaded with no dependencies and no warning, so every blocked
bead read as ready and `complete` stayed true. **Cause:** `loadLabels`,
`loadDependencies` and `loadComments` returned an empty map on a query error,
skipped scan errors and never checked `rows.Err()`. **Fix:** each counts a read
error into `stats.Errors` with a warning, as bv's `ReadErrors` does. Also ported
bv's `dependency_type`/`type`/`''` column choice, `COALESCE(priority, 3)`, the
inline `labels` JSON column and `compacted_at`/`compacted_at_commit`.
**Regression tests:** `TestLoadSQLiteReportsAnUnreadableDependenciesTable`,
`...ARelatedQueryThatFails`, `...SelectsTheDependencyTypeColumnAsBvDoes`,
`...DefaultsAMissingPriorityToThree`, `...ReadsInlineLabelsAndCompactionColumns`
in `sqlite_test.go`.

## 2026-12-18 — a search or history refresh asked for mid-flight was dropped (vbx-pvb)

**Symptom:** typing "auth" then "auth token" in hybrid mode before the first
round trip returned left the list ranked for "auth" under "auth token". A
`refresh: true` walk requested by a commit landing mid-walk was likewise lost.
**Cause:** `runEngineSearch` returned at `guard !searchInFlight` and
`loadHistory` at `guard !historyLoading`, recording nothing, and
`isUsingEngineSearch` never compared `searchResults.query` with the text.
**Fix:** both record a pending rerun and the running call loops until nothing
is pending; `isUsingEngineSearch` requires the results' query to equal the
text. **Regression tests:** `CoalescedRerunTests.swift`.

## 2026-12-18 — rows kept stale PageRank, commits, labels and dependency counts (vbx-x7e)

**Symptom:** after Phase 2 or the history walk landed, visible rows kept "—"
until scrolled off and back; label, type, blocks/blocked-by and filtered-pill
changes did not redraw. **Cause:** `BeadTable` reloads only when its fingerprint
changes, and the fingerprint listed five hand-picked fields. **Fix:** the
fingerprint is a `Hashable` value of the whole `IssueRow` plus the store-side
inputs (`drawnContext`). **Prevention:** a new `IssueRow` field is fingerprinted
automatically; a store-side input goes in `DrawnContext`. **Regression test:**
`RowFingerprintTests`.

## 2026-12-18 — bv's fixture index was untracked-but-committable (vbx-akjv)

**Symptom:** a full gate left `Fixtures/search/.bv/` and `Fixtures/dropped/.bv/`
untracked, so a worktree could not be removed without `--force`. **Cause:**
`.bv/semantic/` and `.bv/baseline.json` contain a slash, which anchors a
gitignore pattern to the root, so only the root `.bv` was covered.
**Fix:** `**/`-prefixed patterns; they match the state `Fixture.copy` drops, and
the tracked `Fixtures/dropped-workspace/.bv/workspace.yaml` stays visible.
**Regression test:** `FixtureStateIgnoreTests` in `scripts/test-hooks.py`.

## 2026-12-18 — fuzzy search matched every bead through its description (vbx-00vx)

**Symptom:** the query `sync` matched 5000/5000 synthetic beads; the list was
never narrowed. **Cause:** `fuzzyScore` applied the scattered-subsequence tier
to the description, and a paragraph holds almost any short query's letters in
order. **Fix:** the description matches by substring only; id, title, labels and
assignee keep subsequence matching. **Regression test:**
`descriptionMatchesBySubstringOnly` in `QueryAndLayoutTests.swift`.

## 2026-12-18 — parity-check erased data fields named like volatile keys (vbx-9z25)

**Symptom:** `normalise` dropped `path`, `source`, `version` and the other
path/build-identity keys at every depth, so a wrong or mangled
`commits[].files[].path` or `window.source` still read as `match`.

**Fix:** those keys moved to `TOP_LEVEL_VOLATILE_KEYS`, dropped from the
outermost object only; timings and wall-clock keys stay volatile at depth. The
full parity run over every fixture still matches with the tighter comparison.

**Regression test:** `test_path_like_volatile_keys_are_dropped_only_at_top_level`
in `scripts/test-parity-check.py`.

## 2026-12-18 — a user name in origin leaked into release-notes PR links (vbx-b90a)

**Symptom:** on a credential-pinned clone (`https://<user>@github.com/…`),
`release-notes.py --check` and test-packaging's RELEASES.md check failed
although the committed file was right: `<user>@` was written into every PR link.

**Fix:** `normalise_remote` drops userinfo and `.git`, and maps ssh forms to
https. **Regression test:** test-packaging.py feeds seven URL shapes and asserts
identical links.

---

## 2026-12-18 — br ran on the main thread and could deadlock or hang forever (vbx-b11)

**Symptom:** the app froze for the life of every `br` call — up to about 34 s
on one edit in the br 0.7.4 recovery case, and N back-to-back spawns for a
priority change over N beads. A `br` hung on a lock froze it with no way out.

**Cause:** `BeadWriter.run` sat in a `@MainActor` class with no suspension
point: it read stdout to EOF, then stderr, then `waitUntilExit()`. A child
filling the stderr pipe (about 64 KB) while stdout was open deadlocked both
processes, and nothing bounded the wait.

**Fix:** the runner is `nonisolated`, drains both pipes concurrently, waits
through `terminationHandler`, terminates (then kills) a child after 60 s with
`WriteError.timedOut`, and stops it when the calling task is cancelled.

A first version lost a cancel that arrived before `process.run()`: `onCancel`
found no running process and returned, and the child then ran its full course.
The batch gate caught it under a loaded parallel suite. `ChildState` now records
the cancel, and launching the child checks for one.

**Regression tests:** `BeadWriterTests` — `runnerDrainsBothPipes` (300 KB on
stderr), `runnerTimesOutAHungChild`, `runnerStopsOnCancellation`,
`runnerStopsWhenCancelledBeforeLaunch`.

## 2026-12-18 — a fetched tag made release-notes --check fail on a branch (vbx-kgpj)

**Symptom:** after `git fetch` brought the tag of another PR's merge,
`release-notes.py --check` failed on a feature branch and told the session to
regenerate `docs/RELEASES.md` — a file only the release bot's commit should edit.

**Cause:** `releases()` listed every tag in the repository, not those reachable
from `HEAD`.

**Fix:** `git for-each-ref --merged HEAD` (one process, messages included).

**Regression test:** `test-packaging.py`, "Release notes": a tag on a side branch
leaves `--check` passing and unlisted.

**Prevention:** a generated file must be derived from the tree it lives in.

---

## 2026-12-18 — Parity skipped a bv that refused or moved its subtree (vbx-7vuc)

**Symptom:** a bv exiting non-zero while vbx-cli answered, or a bv payload with
no `bv_path`, was appended to `skipped`; `exit_status` ignores skips, so the
verify step stayed green and the skips were buried among about 6,400 routine
scope skips.

**Fix:** both cases are differences, and routine scope skips are counted, not
listed, without `--verbose`.

**Regression test:** `test_bv_failure_is_a_difference` in
`scripts/test-parity-check.py`.

## 2026-12-18 — br 0.7.5+'s SYNC_CONFLICT refusal was unrecognised (vbx-be9)

**Symptom:** an edit `br` refused with exit 6 `SYNC_CONFLICT` (a WAL holding
uncheckpointed frames, a displaced id, a missing `beads.db` beside an orphaned
WAL) did not say that nothing had been written, and the retry rule — matched on
br 0.7.4's "recovery in progress" text — was unchecked against br 0.7.5+.

**Cause:** `BeadWriter` only knew br 0.7.4's failure shapes. br 0.7.5 fails
the 0.7.4 reader-then-write case differently (on 0.7.6 it simply succeeds) and
added non-transient sync-conflict refusals.

**Fix:** `BeadWriter.isSyncConflict` keys on the `SYNC_CONFLICT` code;
`failureMessage` adds "Nothing was written, and the edit was not retried.";
`isRecoveryInProgress` never matches a sync conflict.

**Prevention:** `BeadWriterTests` `syncConflictMessage`,
`syncConflictIsNotRetried` and `syncConflictSentOnce` (br runs exactly once),
built from envelopes captured on br 0.7.6; and
`test_br_failure_envelopes_vbx_recognises` in `scripts/test-packaging.py`,
which reproduces both cases against the real `br`.

---

## 2026-12-18 — A br edit still in the WAL was invisible in a beads.db workspace

**Symptom:** in a workspace read from `beads.db`, an edit `br` had committed
but not yet checkpointed did not show: the bead appeared as it was before the
edit. On 2026-11-13 the main checkout's `beads.db-wal` held 4152 bytes of such
frames. (vbx-i76.)

**Cause:** the reader opened the database `mode=ro&immutable=1` (vbx-1sw).
`immutable=1` tells SQLite the file cannot change, so it never opens the
`-wal`, and every commit still there is skipped. bv 0.26's DSN rejects
`immutable=1` for this reason (br GH#555).

**Fix:** `LoadSQLite` reads with bv 0.26's WAL-aware DSN, inside one
transaction. Where that read fails it falls back to the immutable read and
warns when the `-wal` may hold commits. See ADR-030.

**Prevention:** `TestLoadSQLiteSeesUncheckpointedWALCommits` in
`Engine/bridge/engine/sqlite_test.go` edits a title and adds a label in the
WAL alone and asserts both load; `TestLoadSQLiteReportsAWALItCannotRead`
asserts the fallback and its warning. Both fail with the immutable DSN.

---

## 2026-12-18 — A refused edit replaced the window with "Could not open workspace" (vbx-ajn)

**Symptom:** renaming a bead an agent had updated with `br` meanwhile (the
ADR-022 refusal), or editing a closed bead, turned the whole detail pane into
"Could not open workspace"; Reload did not bring the list back.

**Cause:** twelve operation paths wrote `loadError`, whose only reader replaces
the pane, and only an open cleared it.

**Fix:** a separate `operationError`, drawn as a banner, cleared by the next
successful reload. **Regression test:** `ImmutableClosedBeadsTests`
`refusedEditKeepsTheList`, and the changed-since-read case in `BeadWriterTests`.

## 2026-12-18 — History failed on a beads.db-only workspace (vbx-tgb)

**Symptom:** `--robot-history` and the other history commands reported "finding
beads file" on a workspace holding only a `beads.db`, where bv 0.26 walks it;
`--as-of` on those commands silently answered for the present.

**Cause:** `historyPlace` required a JSONL in the working tree, and
vbx-cli mapped `--as-of` only to the revision `--robot-snapshot` and
`--robot-diff` read.

**Fix:** bv 0.26's fallback to `metadata.json`'s `jsonl_export` or
`issues.jsonl`; `--as-of` is refused for the history commands. Locked in by
`TestHistoryWalksABeadsDBOnlyWorkspace` and the `history (beads.db only)`
parity fixture.

---

## 2026-12-18 — Linked bead ids lost their pointer and tooltip on macOS 27

**Symptom:** both cursor tests in "Bead link cursors" failed on macOS 27.2
with `firstTextField(in: host)` nil. A linked bead id in a description or
comment no longer had cursor or tooltip rects, so the pointing hand and the
title tooltip were gone. The link still clicked and still drew underlined.
(vbx-20f.)

**Cause:** `BeadLinkCursors` found the link rects by searching the hosted view
tree for SwiftUI's private backing `NSTextField` and reading its attributed
string. macOS 27 draws selectable text itself, behind an
`AppKitTextInteractionView` with no field and no public route to its layout.
The search found nothing. The overlay was designed to fail soft, so it
produced no rects and said nothing.

**Fix:** the overlay no longer looks in a view tree it does not own. It sits on
each `Text` that links a bead, rather than once over the whole component. It
is handed the attributed string that `Text` renders, with fonts resolved
through `ProseFont`, which names a text style and weight that SwiftUI and
AppKit both resolve. It lays that string out with `NSLayoutManager` at its own
width, which is the `Text`'s width. `MarkdownText.font` is a `Font.TextStyle`
for that reason. `.pointerStyle(.link)` was rejected: it is macOS 15, and it
covers a whole `Text` rather than the id inside it.

**Prevention:** a fail-soft that depends on a private detail is silent when an
OS release removes the detail. The tests now find vbx's own overlay, never a
SwiftUI internal, and fail when it has no rects.

**Regression tests:** `BeadLinkCursorTests`. "A cursor rect covers the linked
id, in the real hosted view" fails when the hosted overlay is missing or has no
rects. "The overlay's layout agrees with SwiftUI's" compares the overlay's
layout height with the height SwiftUI gave the `Text`, on one line and on six
wrapped lines. A wrap that disagrees would move every rect below it, and this
test catches it. Further tests cover a wrapped id and an overlay per Markdown
block.

---

## 2026-12-18 — The app's br writes landed in the main checkout from a worktree (vbx-m0d)

**Symptom:** opening `<repo>/.claude/worktrees/topic` and changing a priority
appeared to lose the edit; the primary checkout held an uncommitted change.

**Cause:** `BeadWriter.run` set only the working directory. `br` resolves its
workspace through git's common dir, so an unpinned write from a linked worktree
goes to the primary checkout and exits 0. An inherited `BEADS_DB` redirected
every window too, and `workspaceDirectory` guessed "two levels up" for a data
file opened directly.

**Fix:** every `br` runs with `BEADS_DB` pinned to `<workspace>/.beads/beads.db`
(`br` builds it from the export when absent) and `BEADS_DIR` scrubbed.
Editing is disabled, with a reason, for a bare data file and for a
multi-repository workspace, where the engine does not report member paths.

**Regression test:** `worktreeEditLandsInTheWorktree` edits a bead through the
real `br` in a linked worktree and asserts the change is in that worktree's
export and absent from the primary's; `BeadWriterTests` pins the environment.

## 2026-12-18 — The Title column never drew its badges (vbx-l1j)

**Symptom:** comparing against an earlier revision, the banner said "3
modified, 1 new" but no row carried a badge; in a multi-repository workspace no
row showed its repository; the deferred moon and actionable bolt were gone.

**Cause:** `BeadTable.viewFor` returns an `EditableCell` for any `editing ==
.text` spec before the hosted path, so `IssueListView.titleCell` — the only
place the badges were drawn — was dead code. The badge views were tested
standalone, so nothing failed.

**Fix:** the badges ride in `EditableCell` as accessories either side of the
field, and `BeadTable`'s fingerprint includes them.

**Regression test:** `TitleAccessoriesTests` renders a real `BeadTable` and
asserts ink where the accessories belong, and that the fingerprint changes.

## 2026-11-13 — beads-check could never pass on a bead written by br 0.7.5+

**Symptom:** under br 0.7.6, `scripts/test-packaging.py` failed three checks
in "beads-check --fix from a worktree": `--fix` reported "br reported success
but 1 of 1 records … still carry another stamp". The repository's own check
still passed, but only because no bead had been written since the upgrade. The
first `br create` would have turned the verify block red with no way to clear
it.

**Cause:** br 0.7.5 (#528) stopped exporting `source_repo_path`. It stays in
the machine's own database, and `br show` still returns it. `offenders()`
required the export's path to equal the checkout's, so every record br
re-exported counted as an offender, and the post-fix re-read found the same
record still "wrong".

**Fix:** the path is judged only where the export carries one. The name is
still required everywhere, and `--fix` still writes both, because br keeps the
path in the database.

**Regression tests:** the existing `test_beads_fix_from_a_worktree` checks now
pass on br 0.7.6. `test_br_worktree_writes_land_in_the_main_checkout` gains
two measured checks: `source_repo_path` is kept in the database, and it is left
out of the export. If a br release exports it again, the second check fails and
the rule gets revisited.

## 2026-10-03 — Time travel in a workspace showed the root repository's view

**Symptom:** In a multi-repository workspace session, the Compare menu offered
the commits that changed `.bv/workspace.yaml` in the repository holding it.
Picking one showed every bead as **new**. Where the root was in no repository,
the menu reported a failure to open git instead. Opening a workspace after a
single repository also kept that repository's commits in the menu.
(vbx-bcq, found under vbx-d1c.)

**Cause:** `revisions`, `diff` and `snapshot_at` for anything but `HEAD` went
through `Session.extractor()`. It opens the object store around the session's
source and reads the beads at that path. In a workspace session that path is
the yaml, which parses to no beads. The members are separate repositories, so
no revision means anything across them. Separately, the store never cleared
`revisions` on opening another workspace, and the scrubber loaded once.

**Fix:** decided in ADR-028. The engine refuses the three calls in a workspace
session (`errWorkspaceTimeTravel`), except `snapshot_at` for `HEAD`, which
keeps its per-member answer. `ProjectStore.timeTravelUnavailableReason` guards
`loadRevisions` and `travel(to:)` before the call, and the scrubber shows the
reason. Opening another source clears the revisions and any comparison, and
the scrubber's `.task` is keyed by the source.

**Regression tests:** `TestWorkspaceTimeTravelIsRefusedRatherThanReadFromTheRoot`
uses a monorepo whose root commits the yaml, where all three calls used to
succeed. Without the fix, the diff badges both beads `new`.
`TestSingleRepositoryTimeTravelIsNotRefused` checks a single repository still
travels. The store test "A multi-repository workspace offers no time travel,
and says why" opens the demo, then `Fixtures/dropped-workspace`, and asserts
the reason, empty revisions, no unavailable report, and that travelling to
`HEAD` does not start a comparison.

## 2026-10-02 — Hybrid search's recency read the wall clock, not SOURCE_DATE_EPOCH

**Symptom:** `vbx-cli --robot-search --search-mode hybrid` disagreed with bv
0.25.2 on every result's `component_scores.recency`, and so on `score`, under
the same `SOURCE_DATE_EPOCH`; vbx also omitted bv's `ranking_time`. The
vbx-52c parity pass therefore compared search in text mode only. (vbx-rgw.)

**Cause:** the engine built its scorer with `search.NewHybridScorer`, which
calls `time.Now()` itself. bv's `--robot-search` uses
`search.NewHybridScorerAt(weights, cache, robotNow())`, so its recency is
measured from the pinned clock, and echoes that instant as `ranking_time`. The
difference was vbx's, not an unpinnable term on bv's side.

**Fix:** `searchIssues` takes `robotNow().UTC()` once per hybrid ranking,
passes it to `NewHybridScorerAt`, and returns it as `ranking_time` (hybrid
only, as bv). The app sets no `SOURCE_DATE_EPOCH`, so it still ranks against
the wall clock.

**Regression tests:** `TestHybridRecencyFollowsThePinnedClock` pins two clocks
thirty days apart and asserts each bead's recency falls by exactly 1/e and
`ranking_time` is the pinned instant — it fails against `NewHybridScorer`.
`TestTextSearchCarriesNoRankingTime` keeps text mode without it.
`parity-check.py` now compares hybrid search in full — 13 runs over
`Fixtures/search` and the demo, every preset, the buried exact id and a label
scope — with nothing declared, and `test-parity-check.py` asserts that.

## 2026-10-02 — A multi-repository session said it was JSONL, titled ".bv"

**Symptom:** Opening a `.bv/workspace.yaml` showed **JSONL** in the status
bar's source badge, and the window — and the export wizard's default title —
was named `.bv` instead of the workspace root. (vbx-j7r, found by the vbx-1y5
pass.)

**Cause:** Swift's `SourceKind` had only `jsonl` and `sqlite`, and
`WorkspaceInfo` decoded any other value as `.jsonl`. The engine reports
`workspace` for a multi-repository session, so it was read as JSONL; and
`WorkspaceInfo.displayName` only stepped over a `.beads` folder, so a source of
`<root>/.bv/workspace.yaml` was named for its `.bv` folder. The closed enum was
also the very fallback CLAUDE.md forbids: an unknown kind became a wrong known
one.

**Fix:** `SourceKind` gains `workspace` and is open — `unknown(String)` keeps
anything else, as `IssueStatus` does. Both of the engine's spellings of the
local JSONL (`jsonl` in its load info, bv's `jsonl_local` in envelopes) decode
to `.jsonl`. `displayName` steps over `.bv` for a workspace session. The badge
and title had no other branch on the kind; `workspaceDirectory` (where `br`
runs) already went two levels up, which is the root for a workspace too.

**Regression tests:** `sourceKindDecodes` (VBXCoreTests) decodes `jsonl`,
`jsonl_local`, `sqlite`, `workspace` and an unknown `jsonl_worktree`;
`workspaceDisplayName` checks the root name. `storeReportsWorkspaceKind`
(VBXAppCoreTests) opens `Fixtures/dropped-workspace/.bv/workspace.yaml`
explicitly (ADR-026) and asserts `.workspace` and `dropped-workspace`. The
engine discovery test now asserts the kind as well.

## 2026-10-02 — vbx-cli spelled a symlinked working directory by its resolved path

**Symptom:** From a shell in a directory reached through a symlink — every
temporary directory on macOS, where `/var` is a link to `/private/var` — bv
printed `/var/folders/…` and `vbx-cli` printed `/private/var/folders/…`: in
the envelope's `source_path`, in `load_stats.source_path`, and in the discovery
notice `No .beads directory found; using workspace <path>` an export prints
(vbx-1l6). (vbx-9g1.)

**Cause:** `vbx-cli` defaulted `--path` to `FileManager.default
.currentDirectoryPath`, which is `getcwd()` and resolves symlinks. bv uses Go's
`os.Getwd`, which returns `$PWD` when it names the same directory. The parity
harness could not see it: `subprocess.run(cwd=…)` changes the directory but
leaves `PWD` as the harness's own, so bv's `os.Getwd` fell back to `getcwd` too
and both sides resolved alike.

**Fix:** `vbx-cli` passes an empty path when `--path` is not given, and the
engine resolves it with `os.Getwd`, as bv does — the engine already handled
`""` everywhere it reads the path. A relative `--path` was already right,
because `filepath.Abs` also goes through `os.Getwd`. The harness's `run()`
now sets `PWD` to each subprocess's working directory, unresolved.

**Regression tests:** Go `TestEmptyPathKeepsPWDsSpellingOfTheSource` and
`TestEmptyPathKeepsPWDsSpellingOfTheWorkspaceConfig` enter a fixture through a
symlink and check the link's spelling survives. `parity-check.py` compares two
new fixtures, `dropped (symlinked)` and `dropped (workspace, symlinked)`, from
a symlink with no path rewritten — against the old `vbx-cli` they differ on
`source_path` and on the export's discovery notice (10 commands).
`test-parity-check.py` asserts `run()` sets `PWD` and that both fixtures are
compared.

## 2026-10-02 — vbx-cli --robot-metrics ignored --label and --recipe

**Symptom:** Over `Fixtures/demo`, `bv --robot-metrics --label engine` reports
`scope: {label: engine}` and `scope_hash 88f4076a…`. `vbx-cli` with the same
flags answered over all 18 beads, and its envelope named no scope. An unknown
`--recipe` was accepted instead of refused. (vbx-h48, found in vbx-6su.)

**Cause:** `robot-metrics` was `ScopeRule.ignored` in vbx-cli's command table,
and the engine's `metrics` method read `wholeView()` and took no request.

**Fix:** `robot-metrics` is `.scoped`, and `metrics` answers over
`scopedView(req)`. The envelope carries bv's scope, and the GraphStats are the
scoped view's (FEATURE_PARITY §9, ADR-023). The app and `wait_phase2` pass no
request, so they still get the whole load.

**Regression tests:** Go `TestScopedMetricsAreTheSubgraphsStats` checks 13 nodes
under `engine`, none under an unknown label, the recipe's selection under
`actionable`, and an unknown recipe refused. `TestLabelScopeReachesEveryEnvelope`
now covers `metrics`. `parity-check.py` compares the metrics envelope under
both labels, the seven recipe scopes and two unresolved recipes, and
`test-parity-check.py` asserts every `.scoped` command has those runs.

## 2026-10-02 — vbx-cli spelled four bv modifiers its own way, so bv's rules for them never applied

**Symptom:** `vbx-cli --robot-triage --limit 3` and `--robot-plan --depth 2`
answered where bv refuses the same flags under its names (`--search-limit
requires --search`, `--graph-depth requires --robot-graph`, exit 1), and
`--robot-graph --graph-format svg` exported JSON where bv exits 1 with
`invalid --graph-format "svg" (expected one of json, dot, mermaid)`. bv's
`--graph-root` beside triage or `--robot-next` was refused as an unknown flag,
and `--threshold` was parsed and never read. (vbx-pfy, found in vbx-uao.)

**Cause:** vbx-cli predates matching bv flag for flag: it took `--limit`,
`--depth`, `--root` and suggest's bead as `--id`, so `ModifierRules` — keyed by
bv's names — had nothing to hold them to, and the harness could not compare
them refused. bv's `enumRules` were never ported. The engine's triage and next
had no root, because nothing could ask for one.

**Fix:** vbx-cli takes `--search-limit`, `--graph-root`, `--graph-depth` and
`--suggest-bead`, each with bv's rule in `ModifierRules`; the old spellings and
`--threshold` are gone outright (not in production — no aliases).
`--robot-insights` has no limit flag, as in bv. `EnumRules` is bv's
`enumFlagRule` table (`--graph-format`), checked right after the modifiers with
bv's message, `suggestClosest`'s "did you mean" included, and exit 1. The
engine's triage and next take `graph_root`, bv's `RootIssueID`.

**Regression tests:** `ModifierRuleTests` (the four rules' messages,
`--graph-root` accepted beside graph, triage and next only, each
`--graph-format` refusal word for word, case and padding accepted). Go
`TestGraphRootScopesTriageAndNext` (bv's ranking and pick under `--graph-root
fb-1`). `test-parity-check.py` `test_enum_rules_and_bv_spellings` holds the enum
table to bv's source and asserts the old spellings are not parsed;
`parity-check.py` compares each new rule and four bad formats refused, and ten
accepted runs, against bv.

## 2026-10-02 — vbx-cli answered modifiers bv refuses, such as --history-limit beside --robot-orphans

**Symptom:** `vbx-cli --robot-orphans --history-limit 3` exited 0 with a report,
where bv 0.25.2 refuses it: `Error: --history-limit requires one of
--robot-history, --bead-history or --robot-causality`, exit 1. Every history
modifier PR #129 added was as loose (`--network-depth` beside triage, and so
on), and so were forecast, capacity, alert, suggest, graph and priority
modifiers. (vbx-uao, found in vbx-znj. The bead said bv exits 2; measured, its
modifier refusals exit 1.)

**Cause:** vbx-cli checked two of bv's `modifierRules` by hand — the export
modifiers and `--robot-not-ready-labels` — and none of the rest. The history
requests even forwarded `--history-limit` to commands bv never lets it reach.
The two hand checks exited 2, not bv's 1, and the not-ready one's text was not
bv's. `--min-confidence` was also vbx-cli's spelling for priority's and
suggest's confidence, where bv's `--min-confidence` is the history's alone.

**Fix:** `ModifierRules` in VBXCore is bv's rule table for every modifier
vbx-cli parses, in bv's order, with bv's message (`formatRequiredFlags`).
vbx-cli checks it once after parsing, exit 1, and prints `--help`'s modifier
lines from it. `isActive` maps bv's flag names to vbx-cli's (`--bead-history`
is `--robot-history --id`). Priority takes bv's `--robot-min-confidence`,
`--robot-max-results`, `--robot-by-label` and `--robot-by-assignee`, suggest
bv's `--suggest-confidence`.

**Regression tests:** `ModifierRuleTests` (each history modifier refused beside
a command it does not modify, and accepted beside one it does; bv's message
shape; first rule in bv's order wins). `test-parity-check.py`
`test_modifier_rules` holds the table to bv's own `cmd/bv/main.go`, found with
`go list -m`, and requires a refused parity comparison per rule;
`parity-check.py` `MODIFIER_REJECTS` compares each against bv.

## 2026-10-02 — The empty-commit orphan test passed in one checkout and failed in every clean one

**Symptom:** `HistoryViewTests` "A history holding an empty commit has an
orphan report", added by vbx-lh0 in #131, failed on `main` from the moment it
merged: `store.orphans.stats.totalCommits` was 3, the test expected 4. It
failed in isolation and in the full suite, on a fresh worktree, and with the
engine archive rebuilt from the same sources. #131's own verify run reported it
passing. (vbx-n86, found in vbx-twy.)

**Cause:** the test, not the engine. `Fixture.historyStore` commits a copy of
`Fixtures/demo`, so its root commit holds whatever the copy holds. In a clean
checkout that is `.beads/issues.jsonl` alone — a beads-only commit, which bv's
orphan detector leaves out of `total_commits`. So four commits count three, and
`vbx-cli --robot-orphans` and bv 0.25.2 agree on 3 for the same history built
by hand. #131's worktree had a `Fixtures/demo/.bv/semantic/` index in it,
written at 07:59 by `scripts/parity-check.py`, whose search commands run
against `Fixtures/demo` in place (it is gitignored, so nothing showed it). Any
checkout that runs the parity check before `swift test` therefore passes the
old test, and any that runs the suite first fails it. `Fixture.copy` dropped `br`'s local state
but not bv's, the index went into the root commit, the root was no longer
beads-only, and the count was 4. The commit-time dependency was invisible
because the count is a property of the files, not of the clock or git config:
the dates, `init.defaultBranch`, signing and test order were all ruled out.

**Fix:** `Fixture.copy` also drops `.bv/semantic` and `.bv/baseline.json` —
what `.gitignore` keeps out of the repository — and keeps `.bv/recipes.yaml`,
which is shared configuration. The test asserts 3 with the reason, and that the
empty commit is among the candidates, which is what actually proves the
fileless fallback answered. `historyStore`'s git steps now fail the fixture
when one exits non-zero, rather than leaving a history a commit short.

**Regression tests:** `FixtureCopyTests` "A copy leaves bv's local state
behind and keeps its configuration". With the copy change reverted and a `.bv`
index placed in `Fixtures/demo`, it and the empty-commit test both fail (the
latter reading 4); with the change, both pass.

## 2026-10-02 — Every report the app reads from the engine showed a failure as an empty report

**Symptom:** after vbx-lh0 fixed the Orphans tab, History's Hotspots tab and
its "reviewed" count still read `(try? …) ?? .empty`, so a failed engine call
showed as no hotspots and no reviews. A sweep of the app found the same
pattern on every report it displays: label health ("No labels — No bead in
this workspace carries a label"), label flow, attention, repositories (the
section vanished), triage ("Nothing is actionable right now"), triage
feedback, alerts ("No alerts — Nothing looks wrong"), the baseline ("No
baseline"), search presets, hybrid search (the list silently fell back to the
fuzzy ranking), sprints ("No sprints defined"), capacity (zeros), recipes, the
revisions menu, a bead's causal chain, the file lookup, a commit's diff (the
click did nothing), the Cloudflare instructions, and a bead's unblocks — where
`?? []` was cached, so the inspector said "Unblocks 0" for the rest of the
session. Each is a claim about the workspace nothing had checked. (vbx-twy,
found in vbx-lh0.)

**Cause:** one idiom, `(try? await engine.x()) ?? .empty`, copied to every
call site that had a sensible empty value — which made the failure and the
empty answer indistinguishable to everything downstream.

**Fix:** one mechanism instead of a per-panel copy of vbx-lh0's
`orphansError`, which it replaces. `EngineReport` names each displayed
report; `ProjectStore.fetch(_:_:)` is the only way the store reads one, and
publishes a failure under its report in `unavailable` (cleared by the next
success, and on opening another workspace). The views ask
`unavailableReason(_:)`: a pane is replaced by `UnavailableReportView` (via
`.reportAvailability(_:)`), a panel, bar, section or menu shows
`UnavailableReportLabel`, and a count reads "—" through `display(_:from:)`.
Each offers Try Again through `retry(_:)`. A failed triage now clears the
previous ranking rather than keeping it; a failed unblocks read is not cached.
The unused `relatedWork(for:)` and `fileRelations(for:)` were removed rather
than converted. The revisions menu outside a git repository is a normal empty
state, not a failure: the engine throws for it, so `loadRevisions` does not ask.

**Regression tests:** `UnavailableReportTests`. `An engine failure is
published as unavailable, and a retry clears it` runs for every
`EngineReport`, injecting the failure through `injectedFailures` and driving
the load the app uses, so a call site that bypasses `fetch` fails it. `A
failed report draws unavailable, not empty` renders each drawn report twice
through `NSHostingView` — failed, then with the failure swallowed as before —
and compares the scoped region pixel for pixel (`RenderResult.difference`),
because "No labels" and "Label health unavailable" have equal ink coverage.
`A healthy workspace has no unavailable report` and `A workspace outside git
has no unavailable report` keep the normal empty states from reading as
failures.

## 2026-10-02 — `--robot-orphans` failed on this repository, and the app's Orphans tab showed the failure as an empty list

**Symptom:** `vbx-cli --robot-orphans` at this repository's root failed with
`analyzing orphan commit b367a32…: get files changed: git show --name-status
failed: exit status 129: vbx objgit: unsupported git invocation`. bv 0.25.2
answers it. In the app the History view's Orphans tab was empty, with the
header claiming 0 orphans: the store swallowed the error with `try?` and
published `.empty`. The app's own history fixture failed the same way, and
no test looked. (vbx-lh0, found in vbx-znj.)

**Cause:** the orphan detector takes each orphan's files from the walk. When
the walk lists none outside the excluded directories, as for an empty commit
like this repository's root or one touching only `vendor/` or `.bv/`, it asks
git per commit, with `show --name-status --format= <sha> -- . <excludes>`.
`objgit` (ADR-027) knew only `show -s`, so it refused. The differential tests
never saw that command line because no fixture history held such a commit.
The parity fixture had none either, so parity stayed green.

**Fix:** `objgit` answers `show --name-status` and `show --numstat` under an
empty format with git's bytes. That covers a root against the empty tree, a
non-merge against its parent with renames, and a merge as git shows it:
combine-diff's raw form for `--name-status` (the paths that differ from every
parent, one status letter per parent) and the first-parent diff for
`--numstat`. The store publishes an orphan failure as `orphansError`, and the
Orphans tab shows it as "Orphans unavailable" with a Try Again button. The
header count is a dash, never a zero. The correlator's other `git` command
lines were audited against `objgit`'s set. `--grep`, `-p`, `--author`,
`rev-list` and `show --name-only` are on paths vbx never calls (the legacy
patch extractor, the incremental and streaming extractors, the
time-window search), and the new repository-wide test proves it.

**Regression tests:** `TestShowDiffMatchesGit` in `objgit_test.go` compares
both forms with real git on an empty root, an empty commit, renames, binary
and quoted paths, a merge with its own edits, a clean merge and an octopus.
`bvLogs` compares them for every commit of every other scenario.
`TestFilelessOrphanMatchesBV` runs the detector beside bv's on a history with
empty and vendor-only commits. `TestThisRepositoryMatchesBV` does the same
over this repository's whole history and fails on any command line outside
`supportedShapes`. In the app, `A history holding an empty commit has an
orphan report` (`HistoryViewTests`) covers the store; the view's test was
folded into `UnavailableReportTests` by vbx-twy, which replaced
`orphansError` with the shared `unavailable` record. Parity's `history`
fixture gains a vendor-only commit, which its orphan runs now reach.

## 2026-10-02 — Triage's staleness ignored a commit naming the bead, where bv 0.25.2 counts it

**Symptom:** in a repository whose beads were long untouched, a recent code
commit naming `proj-1` ("Closes proj-1: …") left proj-1 stale in vbx's triage.
vbx reported `stale_count` 2; bv 0.25.2 reports 1, proj-2 alone. Staleness is
10 % of the triage score, so the ranking moved too. Only outside a pinned clock,
which is why the parity harness (which pins it) never saw it. (Found in
vbx-k7j.)

**Cause:** `historyForTriage` narrowed triage's copy of the history to the
commits that also produced a bead event, the co-committed links. That was
written against bv 0.20, whose triage never constructed an explicit-id
matcher. bv 0.25.2's triage runs the full correlator, explicit-id and temporal
strategies included, so the narrowing removed activity bv counts.

**Fix:** the narrowing is gone. Triage's history is bv's correlator's report
over the triage's own issues (`triageReport`), converted to bv's type for its
scorer.

**Regression test:** `TestTriageStalenessCountsACommitNamingTheBead` in
`triage_staleness_test.go` (the repository bv 0.25.2 was run on, asserting
`stale_count` 1 and proj-2 the stalest). It fails with the narrowing restored.

## 2026-10-02 — A saved baseline recorded the wrong repository's commit, by spawning `git`

**Symptom:** a drift baseline saved by the engine recorded the commit, subject
and branch of whatever repository the *process* sat in. In the engine's Go
tests that was vbx's own HEAD rather than the fixture's. An app whose working
directory is `/` recorded none. Saving one from the app also started three
`git` processes, which the App Sandbox forbids. (vbx-6s8, found in vbx-9gl.)

**Cause:** `baseline_save` called bv 0.25.2's `baseline.New`, which calls
`baseline.GetGitInfo(".")`: `git rev-parse HEAD`, `git log -1 --format=%s`
and `git rev-parse --abbrev-ref HEAD`, in the process's working directory.
For bv that directory is the project, because bv runs from it; for the
engine it is not.

**Fix:** `newWorkspaceBaseline` builds the `baseline.Baseline` that
`baseline.New` builds, field for field, and `workspaceGitInfo` reads the
three facts from the workspace's object store with go-git — `%s` is ported as
git's subject, and a detached HEAD reads `HEAD`. Save, Load and Summary stay
bv's. `vbx-cli --save-baseline` exposes the save, so the parity harness now
compares it with bv's inside a repository, and has each side's drift check
read the other's file.

**Regression tests:** `TestBaselineSaveSpawnsNoGit` (a stand-in `git` on PATH
records any run) and `TestBaselineRecordsTheWorkspaceCommitNotTheProcesses`
in `baseline_git_test.go` both fail on the old code;
`TestWorkspaceGitInfoMatchesGit` checks the port against git itself. In the
app, `AlertsTests` "A saved baseline records the workspace's commit, not the
process's".

## 2026-10-02 — A baseline saved during Phase 2 recorded no top metrics

**Symptom:** a drift check against a baseline saved over identical beads
sometimes reported a `pagerank_change` warning (exit 2), with every bead
listed as having entered or dropped from the top.
`TestDriftAgainstAnUnchangedBaselineIsClean` flaked on it when other tests
kept the CPUs busy. (Found in vbx-9gl.)

**Cause:** `baseline_save` read the session's PageRank, betweenness and
other leaders without waiting for Phase 2. A save that arrived while Phase 2
was still running wrote empty top metrics. bv's `--save-baseline` analyses
synchronously.

**Fix:** `saveBaseline` waits for the session's Phase 2 first.

**Regression test:** `TestBaselineSaveWaitsForPhase2` in
`forecast_diff_drift_test.go`. It keeps every CPU busy and saves on fresh
sessions. The race belongs to the scheduler, so the test catches the
unfixed code on some runs, mostly the first save in a cold process. With the
fix it always passes.

## 2026-10-02 — `--robot-diff` and `--robot-drift` disagreed with bv once compared

**Symptom:** the new `history` parity fixture showed two differences.
`vbx-cli --robot-drift` reported staleness, cascade and other issue-derived
alerts that bv's `--check-drift --robot-drift` never reports. It also wrapped
them in a different shape. `--robot-diff` reported a bead tombstoned since
the revision as modified, where bv reports it as removed. Its from-snapshot
carried the commit time where bv's carries none. It also had no envelope.
(vbx-9gl)

**Cause:** drift reused the alerts computation, which attaches the issues to
the drift calculator. bv's `--check-drift` attaches none and analyses afresh.
The diff compared every record, tombstones included. bv's history loader
drops tombstones from both sides, as its live load does.

**Fix:** `driftPayload` and `diffSince` follow bv's code paths, over the
request's scope. See the vbx-9gl work-log entry.

**Regression test:** `TestDriftIsBvsCheckDrift` and
`TestDiffComparesTheWholeRevisionWithTheScope` in
`forecast_diff_drift_test.go`. Also the `history` fixture's diff and drift
comparisons in `parity-check.py`.

## 2026-10-02 — `vbx-cli` triage applied the workspace root's feedback from a folder below it

**Symptom:** in a folder below a workspace root whose `.beads` holds a
`feedback.json`, bv 0.25.2's `--robot-triage` reports no `feedback` block and
scores with the default weights. `vbx-cli` reported the root's block and,
from three verdicts on, applied its weights. `--robot-next` and
`--robot-priority` scored with them as well. This happened with and without
`--workspace`. (vbx-15s)

**Cause:** bv reads feedback through `loader.GetBeadsDir("")`, the working
directory's `.beads`, whichever graph it answers over. The engine's
`feedbackDir` for a workspace session is the root's `.beads`.

**Fix:** `OpenConfig.FeedbackFromPath`, which `vbx-cli` sets for every robot
command. It resolves the feedback directory once, at open, with bv's
`GetBeadsDir` over the path. The app leaves it off and keeps the root's
file. It writes verdicts through the same `sessionFeedbackDir` it reads,
so it shows what it records. See ADR-026.

**Regression test:** `feedback_path_test.go`,
`feedbackFromPathCrossesTheBridge` in `EngineTests.swift`, and the
`discovery` fixture's comparisons in `parity-check.py`. Its root now has a
`feedback.json`, and `--robot-priority` joins triage and next there.

## 2026-10-02 — `vbx-cli`'s feedback flags answered over a discovered workspace

**Symptom:** at a workspace root with no `.beads`, or in a folder below one,
bv 0.25.2's `--feedback-accept no-such-bead` fails with `Error loading issues:
failed to read beads directory: open <cwd>/.beads: no such file or directory`
(exit 1). `vbx-cli` printed the discovery notice and the members' warnings,
then `Issue not found: no-such-bead`. On a member's bead such as `api-1` it
recorded the verdict where bv refuses it. Below a root that has a `.beads` of
its own, it wrote to the root's `feedback.json`, and `--feedback-show` and
`--feedback-reset` read and cleared that file instead of the folder's.
(vbx-v1t)

**Cause:** bv answers its four feedback flags in `cmd/bv/main.go` (~2441)
before workspace auto-discovery (~2619) and before it reads `--workspace`.
They use `loader.GetBeadsDir("")` and `datasource.LoadIssues("")`, the
working directory as one repository. `vbx-cli` opened the engine the way
every robot command does, with discovery, and the engine's `feedbackDir`
for a workspace is the root's `.beads`.

**Fix:** `OpenConfig.FeedbackCommand`, set by `vbx-cli` for the four flags
(`answersBeforeDiscovery` in its command table). It skips discovery, ignores
`Workspace`, loads the path as one repository, and resolves the feedback
directory with `GetBeadsDir`. A failed load is kept rather than failing the
open, and a verdict reports it in bv's text. A verdict now also reads
`feedback.json` before it looks up the bead, as bv does, so an unparseable
file is the error even for an unknown id.

**Regression test:** `feedback_command_test.go`, `feedbackCommandSkipsDiscovery`
in `EngineTests.swift`, and `test_feedback_before_discovery` in
`test-parity-check.py`. Parity: `feedback in a discovered workspace` over
`dropped (workspace)` and `feedback below a workspace root` over `discovery`.
Both run on a copy of the whole workspace and compare every `feedback.json`
left in it.

## 2026-10-02 — `vbx-cli` printed none of the loader's warnings where bv prints them

**Symptom:** over a workspace whose load dropped records, bv 0.25.2 prints
each loader warning to stderr — `Warning: skipping malformed JSON on line 5:
…` — before the output of `--feedback-accept`, `--feedback-ignore`,
`--export` and `--export-md`. `vbx-cli` printed none of them. Over a workspace
it also left out bv's `No .beads directory found; using workspace …` notice
and its `N repos failed to load` summary. (vbx-1l6)

**Cause:** bv's loader prints these warnings whenever it loads outside robot
mode (`loadRecorder.finish`, `loadSmart`'s discovery handler, the workspace
loader, and `cmd/bv`'s workspace branch). The engine collected the same
messages for the app's warnings badge and `load_stats`, but never as bv's
stderr lines, and `vbx-cli` printed nothing. Those messages were not the
right source anyway. They hold vbx's own notes, such as "issues.jsonl is
empty; falling back to SQLite", and a `beads.db`'s dropped rows, which bv
never prints. A workspace member keeps only ten of them.

**Fix:** the engine records the lines bv would print as it loads:
`info.load_stderr`, built in `loadstderr.go`, and uncapped like bv's replay.
`vbx-cli` prints them from one function, `printLoadWarnings`. It is called
for every command bv answers outside robot mode after loading: `--export`,
`--export-md`, and each table entry marked `printsLoadWarnings`
(`feedback-accept`, `feedback-ignore`). The call comes after `--recipe`
resolves, because bv resolves a recipe before it loads. `BV_ROBOT` set to a
true value silences them, as it does in bv.

**Regression test:** `loadstderr_test.go`, which captures bv's own workspace
loader's stderr to compare against, and `loadStderrCrossesTheBridge`. Also
`test_load_warnings_follow_bv` in `test-parity-check.py`. Parity: the
`dropped` fixtures no longer skip the feedback runs, and gain a verdict that
lands plus three export runs.

## 2026-10-02 — A repository with its own `.beads` opened as the workspace around it

**Symptom:** a directory holding a `.beads`, under or beside a
`.bv/workspace.yaml`, opened as the multi-repository aggregate in vbx and
`vbx-cli`, while bv 0.25.2 opened the single repository. The two showed
different graphs, ids (namespaced or not) and metrics for the same
directory. (vbx-1y5)

**Cause:** `Session.load` and `Probe` checked for a workspace configuration
first. bv's `discoverWorkspaceConfig` checks `loader.GetBeadsDir` first and
climbs to a configuration only when no `.beads` is reachable.

**Fix:** `discoverWorkspaceConfig` in `workspace.go` ports bv's rule. Both
`load` and `Probe` ask it, and `vbx-cli --workspace` names a configuration
explicitly. See ADR-026.

**Regression test:** `TestDiscoveryPrefersTheBeadsBesideAWorkspaceConfig`,
`TestDiscoveryPrefersTheBeadsInTheDirectoryOverAWorkspaceAbove`,
`TestDiscoveryPrefersTheCheckoutRootsBeadsOverAWorkspaceAbove`; parity over
the `discovery` fixture.

## 2026-10-02 — A workspace member that dropped a record still let `--robot-next` claim

**Symptom:** in a multi-repository workspace whose member held a malformed
line, `vbx-cli --robot-next` emitted a claim command and triage marked its
recommendations claimable, while bv 0.25.2 withheld every claim with
`source_authority_incomplete`. The same envelope reported the dropped record
in `load_stats`. (vbx-koc)

**Cause:** the workspace's claim-safety verdict was `len(warnings) == 0`, and
the warnings list only the members that failed to load. bv's
`newRobotSourceAuthority` marks `claim_safe` false when any enabled member
failed, has `errors > 0`, or read a stale fallback. The single-repository path
already followed bv.

**Fix:** `workspaceClaimSafe` in `loadstats.go` is bv's verdict over the
members' accounting — disabled members ignored, at least one member loaded —
and both workspace load paths, including the unchanged-hash reload, use it.
Robot-next, triage and export provenance all read it through `claimsProven`.

**Regression test:** `TestAWorkspaceMemberThatDroppedARecordClaimsNothing`,
`TestAWorkspaceReloadThatDropsARecordWithdrawsTheClaim`,
`TestWorkspaceClaimSafeFollowsBVsSourceAuthority`; parity over
`Fixtures/dropped-workspace` (`workspace claim gate`).

## 2026-10-02 — A reload could not see a record being dropped

**Symptom:** appending a malformed line to `issues.jsonl` in an open
workspace left the app saying nothing had been dropped: the warnings stayed
as they were, and so did the claim-safety verdict. (vbx-dv5)

**Cause:** the reload is gated on bv's content hash over the decoded records,
and a dropped record is by definition not one of them — the bead set, and so
the hash, are identical either side of it. The gate returned early, before
the warnings and the verdict were replaced.

**Fix:** the unchanged-hash path now replaces the load's accounting —
`load_stats`, the warnings and the verdict — and reports `changed` when any
of it moved (`Session.refreshAccounting`), for the single repository and the
workspace alike. A workspace member added with no beads still reloads as
unchanged.

**Regression test:** `TestReloadFollowsADroppedRecordTheHashCannotSee`.

## 2026-10-02 — A `beads.db` row bv drops stayed in vbx's graph

**Symptom:** a bead whose `updated_at` precedes its `created_at`, or with no
title, was in the graph when read from a `beads.db` and absent when read from
the same beads as JSONL, and bv 0.25.2 dropped it from both. (vbx-dv5)

**Cause:** vbx's JSONL path is bv's loader, which validates each record; its
own SQLite reader skipped only rows with no id. bv's SQLite reader validates
every row and rejects a repeated id.

**Fix:** `LoadSQLite` applies bv's rule — `Issue.Validate`, then the
duplicate check — counts each drop and words its warning as bv does, which
is also what `load_stats` reports for a `beads.db`.

**Regression test:** `TestLoadSQLiteDropsAndCountsWhatBvDrops`; parity over
`dropped (beads.db)`.

## 2026-10-02 — `--label` and `--recipe` were silently ignored by most robot commands

**Symptom:** `vbx-cli --robot-label-health --recipe actionable` — and the
label flow, label attention, blocker chain, search and sprint commands under
either flag — answered over every bead with no `scope` in the envelope, where
bv 0.25.2 answers over the selection. Nothing said the flag had been dropped.
(vbx-shz)

**Cause:** vbx-cli forwarded the scope only to the nine commands it had marked
`scoped`; bv applies it (`scopeLoadedIssues`) before every post-load handler.

**Fix:** a `ScopeRule` per command, read from `cmd/bv`: `scoped` commands
route through `Session.view`; `validated` (`--robot-correlation-stats`)
resolves the recipe as bv does and reads neither flag; `unported` commands —
the git-history family, diff, drift and forecast (vbx-9gl) — refuse either
flag with exit 2 rather than answer unscoped; `ignored` is left for the
commands bv answers before it loads issues and for vbx's own.

Two differences this surfaced, fixed with it: an empty or undated sprint's
burndown wrote `ideal_line: []` where bv writes `null`, and a blocker chain
for a bead outside the set printed `null` with exit 0 where bv prints `Issue
not found: <id>` and exits 1. The chain is also now traced with a bare
analyzer, as bv's is: the scoped view's readiness scope marked a blocker a
root under `--label graph` where bv does not.

**Regression test:** `Engine/bridge/engine/post_load_scope_test.go`;
`TestIdealLineWithoutScopeChangesIsStraight` asserts the null line; and the
parity runs under `--label`, an unknown label, `--recipe` and both for every
scoped command, which `test-parity-check.py` requires of each command
vbx-cli's table marks `scoped`.

## 2026-10-02 — Editing a `.beads/recipes` recipe in the app changed nothing

**Symptom:** found by reading the code, then reproduced in a test. A recipe
defined by its own `.beads/recipes/<name>.yaml` could be opened in the recipe
editor and saved without error, but it went on selecting what it selected
before; deleting it reported success and left it in the list. (vbx-7d5)

**Cause:** `recipe_save` wrote every recipe into `.bv/recipes.yaml`. bv's
loader ranks a project file above that map (builtin < user < `.bv/recipes.yaml`
< `.beads/recipes`), so the saved copy was shadowed by the very file the user
meant to edit. `recipe_delete` only read the map, so it removed that copy and
never touched the file.

**Fix:** both ask bv's loader where the recipe comes from. A `project-file`
recipe is written back to its own file as a single-recipe YAML that bv's
`recipe.LoadFile` reads; deleting one removes the file, and any same-named
entry in `.bv/recipes.yaml`, which removing the file would otherwise uncover.

**Regression test:** `TestProjectFileRecipeIsEditedInItsOwnFile`,
`TestProjectFileRecipeIsFoundByNameNotFilename` and
`TestDeletingAProjectFileRecipeClearsItsShadowedCopy` in
`Engine/bridge/engine/recipes_test.go`; `editProjectFileRecipe` in
`Tests/VBXUITests/RecipeTests.swift` drives the same edit through the store.

## 2026-10-02 — The Alerts label picker was empty on bv 0.25 alerts

**Symptom:** the Alerts panel's label picker offered only "All labels" over
`Fixtures/demo` — and over any workspace — so the engine's `alert_label`
filter (vbx-jnm, PR #102) could not be reached from the app. (vbx-fc7)

**Cause:** `AlertReport.labels` collected each alert's `label`, which bv sets
only on label-level alerts. bv 0.25 puts a bead's labels in a separate `labels`
list, which `HealthAlert` did not decode, and which `--alert-label` matches
along with `label`. Every demo alert carries `labels` and none `label`.

**Fix:** `HealthAlert` decodes `labels`; `allLabels` is `label` plus `labels`
without repeats, and the picker offers the union over the report — the same
set the engine's filter matches.

**Regression test:** `labelPickerIncludesBeadLabels` and
`labelFilterFromPicker` in `Tests/VBXUITests/AlertActionTests.swift`; the first
fails on the old `labels`, the second finds no label to pick.

## 2026-10-01 — `beads-check.py --fix` rewrote the main checkout from a worktree

**Symptom:** run from `.claude/worktrees/<topic>`, `--fix` reported "rewrote N
of N records", yet the worktree's `.beads/issues.jsonl` kept its wrong stamps
and the check went on failing; the shared main checkout was left holding an
uncommitted change to its export. (vbx-p00)

**Cause:** `--fix` called a bare `br update`. `br` resolves its workspace
through git's common dir, so from a worktree it wrote the main checkout's
database and export — the same unpinned-write trap as the entry below. The
script trusted `br`'s exit code and never looked at the file it had checked.

**Fix:** `--fix` passes `--db` to every `br` call: the `beads.db` beside the
checked export, or `BEADS_DB` when that is set, and says which it used. It then
re-reads the export and exits 1 if any record it rewrote still carries a foreign
stamp, so a fix that landed elsewhere is loud. The CLAUDE.md `source_repo`
entry drops its "set `BEADS_DB` from a worktree" caveat.

**Regression test:** `test_beads_fix_from_a_worktree` in
`scripts/test-packaging.py` — a temporary repository with a linked worktree
whose export is mis-stamped; `--fix` from the worktree fixes the worktree's
export, names its database, leaves the main checkout's export byte-identical,
and the check then passes; with `BEADS_DB` pointing at the main checkout it
exits 1 saying the stamps did not land. Fails on the old script; skips, saying
so, when `br` is not on the PATH.

## 2026-10-01 — "`br update --description-file` is a silent no-op" was a worktree write

**Symptom:** CLAUDE.md carried a rule, measured on `vbx-g3q`, that
`br update --description-file` printed the issue, exited 0 and left the
description unchanged, and that only `-d` wrote. The 2026-10-01 upstream drift
investigation could not reproduce it on br 0.6.0 or 0.7.4. (vbx-cd7)

**Cause:** a misdiagnosis. `br` resolves its workspace through git's common
dir, so a write run from `.claude/worktrees/<topic>` goes to the *main*
checkout's `beads.db` and `.beads/issues.jsonl`. The worktree's export — the
file being looked at — is untouched, which reads exactly like a no-op.
Reproduced in temporary repositories on both versions: in a plain checkout the
flag writes; from a worktree it lands in the primary checkout, and `-d` from a
worktree misses in precisely the same way, so the rule's advice ("use `-d`")
would not have helped. The same entry's neighbour said `br update` could not
set `source_repo` at all by implication; it can (`--source-repo`,
`--source-repo-path`), only `br create` cannot.

**Fix:** the CLAUDE.md entry now describes the real symptom — an unpinned `br`
write from a worktree lands in the main checkout — with `--db`/`BEADS_DB` as the
answer, and records that a description shrink below half is refused (exit 4,
`VALIDATION_FAILED`) rather than lost. The `source_repo` entry and the
`beads-check.py` docstring name `br update`'s flags and say `--fix` must be run
with `BEADS_DB` set from a worktree.

**Regression test:** `test_br_worktree_writes_land_in_the_main_checkout` in
`scripts/test-packaging.py` — `--description-file` writes in a plain checkout; a
shrink is refused; an unpinned worktree write exits 0, leaves the worktree's
export alone and lands in the main checkout; `BEADS_DB` pins it to the
worktree; `br update --help` lists `--source-repo` and `br create --help` does
not. Skips, saying so, when `br` is not on the PATH.

## 2026-10-01 — Uncommitted marks ignored a workspace's member repositories

**Symptom:** in a `.bv/workspace.yaml` workspace whose members are repositories
of their own, the uncommitted marks were wrong: with the root in no repository
there were none at all ("No commit to compare against"), and a commit in a
member never cleared anything, because only the root's `.git` was watched.
Found by reading code under vbx-zot. (vbx-d1c)

**Cause:** `refreshDirtyState` compared against `snapshot_at` for `HEAD`, whose
extractor opens the object store of the session's source — for a workspace,
`.bv/workspace.yaml` — and looks for a beads file at that path. The members'
beads are in other repositories. `gitHeadPath` likewise walked up from the
workspace root alone.

**Fix:** for a workspace session, `snapshot_at` with `HEAD` (or no revision)
reads each enabled member's beads file from its own object store at its own
`HEAD`, drops tombstones and namespaces the records with the loader's own
`namespaceIssues`, and returns the union. A member with no repository or no
commits reports its loaded records as `unknown_ids`, which the store leaves out
of the comparison instead of marking them added; with no member readable the
call fails and the state is `unknown`, as before. `info` carries
`git_watch_paths` — each member's git directory, following a worktree's
`gitdir:` pointer — and the store's git watch covers those plus the root's,
re-established on reload when membership changes. A separate list from
`watch_paths`, because a commit changes no bead and the hash-gated reload would
not recompute the marks.

**Regression test:** `workspace_head_test.go` (an edit in one member marks
exactly that bead and a commit in that member clears it; ids are namespaced per
member; a member with no repository is unknown; members of one repository share
a `HEAD`; `git_watch_paths` names each member's `.git`) and
`WorkspaceUncommittedTests.swift` (each member's `.git` is watched; an edit is
marked and a commit in the member clears it through the watch; a member with no
repository is not marked as added).

## 2026-10-01 — A multi-repository workspace never reloaded on a member's edit

**Symptom:** with a `.bv/workspace.yaml` workspace open, a bead written to any
member repository — or a verdict recorded in the root `.beads/feedback.json`,
read since vbx-5ba — never reached the app. The store stayed loaded and
reported that it was watching. Found by reading code under vbx-5ba, then
reproduced by `WorkspaceWatchTests` against the old engine: the watch list was
`.bv/` alone. (vbx-zot)

**Cause:** `ProjectStore.startWatching` watched the directory of
`info.source`, and for a workspace session the source is
`.bv/workspace.yaml`. Every member's data lives in its own repository, outside
that directory.

**Fix:** the engine reports `watch_paths` in `info` and `reload` — `.bv/`, the
root `.beads`, and each enabled member's beads directory (configured and
resolved, existing ones only) — and `FileWatchService.start(directories:)`
watches them in one stream through one debouncer. `reload` compares the list
before the hash gate and re-establishes the watch when membership changes; the
engine refreshes the list even on an unchanged hash, since a member with no
beads leaves the hash alone. The vbx-d9p rule — watch what is open now — is
unchanged.

**Regression test:** `WorkspaceWatchTests.swift` (a member's edit arrives; the
root `feedback.json` reloads; a member added to `workspace.yaml` is watched and
heard) and `workspace_watch_test.go` (the list covers every member, skips
missing directories, and follows membership on an unchanged reload).

## 2026-10-01 — The parity harness's own tests failed after capacity landed

**Symptom:** `python3 scripts/test-parity-check.py`, in the verify block,
failed three checks on `main` after vbx-ko1: `--robot-capacity --agents 3`
"does not name a compared command", and "a label-scoped command that does not
match yet is a skip naming its bead" found no such command. (Found under
vbx-1z7.)

**Cause:** both checks were stale, not the harness. Declarations in
`DECLARED_DIFFERENCES` are keyed by a run's `name`, but the test collected
only `entry["vbx"]`, so a named second run of a command never counted as
compared. And the label check required at least one unmatched label-scoped
run; vbx-ko1 made the last one match.

**Fix:** the test collects `name`, defaulting to `vbx`, as the report does;
the label check asserts only that any unmatched run names its bead.

**Regression test:** `test_declared_differences_are_narrow` and
`test_label_scoped_runs` in `scripts/test-parity-check.py`, which now pass with
the `--agents 3` declarations in place.

## 2026-10-01 — Capacity disagreed with bv, scoped or not

**Symptom:** on `Fixtures/demo`, unscoped, `vbx-cli --robot-capacity` called 5
beads actionable where bv 0.25.2 calls 3, chose the critical path
vbx-12 → vbx-6 where bv chooses vbx-3 → vbx-4 → vbx-13, and so put
parallelisable work at 72% against bv's 85%. With a label it was further off:
`--label engine` gave 2 actionable against bv's 1 for `--capacity-label
engine`, and `--label ui` 6 against 0. Nothing caught it, because
`parity-check.py` did not compare capacity at all. (vbx-ko1)

**Cause:** vbx's capacity was an older port that had drifted from bv's
handler. A bead counted as actionable when no *open bead in the selection*
blocked it, so a blocker outside the label — or one only readiness knows
about — went unseen; bv asks the full-source `ReadinessIndex`. The critical
path was the slowest chain in minutes, where bv's `longestCapacityChain` is
the longest in steps, first in id order. And `--label` was read as capacity's
own filter, where bv has two flags: `--capacity-label` filters, and the global
`--label` scopes. The payload also carried `effective_minutes`, which bv has
not, and lacked the robot envelope.

**Fix:** `capacity.go` ports bv 0.25.2's `handleRobotCapacity` and
`longestCapacityChain`, over `Session.view` for the scope and with the clock
pinned (`robotNow()`). The request takes `capacity_label` for the filter and
`label` for the scope; vbx-cli gains `--capacity-label` and `--robot-capacity`
becomes label-scoped like the rest. `effective_minutes` is gone from the
payload and from Swift's `Capacity`; `BeadsEngine.capacity(label:)` became
`capacity(capacityLabel:)`. As in bv, the envelope's `data_hash` hashes the
issues analysed, so it follows the scope.

**Regression test:** `TestCapacityLabelFiltersWithoutForgettingBlockers`,
`TestCapacityLabelIsTheGlobalScope`, `TestCapacityCriticalPathFollowsBlockingEdges`
and `TestLongestCapacityChainCountsSteps` in `capacity_test.go`, and eight
`--robot-capacity` runs in `parity-check.py` (unscoped, `--agents 3`, two
scopes, three filters, and a filter within a scope).

---

## 2026-10-01 — Alert label filtering kept every alert

**Symptom:** on `Fixtures/demo`, `vbx-cli --robot-alerts --label X` returned
all 18 alerts for `engine`, `ui` and an unknown label alike, where bv 0.25.2's
`--alert-label` returns 6, 9 and 0, and its global `--label` 11, 12 and 0.
(vbx-jnm)

**Cause:** two. vbx's `alertMatchesLabel` kept every alert carrying no
`label`, and an issue-level alert's labels live in `labels`, which it never
read — so nothing was ever filtered out. And vbx-cli sent `--label` to that
filter, where bv has two flags: `--alert-label` filters the alerts, and the
global `--label` scopes the issue set they are computed over.

**Fix:** `alertMatchesLabel` is bv's rule (trimmed, case-blind; an exact
match on the issue's `labels` or the alert's `label`, else a substring of a
detail line; otherwise dropped). The engine request takes `alert_label` for the
filter and `label` for the scope, computed over `Session.view` with the
calculator borrowing the view's analyzer through `ReuseAnalyzer`, as bv's
does — without the borrow a scoped run still raised a cascade and a high-impact
unblock for vbx-3, because a fresh analyzer treats the label's dependency
neighbours as candidates too. vbx-cli gains `--alert-label`; `--label` on
`--robot-alerts` is now the scope, like every other label-aware command.
`BeadsEngine.alerts(label:)` became `alerts(alertLabel:)`.

**Regression test:** `TestAlertLabelsMatchBV` and
`TestAlertMatchesLabelDropsWorkspaceWideAlerts` in `alerts_label_test.go`
(pinned to bv 0.25.2's alerts for each label, scoped and filtered), and the
`--robot-alerts --label` / `--alert-label` runs in `parity-check.py`.

---

## 2026-10-01 — `--label` scoped the graph and nothing else

**Symptom:** on `Fixtures/demo`, `vbx-cli --robot-triage --label engine`
reported 18 issues where bv 0.25.2 reports 13; `--robot-plan` planned 3
actionable beads where bv plans 1, `--robot-priority` had vbx-3 unblocking 6
where bv has 1, and every envelope came back unscoped — no `scope`, and the
unscoped `scope_hash`. Insights and next were likewise unscoped. (vbx-4cz)

**Cause:** bv's `--label` is one global scope (`scopeLoadedIssues`), applied
before any handler runs. vbx-7dm ported it for `--robot-graph` only, as
`Session.labelGraph`; vbx-cli never forwarded `--label` to the other six
commands, and their engine methods had nowhere to take it.

**Fix:** `Session.view` (`scope.go`) is the one scoping step: the label
subgraph's issues, an analyzer built afresh over them with the core beads as
readiness candidates, the unscoped data hash, and the provenance scope behind
`scope_hash`. Graph, triage, plan, priority, next, suggest and insights all
read it; `labelGraph` and `labelScope` are gone. vbx-cli forwards `--label`
through one `labelScoped` flag on the command table. Two empty-selection
encodings came out of it too: priority wrote `recommendations: null` where bv
writes `[]` (the filter reused a nil slice), and insights wrote
`articulation_points: []` where bv writes `null`.

**Regression test:** `scope_test.go` (triage, plan, priority, suggest and
insights pinned to bv 0.25.2's answers for `engine` and `no-such-label`, and
every envelope's `scope`/`scope_hash`), `labelScopedTriageAndPlan` in
`EngineTests.swift`, and each command's `--label engine` / `--label
no-such-label` run in `parity-check.py`.

---

## 2026-10-01 — A label-scoped graph dropped the label's dependency context

**Symptom:** on `Fixtures/demo`, `vbx-cli --robot-graph --label engine`
exported 6 nodes and 3 edges where bv 0.25.2 exports 13 and 11 (`ui`: 9 vs
11), and for an unknown label vbx omitted `data_hash` and `filters_applied`,
which bv keeps. The envelope already matched; the payload did not. (vbx-7dm)

**Cause:** vbx handed the label to `export.ExportGraph`, whose own filter keeps
only the labelled beads. bv 0.25 never does: `--label` is a global scope, and
`scopeLoadedIssues` replaces the loaded issues with the label subgraph's
`AllIssues` — labelled beads plus their direct dependency neighbours —
before the graph handler analyses that set afresh and exports it unfiltered,
adding `filters_applied.label` itself. bv's `data_hash` comes from its
envelope, so it survives the exporter's early return on an empty graph.
`parity-check.py` never passed `--label`, so nothing compared it.

**Fix:** `Session.labelGraph` (robot.go) ports the selection, with the
candidates and the full-source readiness authority bv's analyzer gets; the
label is no longer passed to the exporter, and `data_hash` is always set.
`parity-check.py` now runs label-scoped commands; the ones that differ for
other reasons are skips naming vbx-4cz, vbx-jnm and vbx-ko1.

**Regression test:** `TestLabelGraphIsTheLabelSubgraph` and
`TestUnknownLabelGraphKeepsTheDataHash` (`graph_label_test.go`, node ids pinned
to bv 0.25.2's), and `--robot-graph --label engine` / `--label no-such-label`
in `parity-check.py`.

---

## 2026-10-01 — Triage reported staleness bv never would, from history it could not use

**Symptom:** over `Fixtures/sprints` while its `issues.jsonl` was still
uncommitted, `--robot-triage` reported `spr-12` 28 days stale and bv 0.25.2
reported no staleness at all. Committing the fixture made them agree. (vbx-8u3)

**Cause:** not the untracked file itself — at a repository's root, bv walks an
untracked beads file too and falls back to `updated_at` exactly as vbx did. The
divergence was in *whether* the walk runs. bv's `handleRobotTriage` leaves the
history nil, and so staleness absent, in two cases vbx walked anyway: when
SOURCE_DATE_EPOCH pins the clock (status `skipped`, because a walk raced against
a wall-clock deadline cannot give stable bytes), and when the workspace
directory is not itself a checkout — bv's `ValidateRepository` looks for `.git`
there and never further up. vbx's object store finds the enclosing repository,
found no events for the never-committed file, and `ComputeStaleness` fell back
to `updated_at`. Once committed, recent commit events made both sides report
nothing stale, which hid the difference.

**Fix:** `Session.triageHistoryGate` applies both of bv's refusals before the
walk: `skipped` under a pinned clock, `error` when `ValidateRepository` rejects
the workspace directory. The History view still walks up to the enclosing
repository; only triage's score has to agree with bv.

**Regression test:** `TestTriageStalenessIsAbsentWithoutUsableHistory` (nested
workspace with the beads file untracked and committed, no repository, pinned
clock — each checked against bv 0.25.2), and
`TestTriageStalenessFallsBackToUpdatedAtAtARepositoryRoot` for the case both
tools still compute. `parity-check.py` exercises the pinned-clock rule in every
workspace it runs.

---

## 2026-10-01 — The burndown counted a reopened bead as done

**Symptom:** a sprint bead that was closed and then reopened kept burning down
on the actual line from its old close date, so the sprint read one bead better
than the truth for the rest of the sprint. (vbx-e8n)

**Cause:** the port of bv's `generateDailyBurndown` tested `closed_at` alone.
bv tests `status == closed` *and* `closed_at` — in v0.20.0 as in v0.25.2 — and
a reopened bead keeps the `closed_at` of its earlier close. No fixture had a
reopened bead, and none had sprints for the parity check to compare.

**Fix:** the daily points require the bead to be closed now. `Fixtures/sprints`
holds such a bead (`spr-4`), and `parity-check.py` now compares
`--robot-burndown` over it.

**Regression test:** `TestBurndownOverTheSprintsFixtureMatchesBV` (daily
remaining pinned to bv 0.25.2's `10 9 9 9 8 8 8 8 7 7 7 7 7`; the old rule gives
one fewer from 2026-08-20 on), and `--robot-burndown` in `parity-check.py`.

---

## 2026-10-01 — The watcher debounce test failed under a loaded suite

**Symptom:** `The watcher fires on a real file change and debounces a burst`
failed once in a full `swift test` run (`fired <= 3`, 14 s instead of ~1.5 s)
and passed alone and on the rerun. (vbx-7a2)

**Cause:** the test, not the watcher. It spaced four writes 20 ms apart against
a 0.15 s debounce and then demanded at most three notifications. When a loaded
scheduler stretched those sleeps past the window, each write *correctly* fired
on its own, and the fixed threshold called that a failure. Running the old test
with the gap set to 200 ms fails every time (`fired 5×`). Neither CPU burners
nor freezing the runner with SIGSTOP reproduced it, because both slow the writes
and the delivery together.

**Fix:** the debounce is now `Debouncer`, run by an injected scheduler. Its
collapse property is pinned on a virtual clock in `DebouncerTests`, with no
sleeps at all. The real-FSEvents test records when each event reached the
debounce and bounds the notifications by the gaps it actually saw: at most one
per gap of a window or more, plus one. It also polls for the first notification
instead of sleeping a fixed 900 ms.

**Regression test:** `DebouncerTests` (burst collapses, spaced signals do not,
a signal restarts the window, cancel) and `watcherFires` in `WatchTests`. With
the inter-write gap forced to 200 ms, the new test passes where the old one
failed. Removing the cancel from `Debouncer.signal()` fails both.

---

## 2026-10-01 — A beads.db listed equal-ranked beads in a different order from bv

**Symptom:** on a beads.db workspace, lists whose entries tie (the 18 stale
beads in `--robot-alerts`, a label's issue list and its `top_issue` in
`--robot-label-health`) came out in a different order from bv's over the same
database, while the JSONL form of the same beads matched. (vbx-dj4)

**Cause:** `LoadSQLite` sorted the loaded beads by id (`rdy-11` before `rdy-7`).
bv's SQLite reader returns them `ORDER BY updated_at DESC` (by id when there is
no `updated_at`), and every stable sort downstream keeps the loader's order on
ties.

**Fix:** the query carries bv's `ORDER BY` clause, spelled as bv spells it and
with no tie-break of vbx's own, so rows that tie on `updated_at` come back in
the order SQLite yields to bv too. The id sort is gone.

**Regression test:** `TestLoadSQLiteOrdersAsBvDoes` in
`Engine/bridge/engine/sqlite_test.go` inserts beads whose update order is
neither id nor insertion order, with a tie that id order would reverse, and
checks the schema without `updated_at` falls back to id order.

---

## 2026-10-01 — A failed edit showed br's log instead of br's error

**Symptom:** when an edit failed under br 0.7.4, the alert read
`ERROR fsqlite_pager::pager: group-commit callback failed …` — the first of 24
log lines — rather than what went wrong and what to do about it. Under any br
version, a failure with an empty stderr (an unknown id, an invalid priority)
showed the raw JSON blob. (vbx-jmu)

**Cause:** `BeadWriter` preferred stderr whenever it was non-empty. br answers a
failed `--json` command with `{"error":{"code","message","hint",…}}` on stdout —
0.6.0 and 0.7.4 alike, checked for an unknown id, an invalid priority, an empty
title and a label on an unknown id — while 0.7.4 writes its tracing log to
stderr.

**Fix:** `BeadWriter.failureMessage` shows the JSON error's `message`, plus
its `hint` after an em dash when the hint is present and not `null`. Decoding
requires only `message`, so unknown fields and a missing hint are tolerated.
Without a JSON error it falls back to stderr (argument errors), then stdout.

**Regression test:** `jsonErrorBeatsNoisyStderr` in `BeadWriterTests.swift`
feeds vbx-1sw's captured 0.7.4 stdout with 24 pager lines on stderr and asserts
the message and hint are shown; `plainStderrStillShown` keeps the stderr
fallback; `jsonErrorWithoutHint` and `structuredErrorIsTolerant` cover the
decoding.

**Prevention:** stderr is a log stream for br, not its error channel; read the
structured error first for any new `br` call.

---

## 2026-10-01 — br 0.7's database side files could be committed

**Symptom:** after br 0.7, the main checkout showed
`beads.db-wal-cert`, `beads.db-wal-cert-head`, `beads.db.fsqlite-migration-state`
and, after `br doctor migrate-schema apply`, five
`.beads.db.schema-migration-<run>.vacuum-*` files as untracked. Staging `.beads`
would have committed one machine's database state. (vbx-1a7)

**Cause:** `.beads/.gitignore` predates fsqlite 0.2/0.3. `*.db-wal` matches only
that exact suffix, and the vacuum copies end in `.vacuum-…` where the existing
globs want `.db-` or `.tmp-` — the suffix escape the file already records twice.
br 0.7 also leaves `.br-wal-index-*/` quarantine directories, which br's own
canonical `BEADS_GITIGNORE` does not list.

**Fix:** the rules from br 0.7.4's `BEADS_GITIGNORE` (`*.db-wal*`,
`*-fsqlite-ns-gate`, `*-fsqlite-ns-use`, `*.vacuum-wal-cert*`,
`*.fsqlite-migration-state`, `.write-waiters.lock/`) plus `.br-wal-index-*/`.

**Regression test:** `test_beads_side_files_are_ignored` in
`scripts/test-packaging.py` runs `check-ignore --no-index` on every observed
side-file name (failed on nine before the fix), and asserts the tracked set is
exactly `.gitignore`, `config.yaml` and `issues.jsonl`, none of them ignored.

**Prevention:** after a br upgrade, diff its `BEADS_GITIGNORE`
(`src/cli/commands/init.rs`) against `.beads/.gitignore`, and add any new name
seen untracked in `.beads/` to `BR_SIDE_FILES`. The file watch needs nothing:
churn in these files reloads, and the reload is gated on the data hash.

---

## 2026-10-01 — The app spawned trackers when opening a multi-repository workspace

**Symptom:** opening a `.bv/workspace.yaml` workspace in the app ran
`br update --help` for every repository with tracker metadata, and
`bd export -o …/issues.jsonl` for every Dolt-backed one — subprocesses the App
Sandbox forbids, each with up to a two-second timeout on every load and reload.
vbx-ut6 had stopped this for a single repository only. (vbx-jvj)

**Cause:** the workspace path called bv's `workspace.LoadAllFromConfig`, whose
`loadSingleRepo` calls `loader.AttachIssueOrigins` and
`loader.PrepareBeadsDirForRead(…, refreshBDExport=true, …)` unconditionally;
v0.25.2 has no option to skip either. The app replaced the origins afterwards,
but by then the probe had run.

**Fix:** workspaces load through `workspace_loader.go`, a port of bv's
`AggregateLoader` built on bv's exported loader and workspace functions, whose
origin binding and bd refresh come from the session: live for vbx-cli, the
app's explanatory origin and no refresh for the app. `bindWorkspaceOrigins` is
gone — the app binds per repository, before namespacing, as bv does.

**Regression tests:** `TestTheAppNeverSpawnsTheTrackerForAWorkspace` (stand-in
`br` and `bd` on PATH; failed before the fix with both recorded), its control
`TestTheCLIAsksEveryWorkspaceTracker`, `TestWorkspaceLoaderMatchesBV` (the port
against bv's loader on six workspace shapes),
`TestWorkspaceLoaderLiveCaseBindsATracker`,
`TestTheAppsWorkspaceOriginsCarryLocalIDs`.

**Prevention:** a bv upgrade that changes its workspace loader fails
`TestWorkspaceLoaderMatchesBV` rather than drifting from the port. If bv gains
an option to skip origin binding, drop the port for it.

---

## 2026-10-01 — Recipes, beads.db and tombstones disagreed with bv's readiness

**Symptom:** on `Fixtures/readiness`, the `actionable` recipe selected four
beads bv 0.25.2 withholds — rdy-16 and rdy-17 (children of a blocked parent),
rdy-5 (`defer_until` in 2099) and rdy-9 (blocked by a bead no workspace has) —
and `blocked` missed the same ones. Opened as a `beads.db`, rdy-5 read as ready
and rdy-11, blocked only by the tombstone rdy-10, read as blocked. On the JSONL,
vbx counted 21 beads where bv counts 20, which moved triage counts, the graph,
suggestions, label health, priority confidence and the data hash. (vbx-hjz)

**Cause:** three copies of logic bv 0.25 had moved on from. `filterByRecipe` was
vbx's reproduction of bv 0.20's recipe filter, which counted only direct
blocking edges to an existing open bead; bv 0.25 applies recipes with
`recipe.Apply` over its `ReadinessIndex` (parent gating, deferral, missing
blocker = unknown). `LoadSQLite` neither read `defer_until` nor kept rows with
`deleted_at`, so the tombstone vanished and its dependent waited on a missing
blocker. And the session analysed tombstones, which bv's loaders keep out of
the visible set while feeding them to readiness as resolved.

**Fix:** recipes go through bv's `recipe.Apply` with the session's readiness
authority (malformed time filters are an error, and `recipe_save` refuses a
recipe bv's loader would skip). `LoadSQLite` reads `defer_until`, keeps every
row, and marks a tombstone by status or a nonzero `tombstone` column, as bv
does. The session keeps every record for the app, analyses the visible set, and
builds readiness over both — including the tombstone ids bv's workspace loader
reports without records. See ADR-021.

**Regression tests:** `TestReadinessFixtureRecipesMatchBv`,
`TestReadinessFixtureSQLiteMatchesBv`,
`TestReadinessFixtureTombstoneIsResolvedButNotAnalysed`,
`TestWorkspaceTombstoneResolvesItsDependents`,
`TestReloadSeesAChangeConfinedToATombstone`, `TestLoadSQLite` (deleted row and
`defer_until`), `TestLoadSQLiteHonoursTheTombstoneColumn`,
`TestRecipeActionableUsesTheReadinessAuthority`,
`TestRecipeUnparseableDateIsAnError`, `TestSavingAnInvalidRecipeIsRefused`; in
Swift, "Recipes select bv 0.25.2's ready and blocked sets".

---

## 2026-10-01 — Label health, alerts and priority ignored the pinned clock

**Symptom:** with the engine on bv v0.25.2, `parity-check.py` (which pins
`SOURCE_DATE_EPOCH`) reported `--robot-label-health`, `--robot-alerts` and
`--robot-priority` as differing: vbx measured freshness, inactivity and
staleness from the wall clock, bv from the pinned instant — 33 days apart on
the demo. (vbx-48y)

**Cause:** bv 0.23–0.24 extended `SOURCE_DATE_EPOCH` from triage to label
health and attention, priority impact, drift alerts, ETA, burndown, forecast,
recipes and the robot envelope, and gave the analyzer and the drift calculator
a `SetNow`. vbx's `robotNow()` was used by triage only, by design for bv
v0.20; the analyzer defaulted its clock to its construction time.

**Fix:** every analysis site reads `robotNow()`; `drift.Calculator` gets
`SetNow(robotNow())`; and the session's analyzer has its clock set per call by
`Session.pinClock`, under a mutex, immediately before any method that reads it
(plan, actionable, recommendations, blocker chain, unblocks, priority, the
baseline's actionable count). Setting it once at load — the obvious fix — also
passes parity, but the app holds a session for hours and would freeze every
staleness and readiness figure at the moment the workspace was opened. Load
time and a deploy commit's timestamp stay on the wall clock: they are not
analysis.

**Prevention:** `Engine/bridge/engine/clock_test.go` opens one session and
calls it at two pinned instants: label-health freshness moves by exactly the
gap, a deferral that expires between them makes the bead actionable, impact
staleness rises, and an inactivity alert appears. All fail on the old code; the
actionable test also fails with the clock set once at load.

---

## 2026-10-01 — `waits-for` and `conditional-blocks` drawn as non-blocking

**Symptom:** after the engine moved to bv v0.25.2, a bead held only by a
`waits-for` or `conditional-blocks` edge was blocked in the engine's
actionable set and metrics, while the graph laid the edge out as
non-blocking and the inspector labelled it as an informational link. (vbx-850)

**Cause:** bv v0.25.0 (commit 55ec82b) widened `IsBlocking()` to
`"" || blocks || conditional-blocks || waits-for`. The Swift copy in
`DependencyType.isBlocking` still encoded the v0.20 rule — `""` and `blocks`
only — which the 2026-08-19 entry below had narrowed it to. Both entries were
right for their bv; nothing tied the Swift copy to the engine's version.

**Fix:** `DependencyType` gains `.conditionalBlocks` and `.waitsFor` (the enum
stays open via `other(String)`), and `isBlocking` returns true for both. The
switch is exhaustive, so a new named case has to decide its blocking.

**Prevention:** `blockingAgreesWithEngine` in `Tests/VBXEngineTests` writes a
workspace with one open blocker per dependency type bv defines (plus `""` and a
custom type), asks the real engine for the actionable set, and asserts it
agrees with Swift's `isBlocking` for each — so the next upstream change fails a
test instead of drifting. `ModelTests.waitsForAndConditionalBlocksBlock` pins
the two types directly. Both fail without the fix.

---

## 2026-10-01 — Stale acknowledgements passed `build-notices.py --check`

**Symptom:** after bumping `beads_viewer` from v0.20.0 to v0.25.2, which moved
fourteen modules in `go.mod`, `python3 scripts/build-notices.py --check` still
passed against `Resources/ACKNOWLEDGEMENTS.md` written for the old versions.
The app would have shipped the licence texts of releases it does not contain.
(vbx-ft9)

**Cause:** `--check` only asserted that every `go.mod` module was *named* in
the notices (`### <module>`) and that bv's rider was present. The `Version`
line under each heading was never compared, and a module dropped from `go.mod`
but still acknowledged was not noticed either.

**Fix:** `problems()` reads each `### <module>` / `Version <v>` pair and reports
missing modules, modules at the wrong version (naming both versions), modules
no longer in `go.mod`, and a missing rider. Still offline: it reads only the
committed file and `go.mod`.

**Prevention:** `test_notices_check_catches_version_drift` in
`scripts/test-packaging.py` runs the real script against a scratch `go.mod` and
notices file and asserts that an old version, a missing module, a leftover
module and a missing rider each fail and are named. The old-version and
leftover cases pass under the previous check.

---

## 2026-10-01 — An edit failed with `br` 0.7.4 after `bv` had read the workspace

**Symptom:** with `br` 0.7.4, once any stock SQLite client (`bv`, `sqlite3`)
had opened `.beads/beads.db`, the next edit from vbx hung for ~17 s and then
failed, showing a line of `fsqlite_pager` log as its message. Repeating the same
edit succeeded. Reproduced against a copy of a real workspace: exit 2, stdout
`{"error":{"code":"DATABASE_ERROR","message":"Database error: database is busy
(recovery in progress)", … "retryable": false}}`, 24 `ERROR fsqlite_pager`
lines on stderr; the next `br update` exited 0. (vbx-1sw)

**Cause:** upstream, in `br` 0.7.4's pager — a stock reader leaves the WAL
index in a state 0.7.4 recovers from only after failing the write that found
it. 0.6.0 does not do this; vbx's own reader (`mode=ro&immutable=1`) does not
trigger it.

**Fix:** `BeadWriter` re-sends a write once when it fails with exactly that
text (`isRecoveryInProgress`), and reports a second failure as usual. Every edit
vbx sends is idempotent — set priority, set title, add or remove a label — so a
re-send is safe whether or not the failed attempt landed. Any other failure,
including a plain "database is busy", is still reported at once.

**Prevention:** five tests in `Tests/VBXAppCoreTests/BeadWriterTests.swift`.
`recoveryInProgressIsRetriedOnce` fails on the first attempt with the captured
output and asserts the identical command is sent twice and succeeds;
`recoveryRetryThroughRealProcess` does the same through the real `Process`
runner with a stub `br` script; the others pin that it retries only once, never
for another error, and only on a non-zero exit. Three fail with the retry
removed.

---

## 2026-10-01 — A copied fixture's first `br` write could not find any bead

**Symptom:** every test that copied `Fixtures/demo` and then wrote through
`br` failed — 24 assertions across Title editing, Priority editing and
Uncommitted beads, red on a clean `main`. By hand, in a copy, `br update vbx-12
--priority=1` answered `ISSUE_NOT_FOUND` while `br list` in the same directory
listed vbx-12, and after that `br list` the same update succeeded. (vbx-fcq)

**Cause:** `Fixture.writableStore()` and `committedStore()` copied the whole
fixture directory, including any `.beads/beads.db` a checkout had picked up
from someone running `br` there. That database is a local cache of the JSONL,
not part of the fixture, and the copied one did not hold the JSONL's rows. A
read imported the JSONL first; the lookup behind a write did not, and the write
was the first command every such test issued.

**Fix:** both helpers now copy through `Fixture.copy(from:prefix:)`, which keeps
`.beads/issues.jsonl` and removes everything else in `.beads/`, so `br` builds
its cache from the JSONL the test is about. `br` 0.6.0 also no longer
reproduces the failure on its own — a stale, newer or corrupt `beads.db` beside
a full JSONL all accept the write — but the fixture should not depend on that.

**Prevention:** `Tests/VBXUITests/FixtureCopyTests.swift`. `copyDropsBRCache`
plants a database, WAL and lock in a source workspace and asserts the copy
holds only `issues.jsonl`; it fails with the removal taken out.
`firstCommandIsAWrite` issues a `br` priority write as the first command
against a cold copy and reads it back.

---

## 2026-10-01 — `br` in `~/.local/bin` was invisible to a Finder launch

**Symptom:** launched from Finder or the Dock, vbx reported `br` missing and
every edit failed, while the same build launched from a terminal edited fine.
(vbx-9y7)

**Cause:** a GUI launch inherits launchd's minimal `PATH`, so
`BeadWriter.locateBR()` relies on its fixed list of install locations —
`~/.cargo/bin`, `/opt/homebrew/bin`, `/usr/local/bin`. `br`'s own installer
puts it in `~/.local/bin`, which was not on the list.

**Fix:** `~/.local/bin` is probed after `PATH` and before `~/.cargo/bin`. The
list is now built by `BeadWriter.brCandidates(path:home:)`, separate from the
probe, so it can be asserted without depending on what is installed.

**Prevention:** `brCandidatesIncludeLocalBin` and `brCandidatesPreferPath` in
`Tests/VBXAppCoreTests/BeadWriterTests.swift` pin the full candidate list and
its order; both fail with the `~/.local/bin` entry removed.

---

## 2026-10-01 — `-lvbxengine` linked SwiftPM's own `libVBXEngine.a`

**Symptom:** under Swift 6.4's default build system, `swift build` and `swift
test` failed to link `vbx-cli` with `_vbx_call`, `_vbx_open`, `_vbx_probe` and
the rest undefined, although `Engine/build/libvbxengine.a` was freshly built.
`--build-system native` linked, but that build system is deprecated. (vbx-lss)

**Cause:** the new build system writes a static library per target into
`.build/out/Products/Debug`, including `libVBXEngine.a` for the Swift
`VBXEngine` target, and puts that directory on the search path ahead of
`-L Engine/build`. On case-insensitive APFS `-lvbxengine` resolves to the first
match, which was SwiftPM's Swift archive rather than the Go one.

**Fix:** the Go archive is now `libvbxgo.a` (header `libvbxgo.h`), a name no
Swift target folds to. Renaming the archive was preferred to renaming the
target: `VBXEngine` is a module name imported throughout the sources and tests,
while the archive name appears in a handful of build files. An existing
checkout keeps a stale `Engine/build/libvbxengine.a` until it is deleted; it is
gitignored and nothing links it.

**Prevention:** `test_engine_archive_name_cannot_collide` in
`scripts/test-packaging.py` fails when any `.linkedLibrary` in `Package.swift`
case-folds to a target or product name, checks that the detector still flags
the old pair, and asserts `build-engine.sh`, `Package.swift` and the module map
agree on the archive and header names.

---

## 2026-10-01 — Go 1.27 stamped the engine's `go.o` with macOS 13.0

**Symptom:** after Homebrew moved Go to 1.27.1, `./scripts/build-engine.sh
--check` failed with "archive objects target macOS 13.0 14.0, expected only
14.0", on both bv v0.20.0 and v0.25.2. Go 1.26.6 passed. (vbx-yms)

**Cause:** the archive's `go.o` is written by Go's own linker, not by the C
compiler, so the `-mmacosx-version-min` cgo flags never reached it directly.
Up to 1.26 the linker copied the platform load command from the cgo host
objects, which is how it ended up at 14.0. Go 1.27 no longer copies a macOS
platform and writes its built-in default — `macOS = {13, 0, 0}` in
`cmd/link/internal/ld/macho.go` — unless `-macos=<version>` overrides it.

**Fix:** pass `-ldflags=-macos=$MACOS_DEPLOYMENT_TARGET`. Go 1.26's linker has
no `-macos` flag and refuses the build if handed one, so the script asks `go
tool link -help` whether it is offered and passes it only then. That was chosen
over pinning the toolchain to 1.26: a pin trades a red check today for a
download and a stale compiler later, while this builds under both and
`assert_archive_target` still checks the artefact either way. Verified with
both installed toolchains, host-only and `--universal`.

**Prevention:** `test_go_linker_gets_the_deployment_target` in
`scripts/test-packaging.py` runs a copy of the script against a stub `go`, once
with a linker that lists `-macos` and once without, and asserts the flag is
passed in the first case and absent in the second. It fails on the unfixed
script.

---

## 2026-08-24 — Every row started 16pt in, and a test measured where the mark used to be

Two findings, one measurement session. The first was reported; the second was
sitting red on `main` and nobody had noticed.

### The row started too far in

**Symptom:** reported from a real build — the gap between the uncommitted mark
and the ID column was right, and the gap between the mark and the left edge of
the table was too big.

**Cause:** those cannot both be fixed by moving the mark. Moving it left reopens
the gap it had just closed. What was too wide was the table's own leading
margin, and that is set by `NSTableView.style`. Measured on the real table, as
the first cell's `minX`:

```text
.inset      16pt        .plain       8pt        .fullWidth   6pt
```

It was `.inset`.

**Fix:** `.fullWidth`, which suits a table that fills its window rather than one
in a sidebar, and starts the row 6pt in. The style moves *only* that margin —
`intercellSpacing` measures 17pt under all three, so every gap between columns
is unchanged, and the mark still stops 4pt short of the id exactly as it did.

**A claim that was wrong, and is now corrected in place:** two comments said the
17pt spacing was "because an inset-style table" put it there. It is not the
style's doing — 17pt under `.inset`, `.plain` and `.fullWidth` alike. The
comments said so confidently enough that the next person would have believed
them while changing the style.

**Prevention:** `The row starts near the table's leading edge` asserts the first
cell's `minX` is 8 or less, and that the gap before the id still equals the
table's own `intercellSpacing` — so the margin cannot be bought out of the
spacing beside it. Confirmed to fail at exactly 16.0pt under `.inset`. It
asserts the outcome rather than the enum: a future style with a small inset
would be just as correct.

### And the test that had gone red

**Symptom:** `The gutter draws a mark in the real table after a real write`
failed on a **pristine checkout of `main`**, in 1.4s, reporting
`(marked → 0.0) > (clean → 0.0)` — no ink in the gutter for any row, marked or
clean.

**Cause:** not flakiness, and not the style change — it fails identically under
`.inset`. The mark had been given a negative trailing inset so it could sit in
the spacing before the id, which put it **outside the gutter cell**. The test
measures ink inside that cell, so it measures the one place the glyph was
deliberately told not to be. Its sibling, `The mark sits next to the ID`, was
written for the overhang and measures zones relative to the id cell, so it kept
passing — which is why a red suite looked like one flaky test rather than a
stale assertion.

**Fix:** the measured rect is the cell **plus the overhang**, taken from
`contentTrailingInset` rather than written as a number, so moving the mark again
moves the measurement with it. The clean-row control is measured the same way
and still discriminates.

---

## 2026-08-23 — A development certificate signed a release, and every check passed it

**Symptom:** the first release ever cut got as far as Apple and no further. The
build was clean — universal, signed, `codesign --verify --deep --strict` passed,
disk image built and submitted — and came back six minutes later:

```text
  status: Invalid
  "The binary is not signed with a valid Developer ID certificate."
      vbx.app/Contents/MacOS/vbx-cli   x86_64 · arm64
      vbx.app/Contents/MacOS/vbx       x86_64 · arm64
```

then `stapler` failed with error 65, because there was no ticket to staple.

**Cause:** `VBX_DEVELOPER_ID_APP` was an **Apple Development** certificate.
`codesign` signs with one happily and the local verification passes, because
the signature is perfectly valid — it is simply not a distributable one.

Nothing caught it because `assert_identity` took the kind as an argument —
`assert_identity "$DEVELOPER_ID_APP" "Developer ID Application"` — and used it
**only in the error message**. The check underneath asked whether the configured
string appeared in `security find-identity` at all. So the label named a
certificate the code never looked for, and `--check` reported

```text
  Developer ID cert      in the keychain
```

which was true, and useless.

**The family this belongs to.** *Two preflight checks that failed closed on
their own bugs*, below, are the same defect pointing the other way: those
accused a working setup, this one blessed a broken one. A check that fails
**open** is the more expensive of the two — the ones that fail closed cost an
investigation, this one costs a universal build and a round trip to Apple before
anything says a word, and what finally says it is Apple.

**Fix:** `identity_is` compares the identity against the canonical common-name
prefix Apple issues — `Developer ID Application: Name (TEAMID)` — and the label
is load-bearing now at all three call sites (Developer ID, Apple Distribution,
3rd Party Mac Developer Installer). It runs **before** the keychain lookup and
**before** the dry-run return, so the wrong kind of certificate is refused
without building anything, and `--check` reports the kind rather than mere
presence:

```text
  Developer ID cert      NOT a Developer ID Application certificate
                         only that kind notarizes; create one at
                         https://developer.apple.com/account/resources/certificates
```

**Prevention:** `test_a_certificate_of_the_wrong_kind_is_refused` configures an
`Apple Development` name and asserts `--check` reports the kind, `--dmg` is not
ready, `--dmg --dry-run` fails *before* building, and the refusal names the kind
needed without leaking the certificate's name — plus that a correctly named
identity is still accepted, so the check is not a wall.

---

## 2026-08-23 — A commit left the uncommitted gutter marking rows that were clean

**Symptom.** Nothing visible at the moment it happens, which is what makes it
easy to ship: after committing, the list keeps drawing `*` and `+` beside beads
that are now committed, until an unrelated edit forces the table to redraw.

**Cause.** `BeadTable` reloads only when its row fingerprint changes — a guard
that exists because `updateNSView` runs on every unrelated state change in the
enclosing view, and reloading unconditionally cancels an in-progress edit on
every keystroke elsewhere in the app. The fingerprint was built from the bead's
id, title, priority and status. **A commit touches no bead**: `HEAD` moves and
every mark clears at once, so the fingerprint is byte-identical before and
after, no reload happens, and the gutter keeps its stale marks.

The same reasoning is already written down one layer up — ADR-015 watches
`.git` as well as the bead file because a commit does not touch the export. The
watch fired and the state was recomputed correctly; the table simply declined to
redraw it.

**Fix.** The mark is part of what a row draws, so it is part of the fingerprint.

**Regression test.** `Committing changes the row fingerprint, so the gutter
reloads` in `Tests/VBXUITests/UncommittedBeadsTests.swift` — builds the
fingerprint twice over identical rows, once with a bead marked and once without,
and requires the two to differ. Confirmed to fail on the unfixed code.

**Prevention.** Any derived, per-row appearance that does not come from the
`Issue` record needs the same treatment. The fingerprint is the list of things a
row's appearance depends on, and anything drawn from outside the record — the
dirty mark today, a correlation or heat overlay tomorrow — has to be in it.

---

## 2026-08-22 — File ▸ New Window opened no window

**Symptom:** ⌘N did nothing. No window, no error, no log line. Opening a
workspace from Recent Workspaces worked, which made it look like a problem with
the empty state rather than with the command.

**Cause:** the command was `openWindow(value: String?.none)`.

`openWindow(value:)` is generic over `D: Codable & Hashable`. `String?` satisfies
that, so the call compiles — and SwiftUI then resolves which scene to present by
the **type** of the value. The group is declared `WindowGroup(for: String.self)`;
nothing declares `String?`. No scene matched, so nothing opened, and a call that
matches no scene is not an error.

The recents menu passes `entry.path`, a plain `String`, which is why one route
into the same window group worked and the other did not.

**Fix:** the group carries an identifier and the command opens by it —
`openWindow(id:)` is the only way to present a value-based group with no value.
The identifier is a shared constant so the two halves cannot drift.

**Not verified at runtime.** Assistive access is denied to this session, so ⌘N
could not be pressed and window counts could not be read
(`osascript` returns `-25211`). The diagnosis is from the type system and from
the SDK's own declaration of `callAsFunction<D>(value: D)`, both of which are
conclusive about *why* nothing matched — but that the fix opens a window is
unconfirmed here and should be checked in the running app.

**Prevention:** `WindowCommandsTests` asserts no `openWindow(value:)` is handed
an optional, that the new-window command opens by id, and that the group
declares the identifier the command uses. Confirmed to fail on the old call.

This reads source, which the column tests were just deleted for doing. The
difference is what is being asserted: those parsed *structure* that legitimately
changes shape, and silently matched nothing when it did. This asserts the
absence of one known-bad call form, which is stable — and there is no value to
inspect instead, because a SwiftUI scene graph exposes none.

---

## 2026-08-22 — The cask, and the instructions for it, did not survive contact

**Symptom:** following `release.sh`'s own printed instructions produced

```text
Error: Calling `brew audit [path ...]` is disabled! Use `brew audit [name ...]` instead.
```

and once that was worked around, `brew audit` rejected the cask three times
over.

**What was wrong, all of it found by running the real thing against a published
release rather than reasoning about the template:**

- **The printed instruction could not work.** It said
  `brew audit --cask --new Casks/vbx.rb`. `brew audit` refuses a path outright;
  it takes a cask *name*, which only resolves once the tap is installed — and
  tapping a directory *clones* it, so an uncommitted cask is invisible even
  then. Both halves had to be said.
- **`--new` is the wrong audit for a personal tap.** It is the strict check for
  submissions to homebrew/homebrew-cask and fails on "repository not notable
  enough (<30 forks, <30 watchers and <75 stars)" — true, and not something a
  new project can act on.
- **The URL read as unversioned.** It had the number written into it rather
  than `#{version}`, and the audit looks for the interpolation, not for digits.
  It then demanded `sha256 :no_check`, which would have switched the checksum
  off entirely — the opposite of the point.
- **`verified:` is deprecated.** It vouches for a URL whose host is not
  obviously the project's; a github.com release URL under the project's own
  repository is not that.
- **`>= :sonoma` fails style.** The bare symbol already means "that version or
  newer".

**Fix:** the template interpolates the version, drops `verified:` and uses the
bare symbol; `release.sh` prints instructions that run.

**Verified end to end, which had never been done:** `brew audit --cask` exits 0,
`brew style` reports no offences, and `brew install --cask michel-onstein/tap/vbx`
succeeds — `/Applications/vbx.app` and `vbx-cli` on the PATH, from a genuinely
notarized disk image.

**Prevention:** `test_release_instructions_are_runnable` asserts the printed
commands never pass a path to `brew audit`, never suggest `--new` for a personal
tap, and say the cask must be committed. The template assertions cover the
interpolated URL, the absent `verified:` and the bare macOS symbol.

---

## 2026-08-22 — Two preflight checks that failed closed on their own bugs

**Symptom:** `package-app.sh --check` reported a working release setup as
broken, twice, and each report sent someone to fix something that was never
wrong.

**`notarytool history --limit 1`.** `--limit` is not an option that subcommand
takes. The command failed for a reason entirely unrelated to the credential, so
a valid App Store Connect API key was reported as *"configured but not
usable"*. Found by disbelieving the check and running the command by hand:
without the flag it answers `Successfully received submission history.`

**`check-ignore` asked of the wrong repository.** The check ran
`git -C "$ROOT" check-ignore` against the config path — which, from a linked
worktree, is in a *different* checkout. Git answers "not ignored" for a path it
does not own, so the output read *"gitignored NO — this file carries account
identifiers"* about a file that is correctly ignored where it lives. Alarming,
and false. Introduced in the same change that taught `--check` to find the
config in the primary worktree at all.

**Why they matter more than a wrong line of output.** A check that fails closed
on its own bug is worse than no check. It does not merely fail to help — it
actively misdirects, and the thing it accuses is by definition the thing you
were relying on. Both of these cost an investigation into correctly configured
credentials.

**Fix:** the flag is gone; `check-ignore` is asked of the tree that owns the
file, via `git -C "$(dirname "$CONFIG_FILE")"`.

**Prevention:** `test_check_does_not_fail_closed_on_its_own_bugs` asserts that
no un-commented line passes `--limit` to `notarytool history`, and that
`check-ignore` is run against the config's own directory. Comment lines are
stripped first — the third time in this file that a naive substring search has
matched the comment explaining the fix rather than the code.

---

## 2026-08-22 — A test fixture deleted a directory the store was still watching

**Symptom:** `swift test` exited non-zero roughly one run in eight, with **no
failing expectation and no summary line** — the runner simply stopped. Every
re-run passed, and `--no-parallel` always passed.

**Cause:** `Fixture.committedStore()` hands back a store and a directory, and
the tests removed the directory in a `defer` while the store was still open and
still watching it. That had been survivable when only the bead file was watched;
`vbx-bct` added a second watch on `.git`, which is *inside* the directory being
deleted, and FSEvents delivering a change for a path that has just gone — into a
store whose engine session is still open — is what took the process down.

Parallel execution is why it was intermittent and why it looked like it had no
location: the crash kills the whole runner, so the output shows a couple of
hundred tests "started" and nothing finished, wherever the failure actually was.

**Fix:** the tests stop watching before removing the directory. The store is
told to let go of the path first, which is the ordering the helper should always
have had.

**Not claimed:** that the app is now safe against a workspace being deleted
underneath it. That is a real question and this is not evidence about it — only
the test-side ordering was proven wrong and corrected.

**Prevention:** no new test, deliberately — a one-in-eight crash is not
something an assertion catches, and a test that ran the suite repeatedly would
be slow and still probabilistic. What was done instead is eight consecutive
clean runs after the change, against two observed failures in roughly a dozen
before it.

---

## 2026-08-22 — Every hosted cell was centred in its column

**Symptom:** reported as "the label pills are not aligned to the left of the
column". Looking at the rendered list, it was **every hosted column** — ID, P,
the type glyph, Status, Blocks, Blocked by and PageRank all sat in the middle of
their cells. Only Title was correct, and only because it is the one column drawn
natively as an `NSTextField` rather than hosted.

**Cause:** introduced the same day, by the move to `NSTableView`
([ADR-014](DECISIONS.md)). `HostedCell` pins its `NSHostingView` to both the
leading *and* trailing edges, so the SwiftUI content is handed the full column
width — and a view given more width than it needs centres itself in it.
SwiftUI's `Table` left-aligned cell content by default, which is why this was
right before and wrong after.

**Fix:** one line where the cell hosts the view —
`.frame(maxWidth: .infinity, alignment: .leading)` — rather than ten changes at
the columns. A new column cannot forget it.

Numeric columns were left leading rather than right-aligned. macOS often
right-aligns counts so digits line up, and that is arguably better, but it is a
change to how the list has always looked rather than a restoration of it. Worth
deciding separately; `BeadColumnSpec` is where a per-column alignment would go.

**Prevention:** `CellAlignmentTests` measures the leftmost ink in a cell as a
fraction of the cell's width, because ink coverage cannot see this — centred
content and leading content produce identical coverage. Confirmed to fail before
the fix, at 27% across the column.

The suite also contains a test that the *measurement* separates centred from
leading. Without it, a `firstInkFraction` that returned something small for
everything would let the real assertions pass on a broken build — which is
exactly how the vacuous double-click test got shipped a day earlier.

---

## 2026-08-22 — A Codable + RawRepresentable layout killed the test runner

**Symptom:** `swift test` exited with **signal 11**. No failing expectation, no
message, no stack — the runner simply died, and because Swift Testing runs in
parallel the output showed two hundred tests "started" and nothing finished, so
the crash appeared to be everywhere and nowhere.

**Cause:** `BeadTableLayout` conformed to both `Codable` and `RawRepresentable`,
the second so `@AppStorage` could hold it. The standard library supplies default
`Codable` implementations for *every* `RawRepresentable` whose raw value is
itself `Codable`, and those implementations encode the **raw value**. So:

```text
rawValue → JSONEncoder().encode(self) → encode(to:) → rawValue → …
```

until the stack ran out. The type looked entirely ordinary; the recursion is
between two conformances neither of which is visible at the call site.

**Finding it:** `--no-parallel` was what made it tractable. Serially, the last
line printed is the test that dies, and it named
`hiddenColumnPersists` — the one test that round-trips the layout through
`rawValue`, which is exactly the path that recursed.

**Fix:** the type no longer conforms to `Codable` at all. `rawValue` encodes a
private nested `Storage` struct instead, so there is no conformance for the
`RawRepresentable` defaults to attach to. The encoding also sorts the hidden set,
because a `Set`'s iteration order is not fixed and an unsorted encoding would
rewrite preferences when nothing had changed.

**Prevention:** `ColumnVisibilityTests` round-trips a layout through `rawValue`
— the trip `@AppStorage` actually makes — with a hidden set, an explicit order
and a stored width. That test is what crashed; it passes now, and it would crash
again the moment someone adds `Codable` back.

---

## 2026-08-22 — Priority editing was in the build and could not be reached

**Symptom:** reported from a real build — "the editing of Priority is not in
this build". It was in the build. Double-clicking the priority cell did nothing.

**Cause:** `PriorityCell` offers editing through `onTapGesture(count: 2)` on
cell content, and in the running app that does nothing.

**Correction, recorded because the first write-up of this entry over-claimed:**
the mechanism is *not* established. The original text said the gesture "never
arrives" because `NSTableView` consumes the click, and cited a test that
synthesised a double-click and saw no popover. That test was vacuous and has
been deleted — the same harness cannot activate anything inside a `Table`, so it
would have passed either way. Measured afterwards: a synthetic click does press
a plain SwiftUI `Button` in a hosting view, and a `TextField` in a `Table` cell
*is* a real editable `NSTextField`, yet neither that field's focus nor the
table's `primaryAction` can be triggered headlessly.

So what is known is narrower, and enough: with `br` present and
`canEditBeads == true` the write path was open, and the double-click still did
nothing in a real build. The widget is not the limit — `Table` supports
interactive cell content — but a gesture layered over a `Text` in a cell is not
a route to rely on.

The obvious explanation was ruled out first: `br` **was** found, at
`~/.cargo/bin/br`, and the store reported `canEditBeads == true` with
`editingUnavailableReason == nil`. The gate was open; the door was painted on.

Two things made it invisible. The only affordance was a double-click on an
unmarked 30pt column — nothing on screen said the cell was editable. And the row
context menu, the place a macOS user looks for a row action, offered only Copy ID
and Show History.

**Why no test caught it — a second bug underneath.** Nothing had ever exercised a
real write. `BeadWriterTests` injects a fake runner and asserts the *command
vbx sends*, which is the right test for that layer but proves nothing about the
UI reaching it. And an end-to-end write was impossible anyway: `br update`
against the demo fixture fails with

```text
Preflight checks failed:
  - json_valid: Found 13 invalid issue record(s): line 2: missing field `created_at`
```

Exactly 13 of the fixture's 18 records carry `dependencies`, and `br` validates
every dependency row and requires `created_at` on each. Real `br` exports have
it; the hand-written fixture's rows had only `issue_id`, `depends_on_id` and
`type`. So the fixture rejected every write, and the one test that would have
caught the UI bug could not have been written.

**Fix:** priority moved to the row context menu, through
`contextMenu(forSelectionType:)` — `Table`'s own mechanism rather than a gesture
layered over it. It handles a multi-bead selection, ticks the current value only
when the whole selection agrees, and explains itself when editing is
unavailable rather than being silently disabled. `ProjectStore.setPriority(_:for:)`
gained a set-taking form that writes sequentially — `br` owns the database, and
concurrent writers are how a lock error becomes a half-applied change — reloads
once at the end, and returns the ids it could not write.

The fixture's dependency rows gained `created_at`, which is what makes a real
write testable at all.

**Prevention:** four tests. That `br` is found and nothing blocks a write, so a
future failure points at the UI rather than the environment. That a synthesised
double-click still opens nothing — pinned deliberately, so removing the context
menu in favour of "the double-click already does this" fails here instead of in
someone's hands. That setting a priority across a two-bead selection really
writes both, read back through `br`. And that a refused edit reports the ids it
did not apply rather than failing silently.

---

## 2026-08-22 — Opening About froze the app for seven seconds

**Symptom:** the About window took 5+ seconds to appear, with the spinning
cursor for all of it.

**Cause:** the notices pane rendered all 227 KB of `ACKNOWLEDGEMENTS.md` as a
single `Text`. SwiftUI lays a `Text` out in full before it can draw any of it,
and at that size it takes **7.1 s** — measured, not estimated.

Text selection was the obvious suspect and is not the cause: with
`.textSelection(.disabled)` it was 7.14 s. Size alone is the factor — the same
pane with the first 4 KB laid out in 0.01 s.

**Fix:** the notices are split on line boundaries and rendered in a
`LazyVStack`, so only the chunks on screen are laid out. Same content, **0.01 s**
— 700× faster. An `NSTextView` was the other candidate at 0.17 s; chunking is
faster and keeps the pane in SwiftUI.

**The constraint on the chunker:** these are licence notices that several
dependencies require be carried verbatim, and beads_viewer's rider must travel
unmodified. A chunker that dropped or duplicated a line would be a licence
problem, not a display bug.

**Prevention:** a byte-for-byte round-trip assertion — the chunks rejoined must
equal the source exactly — plus edge cases (shorter than one chunk, an exact
multiple, a trailing newline). And a timing assertion, the only one in the repo,
because the bug *was* the timing and nothing else distinguishes the fixed code
from the broken code. Its bound is 3 s against measurements of 7.1 s and 0.01 s,
so it cannot flake yet still catches a return to one `Text`; it was confirmed to
fail when forced back to a single chunk.

---

## 2026-08-22 — The About window's version line was untested, and drew a blank row

**Symptom:** rendering `AboutView` offscreen produced a header with the app name,
then an empty row, then the licence line. The version was simply missing. In the
real app it is correct — a built bundle reports `Version 0.0.1 (42)` — so this
was only ever visible in a snapshot.

**Cause:** `versionLine` read `Bundle.main.infoDictionary` directly, and in a
test process `Bundle.main` is SwiftPM's helper binary:

```text
bundlePath  = …/XcodeDefault.xctoolchain/usr/libexec/swift/pm
short       = nil
build       = nil
versionLine = []
```

`applicationName` survived the same conditions because it ends in
`?? "Visual Beads"`; `versionLine` had no fallback. And because the string was
empty rather than absent, `Text("")` still occupied a row — hence the gap.

**Why it mattered more than a cosmetic gap:** the version had just stopped being
a literal. It now travels git tag → `scripts/version.sh` → `PlistBuddy` → the
plist → `Bundle.main` → the About box, and **nothing verified the last two
hops**. The test that sounded like it did — *"The version line comes from the
bundle rather than a literal"* — asserted only that `applicationName` was
non-empty and never touched `versionLine`. A broken stamp would have shipped a
blank About box with every check green.

**Fix:** `versionLine(from:)` takes the info dictionary, with
`versionLine` defaulting it to `Bundle.main`, which is what makes the formatting
testable at all. The header omits the row entirely when the string is empty,
rather than reserving a blank one. The misleading test was renamed for what it
actually asserts.

**Prevention:** four cases on the formatting — both keys, marketing version
alone, nothing, and a build number with no marketing version (which shows
nothing, since it says nothing a user can use). Plus the hop Swift cannot reach:
`test-packaging.py` compares a built bundle's plist against `scripts/version.sh`,
and skips loudly when no bundle has been built rather than passing on a missing
artefact. Both were confirmed to fail before passing — the plist check by
setting the plist back to the old hardcoded `0.1.0`, and the header check by
aiming its region at a band known to be blank.

---

## 2026-08-22 — The signing config had been dead since the rename, and said nothing

**Symptom:** `./scripts/package-app.sh --check` reported *"no distribution
channel is configured. Copy scripts/signing.env.example to scripts/signing.env,
or export the settings."* — with a complete, filled-in `scripts/signing.env`
sitting right there, all seven keys set.

**Cause:** the project was renamed from bvx to vbx in #13. The scripts were
renamed with it; the local config file was not. Every key in it was still
`BVX_TEAM_ID`, `BVX_DEVELOPER_ID_APP` and so on, and nothing reads those. The
file is `source`d, so the assignments succeeded — they just landed on variables
no one looks at.

What made it survive so long is the *wording of the failure*. "No distribution
channel is configured" reads as "you have not set this up yet", so the natural
response is to go and set it up, find the file already correct, and conclude the
check is about something else. A message can be accurate and still point away
from the cause.

It also made a real capability look absent: with the prefix fixed, `--check`
reports **"Developer ID cert — in the keychain"**. The certificate had been
there the whole time.

**Fix:** the config loader greps for `^BVX_` and refuses with the actual
diagnosis and the one-line `sed` that repairs it, rather than falling through to
the generic "unconfigured" path. The local `signing.env` was repaired with that
exact command (original kept as `signing.env.bvx-backup`).

**Prevention:** `test-packaging.py` drives `--check` with a fabricated `BVX_`
config and asserts it is rejected *by name* — and with a `VBX_` one, asserting
it is not flagged, so the guard cannot start firing on a correct file.

---

## 2026-08-22 — The first host build after a universal one refused to run

**Symptom:** `./scripts/build-engine.sh` failed with

```text
build output ".../Engine/build/libvbxengine.a" already exists and is not an object file
```

Found while running the verify block immediately after a `--universal` build,
which is exactly when a person would hit it: the flag is new, so the state it
leaves behind is new too.

**Cause:** `go build -o` will overwrite an object file it produced, and refuses
anything else. A universal archive is a *fat* file rather than an object file,
so once `--universal` had written one, every subsequent host-only build stopped
on it. The error names the archive, not the flag that produced it, so the
obvious reading — a corrupt build directory — is wrong.

Latent before today in that `--universal` existed; unreachable in practice
because nothing called it. Wiring it into every distribution build is what made
it a normal thing to hit.

**Fix:** `build_slice` removes its target first. The universal path already
overwrote through `lipo -create`, which has no such restriction, so only the
host path needed it — but it is done in `build_slice` so both are covered.

**Prevention:** `test-packaging.py` asserts the archive is cleared before the
slice is built.

---

## 2026-08-22 — Every launch from the Dock opened onto an error

**Symptom:** launching vbx from the Dock or Finder showed **"Could not open
workspace"** with an error triangle, every time, before the user had asked for
anything. Launching it from a terminal that happened to be sitting in a
workspace worked, which is how it had been tested and why it was not caught.

**Cause:** `openInitialWorkspace()` tried a path argument, then `VBX_WORKSPACE`,
then `FileManager.default.currentDirectoryPath` — and *opened* each rather than
asking whether it could be opened. A GUI app launched from Finder or the Dock
has a current directory of `/`, which holds no `.beads`, so the third candidate
always failed, set `loadError`, and the error state won over the neutral "No
workspace open" state sitting a few lines below it in `ContentView`. It also
never consulted the recents list, although `RecentWorkspaces.shared` already
held exactly "the last workspace opened".

The distinction that had been lost: **"nothing to open yet" is not "what you
asked for failed."** `loadError` should mean the user pointed at something and
it did not work.

**Fix:** candidates are *probed* — `BeadsEngine.probe`, the same discovery code
the Open panel greys rows with — rather than opened, so a dead candidate is
skipped instead of producing an error. The order gained the recents list: a path
argument, `VBX_WORKSPACE`, the recent workspaces, then the current directory.
When none probes openable, nothing opens and `loadError` stays nil, so the
existing empty state appears on its own with its Choose Workspace… button. No
new UI was needed.

Two neighbours moved with it. A restored window goes through
`openRestoredWorkspace(path:)`, which probes for the same reason — being told a
folder you did not choose this session has vanished is the same unhelpful error,
one launch later. And a path the user *named* on the command line or in
`VBX_WORKSPACE` still reports why it failed, provided it exists: a stray launch
argument (`YES`, left behind by `-NSDocumentRevisionsDebugMode`) names nothing
and must stay silent.

**Prevention:** `LaunchDiscoveryTests` — ten cases, including the guard against
over-correcting: `open(path:)` on a folder holding no beads must still set
`loadError`, or a fix here could quietly make every failure silent.

---

## 2026-08-22 — Scrolling the bead list crashed the app

**Symptom:** open a workspace with more beads than fit in the window, scroll the
list, and vbx dies with `EXC_BREAKPOINT` on the main thread. The crash report
names `PriorityCell.body` and
`SwiftUICore/EnvironmentObject.swift:93: Fatal error: No ObservableObject of
type ProjectStore found`. It reproduced on a 327-bead workspace and never on
vbx's own 38, which made it look workspace-specific — a bad data row, or the
engine — rather than a property of how many rows were on screen.

**Cause:** `PriorityCell` read the store with `@EnvironmentObject`. It is the
only table cell that is its own `View`; every other column's cell closure
captures `IssueListView`'s store directly, so only this one depended on what the
cell's environment contains. macOS `Table` bridges to `NSTableView` and builds a
cell's subgraph when its row scrolls into view, and that subgraph does not carry
the `environmentObject` injected around `ContentView` in `WorkspaceWindow`. So
the lookup resolved for the rows laid out on the first pass and trapped on the
first row created after it. A workspace small enough to fit on screen never
creates one, which is exactly why the repo's own beads never showed it.

The `SearchContentKey` frames in the report are incidental — that was merely the
preference being combined during the layout pass that built the new cell. The
search field is not involved.

**Fix:** the store is handed in — `@ObservedObject var store` and
`PriorityCell(store: store, issue:)` — which is what the other nine columns
already do, made explicit because this cell is a separate type. Observation is
unchanged; only the lookup is.

**Checked, not assumed:** every other surface was swept for the same shape — a
standalone `View` with `@EnvironmentObject` inside a container that builds
children lazily. Board, Plan, Labels, Tree, Insights, Attention, Sprint, Alerts,
History, Flow, Sidebar and Inspector were each hosted in a short window and
scrolled past their content; all survived. `LazyVStack` and `LazyVGrid` stay in
the same view graph and do inherit the environment. `Table` was the only
container that loses it, and `PriorityCell` was its only environment-reading
cell.

**Prevention:** `PriorityCellTests` does both halves.
`scrollingTheListCreatesCellsThatKeepTheirStore` hosts the real `IssueListView`
in a 220pt window — short on purpose, so the fixture's rows cannot all lay out
on the first pass — and scrolls past the content; it traps on the fixture's 18
beads if the `@EnvironmentObject` returns, verified by reverting the fix.
`rendersWithoutAnEnvironmentObjectAncestor` states the invariant directly by
rendering the cell with no `environmentObject` anywhere above it. Both fail by
trapping rather than by reporting, because `EnvironmentObject.error()` is a
`fatalError` — the regression takes the process down, which is itself the
signal.

The general lesson is the one the sweep encodes: a view that renders correctly
at full size proves nothing about the children a container builds later. The
existing snapshot tests all render at a size where everything fits, which is the
blind spot this slipped through.

---

## 2026-08-22 — Recipes never loaded, so the feature looked inert

**Symptom:** the sidebar's Recipes section offered "New recipe…" and nothing
else, in every workspace. The feature appeared to do nothing, and was reported
that way.

**Cause:** `loadRecipes()` guards on `isLoaded` and was called from exactly
three places — the sidebar section's `.task`, `saveRecipe` and `deleteRecipe`.
**Nothing called it when a workspace opened.** The sidebar renders immediately
at launch, before any workspace has loaded, so its `.task` fired while
`isLoaded` was still false, returned early, and never ran again: `.task` does
not re-run when the value it depended on changes. The one call that would have
populated the list ran at the only moment it could not work.

Measured by driving the store directly — after `open`, `recipes` was empty; an
explicit `loadRecipes()` immediately returned eleven. `vbx-cli --robot-recipes`
listed all eleven for the same workspace throughout, so nothing below the store
was ever wrong.

**Fix:** load them in `open(path:)` after `refreshAll()`, and in
`reload(force:)` on the changed path — recipes live in the workspace, so an edit
on disk can add or remove one. The `.task` is gone: two mechanisms for one job,
and the view-driven one was the half that could not be relied on.

**Prevention:** `openingLoadsRecipes` asserts the list is populated after
`open`, and reports `recipes → []` against the unfixed store.
`loadedRecipesAreUsable` guards the shape of the fix — loading a list that
cannot be applied would satisfy the first test while leaving the feature just as
inert. `noWorkspaceMeansNoRecipes` pins the legitimately-empty case, which is
what made this bug easy to mistake for "recipes do nothing".

---

## 2026-08-21 — The Open panel could not be navigated to a workspace

**Symptom:** folders without `.beads` could not be double-clicked to enter
them, so a workspace below one was unreachable — the panel was only usable if
it happened to open inside a workspace already. Meanwhile *every* file was
selectable, greyed out or not.

**Cause, part one:** `OpenPanelGuard.panel(_:shouldEnable:)` returned
`canOpen(url.path)` for directories as well as files, and the type's own
documentation asserted that was safe: *"AppKit still lets the user navigate
into a disabled directory, which is essential."* It does not. A disabled
directory cannot be entered, and since every folder on the way to a repository
is itself unopenable, each was a dead end.

**Cause, part two:** `resolveSource`'s non-directory branch returned
`(path, "jsonl")` for anything that was not `.db`/`.sqlite`/`.sqlite3`, without
checking extension or content. Measured: `README.md`, `Package.swift` and a
binary `vbx.icns` all probed `can_open=true`. So `shouldEnable` said yes to
every file and the failure arrived later, in the loader — the panel/loader
disagreement `Probe`'s header says it exists to design out.

**Fix:** directories are always enabled and `panel(_:validate:)` — which
already existed for exactly this, and refuses with a reason — is the gate.
Greying now applies to files only, and the engine accepts a file by extension
(`.jsonl`, `.db`, `.sqlite`, `.sqlite3`). Content is deliberately not sniffed:
an empty or mid-write `issues.jsonl` is still the file the user means, and
refusing it here would break the documented fallback to `beads.db`.

**Also corrected:** `Probe`'s header claimed discovery "does *not* walk
upwards". A folder inside a git checkout does resolve to the repository root's
`.beads` — `Sources/deep` is openable — while the same layout *outside* git is
refused. Git is what decides it, and the two cases look identical on disk, so
both are now asserted: `TestProbeAcceptsAFolderInsideAGitRepository` alongside
the existing `TestProbeRefusesAFolderBelowOneWithBeads`.

**Prevention:** `unopenableFolderStaysNavigable` asserts an unopenable folder
stays *enabled*, paired with `unopenableFolderIsRefusedOnValidate` so a fix for
one cannot silently undo the other. `nonBeadFileIsDisabled` and
`beadDataFileStaysEnabled` pin both directions of the file rule — refusing
every file would "fix" the greying by switching the panel's file support off.
The existing `refusesEmptyFolder` was rewritten rather than deleted: it no
longer asserts the row is greyed, and says why.

---

## 2026-08-21 — A second workspace opened behind the first one's filters

**Symptom:** open one workspace, filter it, open another — and the list comes up
empty with no visible cause. The sidebar shows a filter nobody chose for this
workspace, and an empty table reads as "this workspace has no beads".

**Cause:** `open(path:)` swapped the workspace but left `query` (filter, search
text, labels, assignees, sort), `repoFilter`, the active recipe with its ids,
and the two alert filters exactly as the previous workspace left them. Labels,
assignees, repository names and a recipe's ids are all workspace-specific
strings, so after a switch they typically match nothing. Observed in the
failing test: `recipeIDs` still held `["vbx-12", "vbx-3", "vbx-14"]` — beads of
the workspace that had just been closed.

The rule was already stated twice in that same function and simply never
carried to filters: `resetNavigationHistory()` ("the previous workspace's beads
do not exist in this one"), and `refreshAll` keeping only selected ids the
fresh set still holds.

**Fix:** `resetWorkspaceFilters()` returns all of it to initialiser defaults,
called from `open(path:)` before `refreshAll()` so the first render is already
unfiltered. Gated on the resolved `info.source` actually changing, so reopening
the workspace already open leaves it alone. `surface` is deliberately *not*
reset: which view you are on is not a filter, it names nothing inside the
workspace, and someone comparing two workspaces in one view wants to stay in it.

**Prevention:** `openingAnotherWorkspaceResetsFilters` sets every listed filter,
opens a copy of the fixture at its own path, and asserts each default plus a
non-empty list; it fails nine assertions against the unfixed store.
`reloadPreservesFilters` is the half that matters just as much — resetting
inside `refreshAll` would satisfy the first test while wiping the filter on
every watcher tick, and `reload` exists precisely to keep the view stable while
the file changes underneath. `surfaceIsNotAFilter` pins the exclusion so it
cannot be "tidied up" later.

---

## 2026-08-21 — Triage staleness counted commits bv does not see

**Symptom:** `stale_count` disagreed with `bv --robot-triage` on the same
workspace. Reproduced against bv v0.20.0 in a repository holding three months-
old open beads plus one recent commit naming a bead in its message while
touching no bead record: bv reported 3 stale, vbx reported 2.

Invisible on the demo fixture — every bead there is recently active, so
staleness is `null` in both tools and the parity harness reported a match. It
takes a bead old enough to cross the 14-day threshold before the two disagree.

**Cause:** vbx correlates a commit to a bead two ways — the commit edited the
bead's record beside code (co-committed), or the commit *message* names the
bead (explicit). bv's triage path only ever has the first: it derives its
commits from the beads-file events, and its `ExplicitMatcher` is never
constructed anywhere in bv's own `pkg/` or `cmd/`. `ComputeStaleness` takes the
latest of a bead's events and commits, so an explicit-only commit made a bead
look freshly worked to vbx and stale to bv. Staleness is 10 % of the triage
score, so this moved the whole ranking, not one field.

**Fix:** `historyForTriage` hands triage a narrowed copy keeping only commits
whose SHA also appears among that bead's own events — exactly the set bv
derives. Narrowing by *method label* would have been wrong: a commit that both
names a bead and edits its record is recorded as explicit here but is a
co-commit to bv, so dropping it by label swaps one divergence for another.
Explicit correlation is untouched everywhere else — it is the History view's
whole point, and it is genuinely better, since bv's own patterns require a
numeric suffix and miss every `br`-minted id like `vbx-8ou`.

**Prevention:** `TestTriageStalenessIgnoresExplicitOnlyCommits` builds that
repository and asserts `stale_count`; it reports 1 against the unfixed engine.
`TestTriageNarrowingLeavesTheCachedReportIntact` guards the other direction —
the report is cached and shared with the History view, so narrowing a copy
rather than the original is load-bearing. `TestHistoryForTriageKeepsOnlyEvent`
`Commits` pins the SHA-based rule against a hand-built report.

---

## 2026-08-20 — The leak scan flagged nine files that held no secret

**Symptom:** the first run against a real `scripts/signing.env` reported
`FileWatchService.swift`, `Keychain.swift`, `build-app.sh`, `package-app.sh`,
`test-packaging.py` and the template itself as carrying "a configured signing
value". None of them did.

**Cause:** the scan took every value in the config file longer than eight
characters. `VBX_BUNDLE_ID=com.qjam.vbx` is one of them — and it is committed
in `Info.plist`, the scripts and the Swift sources, deliberately. A partly
filled config also still holds the template's placeholders, which by definition
match the template.

**Fix:** scan only the settings that are actually secret — Team ID, the three
certificate names, the provisioning profile path. The bundle identifier is
public by design, and the notary *profile name* is local rather than secret
(the credential it names stays in the keychain). Values still equal to a
placeholder are skipped.

**Prevention:** `test_the_leak_scan_still_detects` asserts both directions
against a planted config: a real Team ID and a real certificate name *are*
scanned for, the bundle id and notary profile are *not*, and an untouched
template yields nothing. Narrowing a detector risks switching it off, and a
detector that fires on everything gets ignored — which is the same outcome by a
longer route.

---

## 2026-08-20 — An editor's swap file beside `signing.env` was committable

**Symptom:** with `scripts/signing.env` created and correctly ignored,
`git status` showed `?? scripts/.signing.env.swp` — vim's swap file, holding
the same buffer contents, Team ID included, and stageable.

**Cause:** the `.gitignore` rule was the exact filename. It covered the file
being protected and nothing an editor leaves beside it: `.signing.env.swp`,
`signing.env~`, `signing.env.bak`. The one file everybody thinks of was
covered; the copies made automatically were not.

**Fix:** glob the family — `scripts/signing.env`, `scripts/signing.env.*`,
`scripts/signing.env~`, `scripts/.signing.env*` — with an explicit
`!scripts/signing.env.example` negation, because the broadened glob would
otherwise swallow the committed template.

**Prevention:** `scripts/test-packaging.py` asserts six editor leftovers are
ignored *and* that the example template is not, so the negation cannot be lost
while widening the glob later. Found by watching real `git status` output
rather than by reasoning about the rule — the original rule looked right.

---

## 2026-08-19 — Blockquote rule stretched down the whole pane

**Symptom:** a one-line quote in a bead description drew a grey vertical bar
hundreds of points tall, down the rest of the description.

**Cause:** the rule was a `RoundedRectangle` sibling in an `HStack`. A bare
shape is greedy and expanded to whatever vertical space the container had left.

**Fix:** the rule is an `.overlay(alignment: .leading)` on the quote text, so it
inherits the text's height.

**Prevention:** covered by the `markdown-blocks` snapshot — this was invisible
to every non-visual test and was found by looking at the rendered PNG.

---

## 2026-08-19 — Wrapped sentences broke mid-clause in rendered Markdown

**Symptom:** a description wrapped in the source rendered with a hard line
break where the author had simply wrapped, e.g. "…while the real" / newline /
"concurrency stays inside Go."

**Cause:** the parser joined paragraph lines with a literal newline, and the
renderer preserves whitespace. In Markdown a lone newline inside a paragraph is
a *soft* break and means a space.

**Fix:** `MarkdownParser.joinSoftWrapped` joins with a space, keeping genuine
hard breaks (two trailing spaces, or a trailing backslash).

**Prevention:** `MarkdownTests.lineBreaks` and `wrappedSentenceJoins`, the
latter using the exact sentence that exhibited the bug.

---

## 2026-08-19 — `parent-child` and `waits-for` wrongly treated as blocking

**Symptom:** none visible; every graph metric would have been subtly wrong.

**Cause:** the initial Swift `DependencyType` declared
`{blocks, parentChild, conditionalBlocks, waitsFor}` as blocking. bv's rule is
narrower: `IsBlocking()` is `type == "" || type == "blocks"`.

**Fix:** `DependencyType.isBlocking` now matches bv exactly, including the
legacy quirk that an *empty* type blocks.

**Prevention:** `ModelTests.blockingSemantics` asserts each type individually.
Any Swift-side notion of blocking must be checked against bv's source, not
inferred from the name — this is the failure mode the "no metric is computed in
Swift" rule exists to prevent.

---

## 2026-08-19 — Graph layout ranked dependents above their blockers

**Symptom:** the dependency graph drew upside down — the bead that depends on
everything sat at the top, its blockers beneath it.

**Cause:** `GraphLayoutEngine` computed longest-path rank correctly, then
inverted it with `maxRank - rank`.

**Fix:** use the computed rank directly, so rank 0 is unblocked and each row
below waits on the row above.

**Prevention:** `QueryAndLayoutTests.layoutRanking` pins the ranks of a
three-node chain. Confirmed visually in the `graph-canvas` snapshot.

---

## 2026-08-19 — Execution plan decoded to silently empty tracks

**Symptom:** the Plan view showed track headers with no cards.

**Cause:** the Swift model expected `{id, issues: [String]}`; bv emits
`{track_id, items: [PlanItem]}`. Lenient decoding turned the mismatch into
empty arrays rather than an error.

**Fix:** model the real shape, including `PlanItem` and the plan summary.

**Prevention:** `EngineTests.executionPlan` asserts every track is non-empty
*and* that the planned set equals the actionable set. Lenient decoding needs a
positive assertion on content, since it cannot fail loudly by design.

---

## 2026-08-19 — "Compute metrics" was a no-op after opening with Phase 2 skipped

**Symptom:** opening with metrics skipped left the UI permanently unable to
compute them; the button did nothing.

**Cause:** the session was analysed once with every Phase-2 metric disabled.
That leaves `phase2Ready == true` with no values, so `wait_phase2` returned the
same empty result forever.

**Fix:** added the engine's `compute_phase2`, which re-runs a full analysis. The
UI gates on `hasPhase2Values` rather than `phase2Ready`.

**Prevention:** `engine.TestComputePhase2AfterSkip` and
`ProjectStoreTests.storeComputesPhase2`. Note the distinction the two flags
carry: "ready" and "has values" are not the same thing, and conflating them is
what produced the dead button.

---

## 2026-08-19 — Scrolling views rendered completely blank in snapshots

**Symptom:** Board, Insights, Labels and Inspector snapshots were empty —
0 % ink, one colour — while Graph, Tree and Sidebar rendered fine.

**Cause:** `ImageRenderer` does not lay out `ScrollView` content.

**Fix:** snapshots render through `NSHostingView` in an offscreen window, which
performs a real AppKit layout pass.

**Prevention:** the snapshot suite asserts ink coverage and colour variety, not
file size — a view that lays out but paints nothing still produces a valid PNG,
so "a file appeared" would have passed throughout.

---

## 2026-08-19 — Inspector reported "Unblocks 0" for a bead that unblocks six

**Symptom:** `vbx-3` showed Blocks 7, Unblocks 0.

**Cause:** the count was fetched in a `.task`, which never runs in a static
render and flashes 0 in the live app before resolving.

**Fix:** the plan and triage payloads already carry unblocks lists, so they
populate a cache the inspector reads synchronously. Genuinely-unknown values
render "—", never 0.

**Prevention:** `UnblocksCacheTests`, including that nil and `[]` stay
distinguishable, and that unblocks (6) is not conflated with blocks (7) —
`vbx-6` also waits on `vbx-12`, so closing `vbx-3` alone would not free it.

---

## 2026-08-20 — Markdown tables were collapsed onto a single line

**Symptom:** a pipe table in a bead description rendered two different wrong
ways depending on what surrounded it. Alone, `looksLikeMarkdown` returned
`false` and the rows showed as literal pipes in body font. Beside any other
Markdown, detection fired, the rows fell through to the paragraph branch, and
every row was joined into one line.

**Cause:** `MarkdownParser` had no table block. The second symptom was a side
effect of the soft-break fix: `joinSoftWrapped` is correct for prose and
destructive for a table, and nothing stopped table rows reaching it.

**Fix:** `MarkdownBlock.table(headers:rows:alignments:)`, parsed from a header
row followed by a delimiter row and rendered with SwiftUI `Grid` inside a
horizontal `ScrollView`. Detection treats `|` as a signal only when a delimiter
row follows.

**Prevention:** parser tests for alignment, ragged rows, escaped pipes in cells
and table termination, a false-positive suite covering prose like
`use a | b to pipe`, and a render snapshot. The false-positive guard is the load
bearing one — the delimiter row must have exactly as many cells as the header,
which is what stops a `---` rule under a pipe-containing sentence from reading
as a one-column table.

---

## 2026-08-20 — History was empty in a git worktree

**Symptom:** the History view reported "no history available" and the engine
returned `resolving HEAD: reference not found`, in a checkout that plainly had
commits.

**Cause:** the checkout was a *linked worktree*. There `.git` is a file
pointing at `<main>/.git/worktrees/<name>`, and the refs — HEAD included — live
in the common directory rather than beside the worktree. go-git opens such a
repository happily with `DetectDotGit` alone and only fails later, at HEAD
resolution, which reads like an empty repository rather than a misconfigured
one.

**Fix:** `PlainOpenOptions.EnableDotGitCommonDir`, which is exactly the option
for this layout.

**Prevention:** `EngineTests.historyReachable` walks the fixture workspace,
which lives inside this repository — so it exercises whatever checkout layout
the tests are run from, worktree or not.

**A second bug hid the first.** The fix appeared not to work: the Go tests
passed and the Swift ones kept failing with the old message. SwiftPM does not
treat `libvbxengine.a` as a build input, so rebuilding the engine alone does
*not* trigger a relink — `swift test` kept running the previous archive.
`build-engine.sh` now touches `Sources/VBXEngine/BeadsEngine.swift` after a
successful build to force it. Worth remembering whenever a Go-side change seems
to have no effect on the Swift side.

---

## 2026-08-20 — Two tests fought over the fixture's `.bv` directory

**Symptom:** the recipe save/delete test failed with `no project recipe named
"vbx-test-recipe"` — but only sometimes, and only when the whole suite ran. The
recipe was demonstrably saved a moment earlier, and the listing still showed it.

**Cause:** Swift Testing runs tests in parallel. The alerts test wrote a
baseline to `<fixture>/.bv/baseline.json` and cleaned up by removing the file
*and its parent directory*. `removeItem` on a directory is recursive, so it took
`<fixture>/.bv/recipes.yaml` with it — a file a different test, running at the
same moment, had just written. Whichever test lost the race reported the
failure, which is why it looked like a bug in the recipe code.

**Fix:** `Fixture.writableStore()` copies the fixture to a private temporary
directory. Any test that writes into the workspace uses it, so no two tests
share a filesystem.

**Prevention:** the two tests that write — the baseline round trip and the
recipe round trip — both go through the helper, and both assert against a
directory they own. As a side effect the checkout is no longer mutated by a
test run at all, which is worth having on its own.

---

## 2026-08-20 — The engine archive ignored the declared deployment target

**Symptom:** every Swift link printed, once per object file:

```text
ld: warning: object file (libvbxengine.a[...]) was built for newer 'macOS'
    version (26.0) than being linked (14.0)
```

**Cause:** `Package.swift` declares `platforms: [.macOS(.v14)]`, but
`build-engine.sh` built the Go archive with no deployment target at all, so
every object carried the host SDK's minimum — 26.0. Not cosmetic: the app
claimed to support macOS 14 while linking objects that require 26. It runs on
the build machine and fails on the machine the deployment target promised.

**Fix:** `-mmacosx-version-min` via `CGO_CFLAGS` and `CGO_LDFLAGS`.

**The part worth remembering:** `MACOSX_DEPLOYMENT_TARGET` alone does **not**
work with this toolchain. Setting it changed nothing — the Go-linked `go.o` and
the cgo-compiled objects alike stayed at 26.0. Only the explicit
`-mmacosx-version-min` flag reaches both. The variable is still set because it
is the conventional knob and costs nothing, but it is not what fixes this.

**Prevention:** two assertions in `build-engine.sh`, because setting a flag and
assuming it worked is how this went unnoticed for so long:

- `assert_package_target` reads the platform out of `Package.swift` and refuses
  to build when the script and the manifest disagree. Nothing else would notice
  them drifting apart.
- `assert_archive_target` runs `otool -l` on the built archive and requires
  *every* object to report the expected `minos`. Checking only the first would
  have passed while the rest were wrong — the archive holds objects from two
  different tools, and a flag reaching one need not reach the others.

---

## 2026-08-24 — The recipe editor opened empty and filled in twenty seconds later

**Symptom:** clicking **New recipe…** in the sidebar opened a dialog with
nothing in it. The form appeared about twenty seconds later. Against the demo
fixture it never appeared at all.

**Cause:** the sheet was driven by a flag beside the value it edits —
`editing` plus `isEditorPresented`, both written by the button — and read back
with `sheet(isPresented:) { if let editing { … } }`. SwiftUI builds the sheet's
content from the view as it stood *before* that write landed, so `editing` was
still nil and the sheet's body was `EmptyView`. The window opened at 100×80 with
nothing in it and stayed that way until some unrelated change re-ran the
sidebar's body — a file-watch tick, a metric arriving. Twenty seconds is how
long that took in a live workspace; in one nothing else is touching, forever.

Not a slow layout, which is where the timing pointed. The editor lays out in
0.04 s, measured. The delay was entirely the wait for a redraw nothing had asked
for.

**Fix:** `sheet(item: $editing)`. One piece of state, and the content is handed
the value that triggered the presentation, so there is nothing left to be stale.
`HistoryView`'s patch sheet had the same shape — `patch` fetched, then
`showingPatch` set — and is now `sheet(item: $patch)`; `CommitPatch` became
`Identifiable` by `sha:path` to carry it.

**Prevention:** `RecipeEditorPresentationTests` hosts the real sidebar section
in an on-screen window, clicks the row through the list's own row views, and
asserts the attached sheet's *size*. The editor asks for 520×620; the broken
version opens at 100×80, which is what an empty body asks for. A test that only
asserted a sheet appeared would have passed throughout — the sheet was never the
missing part.

**The general rule:** a sheet that shows a value takes that value as its item. A
flag beside the value presents a window built before the value arrived.

---

## 2026-08-26 — The packaging test cut a real release

**Symptom:** `python3 scripts/test-packaging.py` reported `docs/RELEASES.md is
out of date` — a check about a file nobody had edited. Regenerating it added a
release called **99.0.0**.

**Cause:** the run had cut one. `test_release_instructions_are_runnable` ended
with

```python
# With a well-formed tag it must still refuse here — either the tree is
# dirty or signing is unconfigured.
result = subprocess.run([str(RELEASE), "--tag", "99.0.0"], ...)
check("a release is refused before building when preflight fails", ...)
```

That comment is an assumption about the machine, not about the script. On a
machine with signing configured and a clean tree — which is what a checkout
looks like right after committing, and exactly when the verify block gets run —
neither condition holds and `release.sh` does what it was asked to: an annotated
`99.0.0` tag, a universal Developer ID build, a **notarization submission to
Apple**, a stapled `vbx-99.0.0.dmg` and a rendered cask. The tag then rendered
into `docs/RELEASES.md`, and the notes check two checks later reported it. The
failure was a downstream symptom of the test having released.

A second defect underneath: `release.sh` left the tag behind. The tag has to
exist before the build — the version is read out of git — so every failure after
that point aborts with the tag in place. Left there it spends the version: the
next attempt is refused with "already exists; a published version is never
re-cut" for a version nothing was ever published under, and being a local tag it
is invisible until someone pushes tags.

**Fix:** two, because either alone leaves a hole.

- The check now runs with `VBX_SIGNING_CONFIG=/nonexistent/signing.env`, the
  same way every `package-app.sh` test in the file already did. What makes it
  refuse is now a fact about the run rather than about the machine.
- `release.sh` removes a tag *it* created when the release does not finish,
  including on `INT`/`TERM` — an interrupt during the notary wait is the likely
  way to hit this. A tag that was already there is somebody's release and is
  never touched.

**Prevention:** the refusal check now also asserts that no `99.0.0` tag exists
afterwards — a release that is refused leaves nothing behind, which is the
assertion that would have caught this on the first run. The take-back is tested
in a throwaway repo where the real `release.sh` runs against stub neighbours: a
signing check that passes, a version script, and a build that exits 1. That is
the only way to reach the window without cutting a release, since the tag
legitimately precedes the build. Both directions are covered — the tag it
created is gone, and a tag it did not create survives.

**The part worth remembering:** a test that asserts something is *refused* has
to make the refusal happen. Relying on the environment to refuse means the test
passes for the wrong reason on one machine and performs the operation on
another — and the more configured the machine, the more the test does.

---

## 2026-08-26 — The watch stayed on the workspace you left

**Symptom:** beads changed outside vbx — a `br` run in a terminal, a `git pull`
— did not reach an open window. Only a manual refresh caught up. Filed as
vbx-d9p.

**Cause:** `startWatching()` opened with

```swift
guard let source = info?.source, !isWatching else { return }
```

`!isWatching` is right for the workspace the watch was started on and wrong for
the next one. `open(path:)` never stops the previous watch, so opening a second
workspace hit the early return and left the FSEvents stream aimed at the
*first* one. The window then showed workspace B while vbx watched — and
reloaded — workspace A.

Everything else looked correct, which is why it read as "vbx doesn't pick up
external changes" rather than as anything to do with switching workspaces: the
new workspace was loaded, listed, and `isWatching` was `true`. It was, at the
wrong path.

File ▸ Open… is enough to reach it: `presentOpenPanel()` calls `open(path:)` on
the same store. Opening the demo workspace and then a real one is the same
path, which is most of the ways anyone arrives here.

**Fix:** drop `!isWatching` and aim the watch at whatever is open now. Cheap,
and `FileWatchService.start` stops its own stream first, so calling it again
for the same source is safe. The `.git` watch gets the matching treatment: a
workspace in no repository stops the previous one's, or that watch goes on
recomputing this workspace's dirty state against a repository it is not in.

**Prevention:** three tests in `ExternalChangeTests`. The interesting one is the
second: both halves of this were already tested and both passed — the watcher
fires on a real write (`WatchTests`), and `reload()` picks up a real change
(`WatchTests`). Nothing covered the join, and nothing covered it *after a second
open*. A test that opens one workspace, opens another, writes to the second and
waits fails on the old code and passes on the new.

**Confirmed in the running app, not only in tests.** Instrumented, the old build
prints `startWatching called source=…/ws-b/… isWatching=true` and never arms —
then a write to ws-b produces no event at all, while a write to ws-a, which is
no longer on screen, still reloads. The new build arms on ws-b and the write
arrives. Worth the trouble: the first attempt to reproduce it in the app used
the `vbx://` URL scheme, which opens a *new window with a fresh store* and so
never reaches the guard — it looked fixed on a build that was not.

**The part worth remembering:** an idempotence guard has to be keyed on *what*
the work is for, not on whether some work is already running. `!isWatching`
answers "is a watch running", and the question was "is a watch running on this
workspace".
