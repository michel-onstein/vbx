import VBXCore
import VBXEngine
import Foundation

// vbx-cli speaks bv's robot protocol.
//
// It links the same engine archive the app does, so any output here is
// produced by exactly the code path the GUI uses — which is the point: a
// number that differs between the two would mean one of them is wrong, and
// there would be no way to tell which.
//
// Two contracts are inherited from bv deliberately:
//
//   - **stdout carries structured data only.** Diagnostics and errors go to
//     stderr, so a caller can pipe stdout into a parser without filtering.
//   - **Exit codes are 0, 1 and 2.** 0 succeeded, 1 failed, 2 means the
//     arguments were wrong — except after --robot-drift prints its verdict,
//     where 1 is critical drift and 2 a warning, as bv's --check-drift exits,
//     and a modifier given without the flag it modifies, which bv refuses
//     with 1 (``ModifierRules``), as it does a numeric flag's value that does
//     not parse (``FlagSpecs``).

// MARK: - Robot command table

/// What `--label` and `--recipe` do to a command. bv 0.26.0 applies both as
/// one global scope (`scopeLoadedIssues`) after it loads issues and before
/// any post-load handler runs, so the rule follows from where bv answers the
/// command — read from `cmd/bv`, never assumed.
enum ScopeRule {
    /// bv answers before it resolves a recipe or loads issues (the recipe
    /// list, triage feedback), or the command is vbx's own: both flags are
    /// ignored, as bv ignores them.
    case ignored
    /// bv's global scope: the engine answers over the label's subgraph,
    /// narrowed to what the recipe selects, and says so in the envelope.
    /// Alerts and capacity take a filter of their own too, as bv does:
    /// `--label` scopes the issue set, and `--alert-label` filters the alerts
    /// computed over it, `--capacity-label` the beads simulated.
    case scoped
    /// bv resolves the recipe and loads issues, but the output reads neither:
    /// a recipe that does not resolve fails the command, and otherwise the
    /// flags change nothing.
    case validated
    /// bv scopes the command and vbx does not yet: --save-baseline, which
    /// vbx saves over the whole workspace. Either flag is refused rather than
    /// answered over every bead, which would look like a scoped answer and
    /// not be one.
    case unported
}

/// One robot command: the flag, the engine method it calls, and how its
/// companion flags become a request.
struct RobotCommand {
    let flag: String
    let method: String
    let summary: String
    /// Builds the engine request from the parsed options. Returning nil means
    /// no request payload.
    let request: (Options) throws -> [String: Any]?
    /// True when the command needs the expensive metrics before it can answer.
    var waitsForPhase2 = false
    /// What `--label` and `--recipe` do here. Set in the table rather than in
    /// each `request`, so a scope-aware command cannot forget to forward
    /// either.
    var scope = ScopeRule.ignored
    /// True when the command prints the engine's `message` — bv's own text
    /// for the same flag — rather than the payload. The feedback commands are
    /// the only ones: bv prints prose for them whatever `--format` says, and
    /// its errors are plain lines on stderr.
    var printsMessage = false
    /// True when the engine's error is bv's own stderr line for the same
    /// failure, so it is printed bare rather than wrapped — an unknown
    /// `--robot-blocker-chain` bead, which a scope can also leave out.
    var bvErrorText = false
    /// True when bv answers the flag outside robot mode *after loading
    /// issues*, so the loader's warnings reach stderr first — see
    /// ``printLoadWarnings(_:environment:)``. Every robot command is false: bv
    /// keeps stderr clean in robot mode. So are feedback-show and
    /// feedback-reset, which bv answers without loading.
    var printsLoadWarnings = false
    /// True when bv answers the flag before it discovers a workspace or reads
    /// `--workspace`: the four feedback commands. They read the folder as one
    /// repository and its own `.beads/feedback.json`, even where every other
    /// command answers over the workspace above it (vbx-v1t).
    var answersBeforeDiscovery = false
    /// True when the process exits with the payload's `exit_code` after
    /// printing it, as bv's --check-drift does: 0 no drift, 1 critical, 2
    /// warning. Only drift.
    var exitsWithPayloadCode = false
    /// True when bv answers the flag before it reads any workspace, because
    /// what it prints is static: its self-description (--robot-capabilities,
    /// --robot-schema, --robot-docs, --robot-help). The engine session is
    /// opened to describe and loads nothing, so these answer in a folder that
    /// holds no beads at all.
    var describesProtocol = false
    /// The exit status when the payload carries a top-level `error`, as bv's
    /// --robot-docs does for an unknown topic: the payload is printed on
    /// stdout and the process exits 2.
    var errorPayloadStatus: Int32?

    init(
        _ flag: String, method: String, summary: String, waitsForPhase2: Bool = false,
        scope: ScopeRule = .ignored, printsMessage: Bool = false, bvErrorText: Bool = false,
        printsLoadWarnings: Bool = false, answersBeforeDiscovery: Bool = false,
        exitsWithPayloadCode: Bool = false, describesProtocol: Bool = false,
        errorPayloadStatus: Int32? = nil,
        request: @escaping (Options) throws -> [String: Any]? = { _ in nil }
    ) {
        self.flag = flag
        self.method = method
        self.summary = summary
        self.request = request
        self.waitsForPhase2 = waitsForPhase2
        self.scope = scope
        self.printsMessage = printsMessage
        self.bvErrorText = bvErrorText
        self.printsLoadWarnings = printsLoadWarnings
        self.answersBeforeDiscovery = answersBeforeDiscovery
        self.exitsWithPayloadCode = exitsWithPayloadCode
        self.describesProtocol = describesProtocol
        self.errorPayloadStatus = errorPayloadStatus
    }

    /// True when a `--recipe` must resolve before the command runs: bv
    /// resolves it before loading issues, so it fails every command that
    /// loads them.
    var resolvesRecipe: Bool { scope == .scoped || scope == .validated }

    /// The engine request: the command's own, plus the scope.
    func payload(_ options: Options) throws -> [String: Any]? {
        var payload = try request(options)
        if let asOf = options.asOf, ModifierRules.asOfHistoryCommands.contains(flag) {
            payload = (payload ?? [:]).merging(["as_of": asOf]) { _, asOf in asOf }
        }
        guard scope == .scoped else { return payload }
        var scope: [String: Any] = [:]
        if let label = options.label, !label.isEmpty { scope["label"] = label }
        if let recipe = options.recipe, !recipe.isEmpty { scope["recipe"] = recipe }
        // bv's --repo narrows the beads before the label does.
        scope.merge(options.fields(["repo"])) { _, repo in repo }
        // bv v0.30.0's --graph-root scopes every command alongside the label.
        // The graph, triage and next carry it in their own request.
        if let root = options.graphRoot, !root.isEmpty, payload?["graph_root"] == nil,
            payload?["root"] == nil
        {
            scope["graph_root"] = root
        }
        if !scope.isEmpty {
            payload = (payload ?? [:]).merging(scope) { _, scope in scope }
        }
        return payload
    }
}

/// Raised when the arguments are wrong, which is exit code 2 rather than 1 —
/// except a modifier given without the flag it modifies, which bv exits 1
/// for (``ModifierRules``), and so does vbx-cli.
struct UsageError: Error {
    let message: String
    var status: Int32 = 2
    /// cobra's own flag-parse line carries no "Error: " (``FlagSpecs/intValue``); the
    /// rest of bv's refusals do.
    var bare = false

    /// What reaches stderr.
    var line: String { bare ? message : "Error: \(message)" }
}

extension UsageError {
    /// A value the flag table refused, with its exit code and its line.
    init(_ failure: FlagFailure) {
        self.init(message: failure.message, status: failure.status, bare: failure.bare)
    }
}

/// The commands bv lets `--robot-not-ready-labels` modify, from its modifier
/// rule: where the flag applies is where its environment variable does.
let notReadyCommands = Set(ModifierRules.rule("robot-not-ready-labels")?.requires ?? [])

/// Triage's and --robot-next's request. bv's opt-in not-ready label-class: the
/// flag when it is set, else `BV_ROBOT_NOT_READY_LABELS`, passed as written —
/// the engine splits and trims it, as bv's `resolveNotReadyLabels` does. And
/// bv's --graph-root, which ranks only the subgraph below the bead.
func triageRequest(_ options: Options) -> [String: Any]? {
    var request = options.fields([
        "robot-not-ready-labels", "brief", "robot-include-inactive", "robot-history-timeout-ms",
    ])
    if let value = options.graphRoot, !value.isEmpty { request["graph_root"] = value }
    request.merge(options.fields(["repo"])) { _, repo in repo }
    return request.isEmpty ? nil : request
}

/// The commands bv lets `--robot-history-timeout-ms` modify; the flag's
/// environment variable applies exactly there.
let historyTimeoutCommands = Set(ModifierRules.rule("robot-history-timeout-ms")?.requires ?? [])

/// Resolves the flag against the environment variable bv falls back to.
func resolvedNotReadyLabels(flag: String?, environment: [String: String]) -> String? {
    if let flag, !flag.trimmingCharacters(in: .whitespaces).isEmpty { return flag }
    if let value = environment["BV_ROBOT_NOT_READY_LABELS"],
        !value.trimmingCharacters(in: .whitespaces).isEmpty
    {
        return value
    }
    return nil
}

/// The engine's error for a `--graph-root` the scope does not hold.
func isRootNotFound(_ message: String) -> Bool { message.hasPrefix("Root issue not found: ") }

/// `--robot-triage-by-track` and `--robot-triage-by-label`: bv runs the one triage handler with
/// `GroupByTrack` or `GroupByLabel` set, so the request is triage's plus the grouping key.
func groupedTriageRequest(_ key: String) -> (Options) -> [String: Any]? {
    { options in
        var request = triageRequest(options) ?? [:]
        request[key] = true
        return request
    }
}

/// The correlation commands that take bv's `SHA:ID` as their value.
let correlationFlags: Set<String> = [
    "--robot-explain-correlation", "--robot-confirm-correlation",
    "--robot-reject-correlation", "--robot-ignore-correlation",
]

/// Their request: the link, and who is recording the verdict and why.
let correlationRequest: (Options) throws -> [String: Any]? = { options in
    var request = options.fields(["correlation-by", "correlation-reason"])
    request["arg"] = options.string("correlation") ?? ""
    return request
}

let robotCommands: [RobotCommand] = [
    // Triage and planning
    RobotCommand(
        "robot-triage", method: "triage", summary: "Ranked recommendations",
        waitsForPhase2: true, scope: .scoped, bvErrorText: true, request: triageRequest),
    RobotCommand(
        "robot-triage-by-track", method: "triage", summary: "Recommendations grouped by execution track",
        waitsForPhase2: true, scope: .scoped, bvErrorText: true,
        request: groupedTriageRequest("group_by_track")),
    RobotCommand(
        "robot-triage-by-label", method: "triage", summary: "Recommendations grouped by label",
        waitsForPhase2: true, scope: .scoped, bvErrorText: true,
        request: groupedTriageRequest("group_by_label")),
    RobotCommand(
        "robot-next", method: "next", summary: "The single claim-safe next bead",
        waitsForPhase2: true, scope: .scoped, bvErrorText: true, request: triageRequest),
    RobotCommand(
        "robot-plan", method: "plan", summary: "Parallel execution tracks",
        scope: .scoped,
        request: { options in
            let request = options.fields(["robot-not-ready-labels", "robot-max-results"])
            return request.isEmpty ? nil : request
        }),
    RobotCommand(
        "robot-priority", method: "priority", summary: "Priority misalignment",
        waitsForPhase2: true, scope: .scoped,
        request: { options in
            let request = options.fields([
                "robot-min-confidence", "robot-max-results", "robot-by-label", "robot-by-assignee",
                "robot-include-inactive",
            ])
            return request.isEmpty ? nil : request
        }),
    RobotCommand(
        "robot-insights", method: "insights", summary: "Deep graph metrics",
        waitsForPhase2: true, scope: .scoped,
        request: { options in
            let request = options.fields([
                "robot-include-inactive", "robot-max-results", "robot-not-ready-labels",
            ])
            return request.isEmpty ? nil : request
        }),
    RobotCommand(
        "robot-actionable", method: "actionable", summary: "Beads with nothing blocking them"),
    RobotCommand(
        "robot-metrics", method: "metrics", summary: "Graph metrics", scope: .scoped),
    RobotCommand(
        "robot-impact-scores", method: "impact", summary: "Composite impact scores",
        waitsForPhase2: true),

    // Hygiene and health
    RobotCommand(
        "robot-suggest", method: "suggest", summary: "Duplicates, deps, labels, cycles",
        scope: .scoped,
        request: { options in
            let request = options.fields(["suggest-type", "suggest-confidence", "suggest-bead"])
            return request.isEmpty ? nil : request
        }),
    RobotCommand(
        "robot-alerts", method: "alerts", summary: "Drift and health alerts",
        scope: .scoped,
        request: { options in
            let request = options.fields(
                ["severity", "alert-type", "alert-label", "robot-max-results"])
            return request.isEmpty ? nil : request
        }),
    // bv's --check-drift --robot-drift: the robot envelope, and the process
    // exits with the verdict's code — 1 critical, 2 warning — as bv's does.
    // The alert filters and --robot-max-results act on the alerts, and the
    // verdict follows what is left.
    RobotCommand(
        "robot-drift", method: "drift", summary: "Drift against the saved baseline",
        scope: .scoped, bvErrorText: true, exitsWithPayloadCode: true,
        request: { options in
            let request = options.fields(
                ["severity", "alert-type", "alert-label", "robot-max-results"])
            return request.isEmpty ? nil : request
        }),
    RobotCommand("robot-baseline", method: "baseline_info", summary: "The saved baseline"),
    // bv's --save-baseline DESCRIPTION: writes .bv/baseline.json and prints
    // bv's prose. bv saves the scoped issues; vbx saves the whole workspace,
    // so the scope is refused rather than ignored.
    RobotCommand(
        "save-baseline", method: "baseline_save",
        summary: "Save the current metrics as the drift baseline", scope: .unported,
        printsMessage: true, printsLoadWarnings: true,
        request: { options in ["description": options.baselineDescription ?? ""] }),

    // Labels
    RobotCommand(
        "robot-label-health", method: "label_health", summary: "Per-label health",
        scope: .scoped,
        request: { options in
            let request = options.fields(["robot-max-results"])
            return request.isEmpty ? nil : request
        }),
    RobotCommand(
        "robot-label-flow", method: "label_flow", summary: "Cross-label flow", scope: .scoped),
    RobotCommand(
        "robot-label-attention", method: "label_attention", summary: "Attention ranking",
        scope: .scoped),

    // Graph
    RobotCommand(
        "robot-graph", method: "graph_export", summary: "Graph export",
        scope: .scoped,
        request: { options in
            let request = options.fields(["graph-format", "graph-root", "graph-depth", "robot-not-ready-labels"])
            return request.isEmpty ? nil : request
        }),
    RobotCommand(
        "robot-blocker-chain", method: "blocker_chain", summary: "Full blocker chain",
        scope: .scoped, bvErrorText: true,
        request: { options in
            var request = options.fields(["robot-not-ready-labels"])
            request["id"] = try options.require("id", for: "robot-blocker-chain")
            return request
        }),
    // bv takes the ids and the edges as the flag's value; vbx-cli takes
    // them through --id, as for the blocker chain.
    RobotCommand(
        "robot-whatif", method: "what_if",
        summary: "What completing one bead, or several jointly (--id a,b), unblocks",
        scope: .scoped, bvErrorText: true,
        request: { options in
            var request = options.fields(["robot-not-ready-labels"])
            request["ids"] = try options.require("id", for: "robot-whatif", allowEmpty: true)
            return request
        }),
    RobotCommand(
        "robot-check-dep", method: "check_dep",
        summary: "Check blocking edges (--id from:to,remove:from:to) for cycles and readiness",
        scope: .scoped, bvErrorText: true,
        request: { options in
            ["edges": try options.require("id", for: "robot-check-dep", allowEmpty: true)]
        }),
    RobotCommand(
        "robot-unblocks", method: "unblocks", summary: "What closing a bead unblocks",
        request: { options in ["id": try options.require("id", for: "robot-unblocks")] }),

    // Search
    RobotCommand(
        "robot-search", method: "search", summary: "Search (text or hybrid)",
        scope: .scoped,
        request: { options in
            // ModifierRules refuses --robot-search without a query.
            var request = options.fields(["search-mode", "search-preset", "search-limit", "robot-not-ready-labels"])
            request["query"] = options.query ?? ""
            if let value = options.searchMinScore { request["min_score"] = value }
            return request
        }),
    RobotCommand(
        "robot-search-presets", method: "search_presets", summary: "Available weight presets"),

    // History and correlation: bv's handlers over bv's correlator, whose git
    // calls the engine answers from the object store (ADR-027). Each report
    // is built from the scope's beads, as bv builds it from its scoped
    // issues. bv takes the bead, path or files as the flag's value; vbx-cli
    // takes --id, --file and --files, as for every other command.
    RobotCommand(
        "robot-history", method: "history", summary: "Bead-to-commit correlation",
        scope: .scoped,
        request: { options in
            options.fields(["history-limit", "id", "history-since", "min-confidence"])
        }),
    RobotCommand(
        "robot-causality", method: "causality", summary: "One bead's causal chain",
        scope: .scoped, bvErrorText: true,
        request: { options in
            var request = options.fields(["history-limit", "history-since", "robot-not-ready-labels"])
            request["id"] = try options.require("id", for: "robot-causality")
            return request
        }),
    RobotCommand(
        "robot-related", method: "related", summary: "Related work",
        scope: .scoped, bvErrorText: true,
        request: { options in
            var request = options.fields([
                "related-min-relevance", "related-max-results", "related-include-closed", "history-limit",
                "robot-not-ready-labels",
            ])
            request["id"] = try options.require("id", for: "robot-related")
            return request
        }),
    // bv takes the bead as the flag's value; vbx-cli takes --id. cass is a
    // subprocess, so the session is opened with the cass option, which only
    // vbx-cli sets (ADR-020).
    RobotCommand(
        "robot-cass", method: "cass", summary: "Coding-agent (cass) sessions correlated to a bead (--id)",
        scope: .scoped, bvErrorText: true,
        request: { options in
            var request = options.fields(["robot-max-results"])
            request["id"] = try options.require("id", for: "robot-cass", allowEmpty: true)
            return request
        }),
    RobotCommand(
        "robot-impact-network", method: "impact_network", summary: "Bead impact network",
        scope: .scoped, bvErrorText: true,
        request: { options in
            options.fields(["id", "network-depth", "history-limit", "robot-not-ready-labels"])
        }),
    RobotCommand(
        "robot-orphans", method: "orphans", summary: "Commits no bead accounts for",
        scope: .scoped,
        request: { options in
            options.fields(["orphans-min-score", "history-limit"])
        }),
    // bv takes the commit SHA or revision as the flag's value; vbx-cli takes
    // it through --id, as for the bead commands.
    RobotCommand(
        "robot-commit", method: "commit",
        summary: "Beads a commit is linked to (--id SHA|REV), with reject and ignore commands",
        scope: .scoped, bvErrorText: true,
        request: { options in
            var request = options.fields([
                "history-limit", "history-since", "min-confidence", "robot-min-confidence",
                "robot-max-results", "robot-not-ready-labels",
            ])
            request["ref"] = try options.require("id", for: "robot-commit", allowEmpty: true)
            return request
        }),
    RobotCommand(
        "robot-file-beads", method: "file_beads", summary: "Beads that touched a file",
        scope: .scoped,
        request: { options in
            _ = try options.require("file", for: "robot-file-beads", allowEmpty: true)
            return options.fields(["file", "file-beads-limit", "history-limit", "robot-not-ready-labels"])
        }),
    RobotCommand(
        "robot-file-hotspots", method: "file_hotspots", summary: "Most-touched files",
        scope: .scoped,
        request: { options in
            options.fields(["hotspots-limit", "history-limit"])
        }),
    RobotCommand(
        "robot-file-relations", method: "file_relations", summary: "Co-change partners",
        scope: .scoped,
        request: { options in
            _ = try options.require("file", for: "robot-file-relations", allowEmpty: true)
            return options.fields(["file", "relations-threshold", "relations-limit", "history-limit"])
        }),
    RobotCommand(
        "robot-impact", method: "file_impact", summary: "Risk of changing files",
        scope: .scoped,
        request: { options in
            _ = try options.require("files", for: "robot-impact")
            return options.fields(["files", "history-limit", "robot-not-ready-labels"])
        }),
    // bv loads and scopes issues first, then reports the feedback file alone.
    RobotCommand(
        "robot-correlation-stats", method: "correlation_feedback",
        summary: "Correlation feedback accuracy", scope: .validated),

    // Why a commit is linked to a bead, and the verdicts that feed
    // --robot-correlation-stats: confirm, reject and ignore (bv 0.27). Each
    // takes SHA:ID as its value, as bv's flag does; the verdicts write the
    // workspace's correlation feedback file. --label and --recipe scope bv's
    // lookup, which vbx does not port, so they are refused.
    RobotCommand(
        "robot-explain-correlation", method: "robot_correlation_explain",
        summary: "Why a commit is linked to a bead", scope: .unported,
        bvErrorText: true, request: correlationRequest),
    RobotCommand(
        "robot-confirm-correlation", method: "robot_correlation_confirm",
        summary: "Confirm a commit-to-bead link is correct", scope: .unported,
        bvErrorText: true, request: correlationRequest),
    RobotCommand(
        "robot-reject-correlation", method: "robot_correlation_reject",
        summary: "Reject an incorrect commit-to-bead link", scope: .unported,
        bvErrorText: true, request: correlationRequest),
    RobotCommand(
        "robot-ignore-correlation", method: "robot_correlation_ignore",
        summary: "Ignore a commit-to-bead link, with no accuracy penalty", scope: .unported,
        bvErrorText: true, request: correlationRequest),

    // Time travel
    RobotCommand("robot-revisions", method: "revisions", summary: "Bead-changing commits"),
    RobotCommand(
        "robot-snapshot", method: "snapshot_at", summary: "Beads as of a revision",
        request: { options in options.asOf.map { ["revision": $0] } }),
    RobotCommand(
        "robot-diff", method: "diff", summary: "Diff against a revision",
        scope: .scoped,
        // ModifierRules refuses --robot-diff without --diff-since.
        request: { options in
            var request = options.fields(["robot-not-ready-labels"])
            request["revision"] = options.diffSince ?? ""
            return request
        }),

    // Sprints
    RobotCommand(
        "robot-sprint-list", method: "sprint_list", summary: "All sprints", scope: .scoped),
    RobotCommand(
        "robot-sprint-show", method: "sprint_show", summary: "One sprint",
        scope: .scoped,
        request: { options in
            var request = options.fields(["robot-not-ready-labels"])
            request["id"] = options.id ?? "current"
            return request
        }),
    RobotCommand(
        "robot-burndown", method: "burndown", summary: "Sprint burndown",
        scope: .scoped,
        request: { options in
            var request = options.fields(["robot-not-ready-labels"])
            request["id"] = options.id ?? "current"
            return request
        }),
    RobotCommand(
        "robot-capacity", method: "capacity", summary: "Capacity simulation",
        scope: .scoped,
        request: { options in
            options.fields(["agents", "capacity-label", "robot-not-ready-labels", "robot-include-inactive"])
        }),
    // bv's --robot-forecast takes the bead id or `all` as its value; here it
    // is --id, as for every other command naming a bead.
    RobotCommand(
        "robot-forecast", method: "forecast", summary: "ETA forecasts, one bead or all",
        scope: .scoped, bvErrorText: true,
        request: { options in
            var request = options.fields([
                "forecast-agents", "forecast-label", "forecast-sprint", "robot-not-ready-labels",
                "robot-include-inactive",
            ])
            request["target"] = try options.require("id", for: "robot-forecast")
            return request
        }),

    // Recipes and workspace
    RobotCommand("robot-recipes", method: "recipes", summary: "Available recipes"),
    RobotCommand(
        "robot-recipe-apply", method: "recipe_apply", summary: "Beads a recipe selects",
        request: { options in
            ["name": try options.require("recipe", for: "robot-recipe-apply", allowEmpty: true)]
        }),
    RobotCommand("robot-repos", method: "repos", summary: "Repositories in the workspace"),
    // bv's self-description, answered before any workspace is read (vbx-vk5k).
    // What it prints is bv's own, captured at the engine's version
    // (scripts/vendor-selfdescribe.py); the topic is --id, as the value of
    // every other command naming a thing.
    RobotCommand(
        "robot-capabilities", method: "describe",
        summary: "bv's command and contract manifest", describesProtocol: true,
        request: { _ in ["what": "capabilities"] }),
    RobotCommand(
        "robot-schema", method: "describe",
        summary: "JSON Schemas of the robot outputs (--schema-command NAME for one)",
        bvErrorText: true, describesProtocol: true,
        request: { options in options.fields(["schema-command"]).merging(["what": "schema"]) { a, _ in a } }),
    RobotCommand(
        "robot-docs", method: "describe",
        summary: "Agent documentation by topic (--id guide|commands|examples|env|exit-codes|all)",
        describesProtocol: true, errorPayloadStatus: 2,
        request: { options in
            ["what": "docs", "topic": try options.require("id", for: "robot-docs")]
        }),
    RobotCommand(
        "robot-help", method: "describe", summary: "bv's agent help text",
        printsMessage: true, describesProtocol: true,
        request: { _ in ["what": "help"] }),
    RobotCommand("robot-info", method: "info", summary: "Resolved source and hash"),
    RobotCommand("robot-issues", method: "issues", summary: "Every bead"),

    // Triage feedback: .beads/feedback.json, which triage, next and priority
    // apply once it holds three verdicts. The accept and ignore flags take the
    // bead id as their value, as bv's do. These write inside the folder's own
    // .beads: bv answers them before workspace discovery and --workspace.
    RobotCommand(
        "feedback-accept", method: "triage_feedback_record",
        summary: "Record that a recommendation was taken", printsMessage: true,
        printsLoadWarnings: true, answersBeforeDiscovery: true,
        request: { options in ["id": options.id ?? "", "action": "accept"] }),
    RobotCommand(
        "feedback-ignore", method: "triage_feedback_record",
        summary: "Record that a recommendation was passed over", printsMessage: true,
        printsLoadWarnings: true, answersBeforeDiscovery: true,
        request: { options in ["id": options.id ?? "", "action": "ignore"] }),
    RobotCommand(
        "feedback-reset", method: "triage_feedback_reset",
        summary: "Clear every verdict and weight adjustment", printsMessage: true,
        answersBeforeDiscovery: true),
    RobotCommand(
        "feedback-show", method: "triage_feedback",
        summary: "The verdicts and adjusted weights", printsMessage: true,
        answersBeforeDiscovery: true),
]

// MARK: - Report export

/// bv's report flags. `--export` and `--export-md` are not robot commands —
/// they write a file and print progress, as bv's do — so they are a mode of
/// their own rather than an entry in `robotCommands`.
/// bv's AGENTS.md editing, which edits a file rather than reporting: the five
/// actions, listed so the parity check can tell what vbx-cli implements.
let agentsFlags = ["agents-add", "agents-update", "agents-remove", "agents-check", "agents-reset"]

let exportFlags = [
    "export", "export-md", "priority-brief", "agent-brief", "export-graph", "export-pages", "emit-script",
]

/// bv's `parseSearchMinScore`: an empty value is no threshold; anything else
/// must be a finite number from -1 to 1, or the invocation is wrong (exit 2)
/// with bv's message word for word.
func parseSearchMinScore(_ raw: String) throws -> Double? {
    if raw.isEmpty { return nil }
    guard let score = Double(raw), score.isFinite, score >= -1, score <= 1 else {
        throw UsageError(
            message: "invalid --search-min-score \"\(raw)\" (expected a finite number from -1 to 1)")
    }
    return score
}

/// The engine request for an export. Only the modifiers that were given are
/// sent, so a recipe's `export:` defaults apply to the rest — bv's
/// `ReportOverrides`. `--export-md` forces Markdown unless `--export-format`
/// names a format, as in bv v0.27.0.
func exportRequest(_ options: Options, path: String) -> [String: Any] {
    var request = options.fields([
        "export-format", "export-include-graph", "export-template", "trust-hooks", "hook-env",
    ])
    // bv v0.29.0's "Changes since" summary (vbx-axvt). Not through `fields`:
    // the flag declares no request key, since --robot-diff sends it as
    // `revision`.
    if let value = options.diffSince, !value.isEmpty { request["diff_since"] = value }
    request["path"] = path
    // bv's older flag forces Markdown only when no format was named.
    if options.exportMarkdownPath != nil, request["format"] == nil { request["format"] = "markdown" }
    if let value = options.recipe { request["recipe"] = value }
    if let value = options.label, !value.isEmpty { request["label"] = value }
    // bv v0.30.0's --graph-root scopes the report to the root's descendants.
    if let value = options.graphRoot, !value.isEmpty { request["graph_root"] = value }
    request.merge(options.fields(["repo"])) { _, repo in repo }
    return request
}

/// Runs `--export` / `--export-md`: renders the report, writes it, and prints
/// bv's two progress lines. Failures print the engine's message bare on
/// stderr, which is bv's own text for the same failure.
///
/// bv's order is kept: the pre-export hooks (and their trust check) run
/// before the "Exporting" line, the post-export hooks after it, and a hook
/// failure is a stderr line and exit 1 with no "Done!".
func runExport(_ options: Options, path: String, engine: BeadsEngine) async -> Int32 {
    struct Reply: Decodable {
        let issueCount: Int
        let labelMatches: Int?
        let hookPreOutput: String?
        let hookPostOutput: String?
        let hookError: String?
        let path: String?
        private enum CodingKeys: String, CodingKey {
            case issueCount = "issue_count"
            case labelMatches = "label_matches"
            case hookPreOutput = "hook_pre_output"
            case hookPostOutput = "hook_post_output"
            case hookError = "hook_error"
            case path
        }
    }
    do {
        let data = try await engine.rawJSON(
            "export_report", request: exportRequest(options, path: path))
        let reply = try JSONDecoder().decode(Reply.self, from: data)
        // Through print, as emit is: a direct write would bypass print's
        // buffer and land out of order on a pipe.
        if let output = reply.hookPreOutput, !output.isEmpty {
            print(output, terminator: "")
        }
        // A pre-export hook that failed wrote nothing: bv stops before its
        // "Exporting" line.
        if let error = reply.hookError, (reply.path ?? "").isEmpty {
            complain(error)
            return 1
        }
        if reply.labelMatches == 0, let label = options.label {
            // bv's warning, word for word: an unknown label exports an empty
            // report rather than failing.
            complain("Warning: No issues found with label \"\(label)\"")
        }
        emit("Exporting \(reply.issueCount) issues to \(path)...")
        if let output = reply.hookPostOutput, !output.isEmpty {
            print(output, terminator: "")
        }
        if let error = reply.hookError {
            complain(error)
            return 1
        }
        emit("Done!")
        return 0
    } catch EngineError.callFailed(_, let message) where isRootNotFound(message) {
        // As the robot commands: bv's scopeLoadedIssues error carries the
        // `Error: ` prefix its handlers' own lack.
        complain("Error: \(message)")
        return 1
    } catch EngineError.callFailed(_, let message) {
        complain(message)
        return 1
    } catch {
        complain("Error exporting: \(error.localizedDescription)")
        return 1
    }
}

/// The engine request for `--priority-brief`: the scope, the triage flags and
/// the hook modifiers, the same flags bv reads there.
func priorityBriefRequest(_ options: Options, path: String) -> [String: Any] {
    var request = options.fields([
        "trust-hooks", "hook-env", "robot-not-ready-labels", "robot-include-inactive",
        "robot-history-timeout-ms", "robot-max-results",
    ])
    if let value = options.diffSince, !value.isEmpty { request["diff_since"] = value }
    request["path"] = path
    if let value = options.recipe { request["recipe"] = value }
    if let value = options.label, !value.isEmpty { request["label"] = value }
    if let value = options.graphRoot, !value.isEmpty { request["graph_root"] = value }
    request.merge(options.fields(["repo"])) { _, repo in repo }
    return request
}

/// Runs `--agent-brief`: writes bv's agent brief bundle into the directory
/// and prints bv's progress — pre-export hooks, "Generating", a line per
/// file, post-export hooks, "Done!". The request is `--priority-brief`'s, the
/// same flags bv reads for both, and `--pages-include-history`, which
/// `--export-pages` reads too: history.json, written unless it is false.
func runAgentBrief(_ options: Options, path: String, engine: BeadsEngine) async -> Int32 {
    struct Reply: Decodable {
        let written: [String]?
        let announced: Bool
        let error: String?
        let hookPreOutput: String?
        let hookPostOutput: String?
        let hookError: String?
        private enum CodingKeys: String, CodingKey {
            case written, announced, error
            case hookPreOutput = "hook_pre_output"
            case hookPostOutput = "hook_post_output"
            case hookError = "hook_error"
        }
    }
    var request = priorityBriefRequest(options, path: "")
    request["path"] = nil
    request["output_dir"] = path
    request.merge(options.fields(["pages-include-history"])) { _, new in new }
    do {
        let data = try await engine.rawJSON("agent_brief", request: request)
        let reply = try JSONDecoder().decode(Reply.self, from: data)
        if let output = reply.hookPreOutput, !output.isEmpty {
            print(output, terminator: "")
        }
        if let error = reply.hookError, !reply.announced {
            complain(error)
            return 1
        }
        if reply.announced {
            emit("Generating agent brief bundle to \(path)/...")
        }
        for line in reply.written ?? [] {
            emit("  → \(line)")
        }
        if let error = reply.error {
            complain(error)
            return 1
        }
        if let output = reply.hookPostOutput, !output.isEmpty {
            print(output, terminator: "")
        }
        if let error = reply.hookError {
            complain(error)
            return 1
        }
        emit("\nDone! Agent brief bundle saved to \(path)/")
        return 0
    } catch EngineError.callFailed(_, let message) {
        complain(isRootNotFound(message) ? "Error: \(message)" : message)
        return 1
    } catch {
        complain("Error generating agent brief: \(error.localizedDescription)")
        return 1
    }
}

/// Runs `--priority-brief`: writes bv's priority brief and prints its two
/// progress lines, in bv's order — pre-export hooks, "Generating", the write,
/// post-export hooks, "Done!".
func runPriorityBrief(_ options: Options, path: String, engine: BeadsEngine) async -> Int32 {
    struct Reply: Decodable {
        let hookPreOutput: String?
        let hookPostOutput: String?
        let hookError: String?
        let path: String?
        private enum CodingKeys: String, CodingKey {
            case hookPreOutput = "hook_pre_output"
            case hookPostOutput = "hook_post_output"
            case hookError = "hook_error"
            case path
        }
    }
    do {
        let data = try await engine.rawJSON(
            "priority_brief", request: priorityBriefRequest(options, path: path))
        let reply = try JSONDecoder().decode(Reply.self, from: data)
        if let output = reply.hookPreOutput, !output.isEmpty {
            print(output, terminator: "")
        }
        if let error = reply.hookError, (reply.path ?? "").isEmpty {
            complain(error)
            return 1
        }
        emit("Generating priority brief to \(path)...")
        if let output = reply.hookPostOutput, !output.isEmpty {
            print(output, terminator: "")
        }
        if let error = reply.hookError {
            complain(error)
            return 1
        }
        emit("Done! Priority brief saved to \(path)")
        return 0
    } catch EngineError.callFailed(_, let message) where isRootNotFound(message) {
        complain("Error: \(message)")
        return 1
    } catch EngineError.callFailed(_, let message) {
        // bv announces the brief before it computes the diff, renders or
        // writes, so a failure from there follows the line; one before it
        // (the scope, a pre-export hook) does not.
        if ["Error computing diff since", "Error generating priority brief",
            "Error writing priority brief"].contains(where: message.hasPrefix)
        {
            emit("Generating priority brief to \(path)...")
        }
        complain(message)
        return 1
    } catch {
        complain("Error generating priority brief: \(error.localizedDescription)")
        return 1
    }
}

/// The engine request for `--emit-script`: the triage flags and the script's
/// own two. `--robot-max-results` is the limit when `--script-limit` was not
/// given, as in bv.
func emitScriptRequest(_ options: Options) -> [String: Any] {
    var request = options.fields([
        "robot-not-ready-labels", "robot-include-inactive", "robot-history-timeout-ms",
        "script-limit", "script-format",
    ])
    if !options.given.contains("script-limit"),
        case .int(let limit)? = options.values["robot-max-results"], limit > 0
    {
        request["limit"] = limit
    }
    if let value = options.recipe { request["recipe"] = value }
    if let value = options.label, !value.isEmpty { request["label"] = value }
    return request
}

/// Runs `--emit-script`: prints bv's shell script of the top recommendations.
func runEmitScript(_ options: Options, engine: BeadsEngine) async -> Int32 {
    struct Reply: Decodable { let script: String }
    do {
        let data = try await engine.rawJSON("emit_script", request: emitScriptRequest(options))
        let reply = try JSONDecoder().decode(Reply.self, from: data)
        print(reply.script, terminator: "")
        return 0
    } catch EngineError.callFailed(_, let message) {
        complain(message)
        return 1
    } catch {
        complain("Error: \(error.localizedDescription)")
        return 1
    }
}

/// The engine request for `--export-graph`.
func exportGraphRequest(_ options: Options, path: String) -> [String: Any] {
    var request = options.fields([
        "trust-hooks", "hook-env", "robot-not-ready-labels", "robot-include-inactive",
        "history-limit", "graph-preset", "graph-title",
    ])
    request["path"] = path
    if let value = options.diffSince, !value.isEmpty { request["diff_since"] = value }
    if let value = options.recipe { request["recipe"] = value }
    if let value = options.label, !value.isEmpty { request["label"] = value }
    if let value = options.graphRoot, !value.isEmpty { request["graph_root"] = value }
    request.merge(options.fields(["repo"])) { _, repo in repo }
    return request
}

/// Runs `--export-graph`: writes bv's interactive graph or static snapshot and
/// prints its one-line summary, between the export hooks' output.
func runExportGraph(_ options: Options, path: String, engine: BeadsEngine) async -> Int32 {
    struct Reply: Decodable {
        let path: String
        let format: String
        let nodes: Int
        let edges: Int
        let hookPreOutput: String?
        let hookPostOutput: String?
        let hookError: String?
        private enum CodingKeys: String, CodingKey {
            case path, format, nodes, edges
            case hookPreOutput = "hook_pre_output"
            case hookPostOutput = "hook_post_output"
            case hookError = "hook_error"
        }
    }
    do {
        let data = try await engine.rawJSON(
            "export_graph", request: exportGraphRequest(options, path: path))
        let reply = try JSONDecoder().decode(Reply.self, from: data)
        if let output = reply.hookPreOutput, !output.isEmpty { print(output, terminator: "") }
        if let error = reply.hookError, reply.path.isEmpty {
            complain(error)
            return 1
        }
        if let output = reply.hookPostOutput, !output.isEmpty { print(output, terminator: "") }
        if let error = reply.hookError {
            complain(error)
            return 1
        }
        if reply.format == "html" {
            emit("✓ Interactive graph exported to \(reply.path) (\(reply.nodes) nodes, \(reply.edges) edges)")
        } else {
            emit("✓ Graph exported to \(reply.path) (\(reply.nodes) nodes) - tip: use .html for interactive graphs")
        }
        return 0
    } catch EngineError.callFailed(_, let message) where isRootNotFound(message) {
        complain("Error: \(message)")
        return 1
    } catch EngineError.callFailed(_, let message) {
        complain(message)
        return 1
    } catch {
        complain("Error exporting graph: \(error.localizedDescription)")
        return 1
    }
}

/// Runs `--export-pages`: builds the static site bundle the app's Export
/// Static Site wizard builds, into the directory, and says how to look at it.
/// With `--watch-export` it then re-exports whenever a file the workspace was
/// read from changes, until interrupted, as bv does.
func runExportPages(
    _ options: Options, path: String, engine: BeadsEngine, watching watchPaths: [String]
) async -> Int32 {
    let request = exportPagesRequest(options, path: path)
    emit("Exporting static site...")
    guard await exportSite(request, engine: engine) else { return 1 }
    guard options.isSet("watch-export") else {
        emit("")
        emit("✓ Static site exported to: \(path)")
        emit("")
        emit("Or open in browser:")
        emit("  open \(path)/index.html")
        return 0
    }
    // The loop only ends when it is killed, so a line buffered for a pipe or
    // a file would never be written: flush each one, as bv's Printf does.
    setvbuf(stdout, nil, _IOLBF, 0)
    emit("")
    emit("Watch mode enabled. Monitoring for changes...")
    for watched in Set(watchPaths).sorted() { emit("  → Watching: \(watched)") }
    emit("  → Press Ctrl+C to stop")
    var watcher = ExportWatch(paths: watchPaths)
    var changes = 0
    while true {
        try? await Task.sleep(for: .milliseconds(500))
        guard watcher.changed() else { continue }
        changes += 1
        emit("")
        emit("[\(clockTime())] Re-exporting (change #\(changes))...")
        do {
            _ = try await engine.reload()
        } catch {
            complain("  → Reload failed: \(error.localizedDescription)")
            continue
        }
        if await exportSite(request, engine: engine) {
            emit("✓ Export complete [\(clockTime())]")
        }
    }
}

/// The engine's `export_site` request for `--export-pages` and its modifiers.
func exportPagesRequest(_ options: Options, path: String) -> [String: Any] {
    var request: [String: Any] = ["output_dir": path]
    // The scope narrows the bundle to its beads, as bv's does (vbx-3faz).
    if let value = options.recipe { request["recipe"] = value }
    if let value = options.label, !value.isEmpty { request["label"] = value }
    if let value = options.graphRoot, !value.isEmpty { request["graph_root"] = value }
    request.merge(options.fields(["repo"])) { _, repo in repo }
    if let title = options.string("pages-title"), !title.isEmpty { request["title"] = title }
    if let subtitle = options.string("pages-subtitle"), !subtitle.isEmpty { request["subtitle"] = subtitle }
    if let since = options.string("diff-since"), !since.isEmpty { request["diff_since"] = since }
    if case .bool(let include)? = options.values["pages-include-closed"] { request["include_closed"] = include }
    if case .bool(let include)? = options.values["pages-include-history"] { request["include_history"] = include }
    request["include_robot_outputs"] = true
    // bv's --export-pages writes no graph.html; the interactive graph is
    // the app's wizard's option.
    request["interactive_graph"] = false
    return request
}

/// One `export_site` call, its failure reported on stderr.
func exportSite(_ request: [String: Any], engine: BeadsEngine) async -> Bool {
    do {
        _ = try await engine.rawJSON("export_site", request: request)
        return true
    } catch EngineError.callFailed(_, let message) {
        complain("Error: \(message)")
    } catch {
        complain("Error: \(error.localizedDescription)")
    }
    return false
}

/// The wall clock as bv's watch lines print it.
func clockTime() -> String {
    let formatter = DateFormatter()
    formatter.dateFormat = "HH:mm:ss"
    return formatter.string(from: Date())
}

// MARK: - Options

struct Options {
    var command: String?
    /// Every value flag given, by its ``FlagSpec`` name. A flag the table
    /// declares has no field of its own here: a new one is added to the
    /// table and nowhere in this struct (vbx-q983).
    var values: [String: FlagValue] = [:]
    /// Every flag given, by name, so a modifier can be checked against the
    /// command it needs whether or not it carried a value.
    var given: Set<String> = []
    /// bv's --save-baseline value: the baseline's description.
    var baselineDescription: String?
    /// The `--agents-*` actions given (add, update, remove, check, reset), in
    /// order. bv refuses more than one.
    var agentsActions: [String] = []
    /// bv's --search-min-score, parsed once the query is known.
    var searchMinScore: Double?

    func string(_ flag: String) -> String? {
        if case .string(let value)? = values[flag] { return value }
        return nil
    }

    func isSet(_ flag: String) -> Bool {
        if case .bool(true)? = values[flag] { return true }
        return false
    }

    /// Empty without --path: the engine resolves the working directory with
    /// Go's os.Getwd, as bv does, which keeps $PWD's spelling of a symlinked
    /// directory (/var/…). FileManager's currentDirectoryPath is getcwd(),
    /// which resolves it (/private/var/…), so every path bv prints from the
    /// working directory would be spelled differently (vbx-9g1).
    var path: String { string("path") ?? "" }
    var format: String { string("format") ?? "json" }
    var id: String? { string("id") }
    var label: String? { string("label") }
    var recipe: String? { string("recipe") }
    var query: String? { string("search") }
    var workspace: String? { string("workspace") }
    var diffSince: String? { string("diff-since") }
    /// bv's --as-of (and vbx-cli's --revision): the revision `--robot-snapshot`
    /// and the nine history commands read. Not the same slot as `diffSince`:
    /// in bv the two mean different things and can be given together.
    var asOf: String? { string("as-of") }
    var graphRoot: String? { string("graph-root") }
    var exportPath: String? { string("export") }
    var exportMarkdownPath: String? { string("export-md") }
    var priorityBriefPath: String? { string("priority-brief") }
    var agentBriefPath: String? { string("agent-brief") }
    /// bv's `--export-graph`: an empty value is its auto-named HTML file.
    var exportGraphPath: String? {
        guard given.contains("export-graph") else { return nil }
        let value = string("export-graph") ?? ""
        return value.trimmingCharacters(in: .whitespaces).isEmpty ? "html" : value
    }
    var exportPagesPath: String? { string("export-pages") }
    var emitScript: Bool { isSet("emit-script") }
    /// Whether the invocation is one of the file-writing exports (or the
    /// script emission), which are modes of their own rather than entries in
    /// `robotCommands`.
    /// Whether the invocation is bv's AGENTS.md editing: an action, or the
    /// modifiers that default to a check.
    var editsAgentsFile: Bool {
        !agentsActions.isEmpty || given.contains("agents-dry-run") || given.contains("agents-force")
    }
    var exportsAnything: Bool {
        exportPath != nil || exportMarkdownPath != nil || priorityBriefPath != nil || agentBriefPath != nil
            || exportGraphPath != nil || exportPagesPath != nil
    }
    /// The command a modifier is judged against: the robot command, or the
    /// export's name, which is a flag rather than a robot command.
    var effectiveCommand: String? {
        if emitScript { return "emit-script" }
        if let command { return command }
        if priorityBriefPath != nil { return "priority-brief" }
        if agentBriefPath != nil { return "agent-brief" }
        if exportGraphPath != nil { return "export-graph" }
        if exportPagesPath != nil { return "export-pages" }
        return nil
    }
    var searchMinScoreText: String? { string("search-min-score") }
    var noHooks: Bool { isSet("no-hooks") }
    var pretty: Bool { isSet("pretty") }
    var listCommands: Bool { isSet("list-commands") }
    var showHelp: Bool { isSet("help") }
    /// bv's --id-pattern, repeatable.
    var idPatterns: [String] {
        if case .list(let patterns)? = values["id-pattern"] { return patterns }
        return []
    }
    /// The flag, or the environment variable bv falls back to once resolved.
    var notReadyLabels: String? {
        get { string("robot-not-ready-labels") }
        set { values["robot-not-ready-labels"] = newValue.map { .string($0) } }
    }

    /// The engine request fields for the flags named, under their request
    /// keys: only what was given, plus a flag's default where it has one.
    func fields(_ flags: [String]) -> [String: Any] {
        var request: [String: Any] = [:]
        for flag in flags {
            guard let spec = FlagSpecs.spec(named: flag), let key = spec.requestKey,
                let value = values[flag] ?? spec.defaultValue
            else { continue }
            if case .bool(false) = value, spec.kind == .flag { continue }
            request[key] = value.requestValue
        }
        return request
    }

    /// A flag a command cannot run without: `--<command> requires --<flag>`.
    /// Text is refused when empty unless `allowEmpty`.
    func require(_ flag: String, for command: String, allowEmpty: Bool = false) throws -> String {
        switch values[flag] {
        case .string(let value)? where allowEmpty || !value.isEmpty: return value
        case .list(let list)? where !list.isEmpty: return list.joined(separator: ",")
        default: throw UsageError(message: "--\(command) requires --\(flag)")
        }
    }
}

/// Whether a flag a modifier requires, under bv's name, is in effect — bv's
/// `isFlagActive`: a command selected, or a value that is not blank. bv's
/// `--bead-history ID` is `--robot-history --id ID` here, and bv's commands
/// vbx-cli does not have are never active.
func isActive(_ flag: String, _ options: Options) -> Bool {
    func present(_ value: String?) -> Bool {
        !(value ?? "").trimmingCharacters(in: .whitespaces).isEmpty
    }
    switch flag {
    case "export": return present(options.exportPath)
    case "export-md": return present(options.exportMarkdownPath)
    case "priority-brief": return present(options.priorityBriefPath)
    case "agent-brief": return present(options.agentBriefPath)
    case "export-graph": return options.exportGraphPath != nil
    case "export-pages": return present(options.exportPagesPath)
    case "emit-script": return options.emitScript
    case "search": return present(options.query)
    case "diff-since": return options.given.contains("diff-since") && present(options.diffSince)
    case "bead-history": return options.command == "robot-history" && present(options.id)
    default: return options.command == flag
    }
}

/// How `--help` names a flag a modifier requires: vbx-cli's spelling, or nil
/// for a bv command vbx-cli does not have.
func helpSpelling(_ flag: String) -> String? {
    switch flag {
    case "export", "export-md", "priority-brief", "agent-brief", "export-graph", "export-pages", "emit-script",
        "search", "diff-since":
        return "--" + flag
    case "bead-history": return nil  // --robot-history --id, already named
    default: return robotCommands.contains { $0.flag == flag } ? "--" + flag : nil
    }
}

/// Whether `arg` is a flag that takes no value: a switch from the flag table,
/// or a command (`--robot-*` that is not a value flag, the feedback pair and
/// the format shorthands).
func isBooleanFlag(_ arg: String) -> Bool {
    if let spec = FlagSpecs.spec(forArgument: arg) {
        return spec.kind == .flag || spec.kind == .optionalBool
    }
    switch arg {
    case "--json", "--toon", "--feedback-reset", "--feedback-show", "--agents-add",
        "--agents-update", "--agents-remove", "--agents-check", "--agents-reset":
        return true
    case _ where correlationFlags.contains(arg): return false
    default: return arg.hasPrefix("--robot-")
    }
}

func parseArguments() throws -> Options {
    var options = Options()
    let args = Array(CommandLine.arguments.dropFirst())
    var index = 0

    func next(_ flag: String) throws -> String {
        index += 1
        guard index < args.count else {
            throw UsageError(message: "\(flag) requires a value")
        }
        return args[index]
    }

    /// Makes `arg` the invocation's command.
    func select(_ arg: String) throws {
        let name = String(arg.dropFirst(2))
        guard robotCommands.contains(where: { $0.flag == name }) else {
            throw UsageError(message: "unknown command \(arg)")
        }
        if let existing = options.command, existing != name {
            // Two primary commands in one invocation is ambiguous, and
            // silently picking one would produce the wrong payload — or, for
            // a feedback command, write the wrong verdict.
            throw UsageError(message: "--\(existing) and \(arg) cannot be used together")
        }
        options.command = name
    }

    while index < args.count {
        // pflag's `--flag=value` spelling, which bv accepts for every flag.
        var (arg, inline) = FlagSpecs.split(args[index])
        func value(_ flag: String) throws -> String {
            if let inline { return inline }
            return try next(flag)
        }
        // A flag that takes no value accepts `=true`/`=false` as pflag does
        // for a boolean, and `=false` leaves it off, as if it were not given.
        let spec = FlagSpecs.spec(forArgument: arg)
        if let given = inline, isBooleanFlag(arg), spec?.kind != .optionalBool {
            let parsed: Bool
            do { parsed = try FlagSpecs.boolValue(given, flag: arg) } catch let failure as FlagFailure {
                throw UsageError(failure)
            }
            inline = nil
            if !parsed {
                index += 1
                continue
            }
        }
        if arg.hasPrefix("--") { options.given.insert(String(arg.dropFirst(2))) }
        if let spec {
            // Every value flag the table declares: one place reads the value
            // and one place refuses it.
            let name = spec.name
            do {
                switch spec.kind {
                case .flag: options.values[name] = .bool(true)
                case .optionalBool:
                    options.values[name] = inline == nil ? .bool(true) : try spec.parse(inline!)
                case .repeated:
                    var collected: [String] = []
                    if case .list(let earlier)? = options.values[name] { collected = earlier }
                    options.values[name] = .list(collected + [try value(arg)])
                default: options.values[name] = try spec.parse(try value(arg))
                }
            } catch let failure as FlagFailure {
                throw UsageError(failure)
            }
            index += 1
            continue
        }
        switch arg {
        case "--json": options.values["format"] = .string("json")
        case "--toon": options.values["format"] = .string("toon")
        // Modifiers spelled like commands are in the table, so they are
        // matched before the `--robot-` prefix below would take them for one.
        case "--feedback-accept", "--feedback-ignore":
            try select(arg)
            // bv's spelling: the id is the flag's value, not --id.
            let bead = try value(arg)
            guard !bead.isEmpty, !bead.hasPrefix("-") else {
                throw UsageError(message: "\(arg) requires a bead id")
            }
            options.values["id"] = .string(bead)
        case "--feedback-reset", "--feedback-show":
            try select(arg)
        case "--agents-add", "--agents-update", "--agents-remove", "--agents-check", "--agents-reset":
            options.agentsActions.append(String(arg.dropFirst("--agents-".count)))
        case _ where correlationFlags.contains(arg):
            try select(arg)
            // bv's spelling: SHA:ID is the flag's value.
            let link = try value(arg)
            guard !link.isEmpty, !link.hasPrefix("-") else {
                throw UsageError(message: "\(arg) requires SHA:beadID")
            }
            options.values["correlation"] = .string(link)
        case "--save-baseline":
            try select(arg)
            // bv reads an empty value as the flag not given.
            let description = try value(arg)
            guard !description.isEmpty else {
                throw UsageError(message: "--save-baseline requires a description")
            }
            options.baselineDescription = description
        default:
            if arg.hasPrefix("--robot-") {
                try select(arg)
            } else if arg.hasPrefix("-") {
                throw UsageError(message: "unknown flag \(arg)")
            } else {
                throw UsageError(message: "unexpected argument \(arg)")
            }
        }
        index += 1
    }

    // bv checks its modifiers before anything else it validates, and exits 1.
    if let message = ModifierRules.violation(
        given: options.given, isActive: { isActive($0, options) })
    {
        throw UsageError(message: message, status: 1)
    }
    // Then its enum flags' values, with the same status.
    if let message = EnumRules.violation(value: { flag in
        ["graph-format", "script-format"].contains(flag) && options.given.contains(flag)
            ? options.string(flag) : nil
    }) {
        throw UsageError(message: message, status: 1)
    }
    if options.editsAgentsFile {
        // bv's two refusals, in its order: another primary command beside it,
        // then more than one action.
        if options.command != nil || options.exportsAnything || options.emitScript {
            throw UsageError(
                message: "multiple primary robot commands specified: an --agents-* flag cannot be combined with another command",
                status: 1)
        }
        if options.agentsActions.count > 1 {
            throw UsageError(
                message: "specify at most one --agents-* action (--agents-add, --agents-remove, --agents-update, --agents-check, or --agents-reset)",
                status: 1)
        }
    }
    if options.isSet("watch-export"), options.given.contains("as-of") {
        // bv's own check, made before any other.
        throw UsageError(
            message: "--watch-export cannot be combined with --as-of; "
                + "omit --watch-export to export a fixed historical snapshot.",
            status: 1)
    }
    if options.given.contains("workspace"), options.given.contains("path") {
        // --workspace names what to load and --path where to discover it
        // from; together one of them would be silently ignored.
        throw UsageError(message: "--workspace and --path cannot be used together")
    }
    // bv's non-empty check on the exports that name a destination.
    for flag in ["export", "export-md", "export-pages", "priority-brief", "agent-brief"]
    where options.given.contains(flag) && (options.string(flag) ?? "").trimmingCharacters(in: .whitespaces).isEmpty
    {
        throw UsageError(message: "--\(flag) requires a non-empty value", status: 1)
    }
    if options.emitScript {
        // bv runs --emit-script beside --robot-triage and nothing else.
        if let command = options.command, command != "robot-triage" {
            throw UsageError(
                message: "--emit-script cannot be combined with --\(command) (use standalone or with --robot-triage)",
                status: 1)
        }
        for name in ["export", "export-md", "priority-brief", "agent-brief", "export-graph", "export-pages"]
        where options.given.contains(name) {
            throw UsageError(
                message: "--emit-script cannot be combined with --\(name) (use standalone or with --robot-triage)",
                status: 1)
        }
    } else if options.exportsAnything {
        if options.exportPath != nil, options.exportMarkdownPath != nil {
            throw UsageError(message: "--export and --export-md specify conflicting output paths")
        }
        let named = ["export", "export-md", "priority-brief", "agent-brief", "export-graph", "export-pages"]
            .filter { options.given.contains($0) }
        if named.count > 1, !(named.count == 2 && named.contains("export") && named.contains("export-md")) {
            throw UsageError(message: "--\(named[0]) cannot be combined with --\(named[1])", status: 1)
        }
        if let command = options.command {
            throw UsageError(message: "--\(command) cannot be combined with an export")
        }
    }
    // bv honours --as-of and --diff-since on every command; vbx-cli reads
    // --as-of on the snapshot and the history commands, --diff-since on one,
    // and refuses it elsewhere rather than answer for the present.
    if let message = ModifierRules.unhonouredViolation(
        given: options.given, command: options.command,
        exporting: options.exportsAnything || options.emitScript)
    {
        throw UsageError(message: message)
    }
    // bv takes --diff-since beside the script, which does not read it;
    // refuse rather than answer for the present. The site writes it to
    // data/diff.json.
    if options.given.contains("diff-since"), options.emitScript {
        throw UsageError(message: "--diff-since is not supported with --emit-script")
    }
    // Checked only beside a query, as bv checks it: without --search the flag
    // means nothing, and bv ignores it rather than failing.
    if let raw = options.searchMinScoreText, options.query?.isEmpty == false {
        options.searchMinScore = try parseSearchMinScore(raw)
    }
    guard ["json", "toon"].contains(options.format) else {
        throw UsageError(message: "invalid --format \(options.format) (expected json or toon)")
    }
    if let name = options.command,
        robotCommands.first(where: { $0.flag == name })?.scope == .unported
    {
        // bv would answer over the scope; answering over every bead instead
        // would look like a scoped answer and not be one.
        for (flag, value) in [("label", options.label), ("recipe", options.recipe), ("repo", options.string("repo"))] {
            if let value, !value.isEmpty {
                throw UsageError(
                    message: "--\(flag) does not scope --\(name) in vbx-cli yet")
            }
        }
    }
    // The environment applies only where the flag would, so an exported
    // variable never makes another command a usage error.
    if let command = options.effectiveCommand, notReadyCommands.contains(command) {
        options.notReadyLabels = resolvedNotReadyLabels(
            flag: options.notReadyLabels, environment: ProcessInfo.processInfo.environment)
    }
    if let command = options.effectiveCommand, historyTimeoutCommands.contains(command) {
        var flag: Int?
        if case .int(let value)? = options.values["robot-history-timeout-ms"] { flag = value }
        if let value = ModifierRules.resolvedHistoryTimeout(
            flag: flag, environment: ProcessInfo.processInfo.environment)
        {
            options.values["robot-history-timeout-ms"] = .int(value)
        }
    }
    return options
}

// MARK: - Output

let standardError = FileHandle.standardError

/// Diagnostics go to stderr, so stdout stays parseable.
func complain(_ message: String) {
    standardError.write(Data((message + "\n").utf8))
}

func emit(_ text: String) {
    print(text)
}

func prettyPrinted(_ data: Data) -> String {
    guard
        let object = try? JSONSerialization.jsonObject(with: data),
        let encoded = try? JSONSerialization.data(
            withJSONObject: object, options: [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes])
    else { return String(decoding: data, as: UTF8.self) }
    return String(decoding: encoded, as: UTF8.self)
}

/// The commands a scope rule covers, by name without the `robot-` prefix.
func scopeNames(_ rule: ScopeRule) -> String {
    robotCommands.filter { $0.scope == rule }
        .map { $0.flag.hasPrefix("robot-") ? String($0.flag.dropFirst(6)) : $0.flag }
        .joined(separator: ", ")
}

/// Wraps text at word boundaries into lines of at most `width` characters,
/// each starting with `indent`.
func wrapped(_ text: String, indent: String, width: Int = 79) -> [String] {
    var lines: [String] = []
    var line = indent
    for word in text.split(separator: " ") {
        if line.count > indent.count, line.count + 1 + word.count > width {
            lines.append(line)
            line = indent
        }
        line += (line.count > indent.count ? " " : "") + word
    }
    if line.count > indent.count { lines.append(line) }
    return lines
}

func usageText() -> String {
    var lines = [
        "vbx-cli — bv's robot protocol, over the vbx engine",
        "",
        "USAGE:",
        "  vbx-cli --robot-<command> [--path PATH] [--format json|toon] [options]",
        "",
        "COMMANDS:",
    ]
    for command in robotCommands.sorted(by: { $0.flag < $1.flag }) {
        lines.append("  --\(command.flag.padding(toLength: 26, withPad: " ", startingAt: 0))"
            + command.summary)
    }
    // The flags' own lines are the table's, so a flag's help cannot drift from
    // the flag the parser reads.
    lines.append(contentsOf: ["", "COMMON OPTIONS:"])
    lines.append(contentsOf: FlagSpecs.helpLines(
        ["path", "workspace", "format", "pretty", "list-commands"]))
    lines.append(contentsOf: ["", "SCOPE:"])
    lines.append(contentsOf: FlagSpecs.helpLines(["label", "recipe"]))
    // Listed from the table, so the help cannot name a command the table
    // does not scope.
    lines.append(contentsOf: wrapped(
        "Scoped: " + scopeNames(.scoped), indent: "                       "))
    lines.append(contentsOf: wrapped(
        "Refused, not yet scoped: " + scopeNames(.unported),
        indent: "                       "))
    // Each modifier's line comes from its rule, which is what the parser
    // enforces, so the help cannot offer a combination that is refused.
    func modifiers(_ section: ModifierSection) -> [String] {
        ModifierRules.helpLines(section, spelling: helpSpelling)
    }
    lines.append(contentsOf: [
        "",
        "MODIFIERS: each needs a flag it modifies, or the run is refused as bv",
        "refuses it (exit 1).",
        "",
        "REPORTS (bv's --export):",
    ])
    lines.append(contentsOf: FlagSpecs.helpLines([
        "export", "export-md", "priority-brief", "agent-brief", "export-graph", "export-pages", "emit-script",
    ]))
    lines.append(contentsOf: modifiers(.export))
    lines.append(contentsOf: FlagSpecs.helpLines(["no-hooks", "diff-since"]))
    lines.append(contentsOf: ["", "SEARCH (--robot-search):"])
    lines.append(contentsOf: FlagSpecs.helpLines(["search"]))
    lines.append(contentsOf: modifiers(.search))
    lines.append(contentsOf: ["", "SUGGEST (--robot-suggest):"])
    lines.append(contentsOf: modifiers(.suggest))
    lines.append(contentsOf: ["", "GRAPH (--robot-graph):"])
    lines.append(contentsOf: modifiers(.graph))
    lines.append(contentsOf: [
        "",
        "ALERTS (--robot-alerts):",
    ])
    lines.append(contentsOf: modifiers(.alerts))
    lines.append(contentsOf: [
        "",
        "HISTORY (--robot-history and the correlation commands, bv's flags):",
        "  --id ID              The bead: --robot-history --id is bv's --bead-history;",
        "                       for --robot-commit, the commit SHA or revision",
        "  --file PATH / --files A,B",
        "                       The file for --robot-file-beads and",
        "                       --robot-file-relations; the files for --robot-impact",
    ])
    lines.append(contentsOf: FlagSpecs.helpLines(["id-pattern"]))
    lines.append(contentsOf: modifiers(.history))
    lines.append(contentsOf: [
        "",
        "FORECAST (--robot-forecast):",
        "  --id ID|all          One bead's ETA, or every open bead's with a summary",
    ])
    lines.append(contentsOf: modifiers(.forecast))
    lines.append(contentsOf: ["", "CAPACITY (--robot-capacity):"])
    lines.append(contentsOf: modifiers(.capacity))
    lines.append(contentsOf: [
        "",
        "PRIORITY (--robot-priority):",
        "  --robot-min-confidence C / --robot-max-results N",
        "                       Recommendations at or above C, at most N of them",
    ])
    lines.append(contentsOf: modifiers(.priority))
    lines.append(contentsOf: [
        "",
        "DRIFT (--robot-drift, bv's --check-drift --robot-drift):",
        "  Compares the scope against the saved baseline; exits 1 on critical",
        "  drift and 2 on a warning, as bv does",
        "  --save-baseline DESC Save the current metrics as that baseline",
        "                       (.bv/baseline.json, in bv's format)",
        "",
        "TRIAGE AND --robot-next:",
    ])
    lines.append(contentsOf: modifiers(.triage))
    lines.append(contentsOf: [
        "",
        "AGENTS.md (edits the file found from here up; vbx-cli only, the app never does):",
        "  --agents-add / --agents-update / --agents-remove / --agents-check / --agents-reset",
        "                       Add, update or remove bv's beads workflow blurb in",
        "                       AGENTS.md (or CLAUDE.md); check is the default",
    ])
    lines.append(contentsOf: FlagSpecs.helpLines(["agents-dry-run", "agents-force"]))
    lines.append(contentsOf: [
        "",
        "TRIAGE FEEDBACK (writes .beads/feedback.json, as bv does):",
        "  --feedback-accept ID / --feedback-ignore ID",
        "                       Record a verdict on a recommendation; the weights",
        "                       apply to triage once three verdicts exist",
        "  --feedback-show      The verdicts and adjusted weights",
        "  --feedback-reset     Clear them",
        "",
        "EXIT CODES:",
        "  0  Success",
        "  1  Error, or a modifier without the flag it modifies (as in bv)",
        "  2  Invalid arguments",
    ])
    return lines.joined(separator: "\n")
}

/// Runs a command that prints bv's text: the engine's `message` on stdout, or
/// the engine's error — itself bv's stderr line — on stderr, exit 1.
func printMessage(
    of command: RobotCommand, request: [String: Any]?, engine: BeadsEngine
) async -> Int32 {
    struct Reply: Decodable { let message: String }
    do {
        let data = try await engine.rawJSON(command.method, request: request)
        emit(try JSONDecoder().decode(Reply.self, from: data).message)
        return 0
    } catch EngineError.callFailed(_, let message) {
        complain(message)
        return 1
    } catch {
        complain("Error handling --\(command.flag): \(error.localizedDescription)")
        return 1
    }
}

/// Calls the command's engine method and prints its payload, as the engine
/// wrote it, returning the process's exit status.
func printPayload(
    of command: RobotCommand, request: [String: Any]?, options: Options, engine: BeadsEngine
) async -> Int32 {
    do {
        let data = try await engine.rawJSON(command.method, request: request)
        var status = command.exitsWithPayloadCode ? payloadExitCode(data) : 0
        if let failure = command.errorPayloadStatus, payloadHasError(data) { status = failure }

        // The payload goes out as the engine wrote it — to stdout, or to the
        // TOON encoder — never through a Swift dictionary, whose key order is
        // seeded per process (vbx-kp8c). Only --pretty reformats it.
        if options.format == "toon" {
            emit(try await engine.toon(data, outputFormat: "toon"))
            return status
        }

        emit(options.pretty ? prettyPrinted(data) : String(decoding: data, as: UTF8.self))
        return status
    } catch EngineError.callFailed(_, let message) where isRootNotFound(message) {
        // bv v0.30.0's scopeLoadedIssues reports a --graph-root outside the
        // scope with the `Error: ` prefix its handlers' own errors lack.
        complain("Error: \(message)")
        return 1
    } catch EngineError.callFailed(_, let message) where command.bvErrorText {
        complain(message)
        return 1
    } catch {
        complain("Error handling --\(command.flag): \(error.localizedDescription)")
        return 1
    }
}

/// The `exit_code` a payload carries — drift's verdict — or 0 when it has
/// none.
func payloadExitCode(_ data: Data) -> Int32 {
    struct Verdict: Decodable {
        let exitCode: Int32?
        private enum CodingKeys: String, CodingKey { case exitCode = "exit_code" }
    }
    return (try? JSONDecoder().decode(Verdict.self, from: data))?.exitCode ?? 0
}

/// Whether a payload carries a top-level `error`, which bv's --robot-docs
/// sets for an unknown topic.
func payloadHasError(_ data: Data) -> Bool {
    struct Failure: Decodable { let error: String? }
    return (try? JSONDecoder().decode(Failure.self, from: data))?.error != nil
}

/// bv's `env.Robot.Bool()`: `BV_ROBOT` set to 1, true, yes or on, in any case
/// and with surrounding space, forces robot mode on every command.
func robotModeForced(_ environment: [String: String]) -> Bool {
    let value = (environment["BV_ROBOT"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        .lowercased()
    return ["1", "true", "yes", "on"].contains(value)
}

/// Prints the loader's warnings as bv does when it loads issues outside robot
/// mode: each line on stderr, before anything the command prints itself
/// (vbx-1l6). The lines are the engine's — bv's text for the same load — so
/// all this decides is *whether*: the one place vbx-cli prints them, for every
/// command bv answers that way. Those are `--export`, `--export-md` and each
/// command whose ``RobotCommand/printsLoadWarnings`` is set. Call it after
/// `--recipe` resolves, because bv resolves it before loading: a recipe that
/// fails stops bv before there is anything to warn about.
func printLoadWarnings(
    _ info: WorkspaceInfo,
    environment: [String: String] = ProcessInfo.processInfo.environment
) {
    guard !robotModeForced(environment) else { return }
    for line in info.loadStderr { complain(line) }
}

/// Resolves `--recipe` before anything runs, as bv does, and refuses one that
/// names no recipe or no loadable file with bv's stderr: the error, the
/// loader's warnings, and — for an unknown name — the recipes it could have
/// named. Returns false when the run must stop (exit 1).
func recipeResolves(_ argument: String, engine: BeadsEngine) async -> Bool {
    struct Summary: Decodable {
        let name: String
        let description: String?
    }
    struct Resolution: Decodable {
        let error: String?
        let warnings: [String]?
        let available: [Summary]?
    }
    do {
        let data = try await engine.rawJSON("recipe_resolve", request: ["name": argument])
        let resolution = try JSONDecoder().decode(Resolution.self, from: data)
        guard let error = resolution.error else { return true }
        complain("Error: \(error)")
        for warning in resolution.warnings ?? [] { complain("Warning: \(warning)") }
        if let available = resolution.available {
            complain("\nAvailable recipes:")
            for recipe in available {
                let name = recipe.name.padding(
                    toLength: max(15, recipe.name.count), withPad: " ", startingAt: 0)
                complain("  \(name) \(recipe.description ?? "")")
            }
            complain(
                "\nA path ending in .yaml or .yml loads one recipe file, e.g. --recipe .beads/recipes/sprint.yaml"
            )
        }
        return false
    } catch {
        complain("Error: \(error.localizedDescription)")
        return false
    }
}

/// bv's line for an `--id-pattern` that does not compile — `Invalid
/// --id-pattern "(": error parsing regexp: …` — which it prints to stderr
/// before exiting 2, ahead of any load. The engine refuses the open with that
/// text; nil for every other failure.
func idPatternError(_ error: Error) -> String? {
    if case EngineError.openFailed(let message) = error,
        message.hasPrefix("Invalid --id-pattern ")
    {
        return message
    }
    return nil
}

// MARK: - AGENTS.md editing

/// Whether bv would answer an `--agents-*` flag as a document: its robot mode,
/// or a structured format asked for by flag or environment.
func agentsRobotMode(_ options: Options, environment: [String: String]) -> Bool {
    func present(_ name: String) -> Bool {
        !(environment[name] ?? "").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }
    return robotModeForced(environment) || options.values["format"] != nil
        || present("BV_OUTPUT_FORMAT") || present("TOON_DEFAULT_FORMAT")
}

/// Runs `--agents-add`, `-update`, `-remove`, `-check` and `-reset` (bv's
/// AGENTS.md editing). The engine decides and writes; it returns what bv
/// prints, on the stream bv prints it, and the status. When bv would ask first
/// the engine returns the question instead, nothing changed, and the answer
/// comes from stdin here — an engine in a process has no terminal.
func runAgents(_ options: Options) async -> Int32 {
    struct Reply: Decodable {
        let stdout: String
        let stderr: String
        let exitCode: Int32
        let prompt: String?
        private enum CodingKeys: String, CodingKey {
            case stdout, stderr, prompt
            case exitCode = "exit_code"
        }
    }
    let robot = agentsRobotMode(options, environment: ProcessInfo.processInfo.environment)
    let engine = BeadsEngine()
    do {
        try await engine.openDescribing()
    } catch {
        complain("Error: \(error.localizedDescription)")
        return 1
    }
    defer { Task { await engine.close() } }
    var request: [String: Any] = [
        "action": options.agentsActions.first ?? "check",
        "dry_run": options.given.contains("agents-dry-run"),
        "force": options.given.contains("agents-force"),
        "robot": robot,
    ]
    do {
        var reply = try JSONDecoder().decode(
            Reply.self, from: try await engine.rawJSON("agents_action", request: request))
        if let question = reply.prompt {
            print(question, terminator: "")
            fflush(stdout)
            let answer = (readLine() ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            if !answer.isEmpty, answer != "y", answer != "yes" {
                emit("Cancelled.")
                return 0
            }
            request["force"] = true
            reply = try JSONDecoder().decode(
                Reply.self, from: try await engine.rawJSON("agents_action", request: request))
        }
        var out = reply.stdout
        if robot, options.format == "toon", !out.isEmpty {
            out = try await engine.toon(Data(out.utf8), outputFormat: "toon") + "\n"
        }
        print(out, terminator: "")
        fflush(stdout)
        standardError.write(Data(reply.stderr.utf8))
        return reply.exitCode
    } catch {
        complain("Error: \(error.localizedDescription)")
        return 1
    }
}

// MARK: - Main

func run() async -> Int32 {
    let options: Options
    do {
        options = try parseArguments()
    } catch let error as UsageError {
        complain(error.line)
        complain("Run vbx-cli --help for the command list.")
        return error.status
    } catch {
        complain("Error: \(error)")
        return 2
    }

    if options.showHelp {
        emit(usageText())
        return 0
    }

    if options.listCommands {
        // Machine-readable, so a parity harness can enumerate coverage rather
        // than hardcoding a list that silently goes stale.
        let entries = robotCommands.map {
            ["flag": $0.flag, "method": $0.method, "summary": $0.summary]
        }
        let payload: [String: Any] = [
            "commands": entries, "formats": ["json", "toon"], "exports": exportFlags,
            "agents": agentsFlags,
        ]
        guard let data = try? JSONSerialization.data(withJSONObject: payload, options: [.sortedKeys])
        else { return 1 }
        emit(String(decoding: data, as: UTF8.self))
        return 0
    }

    if options.editsAgentsFile {
        return await runAgents(options)
    }

    if let path = options.exportPath ?? options.exportMarkdownPath ?? options.priorityBriefPath
        ?? options.agentBriefPath
        ?? options.exportGraphPath ?? options.exportPagesPath ?? (options.emitScript ? "" : nil)
    {
        let engine = BeadsEngine()
        let info: WorkspaceInfo
        do {
            // Live tracker actions, as for the robot commands: a report's
            // per-bead claim commands come from the same binding (ADR-020).
            // Export hooks are repository-configured commands, run as bv runs
            // them; the CLI is never sandboxed, and the app never asks.
            info = try await engine.open(
                path: options.path, liveTrackerActions: true, exportHooks: !options.noHooks,
                workspace: options.workspace, idPatterns: options.idPatterns)
        } catch {
            if let message = idPatternError(error) {
                complain(message)
                return 2
            }
            complain("Error: \(error.localizedDescription)")
            return 1
        }
        defer { Task { await engine.close() } }
        if let recipe = options.recipe, !(await recipeResolves(recipe, engine: engine)) {
            return 1
        }
        printLoadWarnings(info)
        if options.emitScript {
            return await runEmitScript(options, engine: engine)
        }
        if options.priorityBriefPath != nil {
            return await runPriorityBrief(options, path: path, engine: engine)
        }
        if options.agentBriefPath != nil {
            return await runAgentBrief(options, path: path, engine: engine)
        }
        if options.exportGraphPath != nil {
            return await runExportGraph(options, path: path, engine: engine)
        }
        if options.exportPagesPath != nil {
            return await runExportPages(options, path: path, engine: engine, watching: info.watchPaths)
        }
        return await runExport(options, path: path, engine: engine)
    }

    guard let name = options.command,
        let command = robotCommands.first(where: { $0.flag == name })
    else {
        complain("Error: no command given.")
        complain(usageText())
        return 2
    }

    let request: [String: Any]?
    do {
        request = try command.payload(options)
    } catch let error as UsageError {
        complain(error.line)
        return error.status
    } catch {
        complain("Error: \(error)")
        return 2
    }

    let engine = BeadsEngine()
    if command.describesProtocol {
        do {
            try await engine.openDescribing()
        } catch {
            complain("Error: \(error.localizedDescription)")
            return 1
        }
        defer { Task { await engine.close() } }
        if command.printsMessage {
            return await printMessage(of: command, request: request, engine: engine)
        }
        return await printPayload(of: command, request: request, options: options, engine: engine)
    }

    let info: WorkspaceInfo
    do {
        // The CLI is never sandboxed, so it alone may ask `br` what it
        // supports — which is what puts claim commands in triage and
        // --robot-next (ADR-020). The app leaves this off. Feedback is read
        // as bv reads it, from the working directory's `.beads` whichever
        // graph is loaded (vbx-15s); the app reads a workspace's root.
        info = try await engine.open(
            path: options.path, liveTrackerActions: true, workspace: options.workspace,
            feedbackCommand: command.answersBeforeDiscovery,
            idPatterns: options.idPatterns, cass: true)
    } catch {
        if let message = idPatternError(error) {
            complain(message)
            return 2
        }
        complain("Error: \(error.localizedDescription)")
        return 1
    }
    defer { Task { await engine.close() } }

    // bv resolves --recipe before it loads issues, so a recipe that does not
    // resolve fails the command whatever it is; here, every command that
    // reads the recipe.
    if command.resolvesRecipe || command.flag == "robot-recipe-apply", let recipe = options.recipe,
        !(await recipeResolves(recipe, engine: engine))
    {
        return 1
    }

    if command.printsLoadWarnings {
        printLoadWarnings(info)
    }

    if command.waitsForPhase2 {
        // Metrics that have not been computed would be reported as absent,
        // which is correct but useless for a command whose whole answer is a
        // ranking derived from them.
        _ = try? await engine.rawJSON("wait_phase2")
    }

    if command.printsMessage {
        return await printMessage(of: command, request: request, engine: engine)
    }

    return await printPayload(of: command, request: request, options: options, engine: engine)
}

exit(await run())
