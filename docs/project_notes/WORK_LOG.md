# Work Log

Entries are dated, newest first, and cite their bead where one exists. The
store was empty until 2026-08-21, so earlier entries carry no id.

---

## 2026-12-27 — The README and the design doc say how to install vbx

Both still said nothing was published. 0.45.1 is on the GitHub releases page and its cask is in
`michel-onstein/homebrew-tap`, so the README gives `brew install --cask michel-onstein/tap/vbx` and links the `.dmg`.
Checked first: the published `.dmg` has the cask's `sha256` and a stapled notarization ticket. q-jam.net's
Visual Beads page links here since the same day.

---

## 2026-12-26 — Inspector copy-ID button always shown, link cursors, inspector opens at the top (vbx-mzng, vbx-1jeo, vbx-v5n5)

Three items from intake on 0.45.0. **vbx-mzng:** `CopyableIDLabel`'s copy button is drawn at all times in the
secondary colour, brightening under the pointer, with the pointing-hand cursor; after a copy its symbol swaps from
`doc.on.doc` to a checkmark for a second. Tested in `CopyableIDLabelTests` (the icon's ink without hover, the symbol
swap). **vbx-1jeo:** `BeadLink` applies a new `.linkCursor()` — a background `LinkCursorView` that adds a
pointing-hand cursor rect over its bounds and never hit-tests — so the 26 or so surfaces naming a bead show the hand,
as Markdown links already did; the export wizard's two URL `Link`s use it too. A cursor rect rather than `onHover`
push/pop leaves the balance to AppKit, and `.pointerStyle(.link)` needs macOS 15. Tested in `BeadLinkPointerTests`.
**vbx-v5n5:** `InspectorView` pins its content `.topLeading` and keys its `ScrollView` on the bead id, so a newly
selected bead opens at its header instead of keeping the previous bead's scroll offset. `InspectorTopAlignmentTests`
asserts the header's ink sits in the top band; the offset carry-over itself cannot be reproduced in a snapshot.

---

## 2026-12-26 — Linux CI and the release bump run on `linux-pool`

The `Release` workflow's `bump` job (`nathan-pool`) and `verify.yml`'s Linux job (`ellert-pool`) now both ask for
`linux-pool`, the label nathan's and ellert's Forgejo runners share, so either host takes them: nathan was down, and
the bump for #11 queued on it with no runner to take it. Both container images are pinned to multi-arch index digests,
and the Linux job's Go and uv come from setup actions that pick the architecture, so nothing else changed. fellmer was
set up to sign and notarize a Developer ID `.dmg` the same day, through a gitignored `scripts/signing.env` naming the
Q-Jam identity and the `Modeline` notary profile.

---

## 2026-12-26 — `--diff-since` over a multi-repository workspace, amending ADR-028 (vbx-q8hg)

`scopedDiff` now reads its historical side through `historicalSide`: over a workspace that is bv v0.30.0's
`loadWorkspaceHistoricalDiffSource` — `workspaceAsOf`, shared with `--as-of`, resolving the revision in each member's
own repository and reading each member's beads at its own commit, with `--repo` choosing the members that name the
revision (and may fail it). `workspaceAsOf` keeps the qualified tombstone stubs as `asOfInfo.authority`, so the
historical readiness sees a deleted blocker as resolved. The engine's `diff` no longer refuses a workspace;
`revisions` and `snapshot_at` still do, and the app still guards before offering a comparison. Two parity fixes rode
along, both bv's rule in a single repository too: the from side's `from_data_hash` is the `--repo`-filtered beads'
under `--repo` (bv's `scopeLoadedIssues` rehashes), and `--diff-since` reads a date where no revision resolves.
ADR-028 is amended. Tests: `workspace_diff_test.go` (failing before: the refusal), the monorepo refusal test now
asserting `diff` reads the members. `parity-check.py` compares `--robot-diff` over `history (workspace)` under every
scope, a branch-relative revision, a date and `--repo` (including `HEAD~12 --repo api`, which web cannot resolve),
`--export-md`, `--export` and `--priority-brief` with `--diff-since` there, and a dated `--robot-diff` over `history`:
all match.

---

## 2026-12-22 — Sprints and `--robot-commit` honour `--repo` over a workspace (vbx-i066)

Over a multi-repository workspace `loadSprints` now takes the request's `--repo`, and `workspaceSprints` reads only
the members bv's `sourceMatchesRepoFilter` matches — marking a skipped member's store seen, as bv does — and never the
umbrella root's `.beads` under a filter. So a sprint id two members share keeps no `[member]` mark once one is
filtered out, in sprint list/show, burndown, the forecast's `--forecast-sprint`, the report's active sprint, the
sprints companion and `history.json`, whose time-travel walk also skips the unmatched members' repositories and
enforces the export scope under `--repo`, as bv's `generateHistoryForExportContext` does. `--robot-commit` over a
workspace resolves the revision only in the matching members (bv's `robot_registry.go`), so `HEAD --repo web` is
web's head rather than ambiguous. Tests: `TestWorkspaceSprintsHonourRepo`, `TestWorkspaceRobotCommitHonoursRepo`,
both failing before the port. `parity-check.py` compares the sprint commands, `--robot-commit`, `--export`,
`--export-md`, `--priority-brief`, `--export-pages` and `--agent-brief` under `--repo` over `history (workspace)`:
all match. Not compared: `--robot-diff` and `--diff-since` over a workspace, which vbx refuses outright (ADR-028)
while bv v0.30.0 answers them per member through `loadWorkspaceHistoricalDiffSource` — ADR-028's premise that bv
has no answer there is out of date, and revisiting it is a bead of its own.

---

## 2026-12-22 — `--repo` on every command, and `--bead-history` compared over a workspace (vbx-3q2e)

`vbx-cli --repo PREFIX` is bv v0.30.0's global repo scope, where vbx-cli had no such flag. It is a `FlagSpecs` row
forwarded beside `--label` on every scoped command and the exports, and the engine's `scopeRequest.Repo`: in
`scopeSelection` bv's `filterByRepo` (ported; bv does not export it) narrows the beads first and makes them the
candidates, the envelope's `data_hash` becomes the repo's beads' own (`scopedDataHash`), and `scope.repo` and
`scope_hash` name and hash it. Over a workspace the history report and the orphan detector walk only the members
bv's `sourceMatchesRepoFilter` matches (`sourceLoad.matchesRepoFilter`), with bv's subtree scope for members sharing
a repository, and `--as-of` fails only on a matching member that cannot resolve the revision, which also picks the
`as_of_commit`. `parity-check.py` runs every scoped command under `--repo` over the demo and the workspace, every
scoped history run under four repo filters over the workspace and two `--as-of` runs: all match. `--bead-history`
over a workspace is now compared, over a new `history (workspace, compact)` fixture whose records are written
`"id":"x"`, so bv's `git log -G'"id":\s*"<id>"'` finds them despite macOS's literal `\s`; seven runs match. Not under
`--history-limit`, where bv's `-G` walk and vbx's snapshot walk count different commits. Tests: `repo_scope_test.go`.
Left open: over a workspace bv loads only the matching members' sprints under `--repo`, and vbx still loads every
member's, so a sprint name two members share keeps a `[member]` mark bv drops (seen in `--export-md --repo api`).

## 2026-12-22 — The pinned bv version is checked under Go 1.26 again (vbx-nwdu)

`TestBVVersionIsThePinnedModules` skipped under Go 1.26 — go.mod's toolchain and CI's — because a 1.26 test binary
records no dependencies, so CI checked nothing about the bv version stamped on `--export-pages` asset URLs. It now
builds `engine/testdata/bvversion`, a main importing the engine that prints `version.Version`, and reads
`go version -m` on the result: go.mod's pin must be tagged, the build must record bv's module at it, and the engine
must report it. Confirmed running, not skipping, under `GOTOOLCHAIN=go1.26.11`. `TestCheckBVVersion` holds the
check to failing on a `-dev` pin, a mismatched or missing module record, and a leaked `-dev+<rev>` version.

## 2026-12-22 — Correlation feedback and `--robot-commit` over a multi-repository workspace (vbx-0o1z)

`--robot-confirm-correlation`, `--robot-reject-correlation`, `--robot-ignore-correlation`,
`--robot-explain-correlation` and `--robot-correlation-stats` over a `.bv/workspace.yaml` workspace now answer as bv
v0.30.0 does, where they were refused. `workspaceFeedbackTarget` is bv's `resolveWorkspaceFeedbackStoreAndRepoForBead`:
the verdict goes to the store of the member holding the bead (by `SourceRepo`, else by the longest prefix for a
deleted one), keyed on the member's local id, and an unlinked commit is confirmed from that member's repository.
`workspaceFeedback` is `loadWorkspaceCorrelationFeedbackStats`, every member's verdicts summed and their averages
weighted; the app's `correlation_*` methods take the same path. `--robot-commit` takes `handleRobotCommit`'s
workspace branch (`workspaceCommitPlace`): the revision resolved in every member's repository, refused as ambiguous
when it names a commit in two, then looked up over the members of the one that holds it, with each member's beads
store and the deleted beads attributed by prefix. `parity-check.py` adds twelve `--robot-commit` runs and a
fourteen-step verdict sequence over `history (workspace)`, all matching. Tests:
`TestWorkspaceCorrelationVerdictIsTheMembers`, `TestWorkspaceCorrelationVerdictOnAnUnknownBead`,
`TestWorkspaceRobotCommitFindsTheMembersCommit`. `--as-of` with `--robot-commit` stays refused by vbx-cli, and `--repo`
is not ported.

## 2026-12-22 — `--as-of` over a multi-repository workspace (vbx-jaek, part)

The robot commands' `--as-of` over a `.bv/workspace.yaml` workspace is now bv v0.30.0's, where it was refused:
`viewAsOf` takes bv's `loadWorkspaceHistoricalAsOf` branch (`workspace_asof.go`), resolving the revision in each
member's own repository, reading each member's beads at its own commit and qualifying them to the workspace's ids,
failing when a member cannot resolve it. The envelope names the first member's commit and keeps the workspace's
source. The history and orphan walks take bv's `workspaceSourceRevision`, so each member walks from its own commit
rather than the first member's, which names nothing in the other repositories. The app's scrubber and diff still
refuse a workspace (ADR-028). `parity-check.py` runs every `--as-of` run over `history (workspace)`: 90 comparisons,
all matching. Tests: `workspace_asof_test.go`. `--repo` is not ported yet.

## 2026-12-22 — `--export-pages` scoped to `--label`, `--recipe` and `--graph-root` (vbx-3faz)

`vbx-cli --export-pages DIR` now passes the scope to `export_site`, and the engine builds bv v0.30.0's export context
from it: the scope's beads kept to its candidates (and to the open ones under `--pages-include-closed=false`), the
database statistics analysed under the candidates and a recipe's unblock targets, the triage ranking the scope's
graph with only the exported beads as picks, the companions reading the scope's graph statistics, velocity and
envelope, the history passed the candidates, and the drift and diff computed for the scope. `data/diff.json` now
carries the scoped envelope in the agent brief too, as bv's `buildExportDiffPayload` does. `parity-check.py` compares
the bundle under thirteen scoped runs across the demo, sprints and history fixtures, and the agent brief under
`--label parser --diff-since HEAD~5`, all matching. Test: `TestExportSiteCarriesOnlyTheScope`.

## 2026-12-22 — The history-correlation commands read a multi-repository workspace (vbx-njl2)

`--robot-history`, `--robot-causality`, `--robot-related`, `--robot-impact-network`, `--robot-orphans`,
`--robot-file-beads`, `--robot-file-hotspots`, `--robot-file-relations` and `--robot-impact` over a
`.bv/workspace.yaml` workspace now answer as bv v0.30.0 does, where every one of them failed looking for a beads file
in `.bv`. `historyReport` takes bv's workspace branch: `workspaceHistoryReport` is now the whole of
`generateWorkspaceCorrelationReport` — statistics, window, latest commit, a target bead walked only in the member that
holds it, its causal history qualified — and `workspaceOrphanReport` the whole of `detectWorkspaceOrphans`, skipping
a repository holding none of the scope's beads. The file commands take bv's workspace fallbacks (a path tried one
directory down; `resolveWorkspaceReportFilePaths`), and the envelope carries the view's data hash, the subgraph's
under `--graph-root`. The agent brief's `history.json` under a scope now passes the scope's candidates to the orphan
detector, as bv's does. `parity-check.py` runs every history run and every scoped one again over
`history (workspace)` with the ids qualified, plus workspace-only runs, and the agent brief under each history scope:
113 comparisons, all matching. Correlation feedback over a workspace is refused rather than written where no member's
report would read it; `--as-of` and `--repo` over a workspace remain unported.
Tests: `TestWorkspaceRobotHistoryMergesEveryMember`, `TestWorkspaceCausalityFindsTheSecondMembersBead`,
`TestWorkspaceFileBeadsFindsAMemberPath`, `TestWorkspaceOrphansWalkEveryMember`,
`TestWorkspaceCorrelationFeedbackIsRefused`.

## 2026-12-22 — A multi-repository workspace's sprints are every member's (vbx-4o5u)

`loadSprints` is now bv v0.30.0's `loadSprintsForContext` throughout: over a `.bv/workspace.yaml` workspace it reads
each loaded member's `sprints.jsonl` through `workspaceSprints`, bead ids qualified to the workspace's and a sprint id
two members share written `<member>:<id>`, rather than the workspace root's `.beads` alone. So `--robot-sprint-list`,
`--robot-sprint-show`, `--robot-burndown`, `--forecast-sprint`, the report's active sprint and the export bundles'
`data/sprints.json` all see them. The `history (workspace)` parity fixture now gives both members sprints, one id
shared, and compares the sprint list, show and burndown over it; they match, and all eight comparisons over the
fixture differed before the change.
Test: `TestWorkspaceSprintsComeFromEveryMember`.

## 2026-12-22 — The engine's unpinned clock is UTC, as bv's is (vbx-izvu)

`robotNow()` returns `time.Now().UTC()` when `SOURCE_DATE_EPOCH` is unset, matching bv v0.30.0, so a `generated_at`
written outside a pinned run ends in `Z` as bv's does. See BUGS.md, 2026-12-22 (vbx-izvu).
Test: `TestRobotNowIsUTCWithoutSourceDateEpoch`.

## 2026-12-22 — A multi-repository workspace's bundles carry bv's `history.json` (vbx-ym8e)

`--export-pages` and `--agent-brief` over a `.bv/workspace.yaml` workspace now write the time-travel history, as
bv v0.30.0 does: one correlation report per member, walked in the member's own repository over its local ids and
qualified back to the workspace's (`generateWorkspaceCorrelationReport`), orphan commits detected per repository
(`detectWorkspaceOrphans`), the members' sprints with their bead ids qualified (`loadSprintsForContext`), and the
timeline in each repository's topological order, the repositories interleaved by date. The port is
`site_history_workspace.go`, cut to what an unscoped export reaches (no `--repo` or `--as-of`). `parity-check.py`
gains the `history (workspace)` fixture — two members, each its own git repository, whose commits interleave — and
compares both bundles over it, byte for byte; they match.
Tests: `TestWorkspaceTimeTravelHistoryMergesEveryMember`, `TestWorkspaceExportsWriteTheTimeTravelHistory`.

## 2026-12-22 — `vbx-cli --export-pages` writes bv's bundle, and every file of it is compared (vbx-zf0r)

`export_site` now builds the bundle as bv v0.30.0's `--export-pages` does. Its triage is bv's export triage
(`fullTriageResult`, factored out of the briefs' `briefTriageResult`): actionable only, grouped by track and label,
ranked over the exported beads with the whole graph's velocity, the bounded git-history walk and the drift alerts —
so the history no longer rides on `interactive_graph`, which `vbx-cli` stops asking for (bv writes no `graph.html`).
The exporter is given bv's robot envelope, the full-source readiness and its clock, the feedback, HEAD's commit
(`git_commit`, through go-git) and the whole graph's ETA context; an untitled bundle keeps the viewer's own heading
rather than "Beads". bv's `version.Version` is set from the pinned module, not the engine's untagged build, so the
viewer's asset URLs carry `v0.30.0` and not `v0.30.0-dev+<rev>`. `compare_pages` in `parity-check.py` compares every
file of the bundle on every pages run: bytes, except where the envelope's `source_authority` moves them — the
database by content, the config and service worker after checking each hash against its own bundle. All 17
workspaces match.
Tests: `TestExportSiteTriageHistoryWithoutTheGraph`, `TestBVVersionIsThePinnedModules`, `test_pages_bundle_files`.

## 2026-12-22 — `--graph-root` beside `--recipe` matches bv in triage, next and the briefs (vbx-amqi)

`triagePlan` now roots the plan the way bv v0.30.0's dispatch context does — the root's descendants first, the recipe
within them — instead of cutting a subgraph out of the recipe's scope, so a root the recipe does not pick answers
rather than being refused, and the envelope, capacity and hygiene sections are the subgraph's. Drift under a root is
measured over the rooted scope for triage as it already was for the agent brief. `parity-check.py` compares
`--robot-triage`, `--robot-next`, `--priority-brief` and `--agent-brief` with `--graph-root` and `--recipe` over the
demo and history fixtures; all 17 workspaces match. See BUGS.md, 2026-12-22.
Tests: `TestGraphRootUnderARecipeIsExtractedBeforeTheRecipeInTriage`.

## 2026-12-22 — `vbx-cli --agent-brief` takes `--label`, `--recipe` and `--graph-root` (vbx-i8ak)

`vbx-cli` stops refusing the three scope flags beside `--agent-brief`. bv's bundle reads one dispatch context whose
scope carries the `--graph-root` too, so `agent_brief` now builds that context (`ctxScope`, with the triage's root)
for everything but the triage: insights, the plan, the history (scoped beads, correlated against the whole analysis
set), the full-graph statistics and the four data companions. The companions take an `exportScope` — bv's
`CandidateIDs`, `RecipeUnblockIDs`, `VelocityIssues` and the envelope's scope — which the site export passes empty:
suggestions keep to the candidates, label health, flow, attention and cascades are scoped, forecast and sprints
measure capacity and ETAs over the velocity set, and every file is enveloped with the scope. Under a `--graph-root`
the brief's drift is measured over the subgraph, as bv's agent-brief analyzer measures it. The envelope's `scope` is
now a struct in bv's field order (label, recipe, graph_root, unsupported) rather than a sorted map, which the byte
comparison exposed. `parity-check.py` compares the scoped bundle byte for byte over demo (label, unknown label,
recipe, recipe with label, root, root with label), sprints (label) and history (label, recipe, root), replacing the
three refused entries. **Left open:** `--graph-root` beside `--recipe` differs from bv, as it already does for
`--robot-triage` (bv answers `history --graph-root hist-1 --recipe actionable` where vbx says the root is not found,
and the demo's scope_hash differs).
Tests: `TestAgentBriefScopesEveryFile`, `TestAgentBriefUnderAGraphRootPlansTheSubgraph`, `test_agent_brief` in
`test-parity-check.py`.

---

## 2026-12-22 — `--robot-insights` and the agent brief's `insights.json` take bv's payload shape (vbx-t3b2)

`Engine/bridge/engine/insights.go` ports bv v0.30.0's `buildRobotInsightsPayload`: `analysis.Insights`' PascalCase
fields inlined at the top level (the project velocity and, under a scope, the candidates' `Stats`),
`analysis_config`, the metric status with its timings zeroed under SOURCE_DATE_EPOCH, `label_scope` and
`label_context` under `--label`, `top_what_ifs`, `cross_repo_flow`, and `claimable`, `not_ready` and `actions` on
`high_risk`, the what-ifs and the handoff blockers; a cycle cut's command is withheld while claims are unproven, as
bv's `gateCycleBreakActions` does. `full_stats` is a struct in bv's field order, and the payload is encoded with
goccy/go-json as bv's is, because the encoders write a tiny float differently (`1e-09` against `1e-9`).
`vbx-cli --robot-insights` now takes `--robot-max-results` (the lists, what-ifs and watchlist, never the maps) and
`--robot-not-ready-labels`, and the agent brief passes its `--robot-max-results` and `--force-full-analysis`.
`parity-check.py` compares `--robot-insights` whole on every fixture and scope — no `compare: False`, no
`full_stats` subtree — plus `--robot-max-results 2` and `--robot-not-ready-labels control`, and compares
`insights.json` byte for byte with the rest of the bundle.
Tests: `insights_test.go`, `test_robot_insights` and `test_agent_brief` in `test-parity-check.py`.

---

## 2026-12-22 — `--export-pages` and `--agent-brief` write bv's time-travel history (vbx-t1x1)

`Engine/bridge/engine/site_history.go` ports bv v0.30.0's `generateHistoryForExportContext` for a single repository:
the commits that changed a bead's record, each bead's correlated commits (compacted against a commit catalog), related
work, cycle time with time blocked, and milestones, the file hotspots, the impact clusters and the suspicious orphan
commits with their confirm commands — over the session's cached correlation report, with git read through objgit.
bv orders the timeline with `git log --format=%H --topo-order`, so objgit learned `--topo-order`: git's
`sort_in_topological_order` in graph order over the date-ordered walk, refused beside any option that limits or
simplifies the walk, and compared with real git over three branches, an octopus and a commit-graph
(`TestTopoOrderMatchesGit`) and over this repository's own history. bv writes the file with goccy/go-json, which
ignores `omitzero`, so a sprint's unset dates are written as Go's zero time, as bv writes them. `--export-pages` writes
`data/history.json` and records `has_history`; `--agent-brief` writes `history.json`, announces its commit count, and
puts the hotspots and orphan count in `brief.md`; `--pages-include-history=false` leaves it out of both.
`parity-check.py` now compares the file in both bundles on every fixture, history included, by default.
**Left open, not done:** a multi-repository workspace writes no history (bv builds one from each member's report;
vbx's history commands do not read a workspace).
Tests: `site_history_test.go`, `TestTopoOrderMatchesGit`, `test_agent_brief` and `test_pages_companions` in
`test-parity-check.py`.

---

## 2026-12-22 — `vbx-cli --agent-brief` writes bv's agent brief bundle (vbx-glz9)

The engine's `agent_brief` (`Engine/bridge/engine/agent_brief.go`) ports bv v0.30.0's `--agent-brief` block of
`cmd/bv/main.go`: the full-config triage grouped by track and label with the feedback beside it (`triage.json`), the
insights, the priority brief with the plan's parallel tracks (`brief.md`), bv's jq helpers verbatim
(`agent_brief_helpers.go`), the enveloped execution plan (`plan.json`), the drift (`drift.json`), the
suggestions/labels/forecast/sprints companions `--export-pages` already builds, `diff.json` under `--diff-since`, and a
`meta.json` listing what was written; a companion with nothing in it is pruned. JSON is indented where bv indents it and
sorted where bv's `withEnvelope` sorts it. The priority brief's triage and configuration became shared helpers
(`briefTriageResult`, `briefConfig`), `plan` shares `executionPlan`, and the drift takes the feedback weights bv's
agent-brief analyzer carries. `parity-check.py` compares every file byte for byte (`compare_brief`), and the progress
lines, over the demo, readiness, sprints, feedback and history fixtures and four modifiers.
**Left open, not done:** `history.json` (waits on vbx-88l0), so every compared run passes
`--pages-include-history=false`; `insights.json` in bv's shape (bv's `buildRobotInsightsPayload` inlines `Insights`
and adds `analysis_config`, what-ifs and usage hints, which vbx's `--robot-insights` has never ported), compared on
`full_stats` only; `--label`, `--recipe` and `--graph-root`, refused because the companions are not scoped.
Tests: `agent_brief_test.go`, `test_agent_brief` in `test-parity-check.py`.

---

## 2026-12-22 — `--export-pages` writes `data/labels.json` and takes `--pages-include-closed`, `--pages-include-history` and `--watch-export` (vbx-88l0, second slice)

`site_labels.go` ports bv v0.30.0's `buildExportLabelsPayload`: each exported label's health, attention, velocity and
co-occurrence, the cross-label flow narrowed to exported labels and beads, and the blockage cascades with up to three
unblocking beads each, recorded as `has_labels`. `export_site` takes `include_closed`: `false` exports the beads neither
closed nor tombstoned, analysed alone for the database, triage and README, while sprints, suggestions, labels and
forecast read the whole graph and its statistics, as bv's fullStats path does — which also moved those three earlier
companions onto bv's graph/velocity issue split. `vbx-cli` stops refusing `--pages-include-closed=false` and
`--pages-include-history`, and gains `--watch-export` (a `FlagSpecs` row and a `ModifierRules` rule): after the export it
polls the workspace's watch paths every 500 ms (`ExportWatch`), reloads and re-exports on a change, and is refused beside
`--as-of` with bv's message. `parity-check.py` adds `labels.json` to `PAGES_COMPANIONS` and compares
`--pages-include-closed=false` on four fixtures and `--pages-include-history=false` on the history fixture.
**Left open, not done:** `data/history.json` (`generateHistoryForExportContext`, ~800 lines; bv writes it whenever the
workspace is in a git repository, the demo included); the rest of the bundle byte for byte (bv writes no `graph.html`,
its `meta.json` carries the robot envelope, the SQLite database needs normalising before it can be compared).
Tests: `site_labels_test.go`, `ExportWatchTests`, `graphScriptAndSiteModifiers`, `test_pages_companions`.

---

## 2026-12-22 — `--export-pages` writes bv's sprints, suggestions, forecast, drift and diff companions (vbx-xkm6, first slice)

`export_site` builds five of bv's `data/*.json` companions (`Engine/bridge/engine/site_companions.go`), each a port of
one of bv v0.30.0's `buildExport*Payload` builders, and records them in the database's and `data/meta.json`'s `has_*`
flags; a companion with nothing in it is not written, and a stale one from an earlier export is removed. It takes a
`diff_since`, so `vbx-cli --export-pages DIR --diff-since REV` writes `data/diff.json` and is no longer refused.
`parity-check.py` compares the five byte for byte against bv's once the envelope keys vbx does not carry are cut out
(`PAGES_COMPANIONS`), over the demo, readiness, sprints, feedback and history fixtures, with and without `--diff-since`.
**Left open, not done:** `data/labels.json` (`buildExportLabelsPayload`, ~450 lines) and `data/history.json`;
`--pages-include-closed=false`, `--pages-include-history=false` and `--watch-export`; the rest of the bundle byte for
byte (bv writes no `graph.html`, and its `meta.json` carries the robot envelope); and `--agent-brief`'s whole bundle.
Tests: `site_companions_test.go`, `test_pages_companions` in `test-parity-check.py`.

---

## 2026-12-21 — vbx moved to Forgejo, with GitHub as its public mirror

`qjam/vbx` on Q-Jam's Forgejo is primary and `michel-onstein/vbx` is a push mirror with Actions off (ADR-033).
`verify.yml` and `release.yml` moved to `.forgejo/workflows/`, on Q-Jam's runners. `version-bump.sh` reads the
`semver:*` label from Forgejo's API instead of `gh`, and understands Forgejo's merge-commit subject.
`release-notes.py` links pull requests to GitHub only up to the last release cut there, and no longer reads
`origin`; `release.sh` publishes to the mirror by name. Tests: `test_version_bump`, `test_release_notes`,
`test_release_workflow` and `test_release_publishes_to_the_public_mirror` in `test-packaging.py`.

---

## 2026-12-21 — `--export-pages` writes bv's `README.md` and honours `--pages-subtitle` (vbx-v5vg, first slice)

`export_site` takes a `subtitle` (bv's `CopyEmbeddedAssetsWithSubtitle`) and writes `README.md`, `siteREADME` being a port
of bv's unexported `generateREADME` (`Engine/bridge/engine/site_readme.go`). `--pages-subtitle` is no longer refused.
**Left open, not done:** the `data/*.json` companions (sprints, suggestions, labels, forecast, history, diff, drift), which
need ports of seven `buildExport*Payload` functions, `--pages-include-closed=false`, `--pages-include-history=false`,
`--watch-export` and `--diff-since`; and the byte-for-byte parity comparison, which also has to normalise the SQLite
database. Tests: `TestExportSiteWritesREADMEAndSubtitle`, `TestSiteREADMEHelpers`.

---

## 2026-12-21 — `vbx-cli --agents-add`, `--agents-update`, `--agents-check`, `--agents-remove`, `--agents-reset` (vbx-frrg)

`agents_action` (`Engine/bridge/engine/agents_action.go`) is a port of the `--agents-*` block `cmd/bv` keeps unexported:
the same checks in the same order, the same text on the same stream, returned as `stdout`, `stderr` and `exit_code`
for `vbx-cli` to print. bv's `[Y/n]` question comes back as a `prompt` with nothing written; the CLI asks it on stdin and
calls again with `force` set. It is answered by a describe-only session (it reads no workspace) and is never offered to
the app. `--agents-dry-run` and `--agents-force` are flag-table rows; bv's robot rule (BV_ROBOT, `--format`/`--json`/
`--toon`, `BV_OUTPUT_FORMAT`) turns the outcome into a JSON or TOON document. The parity check gains `AGENTS_COMPARISONS`:
twenty sequences over a scratch `AGENTS.md` (old, malformed and newer-than-us blurbs, prompts answered yes and no, robot
output), each compared on exit, stdout, stderr and the file left behind. **Left open:** `--agent-brief`, the bundle of
about thirteen files, needs a port of seven `buildExport*Payload` functions and bv's robot envelope, which vbx does not
carry (ADR-023, ADR-024) — filed as a follow-up. Tests: `TestAgents*`, `AGENTS_COMPARISONS`.

---

## 2026-12-21 — objgit answers `ResolveCommitInRepo`'s two git lines (vbx-j0bv)

`rev-parse --verify --quiet --end-of-options <ref>^{commit}` (annotated tags peeled; ranges, trees, blobs and unknown
refs are git's silent exit 1; a leading `^` prints back as `^<hash>`) and `show --no-renames -m --first-parent --numstat
--format=<fmt> --end-of-options <sha>` (header, then a blank line and the first-parent numstat, nothing more for an
empty commit) are answered from the object store, and only in those exact flag sets; any other `-m` / `--first-parent`
/ `--no-renames` combination is refused. A confirmed commit the bead does not link now reaches `applyFeedback`, so a
later history read synthesises it into the bead's history as bv's does. The bead's note that the confirm verb's
confidence 0 differs from bv was wrong: bv records `originalConf = 0.0` for an unlinked commit, and `resolveRepositoryCommit`
already matches; it stays on `objgit.ResolveCommit`. `ExitError` with no stderr now prints just `exit status N`, as
`os/exec` does. Tests: `TestResolveCommitInRepoShapesMatchGit` (every ref kind against real git),
`TestResolveCommitShapesRefuseWhatTheyDoNotEmulate`, `TestConfirmedUnlinkedCommitMatchesBV` (a fixture with a merge,
confirmed by full, short, branch and merge ref, compared with bv; both shapes in `supportedShapes`).

---

## 2026-12-21 — `vbx-cli --emit-script`, `--export-graph`, `--export-pages` and the app's graph export and script emission (vbx-qajc)

`emit_script` (`emit_script.go`) renders bv's script from bv's triage and the recommendations' own actions; the
parity check compares it exactly, less bv's `# Source authority:` header line. `export_graph` (`export_graph.go`)
assembles what `cmd/bv` keeps unexported — scope, triage, drift alerts, hygiene suggestions, history, the diff overlay,
the robot envelope — and hands it to bv's `GenerateInteractiveGraphHTML` (or `SaveGraphSnapshot` for `.svg`/`.png`);
parity compares the page over every fixture, normalising the envelope keys vbx does not carry and the analysis
timings. Two traps found on the way: `triageRequest.GraphRoot` hides the embedded scope's field of the same JSON name,
so a handler that scopes through `view` must copy it across; and an export's history correlates the scope's core
beads, not the one-hop context around them. `--export-pages DIR` wires `vbx-cli` to the existing `export_site`
bundle, which is **not** bv's `--export-pages` byte for byte (no `README.md`, no `data/*.json` companions) and so is
not parity-checked; `--pages-subtitle`, `--pages-include-closed=false`, `--pages-include-history=false` and
`--diff-since` are refused by name. **Left open:** that bundle's parity, a follow-up bead. The app gains File →
Export Graph… and Export Ready-Work Script…. Tests: `TestEmitScript*`, `TestExportGraph*`, `appExportsTheGraph`,
`appExportsTheReadyScript`, `parity-check.py`.

---

## 2026-12-21 — TOON encoder matches bv on anyOf lists of objects (vbx-qhsr)

Fixed the nesting of an object that is the first field of a list item, and stopped quoting a leading `#`
(`Engine/bridge/engine/toon.go`). The parity check now compares `--robot-schema --format toon` byte for byte, so the
exclusion recorded under vbx-vk5k is gone. Tests: `TestTOONAnyOfListOfObjectsNesting`, `TestTOONQuotingRules`.

---

## 2026-12-21 — `vbx-cli --priority-brief`, File → Export Priority Brief and Copy AGENTS.md Blurb (vbx-rw1x)

The engine's `priority_brief` (`priority_brief.go`) assembles what bv's `cmd/bv` keeps unexported — the triage with
its drift alerts merged, `populatePriorityBriefExecutiveData` (capacity, priority recommendations, advanced insights,
suggestions, label cascades, cross-repo flow, sprint, baseline drift) and the `--diff-since` section — and hands it to
bv's own `GeneratePriorityBriefFromTriageJSON`. It reuses the report's decision-intel helpers; the one difference is
`reportBaselineDrift`'s new `allowProactive` argument, which a report passes true and a brief false (bv's
`allowProactiveWithoutBaseline`), so a brief shows no "Proactive Alerts" without a saved baseline. Under a
`--graph-root` the executive data reads the root's subgraph and descendants' velocity, as bv's context does. Parity
compares the written file byte for byte over the demo, readiness, sprints, feedback and history fixtures. The app
saves the brief through the save panel and copies bv's AGENTS.md blurb (`agents_blurb`) to the pasteboard. **Not
done, left open:** `--agent-brief` (the bundle: triage, insights, brief, helpers, plan, drift, suggestions, labels,
forecast, sprints, history, diff and meta files — each `buildExport*Payload` in `cmd/bv` is a port of its own) and
the `--agents-*` file commands. Tests: `TestPriorityBrief*`, `TestAgentsBlurbIsBvsVersionedText`,
`appExportsThePriorityBrief`, `appCopiesTheAgentsBlurb`, `parity-check.py`.

---

## 2026-12-21 — `vbx-cli --robot-explain-correlation`, `--robot-confirm-correlation`, `--robot-reject-correlation` (vbx-2wsb)

The three join `--robot-ignore-correlation` on one engine handler (`robotCorrelationVerdict`, `robotCorrelationExplain`
in `correlation_robot.go`): bv's result map and error lines, short SHAs, `--correlation-by` / `--correlation-reason`.
An explanation scores the commit from the strategy's own report, so a rejected pair is still explained, and carries
the stored verdict as its recommendation. A confirmation may name a commit the bead does not link: it is resolved in
the object store (`objgit.ResolveCommit`, since objgit refuses the `rev-parse --verify` line bv's
`ResolveCommitInRepo` issues) and recorded at confidence 0. Parity over the `history` fixture compares all four;
an explanation's signals are not compared, because bv's own differ by the host's git there (the `\s` regex noted at
`HISTORY_RUNS`). (The gap that a later history read did not synthesise a confirmed unlinked commit was closed by
vbx-j0bv.) Tests:
`TestRobotCorrelationConfirmAndReject`, `TestRobotCorrelationExplain`, `test-parity-check.py`.

## 2026-12-21 — `vbx-cli --robot-capabilities`, `--robot-schema`, `--robot-docs`, `--robot-help` (vbx-vk5k)

bv prints these from tables in its `package main`, which cannot be imported, so the engine serves bv's own output:
`scripts/vendor-selfdescribe.py` captures it from the `bv` at go.mod's version into
`Engine/bridge/engine/selfdescribe/` (`--check` proves the copy; `generated_at` is a sentinel the engine replaces with
the clock per call). A session opened with `OpenConfig.Describe` loads nothing and answers only `describe` and `toon`,
so the commands work outside any workspace, as bv's do. `--robot-docs` takes the topic as `--id`; an unknown topic is a
payload with `error` and exit 2, an unknown `--schema-command` bv's stderr text and exit 1. Parity compares all four
byte for byte (status, stdout, stderr). (The `--format toon` gap this entry once recorded closed in
vbx-qhsr.) Tests: `selfdescribe_test.go`, `selfDescriptionNeedsNoWorkspace`.

## 2026-12-21 — The static site carries bv 0.28-0.30's viewer additions (vbx-v71u.15)

Checked, no code change: `export_site` copies the viewer through `export.CopyEmbeddedAssets` from the bv module the
engine pins, so the readiness filters, Hygiene tab, batch what-if, check-dep HUD, Tree mode and CSV/JSON/Markdown
export arrive with it. The demo fixture's bundle from the engine and from `bv --export-pages` hold the same viewer
files. Test: `TestExportSiteViewerCarriesBVsAdditions` (byte-equal to bv's embedded copy, plus a marker per feature).

## 2026-12-21 — Robot protocol reference in the Help menu (vbx-wqil)

Help > "Robot Protocol Reference" opens a window (`RobotProtocolView`) of what `vbx-cli --help` documents. The text is
`RobotProtocolReference.sections`: option lines from `FlagSpecs`, modifier lines from `ModifierRules`, commands from
`RobotCommandCatalog`. The catalog is the one hand-kept part, because `robotCommands` lives in the executable target;
`RobotProtocolReferenceTests` reads that table's source and fails when the two differ.

## 2026-12-21 — `vbx-cli --robot-triage-by-track` and `--robot-triage-by-label` (vbx-hy5o)

`FEATURE_PARITY.md` listed both as built; `vbx-cli` answered unknown command. The engine's `triage` method now takes
`group_by_track` and `group_by_label`, which set bv's `GroupByTrack` and `GroupByLabel` on the same triage, and
`vbx-cli` has the two commands over it (modifiers and `--brief` already named them in `ModifierRules`). Parity
compares both with bv on every fixture. Test: `TestTriageGroupsByTrackAndByLabelOnRequest`.

## 2026-12-21 — Self-update decided: Sparkle, `.dmg` only, waiting on a key (vbx-h1p4)

ADR-032 records that Sparkle 2 ships in the Developer ID `.dmg` and never in the App Store build, that its EdDSA
public key and feed URL come from `signing.env`, and that nothing is built until the owner generates the key pair —
an updater shipped with a placeholder key can never accept an update. `FEATURE_PARITY.md`, §17 and the README now
cite it; the update rows stay **Not built**.

## 2026-12-21 — Dependency edits from the graph and the cycle cuts (vbx-p2vc)

The graph's context menu (on the hovered bead, else the selected one) offers "Add Dependency…" and a "Remove
Dependency" submenu listing the bead's blocking edges, those inside a cycle first and marked "(cycle cut)". Insights'
Cycle cuts panel gets a "Cut…" button per suggested edge. All three open the Inspector's `DependencyEditSheet`, so the
engine's `check_dep` verdict comes before `br` writes anything, and an unavailable check still never reads as safe.
`GraphDependencyMenu.removable` is the one place the list is built, tested in `DependencyEditingTests`.

## 2026-12-21 — HistoryView tests stable under --filter (vbx-8vr9)

`ProjectStore.loadHistory()` now awaits the walk the open started in the background instead of returning at its
`historyLoading` guard with nothing loaded. Cause and regression test in BUGS.md.

## 2026-12-21 — Graph what-if mode (vbx-ax74)

A "What if completed" switch in the graph's controls simulates completing the selected bead or beads through the
engine's what-if (`ProjectStore.simulateCompleting`, the same `what_if` call as the batch; one id gets bv's single
result, which `WhatIfBatch` decodes too). `GraphCanvas` rings the simulated beads dashed and the beads the engine
says become ready solid mint; the control shows the engine's direct and cascade counts. The engine returns the
direct unblocks' ids only, so the cascade is a count, not a highlight. Nothing is computed in Swift, and a failed read
is unavailable. Tests: `GraphWhatIfTests`.

## 2026-12-21 — Graph gains a priority-hints overlay (vbx-ncte)

`FEATURE_PARITY.md` listed the overlay as built; it was not. A "Priority hints" switch in the graph's controls now
reads the engine's `priority` report (`BeadsEngine.priorityHints`, `ProjectStore.loadPriorityHints`, a new
`EngineReport.priorityHints`) and `GraphCanvas` marks each node whose hint has a direction: a green up or orange
down triangle and the engine's `P2→P1`. Swift draws the engine's direction and suggested priority and computes
nothing; a hint with direction `none` is not drawn, and a failed read is unavailable, not "no changes". Tests:
`PriorityHintsTests`, `PriorityHintsOverlayTests`, `priorityHintsDecode` and the `UnavailableReportTests` sweep.

## 2026-12-21 — `vbx-cli --robot-cass`: agent sessions correlated to a bead (vbx-v71u.1)

bv 0.27's `--robot-cass` lists the coding-agent (cass) sessions that correlate to a bead. The engine now has a `cass`
method over bv's own `pkg/cass` (detector, searcher, correlator), producing bv's payload and envelope, and `vbx-cli`
has `--robot-cass --id ID` (with `--label`, `--recipe`, `--robot-max-results` and `--as-of`, which reads the commit's
time as bv does). cass is an external program, so the method runs only for a session opened with the new `cass` open
option, which only `vbx-cli` sets, as for live tracker actions (ADR-020); the app's open refuses, so the app never
spawns cass. Parity compares it with bv over the demo, history and recipe fixtures (both answer `not_installed`
where cass is absent). Tests: `Engine/bridge/engine/cass_test.go`, `cassCrossesTheBridgeOnlyForTheCLI` in
`EngineTests.swift`. FEATURE_PARITY.md's cass row states what is and is not built.

---

## 2026-12-21 — Inspector shows the bead's ETA forecast (vbx-j3i4)

The Inspector gains a Forecast section: the engine's `forecast` for the one bead (`BeadsEngine.beadForecast`),
read through `ProjectStore.beadForecast`, which records a failure under the new `EngineReport.beadForecast` so
the section draws a dash with the reason rather than vanish. `BeadForecast.rows` only formats the engine's ETA,
range, estimate and confidence; a date or estimate the engine did not give is absent, never zero. Suggestions
and duplicate candidates were already shown per bead by vbx-v71u.11's Hygiene section, so FEATURE_PARITY's
duplicate, dependency-suggestion and label-suggestion rows now say Built. Tests: `BeadForecastTests`, and
`UnavailableReportTests` covers the new report.

---

## 2026-12-21 — Inspector shows per-bead alerts, hygiene, milestones and cycle time (vbx-v71u.11)

The Inspector gains a context block fed by what the store already holds: the unfiltered alert report (alerts whose
bead or related bead is this one), the hygiene report (read when the Inspector first needs it), and the bead's
history record (milestones and the three cycle-time durations). `BeadContext` selects the rows by id and computes
nothing; a failed alerts or hygiene read draws a dash with the reason, an answered-but-empty section is hidden, and
a duration never reached is absent rather than "0s". `blocked_hours` is not shown: bv's Go `CycleTime` has no such
field, only its web viewer reads one, so the engine cannot supply it. Tests: `BeadContextTests`.

## 2026-12-21 — Insights shows bv 0.30's top-k set, k-paths and parallel cut (vbx-v71u.10)

The engine's `insights` payload already carried `advanced_insights` whole (it is bv's own generator), and
`export_report` already carries `global_capacity` and `label_cascades` in every format (vbx-987b.4.7), so there was
no parity gap to fix. The app showed only `cycle_break`. `OperationalRisk` now also decodes `topk_set`, `k_paths`
and `parallel_cut`, and three Insights panels draw them (`TopKPanel`, `KPathsPanel`, `ParallelCutPanel`); a
section the engine skipped shows its reason rather than an empty list. `global_capacity` and `label_cascades`
stay export-only: they are report sections, not interactive lists. Tests: `OperationalRiskTests` (decoding, the
store against the demo, panel snapshots).

---

## 2026-12-21 — Sprint view shows status, Graham bounds and per-bead ETA and risk (vbx-v71u.14)

bv 0.30's sprint view reports a status, capacity bounds and a per-bead ETA. The Sprint dashboard now shows the
sprint's status (`Sprint.status`, from `sprint_list`) beside its name, the capacity section's Graham min/max days,
and a "Beads: ETA and risk" list. The list reads the engine's `forecast` with `forecast_sprint`
(`BeadsEngine.sprintForecast`, `ProjectStore.sprintForecast`, `EngineReport.sprintForecast`, so a failed read says
so) and marks each bead with its at-risk signals and, once Phase 2 has landed, its risk score. Nothing is computed
in Swift. Tests: `SprintTests` (status and Graham bounds, per-bead forecast, snapshot of the section and the
dashboard on `Fixtures/sprints`) and `UnavailableReportTests` for the new case.

---

## 2026-12-21 — Not-ready labels setting and badge (vbx-v71u.7)

Settings has a per-workspace "Not-ready labels" field (stored under the opened path, applied on open). It is passed
to the engine's `actionable` call as `not_ready_labels`, which now also answers `not_ready` — bv's own
`annotateReadiness` verdict, so Swift matches no label. `ProjectStore.notReady` drives a `not-ready` badge in the
list's title cell, the board card and the Inspector; `IssueRow.isNotReady` is hashed into `BeadTable`'s fingerprint
because the badge comes from a setting and the engine, not the record. Not done: a `claimable` badge, since the app
never proves claim authority (ADR-020) and bv would report none.

## 2026-12-21 — Alerts gains a Hygiene tab (vbx-v71u.12)

bv 0.30's Alerts modal has a Hygiene tab beside the alerts; so does the Alerts panel now. A segmented picker in its header
switches to `HygieneTab`, which lists the engine's `suggest` findings (duplicates, missing dependencies, labels, stale
cleanup, cycles) with each one's confidence, reason, related bead and bv's action command, shown and never run.
`BeadsEngine.hygiene` decodes `HygieneReport`, read by `ProjectStore.loadHygiene` and published as `EngineReport.hygiene`,
so a failed read draws "Hygiene suggestions unavailable" and never "Nothing to tidy". Tests: `HygieneTests` (store read,
decoding, snapshot) and `UnavailableReportTests` for the new case.

---

## 2026-12-21 — History can ignore a commit-to-bead link (vbx-v71u.2)

bv 0.27's `--robot-ignore-correlation SHA:ID` records a link as ignored without the accuracy penalty a reject carries.
The engine gains `correlation_ignore` (the app's verdict, beside confirm and reject) and `robot_correlation_ignore`,
which answers `vbx-cli --robot-ignore-correlation` in bv's own words: the result map under the robot envelope, a short
SHA resolved against the bead's commits, "Bead not found" and "Commit … not found" as bare lines, and any other failure
prefixed `Error handling --robot-ignore-correlation:`. `--correlation-by` and `--correlation-reason` are modifiers with
bv's rules; `--label` and `--recipe` are refused (bv scopes the lookup, vbx does not port that). `parity-check` runs the
command against bv over the history fixture, dropping `orig_conf`: bv's single-bead report on macOS takes the git-regex
path HISTORY_RUNS describes and reports a different confidence. `ProjectStore.recordCorrelation` takes a
`CorrelationAction` (confirm, reject, ignore) in place of a Bool, and History shows an Ignore button and an "Ignored" mark.
Not done: `--robot-confirm-correlation` and `--robot-reject-correlation` in `vbx-cli`.

---

## 2026-12-21 — Insights gains the high-risk watchlist and cycle cuts (vbx-v71u.9)

bv 0.28/0.29's operational-risk watchlist and collateral-ranked cycle cuts are two new Insights panels. The engine's
`insights` payload now carries bv's `advanced_insights` beside `high_risk` (parity compares only `full_stats`, so it is
unchanged); `BeadsEngine.operationalRisk` decodes `OperationalRisk`, read by `ProjectStore.loadOperationalRisk` with
Phase 2 and published as `EngineReport.operationalRisk`, so a failed read draws "Operational risk unavailable" and never
"no risk" or "no cycle". Each cut shows its edge, the cycles it breaks and its collateral, as the engine ranked them.
Cuts are shown, never run: the engine does not resolve the live tracker, so no command is carried. Not done: a cut
does not yet open the dependency preflight (`OperationalRisk.Cut.removeToken` is the `check_dep` token for it).

---

## 2026-12-21 — Selecting several beads shows their batch what-if (vbx-v71u.4)

With two or more beads selected the inspector now shows bv's batch what-if instead of one bead's detail: the synergy
figure (beads only the whole batch unblocks), direct and transitive unblocks, the beads freed and the engine's
explanation. `BeadsEngine.whatIfBatch` calls the existing `what_if` method; `WhatIfBatch` decodes it and Swift only
formats. A failed call is `EngineReport.whatIf`, drawn as unavailable rather than "unblocks nothing". Not done: a
marking key (bv's `W`) or a board entry point; the selection is the batch.

---

## 2026-12-21 — The bead list gains Risk and ETA columns (vbx-v71u.5)

bv v0.29/v0.30's list shows a risk and an ETA badge and sorts by `Risk ↓` and `ETA ↑`; vbx's list now has both as
columns. A new engine method, `list_signals`, waits for Phase 2 (the ETA reads the critical path) and returns bv's
`ComputeRiskSignalsWithReadiness` and one-agent `ETAContext` figures, leaving out what bv leaves out: closed, pinned,
template and ephemeral beads, a zero risk, an ETA it cannot estimate. Those cells draw a dash. The text and colours are
bv's badges. A first header click sorts in bv's direction; a bead with no figure stays last either way, and the sort is
refused until the engine has answered. A failed read is reported as unavailable (`EngineReport.listSignals`).

---

## 2026-12-21 — History shows co-change peers and clusters (vbx-v71u.13)

The Hotspots tab now lists each file's open beads and the files that change with it (`open_bead_ids` and `co_changed`,
which the engine already passed through; `FileHotspot` decodes them), and a new Clusters tab shows bv's top clusters
from `robot-impact-network` (`BeadsEngine.beadClusters`, `BeadClusters`). Clusters are a new `EngineReport.clusters`,
read with the history walk, so a failed read is "Clusters unavailable" and the history-unavailable state is unchanged.
Not done: the clusters are the engine's `top_clusters` (five), not bv's export's eight, and a cluster row does not
yet open its beads.

---

## 2026-12-21 — Insights shows cross-repository blocking handoffs (vbx-v71u.8)

bv 0.30's triage carries `project_health.cross_repo_flow`; `Triage.crossRepoFlow` now decodes it (`CrossRepoFlow`,
`RepoHandoff`, `RepoHandoffBlocker`), and a "Cross-repository handoffs" panel in Insights lists the handoffs, bottleneck
repositories and top handoff blockers. It is drawn only when `store.repos.isWorkspace`, reads "unavailable" when the
triage call failed (`unavailableReason(.triage)`), and says no repository blocks another when the flow is absent.
`CrossRepoFlowTests` covers decoding, a two-repository workspace with a snapshot, and the single-repository case.

---

## 2026-12-21 — The recipe editor keeps and edits bv 0.30's recipe keys (vbx-v71u.6)

The app's recipe model now holds bv 0.30's `type`, `assignee` and `repo` filters and the `export` block, so saving a
recipe no longer strips them from its file (the loss was real; see BUGS.md). The editor sets the three filters with
multi-select pickers listing the workspace's types, assignees and repositories, and its sort picker offers every field
bv 0.30 sorts by, `risk`, `eta`, `slack` and `kcore` included. The engine already applied them through bv's own code.

## 2026-12-21 — Dependency edits show the engine's check_dep verdict first (vbx-v71u.3)

The app had no way to add or remove a dependency; the Inspector's Dependencies section now has "Add Dependency…" and a
remove button per blocking edge, each opening a sheet that asks the engine's `check_dep` (`BeadsEngine.checkDependency`,
`ProjectStore.checkDependency`) before `br dep add|remove` runs. The sheet lists the engine's verdict (cycle path, beads
unblocked, a ready bead that would become blocked, missing ids) and enables the write only on an allowed, cycle-free
verdict (`ProjectStore.applyDependency`). A check the engine could not answer is the new `EngineReport.dependencyCheck`
unavailable state, never "safe". Not done: the graph's context menu has none today, so the graph entry point is a
follow-up.

## 2026-12-21 — FEATURE_PARITY stops marking unbuilt capabilities as built (vbx-ab8k)

The 2026-12-21 audit found rows marked built that are not. Each was checked against the sources: `vbx-cli`'s command
table (`Sources/vbx-cli/main.swift`), the engine's method switch, `BeadsEngine.swift`, the Inspector, the Help menu
and the Export surfaces. Corrected to **Not built**: by-track and by-label triage, the four protocol-discovery
commands, correlation explain/confirm/reject as commands, `--priority-brief`, `--agent-brief`, `--export-graph`,
`--export-pages`, `--emit-script`; and in the app the Inspector forecast and suggestions, the priority-hints overlay,
duplicates, what-if mode, the briefs, graph export, script emission, the AGENTS.md blurb and Sparkle. The "every
capability is built" paragraph now says so. Docs only; the bv 0.26–0.30 epic (vbx-v71u) covers the newer gaps.

---

## 2026-12-20 — A report exports in seconds on a large workspace (vbx-m39s.3)

The 3,000-bead export the audit below left as a follow-up drops from over five minutes to about five seconds. The time
was bv v0.30.0's suggestion generator searching the graph once per dependency match to keep twenty; the engine now
stops both its detection and its cycle filter at the cap, with the result held equal to bv's. The remaining time is
bv's own duplicate and dependency detectors. Engine-side cancellation was not needed at that cost. See BUGS.md.

## 2026-12-20 — Audit of long actions on a large workspace (vbx-m39s.2)

Every surface and long command was measured on a generated 3,000-bead workspace (`LargeWorkspace`, committed to git so
the dirty state and the history walk run) with `MainActorStallProbe`, which reports the longest stretch the main actor
went without servicing its queue — the length of the beachball. Engine calls (`BeadsEngine` runs each on its own queue)
and the graph layout (detached) were already off the main actor; the cost left on it is SwiftUI layout. Re-run with
`VBX_STALL_AUDIT=3000 swift test --filter MainActorStallAuditTests/audit`. The rule is now in `CLAUDE.md`.

| Action (3,000 beads) | Total | Main-actor stall | Fix or follow-up |
|---|---|---|---|
| Open workspace, incl. Phase 2 | 3.5 s | 0.02 s | none: "Loading…" and the status bar's metrics spinner |
| Reload (forced) | 3.5 s | 0.01 s | fixed: the status bar now shows "reloading…" (`isReloading`) |
| Dirty state against `HEAD` | 1.4 s | 0.01 s | none: the marks appear when it lands |
| Alerts | 0.2 s | 0.01 s | none |
| List search, typed and cleared | 0.01 s | 0.01 s | none |
| History walk | 1.0 s | 0.01 s | none: History shows "Reading the object store…" |
| Graph layout | 0.01 s | 0.01 s | none: detached, with "Laying out graph…" |
| Surface: List | 0.43 s | 0.43 s | none: `NSTableView`'s first layout; held under 1.5 s by a test |
| Surface: Alerts | 5.0 s | 5.0 s | fixed: rows are the lazy stack's own children — 0.06 s |
| Surfaces: Board, Graph, Tree, Insights, Plan, Labels, Flow, History, Sprint | ≤ 0.07 s | ≤ 0.07 s | none |
| Surface: Attention | 0.17 s | 0.17 s | none |
| Sidebar, Inspector | ≤ 0.06 s | ≤ 0.06 s | none |
| Export report (1,000 beads) | 34 s | 0.01 s | fixed: the sheet shows progress, and Cancel drops the result |
| Export report (3,000 beads) | over 5 min | 0.01 s | fixed by vbx-m39s.3 (above): about 5 s |

`br` writes run through `BeadWriter.run`, off the main actor with a timeout, and were not re-measured. The export is the
one large follow-up: off the main actor, but bv's `GetCycleFreeSuggestions`, reached from the engine's
`attachReportIntel`, grows far faster than the workspace — 34 s at 1,000 beads, minutes at 3,000 — where `bv --export`
on the same 3,000 beads takes 0.1 s. It needs its own bead under vbx-m39s.

## 2026-12-20 — The version bump reads a merge-commit PR's label (vbx-6jt3)

`version-bump.sh` now walks first-parent history, so a PR landed as a merge commit is one entry whose number comes
from `Merge pull request #N`, instead of its unlabelled side commits. ADR-013 and the bug log say why; the
packaging test builds a merge-commit PR with a stub `gh`.

## 2026-12-20 — Search matches are highlighted on screen (vbx-ybyh)

Typing in the toolbar search now marks the matched text in the list's ID and title cells, the inspector's title, board
cards and graph node labels. The ranges come from `IssueQuery.matchRanges`, which shares `matchTier` with
`fuzzyScore`, so a highlight is exactly why the bead matched. The search is in `BeadTable`'s row fingerprint and
`DrawnContext`; clearing it clears every mark. Snapshot tests in `SearchHighlightTests` count the highlight's colour in
each matched region.

## 2026-12-20 — Two-finger swipes pan the graph through the window's dispatch (vbx-81d6)

`GraphScrollCatcher` no longer uses an `NSEvent` local monitor. Its view hit-tests for scroll events only and pans in
`scrollWheel(with:)`, so the window delivers a swipe over the graph to it and every other event to SwiftUI. ADR-019 and
the CLAUDE.md rule are amended; regression tests in `GraphGestureTests`.

## 2026-12-20 — The Flow surface stays responsive on a large workspace (vbx-m39s.1)

The label flow matrix is drawn rather than composed: lazy rows, one `Canvas` per row, the heat scale's peak computed
once, and a hover readout in place of per-cell tooltips. Selecting Flow on 240 labels went from minutes of frozen window
to 0.05 s of layout, and the surface shows a progress indicator while the workspace is still loading.

## 2026-12-20 — Copy-ID button on hover in the inspector header (vbx-hz31)

The inspector's bead id now shows a small `doc.on.doc` button while the pointer is over the id row (`CopyableIDLabel`).
Clicking copies the bare id through `ProjectStore.copyIDs`, the path the list's Copy ID uses. The button is always
laid out and only fades in, so the header does not shift. It carries a "Copy ID" tooltip and accessibility label.

## 2026-12-20 — Cmd-F focuses the bead search field (vbx-z2ly)

An Edit-menu Find… (⌘F) command focuses the toolbar's "Search beads" field. It is enabled whenever the field is on screen
(`ProjectStore.isSearchFieldPresent`: a workspace is loaded, on every surface) and disabled in the empty, loading and
error states. A focused text view with its own find keeps the key. Focus is found through the window's view tree
(`SearchFieldFocus`) because `searchFocused` is macOS 15 and the app targets 14.

## 2026-12-19 — The recipe's unblock scope filters on type, assignee and repo (vbx-n8pu)

The set a recipe pick may be credited with unblocking is built, as bv v0.30.0's `RecipeUnblockIDs` builds it, from the
recipe's type, assignee and repo filters as well as its tags, exclude-tags and id prefix. A `mine.yml` recipe in the
parity `recipes` fixture exercises all three; it differed from bv on plan and triage before the port and matches after.

## 2026-12-19 — `--export` honours `--graph-root` (vbx-8051)

An export under bv v0.30.0's global `--graph-root` covers the root's descendant subgraph, within the label and recipe
when given; the engine's `export_report` takes `graph_root` and the `--diff-since` summary follows the same scope.
A root outside the scope is bv's `Error: Root issue not found: ID`, exit 1. Eleven parity cases, 0 diffs against bv
v0.30.0.

## 2026-12-19 — `--diff-since` beside `--export` / `--export-md` (vbx-axvt)

An export given `--diff-since REV` renders bv v0.29.0's "Changes since" summary: the engine's `export_report` takes a
`diff_since` and fills `ReportOptions.Diff` / `DiffSince` from `scopedDiff`, the comparison factored out of the `diff`
method (bv's `computeScopedDiffForCLI`), under the export's label and recipe and without `--robot-diff`'s tracker
annotation. Refused beside csv, mermaid or a custom template with bv's text, and a revision that will not load is bv's
"Error computing diff since REV: loading issues at REV: …" (the cause is the object store's). Eleven parity cases over
the history fixture, 0 diffs against bv v0.30.0. `--export-graph` and the briefs are not `vbx-cli` commands, so they
are recorded as such in FEATURE_PARITY. Filed: the export ignores `--graph-root` (vbx-8051).

## 2026-12-19 — Readiness on burndown `at_risk` and sprint-show (vbx-qnrz)

`--robot-burndown` runs bv v0.30.0's detector with the session's full readiness index (tombstones included) and marks
each at-risk bead `claimable`, `not_ready` and its actions; `--robot-sprint-show` now carries that `at_risk` list and a
`beads` array of the sprint's beads with `is_blocked` and the same readiness (without bv's ETA and risk telemetry, which
vbx's sprint view does not show). Both take `--robot-not-ready-labels`, and the drift config's at-risk thresholds. The
`sprints` fixture's spr-9 now carries `needs-design`, the first labelled open at-risk bead, so parity sees the mark
(its pinned hashes moved with it); parity cases cover both commands, 0 diffs against bv v0.30.0. Filed: the unblock
recipe's missing Type/Assignee/Repo filters (vbx-n8pu).

## 2026-12-19 — The recipe + `--graph-root` fallback (vbx-ibc9)

Under a `--graph-root`, a `--recipe` that selects nothing now ends as bv v0.30.0's does: the root is kept when the recipe
may credit unblocks to it or when it matches the recipe's own status and domain filters (an empty answer), and is
otherwise "Root issue not found" with exit 1. A parity recipe (`closed-p3.yml`) over the `recipes` fixture covers both
sides for plan, priority and alerts, and an engine test locks it in. 0 diffs against bv v0.30.0.

## 2026-12-19 — vbx-cli answers bv 0.30's `--robot-commit` (vbx-x857)

`--robot-commit --id SHA|REV` returns the beads a commit is linked to, each with readiness, actions and bv's
`reject_command` / `ignore_command` (linked beads only, where claims are proven; an orphan's candidates carry
`confirm_command` alone), and a commit past `--history-limit` or off HEAD's history is correlated directly, as bv does.
A new engine method (`commit`) over bv's own correlator. `objgit` learned two more git invocations for it, `log -1`
and a sorted `log --no-walk`, each proven against real git and against bv's lookup in the correlation differential test.
Parity cases over every commit of the history fixture: 0 diffs against bv v0.30.0. A deleted bead's commits still name it
(bv adds deleted ids as "(tombstoned)"), which the first parity run caught.

## 2026-12-19 — vbx-cli answers bv 0.29's `--robot-whatif`, `--robot-check-dep` and label health's co-occurrence (vbx-6e7q)

`--robot-whatif --id a[,b…]` returns bv's single result for one bead and its batch result (joint delta, synergy) for
several, each with the readiness fields and actions; `--robot-check-dep --id from:to[,remove:from:to…]` checks blocking
edges over the whole graph, edge by edge with the safe edges before it applied, and offers `br dep add|remove` only where
bv does. Both are new engine methods (`what_if`, `check_dep`) over bv's own analysis. `--robot-label-health` carries
`cooccurrence`, and under `--label` the subgraph PageRank and critical path, and now honours `--robot-max-results`.
Parity cases over the demo and readiness fixtures; 0 diffs over all 17 workspaces against bv v0.30.0. Not ported, filed:
`--diff-since` beside an export (vbx-axvt).

## 2026-12-19 — vbx-cli parses bv 0.27's `--brief`, `--robot-include-inactive` and `--robot-history-timeout-ms` (vbx-tk8c)

`--brief` returns the compact triage (bv's `encodeBriefTriage` shape, before drift alerts and feedback);
`--robot-include-inactive` reaches triage, priority, insights (whose centrality, core, articulation, critical-path and
slack lists then cover the whole graph), forecast and capacity; `--robot-history-timeout-ms` and
`BV_ROBOT_HISTORY_TIMEOUT_MS` set triage's history budget (0 unbounded). Modifier rules follow bv's order. Parity cases
cover each, and parity is 0 diffs over all 17 workspaces. Not carried: the script and export surfaces
(`emit-script`, `priority-brief`, `agent-brief`, pages), which vbx-cli does not run.

## 2026-12-19 — The engine runs on bv v0.30.0 (vbx-987b.4)

`go.mod` pins beads_viewer v0.30.0 and `pkg/correlation` is re-vendored. Parity against a v0.30.0 bv found 223 differing
commands over 17 workspaces, each now matched: readiness fields on search, capacity and forecast; triage alerts, plan
items and capacity, burndown capacity; tracker actions on diff, alerts, priority and orphans; `--graph-root` scoping
every robot command; `--robot-not-ready-labels` on every readiness surface; scoped orphan detection; sprint list
at-risk counts and label/recipe scope; and decision intel in export reports. Not ported, filed: `--robot-commit`
(vbx-x857), the recipe + `--graph-root` fallback (vbx-ibc9), readiness on burndown `at_risk` and sprint-show
(vbx-qnrz). Parity is at 0 diffs over all 17 workspaces. This closes vbx-987b and the stepwise bump.

## 2026-12-19 — The engine runs on bv v0.29.1 (vbx-987b.3)

`go.mod` pins beads_viewer v0.29.1 and `pkg/correlation` is re-vendored (only its version headers moved). What parity
found against a v0.29.1 bv, each now matched: `--robot-plan` items carry `claimable`, `not_ready` and the bead's actions,
claim nothing while claims are unproven, and take `--robot-not-ready-labels` (flag or environment) and
`--robot-max-results`, which caps items across tracks; insights report each open candidate's operational risk
(`full_stats.risk_score`, `high_risk`); Markdown and HTML reports are always analysed, with the feedback weights, so
their decision intel (what-if unblocks, risk, priority hints, cycle breaks) appears without the graph. New v0.29 surface
— `--robot-check-dep`, batch what-if, `--diff-since` in exports, label-health co-occurrence — is filed as vbx-6e7q.
Parity is at 0 diffs over all 17 workspaces.

## 2026-12-19 — The engine runs on bv v0.28.0 (vbx-987b.2)

`go.mod` pins beads_viewer v0.28.0 (modernc.org/sqlite v1.63.0 with it) and `pkg/correlation` is re-vendored; the
substitutions applied unchanged. What parity found against a v0.28.0 bv, each now matched: a Markdown report gives every
bead with work left an "ETA Forecast" row and its root blockers, analysed over the scope's graph (`analyseReport`);
`--robot-graph` marks each node `actionable` from the full source's readiness at the pinned clock, and omits the mark
while claims are unproven; insights' `critical_path_score` and `slack` are the active subgraph's. The workspace loader
follows bv's discovery: a SQLite member also watches its `-wal` (and a symlinked database's target), `metadata.json` is
read safely, its database must lie inside the tracker directory, a non-SQLite backend means no SQLite source, and a
member whose only source is `metadata.json`'s database is discovered. Version lines name v0.28.0 and
`ACKNOWLEDGEMENTS.md` is rebuilt. Parity is at 0 diffs over all 17 workspaces.

## 2026-12-19 — The engine runs on bv v0.27.0 (vbx-987b.1, vbx-987b.1.10)

The WIP branch of the ten area beads (data and scope hashes, readiness-by-default triage, active-subgraph metrics,
correlation, export and hook trust, the label subgraph, drift and alerts, the workspace loader, CLI flags) lands on
main. Version lines name v0.27.0 (`KEY_FACTS.md`, `FEATURE_PARITY.md`, `CLAUDE.md`), `ACKNOWLEDGEMENTS.md` is rebuilt
for the `go.mod` bump, and CI's bv install already reads the version from `go.mod`. The dead `feedbackFromPath` parameter
is gone from `OpenConfig`, `BeadsEngine.open` and `vbx-cli` (bv 0.27 keeps a workspace's `feedback.json` in `.bv`, so
the CLI and the app read the same file). `--brief`, `--robot-include-inactive` and `--robot-history-timeout-ms` are
recorded as not built in `FEATURE_PARITY.md` and filed as vbx-tk8c. Closes vbx-987b.1.

## 2026-12-19 — Label-scoped commands and the label subgraph match bv v0.27.0 (vbx-987b.1.6)

Under `--label` or `--recipe`, `label_health`, `label_flow` and `label_attention` analyse the whole set with the scope's
candidates and the source's full readiness (`ComputeAllLabelHealthWithScope`, `ComputeCrossLabelFlowWithScope`,
`ComputeLabelAttentionScoresWithScope`), so `--label engine` describes the 8 labels of the engine beads and no
neighbour's. Unscoped, label health also takes bv's nil stats and full readiness, which moved `blocked_count` on the
readiness fixture. `blocker_chain` checks the target against the scope's candidates and traces over the whole set, so
`--label graph` finds vbx-3 as a root as it does unscoped. The hardcoded v0.25 label-subgraph numbers in the Go tests
(12 nodes and 9 edges for `engine`, 6 triage and priority issues, 8 health labels, 4 sprint beads) now carry bv
v0.27.0's, read from bv. Parity over every fixture is at 0 diffs for these commands.

## 2026-12-19 — Export, hooks trust and export confinement match bv v0.27.0 (vbx-987b.1.5)

`export_report` authorises and loads hooks before any analysis (`hooks.RunHooks`): hooks run only for the digest passed
as `trust_hooks` (`--trust-hooks`, with `--hook-env` as `hook_env`), an untrusted or unreadable `hooks.yaml` refuses the
export with bv's text before anything runs or is written, and a recipe's template needs an explicit template
(`--export-template=PATH`, or `=` to disable). The `html` format is accepted. The reply splits hook output into
`hook_pre_output` (printed before "Exporting"), `hook_post_output` and `hook_error` (stderr, exit 1), as bv orders
them; `--export-md` forces Markdown only when no `--export-format` is named. `FlagSpecs` gained `trust-hooks` and
`hook-env` (a repeatable flag no longer assumes `--id-pattern`), `ModifierRules` bv's two hook rules, and the parity
harness runs each hook config trusted (digest from `bv --hooks-info`), untrusted and `--no-hooks`. Tests:
`report_hooks_test.go`, `report_test.go`, `ModifierRuleTests`, `FlagSpecsTests`. `bv --hooks-info` is not ported.

## 2026-12-19 — Active-subgraph metrics match bv v0.27.0 (vbx-987b.1.3)

Capacity reports Graham's bounds (`critical_path_minutes`, `velocity_minutes_per_day`, `graham_min_days`,
`graham_max_days`) with the estimate clamped to them, leaves templates and pinned beads out, and matches
`--capacity-label` ignoring case and space. Forecast `all` skips the same beads and is ordered by ETA, then id. Both,
and the plan, insights and suggestions, run over the graph a scope selected from (`graphScope`) with its candidates
reporting. Insights' betweenness, core numbers and articulation points are the active subgraph's, a report that shows
a graph or metrics is analysed first so each node carries its PageRank, and suggestions are drawn from the whole
workspace and capped after the candidates are applied. Capacity, forecast, insights, plan, suggest and graph are at 0
parity diffs outside the label and recipe-label commands that belong to vbx-987b.1.6.

## 2026-12-19 — Triage, next, priority and feedback match bv v0.27.0 (vbx-987b.1.2)

Triage and next rank only what can be worked now (bv's `ActionableOnly`; `include_inactive` adds the planning
diagnostics), over the graph a recipe selected from with its candidates, unblock set and velocity set
(`graphScope`), and `--graph-root` is validated against that scope. Priority scores the same graph, filters
`--robot-by-label` case-insensitively and counts `total_issues` from the status partition. Staleness falls back to
`updated_at` without usable history, and `history_status` is absent outside a repository or with nothing open. A
workspace's `feedback.json` lives in `.bv` beside its configuration for the app and vbx-cli alike, a verdict is
scored with the feedback weights at the pinned clock, and the feedback flags run after workspace discovery.
`FeedbackFromPath` is now ignored (its Swift counterpart goes in a follow-up). Tests: `feedback_*_test.go`,
`recipe_scope_test.go`, `triage_staleness_test.go`.

## 2026-12-19 — Workspace loader, probe and id patterns follow bv v0.27.0 (vbx-987b.1.8)

`workspace_loader.go` is ported to v0.27.0's `AggregateLoader`: `LoadResult` carries `RepoRoot`, `SourceKind` and
`WatchPaths`; a member reads the freshest of its SQLite store and JSONL export (bv's datasource is internal, so
`loadStandardRepoIssues` and a `validateSQLite` equivalent are vbx's own, over `LoadSQLite`); a disabled entry's path
suppresses discovery of the same repository; origins carry their canonical working directory; a config outside
`.bv/` resolves against its own directory. Probe and Open take bv's canonical-root resolution from a subdirectory
(`TestProbeAcceptsAFolderBelowOneWithBeads`), and `BEADS_DB`/`BEADS_DIR` rule workspace discovery out. A known br id now
links with no pattern (`TestBRIDIsLinkedWithoutAPattern`, which replaces `TestBRIDIsNotLinkedWithoutAPattern`).
Area bead of the v0.27.0 bump on `wip/vbx-987b.1-bv-027`.

## 2026-12-19 — CLI flags and modifier rules follow bv v0.27.0 (vbx-987b.1.9)

`ModifierRules` takes bv v0.27.0's `cliModifierFlagRules`: `--history-limit` now modifies every command that walks
history (orphans, file-beads, hotspots, relations, impact, related, impact-network, triage), and the alert,
`--history-since`, `--min-confidence` and `--robot-not-ready-labels` rules gain the commands v0.27.0 names.
`--robot-max-results` and `--robot-min-confidence`, which vbx-cli parsed with no rule, have theirs, and
`--search-mode`/`--search-preset` sit last, where bv appends them. The history commands now pass `--history-limit` to
the engine. pflag 1.1 no longer passes `strconv`'s error through, so a bad number is `must be an integer`, `must be a
number` or `must be true or false`. The parity harness moves the refusals bv no longer makes to accepted runs. Not
parsed, so not ruled: `--robot-include-inactive`, `--robot-history-timeout-ms`, `--brief`. Area bead of the v0.27.0
bump on `wip/vbx-987b.1-bv-027`.

## 2026-12-19 — History, orphans and causality follow bv v0.27.0 (vbx-987b.1.4)

bv v0.27.0 extracts a history artifact per bead id set (the explicit-id strategy recognises the ids it is told of),
so `Correlator.ExtractArtifact` takes the beads and the session's extraction cache is keyed by them. History,
orphans and the file/related/impact commands build their report over the scope's selected beads
(`robotView.correlationIssues`); orphans detect over the whole set from the git root with the tracker directory
excluded, narrow probable beads to the scope afterwards, honour `--robot-max-results` and carry the unscoped data
hash. `--min-confidence` and `--robot-max-results` recount the stats (bv's `recomputeHistoryStatsFiltered`), a
causality target outside the scope is "Bead not found", and a `--as-of` read applies no stored feedback. Tests in
`history_v027_test.go`; `TestHistoryFixtureMatchesBV` and `TestRenamedBeadsFileMatchesBV` pass.

## 2026-12-19 — Alerts, drift and diff match bv v0.27.0 (vbx-987b.1.7)

`--robot-alerts`, `--robot-drift` and `--robot-diff` read bv 0.27's scope (the graph a recipe selected from, only the
selection reported), drift answers in bv's envelope with `skipped_checks` and the alert filters, a baseline is saved
and compared per scope, and a diff's from side carries the revision's committer time and `to_revision`. Area bead of
the v0.27.0 bump on `wip/vbx-987b.1-bv-027`; see BUGS.md, 2026-12-19.

## 2026-12-18 — Leaving time travel recomputes the marks; a failed travel is reported at the scrubber (vbx-dma)

`returnToNow()` is now async and runs `refreshDirtyState()`, which had set the marks to unknown while travelling.
A failed `travel(to:)` sets `ProjectStore.timeTravelError`, drawn by `TimeTravelBanner`, instead of the History
view's `historyError`. Tests in `TimeTravelTests.swift`.

## 2026-12-18 — Workspaces reopen through security-scoped bookmarks; the App Store build asks for read-write (vbx-vnv)

`WorkspaceBookmarks` (VBXAppCore) makes an app-scope bookmark from the Open panel's URL and resolves it by path;
`ProjectStore` holds the started `WorkspaceAccess` for the session (replaced on open, dropped on a failed open and on
`close()`), and launch discovery and window restoration probe under the grant. The App Store entitlement is now
`files.user-selected.read-write`. ADR-031; ADR-010 and ADR-025 revisited, VBX_DESIGN §8.3 updated. Tests:
`WorkspaceBookmarksTests` (round-trip, coverage of subpaths, bound, session lifetime, discovery) and
`grantedWriteRecordsUnderAccess`. A signed sandboxed build has not been run.

## 2026-12-18 — Search keys are built once per load (vbx-2ago)

`fuzzyScore` no longer lowercases a bead's fields per evaluation. `SearchKeys` (VBXCore) holds each bead's lowercased
id, title, labels, assignee and description; `ProjectStore` builds it in the `issues` `didSet` and keeps it in
`WorkspaceScope`, so a reload rebuilds it and a workspace switch drops it. `apply`, `rank` and `count` take it; a bead
with no key is keyed on the spot, so a missing cache is slow, never wrong. Tests: key and on-the-fly results agree,
and a reload with a changed title is searchable by the new title.

## 2026-12-18 — The engine names the git directory for a single repository too (vbx-hydv)

Finishes vbx-avq. `git_watch_paths` now starts with the git directory of the repository the data source is in (the
engine's `gitDirOf`, which follows absolute and relative `gitdir:` pointers), then each member's for a workspace,
deduplicated. `ProjectStore.gitHeadPath` reads the first of them and the Swift `.git`/`gitdir:` walk is gone;
`gitRepositoryRoot` stays, as the cheap synchronous "is there a repository" test. Tests: Go
`TestSingleRepositoryNamesItsGitDirectory` and `...FollowsARelativeGitdirPointer`; vbx-avq's Swift relative-gitdir test
now passes against the engine-supplied path.

---

## 2026-12-18 — Workspace-scoped state is one value, and every loader checks the generation (vbx-2k3f)

Finishes vbx-thv. `WorkspaceScope` (VBXAppCore) holds the label, triage, repository, alert, baseline, sprint, search
result, site export and unavailable-report state; `ProjectStore` keeps one and every `open(path:)` replaces it
wholesale, success or failure, so a new field cannot be forgotten. `resetWorkspaceScopedState()` and the open failure
branch's hand-written list are gone. `fetch`, `refreshAll`, `computePhase2`, `publishTriage`, search presets, recipes,
revisions, baseline, triage feedback and the site export steps now check `isCurrent(generation)` before publishing.
Tests: `WorkspaceScopeTests` (a failed open leaves nothing; a late label-flow or triage answer is refused). History and
time travel keep their own resets.

---

## 2026-12-18 — One path for label jumps and bead links (vbx-ujyl)

Attention's pill and Labels' chips re-typed `showLabelInList` and kept the Open filter, so a label whose beads were all
closed landed on "No matching beads"; both now call it. Every hand-written `Button { store.select(id:) }` is a
`BeadLink` (VBXUI), which calls `ProjectStore.openBead(_:)`: select, then show the list. Only Alerts used to switch
surface. The flow matrix cell stays on Flow by design and still writes the two-label filter itself. Tests in
`ToolbarControlsTests`.

---

## 2026-12-18 — `--robot-graph` emits `generated_at`; parity-check compares its presence (vbx-cofd)

`graph_export` now uses the full envelope, so `generated_at` leads the payload as in bv (honouring SOURCE_DATE_EPOCH).
parity-check judges the presence of `generated_at` on the whole outputs, because stripping volatile values hid a key
missing on one side. See BUGS.md, 2026-12-18 (vbx-cofd).

## 2026-12-18 — Assembled history report cached (vbx-eolw)

Beside the extraction cache (vbx-avjt), the session now caches the assembled `HistoryReport` per artifact, the scope's
bead set, the options and the feedback file's size and mtime, and triage's converted copy (bv's type) with it, so the
JSON round trip runs once. `generated_at` is stamped on a per-call copy; id patterns are read once per call and passed
to `newCorrelator`. Entries drop with the artifact (HEAD move, refresh, reload). Test:
`TestAssembledHistoryReportIsCached`. Measured on the small test repo: repeated `file_hotspots` 225 to 194 us/call;
the saving grows with the bead count.

## 2026-12-18 — Lazy History lists and diff sheet (vbx-uek8)

The diff sheet's lines, the hotspots list and the orphans list are `LazyVStack`s, so a 10k-line diff no longer lays out
every line before drawing. `ProjectStore.linkedCommits` holds `history.allCommits`, sorted once when the history is
published instead of on every body read. Tests: a 10k-line diff lays out under 3 s; `linkedCommits` matches
`allCommits`.

## 2026-12-18 — Robot envelope keys lead, in bv's order (vbx-wlri)

`spliceKeys` (provenance.go) now writes the envelope's keys first, in the order of bv's `RobotEnvelope`
struct (`envelopeKeyOrder`), then the payload's own members in the order it encoded them, as bv's
embedded envelope does. A value the payload already carries (`generated_at` and `data_hash` on suggest
and label health, `data_hash` on the graph) keeps its bytes but moves into the envelope's slot. Still
spliced, never re-encoded. `enginePayloadIsGoSpelling` asserts the real order again, and
`envelopeKeysLeadInBVsOrder` checks `triage` and `graph_export` against the order bv v0.26.0 prints on
`Fixtures/demo`. Known gap: the graph payload has no `generated_at` of its own, which bv does.

## 2026-12-18 — Count-only query path for the sidebar (vbx-zaqk)

`IssueQuery.count(in:actionable:)` counts displayed rows without the sort; the sidebar's four filter counts use it
(a test holds it equal to `apply(...).count`). Sorts extract each element's key once instead of twice per comparison,
and the label filter no longer builds a `Set` per bead. Not done: a per-load lowercased search key for
`fuzzyScore` (needs a cache owned by the store); left for a follow-up.

## 2026-12-18 — One guarded write path for bead edits (vbx-vx1)

`setPriority` (single and multiple), `setLabel` and `setTitle` are thin calls into
`ProjectStore.performEdit(on:grouping:_:)`, which carries `canEditBeads`, the immutable-bead refusal, tracker
resolution, reporting and the reload. `BeadWriter.Edit` now owns its argument vector (`arguments(for:ifUnchangedSince:)`),
and `apply(_:to:in:ifUnchangedSince:)` is the one single-bead write, so the next editable field is a new `Edit`
case. Behaviour is unchanged except that single-bead `setPriority` now refuses a closed bead like the others
(regression test in `MultiRepoWriteTests`), and `setLabel` reports through the same path.

## 2026-12-18 — Every engine request decodes through one helper (vbx-o9e4)

`decodeInto`, `decode[T]` and `decodeRequired[T]` (decode.go) replace the ~28 inline "empty means zero
value, else Unmarshal" copies across the engine. An absent request is the zero value, a malformed one is
always a `malformed request: …` error — so `insights` no longer discards the decode error and
`recipe_resolve` / `recipe_delete` no longer call bad JSON "requires a name". Unknown keys are
**tolerated by decision**: vbx-cli and the app are separate senders and an engine a version apart from one
must keep working; the cost, a misspelt option running with its default, is documented on `decodeInto`.
Tested in `decode_test.go`.

## 2026-12-18 — One envelope helper, spliced not re-encoded (vbx-gv0u)

`withProvenance`, `withEnvelope`, `mergeTopLevel` and `overlayEnvelope` are one `Session.envelope(payload,
dataHash, scope, mode)` (provenance.go), with `envelopeProvenance`, `envelopeFull` and `envelopeOverride` for
the three rules they spelt. It appends the envelope's keys to the payload's encoded bytes instead of decoding
to a map and encoding again, so a payload's values pass through byte for byte and its keys keep their encoded
order, the envelope's following sorted. `robotEnvelope` is gone: the hand-built handlers (suggest, priority,
next, insights, capacity) take the hash from the view they already hold instead of re-reading the session
under a second lock. Parity against bv v0.26.0 matches and byte stability holds. Tests: envelope splice and
mode tests in provenance_test.go; `enginePayloadIsGoSpelling` no longer asserts a whole-object key sort.

## 2026-12-18 — Per-bead reports refetch when the workspace reloads (vbx-5ug)

The Inspector's unblocks and the history timeline's causality are keyed on `BeadReportKey`, the
bead id plus `ProjectStore.reloadStamp`, which every load and reload bumps. `UnblocksCacheTests`
asserts a reload moves the key.

## 2026-12-18 — Long engine calls no longer block the others (vbx-7it5)

`BeadsEngine` stopped serialising a session's calls. Every `vbx_call` (and `vbx_open`) runs on
`BeadsEngine.callQueue`, a concurrent dispatch queue, while the caller suspends — so a read
answers while `wait_phase2`, `compute_phase2` or the first history walk is still in Go, and no
cooperative-pool thread is parked in C. Every public method is now `async`. Only the handle's
lifecycle is exclusive: `open` holds new calls until the handle is in place, and `close` detaches
the handle at once and releases it in Go when the last call on it returns. Go side: `wait_phase2`
waits again when a reload swaps the stats under it, and `compute_phase2` no longer installs stats
for an analyzer a reload replaced. Tests: `EngineConcurrencyTests` (a held call, via a test hook,
with reads, close and open around it) and `concurrency_test.go` (every long call beside the reads,
under `go test -race`, plus deterministic reload-overtakes-Phase-2 cases).

## 2026-12-18 — One status tint, one label pill, one stat view (vbx-ek88)

`IssueStatus.tint` (`Sources/VBXUI/SharedViews.swift`) is the only status-to-colour map: the list's
`StatusChip` and the graph's nodes read it, and the graph legend is generated from
`IssueStatus.graphLegend`, so it now names review and deferred too and pinned/hooked are teal in the
graph as in the list. `LabelPills` (over `LabelPill`) draws every label in the inspector, board,
alerts and flow matrix, keyed by position so a duplicate label no longer collides. `StatView`
replaces the seven private value-over-caption helpers. Tests: `SharedViewsTests`.

---

## 2026-12-18 — The table's sort descriptors follow the store (vbx-cnv)

`BeadTable.Coordinator.applySortIndicator` now sets `NSTableView.sortDescriptors` from the store's sort
(and after a refused header sort), so the next header click starts or toggles from the right state.

## 2026-12-18 — every script answers --help from its own header (vbx-vzrc)

`release.sh`, `signing-setup.sh`, `version-bump.sh` and `package-app.sh` printed their header by fixed
line ranges, two already off by a line (they ended with `set -euo pipefail`). All now use the
self-ending `sed -n '3,/^[^#]/p'` form, and `build-app.sh`, `build-engine.sh`, `build-icon.sh` and
`version.sh` gained `-h|--help` instead of exiting 2. `scripts/test-script-help.py` (verify step
`script-help`) runs every `scripts/*.sh --help`/`-h`, asserting exit 0 and no `set -` line.

## 2026-12-18 — vbx-cli's flags declared once, in a table (vbx-q983)

`Sources/VBXCore/FlagSpecs.swift` holds a `FlagSpec(name, kind, aliases, requestKey, usage, help)` for
every value flag and switch. The parser reads it (one `split` for `--flag=value`, one parser per kind
for numbers, booleans and percents), the request builders read it through `Options.fields(_:)` (which
sends a flag under its request key), `Options.require(_:for:)` is the single "requires --flag" error,
and `--help` prints its common, scope, report, search, `--no-hooks` and `--id-pattern` lines from it
(byte-identical to before). `Options` lost its 55 stored fields for a `values` dictionary. Command
flags (`--robot-*`, `--feedback-*`, `--save-baseline`) stay in `robotCommands` and the parser's switch.
A flag's `--help` text outside those sections (the pair lines, priority) is still hand-written.
Checked by running 50 invocations through the old and new binary: same output and exit codes. Tests:
`FlagSpecsTests`; `test-parity-check.py` now reads parsed flags from the table.

## 2026-12-18 — Stable repo badge colour (vbx-d3s)

`RepoBadge` now picks its palette slot with FNV-1a over the name's UTF-8 bytes instead of the
per-process `hashValue`, so a repository keeps its colour across launches. Test pins names to indices.

## 2026-12-18 — Tree shows cyclic beads and only blocking, visible children (vbx-tit)

New `TreeOutline` holds the Tree's root and child rules: one member of each unrooted dependency
cycle becomes a marked root, and children are visible beads with a blocking dependency on the
parent. `TreeView` uses it. Tests in `TreeOutlineTests`.

## 2026-12-18 — A bare data file has no project directory (vbx-1ueu)

`projectDirOf` in `Engine/bridge/engine/alerts.go` now returns a directory only for
`<project>/.beads/<file>` (or `<root>/.bv/workspace.yaml`). Recipes, baseline, drift, search index and
sprints are unavailable with `errNoProjectDir` for any other opened file; `feedbackDir` and
`historyPlace` use the same rule. Tests: `project_dir_test.go`. See BUGS.md.

---

## 2026-12-18 — Title cell restored after a refused rename (vbx-bfk)

`BeadTable.commitText` now reports acceptance; a refused commit puts the row's title back, and
`EditableCell` is editable only around `editColumn`. Its stack uses `.fill`, so the trailing badge
stays at the cell's end now that the field is non-editable between edits. See BUGS.md.

## 2026-12-18 — Reusing the opened repository: measured, not worth it (vbx-czvu)

`Engine/bridge/objgit/bench_test.go` times one history report's eight command lines (rev-parse, three
`log`, three `show`, `cat-file`) against this 450-commit repository, opening per line (today) and
once for all. Opening alone is 0.15 ms; the report is 5.1 ms with a shared handle and 5.7 ms without
(7.6 vs 5.4 ms in a cold five-iteration run), about 10% and under a millisecond warm. The walk is the cost,
not the open, so no shared handle and no cross-report invalidation rule were added. Revisit if a
repository with large packs shows `open` above the walk.

## 2026-12-18 — Parity case: search matches a bead's external_ref (vbx-7phe)

`scripts/parity-check.py` compares `--robot-search gh-4242` and `4242` (text) and `gh-4242` (hybrid)
on `Fixtures/readiness`, where `rdy-1` is the only bead carrying that `external_ref` and the token is in
no title, description or label, so the hit comes from the external reference alone (bv 0.26 indexes it).
No fixture change, so no `ReadinessFixtureTests` count moved. Matches bv v0.26.0.

## 2026-12-18 — `--as-of` on the nine history commands (vbx-nvs7)

`vbx-cli` accepts `--as-of` on `--robot-history`, `-causality`, `-related`, `-impact-network`,
`-orphans`, `-file-beads`, `-file-hotspots`, `-file-relations` and `-impact`, and the refusal is gone.
`Engine/bridge/engine/asof.go` resolves the revision through objgit (or a date, as bv's
`rev-list --before` does), reads the beads at it as `snapshot_at` does, applies the scope to them and
hands the commit to the correlator and the orphan detector as `Revision`. The envelope names `as_of`,
`as_of_commit`, a `git` source and bv's `scope.unsupported`. The parity harness compares every
command at five revisions and three scopes. Tests: `asof_test.go`, `ModifierRuleTests`.

## 2026-12-18 — Preview server has a stop path (vbx-qfd1)

`export_preview` now serves from a per-session `http.Server` held by bundle path: a repeat preview
reuses it, `export_preview_stop` and `Session.Close` shut it down, and no signal handler is
installed. The wizard gains a Stop Preview button; resetting the wizard stops the preview. Tests:
`preview_test.go`, `ExportWizardTests`. See BUGS.md, 2026-12-18 (vbx-qfd1).

---

## 2026-12-18 — Inspector shows due date and external reference (vbx-5cy)

`InspectorView` header gains "Due <date>" and "External ref <ref>" lines. `Fixtures/readiness` rdy-1 now
carries `due_at`, a conflicting `due_date` and an `external_ref`, so a test locks in the loader's `due_at`
preference. FEATURE_PARITY.md has the row. Not done: the search parity case matching on an `external_ref`
(`scripts/parity-check.py` was held by another pass) — to be filed as a follow-up.

## 2026-12-18 — Exit 1 for a bad boolean and a bad relations threshold (vbx-a7h5)

`boolValue` and `doubleValue` now serve the `--flag=value` boolean and `--relations-threshold`, giving
bv's cobra line and exit 1; two refused parity comparisons hold it. See BUGS.md.

## 2026-12-18 — Pages repository created under the named owner (vbx-farq)

`ensureRepository` (Engine/bridge/engine/deploy.go) now creates through `/orgs/{owner}/repos` when the
owner is not the token's login, matching bv's `gh repo create owner/name`; a refusal names the owner.
Tested against a stubbed API for an organisation, the user's own login and an unknown owner.

---

## 2026-12-18 — Alerts derived from the unfiltered report (vbx-6g9)

`ProjectStore.refreshAlerts` keeps `unfilteredAlerts` beside the filtered `alerts` (one read when no
filter is set). Type/Label menus, the empty state and the announced-criticals set read it, so a
filter round trip or a failed fetch no longer repeats notifications. An empty filtered result over a
non-empty report says "No alerts match these filters". `AlertNotificationDelegate` selects the bead
of a tapped notification. Tests: `AlertFilterTests`. See BUGS.md, 2026-12-18 (vbx-6g9).

---

## 2026-12-18 — objgit honours diff.renameLimit and refuses other diff algorithms (vbx-6xk2)

The rename limit comes from the repository's `diff.renameLimit`, with git's degrade for
`--follow`'s copy search; under `diff.algorithm` other than Myers, `--numstat` is refused rather
than answered with Myers counts. ADR-027's list of differences from git updated. See BUGS.md.

---

## 2026-12-18 — Docs site has no dead links (vbx-4hmx)

`build-docs.py` now points links at unrendered Markdown (`../project_notes/X.md`) instead of a
non-existent `.html`, and `--check` fails on any relative href whose target is missing. Site
regenerated. Tests: `scripts/test-build-docs.py`.

## 2026-12-18 — Settings toggles persist (vbx-nmm)

`terminalKeysEnabled`, `skipPhase2` and `notifyOnCriticalAlerts` are written to `UserDefaults` on
change and read in `ProjectStore.init(defaults:)`, so a window's first open honours "Skip expensive
metrics" and a new window shares the stored values. The app passes `.standard`; the default `nil`
keeps tests in memory. Tests: `Settings persistence`.

---

## 2026-12-18 — Graph export waits for Phase 2 (vbx-h61l)

The one-off parity miss (no `pagerank` on the demo's `--robot-graph`) was a race in the engine,
not the harness: `graphExport` did not wait for the background Phase 2 before exporting. It now
does. Test: `TestGraphExportCarriesPageRankOnEveryNode` (fails without the fix).

---

## 2026-12-18 — Sprint banner drops its Swift-computed ahead/behind (vbx-kpri)

`Burndown.aheadBy` compared the ideal line with the remaining count in Swift and could show a
green "+0 ahead" beside the engine's `on_track: false`. bv's burndown carries no such figure, so
the stat is removed; the banner shows only the engine's verdict. `Burndown.completion` and
`LabelHealth.completion` are documented as formatting of engine counts. Test:
`bannerAgreesWithEngineVerdict`.

---

## 2026-12-18 — Relative gitdir pointers are followed (vbx-avq)

`ProjectStore.gitHeadPath` resolves a relative `gitdir:` against the `.git` file's directory, as
the engine does. Moving the walk into the engine for single repositories is not done. See BUGS.md.

---

## 2026-12-18 — Go's zero time is an absent date (vbx-fb7q)

`Issue`, `Comment` and `Dependency` decode bv's `0001-01-01T00:00:00Z` as nil, and
`updatedAtStamp` with it, so the date columns draw blank and no year-1 edit token exists. The
record still decodes. See BUGS.md.

---

## 2026-12-18 — objgit --follow starts its origin search under git's condition (vbx-ij3o)

`followDiff` now searches for a rename or copy only when the followed path's diff is exactly one
creation pair, as git's `diff_might_be_rename` does. Test:
`TestFollowDoesNotSearchWhenADirectoryBecomesTheFile`. Bug log entry added.

## 2026-12-18 — a window's scene value follows its workspace (vbx-500)

`ProjectStore.openedPath` is set by every successful `open(path:)`, and `WorkspaceWindow`
writes it into its scene value, so relaunch and Recent Workspaces see the workspace the
window actually shows. File ▸ New Window now opens a window that presents the open panel,
as its comment said, through a per-call token (`WorkspaceWindowScene`). Test:
`WorkspaceWindowSceneTests`.

---

## 2026-12-18 — BeadTable stops churning on every update (vbx-amp5)

`updateNSView` sanitises the layout once and passes it down; the header menu and the sort
indicator are rebuilt only when their inputs change; the row fingerprint is one hash; and
column widths are written to the layout once when the drag ends (`commitPendingWidths`) rather
than per resize notification. Tests: `UpdateChurnTests`.

## 2026-12-18 — objgit show and log share one TREESAME rule (vbx-jidq)

`repo.hiddenByPaths` decides when a merge prints nothing under a pathspec; `log` and `showDiff`
both call it, so `show` no longer prints a first-parent diff git would suppress. Differential
test `TestShowOfAMergeTreesameUnderAPathspecMatchesGit` runs the merge shape against real git.

---

## 2026-12-18 — revisions resolve by git's rules (vbx-rw5p)

`objgit.ResolveCommit` / `ResolveObject` replace go-git's `ResolveRevision` in objgit's
`log`, `rev-parse` and `cat-file`, and in the engine's time-travel `resolve`. A full hash is a
hash; a name that is a ref is the ref, before any abbreviated hash; an abbreviated hash needs
four characters and exactly one match; an annotated tag is the tag object for `rev-parse` and
peeled to its commit everywhere a commit is wanted. `~`/`^` suffixes still go to go-git, on the
resolved full hash; `:` and `@{` forms are refused. User-supplied revisions reach this code
through the app's time-travel field, `--as-of` and `--diff-since`; the correlator only ever passes
`HEAD`. Tests: `Engine/bridge/objgit/revision_test.go` (differential against git) and
`TestSnapshotResolvesARefBeforeAHashPrefix`.

---

## 2026-12-18 — hidden-column markers keyed by identifier, table handed over (vbx-7oq)

`HiddenColumnMarkerView.refresh()` now compares markers whole (position and run), so hiding
the column beside an already hidden one updates what the double-click restores. Runs are
keyed by column identifier, not header title, and `BeadTable` hands its table to the markers
through a `TableReference` instead of the markers searching the window. Regression test:
`Hiding a column next to a hidden one changes what the marker restores`.

## 2026-12-18 — history artifact cache is bounded (vbx-avjt)

`Session.historyArtifacts` now remembers the HEAD it was built for (`historyHead`) and is
emptied when HEAD moves, so a code-only commit no longer orphans every earlier extraction. It
holds at most `maxHistoryArtifacts` (8) entries; per-bead and causal requests empty it when
full. The key's `since` is truncated to the minute, so a relative `history_since` repeats
within a minute instead of adding an entry per call. Test: `TestHistoryCacheStaysBounded`.

## 2026-12-18 — the live release.sh test scrubs VBX_* (vbx-7q1n)

`test-packaging.py` ran the real `release.sh --tag 99.0.0` with all of `os.environ` and only
`VBX_SIGNING_CONFIG` pinned, but `package-app.sh` lets the environment supply every setting, so an
exported `VBX_DEVELOPER_ID_APP` plus notary credentials could pass preflight and cut a release.
`release_live_env` now drops every `VBX_*` variable, and the test asserts it did, on a polluted
environment and on the one actually passed.

## 2026-12-18 — Open filter matches bv's `o` (vbx-irnd)

`IssueFilter.open` keeps every status except closed and tombstone
(`IssueStatus.isActive`), as bv's `!isClosedLikeStatus` does, so blocked,
deferred, review and custom statuses no longer fall out of both Open and
Closed. The sidebar counts follow, being computed through the same query.
Test updated; FEATURE_PARITY.md notes it. The first attempt was reverted when
the gutter-mark tests' edited row sorted to the bottom of the host on CI; they
now raise a bead to P0 so the measured row stays near the top (BUGS.md).

---

## 2026-12-18 — parity-check runs its comparisons concurrently (vbx-cl0v)

`compare_workspace` now classifies every entry first (missing, vbx-only, skipped, gated) and runs the
rest in a `ThreadPoolExecutor` (`--jobs`/`-j`, default the CPU count capped at 8; `1` is the old
serial run). Results are gathered in declaration order, so the report is unchanged. Export, hook and
baseline comparisons run both binaries inside their one job, in turn, because they share an output
path on purpose; each owns its scratch directory. Timed against bv v0.26.0 over all 17 workspaces:
**43.3 s serial, 17.6 s with 8 jobs**, output byte-identical (`diff` of the two logs).
`test-parity-check.py` asserts the report order and equality at one job and at four. Fixtures stay
sequential, and the history fixtures were already built once each; overlapping fixtures is the next
step if 17 s is still too long.

---

## 2026-12-18 — parity-check's five gate loops are one runner table (vbx-7y7d)

`compare_workspace` ran the "missing / only_named / only / bv_skip" gate five times, once each for
`COMPARISONS`, `FEEDBACK_COMPARISONS`, `BASELINE_SAVE_COMPARISONS`, `EXPORT_COMPARISONS` and
`HOOK_COMPARISONS`, and the copies had drifted. It is now `gate(entry, label, only_named, bv_skip)`
plus a `Kind` row per table (`KINDS`: name, implemented, run, optional precheck). The report is
unchanged — checked byte-for-byte against the old code over every fixture. `test-parity-check.py`
now holds all five tables to a real-fixture `only`, requires `only` on the kinds that need it, and
asserts every entry runs over at least one fixture.

---

## 2026-12-18 — workspace switch resets sprint, search and site state (vbx-thv)

`open` clears the alert label filter, sprint data and selection, search results and site export on
a switch, and the failed-open branch clears the reports it left. Sprints load on open and reload;
loaders drop an answer for a workspace that has since changed. See BUGS.md.

---

## 2026-12-18 — objgit converts encoded commits to UTF-8 (vbx-b5lq)

Commits carrying an `encoding` header are re-encoded to UTF-8 for `%an`, `%ae`, `%s` and `%b`,
as git does; an unknown charset is refused. `golang.org/x/text` is now a direct dependency (it
was already acknowledged).

---

## 2026-12-18 — a failed gh lookup no longer tags a patch (vbx-kauk)

`version-bump.sh` now checks `gh pr view`'s exit status: a failure is `gh-failed`, not
`no-labels`, and fails the run under `GITHUB_ACTIONS`. `test-packaging.py` covers it with a
failing `gh` stub.

---

## 2026-12-18 — View-switcher tooltips follow the picker's list (vbx-lo3)

`ContentView.surfaceTooltips` became `surfaceTooltips(for:)`, fed `store.availableSurfaces`, so a
workspace without History no longer shifts every later tooltip onto its neighbour. See BUGS.md.

---

## 2026-12-18 — Spotlight: a domain per workspace, vanished beads removed (vbx-kbr)

`SpotlightIndexer` is one process-wide actor. Each workspace has its own domain, and an item's
identifier is the workspace plus the bead id, so two workspaces holding one id no longer
overwrite each other and one window switching workspace no longer clears another's items. A
reload deletes the identifiers that vanished (`SpotlightIndexer.plan`); a domain not yet seen
this run is cleared first. Indexing runs in a detached, chained task, off the load path. An
activation for another workspace opens that workspace's window (`SpotlightRouter`) instead of
switching the receiving one. Tests in `AutomationTests.swift`.

---

## 2026-12-18 — graph draw and hover no longer quadratic (vbx-izj)

`GraphCanvas` takes the maximum PageRank once at init instead of scanning it
inside `radius(for:)` per node, in draw and in hit-testing. `GraphView` holds
its layout key in state, refreshed when the store publishes rather than hashed
on every `body` (every pan, pinch and hover). `issuesByID` and `visibleIssues`
were already memoised in `ProjectStore`, so the canvas only copies a reference.

---

## 2026-12-18 — Markdown parses CRLF as single line breaks (vbx-h1mh)

`MarkdownParser.parse` and `looksLikeMarkdown` split lines through one helper,
`splitLines`, on `Character.isNewline`, so CRLF text is no longer double-spaced.
Tests for a CRLF list, table, fence and paragraph. See BUGS.md, 2026-12-18.

## 2026-12-18 — graph layout keyed on the visible set, centred on landing (vbx-rjp)

`GraphView` rebuilds on a hash of the visible ids and edges (`GraphLayoutKey`)
instead of counts, drops a cancelled rebuild's result, and centres the camera
through `GraphCamera` when a layout first lands and on Reset view. See BUGS.md.

---

## 2026-12-18 — the store caches its derived collections (vbx-x7b)

`issuesByID`, `beadTitles` and a dependents index are now stored when `issues` is assigned,
so `dependents(of:)`, `selectedIssue` and `select(id:)` are lookups instead of scans.
`visibleIssues` and `commitCounts` are memoised and cleared by the `didSet` of every input
(`issues`, `query`, `metrics`, `actionable`, `history`, `historyLoaded`, `repos`,
`repoFilter`, `searchMode`, `searchMinScore`, `searchResults`, `recipeIDs`). A hash-gated
no-op `reload()` no longer raises `isLoading` or reassigns `info` and `operationError`, so it
publishes nothing. `DerivedCollectionCacheTests` holds each input's invalidation and the
no-publication reload. Not done: the sidebar's four `IssueQuery.apply` count calls.

---

## 2026-12-18 — --as-of and --diff-since are refused where vbx-cli ignores them (vbx-xthd)

`--diff-since`, `--as-of` and `--revision` shared one slot, `options.revision`,
which only `--robot-snapshot` and `--robot-diff` read; every other command
answered for the present with exit 0, and `--robot-diff --diff-since A --as-of B`
diffed against B alone. The slots are now `diffSince` (`--diff-since`) and `asOf`
(`--as-of`, `--revision`), and `ModifierRules.unhonoured` names the one command
that reads each: elsewhere, or beside an export, the flag is refused
(`--as-of is not supported with --robot-triage`), replacing the hand checks in
`parseArguments`. **Chosen: refuse, not port** — `--robot-diff` with both flags is
refused for `--as-of` (porting is vbx-nvs7). Tests: `ModifierRuleTests`
(`unhonouredRefused` and three more) and a `vbx_refuses` comparison per case in
`parity-check.py`, held by `test-parity-check.py`.

---

## 2026-12-18 — editing routes to the member that owns the bead (vbx-jwag)

A multi-repository workspace was read-only for edits because the app did not know where
each member lives. The engine's `repos` report now carries each member's `path` (the
directory holding the `.beads` its records came from), `RepoInfo` decodes it, and
`ProjectStore.writeWorkspace(for:)` pins `br` to the member owning the bead by id prefix.
A label change over a selection spanning members runs once per member. A bead matching no
member, or one with no reported path, stays read-only with a reason naming it
(`trackerUnavailableReason(forBead:)`); the `updated_at` guard applies per write as before.
Tests: `MultiRepoWriteTests` (two-member fixture), `TestWorkspaceReportsEachMembersPath`.

## 2026-12-18 — scripts/verify.sh is the one verify entry point, and CI runs it (vbx-cbhs)

`scripts/verify.sh` runs the 19 checks of CLAUDE.md's verify block by name with
elapsed time and status, a summary and the failed steps' logs; `--fast`, `--only`,
`--skip`, `--linux` and `--list` select steps. The independent checks run in
parallel while the ordered build lane (engine, `swift test`, parity) runs beside
them. `.github/workflows/verify.yml` runs it on every pull request (Linux job
for `--linux`, macOS job for the whole). The live-repo `--check`s that
`test-packaging.py` repeated now run once, as their own steps, and its
`docs/html` drift test edits a scratch copy rather than the tracked page, so it
cannot race the live `build-docs.py --check`. The `markdown` package is pinned in
`scripts/lib/markdown.version`, used by `verify.sh` and `release.yml`.

## 2026-12-18 — the tracked-file credential scan runs from worktrees (vbx-evpa)

`test_no_tracked_file_carries_credentials` read only this checkout's gitignored
`scripts/signing.env`, so in a linked worktree — where every session commits — the
literal Team ID check silently did not run. It now resolves the config as
`package-app.sh`'s `default_config` does (`VBX_SIGNING_CONFIG`, then the checkout,
then the primary through `--git-common-dir`). Test:
`test_signing_config_resolves_from_a_linked_worktree`.

## 2026-12-18 — History patch rename detection gets a threshold (vbx-1lpv)

`objectStoreExtractor.patch` sets `RenameScore: 50`, so an unrelated delete plus add
reads as D and A, as git prints it. Using objgit's own `diffTrees`/`detectRenames`
instead (go-git's detector is JGit's, not git's) remains a possible refinement.

## 2026-12-18 — the Pages export graph carries history and a pinned clock (vbx-q83)

`export_site` with `interactive_graph` now does what bv 0.26's `--export-graph`
does: triage waits for Phase 2, reads the pinned clock (`robotNow()`), and is
given the git history (500 commits, bv's graph limit) — the same history is
passed to `graph.html`, which then shows `history_stats`. The history is gated
like triage's: none under `SOURCE_DATE_EPOCH`, none unless the workspace
directory itself holds `.git`. Test: `TestExportSiteGraphCarriesHistoryLikeBV`.
A byte comparison against bv's payload was not added.

## 2026-12-18 — a `.git` event that moves no `HEAD` walks nothing (vbx-s58)

The repository watch's handler, now `ProjectStore.gitDidChange()`, first asks the
engine's new `head_revisions` call — every `HEAD` the marks and the history walk
depend on, resolved, nothing else read — and returns when the list equals the one
the last refresh was built for. An index rewrite, fetch, gc or a commit in another
worktree no longer re-decodes every bead at `HEAD` nor re-walks the history. Tests:
`GitEventHeadTests` (Swift), `TestHeadRevisions*` (Go).

## 2026-12-18 — six vbx-cli numeric flags refuse a bad value, with bv's exit 1 (vbx-c7ga)

`--forecast-agents`, `--agents`, `--min-confidence`, `--suggest-confidence`,
`--robot-max-results` and `--robot-min-confidence` go through `intValue` and its
new `doubleValue` twin. Both now exit **1** with cobra's own line with no "Error:"
label (`UsageError.bare`) — bv 0.26.0's status, read by running it, not the 2
the file header had assumed; so `--graph-depth` and the other `intValue` flags
change from 2 to 1 as well. `parity-check.py` compares one refused value per
flag.

## 2026-12-18 — build-engine.sh skips an unchanged engine (vbx-c3x9)

`build-engine.sh` keys the archive on a digest of every file under
`Engine/bridge`, `go version`, the slice set, the deployment target and the
linker flag (`Engine/build/libvbxgo.stamp`). With the stamp, archive and header
all present and matching it neither relinks nor touches `BeadsEngine.swift`, so
`swift test` no longer recompiles `VBXEngine` on a docs-only change. The ABI and
deployment-target assertions and the `--check` smoke test still run every time.
`test-packaging.py` covers no change/no touch, a source change, the universal
switch and a missing header.

## 2026-12-18 — objgit treats a shallow clone's boundary as a root (vbx-pdig)

`firstParent` returns nil for a parent whose object is absent, so `log` and
`show` diff the boundary commit against the empty tree as git does. Test:
`TestShallowCloneBoundaryIsARoot`, a differential run on a `--depth 2` clone.

## 2026-12-18 — every vbx-cli flag takes `--flag=value` (vbx-k5ng)

`parseArguments` splits the inline value off every `--` argument, as bv's pflag
does, and every value flag reads it through `value(_:)`. A flag that takes no
value (commands, `--json`, `--pretty`, `--no-hooks` and the rest, named in
`isBooleanFlag`) accepts `=true`/`=false` by Go's `ParseBool`; `=false` leaves it
as if not given. `parity-check.py` compares a string, a numeric and a boolean
flag in the `=` spelling (`MODIFIER_RUNS`).

## 2026-12-18 — panic envelope returned from the C ABI (vbx-gwsb)

`vbx_open`, `vbx_call` and `vbx_probe` now run through `guarded`
(`Engine/bridge/cbridge/bridge.go`), so a recovered panic reaches Swift as an
error envelope with the stack. The triage-history, git-command and preview
goroutines recover into their result channels. First cbridge tests added.

## 2026-12-18 — objgit's log --follow survives control-character paths (vbx-nhg1)

`followDiff` now lists the parent tree with one recursive walk over
`Tree.Entries` (`unchangedSides`), replacing `Tree.Files()` and `gitlinks`:
no path validation, no blob read per file, one pass instead of two. Test:
`TestFollowSurvivesControlCharacterPaths`.

## 2026-12-18 — engine payloads pass through unre-serialised (vbx-kp8c)

The Swift side no longer decodes and re-encodes the engine's `data`:
`EngineEnvelope` (new, `Sources/VBXEngine/EngineEnvelope.swift`) slices it out
of the envelope verbatim, replacing `AnyCodable`/`JSONValueBox`. vbx-cli prints
those bytes, and its TOON path sends them through `BeadsEngine.toon`, the
engine's `toon` method now taking `output_format` to restamp in place;
`RobotEnvelope` is gone. `parity-check.py` gained a byte-stability check
(`BYTE_STABLE_COMMANDS`, run twice each, JSON and TOON). `--pretty` still
reformats through Foundation, sorted.

## 2026-12-18 — a hand edit of the query ends the recipe; reload re-applies it (vbx-53i)

`ProjectStore.query` clears an active recipe in its `didSet` when the filter,
labels, assignees or sort change (search still narrows within it), so the
sidebar, terminal keys, header sort and "show in list" buttons need no recipe
handling. `reload()` re-runs the active recipe through the engine. Tests:
`RecipeHandEditTests.swift`, one per scenario in the bead.

## 2026-12-18 — beads.db related-table read failures are reported (vbx-ak4z)

The SQLite loader counts a failed label, dependency or comment read as a read
error with a warning, so the load is incomplete rather than empty. It also takes
bv's dependency type column, `COALESCE(priority, 3)`, inline `labels` and the
compaction columns. A table that is absent stays silent, as in bv.

## 2026-12-18 — search and history walks coalesce instead of dropping calls (vbx-pvb)

`ProjectStore.runEngineSearch` and `loadHistory` rerun when called mid-flight;
`isUsingEngineSearch` needs `searchResults.query` to match the text. Tests in
`CoalescedRerunTests.swift` use the `searchOverride` / `historyOverride` seams.

## 2026-12-18 — every drawn input is in BeadTable's row fingerprint (vbx-x7e)

The fingerprint is now one `Hashable` `RowFingerprint` (the whole `IssueRow`,
the uncommitted mark, the edit refusal, the title accessories and a
`drawnContext` carrying the store-side inputs), not a joined string of five
fields. Tests: `RowFingerprintTests`, one case per input.

## 2026-12-18 — ignore bv's state under every fixture (vbx-akjv)

`.gitignore` now ignores `**/.bv/semantic/` and `**/.bv/baseline.json`, so the
gate leaves `git status` clean; `Fixture.copy` already drops the same two paths.
Test: `FixtureStateIgnoreTests` in `scripts/test-hooks.py`.

## 2026-12-18 — terminal keys scoped to their own window (vbx-8xw)

`TerminalKeyCatcher`'s coordinator now keeps its view and handles a key only
when `event.window` is the view's window (`TerminalKeyCatcher.owns`), as
`GraphScrollCatcher` already did. Before, with two workspaces open, another
window's monitor could apply `j`, `b` or `o` to its own store and swallow the
key. Regression test: `TerminalKeyWindowTests`.

## 2026-12-18 — search no longer matches every bead by description (vbx-00vx)

`IssueQuery.fuzzyScore` matches the description by substring only; the doc
comment now says which fields are indexed. `SearchTests.plainSearchIsLocal`
queried `loader`, which had matched the demo's open beads only through
description subsequences; it now queries `kanban`.

## 2026-12-18 — a reload walks history again (vbx-orf)

`reload()` marked history unloaded and nothing restarted the walk, so after any
edit the commit-count column emptied and the History view showed "not loaded"
until the next commit. It now starts the walk in the background; stale comment
corrected. Test: `reloadRestartsTheWalk` in `HistoryViewTests`.

## 2026-12-18 — parity-check compares nested paths again (vbx-9z25)

`scripts/parity-check.py` scopes `path`, `source`, `version` and the other
path/build-identity volatile keys to the top level, so file paths in correlated
commits and orphan windows are compared. All 17 workspaces still match against
bv 0.26.0.

## 2026-12-18 — release-notes.py normalises the origin URL (vbx-b90a)

`repo_url()` now goes through `normalise_remote`, which strips a user name and
`.git` and maps ssh forms to https, so `--check` passes on credential-pinned
clones. Test in `scripts/test-packaging.py`.

---

## 2026-12-18 — br runs off the main actor, with both pipes drained and a timeout (vbx-b11)

`BeadWriter.run` is `nonisolated`: it drains stdout and stderr concurrently,
waits through `terminationHandler`, and terminates a child after 60 s with a
`WriteError.timedOut` the user sees; cancelling the task stops the child too.
Three tests cover a child writing 300 KB to stderr, one that never exits, and
cancellation. The unrelated Keychain round-trip test fails in this sandbox.

## 2026-12-18 — release-notes.py reads only tags merged into HEAD (vbx-kgpj)

`releases()` lists `refs/tags/<semver>` with one
`git for-each-ref --merged HEAD`, message included, instead of `git tag -l`
plus a `git tag -l <tag>` per release; `main` renders once rather than twice
for `--check`. A tag CI cut on another branch no longer makes a feature branch's
`docs/RELEASES.md` look stale. See BUGS.md, 2026-12-18.

---

## 2026-12-18 — Parity fails when bv errors or its subtree is missing (vbx-7vuc)

`parity-check.py` counted a bv that exited non-zero, or answered without the
`bv_path` subtree, as a skip, so a bv upgrade that renamed a flag or moved a
report left the run green. Both are now differences. The roughly 6,400 routine
"compared over X only" skips print as one count per workspace unless
`--verbose`. `test-parity-check.py` runs `compare_workspace` against fake
binaries for both cases.

## 2026-12-18 — br 0.7.5+ sync conflicts are shown, never retried (vbx-be9)

`BeadWriter` recognises `br`'s exit 6 `SYNC_CONFLICT` refusal by its code: it
shows br's message and hint, adds that nothing was written, and never re-sends
the write — the 0.7.4 "recovery in progress" retry now excludes it. The
envelopes were measured against br 0.7.6, where a write after a stock SQLite
reader no longer fails at all; `test-packaging.py` probes the real `br` for
both so the next br change fails loudly. See BUGS.md, 2026-12-18.

---

## 2026-12-18 — beads.db is read through its WAL (vbx-i76)

The SQLite reader dropped `immutable=1` for bv 0.26's read-only, WAL-aware
DSN, so a commit `br` has not checkpointed is visible, and reads every table
in one transaction. When that read fails it falls back to the immutable read
with a warning. Measured against `br` 0.7.6 first: no failed write and no
`.br_recovery` run after a WAL-aware read. See ADR-030 and BUGS.md,
2026-12-18.

---

## 2026-12-18 — Operation failures stop showing as "Could not open workspace" (vbx-ajn)

`ProjectStore.operationError` is a separate channel for failures of an
operation on an open workspace (refused or failed writes, recipe and baseline
saves, Phase 2, a failed reload). `ContentView` draws it as a dismissible
`OperationErrorBanner` over the list; a successful `reload()` and opening a
workspace clear it. `loadError` is now written only by an open that failed.

## 2026-12-18 — Correlation follows bv 0.26 (vbx-tgb)

`historyPlace` now falls back as bv 0.26's `resolveCorrelationBeadsPath` does:
with no JSONL in the working tree but a `beads.db` or `metadata.json`, the
history walks `jsonl_export` or `issues.jsonl`, as git recorded it. The
parity harness gained `history (beads.db only)`, run against bv 0.26.0 over
every history command. `--as-of` is not ported to the correlator: vbx-cli
refuses it with the nine history commands (as it does with an export) instead
of answering for the present. Porting it needs the historical source
authority and objgit's revision-bearing `log` shapes, proven against git.

---

## 2026-12-18 — Bead link cursors work again on macOS 27 (vbx-20f)

macOS 27 no longer backs selectable SwiftUI text with an `NSTextField`, so
`BeadLinkCursors` found no field and linked bead ids lost their pointing-hand
cursor and their tooltip. The overlay now lays out the string its `Text`
renders, and needs nothing private. Each linked `Text` carries its own overlay,
and `MarkdownText.font` is a `Font.TextStyle`, so AppKit can resolve the same
font as SwiftUI. The cursor tests now assert on the hosted overlay's rects, and
a new test checks that the overlay's line wrapping agrees with SwiftUI's. See
BUGS.md, 2026-12-18.

---

## 2026-12-18 — The app pins br to the workspace it shows (vbx-m0d)

`BeadWriter.childEnvironment` pins `BEADS_DB` beside the shown export and
drops `BEADS_DIR`; `ProjectStore.trackerUnavailableReason` disables editing for
a data file or a multi-repository workspace. See BUGS.md.

## 2026-12-18 — The title column draws its badges again (vbx-l1j)

`EditableCell` now carries a leading and a trailing accessory either side of
its field, filled by `BeadTable.accessories`. `IssueListView.titleAccessories`
supplies the comparison badge, repository badge, deferred moon and actionable
bolt, and their state is in the row fingerprint. `TitleAccessoriesTests`
renders a real `BeadTable`.

## 2026-12-18 — The logo and app icon are Loop, in the Q-Jam style

Five logo concepts were drawn in Q-Jam's Orbit style and kept in
`media/logos/`, each with a mark, light and dark lockups and a macOS icon,
all written by `media/logos/generate.py`. Loop was chosen (ADR-029), with its
lockup's ring moved onto the lettering's midline. `scripts/make-icon.py` now
draws Loop, snow and teal on Q-Jam ink; `build-icon.sh` rebuilt
`Resources/vbx.icns` and `docs/images/vbx-icon.png`, and `AppIconTests`
passes on the new artwork.

---

## 2026-12-18 — The document index is checked, and main refuses shared-tree commits

Two pieces of qjam/project-template's tooling, adapted to vbx.
`scripts/check_docs_index.py` holds `CLAUDE.md`'s document index to `docs/`
and `DECISIONS.md`. The vbx-specific parts are named constants at the top of
the file: the index file, its `Document` header, `## ADR-0xx —` headings,
table-form `| **Status** |` lines, no index table in DECISIONS.md, and a status
vocabulary of Proposed, Accepted, Built, Living, Generated and Superseded. Its
first run found that `docs/README.md` had no row and that `VBX_DESIGN.md`'s
status said "Implemented" where the index said "Built". Both are fixed.
`scripts/git-hooks/pre-commit`, installed by `scripts/install-hooks.sh`,
refuses a commit on `main` in the primary checkout. `version-bump.sh`'s
release-notes commit is the one deliberate exception and passes
`VBX_ALLOW_MAIN_COMMIT=1`. Tests: `test_check_docs_index.py` (the template's
cases, plus vbx's shapes) and `test-hooks.py`.

---

## 2026-12-18 — Packaging dry runs are scanned for secret shapes

vbx's redaction masks the values it knows: the Team ID, certificate names and the
profile path. It did not catch a secret by its shape. vbx now has
qjam/project-template's secret-leak check, `scripts/check-secret-leak.sh` with
`scripts/lib/secret_leak.py` and `scripts/lib/shell.py`. It finds PEM private
keys, bearer tokens, JWTs, passwords in URLs, unmasked `password=`-style fields,
long cookies and `vbx-canary-` values, and it never prints the secret itself.
`test-packaging.py` runs every `--sign`, `--dmg` and `--app-store` dry run's
output through it, which covers the notary key and app-specific password if a
change ever echoes them. The template's unit tests are ported as
`scripts/test-secret-leak.py`, without the npm gate class, which has no
counterpart here.

---

## 2026-12-18 — Markdown is linted, with the template's markdownlint step

vbx linted no Markdown. It now has qjam/project-template's step, applied
unchanged apart from the `VBX_` prefix: `.markdownlint-cli2.jsonc`,
`scripts/markdownlint.sh`, `scripts/lib/lint_summary.py` (which fails a run that
linted no file) and the pinned `markdownlint-cli2.version`. The two generated
files, `Resources/ACKNOWLEDGEMENTS.md` (third-party licence texts quoted
verbatim) and `docs/RELEASES.md` (PR titles as written), are skipped. The first
run found 24 issues in the hand-written docs and fixed them: mostly unlabelled
code fences, plus an ADR-015 link whose anchor had gone stale when the heading
was renamed. `scripts/test-markdownlint.py` covers the summary's verdicts and the
config's ignores. Both run in the verify block.

---

## 2026-11-13 — The engine runs on bv v0.26.0 (vbx-xhh, vbx-rst, vbx-hj1, vbx-e9j)

`go.mod` now pins beads_viewer v0.26.0. The vendored correlation package is
regenerated (all seven substitutions apply) and the notices are rebuilt. Three
ports followed bv:

- **vbx-rst, the `beads.db` loader.** It orders `updated_at DESC, id`, orders
  comments by `created_at, id`, and reads `due_date` where there is no
  `due_at`. ADR-024's declared differences stopped firing because bv fixed its
  lossy read, so they are deleted and `DECLARED_DIFFERENCES` is empty.
- **vbx-hj1, `--robot-diff`.** Both sides are scoped alike. The revision's
  beads go through the same `scopeSelection` as the current ones, with the
  revision's readiness, and `from_data_hash` hashes the scoped side.
- **vbx-e9j, `--robot-drift`.** The fresh analyzer carries the source's
  readiness and the scope's candidates, so a label's neighbours no longer
  count as actionable.

`parity-check.py` against bv 0.26.0 covers 16 workspaces with 0 differing
commands and nothing declared. Go regression tests were added for each port,
and each one fails without its fix. The port comments are restamped where bv's
code is byte-identical between the two versions. The correlation handlers
(vbx-tgb), the Pages graph (vbx-q83) and the due-date/external-ref Inspector
(vbx-5cy) are follow-ups. semver:minor.

## 2026-11-13 — Surveyed bv v0.26.0 and br v0.7.6; filed the adjustments

bv v0.26.0 (2026-11-02) and br v0.7.6 (2026-10-15) are out. A trial bump of
the engine to bv v0.26.0 builds and passes `go test`, and the vendored
correlation package regenerates with every substitution applied. Run against
the real bv 0.26.0 binary, `parity-check.py` then reports 41 differing
commands. Filed:

- the bump itself (vbx-xhh), with three children that must land with it:
  - beads.db row order and ADR-024's now-stale declarations (vbx-rst);
  - scoped `--robot-diff` (vbx-hj1);
  - scoped `--robot-drift` (vbx-e9j);
- three follow-ups:
  - correlation on beads.db-only workspaces and `--as-of` (vbx-tgb);
  - history in the Pages graph (vbx-q83);
  - due date and external ref in the Inspector (vbx-5cy);
- br 0.7.5+ failure handling in `BeadWriter` (vbx-be9);
- the `immutable=1` reader missing WAL commits (vbx-i76).

vbx-vsv's notes now record that bv 0.26 fixed the SQLite fallback and that
two of its upstream issues remain. Also fixed `beads-check.py` for br 0.7.5's
export, which no longer carries `source_repo_path` (BUGS.md, 2026-11-13).
semver:patch.

## 2026-10-03 — A workspace offers no time travel, and says why (vbx-bcq)

Decided in ADR-028. A multi-repository workspace has no single history, so the
engine refuses `revisions`, `diff` and `snapshot_at` for any revision but
`HEAD`. Before, it read the root repository's `.bv/workspace.yaml` as the beads
and badged every bead new. `HEAD` keeps vbx-d1c's per-member snapshot. In the
app, `timeTravelUnavailableReason` guards the scrubber before the call, so this
is not shown as a failure, and the scrubber says why. Opening another workspace
now clears the revisions and any comparison in progress. `vbx-cli` refuses
`--diff-since`/`--as-of` under `--workspace`, a deliberate divergence from bv's
root-repository view. Go and store regression tests added. semver:patch.

## 2026-10-02 — Hybrid search is compared with bv in full (vbx-rgw)

Hybrid recency was the engine's own wall-clock read (`NewHybridScorer`), not
an unpinnable term in bv: bv 0.25.2 scores with
`NewHybridScorerAt(..., robotNow())` and echoes `ranking_time`. vbx now does
the same, so `SOURCE_DATE_EPOCH` pins hybrid search too; the app, with no
epoch set, still uses the wall clock. `parity-check.py` gains 13 hybrid
`--robot-search` runs (demo and `Fixtures/search`: the buried exact id and its
control, an absent id, a threshold, every non-default preset, a label scope),
comparing results, component scores, preset, weights and `ranking_time` — all
match, nothing declared. Go regression test and harness tests added.
semver:patch. Parity: 0 differing commands before and after.

## 2026-10-02 — A workspace session reports the workspace kind (vbx-j7r)

Swift's `SourceKind` gains a `workspace` case and becomes an open enum
(`unknown(String)`), so a multi-repository session no longer decodes as JSONL:
the status bar badge reads **Workspace**, and the window and the export
wizard's default title name the workspace root rather than `.bv`. bv's
`jsonl_local` decodes to `.jsonl` alongside the engine's `jsonl`. Decode tests
for every kind and an unknown one, and a store test over
`Fixtures/dropped-workspace`. semver:patch. Parity: unchanged (Swift model
only), 0 differing commands before and after.

## 2026-10-02 — A min-score threshold in the app's search scope bar (vbx-c1j)

The scope bar gains a **Min score** menu in hybrid mode: off by default (no
`min_score` sent, so search is unchanged), or 0.10–0.90 in steps of 0.10.
`BeadsEngine.search` takes `minScore` and sends bv's `min_score` through the
same engine call vbx-52c gave `vbx-cli`; `SearchResults` decodes the echo.
Hidden in text mode, which is `IssueQuery`'s fuzzy ranking and has no
similarity to compare. Per window, like the mode and preset beside it — none of
the scope bar's settings outlive the window. A threshold that excludes every
hit now shows an empty list titled "No results above 0.40" instead of falling
back to the fuzzy ranking, which would have shown the beads it excluded; a
failed search still goes through the shared unavailable report. Store tests
over `Fixtures/search`, a snapshot of the control and of the empty state. The
last open child of epic vbx-htg. semver:minor. Parity: unchanged (app only).

## 2026-10-02 — vbx-cli spells a symlinked working directory as bv does (vbx-9g1)

Without `--path`, vbx-cli now lets the engine resolve the working directory
with Go's `os.Getwd`, which keeps `$PWD`'s spelling of a symlinked directory,
instead of passing `getcwd()`'s resolved path. `source_path`, `load_stats` and
the workspace discovery notice now read `/var/…` where bv's do, not
`/private/var/…`. The parity harness sets `PWD` per subprocess — its stale `PWD`
is why it never saw this — and compares the dropped fixtures through a symlink.
A bug fix, so semver:patch. Parity: 0 differing commands before and after;
two more fixtures (15 comparisons) are compared. Details in BUGS.md.

## 2026-10-02 — vbx-cli --robot-metrics honours --label and --recipe (vbx-h48)

bv 0.25.2's `--robot-metrics` envelope names the global scope and hashes it
into `scope_hash`. vbx-cli ignored both flags, so it answered unscoped and its
envelope named no scope. The engine's `metrics` method now takes the scope
request and answers over the scoped view. The envelope matches bv's, and the
GraphStats are the subgraph's: 13 nodes under `engine`, none under an unknown
label. The app's call sends no scope, so it is unaffected. A recipe that does
not resolve is refused, as bv refuses it. FEATURE_PARITY §9 and ADR-023 record
the payload decision. The CLI's output changes, so semver:minor. Parity: 0
differing commands before and after; the harness compares 11 more metrics runs
(two labels, seven recipe scopes, two unresolved recipes).

## 2026-10-02 — vbx-cli takes bv's spellings for search, suggest and graph modifiers (vbx-pfy)

`--limit`, `--depth`, `--root` and suggest's `--id` are now bv's
`--search-limit`, `--graph-depth`, `--graph-root` and `--suggest-bead`, each
under bv's modifier rule; `--graph-root` also roots `--robot-triage` and
`--robot-next`, as in bv. `--graph-format` is held to json, dot and mermaid by
bv's enum rule (`EnumRules`), with bv's "did you mean". The unread
`--threshold` is gone. A user-visible CLI rename, so semver:minor. Parity: 0
differing commands before and after; the harness compares 12 more refusals and
10 more accepted runs. Details in BUGS.md.

## 2026-10-02 — vbx-cli refuses a modifier without the command it modifies, as bv does (vbx-uao)

`--history-limit` beside `--robot-orphans`, `--network-depth` beside triage and
every other misplaced modifier now fail with bv's message and exit 1, from one
table of bv's rules (`ModifierRules`) that also prints `--help`. Priority and
suggest take bv's spellings (`--robot-by-label`, `--robot-min-confidence`,
`--suggest-confidence`, …). The harness compares 40 refusals and 5 more accepted
pairings, and checks the table against bv's source. Parity: 0 differing
commands before and after. Details in BUGS.md.

## 2026-10-02 — The Swift suite is green again: the empty-commit orphan test counts what bv counts (vbx-n86)

The test vbx-lh0 added expected 4 orphan-report commits; bv and the engine both
count 3, because the history fixture's root commit is beads-only. It passed in PR #131's
worktree only because a stray `.bv/semantic` index in `Fixtures/demo`
was committed into that root. `Fixture.copy` now drops bv's local state as it
already dropped `br`'s, the test asserts 3 and the empty commit's presence, and
`historyStore` fails on a git step that fails. No engine or app change. Details
in BUGS.md.

## 2026-10-02 — Every report the engine fails to build shows as unavailable, never empty (vbx-twy)

vbx-lh0 fixed the Orphans tab; the same `(try? …) ?? .empty` swallowed a
failure for 21 other reports the app displays. All of them now go through
`ProjectStore.fetch`, which records the failure under an `EngineReport` in
`unavailable`; panes show "<Report> unavailable" with the reason and Try
Again, panels and sidebar sections a compact form, counts a dash. Covered:
hotspots, correlation feedback, label health, flow and attention,
repositories, triage and its feedback, alerts, baseline, search presets,
hybrid search, sprints, capacity, recipes, revisions, causal chain, file
lookup, diff, unblocks, Cloudflare instructions. `orphansError` is gone.
Tests inject a failure per report and snapshot each drawn one against its
empty state. Parity: 0 differing commands before and after (the CLI is
untouched). Details in BUGS.md.

## 2026-10-02 — Orphans work on every history, and a failure shows as one (vbx-lh0)

`vbx-cli --robot-orphans` failed on this repository, and the app's Orphans tab
was silently empty. The detector asks for a commit's files with `git show
--name-status` when the walk lists none, and `objgit` refused that. It now
answers `show --name-status` and `show --numstat` under an empty format, merges
included (combined name-status, first-parent numstat), byte for byte against
real git. The store publishes an orphan failure as `orphansError`, and the
tab shows "Orphans unavailable" with the reason rather than an empty list.

The correlator's other git command lines were audited against `objgit`'s
set. The ones it refuses are on paths vbx never calls.
`TestThisRepositoryMatchesBV` runs the correlator over this repository's
whole history with every call checked against git, and it fails on a command
line outside the set. On this repository vbx-cli's orphan report now equals
bv 0.25.2's: 147 orphans of 212 commits, the same candidates. Parity: 0
differing commands before and after (533 matched, 24 declared). The `history`
fixture gains a vendor-only commit, so its orphan runs reach the fallback.
Details in BUGS.md.

## 2026-10-02 — A commit naming a br-minted id links to it, in vbx-cli and the app (vbx-znj)

bv's explicit-id patterns need a numeric suffix, so since vbx-k7j a commit
that named `vbx-8ou` without touching its record was linked nowhere. bv's
remedy is `--id-pattern`, which `vbx-cli` now takes. It is repeatable, takes
`--id-pattern=REGEX` too, and is compiled by Go. A pattern that does not
compile prints bv's line and exits 2 before anything is read. The patterns
are an open option. bv's `SetCustomIDPatterns` is a package global, so the
engine sets it per use under a lock and restores it. It covers the
correlator's construction and the orphan detector's scoring. The extraction
cache is keyed by the patterns. The app opens every workspace with
`IDPatternsFromPrefix`, which registers `br`'s id shape for
`.beads/config.yaml`'s `issue_prefix` or each workspace member's prefix.
That is a deliberate app-side default bv does not have (ADR-027).

bv's own disk cache ignores the patterns, so a run with `--id-pattern` can
be answered from one without; parity runs with a pattern set `BV_NO_CACHE=1`.
Parity: 0 differing commands before and after; the `history` fixture gains
`hist-q7x` and a commit naming it, and 16 compared runs (history, orphans,
causality, related and file-beads under one and two patterns, and two
refused patterns). On this repository's 200-commit history the pattern adds
157 links, identical to bv's. Tests: `idpatterns_test.go` (bv's patterns
miss the id, `--id-pattern` and the prefix default link it, bv's error text,
no leak between concurrent sessions, a prefix edit reaches the next report),
`BRIDHistoryTests` (the app links it through `ProjectStore`; `vbx-cli`'s
engine option), and the fixture checks in `test-parity-check.py`.

## 2026-10-02 — The nine history commands are bv's correlator, and answer over --label and --recipe (vbx-k7j)

`vbx-cli`'s history, causality, related, impact-network, orphans, file-beads,
file-hotspots, file-relations and impact matched no bv 0.25.2 output. Their
reports came from ADR-006's go-git port of an older correlator. They now run
bv's own `pkg/correlation`, which `scripts/vendor-correlation.py` copies into
`Engine/bridge/correlation` with its git calls rerouted. A new package,
`objgit`, answers each git command line in-process from the object store with
git's own bytes. That needed git's rename detection (diffcore-rename and
-delta) and xdiff's line counts ported. A minimal diff counted 278 lines on a
commit where git counts 361. The handlers are bv's, ported, and route
through `Session.view`. The extraction is cached per session, keyed by HEAD,
and the cheap assembly runs per scope. `vbx-cli` gains bv's modifiers
(`--history-limit`, `--history-since`, `--network-depth`, `--related-*`,
`--orphans-min-score`, `--file-beads-limit`, `--hotspots-limit`,
`--relations-*`), and the nine are `scoped`. ADR-027 records the design and
supersedes ADR-006's port.

Triage's staleness now counts every strategy's commits, as bv 0.25.2's does
(BUGS.md). The app's History view shows bv's report. That brings methods,
before and after states, temporal links, confirm pinning at 1.0, bv's orphan
detector at score 30, and bv's id patterns, so a `br` id named in a message
without a numeric suffix is no longer linked. `vbx-cli --bead-history`
remains unsupported; `--robot-history --id` is the spelling.

Parity: 0 differing commands before and after. The `history` fixture gains
75 compared runs: each command unscoped with its modifiers, each under the
five history scopes, and bv's "not found" errors. On this repository's own
history, `--robot-history` equals bv's apart from ADR-024's source keys.
Tests: `objgit_test.go` compares every supported command line with real git,
including 120 random line diffs. `correlation/vbx_differential_test.go`
compares reports, orphans and causality with bv's own package spawning git,
and checks every git call as it is made. `vbx_noexec_test.go` guards against
anything that starts a process. The engine's history and triage tests,
`HistoryViewTests` (a new `Fixture.historyStore()` with linked commits), and
`EngineTests`.

## 2026-10-02 — A saved baseline records the workspace's commit, without running git (vbx-6s8)

`baseline_save` used bv's `baseline.New`, which runs `git` three times in the
process's working directory. The app may not spawn processes, and the
directory is not the workspace, so the baseline recorded the wrong commit or
none. The engine now builds bv's `baseline.Baseline` itself
(`newWorkspaceBaseline`) and reads the commit, subject and branch from the
workspace's object store with go-git (`workspaceGitInfo`). The save response
now carries `commit_message` too, which the app's `BaselineInfo` already
decoded. `vbx-cli --save-baseline DESC` exposes the save with bv's prose. It
refuses `--label` and `--recipe`, which bv's honours. The parity harness gains
`history (vbx baseline)`, where bv's drift check reads a baseline vbx saved,
and a `save-baseline` comparison inside the history repository, covering the
summary and the whole file. The run went from 0 to 0 differing commands, with 7
more matched: 6 drift runs and the save. Tests: `baseline_git_test.go`,
`AlertsTests`, `test-parity-check.py`.

## 2026-10-02 — Diff, drift and forecast answer over --label and --recipe, in bv's shapes (vbx-9gl)

`vbx-cli --robot-diff`, `--robot-drift` and `--robot-forecast` used to refuse
`--label` and `--recipe` (exit 2). They now answer over bv 0.25.2's scope,
through `Session.view`. The diff compares the whole revision with the
scope's beads, with tombstones dropped on both sides. Drift is bv's
`--check-drift --robot-drift`: a fresh analysis of the scope against the
saved baseline, no envelope, and the verdict as the exit code. The forecast
is bv's `ForecastOutput`, a new `forecast` engine method that takes `all` or
an id, `--forecast-label`, `--forecast-sprint` and `--forecast-agents`. The
app's single-bead `eta` is unchanged. The parity harness gains a `history`
fixture, a git repository with deterministic commits built at run time,
and a drift baseline bv saves into it. It also gains an `exits` comparison
for drift's exit code. The run went from 0 to 0 differing commands, with 37
more comparisons matched: diff 12, drift 8 (two of them refusals without a
baseline), forecast 17. The nine history correlation commands still refuse
the scope. Their unscoped output does not match bv 0.25.2's correlator,
which vbx-k7j tracks. Filed vbx-6s8: `baseline_save` runs `git` in the
process's working directory. Tests: `forecast_diff_drift_test.go`,
`test-parity-check.py`.

## 2026-10-02 — Triage, next and priority read feedback from the working directory, as bv's do (vbx-15s)

bv 0.25.2 reads `feedback.json` for triage, next and priority from the
working directory's `.beads`, whichever graph it answers over. From a folder
below a workspace root, `vbx-cli` read the root's file instead. It reported
that file's block and applied its weights where bv reports nothing. Robot
commands now open the engine with `OpenConfig.FeedbackFromPath`, which
resolves the directory as bv does. The app keeps the root's file, the one it
writes verdicts to, so Accept / Not now still shows its effect. The ADR-026
addendum records that split. The parity `discovery` fixture's root now
carries `Fixtures/feedback`'s verdicts, and `--robot-priority` joins its
comparisons. With the fixture change and before the fix, the run had 6
differing commands. After the fix it has 0, with 5 more comparisons matched.
Tests: `feedback_path_test.go`, `EngineTests.swift`.

## 2026-10-02 — The feedback flags answer before workspace discovery, as bv's do (vbx-v1t)

bv 0.25.2 answers `--feedback-accept`, `--feedback-ignore`, `--feedback-show`
and `--feedback-reset` before it discovers a `.bv/workspace.yaml` or reads
`--workspace`. They work over the working directory's own `.beads`. `vbx-cli`
answered them over the discovered workspace. The four now open the engine
with `OpenConfig.FeedbackCommand`, which loads the path as one repository and
resolves `feedback.json` as bv does. A failed load fails only a verdict, in
bv's words. A verdict also reads the feedback file before it looks up the
bead, as bv does. ADR-026 records the rule and flags it as a likely bv bug,
followed here for parity. Parity gains two feedback sequences that run on a
copy of the whole workspace, `dropped (workspace)` and `discovery`, and they
compare every `feedback.json` left in it. The run went from 0 to 0 differing
commands, and both new sequences match. Filed vbx-15s: from a folder below a
workspace root, triage's `feedback` block differs the same way. Tests:
`feedback_command_test.go`, `EngineTests.swift`, `test-parity-check.py`.

## 2026-10-02 — Triage, plan, alerts and metrics carry the robot envelope (vbx-6su)

bv 0.25.2 wraps `--robot-triage`, `--robot-plan`, `--robot-alerts` and
`--robot-metrics` in its robot envelope (`ctx.Envelope()` in
`cmd/bv/robot_registry.go`): `generated_at`, `data_hash`, `output_format`,
`source_path`, `source_kind`, `scope_hash`, `scope` under a label or recipe,
and `load_stats` when a record was dropped. vbx returned the four as bare
payloads, so none of those keys reached them. Each now goes through
`withEnvelope` with the view's unscoped data hash and scope, so the envelope
sits at the payload's top level beside the fields the app decodes. The Swift
models need no change, and `envelopedPayloadsStillDecode` decodes all four
through the app's own calls. `parity-check.py` lifts the envelope keys for
triage and plan, which bv nests under `triage` and `plan`. Alerts compare
`alerts`, `summary` and the envelope. Metrics, whose bv payload is runtime
timings, compare the envelope alone. On the two `beads.db` fixtures,
`data_hash` and `scope_hash` join ADR-024's declared differences. Parity has 0
differing commands before and after. `--robot-metrics`, which was listed as
vbx-only, is now compared and matches on six fixtures. On the two `beads.db`
fixtures the four now report declared differences instead of matching. Filed vbx-h48, which covers `--robot-metrics`
ignoring `--label`. Tests: `provenance_test.go`, `loadstats_test.go`,
`EngineTests.swift`, `test-parity-check.py`.

## 2026-10-02 — `vbx-cli` prints the loader's warnings where bv does (vbx-1l6)

bv 0.25.2 prints the loader's warnings to stderr whenever it loads issues
outside robot mode. That means `--export`, `--export-md`, `--feedback-accept`
and `--feedback-ignore`. `--feedback-show` and `--feedback-reset` answer
before loading, and robot mode keeps stderr clean. `vbx-cli` now prints the
same lines from one place, `printLoadWarnings`, and the engine reports them as
`info.load_stderr` (`loadstderr.go`). A single repository prints its
discovery and JSONL parse warnings, uncapped; a `beads.db` prints nothing. A
workspace prints the discovery notice, each member's warnings, and the
failed-members summary. Parity no longer skips the feedback runs over the
`dropped` fixtures; it adds a feedback verdict that lands there, plus
`--export`, `--export-md` and an unmatched `--label` export over all three
`dropped` fixtures. Result: 0 differing commands before and after, and 17
more matches (dropped 18 → 25, `beads.db` 10 → 17, workspace 4 → 7). See
BUGS.md. Tests: `loadstderr_test.go`, `loadStderrCrossesTheBridge`,
`test-parity-check.py`.

## 2026-10-02 — Workspace discovery follows bv's `.beads`-first precedence, and `vbx-cli` gains `--workspace` (vbx-1y5)

The engine's `discoverWorkspaceConfig` ports bv 0.25.2's rule: a reachable
`.beads` wins, and a `.bv/workspace.yaml` found upward applies only without
one. `vbx-cli --workspace FILE` (`OpenConfig.Workspace`) loads a configuration
as given. `Probe` uses the same rule, and also offers a chosen workspace YAML
when it parses. The app follows the same rule, so a folder that holds both
now opens as its own repository. ADR-026 records this. Parity: the
`dropped (workspace)` claim gate now runs by discovery and again with
`--workspace`, from a copy outside this checkout. A new `discovery` fixture
compares a root holding both, a member, and a plain folder below the
workspace. Result: 11 → 12 workspaces, 0 differing commands before and after,
and 12 more matches. Tests: `discovery_test.go`,
`workspaceDiscoveryCrossesTheBridge`, `OpenPanelGuardTests`,
`test-parity-check.py`.

## 2026-10-02 — A workspace member's dropped record withholds the claim, as bv's does (vbx-koc)

The workspace claim-safety verdict is now bv's `newRobotSourceAuthority` rule
(`workspaceClaimSafe`): any enabled member that failed, dropped a record or
read a stale fallback withholds every claim from `--robot-next`, triage and
export provenance. It used to count only failed members (see BUGS.md). New
`Fixtures/dropped-workspace` and two `workspace claim gate` parity comparisons
(robot-next, robot-triage) — parity 0 differences before and after, 2 more
matches. Tests: `origins_test.go`, `loadstats_test.go`,
`test-parity-check.py`.

## 2026-10-02 — Dropped records reported as bv's `load_stats`, and counted in the app (vbx-dv5)

bv 0.25.2 adds `load_stats {source_path, valid, errors, skipped, warnings}` to
every robot envelope whose load dropped a record. vbx now does too, through
the shared envelope helper (`provenance.go`, ADR-023), built in `loadstats.go`
from the loaders' own accounting: bv's `loader.ParseStats` for a JSONL, each
member's `workspace.LoadResult` for a workspace, and vbx's SQLite reader,
which now drops and counts rows by bv's SQLite rule (see BUGS.md). `info`
carries it too, and the sidebar's warnings badge reads "2 records dropped, 4
loaded". A reload whose bead set is unchanged now still updates the
accounting (BUGS.md). New `Fixtures/dropped` — a malformed line and an invalid
record — compared as JSONL and as a `beads.db` on every command, plus a
`load_stats`-keyed run for the five whose usual subtree leaves it out. Parity:
331 → 359 matches over 10 workspaces, 0 differences; the `beads.db` form
declares only the ADR-024 fingerprint. Filed: vbx-koc (a workspace member's
dropped record does not withhold the claim), vbx-6su (triage, plan, alerts
and metrics carry no envelope), vbx-1l6 (feedback commands print no loader
warnings). Tests: `loadstats_test.go`, `loadStatsCrossTheBridge`,
`WarningsBadgeTests`, `test-parity-check.py`.

## 2026-10-02 — `vbx-cli --export` runs bv's export hooks, with `--no-hooks` (vbx-uos)

bv 0.25.2 runs `.bv/hooks.yaml` around `--export` / `--export-md`; vbx-cli
now does too, through bv's exported `pkg/hooks` — its loader, executor
(environment, credential scrubbing, timeouts, `on_error`) and summary — so
nothing about a hook is reimplemented. `export_report` runs them around the
write only for a session opened with the new `export_hooks` option
(`OpenConfig.ExportHooks`, `BeadsEngine.open(exportHooks:)`), which vbx-cli
sets unless `--no-hooks` is given and the app never sets: a hook is a
repository-configured subprocess the App Sandbox forbids, the ADR-020 pattern.
The payload carries bv's stdout text (`hook_output`) and its exit 1
(`hook_failed`) for the CLI to print. Parity: 12 new comparisons in
`parity-check.py` — five hook configs (both phases passing, a pre-export
failure, an `on_error: fail` post-export failure, a timeout with a tolerated
pre-export failure, unparseable YAML) with and without `--no-hooks`, plus JSON
and `--export-md` runs — each in a temporary copy of the demo, comparing
exit, stdout (run times normalised), stderr, the report and each hook's
marker file; 319 → 331 matches, 0 differences. Tests: `report_hooks_test.go`,
`exportHooksCrossTheBridge`, `test_export_hooks`.

## 2026-10-02 — `--label` and `--recipe` scope every robot command bv scopes (vbx-shz)

bv 0.25.2 applies its scope before every post-load handler, and vbx-cli now
says per command what the flags do (`ScopeRule` in `Sources/vbx-cli/main.swift`,
each read from `cmd/bv`). Newly scoped through `Session.view`: label health,
label flow, label attention, blocker chain, search, sprint list, sprint show
and burndown, each with `scope` and `scope_hash` in its envelope (ADR-023,
through the new `withEnvelope`). `--robot-correlation-stats` resolves the
recipe as bv does and reads neither flag. The rest of bv's scoped commands —
history and its correlation family, diff, drift, forecast — refuse either flag
with exit 2 until vbx-9gl ports them; the help lists both sets from the table.
Also fixed: burndown's empty ideal line is `null`, and an unknown blocker-chain
bead is bv's `Issue not found` (see BUGS.md). The harness's own tests had two
stale checks from vbx-7d5 (the `recipes` fixture, triage rejections), fixed
here. Parity: 259 → 319 matches, 0 differences; on the `beads.db` fixture the
label commands now declare ADR-024's lossy `data_hash` and `scope_hash`, as
the other enveloped commands do. `test-parity-check.py` now fails a
command vbx-cli scopes without a label, unknown-label, recipe and
recipe-and-label run. Tests: `post_load_scope_test.go`.

## 2026-10-02 — `--recipe` is a robot scope, by name or path (vbx-7d5)

bv 0.25's `--recipe` scopes every robot command the way `--label` does, and
now vbx's does too. `Session.view` (`scope.go`) takes a `scopeRequest` — label
and recipe — and, after the label subgraph, runs bv's `recipe.Apply` over the
label's beads (every bead without one), metrics from the whole source; the
envelope reports `scope.recipe` as given and hashes the selection into
`scope_hash`. Triage, next, plan, priority, insights, suggest, alerts, graph
and capacity all read it; vbx-cli forwards `--recipe` with `--label` (the
`scoped` flag on `RobotCommand`). One `resolveRecipe` — bv's
`Loader.Resolve` — serves the scope, `recipe_apply` and `export_report`, so a
`.yaml`/`.yml` path works wherever a name does; the new `recipe_resolve` lets
vbx-cli refuse an unresolvable recipe before the command runs, with bv's
message, warnings and recipe list. A session skipping Phase 2 now analyses
afresh for a recipe sorting on PageRank or betweenness rather than sorting on
nothing. Also fixed: an edited `.beads/recipes` recipe was saved where its own
file shadowed it (see BUGS.md). Parity: a `recipes` workspace (the demo plus a
project-file recipe and a path-only one) compares the nine commands under seven
recipe and recipe-and-label scopes, and six refusals — 69 new matches, 0
differences. Tests: `recipe_scope_test.go`, three in `recipes_test.go`, and
`editProjectFileRecipe` in `RecipeTests`.

## 2026-10-02 — Alerts panel shows bv's suggested action and labels (vbx-fc7)

`HealthAlert` now decodes bv 0.25's `suggested_action`, `labels` and
`related_issue_id`, each with `try?`, so a shape bv changes later costs the
field and never the alert; an absent or blank action stays `nil`. Each alert
row (now its own `AlertRow` view) shows the action last, verbatim and
selectable, with a lightbulb; the bead's labels as chips; and the related bead
as a second link that navigates like the first. All fifteen bv 0.25.2 alert
types have a name and an SF Symbol, used in the row's type capsule and the type
picker, with `bell` and a prose name for any type vbx does not know. The label
picker now offers the alerts' `labels` as well as `label` — the set the
engine's `alert_label` filter matches — which also fixes it being empty on
every workspace whose alerts carry only `labels` (see BUGS.md). A critical
alert's notification puts the action under the message. Tests:
`AlertActionTests` (demo JSON decode, related bead, absent and wrong-shaped
fields, every type's symbol exists, fallback, picker labels, notification body,
store over the demo, label filter from the picker, per-row ink band for the
action on `abandoned_claim` and `high_impact_unblock`, label chips, panel
snapshot).

## 2026-10-01 — A bead's `defer_until` shows in the list and the Inspector (vbx-upz)

The engine already withheld a bead deferred into the future from Ready, but
the app never said why: `Issue` did not decode `defer_until`. It now does —
tolerantly, so an absent, empty or unparseable value is `nil` and the record
still decodes. Whether a deferral is still in force is the engine's answer,
not a date compared in Swift: the `actionable` call also returns `deferred`,
the beads bv's `IsDeferredAt` withholds at the same pinned clock as the ready
set, and the store publishes it beside `actionable`. The Inspector shows
"Deferred until <date> — withheld from Ready until then" for those beads only
(nothing for a passed deferral); the list gains a sortable *Deferred until*
column, shown by default and last, orange with a marker while in force and
dimmed once passed, plus the same marker in the title cell; the Ready filter's
tooltip counts the deferred beads. The row fingerprint carries the date and the
verdict, because the clock passing a deferral changes no field of the bead.
Tests: `DeferUntilTests` (decode present/absent/malformed, ordering),
`DeferUntilTests` in VBXUITests (Inspector snapshot over `Fixtures/readiness`,
the column in a real table, cells, fingerprint, Ready tooltip),
`readinessFixtureDeferredIsTheEngines`,
`TestReadinessFixtureDeferredIsTheFutureDeferral` and the deferred half of
`TestActionableReadsTheClockPerCall`.

## 2026-10-01 — Search: `--search-min-score` and bv's guaranteed exact-ID hit (vbx-52c)

The engine's search now calls bv's `VectorIndex.SearchTopKWithOptions` with
`ExactID`, `MinScore` and the short-query lexical boost as `ScoreBoosts`,
exactly as `bv --robot-search` does. vbx's own `promoteExactID` and
`exactIDIndex` are deleted: they only reordered an id already among the
fetched candidates, required an id-shaped query and folded case even when
ambiguous. A query that is a bead id now returns that bead first even outside
the text top-K, in both modes; hybrid re-ranking keeps it first as bv's
`promoteExactHybridResult` does. The boost moved before top-K (it was applied
after), results carry bv's `title`, and hybrid omits a zero `text_score` as bv
does. The engine takes `min_score` (bv's -1..1 range) and echoes it.
`vbx-cli --search-min-score` parses with bv's rules and message, exit 2, and
is checked only beside `--search`, as bv checks it. The app's hybrid search
field gets the exact-ID hit through the same call; its text mode was already
exact-id-first through `IssueQuery`. A threshold control in the app is not
built (filed as vbx-c1j). `parity-check.py` gains 20 `--robot-search` comparisons on the ranking
and its echo: thresholds and rejections over the demo, and the buried id, its
control, a case-folded id, an ambiguous case pair, an unknown id and an exact
id under a threshold over the new `Fixtures/search`, which runs only the
comparisons that name it. Tests: `search_options_test.go`,
`SearchExactIDTests`, and the harness's `test_search`.

## 2026-10-01 — Reports in bv 0.25's four formats (vbx-im9)

The engine's `export_markdown` (bv's old `GenerateMarkdown`) is replaced by
`export_report`, which calls bv's `export.ResolveReportOptions` and
`export.GenerateReport`. Only the selection and provenance wiring from
`cmd/bv` is ported: a label scope's own beads, a recipe's filter, order and
`max_items`, the whole source as graph context, the unscoped data hash,
readiness and claim safety. `vbx-cli` takes bv's `--export`, `--export-md`,
`--export-format`, `--export-include-graph[=bool]` and `--export-template`
(`=` disables a recipe's), plus `--recipe` (name or `.yaml` path) and `--label`.
It prints bv's progress lines and bv's error text. In the app, File → Export
Report (`⌘⇧E`) opens a sheet with format, graph and template. The app titles the
report after the workspace, and the Export Report intent gains a format.
`parity-check.py` compares 25 export runs over the demo and readiness fixtures:
each format, with and without the graph, a template, recipe defaults and
overrides, `--label`, `--export-md`, and the five rejections. Exit status,
stdout, stderr and the file all match byte for byte. The one exception is the
JSON report, which is parsed so its `source_authority` and `authority_hash` can
be dropped (ADR-023). bv's export hooks are filed as vbx-uos, and the parity
matrix row that claimed them is corrected. Tests: `report_test.go`,
`ExportTests`, `ReportExportTests`, `ReportExportSheetTests`, and the harness's
`test_report_exports`.

## 2026-10-01 — bv 0.21–0.25 capabilities mapped and the remaining work filed (vbx-htg)

Each capability the epic lists was checked against main and bv 0.25.2 and
given an honest row in `FEATURE_PARITY.md`. Already built: the six new alert
types with `suggested_action` in the engine and `vbx-cli` (bv's
`drift.Calculator`), `defer_until` in readiness, `.beads/recipes/*.yaml`
listing, the multi-repo loader port. Filed as children of vbx-htg, P3:
vbx-im9 (`--export` in four formats), vbx-52c (`--search-min-score`, exact-ID
guarantee), vbx-upz (`defer_until` in the app), vbx-dv5 (`load_stats`),
vbx-fc7 (suggested actions in the Alerts panel), vbx-7d5 (`--recipe` scope,
paths, and editing a `.beads/recipes` file, which `recipe_save` writes to the
shadowed `.bv/recipes.yaml`), vbx-1y5 (bv's `.beads`-first workspace discovery
and `--workspace`). `source_authority` stays unported by ADR-023 and is now a
§9 divergence. The epic stays open until its children close.

## 2026-10-01 — Accept / Not now on triage recommendations (vbx-442)

Each recommendation in the triage panel has Accept / Not now (thumbs up and
down). Clicking one records a verdict through the engine's
`triage_feedback_record`, which writes `.beads/feedback.json` with bv's own
functions and the engine's score. Under the recommendations, a line shows the
verdict count and whether the weights apply yet. bv needs 3 verdicts, and that
number comes from its `feedback` block, or from `triage_feedback` while triage
omits the block. Reset sits on the same line and asks for confirmation. After
a write the store reloads, and the unchanged engine copy makes that reload
re-rank. `bv --feedback-show` 0.25.2 reads a verdict recorded this way. The
open question about sandbox access is settled in ADR-025: no security-scoped
access exists to activate, the Developer ID build needs none, and in the
read-only App Store build a denied write shows as an error. New tests:
`TriageFeedbackTests` (accept, ignore, reset, denied write) and
`TriageFeedbackPanelTests` (controls, the count line, a thumb that fills).

## 2026-10-01 — `beads-check.py --fix` fixes the worktree it runs in (vbx-p00)

`--fix` pins every `br` call with `--db` to the database beside the export it
checked (honouring and naming an explicit `BEADS_DB`), then re-reads that export
and fails if the stamps did not land there. From a worktree it previously
rewrote the main checkout's export instead. `test-packaging.py` gains
`test_beads_fix_from_a_worktree`; the `BEADS_DB` caveat leaves CLAUDE.md's
`source_repo` entry. Tooling only.

## 2026-10-01 — The br quirks in CLAUDE.md match what br does (vbx-cd7)

The "`br update --description-file` is a silent no-op" rule is replaced by its
real cause: an unpinned `br` write from a worktree lands in the main checkout,
so the worktree's export looks unchanged. Reproduced on br 0.6.0 and 0.7.4 in
temporary repositories. The `source_repo` entry and the `beads-check.py`
docstring now say `br update` has `--source-repo`/`--source-repo-path` (only
`br create` lacks them) and that `--fix` needs `BEADS_DB` from a worktree.
`test-packaging.py` gains a test that measures all of it against the `br` on the
PATH. The global "Beads — repo notes" entries checked against 0.7.4 — a
worktree resolves to the main checkout's database; `br sync --flush-only`
printing "Nothing to export" — still hold and were left alone.

## 2026-10-01 — Uncommitted marks follow each member of a workspace (vbx-d1c)

In a multi-repository workspace, `snapshot_at` for `HEAD` now reads each
member's beads from its own repository at its own `HEAD`, namespaced as the
loader namespaces them, and reports a member with no history as `unknown_ids`
instead of letting its beads read as added. `info` gains `git_watch_paths`,
every member's git directory, and the app's repository watch covers them, so a
commit in a member clears its marks. A non-`HEAD` revision in a workspace is
unchanged and still reads the root repository only (filed separately). Parity
with bv 0.25.2: 0 differing commands before and after (6 workspaces).

## 2026-10-01 — vbx-cli records triage feedback, as bv does (vbx-rt3)

`vbx-cli --feedback-accept ID`, `--feedback-ignore ID`, `--feedback-reset` and
`--feedback-show` write and read `.beads/feedback.json` through three new
engine methods (`triage_feedback_record`, `triage_feedback_reset`,
`triage_feedback`) that call bv's exported `FeedbackData` — `LoadFeedback`,
`RecordFeedback`, `Reset`, `Save`, `ToJSON`, `Summary` — so no weight
arithmetic is vbx's. Each returns bv's stdout as `message`, which the CLI
prints; errors are bv's stderr lines. Matching bv where it does *not* pin: the
verdict's score is computed at the wall clock, never `SOURCE_DATE_EPOCH`,
because bv's `--feedback-accept` scores an analyzer it never pins. A write
leaves the session's copy alone, so the file watch's reload reports `changed`
and re-ranks triage. Parity gains five feedback sequences run on a fresh copy
of `.beads` per binary, comparing output, stderr and the resulting file
(timestamps dropped; show's JSON parsed, since bv's effective weights differ
in the last bit run to run). App UI filed as vbx-442. Parity with bv 0.25.2:
0 differing commands after (6 workspaces), as vbx-zot left it.

## 2026-10-01 — Live reload follows every member of a workspace (vbx-zot)

A multi-repository workspace now reloads when any member's beads change, when
the root `.beads/feedback.json` changes, and after a member is added to
`.bv/workspace.yaml`. The engine's `info`/`reload` payloads carry
`watch_paths`, the directories the session reads from; `FileWatchService`
watches a list of directories in one stream; `ProjectStore` re-establishes the
watch when the list changes. Reloads stay hash-gated and debounced. Parity with
bv 0.25.2: 0 differing commands before and after (`--robot-info` is vbx-only).

## 2026-10-01 — Triage feedback and not-ready labels, as in bv (vbx-5ba)

Triage, `--robot-next` and `--robot-priority` now score with the factor
weights in `.beads/feedback.json` once it holds 3 verdicts, as bv 0.25.2's
`loadRobotFeedback` does, and triage carries bv's `feedback` block (absent
with no verdicts; `applied: false` below 3). The session holds the parsed file
and the reload gate fingerprints it, so an edit to it alone reloads the app's
triage — the file is in the `.beads` directory the watch already follows.
`vbx-cli` gains `--robot-not-ready-labels` with the `BV_ROBOT_NOT_READY_LABELS`
fallback, on triage and `--robot-next` only. New `Fixtures/feedback` and
`Fixtures/feedback-few`; parity lifts bv's `feedback` block into every triage
comparison and compares the not-ready flag, the variable and both. Parity with
bv 0.25.2: 0 differing commands before (4 workspaces) and after (6). Recording
feedback (`--feedback-accept` and friends) is left to the parity epic vbx-htg.

## 2026-10-01 — Parity check refuses a bv that is not the engine's (vbx-1z7)

`scripts/parity-check.py` reads the beads_viewer version from
`Engine/bridge/go.mod` and `bv --version` from the binary it will run. When
they differ, or either cannot be read, it prints a banner naming both versions
and the bv's path at the top and under the summary, skips every comparison and
exits 1; `--allow-bv-mismatch` compares anyway under the same banner. A missing
bv is still skipped and exits 0. Homebrew's bv 0.20.0 against the v0.25.2
engine had produced a page of differences that looked like vbx bugs. Also fixed
two harness tests left stale by vbx-ko1 (see BUGS.md). Parity with bv 0.25.2:
0 differing commands before and after.

## 2026-10-01 — Capacity matches bv, with `--capacity-label` (vbx-ko1)

`vbx-cli --robot-capacity` is now bv 0.25.2's capacity simulation: readiness
from the full source, the critical path counted in steps, bv's payload and
envelope. It gains `--capacity-label`, an exact-match filter on the beads
simulated, and `--label` is now the global scope the other label-aware
commands share. On the demo, unscoped: 3 actionable, critical path
vbx-3 → vbx-4 → vbx-13, 85% parallelisable (was 5, vbx-12 → vbx-6, 72%). The
app's Sprint capacity panel shows the same numbers. Parity with bv 0.25.2: 0
differing commands before and after; the capacity skip became eight demo
comparisons plus unscoped and `--agents 3` runs on every fixture (the
`beads.db` hashes declared, as for suggest, graph and next). See BUGS.md.

## 2026-10-01 — Alerts filter and scope by label like bv (vbx-jnm)

`vbx-cli --robot-alerts` gains bv 0.25.2's `--alert-label`, which keeps only
the alerts naming the label, and `--label` on alerts is now the global scope
the other label-aware commands share, computing the alerts over the label's
subgraph. On the demo: 6, 9 and 0 alerts for `--alert-label engine`, `ui` and
an unknown label; 11, 12 and 0 under `--label`. The app's Alerts label picker
uses the same filter, so it no longer keeps workspace-wide alerts. Parity with
bv 0.25.2: 0 differing commands before and after; the alerts skip became five
comparisons (two scoped, three filtered). See BUGS.md.

## 2026-10-01 — `--label` scopes every label-aware robot command (vbx-4cz)

`vbx-cli --label` is now bv 0.25.2's global scope on `--robot-triage`,
`--robot-plan`, `--robot-priority`, `--robot-next`, `--robot-suggest` and
`--robot-insights` as well as `--robot-graph`: each answers over the label's
subgraph, recommends only labelled beads, and carries `scope` and the scoped
`scope_hash`. One engine step (`Session.view`, `scope.go`) replaces vbx-7dm's
graph-only `labelGraph`; `BeadsEngine.triage(label:)` and
`executionPlan(label:)` expose it to Swift. Alerts (vbx-jnm) and capacity
(vbx-ko1) keep their own `--label` filter. Parity with bv 0.25.2: 0 differing
commands before and after; the six vbx-4cz skips became twelve comparisons
(known and unknown label). See BUGS.md.

## 2026-10-01 — Label-scoped graph export matches bv (vbx-7dm)

`vbx-cli --robot-graph --label` exports bv 0.25.2's label subgraph — the
labelled beads plus their direct dependency neighbours, analysed afresh —
instead of the labelled beads alone, and keeps `data_hash` and
`filters_applied` for an unknown label. `parity-check.py` gains label-scoped
runs, named apart from the unscoped ones: the graph is compared with a known
and an unknown label; the other label-scoped commands, which differ for other
reasons, are skips naming the beads filed for them — vbx-4cz (global `--label`
ignored on triage, plan, priority, next, suggest, insights), vbx-jnm (alerts),
vbx-ko1 (capacity). CLI only; the app's graph view does not scope by label.
Parity with bv 0.25.2: 0 differing commands before and after, with two more
compared. See BUGS.md.

## 2026-10-01 — Triage uses git history only where bv does (vbx-8u3)

`Session.triageHistoryGate` ports bv 0.25.2's two refusals before the triage
history walk: none under SOURCE_DATE_EPOCH (`history_status: skipped`), and
none unless the workspace directory itself holds `.git` and a JSONL beads file
(`error`). Either way staleness is absent, where vbx used to walk up to an
enclosing repository and fall back to `updated_at`. A workspace nested inside a
repository therefore no longer gets a staleness factor in triage, matching bv;
the History view is unchanged. Regression tests in
`triage_staleness_test.go`; see BUGS.md. Parity with bv 0.25.2: 0 differing
commands before and after.

## 2026-10-01 — Parity declares the beads.db differences vbx keeps on purpose (vbx-tvi, vbx-dj4)

Decided option (a), recorded as ADR-024: vbx keeps preferring the JSONL and
keeps reading every column of a `beads.db`, rather than porting bv 0.25's
freshest-source selection or its `loadIssuesSimple` fallback, which bv takes on
`br`'s schema because its main query selects `due_date` (br has `due_at`) and
which drops `closed_at`, notes, design and `source_repo`. `parity-check.py`
gains one `DECLARED_DIFFERENCES` table, scoped by fixture, command and exact
path with a reason each: `data_hash`/`scope_hash` on next/suggest/graph and the
label-health and triage velocity, on `readiness (beads.db)` only. Declared
differences print as `declared`; the same paths still fail on the JSONL
fixtures, any other difference still fails, and a declaration that stops firing
fails the run — bv fixing its query is the revisit trigger. Tests in
`scripts/test-parity-check.py`. Parity with bv 0.25.2: 5 differing commands
before, 0 after (5 declared). No app behaviour changes.

## 2026-10-01 — Robot output carries bv 0.25's provenance envelope (vbx-v57)

bv 0.25's six provenance keys decided one by one (ADR-023). `output_format`,
`source_path`, `source_kind` and `scope_hash` are ported in
`Engine/bridge/engine/provenance.go` onto suggest, priority, next, insights,
graph and burndown (which also gained `generated_at`/`data_hash`); vbx-cli
restamps `output_format` as `toon` when it re-encodes. `source_authority` and
`authority_hash` describe bv's multi-source ranking, which vbx does not do
(vbx-tvi), so `parity-check.py` declares them in one `ENVELOPE_ONLY_KEYS` list
with reasons, applied to every command; the per-command `skip_top_level` is
gone. Parity with bv 0.25.2: 11 differing commands before, 5 after — demo,
readiness and sprints match fully; the readiness `beads.db` section keeps only
vbx-tvi/vbx-dj4's `data_hash` and velocity differences (`scope_hash` follows
`data_hash`).

## 2026-10-01 — The sprint burndown flags at-risk beads and follows scope changes (vbx-e8n)

Burndown re-ported from bv v0.25.2. `at_risk` is bv's own exported
`analysis.DetectAtRisk` (blocked too long, no activity, critical blocked,
blockers not closing), always present and `[]` when nothing is at risk. Scope
changes — beads added to or removed from a sprint mid-flight — are read from the
sprint file's history in the object store (`sprint_scope.go`, ADR-006) in place
of bv's `git log -p`, and bend the ideal line as bv's `generateIdealLineScoped`
does. The daily points no longer count a reopened bead (see BUGS.md). The
Sprint dashboard shows an At-risk section (absent when unknown, a "none" line
when empty) and a Scope-changes list. New `Fixtures/sprints`; `parity-check.py`
now also compares `--robot-sprint-show` and `--robot-burndown` there, and both
match bv 0.25.2.

---

## 2026-10-01 — Edits no longer overwrite a bead someone else just changed (vbx-7fh)

Priority and title edits pass the displayed record's `updated_at` to
`br update --if-unchanged` when the installed `br` has it (0.7.0+, detected
from `br update --help`), so a concurrent agent's change is not silently
overwritten. A refusal reloads and tells the user the edit was not written.
`Issue.updatedAtStamp` carries the stamp verbatim, because `br` compares to the
microsecond and a `Date` keeps milliseconds. The recovery retry (vbx-1sw)
re-sends the same stamp and treats a retry refusal whose record already holds
the edit as success. Label changes stay unguarded: one command, many beads.
Tested against `br` 0.6.0 (fallback) and 0.7.4 (guard); see ADR-022.

---

## 2026-10-01 — The watcher debounce is tested on a virtual clock (vbx-7a2)

`FileWatchService`'s debounce moved into `Debouncer`, which takes an injected
scheduler. `DebouncerTests` assert the debounce deterministically, and the
real-FSEvents test bounds its notifications by the event gaps it measured
rather than by a fixed count. Before the change, the old test failed 3/3 with
its write gap forced to 200 ms. After it, `watcherFires` and the debouncer tests
passed 30/30 idle, 30/30 under 36 CPU burners, and 30/30 under burners plus
SIGSTOP freezes of the runner. App behaviour is unchanged; see BUGS.md.

---

## 2026-10-01 — A beads.db lists beads in bv's order (vbx-dj4, part)

`LoadSQLite` now orders rows `ORDER BY updated_at DESC`, as bv 0.25.2's reader
spells it (by id where there is no `updated_at`), instead of sorting by id. On
the readiness beads.db, `--robot-alerts` and the label-health ordering
differences are gone; parity went from 10 differing commands to 9 and added
none. `TestLoadSQLiteOrdersAsBvDoes` is the regression test; see BUGS.md.

The velocity remainder (`avg_days_to_close` float vs int, `velocity.estimated`)
is **not** fixed and is not a vbx bug: bv's main query selects `due_date`, which
br's schema lacks, so it falls back to `loadIssuesSimple`, which drops
`closed_at`. Matching it would mean copying that lossy read, which is vbx-tvi's
open decision — as is the `data_hash` difference, from the same cause.

---

## 2026-10-01 — A failed edit shows br's error message and hint (vbx-jmu)

`BeadWriter` now reports the `message` and `hint` from br's JSON error on stdout
instead of stderr, which under br 0.7.4 holds two dozen pager log lines. Both br
0.6.0 and 0.7.4 emit that JSON for an unknown id, an invalid priority and an
empty title; a failure without it still shows stderr, then stdout. Regression
tests in `BeadWriterTests.swift`; see BUGS.md.

---

## 2026-10-01 — br 0.7's database side files are ignored (vbx-1a7)

`.beads/.gitignore` now covers what br 0.7.4 (fsqlite 0.3) writes beside its
database: `-wal-cert`/`-wal-cert-head`, `.fsqlite-migration-state`, the
`.vacuum-*` copies `br doctor migrate-schema apply` leaves, `.write-waiters.lock/`
and the `.br-wal-index-*/` quarantine directories. The rules follow br's own
`BEADS_GITIGNORE`, plus the quarantines it omits.
`test_beads_side_files_are_ignored` in `test-packaging.py` checks every observed
name, and that `.gitignore`, `config.yaml` and `issues.jsonl` stay tracked and
unignored. See BUGS.md.

---

## 2026-10-01 — Multi-repository workspaces open without spawning a tracker (vbx-jvj)

The app no longer runs `br update --help` or `bd export` when it opens or
reloads a `.bv/workspace.yaml` workspace. Workspaces load through a port of
bv 0.25.2's `AggregateLoader` (`workspace_loader.go`) whose origin binding and
Dolt export refresh are the session's choice — vbx-cli keeps bv's, the app
binds its explanatory origin per repository. `TestWorkspaceLoaderMatchesBV`
holds the port to bv's loader on six workspace shapes. ADR-020's consequence is
updated; see BUGS.md.

---

## 2026-10-01 — Recipes, beads.db and tombstones follow bv's readiness model (vbx-hjz)

Recipes are applied by bv's own `recipe.Apply`, so `actionable` and `blocked`
now withhold a blocked parent's subtree, a future `defer_until` and a missing
blocker, as bv 0.25.2 does; vbx's copy of the filter and sort is gone. Three
behaviour changes come with bv's semantics: a date filter no longer excludes an
undated bead, a malformed one is an error (and `recipe_save` refuses it), and an
id sort is natural (`x-2` before `x-10`).
The SQLite loader reads `defer_until` and keeps deleted rows as tombstones. The
session now analyses every record except tombstones, as bv does, while bv's
readiness index sees the tombstones as resolved blockers and the `issues`
payload still carries their records (ADR-021). Parity with bv 0.25.2: the demo
is unchanged (envelope keys only, vbx-v57); `Fixtures/readiness` now differs
only on vbx-v57's envelope keys (was 6 commands); its `beads.db` form differs
only on load order and velocity (vbx-dj4) and envelope keys, plus a data hash
that has the same root as vbx-dj4's velocity difference — bv falls back to a
reduced column set on br's schema — noted on that bead.

---

## 2026-10-01 — A fixture for bv 0.25's readiness and blocking cases (vbx-h22)

`Fixtures/readiness` holds 21 beads covering what the demo never reached: a
custom status, `blocked` and `deferred` statuses, `waits-for` and
`conditional-blocks`, a future and a past `defer_until`, a missing blocker (an
`external:` reference, because br's import rejects a dangling plain id),
parent-child gating two levels deep, an epic with an open child, and a
tombstoned blocker. br can write to it, asserted in `FixtureCopyTests`.
`parity-check.py` now runs every fixture by default — the demo, the readiness
JSONL, and the readiness beads as a `beads.db` built at run time with br's
column shape — lists every difference under `--verbose`, and has its own
tests in `scripts/test-parity-check.py`. Go and Swift tests pin the ready set
to bv 0.25.2's and record, by name, where vbx's recipe filter and SQLite loader
still differ; those are vbx-hjz's to close (its notes list them). Load order
and velocity differences on the `beads.db` form are not readiness, and are
filed as vbx-dj4. The demo's numbers and parity are unchanged.

---

## 2026-10-01 — Claim commands come from the live tracker, in vbx-cli only (vbx-ut6)

The engine's open configuration gained `live_tracker_actions`. `vbx-cli` sets
it, and the engine then calls bv 0.25's `loader.AttachIssueOrigins`, so triage
recommendations carry bv's `actions` (`br show`, and the atomic
`br update --claim` for a claimable bead). The app never sets it: its beads get
an origin whose `unavailable_reason` says the actions are resolved by vbx-cli,
and the engine never spawns `br` for a single-repository workspace.
`--robot-next` is now a port of bv's `handleRobotNext` — source-authority,
top-pick, claim-gate, metric and live-route gates in bv's order, claim command
from the bead's actions instead of vbx's old `--status=in_progress` string. A
load with a malformed record withdraws every claim. Parity with bv 0.25.2 on the
demo: `--robot-triage` and `--robot-next` now match (robot-next is compared
again, less the provenance keys vbx-v57 owns); suggest and graph still differ
on those keys. ADR-020.

---

## 2026-10-01 — The analysis clock is pinned everywhere bv pins it (vbx-48y)

`robotNow()` (honouring `SOURCE_DATE_EPOCH`) now drives label health and
attention, priority impact, drift alerts, ETA, burndown, capacity, recipes,
history and orphan report timestamps and the robot envelope, as bv 0.23+ does.
The long-lived analyzer has its clock set per call (`Session.pinClock`), never
captured at load. Parity with bv 0.25.2: label-health, alerts and priority now
match (6 differing before, 3 after; the rest belong to vbx-ut6 and vbx-v57).
The `PINNED_CLOCK` comment in `parity-check.py` now gives the right date,
2026-08-29. Bug log entry of the same date.

---

## 2026-10-01 — `waits-for` and `conditional-blocks` block in Swift too (vbx-850)

`DependencyType.isBlocking` follows bv v0.25's `IsBlocking()`: `blocks`,
`conditional-blocks`, `waits-for` and the legacy empty type block. The graph
layout and the inspector now agree with the engine, which already followed
since the v0.25.2 bump. New engine test `blockingAgreesWithEngine` checks
Swift's rule against the engine for every bv dependency type. CLAUDE.md's rule,
the tutorial's graph section and VBX_DESIGN.md §7 updated to match.

---

## 2026-10-01 — The engine is built on bv v0.25.2 (vbx-ft9)

`Engine/bridge` now depends on `beads_viewer` v0.25.2 (was v0.20.0); its
`go 1.26.0` directive raises the engine's minimum Go to 1.26, and `go mod tidy`
moved thirteen other modules (modernc `sqlite` v1.58.0 among them) and made
`go-git/v5` and `yaml.v3` direct. No vbx code changed: every imported API is
unchanged. Numbers that come from bv's packages move with it — the demo's
actionable count is 3, not 5, under bv 0.25's stricter readiness model
(vbx's own copies of that logic are aligned separately, vbx-hjz). `Resources/ACKNOWLEDGEMENTS.md` regenerated;
`build-notices.py --check` now compares versions as well as names (bug log
entry of the same date). README and key facts say Go 1.26+ and v0.25.2.

`parity-check.py` is red after the bump, against either bv. Against bv 0.20.0
(still the Homebrew install) the differences are the 0.25 behaviour itself.
Against bv 0.25.2 the remaining ones are each an open bead: the analysis clock
for label health, alerts and priority (vbx-48y), issue origins for triage's
`actions` (vbx-ut6), and the provenance envelope keys (vbx-v57).

---

## 2026-10-01 — Edits survive `br` 0.7.4's "recovery in progress" (vbx-1sw)

`BeadWriter` re-sends a write once when `br` 0.7.4 fails it with `database is
busy (recovery in progress)` — what the first write after `bv` or `sqlite3` has
opened `beads.db` does — instead of surfacing pager log lines as the error. Five
tests in `BeadWriterTests.swift`, one through the real process runner with a
stub `br`; bug log and key facts entries of the same date. Upstream report
drafted for `beads_rust`, not yet filed.

---

## 2026-10-01 — Fixture copies no longer carry a stale `br` database (vbx-fcq)

The test helpers that copy `Fixtures/demo` now go through
`Fixture.copy(from:prefix:)`, which keeps only `.beads/issues.jsonl`, so a
`beads.db` left in a checkout cannot make a copy's first `br` write miss every
bead. Two regression tests in `FixtureCopyTests.swift`; bug log entry of the
same date.

---

## 2026-10-01 — Editing finds `br` in `~/.local/bin` from a Finder launch (vbx-9y7)

`BeadWriter` now probes `~/.local/bin/br`, where `br`'s installer puts it, so
a vbx launched from Finder or the Dock — which inherits no shell `PATH` — no
longer reports `br` missing. The candidate list is factored into
`brCandidates(path:home:)` and pinned by two tests in `BeadWriterTests.swift`;
bug log entry of the same date.

---

## 2026-10-01 — `swift test` links under Swift 6.4's default build system (vbx-lss)

The Go engine archive is renamed from `libvbxengine.a` to `libvbxgo.a`, because
on case-insensitive APFS `-lvbxengine` resolved to the `libVBXEngine.a` that
SwiftPM's new build system writes for the Swift target, and the link failed
with every `_vbx_*` symbol undefined. Plain `swift build` / `swift test` now
link without `--build-system native`. Regression test in
`scripts/test-packaging.py`; bug log entry of the same date.

---

## 2026-10-01 — The engine builds under Go 1.27 again (vbx-yms)

Go 1.27's linker stamps `go.o` with its own default of macOS 13.0 instead of
copying the cgo objects' 14.0, which turned `build-engine.sh --check` red on
every machine with the new Homebrew Go. `build-engine.sh` now passes
`-ldflags=-macos=` with the deployment target, but only when `go tool link
-help` lists the flag, so Go 1.26 keeps working. Fixing the flag was preferred
to pinning the toolchain. Regression test in `scripts/test-packaging.py`; bug
log entry of the same date.

---

## 2026-08-24 — The table's leading margin, measured rather than nudged

"Too much spacing between the status character and the left side of the table",
with the gap to the ID column reported as good. Those constrain each other: the
mark's distance from the id was already right, so the mark could not move — the
row had to.

How far in a row starts is `NSTableView.style`, and the three candidates were
measured on the real table rather than guessed at: 16pt for `.inset`, 8pt for
`.plain`, 6pt for `.fullWidth`, with `intercellSpacing` a constant 17pt across
all three. So the change moves the outer margin and nothing else, and the 4pt
between the mark and the id survives untouched. `.fullWidth` for a table that
fills its window.

The measurement also disproved a comment that had been sitting in two files
claiming the 17pt gap came from the inset style. It does not, and the comment
was confident enough to mislead someone changing exactly what was changed here.

Found on the way: `swift test` was **already red on `main`** — the gutter's
"draws a mark in the real table" test measures ink inside the gutter cell, and
the mark had been moved outside that cell on purpose. Repaired here, because
there is no green verify to ship against otherwise. See BUGS.md.

## 2026-08-24 — Pinch and two-finger scroll on the graph (vbx-vnl)

The graph zoomed only from its two buttons and panned only by holding the mouse
down. Asked for the trackpad gestures a canvas is expected to have.

SwiftUI supplies half. `MagnifyGesture` is a real pinch over a `Canvas`; there
is no scroll gesture at all, and `ScrollView` cannot be the answer because the
camera is a transform *inside* the canvas rather than a scrolled subview. So the
scroll half is an `NSEvent` local monitor behind a view that returns `nil` from
`hitTest(_:)` — the mouse stays entirely SwiftUI's, which after ADR-014 is worth
insisting on. ADR-019 records why a monitor rather than a view that takes the
event.

The camera became a value type in the same change, which is the part that made
any of this assertable: a pinch cannot be delivered headlessly, so the
arithmetic has to be reachable without one. Ten assertions came out of it,
including one that surprised me — a synthesised `CGEvent` scroll posted to the
process arrives with **no window**, so the monitor's own scoping rejects it. That
closed the door on testing delivery, and the honest thing was to write that down
in the ADR rather than assert something weaker and call it covered. What *is*
covered either side of the gap: the anchored zoom, the clamping, the pan, a
scroll event's deltas in both units, and — with the catcher hosted for real —
that its rectangle actually covers the graph, the failure mode being an overlay
that ends up zero-sized and looks exactly like a gesture macOS never sent.

Two things fell out of doing it properly. Hit-testing now goes through the same
camera as the drawing, where it had been a second copy of the transform. And the
buttons anchor on the middle of the pane: leaving the offset alone had slid the
graph off the pane, so zooming in twice needed a drag afterwards to find the
nodes again.

---

## 2026-08-23 — The check that let a development certificate through

Asked to publish the built binary as a GitHub release, back when there were
eight tags and no releases. The preflight said the notary profile was unusable
on a machine where notarization worked — the `--limit` bug, since fixed and
logged under *Two preflight checks that failed closed on their own bugs*.

What this adds is the bug underneath it, found by rehearsing the release rather
than trusting the fix: with the preflight unblocked the build ran to completion
and Apple refused it, because the app was signed with an **Apple Development**
certificate. `assert_identity` had been taking the certificate's kind as an
argument and using it only in the error text, so `"Developer ID Application"`
appeared in a message beside a check that never looked for one.

Worth keeping: the two preflight bugs failed closed and this one failed open,
and the open one was much more expensive — it is only caught after a universal
build and a round trip to Apple, by Apple. Running the whole path deliberately,
before it mattered, is what turned a silent failure into a caught one.

---

## 2026-08-26 — A Commits column, and a silent default it uncovered (vbx-cbw)

`histories[id].commits.count`, which is `.count` of what the engine attributed
and nothing more — which commits belong to a bead is the engine's judgement, and
re-deriving any of it here is the drift ADR-001 exists to prevent.

**Absent is not zero**, and the column is built around keeping them apart.
`commitCount(for:)` returns nil until the walk lands and zero for a bead the
walk attributed nothing to. The cell spells zero as `0` rather than taking the
house em dash `IssueRow.countLabel` gives a zero elsewhere: in this column the
dash has to mean *unknown*, and one glyph cannot mean both. The tooltip says
which kind of unknown — a walk still running, or a workspace with no repository.

Sorting is refused until the counts exist (`SortColumn.requiresHistory`,
mirroring `requiresPhase2`), because ordering by values nobody has read yet
sorts by zeros and leaves nothing on screen to explain the order.

**Deviation from the bead, deliberately.** It asked for the column to be
*hidden* where there is no repository, by analogy with History (`vbx-x8x`). Two
things argue the other way inside the table: the established rule here is that
an unavailable metric is shown as absent and says why — PageRank does exactly
that before Phase 2 — and `sanitize` prunes stored widths for columns it does
not know about, deliberately and with a test, so a column that came and went
would take the user's chosen width with it and never give it back.

**The silent default it uncovered.** `SortMode.ascending` had a `default: false`
catch-all. `commitsAscending` matched it, so the new ordering sorted descending
while claiming to ascend — caught only because the test asserted the actual
order rather than that sorting "worked". The switch is exhaustive now, so the
next case has to be classified or the build stops. That is the second silent
catch-all this area has produced (see `rowMenu`'s unread `specs[1]` parameter
in `vbx-dot`), and both were harmless-looking until they weren't.

Tests: `Commit count column` — the count is the report's, unloaded is nil,
loaded-with-nothing is zero, the cell draws zero and unknown differently
(rendered, against an opaque ground, after a layout pass — the first version
measured three blank images and "passed" every comparison), the column follows
the identifier contract, sorting is refused while unknown, and the ordering runs
both ways. 544 passing, green twice.

**Not visually confirmed in a running app.** The build launches, but the window
restores a different workspace and the column sits beyond the inspector's edge;
after two attempts I stopped rather than spend more on the screenshot. The
rendering assertion is what stands behind it.

---

## 2026-08-26 — The correlation report loads on open, and stays current (vbx-g3q)

`loadHistory()` had exactly two kinds of caller, both in `HistoryView`, so the
report existed only after someone visited that view — and `historyLoaded` was
never invalidated, so commits landing while the workspace was open left it
describing the repository as it was.

Now `startHistoryWalk()` runs on open and again whenever `HEAD` moves, in the
background: the walk is the expensive thing this app does, and an open that
waited for it would be an open that waits for git.

**The `HEAD` watch was fixed first, because everything else rests on it.**
`gitHeadPath` tested `<workspace>/.git/HEAD`, one level, so it missed a
workspace below the repository root *and* every git worktree — where `.git` is a
file holding a `gitdir:` pointer. It now resolves through `gitRepositoryRoot`
and follows the pointer. Until today that only made dirty marks slow to clear;
building "keep the report current" on the same watch would have shipped a
feature that silently did nothing in exactly the checkouts this project is
developed in. A `.git` file that is *not* a `gitdir:` pointer installs no watch
rather than guessing.

**Two bugs the tests found, not the design.**

- A walk that finishes after the workspace changed would publish into the store
  that had moved on. Every open bumps a generation; a walk carries the one it
  started under and publishes nothing if that is no longer current.
- Cancelling was not enough. A workspace with **no repository** starts no walk,
  so there was nothing to overwrite what the previous one published: opening a
  bare workspace left the last repository's commits on screen. `resetHistory()`
  now clears the report on a workspace change, for the same reason the filters
  and the navigation history are cleared.

**No repository is not an error.** The walk is skipped and `historyError` stays
nil. That distinction is what `vbx-cbw`'s column stands on: not-loaded,
loaded-with-nothing and no-repository have to be three different answers.

**A cost the suite made visible.** Every store the tests open would now start a
walk, and dozens at once is contention the harness pays for and learns nothing
from — so `loadsHistoryEagerly` exists, defaulting to true and turned off by the
fixtures, the same bargain `skipPhase2` already strikes. The dedicated suite
opts back in. The wait budget in those tests is deliberately generous: in a run
where the walk was still in flight at ten seconds, the test's own setup had
taken ~65 — a tight budget there measures the machine's load, not the feature.

Tests: `Eager history` — the report loads without the History view, a
repository-less workspace is neither loaded nor an error, the three states are
distinguishable, `HEAD` resolves to where git actually keeps it, a `gitdir:`
pointer is followed, an unreadable `.git` file installs no watch, and a stale
walk publishes nothing. 537 passing, green three runs in a row.

---

## 2026-08-24 — Labels are editable from the list (vbx-dot)

Double-clicking the Labels cell now opens a menu of the workspace's labels, each
one toggling, with `New Label…` at the bottom. The write is `br label add` /
`br label remove`, one invocation for the whole selection — `br` takes several
issue ids, so there is no half-applied state to report.

**The editor is a menu, not a token field.** The common case is applying a label
the workspace already has, which is one click; creating one is rarer and gets an
item of its own. A token field is better at free text and is a second editing
mechanism to build and keep — an `NSTokenField` in a table cell is its own
project.

**Presence has three answers.** Across a selection a label may be on some beads
and not others, so the checkmark is on, off, or mixed. Clicking a mixed one
*applies* the label to the rest rather than clearing it: the click after a mixed
checkmark is far more often "make these the same" than "take it off the ones
that have it".

**The double-click conflict, resolved.** A pill's double-click used to toggle
that label as a *filter*, and the cell's double-click now edits — one gesture
cannot mean both. Filtering keeps two homes, both showing more than the gesture
did: the sidebar's Labels section with counts, and the Labels surface with all
of them rather than only those a visible row carries. The gesture was also the
least reliable of the three, being exactly what ADR-014 records as not working —
a SwiftUI gesture on hosted content inside a table.

Removing it left `toggleLabelFilter` with no caller in Sources. Deleting it
would have been the clean-break move and would have been wrong: it does
something the sidebar's rows did not, namely clear an active recipe, because a
recipe owns the filter wholesale and one the user has since edited by hand is no
longer the recipe's. The sidebar now routes through it, which removes an
inconsistency rather than the function.

**A latent bug found on the way.** `rowMenu` built its priority submenu with
`priorityMenu(Self.specs[1], ids)` — and `specs[1]` stopped being the priority
column when the uncommitted gutter was added in front of it. It was harmless
only because the parameter was never read. The parameter is gone, which is what
makes it stay harmless.

Tests: `Label editing` — the argument vectors are pinned (the ids are
positional and the label is an option, the reverse of `update`), a label round
trips through `br`, one invocation covers a selection, presence is three-way, a
closed bead refuses through ADR-017's gate, an empty label is not written, and
filtering keeps its homes. `Table columns` had its editable-column list updated,
deliberately. 528 passing.

---

## 2026-08-24 — History is only offered where there is a repository (vbx-x8x)

History correlates beads to commits. A workspace outside a git repository has
none, so the surface had nothing to show and was offered anyway.

`ProjectStore.availableSurfaces` is the list, and all *three* places that offer
a surface now read it — the toolbar picker, the sidebar's Views section, and the
View menu in `VBXCommands`. The bead named two; the menu was the third, and a
command that switches to a surface neither control offers would strand the user
on a view they cannot leave by the route they arrived.

**How "is there a repository" is answered.** The bead weighed `gitHeadPath`
against `store.revisions` and neither is right:

- `gitHeadPath` tests `<workspace>/.git/HEAD`, one level only, so it answers
  "no" for a `.beads` directory in a *subdirectory* of a repository — where
  History works. Hiding a surface that would have worked is the more annoying of
  the two mistakes.
- `revisions` is exact but lazily loaded, so "not loaded yet" and "no
  repository" would be the same answer: absent read as zero, the trap ADR-015
  exists to avoid.

So `gitRepositoryRoot` walks up from the workspace looking for `.git`, and
accepts it as a **file** as well as a directory — which is what it is inside a
worktree or a submodule. That is not an exotic case here: this repo's own
discipline puts every session in a worktree.

**The selected surface falls back.** Opening a repository-less workspace while
on History leaves `surface` naming a view nothing offers — hidden from every
control and still rendered, which is worse than what was being fixed. It moves
to `.list`, and only in that case: an open must not quietly move the user off
the view they chose.

**A limitation this uncovered but did not change.** `gitHeadPath` still tests
one level, so ADR-015's `HEAD` watch does not fire in a worktree, where `.git`
is a file — meaning dirty marks there do not clear on commit until something
else forces a reload. Pre-existing, out of scope for this bead, and worth fixing
where the watch lives rather than here.

Tests: `History needs a repository` — hidden without one, offered with one, a
workspace one level down still counts, a `.git` file counts as much as a
directory, the selected surface falls back, and a valid one is left alone. 521
passing.

---

## 2026-08-24 — The toolbar's filter menu is gone (vbx-bcj)

It was the *third* copy of one setting. The sidebar's Filters section shows all
four with a count each — strictly more than a menu showing one value behind a
disclosure — and the View menu already carried `Filter: Open/Ready/Closed/All`
as commands.

That last fact is what settled the bead's open question. It asked whether a
collapsed sidebar would be left with no filter control, and named that as the
real argument against removing this. The answer turned out to already exist in
`VBXCommands`: the menu bar is always present, collapsed sidebar or not. Nothing
had to be built, but the test now asserts those commands exist — without them
this change really would be removing the last reachable control for someone who
works with the sidebar hidden, and that should fail loudly rather than be
rediscovered.

`showsFilterAndSort` became `showsSort`, because it now gates one control and a
comment describing a picker that no longer exists is how the next person is
misled.

The new assertions read the *source*, which is unusual here and deliberate: a
toolbar is window chrome, an `NSHostingView` of `ContentView` never builds one,
and a render-based check would pass whether or not the picker was there. What
can be checked honestly is that the declaration is gone and the two replacements
are declared.

Tests: `Toolbar sort` — the control follows the ordered surfaces, the eight
payload views hide it, every surface stays classified, the toolbar declares no
filter picker, both remaining routes exist, and the sidebar's rows still drive
the query. 515 passing.

---

## 2026-08-24 — Beads now say which repository they came from (vbx-pjf)

`br` stamps `source_repo` with the basename of the directory it runs in, and
this repo's discipline is that every session works in a worktree. The two rules
fight, and the worktree rule is the right one — so 30 of 54 records carried a
throwaway topic name and 29 named a path that no longer existed, 19 of them the
pre-rename `bvx` checkout.

Nothing reads the field today, and the ADR says so rather than inflating the
problem: `RepoInfo.owns(_:)` matches by id prefix and `--robot-repos` reports
this workspace as single-repo. The cost is latent, in a field `br`'s own help
calls the canonical location "for cross-machine sync awareness".

Rewrote all 30 through `br update` — a per-record diff, 31 lines changed, not
the whole-file rewrite that would mean clobbering another session. The 19 `bvx`
records became `vbx`, which is a decision rather than a cleanup: they *were*
filed in a directory of that name, but the rename was a rename of this same
project, and two names for one repository is the phantom-repository problem in
miniature.

`scripts/beads-check.py` guards it from here, in the verify block. The canonical
name comes from git — the common git directory is shared by every worktree and
its parent is the primary checkout — so it is right from wherever it runs, which
matters because it will nearly always run from a worktree.

**A check rather than a convention, deliberately.** The value cannot be set
correctly at creation: `br create` has no `--source-repo` flag and
`.beads/config.yaml` holds only `issue_prefix`. That leaves "remember to run
`br update` after every `br create`" — the same class of rule that produced the
mess. A failing check makes forgetting a build failure with a one-line answer.
The real fix is upstream in `beads_rust`.

Tests: `test_beads_source_repo_check` — the export is clean, the canonical name
comes from git rather than a constant, and a scratch repo carrying a foreign
stamp is caught with the offending repository named.

---

## 2026-08-24 — Closed beads stopped accepting edits (vbx-78c)

The bead's open question first, because it decided the shape of everything else:
**does `br` already refuse a write to a closed issue?** No. Against a scratch
workspace, `br update --title` and `br update --priority` both rewrote a closed
bead and exited 0. So this is vbx's own rule, not vbx agreeing with the engine,
and ADR-017 says so out loud — a terminal `br update` still rewrites a closed
bead, and pretending otherwise would be worse than the gap.

`IssueStatus.isImmutable` is the whole rule: `closed` and `tombstone`. The
affordances consult it before opening — the field editor does not open, the
priority menu shows its reason instead of values — and `setTitle`/`setPriority`
check it again, because a gate is not a rule if the thing behind it still says
yes.

**Mixed selection: refuse as a whole**, naming the count. Applying to the open
beads and skipping the closed ones is a partial success that surfaces a week
later, when the beads that did not change look like beads nobody got to.

**An unknown status stays editable.** The status enum is open on purpose, and
refusing an edit is the more surprising of the two failures — nobody would
report it, they would assume the bead was closed.

The write-path test was nearly a test of nothing: CLAUDE.md warns that writes
against the fixture used to fail for unrelated reasons, so a refusal test could
pass while proving only that the fixture is unwritable. Removing the guard and
re-running settled it — `br` wrote the closed bead and its priority went 0 → 3,
which is both the discrimination check and the direct evidence for the ADR's
central claim.

Tests: `Immutable statuses` in core (closed and tombstone, nothing else, unknown
stays editable) and `Immutable closed beads` in the UI suite — the refusal names
Reopen, an open bead is untouched, a mixed selection counts what stopped it, a
stale id does not refuse for the others, the write itself refuses through `br`,
and the tooltip precedence. 512 passing.

---

## 2026-08-24 — The mark moves into the gap, not just closer to it (vbx-be4)

Halving the gutter to 10pt moved the mark 10pt and stopped, which still read as
far from the id. Measuring the real table said why: the gutter's cell is
x=16…26, the id cell starts at 43, and the 17pt between them is the table's own
`intercellSpacing` — an inset-style `NSTableView` sets it, it applies between
every pair of columns, and it is not settable per column. Narrowing a column can
only ever move its content by the width removed.

So the glyph overhangs into the gap instead. `BeadColumnSpec` grew
`contentTrailingInset`, defaulting to `contentInset` and allowed to go negative;
`HostedCell` holds leading and trailing separately. The gutter asks for -13,
which puts the mark about 4pt short of the id cell.

Overhanging is only safe in this direction: the gap belongs to no column, so
drawing in it covers nothing. An overhang as long as the spacing would reach the
next column's *content*, which is why the test asserts it stays shorter than
`intercellSpacing` rather than just asserting the mark looks right.

**The test took three attempts, and the failures are the interesting part.**
First version measured how far across a strip the first ink appeared: it passed
alone and failed in the parallel suite, because the strip started outside the
row and the step from the window's background to the row's counted as ink.
Confining it to the row left 0.8% ink in the far zone — antialiasing at a zone
boundary — so demanding exactly zero failed on that rather than on the mark's
position. It now compares the ink in the 14pt before the id against the ink
before that, which is the actual claim: the mark is *there*, not *here*.
Confirmed to fail with the overhang removed, and the full suite ran green twice.

---

## 2026-08-24 — A deleted bead gets a name, not a row (vbx-iyy)

The open question left by the gutter: `+` and `*` shipped, `-` did not, because
a deleted bead is gone from disk and nothing in `visibleIssues` represents it.
This decides it rather than deferring it again.

**No synthesised rows.** The records are available — `compare` already reads the
committed set through `snapshot_at` — so injecting the removed ones is the easy
half. The hard half is what such a row *is*: no metrics (absent, not zero, since
`GraphMetrics` covers the beads on disk), every edit refused because `br` has
nothing to write to, and the same question again for the board, graph, tree and
detail pane, which read the same beads. Filtering, sorting, recipes and hybrid
search would all run over it, and the engine that ranks those ids does not know
the bead exists.

That is every feature that reads the workspace learning about a bead the
workspace does not contain, to show a row nobody can act on. Spread the cost
across the app, and the benefit is one glyph.

**What a deletion gets instead is a name.** The status bar already counted
removals; it now names them. `BeadDirtyState.summary()` lists the removed ids —
sorted, bounded, and saying how many it left out — so "which bead went?" has an
answer. Ids rather than titles, because the record is gone and the id is the
handle that still resolves against the commit.

The formatting moved from `ContentView` into `BeadDirtyState`, next to
`Mark.reason`: it is a description of the state, the state already owns the
words for its other cases, and a private computed property in a view is not
testable.

Tests: naming (present, sorted), bounding (`+7 more` rather than silent
truncation), clean and unknown reading differently — absent is not zero — and
that `mark(for:)` still answers nil for a removed bead while `total` still
counts it. That last one is the test to reconsider first if a `-` is ever
wanted.

---

## 2026-08-24 — A release regenerates the HTML it invalidates (vbx-uq4)

`docs/html/` is generated from `docs/*.md` and committed, and nothing
regenerated it when a release rewrote `docs/RELEASES.md`. So the one page whose
whole purpose is listing releases was the page guaranteed to go stale: it was
missing 0.1.2 and 0.1.3 when this was noticed, and went stale again for 0.1.4
and 0.1.5 while the bead sat open.

Both halves, because either alone leaves a hole:

- **`build-docs.py --check`** renders to a temporary directory and compares,
  naming any page that differs — and any committed page whose source is gone,
  which is drift in the other direction. In the verify block beside the other
  four checks.
- **`version-bump.sh` regenerates** after writing the notes, and commits the
  HTML in the same commit. In the *script*, not in `release.yml`, for the reason
  the workflow holds no logic of its own: a bump run by hand has to leave the
  same tree as one run by the workflow, or the next person's verify block fails
  on someone else's release. The workflow gained a `pip install markdown` step,
  since the bump now needs what `build-docs.py` imports.

A missing `build-docs.py` is tolerated — the versioning tests run against a
scratch repository holding only the scripts under test — but a *failing* one
stops the release rather than committing notes whose HTML disagrees with them.

**The check was not offline when first written.** It called `build()`, which
vendors mermaid from a CDN when the bundle is absent. In a checkout the bundle
is committed so it never fired, which is exactly the kind of thing that works
until it does not: a check that reaches the network passes at a desk and fails
on a plane. `build(vendor:)` now exists so the check can decline, and the test
asserts it on the source rather than on a run that happened to succeed.

Tests: `test_docs_html_check` (matches, does not fetch, catches drift, names the
page) and `test_bump_regenerates_the_html` (the bump renders the notes, the tree
is clean afterwards, the HTML is committed rather than left dirty). The bump's
scratch repository now carries `build-docs.py`, a page to render and a stubbed
mermaid asset, so the regeneration is exercised rather than skipped. 242 passing.

---

## 2026-08-24 — The gutter is half as wide, and its mark sits against the ID (vbx-tkx)

20pt to 10pt, and the glyph moved from the leading edge to the trailing one, so
it reads as attached to the bead whose id is immediately to its right instead of
floating at the left of the window.

Two things made this more than two numbers, both of them the same constraint
seen from different sides: `HostedCell` pins its hosting view to both cell edges
and aligns content leading, in *one* place, precisely so a column cannot forget
to do it. So:

- **The alignment is declared on the spec.** `BeadColumnSpec.contentAlignment`
  defaults to `.leading` and `HostedCell` reads it. Wrapping the gutter's own
  content in a trailing frame would have worked and would have put the decision
  back in the place the rule exists to take it out of.
- **The inset is declared on the spec too.** 4pt each side of a 10pt column
  leaves 2pt, and the glyph clips. The gutter asks for 1pt; everything else
  keeps 4.

`HostedCell` now keeps its edge constraints so the inset can change, rebuilt
only when a spec asks for a different one — a cell is reused across the rows of
one column, so this is not per-row work.

Checked by rendering rather than by reasoning, because at 10pt "tight" and
"clipped" are two points apart: the mark drew complete in a real list, and the
clipping guard was confirmed to fail at a 4pt inset, where 2pt of content leaves
a sliver that would still have satisfied "there is ink here".

Tests: `The glyph still fits once the gutter is halved` renders the same mark in
the real content width and in a generous one and requires the same ink;
`The gutter is the one column on the other edge` asserts the trailing alignment
*and* that every other column kept the default, which is the half that says the
rule still holds. 499 passing.

---

## 2026-08-23 — The uncommitted state is a gutter mark, not a row tint (vbx-r0m)

The row background was tinted `controlAccentColor` at 12% when a bead was ahead
of `HEAD`. Two things were wrong with it, and neither is cosmetic: the tint
could say only *something here is uncommitted*, collapsing the three cases
`BeadDirtyState` keeps apart; and it was suppressed while a row was selected, so
selecting a dirty row hid the fact it was dirty.

A fixed 20pt column before the ID now draws `+` for added and `*` for changed.
`BeadRowView` existed only to paint the tint and is gone with it.

**`-` is deliberately absent.** A deleted bead has no row — it is gone from
disk, and nothing in `visibleIssues` represents it. Surfacing removed beads as
rows synthesised from the `HEAD` snapshot was considered and deferred: such a
row carries no metrics, must refuse every edit and every `br` write, and has to
mean something on the board, graph and tree as well. That decision is its own
bead; until it lands a deletion shows up only in the toolbar count, which has
always included it.

Details worth keeping:

- **The mark and its explanation are one thing.** `Mark.reason` sits on the enum
  in `VBXCore`, so the glyph and the tooltip cannot drift, and the tooltip
  answers for the *whole row* — asking someone to find a one-character gutter
  before they can learn what it means would repeat the mistake the tint made.
- **Both marks take the same accent.** A second colour would imply a severity
  ordering between "new" and "edited" that does not exist.
- **The column is protected.** It is now the only surface a row has for this
  state, so hiding it would leave the state with nowhere to appear. Its
  identifier is hand-written (`dirtyMark`) because it is unsortable, which is
  the position the type glyph is already in.

**A bug found on the way**, and the reason this is not a pure rendering change:
the table reloads only when its row fingerprint changes, and the fingerprint was
built from the bead record alone. A commit touches no bead, so every mark
cleared while the fingerprint stayed identical and the gutter kept drawing marks
for committed changes. Logged in BUGS.md with a regression test confirmed to
fail on the unfixed code.

Tests: `Uncommitted beads` grew to 11 — the three glyphs, an unknown state
marking nothing, a reason for every case over `allCases`, ink on the rendered
cell, the column's position and protection, the fingerprint regression, and an
end-to-end one that writes through `br` and requires ink in that bead's gutter
cell of an actually-rendered `IssueListView`, with a clean row in the same table
as the control. That last one exists because this repo has shipped a table
feature every unit test agreed with and that did nothing in a real build; it was
confirmed to fail with the glyphs blanked.

The two tint tests are gone, and `Table columns` had both of its enumerated sets
updated — deliberately, since both exist to make a change here a conscious act.

One unrelated test moved: `Cell alignment` renders the list at a fixed width and
measures where ink starts in a given column. Twenty more points of columns put
Labels at x=1114 in an 1100pt host, off the right edge, where it drew nothing —
which reads as an alignment failure rather than as a viewport too narrow. It had
about 6pt of itself visible before, so the harness was lucky rather than roomy.
Widened to 1400; the assertion is untouched.

Two follow-ups filed: `vbx-iyy` carries the deleted-row decision above, and
`vbx-uq4` records that nothing regenerates `docs/html/` when a release rewrites
`RELEASES.md` — found because regenerating for this change also pulled in 0.1.2
and 0.1.3, which had been missing from the committed HTML.

---

## 2026-08-23 — A bead-only commit no longer cuts a release (vbx-r0m)

`vbx-r0m` was written down and pushed as PR #52, and shipping it would have
released 0.1.3. `release.yml` advances the version on every merge, and
`version-bump.sh` had no level below patch: a missing `semver:*` label defaults
to patch, so a commit whose whole diff was one added line of
`.beads/issues.jsonl` was about to become a version, a tag and an entry in
`RELEASES.md` describing an issue nobody can install.

The rule now is that a commit touching nothing outside `.beads/` contributes no
level, and a run finding only those exits without tagging. Two details are the
whole of it:

- **The test is the diff, not the subject.** A PR that changes code *and* a bead
  is a real change. The condition is "no file outside `.beads/`", not "any file
  inside it", and there is a test for exactly that shape.
- **Skipped commits are named.** They print as `beads-only`, because a commit
  that silently did not count is indistinguishable from one the script never
  saw — the same argument ADR-013 already makes for announcing the default
  label.

`git show --pretty=format: --name-only` rather than `git diff-tree`, so a root
commit lists its files instead of nothing; a commit with no files at all is
deliberately *not* bead-only, which keeps an unknown case on the path where it
is at least reported.

Checked against real history as well as the synthetic repos: a dry run on this
branch reports `Only bead bookkeeping has landed since 0.1.2`.

Tests: `test_beads_only_does_not_release` in `scripts/test-packaging.py` — eight
assertions covering the bookkeeping-only run, the mixed run where the notes
carry the change and not the bead, and the code-plus-bead commit that still
bumps.

---

## 2026-08-22 — The API cannot issue a Developer ID certificate; the portal can

`signing-setup.sh` was run for real and Apple refused:

    This request is forbidden for security reasons:
    This operation can only be performed by the Account Holder.

Which is what `--check` had warned about, but the warning implied the problem
was the *key's* role and therefore fixable. It is not: Account Holder is not
among the roles a **Team** key can be given, so no team key will ever create a
Developer ID certificate. An *Individual* key made by the Account Holder carries
that person's role and might; worth one attempt, not a plan.

So the script gained the route that always works. `--csr` generates the request
locally — reusing the key and CSR a failed `asc` run already left behind, which
matters because a fresh key would not match a certificate issued for the old
request — and `--import` installs what the portal returns.

`--import` refuses a certificate with no matching private key, and says why. A
`.cer` imported alone is not a signing identity: it appears in the keychain,
`security find-identity` does not list it, and `codesign` cannot use it. That
failure would otherwise surface much later, during a release.

Notarization is unaffected: it has no role restriction, so the Team key already
configured is enough for that half.

---

## 2026-08-22 — Working towards a signed build

Asked whether a signed release was possible yet. It is not, and the reason was
worse than the one on record: `package-app.sh --check` reported "Developer ID
cert in the keychain" while `VBX_DEVELOPER_ID_APP` pointed at an **Apple
Development** certificate. The check grepped for the configured string rather
than the certificate's kind, so it confirmed the string was present, not that it
was usable. There is no Developer ID Application certificate on this machine at
all. (Another session found the same thing and has PR #40 open fixing the check
— left alone rather than duplicated.)

Two blockers, then, both needing the Apple account. What could be done here was
to collapse them into one credential and make the path to it short.

Notarization now accepts an App Store Connect API key as well as a `notarytool`
keychain profile, and prefers it. A profile lives in one login keychain: it
cannot go to CI, cannot be shared, and needs an app-specific password that
exists for no other purpose. An API key is the same credential that issues the
Developer ID certificate, so there is one thing to obtain rather than two.
ADR-017.

`scripts/signing-setup.sh` turns getting the certificate into one command
against `asc`, with a `--check` that names what is missing and a `--dry-run`
that works before any credential exists — which is when reading the plan is
most useful. The key and certificate go to `~/.vbx-signing`, outside the
checkout, because this repository is public.

Proved the rest of the pipeline is not the problem: an ad-hoc
`--dmg --no-notarize` build produced a 50 MB universal disk image, both slices,
signed and verified. The certificate really is the only missing piece.

---

## 2026-08-22 — History loses the filter and sort it never read

`vbx-ec6`, the decision left open when the other seven engine-payload surfaces
had the controls hidden. History was held back because it sits beside the
revision scrubber, and there was a real question about whether it should gain a
filter and sort meaning something in its own terms — narrowing the commit walk,
ordering the correlated beads.

Answered by looking at what it reads: `store.history`, and neither `query` nor
`visibleIssues`. Both controls were as inert there as on Attention or Plan.

Dropped rather than given a meaning. Inventing a feature to justify a control
already on screen is the wrong way round, and nobody has asked what filtering a
history should do. If that need appears it arrives as its own request, with its
own idea of the answer.

`ToolbarControlsTests`' `deferred` set is now empty and stays as a named empty
set, so the next deferral has somewhere to go rather than hiding as a quiet
`true` in the switch.

---

## 2026-08-22 — The three list beads

`vbx-00c`, `vbx-06t`, `vbx-bct`, filed from using the 0.0.5 build and
implemented together because they all touch the same table.

**Alignment** was the interesting one. Reported for the label pills; it was
every hosted column, and a regression from the `NSTableView` move earlier the
same day. One line at the cell rather than ten at the columns. The test measures
leftmost ink, because ink coverage cannot distinguish centred from leading — and
there is a second test asserting the measurement itself discriminates, which is
the guard the vacuous double-click test taught us to write.

**The combined `Blocked/by` column** ships unsortable. A sortable column's
identifier must equal its `SortColumn` raw value, so sorting would have needed a
new enum case *and* a definition of what the order is — by blocks, by
blocked-by, or the sum. None is obviously right and the two single-value columns
already sort, so nothing was invented. Zero renders as `—`, matching those
columns, because "Blocks: —" beside "Blocked/by: 0 / 2" would read as two
different facts about the same number.

**Uncommitted beads** are defined against git rather than tracked by vbx: a
record differing from the same record at `HEAD`, read through the engine's
`snapshot_at`. Nothing stored, so nothing to invalidate when someone runs `br`
in a terminal or checks out a branch. `.git` is watched alongside the bead file,
because a commit moves `HEAD` without touching the export and the existing watch
would never fire. ADR-015 has the rest.

That one needed a fixture that is a real git repository with a commit —
`Fixture.committedStore()` — since `writableStore()` has no history and would
have made the state permanently "unknown". It was the largest single piece, as
the bead predicted.

An existing test earned its keep: it asserted that `type` was the only
identifier not derived from `SortColumn`, and the new column broke it. Rewritten
to state the actual rule — *sortable* columns take their identifier from their
`SortColumn` — so the next unsortable column will not mean editing a test to
keep it passing.

---

## 2026-08-22 — The bead list moved to NSTableView, and titles are editable

Asked whether we were using the wrong widget, given that double-click-to-edit is
ordinary macOS behaviour. The honest answer was no — SwiftUI's `Table` renders
editable cells fine — but it cannot say *which cell* was double-clicked, and
that is the thing more editing needs. So the list is `NSTableView` behind an
`NSViewRepresentable` now, with `clickedRow` and `clickedColumn` doing the work.

Cell appearance stayed SwiftUI, hosted in the cell. That kept the whole visual
layer — chips, pills, badges, metric placeholders — unchanged, and is why the
diff is much smaller than replacing a table usually is.

Title editing is the first thing it buys: double-click a title, the field editor
opens in place, Return commits through `br update --title`. A title full of
quotes, `$` and backticks survives, because the argument vector goes to
`Process` and never through a shell — asserted, since that is the kind of thing
that is fine until someone adds a shell.

Two things fell out of the move. A column is declared once now, so the tests
that used to *parse `IssueListView.swift` as text* to pin column order and
identifiers became ordinary assertions — those parsers had silently matched
nothing the moment the table changed shape, which is how they were noticed. And
`PriorityCell` is deleted; its popover was the mechanism that never worked.

Also fixed on the way: a `Codable` + `RawRepresentable` layout type that
recursed into itself and took the whole test runner down with SIGSEGV. See
BUGS.md — `--no-parallel` is what found it. ADR-014 has the decision.

---

## 2026-08-22 — Two bugs found by running the app, and a third underneath

Both reported from a real build: priority editing missing, and the About window
taking 5+ seconds to open.

Priority editing was present and unreachable. `br` was found and `canEditBeads`
was true, so the gate was not the problem — the double-click was. A gesture on a
`Table` cell never fires, because macOS hands the click to `NSTableView` for row
selection. Moved to the row context menu, which is `Table`'s own mechanism, and
which is where a macOS user looks anyway; the double-click had no affordance at
all on a 30pt column.

The About window was 227 KB of licence text in a single `Text`. Measured at
7.1 s of layout; chunked into a `LazyVStack`, 0.01 s. Text selection was not the
cause, which was worth checking before rewriting anything.

The third bug is the one that explains the first. No test had ever exercised a
real write, and none could have: `br update` against the demo fixture fails
because 13 of its records carry dependency rows without `created_at`, which
`br`'s preflight requires — and it rejects the whole workspace over it. The
fixture's rows now have it, which is what made the end-to-end priority test
possible.

Both fixes were confirmed to fail before they passed: the timing assertion by
forcing the notices back to one chunk, the double-click test by the fact that it
passes at all. See BUGS.md.

---

## 2026-08-22 — The About box's version, actually verified

Asked whether the build version shows in the About window. It does in the real
app — a built bundle carries `0.0.1 (42)`, stamped from the tag — but the
offscreen render showed a blank row where it belongs, and probing confirmed why:
in a test process `Bundle.main` is SwiftPM's helper binary and has no version
keys at all.

The gap that mattered was not the blank row. The version had just become
dynamic, travelling five hops from the git tag to the About box, and nothing
tested the last two. The test whose name promised it did asserted something
else entirely.

`versionLine(from:)` now takes the info dictionary so the formatting is
testable, the header omits the row when there is nothing to show, and the
stamping hop is asserted in the packaging suite against a real bundle. Both new
checks were made to fail first. `inkCoverage(in:)` gained a region so the header
could be measured without the notices pane below it clearing the threshold on
its own. See BUGS.md.

---

## 2026-08-22 — Versions advance from a PR label, and the notes generate themselves

`vbx-xi1`. Picked up after the session that filed it left no worktree and no
branch. It overlaps the version work above deliberately: `scripts/version.sh`
had already made the tag the single source, so what was left was deciding the
next tag and turning the tags into something a user can read.

The decision that shaped it: the bump level cannot come from the commit
subject. Subjects here are prose by house style, and a Conventional Commits
parser reads all 38 of them as no bump. So the level is a `semver:*` label on
the PR — set during review, when the person setting it knows what the change is
— read once by `scripts/version-bump.sh` and written into the annotated tag.
Everything after that reads git alone, which is what lets
`release-notes.py --check` sit in the verify block without reaching the network.

A missing label is a patch *and a printed line saying so*; a silent default is
how a feature ships as a patch. Before 1.0.0 a breaking change bumps MINOR.

`docs/RELEASES.md` is generated, user-facing, and deliberately not a fourth copy
of BUGS.md and WORK_LOG.md. `.github/workflows/release.yml` — this repository's
first workflow — runs the bump on merge and nothing else; it is idempotent
because pushing its own release-notes commit re-triggers it. The `semver:*`
labels still need creating on GitHub. See ADR-013.

---

## 2026-08-22 — Universal builds, a version from the tag, and a cask to paste

`vbx-ttx`, `vbx-j3o`. Two beads that turned out to be one piece of work: a
Homebrew cask cannot be written until the artefact it points at is both
installable everywhere and versioned by something other than a literal.

`lipo -archs` on the built app reported `arm64` and nothing else, so the `.dmg`
would not have launched on an Intel Mac at all. Half the fix already existed and
had never been wired up — `build-engine.sh --universal` was written, and nothing
passed it. Now `--universal` reaches SwiftPM as `--arch arm64 --arch x86_64` for
both products, distribution builds imply it, and both binaries in the bundle are
checked with `lipo -archs` rather than trusted to the flag. That check earned
itself immediately: `lipo` strips the linker's ad-hoc signature when it fuses
the slices, so the local signing step had been failing silently and the bundle's
nested CLI now gets signed first.

`CFBundleShortVersionString` was the literal `0.1.0`. `scripts/version.sh` reads
the git tag instead, with the commit count as the build number, and refuses a
release from a dirty tree or a HEAD that has moved past its tag.

`scripts/release.sh` runs the whole path — tag, universal build, notarize,
verify the ticket stapled, checksum, render the cask — and prints the stanza
ready to paste. Nothing has been published: there is no tagged release and no
tap repository, so `brew install --cask vbx` does not work yet. That is
deliberate and it is written down in the design doc's status rather than implied
by the presence of the script. See ADR-012.

Chased the remaining blockers afterwards rather than leaving them as a list.
`--lint-cask` runs `brew style` on the rendered cask without a build, and found
four real offences the first time: a missing frozen-string comment, "macOS" in a
cask description, mis-grouped stanzas, an unsorted `zap` array. `brew audit`
deliberately is not run — it takes a cask name, which needs an installed tap.

And the reason `package-app.sh --check` reported nothing configured turned out
not to be a missing certificate: `scripts/signing.env` still used the pre-rename
`BVX_` prefix and had been inert since #13. Repaired, with a check that names
the stale prefix instead of falling through to "unconfigured". The Developer ID
certificate was in the keychain all along. What is genuinely still missing is
the notary profile — `xcrun notarytool store-credentials` needs an Apple ID —
and the tap repository.

---

## 2026-08-22 — Launch stopped opening onto an error

`vbx-jo9`. Launching from the Dock always showed "Could not open workspace",
because discovery ended at the current directory and a GUI app's is `/`.
Candidates are probed now rather than opened, the recents list joined the order,
and a launch with nothing to discover lands in the neutral empty state. The
error state is unchanged for anything the user actually chose. See BUGS.md.

---

## 2026-08-22 — The bead list crashed when scrolled

Reported as "vbx crashes when opening workspace of1". It was not about that
workspace, and not about opening: of1 has 327 beads where vbx's own has 38, so
of1 was simply the first list long enough to scroll. `PriorityCell` read its
store with `@EnvironmentObject`, and macOS `Table` builds a cell's subgraph when
the row scrolls into view — a subgraph that does not carry the
`environmentObject` injected around `ContentView`. Every row created after the
first layout pass trapped.

Reproduced in a hosting-view harness before touching anything, which is what
turned an intermittent user-visible crash into a two-line fix: the store is now
handed in, matching what the other nine columns already do.

Swept every other surface for the same shape and found none —
`LazyVStack`/`LazyVGrid` inherit the environment, `Table` is the one container
that does not. See BUGS.md for the sweep and the two regression tests.

---

## 2026-08-22 — An About window carrying the licence notices

`vbx-x18`. The default About panel showed a name and a version while the engine
linked 66 third-party modules, several of which require their notices to travel
with the binary — and one of which requires its rider carried unmodified, with
breach terminating the licence to the engine vbx is built on. None of it
reached a user.

`scripts/build-notices.py` generates `Resources/ACKNOWLEDGEMENTS.md` from
`go.mod` and the module cache; the result is committed and `--check` is in the
verify block. Committed for the same reason as the icon: regenerating needs a
populated module cache, and `build-app.sh` has to bundle a shippable app on a
bare clone. `--check` deliberately validates against `go.mod` rather than
regenerating, so it works on a clone with no cache — which is most of the point.

Three dependencies cannot be handled by reading one licence file, and each is a
real case here rather than a hypothetical:

- **`golang/freetype`** is dual-licensed, FreeType *or* GPLv2. The notices state
  which arm vbx takes, because a reader who is not told assumes the GPL one.
- **`cyphar/filepath-securejoin`** carries three licence files (a summary, BSD-3
  and MPL-2.0). MPL is per-file copyleft, so the notice points at upstream for
  the source of the covered files.
- **`mattn/go-localereader`** ships *no* licence file; its README is the only
  statement of terms, so the README is what is reproduced.

A generator that took the first licence file it found would be wrong about two
of the three, so they are declared rather than discovered.

`build-app.sh` now **fails** rather than warns when the notices are missing: an
icon-less bundle still runs, but a bundle without these is not distributable.

The About window is a `Window` scene, not something a `WorkspaceWindow` owns —
it names the app, and with per-window stores anything a workspace window owned
would multiply. Name and version come from the bundle rather than literals,
which would drift against `build-app.sh` where the real ones are written.

---

## 2026-08-22 — Per-segment tooltips, and one window per workspace

`vbx-2wp`, `vbx-zlu`.

**The view switcher's segments each name their view now** (`vbx-2wp`). The
bead asked whether `.help` on the labels inside the picker reaches the
segments. It does not: with a `.help` on all twelve labels,
`toolTip(forSegment:)` is nil for every one, and the control's own tooltip is
nil too. A segmented picker is one `NSSegmentedControl` and per-segment
tooltips have no SwiftUI surface at all.

Rather than the bead's fallback — replacing the picker with buttons, which
costs its keyboard handling and system styling — the tooltips are written onto
the control through the same AppKit-introspection pattern the column markers
and link cursors already use. The search starts at the nearest ancestor
holding a segmented control rather than at the window, because the toolbar has
three of them and starting at the top would label the wrong one.

**One window per workspace** (`vbx-zlu`). The store moved from the `App` to a
per-window `WorkspaceWindow`. That is the whole change: `WindowGroup` always
made several windows, they simply all rendered one store.

Decisions the bead asked to be resolved, and how:

- **The scene is keyed on the workspace path.** Free state restoration, and
  `openWindow(value:)` raises the window already showing a path instead of
  opening a second one — so a recents entry or a `vbx://` link goes to the
  window that already has it.
- **Commands act on the key window** through `@FocusedValue`, not a captured
  store, and disable themselves when there is no focused window. A menu item
  that silently acted on the wrong window would be worse than a disabled one.
  The export sheet is focused the same way, so ⌘⇧E opens it on the window
  being looked at.
- **`RecentWorkspaces` became app-wide** (`.shared`). Where you have been
  belongs to the person, not to one window, and every window writes the same
  preferences key — without sharing, a workspace opened in one window would be
  missing from the other's menu.
- **The tutorial gets its own store.** It reads `surface` to highlight the
  matching section, and following whichever window was last focused would make
  it jump around while being read.

**Left unresolved, deliberately:** the two Settings toggles — terminal keys and
skip-Phase-2 — are still per-workspace, so Settings binds to the focused
window and says so when there is none. They read like app preferences rather
than workspace state and probably should become exactly that, but changing
where they live is a separate decision from where the store lives.

Multi-window behaviour itself is not assertable headlessly; what the tests pin
is the property the change rests on — two stores share nothing: workspace,
surface, filters, selection and navigation history are all per-store.

---

## 2026-08-22 — Six beads: columns, label filters, and the first write path

`vbx-zu2`, `vbx-lmj`, `vbx-ce2`, `vbx-s0k`, `vbx-jg8`, `vbx-z8a`.

**A Created column** (`vbx-zu2`). Only Created was missing — `Updated` had been
there since the list was built, and `IssueRow.createdKey` plus
`SortColumn.created` already existed, so this was the header nobody had added.

Adding it broke the build in a way worth recording: `@TableColumnBuilder`
accepts **at most ten columns**, and this was the eleventh. The columns are now
split across three builder properties, which also fixed a type-check that had
grown past what the compiler would solve in reasonable time.

**`disabledCustomizationBehavior` does not enforce anything** (`vbx-lmj`). It
governs the menu affordance only. A stored layout marking `id` hidden really
did hide the identifier — measured, not theorised — so the customization is now
sanitised on the way in and out, forcing the protected columns visible. The
menu entry and the enforcement are separate problems and needed separate fixes.

**Filtered label pills are shaded, and double-clicking a pill toggles the
filter** (`vbx-ce2`, `vbx-s0k`). Toggling clears an active recipe: a recipe
writes `query` wholesale, so a filter edited by hand is no longer the recipe's,
and leaving it active would keep the sidebar claiming a recipe that no longer
describes the screen.

**Bead links get a pointer and a tooltip** (`vbx-jg8`). The attributes set in
`vbx-tdk` never arrived: `.link`, colour and underline cross into the backing
`SelectionTextField`, while `appKit.cursor` and `appKit.toolTip` are dropped —
so the tooltip had been silently broken since it was written. `BeadLinkCursors`
adds real cursor and tooltip rects, deriving the ranges from the field's own
`.link` attribute rather than re-deriving them alongside the renderer. A test
asserts the cursor attribute is still absent, so if SwiftUI ever starts
honouring it the overlay can be deleted.

**Priority editing — vbx's first write to bead data** (`vbx-z8a`). It goes
through `br update <id> --priority <n> --json`, run in the workspace directory,
followed by a reload; nothing here touches the JSONL, for the whole-file-export
reason in `BeadWriter`'s header. Editing refuses in two states, each explained
rather than silently inert: `br` not installed, and time travel, where an edit
would write today's data from a view of last week's.

Two findings from validating it against the real binary:

- **`br` cannot operate on the bundled demo fixture at all.** Its records have
  no `created_at`, and `br`'s preflight rejects them — so editing works against
  real workspaces and not against `Fixtures/demo`. The same gap is why the new
  Created column shows an em dash for every fixture bead, which at least
  exercises the missing-date path.
- **The command must run in the workspace root**, not `<workspace>/.beads`:
  `br` discovers `.beads` from its working directory.

`br` is now a runtime dependency for editing, and `BeadWriter.locateBR` checks
the usual install locations as well as `PATH`, because a GUI app launched from
Finder inherits a minimal `PATH` that holds none of them — without which
editing would work from a terminal launch and mysteriously not from the Dock.

---

## 2026-08-21 — Rule confined to the header, and a recents menu

**The hidden-column rule now marks the header only.** Run the full height of
the table it read as a division of the *content* — a coloured wall through the
rows, competing with the data for attention — rather than a note about the
columns. Below the header the boundary is an ordinary hairline, like every
other column edge. The header height is measured from the table's own
`headerView` rather than assumed, because it follows the system's control size.

That change fixed a bug that had shipped with the original: the overlay's hit
region ran the full height too, so a click on a row lying under the boundary
was swallowed and the row simply would not select. Hit-testing now stops at the
header, where the rule actually is.

**A Recent Workspaces submenu** in File, holding the last five, with the
conventional Clear Menu at the bottom. Deliberately not
`NSDocumentController`'s recent-documents list: vbx is not document-based and
what it reopens is a workspace *directory*, so the system list would both
mis-describe the entries and fight the app over which is current.

Three decisions worth keeping:

- **Recorded only after a successful open.** A path that failed to load is not
  somewhere the user has been, and offering it again would reproduce the error.
- **Entries that no longer exist are hidden but not forgotten.** Listing a moved
  folder and letting the click fail is worse than omitting it; deleting it from
  storage would mean an unmounted drive costs the user their history.
- **Re-opening moves an entry up rather than adding it twice**, which is what
  makes the list read as "where I have been" rather than "what I have clicked".

`RecentWorkspaces` takes its `UserDefaults` by injection so the tests never
touch the real preferences — and so two of them cannot see each other's entries
under parallel execution.

---

## 2026-08-21 — The hidden-column marker, after all

Follow-up to `vbx-gsd`, which shipped hiding without the accent rule and
recorded that the rule "cannot be layered on" because SwiftUI's `Table` exposes
no divider API and no column geometry.

**That conclusion was wrong, and the reason is worth keeping.** It was drawn
from SwiftUI's public API alone. On macOS the `Table` is built on a real
`NSTableView` — `SwiftUIOutlineTableView` inside a `ListCoreScrollView` — and
probing it settled three things the public API hides:

- the backing table is reachable by walking the view hierarchy;
- a column hidden through the customization menu **stays** in `tableColumns`
  marked `isHidden`, so a run of hidden columns is detectable and its visible
  neighbours report exact rects;
- `@AppStorage` persists the customization as JSON `Data`, which is what makes
  a hidden layout seedable in a test rather than only reachable by clicking.

So the rule is drawn by an overlay that reads those rects, and a double-click
on it restores exactly the run behind it. Adjacent hidden columns collapse into
one marker, which is what makes "unhide the group" a single action.

The mapping between the two worlds is the header title: SwiftUI assigns the
`NSTableColumn` identifiers UUIDs, not the customization IDs, so the title is
the only stable shared key. A test asserts every declared title has an entry —
without it, a new column could be hidden and never brought back.

**The cost is a dependency on an implementation detail, not a contract.** It is
handled two ways: the overlay fails soft, drawing nothing when no table is
found rather than breaking the list, and a test asserts the hierarchy is still
reachable, so a macOS release that changes it fails loudly instead of the
markers quietly never appearing. The overlay also hit-tests to the rule alone —
without that it would swallow row selection, the header and the context menu,
which is a far worse bug than the one it fixes.

---

## 2026-08-21 — Hideable list columns

`vbx-gsd`. Columns can be hidden and shown from the header's own right-click
menu, and the layout — visibility, order and widths — survives a relaunch.

Almost none of this is hand-written. `TableColumnCustomization` is macOS 14 and
this package targets 14, so one `@AppStorage` binding plus a `customizationID`
per column delivers the menu, the persistence and column reordering together.
Worth recording because the bead was filed asking for a hand-built context
menu: the platform already had it, and checking took one type-check against the
SDK.

Two columns opt out of visibility. **ID** because every context menu, bead link
and URL is keyed by it, and **the type glyph** because it is headerless and
would list as a blank row in the menu.

Hiding the column being sorted by falls back to `.default`, decided in
`SortMode.whenColumnsHidden(_:)` so the rule is testable without a view. The
alternative — leaving the sort pointed at an invisible column — leaves the rows
looking shuffled with nothing on screen to explain it.

The identifiers are a storage contract: they sit in users' preferences once
shipped, so they are derived from `SortColumn` rather than written out twice,
and three source-level tests hold that line — every column has one, none is
duplicated, and only the glyph uses a literal. That is not theoretical
tidiness: the first implementation gave PageRank the `blocks` identifier
through a mis-aimed edit, and the uniqueness test is what caught it.

**Not implemented here: the accent-coloured divider marking hidden groups.**
The reasoning at the time was that SwiftUI's `Table` exposes no divider API and
no column geometry, so it could not be layered on. **Superseded the same day** —
that only held for the public API, and the entry above records what probing the
backing `NSTableView` actually found. Kept as written because the mistake is
the useful part: "the framework has no API for this" was a conclusion about
documentation, not about the framework.

---

## 2026-08-21 — Open panel navigation, and bead selection as navigation

`vbx-kjh`, `vbx-8ea`.

The panel fix is in BUGS.md. Worth repeating here: the guard's own doc comment
stated the AppKit behaviour it depended on, and that statement was wrong. Both
halves of the new rule are now asserted in pairs — enabled *and* refused on OK,
files greyed *and* bead data still offered — because each half alone reads as a
sensible thing to "simplify" later.

**Selecting a bead now records a position** (`vbx-8ea`), reversing the choice
made in `vbx-8lk` a few hours earlier. That choice — refresh the current
position in place, because `j`/`k` browsing is not navigation — left back
unable to return to the bead just read, which is the commonest thing to want
back for.

The objection behind it was still real: with a twenty-position cap, key repeat
would evict every surface position within a screenful. So a *run* of selections
inside `navigationCoalesceWindow` (0.5 s) collapses into the position it ends
on, and back leaves the whole run in one step. Both behaviours are tested, and
the clock is injectable so the run test is deterministic rather than racing a
real interval.

One robustness point found by that test: the window is a half-open range, not a
bare `<`. A negative interval means the clock moved backwards — an NTP step, or
a test installing its own clock — and treating that as "the same run" silently
merges positions. Recording is the harmless reading.

---

## 2026-08-21 — Filters reset on a workspace switch

`vbx-ozd`. See BUGS.md. Opening a second workspace inherited the first one's
filters, and because labels, assignees, repo names and a recipe's ids are
workspace-specific strings, the new workspace typically came up empty with
nothing on screen explaining why.

The reset is gated on the resolved source changing rather than run on every
`open`, and it sits before `refreshAll()` so the first render is already
unfiltered. `surface` is left alone on purpose — it is not a filter — and there
is a test pinning that, so the exclusion reads as a decision rather than an
oversight.

---

## 2026-08-21 — Five open beads: list columns, link affordances, view history

`bvx-iyc`, `bvx-4xw`, `vbx-tdk`, `vbx-8lk`, `bvx-hsv`. Four UI changes and one
parity bug, landed together.

**Priority column moved after ID** (`bvx-iyc`) and **labels drawn as pills**
(`bvx-4xw`). The pill fill is 0.18 rather than the 0.12 `StatusChip` uses,
because that chip's tint is *coloured* while a label's is grey: measured
against the window background, a neutral capsule at 0.12 scores the same ink as
bare text (0.049 vs 0.043) — it renders, it just cannot be seen. The test
compares pill against bare text instead of a fixed threshold, which is the only
form that catches this.

SwiftUI's `Table` exposes no list of its columns, so the column order is pinned
by reading `IssueListView.swift` in the test. Unusual, but the order is exactly
what an unrelated edit reshuffles unnoticed.

**Bead-link affordances** (`vbx-tdk`). Linked ids already drew in the accent
colour — SwiftUI does that for any `.link` — so the visible gap was narrower
than the bead assumed. Added an explicit tint (so the styling does not depend
on the rendering context), an underline, and a pointing-hand cursor.
`.pointerStyle(.link)` is macOS 15 and this package targets 14, so the cursor
rides as an `appKit.cursor` attribute on the linked range — precise, unlike an
`onHover` over the whole `Text`. Whether AppKit honours that attribute inside a
SwiftUI `Text` is not assertable headlessly; the tests pin that the attribute is
set on exactly the linked run, and the runtime behaviour wants a look in the
running app.

**Navigation history** (`vbx-8lk`). Twenty positions, back/forward at the
leading end of the toolbar. A position is surface *plus* focused bead: following
a bead link changes selection without changing surface, and that is the move
back exists to undo. Row browsing (`j`/`k`, a table click) updates the current
position in place instead of pushing one — pushing per row would evict all
twenty within a screenful — while `select(id:)`, the deliberate jump, pushes.
The cursor rules are what make forward work: back moves a cursor rather than
popping, a new move mid-history truncates the forward branch, and restoring
never re-records.

**Triage staleness parity** (`bvx-hsv`) — see BUGS.md. The bead carried only a
title, so the divergence was found by running vbx and bv side by side over
purpose-built repositories until they disagreed.

---

## 2026-08-21 — Licence: MIT with an AI training rider

The repo had no `LICENSE` at all, which defaults to all rights reserved and
leaves anyone reading the public source unsure whether they may build it. It now
carries the unmodified MIT grant plus a rider that reserves one use: feeding the
source to model training, fine-tuning, distillation, RAG indexing or corpus
construction. The rider is written as a narrowing condition on the MIT grant and
says so in its own text, so nobody mistakes the result for OSI-approved MIT —
the file's title is "MIT License with AI Training Rider" rather than "MIT
License".

Two carve-outs keep it from over-reaching: using an AI assistant while working
on or with vbx is explicitly permitted, as is a model reading the source
transiently at inference time without retaining it. The restriction is about
corpora, not tools.

A closing section states what the licence does *not* cover — the Go modules in
`Engine/bridge/go.mod`, and beads_viewer, whose engine vbx links unmodified.
Those keep their own terms. Copyright is held by Michel Onstein.

---

## 2026-08-20 — App icon

vbx had no `CFBundleIconFile` and no `.icns`, so it took the generic macOS
placeholder in the Dock. Nothing upstream was reusable: `bv` has no mark at all,
`br` has an AI-drawn robot illustration that will not scale to 32px, and beads
itself has only the teal "bd" tile Docusaurus scaffolds as a default favicon.
The beaded chain from `br`'s illustration was the one idea worth keeping.

The mark is four white beads on a curved strand with a teal X tucked into the
bottom-right corner, on a near-black slate body. Artwork is generated by
`scripts/make-icon.py` — bead centres are sampled at equal arc length along one
quadratic Bézier, so spacing stays even as the curve flattens — and
`scripts/build-icon.sh` rasterises the ten representations into
`Resources/vbx.icns`. Three palettes were rendered at 512/128/64/32/16px before
graphite was chosen; `--variants` regenerates them. ADR-008 records why the
`.icns` is committed when the engine archive is not.

The same run also emits `docs/images/vbx-icon.png`, the README's hero image, so
it cannot be left behind when the artwork changes — a test asserts it is
pixel-identical to the icon's 512px representation.

`AppIconTests.swift` measures edge density inside the icon body per
representation. Both failure modes were confirmed to fail the suite before the
thresholds were fixed: a gradient tile with no artwork on it, and artwork
bleeding into the transparent squircle margin that macOS clips. The first pass
missed the flat tile entirely — colour-diversity ink coverage counted the
transparent margin as ink — which is why the measure is local contrast instead.

Tests: 336 → 341 Swift.

---

## 2026-08-20 — Signed distribution: a notarized .dmg and an App Store .pkg

`scripts/package-app.sh` signs and packages the app for both channels;
`build-app.sh --release --dmg` and `--app-store` build the bundle and hand off
to it. `--check` reports what is configured and which channel is ready,
`--dry-run` prints the plan without running anything.

**The channels ship different apps** (ADR-010). Developer ID is unsandboxed,
hardened-runtime, keeps `vbx-cli` and the shell hooks. The App Store build is
sandboxed, embeds the provisioning profile, and *removes* `vbx-cli` — a
sandboxed app cannot symlink it into `/usr/local/bin`, so shipping it would put
an unusable binary in the bundle. Packaging always works on a staged copy, so an
`--app-store` run cannot quietly delete the CLI from the developer's own build.

**Nothing account-specific is in the repository** (ADR-009), which is the part
that needed care rather than typing. Configuration is a gitignored
`scripts/signing.env` or the environment; the App Store entitlements are a
template expanded into `.build/dist/` at mode 600, because
`com.apple.application-identifier` must contain the Team ID verbatim; and every
line the script prints goes through `redact`, since `codesign -dvvv` and
`security find-identity` echo the Team ID and build logs get pasted into public
issues.

`scripts/test-packaging.py` — 65 checks — drives the real script with fabricated
credentials and asserts they do not come back out. It found two bugs that
review would not have:

- **Masking order.** A certificate name contains the Team ID, so masking the
  Team ID first left a string that no longer matched the full name, and the
  developer's *name* survived into the log. Longest first.
- **Short values.** The ad-hoc identity is a single `-`; masking it replaced
  every hyphen in the output, turning flags and paths into
  `<DEVELOPER_ID_APP>`. Only values of six characters or more are masked.

It also scans every tracked file for the values configured locally, and says so
when there is no configuration to check against rather than passing silently.

Verified end to end with an ad-hoc signature (`VBX_DEVELOPER_ID_APP=-`): a real
26 MB `.dmg` that mounts, carries a valid signature inside and out, and an App
Store bundle that signs with the expanded entitlements and drops the CLI. Both
scripts were checked under `/bin/bash` 3.2, not just the Homebrew bash 5.

Still not built, and now said so in §17: the universal binary, the Sparkle
appcast, and the Homebrew cask.

---

## 2026-08-20 — List multi-selection, a row context menu, and an Open-panel guard

Three beads (`vbx-jpn`, `vbx-tlv`, `vbx-roq`).

**Multi-selection.** `ProjectStore.selectedID` became `selection: Set<Issue.ID>`
plus a derived `focusedID`. Everything that follows the cursor — the inspector,
the graph, history — binds to `focusedID`, so a multi-row selection does not
leave those surfaces guessing which of several beads they are describing. The
focus rule is "the row just added, or the first survivor when the focused one
leaves the selection", which keeps a filter change or a recipe from blanking the
inspector.

**Context menu.** Attached with `.contextMenu(forSelectionType:)`, which is what
makes "the selected beads, or the one right-clicked when it is not selected"
fall out of AppKit rather than being reconstructed from mouse position. The menu
is structured around none / one / several from the start. First item is Copy ID;
several ids join with `", "` **in screen order**, since a `Set` iterates in hash
order and the same action could otherwise put two different strings on the
clipboard.

**Open-panel guard.** `vbx_probe` — a new, session-less C entry point — answers
"could this path be opened?" without loading it, and `OpenPanelGuard` is an
`NSOpenSavePanelDelegate` over it. The answer comes from the same discovery code
`open` runs, so the panel and the loader cannot disagree.

The literal rule (a folder containing `.beads`) is not the rule implemented,
because it is wrong in both directions: it would refuse a multi-repository
workspace root, which holds `.bv/workspace.yaml` while its `.beads` directories
live in the repositories below it, and it would accept a folder below a project
root — discovery does *not* walk upwards, so opening that fails. Greying is
advisory; `panel(_:validate:)` is the actual gate, because a path typed into
Go-to-folder never passes through `shouldEnable`.

336 Swift tests, Go suite green, parity 9 matched / 0 differed.

---

## 2026-08-19 — Markdown in the bead detail view

The inspector renders a bead's description as Markdown when it contains any:
headings, paragraphs, bullet and numbered lists, fenced code with a language
label, blockquotes, rules, and inline emphasis / code / links.

Detection is deliberately conservative — bead prose is full of identifiers like
`data_hash`, so single underscores are not treated as emphasis and plain prose
renders verbatim. Parsing lives in `VBXCore` (pure, 24 tests); rendering is
`MarkdownText` in `VBXUI`.

Two bugs found by looking at the snapshots: a greedy blockquote rule, and
soft line breaks rendered as hard ones. Both logged in BUGS.md.

---

## 2026-08-19 — Conventions compliance pass

Brought the repo in line with the global conventions after re-reading them.

- Renamed `docs/vbx-design.md` → `docs/VBX_DESIGN.md` and
  `docs/feature-parity.md` → `docs/FEATURE_PARITY.md`, updating every reference
  (both docs' cross-links, `README.md`, `docs/README.md`,
  `scripts/build-docs.py` nav order) and regenerating `docs/html`.
- Converted the two remaining ASCII diagrams to Mermaid: the window-anatomy
  wireframe in the design doc, and the architecture chain in `README.md`. The
  directory listings stay as plain code blocks, which the rule allows.
- Added the project `CLAUDE.md` document index.
- Added `docs/project_notes/` (BUGS, DECISIONS, KEY_FACTS, WORK_LOG).
- Added the missing regression test for the inspector unblocks bug
  (`UnblocksCacheTests`, 5 tests).
- Updated `Status:` lines and the parity matrix to match what is actually built.

---

## 2026-08-19 — Offscreen view snapshot tests

12 tests rendering every view to PNG. Caught three real defects: scrolling views
rendering blank under `ImageRenderer`, dead gaps in the Insights grid from
`LazyVGrid` row alignment, and the inspector reporting Unblocks 0 for a bead
that unblocks six. Views moved to a `VBXUI` library so tests can import them.

## 2026-08-19 — Triage recommendations

Scored recommendations with the engine's reasoning, quick wins, and blockers to
clear, in the Insights dashboard. Gated on `hasPhase2Values`, since the score
derives from PageRank and betweenness.

## 2026-08-19 — Markdown report export

bv's `pkg/export` wired through the bridge, so the report is byte-identical to
`bv --export-md`. Available from the File menu, `vbx-cli export-md`, and the
engine's `export_markdown`. Archive grew 24 MB → 29 MB.

## 2026-08-19 — Live reload and label analytics

FSEvents watching the containing directory (atomic renames defeat a
descriptor-level watch), debounced at 200 ms, with a content-hash gate so an
incidental touch costs one parse and no analysis. Labels dashboard over the
engine's `label_health`.

## 2026-08-19 — vbx implemented

Native macOS app over bv's Go engine via `c-archive` and a C ABI. Seven views,
inspector, filters, sorting, fuzzy search, bv's single-key bindings alongside
native menu shortcuts, and a CLI with a `doctor` self-check. ~6,200 lines of
implementation.

## 2026-08-19 — Design document

`docs/VBX_DESIGN.md` and `docs/FEATURE_PARITY.md`, derived from a study of
upstream bv, plus a static HTML build with vendored Mermaid.

## 2026-08-20 — The remainder of vbx

Closed all sixteen open beads. Highlights, in the order they landed:

- **vbx-ee7** Markdown tables — parsed and rendered; the bug was that
  `joinSoftWrapped` collapsed rows onto one line.
- **vbx-8y4** Bead ids in prose link to their bead, membership-driven so no id
  format is hardcoded and a stale id stays plain text.
- **vbx-6qy** Column-header sorting, sharing one sort value with the toolbar
  and bv's `s` cycle so they cannot disagree.
- **vbx-8ou** Git correlation without a `git` subprocess (ADR-006), reading the
  object store with go-git and feeding bv's own pure analyses.
- **vbx-dpz** Flow matrix and attention views.
- **vbx-v49** History view: commits, timeline, causality, files, hotspots,
  orphans, and confirm/reject feedback.
- **vbx-hai** Time travel with per-bead diff badges.
- **vbx-k1s** Alerts, baselines and drift.
- **vbx-k51** Recipes, written to bv's own `.bv/recipes.yaml`.
- **vbx-k06** Sprint dashboard with burndown and capacity.
- **vbx-6w3** Hybrid search with live weights and score breakdowns.
- **vbx-e3y** Multi-repository workspaces.
- **vbx-1gn** App Intents, `vbx://`, Spotlight, CLI installer.
- **vbx-pk8** Static site export with in-process GitHub Pages deployment.
- **vbx-erx** Interactive tutorial.
- **vbx-fl1** Robot-protocol parity: a pure-Go TOON encoder (ADR-007) and a
  parity harness diffing `vbx-cli` against `bv`.

The parity harness earned its place immediately: it caught that vbx's triage
scores disagreed with bv's, because bv feeds a bounded git-history report into
the scorer and vbx did not. That is now fixed, and nine commands compare byte
for byte.

Tests: 104 → 304 Swift, plus a substantially expanded Go suite.

## 2026-08-24 — The recipe editor opened empty

Clicking **New recipe…** opened a dialog that stayed blank for about twenty
seconds. The sheet was presented by a flag written beside the recipe it edits,
and SwiftUI built its content from a body that had not yet seen the recipe — so
it opened at 100×80 with an `EmptyView` inside and waited for an unrelated
redraw. Now `sheet(item:)`, here and for `HistoryView`'s patch sheet, which had
the same shape. `RecipeEditorPresentationTests` clicks the real row and asserts
the sheet's size. See BUGS.md, 2026-08-24.

## 2026-08-26 — The packaging test cut a real release

`test-packaging.py` ended its release-script section by running `release.sh
--tag 99.0.0` and assuming the environment would refuse it. On a configured
machine with a clean tree it did not: every verify run built, signed, notarized
and tagged a fake 99.0.0. The check now points at a signing config that does not
exist, so the refusal is a property of the run, and asserts no tag is left
behind. `release.sh` also takes back a tag it created when the release does not
finish, so a failed or interrupted release no longer spends the version. See
BUGS.md, 2026-08-26.

## 2026-08-26 — vbx-d9p: external bead changes reach an open window

`startWatching()` returned early while any watch was running, so opening a
second workspace left the FSEvents stream on the first — the window showed one
workspace and vbx watched another. Dropped the guard, and stopped the `.git`
watch when the new workspace is in no repository. Three tests cover the join
the existing watcher and reload tests each half-covered, and the before/after
was confirmed in the running app. See BUGS.md, 2026-08-26.
