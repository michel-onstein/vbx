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
//     not parse (``intValue``, ``doubleValue``).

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

    init(
        _ flag: String, method: String, summary: String, waitsForPhase2: Bool = false,
        scope: ScopeRule = .ignored, printsMessage: Bool = false, bvErrorText: Bool = false,
        printsLoadWarnings: Bool = false, answersBeforeDiscovery: Bool = false,
        exitsWithPayloadCode: Bool = false,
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
    }

    /// True when a `--recipe` must resolve before the command runs: bv
    /// resolves it before loading issues, so it fails every command that
    /// loads them.
    var resolvesRecipe: Bool { scope == .scoped || scope == .validated }

    /// The engine request: the command's own, plus the scope.
    func payload(_ options: Options) throws -> [String: Any]? {
        var payload = try request(options)
        guard scope == .scoped else { return payload }
        var scope: [String: Any] = [:]
        if let label = options.label, !label.isEmpty { scope["label"] = label }
        if let recipe = options.recipe, !recipe.isEmpty { scope["recipe"] = recipe }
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
    /// cobra's own flag-parse line carries no "Error: " (``intValue``); the
    /// rest of bv's refusals do.
    var bare = false

    /// What reaches stderr.
    var line: String { bare ? message : "Error: \(message)" }
}

/// bv's --history-limit, which only the history and causality commands take.
func historyRequest(_ options: Options) -> [String: Any] {
    var request: [String: Any] = [:]
    if let value = options.historyLimit { request["history_limit"] = value }
    return request
}

/// bv's --related-min-relevance: an int percent 0-100, or — when the value
/// holds a "." — a fraction 0.0-1.0, rounded to the nearest percent.
func parsePercentOrFraction(_ raw: String, flag: String) throws -> Int {
    let value = raw.trimmingCharacters(in: .whitespaces)
    if value.contains(".") {
        guard let fraction = Double(value) else {
            throw UsageError(message:
                "--\(flag): \"\(value)\" is not a number (expected int 0-100 percent OR float 0.0-1.0 fraction)")
        }
        guard fraction >= 0, fraction <= 1 else {
            throw UsageError(message:
                "--\(flag): float \(fraction) out of range (expected 0.0-1.0 fraction; for percent use int 0-100)")
        }
        return Int(fraction * 100 + 0.5)
    }
    guard let percent = Int(value) else {
        throw UsageError(message:
            "--\(flag): \"\(value)\" is not an integer (expected int 0-100 percent OR float 0.0-1.0 fraction)")
    }
    guard percent >= 0, percent <= 100 else {
        throw UsageError(message:
            "--\(flag): int \(percent) out of range (expected 0-100 percent; for fraction use float 0.0-1.0)")
    }
    return percent
}

/// An integer flag's value, refused when it is not one. bv's flags are pflag
/// `Int`s, so its parse failure is cobra's: the line below, on stderr, and
/// **exit 1** — not the 2 of an argument vbx-cli itself rejects (`ModifierRules`
/// is 1 for the same reason). The text is Go's `strconv.ParseInt` error.
func intValue(_ raw: String, flag: String) throws -> Int {
    guard let value = Int(raw) else {
        let digits = raw.drop { $0 == "-" || $0 == "+" }
        let overflow = !digits.isEmpty && digits.allSatisfy(\.isASCII) && digits.allSatisfy(\.isNumber)
        throw UsageError(message: flagParseMessage(
            raw, flag: flag, call: "ParseInt", reason: overflow ? "value out of range" : "invalid syntax"),
            status: 1, bare: true)
    }
    return value
}

/// A float flag's value (pflag `Float64`), refused as `intValue` refuses an
/// integer. Go's `ParseFloat` takes `inf` and `nan` and Swift's `Double` does
/// too, so the two accept the same spellings.
func doubleValue(_ raw: String, flag: String) throws -> Double {
    guard let value = Double(raw) else {
        throw UsageError(message: flagParseMessage(
            raw, flag: flag, call: "ParseFloat", reason: "invalid syntax"), status: 1, bare: true)
    }
    return value
}

/// cobra's line for a flag value pflag could not parse.
private func flagParseMessage(_ raw: String, flag: String, call: String, reason: String) -> String {
    "invalid argument \"\(raw)\" for \"\(flag)\" flag: strconv.\(call): parsing \"\(raw)\": \(reason)"
}

func requireID(_ options: Options, for flag: String) throws -> String {
    guard let id = options.id, !id.isEmpty else {
        throw UsageError(message: "--\(flag) requires --id")
    }
    return id
}

/// The commands bv lets `--robot-not-ready-labels` modify, from its modifier
/// rule: where the flag applies is where its environment variable does.
let notReadyCommands = Set(ModifierRules.rule("robot-not-ready-labels")?.requires ?? [])

/// Triage's and --robot-next's request. bv's opt-in not-ready label-class: the
/// flag when it is set, else `BV_ROBOT_NOT_READY_LABELS`, passed as written —
/// the engine splits and trims it, as bv's `resolveNotReadyLabels` does. And
/// bv's --graph-root, which ranks only the subgraph below the bead.
func triageRequest(_ options: Options) -> [String: Any]? {
    var request: [String: Any] = [:]
    if let value = options.notReadyLabels { request["not_ready_labels"] = value }
    if let value = options.graphRoot, !value.isEmpty { request["graph_root"] = value }
    return request.isEmpty ? nil : request
}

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

/// The commands that read git history through the correlator. bv 0.26 passes
/// `--as-of` to each as the revision it walks from; vbx-cli does not, and
/// refuses the flag rather than answer for the present.
let correlationCommands: Set<String> = [
    "robot-history", "robot-causality", "robot-related", "robot-impact-network",
    "robot-orphans", "robot-file-beads", "robot-file-hotspots", "robot-file-relations",
    "robot-impact",
]

let robotCommands: [RobotCommand] = [
    // Triage and planning
    RobotCommand(
        "robot-triage", method: "triage", summary: "Ranked recommendations",
        waitsForPhase2: true, scope: .scoped, request: triageRequest),
    RobotCommand(
        "robot-next", method: "next", summary: "The single claim-safe next bead",
        waitsForPhase2: true, scope: .scoped, request: triageRequest),
    RobotCommand(
        "robot-plan", method: "plan", summary: "Parallel execution tracks",
        scope: .scoped),
    RobotCommand(
        "robot-priority", method: "priority", summary: "Priority misalignment",
        waitsForPhase2: true, scope: .scoped,
        request: { options in
            var request: [String: Any] = [:]
            if let value = options.robotMinConfidence { request["min_confidence"] = value }
            if let value = options.maxResults { request["max_results"] = value }
            if let value = options.byLabel { request["by_label"] = value }
            if let value = options.byAssignee { request["by_assignee"] = value }
            return request.isEmpty ? nil : request
        }),
    RobotCommand(
        "robot-insights", method: "insights", summary: "Deep graph metrics",
        waitsForPhase2: true, scope: .scoped),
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
            var request: [String: Any] = [:]
            if let value = options.suggestType { request["type"] = value }
            if let value = options.suggestConfidence { request["min_confidence"] = value }
            if let value = options.suggestBead { request["bead"] = value }
            return request.isEmpty ? nil : request
        }),
    RobotCommand(
        "robot-alerts", method: "alerts", summary: "Drift and health alerts",
        scope: .scoped,
        request: { options in
            var request: [String: Any] = [:]
            if let value = options.severity { request["severity"] = value }
            if let value = options.alertType { request["type"] = value }
            if let value = options.alertLabel { request["alert_label"] = value }
            return request.isEmpty ? nil : request
        }),
    // bv's --check-drift --robot-drift: no envelope, and the process exits
    // with the verdict's code — 1 critical, 2 warning — as bv's does.
    RobotCommand(
        "robot-drift", method: "drift", summary: "Drift against the saved baseline",
        scope: .scoped, bvErrorText: true, exitsWithPayloadCode: true),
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
        scope: .scoped),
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
            var request: [String: Any] = [:]
            if let value = options.graphFormat { request["format"] = value }
            if let value = options.graphRoot { request["root"] = value }
            if let value = options.graphDepth { request["depth"] = value }
            return request.isEmpty ? nil : request
        }),
    RobotCommand(
        "robot-blocker-chain", method: "blocker_chain", summary: "Full blocker chain",
        scope: .scoped, bvErrorText: true,
        request: { options in ["id": try requireID(options, for: "robot-blocker-chain")] }),
    RobotCommand(
        "robot-unblocks", method: "unblocks", summary: "What closing a bead unblocks",
        request: { options in ["id": try requireID(options, for: "robot-unblocks")] }),

    // Search
    RobotCommand(
        "robot-search", method: "search", summary: "Search (text or hybrid)",
        scope: .scoped,
        request: { options in
            // ModifierRules refuses --robot-search without a query.
            var request: [String: Any] = ["query": options.query ?? ""]
            if let value = options.searchMode { request["mode"] = value }
            if let value = options.searchPreset { request["preset"] = value }
            if let value = options.searchLimit { request["limit"] = value }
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
            var request = historyRequest(options)
            if let value = options.id { request["id"] = value }
            if let value = options.historySince { request["history_since"] = value }
            if let value = options.minConfidence { request["min_confidence"] = value }
            return request
        }),
    RobotCommand(
        "robot-causality", method: "causality", summary: "One bead's causal chain",
        scope: .scoped, bvErrorText: true,
        request: { options in
            var request = historyRequest(options)
            request["id"] = try requireID(options, for: "robot-causality")
            if let value = options.historySince { request["history_since"] = value }
            return request
        }),
    RobotCommand(
        "robot-related", method: "related", summary: "Related work",
        scope: .scoped, bvErrorText: true,
        request: { options in
            var request: [String: Any] = ["id": try requireID(options, for: "robot-related")]
            if let value = options.relatedMinRelevance { request["related_min_relevance"] = value }
            if let value = options.relatedMaxResults { request["related_max_results"] = value }
            if options.relatedIncludeClosed { request["related_include_closed"] = true }
            return request
        }),
    RobotCommand(
        "robot-impact-network", method: "impact_network", summary: "Bead impact network",
        scope: .scoped, bvErrorText: true,
        request: { options in
            var request: [String: Any] = [:]
            if let value = options.id { request["id"] = value }
            if let value = options.networkDepth { request["network_depth"] = value }
            return request
        }),
    RobotCommand(
        "robot-orphans", method: "orphans", summary: "Commits no bead accounts for",
        scope: .scoped,
        request: { options in
            var request: [String: Any] = [:]
            if let value = options.orphansMinScore { request["orphans_min_score"] = value }
            return request
        }),
    RobotCommand(
        "robot-file-beads", method: "file_beads", summary: "Beads that touched a file",
        scope: .scoped,
        request: { options in
            guard let path = options.file else {
                throw UsageError(message: "--robot-file-beads requires --file")
            }
            var request: [String: Any] = ["path": path]
            if let value = options.fileBeadsLimit { request["file_beads_limit"] = value }
            return request
        }),
    RobotCommand(
        "robot-file-hotspots", method: "file_hotspots", summary: "Most-touched files",
        scope: .scoped,
        request: { options in
            var request: [String: Any] = [:]
            if let value = options.hotspotsLimit { request["hotspots_limit"] = value }
            return request
        }),
    RobotCommand(
        "robot-file-relations", method: "file_relations", summary: "Co-change partners",
        scope: .scoped,
        request: { options in
            guard let path = options.file else {
                throw UsageError(message: "--robot-file-relations requires --file")
            }
            var request: [String: Any] = ["path": path]
            if let value = options.relationsThreshold { request["relations_threshold"] = value }
            if let value = options.relationsLimit { request["relations_limit"] = value }
            return request
        }),
    RobotCommand(
        "robot-impact", method: "file_impact", summary: "Risk of changing files",
        scope: .scoped,
        request: { options in
            guard let files = options.files, !files.isEmpty else {
                throw UsageError(message: "--robot-impact requires --files")
            }
            return ["files": files]
        }),
    // bv loads and scopes issues first, then reports the feedback file alone.
    RobotCommand(
        "robot-correlation-stats", method: "correlation_feedback",
        summary: "Correlation feedback accuracy", scope: .validated),

    // Time travel
    RobotCommand("robot-revisions", method: "revisions", summary: "Bead-changing commits"),
    RobotCommand(
        "robot-snapshot", method: "snapshot_at", summary: "Beads as of a revision",
        request: { options in options.revision.map { ["revision": $0] } }),
    RobotCommand(
        "robot-diff", method: "diff", summary: "Diff against a revision",
        scope: .scoped,
        // ModifierRules refuses --robot-diff without --diff-since.
        request: { options in ["revision": options.revision ?? ""] }),

    // Sprints
    RobotCommand(
        "robot-sprint-list", method: "sprint_list", summary: "All sprints", scope: .scoped),
    RobotCommand(
        "robot-sprint-show", method: "sprint_show", summary: "One sprint",
        scope: .scoped,
        request: { options in ["id": options.id ?? "current"] }),
    RobotCommand(
        "robot-burndown", method: "burndown", summary: "Sprint burndown",
        scope: .scoped,
        request: { options in ["id": options.id ?? "current"] }),
    RobotCommand(
        "robot-capacity", method: "capacity", summary: "Capacity simulation",
        scope: .scoped,
        request: { options in
            var request: [String: Any] = ["agents": options.agents]
            if let value = options.capacityLabel { request["capacity_label"] = value }
            return request
        }),
    // bv's --robot-forecast takes the bead id or `all` as its value; here it
    // is --id, as for every other command naming a bead.
    RobotCommand(
        "robot-forecast", method: "forecast", summary: "ETA forecasts, one bead or all",
        scope: .scoped, bvErrorText: true,
        request: { options in
            var request: [String: Any] = [
                "target": try requireID(options, for: "robot-forecast"),
                "agents": options.forecastAgents,
            ]
            if let value = options.forecastLabel { request["forecast_label"] = value }
            if let value = options.forecastSprint { request["forecast_sprint"] = value }
            return request
        }),

    // Recipes and workspace
    RobotCommand("robot-recipes", method: "recipes", summary: "Available recipes"),
    RobotCommand(
        "robot-recipe-apply", method: "recipe_apply", summary: "Beads a recipe selects",
        request: { options in
            guard let name = options.recipe else {
                throw UsageError(message: "--robot-recipe-apply requires --recipe")
            }
            return ["name": name]
        }),
    RobotCommand("robot-repos", method: "repos", summary: "Repositories in the workspace"),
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
let exportFlags = ["export", "export-md"]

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

/// Parses a Go `strconv.ParseBool` value, which is what pflag accepts for
/// `--export-include-graph=<value>`.
func parseGoBool(_ value: String) -> Bool? {
    switch value {
    case "1", "t", "T", "TRUE", "true", "True": true
    case "0", "f", "F", "FALSE", "false", "False": false
    default: nil
    }
}

/// The engine request for an export. Only the modifiers that were given are
/// sent, so a recipe's `export:` defaults apply to the rest — bv's
/// `ReportOverrides`. `--export-md` forces Markdown whatever `--export-format`
/// says, as it does in bv.
func exportRequest(_ options: Options, path: String) -> [String: Any] {
    var request: [String: Any] = ["path": path]
    if let value = options.exportFormat { request["format"] = value }
    if let value = options.exportIncludeGraph { request["include_graph"] = value }
    if let value = options.exportTemplate { request["template"] = value }
    if options.exportMarkdownPath != nil { request["format"] = "markdown" }
    if let value = options.recipe { request["recipe"] = value }
    if let value = options.label, !value.isEmpty { request["label"] = value }
    return request
}

/// Runs `--export` / `--export-md`: renders the report, writes it, and prints
/// bv's two progress lines. Failures print the engine's message bare on
/// stderr, which is bv's own text for the same failure.
func runExport(_ options: Options, path: String, engine: BeadsEngine) async -> Int32 {
    struct Reply: Decodable {
        let issueCount: Int
        let labelMatches: Int?
        let hookOutput: String?
        let hookFailed: Bool?
        private enum CodingKeys: String, CodingKey {
            case issueCount = "issue_count"
            case labelMatches = "label_matches"
            case hookOutput = "hook_output"
            case hookFailed = "hook_failed"
        }
    }
    do {
        let data = try await engine.rawJSON(
            "export_report", request: exportRequest(options, path: path))
        let reply = try JSONDecoder().decode(Reply.self, from: data)
        if reply.labelMatches == 0, let label = options.label {
            // bv's warning, word for word: an unknown label exports an empty
            // report rather than failing.
            complain("Warning: No issues found with label \"\(label)\"")
        }
        emit("Exporting \(reply.issueCount) issues to \(path)...")
        // bv's hook lines, the summary and any failure, already formatted by
        // bv's own code in the engine. All of it is stdout, as in bv, and a
        // failed hook is bv's exit 1 with no "Done!".
        // Through print, as emit is: a direct write would bypass print's
        // buffer and land before the "Exporting" line on a pipe.
        if let output = reply.hookOutput, !output.isEmpty {
            print(output, terminator: "")
        }
        if reply.hookFailed == true { return 1 }
        emit("Done!")
        return 0
    } catch EngineError.callFailed(_, let message) {
        complain(message)
        return 1
    } catch {
        complain("Error exporting: \(error.localizedDescription)")
        return 1
    }
}

// MARK: - Options

struct Options {
    var command: String?
    /// Empty without --path: the engine resolves the working directory with
    /// Go's os.Getwd, as bv does, which keeps $PWD's spelling of a symlinked
    /// directory (/var/…). FileManager's currentDirectoryPath is getcwd(),
    /// which resolves it (/private/var/…), so every path bv prints from the
    /// working directory would be spelled differently (vbx-9g1).
    var path = ""
    /// bv's --workspace: a workspace configuration loaded as given, with no
    /// discovery. Without it the path is discovered by bv's precedence, where
    /// a reachable `.beads` wins over a `.bv/workspace.yaml` (ADR-026).
    var workspace: String?
    var format = "json"
    var id: String?
    var file: String?
    var files: [String]?
    var label: String?
    var recipe: String?
    var revision: String?
    var query: String?
    var searchMode: String?
    var searchPreset: String?
    /// bv's --search-min-score, as given; parsed once the query is known.
    var searchMinScoreText: String?
    var searchMinScore: Double?
    var suggestType: String?
    var severity: String?
    var alertType: String?
    var alertLabel: String?
    var capacityLabel: String?
    /// bv's --forecast-label, --forecast-sprint and --forecast-agents: which
    /// beads --robot-forecast estimates, and over how many agents.
    var forecastLabel: String?
    var forecastSprint: String?
    var forecastAgents = 1
    /// bv's --graph-format, --graph-root and --graph-depth: the export's
    /// format and the subgraph it covers. --graph-root also roots triage and
    /// next, as in bv.
    var graphFormat: String?
    var graphRoot: String?
    var graphDepth: Int?
    var agents = 1
    /// bv's --search-limit and --suggest-bead.
    var searchLimit: Int?
    var suggestBead: String?
    /// bv's --robot-max-results and --robot-min-confidence, which priority
    /// reads; --suggest-confidence, suggest's; --min-confidence, history's.
    var maxResults: Int?
    var robotMinConfidence: Double?
    var suggestConfidence: Double?
    var minConfidence: Double?
    /// The history commands' modifiers, under bv's names: --history-limit,
    /// --history-since, --hotspots-limit, --relations-threshold,
    /// --relations-limit, --file-beads-limit, --network-depth,
    /// --related-min-relevance, --related-max-results,
    /// --related-include-closed and --orphans-min-score.
    var historyLimit: Int?
    var historySince: String?
    var hotspotsLimit: Int?
    var relationsThreshold: Double?
    var relationsLimit: Int?
    var fileBeadsLimit: Int?
    var networkDepth: Int?
    var relatedMinRelevance: Int?
    var relatedMaxResults: Int?
    var relatedIncludeClosed = false
    var orphansMinScore: Int?
    /// bv's --id-pattern, repeatable: extra bead-id regexes for the history's
    /// explicit-id strategy and orphan detector. The engine compiles them, so
    /// the syntax and the error text are Go's, as in bv.
    var idPatterns: [String] = []
    var byLabel: String?
    var byAssignee: String?
    var notReadyLabels: String?
    /// bv's --save-baseline value: the baseline's description.
    var baselineDescription: String?
    var exportPath: String?
    var exportMarkdownPath: String?
    var exportFormat: String?
    var exportIncludeGraph: Bool?
    var exportTemplate: String?
    /// bv's --no-hooks: skip `.bv/hooks.yaml` around an export. Accepted, and
    /// meaningless, without one, as in bv.
    var noHooks = false
    /// Every flag given, by name, so a modifier can be checked against the
    /// command it needs whether or not it carried a value.
    var given: Set<String> = []
    var pretty = false
    var listCommands = false
    var showHelp = false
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
    case "search": return present(options.query)
    case "diff-since": return options.given.contains("diff-since") && present(options.revision)
    case "bead-history": return options.command == "robot-history" && present(options.id)
    default: return options.command == flag
    }
}

/// How `--help` names a flag a modifier requires: vbx-cli's spelling, or nil
/// for a bv command vbx-cli does not have.
func helpSpelling(_ flag: String) -> String? {
    switch flag {
    case "export", "export-md", "search", "diff-since": return "--" + flag
    case "bead-history": return nil  // --robot-history --id, already named
    default: return robotCommands.contains { $0.flag == flag } ? "--" + flag : nil
    }
}

/// Whether `arg` is a flag that takes no value: a command, or a switch.
func isBooleanFlag(_ arg: String) -> Bool {
    switch arg {
    case "--export-include-graph", "--no-hooks", "--json", "--toon", "--pretty",
        "--list-commands", "--help", "--related-include-closed", "--feedback-reset",
        "--feedback-show":
        return true
    case "--robot-not-ready-labels", "--robot-by-label", "--robot-by-assignee",
        "--robot-max-results", "--robot-min-confidence":
        return false
    default:
        return arg.hasPrefix("--robot-")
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
        var arg = args[index]
        // pflag's `--flag=value` spelling, which bv accepts for every flag:
        // `--format=toon`, `--path=/repo`, `--export-template=` (an empty
        // template) and `--id-pattern=REGEX` all arrive as one argument.
        var inline: String?
        if arg.hasPrefix("--"), let equals = arg.firstIndex(of: "=") {
            inline = String(arg[arg.index(after: equals)...])
            arg = String(arg[..<equals])
        }
        // A flag that takes no value accepts `=true`/`=false` as pflag does
        // for a boolean, and `=false` leaves it off, as if it were not given.
        if let given = inline, isBooleanFlag(arg), arg != "--export-include-graph" {
            guard let parsed = parseGoBool(given) else {
                throw UsageError(message: "invalid argument \"\(given)\" for \(arg)")
            }
            inline = nil
            if !parsed {
                index += 1
                continue
            }
        }
        func value(_ flag: String) throws -> String {
            if let inline { return inline }
            return try next(flag)
        }
        if arg.hasPrefix("--") { options.given.insert(String(arg.dropFirst(2))) }
        switch arg {
        case "--export": options.exportPath = try value(arg)
        case "--export-md": options.exportMarkdownPath = try value(arg)
        case "--export-format": options.exportFormat = try value(arg)
        case "--export-template": options.exportTemplate = try value(arg)
        case "--export-include-graph":
            if let inline {
                guard let parsed = parseGoBool(inline) else {
                    throw UsageError(
                        message: "invalid argument \"\(inline)\" for --export-include-graph")
                }
                options.exportIncludeGraph = parsed
            } else {
                options.exportIncludeGraph = true
            }
        case "--no-hooks": options.noHooks = true
        case "--path": options.path = try value(arg)
        case "--workspace": options.workspace = try value(arg)
        case "--format", "-f": options.format = try value(arg).lowercased()
        case "--json": options.format = "json"
        case "--toon": options.format = "toon"
        case "--id": options.id = try value(arg)
        case "--file": options.file = try value(arg)
        case "--files":
            options.files = try value(arg).split(separator: ",").map(String.init)
        case "--label": options.label = try value(arg)
        case "--recipe": options.recipe = try value(arg)
        case "--diff-since", "--as-of", "--revision": options.revision = try value(arg)
        case "--search": options.query = try value(arg)
        case "--search-mode": options.searchMode = try value(arg)
        case "--search-preset": options.searchPreset = try value(arg)
        case "--search-min-score": options.searchMinScoreText = try value(arg)
        case "--suggest-type": options.suggestType = try value(arg)
        case "--severity": options.severity = try value(arg)
        case "--alert-type": options.alertType = try value(arg)
        case "--alert-label": options.alertLabel = try value(arg)
        case "--capacity-label": options.capacityLabel = try value(arg)
        case "--forecast-label": options.forecastLabel = try value(arg)
        case "--forecast-sprint": options.forecastSprint = try value(arg)
        case "--forecast-agents": options.forecastAgents = try intValue(try value(arg), flag: arg)
        case "--graph-format": options.graphFormat = try value(arg)
        case "--agents": options.agents = try intValue(try value(arg), flag: arg)
        case "--graph-root": options.graphRoot = try value(arg)
        case "--graph-depth": options.graphDepth = try intValue(try value(arg), flag: arg)
        case "--search-limit": options.searchLimit = try intValue(try value(arg), flag: arg)
        case "--suggest-bead": options.suggestBead = try value(arg)
        case "--min-confidence": options.minConfidence = try doubleValue(try value(arg), flag: arg)
        case "--suggest-confidence": options.suggestConfidence = try doubleValue(try value(arg), flag: arg)
        case "--history-limit": options.historyLimit = try intValue(try value(arg), flag: arg)
        case "--history-since": options.historySince = try value(arg)
        case "--hotspots-limit": options.hotspotsLimit = try intValue(try value(arg), flag: arg)
        case "--relations-threshold":
            let raw = try value(arg)
            guard let value = Double(raw) else {
                throw UsageError(message: "invalid argument \"\(raw)\" for \(arg)")
            }
            options.relationsThreshold = value
        case "--relations-limit": options.relationsLimit = try intValue(try value(arg), flag: arg)
        case "--file-beads-limit": options.fileBeadsLimit = try intValue(try value(arg), flag: arg)
        case "--network-depth": options.networkDepth = try intValue(try value(arg), flag: arg)
        case "--related-min-relevance":
            options.relatedMinRelevance = try parsePercentOrFraction(
                try value(arg), flag: "related-min-relevance")
        case "--related-max-results":
            options.relatedMaxResults = try intValue(try value(arg), flag: arg)
        case "--related-include-closed": options.relatedIncludeClosed = true
        case "--orphans-min-score": options.orphansMinScore = try intValue(try value(arg), flag: arg)
        case "--id-pattern": options.idPatterns.append(try value(arg))
        // Modifiers spelled like commands, so they are matched before the
        // `--robot-` prefix below would take them for one.
        case "--robot-not-ready-labels": options.notReadyLabels = try value(arg)
        case "--robot-by-label": options.byLabel = try value(arg)
        case "--robot-by-assignee": options.byAssignee = try value(arg)
        case "--robot-max-results": options.maxResults = try intValue(try value(arg), flag: arg)
        case "--robot-min-confidence": options.robotMinConfidence = try doubleValue(try value(arg), flag: arg)
        case "--pretty": options.pretty = true
        case "--list-commands": options.listCommands = true
        case "--help", "-h": options.showHelp = true
        case "--feedback-accept", "--feedback-ignore":
            try select(arg)
            // bv's spelling: the id is the flag's value, not --id.
            let bead = try value(arg)
            guard !bead.isEmpty, !bead.hasPrefix("-") else {
                throw UsageError(message: "\(arg) requires a bead id")
            }
            options.id = bead
        case "--feedback-reset", "--feedback-show":
            try select(arg)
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
        flag == "graph-format" && options.given.contains(flag) ? options.graphFormat : nil
    }) {
        throw UsageError(message: message, status: 1)
    }
    if options.given.contains("workspace"), options.given.contains("path") {
        // --workspace names what to load and --path where to discover it
        // from; together one of them would be silently ignored.
        throw UsageError(message: "--workspace and --path cannot be used together")
    }
    if options.exportPath != nil || options.exportMarkdownPath != nil {
        if options.exportPath != nil, options.exportMarkdownPath != nil {
            throw UsageError(message: "--export and --export-md specify conflicting output paths")
        }
        if let command = options.command {
            throw UsageError(message: "--\(command) cannot be combined with an export")
        }
        if options.revision != nil {
            // bv exports a historical snapshot under --as-of; vbx-cli does
            // not, and silently exporting the present would be wrong.
            throw UsageError(message: "--as-of is not supported with an export")
        }
    }
    if options.revision != nil, let command = options.command,
        correlationCommands.contains(command)
    {
        // bv 0.26 walks the history from the revision and loads the beads as
        // they were there. vbx-cli's correlator walks from HEAD, so answering
        // would describe the present as if it were that revision (vbx-tgb).
        throw UsageError(message: "--as-of is not supported with --\(command)")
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
        for (flag, value) in [("label", options.label), ("recipe", options.recipe)] {
            if let value, !value.isEmpty {
                throw UsageError(
                    message: "--\(flag) does not scope --\(name) in vbx-cli yet")
            }
        }
    }
    // The environment applies only where the flag would, so an exported
    // variable never makes another command a usage error.
    if let command = options.command, notReadyCommands.contains(command) {
        options.notReadyLabels = resolvedNotReadyLabels(
            flag: options.notReadyLabels, environment: ProcessInfo.processInfo.environment)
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
    lines.append(contentsOf: [
        "",
        "COMMON OPTIONS:",
        "  --path PATH          Folder, .beads directory, data file or workspace.yaml",
        "  --workspace FILE     Load this .bv/workspace.yaml, skipping discovery",
        "  --format json|toon   Output format (default json)",
        "  --pretty             Indent JSON output",
        "  --list-commands      Print the command list as JSON",
        "",
        "SCOPE:",
        "  --label L            The label's subgraph; only its beads are picked",
        "  --recipe NAME|FILE   What a recipe selects — a name, or a .yaml/.yml path",
    ])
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
        "  --export FILE        Write a report; a --recipe supplies export defaults",
        "  --export-md FILE     The same, always Markdown",
    ])
    lines.append(contentsOf: modifiers(.export))
    lines.append(contentsOf: [
        "  --no-hooks           Skip .bv/hooks.yaml; by default its pre- and",
        "                       post-export commands run around the write, as",
        "                       bv runs them (they are the repository's commands)",
        "",
        "SEARCH (--robot-search):",
        "  --search QUERY       The query; a bead id returns that bead first",
    ])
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
        "  --id ID              The bead: --robot-history --id is bv's --bead-history",
        "  --file PATH / --files A,B",
        "                       The file for --robot-file-beads and",
        "                       --robot-file-relations; the files for --robot-impact",
        "  --id-pattern REGEX   A bead-id shape commit messages are matched for,",
        "                       e.g. 'vbx-[a-z0-9]{3,}' for br's ids (repeatable;",
        "                       capture group 1 is the id, else the whole match)",
    ])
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

/// The `exit_code` a payload carries — drift's verdict — or 0 when it has
/// none.
func payloadExitCode(_ data: Data) -> Int32 {
    struct Verdict: Decodable {
        let exitCode: Int32?
        private enum CodingKeys: String, CodingKey { case exitCode = "exit_code" }
    }
    return (try? JSONDecoder().decode(Verdict.self, from: data))?.exitCode ?? 0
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
        ]
        guard let data = try? JSONSerialization.data(withJSONObject: payload, options: [.sortedKeys])
        else { return 1 }
        emit(String(decoding: data, as: UTF8.self))
        return 0
    }

    if let path = options.exportPath ?? options.exportMarkdownPath {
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
    let info: WorkspaceInfo
    do {
        // The CLI is never sandboxed, so it alone may ask `br` what it
        // supports — which is what puts claim commands in triage and
        // --robot-next (ADR-020). The app leaves this off. Feedback is read
        // as bv reads it, from the working directory's `.beads` whichever
        // graph is loaded (vbx-15s); the app reads a workspace's root.
        info = try await engine.open(
            path: options.path, liveTrackerActions: true, workspace: options.workspace,
            feedbackCommand: command.answersBeforeDiscovery, feedbackFromPath: true,
            idPatterns: options.idPatterns)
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

    do {
        let data = try await engine.rawJSON(command.method, request: request)
        let status = command.exitsWithPayloadCode ? payloadExitCode(data) : 0

        // The payload goes out as the engine wrote it — to stdout, or to the
        // TOON encoder — never through a Swift dictionary, whose key order is
        // seeded per process (vbx-kp8c). Only --pretty reformats it.
        if options.format == "toon" {
            emit(try await engine.toon(data, outputFormat: "toon"))
            return status
        }

        emit(options.pretty ? prettyPrinted(data) : String(decoding: data, as: UTF8.self))
        return status
    } catch EngineError.callFailed(_, let message) where command.bvErrorText {
        complain(message)
        return 1
    } catch {
        complain("Error handling --\(command.flag): \(error.localizedDescription)")
        return 1
    }
}

exit(await run())
