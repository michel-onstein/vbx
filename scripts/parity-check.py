#!/usr/bin/env python3
"""Diff vbx-cli's robot output against bv's, command by command.

The point of this script is that it makes "vbx agrees with bv" a checked claim
rather than an assertion. It runs both binaries over the same workspace and
compares the substantive payloads.

Two things make a naive diff useless, and both are handled explicitly rather
than by loosening the comparison until it passes:

*Volatile fields.* A timestamp, a wall-clock duration or an absolute path
differs between two runs of the *same* binary. Those keys are enumerated in
VOLATILE_KEYS and stripped from both sides before comparing (the path- and
build-identity ones, TOP_LEVEL_VOLATILE_KEYS, only from the top level: nested
they are data). The list is
deliberately short and specific: dropping `data_hash` would hide exactly the
class of bug this script exists to catch.

Every analysis reads SOURCE_DATE_EPOCH as "now" — triage, priority, label
health, alerts and the rest, in bv 0.23+ and in vbx alike — so pinning it makes
staleness deterministic on both sides. Floats are still compared with a
relative tolerance rather than rounded — rounding has boundaries, and values
landing either side of one compare unequal however close they are.

*Different envelopes.* bv wraps most payloads in a header that vbx returns
bare — `bv --robot-label-flow` yields `{generated_at, data_hash, flow, …}`
where vbx yields the flow itself. Rather than pretend those are equal, each
command declares which subtree to compare on each side. Where vbx does carry
the envelope it carries bv's provenance keys too, except the two listed in
ENVELOPE_ONLY_KEYS with their reasons — one list for every command.

*Declared differences.* A difference that is a decision rather than a bug
is listed in DECLARED_DIFFERENCES, scoped to one fixture, one command and one
exact path, and reported as `declared` — never as a match. None is declared
since bv 0.26, which reads a br beads.db in full (ADR-024's lossy read went). The same paths are compared on every other fixture, any
other difference still fails, and a declaration that stops firing fails too.

*More than one workspace.* The demo fixture exercises none of the readiness
and blocking cases bv 0.25 changed — custom statuses, `waits-for` and
`conditional-blocks`, `defer_until`, a missing blocker, parent-child gating, a
tombstoned blocker — which is how numbers moved under the engine bump while
every check stayed green. So the run covers every workspace in FIXTURES: the
demo, `Fixtures/readiness`, the same readiness beads as a `beads.db`, built
at run time by `build_sqlite_workspace` because vbx reads SQLite through its
own loader rather than bv's, `Fixtures/sprints`, the only one with sprints
for the burndown and sprint commands to read, and `Fixtures/feedback` and
`Fixtures/feedback-few`, the only ones with a triage feedback file — one with
enough verdicts for bv to apply its weights and one without, and
`Fixtures/search`, whose text buries a bead below a query for its own id — the
case bv's guaranteed exact-id hit exists for — and which runs only the search
comparisons, and `Fixtures/dropped`, as JSONL and as a beads.db, whose
malformed line and invalid record make every envelope carry `load_stats`,
and `Fixtures/dropped-workspace`, two repositories under one
`.bv/workspace.yaml` with a malformed line in one member, which runs only the
workspace claim-gate comparisons, and the same workspace with a `.beads` at
its root, for which graph discovery takes from the root, a member and a plain
folder below it (vbx-1y5). Both are copied out of this repository first, since
inside it discovery reaches the repository's own `.beads`. Last, `history`, a
git repository built at run time with deterministic commits and a drift
baseline bv saves into it, for the diff and drift comparisons (vbx-9gl), and
`history (vbx baseline)`, the same with the baseline vbx-cli saves (vbx-6s8),
`history (workspace)`, two members each with its own git history under one
`.bv/workspace.yaml`, for the export bundles' merged history (vbx-ym8e),
for the history-correlation commands over a workspace (vbx-njl2),
for `--robot-commit` and the correlation verdicts there (vbx-0o1z),
and for the members' sprints, which the sprint commands and `sprints.json`
read from every member (vbx-4o5u), and the dropped records and dropped workspace again, reached through a symlink
with PWD spelled through it, so a path either binary prints from the working
directory is compared as spelled (vbx-9g1). Every binary runs with PWD set to
its working directory, as a shell would set it.
`--workspace` narrows the run to one: a path, or a FIXTURES name.

Each differing command reports its first difference and how many more there
are; `--verbose` lists every one.

*Which bv.* The comparison is only meaningful against the bv the engine is
built on — the beads_viewer version in Engine/bridge/go.mod. A bv from another
release disagrees wherever upstream changed its output between the two, and
every such change reads as a vbx bug. So the run reads `bv --version` first
and, when it does not match (or cannot be read), says so at the top and in the
summary, naming both versions and the binary's path, and compares nothing:
every command is reported as skipped and the run exits 1. A missing bv is
skipped too, but exits 0 as before — nothing was claimed either way.
`--allow-bv-mismatch` runs the comparisons anyway, still under the warning,
for deliberately measuring what an upgrade would change.

Exit status is 0 when every comparable command agrees, 1 when any differs.
Commands bv does not have, and commands vbx has not implemented, are reported
as coverage gaps rather than silently skipped — a harness that only checks the
easy half is worse than none.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import math
import os
import re
import shutil
import sqlite3
import subprocess
import sys
import tempfile
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from typing import Callable, NamedTuple

# The compact twin of the `history (workspace)` fixture (FIXTURES says why).
COMPACT_WORKSPACE = "history (workspace, compact)"

# The workspaces every default run covers. A `sqlite` entry is the named
# fixture's JSONL rebuilt as a beads.db in a temporary directory, so the run
# reaches the SQLite loader too: vbx carries its own (Engine/bridge/engine/
# sqlite.go, since bv's is internal), and a JSONL-only check cannot see it.
FIXTURES = [
    {"name": "demo", "workspace": "Fixtures/demo"},
    {"name": "readiness", "workspace": "Fixtures/readiness"},
    {"name": "readiness (beads.db)", "workspace": "Fixtures/readiness", "sqlite": True},
    # Sprints of its own rather than in the demo, whose numbers every other
    # comparison depends on. Sprint 2 spans PINNED_CLOCK and holds a bead of
    # each at-risk signal, a reopened bead with a stale closed_at, a tombstone
    # and an id no bead has.
    {"name": "sprints", "workspace": "Fixtures/sprints"},
    # Triage feedback (.beads/feedback.json), which bv applies to triage, next
    # and priority once it holds MinFeedbackSamples (3) verdicts. The same
    # beads twice: with four verdicts, whose weights put fb-5 above the hub
    # fb-1, and with two, which bv reports but does not apply (vbx-5ba).
    {"name": "feedback", "workspace": "Fixtures/feedback"},
    {"name": "feedback-few", "workspace": "Fixtures/feedback-few"},
    # Search beads (vbx-52c): decoys whose text is all "tax 7", which bury the
    # bead whose id is tax-7 below the text top-K, and two ids that differ
    # only in case. Built for --robot-search alone, so it is `only_named`:
    # just the comparisons whose `only` names it run here, and every other is
    # reported skipped rather than compared over beads not made for it.
    {"name": "search", "workspace": "Fixtures/search", "only_named": True},
    # The demo's beads in a temporary directory beside two recipe files
    # (RECIPE_FILES): one in .beads/recipes, which bv loads by name, and one
    # outside it, reached only by its path. Built here rather than committed,
    # because a recipe in the demo would change what the app lists there.
    # `only_named`: only the recipe-scope comparisons run over it (vbx-7d5).
    {"name": "recipes", "workspace": "Fixtures/demo", "recipes": True, "only_named": True},
    # Dropped records (vbx-dv5): four valid beads, a line cut off mid-record
    # and a record whose updated_at precedes its created_at. Every command
    # runs over it, so each envelope bv gives `load_stats` is compared — the
    # clean fixtures above prove the key stays absent when nothing dropped.
    # As a beads.db the malformed line never becomes a row, and the invalid
    # one is dropped by the SQLite loaders instead. The feedback and export
    # runs compare stderr, where bv prints the JSONL loader's warnings outside
    # robot mode, and the beads.db's none (vbx-1l6).
    {"name": "dropped", "workspace": "Fixtures/dropped"},
    {"name": "dropped (beads.db)", "workspace": "Fixtures/dropped", "sqlite": True},
    # A multi-repository workspace whose `web` member holds a line cut off
    # mid-record (vbx-koc). bv withholds every claim when any member dropped a
    # record, not only when one failed to load; vbx used to count only the
    # failures. `only_named`: just the claim-gate comparisons run over it.
    # `outside_checkout`: copied out of this repository first, because from
    # inside it both binaries' discovery reaches the repository's own `.beads`
    # and never the workspace (vbx-1y5).
    {"name": "dropped (workspace)", "workspace": "Fixtures/dropped-workspace",
     "only_named": True, "outside_checkout": True},
    # The same workspace with a `.beads` of its own at the root and a plain
    # `notes/` folder: the layout where bv 0.25's precedence and vbx's old
    # workspace-first rule parted (vbx-1y5, ADR-026). Built outside this
    # repository by build_discovery_workspace; the discovery comparisons run
    # over it from the root, from a member and from `notes/`.
    {"name": "discovery", "workspace": "Fixtures/dropped-workspace",
     "only_named": True, "discovery": True},
    # A git repository built at run time by build_history_workspace, with a
    # drift baseline bv saves into it (vbx-9gl): the fixture --robot-diff and
    # --robot-drift need, unscoped and under each scope. `only_named`.
    {"name": "history", "history": True, "only_named": True},
    # The same repository with the baseline saved by vbx-cli instead (vbx-6s8):
    # bv's --check-drift reading vbx's file, as `history` has vbx reading bv's.
    {"name": "history (vbx baseline)", "history": True, "only_named": True,
     "vbx_baseline": True},
    # The same repository with its working-tree JSONL replaced by a beads.db:
    # bv 0.26 walks the history git recorded, where 0.25 had no beads file to
    # follow (vbx-tgb).
    {"name": "history (beads.db only)", "history": True, "only_named": True,
     "beads_db_only": True},
    # Two members under one `.bv/workspace.yaml`, each its own git repository,
    # built at run time by build_workspace_history (vbx-ym8e): the export
    # bundles' history.json, which bv merges from each member's report, and
    # the history-correlation commands, which read the same report (vbx-njl2).
    {"name": "history (workspace)", "workspace_history": True, "only_named": True},
    # The same workspace with its beads written compactly, `"id":"x"`, as br
    # writes them (vbx-3q2e): bv's --bead-history finds a bead's commits on a
    # small beads file with `git log -G'"id":\s*"<id>"'`, and the macOS regex
    # git uses reads `\s` as a literal s, which the `"id": "x"` of the other
    # fixtures never matches — bv's events there are empty. Compact, `\s*`
    # matches nothing and bv finds them. Its own fixture, because the bytes
    # change every commit's sha and the workspace's --robot-commit runs name
    # shas. `only_named`: just the --bead-history runs.
    {"name": COMPACT_WORKSPACE, "workspace_history": True, "compact": True, "only_named": True},
    # The dropped fixtures again, each copied out of this repository and
    # reached through a symlink (vbx-9g1): both binaries run with the link as
    # their working directory and $PWD spelled through it, as from a shell
    # that cd'd into it. bv's os.Getwd keeps that spelling, so every path it
    # prints from the working directory names the link — source_path, and the
    # workspace discovery notice an export prints. vbx-cli used to resolve the
    # link (getcwd), so on macOS it printed /private/var/… where bv printed
    # /var/…. Neither side's path is rewritten: the spelling is what is
    # compared. `only_named`: the source_path and export comparisons name them.
    {"name": "dropped (symlinked)", "workspace": "Fixtures/dropped",
     "only_named": True, "symlinked": True},
    {"name": "dropped (workspace, symlinked)", "workspace": "Fixtures/dropped-workspace",
     "only_named": True, "symlinked": True},
]
SYMLINKED = {fixture["name"] for fixture in FIXTURES if fixture.get("symlinked")}

# The recipe files of the `recipes` fixture, by path relative to the
# workspace — which is both binaries' working directory, so the path recipe is
# given exactly as written here. `ui-open` is a project-file recipe, filtering
# on status and a label. `hub-first.yml` sorts on PageRank, so its metrics
# must be the whole source's, and caps at four, so the selection is cut.
RECIPE_FILES = {
    ".beads/recipes/ui-open.yaml":
        "name: ui-open\ndescription: Open UI work\n"
        "filters:\n  status: [open]\n  tags: [ui]\nsort:\n  field: priority\n",
    "hub-first.yml":
        "name: hub-first\ndescription: The most central unfinished beads\n"
        "filters:\n  status: [open, in_progress, blocked]\n"
        "sort:\n  field: pagerank\n  direction: desc\nview:\n  max_items: 4\n",
    # Closed beads of priority 3: the demo holds none, so under a --graph-root
    # it selects nothing and bv falls back to matching the root against the
    # recipe's status and domain filters (vbx-ibc9).
    "closed-p3.yml":
        "name: closed-p3\ndescription: Closed P3 beads\n"
        "filters:\n  status: [closed]\n  priority: [3]\n",
    # Domain filters on type, assignee and repo, which the beads a pick is
    # credited with unblocking must honour too (vbx-n8pu): only vbx-3 is
    # michel's and unfinished, so bv credits it with what it unblocks among
    # michel's beads alone.
    "mine.yml":
        "name: mine\ndescription: Michel's unfinished features and tasks\n"
        "filters:\n  status: [open, in_progress]\n  type: [feature, task]\n"
        "  assignee: [michel]\n  repo: [vbx]\n",
}

# br's issues columns, in br's order. A beads.db built here has the column
# shape a real one has — including the ones neither loader reads — so a loader
# that silently skips a column (defer_until) or filters on one (deleted_at) is
# exercised exactly as it would be on a user's database.
BR_ISSUE_COLUMNS = [
    "id", "content_hash", "title", "description", "design", "acceptance_criteria",
    "notes", "status", "priority", "issue_type", "assignee", "owner",
    "estimated_minutes", "created_at", "created_by", "updated_at", "closed_at",
    "close_reason", "closed_by_session", "due_at", "defer_until", "external_ref",
    "source_system", "source_repo", "deleted_at", "deleted_by", "delete_reason",
    "original_type", "compaction_level", "compacted_at", "compacted_at_commit",
    "original_size", "sender", "ephemeral", "pinned", "is_template",
    "source_repo_path", "agent_context", "prerequisites",
]

# Both binaries read SOURCE_DATE_EPOCH as "now". Pinning it is what makes the
# comparison exact: staleness is measured from the current instant, so two
# processes a second apart legitimately disagree in the sixth decimal — and a
# tolerance wide enough to absorb that is wide enough to hide a real
# difference. The value is after the fixture's bead dates, so staleness is a
# real number rather than uniformly zero.
PINNED_CLOCK = "1788000000"  # 2026-08-29T10:40:00Z

# Keys whose values legitimately differ between two runs. Nothing derived from
# the bead data belongs here.
VOLATILE_KEYS = {
    "generated_at",  # wall clock
    "computed_at",  # wall clock
    "detected_at",  # wall clock
    "loaded_at",  # wall clock
    "compute_time_ms",  # timing
    "ms",  # timing
    "elapsed_ms",  # timing
    "duration_ms",  # timing: each history strategy's run time
    "usage_hints",  # prose, tuned per tool
    "commands",  # copy-paste helpers naming the tool itself
    "history_status",  # depends on whether a git walk was reachable
}

# Volatile keys whose *presence* is still compared, on the whole output: the
# value differs per run, but a payload bv stamps and vbx does not is a gap.
PRESENCE_CHECKED_KEYS = {"generated_at"}

# Keys that are volatile only on the payload itself, where they name the
# run: an absolute path or a build. Nested, the same names are data — a
# correlated commit's `files[].path`, an orphan window's `source` — and
# dropping them there is how a wrong path read as a match (vbx-9z25).
TOP_LEVEL_VOLATILE_KEYS = {
    "source",  # absolute path
    "path",  # absolute path
    "config_path",  # absolute path
    "index_path",  # absolute path
    "output_dir",  # absolute path
    "version",  # build identity
    "contract_version",  # build identity
}

# bv envelope keys vbx deliberately does not emit, each with its reason. This
# is the only place the harness drops a key for being bv's alone, and it
# applies to every command: each is removed from the top level of both whole
# outputs before any subtree is taken. A nested key of the same name is data
# and is still compared.
#
# The rest of bv 0.25's provenance envelope — output_format, source_path,
# source_kind, scope_hash — vbx ports (ADR-023), so it is compared like any
# other field. Where vbx and bv read different sources in the same workspace,
# those keys differ honestly: vbx keeps its own source choice (ADR-024).
ENVELOPE_ONLY_KEYS = {
    "source_authority": "bv's multi-source selection report (freshness ranking,"
                        " stale fallback); vbx ranks no sources (ADR-024), ADR-023",
    "authority_hash": "a hash of source_authority, so it goes wherever that goes",
}

# Differences vbx accepts rather than fixes, each scoped to one fixture, one
# command and one exact difference path, with its reason. This is the only
# place the harness tolerates a difference in data: a declared path is ignored
# on its own fixture and compared everywhere else, and any other difference on
# that fixture still fails. Each one is reported as `declared`, never as a
# match, and a declaration that stops firing fails the run — that is the
# signal to revisit the decision behind it.
#
# Empty since bv 0.26. Every entry used to be ADR-024's: bv 0.25.2 read a br
# beads.db through a lossy fallback, so the fingerprint and the closed-time
# velocity differed by design. bv 0.26 reads every column, the declarations
# stopped firing, and they went (vbx-rst).
DECLARED_DIFFERENCES: dict[str, dict[tuple[str, str], str]] = {}


def difference_path(difference: str) -> str:
    """The path a describe_differences line is about — the text before ': '."""
    return difference.split(": ", 1)[0]


def split_declared(differences: list[str], fixture: str, command: str
                   ) -> tuple[list[str], list[tuple[str, str]], list[str]]:
    """Separates one command's differences into undeclared and declared.

    Returns (undeclared, declared, stale): `declared` pairs each difference
    with its reason, and `stale` lists the paths declared for this fixture and
    command that did not differ — a declaration that no longer fires.
    """
    declarations = {
        path: reason
        for (name, path), reason in DECLARED_DIFFERENCES.get(fixture, {}).items()
        if name == command
    }
    undeclared: list[str] = []
    declared: list[tuple[str, str]] = []
    fired: set[str] = set()
    for difference in differences:
        path = difference_path(difference)
        if path in declarations:
            declared.append((difference, declarations[path]))
            fired.add(path)
        else:
            undeclared.append(difference)
    stale = sorted(set(declarations) - fired)
    return undeclared, declared, stale

# Go's zero time.Time as bv's JSON encoder writes it. See strip_bv_zero_times.
GO_ZERO_TIME = "0001-01-01T00:00:00Z"

# model.Sprint's `omitzero` timestamps, which bv writes anyway.
SPRINT_OMITZERO = {"created_at", "updated_at"}

# How each command lines up. `bv_path` and `vbx_path` name the subtree to
# compare, as a dotted path; None means the whole payload. `vbx_args` and
# `bv_args` follow the flag on each side — the two spell a value differently.
# `only` names the fixtures a command is compared over, for one that needs data
# only some fixtures hold; elsewhere it is reported as skipped, never passed.
# `bv_lift` copies top-level bv keys into the compared subtree (see lift), and
# `env` is given to both binaries. `keys` compares only those top-level keys of
# each side's subtree, a key absent on both staying absent. `rejects` expects
# both binaries to refuse the arguments, and compares the exit status and the
# first line of stderr — vbx-cli adds a pointer to --help after it.
# `vbx_refuses` expects only vbx-cli to refuse, with that message, where bv
# answers (a deliberate divergence).
#
# What a search comparison compares: the ranking and the request it echoes.
SEARCH_KEYS = ("query", "mode", "limit", "min_score", "results")
# What a hybrid search adds: the weights it ranked with and the instant its
# recency component is measured from (vbx-rgw).
HYBRID_SEARCH_KEYS = ("preset", "weights", "ranking_time")
NOT_READY = "needs-design"
# bv's envelope keys that say what a payload was computed over (vbx-shz). A
# command whose vbx payload is the analysis result itself, with the envelope
# at its top level, lifts these from bv's top level into the subtree it
# compares, so the scope and its hash are checked beside the data.
ENVELOPE_KEYS = ("data_hash", "scope", "scope_hash", "output_format", "source_path",
                 "source_kind", "load_stats")
# Triage's `feedback` block is lifted on every run, so a fixture with no
# feedback.json proves vbx emits none, as well as the feedback fixtures
# proving it emits bv's. bv nests triage and the plan under a key beside the
# envelope, which vbx carries at the payload's top level (vbx-6su).
TRIAGE_PATHS = {"bv_path": "triage", "bv_lift": ("feedback", *ENVELOPE_KEYS)}
PLAN_PATHS = {"bv_path": "plan", "bv_lift": ENVELOPE_KEYS}
# vbx's alerts payload adds the baseline it compared against; bv's adds
# skipped checks and usage hints. The alerts, their counts and the envelope
# are what the two share.
ALERTS_PATHS = {"keys": ("alerts", "summary", *ENVELOPE_KEYS)}
# bv v0.29.0 put the co-occurrence matrix and, under --label, the label's
# subgraph PageRank and critical path beside `results`; vbx carries them at
# the payload's top level with the rest.
LABEL_HEALTH_PATHS = {"bv_path": "results",
                      "bv_lift": ("cooccurrence", "subgraph_pagerank", "subgraph_critical_path",
                                  *ENVELOPE_KEYS)}
LABEL_FLOW_PATHS = {"bv_path": "flow", "bv_lift": ENVELOPE_KEYS}
# bv projects a ranked subset of the attention scores, cut at
# --attention-limit; vbx returns them all. The count and the envelope are
# what the two share.
LABEL_ATTENTION_PATHS = {"keys": ("total_labels", *ENVELOPE_KEYS)}
# bv nests the chain under `result`; vbx returns it beside the envelope. The
# target is vbx-6, which two blockers hold, labelled graph and ui.
BLOCKER_CHAIN = "vbx-6"
BLOCKER_CHAIN_RUN = {"vbx_args": ["--id", BLOCKER_CHAIN], "bv_args": [BLOCKER_CHAIN],
                     "bv_path": "result", "bv_lift": ENVELOPE_KEYS}
# The commands run under each --label and --recipe scope with the same
# arguments on both sides, and the subtree each compares — the same as its
# unscoped run.
SCOPED_RUNS = (
    ("robot-graph", {}),
    ("robot-triage", TRIAGE_PATHS),
    ("robot-triage-by-track", TRIAGE_PATHS),
    ("robot-triage-by-label", TRIAGE_PATHS),
    ("robot-plan", PLAN_PATHS),
    ("robot-priority", {"bv_path": "recommendations", "vbx_path": "recommendations"}),
    ("robot-next", {}),
    ("robot-suggest", {}),
    ("robot-insights", {}),
    ("robot-alerts", ALERTS_PATHS),
    ("robot-capacity", {}),
    ("robot-label-health", LABEL_HEALTH_PATHS),
    ("robot-label-flow", LABEL_FLOW_PATHS),
    ("robot-label-attention", LABEL_ATTENTION_PATHS),
    # bv's metrics payload is its runtime timings, so only the envelope —
    # which names the scope and hashes it — is compared (vbx-h48).
    ("robot-metrics", {"keys": ENVELOPE_KEYS}),
)
# The recipe scopes, over the `recipes` fixture: a built-in, the project-file
# recipe, a path, and each beside a label, the last an unknown one.
RECIPE_SCOPES = (
    ["--recipe", "actionable"],
    ["--recipe", "high-impact"],
    ["--recipe", "ui-open"],
    ["--recipe", "hub-first.yml"],
    ["--recipe", "mine.yml"],
    ["--recipe", "actionable", "--label", "engine"],
    ["--recipe", "hub-first.yml", "--label", "ui"],
    ["--recipe", "ui-open", "--label", "no-such-label"],
)

# The scopes --robot-diff and --robot-drift run under, over the history
# fixture (vbx-9gl): none, two labels — one whose subgraph reaches
# past it, one unknown — two built-in recipes, and both.
HISTORY_SCOPES = (
    [],
    ["--label", "parser"],
    ["--label", "no-such-label"],
    ["--recipe", "actionable"],
    ["--recipe", "high-impact"],
    ["--recipe", "actionable", "--label", "parser"],
    # bv v0.30.0's --graph-root (vbx-987b.4.3): hist-1 roots hist-2, hist-3
    # and hist-5, so hist-5 stays inside.
    ["--graph-root", "hist-1"],
    ["--graph-root", "hist-1", "--label", "parser"],
)
# The history-correlation commands over the history fixture (vbx-k7j): bv's
# own correlator on both sides, vbx's answering its git calls from the object
# store (ADR-027). bv takes the bead, path or files as the flag's value;
# vbx-cli takes --id, --file and --files. Each is (command, vbx args, bv
# args). bv's --bead-history is not compared here: on a beads file under
# 64 KB bv filters with `git log -G'"id":\s*"<id>"'`, and the macOS regex git
# uses reads `\s` as a literal s, so a record written `"id": "x"` — as this
# fixture's Python writer writes it — is never found and the history is
# empty; vbx always takes the snapshot extraction bv uses above 64 KB. It is
# compared over COMPACT_WORKSPACE, whose records bv's filter does find.
# Commits in the history fixture (HISTORY_COMMITS, asserted where it is built).
HISTORY_COMMIT_COUNT = 15
HISTORY_RUNS = (
    ("robot-history", [], []),
    ("robot-history", ["--min-confidence", "0.8"], ["--min-confidence", "0.8"]),
    ("robot-history", ["--history-limit", "5"], ["--history-limit", "5"]),
    ("robot-history", ["--history-since", "2026-08-06"], ["--history-since", "2026-08-06"]),
    ("robot-causality", ["--id", "hist-1"], ["hist-1"]),
    ("robot-causality", ["--id", "hist-3"], ["hist-3"]),
    ("robot-causality", ["--id", "hist-3", "--history-limit", "5"], ["hist-3", "--history-limit", "5"]),
    ("robot-causality", ["--id", "hist-3", "--history-since", "2026-08-06"],
     ["hist-3", "--history-since", "2026-08-06"]),
    ("robot-related", ["--id", "hist-1"], ["hist-1"]),
    ("robot-related", ["--id", "hist-3", "--related-include-closed", "--related-min-relevance", "0.1"],
     ["hist-3", "--related-include-closed", "--related-min-relevance", "0.1"]),
    ("robot-impact-network", ["--id", "all"], ["all"]),
    ("robot-impact-network", ["--id", "hist-1", "--network-depth", "3"],
     ["hist-1", "--network-depth", "3"]),
    ("robot-orphans", [], []),
    # bv v0.27.0 lets --history-limit modify every command that walks history
    # (its cliModifierFlagRules); v0.26 refused it beside these.
    ("robot-orphans", ["--history-limit", "3"], ["--history-limit", "3"]),
    ("robot-file-beads", ["--file", "src/parser.go", "--history-limit", "3"],
     ["src/parser.go", "--history-limit", "3"]),
    ("robot-file-hotspots", ["--history-limit", "3"], ["--history-limit", "3"]),
    ("robot-file-relations", ["--file", "src/parser.go", "--history-limit", "3"],
     ["src/parser.go", "--history-limit", "3"]),
    ("robot-impact", ["--files", "src/parser.go", "--history-limit", "3"],
     ["src/parser.go", "--history-limit", "3"]),
    ("robot-related", ["--id", "hist-1", "--history-limit", "3"], ["hist-1", "--history-limit", "3"]),
    ("robot-impact-network", ["--id", "hist-1", "--history-limit", "3"],
     ["hist-1", "--history-limit", "3"]),
    ("robot-orphans", ["--orphans-min-score", "0"], ["--orphans-min-score", "0"]),
    ("robot-file-beads", ["--file", "src/parser.go"], ["src/parser.go"]),
    ("robot-file-beads", ["--file", "src/parser.go", "--file-beads-limit", "0"],
     ["src/parser.go", "--file-beads-limit", "0"]),
    ("robot-file-hotspots", [], []),
    ("robot-file-hotspots", ["--hotspots-limit", "2"], ["--hotspots-limit", "2"]),
    ("robot-file-relations", ["--file", "src/parser.go"], ["src/parser.go"]),
    ("robot-file-relations", ["--file", "src/parser.go", "--relations-threshold", "0.1",
                              "--relations-limit", "2"],
     ["src/parser.go", "--relations-threshold", "0.1", "--relations-limit", "2"]),
    ("robot-impact", ["--files", "src/parser.go,ui/view.swift"], ["src/parser.go,ui/view.swift"]),
)
# One run of each under every HISTORY_SCOPES scope. hist-5, labelled engine
# and parser and in progress, is inside every scope but the unknown label,
# where the bead commands are bv's "not found" errors.
HISTORY_SCOPED_RUNS = (
    ("robot-history", [], []),
    ("robot-causality", ["--id", "hist-5"], ["hist-5"]),
    ("robot-related", ["--id", "hist-5"], ["hist-5"]),
    ("robot-impact-network", ["--id", "hist-5"], ["hist-5"]),
    ("robot-impact-network", ["--id", "all"], ["all"]),
    ("robot-orphans", ["--orphans-min-score", "0"], ["--orphans-min-score", "0"]),
    ("robot-file-beads", ["--file", "src/parser.go"], ["src/parser.go"]),
    ("robot-file-hotspots", [], []),
    ("robot-file-relations", ["--file", "src/parser.go", "--relations-threshold", "0.1"],
     ["src/parser.go", "--relations-threshold", "0.1"]),
    ("robot-impact", ["--files", "src/parser.go,src/cache.go"], ["src/parser.go,src/cache.go"]),
)
HISTORY_BEAD_COMMANDS = {"robot-causality", "robot-related"}
# The history runs again over the `history (workspace)` fixture, whose ids are
# qualified with the member's prefix: hist-1 there is api-hist-1. Plus runs
# that only a workspace has: a bead of the second member, a bead no member
# holds, and a path given with its member's directory.
WORKSPACE_HISTORY_RUNS = (
    ("robot-causality", ["--id", "web-hist-3"], ["web-hist-3"]),
    ("robot-related", ["--id", "web-hist-1"], ["web-hist-1"]),
    ("robot-impact-network", ["--id", "web-hist-1"], ["web-hist-1"]),
    ("robot-file-beads", ["--file", "api/src/parser.go"], ["api/src/parser.go"]),
    ("robot-file-beads", ["--file", "src/*.go"], ["src/*.go"]),
    ("robot-file-relations", ["--file", "web/src/parser.go", "--relations-threshold", "0.1"],
     ["web/src/parser.go", "--relations-threshold", "0.1"]),
    ("robot-impact", ["--files", "web/src/parser.go"], ["web/src/parser.go"]),
)


def workspace_ids(args: list[str]) -> list[str]:
    """`args` with every history-fixture bead id qualified to the api member."""
    return [re.sub(r"^hist-", "api-hist-", arg) for arg in args]


# The scopes of HISTORY_SCOPES over the workspace, for the export bundles.
WORKSPACE_HISTORY_SCOPES = tuple(workspace_ids(scope) for scope in HISTORY_SCOPES if scope)

# bv's --repo over the workspace (vbx-3q2e): each member by its prefix, one
# spelled with its separator and in capitals, a filter matching no member,
# and one beside a label. bv narrows the beads to the repo's before anything
# else, hashes them into data_hash, and walks only the members it matches.
WORKSPACE_REPO_SCOPES = (
    ["--repo", "api"],
    ["--repo", "WEB-"],
    ["--repo", "nope"],
    ["--repo", "api", "--label", "parser"],
)


# --as-of on the nine history commands (vbx-nvs7): bv reads the beads as they
# stood at the revision and walks from its commit. A relative revision, a
# branch-relative one, HEAD itself and a
# date, which bv reads where a revision does not resolve. An unresolvable
# revision is not compared: bv's text is git's exit status, vbx's the object
# store's, and the engine's tests hold the error.
# The commands run are HISTORY_SCOPED_RUNS, each under every revision, and the
# first revision again under each scope.
HISTORY_AS_OF_REVISIONS = ("HEAD~7", "main~3", "HEAD", "2026-08-05", "2026-08-12 10:00")
HISTORY_AS_OF_SCOPES = (["--label", "parser"], ["--recipe", "actionable"],
                        ["--label", "no-such-label"], ["--graph-root", "hist-1"])
# bv's --id-pattern over the history fixture (vbx-znj). hist-q7x is a
# br-shaped id — a base36 token, no numeric suffix — which bv's built-in
# patterns cannot see, and commit 14 names it without touching the beads
# file, so only the pattern links it. Each run is compared with and without
# the pattern, and under a scope, and with two patterns, one capturing group 1.
#
# bv's persistent history cache keys a report by HEAD, the beads and the walk
# options, but not by the registered patterns, so a run with a pattern can be
# answered from a run without one (its cache.go hashOptions). These runs set
# BV_NO_CACHE=1, given identically to both sides; vbx keeps no disk cache and
# keys its in-memory one by the patterns too (ADR-027).
HISTORY_ID_PATTERN = r"hist-[a-z][a-z0-9]{2}"
HISTORY_ID_PATTERN_RUNS = tuple(
    (command, [*args, *patterns], [*bv_args, *patterns])
    for command, args, bv_args in (
        ("robot-history", [], []),
        ("robot-history", ["--label", "engine"], ["--label", "engine"]),
        ("robot-orphans", [], []),
        ("robot-orphans", ["--orphans-min-score", "0"], ["--orphans-min-score", "0"]),
        ("robot-causality", ["--id", "hist-q7x"], ["hist-q7x"]),
        ("robot-related", ["--id", "hist-q7x"], ["hist-q7x"]),
        ("robot-file-beads", ["--file", "src/cache.go"], ["src/cache.go"]),
    )
    for patterns in (
        ["--id-pattern", HISTORY_ID_PATTERN],
        ["--id-pattern", r"\b(hist-[0-9]+)\b", f"--id-pattern={HISTORY_ID_PATTERN}"],
    )
)
# An --id-pattern that does not compile: bv's line on stderr and exit 2,
# before anything is read.
HISTORY_ID_PATTERN_REJECTS = (
    ("robot-history", ["--id-pattern", "("], ["--id-pattern", "("]),
    ("robot-orphans", ["--id-pattern", "ok", "--id-pattern", "[z-a]"],
     ["--id-pattern", "ok", "--id-pattern", "[z-a]"]),
)
# bv's errors for a bead the history does not hold: one that never existed,
# and hist-1, closed, which an actionable recipe leaves out.
HISTORY_REJECTS = tuple(
    (command, ["--id", bead, *scope], [bead, *scope])
    for command in ("robot-causality", "robot-related", "robot-impact-network")
    for bead, scope in (("no-such-bead", []), ("hist-1", ["--recipe", "actionable"]))
)
# --graph-root naming no bead: bv v0.27.0 refuses it with "Root issue not
# found: <id>" on stderr and exit 1, for triage and next alike.
GRAPH_ROOT_REJECTS = tuple(
    (command, ["--graph-root", "no-such-bead"], ["--graph-root", "no-such-bead"])
    for command in ("robot-triage", "robot-next")
)
# bv's modifier rules (vbx-uao): each modifier vbx-cli accepts, beside a
# command it does not modify, is refused by both before anything is loaded —
# bv's "--x requires ..." line and exit 1. One per rule in vbx-cli's
# ModifierRules table, which test-parity-check.py holds to this list; then
# two misused at once, where the first in bv's order is the one named, and
# history modifiers beside the correlation commands nearest to taking them.
# Each is (command, vbx args, bv args); a command that names its bead or file
# spells it differently on each side.
MODIFIER_REJECTS = tuple(
    (command, args, args) for command, args in (
        ("robot-triage", ["--trust-hooks", "sha256:0"]),
        ("robot-triage", ["--hook-env", "PARITY_SECRET_TOKEN"]),
        ("robot-triage", ["--export-format", "json"]),
        ("robot-triage", ["--export-include-graph"]),
        ("robot-triage", ["--export-template", "report.md"]),
        ("robot-diff", []),
        ("robot-search", []),
        ("robot-triage", ["--search-limit", "3"]),
        ("robot-search", ["--search-limit", "3"]),
        ("robot-triage", ["--search-min-score", "0.3"]),
        ("robot-triage", ["--search-mode", "text"]),
        ("robot-triage", ["--search-preset", "default"]),
        ("robot-triage", ["--schema-command", "robot-triage"]),
        ("robot-plan", ["--suggest-type", "cycle"]),
        ("robot-plan", ["--suggest-confidence", "0.5"]),
        ("robot-plan", ["--suggest-bead", "vbx-3"]),
        ("robot-triage", ["--graph-format", "dot"]),
        ("robot-metrics", ["--graph-root", "vbx-3"]),
        ("robot-triage", ["--graph-depth", "2"]),
        ("robot-next", ["--graph-depth", "2"]),
        ("robot-triage", ["--severity", "critical"]),
        ("robot-triage", ["--alert-type", "stale_issue"]),
        ("robot-triage", ["--alert-label", "engine"]),
        ("robot-orphans", ["--history-since", "2026-08-06"]),
        ("robot-plan", ["--history-limit", "3"]),
        ("robot-priority", ["--robot-not-ready-labels", "needs-design"]),
        ("robot-priority", ["--min-confidence", "0.5"]),
        # bv v0.27.0's three robot flags (vbx-tk8c), each beside a command it
        # does not modify.
        ("robot-next", ["--brief"]),
        ("robot-plan", ["--robot-include-inactive"]),
        ("robot-priority", ["--robot-history-timeout-ms", "5"]),
        ("robot-file-hotspots", ["--correlation-by", "agent"]),
        ("robot-file-hotspots", ["--correlation-reason", "noise"]),
        ("robot-file-hotspots", ["--orphans-min-score", "0"]),
        ("robot-file-hotspots", ["--file-beads-limit", "2"]),
        ("robot-orphans", ["--hotspots-limit", "2"]),
        ("robot-orphans", ["--relations-threshold", "0.1"]),
        ("robot-orphans", ["--relations-limit", "2"]),
        ("robot-orphans", ["--related-min-relevance", "10"]),
        ("robot-orphans", ["--related-max-results", "2"]),
        ("robot-orphans", ["--related-include-closed"]),
        ("robot-orphans", ["--network-depth", "2"]),
        ("robot-capacity", ["--forecast-label", "ui"]),
        ("robot-capacity", ["--forecast-sprint", "spr-sprint-2"]),
        ("robot-capacity", ["--forecast-agents", "2"]),
        ("robot-triage", ["--agents", "2"]),
        ("robot-graph", ["--robot-max-results", "2"]),
        ("robot-triage", ["--robot-min-confidence", "0.5"]),
        ("robot-triage", ["--robot-by-label", "engine"]),
        ("robot-triage", ["--robot-by-assignee", "ada"]),
        ("robot-orphans", ["--history-limit", "3", "--history-since", "2026-08-06"]),
        ("robot-history", ["--relations-limit", "2", "--network-depth", "2"]),
        # bv's enum rule for --graph-format (vbx-pfy), checked after the
        # modifier rules: a value outside json, dot and mermaid, with bv's
        # "did you mean" when one is close; and a misplaced --graph-format
        # with a bad value is refused for its placement first.
        ("robot-graph", ["--graph-format", "svg"]),
        ("robot-graph", ["--graph-format", "dott"]),
        ("robot-graph", ["--graph-format", "mermiad"]),
        ("robot-graph", ["--graph-format", ""]),
        ("robot-triage", ["--graph-format", "svg"]),
        # The graph, script and site modifiers (vbx-qajc), each beside a
        # command they do not modify; --script-format's enum rule follows
        # the placement rule, as --graph-format's does.
        ("robot-triage", ["--graph-preset", "roomy"]),
        ("robot-triage", ["--graph-title", "T"]),
        ("robot-triage", ["--script-limit", "2"]),
        ("robot-triage", ["--script-format", "fish"]),
        ("robot-triage", ["--script-format", "powershell"]),
        ("robot-triage", ["--pages-title", "T"]),
        ("robot-triage", ["--pages-subtitle", "T"]),
        ("robot-triage", ["--pages-include-closed"]),
        ("robot-triage", ["--pages-include-history"]),
        ("robot-triage", ["--watch-export"]),
    )
) + (
    ("robot-forecast", ["--id", "all", "--capacity-label", "ui"], ["all", "--capacity-label", "ui"]),
    ("robot-file-beads", ["--file", "src/parser.go", "--history-since", "2026-08-06"],
     ["src/parser.go", "--history-since", "2026-08-06"]),
    ("robot-related", ["--id", "hist-1", "--history-since", "2026-08-06"],
     ["hist-1", "--history-since", "2026-08-06"]),
    ("robot-causality", ["--id", "hist-1", "--min-confidence", "0.5"],
     ["hist-1", "--min-confidence", "0.5"]),
    ("robot-impact", ["--files", "src/parser.go", "--history-since", "2026-08-06"],
     ["src/parser.go", "--history-since", "2026-08-06"]),
)
# vbx-cli refuses --as-of and --diff-since beside a command that does not read
# them (vbx-xthd), where bv honours them everywhere: a deliberate divergence,
# so only vbx-cli's side is compared — exit 2 and its message, not bv's answer.
# Each is (command, args, message).
UNHONOURED_REFUSALS = (
    ("robot-triage", ["--as-of", "HEAD~1"], "--as-of is not supported with --robot-triage"),
    ("robot-plan", ["--as-of", "HEAD~1"], "--as-of is not supported with --robot-plan"),
    ("robot-insights", ["--as-of", "HEAD~1"], "--as-of is not supported with --robot-insights"),
    ("robot-alerts", ["--as-of", "HEAD~1"], "--as-of is not supported with --robot-alerts"),
    ("robot-triage", ["--diff-since", "HEAD~1"], "--diff-since is not supported with --robot-triage"),
    ("robot-diff", ["--diff-since", "HEAD~1", "--as-of", "HEAD"],
     "--as-of is not supported with --robot-diff"),
)
# And the modifiers beside a command they do modify, which both answer; the
# history ones are among HISTORY_RUNS. Priority and suggest take bv's own
# spellings — --robot-by-label, --robot-min-confidence, --suggest-confidence —
# since bv's --min-confidence is the history's.
MODIFIER_RUNS = (
    ("robot-priority", ["--robot-by-label", "engine"],
     {"bv_path": "recommendations", "vbx_path": "recommendations"}),
    ("robot-priority", ["--robot-min-confidence", "0.5", "--robot-max-results", "2"],
     {"bv_path": "recommendations", "vbx_path": "recommendations"}),
    ("robot-suggest", ["--suggest-confidence", "0.9"], {}),
    # bv's spellings for what vbx-cli once called --id, --root and --depth
    # (vbx-pfy), and --graph-root beside triage and next, which it also roots.
    ("robot-suggest", ["--suggest-bead", "vbx-6"], {}),
    ("robot-suggest", ["--suggest-bead", "no-such-bead"], {}),
    # bv v0.29.0 caps a plan's items across its tracks.
    ("robot-plan", ["--robot-max-results", "2"], PLAN_PATHS),
    # bv v0.29.0's label health cuts its labels and the co-occurrence rows at
    # --robot-max-results, and under --label adds the subgraph's keystones.
    ("robot-label-health", ["--robot-max-results", "1"], LABEL_HEALTH_PATHS),
    ("robot-label-health", ["--label", "engine", "--robot-max-results", "1"], LABEL_HEALTH_PATHS),
    ("robot-graph", ["--graph-root", "vbx-3"], {}),
    ("robot-graph", ["--graph-root", "vbx-3", "--graph-depth", "1"], {}),
    ("robot-graph", ["--graph-root", "vbx-3", "--graph-format", "mermaid"], {}),
    ("robot-graph", ["--graph-format", "DOT"], {}),
    ("robot-graph", ["--graph-depth", "1"], {}),
    ("robot-triage", ["--graph-root", "vbx-3"], TRIAGE_PATHS),
    ("robot-next", ["--graph-root", "vbx-3"], {}),
    # pflag's `--flag=value` spelling for every flag (vbx-k5ng): a string, a
    # numeric and a boolean one.
    ("robot-priority", ["--robot-by-label=engine"],
     {"bv_path": "recommendations", "vbx_path": "recommendations"}),
    ("robot-graph", ["--graph-root=vbx-3", "--graph-depth=1"], {}),
    ("robot-triage", ["--no-hooks=true"], TRIAGE_PATHS),
)

# What a diff comparison compares: bv's payload and envelope. vbx adds
# requested_revision, short_revision and badges for the time-travel view.
DIFF_KEYS = ("resolved_revision", "from_data_hash", "to_data_hash", "diff", *ENVELOPE_KEYS)
# The forecast scopes over the demo and the recipes fixture: a label, the
# unknown label, the --forecast-label filter beside and inside a scope, more
# agents, and recipes.
FORECAST_RUNS = (
    ("demo", ["all"]),
    ("demo", ["vbx-6"]),
    ("demo", ["vbx-6", "--forecast-agents", "3"]),
    ("demo", ["all", "--forecast-agents", "2"]),
    ("demo", ["all", "--label", "engine"]),
    ("demo", ["all", "--label", "no-such-label"]),
    ("demo", ["all", "--graph-root", "vbx-3"]),
    ("demo", ["vbx-10", "--graph-root", "vbx-3", "--label", "engine"]),
    ("demo", ["all", "--forecast-label", "ui"]),
    ("demo", ["all", "--label", "engine", "--forecast-label", "ui"]),
    ("recipes", ["all", "--recipe", "actionable"]),
    ("recipes", ["all", "--recipe", "hub-first.yml", "--label", "ui"]),
    ("sprints", ["all", "--forecast-sprint", "spr-sprint-2"]),
    ("sprints", ["all", "--forecast-sprint", "spr-sprint-2", "--label", "at-risk"]),
    ("history", ["all", "--forecast-label", "parser"]),
    ("history", ["hist-5", "--label", "parser"]),
)

COMPARISONS = [
    {"vbx": "robot-label-flow", "bv": "robot-label-flow", **LABEL_FLOW_PATHS},
    {"vbx": "robot-label-health", "bv": "robot-label-health", **LABEL_HEALTH_PATHS},
    {"vbx": "robot-label-attention", "bv": "robot-label-attention", **LABEL_ATTENTION_PATHS},
    {"vbx": "robot-blocker-chain", "bv": "robot-blocker-chain", "only": {"demo"},
     **BLOCKER_CHAIN_RUN},
    {"vbx": "robot-triage", "bv": "robot-triage", **TRIAGE_PATHS},
    {"vbx": "robot-triage-by-track", "bv": "robot-triage-by-track", **TRIAGE_PATHS},
    {"vbx": "robot-triage-by-label", "bv": "robot-triage-by-label", **TRIAGE_PATHS},
    {"vbx": "robot-plan", "bv": "robot-plan", **PLAN_PATHS},
    {"vbx": "robot-suggest", "bv": "robot-suggest"},
    {"vbx": "robot-recipes", "bv": "robot-recipes", "compare": False,
     "note": "bv lists summaries; vbx returns full definitions plus source"},
    {"vbx": "robot-graph", "bv": "robot-graph"},
    # bv's --robot-metrics reports its own runtime timings where vbx's is the
    # raw GraphStats, so only the envelope the two share is compared.
    {"vbx": "robot-metrics", "bv": "robot-metrics", "keys": ENVELOPE_KEYS},
    {"vbx": "robot-actionable", "bv": None, "note": "vbx-only: actionable ids"},
    {"vbx": "robot-info", "bv": None, "note": "vbx-only: resolved source"},
    {"vbx": "robot-issues", "bv": None, "note": "vbx-only: the bead set"},
    {"vbx": "robot-repos", "bv": None, "note": "vbx-only: workspace repositories"},
    {"vbx": "robot-revisions", "bv": None, "note": "vbx-only: bead-changing commits"},
    {"vbx": "robot-search-presets", "bv": None, "note": "vbx-only: weight presets"},
    {"vbx": "robot-baseline", "bv": None, "note": "vbx-only; bv prints prose"},
    {"vbx": "robot-alerts", "bv": "robot-alerts", **ALERTS_PATHS},
    {"vbx": "robot-sprint-list", "bv": "robot-sprint-list", "bv_path": "sprints",
     "vbx_path": "sprints", "bv_omitzero": SPRINT_OMITZERO},
    # The sprint is named rather than `current`: bv resolves `current` against
    # the wall clock, not SOURCE_DATE_EPOCH, so it would stop matching once the
    # sprint ended.
    {"vbx": "robot-sprint-show", "bv": "robot-sprint-show", "only": {"sprints"},
     "vbx_args": ["--id", "spr-sprint-2"], "bv_args": ["spr-sprint-2"],
     "bv_path": "sprint", "vbx_path": "sprint", "bv_omitzero": SPRINT_OMITZERO},
    {"vbx": "robot-burndown", "bv": "robot-burndown", "only": {"sprints"},
     "vbx_args": ["--id", "spr-sprint-2"], "bv_args": ["spr-sprint-2"]},
    # A multi-repository workspace's sprints are every member's (vbx-4o5u):
    # a sprint id two members share is written `<member>:<id>`, and each
    # sprint's beads are qualified to the workspace's ids.
    {"vbx": "robot-sprint-list", "bv": "robot-sprint-list", "only": {"history (workspace)"},
     "name": "robot-sprint-list (workspace)", "bv_path": "sprints", "vbx_path": "sprints",
     "bv_omitzero": SPRINT_OMITZERO},
    *({"vbx": "robot-sprint-show", "bv": "robot-sprint-show", "only": {"history (workspace)"},
       "name": f"robot-sprint-show {sprint} (workspace)", "vbx_args": ["--id", sprint],
       "bv_args": [sprint], "bv_path": "sprint", "vbx_path": "sprint",
       "bv_omitzero": SPRINT_OMITZERO}
      for sprint in ("api:ws-sprint-1", "web:ws-sprint-1", "ws-sprint-2")),
    {"vbx": "robot-burndown", "bv": "robot-burndown", "only": {"history (workspace)"},
     "name": "robot-burndown web:ws-sprint-1 (workspace)",
     "vbx_args": ["--id", "web:ws-sprint-1"], "bv_args": ["web:ws-sprint-1"]},
    # Under --repo only the matched members' sprints are read, and not the
    # umbrella root's (vbx-i066): ws-sprint-1, which both members hold, loses
    # its "[member]" mark and is named bare.
    *({"vbx": "robot-sprint-list", "bv": "robot-sprint-list", "only": {"history (workspace)"},
       "name": f"robot-sprint-list --repo {repo} (workspace)", "vbx_args": ["--repo", repo],
       "bv_args": ["--repo", repo], "bv_path": "sprints", "vbx_path": "sprints",
       "bv_omitzero": SPRINT_OMITZERO}
      for repo in ("api", "WEB-", "nope")),
    {"vbx": "robot-sprint-show", "bv": "robot-sprint-show", "only": {"history (workspace)"},
     "name": "robot-sprint-show ws-sprint-1 --repo web (workspace)",
     "vbx_args": ["--id", "ws-sprint-1", "--repo", "web"], "bv_args": ["ws-sprint-1", "--repo", "web"],
     "bv_path": "sprint", "vbx_path": "sprint", "bv_omitzero": SPRINT_OMITZERO},
    {"vbx": "robot-burndown", "bv": "robot-burndown", "only": {"history (workspace)"},
     "name": "robot-burndown ws-sprint-1 --repo api (workspace)",
     "vbx_args": ["--id", "ws-sprint-1", "--repo", "api"], "bv_args": ["ws-sprint-1", "--repo", "api"]},
    # bv v0.30.0's payload whole (vbx-t3b2): Insights' PascalCase fields
    # inlined, analysis_config, the what-ifs, and readiness on high_risk.
    {"vbx": "robot-insights", "bv": "robot-insights"},
    # --robot-max-results cuts the lists, the what-ifs and the watchlist,
    # never the full_stats maps.
    {"vbx": "robot-insights", "bv": "robot-insights", "name": "robot-insights --robot-max-results 2",
     "vbx_args": ["--robot-max-results", "2"], "bv_args": ["--robot-max-results", "2"]},
    # The not-ready label-class marks the watchlist and the what-ifs:
    # rdy-1 and rdy-20, labelled control, are on both.
    {"vbx": "robot-insights", "bv": "robot-insights",
     "name": "robot-insights --robot-not-ready-labels control",
     "vbx_args": ["--robot-not-ready-labels", "control"],
     "bv_args": ["--robot-not-ready-labels", "control"], "only": {"readiness"}},
    {"vbx": "robot-priority", "bv": "robot-priority", "bv_path": "recommendations",
     "vbx_path": "recommendations"},
    {"vbx": "robot-next", "bv": "robot-next"},
    {"vbx": "robot-capacity", "bv": "robot-capacity"},
    {"vbx": "robot-capacity", "bv": "robot-capacity", "name": "robot-capacity --agents 3",
     "vbx_args": ["--agents", "3"], "bv_args": ["--agents", "3"]},
] + [
    # Label-scoped runs. bv 0.25's --label is a global scope — the label's
    # subgraph, its beads plus their direct dependency neighbours — so every
    # command that loads issues answers differently under it, and a run that
    # never passes --label checks none of that (vbx-7dm). `name` tells each
    # apart from its unscoped run in the report and in DECLARED_DIFFERENCES.
    # Over the demo only: `engine` is a demo label, and the unknown label is
    # the empty selection, which still has to carry its envelope. Each command
    # compares the same subtree as its unscoped run.
    {"vbx": command, "bv": command, "name": f"{command} --label {label}",
     "vbx_args": ["--label", label], "bv_args": ["--label", label], "only": {"demo"},
     **paths}
    for command, paths in SCOPED_RUNS
    for label in ("engine", "no-such-label")
] + [
    # bv's --repo (vbx-3q2e), a scope on every command: the beads whose id or
    # source_repo starts with the filter, before the label. The demo's ids all
    # start vbx, so `vbx` keeps every bead under a scope of its own, `xyz`
    # none; the workspace's members split them.
    {"vbx": command, "bv": command, "name": f"{command} {' '.join(args)}",
     "vbx_args": args, "bv_args": args, "only": only, **paths}
    for command, paths in SCOPED_RUNS
    for only, args in (
        ({"demo"}, ["--repo", "vbx"]),
        ({"demo"}, ["--repo", "xyz"]),
        ({"demo"}, ["--repo", "vbx", "--label", "engine"]),
        ({"history (workspace)"}, ["--repo", "api"]),
        ({"history (workspace)"}, ["--repo", "web", "--graph-root", "web-hist-1"]),
    )
    # bv's metrics take no --graph-root, as in the rooted runs above.
    if not (command == "robot-metrics" and "--graph-root" in args)
] + [
    # --graph-root scopes every robot command in bv v0.30.0 (vbx-987b.4.3):
    # the answer is over the descendant subgraph of the root, through the same
    # scopeLoadedIssues a label goes through. Over the demo, whose vbx-3 has
    # descendants; the graph, triage and next are rooted by their own runs.
    {"vbx": command, "bv": command, "name": f"{command} --graph-root vbx-3",
     "vbx_args": ["--graph-root", "vbx-3"], "bv_args": ["--graph-root", "vbx-3"],
     "only": {"demo"}, **paths}
    for command, paths in SCOPED_RUNS
    if command not in ("robot-graph", "robot-triage", "robot-next", "robot-metrics")
] + [
    # Rooted at a bead beside a label that holds it, and beside one that does
    # not, which is bv's "Root issue not found".
    {"vbx": command, "bv": command, "name": f"{command} {' '.join(args)}",
     "vbx_args": args, "bv_args": args, "only": {"demo"}, **how, **paths}
    for command, paths in SCOPED_RUNS
    if command in ("robot-plan", "robot-priority", "robot-alerts")
    for args, how in (
        (["--graph-root", "vbx-3", "--label", "engine"], {}),
        (["--graph-root", "no-such-bead"], {"rejects": True}),
    )
] + [
    # A recipe that selects nothing under a --graph-root (vbx-ibc9): bv keeps
    # a root that matches the recipe's own status and domain filters (vbx-2,
    # closed) and answers empty, and refuses one that does not (vbx-3, in
    # progress) with "Root issue not found".
    {"vbx": command, "bv": command, "name": f"{command} {' '.join(args)}",
     "vbx_args": args, "bv_args": args, "only": {"recipes"}, **how, **paths}
    for command, paths in SCOPED_RUNS
    if command in ("robot-plan", "robot-priority", "robot-alerts")
    for args, how in (
        (["--recipe", "closed-p3.yml", "--graph-root", "vbx-2"], {}),
        (["--recipe", "closed-p3.yml", "--graph-root", "vbx-3"], {"rejects": True}),
    )
] + [
    # --graph-root beside --recipe in triage and next (vbx-amqi): bv v0.30.0
    # extracts the root's descendants before it applies the recipe, so a
    # root the recipe does not pick (hist-1) still answers, and the recipe
    # selects within the subgraph.
    {"vbx": command, "bv": command, "name": f"{command} {' '.join(args)}",
     "vbx_args": args, "bv_args": args, "only": only, **paths}
    for command, paths in (("robot-triage", TRIAGE_PATHS), ("robot-next", {}))
    for only, args in (
        ({"demo"}, ["--graph-root", "vbx-3", "--recipe", "actionable"]),
        ({"history"}, ["--graph-root", "hist-1", "--recipe", "actionable"]),
    )
] + [
    # Recipe-scoped runs (vbx-7d5). bv's --recipe is a global scope like
    # --label: the command answers over what the recipe selects, of the
    # label's beads when both are given, and the envelope names the recipe as
    # it was given and hashes the selection into scope_hash. A built-in, the
    # project-file recipe, a path, and each beside a label; the same subtrees
    # as the label runs.
    {"vbx": command, "bv": command, "name": f"{command} {' '.join(args)}",
     "vbx_args": args, "bv_args": args, "only": {"recipes"}, **paths}
    for command, paths in SCOPED_RUNS
    for args in RECIPE_SCOPES
] + [
    # The blocker chain under each scope (vbx-shz): its id is spelled
    # differently on each side, so it is not one of SCOPED_RUNS. `graph` holds
    # vbx-6 and one of its blockers; a scope that leaves vbx-6 out — the
    # unknown label, or a recipe that does not select it — is bv's "Issue not
    # found", which both must refuse with.
    {"vbx": "robot-blocker-chain", "bv": "robot-blocker-chain",
     "name": f"robot-blocker-chain {BLOCKER_CHAIN} {' '.join(args)}",
     **BLOCKER_CHAIN_RUN,
     "vbx_args": [*BLOCKER_CHAIN_RUN["vbx_args"], *args],
     "bv_args": [*BLOCKER_CHAIN_RUN["bv_args"], *args], **how}
    for args, how in (
        (["--label", "graph"], {"only": {"demo"}}),
        (["--label", "no-such-label"], {"only": {"demo"}, "rejects": True}),
        (["--graph-root", "vbx-3"], {"only": {"demo"}}),
        (["--graph-root", "vbx-4"], {"only": {"demo"}, "rejects": True}),
        (["--recipe", "ui-open"], {"only": {"recipes"}}),
        (["--recipe", "hub-first.yml", "--label", "ui"], {"only": {"recipes"}}),
        (["--recipe", "hub-first.yml"], {"only": {"recipes"}, "rejects": True}),
        (["--recipe", "actionable"], {"only": {"recipes"}, "rejects": True}),
    )
] + [
    # bv v0.29.0's what-if (vbx-6e7q): one bead's result under `result`, a
    # batch's under `batch_result`, both of which vbx returns beside the
    # envelope. bv takes the ids as the flag's value, vbx-cli through --id.
    {"vbx": "robot-whatif", "bv": "robot-whatif", "name": f"robot-whatif {ids} {' '.join(args)}",
     "vbx_args": ["--id", ids, *args], "bv_args": [ids, *args],
     "bv_path": "batch_result" if "," in ids else "result", "bv_lift": ENVELOPE_KEYS, **how}
    for ids, args, how in (
        ("vbx-3", [], {"only": {"demo"}}),
        ("vbx-3,vbx-4", [], {"only": {"demo"}}),
        ("vbx-3,vbx-4,vbx-3", [], {"only": {"demo"}}),
        ("vbx-3,vbx-10", ["--label", "engine"], {"only": {"demo"}}),
        ("vbx-3,vbx-4", ["--label", "engine"], {"only": {"demo"}, "rejects": True}),
        ("vbx-3,vbx-4", ["--robot-not-ready-labels", "engine"], {"only": {"demo"}}),
        ("vbx-3", ["--graph-root", "vbx-3"], {"only": {"demo"}}),
        ("vbx-3", ["--label", "no-such-label"], {"only": {"demo"}, "rejects": True}),
        ("vbx-3,vbx-12,vbx-14", ["--recipe", "actionable"], {"only": {"recipes"}}),
        ("vbx-3,vbx-10", ["--recipe", "ui-open"], {"only": {"recipes"}, "rejects": True}),
        ("vbx-6,vbx-7", ["--recipe", "hub-first.yml"], {"only": {"recipes"}, "rejects": True}),
        ("vbx-3", ["--recipe", "actionable", "--label", "engine"], {"only": {"recipes"}}),
        ("no-such-bead", [], {"only": {"demo"}, "rejects": True}),
        ("", [], {"only": {"demo"}, "rejects": True}),
        ("vbx-3,no-such-bead", [], {"only": {"demo"}, "rejects": True}),
        # bv v0.30.0's readiness: a waits-for and a parent-child gate, and the
        # claim fields over a tracker br can write.
        ("rdy-15", [], {"only": {"readiness"}}),
        ("rdy-1,rdy-15,rdy-12", [], {"only": {"readiness"}}),
    )
] + [
    # bv v0.27.0's --robot-cass (vbx-v71u.1): the coding-agent sessions
    # correlated to a bead. Without cass on the PATH both sides answer
    # `not_installed` with no sessions, which is the comparison made there; with
    # it, both run the same search. bv takes the bead as the flag's value,
    # vbx-cli through --id.
    {"vbx": "robot-cass", "bv": "robot-cass", "name": f"robot-cass {bead} {' '.join(args)}".strip(),
     "vbx_args": ["--id", bead, *args], "bv_args": [bead, *args], "only": {"demo"}, **how}
    for bead, args, how in (
        ("vbx-3", [], {}),
        ("vbx-3", ["--robot-max-results", "1"], {}),
        ("vbx-3", ["--label", "engine"], {}),
        ("vbx-3", ["--label", "no-such-label"], {"rejects": True}),
        ("vbx-3", ["--recipe", "actionable"], {"only": {"recipes"}}),
        ("vbx-3", ["--recipe", "actionable", "--label", "engine"], {"only": {"recipes"}}),
        ("no-such-bead", [], {"rejects": True}),
        ("", [], {"rejects": True}),
        # Answered as of a commit: its time is the correlator's "now" and cutoff.
        ("hist-1", [], {"only": {"history"}}),
        ("hist-1", ["--as-of", HISTORY_AS_OF_REVISIONS[0]], {"only": {"history"}}),
    )
] + [
    # bv v0.29.0's dependency check (vbx-6e7q), edge by edge with the safe
    # edges before each applied: a cycle, a safe edge, a compound cycle, an
    # existing edge, a self-edge, an unknown id, removals, and the scope's
    # rule that one end is a candidate.
    {"vbx": "robot-check-dep", "bv": "robot-check-dep", "name": f"robot-check-dep {edges} {' '.join(args)}",
     "vbx_args": ["--id", edges, *args], "bv_args": [edges, *args], **how}
    for edges, args, how in (
        ("vbx-3:vbx-4", [], {"only": {"demo"}}),
        ("vbx-1:vbx-18,vbx-18:vbx-12,vbx-12:vbx-1", [], {"only": {"demo"}}),
        ("vbx-4:vbx-3,vbx-3:vbx-3,vbx-3:no-such-bead", [], {"only": {"demo"}}),
        ("remove:vbx-4:vbx-3,REMOVE:vbx-3:vbx-4", [], {"only": {"demo"}}),
        ("vbx-12:vbx-3", ["--label", "engine"], {"only": {"demo"}}),
        ("vbx-12:vbx-18", ["--label", "engine"], {"only": {"demo"}}),
        ("vbx-3:vbx-4", ["--graph-root", "vbx-3"], {"only": {"demo"}}),
        ("vbx-3:vbx-4", ["--label", "no-such-label"], {"only": {"demo"}}),
        ("vbx-12:vbx-3,vbx-6:vbx-7", ["--recipe", "ui-open"], {"only": {"recipes"}}),
        ("remove:vbx-4:vbx-3", ["--recipe", "hub-first.yml"], {"only": {"recipes"}}),
        ("vbx-1:vbx-18", ["--recipe", "actionable", "--label", "engine"], {"only": {"recipes"}}),
        # Readiness through a tombstoned blocker and a parent's ready child,
        # and the br command a writable tracker is offered.
        ("rdy-5:rdy-6,rdy-6:rdy-11,rdy-12:rdy-5,rdy-15:rdy-14", [], {"only": {"readiness"}}),
        ("remove:rdy-14:rdy-15,remove:rdy-11:rdy-10,remove:rdy-5:rdy-6", [], {"only": {"readiness"}}),
        ("", [], {"only": {"demo"}, "rejects": True}),
        ("vbx-3", [], {"only": {"demo"}, "rejects": True}),
    )
] + [
    # The sprint commands under each scope (vbx-shz), over the sprints
    # fixture: a label, the unknown label, a built-in recipe, and both. The
    # sprints themselves are the file's whatever the scope; the burndown
    # counts only the beads inside it, and every envelope hashes the scoped
    # issues as bv's does.
    {"vbx": command, "bv": command, "name": f"{command} {' '.join(args)}",
     "only": {"sprints"}, **run, "vbx_args": [*run.get("vbx_args", []), *args],
     "bv_args": [*run.get("bv_args", []), *args]}
    for command, run in (
        ("robot-sprint-list", {"keys": ("sprints", "sprint_count", *ENVELOPE_KEYS),
                               "bv_omitzero": SPRINT_OMITZERO}),
        ("robot-sprint-show", {"vbx_args": ["--id", "spr-sprint-2"], "bv_args": ["spr-sprint-2"],
                               "keys": ("sprint", *ENVELOPE_KEYS),
                               "bv_omitzero": SPRINT_OMITZERO}),
        ("robot-burndown", {"vbx_args": ["--id", "spr-sprint-2"], "bv_args": ["spr-sprint-2"]}),
    )
    for args in (
        ["--label", "at-risk"],
        ["--label", "no-such-label"],
        ["--recipe", "actionable"],
        ["--recipe", "actionable", "--label", "burndown"],
        ["--graph-root", "spr-6"],
        ["--graph-root", "spr-6", "--label", "at-risk"],
    )
] + [
    # A recipe that does not resolve fails the command before it runs, as
    # bv's does: an unknown name, and a path that is not there. The same for
    # --robot-correlation-stats, whose output reads neither flag: bv still
    # resolves the recipe before loading issues.
    {"vbx": command, "bv": command, "name": f"{command} --recipe {recipe}",
     "vbx_args": ["--recipe", recipe], "bv_args": ["--recipe", recipe],
     "rejects": True, "only": {"recipes"}}
    for command in ("robot-triage", "robot-plan", "robot-capacity", "robot-label-health",
                    "robot-metrics", "robot-correlation-stats")
    for recipe in ("no-such-recipe", "missing.yaml")
] + [
    # bv's --alert-label is a filter on the alerts, separate from the --label
    # scope: it keeps the alerts naming the label and drops workspace-wide ones,
    # so an unknown label returns none (vbx-jnm). Two demo labels, because
    # `engine` and `ui` keep different alert types, and an unknown one.
    {"vbx": "robot-alerts", "bv": "robot-alerts", "name": f"robot-alerts --alert-label {label}",
     "vbx_args": ["--alert-label", label], "bv_args": ["--alert-label", label],
     "only": {"demo"}, **ALERTS_PATHS}
    for label in ("engine", "ui", "no-such-label")
] + [
    # bv's --capacity-label is likewise a filter of its own: an exact match on
    # a bead's labels over the scope's candidates, with readiness still read
    # from the whole source (vbx-ko1). `engine` and `ui` simulate different
    # beads, the unknown label is the empty selection, and the last pairs the
    # filter with the --label scope it applies within.
    {"vbx": "robot-capacity", "bv": "robot-capacity", "name": f"robot-capacity {' '.join(args)}",
     "vbx_args": args, "bv_args": args, "only": {"demo"}}
    for args in (
        ["--capacity-label", "engine"],
        ["--capacity-label", "ui"],
        ["--capacity-label", "no-such-label"],
        ["--label", "ui", "--capacity-label", "engine"],
    )
] + [
    # Search (vbx-52c). bv 0.25 guarantees a query that is a bead id that
    # bead, first, even outside the text top-K, and --search-min-score drops
    # candidates below a raw-similarity threshold — exact ids too. Compared on
    # the ranking and what echoes it (SEARCH_KEYS), not the envelope, whose
    # index statistics and hashes are bv's alone. Text mode here; hybrid is
    # compared below.
    {"vbx": "robot-search", "bv": "robot-search", "name": "robot-search " + " ".join(arg or "''" for arg in args),
     "vbx_args": ["--search", query, "--search-limit", limit, *rest],
     "bv_args": ["--search", query, "--search-limit", limit, *rest],
     "keys": SEARCH_KEYS, "only": {fixture}}
    for fixture, query, limit, rest in (
        ("demo", "graph", "5", []),
        ("demo", "graph", "5", ["--search-min-score", "0.3"]),
        ("demo", "graph", "5", ["--search-min-score", "-1"]),
        ("demo", "graph", "5", ["--search-min-score", "1"]),
        ("demo", "graph", "5", ["--search-min-score", ""]),
        ("demo", "vbx-17", "1", []),
        # The control: the same words as tax-7, not spelled as its id, never
        # reach it — which is what makes the next one a test of the guarantee.
        ("search", "tax 7", "3", []),
        ("search", "tax-7", "3", []),
        ("search", "TAX-7", "3", []),
        ("search", "tax-7", "1", []),
        ("search", "tax-7", "3", ["--search-min-score", "0.2"]),
        ("search", "tax-7", "3", ["--search-min-score", "0.5"]),
        ("search", "case-1", "2", []),
        ("search", "CASE-1", "2", []),
        ("search", "tax-70", "3", []),
        # bv 0.26 indexes a bead's external_ref (vbx-7phe). rdy-1 is the only
        # readiness bead carrying one, and gh-4242 appears in no title,
        # description or label, so a hit is the external_ref and nothing else.
        ("readiness", "gh-4242", "3", []),
        ("readiness", "4242", "3", []),
    )
    for args in [[query, limit, *rest]]
] + [
    # Hybrid search (vbx-rgw): the text candidates re-scored by bv's own
    # scorer, compared in full — every component score, recency included,
    # the resolved preset and weights, and ranking_time, the instant recency
    # is measured from. bv takes it from SOURCE_DATE_EPOCH (robotNow, through
    # search.NewHybridScorerAt), and so does vbx, so nothing here is declared.
    # The id queries are the ones that matter: re-ranking can bury the bead
    # whose id was typed, and both promote it back to the front.
    {"vbx": "robot-search", "bv": "robot-search",
     "name": "robot-search hybrid " + " ".join(arg or "''" for arg in args),
     "vbx_args": ["--search", query, "--search-limit", limit, "--search-mode", "hybrid", *rest],
     "bv_args": ["--search", query, "--search-limit", limit, "--search-mode", "hybrid", *rest],
     "keys": (*SEARCH_KEYS, *HYBRID_SEARCH_KEYS, *scope_keys), "only": {fixture}}
    for fixture, query, limit, rest, scope_keys in (
        ("demo", "graph", "5", [], ()),
        ("search", "tax 7", "3", [], ()),
        ("search", "tax-7", "3", [], ()),
        ("search", "TAX-7", "3", [], ()),
        ("search", "tax-7", "1", [], ()),
        ("search", "tax-7", "3", ["--search-min-score", "0.2"], ()),
        ("search", "case-1", "2", [], ()),
        ("search", "tax-70", "3", [], ()),
        ("readiness", "gh-4242", "3", [], ()),
        ("search", "tax-7", "3", ["--search-preset", "bug-hunting"], ()),
        ("search", "tax-7", "3", ["--search-preset", "sprint-planning"], ()),
        ("search", "tax-7", "3", ["--search-preset", "impact-first"], ()),
        ("search", "tax-7", "3", ["--search-preset", "text-only"], ()),
        ("search", "tax-7", "3", ["--label", "tax"], ("scope", "scope_hash", "data_hash")),
    )
    for args in [[query, limit, *rest]]
] + [
    # Each rejected as bv rejects it: exit 2, and bv's message.
    {"vbx": "robot-search", "bv": "robot-search",
     "name": f"robot-search graph --search-min-score {value!r}",
     "vbx_args": ["--search", "graph", "--search-min-score", value],
     "bv_args": ["--search", "graph", "--search-min-score", value],
     "rejects": True, "only": {"demo"}}
    for value in ("2", "-1.5", "abc", "NaN", "inf")
] + [
    # A numeric flag's value that does not parse (vbx-c7ga): bv's pflag
    # failure is cobra's line and exit 1, for an Int and for a Float64 flag,
    # where vbx-cli once took the default and answered.
    {"vbx": vbx_cmd, "bv": bv_cmd, "name": f"{vbx_cmd} {flag} {value}",
     "vbx_args": [*(["--id", "all"] if vbx_cmd == "robot-forecast" else []), flag, value],
     "bv_args": [*(["all"] if vbx_cmd == "robot-forecast" else []), flag, value],
     "rejects": True, "only": {"demo"}}
    for vbx_cmd, bv_cmd, flag, value in (
        ("robot-priority", "robot-priority", "--robot-max-results", "ten"),
        ("robot-capacity", "robot-capacity", "--agents", "four"),
        ("robot-history", "robot-history", "--min-confidence", "high"),
        ("robot-suggest", "robot-suggest", "--suggest-confidence", "x"),
        ("robot-priority", "robot-priority", "--robot-min-confidence", "x"),
        ("robot-forecast", "robot-forecast", "--forecast-agents", "x"),
    )
] + [
    # A bad `--flag=value` boolean and a non-numeric --relations-threshold
    # (vbx-a7h5): the same cobra line and exit 1.
    {"vbx": "robot-triage", "bv": "robot-triage", "name": "robot-triage --robot-triage=maybe",
     "vbx_args": ["--robot-triage=maybe"], "bv_args": ["--robot-triage=maybe"],
     "rejects": True, "only": {"demo"}},
    {"vbx": "robot-file-relations", "bv": "robot-file-relations",
     "name": "robot-file-relations --relations-threshold high",
     "vbx_args": ["--file", "src/parser.go", "--relations-threshold", "high"],
     "bv_args": ["src/parser.go", "--relations-threshold", "high"],
     "rejects": True, "only": {"demo"}},
] + [
    # Search under each scope (vbx-shz): only the scope's beads are eligible
    # results — an exact id outside it included — while the index is the
    # whole workspace's. Compared on the ranking and the scope it names.
    {"vbx": "robot-search", "bv": "robot-search",
     "name": f"robot-search {query} {limit} {' '.join(rest)}",
     "vbx_args": ["--search", query, "--search-limit", limit, *rest],
     "bv_args": ["--search", query, "--search-limit", limit, *rest],
     "keys": (*SEARCH_KEYS, "scope", "scope_hash", "data_hash"), "only": {fixture}}
    for fixture, query, limit, rest in (
        ("demo", "graph", "5", ["--label", "engine"]),
        ("demo", "graph", "5", ["--label", "no-such-label"]),
        ("recipes", "graph", "5", ["--recipe", "actionable"]),
        ("recipes", "graph", "5", ["--recipe", "hub-first.yml", "--label", "ui"]),
        ("search", "tax-7", "3", ["--label", "tax"]),
        ("search", "tax-7", "3", ["--label", "finance"]),
    )
] + [
    # load_stats on the envelope-carrying commands whose usual comparison
    # takes a subtree that leaves it out (vbx-dv5). The rest — label health,
    # flow and attention, suggest, graph, next, capacity, and triage, plan,
    # alerts and metrics (vbx-6su) — compare it already, whole or lifted.
    {"vbx": command, "bv": command, "name": f"{command} load_stats",
     "vbx_args": vbx_args, "bv_args": bv_args,
     "keys": ("load_stats", "source_path", "source_kind"),
     "only": {"dropped", "dropped (beads.db)", "dropped (symlinked)"}}
    for command, vbx_args, bv_args in (
        ("robot-priority", [], []),
        ("robot-insights", [], []),
        ("robot-sprint-list", [], []),
        ("robot-search", ["--search", "import"], ["--search", "import"]),
        ("robot-blocker-chain", ["--id", "drop-2"], ["drop-2"]),
    )
] + [
    # The claim gate over a multi-repository workspace with a dropped record
    # (vbx-koc): no claim, bv's source_authority_incomplete diagnostic, and
    # every recommendation unclaimable. Once found by discovery — the root
    # holds no `.beads`, so both binaries climb to the configuration — and
    # once named with --workspace on both sides (vbx-1y5).
    {"vbx": command, "bv": command, "name": f"{command} workspace claim gate{spelling}",
     "only": {"dropped (workspace)", "dropped (workspace, symlinked)"}, **paths,
     "vbx_args": args, "bv_args": args}
    for command, paths in (("robot-triage", TRIAGE_PATHS), ("robot-next", {}))
    for spelling, args in (("", []),
                           (" --workspace", ["--workspace", ".bv/workspace.yaml"]))
] + [
    # Which graph a directory means (vbx-1y5, ADR-026), over the discovery
    # fixture: a root holding both a `.beads` and a `.bv/workspace.yaml`, and
    # the workspace's members below it. bv 0.25 takes a reachable `.beads`
    # first and climbs to a configuration only without one; --workspace
    # overrides both. Triage and next name every bead they rank, so the wrong
    # graph cannot match.
    #
    # The root's `.beads` also holds a feedback.json with enough verdicts to
    # apply its weights, and bv reads it from the working directory's `.beads`
    # alone — `loader.GetBeadsDir("")` — whichever graph it answers over. So
    # from `notes/` triage reports no feedback block, and triage, next and
    # priority score with the default weights, with --workspace or without
    # (vbx-15s).
    {"vbx": command, "bv": command, "name": f"{command} discovery {where}",
     "only": {"discovery"}, **paths, "vbx_args": args, "bv_args": args,
     **({"cwd": cwd} if cwd else {})}
    for command, paths in (("robot-triage", TRIAGE_PATHS), ("robot-next", {}),
                           ("robot-priority", {"bv_path": "recommendations",
                                               "vbx_path": "recommendations"}))
    for where, cwd, args in (
        ("root with both", None, []),
        ("root with both --workspace", None, ["--workspace", ".bv/workspace.yaml"]),
        ("member below a workspace", "api", []),
        ("folder below a workspace", "notes", []),
        ("folder below a workspace --workspace", "notes",
         ["--workspace", "../.bv/workspace.yaml"]),
    )
] + [
    # bv's opt-in not-ready label-class keeps a bead out of the claimable top
    # picks of triage and --robot-next, and since bv v0.29.0 marks a plan's
    # item not_ready, from the flag or, failing that, the environment
    # (vbx-5ba). Over the feedback fixture, whose fb-6 is a
    # high-ranked bead labelled needs-design. The last run sets both, and the
    # flag must win.
    {"vbx": command, "bv": command, "name": f"{command} {spelling}", "only": {"feedback"},
     **paths, **how}
    for command, paths in (("robot-triage", TRIAGE_PATHS), ("robot-next", {}),
                           ("robot-plan", PLAN_PATHS))
    for spelling, how in (
        (f"--robot-not-ready-labels {NOT_READY}",
         {"vbx_args": ["--robot-not-ready-labels", NOT_READY],
          "bv_args": ["--robot-not-ready-labels", NOT_READY]}),
        (f"BV_ROBOT_NOT_READY_LABELS={NOT_READY}",
         {"env": {"BV_ROBOT_NOT_READY_LABELS": NOT_READY}}),
        (f"--robot-not-ready-labels control BV_ROBOT_NOT_READY_LABELS={NOT_READY}",
         {"vbx_args": ["--robot-not-ready-labels", "control"],
          "bv_args": ["--robot-not-ready-labels", "control"],
          "env": {"BV_ROBOT_NOT_READY_LABELS": NOT_READY}}),
    )
] + [
    # bv v0.30.0 lets the flag modify ~25 commands, and each one's claimable
    # and not_ready then honour the labels (vbx-987b.4.4). Over the feedback
    # fixture, where fb-6 carries the label.
    {"vbx": command, "bv": command, "name": f"{command} --robot-not-ready-labels {NOT_READY}",
     "vbx_args": [*vbx_args, "--robot-not-ready-labels", NOT_READY],
     "bv_args": [*bv_args, "--robot-not-ready-labels", NOT_READY], "only": {fixture}, **paths}
    for command, vbx_args, bv_args, fixture, paths in (
        ("robot-label-flow", [], [], "feedback", LABEL_FLOW_PATHS),
        ("robot-graph", [], [], "feedback", {}),
        ("robot-alerts", [], [], "feedback", ALERTS_PATHS),
        ("robot-capacity", [], [], "feedback", {}),
        ("robot-forecast", ["--id", "all"], ["all"], "feedback", {}),
        ("robot-impact-network", ["--id", "all"], ["all"], "feedback", {}),
        ("robot-burndown", ["--id", "spr-sprint-2"], ["spr-sprint-2"], "sprints", {}),
        ("robot-sprint-show", ["--id", "spr-sprint-2"], ["spr-sprint-2"], "sprints",
         {"bv_path": "sprint", "vbx_path": "sprint", "bv_omitzero": SPRINT_OMITZERO}),
        # bv v0.30.0 marks at-risk beads not_ready; spr-9 carries the label
        # (vbx-qnrz). The sprint-show payloads differ in shape, so the at-risk
        # list is the part compared.
        ("robot-sprint-show", ["--id", "spr-sprint-2"], ["spr-sprint-2"], "sprints",
         {"bv_path": "at_risk", "vbx_path": "at_risk", "name": f"robot-sprint-show --robot-not-ready-labels {NOT_READY} (at_risk)"}),
        ("robot-blocker-chain", ["--id", BLOCKER_CHAIN], [BLOCKER_CHAIN], "demo",
         {"bv_path": "result", "bv_lift": ENVELOPE_KEYS}),
        ("robot-file-beads", ["--file", "src/parser.go"], ["src/parser.go"], "history", {}),
        ("robot-impact", ["--files", "src/parser.go"], ["src/parser.go"], "history", {}),
        ("robot-related", ["--id", "hist-1"], ["hist-1"], "history", {}),
        ("robot-causality", ["--id", "hist-1"], ["hist-1"], "history", {}),
        ("robot-search", ["--search", "design"], ["--search", "design"], "feedback",
         {"keys": SEARCH_KEYS}),
    )
] + [
    # bv v0.27.0's three robot flags (vbx-tk8c): --brief compacts triage to its
    # decision fields (bv's payload is flat beside its envelope, as vbx's is);
    # --robot-include-inactive adds the parked, blocked and container-epic
    # diagnostics the readiness fixture holds; and a history budget leaves the
    # ranking alone whatever it is, so long as the walk finishes.
    {"vbx": "robot-triage", "bv": "robot-triage", "name": f"robot-triage {spelling}",
     "vbx_args": args, "bv_args": args, **how}
    for spelling, args, how in (
        ("--brief", ["--brief"], {"bv_lift": ENVELOPE_KEYS}),
        ("--brief --robot-include-inactive", ["--brief", "--robot-include-inactive"],
         {"bv_lift": ENVELOPE_KEYS}),
        ("--robot-include-inactive", ["--robot-include-inactive"], TRIAGE_PATHS),
        ("--robot-history-timeout-ms 60000", ["--robot-history-timeout-ms", "60000"], TRIAGE_PATHS),
        ("--robot-history-timeout-ms 0", ["--robot-history-timeout-ms", "0"], TRIAGE_PATHS),
    )
] + [
    {"vbx": command, "bv": command, "name": f"{command} --robot-include-inactive",
     "vbx_args": [*vbx_args, "--robot-include-inactive"],
     "bv_args": [*bv_args, "--robot-include-inactive"], **paths}
    for command, vbx_args, bv_args, paths in (
        ("robot-priority", [], [], {"bv_path": "recommendations", "vbx_path": "recommendations"}),
        ("robot-insights", [], [], {}),
        ("robot-capacity", [], [], {}),
        ("robot-forecast", ["--id", "all"], ["all"], {}),
    )
] + [
    # --robot-diff over the history fixture (vbx-9gl): since bv 0.26 both
    # sides are scoped alike — the revision's beads through the same label and
    # recipe selection as the current ones (vbx-hj1) — and both drop
    # tombstones. Across five commits, and across all but the first.
    {"vbx": "robot-diff", "bv": "robot-diff",
     "name": f"robot-diff --diff-since {revision} {' '.join(args)}".strip(),
     "vbx_args": ["--diff-since", revision, *args], "bv_args": ["--diff-since", revision, *args],
     "keys": DIFF_KEYS, "only": {"history"}}
    for revision in ("HEAD~5", "HEAD~12")
    for args in HISTORY_SCOPES
] + [
    # A date, which bv's history loader reads where no revision resolves, for
    # --diff-since as for --as-of (vbx-q8hg).
    {"vbx": "robot-diff", "bv": "robot-diff", "name": "robot-diff --diff-since 2026-08-05",
     "vbx_args": ["--diff-since", "2026-08-05"], "bv_args": ["--diff-since", "2026-08-05"],
     "keys": DIFF_KEYS, "only": {"history"}}
] + [
    # --robot-diff over a multi-repository workspace (vbx-q8hg): bv v0.30.0
    # resolves the revision in each member's own repository, reads each
    # member's beads at its own commit and compares them with the current
    # ones; the resolved revision is the first matching member's. Under each
    # scope, and under --repo — HEAD~12 names nothing in web, which fails the
    # comparison unless --repo passes web over.
    {"vbx": "robot-diff", "bv": "robot-diff",
     "name": f"robot-diff --diff-since {revision} {' '.join(args)} (workspace)".replace("  ", " "),
     "vbx_args": ["--diff-since", revision, *args], "bv_args": ["--diff-since", revision, *args],
     "keys": DIFF_KEYS, "only": {"history (workspace)"}}
    for revision, args in (
        *(("HEAD~5", scope) for scope in ([], *WORKSPACE_HISTORY_SCOPES)),
        ("main~3", []),
        ("2026-08-05", []),
        *(("HEAD~5", scope) for scope in WORKSPACE_REPO_SCOPES if "nope" not in scope),
        ("HEAD~12", ["--repo", "api"]),
        ("HEAD~5", ["--repo", "web", "--graph-root", "web-hist-1"]),
    )
] + [
    # bv's --check-drift --robot-drift against the baseline bv saved into the
    # history fixture, and the one vbx-cli saved into its twin (vbx-6s8): the
    # scope's issues analysed afresh with the source's readiness and the
    # scope's candidates (bv 0.26, vbx-e9j), no envelope, and the process
    # exiting with the verdict — compared too (`exits`).
    {"vbx": "robot-drift", "bv": "robot-drift",
     "name": f"robot-drift {' '.join(args)}".strip(),
     "vbx_args": args, "bv_args": ["--check-drift", *args], "exits": True,
     "only": {"history", "history (vbx baseline)"}}
    for args in HISTORY_SCOPES
] + [
    # With no baseline, bv's error, under a scope or not.
    {"vbx": "robot-drift", "bv": "robot-drift", "name": f"robot-drift no baseline {' '.join(args)}".strip(),
     "vbx_args": args, "bv_args": ["--check-drift", *args], "rejects": True, "only": {"demo"}}
    for args in ([], ["--label", "engine"])
] + [
    # bv's --robot-forecast takes the bead or `all` as its value; vbx-cli's
    # takes --id. Forecasts over the scope's candidates, filtered by
    # --forecast-label and --forecast-sprint.
    {"vbx": "robot-forecast", "bv": "robot-forecast",
     "name": f"robot-forecast {' '.join(args)}",
     "vbx_args": ["--id", *args], "bv_args": args, "only": {fixture}}
    for fixture, args in FORECAST_RUNS
] + [
    # A bead outside the forecast's targets, and a sprint that is not there,
    # are bv's errors: vbx-12 is a neighbour of the ui label, not one of its
    # beads.
    {"vbx": "robot-forecast", "bv": "robot-forecast",
     "name": f"robot-forecast {' '.join(args)}",
     "vbx_args": ["--id", *args], "bv_args": args, "rejects": True, "only": {fixture}}
    for fixture, args in (
        ("demo", ["vbx-12", "--label", "ui"]),
        ("demo", ["no-such-bead"]),
        ("sprints", ["all", "--forecast-sprint", "no-such-sprint"]),
    )
] + [
    # The history-correlation commands, unscoped with bv's modifiers (vbx-k7j).
    {"vbx": command, "bv": command, "name": f"{command} {' '.join(bv_args)}".strip(),
     "vbx_args": vbx_args, "bv_args": bv_args, "only": {"history", "history (beads.db only)"}}
    for command, vbx_args, bv_args in HISTORY_RUNS
] + [
    # The same commands over a multi-repository workspace (vbx-njl2): one
    # report per member, walked in the member's own repository and qualified
    # to the workspace's ids, then merged. Every run of the history fixture,
    # and every scoped one, with its bead ids qualified to the api member's;
    # a path finds the member's file one directory down.
    {"vbx": command, "bv": command, "name": f"{command} {' '.join(workspace_ids([*bv_args, *scope]))} (workspace)".replace("  ", " "),
     "vbx_args": workspace_ids([*vbx_args, *scope]), "bv_args": workspace_ids([*bv_args, *scope]),
     "only": {"history (workspace)"},
     **({"rejects": True} if command in HISTORY_BEAD_COMMANDS | {"robot-impact-network"}
        and "--id" in vbx_args and vbx_args[1] != "all" and "no-such-label" in scope else {})}
    for command, vbx_args, bv_args, scope in (
        *[(c, v, b, []) for c, v, b in HISTORY_RUNS],
        *[(c, v, b, scope) for c, v, b in HISTORY_SCOPED_RUNS for scope in HISTORY_SCOPES if scope],
        *[(c, v, b, []) for c, v, b in WORKSPACE_HISTORY_RUNS],
    )
] + [
    # And under --repo (vbx-3q2e): only the members the filter matches are
    # walked. api-hist-5 is outside `WEB-` and `nope`, where the bead
    # commands are bv's "not found".
    {"vbx": command, "bv": command, "name": f"{command} {' '.join(workspace_ids([*bv_args, *scope]))} (workspace)".replace("  ", " "),
     "vbx_args": workspace_ids([*vbx_args, *scope]), "bv_args": workspace_ids([*bv_args, *scope]),
     "only": {"history (workspace)"},
     **({"rejects": True} if command in HISTORY_BEAD_COMMANDS | {"robot-impact-network"}
        and "--id" in vbx_args and vbx_args[1] != "all" and scope[1] in ("WEB-", "nope") else {})}
    for command, vbx_args, bv_args in HISTORY_SCOPED_RUNS
    for scope in WORKSPACE_REPO_SCOPES
] + [
    # bv's --bead-history over the workspace (vbx-3q2e), which vbx-cli spells
    # --robot-history --id: a bead of each member, with each of its modifiers,
    # under a scope and under --repo — a bead outside the repo is bv's empty
    # history, not an error. Over the compact twin, whose beads bv's -G
    # filter can find (FIXTURES). Not under --history-limit: bv's -G walk
    # takes the last N commits that touched the bead, vbx's snapshot walk —
    # bv's own above 64 KB — the last N commits, so the events differ.
    {"vbx": "robot-history", "bv": "bead-history",
     "name": f"bead-history {bead} {' '.join(args)} (workspace)".replace("  ", " "),
     "vbx_args": ["--id", bead, *args], "bv_args": [bead, *args], "only": {COMPACT_WORKSPACE}}
    for bead, args in (
        ("api-hist-1", []),
        ("api-hist-3", ["--history-since", "2026-08-06"]),
        ("api-hist-5", ["--min-confidence", "0.8"]),
        ("web-hist-3", []),
        ("web-hist-1", ["--label", "parser"]),
        ("api-hist-5", ["--repo", "api"]),
        ("api-hist-5", ["--repo", "web"]),
    )
] + [
    # bv v0.30.0's --robot-commit (vbx-x857): the beads a commit is linked to,
    # each with reject_command and ignore_command, an orphan's candidates
    # with only a confirm_command, and a commit outside the walked window
    # correlated directly. bv takes the revision as the flag's value, vbx-cli
    # through --id; HEAD~n names every commit of the fixture, whose dates
    # are fixed, and a short sha and a branch name are revisions too.
    {"vbx": "robot-commit", "bv": "robot-commit",
     "name": f"robot-commit {revision} {' '.join(args)}".strip(),
     "vbx_args": ["--id", revision, *args], "bv_args": [revision, *args],
     "only": {"history"}, **how}
    for revision, args, how in (
        *[(f"HEAD~{n}", [], {}) for n in range(HISTORY_COMMIT_COUNT)],
        ("HEAD", ["--history-limit", "3"], {}),
        ("HEAD~9", ["--history-limit", "3"], {}),
        ("HEAD~12", ["--history-limit", "1"], {}),
        ("main", [], {}),
        ("HEAD~5", ["--min-confidence", "0.99"], {}),
        ("HEAD~5", ["--robot-min-confidence", "0.99"], {}),
        ("HEAD~5", ["--robot-max-results", "1"], {}),
        ("HEAD~3", ["--robot-max-results", "1"], {}),
        ("HEAD~5", ["--label", "parser"], {}),
        ("HEAD~5", ["--label", "no-such-label"], {}),
        ("HEAD~5", ["--recipe", "actionable"], {}),
        ("HEAD~5", ["--recipe", "actionable", "--label", "parser"], {}),
        ("HEAD~5", ["--robot-not-ready-labels", "parser"], {}),
        ("HEAD~5", ["--history-since", "2026-08-06"], {}),
        ("no-such-commit", [], {"rejects": True}),
    )
] + [
    # --robot-commit over a multi-repository workspace (vbx-0o1z): bv resolves
    # the revision in every member's repository and looks the commit up over
    # the members of the one that holds it. HEAD names a commit in both, which
    # bv refuses as ambiguous; HEAD~10 is only in api, whose history is
    # longer. The fixture's dates are fixed, so a short sha names the same
    # commit on every run: 161bdd0 and 7c819ce are api's, d656b8e, ec7d6f1
    # and c45fb4f (which no bead accounts for) web's.
    {"vbx": "robot-commit", "bv": "robot-commit",
     "name": f"robot-commit {revision} {' '.join(args)} (workspace)".replace("  ", " "),
     "vbx_args": ["--id", revision, *args], "bv_args": [revision, *args],
     "only": {"history (workspace)"}, **how}
    for revision, args, how in (
        ("HEAD", [], {"rejects": True}),
        ("HEAD~10", [], {}),
        ("161bdd0", [], {}),
        ("7c819ce", [], {}),
        ("d656b8e", [], {}),
        ("ec7d6f1", [], {}),
        ("c45fb4f", [], {}),
        ("c45fb4f", ["--robot-max-results", "1"], {}),
        ("161bdd0", ["--history-limit", "3"], {}),
        ("161bdd0", ["--label", "parser"], {}),
        ("ec7d6f1", ["--recipe", "actionable"], {}),
        ("no-such-commit", [], {"rejects": True}),
        # Under --repo the revision is resolved only in the members the
        # filter matches (vbx-i066): HEAD is no longer ambiguous, and a
        # commit of a member it excludes is not found.
        ("HEAD", ["--repo", "web"], {}),
        ("HEAD", ["--repo", "api"], {}),
        ("161bdd0", ["--repo", "api"], {}),
        ("161bdd0", ["--repo", "web"], {"rejects": True}),
        ("HEAD", ["--repo", "nope"], {"rejects": True}),
    )
] + [
    # And under every scope: the report is built from the scope's beads.
    {"vbx": command, "bv": command, "name": f"{command} {' '.join([*bv_args, *scope])}".strip(),
     "vbx_args": [*vbx_args, *scope], "bv_args": [*bv_args, *scope], "only": {"history"},
     **({"rejects": True} if command in HISTORY_BEAD_COMMANDS | {"robot-impact-network"}
        and "--id" in vbx_args and vbx_args[1] != "all" and "no-such-label" in scope else {})}
    for command, vbx_args, bv_args in HISTORY_SCOPED_RUNS
    for scope in HISTORY_SCOPES if scope
] + [
    # --as-of: each command at each revision, then under each scope.
    {"vbx": command, "bv": command,
     "name": f"{command} {' '.join([*bv_args, '--as-of', revision, *scope])}".strip(),
     "vbx_args": [*vbx_args, "--as-of", revision, *scope],
     "bv_args": [*bv_args, "--as-of", revision, *scope], "only": {"history"},
     **({"rejects": True} if command in HISTORY_BEAD_COMMANDS | {"robot-impact-network"}
        and "--id" in vbx_args and vbx_args[1] != "all" and "no-such-label" in scope else {})}
    for command, vbx_args, bv_args in HISTORY_SCOPED_RUNS
    for revision, scope in (
        [(revision, []) for revision in HISTORY_AS_OF_REVISIONS]
        + [(HISTORY_AS_OF_REVISIONS[0], scope) for scope in HISTORY_AS_OF_SCOPES])
] + [
    # --as-of over a multi-repository workspace (vbx-jaek): bv resolves the
    # revision in each member's own repository, reads each member's beads at
    # its own commit, and walks each from there. The same runs as above,
    # with their bead ids qualified to the api member's.
    {"vbx": command, "bv": command,
     "name": f"{command} {' '.join(workspace_ids([*bv_args, '--as-of', revision, *scope]))} (workspace)".replace("  ", " "),
     "vbx_args": workspace_ids([*vbx_args, "--as-of", revision, *scope]),
     "bv_args": workspace_ids([*bv_args, "--as-of", revision, *scope]), "only": {"history (workspace)"},
     **({"rejects": True} if command in HISTORY_BEAD_COMMANDS | {"robot-impact-network"}
        and "--id" in vbx_args and vbx_args[1] != "all"
        and ("no-such-label" in scope or "web" in scope) else {})}
    for command, vbx_args, bv_args in HISTORY_SCOPED_RUNS
    for revision, scope in (
        [(revision, []) for revision in HISTORY_AS_OF_REVISIONS]
        + [(HISTORY_AS_OF_REVISIONS[0], workspace_ids(scope)) for scope in HISTORY_AS_OF_SCOPES]
        # Under --repo only the members it matches name the as_of_commit
        # (vbx-3q2e), and only they must resolve the revision: HEAD~12 is
        # past web's nine commits, which fails the load without the filter.
        + [("HEAD~7", ["--repo", "web"]), ("HEAD~12", ["--repo", "api"])])
] + [
    {"vbx": command, "bv": command, "name": f"{command} {' '.join(bv_args)}",
     "vbx_args": vbx_args, "bv_args": bv_args, "rejects": True, "only": {"history"}}
    for command, vbx_args, bv_args in HISTORY_REJECTS
] + [
    {"vbx": command, "bv": command, "name": f"{command} {' '.join(bv_args)}",
     "vbx_args": vbx_args, "bv_args": bv_args, "rejects": True, "only": {"demo"}}
    for command, vbx_args, bv_args in GRAPH_ROOT_REJECTS
] + [
    {"vbx": command, "bv": command, "name": f"{command} {' '.join(bv_args)}",
     "vbx_args": vbx_args, "bv_args": bv_args, "only": {"history"},
     "env": {"BV_NO_CACHE": "1"}}
    for command, vbx_args, bv_args in HISTORY_ID_PATTERN_RUNS
] + [
    {"vbx": command, "bv": command, "name": f"{command} {' '.join(bv_args)}",
     "vbx_args": vbx_args, "bv_args": bv_args, "rejects": True, "only": {"history"}}
    for command, vbx_args, bv_args in HISTORY_ID_PATTERN_REJECTS
] + [
    {"vbx": command, "bv": command, "name": f"{command} {' '.join(bv_args)}".strip(),
     "vbx_args": vbx_args, "bv_args": bv_args, "rejects": True, "only": {"demo"}}
    for command, vbx_args, bv_args in MODIFIER_REJECTS
] + [
    {"vbx": command, "bv": command, "name": f"{command} {' '.join(args)}",
     "vbx_args": args, "bv_args": args, "vbx_refuses": message, "only": {"demo"}}
    for command, args, message in UNHONOURED_REFUSALS
] + [
    {"vbx": command, "bv": command, "name": f"{command} {' '.join(args)}",
     "vbx_args": args, "bv_args": args, "only": {"demo"}, **paths}
    for command, args, paths in MODIFIER_RUNS
]


# Recording triage feedback: bv's --feedback-accept/-ignore/-reset/-show
# (vbx-rt3). These are not robot commands — they print prose, and all but show
# write .beads/feedback.json — so they are run as sequences rather than as one
# robot call each. Every sequence runs on a fresh copy of the workspace's
# .beads per binary, so the fixture is never touched and the two sides start
# from the same file. Each step's exit status and output are compared — the
# prose exactly, show's JSON parsed with the float tolerance — a failing step's
# stderr too, and then the feedback.json each side was left with, parsed, with
# FEEDBACK_TIME_KEYS dropped.
#
# The clock: bv stamps every event and adjustment with time.Now and scores the
# verdict at the wall clock — its --feedback-accept never reads
# SOURCE_DATE_EPOCH — and vbx matches it there. The stamps are dropped; the
# score is computed by both sides within the same second or two, and differs
# by far less than the float tolerance. A show after a write, or with no file,
# reports a wall-clock updated_at, which is dropped there and only there.
FEEDBACK_TIME_KEYS = {"created_at", "updated_at", "timestamp", "last_updated"}
# bv's --robot-ignore-correlation (vbx-v71u.2) records a verdict on one
# commit-to-bead link in .beads/correlation_feedback.jsonl and prints bv's
# result map under its robot envelope. The envelope's provenance is compared
# by every robot command already, so here it is dropped with the two keys vbx
# does not port (and `version`, `feedback_at`, a wall-clock stamp). `orig_conf` — the strategy's confidence, in the printed
# result and in the stored record — is dropped too: bv generates the report
# for one bead, and over this fixture that takes the `git log -G'"id":\s*…'`
# path whose `\s` the macOS git regex reads as a literal s (see
# HISTORY_RUNS), so bv's number there is a fact about the host's git, not
# about the command.
CORRELATION_FEEDBACK_FLAGS = {
    "--robot-ignore-correlation", "--robot-confirm-correlation",
    "--robot-reject-correlation", "--robot-explain-correlation"}
CORRELATION_FEEDBACK_VOLATILE = {
    "orig_conf", "original_conf", "generated_at", "data_hash", "output_format", "source_path",
    "source_kind", "scope", "scope_hash", "load_stats", "version", "feedback_at",
    *ENVELOPE_ONLY_KEYS}
# --robot-correlation-stats averages orig_conf over the confirmed and the
# rejected links, so its averages carry the same host difference.
CORRELATION_STATS_DERIVED = {"avg_confirm_conf", "avg_reject_conf"}
# --robot-explain-correlation scores the commit from the same confidence, and
# so from the same strategy match, as orig_conf above: on this fixture bv's
# git reads one signal fewer, so everything derived from the commit's methods
# differs by host, not by command. What is compared is the link, the stored
# verdict, and the recommendation once a verdict has replaced the derived one.
CORRELATION_EXPLAIN_DERIVED = {
    "confidence", "confidence_pct", "level", "method", "signals", "total_weight", "summary"}
FEEDBACK_COMPARISONS = [
    # Over every fixture: most have no feedback.json, so these prove the
    # defaults, an unknown bead, and that reset creates the file bv creates.
    {"name": "feedback-show", "steps": [["--feedback-show"]]},
    {"name": "feedback-reset", "steps": [["--feedback-reset"], ["--feedback-show"]]},
    {"name": "feedback-accept no-such-bead",
     "steps": [["--feedback-accept", "no-such-bead"]]},
    # Verdicts on beads with an impact score and on a closed one (score 0).
    # Over feedback-few, the third verdict is the one that turns the weights
    # on; over feedback, they add to four.
    {"name": "feedback-accept/ignore", "only": {"feedback", "feedback-few"},
     "steps": [["--feedback-accept", "fb-5"], ["--feedback-ignore", "fb-1"],
               ["--feedback-ignore", "fb-8"], ["--feedback-show"]]},
    # Ignoring a commit-to-bead link (bv 0.27): by a short SHA, with a reason
    # and an author; a verdict on a link the bead does not carry, a malformed
    # argument and an unknown bead, which bv refuses in its own words. The SHA
    # is the history fixture's "Parse nested blocks (hist-1)" commit, whose
    # hash is fixed by the dates and authors the fixture pins.
    {"name": "ignore-correlation", "only": {"history"}, "whole_workspace": True,
     "steps": [["--robot-ignore-correlation", "161bdd0:hist-1",
                "--correlation-by", "parity", "--correlation-reason", "noise"],
               ["--robot-ignore-correlation", "161bdd0:hist-1"],
               ["--robot-ignore-correlation", "161bdd0:no-such-bead"],
               ["--robot-ignore-correlation", "deadbeef:hist-1"],
               ["--robot-ignore-correlation", "nocolon"],
               ["--robot-ignore-correlation", "161bdd0:"]]},
    # The other verdicts and the explanation (vbx-2wsb): each by a short SHA,
    # an explanation after a verdict carrying it, a confirmation of a commit
    # the bead does not link (resolved in the repository, recorded at
    # confidence 0), and bv's refusals — an unlinked commit for a reject or an
    # explain, an unknown commit anywhere, an unknown bead, a malformed link.
    {"name": "confirm-reject-explain-correlation", "only": {"history"}, "whole_workspace": True,
     "steps": [["--robot-explain-correlation", "161bdd0:hist-1"],
               ["--robot-reject-correlation", "161bdd0:hist-1",
                "--correlation-by", "parity", "--correlation-reason", "wrong"],
               ["--robot-explain-correlation", "161bdd0:hist-1"],
               ["--robot-confirm-correlation", "161bdd0:hist-1",
                "--correlation-reason", "after all"],
               ["--robot-explain-correlation", "161bdd0:hist-1"],
               ["--robot-confirm-correlation", "HEAD:hist-1"],
               ["--robot-reject-correlation", "HEAD:hist-2"],
               ["--robot-explain-correlation", "deadbeef:hist-1"],
               ["--robot-confirm-correlation", "deadbeef:hist-1"],
               ["--robot-confirm-correlation", "161bdd0:no-such-bead"],
               ["--robot-explain-correlation", "nocolon"],
               ["--robot-confirm-correlation", "161bdd0:"]]},
    # The same verdicts over a multi-repository workspace (vbx-0o1z): each is
    # written to the store of the member that holds the bead, keyed on the
    # member's own id, and read back by the explanation and by the stats,
    # which add every member's up. A confirmed commit the report has not
    # linked is resolved in that member's repository — HEAD is web's own
    # there. A bead no member's prefix begins fails before any report. The
    # stats' averages are drawn from orig_conf, and dropped with it.
    {"name": "correlation feedback (workspace)", "only": {"history (workspace)"},
     "whole_workspace": True,
     "steps": [["--robot-correlation-stats"],
               ["--robot-explain-correlation", "161bdd0:api-hist-1"],
               ["--robot-reject-correlation", "161bdd0:api-hist-1",
                "--correlation-by", "parity", "--correlation-reason", "wrong"],
               ["--robot-explain-correlation", "161bdd0:api-hist-1"],
               ["--robot-confirm-correlation", "161bdd0:api-hist-1",
                "--correlation-reason", "after all"],
               ["--robot-ignore-correlation", "ec7d6f1:web-hist-3"],
               ["--robot-explain-correlation", "ec7d6f1:web-hist-3"],
               ["--robot-confirm-correlation", "HEAD:web-hist-1"],
               ["--robot-reject-correlation", "HEAD:web-hist-2"],
               ["--robot-confirm-correlation", "deadbeef:api-hist-1"],
               ["--robot-confirm-correlation", "161bdd0:api-no-such"],
               ["--robot-confirm-correlation", "161bdd0:no-such-bead"],
               ["--robot-explain-correlation", "161bdd0:no-such-bead"],
               ["--robot-correlation-stats"]]},
    # A tombstone is not found; the bead it blocked is.
    {"name": "feedback-accept tombstone", "only": {"readiness", "readiness (beads.db)"},
     "steps": [["--feedback-accept", "rdy-10"], ["--feedback-accept", "rdy-11"]]},
    # A verdict that lands over a load that dropped records: the loader's
    # warnings first on stderr, then bv's two lines on stdout (vbx-1l6).
    {"name": "feedback-accept over dropped records", "only": {"dropped", "dropped (beads.db)"},
     "steps": [["--feedback-ignore", "drop-1"], ["--feedback-show"]]},
    # Where no .beads is reachable and every robot command answers over the
    # workspace found above (ADR-026), bv answers the feedback flags before
    # discovery and before --workspace (vbx-v1t): over the folder's own
    # .beads, which is not there. Show reports the defaults, reset cannot
    # write, and a verdict — even on a member's bead — fails to load, with no
    # discovery notice and no member warnings. Each runs on a copy of the
    # whole workspace, so a feedback.json either side leaves anywhere in it
    # is compared.
    {"name": "feedback in a discovered workspace", "only": {"dropped (workspace)"},
     "whole_workspace": True,
     "steps": [["--feedback-show"], ["--feedback-reset"],
               ["--feedback-accept", "no-such-bead"], ["--feedback-accept", "api-1"],
               ["--feedback-ignore", "web-1", "--workspace", ".bv/workspace.yaml"]]},
    # Below a root holding a .beads of its own: a verdict recorded at the root
    # is the root's, and from a folder below it bv neither shows it nor adds
    # to it — the folder's own .beads is the one it reads.
    {"name": "feedback below a workspace root", "only": {"discovery"},
     "whole_workspace": True,
     "steps": [["--feedback-accept", "vbx-2"],
               {"cwd": "notes", "args": ["--feedback-show"]},
               {"cwd": "notes", "args": ["--feedback-reset"]},
               {"cwd": "notes", "args": ["--feedback-accept", "api-1"]},
               ["--feedback-show"]]},
]


# bv's --save-baseline (vbx-6s8): each binary saves a baseline into its own
# copy of the whole history repository — inside it, so the commit, its subject
# and the branch are recorded and compared — and the printed summary and the
# file are compared. Only created_at is the wall clock on both sides (bv's
# baseline.New never reads SOURCE_DATE_EPOCH); it is dropped from the file and
# its line from the summary.
# bv's self-description: --robot-capabilities, --robot-schema, --robot-docs
# and --robot-help print static text, answered before any workspace is read.
# vbx serves bv's own output, captured at the engine's version by
# scripts/vendor-selfdescribe.py, so each is compared byte for byte — exit
# status, stdout and stderr — with the clock pinned. bv's topic is the flag's
# value; vbx's is --id. --robot-schema --format toon is compared too: the
# schema's anyOf lists of objects are what once nested differently (vbx-qhsr);
# bv needs `tru` on the PATH for it, and without one the difference is declared.
DESCRIBE_ONLY = {"only": {"demo"}}
DESCRIBE_COMPARISONS = [
    {"name": "robot-capabilities", "vbx": "robot-capabilities",
     "vbx_args": ["--robot-capabilities"], "bv_args": ["--robot-capabilities"], **DESCRIBE_ONLY},
    {"name": "robot-schema", "vbx": "robot-schema",
     "vbx_args": ["--robot-schema"], "bv_args": ["--robot-schema"], **DESCRIBE_ONLY},
    {"name": "robot-schema --format toon", "vbx": "robot-schema",
     "vbx_args": ["--robot-schema", "--format", "toon"],
     "bv_args": ["--robot-schema", "--format", "toon"], **DESCRIBE_ONLY},
    {"name": "robot-schema --schema-command robot-triage", "vbx": "robot-schema",
     "vbx_args": ["--robot-schema", "--schema-command", "robot-triage"],
     "bv_args": ["--robot-schema", "--schema-command", "robot-triage"], **DESCRIBE_ONLY},
    {"name": "robot-schema --schema-command robot-trige", "vbx": "robot-schema",
     "vbx_args": ["--robot-schema", "--schema-command", "robot-trige"],
     "bv_args": ["--robot-schema", "--schema-command", "robot-trige"], **DESCRIBE_ONLY},
    *({"name": f"robot-docs {topic}", "vbx": "robot-docs",
       "vbx_args": ["--robot-docs", "--id", topic], "bv_args": ["--robot-docs", topic],
       **DESCRIBE_ONLY}
      for topic in ("guide", "commands", "examples", "env", "exit-codes", "all", "gide", "nonsense")),
    {"name": "robot-help", "vbx": "robot-help",
     "vbx_args": ["--robot-help"], "bv_args": ["--robot-help"], **DESCRIBE_ONLY},
]


BASELINE_SAVE_COMPARISONS = [
    {"name": "save-baseline", "only": {"history"},
     "args": ["--save-baseline", "parity baseline"]},
]


# Reports: bv 0.25's --export / --export-md (vbx-im9). Not robot commands —
# each writes a file and prints two progress lines — so each is run once per
# binary, writing to the same path in turn, and compared on its exit status,
# stdout, stderr and the file it left. The clock is pinned, so the file is
# compared byte for byte; only a JSON report is parsed, to drop
# ENVELOPE_ONLY_KEYS from its top level exactly as from a robot envelope —
# GenerateReport writes bv's source_authority, which vbx does not port.
#
# The placeholders are files written fresh for every workspace: {out} the
# report, {template} EXPORT_TEMPLATE, and each EXPORT_RECIPES key its recipe,
# whose export defaults the explicit flags then override or not. Over the demo
# and the readiness fixture, whose tombstones, deferrals and missing blockers
# are what decide each bead's claim command in the report.
EXPORT_TEMPLATE = (
    "# {{.Title}} ({{len .Issues}} beads, {{.GeneratedAt}})\n"
    "{{range .Issues}}- [{{.Status}}] {{.ID}} P{{.Priority}} {{.Title}}"
    "{{range .Labels}} #{{.}}{{end}}\n{{end}}"
    "{{if .Graph}}\n```mermaid\n{{.Graph}}```\n{{end}}"
)
EXPORT_RECIPES = {
    # Export defaults the flags leave alone, then override.
    "recipe_json": "name: export-json\ndescription: Open beads as JSON\n"
                   "filters:\n  status: [open]\n"
                   "export:\n  format: json\n  include_graph: false\n",
    # A template default, which an explicit empty --export-template disables.
    "recipe_template": "name: export-template\ndescription: Templated\n"
                       "export:\n  template: {template}\n",
}
EXPORT_ONLY = {"demo", "readiness"}
# bv prints the loader's warnings before an export's progress lines, and before
# its warning for a label that matches nothing; these runs cover the
# dropped-records fixtures too, a workspace member's warnings among them
# (vbx-1l6).
EXPORT_DROPPED = {"dropped", "dropped (beads.db)", "dropped (workspace)", *SYMLINKED}
EXPORT_OVER_DROPPED = ([], ["--label", "no-such-label"])
EXPORT_COMPARISONS = [
    {"name": f"export {' '.join(args)}".strip(), "args": args,
     "only": EXPORT_ONLY | EXPORT_DROPPED if args in EXPORT_OVER_DROPPED else EXPORT_ONLY}
    for args in (
        [],
        ["--export-format", "markdown"],
        ["--export-format", "json"],
        ["--export-format", "csv"],
        ["--export-format", "mermaid"],
        ["--export-format", "html"],
        ["--export-include-graph=false"],
        ["--export-format", "json", "--export-include-graph=false"],
        ["--export-format", "csv", "--export-include-graph=false"],
        ["--export-template", "{template}"],
        ["--export-template={template}", "--export-include-graph=false"],
        ["--recipe", "actionable"],
        ["--recipe", "{recipe_json}"],
        ["--recipe", "{recipe_json}", "--export-format", "csv"],
        ["--recipe", "{recipe_json}", "--export-include-graph"],
        ["--recipe", "{recipe_template}"],
        ["--recipe", "{recipe_template}", "--export-template="],
        ["--label", "engine"],
        ["--label", "no-such-label"],
        # Rejected combinations: each must fail on both sides with bv's text.
        ["--export-format", "mermaid", "--export-include-graph=false"],
        ["--export-format", "csv", "--export-include-graph"],
        ["--export-format", "json", "--export-template", "{template}"],
        ["--export-format", "pdf"],
        ["--export-template", "{missing}"],
    )
] + [
    # bv's older flag, which forces Markdown unless --export-format names one.
    {"name": f"export-md {' '.join(args)}".strip(), "args": args, "flag": "--export-md",
     "only": EXPORT_ONLY | EXPORT_DROPPED if args in EXPORT_OVER_DROPPED else EXPORT_ONLY}
    for args in ([], ["--export-format", "json"], ["--export-format", "html"])
] + [
    # bv v0.29.0's "Changes since" summary (vbx-axvt): --diff-since beside an
    # export renders --robot-diff's scoped diff into the report, over the
    # history fixture whose commits it compares, in each format that takes
    # it and under the export's scopes. The last two are bv's refusals.
    {"name": f"{flag.removeprefix('--')} --diff-since {revision} {' '.join(args)}".strip(),
     "args": ["--diff-since", revision, *args], "flag": flag, "only": {"history"}}
    for flag, revision, args in (
        ("--export", "HEAD~5", []),
        ("--export", "HEAD~12", []),
        ("--export", "HEAD~5", ["--export-format", "json"]),
        ("--export", "HEAD~5", ["--export-format", "html"]),
        ("--export", "HEAD~5", ["--label", "parser"]),
        ("--export", "HEAD~5", ["--recipe", "actionable"]),
        ("--export", "HEAD~12", ["--recipe", "actionable", "--label", "parser"]),
        ("--export-md", "HEAD~5", []),
        ("--export-md", "HEAD~12", ["--export-format", "json"]),
        ("--export", "HEAD~5", ["--export-format", "csv", "--export-include-graph=false"]),
        ("--export", "HEAD~5", ["--export-template", "{template}"]),
        # bv v0.30.0's --graph-root scopes the report and, with it, the
        # summary (vbx-8051): hist-1 roots hist-2 and hist-3.
        ("--export", "HEAD~5", ["--graph-root", "hist-1"]),
        ("--export", "HEAD~12", ["--graph-root", "hist-1", "--export-format", "json"]),
        ("--export", "HEAD~5", ["--graph-root", "hist-1", "--label", "parser"]),
    )
] + [
    # bv v0.30.0 scopes --export / --export-md to --graph-root's descendants
    # (vbx-8051); a root outside the scope is bv's refusal, exit 1.
    {"name": f"{flag.removeprefix('--')} {' '.join(args)}", "args": args, "flag": flag,
     "only": {"demo"}}
    for flag, args in (
        ("--export", ["--graph-root", "vbx-3"]),
        ("--export", ["--graph-root", "vbx-3", "--export-format", "json"]),
        ("--export", ["--graph-root", "vbx-3", "--export-format", "html"]),
        ("--export", ["--graph-root", "vbx-10", "--label", "engine"]),
        ("--export", ["--graph-root", "vbx-3", "--recipe", "actionable"]),
        ("--export-md", ["--graph-root", "vbx-3"]),
        ("--export", ["--graph-root", "no-such-bead"]),
        ("--export", ["--graph-root", "vbx-3", "--label", "ui"]),
    )
] + [
    # bv's --priority-brief (vbx-rw1x): a triage and the decision intel beside
    # it, as Markdown. Over the demo and the readiness fixture, in each scope
    # and with each modifier that reaches it; the history fixture's commits
    # give --diff-since something to compare.
    {"name": f"priority-brief {' '.join(args)}".strip()
     + ("" if only == {"demo"} else f" ({'+'.join(sorted(only))})"), "args": args,
     "flag": "--priority-brief", "only": only}
    for only, args in (
        (EXPORT_ONLY, []),
        ({"demo"}, ["--robot-max-results", "2"]),
        ({"demo"}, ["--robot-include-inactive"]),
        ({"demo"}, ["--label", "engine"]),
        ({"demo"}, ["--recipe", "actionable"]),
        ({"demo"}, ["--graph-root", "vbx-3"]),
        ({"demo"}, ["--graph-root", "no-such-bead"]),
        ({"demo"}, ["--graph-root", "vbx-3", "--recipe", "actionable"]),
        ({"history"}, ["--graph-root", "hist-1", "--recipe", "actionable"]),
        ({"readiness"}, ["--robot-not-ready-labels", "blocked"]),
        ({"sprints"}, []),
        ({"feedback"}, []),
        ({"history"}, ["--diff-since", "HEAD~5"]),
        ({"history"}, ["--diff-since", "HEAD~12", "--label", "parser"]),
    )
] + [
    # bv's --emit-script (vbx-qajc): the shell script of the top ready beads,
    # on stdout. Its header's "# Source authority:" line is bv's multi-source
    # selection report, which vbx does not carry (ADR-024), so it is dropped
    # from bv's output (SOURCE_AUTHORITY_LINE).
    {"name": f"emit-script {' '.join(args)}".strip()
     + ("" if only == {"demo"} else f" ({'+'.join(sorted(only))})"), "args": args,
     "flag": "--emit-script", "only": only}
    for only, args in (
        (EXPORT_ONLY, []),
        ({"demo"}, ["--script-limit", "2"]),
        ({"demo"}, ["--script-format", "fish"]),
        ({"demo"}, ["--script-format", "zsh", "--script-limit", "3"]),
        ({"demo"}, ["--robot-max-results", "2"]),
        ({"demo"}, ["--script-limit", "4", "--robot-max-results", "2"]),
        ({"demo"}, ["--robot-include-inactive"]),
        ({"demo"}, ["--label", "engine"]),
        ({"demo"}, ["--recipe", "actionable"]),
        ({"readiness"}, ["--robot-not-ready-labels", "blocked"]),
        ({"sprints"}, []),
        ({"demo"}, ["--script-format", "powershell"]),
        ({"demo"}, ["--robot-triage"]),
        ({"demo"}, ["--robot-insights"]),
    )
] + [
    # bv's --export-graph (vbx-qajc): the interactive HTML page. bv's page
    # embeds its robot envelope, whose version, authority_hash and
    # source_authority vbx does not carry (ADR-023, ADR-024), and the
    # milliseconds each analysis took; GRAPH_VOLATILE normalises those.
    {"name": f"export-graph {' '.join(args)}".strip()
     + ("" if only == {"demo"} else f" ({'+'.join(sorted(only))})"), "args": args,
     "flag": "--export-graph", "ext": ".html", "only": only}
    for only, args in (
        (EXPORT_ONLY, []),
        ({"demo"}, ["--graph-title", "Parity"]),
        ({"demo"}, ["--robot-include-inactive"]),
        ({"demo"}, ["--label", "engine"]),
        ({"demo"}, ["--graph-root", "vbx-3"]),
        ({"demo"}, ["--graph-root", "no-such-bead"]),
        ({"readiness"}, ["--robot-not-ready-labels", "blocked"]),
        ({"history"}, ["--diff-since", "HEAD~5"]),
        ({"demo"}, ["--graph-preset", "roomy"]),
    )
] + [
    # --diff-since beside the export that does not read it (vbx-qajc): bv
    # accepts it silently; vbx-cli refuses rather than answer for the present
    # with exit 0 (vbx-xthd), so only its side is compared.
    {"name": "emit-script --diff-since HEAD~1 (refused)", "flag": "--emit-script",
     "args": ["--diff-since", "HEAD~1"],
     "vbx_refuses": "--diff-since is not supported with --emit-script", "only": {"demo"}}
] + [
    # bv's --export-pages bundle (vbx-xkm6, vbx-zf0r): every file, present on
    # both sides or on neither, byte for byte once the envelope keys vbx does
    # not carry are removed (compare_pages says how). The sprints
    # fixture has sprints, the history fixture a drift baseline and the
    # commits --diff-since compares.
    {"name": f"export-pages {' '.join(args)}".strip() + f" ({'+'.join(sorted(only))})",
     "args": args, "flag": "--export-pages", "pages": True, "only": only}
    for only, args in (
        (EXPORT_ONLY, []),
        ({"sprints"}, []),
        ({"feedback"}, []),
        ({"history"}, []),
        ({"history"}, ["--diff-since", "HEAD~5"]),
        ({"history"}, ["--diff-since", "HEAD~12"]),
        # --pages-include-closed=false (vbx-88l0): the open beads alone, the
        # companions over the whole graph's statistics.
        (EXPORT_ONLY, ["--pages-include-closed=false"]),
        ({"sprints"}, ["--pages-include-closed=false"]),
        ({"history"}, ["--pages-include-closed=false"]),
        ({"history"}, ["--pages-include-history=false"]),
        ({"history (workspace)"}, []),
        ({"history (workspace)"}, ["--pages-include-closed=false"]),
        # A scoped bundle (vbx-3faz): the database, README, triage and
        # companions describe the scope's beads alone — under a --graph-root,
        # the subgraph's — and every file carries the scoped envelope.
        ({"demo"}, ["--label", "engine"]),
        ({"demo"}, ["--label", "no-such-label"]),
        ({"demo"}, ["--recipe", "actionable"]),
        ({"demo"}, ["--recipe", "actionable", "--label", "engine"]),
        ({"demo"}, ["--graph-root", "vbx-3"]),
        ({"demo"}, ["--graph-root", "vbx-3", "--label", "engine"]),
        ({"demo"}, ["--graph-root", "vbx-3", "--recipe", "actionable"]),
        ({"demo"}, ["--label", "engine", "--pages-include-closed=false"]),
        ({"sprints"}, ["--label", "burndown"]),
        ({"history"}, ["--label", "parser"]),
        ({"history"}, ["--graph-root", "hist-1"]),
        ({"history"}, ["--recipe", "actionable"]),
        ({"history"}, ["--label", "parser", "--diff-since", "HEAD~5"]),
    )
] + [
    # bv's --agent-brief (vbx-glz9): every file of the bundle, byte for byte
    # once the envelope keys vbx does not carry and the metric timings are
    # removed, and present on both sides or on neither; the progress lines
    # too. history.json and brief.md's hotspots come from the time-travel
    # history (vbx-t1x1), on by default; insights.json is bv's
    # --robot-insights payload, whole (vbx-t3b2).
    {"name": f"agent-brief {' '.join(args)}".strip() + f" ({'+'.join(sorted(only))})",
     "args": args, "flag": "--agent-brief", "brief": True, "only": only}
    for only, args in (
        (EXPORT_ONLY, []),
        ({"demo"}, ["--robot-max-results", "2"]),
        ({"demo"}, ["--robot-include-inactive"]),
        ({"readiness"}, ["--robot-not-ready-labels", "blocked"]),
        ({"sprints"}, []),
        ({"feedback"}, []),
        ({"feedback-few"}, []),
        ({"history"}, []),
        ({"history"}, ["--diff-since", "HEAD~5"]),
        ({"history"}, ["--robot-max-results", "2"]),
        ({"history"}, ["--pages-include-history=false"]),
        # A scoped bundle (vbx-i8ak): every file carries the scoped envelope,
        # whose scope names the flags in bv's order, and the companions,
        # plan, insights and history describe the scope's beads — under a
        # --graph-root, the subgraph's.
        ({"demo"}, ["--label", "engine"]),
        ({"demo"}, ["--label", "no-such-label"]),
        ({"demo"}, ["--recipe", "actionable"]),
        ({"demo"}, ["--recipe", "actionable", "--label", "engine"]),
        ({"demo"}, ["--graph-root", "vbx-3"]),
        ({"demo"}, ["--graph-root", "vbx-3", "--label", "engine"]),
        ({"sprints"}, ["--label", "burndown"]),
        ({"history"}, ["--label", "parser"]),
        ({"history"}, ["--graph-root", "hist-1"]),
        ({"history"}, ["--recipe", "actionable"]),
        # --graph-root beside --recipe (vbx-amqi): the brief's triage, its
        # capacity section and hygiene suggestions are bv's.
        ({"demo"}, ["--graph-root", "vbx-3", "--recipe", "actionable"]),
        ({"history"}, ["--graph-root", "hist-1", "--recipe", "actionable"]),
        # diff.json under a scope carries the scoped envelope (vbx-3faz).
        ({"history"}, ["--label", "parser", "--diff-since", "HEAD~5"]),
        # A multi-repository workspace (vbx-ym8e): history.json merged from
        # each member's own repository; and scoped (vbx-njl2).
        ({"history (workspace)"}, []),
        *(({"history (workspace)"}, scope) for scope in WORKSPACE_HISTORY_SCOPES),
    )
] + [
    # The exports under --repo over the multi-repository workspace (vbx-i066):
    # the beads, the active sprint and the sprints and history companions are
    # the matched members' alone, and a sprint name the members share keeps
    # no "[member]" mark. With --diff-since too, whose "Changes since"
    # summary compares each member at its own commit for the revision
    # (vbx-q8hg).
    {"name": f"{flag.removeprefix('--')} {' '.join(args)} (workspace)", "args": args,
     "flag": flag, "only": {"history (workspace)"}, **how}
    for flag, args, how in (
        ("--export-md", ["--repo", "api"], {}),
        ("--export-md", ["--repo", "WEB-"], {}),
        ("--export", ["--repo", "api", "--export-format", "json"], {}),
        ("--priority-brief", ["--repo", "api"], {}),
        ("--export-pages", ["--repo", "api"], {"pages": True}),
        ("--agent-brief", ["--repo", "web"], {"brief": True}),
        ("--export-md", ["--diff-since", "HEAD~5"], {}),
        ("--export-md", ["--diff-since", "HEAD~5", "--repo", "api"], {}),
        ("--export", ["--diff-since", "HEAD~5", "--export-format", "json"], {}),
        ("--priority-brief", ["--diff-since", "HEAD~5", "--repo", "WEB-"], {}),
    )
]

SOURCE_AUTHORITY_LINE = re.compile(r"^# Source authority: .*\n", re.MULTILINE)
GRAPH_VOLATILE = [
    (re.compile(r'"authority_hash":"[0-9a-f]+",'), ""),
    (re.compile(r'"source_authority":\{.*?"sources":\[.*?\]\},'), ""),
    (re.compile(r'"source_authority":\{"claim_safe":true\},'), ""),
    (re.compile(r',"version":"v[0-9.]+"\};'), "};"),
    (re.compile(r'"(duration_ms|ms|compute_time_ms)":[0-9.e+-]+'), r'"\1":0'),
]


def normalise_graph_export(text: str) -> str:
    """The graph page with what vbx does not carry, and timings, removed."""
    for pattern, replacement in GRAPH_VOLATILE:
        text = pattern.sub(replacement, text)
    return text


def write_export_inputs(scratch: Path) -> dict[str, str]:
    """Writes the template and recipes into scratch; returns the placeholders."""
    scratch.mkdir(parents=True, exist_ok=True)
    places = {"out": str(scratch / "report"), "template": str(scratch / "template.md"),
              "missing": str(scratch / "no-such-template.md")}
    (scratch / "template.md").write_text(EXPORT_TEMPLATE)
    for key, text in EXPORT_RECIPES.items():
        path = scratch / f"{key}.yaml"
        path.write_text(text.replace("{template}", places["template"]))
        places[key] = str(path)
    return places


AGENTS_ENV = {"BV_NO_SAVED_CONFIG": "1"}


def agents_fixture(initial: str | None, scratch: Path) -> Path:
    """A scratch directory, holding an AGENTS.md when `initial` is not None."""
    if scratch.exists():
        shutil.rmtree(scratch)
    scratch.mkdir(parents=True)
    if initial is not None:
        (scratch / "AGENTS.md").write_text(initial)
    return scratch


def run_agents_steps(binary: str, entry: dict, scratch: Path) -> list:
    """Runs an entry's steps in turn on one scratch AGENTS.md; returns each
    step's (status, stdout, stderr) and, last, the file's final text."""
    directory = agents_fixture(entry.get("initial"), scratch)
    results = []
    for step in entry["steps"]:
        args, stdin = (step["args"], step.get("stdin")) if isinstance(step, dict) else (step, None)
        status, out, err = run(binary, args, directory, AGENTS_ENV, stdin)
        err = err.replace("Run vbx-cli --help for the command list.\n", "")
        for root in (str(directory.resolve()), str(directory)):
            out, err = out.replace(root, "<dir>"), err.replace(root, "<dir>")
        results.append((status, out, err))
    final = directory / "AGENTS.md"
    results.append(final.read_text() if final.exists() else None)
    return results


def agents_differences(vbx_run: list, bv_run: list,
                       steps: list) -> tuple[list[str], list[tuple[str, str]]]:
    """Undeclared differences, and the steps declared because bv found no `tru`
    for --toon and printed JSON — where only the exit status is compared."""
    found: list[str] = []
    declared: list[tuple[str, str]] = []
    for number, (v, b) in enumerate(zip(vbx_run[:-1], bv_run[:-1]), 1):
        step = steps[number - 1]
        shown = " ".join(step["args"] if isinstance(step, dict) else step)
        compared = ("exit", "stdout", "stderr")
        if BV_TRU_FALLBACK in b[2]:
            compared = ("exit",)
            declared.append((f"step {number} ({shown}) stdout and stderr",
                             "bv found no `tru` and fell back to JSON; "
                             "TOON is compared only where `tru` is installed"))
        for what, left, right in zip(("exit", "stdout", "stderr"), v, b):
            if what in compared and left != right:
                found.append(f"step {number} ({shown}) {what}: {left!r} vs {right!r}")
    if vbx_run[-1] != bv_run[-1]:
        found.append(f"final AGENTS.md: {vbx_run[-1]!r} vs {bv_run[-1]!r}")
    return found, declared


def compare_agents(entry: dict, vbx: str, bv: str, workspace: Path,
                   label: str) -> tuple[list[str], list[tuple[str, str]]]:
    with tempfile.TemporaryDirectory(prefix="vbx-parity-agents-") as scratch:
        vbx_run = run_agents_steps(vbx, entry, Path(scratch) / "vbx")
        bv_run = run_agents_steps(bv, entry, Path(scratch) / "bv")
    return agents_differences(vbx_run, bv_run, entry["steps"])


def run_export(binary: str, flag: str, args: list[str], places: dict[str, str],
               workspace: Path, ext: str = "") -> tuple[int, str, str, bytes | None]:
    """Runs one export; returns (status, stdout, stderr, the file or None).

    `--emit-script` names no file: its script is the stdout. `ext` is the
    suffix the exported file needs to be taken for the format it is."""
    out = Path(places["out"] + ext)
    if out.exists():
        out.unlink()
    formatted = [arg.format(**places) for arg in args]
    if flag == "--emit-script":
        status, stdout, stderr = run(binary, [flag, *formatted], workspace)
        stderr = stderr.replace("Run vbx-cli --help for the command list.\n", "")
        return status, SOURCE_AUTHORITY_LINE.sub("", stdout), stderr, None
    status, stdout, stderr = run(binary, [flag, str(out), *formatted], workspace)
    stderr = stderr.replace("Run vbx-cli --help for the command list.\n", "")
    stdout = stdout.replace(str(out), "{out}")
    stderr = stderr.replace(str(out), "{out}")
    data = out.read_bytes() if out.exists() else None
    if data is not None and flag == "--export-graph":
        data = normalise_graph_export(data.decode(errors="replace")).encode()
    return status, stdout, stderr, data


def export_differences(vbx_run, bv_run) -> list[str]:
    """Every difference between two runs of one export."""
    found: list[str] = []
    (vs, vo, ve, vfile), (bs, bo, be, bfile) = vbx_run, bv_run
    if vs != bs:
        found.append(f"exit {vs} vs {bs}: {ve.strip()!r} vs {be.strip()!r}")
    if vo != bo:
        found.append(f"stdout {vo!r} vs {bo!r}")
    if ve.strip() != be.strip():
        found.append(f"stderr {ve.strip()!r} vs {be.strip()!r}")
    if (vfile is None) != (bfile is None):
        found.append("file: " + ("absent" if vfile is None else "written") + " on the vbx side, "
                     + ("absent" if bfile is None else "written") + " on the bv side")
    elif vfile is not None and vfile != bfile:
        try:
            left, right = json.loads(vfile), json.loads(bfile)
        except (json.JSONDecodeError, UnicodeDecodeError):
            left = right = None
        if isinstance(left, dict) and isinstance(right, dict) and "issues" in right:
            found.extend(f"file{difference}" for difference in describe_differences(
                strip_envelope_only(left), strip_envelope_only(right)))
        else:
            vlines = vfile.decode(errors="replace").splitlines()
            blines = bfile.decode(errors="replace").splitlines()
            for number, (a, b) in enumerate(zip(vlines, blines), 1):
                if a != b:
                    # The graph page is one very long line: show where it
                    # first differs, not its first 100 kilobytes.
                    column = next((i for i, (x, y) in enumerate(zip(a, b)) if x != y),
                                  min(len(a), len(b)))
                    lo = max(0, column - 80)
                    found.append(f"file line {number}, column {column}: "
                                 f"{a[lo:column + 160]!r} vs {b[lo:column + 160]!r}")
                    break
            else:
                found.append(f"file: {len(vfile)} bytes vs {len(bfile)}")
    return found


# Export hooks: bv 0.25's .bv/hooks.yaml, run around --export (vbx-uos). Each
# HOOK_CONFIGS entry is a hooks.yaml, written into a copy of the demo's .beads
# in a temporary directory — both binaries' working directory, since bv reads
# the file from there — and every one is exported with and without
# --no-hooks. The hooks are harmless: each writes a marker beside the report,
# recording what it saw (whether the report existed yet, the BV_* context, a
# hook env entry expanded from it, and whether an ambient credential leaked
# or was re-granted). Compared on exit status, stdout, stderr, the report and
# every marker. The one volatile part, each successful hook's run time in the
# summary, is normalised by HOOK_DURATION on both sides.
HOOK_ENV = {"PARITY_SECRET_TOKEN": "hunter2"}
# Go's Duration.String: "0s", "12ms", "1.002s", "1m0.5s", "1h2m3s".
HOOK_DURATION = re.compile(r"\((?:[0-9.]+(?:ns|µs|ms|h|m|s))+\)")
_HOOK_WITNESS = (
    "'if [ -e \"$BV_EXPORT_PATH\" ]; then echo present; else echo absent; fi"
    " > \"$BV_EXPORT_PATH.{phase}\"; printf \"%s|%s|%s|%s|%s|%s\\n\" \"$BV_EXPORT_PATH\""
    " \"$BV_EXPORT_FORMAT\" \"$BV_ISSUE_COUNT\" \"$BV_TIMESTAMP\" \"$GREETING\""
    " \"$PARITY_SECRET_TOKEN|$REGRANTED\" >> \"$BV_EXPORT_PATH.{phase}\"; echo quiet'"
)
_HOOK_ENV_BLOCK = ("      env:\n        GREETING: \"hello ${BV_ISSUE_COUNT}\"\n"
                   "        REGRANTED: \"${PARITY_SECRET_TOKEN}\"\n")
TRUSTED_HOOKS = "{trusted-hooks}"
HOOK_CONFIGS = {
    # Both phases succeed; the pre hook sees no report, the post hook sees it.
    "pass": ("hooks:\n  pre-export:\n    - name: before\n      command: "
             + _HOOK_WITNESS.format(phase="pre") + "\n" + _HOOK_ENV_BLOCK
             + "  post-export:\n    - command: " + _HOOK_WITNESS.format(phase="post") + "\n"
             + _HOOK_ENV_BLOCK),
    # A pre-export failure (on_error defaults to fail) stops the write.
    "pre-fail": ("hooks:\n  pre-export:\n    - name: gate\n"
                 "      command: 'echo nope >&2; exit 3'\n"
                 "  post-export:\n    - command: " + _HOOK_WITNESS.format(phase="post") + "\n"),
    # Post-export failures: one tolerated (the default), one on_error: fail.
    "post-fail": ("hooks:\n  post-export:\n    - name: tolerated\n"
                  "      command: 'echo soft >&2; exit 1'\n"
                  "    - name: strict\n      command: 'echo hard >&2; exit 2'\n"
                  "      on_error: fail\n"),
    # A timeout, an invalid on_error (warned about only internally) and a
    # pre-export hook told to continue past its own failure.
    "lenient": ("hooks:\n  pre-export:\n    - name: shrug\n      command: 'exit 4'\n"
                "      on_error: continue\n"
                "  post-export:\n    - name: slow\n      command: 'exec sleep 2'\n"
                "      timeout: 200ms\n      on_error: sometimes\n"),
    # A file that does not parse is bv's warning, and the export goes on.
    "unreadable": "hooks: [not, a, map\n",
}
# bv's AGENTS.md editing (vbx-frrg), run on a scratch directory holding an
# AGENTS.md of the entry's `initial` text (or none), step after step. BV_NO_SAVED_CONFIG
# keeps the prompt preference out of the user's config directory. Each side
# runs in a directory of its own, and its name is "<dir>" in what is compared.
OLD_BLURB = "# Notes\n\nsome text\n\n<!-- bv-agent-instructions-v1 -->\nold\n<!-- end-bv-agent-instructions -->\n"
AGENTS_COMPARISONS = [
    {"name": name, "only": {"demo"}, "initial": initial, "steps": steps}
    for name, initial, steps in (
        ("agents-check: no file", None, [["--agents-check"], ["--agents-check", "--json"]]),
        ("agents-check is the default", "# x\n", [["--agents-dry-run"], ["--agents-force", "--json"]]),
        ("agents-add creates the file", None,
         [["--agents-add", "--agents-dry-run"], ["--agents-add", "--agents-force"],
          ["--agents-check"], ["--agents-add"], ["--agents-add", "--json"]]),
        ("agents-add appends", "# Project\n", [["--agents-add", "--agents-force"], ["--agents-check"]]),
        ("agents-add asks, and takes yes", "# Project\n",
         [{"args": ["--agents-add"], "stdin": "y\n"}, ["--agents-check", "--json"]]),
        ("agents-add asks, and takes no", "# Project\n",
         [{"args": ["--agents-add"], "stdin": "n\n"}, ["--agents-check"]]),
        ("agents-add --json is not asked", "# Project\n",
         [["--agents-add", "--json"], ["--agents-add", "--toon"]]),
        ("agents-update upgrades an old blurb", OLD_BLURB,
         [["--agents-check"], ["--agents-add"], ["--agents-update", "--agents-dry-run"],
          ["--agents-update", "--agents-force"], ["--agents-update", "--json"], ["--agents-check"]]),
        ("agents-update refuses without a blurb", "# Project\n",
         [["--agents-update"], ["--agents-update", "--json"]]),
        ("agents-update with no file", None, [["--agents-update"]]),
        ("agents-remove", OLD_BLURB,
         [["--agents-remove", "--agents-dry-run"], ["--agents-remove", "--agents-force"],
          ["--agents-remove"], ["--agents-remove", "--json"]]),
        ("agents-remove with no file", None, [["--agents-remove"], ["--agents-remove", "--json"]]),
        ("agents-remove asks, and takes no", OLD_BLURB, [{"args": ["--agents-remove"], "stdin": "no\n"}]),
        ("agents-reset", "# x\n",
         [["--agents-reset"], ["--agents-reset", "--agents-dry-run"], ["--agents-reset", "--json"]]),
        ("agents: a malformed blurb",
         "<!-- bv-agent-instructions-v8 -->\nno end marker\n",
         [["--agents-check"], ["--agents-add"], ["--agents-update"], ["--agents-remove"],
          ["--agents-check", "--json"]]),
        ("agents: a blurb from a newer bv",
         "<!-- bv-agent-instructions-v99 -->\nnewer\n<!-- end-bv-agent-instructions -->\n",
         [["--agents-check"], ["--agents-add"], ["--agents-update"], ["--agents-remove"]]),
        ("agents: two actions are refused", "# x\n", [["--agents-add", "--agents-remove"]]),
    )
]
HOOK_COMPARISONS = [
    {"name": f"export hooks:{config} {' '.join(args)}".strip(), "config": config,
     "args": args, "only": {"demo"}}
    for config in HOOK_CONFIGS
    # bv v0.27.0 runs a hook only for the digest `--hooks-info` printed:
    # TRUSTED_HOOKS expands to it (and a --hook-env for the ambient token),
    # no argument is the refusal, --no-hooks skips them.
    for args in ([TRUSTED_HOOKS], [], ["--no-hooks"])
] + [
    {"name": f"{flag.removeprefix('--')} hooks:pass {' '.join(args)}".strip(), "config": "pass",
     "flag": flag, "args": args, "only": {"demo"}}
    for flag, args in (("--export", [TRUSTED_HOOKS, "--export-format", "json"]),
                       ("--export-md", [TRUSTED_HOOKS]),
                       ("--export-md", [TRUSTED_HOOKS, "--export-format", "json"]))
]


def build_hook_workspace(source: Path, destination: Path, config: str) -> Path:
    """Copies `source`'s .beads to `destination` beside a .bv/hooks.yaml."""
    if destination.exists():
        shutil.rmtree(destination)
    shutil.copytree(source / ".beads", destination / ".beads")
    (destination / ".bv").mkdir()
    (destination / ".bv" / "hooks.yaml").write_text(HOOK_CONFIGS[config])
    return destination


def expand_trusted_hooks(args: list[str], bv: str, workspace: Path) -> list[str]:
    """`args` with TRUSTED_HOOKS replaced by the --trust-hooks and --hook-env
    arguments for the workspace's hooks: the digest is the reference bv's
    `--hooks-info`, which names no absolute path, so one digest serves both
    binaries. A config bv cannot even load has none, and runs without."""
    if TRUSTED_HOOKS not in args:
        return args
    status, stdout, _ = run(bv, ["--hooks-info"], workspace, HOOK_ENV)
    digest = ""
    if status == 0:
        try:
            digest = json.loads(stdout).get("digest", "")
        except json.JSONDecodeError:
            pass
    grant = ["--trust-hooks", digest, "--hook-env", next(iter(HOOK_ENV))] if digest else []
    return [part for arg in args for part in (grant if arg == TRUSTED_HOOKS else [arg])]


def run_hooked_export(binary: str, flag: str, args: list[str], workspace: Path,
                      out_dir: Path) -> tuple[tuple[int, str, str, bytes | None], dict[str, str]]:
    """Runs one export over a hooked workspace; returns run_export's tuple, the
    summary's run times normalised, and every marker the hooks left."""
    if out_dir.exists():
        shutil.rmtree(out_dir)
    out_dir.mkdir()
    out = out_dir / "report"
    status, stdout, stderr = run(binary, [flag, str(out), *args], workspace, HOOK_ENV)
    report = out.read_bytes() if out.exists() else None
    markers = {path.name: path.read_text() for path in sorted(out_dir.iterdir()) if path != out}
    return (status, HOOK_DURATION.sub("(<duration>)", stdout), stderr, report), markers


def hook_differences(vbx_run, bv_run) -> list[str]:
    """Every difference between two hooked exports, markers included."""
    (vbx_export, vbx_markers), (bv_export, bv_markers) = vbx_run, bv_run
    found = export_differences(vbx_export, bv_export)
    for name in sorted(set(vbx_markers) | set(bv_markers)):
        left, right = vbx_markers.get(name), bv_markers.get(name)
        if left != right:
            found.append(f"marker {name}: {left!r} vs {right!r}")
    return found


def select_keys(payload, keys):
    """Keeps `keys` of a dict payload; a key neither side has stays absent."""
    if not keys or not isinstance(payload, dict):
        return payload
    return {key: payload[key] for key in keys if key in payload}


def rejection_differences(vbx_run: tuple[int, str], bv_run: tuple[int, str]) -> list[str]:
    """How two runs that should both refuse their arguments disagree.

    Each run is (status, stderr). Only stderr's first line is compared: bv
    prints one, and vbx-cli follows it with a pointer to --help.
    """
    (vs, ve), (bs, be) = vbx_run, bv_run
    first = lambda text: (text.strip().splitlines() or [""])[0]  # noqa: E731
    if vs == 0 or bs == 0:
        return [f"expected both to refuse: exit {vs} vs {bs}"]
    found = []
    if vs != bs:
        found.append(f"exit {vs} vs {bs}")
    if first(ve) != first(be):
        found.append(f"stderr {first(ve)!r} vs {first(be)!r}")
    return found


def strip_keys(value, keys: set[str]):
    """Drops `keys` at every depth."""
    if isinstance(value, dict):
        return {key: strip_keys(item, keys) for key, item in value.items() if key not in keys}
    if isinstance(value, list):
        return [strip_keys(item, keys) for item in value]
    return value


def read_feedback_file(beads: Path):
    """The parsed feedback.json in `beads`, None when there is none."""
    path = beads / "feedback.json"
    if not path.exists():
        return None
    try:
        return json.loads(path.read_text())
    except json.JSONDecodeError as error:
        return f"<unparseable: {error}>"


def read_correlation_feedback(path: Path):
    """The records of a correlation_feedback.jsonl, parsed, in order."""
    try:
        return [json.loads(line) for line in path.read_text().splitlines() if line.strip()]
    except json.JSONDecodeError as error:
        return f"<unparseable: {error}>"


def feedback_step(step) -> tuple[str | None, list[str]]:
    """A feedback step's (cwd, arguments): a plain list runs from the copy's
    root, and {"cwd": …, "args": […]} from a folder inside it."""
    if isinstance(step, dict):
        return step.get("cwd"), step["args"]
    return None, step


def feedback_step_text(step) -> str:
    """A step as a difference names it."""
    cwd, args = feedback_step(step)
    return (f"(in {cwd}) " if cwd else "") + " ".join(args)


def run_feedback_sequence(binary: str, steps: list, workspace: Path, scratch: Path,
                          whole: bool = False) -> tuple[list[tuple[int, str, str, bool]], dict]:
    """Runs `steps` on a fresh copy of the workspace's .beads — or, when
    `whole`, of the whole workspace, so discovery finds what it would.

    Returns each step's (status, stdout, stderr, volatile) — volatile when the
    step is a show whose updated_at is the wall clock — and every feedback.json
    left anywhere in the copy, parsed, by its path inside it: a file written
    to the wrong directory is a difference too.
    """
    if scratch.exists():
        shutil.rmtree(scratch)
    if whole:
        shutil.copytree(workspace, scratch)
    else:
        shutil.copytree(workspace / ".beads", scratch / ".beads")
    wrote = not any(scratch.rglob("feedback.json"))
    results = []
    for step in steps:
        cwd, args = feedback_step(step)
        status, out, err = run(binary, args, scratch / cwd if cwd else scratch)
        # Each side runs in a copy of its own, and an error names the path it
        # failed on — so the copy is named alike on both.
        for root in (str(scratch.resolve()), str(scratch)):
            out, err = out.replace(root, "<copy>"), err.replace(root, "<copy>")
        results.append((status, out, err, args[0] == "--feedback-show" and wrote))
        if args[0] != "--feedback-show":
            wrote = True
    files = {str(path.relative_to(scratch)): read_feedback_file(path.parent)
             for path in sorted(scratch.rglob("feedback.json"))}
    # bv's correlation verdicts (--robot-ignore-correlation) are one JSON
    # object per line, in the same folder.
    files.update({str(path.relative_to(scratch)): read_correlation_feedback(path)
                  for path in sorted(scratch.rglob("correlation_feedback.jsonl"))})
    return results, files


def _sorted_leaders(match: re.Match) -> str:
    """One "Top …:" list of a baseline summary, its rows by score, then id."""
    rows = [line for line in match.group(2).splitlines() if line.strip()]
    rows.sort(key=lambda line: (-float(line.rsplit(":", 1)[1]), line))
    return match.group(1) + "".join(f"{row}\n" for row in rows)


def run_baseline_save(binary: str, args: list[str], workspace: Path,
                      copy: Path) -> tuple[int, str, str, dict | None]:
    """Runs a --save-baseline in a fresh copy of the whole workspace, with no
    baseline of its own. Returns (status, stdout, stderr, the saved file).

    The copy's path is replaced in the output, so the two sides' copies read
    alike, and so is the creation-time line of bv's summary.
    """
    if copy.exists():
        shutil.rmtree(copy)
    shutil.copytree(workspace, copy)
    shutil.rmtree(copy / ".bv", ignore_errors=True)
    status, out, err = run(binary, args, copy)
    for root in (str(copy.resolve()), str(copy)):
        out, err = out.replace(root, "<copy>"), err.replace(root, "<copy>")
    out = re.sub(r"(?m)^Baseline created: .*$", "Baseline created: <now>", out)
    # Each "Top …:" list of the summary — PageRank, and since bv v0.27.0
    # betweenness, critical path, hubs and authorities — ranks ties in id
    # order (see ranked_ties), so each list is sorted on its own.
    out = re.sub(r"(?m)^(Top [^\n]*:\n)((?:  [^\n]*\n?)*)", _sorted_leaders, out)
    path = copy / ".bv" / "baseline.json"
    saved = None
    if path.exists():
        saved = json.loads(path.read_text())
        saved.pop("created_at", None)
    return status, out, err, saved


def ranked_ties(items: list | None) -> list | None:
    """A top-metric list with equal values in id order. bv sorts by value
    alone, leaving ties in Go map order, so its order among them is not a
    fact either side can be held to; vbx breaks them by id."""
    if not items:
        return items
    return sorted(items, key=lambda item: (-item["value"], item["id"]))


def baseline_save_differences(vbx_run, bv_run) -> list[str]:
    """Every difference between two --save-baseline runs."""
    (vs, vo, ve, vfile), (bs, bo, be, bfile) = vbx_run, bv_run
    if vs != bs:
        return [f"exit {vs} vs {bs}: {ve.strip()!r} vs {be.strip()!r}"]
    found: list[str] = []
    if vs != 0:
        if ve.strip() != be.strip():
            found.append(f"stderr {ve.strip()!r} vs {be.strip()!r}")
        return found
    if vo != bo:
        found.append(f"stdout {vo!r} vs {bo!r}")
    if (vfile is None) != (bfile is None):
        found.append("baseline.json " + ("absent" if vfile is None else "written")
                     + " on the vbx side, " + ("absent" if bfile is None else "written")
                     + " on the bv side")
    elif vfile is not None:
        for side in (vfile, bfile):
            for key, items in (side.get("top_metrics") or {}).items():
                side["top_metrics"][key] = ranked_ties(items)
        found.extend(f"baseline.json {difference}"
                     for difference in describe_differences(normalise(vfile), normalise(bfile)))
    return found


def feedback_differences(vbx_run, bv_run, steps: list) -> list[str]:
    """Every difference between two runs of one feedback sequence."""
    (vbx_steps, vbx_files), (bv_steps, bv_files) = vbx_run, bv_run
    found: list[str] = []
    for step, (vs, vo, ve, volatile), (bs, bo, be, _) in zip(steps, vbx_steps, bv_steps):
        where = feedback_step_text(step)
        step = feedback_step(step)[1]
        if vs != bs:
            found.append(f"{where}: exit {vs} vs {bs}")
            continue
        if vs != 0:
            if ve.strip() != be.strip():
                found.append(f"{where}: stderr {ve.strip()!r} vs {be.strip()!r}")
            continue
        if step[0] == "--feedback-show":
            # Parsed, not compared as text: bv normalises the effective
            # weights by summing a Go map, whose order is random, so two runs
            # of bv itself differ in the last bit.
            dropped = {"updated_at"} if volatile else set()
            try:
                left = strip_keys(json.loads(vo), dropped)
                right = strip_keys(json.loads(bo), dropped)
            except json.JSONDecodeError as error:
                found.append(f"{where}: could not parse output: {error}")
                continue
            found.extend(f"{where} {difference}"
                         for difference in describe_differences(left, right))
        elif step[0] == "--robot-correlation-stats":
            # vbx-cli prints the stats under `stats`, beside the verdicts,
            # where bv prints them alone under its envelope.
            try:
                left = strip_keys(json.loads(vo).get("stats", {}), CORRELATION_STATS_DERIVED)
                right = strip_keys(json.loads(bo), CORRELATION_FEEDBACK_VOLATILE
                                   | CORRELATION_STATS_DERIVED | {"as_of", "as_of_commit"})
            except json.JSONDecodeError as error:
                found.append(f"{where}: could not parse output: {error}")
                continue
            found.extend(f"{where} {difference}"
                         for difference in describe_differences(left, right))
        elif step[0] in CORRELATION_FEEDBACK_FLAGS:
            # A robot payload: bv's envelope keys (and the two vbx does not
            # port) are not what is under test here, and orig_conf is dropped
            # for the reason on CORRELATION_FEEDBACK_VOLATILE.
            dropped = set(CORRELATION_FEEDBACK_VOLATILE)
            if step[0] == "--robot-explain-correlation":
                dropped |= CORRELATION_EXPLAIN_DERIVED
                if '"feedback"' not in vo + bo:
                    dropped.add("recommendation")
            try:
                left = strip_keys(json.loads(vo), dropped)
                right = strip_keys(json.loads(bo), dropped)
            except json.JSONDecodeError as error:
                found.append(f"{where}: could not parse output: {error}")
                continue
            found.extend(f"{where} {difference}"
                         for difference in describe_differences(left, right))
        elif vo != bo:
            found.append(f"{where}: stdout {vo!r} vs {bo!r}")
    for path in sorted(set(vbx_files) | set(bv_files)):
        vbx_file, bv_file = vbx_files.get(path), bv_files.get(path)
        if (vbx_file is None) != (bv_file is None):
            found.append(f"{path}: " + ("absent" if vbx_file is None else "written")
                         + " on the vbx side, " + ("absent" if bv_file is None else "written")
                         + " on the bv side")
        elif vbx_file is not None:
            found.extend(
                f"{path}{difference}" for difference in describe_differences(
                    strip_keys(vbx_file, FEEDBACK_TIME_KEYS | CORRELATION_FEEDBACK_VOLATILE),
                    strip_keys(bv_file, FEEDBACK_TIME_KEYS | CORRELATION_FEEDBACK_VOLATILE)))
    return found


BEADS_VIEWER_MODULE = "github.com/Dicklesworthstone/beads_viewer"
GET_MATCHING_BV = (
    "Install the matching bv: `brew upgrade bv`, or the release binary from "
    "https://github.com/Dicklesworthstone/beads_viewer/releases/tag/{version} "
    "first on PATH (or pass --bv). --allow-bv-mismatch compares anyway."
)


def engine_bv_version(go_mod: Path) -> str | None:
    """The beads_viewer version the engine is built on, from go.mod."""
    try:
        text = go_mod.read_text()
    except OSError:
        return None
    match = re.search(rf"^\s*(?:require\s+)?{re.escape(BEADS_VIEWER_MODULE)}\s+(v\S+)", text, re.M)
    return match.group(1) if match else None


def parse_bv_version(output: str) -> str | None:
    """`bv --version` prints `bv v0.25.2`; returns `v0.25.2`, or None."""
    match = re.search(r"\bv?(\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.+-]+)?)", output)
    return f"v{match.group(1)}" if match else None


def read_bv_version(path: str) -> str:
    """Whatever `bv --version` prints, or why it printed nothing usable."""
    try:
        result = subprocess.run([path, "--version"], capture_output=True, text=True, timeout=30)
    except (OSError, subprocess.SubprocessError) as error:
        return f"<{error}>"
    return (result.stdout + result.stderr).strip()


def check_bv_version(engine: str | None, bv_path: str | None,
                     version_output: str | None) -> tuple[str, str]:
    """Decides whether this bv can be compared with, returning (state, message).

    state is `missing` (no bv: skip, as ever), `match`, or `mismatch` — which
    covers an unreadable version on either side, because a comparison that
    cannot be shown to be against the right bv is not one.
    """
    if bv_path is None:
        return "missing", "bv is not installed; comparisons were skipped rather than passed."
    if engine is None:
        return "mismatch", (
            f"cannot read the engine's {BEADS_VIEWER_MODULE} version from "
            f"Engine/bridge/go.mod, so {bv_path} cannot be shown to match it.")
    found = parse_bv_version(version_output or "")
    if found is None:
        shown = (version_output or "").strip()[:80] or "nothing"
        return "mismatch", (
            f"cannot read a version from `{bv_path} --version` (it printed {shown!r}); "
            f"the engine is built on bv {engine}. "
            + GET_MATCHING_BV.format(version=engine))
    if found.lstrip("v") == engine.lstrip("v"):
        return "match", f"bv {found} at {bv_path} matches the engine's beads_viewer {engine}."
    return "mismatch", (
        f"bv {found} at {bv_path} is not the engine's beads_viewer {engine}: every "
        f"difference between those releases would read as a vbx bug. "
        + GET_MATCHING_BV.format(version=engine))


def run(binary: str, args: list[str], cwd: Path,
        env: dict[str, str] | None = None,
        stdin: str | None = None) -> tuple[int, str, str]:
    """Runs a binary, returning (status, stdout, stderr).

    `env` adds variables on top of the inherited environment — a comparison's
    own, given identically to both binaries.

    PWD is set to `cwd` as given, unresolved, as a shell sets it on `cd`.
    subprocess changes the directory but not PWD, and Go's os.Getwd — bv's —
    ignores a PWD naming another directory and falls back to getcwd, which
    resolves symlinks. Inherited stale, it hid every difference in how the
    two binaries spell a symlinked working directory (vbx-9g1).
    """
    environment = dict(os.environ, SOURCE_DATE_EPOCH=PINNED_CLOCK,
                       PWD=os.path.abspath(cwd), **(env or {}))
    result = subprocess.run(
        [binary, *args],
        cwd=cwd,
        capture_output=True,
        text=True,
        timeout=180,
        env=environment,
        # No input unless asked: an --agents-* question reads its answer here.
        input=stdin if stdin is not None else "",
    )
    return result.returncode, result.stdout, result.stderr


# vbx-kp8c: every comparison above reads JSON with json.loads, which cannot
# see the bytes — key order, `\/` for `/`, 0.1 printed as 0.10000000000000001
# — and vbx-cli once printed Foundation's re-serialisation of the engine's
# payload, different bytes on every run. These commands carry no timing or
# wall-clock field, so with the clock pinned two runs must print the same
# bytes, in either format.
BYTE_STABLE_COMMANDS = [
    ["--robot-priority"],
    ["--robot-priority", "--format", "toon"],
    ["--robot-plan"],
]


def byte_differences(first: tuple[int, str, str], second: tuple[int, str, str],
                     args: list[str]) -> list[str]:
    """What separates two runs of one command, read as bytes rather than JSON."""
    differences = []
    if first[0] != 0:
        differences.append(f"{' '.join(args)}: exited {first[0]}: {first[2].strip()[:200]}")
        return differences
    if first[1] != second[1]:
        at = next((i for i, (a, b) in enumerate(zip(first[1], second[1])) if a != b),
                  min(len(first[1]), len(second[1])))
        differences.append(f"{' '.join(args)}: two runs differ from byte {at}: "
                           f"{first[1][at:at + 40]!r} vs {second[1][at:at + 40]!r}")
    if "\\/" in first[1]:
        differences.append(f"{' '.join(args)}: '/' is escaped as '\\/', which Go never writes")
    return differences


def check_byte_stability(vbx: str, workspace: Path) -> list[str]:
    """Runs each BYTE_STABLE_COMMANDS entry twice and reports what differs."""
    differences = []
    for args in BYTE_STABLE_COMMANDS:
        differences += byte_differences(run(vbx, args, workspace), run(vbx, args, workspace), args)
    return differences


def dig(value, path: str | None):
    """Follows a dotted path, returning None when it does not resolve."""
    if not path:
        return value
    for part in path.split("."):
        if not isinstance(value, dict) or part not in value:
            return None
        value = value[part]
    return value


def lift(whole, subtree, keys):
    """Copies bv's top-level `keys` into the subtree being compared.

    bv puts some of a command's data beside its payload rather than in it —
    triage's `feedback` block sits next to `triage` — where vbx, which returns
    the payload itself, carries it at the payload's top level. A key bv omits
    stays omitted, so a block vbx emits and bv does not is still a difference.
    """
    if not keys or not isinstance(whole, dict) or not isinstance(subtree, dict):
        return subtree
    lifted = dict(subtree)
    for key in keys:
        if key in whole:
            lifted[key] = whole[key]
    return lifted


def build_recipe_workspace(source: Path, destination: Path) -> Path:
    """Copies `source`'s .beads to `destination` and writes RECIPE_FILES there.

    Returns the workspace directory. The beads are the source's unchanged, so
    a difference here is the recipe scope's and nothing else.
    """
    if destination.exists():
        shutil.rmtree(destination)
    shutil.copytree(source / ".beads", destination / ".beads")
    for relative, text in RECIPE_FILES.items():
        path = destination / relative
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text)
    return destination


def build_discovery_workspace(source: Path, demo: Path, destination: Path) -> Path:
    """Copies the workspace at `source` to `destination`, outside this
    repository, and gives its root a `.beads` — the demo's — and an empty
    `notes/` folder. The root's `.beads` also gets `Fixtures/feedback`'s
    feedback.json — enough verdicts to apply its weights — so a command that
    reads feedback from the wrong directory scores differently (vbx-15s).

    Outside, because inside this checkout both binaries' discovery reaches the
    repository's own `.beads`. The root's beads are the demo's so that the
    single repository and the aggregate share no id, and taking one for the
    other cannot pass. Returns the workspace directory.
    """
    if destination.exists():
        shutil.rmtree(destination)
    shutil.copytree(source, destination)
    shutil.copytree(demo / ".beads", destination / ".beads")
    shutil.copy(demo.parent / "feedback" / ".beads" / "feedback.json",
                destination / ".beads" / "feedback.json")
    (destination / "notes").mkdir()
    return destination


def build_symlinked_workspace(source: Path, destination: Path) -> Path:
    """Copies the workspace at `source` to `destination`/real, outside this
    repository, and returns `destination`/link, a symlink to it (vbx-9g1).

    The link is returned unresolved, so `run` hands it to both binaries as
    their working directory and their PWD, and a binary that resolves the
    working directory spells it `…/real` where bv spells it `…/link`. That
    holds on any platform, not only where the temporary directory itself sits
    behind a symlink, as macOS's /var does.
    """
    if destination.exists():
        shutil.rmtree(destination)
    shutil.copytree(source, destination / "real")
    link = destination / "link"
    link.symlink_to(destination / "real", target_is_directory=True)
    return link


# The history fixture (vbx-9gl): a git repository built at run time, whose
# commits change beads and code together, so the commands that read a
# revision — --robot-diff — and a saved baseline — --robot-drift — have
# something real to read. Built rather than committed, because a repository
# cannot be committed inside this one.
#
# Every commit is deterministic: fixed authors, fixed author and committer
# dates, and an empty git configuration, so the SHAs are the same on every
# machine and every run. The dates fall before PINNED_CLOCK.
#
# Each bead is (id, title, labels, priority, first day, [(blocker, from day)]).
# hist-8 is tombstoned on day 11, so a diff across it shows bv's rule that a
# deleted bead is removed; hist-7 appears on day 13 with a dependency cycle
# through hist-6, so the drift against the day-4 baseline is critical.
HISTORY_BEADS = [
    ("hist-1", "Rewrite the parser", ["parser"], 1, 1, []),
    ("hist-2", "Lexer error recovery", ["parser"], 1, 1, [("hist-1", 1)]),
    ("hist-3", "Results view", ["ui"], 2, 1, [("hist-2", 1)]),
    ("hist-4", "Refresh the guide", ["docs"], 3, 1, []),
    ("hist-5", "Cache layer", ["engine", "parser"], 2, 1, [("hist-1", 1)]),
    ("hist-6", "Tidy the build scripts", ["docs"], 3, 1, [("hist-7", 13)]),
    ("hist-7", "Split the build script", ["build"], 2, 13, [("hist-6", 13)]),
    ("hist-8", "Abandoned spike", ["engine"], 3, 1, []),
    # A br-shaped id, for --id-pattern (vbx-znj): commit 14 names it. It is
    # blocked by hist-5 so that the five PageRank leaders --save-baseline
    # prints end on a whole tie (hist-2, hist-5). Unblocked, it tied hist-3
    # for fifth place, and bv picked between the two in map order.
    ("hist-q7x", "Profile the cache", ["engine"], 2, 13, [("hist-5", 13)]),
]
HISTORY_AUTHORS = [("Ada Lovelace", "ada@example.com"), ("Alan Turing", "alan@example.com")]
# (day, author, message, {bead: new status}, {path: version}).
HISTORY_COMMITS = [
    (1, 0, "Initial import", {}, {"README.md": 1, "src/parser.go": 1}),
    (2, 0, "hist-1: start the parser rewrite", {"hist-1": "in_progress"}, {"src/parser.go": 2}),
    (3, 0, "Parse nested blocks (hist-1)", {}, {"src/parser.go": 3, "src/ast.go": 1}),
    (4, 0, "Close hist-1", {"hist-1": "closed"}, {"src/parser.go": 4}),
    (5, 1, "hist-2 lexer recovery", {"hist-2": "in_progress"},
     {"src/lexer.go": 1, "src/parser.go": 5}),
    (6, 1, "tweak lexer constants", {}, {"src/lexer.go": 2}),
    (7, 0, "hist-3: results view", {"hist-3": "in_progress"},
     {"ui/view.swift": 1, "ui/model.swift": 1}),
    (8, 1, "close hist-2", {"hist-2": "closed"}, {"src/lexer.go": 3}),
    (9, 1, "docs: update the guide", {"hist-4": "closed"}, {"README.md": 2, "docs/guide.md": 1}),
    (10, 0, "cache: add an LRU (hist-5)", {"hist-5": "in_progress"},
     {"src/cache.go": 1, "src/parser.go": 6}),
    (11, 0, "Drop the spike", {"hist-8": "tombstone"}, {"src/cache.go": 2}),
    (12, 1, "Fix view refresh for hist-3", {}, {"ui/view.swift": 2, "ui/model.swift": 2}),
    (13, 1, "Plan the build split", {}, {"scripts/build.sh": 1}),
    (14, 1, "Count the cache misses for hist-q7x", {}, {"src/cache.go": 3}),
    # Touches only an excluded directory, so the walk lists no files for it
    # and bv's orphan detector asks git per commit (`show --name-status`),
    # which vbx's objgit refused until vbx-lh0.
    (15, 0, "Vendor the YAML parser", {}, {"vendor/yaml/yaml.go": 1}),
]
assert len(HISTORY_COMMITS) == HISTORY_COMMIT_COUNT, "HISTORY_COMMIT_COUNT is stale"
# The drift baseline is the beads as they stood after this commit's day.
HISTORY_BASELINE_DAY = 4


def history_stamp(day: int, hour: int = 10) -> str:
    return f"2026-08-{day:02d}T{hour:02d}:00:00Z"


def history_beads_jsonl(day: int, statuses: dict[str, tuple[str, int]], hour: int = 10,
                        compact: bool = False) -> str:
    """The beads file as it stands on `day`; statuses maps an id to its
    status and the day it last changed. `hour` is the hour of every stamp.
    `compact` writes no space after a colon, as br itself does — see
    COMPACT_WORKSPACE."""
    lines = []
    for bead_id, title, labels, priority, since, blockers in HISTORY_BEADS:
        if since > day:
            continue
        status, changed = statuses.get(bead_id, ("open", since))
        record = {"id": bead_id, "title": title, "status": status, "issue_type": "task",
                  "priority": priority, "created_at": history_stamp(since, hour),
                  "updated_at": history_stamp(changed, hour), "labels": labels}
        if status == "closed":
            record["closed_at"] = history_stamp(changed, hour)
        if status == "tombstone":
            record |= {"deleted_at": history_stamp(changed, hour), "deleted_by": "ada",
                       "delete_reason": "abandoned", "original_type": "task"}
        dependencies = [{"issue_id": bead_id, "depends_on_id": blocker, "type": "blocks",
                         "created_at": history_stamp(start, hour)}
                        for blocker, start in blockers if start <= day]
        if dependencies:
            record["dependencies"] = dependencies
        lines.append(json.dumps(record, separators=(",", ":")) if compact else json.dumps(record))
    return "\n".join(lines) + "\n"


def build_history_workspace(destination: Path, saver: str | None) -> Path:
    """Builds the history repository at `destination`, and saves a drift
    baseline into it from the beads as of HISTORY_BASELINE_DAY.

    The baseline is `saver`'s own `--save-baseline` — bv's for the `history`
    fixture, vbx-cli's for `history (vbx baseline)`, so each side reads the
    file the other wrote (vbx-6s8) — run over a copy of those beads outside
    any repository, so it records no commit. Without a saver there is no
    baseline, and nothing is compared against bv either. Returns the
    workspace directory.
    """
    if destination.exists():
        shutil.rmtree(destination)
    baseline_beads = build_history_repository(destination, HISTORY_COMMITS)

    if saver and baseline_beads is not None:
        saved = destination.parent / f"{destination.name}-baseline"
        if saved.exists():
            shutil.rmtree(saved)
        (saved / ".beads").mkdir(parents=True)
        (saved / ".beads" / "issues.jsonl").write_text(baseline_beads)
        status, _, err = run(saver, ["--save-baseline", "parity baseline"], saved)
        if status != 0:
            raise RuntimeError(f"{saver} could not save the history baseline: {err.strip()}")
        (destination / ".bv").mkdir(exist_ok=True)
        shutil.copy(saved / ".bv" / "baseline.json", destination / ".bv" / "baseline.json")
    return destination


def build_history_repository(destination: Path, commits: list, hour: int = 10,
                             compact: bool = False) -> str | None:
    """Creates a git repository at `destination` whose history is `commits`
    (HISTORY_COMMITS' shape), each at `hour` on its day. Returns the beads as
    they stood on HISTORY_BASELINE_DAY, or None when no commit fell on it."""
    destination.mkdir(parents=True)
    quiet = {"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_SYSTEM": "/dev/null"}

    def git(*args: str, env: dict[str, str] | None = None) -> None:
        subprocess.run(["git", *args], cwd=destination, check=True, capture_output=True,
                       env=dict(os.environ, **quiet, **(env or {})))

    git("init", "-q", "-b", "main")
    statuses: dict[str, tuple[str, int]] = {}
    baseline_beads = None
    for day, author, message, changes, files in commits:
        for bead_id, status in changes.items():
            statuses[bead_id] = (status, day)
        beads = history_beads_jsonl(day, statuses, hour, compact)
        (destination / ".beads").mkdir(exist_ok=True)
        (destination / ".beads" / "issues.jsonl").write_text(beads)
        if day == HISTORY_BASELINE_DAY:
            baseline_beads = beads
        for relative, version in files.items():
            path = destination / relative
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(f"{relative} version {version}\n")
        git("add", "-A")
        name, email = HISTORY_AUTHORS[author]
        when = history_stamp(day, hour)
        git("commit", "-q", "-m", message, env={
            "GIT_AUTHOR_NAME": name, "GIT_AUTHOR_EMAIL": email, "GIT_AUTHOR_DATE": when,
            "GIT_COMMITTER_NAME": name, "GIT_COMMITTER_EMAIL": email,
            "GIT_COMMITTER_DATE": when})
    return baseline_beads


# The multi-repository history workspace (vbx-ym8e): `api` is the history
# repository whole, `web` its first nine commits four hours later each day,
# so the two members' commits interleave by date and both hold local ids
# (`hist-1`) the workspace namespaces apart (`api-hist-1`, `web-hist-1`).
WORKSPACE_HISTORY_YAML = (
    "name: History workspace\nrepos:\n"
    "  - name: api\n    path: api\n    prefix: \"api-\"\n"
    "  - name: web\n    path: web\n    prefix: \"web-\"\n")
WORKSPACE_HISTORY_WEB_COMMITS = 9
# Each member's sprints (vbx-4o5u), written after its history so no commit
# carries them. Both members have a `ws-sprint-1`, which the workspace writes
# `api:ws-sprint-1` and `web:ws-sprint-1`; each names its member's local ids,
# which the workspace qualifies — and `web`'s names a bead only `api` holds.
WORKSPACE_HISTORY_SPRINTS = {
    "api": [{"id": "ws-sprint-1", "name": "Parser sprint", "start_date": "2026-08-03T00:00:00Z",
             "end_date": "2026-08-16T23:59:59Z", "bead_ids": ["hist-1", "hist-2", "hist-5"]},
            {"id": "ws-sprint-2", "name": "Build sprint", "start_date": "2026-08-17T00:00:00Z",
             "end_date": "2026-08-30T23:59:59Z", "bead_ids": ["hist-6", "hist-7", "hist-q7x"]}],
    "web": [{"id": "ws-sprint-1", "name": "View sprint", "start_date": "2026-08-03T00:00:00Z",
             "end_date": "2026-08-16T23:59:59Z", "bead_ids": ["hist-3", "hist-4", "hist-q7x"]}],
}


def build_workspace_history(destination: Path, compact: bool = False) -> Path:
    """Builds the multi-repository history workspace at `destination`: a
    `.bv/workspace.yaml` over two members, each its own git repository with
    its own history. The root is no repository. Returns the root."""
    if destination.exists():
        shutil.rmtree(destination)
    (destination / ".bv").mkdir(parents=True)
    (destination / ".bv" / "workspace.yaml").write_text(WORKSPACE_HISTORY_YAML)
    build_history_repository(destination / "api", HISTORY_COMMITS, compact=compact)
    build_history_repository(destination / "web", HISTORY_COMMITS[:WORKSPACE_HISTORY_WEB_COMMITS], 14, compact)
    for member, sprints in WORKSPACE_HISTORY_SPRINTS.items():
        (destination / member / ".beads" / "sprints.jsonl").write_text(
            "".join(json.dumps(sprint) + "\n" for sprint in sprints))
    return destination


def build_sqlite_workspace(jsonl: Path, destination: Path) -> Path:
    """Writes `destination/.beads/beads.db` holding the beads in `jsonl`.

    Every record is kept, tombstones included, because br keeps them: a
    deleted bead is a row with `status = 'tombstone'` and `deleted_at` set,
    and what a loader does with that row is part of what is being compared.
    Dependency rows are written as given, so a reference to a bead that does
    not exist stays dangling. Returns the workspace directory.
    """
    beads = destination / ".beads"
    beads.mkdir(parents=True, exist_ok=True)
    database = beads / "beads.db"
    if database.exists():
        database.unlink()

    connection = sqlite3.connect(database)
    try:
        column_list = ", ".join(
            f"{column} DATETIME" if column.endswith("_at") or column == "defer_until"
            else column
            for column in BR_ISSUE_COLUMNS
        )
        connection.execute(f"CREATE TABLE issues ({column_list}, PRIMARY KEY (id))")
        connection.execute(
            "CREATE TABLE dependencies (issue_id TEXT, depends_on_id TEXT, type TEXT,"
            " created_at DATETIME, created_by TEXT, metadata TEXT, thread_id TEXT)")
        connection.execute("CREATE TABLE labels (issue_id TEXT, label TEXT)")
        connection.execute(
            "CREATE TABLE comments (id TEXT, issue_id TEXT, author TEXT, text TEXT,"
            " created_at DATETIME)")

        for line in jsonl.read_text().splitlines():
            if not line.strip():
                continue
            try:
                record = json.loads(line)
            except json.JSONDecodeError:
                # A malformed line (Fixtures/dropped) is a JSONL failure: it
                # never becomes a row, as br could never have written it. Its
                # record-level problems — a failed validation — do become
                # rows, so the SQLite loader's own drop is still exercised.
                continue
            row = {column: record.get(column) for column in BR_ISSUE_COLUMNS}
            for column, default in (("description", ""), ("design", ""),
                                    ("acceptance_criteria", ""), ("notes", ""),
                                    ("source_repo", "."), ("ephemeral", 0),
                                    ("pinned", 0), ("is_template", 0),
                                    ("prerequisites", "")):
                if row[column] is None:
                    row[column] = default
            placeholders = ", ".join("?" for _ in BR_ISSUE_COLUMNS)
            connection.execute(
                f"INSERT INTO issues ({', '.join(BR_ISSUE_COLUMNS)}) VALUES ({placeholders})",
                [row[column] for column in BR_ISSUE_COLUMNS])
            for label in record.get("labels") or []:
                connection.execute("INSERT INTO labels VALUES (?, ?)", (record["id"], label))
            for dependency in record.get("dependencies") or []:
                connection.execute(
                    "INSERT INTO dependencies VALUES (?, ?, ?, ?, ?, '{}', '')",
                    (dependency.get("issue_id", record["id"]), dependency["depends_on_id"],
                     dependency.get("type", ""), dependency.get("created_at"),
                     dependency.get("created_by", "")))
            for comment in record.get("comments") or []:
                connection.execute(
                    "INSERT INTO comments VALUES (?, ?, ?, ?, ?)",
                    (str(comment.get("id")), record["id"], comment.get("author"),
                     comment.get("text"), comment.get("created_at")))
        connection.commit()
    finally:
        connection.close()
    return destination


def strip_envelope_only(output):
    """Drops ENVELOPE_ONLY_KEYS from the top level of one whole output.

    Applied to both sides of every comparison, before the compared subtree is
    taken, so the envelope is the only place a key is removed from — the same
    name nested inside a payload is data.
    """
    if not isinstance(output, dict):
        return output
    return {key: value for key, value in output.items() if key not in ENVELOPE_ONLY_KEYS}


def strip_bv_zero_times(value, keys: set[str]):
    """Drops the named keys from bv's payload where they hold Go's zero time.

    bv tags these fields `omitzero` — absent when unset — but encodes robot
    output with goccy/go-json, which ignores that tag and writes
    `0001-01-01T00:00:00Z` instead. vbx encodes with encoding/json, which
    honours it. The zero time is not data, so only that exact value is
    dropped: a real timestamp under the same key is still compared.
    """
    if not keys:
        return value
    if isinstance(value, dict):
        return {
            key: strip_bv_zero_times(item, keys)
            for key, item in value.items()
            if not (key in keys and item == GO_ZERO_TIME)
        }
    if isinstance(value, list):
        return [strip_bv_zero_times(item, keys) for item in value]
    return value


def volatile_presence_differences(vbx_whole, bv_whole) -> list[str]:
    """Where one whole output has a top-level volatile key the other lacks.

    `normalise` removes the values of VOLATILE_KEYS from both sides, so a key
    one side never emits would read as agreement: `--robot-graph` lacked
    `generated_at` and passed (vbx-cofd). Presence is judged on the whole
    outputs, before any subtree is taken, because bv's envelope sits outside
    the subtree some commands compare. Only `PRESENCE_CHECKED_KEYS` are
    judged: the others (`commands`, `usage_hints`, `history_status`) are
    prose or depend on the run, so their absence is not a fault.
    """
    if not (isinstance(vbx_whole, dict) and isinstance(bv_whole, dict)):
        return []
    found = []
    for key in sorted(PRESENCE_CHECKED_KEYS):
        if key in bv_whole and key not in vbx_whole:
            found.append(f".{key}: missing on the vbx side")
        elif key in vbx_whole and key not in bv_whole:
            found.append(f".{key}: missing on the bv side")
    return found


def normalise(value, top: bool = True):
    """Strips volatile keys and rounds floats so two runs can be compared.

    `TOP_LEVEL_VOLATILE_KEYS` go only from the outermost object; the others
    go at every depth.

    Floats are rounded rather than compared exactly: the two binaries marshal
    the same float64 through different JSON encoders, and a last-bit difference
    in the text is not a disagreement about the number.
    """
    if isinstance(value, dict):
        return {
            key: normalise(item, False)
            for key, item in sorted(value.items())
            if key not in VOLATILE_KEYS and not (top and key in TOP_LEVEL_VOLATILE_KEYS)
        }
    if isinstance(value, list):
        return [normalise(item, False) for item in value]
    if isinstance(value, float) and (math.isnan(value) or math.isinf(value)):
        return str(value)
    return value


def describe_differences(left, right, path: str = "") -> list[str]:
    """Every place two payloads differ, as readable paths, in a stable order.

    Lists of unequal length report the lengths and are not walked further:
    once one side has an extra item, comparing by position only restates it.
    """
    if type(left) is not type(right):
        return [f"{path or '<root>'}: {type(left).__name__} vs {type(right).__name__}"]

    if isinstance(left, dict):
        found: list[str] = []
        for key in sorted(set(left) | set(right)):
            if key not in left:
                found.append(f"{path}.{key}: missing on the vbx side")
            elif key not in right:
                found.append(f"{path}.{key}: missing on the bv side")
            else:
                found.extend(describe_differences(left[key], right[key], f"{path}.{key}"))
        return found

    if isinstance(left, list):
        if len(left) != len(right):
            return [f"{path}: {len(left)} items vs {len(right)}"]
        found = []
        for index, (a, b) in enumerate(zip(left, right)):
            found.extend(describe_differences(a, b, f"{path}[{index}]"))
        return found

    if isinstance(left, float) or isinstance(right, float):
        # Compared with a tolerance rather than rounded. Rounding was tried
        # first and is the wrong tool: two values either side of a rounding
        # boundary compare unequal however close they are, which made the
        # check intermittently fail. A relative tolerance has no boundary.
        #
        # The clock is pinned on both sides, so what remains is floating-point
        # noise from summation order. This tolerance is far below anything
        # that would change a decision.
        if math.isclose(left, right, rel_tol=1e-6, abs_tol=1e-9):
            return []
        return [f"{path or '<root>'}: {left!r} vs {right!r}"]

    if left != right:
        return [f"{path or '<root>'}: {left!r} vs {right!r}"]
    return []


def implemented_commands(vbx: str, cwd: Path) -> set[str]:
    """The commands vbx-cli actually offers, read from the binary itself.

    Asked rather than hardcoded, so this script cannot drift out of date
    without the drift being visible.
    """
    status, out, err = run(vbx, ["--list-commands"], cwd)
    if status != 0:
        print(f"could not list vbx-cli commands: {err}", file=sys.stderr)
        return set()
    listing = json.loads(out)
    # The report flags are a mode rather than a robot command, listed apart.
    return ({entry["flag"] for entry in listing["commands"]}
            | set(listing.get("exports", [])) | set(listing.get("agents", [])))


def bv_refusal_difference(status: int, stderr: str) -> str:
    """The difference reported when bv exits non-zero where vbx-cli answered.

    vbx answering where bv refuses is itself a parity difference, and a bv
    upgrade that renames a flag would otherwise turn every affected
    comparison into a quiet skip.
    """
    return f"bv exited {status} where vbx-cli answered: {stderr.strip()[:80]}"


def missing_bv_payload_difference(bv_path: str | None) -> str:
    """The difference reported when bv's answer lacks the subtree compared.

    A bv upgrade that moves a report under another key would otherwise skip
    every comparison of it.
    """
    return f"bv payload has no {bv_path}"


def is_routine_skip(reason: str) -> bool:
    """True for a skip that only says a comparison is outside this fixture's scope."""
    return "compared over " in reason or reason.endswith("is compared only for the commands that name it")


def gate(entry: dict, label: str, only_named: bool, bv_skip: str | None) -> str | None:
    """Why `entry` is not compared over this fixture, or None when it is.

    The one gate every kind of comparison passes through, in this order: a
    fixture built for a few commands (`only_named`) runs only the entries whose
    `only` names it; an entry with an `only` runs over those fixtures alone;
    and with no usable bv nothing is compared.
    """
    only = entry.get("only")
    if only_named and label not in (only or ()):
        return f"{label} is compared only for the commands that name it"
    if only is not None and label not in only:
        return f"compared over {', '.join(sorted(only))} only"
    return bv_skip


def compare_command(entry: dict, vbx: str, bv: str, workspace: Path,
                    label: str) -> tuple[list[str], list[tuple[str, str]]]:
    """Runs one COMPARISONS entry; returns (undeclared differences, declared)."""
    command = entry["vbx"]
    # What the report and DECLARED_DIFFERENCES call this run: the command,
    # unless the entry is one of several runs of it.
    name = entry.get("name", command)

    # `cwd` runs both binaries from a folder inside the workspace, for
    # the discovery comparisons; otherwise from the workspace itself.
    where = workspace / entry["cwd"] if "cwd" in entry else workspace
    vbx_status, vbx_out, vbx_err = run(
        vbx, [f"--{command}", *entry.get("vbx_args", [])], where, entry.get("env"))
    bv_status, bv_out, bv_err = run(
        bv, [f"--{entry['bv']}", *entry.get("bv_args", []), "--format", "json"], where,
        entry.get("env"))

    if "vbx_refuses" in entry:
        # A deliberate divergence: bv answers, vbx-cli refuses with this
        # message. bv's run is not compared.
        first = (vbx_err.strip().splitlines() or [""])[0]
        if vbx_status == 0 or first != f"Error: {entry['vbx_refuses']}":
            return ([f"expected vbx-cli to refuse with "
                     f"{entry['vbx_refuses']!r}: exit {vbx_status}, {first!r}"], [])
        return [], []

    if entry.get("rejects"):
        return rejection_differences((vbx_status, vbx_err), (bv_status, bv_err)), []

    if entry.get("exits"):
        # The exit status is part of the answer — drift's verdict — so it
        # is compared, and the output is compared whatever it is.
        if vbx_status != bv_status:
            return ([f"exit {vbx_status} vs {bv_status}: "
                     f"{vbx_err.strip()!r} vs {bv_err.strip()!r}"], [])
    elif vbx_status != 0:
        return [f"vbx-cli exited {vbx_status}: {vbx_err.strip()}"], []
    elif bv_status != 0:
        return [bv_refusal_difference(bv_status, bv_err)], []

    try:
        vbx_whole = strip_envelope_only(json.loads(vbx_out))
        vbx_payload = dig(vbx_whole, entry.get("vbx_path"))
        bv_whole = strip_envelope_only(json.loads(bv_out))
        bv_payload = lift(bv_whole, dig(bv_whole, entry.get("bv_path")),
                          entry.get("bv_lift", ()))
    except json.JSONDecodeError as error:
        return [f"could not parse output: {error}"], []

    if bv_payload is None:
        return [missing_bv_payload_difference(entry.get("bv_path"))], []
    vbx_payload = select_keys(vbx_payload, entry.get("keys"))
    bv_payload = select_keys(bv_payload, entry.get("keys"))

    bv_payload = strip_bv_zero_times(bv_payload, entry.get("bv_omitzero", set()))

    differences = describe_differences(normalise(vbx_payload), normalise(bv_payload))
    differences += volatile_presence_differences(vbx_whole, bv_whole)
    undeclared, accepted, stale = split_declared(differences, label, name)
    undeclared += [f"{path}: declared in DECLARED_DIFFERENCES but no longer differs;"
                   " remove it and revisit its ADR" for path in stale]
    return undeclared, accepted


# What bv prints on stderr when --format toon has no `tru` to encode with.
BV_TRU_FALLBACK = "warning: tru not available; falling back to JSON"


def compare_describe(entry: dict, vbx: str, bv: str, workspace: Path,
                     label: str) -> tuple[list[str], list[tuple[str, str]]]:
    """Runs one DESCRIBE_COMPARISONS entry: status, stdout and stderr, byte for byte."""
    vbx_run = run(vbx, entry["vbx_args"], workspace)
    bv_run = run(bv, entry["bv_args"], workspace)
    if BV_TRU_FALLBACK in bv_run[2]:
        # bv encodes TOON by running toon_rust's `tru`, and prints JSON when it
        # cannot find one; vbx encodes TOON itself. CI has no `tru`, so there
        # the two cannot be compared, and saying so is not agreement.
        return [], [("stdout and stderr", "bv found no `tru` and fell back to JSON; "
                     "TOON is compared only where `tru` is installed")]
    differences = []
    for index, what in enumerate(("exit status", "stdout", "stderr")):
        if vbx_run[index] != bv_run[index]:
            excerpt = (lambda value: str(value)[:80])
            differences.append(f"{what} differs: {excerpt(vbx_run[index])!r} vs "
                               f"{excerpt(bv_run[index])!r}")
    return differences, []


def compare_feedback(entry: dict, vbx: str, bv: str, workspace: Path,
                     label: str) -> tuple[list[str], list[tuple[str, str]]]:
    with tempfile.TemporaryDirectory(prefix="vbx-parity-feedback-") as scratch:
        whole = entry.get("whole_workspace", False)
        vbx_run = run_feedback_sequence(
            vbx, entry["steps"], workspace, Path(scratch) / "vbx", whole)
        bv_run = run_feedback_sequence(
            bv, entry["steps"], workspace, Path(scratch) / "bv", whole)
    return feedback_differences(vbx_run, bv_run, entry["steps"]), []


def compare_baseline(entry: dict, vbx: str, bv: str, workspace: Path,
                     label: str) -> tuple[list[str], list[tuple[str, str]]]:
    with tempfile.TemporaryDirectory(prefix="vbx-parity-baseline-") as scratch:
        # The same path for both, in turn, so the summary's path agrees.
        copy = Path(scratch) / "copy"
        vbx_run = run_baseline_save(vbx, entry["args"], workspace, copy)
        bv_run = run_baseline_save(bv, entry["args"], workspace, copy)
    return baseline_save_differences(vbx_run, bv_run), []


def compare_export(entry: dict, vbx: str, bv: str, workspace: Path,
                   label: str) -> tuple[list[str], list[tuple[str, str]]]:
    flag = entry.get("flag", "--export")
    if "vbx_refuses" in entry:
        target = [] if flag == "--emit-script" else ["out"]
        status, _, stderr = run(vbx, [flag, *target, *entry["args"]], workspace)
        first = (stderr.strip().splitlines() or [""])[0]
        if status == 0 or first != f"Error: {entry['vbx_refuses']}":
            return ([f"expected vbx-cli to refuse with {entry['vbx_refuses']!r}: "
                     f"exit {status}, {first!r}"], [])
        return [], []
    if entry.get("pages"):
        return compare_pages(entry, vbx, bv, workspace), []
    if entry.get("brief"):
        return compare_brief(entry, vbx, bv, workspace), []
    with tempfile.TemporaryDirectory(prefix="vbx-parity-export-") as scratch:
        places = write_export_inputs(Path(scratch))
        ext = entry.get("ext", "")
        vbx_run = run_export(vbx, flag, entry["args"], places, workspace, ext)
        bv_run = run_export(bv, flag, entry["args"], places, workspace, ext)
    return export_differences(vbx_run, bv_run), []


def top_level_members(text: str) -> list[tuple[str, int, int]]:
    """The members of a compact JSON object: (key, start, end), where
    text[start:end] is `"key":value` without the comma after it."""
    members: list[tuple[str, int, int]] = []
    depth, in_string, escaped = 0, False, False
    start = key_end = None
    for i, c in enumerate(text):
        if in_string:
            if escaped:
                escaped = False
            elif c == "\\":
                escaped = True
            elif c == '"':
                in_string = False
                if depth == 1 and key_end is None and start is not None:
                    key_end = i + 1
            continue
        if c == '"':
            in_string = True
            if depth == 1 and start is None:
                start = i
        elif c in "{[":
            depth += 1
        elif c in "}]":
            depth -= 1
            if depth == 0 and start is not None:
                members.append((json.loads(text[start:key_end]), start, i))
        elif c == "," and depth == 1:
            members.append((json.loads(text[start:key_end]), start, i))
            start = key_end = None
    return members


def strip_top_level_member(text: str, key: str) -> str:
    """Removes one member from the top level of a compact JSON object, with
    the comma that joined it, leaving every other byte as it was. A nested
    member of the same name is data, and stays."""
    members = top_level_members(text)
    for index, (name, start, end) in enumerate(members):
        if name != key:
            continue
        if index + 1 < len(members):
            return text[:start] + text[members[index + 1][1]:]
        if index > 0:
            return text[:members[index - 1][2]] + text[end:]
        return text[:start] + text[end:]
    return text


def pages_companion_bytes(path: Path) -> str | None:
    """One data companion with the envelope keys vbx does not carry removed."""
    if not path.exists():
        return None
    text = path.read_text()
    for key in (*ENVELOPE_ONLY_KEYS, "version"):
        text = strip_top_level_member(text, key)
    return text


def pages_files(root: Path) -> set[str]:
    """Every file of a bundle, as a path relative to it."""
    return {path.relative_to(root).as_posix() for path in root.rglob("*") if path.is_file()}


def sqlite_rows(path: Path) -> dict[str, list[tuple]]:
    """A database's content, table by table, without the export_meta rows
    holding the envelope keys vbx does not carry. The statistics tables are
    content too: ANALYZE counts the rows, so a missing row shows there."""
    connection = sqlite3.connect(f"file:{path}?mode=ro", uri=True)
    try:
        tables = [name for (name,) in connection.execute(
            "SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name")]
        content = {"sqlite_master": sorted(connection.execute(
            "SELECT type, name, tbl_name, sql FROM sqlite_master").fetchall(), key=repr)}
        for table in tables:
            rows = connection.execute(f'SELECT * FROM "{table}"').fetchall()
            if table == "export_meta":
                rows = [row for row in rows if row[0] not in ENVELOPE_ONLY_KEYS]
            content[table] = sorted(rows, key=repr)
        return content
    finally:
        connection.close()


def sqlite_differences(left: Path, right: Path) -> list[str]:
    """What separates two exported databases, compared by content."""
    a, b = sqlite_rows(left), sqlite_rows(right)
    found = []
    for table in sorted(set(a) | set(b)):
        if table not in a or table not in b:
            found.append(f"table {table}: only on the {'bv' if table not in a else 'vbx'} side")
            continue
        only_vbx = [row for row in a[table] if row not in b[table]]
        only_bv = [row for row in b[table] if row not in a[table]]
        if only_vbx or only_bv:
            found.append(f"table {table}: {len(only_vbx)} row(s) only on the vbx side"
                         f" ({repr(only_vbx[:1])[:200]}), {len(only_bv)} only on bv's"
                         f" ({repr(only_bv[:1])[:200]})")
    return found


def sha256_file(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


# The service worker's offline manifest: each asset's path and the SHA-256 of
# its bytes, and a cache revision hashed over the template and the manifest.
WORKER_MANIFEST = re.compile(r"const OFFLINE_ASSETS = (\[.*?\]);")
WORKER_REVISION = re.compile(r"const CACHE_REVISION = '([0-9a-f]+)';")


def pages_derived_text(name: str, root: Path) -> tuple[str, list[str]]:
    """A bundle file whose bytes are hashes of other files, with each hash
    checked against the files of its own bundle and then masked.

    The database carries the envelope's source_authority, which vbx does not
    port (ENVELOPE_ONLY_KEYS), so its bytes — and every hash taken of them —
    differ from bv's however equal its content is. What is compared instead
    is that each hash is the right one for the bundle it is in, and that the
    rest of the file is bv's byte for byte."""
    path = root / name
    text = path.read_text()
    wrong: list[str] = []
    if name.endswith(".sqlite3.config.json"):
        config = json.loads(text)
        database = root / name.removesuffix(".config.json")
        if not config.get("chunked") and database.exists():
            if config.get("hash") != sha256_file(database):
                wrong.append(f"{name}: hash is not the SHA-256 of {database.name}")
            if config.get("total_size") != database.stat().st_size:
                wrong.append(f"{name}: total_size is not the size of {database.name}")
        config["hash"] = config["total_size"] = "<checked>"
        return json.dumps(config, sort_keys=True), wrong
    if name == "coi-serviceworker.js":
        manifest = WORKER_MANIFEST.search(text)
        revision = WORKER_REVISION.search(text)
        if not manifest or not revision:
            return text, [f"{name}: no offline manifest"]
        assets = json.loads(manifest.group(1))
        for asset in assets:
            target = root / asset["path"]
            if not target.exists() or asset["sha256"] != sha256_file(target):
                wrong.append(f"{name}: the manifest's hash of {asset['path']} is not that file's")
            asset["sha256"] = "<checked>"
        template = (text[:manifest.start(1)] + "[]" + text[manifest.end(1):]).replace(
            revision.group(0), "const CACHE_REVISION = 'development';")
        expected = hashlib.sha256(template.encode() + manifest.group(1).encode()).hexdigest()
        if revision.group(1) != expected:
            wrong.append(f"{name}: CACHE_REVISION is not the hash of the worker and its manifest")
        return (text[:manifest.start(1)] + json.dumps(assets) + text[manifest.end(1):]).replace(
            revision.group(1), "<checked>"), wrong
    return text, wrong


def compare_pages(entry: dict, vbx: str, bv: str, workspace: Path) -> list[str]:
    """Every difference between the two sites: every file of the bundle,
    present on both sides or on neither, and byte for byte — but for the
    envelope keys vbx does not carry (ENVELOPE_ONLY_KEYS) and what they move.
    data/*.json drop those keys; the database is compared by content without
    them; the two files of hashes over it are checked for each side's own
    bundle and the rest compared byte for byte (pages_derived_text)."""
    found: list[str] = []
    with tempfile.TemporaryDirectory(prefix="vbx-parity-pages-") as scratch:
        runs = {}
        for side, binary in (("vbx", vbx), ("bv", bv)):
            out = Path(scratch) / side
            status, _, stderr = run(binary, ["--export-pages", str(out), *entry["args"]], workspace)
            runs[side] = (status, stderr.strip(), out)
        (vs, ve, vroot), (bs, be, broot) = runs["vbx"], runs["bv"]
        if vs != bs:
            found.append(f"exit {vs} vs {bs}: {ve!r} vs {be!r}")
            return found
        vfiles, bfiles = pages_files(vroot), pages_files(broot)
        found.extend(f"{name}: written on the vbx side, absent on the bv side"
                     for name in sorted(vfiles - bfiles))
        found.extend(f"{name}: absent on the vbx side, written on the bv side"
                     for name in sorted(bfiles - vfiles))
        for name in sorted(vfiles & bfiles):
            if (vroot / name).read_bytes() == (broot / name).read_bytes():
                continue
            if name.endswith(".sqlite3"):
                found.extend(f"{name} {d}" for d in sqlite_differences(vroot / name, broot / name))
                continue
            if name.endswith(".sqlite3.config.json") or name == "coi-serviceworker.js":
                (left, wrong_left), (right, wrong_right) = (
                    pages_derived_text(name, vroot), pages_derived_text(name, broot))
                found.extend(f"vbx side: {w}" for w in wrong_left)
                found.extend(f"bv side: {w}" for w in wrong_right)
            elif name.startswith("data/") and name.endswith(".json"):
                left = pages_companion_bytes(vroot / name)
                right = pages_companion_bytes(broot / name)
                if left != right:
                    try:
                        differences = describe_differences(json.loads(left), json.loads(right))
                    except json.JSONDecodeError:
                        differences = []
                    found.extend(f"{name}{d}" for d in differences)
                    if differences:
                        continue
            else:
                left = (vroot / name).read_bytes().decode(errors="replace")
                right = (broot / name).read_bytes().decode(errors="replace")
            if left != right:
                column = next((i for i, (x, y) in enumerate(zip(left, right)) if x != y),
                              min(len(left), len(right)))
                found.append(f"{name} byte {column}: {left[max(0, column - 60):column + 80]!r}"
                             f" vs {right[max(0, column - 60):column + 80]!r}")
    return found


# The files of bv's --agent-brief bundle vbx compares byte for byte.
BRIEF_FILES = ("triage.json", "insights.json", "brief.md", "helpers.md", "plan.json", "drift.json",
               "suggestions.json", "labels.json", "forecast.json", "sprints.json", "history.json",
               "diff.json", "meta.json")
BRIEF_TIMING = re.compile(r'("(?:duration_ms|compute_time_ms)": )[0-9.e+-]+')
# A metric's "ms" is omitted when it measured zero, so it goes, comma and all.
BRIEF_MS = re.compile(r',\s*"ms": ?[0-9.e+-]+')


def strip_indented_member(text: str, key: str) -> str:
    """Removes one member from the top level of an indented JSON object —
    json.MarshalIndent's layout, two spaces — with the comma that joined it,
    leaving every other byte as it was."""
    lines = text.split("\n")
    start = next((i for i, line in enumerate(lines) if line.startswith(f'  "{key}": ')), None)
    if start is None:
        return text
    end = start + 1
    while end < len(lines) and not (lines[end].startswith('  "') or lines[end].startswith("}")):
        end += 1
    kept = lines[:start] + lines[end:]
    if kept[start].startswith("}"):
        kept[start - 1] = kept[start - 1].removesuffix(",")
    return "\n".join(kept)


def brief_file_bytes(path: Path) -> str | None:
    """One bundle file with the envelope keys vbx does not carry and the
    measured timings removed: durations zeroed, and a metric's "ms" dropped,
    since it is absent wherever the clock measured nothing."""
    if not path.exists():
        return None
    text = path.read_text()
    if path.suffix != ".json":
        return text
    strip = strip_indented_member if text.startswith("{\n") else strip_top_level_member
    for key in (*ENVELOPE_ONLY_KEYS, "version"):
        text = strip(text, key)
    return BRIEF_MS.sub("", BRIEF_TIMING.sub(r"\g<1>0", text))


def compare_brief(entry: dict, vbx: str, bv: str, workspace: Path) -> list[str]:
    """Every difference between the two agent brief bundles."""
    found: list[str] = []
    with tempfile.TemporaryDirectory(prefix="vbx-parity-brief-") as scratch:
        runs = {}
        out = Path(scratch) / "brief"
        # Both write to the same path, moved aside after each run, so the
        # progress lines naming it compare as they are.
        for side, binary in (("vbx", vbx), ("bv", bv)):
            target = Path(scratch) / side
            status, stdout, stderr = run(binary, ["--agent-brief", str(out), *entry["args"]], workspace)
            if out.exists():
                out.rename(target)
            runs[side] = (status, stderr.strip(), stdout, target)
        (vs, ve, vout, vdir), (bs, be, bout, bdir) = runs["vbx"], runs["bv"]
        if vs != bs:
            return [f"exit {vs} vs {bs}: {ve!r} vs {be!r}"]
        if vout != bout:
            found.append(f"stdout: {vout!r} vs {bout!r}")
        for name in BRIEF_FILES:
            left, right = brief_file_bytes(vdir / name), brief_file_bytes(bdir / name)
            if (left is None) != (right is None):
                found.append(f"{name}: " + ("absent" if left is None else "written")
                             + " on the vbx side, " + ("absent" if right is None else "written")
                             + " on the bv side")
            elif left != right:
                column = next((i for i, (x, y) in enumerate(zip(left, right)) if x != y),
                              min(len(left), len(right)))
                found.append(f"{name} byte {column}: {left[max(0, column - 60):column + 80]!r}"
                             f" vs {right[max(0, column - 60):column + 80]!r}")
    return found


def compare_hook(entry: dict, vbx: str, bv: str, workspace: Path,
                 label: str) -> tuple[list[str], list[tuple[str, str]]]:
    flag = entry.get("flag", "--export")
    with tempfile.TemporaryDirectory(prefix="vbx-parity-hooks-") as scratch:
        hooked = build_hook_workspace(workspace, Path(scratch) / "workspace", entry["config"])
        out_dir = Path(scratch) / "out"
        args = expand_trusted_hooks(entry["args"], bv, hooked)
        vbx_run = run_hooked_export(vbx, flag, args, hooked, out_dir)
        bv_run = run_hooked_export(bv, flag, args, hooked, out_dir)
    return hook_differences(vbx_run, bv_run), []


def command_precheck(entry: dict) -> tuple[str, str] | None:
    """A COMPARISONS entry bv has no counterpart for, or that is not compared."""
    if entry.get("bv") is None:
        return "vbx-only", ""
    if entry.get("compare") is False:
        return "skip", entry.get("note", "not comparable")
    return None


class Kind(NamedTuple):
    """One kind of comparison: its table and how each entry of it runs.

    `table` is the table's name in this module, looked up by `entries()` when
    it is used, so a test that swaps a table out is seen.

    `implemented(entry, available)` is whether vbx-cli has every flag the
    entry runs; `run(entry, vbx, bv, workspace, label)` returns the entry's
    (undeclared differences, declared differences); `precheck`, where set,
    may answer before the gate does.
    """

    table: str
    name: Callable[[dict], str]
    implemented: Callable[[dict, set], bool]
    run: Callable[..., tuple[list[str], list[tuple[str, str]]]]
    precheck: Callable[[dict], tuple[str, str] | None] | None = None

    def entries(self) -> list[dict]:
        return globals()[self.table]


def _export_flag(entry: dict) -> str:
    return entry.get("flag", "--export").removeprefix("--")


KINDS = [
    Kind("COMPARISONS", lambda e: e.get("name", e["vbx"]),
         lambda e, available: e["vbx"] in available, compare_command, command_precheck),
    Kind("DESCRIBE_COMPARISONS", lambda e: e["name"],
         lambda e, available: e["vbx"] in available, compare_describe),
    Kind("FEEDBACK_COMPARISONS", lambda e: e["name"],
         lambda e, available: {feedback_step(step)[1][0].removeprefix("--")
                               for step in e["steps"]} <= available,
         compare_feedback),
    Kind("BASELINE_SAVE_COMPARISONS", lambda e: e["name"],
         lambda e, available: e["args"][0].removeprefix("--") in available,
         compare_baseline),
    Kind("EXPORT_COMPARISONS", lambda e: e["name"],
         lambda e, available: _export_flag(e) in available, compare_export),
    Kind("HOOK_COMPARISONS", lambda e: e["name"],
         lambda e, available: _export_flag(e) in available, compare_hook),
    Kind("AGENTS_COMPARISONS", lambda e: e["name"],
         lambda e, available: "agents-add" in available, compare_agents),
]


def compare_workspace(vbx: str, bv: str, bv_skip: str | None, workspace: Path,
                      label: str, verbose: bool, only_named: bool = False,
                      jobs_limit: int = 1) -> tuple[int, int]:
    """Runs every comparison over one workspace and prints the result.

    only_named, for a fixture built for a few commands, runs only the
    comparisons whose `only` names it; the rest are reported skipped.

    jobs_limit is how many comparisons run at once; the report does not
    depend on it.

    bv_skip, when set, is why no command is compared against bv — it is not
    installed, or it is not the engine's version — and every comparable
    command is reported as skipped with it.

    Returns (differed, missing) so the caller can total them across
    workspaces.
    """
    available = implemented_commands(vbx, workspace)

    matched: list[str] = []
    differed: list[tuple[str, list[str]]] = []
    declared: list[tuple[str, list[tuple[str, str]]]] = []
    skipped: list[tuple[str, str]] = []
    vbx_only: list[str] = []
    missing: list[str] = []

    # Classify every entry first, in declaration order; the ones that run are
    # collected as jobs and executed in a pool. Their results are gathered in
    # declaration order, so the report is the one a serial run prints.
    jobs: list[tuple[str, Kind, dict]] = []
    for kind in KINDS:
        for entry in kind.entries():
            name = kind.name(entry)
            if not kind.implemented(entry, available):
                missing.append(name)
                continue
            early = kind.precheck(entry) if kind.precheck else None
            if early and early[0] == "vbx-only":
                vbx_only.append(name)
                continue
            if early:
                skipped.append((name, early[1]))
                continue
            why = gate(entry, label, only_named, bv_skip)
            if why:
                skipped.append((name, why))
                continue
            jobs.append((name, kind, entry))

    def execute(job: tuple[str, Kind, dict]):
        _, kind, entry = job
        return kind.run(entry, vbx, bv, workspace, label)

    # Each comparison owns its scratch directory, and the ones that share an
    # output path between the two binaries (export, hooks, baseline) run
    # both inside the one job, in turn. Threads suffice: the work is two
    # subprocess launches.
    with ThreadPoolExecutor(max_workers=max(1, jobs_limit)) as pool:
        results = list(pool.map(execute, jobs))

    for (name, _, _), (undeclared, accepted) in zip(jobs, results):
        # Declared differences are listed even beside undeclared ones, so a
        # failing command never hides what else it was let off.
        if accepted:
            declared.append((name, accepted))
        if undeclared:
            differed.append((name, undeclared))
        elif not accepted:
            matched.append(name)

    # Report.
    print(f"Parity against {bv} over {label}")
    print()
    for name in matched:
        print(f"  match      --{name}")
    for name, differences in differed:
        if verbose:
            print(f"  DIFFER     --{name}:")
            for difference in differences:
                print(f"               {difference}")
        else:
            more = f" (+{len(differences) - 1} more)" if len(differences) > 1 else ""
            print(f"  DIFFER     --{name}: {differences[0]}{more}")
    for name, accepted in declared:
        if verbose:
            print(f"  declared   --{name}:")
            for difference, reason in accepted:
                print(f"               {difference}")
                print(f"                 ({reason})")
        else:
            paths = ", ".join(difference_path(difference) for difference, _ in accepted)
            print(f"  declared   --{name}: {paths}")
    routine = [item for item in skipped if is_routine_skip(item[1])]
    for name, reason in skipped:
        if verbose or not is_routine_skip(reason):
            print(f"  skip       --{name}: {reason}")
    if routine and not verbose:
        print(f"  skip       {len(routine)} comparisons outside this fixture's scope"
              " (--verbose lists them)")
    for name in vbx_only:
        print(f"  vbx-only   --{name}")
    for name in missing:
        print(f"  MISSING    --{name}: declared here but not implemented")

    print()
    print(
        f"{len(matched)} matched, {len(differed)} differed, "
        f"{len(declared)} with declared differences, {len(skipped)} skipped, "
        f"{len(vbx_only)} vbx-only, {len(missing)} missing"
    )
    print()
    return len(differed), len(missing)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--workspace",
                        help="compare this workspace only, instead of every one in FIXTURES;"
                             " a FIXTURES name selects that fixture, built as it would be")
    parser.add_argument("--vbx", default=".build/debug/vbx-cli")
    parser.add_argument("--bv", default="bv")
    parser.add_argument("--allow-bv-mismatch", action="store_true",
                        help="compare even when bv --version is not the engine's beads_viewer "
                             "version (Engine/bridge/go.mod); the run still warns")
    parser.add_argument("--jobs", "-j", type=int, default=min(8, os.cpu_count() or 1),
                        help="comparisons run at once (default: the CPU count, at most 8);"
                             " 1 runs them one after another. The report is the same")
    parser.add_argument("--verbose", action="store_true",
                        help="list every difference, not just the first per command")
    args = parser.parse_args()

    root = Path(__file__).resolve().parent.parent
    vbx = str((root / args.vbx).resolve())

    if not Path(vbx).exists():
        print(f"vbx-cli not found at {vbx}; run swift build first", file=sys.stderr)
        return 1

    fixtures = FIXTURES
    if args.workspace:
        fixtures = ([fixture for fixture in FIXTURES if fixture["name"] == args.workspace]
                    or [{"name": Path(args.workspace).name, "workspace": args.workspace}])

    bv_path = shutil.which(args.bv)
    engine = engine_bv_version(root / "Engine" / "bridge" / "go.mod")
    version_output = read_bv_version(bv_path) if bv_path else None
    state, message = check_bv_version(engine, bv_path, version_output)
    bv_skip = bv_skip_reason(state, engine, args.allow_bv_mismatch)
    banner = bv_banner(state, message, args.allow_bv_mismatch)
    if banner:
        print(banner)
        print()
    else:
        print(message)
        print()

    differed = missing = 0
    with tempfile.TemporaryDirectory(prefix="vbx-parity-") as scratch:
        for fixture in fixtures:
            if fixture.get("workspace_history"):
                compact = fixture.get("compact", False)
                workspace = build_workspace_history(
                    Path(scratch) / ("history-workspace-compact" if compact else "history-workspace"), compact)
                d, m = compare_workspace(vbx, bv_path or args.bv, bv_skip, workspace,
                                         fixture["name"], args.verbose,
                                         fixture.get("only_named", False), args.jobs)
                differed += d
                missing += m
                continue
            if fixture.get("history"):
                # Compared against bv only when it is the engine's: an older
                # bv would write an older baseline. vbx-cli saves the other
                # fixture's, which bv then reads.
                saver = vbx if fixture.get("vbx_baseline") else bv_path
                workspace = build_history_workspace(
                    Path(scratch) / ("history-vbx" if fixture.get("vbx_baseline")
                                     else "history-db" if fixture.get("beads_db_only")
                                     else "history"),
                    None if bv_skip else saver)
                if fixture.get("beads_db_only"):
                    jsonl = workspace / ".beads" / "issues.jsonl"
                    build_sqlite_workspace(jsonl, workspace)
                    jsonl.unlink()
                d, m = compare_workspace(vbx, bv_path or args.bv, bv_skip, workspace,
                                         fixture["name"], args.verbose,
                                         fixture.get("only_named", False), args.jobs)
                differed += d
                missing += m
                continue
            workspace = (root / fixture["workspace"]).resolve()
            if not workspace.exists():
                print(f"workspace not found at {workspace}", file=sys.stderr)
                return 1
            if fixture.get("sqlite"):
                workspace = build_sqlite_workspace(
                    workspace / ".beads" / "issues.jsonl",
                    Path(scratch) / fixture["workspace"].replace("/", "-"))
            if fixture.get("recipes"):
                workspace = build_recipe_workspace(
                    workspace, Path(scratch) / f"{fixture['name']}-recipes")
            if fixture.get("outside_checkout"):
                copy = Path(scratch) / fixture["workspace"].replace("/", "-")
                if copy.exists():
                    shutil.rmtree(copy)
                workspace = Path(shutil.copytree(workspace, copy))
            if fixture.get("discovery"):
                workspace = build_discovery_workspace(
                    workspace, root / "Fixtures" / "demo", Path(scratch) / "discovery")
            if fixture.get("symlinked"):
                workspace = build_symlinked_workspace(
                    workspace, Path(scratch) / re.sub(r"\W+", "-", fixture["name"]).strip("-"))
            d, m = compare_workspace(vbx, bv_path or args.bv, bv_skip, workspace,
                                     fixture["name"], args.verbose,
                                     fixture.get("only_named", False), args.jobs)
            differed += d
            missing += m

    # vbx-cli against itself, so it needs no bv and runs whatever bv's state.
    stability = check_byte_stability(vbx, (root / "Fixtures" / "demo").resolve())
    print(f"byte stability: {'ok' if not stability else 'DIFFERS'}")
    for difference in stability:
        print(f"  {difference}")
    differed += len(stability)
    print()

    print(f"{len(fixtures)} workspaces: {differed} differing commands, {missing} missing")
    if banner:
        print()
        print(banner)

    return exit_status(differed, missing, state, args.allow_bv_mismatch)


def bv_skip_reason(state: str, engine: str | None, allow_mismatch: bool) -> str | None:
    """Why no command is compared against bv, or None when they all are."""
    if state == "missing":
        return "bv is not installed"
    if state == "mismatch" and not allow_mismatch:
        return f"bv is not the engine's {engine or 'beads_viewer version'}"
    return None


def bv_banner(state: str, message: str, allow_mismatch: bool) -> str | None:
    """The block printed at the top and again under the summary, if any."""
    if state == "missing":
        return message
    if state != "mismatch":
        return None
    rule = "!" * 78
    verdict = ("--allow-bv-mismatch: compared anyway, so differences may be upstream's, not vbx's."
               if allow_mismatch else
               "Nothing was compared, and the run fails.")
    return f"{rule}\nBV VERSION MISMATCH: {message}\n{verdict}\n{rule}"


def exit_status(differed: int, missing: int, state: str, allow_mismatch: bool) -> int:
    """1 for any difference, unimplemented command, or unaccepted bv mismatch.

    A missing bv is not a failure — every comparison says skipped — but a
    mismatched one is: it is installed, so the run looks like a comparison.
    """
    if differed or missing:
        return 1
    return 1 if state == "mismatch" and not allow_mismatch else 0


if __name__ == "__main__":
    sys.exit(main())
