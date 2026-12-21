import VBXCore
import CVBXEngine
import Foundation

/// Errors surfaced across the engine boundary.
public enum EngineError: Error, LocalizedError, Sendable {
    case openFailed(String)
    case callFailed(method: String, message: String)
    case decodeFailed(method: String, underlying: String)
    case notOpen

    public var errorDescription: String? {
        switch self {
        case .openFailed(let m): "Could not open workspace: \(m)"
        case .callFailed(let method, let m): "Engine call \(method) failed: \(m)"
        case .decodeFailed(let method, let u): "Could not decode \(method) response: \(u)"
        case .notOpen: "No workspace is open."
        }
    }
}

/// What the engine says about readiness, beyond the ready set itself.
public struct Readiness: Sendable, Equatable {
    /// Ids the engine reports as actionable.
    public var actionable: Set<String>
    /// Ids a `defer_until` still in the future withholds from Ready, at the
    /// engine's pinned clock. Swift never compares the date itself.
    public var deferred: Set<String>
    /// Ids the not-ready label-class withholds (bv's `not_ready`). Empty
    /// unless the request named labels.
    public var notReady: Set<String>

    public init(
        actionable: Set<String> = [], deferred: Set<String> = [], notReady: Set<String> = []
    ) {
        self.actionable = actionable
        self.deferred = deferred
        self.notReady = notReady
    }
}

/// An open bead workspace, backed by bv's Go analysis engine running
/// in-process.
///
/// Calls are not serialised (vbx-7it5). Each one runs its blocking C call on
/// ``callQueue``, off Swift's cooperative pool, and the actor is free while it
/// does: so a read — search, alerts, the inspector's `unblocks` — answers while
/// `wait_phase2` or the first history walk is still inside Go. The Go session
/// is built for that: its state is swapped under its own lock, and the
/// concurrency tests in `Engine/bridge/engine` run every long call beside the
/// reads under `-race`.
///
/// Only the handle's lifecycle is exclusive. ``open(path:skipPhase2:liveTrackerActions:exportHooks:workspace:feedbackCommand:idPatterns:idPatternsFromPrefix:)``
/// admits no other call until the new handle is in place, and ``close()``
/// detaches the handle at once but releases it in Go only when the last call
/// still running on it has returned, so no call ever finds its session torn
/// down under it.
public actor BeadsEngine {
    private var handle: Int64?
    /// Calls running on each handle, by handle.
    private var inFlight: [Int64: Int] = [:]
    /// Handles ``close()`` detached while calls were still running on them;
    /// the last of those calls releases the handle.
    private var retired: Set<Int64> = []
    private var opening = false
    private var waitingForOpen: [CheckedContinuation<Void, Never>] = []
    /// Tests only: runs on ``callQueue`` just before each `vbx_call`, with the
    /// method's name — and before `vbx_open`, as `open` — so a test can hold one call inside the engine and show
    /// another answering meanwhile.
    private var beforeCall: (@Sendable (String) -> Void)?

    func setBeforeCall(_ hook: (@Sendable (String) -> Void)?) { beforeCall = hook }

    /// Where every blocking engine call runs. Concurrent, so a long call does
    /// not hold up the others, and a dispatch queue rather than the
    /// cooperative pool, whose few threads a call parked in C would starve.
    static let callQueue = DispatchQueue(
        label: "nl.q-jam.vbx.engine", qos: .userInitiated, attributes: .concurrent)

    public init() {}

    deinit {
        // A running call keeps the actor alive, so nothing is in flight here
        // and no retired handle is left waiting.
        if let handle { vbx_close(handle) }
    }

    /// Opens a workspace directory, `.beads` directory, or data file.
    ///
    /// Returns once Phase-1 metrics are ready; Phase 2 continues in the
    /// background and is observable through ``metrics()``.
    ///
    /// `liveTrackerActions` lets the engine resolve each bead's live tracker,
    /// so triage and the next bead carry runnable `br show` and
    /// `br update --claim` commands. Resolving it runs `br` as a subprocess,
    /// which the App Sandbox forbids — so only `vbx-cli` passes `true`, and in
    /// the app every bead's actions carry the reason they are unavailable
    /// instead. See ADR-020.
    ///
    /// `exportHooks` runs the project's `.bv/hooks.yaml` around a report
    /// `export_report` writes to disk, as `bv --export` does. A hook is a
    /// repository-configured shell command — the same subprocess the sandbox
    /// forbids — so only `vbx-cli` passes `true`, and not under `--no-hooks`.
    ///
    /// `workspace` names a `.bv/workspace.yaml` to load as given, skipping
    /// discovery from `path` — `bv --workspace`, which only `vbx-cli` passes.
    /// Without it, `path` is discovered by bv's precedence: a reachable
    /// `.beads` wins over a workspace configuration above it. See ADR-026.
    ///
    /// `feedbackCommand` opens `path` the way bv answers its feedback flags:
    /// before any workspace discovery, with `workspace` ignored, and with
    /// `feedback.json` in the beads directory bv resolves for `path`. A load
    /// that fails does not fail the open — bv's show and reset never load —
    /// but fails a recorded verdict, with bv's text. Only `vbx-cli` passes it.
    ///
    /// `idPatterns` are bv's `--id-pattern` values: extra bead-id regexes the
    /// history's explicit-id strategy and orphan detector recognise. One that
    /// does not compile fails the open with bv's text, `Invalid --id-pattern
    /// …`, before anything is read. Only `vbx-cli` passes them.
    ///
    /// `idPatternsFromPrefix` registers one pattern per id prefix the
    /// workspace declares (`.beads/config.yaml`'s `issue_prefix`, or each
    /// workspace member's prefix), so a commit naming a `br`-minted id such as
    /// `vbx-8ou` is linked. bv has no such default; it is the app's, which has
    /// no command line to pass `--id-pattern` on (ADR-027). `vbx-cli` leaves
    /// it off and answers as bv does.
    ///
    /// `cass` lets the engine run the cass program for `--robot-cass`. It is a
    /// subprocess the App Sandbox forbids, so only `vbx-cli` passes it; the
    /// app never does, and the engine's `cass` method then refuses (ADR-020).
    public func open(
        path: String, skipPhase2: Bool = false, liveTrackerActions: Bool = false,
        exportHooks: Bool = false, workspace: String? = nil, feedbackCommand: Bool = false,
        idPatterns: [String] = [], idPatternsFromPrefix: Bool = false, cass: Bool = false
    ) async throws -> WorkspaceInfo {
        await waitForOpen()
        opening = true
        defer { finishOpening() }
        close()

        var config =
            [
                "path": path, "skip_phase2": skipPhase2,
                "live_tracker_actions": liveTrackerActions,
                "export_hooks": exportHooks,
            ] as [String: Any]
        if let workspace { config["workspace"] = workspace }
        if feedbackCommand { config["feedback_command"] = true }
        if !idPatterns.isEmpty { config["id_patterns"] = idPatterns }
        if idPatternsFromPrefix { config["id_patterns_from_prefix"] = true }
        if cass { config["cass"] = true }
        let configData = try JSONSerialization.data(withJSONObject: config)
        let configString = String(decoding: configData, as: UTF8.self)

        let beforeCall = beforeCall
        let envelope = try await Self.offPool {
            beforeCall?("open")
            return try configString.withCString { cfg -> EngineEnvelope in
                guard let result = vbx_open(UnsafeMutablePointer(mutating: cfg)) else {
                    throw EngineError.openFailed("engine returned no response")
                }
                defer { vbx_free(result) }
                return try Self.decodeEnvelope(from: result)
            }
        }

        guard envelope.ok, let h = envelope.handle else {
            throw EngineError.openFailed(envelope.error ?? "unknown error")
        }
        handle = h
        let info = try await run("info", requestJSON: "", on: h)
        return try Self.decode("info", as: WorkspaceInfo.self, from: info)
    }

    /// Opens a session that loads no workspace, for bv's self-description
    /// commands (`--robot-capabilities`, `--robot-schema`, `--robot-docs`,
    /// `--robot-help`), which bv answers before it reads anything. The session
    /// answers only `describe` and `toon`. Only `vbx-cli` calls it (vbx-vk5k).
    public func openDescribing() async throws {
        await waitForOpen()
        opening = true
        defer { finishOpening() }
        close()

        let beforeCall = beforeCall
        let envelope = try await Self.offPool {
            beforeCall?("open")
            return try #"{"describe":true}"#.withCString { cfg -> EngineEnvelope in
                guard let result = vbx_open(UnsafeMutablePointer(mutating: cfg)) else {
                    throw EngineError.openFailed("engine returned no response")
                }
                defer { vbx_free(result) }
                return try Self.decodeEnvelope(from: result)
            }
        }
        guard envelope.ok, let h = envelope.handle else {
            throw EngineError.openFailed(envelope.error ?? "unknown error")
        }
        handle = h
    }

    /// Detaches the open handle. New calls fail with ``EngineError/notOpen``
    /// at once; the engine session is released now, or — when calls are still
    /// running on it — by the last of them as it returns.
    public func close() {
        guard let h = handle else { return }
        handle = nil
        if inFlight[h, default: 0] == 0 {
            vbx_close(h)
        } else {
            retired.insert(h)
        }
    }

    public var isOpen: Bool { handle != nil }

    // MARK: - Typed methods

    public func info() async throws -> WorkspaceInfo { try await call("info", as: WorkspaceInfo.self) }

    public func issues() async throws -> [Issue] {
        try await call("issues", as: IssuesResponse.self).issues
    }

    public func metrics() async throws -> GraphMetrics { try await call("metrics", as: GraphMetrics.self) }

    /// Suspends until Phase 2 of the current analysis finishes — the one a
    /// reload installed meanwhile, if any — then returns the complete metrics.
    /// Other calls on the session answer while it waits.
    public func waitForPhase2() async throws -> GraphMetrics {
        try await call("wait_phase2", as: GraphMetrics.self)
    }

    /// Forces a full re-analysis with every metric enabled.
    ///
    /// Needed when the session was opened with `skipPhase2`, or when a metric
    /// timed out: those states are "ready" with no values, so waiting again
    /// would never produce anything.
    public func computeFullMetrics() async throws -> GraphMetrics {
        try await call("compute_phase2", as: GraphMetrics.self)
    }

    public func reload() async throws -> WorkspaceInfo { try await call("reload", as: WorkspaceInfo.self) }

    public func actionableIDs() async throws -> Set<String> {
        try await readiness().actionable
    }

    /// The ready set and the beads a future `defer_until` withholds, read in
    /// one call at one pinned instant so the two cannot disagree about "now".
    ///
    /// `notReadyLabels` is bv's `--robot-not-ready-labels`, comma-separated
    /// and passed as written: the engine splits it and decides which beads it
    /// withholds, so the badge is the engine's verdict and not a label match
    /// made here.
    public func readiness(notReadyLabels: String = "") async throws -> Readiness {
        let request: [String: Any]? =
            notReadyLabels.isEmpty ? nil : ["not_ready_labels": notReadyLabels]
        let response = try await call("actionable", request: request, as: ActionableResponse.self)
        return Readiness(
            actionable: Set(response.ids), deferred: Set(response.deferred ?? []),
            notReady: Set(response.notReady ?? []))
    }

    /// The execution plan. A `label` plans bv's label scope — the label's
    /// beads and their direct dependency neighbours, with only the labelled
    /// beads offered as work.
    public func executionPlan(label: String? = nil) async throws -> ExecutionPlan {
        try await call("plan", request: Self.labelScope(label), as: ExecutionPlan.self)
    }

    /// The request carrying bv's global `--label` scope, or nil for the whole
    /// project. The engine applies it in one place for every method that
    /// accepts it.
    static func labelScope(_ label: String?) -> [String: Any]? {
        guard let label, !label.isEmpty else { return nil }
        return ["label": label]
    }

    public func graphEdges() async throws -> [GraphEdge] {
        try await call("graph", as: GraphResponse.self).edges
    }

    /// The engine's verdict on adding (`from:to`) or removing (`remove:from:to`)
    /// a dependency, before `br` writes it. `edge` is one bv edge token.
    public func checkDependency(_ edge: String) async throws -> DependencyCheckReport {
        try await call("check_dep", request: ["edges": edge], as: DependencyCheckReport.self)
    }

    /// The operational-risk watchlist and the collateral-ranked cycle cuts,
    /// from the engine's `insights`. Waits for Phase 2, as that report does.
    public func operationalRisk() async throws -> OperationalRisk {
        try await call("insights", as: OperationalRisk.self)
    }

    /// The engine's hygiene suggestions — duplicates, missing dependencies,
    /// labels, stale cleanup, cycles — as bv's Alerts panel lists them.
    public func hygiene() async throws -> HygieneReport {
        try await call("suggest", as: HygieneReport.self)
    }

    /// What completing `ids` together would unblock — bv's batch what-if. Two
    /// or more ids, or the engine answers the single-bead result instead.
    public func whatIfBatch(_ ids: [String]) async throws -> WhatIfBatch {
        try await call("what_if", request: ["ids": ids.joined(separator: ",")], as: WhatIfBatch.self)
    }

    public func unblocks(_ id: String) async throws -> [String] {
        try await call("unblocks", request: ["id": id], as: UnblocksResponse.self).unblocks
    }

    /// Each bead's risk and ETA for the list's columns. Waits for Phase 2,
    /// because the ETA reads the critical path.
    public func listSignals() async throws -> ListSignals {
        try await call("list_signals", as: ListSignals.self)
    }

    /// What to work on next. A `label` ranks within bv's label scope, as
    /// `executionPlan(label:)` does.
    public func triage(label: String? = nil) async throws -> Triage {
        try await call("triage", request: Self.labelScope(label), as: Triage.self)
    }

    /// bv's priority recommendations — the graph's priority-hints overlay.
    /// Waits for Phase 2, as `--robot-priority` does.
    public func priorityHints() async throws -> PriorityHints {
        try await call("priority", as: PriorityHints.self)
    }

    // MARK: - Triage feedback

    /// The feedback on disk, as `bv --feedback-show` reports it. Writes
    /// nothing.
    public func triageFeedback() async throws -> TriageFeedbackResult {
        try await call("triage_feedback", as: TriageFeedbackResult.self)
    }

    /// Records a verdict on one bead into `.beads/feedback.json`, scored by
    /// the engine as `bv --feedback-accept` / `--feedback-ignore` scores it.
    ///
    /// The session's own copy of the feedback is deliberately not refreshed:
    /// the reload that follows sees the file changed, and re-ranks.
    @discardableResult
    public func recordTriageFeedback(
        id: String, verdict: TriageVerdict
    ) async throws -> TriageFeedbackResult {
        try await call(
            "triage_feedback_record", request: ["id": id, "action": verdict.rawValue],
            as: TriageFeedbackResult.self)
    }

    /// Drops every verdict, as `bv --feedback-reset` does.
    @discardableResult
    public func resetTriageFeedback() async throws -> TriageFeedbackResult {
        try await call("triage_feedback_reset", as: TriageFeedbackResult.self)
    }

    public func labelHealth() async throws -> LabelAnalysis {
        try await call("label_health", as: LabelAnalysis.self)
    }

    /// Cross-label dependency flow: which label blocks which, and how hard.
    public func labelFlow() async throws -> LabelFlow {
        try await call("label_flow", as: LabelFlow.self)
    }

    /// Labels ranked by attention needed, each with its score decomposition.
    public func labelAttention() async throws -> LabelAttention {
        try await call("label_attention", as: LabelAttention.self)
    }

    /// Renders a report the way `bv --export` does: markdown, json, csv or
    /// mermaid, with a recipe's export defaults under the explicit options.
    ///
    /// The content is always returned; `path` additionally writes it, which the
    /// CLI uses. The app writes it itself, through the save panel's URL, so it
    /// keeps working under the App Sandbox.
    public func exportReport(_ options: ReportRequest = ReportRequest(), path: String? = nil)
        async throws -> ReportExport
    {
        var request: [String: Any] = [:]
        if let value = options.format { request["format"] = value.rawValue }
        if let value = options.includeGraph { request["include_graph"] = value }
        if let value = options.template { request["template"] = value }
        if let value = options.recipe { request["recipe"] = value }
        if let value = options.label { request["label"] = value }
        if let value = options.title { request["title"] = value }
        if let path { request["path"] = path }
        return try await call("export_report", request: request, as: ReportExport.self)
    }

    /// bv's priority brief (`--priority-brief`) over the whole workspace, or a
    /// `label`'s or `recipe`'s scope. The content is always returned; the app
    /// writes it through the save panel's URL, so it works under the sandbox.
    public func priorityBrief(label: String? = nil, recipe: String? = nil) async throws
        -> PriorityBrief
    {
        var request: [String: Any] = [:]
        if let label, !label.isEmpty { request["label"] = label }
        if let recipe, !recipe.isEmpty { request["recipe"] = recipe }
        return try await call("priority_brief", request: request, as: PriorityBrief.self)
    }

    /// bv's interactive graph page (`--export-graph`), returned rather than
    /// written, so the app's save panel authorises the write under the sandbox.
    public func exportGraph(label: String? = nil, recipe: String? = nil) async throws -> GraphExport {
        var request: [String: Any] = ["path": "html", "inline": true]
        if let label, !label.isEmpty { request["label"] = label }
        if let recipe, !recipe.isEmpty { request["recipe"] = recipe }
        return try await call("export_graph", request: request, as: GraphExport.self)
    }

    /// bv's shell script of the top recommendations (`--emit-script`).
    /// `format` is bash, fish or zsh; `limit` is bv's default of five at zero.
    public func emitScript(format: String = "bash", limit: Int = 0) async throws -> ReadyScript {
        try await call(
            "emit_script", request: ["format": format, "limit": limit], as: ReadyScript.self)
    }

    /// bv's AGENTS.md blurb, for the user to paste into their agent file.
    public func agentsBlurb() async throws -> AgentsBlurb {
        try await call("agents_blurb", as: AgentsBlurb.self)
    }

    // MARK: - Git correlation
    //
    // bv's own correlator, whose git calls the engine answers from the object
    // store, so these work under the App Sandbox where a `git` subprocess
    // would not (ADR-027). The first call walks the history and is slow; the
    // engine caches the walk until HEAD moves or the bead set changes. Each
    // request key is named after the bv flag it carries.

    /// The whole bead-to-commit correlation report. `limit` is bv's
    /// --history-limit, the commits walked; 0 keeps bv's default of 500.
    public func history(limit: Int = 0, refresh: Bool = false) async throws -> HistoryReport {
        try await call("history", request: request(limit: limit, refresh: refresh), as: HistoryReport.self)
    }

    /// One bead's causal chain and the insights drawn from it.
    public func causality(_ id: String) async throws -> CausalityResult {
        try await call("causality", request: ["id": id], as: CausalityResult.self)
    }

    /// Beads that touched the same files, commits or window as `id`, at most
    /// `limit` per category (bv's --related-max-results; 0 keeps its 10).
    public func relatedWork(_ id: String, limit: Int = 0) async throws -> RelatedWork {
        var req: [String: Any] = ["id": id]
        if limit > 0 { req["related_max_results"] = limit }
        return try await call("related", request: req, as: RelatedWork.self)
    }

    /// Which beads have touched a file. A path containing `*`, `?` or `[` is
    /// treated as a glob.
    public func beads(touching path: String) async throws -> FileBeadLookup {
        try await call("file_beads", request: ["path": path], as: FileBeadLookup.self)
    }

    /// Files ranked by how many beads have touched them.
    public func fileHotspots(limit: Int = 25) async throws -> FileHotspots {
        try await call("file_hotspots", request: ["hotspots_limit": limit], as: FileHotspots.self)
    }

    /// The clusters of beads bound by shared commits, files or dependencies
    /// (bv's time-travel clusters, read from `robot-impact-network`).
    public func beadClusters() async throws -> BeadClusters {
        try await call("impact_network", request: [:], as: BeadClusters.self)
    }

    /// Files that change alongside `path`.
    public func fileRelations(
        _ path: String, threshold: Double = 0.3, limit: Int = 20
    ) async throws -> CoChangeResult {
        try await call(
            "file_relations",
            request: ["path": path, "relations_threshold": threshold, "relations_limit": limit],
            as: CoChangeResult.self)
    }

    /// Commits no bead accounts for that bv's detector scores at 30 or more
    /// (its --orphans-min-score default), within the walked window.
    public func orphanCommits(limit: Int = 0) async throws -> OrphanReport {
        try await call("orphans", request: request(limit: limit, refresh: false), as: OrphanReport.self)
    }

    // MARK: - Static site export

    /// Builds a deployable static bundle.
    public func exportSite(
        outputDir: String, title: String,
        includeRobotOutputs: Bool = true, interactiveGraph: Bool = true,
        githubWorkflow: Bool = false
    ) async throws -> SiteBundle {
        try await call(
            "export_site",
            request: [
                "output_dir": outputDir, "title": title,
                "include_robot_outputs": includeRobotOutputs,
                "interactive_graph": interactiveGraph,
                "github_workflow": githubWorkflow,
            ],
            as: SiteBundle.self)
    }

    /// Serves a built bundle locally. The server runs in-process.
    public func previewSite(bundlePath: String, port: Int = 0) async throws -> SitePreview {
        try await call(
            "export_preview",
            request: ["bundle_path": bundlePath, "port": port],
            as: SitePreview.self)
    }

    /// Stops the local preview of a bundle. Stopping one that is not running
    /// is not an error.
    public func stopPreview(bundlePath: String) async throws {
        _ = try await invoke("export_preview_stop", request: ["bundle_path": bundlePath])
    }

    /// Publishes a bundle to GitHub Pages.
    ///
    /// The token comes from the caller — the Keychain — rather than the
    /// environment, and the whole flow runs in-process: the repository is
    /// created through the API, the bundle pushed with go-git, Pages enabled
    /// through the API again.
    public func deployToGitHub(
        bundlePath: String, repo: String, token: String,
        isPrivate: Bool = false, branch: String = "gh-pages"
    ) async throws -> SiteDeployment {
        try await call(
            "export_deploy_github",
            request: [
                "bundle_path": bundlePath, "repo": repo, "token": token,
                "private": isPrivate, "branch": branch,
            ],
            as: SiteDeployment.self)
    }

    /// What to run for a Cloudflare deployment, which needs `wrangler`.
    public func cloudflareInstructions(
        bundlePath: String, project: String
    ) async throws -> DeployInstructions {
        try await call(
            "export_cloudflare_hint",
            request: ["bundle_path": bundlePath, "project": project],
            as: DeployInstructions.self)
    }

    // MARK: - Repositories

    /// The repositories this workspace aggregates, and the dependencies that
    /// cross between them.
    public func repos() async throws -> RepoList {
        try await call("repos", as: RepoList.self)
    }

    // MARK: - Search

    /// Runs one query.
    ///
    /// The default embedder is bv's deterministic `hash` one. A better
    /// embedder gives better results and *different* ones, so choosing it is
    /// the caller's decision — the default keeps vbx's ranking identical to
    /// the CLI's.
    ///
    /// `minScore` is bv's `--search-min-score`: an inclusive threshold, -1 to
    /// 1, on the raw text similarity, applied before hybrid re-ranking. Nil is
    /// no threshold, and is not sent — bv echoes `min_score` only when given.
    public func search(
        _ query: String, mode: SearchMode = .text, limit: Int = 20,
        preset: String? = nil, weights: SearchWeights? = nil, minScore: Double? = nil
    ) async throws -> SearchResults {
        var req: [String: Any] = ["query": query, "mode": mode.rawValue, "limit": limit]
        if let minScore { req["min_score"] = minScore }
        if let weights {
            req["weights"] = weights.asDictionary
        } else if let preset, !preset.isEmpty {
            req["preset"] = preset
        }
        return try await call("search", request: req, as: SearchResults.self)
    }

    /// The weight presets and the modes available.
    public func searchPresets() async throws -> SearchPresetList {
        try await call("search_presets", as: SearchPresetList.self)
    }

    // MARK: - Sprints

    public func sprints() async throws -> SprintList {
        try await call("sprint_list", as: SprintList.self)
    }

    /// One sprint's burndown. Pass `current` for the active sprint.
    public func burndown(sprintID: String = "current") async throws -> Burndown {
        try await call("burndown", request: ["id": sprintID], as: Burndown.self)
    }

    /// How long the open work takes with `agents` working in parallel.
    ///
    /// `capacityLabel` is bv's `--capacity-label`: it simulates only the beads
    /// carrying exactly that label.
    public func capacity(agents: Int, capacityLabel: String? = nil) async throws -> Capacity {
        var req: [String: Any] = ["agents": agents]
        if let capacityLabel, !capacityLabel.isEmpty { req["capacity_label"] = capacityLabel }
        return try await call("capacity", request: req, as: Capacity.self)
    }

    /// The ETA of each open bead in one sprint (`--forecast-sprint`).
    public func sprintForecast(sprintID: String, agents: Int = 1) async throws -> SprintForecast {
        try await call(
            "forecast",
            request: ["target": "all", "forecast_sprint": sprintID, "agents": agents],
            as: SprintForecast.self)
    }

    /// One bead's ETA forecast (`--robot-forecast <id>`). Nil when the engine
    /// has none for it — a closed bead, say.
    public func beadForecast(id: String, agents: Int = 1) async throws -> BeadForecast? {
        let report = try await call(
            "forecast", request: ["target": id, "agents": agents], as: SprintForecast.self)
        return report.forecast(for: id)
    }

    // MARK: - Recipes

    /// Every recipe, built-in and project-defined.
    public func recipes() async throws -> RecipeList {
        try await call("recipes", as: RecipeList.self)
    }

    /// The beads a recipe selects, in the order it sorts them.
    ///
    /// Applied in the engine so one implementation decides what a recipe
    /// means — the same one `bv --recipe` uses.
    public func applyRecipe(named name: String) async throws -> AppliedRecipe {
        try await call("recipe_apply", request: ["name": name], as: AppliedRecipe.self)
    }

    /// Writes a project recipe into `<project>/.bv/recipes.yaml` — or, for one
    /// defined by its own `.beads/recipes` file, back into that file, which
    /// would otherwise shadow the edit.
    public func saveRecipe(_ recipe: Recipe) async throws {
        let encoded = try JSONEncoder().encode(recipe)
        let object = try JSONSerialization.jsonObject(with: encoded)
        _ = try await invoke("recipe_save", request: ["recipe": object])
    }

    public func deleteRecipe(named name: String) async throws {
        _ = try await invoke("recipe_delete", request: ["name": name])
    }

    // MARK: - Alerts and drift

    /// Health alerts, optionally narrowed.
    ///
    /// Works with or without a saved baseline: without one the delta checks
    /// have nothing to compare, but the checks that read the issue list —
    /// staleness, blocking cascades — still run.
    ///
    /// `alertLabel` is bv's `--alert-label`: it keeps only alerts that name
    /// the label — on their issue, as their own label, or in a detail line —
    /// so workspace-wide alerts drop out under it.
    public func alerts(
        severity: AlertSeverity? = nil, type: String? = nil, alertLabel: String? = nil
    ) async throws -> AlertReport {
        var req: [String: Any] = [:]
        if let severity { req["severity"] = severity.rawValue }
        if let type, !type.isEmpty { req["type"] = type }
        if let alertLabel, !alertLabel.isEmpty { req["alert_label"] = alertLabel }
        return try await call("alerts", request: req.isEmpty ? nil : req, as: AlertReport.self)
    }

    /// The saved baseline, if there is one.
    public func baselineInfo() async throws -> BaselineInfo {
        try await call("baseline_info", as: BaselineInfo.self)
    }

    /// Records the current graph as the point drift is measured from.
    @discardableResult
    public func saveBaseline(description: String) async throws -> BaselineInfo {
        try await call("baseline_save", request: ["description": description], as: BaselineInfo.self)
    }

    // MARK: - Time travel

    /// Commits that changed the beads file, newest first.
    public func revisions(limit: Int = 50) async throws -> RevisionList {
        try await call("revisions", request: ["limit": limit], as: RevisionList.self)
    }

    /// The bead set as of `revision` — any expression git accepts.
    public func snapshot(at revision: String) async throws -> WorkspaceSnapshot {
        try await call("snapshot_at", request: ["revision": revision], as: WorkspaceSnapshot.self)
    }

    /// Every `HEAD` the uncommitted marks and the history walk depend on,
    /// resolved and nothing else read: the cheap question a `.git` event asks
    /// before paying for either (vbx-s58). Opaque, and sorted — compare two
    /// answers as values; equal means no `HEAD` moved.
    public func headRevisions() async throws -> [String] {
        struct Heads: Decodable { let heads: [String] }
        return try await call("head_revisions", as: Heads.self).heads
    }

    /// The current bead set compared against `revision`.
    public func diff(since revision: String) async throws -> TimeTravelDiff {
        try await call("diff", request: ["revision": revision], as: TimeTravelDiff.self)
    }

    /// One commit's unified diff, optionally narrowed to a single file.
    ///
    /// Rendered from the object store, so it works where `git diff` cannot.
    public func commitPatch(sha: String, path: String? = nil) async throws -> CommitPatch {
        var req: [String: Any] = ["sha": sha]
        if let path, !path.isEmpty { req["path"] = path }
        return try await call("commit_patch", request: req, as: CommitPatch.self)
    }

    /// Every recorded verdict on a commit-to-bead link, and the accuracy stats.
    public func correlationFeedback() async throws -> CorrelationFeedbackReport {
        try await call("correlation_feedback", as: CorrelationFeedbackReport.self)
    }

    /// Records a verdict on a link: confirm raises it to the top of its
    /// method's confidence band, reject removes it from the report, and
    /// ignore records it without an accuracy penalty.
    @discardableResult
    public func recordCorrelation(
        _ action: CorrelationAction, sha: String, beadID: String, reason: String = ""
    ) async throws -> CorrelationVerdict {
        try await call(
            action.engineMethod,
            request: ["sha": sha, "bead_id": beadID, "reason": reason],
            as: CorrelationVerdict.self)
    }

    private func request(limit: Int, refresh: Bool) -> [String: Any] {
        var req: [String: Any] = [:]
        if limit > 0 { req["history_limit"] = limit }
        if refresh { req["refresh"] = true }
        return req
    }

    /// Raw JSON for methods vbx surfaces but does not yet model, such as
    /// `triage`, `impact`, `label_health` and `eta`.
    public func rawJSON(_ method: String, request: [String: Any]? = nil) async throws -> Data {
        try await invoke(method, request: request)
    }

    /// Renders an engine payload as TOON, from its bytes as the engine wrote
    /// them, so the encoder sees the engine's key order rather than a rebuilt
    /// dictionary's (vbx-kp8c).
    ///
    /// When `outputFormat` is given and the payload is a robot envelope — an
    /// object the engine stamped with `output_format` — that field is
    /// restamped in place, because the output is no longer JSON. Anywhere else
    /// the key would be invented rather than corrected, so nothing is added.
    public func toon(_ payload: Data, outputFormat: String? = nil) async throws -> String {
        var request = Data(#"{"value":"#.utf8)
        request.append(payload)
        if let outputFormat {
            request.append(Data(#","output_format":"#.utf8))
            request.append(try JSONEncoder().encode(outputFormat))
        }
        request.append(Data("}".utf8))
        struct Wrapper: Decodable { let toon: String }
        let data = try await invoke("toon", requestJSON: String(decoding: request, as: UTF8.self))
        do {
            return try Self.decoder.decode(Wrapper.self, from: data).toon
        } catch {
            throw EngineError.decodeFailed(method: "toon", underlying: String(describing: error))
        }
    }

    // MARK: - Probing without opening

    /// Reports whether `path` holds bead data, without loading it.
    ///
    /// Static and synchronous on purpose. `NSOpenPanel` asks
    /// `panel(_:shouldEnable:)` about every directory it draws and expects an
    /// answer on the spot, so this cannot be an `await` on an actor — and it
    /// must not open a session, which would run a full analysis to answer a
    /// yes/no question.
    ///
    /// The answer comes from the same code discovery uses, so the panel and
    /// the loader cannot disagree: what the panel offers, ``open(path:skipPhase2:)``
    /// accepts.
    public static func probe(path: String) throws -> ProbeResult {
        let envelope = try path.withCString { p -> EngineEnvelope in
            guard let result = vbx_probe(UnsafeMutablePointer(mutating: p)) else {
                throw EngineError.callFailed(method: "probe", message: "no response")
            }
            defer { vbx_free(result) }
            return try decodeEnvelope(from: result)
        }

        guard envelope.ok, let data = envelope.data else {
            throw EngineError.callFailed(
                method: "probe", message: envelope.error ?? "unknown error")
        }
        do {
            return try decoder.decode(ProbeResult.self, from: data)
        } catch {
            throw EngineError.decodeFailed(method: "probe", underlying: String(describing: error))
        }
    }

    // MARK: - Plumbing

    private struct IssuesResponse: Decodable { var issues: [Issue] }
    private struct ActionableResponse: Decodable {
        var ids: [String]
        var deferred: [String]?
        var notReady: [String]?
        enum CodingKeys: String, CodingKey {
            case ids, deferred
            case notReady = "not_ready"
        }
    }
    private struct GraphResponse: Decodable { var edges: [GraphEdge] }
    private struct UnblocksResponse: Decodable { var unblocks: [String] }

    private func call<T: Decodable>(
        _ method: String, request: [String: Any]? = nil, as type: T.Type
    ) async throws -> T {
        let data = try await invoke(method, request: request)
        return try Self.decode(method, as: type, from: data)
    }

    private static func decode<T: Decodable>(
        _ method: String, as type: T.Type, from data: Data
    ) throws -> T {
        do {
            return try decoder.decode(T.self, from: data)
        } catch {
            throw EngineError.decodeFailed(method: method, underlying: String(describing: error))
        }
    }

    private func invoke(_ method: String, request: [String: Any]?) async throws -> Data {
        var requestString = ""
        if let request {
            let d = try JSONSerialization.data(withJSONObject: request)
            requestString = String(decoding: d, as: UTF8.self)
        }
        return try await invoke(method, requestJSON: requestString)
    }

    /// Calls `method` with a request already encoded as JSON — empty for none —
    /// and returns the engine's `data` bytes as it wrote them.
    private func invoke(_ method: String, requestJSON requestString: String) async throws -> Data {
        await waitForOpen()
        guard let h = handle else { throw EngineError.notOpen }
        return try await run(method, requestJSON: requestString, on: h)
    }

    /// Runs one call on `h` off the actor and off the cooperative pool,
    /// counting it in flight so ``close()`` cannot release the handle under it.
    private func run(_ method: String, requestJSON requestString: String, on h: Int64)
        async throws -> Data
    {
        inFlight[h, default: 0] += 1
        defer { callReturned(on: h) }

        let beforeCall = beforeCall
        let envelope: EngineEnvelope = try await Self.offPool {
            beforeCall?(method)
            return try method.withCString { m in
                try requestString.withCString { r in
                    guard
                        let result = vbx_call(
                            h,
                            UnsafeMutablePointer(mutating: m),
                            requestString.isEmpty ? nil : UnsafeMutablePointer(mutating: r)
                        )
                    else {
                        throw EngineError.callFailed(method: method, message: "no response")
                    }
                    // Freed on every path, including the throwing ones, so a
                    // failed call cannot leak the engine's malloc'd buffer.
                    defer { vbx_free(result) }
                    return try Self.decodeEnvelope(from: result)
                }
            }
        }

        guard envelope.ok else {
            throw EngineError.callFailed(method: method, message: envelope.error ?? "unknown error")
        }
        return envelope.data ?? Data("{}".utf8)
    }

    private func callReturned(on h: Int64) {
        let remaining = inFlight[h, default: 1] - 1
        if remaining > 0 {
            inFlight[h] = remaining
            return
        }
        inFlight[h] = nil
        if retired.remove(h) != nil { vbx_close(h) }
    }

    /// Suspends while an open is replacing the handle, so a call made meanwhile
    /// runs on the new session rather than failing as not open.
    private func waitForOpen() async {
        while opening {
            await withCheckedContinuation { waitingForOpen.append($0) }
        }
    }

    private func finishOpening() {
        opening = false
        let waiting = waitingForOpen
        waitingForOpen = []
        for continuation in waiting { continuation.resume() }
    }

    /// Runs `body` on ``callQueue`` and resumes with its result. The calling
    /// task suspends rather than blocks, so neither the actor nor a
    /// cooperative-pool thread is held for the length of an engine call.
    static func offPool<T>(_ body: @escaping @Sendable () throws -> T) async throws -> T {
        try await withCheckedThrowingContinuation { continuation in
            callQueue.async {
                continuation.resume(with: Result { try body() })
            }
        }
    }

    private static func decodeEnvelope(from cString: UnsafeMutablePointer<CChar>) throws -> EngineEnvelope {
        try EngineEnvelope.parse(Data(bytes: cString, count: strlen(cString)))
    }

    private static let decoder: JSONDecoder = {
        let d = JSONDecoder()
        d.dateDecodingStrategy = .custom { decoder in
            let raw = try decoder.singleValueContainer().decode(String.self)
            if let date = iso8601WithFraction.date(from: raw) { return date }
            if let date = iso8601Plain.date(from: raw) { return date }
            throw DecodingError.dataCorrupted(
                .init(codingPath: decoder.codingPath, debugDescription: "unrecognised date \(raw)")
            )
        }
        return d
    }()

    private static let iso8601WithFraction: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f
    }()

    private static let iso8601Plain = ISO8601DateFormatter()
}
