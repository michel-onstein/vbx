import AppKit
import UniformTypeIdentifiers
import VBXCore
import VBXEngine
import Combine
import SwiftUI

/// The view surfaces in the sidebar.
public enum ViewSurface: String, CaseIterable, Identifiable, Sendable {
    case list, board, graph, tree, insights, plan, labels, flow, attention, history, alerts, sprint

    public var id: String { rawValue }

    public var displayName: String {
        switch self {
        case .list: "List"
        case .board: "Board"
        case .graph: "Graph"
        case .tree: "Tree"
        case .insights: "Insights"
        case .plan: "Plan"
        case .labels: "Labels"
        case .flow: "Flow"
        case .attention: "Attention"
        case .history: "History"
        case .alerts: "Alerts"
        case .sprint: "Sprint"
        }
    }

    public var symbolName: String {
        switch self {
        case .list: "list.bullet"
        case .board: "rectangle.split.3x1"
        case .graph: "point.3.connected.trianglepath.dotted"
        case .tree: "list.bullet.indent"
        case .insights: "chart.bar.xaxis"
        case .plan: "flowchart"
        case .labels: "tag"
        case .flow: "square.grid.3x3"
        case .attention: "exclamationmark.bubble"
        case .history: "clock.arrow.circlepath"
        case .alerts: "bell.badge"
        case .sprint: "chart.line.downtrend.xyaxis"
        }
    }

    /// Command-key equivalent. bv's own single-letter binding is applied
    /// separately by the terminal-keys layer.
    public var keyEquivalent: KeyEquivalent {
        switch self {
        case .list: "1"
        case .board: "2"
        case .graph: "3"
        case .tree: "4"
        case .insights: "5"
        case .plan: "6"
        case .labels: "7"
        case .flow: "8"
        case .attention: "9"
        case .history: "0"
        case .alerts: "-"
        case .sprint: "="
        }
    }

    /// Whether the toolbar's Sort menu belongs on this surface.
    ///
    /// Named for one control because it now gates one. It gated the Filter
    /// picker too until that was removed: the sidebar's Filters section shows
    /// all four filters with counts, and the View menu carries them as
    /// commands, so the toolbar copy was the third way to set one value.
    ///
    /// The control writes to ``ProjectStore/query``, which is read in exactly
    /// one place — `visibleIssues`. A surface that renders an engine payload of
    /// its own never consults it, so the control sits there answering nothing:
    /// changing it produces no visible effect at all. It is hidden rather than
    /// disabled, because a disabled control still claims the view has an
    /// ordering that happens to be unavailable, and these views have no bead
    /// ordering to begin with.
    ///
    /// This is a question about the toolbar, not a claim about the data: it is
    /// deliberately not derived from whether the view reads `visibleIssues`, so
    /// a surface can be left showing the control while what it should do is
    /// still being decided.
    ///
    /// ``history`` was the one such case, and the answer was to drop them. It
    /// reads `store.history` and consults neither `query` nor `visibleIssues`,
    /// so both controls were as inert there as on the seven below. Giving it a
    /// filter and sort meaning something in its own terms — narrowing the
    /// commit walk, ordering the correlated beads — would be a feature nobody
    /// has asked for, and inventing one to justify a control already on screen
    /// is the wrong way round. If a real need appears it arrives as its own
    /// request, with its own idea of what filtering a history means.
    public var showsSort: Bool {
        switch self {
        case .list, .board, .graph, .tree: true
        case .insights, .plan, .labels, .flow, .attention, .alerts, .sprint, .history: false
        }
    }

    /// bv's single-key shortcut for this surface.
    public var terminalKey: Character {
        switch self {
        case .list: "l"
        case .board: "b"
        case .graph: "g"
        case .tree: "E"
        case .insights: "i"
        case .plan: "p"
        case .labels: "]"
        case .flow: "F"
        case .attention: "A"
        case .history: "t"
        case .alerts: "!"
        case .sprint: "S"
        }
    }
}

/// Observable application state for one workspace.
/// What a per-bead report's `.task(id:)` is keyed on: the bead and the reload
/// it was fetched under, so either changing refetches.
public struct BeadReportKey: Hashable, Sendable {
    public let id: String?
    public let reload: Int
    public init(id: String?, reload: Int) {
        self.id = id
        self.reload = reload
    }
}

@MainActor
public final class ProjectStore: ObservableObject {
    @Published public private(set) var issues: [Issue] = [] {
        didSet {
            // Stored, not derived per read: these are looked up inside row
            // builders, so a rebuild per call is quadratic in the list.
            // Tolerant of a duplicate id, which a multi-repository workspace
            // can carry — the first wins, as for `beadTitles`.
            issuesByIDStore = Dictionary(
                issues.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
            beadTitlesStore = Dictionary(
                issues.map { ($0.id, $0.title) }, uniquingKeysWith: { first, _ in first })
            var dependents: [String: [Issue]] = [:]
            for issue in issues {
                for dependsOn in Set(issue.dependencies.map(\.dependsOnID)) {
                    dependents[dependsOn, default: []].append(issue)
                }
            }
            dependentsIndex = dependents
            scope.searchKeys = SearchKeys(issues)
            invalidateDerived()
        }
    }
    private var issuesByIDStore: [String: Issue] = [:]
    private var beadTitlesStore: [String: String] = [:]
    private var dependentsIndex: [String: [Issue]] = [:]
    private var derived = DerivedCollections()
    /// How many times ``visibleIssues`` was computed rather than served from
    /// the cache. Read by the tests that hold the invalidation to account.
    var visibleIssuesComputeCount = 0

    /// Collections derived from published inputs. Each input's `didSet`
    /// clears it, so a read between changes is a lookup, not a filter and
    /// sort. See vbx-x7b.
    private struct DerivedCollections {
        var visible: [Issue]?
        var commitCounts: [String: Int]??
    }

    private func invalidateDerived() { derived = DerivedCollections() }
    @Published public private(set) var metrics: GraphMetrics = .empty { didSet { invalidateDerived() } }
    @Published public private(set) var actionable: Set<String> = [] { didSet { invalidateDerived() } }
    /// Beads a `defer_until` still in the future withholds from Ready.
    ///
    /// The engine's answer, read at its pinned clock in the same call as
    /// ``actionable`` — so a bead's deferral is shown exactly when the engine
    /// is the reason it is not ready, and never from a date compared against
    /// this Mac's clock.
    @Published public private(set) var deferred: Set<String> = []
    /// Each bead's risk and ETA for the list's columns, or nil until the
    /// engine has answered — which is not the same as no bead having one.
    /// See ``loadListSignals()``.
    @Published public private(set) var listSignals: ListSignals? { didSet { invalidateDerived() } }
    /// The Insights watchlist and cycle cuts, or nil until the engine has
    /// answered — which is not the same as there being no risk or no cycle.
    /// See ``loadOperationalRisk()``.
    @Published public private(set) var operationalRisk: OperationalRisk?
    /// The Alerts panel's Hygiene tab. Nil until read, and nil when the read
    /// failed — the reason is in ``unavailable``. See ``loadHygiene()``.
    @Published public private(set) var hygiene: HygieneReport?
    /// The engine's priority recommendations, read when the graph's
    /// priority-hints overlay is switched on. Nil until read, and after a
    /// failed read: see ``loadPriorityHints()``.
    @Published public private(set) var priorityHints: PriorityHints?
    @Published public private(set) var plan: ExecutionPlan = .empty
    @Published public private(set) var edges: [GraphEdge] = []
    /// Everything that describes the open workspace and nothing else, as one
    /// value replaced wholesale by every open (``WorkspaceScope``). The
    /// properties below that read and write through it are its fields.
    @Published private var scope = WorkspaceScope()
    public private(set) var labelAnalysis: LabelAnalysis { get { scope.labelAnalysis } set { scope.labelAnalysis = newValue } }
    public private(set) var labelFlow: LabelFlow { get { scope.labelFlow } set { scope.labelFlow = newValue } }
    public private(set) var labelAttention: LabelAttention { get { scope.labelAttention } set { scope.labelAttention = newValue } }
    public private(set) var triage: Triage { get { scope.triage } set { scope.triage = newValue } }
    /// The triage feedback summary the panel shows: the block triage was
    /// scored with, or — when triage omits it, as bv does with no verdict on
    /// file — the engine's `triage_feedback`, which still names how many
    /// verdicts the weights wait for. Nil only until the first triage loads.
    public private(set) var triageFeedbackState: TriageFeedback? { get { scope.triageFeedbackState } set { scope.triageFeedbackState = newValue } }
    /// Verdicts given from this window, by bead, so a row shows which one it
    /// got. Cleared by a reset and by opening another workspace; the counts
    /// themselves always come from the engine.
    public private(set) var triageVerdicts: [String: TriageVerdict] { get { scope.triageVerdicts } set { scope.triageVerdicts = newValue } }
    /// Why the last feedback write failed — say, a workspace this process may
    /// read but not write. Cleared by the next one that succeeds.
    public private(set) var triageFeedbackError: String? { get { scope.triageFeedbackError } set { scope.triageFeedbackError = newValue } }
    @Published public private(set) var info: WorkspaceInfo?
    /// The path the open workspace was opened from, standardised exactly as
    /// ``RecentWorkspaces/record(_:)`` stores it; nil when nothing is open.
    ///
    /// Not derived from ``info``'s `source`: that is the file the engine read,
    /// and cutting it back to a directory gets a chosen `.jsonl` or `.beads`
    /// folder wrong. The window writes this into its scene value
    /// (``WorkspaceWindowScene``), so Recent Workspaces — which offers the same
    /// string — raises the window that shows the workspace (vbx-500).
    @Published public private(set) var openedPath: String?
    /// Why opening a workspace failed. Written only by an open that failed:
    /// it replaces the detail pane with "Could not open workspace", which is
    /// true only when there is nothing loaded to show.
    @Published public private(set) var loadError: String?
    /// Why an operation on the open workspace failed — a refused or failed
    /// write, a recipe or baseline save, a failed reload. The workspace is
    /// still loaded, so this is drawn as a dismissible banner above the list,
    /// never in place of it. Cleared by the next successful reload, by
    /// ``dismissOperationError()`` and by opening a workspace (vbx-ajn).
    @Published public private(set) var operationError: String?
    @Published public private(set) var isLoading = false
    /// Re-reading a workspace that is already on screen — a reload, or
    /// another workspace opening over it. The window keeps showing the
    /// current beads meanwhile, so the status bar is where the wait is shown;
    /// on a large workspace it is seconds (vbx-m39s.2).
    public var isReloading: Bool { isLoaded && isLoading }
    @Published public private(set) var phase2InFlight = false

    @Published public var surface: ViewSurface = .list {
        didSet {
            guard surface != oldValue else { return }
            recordNavigation()
        }
    }
    /// The hand-set filter, labels, assignees, sort and search.
    ///
    /// An edit to anything but the search text ends an active recipe. A recipe
    /// replaces the filter and the sort wholesale — ``visibleIssues`` ignores
    /// them while one is applied — so a hand edit left beside it would move a
    /// highlight or a header chevron and change nothing in the list. Clearing
    /// here, rather than in each caller, is what lets the sidebar, the terminal
    /// keys, the table header and every "show in list" button write `query`
    /// directly and still be right. The search text is the exception because
    /// it narrows *within* a recipe. See BUGS.md, 2026-12-18 (vbx-53i).
    @Published public var query = IssueQuery() {
        didSet {
            invalidateDerived()
            guard recipeIDs != nil || activeRecipe != nil else { return }
            if !query.sameIgnoringSearch(as: oldValue) { clearRecipe() }
        }
    }

    // MARK: Navigation history
    //
    // Where the user has been, so back and forward can return. See
    // ``NavigationEntry`` for what counts as a position and why plain row
    // selection does not push one.

    /// Visited positions, oldest first, capped at ``navigationHistoryLimit``.
    @Published public internal(set) var navigationHistory: [NavigationEntry] = []

    /// Index into ``navigationHistory`` of where the user is now.
    ///
    /// A cursor rather than a stack pointer: going back moves it down and
    /// leaves the entries above intact, which is the only reason forward has
    /// anywhere to go.
    @Published public internal(set) var navigationCursor: Int = -1

    /// True while an entry is being restored.
    ///
    /// Restoring writes `surface` and `selection`, which are the very things
    /// that record history — without this, going back would record the arrival
    /// as a fresh navigation and forward would be truncated away instantly.
    var isRestoringNavigation = false

    /// True while ``select(id:)`` is deliberately jumping to a bead.
    ///
    /// A jump always records a position of its own and never coalesces: two
    /// bead links followed in quick succession are two deliberate moves, not
    /// one run of browsing.
    var isJumpingToBead = false

    /// When the last selection-driven position was recorded.
    ///
    /// Only used to decide whether a selection continues the previous run —
    /// see ``noteFocusChanged()``.
    var lastSelectionRecordedAt: Date?

    /// The clock the coalescing window is measured against.
    ///
    /// Injected so tests can drive a run of selections deterministically
    /// instead of racing a real interval.
    var navigationClock: () -> Date = Date.init

    /// Workspaces opened recently, for the File menu. Written by
    /// ``open(path:)`` once a load has actually succeeded.
    ///
    /// Defaults to the shared list because the menu is app-wide: every window
    /// contributes to one history. Tests substitute their own so they never
    /// write into real preferences.
    @Published public var recents = RecentWorkspaces.shared

    /// The grants that let a sandboxed build reach a workspace again after a
    /// relaunch (ADR-031). Tests substitute their own, like ``recents``.
    public var bookmarks = WorkspaceBookmarks.shared

    /// Security-scoped access to the open workspace, started for as long as
    /// the session lasts so every write happens under it. Replaced on every
    /// open and dropped on ``close()``.
    public internal(set) var workspaceAccess: WorkspaceAccess?

    /// The only thing that writes bead data. See ``BeadWriter`` for why it
    /// goes through `br` rather than touching the JSONL.
    @Published public var writer = BeadWriter()

    /// Every selected bead. Bound directly to the list's `Table`.
    ///
    /// A set rather than a single id, because the table supports shift- and
    /// command-click. Most of the app still means *one* bead, and reaches for
    /// ``focusedID`` or ``select(id:)`` instead.
    @Published public var selection: Set<Issue.ID> = [] {
        didSet { updateFocus(from: oldValue) }
    }

    /// The one bead the inspector shows and `j`/`k` move between.
    ///
    /// Distinct from the selection because a `Set` has no order: with three
    /// beads selected, "the first" is whichever the hash happens to yield, and
    /// the inspector would appear to jump around. This follows the bead most
    /// recently added instead, which is the one just clicked.
    @Published public private(set) var focusedID: Issue.ID?
    /// The Settings toggles. Each is written to its ``Setting`` key in the
    /// injected `UserDefaults` when it changes, and read back in ``init(defaults:)``
    /// so a window's first open already honours them (vbx-nmm).
    @Published public var terminalKeysEnabled = true {
        didSet { defaults?.set(terminalKeysEnabled, forKey: Setting.terminalKeys.rawValue) }
    }
    @Published public var skipPhase2 = false {
        didSet { defaults?.set(skipPhase2, forKey: Setting.skipPhase2.rawValue) }
    }
    /// bv's not-ready label-class for this workspace, comma-separated as bv's
    /// `--robot-not-ready-labels` takes it (vbx-v71u.7). Per workspace, so it is
    /// stored under the opened path; changing it re-reads readiness at once.
    @Published public private(set) var notReadyLabels = ""
    /// Ids the engine's readiness verdict withholds for a not-ready label.
    /// Never matched against labels here.
    @Published public private(set) var notReady: Set<String> = []
    @Published public private(set) var isWatching = false
    @Published public private(set) var lastReloadAt: Date?
    @Published public private(set) var lastExportPath: String?
    /// Why the last report export failed, shown in the export sheet rather
    /// than as a load error: the workspace itself is fine.
    @Published public private(set) var reportError: String?

    // MARK: Unavailable reports

    /// Why each report the engine could not build is missing, keyed by report.
    ///
    /// **An unavailable report is shown as unavailable, never as an empty
    /// one.** The report's own property holds its empty value meanwhile, so
    /// nothing has to unwrap it, but a view showing it asks
    /// ``unavailableReason(_:)`` first. See ``EngineReport``.
    public internal(set) var unavailable: [EngineReport: String] { get { scope.unavailable } set { scope.unavailable = newValue } }

    /// Why `report` is unavailable, or nil when its last read succeeded.
    public func unavailableReason(_ report: EngineReport) -> String? {
        unavailable[report]
    }

    /// Failures to answer in place of the engine, by report: the seam a test
    /// injects an engine failure through. Consulted by ``fetch(_:_:)``, so a
    /// test proves the call site goes through it rather than past it.
    var injectedFailures: [EngineReport: any Error] = [:]

    /// Held by ``fetch(_:_:)`` before it reads, per report: the seam a test
    /// slows one read down through, to open another workspace while it is in
    /// flight (vbx-2k3f).
    var answerGate: [EngineReport: @MainActor () async -> Void] = [:]

    /// Swallows an injected failure the way every call site did before
    /// vbx-twy — an empty report and nothing on record — so a snapshot can
    /// draw the panel as it looked then, beside the panel as it looks now.
    /// A view's `.task` re-reads during a render, which is why the old look
    /// cannot be had by clearing the reason alone.
    var swallowsInjectedFailures = false

    /// Answers a hybrid search in place of the engine: the seam a test slows
    /// a search down through, to change the query while it is in flight.
    var searchOverride: (@MainActor (String) async -> SearchResults)?

    /// Answers a history walk in place of the engine (the argument is
    /// `refresh`), for the same reason as ``searchOverride``.
    var historyOverride: (@MainActor (Bool) async throws -> HistoryReport)?

    /// The one way the store reads a report it displays.
    ///
    /// Publishes the outcome under `report` — the failure on a throw, nothing
    /// on success — and returns the value, or nil when there is none. A caller
    /// falls back to the report's empty value, which is safe only because the
    /// failure is now on record for the view to show instead of it.
    func fetch<Value>(
        _ report: EngineReport, _ call: () async throws -> Value
    ) async -> Value? {
        // A read that was answered for a workspace since left records nothing
        // and returns nil: its success or failure says nothing about the one
        // now open. A caller still checks ``isCurrent(_:)`` before it
        // publishes, because nil reads as "failed" to one that falls back to
        // the empty value.
        let generation = workspaceGeneration
        // Suspends here in a test, so the workspace can change under a read
        // that has started — the late answer ``isCurrent(_:)`` must refuse.
        if let gate = answerGate[report] { await gate() }
        do {
            if let failure = injectedFailures[report] {
                if swallowsInjectedFailures { return nil }
                throw failure
            }
            let value = try await call()
            guard isCurrent(generation) else { return nil }
            unavailable[report] = nil
            return value
        } catch {
            guard isCurrent(generation) else { return nil }
            unavailable[report] = error.localizedDescription
            return nil
        }
    }

    /// Reads `report` again, through whichever load produces it — the Try
    /// Again of its unavailable state.
    public func retry(_ report: EngineReport) async {
        switch report {
        case .orphans, .hotspots, .clusters, .correlationFeedback:
            await loadHistory(refresh: true)
        case .labelHealth, .labelFlow, .labelAttention, .repos, .triage, .triageFeedback:
            await reload(force: true)
        case .alerts, .baseline:
            await refreshAlerts()
        case .listSignals:
            await loadListSignals()
        case .operationalRisk:
            await loadOperationalRisk()
        case .hygiene:
            await loadHygiene()
        case .priorityHints:
            await loadPriorityHints()
        case .searchPresets:
            await loadSearchPresets()
        case .search:
            await runEngineSearch()
        case .sprints, .sprintForecast:
            await loadSprints()
        case .capacity:
            await loadCapacity()
        case .recipes:
            await loadRecipes()
        case .revisions:
            await loadRevisions()
        case .causality, .fileLookup, .patch, .unblocks, .dependencyCheck, .whatIf,
            .cloudflareInstructions, .beadForecast:
            // Read for one bead, path or commit, so the view that asked
            // repeats its own question.
            break
        }
    }

    // MARK: Correlation
    //
    // History is loaded on demand rather than with the workspace: walking the
    // object store is the most expensive thing the engine does, and most
    // sessions never open the History view at all.
    @Published public private(set) var history: HistoryReport = .empty {
        didSet {
            linkedCommits = history.allCommits
            invalidateDerived()
        }
    }
    /// `history.allCommits`, sorted once when the history is published rather
    /// than on every read — a view reads it on every body evaluation.
    public private(set) var linkedCommits: [(bead: String, commit: CorrelatedCommit)] = []
    @Published public private(set) var orphans: OrphanReport = .empty
    @Published public private(set) var hotspots: FileHotspots = .empty
    @Published public private(set) var clusters: BeadClusters = .empty
    @Published public private(set) var feedback: CorrelationFeedbackReport = .empty
    @Published public private(set) var historyLoaded = false { didSet { invalidateDerived() } }

    /// Whether this store walks git of its own accord.
    ///
    /// True in the app: the report is wanted before anything asks for it. The
    /// test suite turns it off for the stores whose subject is something else,
    /// the same bargain ``skipPhase2`` strikes — dozens of stores opening at
    /// once, each starting a git walk, is contention the harness pays for and
    /// learns nothing from. The History view's own `loadHistory()` is not gated
    /// by this, so a view that asks still gets an answer.
    @Published public var loadsHistoryEagerly = true

    /// The walk in flight, so opening another workspace can cancel it.
    private var historyTask: Task<Void, Never>?

    /// The `HEAD`s the uncommitted marks and the history report were last
    /// refreshed for, as the engine resolved them; nil when unknown. A `.git`
    /// event that leaves them equal changes neither (vbx-s58).
    private var refreshedHeads: [String]?

    /// How many `.git` events found a `HEAD` moved and refreshed, for tests.
    private(set) var headRefreshes = 0

    /// Bumped by every open. A walk carries the generation it started under and
    /// publishes nothing if that is no longer the current one.
    private var historyGeneration = 0
    /// Counts opens. A loader that awaits the engine compares it before
    /// publishing, so an answer for the workspace being left is never shown
    /// against the one just opened. History has its own, which also moves
    /// on a reload.
    private(set) var workspaceGeneration = 0
    /// A refresh asked for while a walk was running. The walk reads the
    /// repository once, so a commit that lands mid-walk is not in its report;
    /// the request is kept and the walk runs again when this one finishes,
    /// rather than being dropped at the `historyLoading` guard.
    private var historyRefreshPending = false
    /// A search asked for while one was running: the inputs changed, so the
    /// running search is answering a stale question. See ``runEngineSearch()``.
    private var searchRerunPending = false
    @Published public private(set) var historyLoading = false
    /// Why history is unavailable — most often "not a git repository".
    @Published public private(set) var historyError: String?

    // MARK: Time travel
    //
    // Time travel is an overlay rather than a mode switch: the workspace's own
    // analysis stays on the current bead set, and the chosen revision supplies
    // a comparison. Swapping the loaded set wholesale would leave every metric
    // describing a graph that is no longer on screen.
    @Published public private(set) var revisions: RevisionList = .empty
    @Published public private(set) var timeTravel: TimeTravelDiff = .empty
    /// The historical bead set, for showing a bead as it was.
    @Published public private(set) var pastIssues: [String: Issue] = [:]
    @Published public private(set) var timeTravelLoading = false
    /// Why the last attempt to travel failed. This is the scrubber's own error,
    /// shown beside it: `historyError` belongs to the History view and is not on
    /// screen where the user asked for the comparison (vbx-dma).
    @Published public private(set) var timeTravelError: String?

    // MARK: Static site export
    public private(set) var siteBundle: SiteBundle { get { scope.siteBundle } set { scope.siteBundle = newValue } }
    public private(set) var sitePreview: SitePreview { get { scope.sitePreview } set { scope.sitePreview = newValue } }
    public private(set) var siteDeployment: SiteDeployment { get { scope.siteDeployment } set { scope.siteDeployment = newValue } }
    @Published public private(set) var siteBusy = false
    public private(set) var siteError: String? { get { scope.siteError } set { scope.siteError = newValue } }

    // MARK: Repositories
    public private(set) var repos: RepoList { get { scope.repos } set { scope.repos = newValue; invalidateDerived() } }
    /// Repositories the list is narrowed to. Empty means all of them.
    @Published public var repoFilter: Set<String> = [] { didSet { invalidateDerived() } }

    // MARK: Search
    //
    // The scope bar's mode. `.text` is the default because it is what the
    // fuzzy search in `IssueQuery` already approximates; hybrid is a
    // deliberate choice, because it reorders by things other than the words
    // you typed.
    @Published public var searchMode: SearchMode = .text { didSet { invalidateDerived() } }
    @Published public var searchPreset: String = "default"
    @Published public var searchWeights: SearchWeights?
    /// bv's `--search-min-score` for hybrid search: hits whose raw text
    /// similarity is below it are dropped before re-ranking. Nil — the
    /// default — is no threshold, which is what search did before it existed.
    /// Per window, like the mode and the preset beside it in the scope bar.
    @Published public var searchMinScore: Double? { didSet { invalidateDerived() } }
    @Published public private(set) var searchPresets: SearchPresetList = .empty
    public private(set) var searchResults: SearchResults { get { scope.searchResults } set { scope.searchResults = newValue; invalidateDerived() } }
    @Published public private(set) var searchInFlight = false

    // MARK: Sprints
    public private(set) var sprints: SprintList { get { scope.sprints } set { scope.sprints = newValue } }
    public private(set) var burndown: Burndown { get { scope.burndown } set { scope.burndown = newValue } }
    public private(set) var capacity: Capacity { get { scope.capacity } set { scope.capacity = newValue } }
    /// The selected sprint's per-bead ETAs.
    public private(set) var sprintForecast: SprintForecast { get { scope.sprintForecast } set { scope.sprintForecast = newValue } }
    public private(set) var sprintError: String? { get { scope.sprintError } set { scope.sprintError = newValue } }
    /// Which sprint the dashboard is showing. Empty means the active one.
    public var selectedSprintID: String { get { scope.selectedSprintID } set { scope.selectedSprintID = newValue } }
    @Published public var capacityAgents: Int = 1

    // MARK: Recipes
    @Published public private(set) var recipes: RecipeList = .empty
    /// The recipe currently applied, if any.
    @Published public private(set) var activeRecipe: Recipe?
    /// The ids that recipe selected, in its order. Nil when none is applied.
    @Published public private(set) var recipeIDs: [String]? { didSet { invalidateDerived() } }
    @Published public private(set) var recipeTruncated = false

    // MARK: Alerts
    public private(set) var alerts: AlertReport { get { scope.alerts } set { scope.alerts = newValue } }
    /// The alert report with no filter applied, kept beside `alerts`: the
    /// pickers' choices, the empty state and the announced set come from this.
    public private(set) var unfilteredAlerts: AlertReport { get { scope.unfilteredAlerts } set { scope.unfilteredAlerts = newValue } }
    /// Critical alerts already seen by the last good unfiltered read; nil
    /// before the first one.
    private var announcedCriticalIDs: Set<String>? { get { scope.announcedCriticalIDs } set { scope.announcedCriticalIDs = newValue } }
    /// Replaces the system notification centre in tests.
    var alertDelivery: (([HealthAlert]) async -> Void)?
    public private(set) var baseline: BaselineInfo { get { scope.baseline } set { scope.baseline = newValue } }
    @Published public var alertSeverityFilter: AlertSeverity?
    @Published public var alertTypeFilter: String?
    @Published public var alertLabelFilter: String?
    /// Deliver critical alerts as notifications while watching.
    @Published public var notifyOnCriticalAlerts = false {
        didSet { defaults?.set(notifyOnCriticalAlerts, forKey: Setting.notifyOnCriticalAlerts.rawValue) }
    }

    private let engine = BeadsEngine()
    private let watcher = FileWatchService()

    /// Watches `.git` so a commit made outside vbx is noticed.
    ///
    /// The bead file does not change when someone commits — `HEAD` moves and
    /// every dirty bead becomes clean while the export sits untouched. The
    /// existing watch would never fire, and the list would keep marking rows
    /// that are now committed.
    private let gitWatcher = FileWatchService()

    /// Whether the repository watch is running.
    ///
    /// Exposed because the interesting case is it being *off*: a workspace in
    /// no repository must not leave the previous workspace's `.git` watch
    /// running, and nothing observable from outside says so otherwise.
    var isWatchingGit: Bool { gitWatcher.isWatching }
    private let notifier = AlertNotifier()
    private var spotlightTask: Task<Void, Never>?
    private var triageNeedsRefresh = false
    /// Unblocks lists already reported by the plan and triage, so the inspector
    /// can show the count immediately instead of flashing 0 while an async
    /// round-trip resolves.
    private var unblocksCache: [String: [String]] = [:]

    /// Bumped each time a load or reload finishes rebuilding the derived data.
    /// A view holding a per-bead report in `@State` keys its `.task` on this
    /// as well as the bead id: a reload drops the per-bead fetches from
    /// ``unblocksCache``, and the same bead staying selected would otherwise
    /// never refetch (vbx-5ug).
    @Published public private(set) var reloadStamp = 0

    /// The preference keys of the persisted Settings toggles.
    public enum Setting: String {
        case terminalKeys = "settings.terminalKeysEnabled"
        case skipPhase2 = "settings.skipPhase2"
        case notifyOnCriticalAlerts = "settings.notifyOnCriticalAlerts"
        /// A prefix: the key proper is per workspace, see ``notReadyLabelsKey(for:)``.
        case notReadyLabelsPrefix = "settings.notReadyLabels"
    }

    /// Where the Settings toggles persist; nil keeps them in memory only.
    private let defaults: UserDefaults?

    /// - Parameter defaults: the preferences the Settings toggles are read from
    ///   and written to. The app passes `.standard`; the default of nil keeps a
    ///   store's toggles in memory, so a test setting `skipPhase2` cannot leak
    ///   into another test or into real preferences.
    public init(defaults: UserDefaults? = nil) {
        self.defaults = defaults
        if let defaults {
            terminalKeysEnabled =
                defaults.object(forKey: Setting.terminalKeys.rawValue) as? Bool ?? true
            skipPhase2 = defaults.bool(forKey: Setting.skipPhase2.rawValue)
            notifyOnCriticalAlerts = defaults.bool(forKey: Setting.notifyOnCriticalAlerts.rawValue)
        }
    }

    public var isLoaded: Bool { info != nil }

    /// Whether the toolbar's "Search beads" field is on screen, so Find… (⌘F)
    /// has something to focus.
    ///
    /// The field is attached to the whole window, so it follows what the
    /// detail pane shows rather than the surface: every surface shows it, and
    /// the empty, loading and load-error states do not.
    public var isSearchFieldPresent: Bool { isLoaded && loadError == nil }

    /// Issues after the active recipe or filter, search and sort.
    ///
    /// A recipe replaces the filter and the sort — that is what applying one
    /// means — but the search box still narrows, because searching within a
    /// recipe's results is the obvious thing to want and losing the recipe on
    /// the first keystroke is not.
    ///
    /// Memoised: every input is a published property whose `didSet` clears the
    /// cache, and views read this several times per `body`.
    public var visibleIssues: [Issue] {
        if let cached = derived.visible { return cached }
        visibleIssuesComputeCount += 1
        let computed = narrowToRepos(unfilteredVisibleIssues)
        derived.visible = computed
        return computed
    }

    private var unfilteredVisibleIssues: [Issue] {
        // Hybrid search replaces the ordering entirely: its whole point is to
        // rank by things other than the words typed, so re-sorting afterwards
        // would discard the ranking that was asked for.
        if isUsingEngineSearch {
            let byID = issuesByID
            return searchResults.rankedIDs.compactMap { byID[$0] }
        }
        guard let recipeIDs else {
            return query.apply(
                to: issues, actionable: actionable, metrics: metrics, commits: commitCounts,
                signals: listSignals, searchKeys: scope.searchKeys)
        }
        let byID = issuesByID
        let selected = recipeIDs.compactMap { byID[$0] }
        guard !query.searchText.isEmpty else { return selected }
        return IssueQuery.rank(selected, query: query.searchText, keys: scope.searchKeys)
    }

    /// Narrows to the selected repositories, if any are selected.
    ///
    /// Applied last, on top of whatever chose the set — so a recipe, a search
    /// and a repository selection compose instead of overriding each other.
    private func narrowToRepos(_ candidates: [Issue]) -> [Issue] {
        guard !repoFilter.isEmpty, repos.isWorkspace else { return candidates }
        return candidates.filter { issue in
            guard let repo = repos.repo(owning: issue.id) else { return false }
            return repoFilter.contains(repo.name)
        }
    }

    /// The repository a bead belongs to, in a multi-repository workspace.
    public func repo(of id: Issue.ID) -> RepoInfo? {
        repos.repo(owning: id)
    }

    /// True when this bead sits on a dependency that crosses repositories.
    public func isCrossRepo(_ id: Issue.ID) -> Bool {
        repos.crossRepoIDs.contains(id)
    }

    /// Toggles one repository in the filter.
    public func toggleRepo(_ name: String) {
        if repoFilter.contains(name) {
            repoFilter.remove(name)
        } else {
            repoFilter.insert(name)
        }
    }

    /// The bead the inspector shows: the focused one, not "the first
    /// selected", which a `Set` cannot meaningfully offer.
    public var selectedIssue: Issue? {
        guard let focusedID else { return nil }
        return issuesByIDStore[focusedID]
    }

    /// Every selected bead, in on-screen order.
    public var selectedIssues: [Issue] {
        let byID = issuesByID
        return orderedSelection().compactMap { byID[$0] }
    }

    public var issuesByID: [String: Issue] { issuesByIDStore }

    /// Bead titles keyed by id, for linkifying ids mentioned in prose.
    ///
    /// Deliberately tolerant of a duplicate id — a multi-repository workspace
    /// can carry one — because a tooltip is not worth trapping over.
    public var beadTitles: [String: String] {
        beadTitlesStore
    }

    // MARK: - Automation entry points

    /// Handles a `vbx://` URL, opening a workspace and selecting a bead.
    ///
    /// Returns whether anything was acted on, so a caller can fall back to the
    /// system for a URL that was not ours.
    @discardableResult
    public func open(url: URL) async -> Bool {
        guard let workspace = BeadURL.workspace(in: url) ?? BeadURL.bead(in: url).map({ _ in "" })
        else { return false }

        // A workspace switch has to finish before the bead can be selected —
        // the bead may not exist until it does.
        if !workspace.isEmpty, workspace != info?.source {
            await open(path: workspace)
        }
        if let bead = BeadURL.bead(in: url) {
            return select(id: bead)
        }
        return !workspace.isEmpty
    }

    /// Handles a Spotlight activation.
    ///
    /// Only for a bead of *this* window's workspace: an activation names its
    /// workspace, and the app routes one for another to the window holding it
    /// (``SpotlightRouter``).
    @discardableResult
    public func openSpotlightItem(_ userInfo: [AnyHashable: Any]) -> Bool {
        guard let target = SpotlightIndexer.target(from: userInfo),
            target.workspace == info?.source
        else { return false }
        return select(id: target.id)
    }

    /// Selects the bead of a pending Spotlight activation if it is for this
    /// workspace, and clears it. Returns whether it did.
    @discardableResult
    public func claimPendingSpotlightItem() -> Bool {
        guard let target = SpotlightRouter.pending, target.workspace == info?.source
        else { return false }
        SpotlightRouter.pending = nil
        return select(id: target.id)
    }

    /// Publishes the loaded beads to Spotlight, off the load path: the reload
    /// does not wait for the index, only for its own place in the queue.
    public func updateSpotlightIndex() {
        guard let info else { return }
        let issues = issues
        let source = info.source
        let previous = spotlightTask
        spotlightTask = Task.detached(priority: .utility) {
            await previous?.value
            await SpotlightIndexer.shared.index(issues, workspace: source)
        }
    }

    /// Selects `id` alone, if the workspace holds it. Returns whether it did.
    ///
    /// *Replaces* the selection rather than extending it. Every caller — an
    /// inline bead link, a `vbx://` URL, a Spotlight hit, a drilldown from the
    /// flow matrix, alerts or the sprint critical path — means "show me this
    /// one", and adding to a selection the user built by hand would be a
    /// surprising way to answer that.
    ///
    /// The membership guard is what keeps a stale reference — in prose, or in
    /// a URL from outside the app — from clearing the current selection.
    /// Open one label's beads in the list.
    ///
    /// Labels is one of the surfaces that no longer offers a filter control, so
    /// it is worth being explicit that this is not that control: it narrows to
    /// the label and clears the status filter to set up the view it is
    /// navigating *to*. Hiding a picker on a surface does not make the query
    /// read-only there.
    ///
    /// It lives here rather than in the button that calls it so the sequence
    /// can be tested — a test that re-typed these three lines would agree with
    /// itself no matter what the button did.
    public func showLabelInList(_ label: String) {
        query.labels = [label]
        query.filter = .all
        surface = .list
    }

    /// Follow a link to a bead: select it and show it in the list.
    ///
    /// The one navigation rule for every bead link in the app. A bead that is
    /// not in the workspace selects nothing and leaves the surface alone.
    @discardableResult
    public func openBead(_ id: String) -> Bool {
        guard select(id: id) else { return false }
        surface = .list
        return true
    }

    @discardableResult
    public func select(id: String) -> Bool {
        guard issuesByIDStore[id] != nil else { return false }
        // Jumping, not browsing: the position being left keeps the bead it was
        // recorded with, and the arrival is pushed as a position of its own so
        // back returns to where the jump started.
        isJumpingToBead = true
        selection = [id]
        isJumpingToBead = false
        recordNavigation()
        // A jump ends any run of browsing: the next selection is a fresh move
        // and records its own position rather than replacing this one.
        lastSelectionRecordedAt = nil
        return true
    }

    /// True when `id` is part of the selection.
    public func isSelected(_ id: Issue.ID) -> Bool { selection.contains(id) }

    /// The ids as a single line, in on-screen order, joined with `", "`.
    ///
    /// Pure, so the joining and the ordering can be tested without a
    /// pasteboard.
    public func idList(for ids: Set<Issue.ID>) -> String {
        orderedSelection(ids).joined(separator: ", ")
    }

    /// Puts the ids on the general pasteboard.
    ///
    /// Returns what was written, or nil when there was nothing to write —
    /// copying an empty string would silently replace whatever the user had
    /// on the clipboard with nothing.
    @discardableResult
    public func copyIDs(_ ids: Set<Issue.ID>) -> String? {
        let text = idList(for: ids)
        guard !text.isEmpty else { return nil }
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
        return text
    }

    /// Keeps ``focusedID`` pointing at something sensible as the set changes.
    private func updateFocus(from previous: Set<Issue.ID>) {
        if let added = selection.subtracting(previous).first {
            // Newly added wins: it is the row the user just clicked.
            focusedID = added
        } else if let current = focusedID, !selection.contains(current) {
            // The focused bead was deselected. Anything still selected will
            // do; nothing selected means nothing focused.
            focusedID = selection.first
        } else if selection.isEmpty {
            focusedID = nil
        }
        noteFocusChanged()
    }

    /// The selected ids in the order they appear on screen.
    ///
    /// A `Set` is unordered, so anything user-visible built from the selection
    /// — a copied list of ids, a count read aloud — has to impose an order or
    /// it changes between identical actions.
    public func orderedSelection(_ ids: Set<Issue.ID>? = nil) -> [Issue.ID] {
        let wanted = ids ?? selection
        guard !wanted.isEmpty else { return [] }
        var ordered = visibleIssues.map(\.id).filter { wanted.contains($0) }
        // Anything selected but not currently visible — the filter changed
        // under it — still belongs in the list, sorted so the result is
        // reproducible.
        let missing = wanted.subtracting(ordered).sorted()
        ordered.append(contentsOf: missing)
        return ordered
    }

    // MARK: - Loading

    /// Whether `path` would open, asked without loading it.
    ///
    /// Routed through ``OpenPanelGuard/engineProbe(_:)`` rather than calling
    /// the engine again here, so launch discovery, the Open panel and the
    /// loader all answer from one predicate. A probe that could not answer
    /// counts as "no".
    static func canOpen(_ path: String) -> Bool {
        OpenPanelGuard.engineProbe(path).canOpen
    }

    /// Opens whichever workspace launch should land on, or none.
    ///
    /// Candidates, in order: a path argument, `VBX_WORKSPACE`, the most
    /// recently opened workspaces, and finally the current directory.
    ///
    /// Each is *probed* rather than opened. Launched from the Dock or Finder a
    /// GUI app's current directory is `/`, which holds no beads, so attempting
    /// it set ``loadError`` and every launch opened onto "Could not open
    /// workspace" before the user had asked for anything. `loadError` means
    /// *you pointed at something and it did not work*; discovery pointing at
    /// nothing is not that. When no candidate probes openable this opens
    /// nothing and leaves `loadError` nil, and the "No workspace open" empty
    /// state — with its Choose Workspace… button — appears on its own.
    public func openInitialWorkspace() async {
        await openInitialWorkspace(
            arguments: Array(CommandLine.arguments.dropFirst()),
            environment: ProcessInfo.processInfo.environment,
            currentDirectory: FileManager.default.currentDirectoryPath,
            probe: grantedProbe)
    }

    /// - Parameter probe: injected so tests can drive discovery without a
    ///   workspace on disk for every candidate.
    func openInitialWorkspace(
        arguments: [String],
        environment: [String: String],
        currentDirectory: String,
        probe: (String) -> Bool
    ) async {
        // Flags are dropped: a Finder or Xcode launch adds its own, and none
        // of them name a workspace.
        let requested = [
            arguments.first { !$0.hasPrefix("-") },
            environment["VBX_WORKSPACE"],
        ].compactMap { $0 }

        // All the recents rather than only the newest: a list whose head has
        // been deleted should still return the user to where they were, and
        // `entries` has already dropped the paths that no longer exist.
        let candidates = requested + recents.entries.map(\.path) + [currentDirectory]

        if let openable = candidates.first(where: probe) {
            await open(path: openable)
            return
        }

        // Nothing opened — but a path the user named on the command line or in
        // the environment is still something they pointed at, so it is worth an
        // error rather than silence. Only when it exists: an argument that is
        // not a path at all is launch noise, not a request.
        if let named = requested.first(where: { FileManager.default.fileExists(atPath: $0) }) {
            await open(path: named)
            return
        }

        loadError = nil
        operationError = nil
    }

    /// Opens the workspace a restored window was showing, or nothing.
    ///
    /// Same rule as discovery: the user did not choose this path *this* launch,
    /// so a workspace that has since moved leaves the window in the neutral
    /// empty state rather than reporting a failure nobody asked for.
    public func openRestoredWorkspace(path: String) async {
        await openRestoredWorkspace(path: path, probe: grantedProbe)
    }

    /// ``canOpen(_:)`` with the path's grant started: in a sandbox, a
    /// remembered workspace cannot even be probed until its bookmark is
    /// resolved (ADR-031).
    var grantedProbe: (String) -> Bool {
        { [bookmarks] path in bookmarks.withAccess(path) { Self.canOpen(path) } }
    }

    func openRestoredWorkspace(path: String, probe: (String) -> Bool) async {
        guard probe(path) else {
            loadError = nil
            operationError = nil
            return
        }
        await open(path: path)
    }

    public func presentOpenPanel() {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = true
        panel.allowsMultipleSelection = false
        panel.message = "Choose a project folder, a .beads directory, or a bead data file."
        panel.prompt = "Open"
        // Held for the panel's lifetime: `delegate` is unowned, and the guard
        // is also the probe cache, so it must not be collected mid-browse.
        let guardDelegate = OpenPanelGuard()
        panel.delegate = guardDelegate
        defer { panel.delegate = nil }
        guard panel.runModal() == .OK, let url = panel.url else { return }
        // The panel's URL is the grant; keep it so a relaunch can reopen the
        // workspace without asking again (ADR-031).
        bookmarks.remember(url)
        Task { await open(path: url.path) }
    }

    public func open(path: String) async {
        isLoading = true
        loadError = nil
        operationError = nil
        defer { isLoading = false }

        // Captured before the swap: the resolved source is what identifies a
        // workspace, so this is what says whether the filters below belong to
        // the workspace being left or the one being opened.
        let previousSource = info?.source
        // Before anything else: a walk started for the previous workspace must
        // not publish into this one, and cancelling is not enough on its own
        // because it may already be past its last cancellation point.
        historyGeneration &+= 1
        workspaceGeneration &+= 1
        historyTask?.cancel()
        // Every open, whether it then succeeds or fails: nothing the store
        // held for the workspace being left describes this one, and a failed
        // open leaves no workspace for it to describe.
        replaceWorkspaceScope()
        // Started before the engine reads anything and held for the session,
        // so its in-process writes and `br`'s run with the grant active
        // (ADR-031). Assigning releases the previous workspace's.
        workspaceAccess = bookmarks.access(path)

        do {
            // The app links a commit naming any of the workspace's br-minted
            // ids, which bv's own patterns miss; bv needs --id-pattern for
            // that, and the app has no command line (ADR-027, vbx-znj).
            let info = try await engine.open(
                path: path, skipPhase2: skipPhase2, idPatternsFromPrefix: true)
            self.info = info
            // Before refreshAll, so the first render of the new workspace is
            // already unfiltered rather than briefly showing someone else's
            // filters — or nothing at all.
            if info.source != previousSource {
                resetWorkspaceFilters()
                // The report describes a repository, and this is a different
                // one. Left in place it would be the previous workspace's
                // commits shown against these beads — and for a workspace with
                // no repository at all, where no walk runs to overwrite it, it
                // would simply stay.
                resetHistory()
                // The same goes for time travel: the revisions are the
                // previous repository's commits, and a comparison in progress
                // describes its beads. Left in place, a workspace opened after
                // a single repository offered that repository's commits
                // (vbx-bcq). The scrubber reloads per source.
                revisions = .empty
                clearTimeTravel()
            }
            // This workspace's stored not-ready labels, before the first
            // readiness read, so the badges are right on open.
            notReadyLabels =
                defaults?.string(forKey: Self.notReadyLabelsKey(for: RecentWorkspaces.standardized(path))) ?? ""
            try await refreshAll()
            // Positions name beads, and the previous workspace's beads do not
            // exist in this one.
            resetNavigationHistory()
            // Recorded only once the open has succeeded: a path that failed to
            // load is not somewhere the user has been, and offering it again
            // in the menu would just reproduce the error.
            recents.record(path)
            openedPath = RecentWorkspaces.standardized(path)
            // A workspace with no repository does not offer History, and the
            // user may have been on it when they opened this one. Left alone,
            // `surface` would name a view nothing offers — hidden from every
            // control and still rendered, which is a worse bug than the one
            // hiding it fixes.
            if !availableSurfaces.contains(surface) {
                surface = .list
            }
            // Loaded here rather than from the sidebar section that shows
            // them: that view renders before any workspace has, so its `.task`
            // ran while `isLoaded` was still false, returned early, and never
            // ran again. The recipes existed the whole time and the list was
            // always empty.
            await loadRecipes()
            // Likewise the sprints: their view's `.task` has no id, so it does
            // not rerun on a switch and would keep drawing the last
            // workspace's (vbx-thv).
            await loadSprints()
            startWatching()
            await noteRefreshedHeads()
            await refreshDirtyState()
            // In the background: the report is wanted by more than the History
            // view now, and waiting for git here would make every open wait for
            // it.
            startHistoryWalk(refresh: true)
            if !skipPhase2 { await computePhase2() }
        } catch {
            stopWatching()
            self.loadError = error.localizedDescription
            self.info = nil
            self.openedPath = nil
            self.workspaceAccess = nil
            self.issues = []
            self.metrics = .empty
            self.listSignals = nil
            self.operationalRisk = nil
            self.hygiene = nil
            self.priorityHints = nil
            self.actionable = []
            self.deferred = []
            self.notReady = []
            self.plan = .empty
            self.edges = []
            // Nothing below belongs to a workspace that is now not open.
            resetWorkspaceFilters()
            resetHistory()
        }
    }

    /// Re-reads the source. When the engine reports the data hash unchanged,
    /// nothing is republished — this is what makes watching cheap enough to
    /// leave on.
    @discardableResult
    public func reload(force: Bool = false) async -> Bool {
        guard isLoaded else { return false }
        // `isLoading` is raised only once the hash says something changed: a
        // file-watch event on an unchanged workspace publishes nothing, where
        // flipping it true and false would re-evaluate every observing body
        // twice for no new content. See vbx-x7b.
        var isMarkedLoading = false
        defer { if isMarkedLoading { isLoading = false } }
        do {
            let fresh = try await engine.reload()
            if info != fresh { info = fresh }
            // Every assignment to a @Published publishes, equal or not.
            if operationError != nil { operationError = nil }
            // Before the hash gate: a workspace can gain or lose a member
            // without its bead set changing, and the watch has to follow the
            // membership either way or the new member is never heard from.
            if isWatching, watcher.paths != fresh.watchDirectories {
                startBeadWatch()
            }
            // Likewise the repositories: a new member brings its own `.git`.
            if isWatching, gitWatcher.paths != gitWatchDirectories {
                startGitWatch()
            }
            guard fresh.changed || force else { return false }
            isLoading = true
            isMarkedLoading = true

            try await refreshAll()
            // Recipes live in the workspace, so one can be added or removed by
            // an edit on disk — the same reason the beads themselves are
            // re-read here.
            await loadRecipes()
            await reapplyActiveRecipe()
            // Sprint files are workspace data like any other, so an edit on
            // disk has to reach the dashboard (vbx-thv).
            await loadSprints()
            if !skipPhase2 { await computePhase2() }
            // Every correlation attribution was computed against the old bead
            // set, so the report is stale. It is marked unloaded and a walk
            // is started in the background (not awaited, so the reload is not
            // held up by git): the commit-count column and the History view
            // both need the report, and nothing else restarts it — a `br`
            // write touches no `.git`, so no git event follows.
            historyLoaded = false
            await noteRefreshedHeads()
            startHistoryWalk(refresh: true)
            lastReloadAt = Date()
            // Every write reloads, so this is where an edit made in vbx becomes
            // visible as uncommitted — and where an external `br` run does too.
            await refreshDirtyState()
            return true
        } catch {
            operationError = error.localizedDescription
            return false
        }
    }

    // MARK: - Watching

    /// Starts live reload for the currently open workspace.
    ///
    /// Aimed at whatever is open *now*, every time. It used to return early
    /// while a watch was already running, which is right for the workspace it
    /// was started on and wrong for the next one: opening a second workspace
    /// left the stream on the first, so nothing written to the open one ever
    /// arrived. Everything else looked correct — loaded, listed, and reporting
    /// that it was watching — which is why it read as "vbx does not pick up
    /// external changes" rather than as anything to do with switching
    /// workspaces. Opening the demo and then a real workspace is enough to
    /// reach it. See vbx-d9p.
    ///
    /// Restarting is cheap, and `FileWatchService.start` stops its own stream
    /// first, so this is safe to call again for the same source.
    public func startWatching() {
        guard info != nil else { return }
        startBeadWatch()
        startGitWatch()
        isWatching = watcher.isWatching
    }

    /// Points the repository watch at every git directory behind the open
    /// workspace.
    ///
    /// A commit does not touch the export, so the bead watch cannot see one.
    /// This does — and only the dirty state is recomputed, because nothing
    /// about the beads themselves has changed.
    private func startGitWatch() {
        let directories = gitWatchDirectories
        guard !directories.isEmpty else {
            // The workspace being opened is in no repository. Left running,
            // the previous workspace's `.git` watch would go on recomputing
            // this one's dirty state against a repository it is not in.
            gitWatcher.stop()
            return
        }
        gitWatcher.start(directories: directories) { [weak self] in
            Task { @MainActor in await self?.gitDidChange() }
        }
    }

    /// Answers an event from the repository watch.
    ///
    /// **Only a `HEAD` that moved is acted on** (vbx-s58). The watch covers
    /// each `.git` directory recursively, and most of what happens there moves
    /// nothing: `git status` rewriting the index (IDEs and shell prompts poll
    /// it), a fetch, gc, a commit in another worktree of the same repository —
    /// the normal way of working in this one. Each used to re-decode every
    /// bead at `HEAD` and re-walk the whole history, and because the engine is
    /// an actor, every other call for the window queued behind the walk.
    ///
    /// So the engine is asked the cheap question first — which commit each
    /// `HEAD` resolves to — and the answer is compared with the one the last
    /// refresh was built for. A failure to answer is treated as a move: the
    /// expensive path is the safe one.
    func gitDidChange() async {
        guard isLoaded else { return }
        let heads = try? await engine.headRevisions()
        if let heads, heads == refreshedHeads { return }
        refreshedHeads = heads
        headRefreshes += 1
        await refreshDirtyState()
        // A commit changes which commits are attributed to which beads, so
        // the report describes a repository that no longer exists. Re-walked
        // rather than marked stale: the whole point of this watch is that
        // nothing has to ask.
        startHistoryWalk(refresh: true)
    }

    /// Records the `HEAD`s a refresh is about to be built for. Taken
    /// *before* the refresh, so a `HEAD` that moves during it reads as a
    /// change at the next event rather than being missed.
    private func noteRefreshedHeads() async {
        refreshedHeads = try? await engine.headRevisions()
    }

    /// The git directories a commit can move for this workspace.
    ///
    /// The repository the workspace root is in, plus — for a multi-repository
    /// workspace — each member's own, which the engine names because it owns
    /// membership. A member is normally a repository of its own, and a commit
    /// in it used to leave its uncommitted marks standing (vbx-d1c).
    /// Deduplicated on the resolved path: a member inside the root repository
    /// names the same `.git` the root does.
    var gitWatchDirectories: [String] {
        var directories: [String] = []
        var seen: Set<String> = []
        for directory in info?.gitWatchPaths ?? [] {
            let key = URL(fileURLWithPath: directory).resolvingSymlinksInPath().standardizedFileURL.path
            if seen.insert(key).inserted { directories.append(directory) }
        }
        return directories
    }

    /// The directories the repository watch is following, for tests.
    var watchedGitDirectories: [String] { gitWatcher.paths }

    /// Points the bead watch at every directory the engine reads from.
    ///
    /// For a multi-repository workspace the source is `.bv/workspace.yaml`,
    /// and watching only its directory meant an edit to any member's beads —
    /// or to the root's `feedback.json` — never reloaded anything (vbx-zot).
    /// The list comes from the engine, which knows the members; reloads stay
    /// gated on its hash, so a busy member costs a hash and nothing more.
    private func startBeadWatch() {
        guard let directories = info?.watchDirectories, !directories.isEmpty else {
            // Nothing to follow here, and a stream left on the previous
            // workspace would be vbx-d9p again.
            watcher.stop()
            isWatching = false
            return
        }
        watcher.start(directories: directories) { [weak self] in
            Task { @MainActor in
                await self?.reload()
            }
        }
        isWatching = watcher.isWatching
    }

    /// The directories the bead watch is following, for tests.
    var watchedDirectories: [String] { watcher.paths }

    public func stopWatching() {
        watcher.stop()
        gitWatcher.stop()
        isWatching = false
    }

    /// The repository the workspace is in, or nil when it is in none.
    ///
    /// Walks up from the workspace rather than testing `<workspace>/.git`,
    /// because a `.beads` directory in a *subdirectory* of a repository is in
    /// that repository — and History works there. Testing one level would call
    /// it "no repository" and hide a surface that would have worked, which is
    /// the more annoying of the two possible mistakes.
    ///
    /// `.git` is accepted as a **file** as well as a directory: that is what it
    /// is inside a git worktree or a submodule, where it holds a `gitdir:`
    /// pointer. This repository's own discipline puts every session in a
    /// worktree, so the file form is the common case here, not an exotic one.
    ///
    /// Synchronous and cheap — a handful of `stat` calls up a path that is
    /// rarely deep. The alternative, asking the engine for revisions, is exact
    /// but loaded lazily, so "no revisions yet" and "no repository" would be
    /// the same answer until the load had run: absent read as zero, which is
    /// the trap ADR-015 exists to avoid.
    public var gitRepositoryRoot: String? {
        guard let workspace = workspaceDirectory else { return nil }
        var directory = URL(fileURLWithPath: workspace).standardizedFileURL
        let manager = FileManager.default
        while true {
            let dot = directory.appendingPathComponent(".git")
            if manager.fileExists(atPath: dot.path) { return directory.path }
            let parent = directory.deletingLastPathComponent().standardizedFileURL
            // `/` is its own parent; stopping on that is what ends the walk.
            if parent.path == directory.path { return nil }
            directory = parent
        }
    }

    /// Whether this workspace has a repository behind it at all.
    public var hasGitRepository: Bool { gitRepositoryRoot != nil }

    /// Why time travel is not offered here, or nil when it is.
    ///
    /// Not a failure, so never an entry in ``unavailable``: both are normal
    /// states the engine would throw for, and they are guarded before the call
    /// rather than shown as "Revisions unavailable" with a retry that cannot
    /// help.
    ///
    /// **A multi-repository workspace has no time travel** (ADR-028,
    /// vbx-bcq). A member is normally its own repository, so a revision names
    /// a commit in at most one of them; the engine refuses the scrubber's
    /// `revisions` and every snapshot but `HEAD` there. Before, the scrubber
    /// offered the root repository's commits to `.bv/workspace.yaml` and a
    /// comparison read that file as the beads, so every bead showed as new.
    /// The engine's `diff` now answers a workspace per member, as bv's
    /// `--diff-since` does (vbx-q8hg), but with no revisions to pick from the
    /// app never asks it.
    public var timeTravelUnavailableReason: String? {
        if info?.kind == .workspace {
            return "Time travel compares one repository's history, and this workspace spans several"
        }
        if !hasGitRepository {
            return "This workspace is not in a git repository"
        }
        return nil
    }

    /// The surfaces worth offering for this workspace.
    ///
    /// Read by everything that offers a surface — the toolbar picker, the
    /// sidebar's Views section and the View menu — so the three cannot come
    /// apart. A surface hidden in one place and present in another is worse
    /// than one that is always offered.
    ///
    /// History correlates beads to commits, so without a repository it has
    /// nothing to correlate and is left out. Time travel is a toolbar control
    /// rather than a surface, and reads ``timeTravelUnavailableReason``.
    public var availableSurfaces: [ViewSurface] {
        guard !hasGitRepository else { return ViewSurface.allCases }
        return ViewSurface.allCases.filter { $0 != .history }
    }

    /// The `HEAD` to watch for this workspace, or nil when there is none.
    ///
    /// Watching the file rather than the directory: `FileWatchService` watches
    /// a path's *parent*, so this ends up watching the git directory, which is
    /// what also catches the index moving.
    ///
    /// **Named by the engine, not walked here** (vbx-hydv): the first of its
    /// `git_watch_paths`, which follows a worktree's or submodule's `gitdir:`
    /// pointer — relative or absolute — in the one place that does. nil before
    /// the workspace has loaded, or when the engine found no repository.
    public var gitHeadPath: String? {
        guard let directory = info?.gitWatchPaths.first else { return nil }
        let head = URL(fileURLWithPath: directory).appendingPathComponent("HEAD").path
        return FileManager.default.fileExists(atPath: head) ? head : nil
    }

    private func refreshAll() async throws {
        let generation = workspaceGeneration
        // Each answer is checked before it is published: a reload still
        // reading when another workspace opens must not write the old one's
        // beads or reports over the new one's.
        let freshIssues = try await engine.issues()
        guard isCurrent(generation) else { return }
        issues = freshIssues
        let freshMetrics = try await engine.metrics()
        guard isCurrent(generation) else { return }
        metrics = freshMetrics
        // Computed over the bead set just replaced; read again once Phase 2
        // lands, by ``computePhase2()``.
        listSignals = nil
        operationalRisk = nil
        hygiene = nil
        priorityHints = nil
        let freshReadiness = try await engine.readiness(notReadyLabels: notReadyLabels)
        guard isCurrent(generation) else { return }
        applyReadiness(freshReadiness)
        let freshPlan = try await engine.executionPlan()
        guard isCurrent(generation) else { return }
        plan = freshPlan
        let freshEdges = try await engine.graphEdges()
        guard isCurrent(generation) else { return }
        edges = freshEdges
        // Label analytics are advisory, so a failure here must not block the
        // load — but it is published, not swallowed: a failed report shown as
        // "No labels" is a claim about the workspace nobody made.
        let health = await fetch(.labelHealth) { try await engine.labelHealth() } ?? .empty
        guard isCurrent(generation) else { return }
        labelAnalysis = health
        let flow = await fetch(.labelFlow) { try await engine.labelFlow() } ?? .empty
        guard isCurrent(generation) else { return }
        labelFlow = flow
        let attention = await fetch(.labelAttention) { try await engine.labelAttention() } ?? .empty
        guard isCurrent(generation) else { return }
        labelAttention = attention
        let freshRepos = await fetch(.repos) { try await engine.repos() } ?? .empty
        guard isCurrent(generation) else { return }
        repos = freshRepos
        // Spotlight is refreshed on every load so a deleted bead stops being
        // findable; the indexer removes what vanished, in the background.
        updateSpotlightIndex()
        claimPendingSpotlightItem()
        // Alerts are cheap once the analysis exists, and they are the one
        // thing a user wants to see without asking.
        await refreshAlerts()
        guard isCurrent(generation) else { return }
        // Triage depends on Phase-2 scores; it is refreshed again once they land.
        await publishTriage(await fetch(.triage) { try await engine.triage() }, generation: generation)
        guard isCurrent(generation) else { return }
        rebuildUnblocksCache()
        reloadStamp &+= 1
        // Drop ids the reload removed, and fall back to the first row when
        // that empties the selection — an empty inspector after a reload reads
        // as a broken app rather than as a changed bead set.
        let surviving = selection.filter { id in issues.contains { $0.id == id } }
        if surviving.isEmpty {
            selection = visibleIssues.first.map { [$0.id] } ?? []
        } else if surviving != selection {
            selection = surviving
        }
    }

    private func applyReadiness(_ readiness: Readiness) {
        actionable = readiness.actionable
        deferred = readiness.deferred
        notReady = readiness.notReady
    }

    /// The preference key holding `path`'s not-ready labels.
    static func notReadyLabelsKey(for path: String) -> String {
        "\(Setting.notReadyLabelsPrefix.rawValue).\(path)"
    }

    /// Sets this workspace's not-ready labels, stores them and re-reads the
    /// engine's readiness verdict. Blank entries are the engine's to drop.
    public func setNotReadyLabels(_ labels: String) async {
        let trimmed = labels.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed != notReadyLabels else { return }
        notReadyLabels = trimmed
        if let path = openedPath {
            let key = Self.notReadyLabelsKey(for: path)
            if trimmed.isEmpty { defaults?.removeObject(forKey: key) } else { defaults?.set(trimmed, forKey: key) }
        }
        guard isLoaded else { return }
        do {
            applyReadiness(try await engine.readiness(notReadyLabels: trimmed))
        } catch {
            operationError = error.localizedDescription
        }
    }

    /// Waits for the expensive metrics off the main actor, then republishes.
    ///
    /// Gating on `hasPhase2Values` rather than `phase2Ready` matters: a session
    /// opened with metrics skipped reports ready with nothing in it, and
    /// waiting again would return the same emptiness forever.
    ///
    /// Then reads the list's risk and ETA, unless they are already read for
    /// the metrics now published.
    public func computePhase2() async {
        await computePhase2Metrics()
        if listSignals == nil { await loadListSignals() }
        if operationalRisk == nil { await loadOperationalRisk() }
    }

    /// Reads the Insights watchlist and cycle cuts, which the engine answers
    /// once Phase 2 has landed.
    ///
    /// Through ``fetch(_:_:)``, so a failure leaves ``operationalRisk`` nil
    /// and the reason in ``unavailable`` — the panels say so rather than
    /// claim no risk and no cycle.
    public func loadOperationalRisk() async {
        guard isLoaded else { return }
        let generation = workspaceGeneration
        let fresh = await fetch(.operationalRisk) { try await engine.operationalRisk() }
        guard isCurrent(generation) else { return }
        operationalRisk = fresh
    }

    /// Reads the engine's priority hints for the graph overlay. Through
    /// ``fetch(_:_:)``, so a failure leaves ``priorityHints`` nil and the
    /// reason in ``unavailable`` — the overlay says so rather than claim no
    /// bead needs a new priority.
    public func loadPriorityHints() async {
        guard isLoaded else { return }
        let generation = workspaceGeneration
        let fresh = await fetch(.priorityHints) { try await engine.priorityHints() }
        guard isCurrent(generation) else { return }
        priorityHints = fresh
    }

    /// Reads the Hygiene tab's suggestions. Through ``fetch(_:_:)``, so a
    /// failure leaves ``hygiene`` nil and the reason in ``unavailable`` — the
    /// tab says so rather than claim the workspace is clean.
    public func loadHygiene() async {
        guard isLoaded else { return }
        let generation = workspaceGeneration
        let fresh = await fetch(.hygiene) { try await engine.hygiene() }
        guard isCurrent(generation) else { return }
        hygiene = fresh
    }

    /// Reads the list's Risk and ETA columns from the engine, which waits for
    /// Phase 2 before answering: the ETA reads the critical path.
    ///
    /// Through ``fetch(_:_:)``, so a failure leaves ``listSignals`` nil and
    /// the reason in ``unavailable`` — the columns draw a dash, never a zero.
    public func loadListSignals() async {
        guard isLoaded else { return }
        let generation = workspaceGeneration
        let fresh = await fetch(.listSignals) { try await engine.listSignals() }
        guard isCurrent(generation) else { return }
        listSignals = fresh
    }

    private func computePhase2Metrics() async {
        guard isLoaded, !metrics.hasPhase2Values, !phase2InFlight else { return }
        phase2InFlight = true
        defer { phase2InFlight = false }
        let generation = workspaceGeneration
        do {
            triageNeedsRefresh = true
            let full =
                metrics.phase2Ready
                ? try await engine.computeFullMetrics()
                : try await engine.waitForPhase2()
            guard isCurrent(generation) else { return }
            metrics = full
            // Any ETA read before this was estimated without the critical
            // path; ``computePhase2()`` reads them again.
            listSignals = nil
            operationalRisk = nil
            hygiene = nil
            priorityHints = nil
            let freshReadiness = try await engine.readiness(notReadyLabels: notReadyLabels)
            guard isCurrent(generation) else { return }
            applyReadiness(freshReadiness)
            // Recommendations are scored from PageRank and betweenness, so
            // they are only meaningful once Phase 2 has landed.
            if triageNeedsRefresh {
                await publishTriage(
                    await fetch(.triage) { try await engine.triage() }, generation: generation)
                triageNeedsRefresh = false
            }
        } catch {
            operationError = error.localizedDescription
        }
    }

    public func close() async {
        stopWatching()
        await engine.close()
        workspaceAccess = nil
    }

    // MARK: - Search

    public func loadSearchPresets() async {
        guard isLoaded, searchPresets.presets.isEmpty else { return }
        let generation = workspaceGeneration
        let fresh = await fetch(.searchPresets) { try await engine.searchPresets() } ?? .empty
        guard isCurrent(generation) else { return }
        searchPresets = fresh
    }

    /// Runs the engine-backed search for the current query text.
    ///
    /// Only used in hybrid mode. The plain path stays on `IssueQuery`'s fuzzy
    /// ranking, which is synchronous and needs no index — searching should not
    /// wait on a round trip while someone is still typing.
    ///
    /// **Coalesces.** A call arriving while a search is in flight records that
    /// the inputs changed and returns; the running call loops until the inputs
    /// it searched are the current ones. Dropping the call instead left the
    /// list ranked for "auth" under a box reading "auth token".
    public func runEngineSearch() async {
        guard !searchInFlight else {
            searchRerunPending = true
            return
        }
        searchInFlight = true
        defer { searchInFlight = false }
        let generation = workspaceGeneration

        repeat {
            searchRerunPending = false
            let text = query.searchText.trimmingCharacters(in: .whitespacesAndNewlines)
            guard isLoaded, searchMode == .hybrid, !text.isEmpty else {
                searchResults = .empty
                continue
            }
            // A failure leaves the list on the fuzzy ranking, which is still a
            // ranking — so the scope bar says hybrid is unavailable, or the list
            // would quietly be ordered by something other than what was chosen.
            let results: SearchResults
            if let searchOverride {
                results = await searchOverride(text)
            } else {
                results =
                    await fetch(.search) {
                        try await engine.search(
                            text, mode: searchMode, limit: 50,
                            preset: searchWeights == nil ? searchPreset : nil,
                            weights: searchWeights, minScore: searchMinScore)
                    } ?? .empty
            }
            // An answer to a question that has since changed is not published.
            if !searchRerunPending, isCurrent(generation) { searchResults = results }
        } while searchRerunPending
    }

    /// True when the list should show engine-ranked results.
    ///
    /// Including an *empty* ranking when a threshold emptied it: that is the
    /// answer to what was asked, and falling back to the fuzzy ranking would
    /// show beads the threshold just excluded.
    public var isUsingEngineSearch: Bool {
        let text = query.searchText.trimmingCharacters(in: .whitespacesAndNewlines)
        // The results must be for the text in the box: a ranking for "auth"
        // kept under "auth token" is the wrong answer, not a slow one.
        return searchMode == .hybrid && !text.isEmpty && searchResults.query == text
            && (!searchResults.isEmpty || searchThresholdExcludedAll != nil)
    }

    /// The threshold, when it is the reason hybrid search found nothing.
    ///
    /// Only for an answer the engine actually gave to the current query and
    /// threshold. A failed search leaves `.empty`, whose echoed threshold is
    /// nil, so a failure is never mistaken for "nothing scored high enough" —
    /// that case is the scope bar's unavailable report.
    public var searchThresholdExcludedAll: Double? {
        let text = query.searchText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard searchMode == .hybrid, !text.isEmpty, searchResults.isEmpty,
            let echoed = searchResults.minScore, echoed == searchMinScore,
            searchResults.query == text
        else { return nil }
        return echoed
    }

    // MARK: - Sprints

    /// Loads the sprint list, the selected sprint's burndown and the capacity
    /// simulation.
    public func loadSprints() async {
        guard isLoaded else { return }
        let generation = workspaceGeneration
        sprintError = nil

        let loaded = await fetch(.sprints) { try await engine.sprints() } ?? .empty
        guard isCurrent(generation) else { return }
        sprints = loaded
        // No sprint file at all is a normal state for a workspace, not an
        // error, so it is reported by the empty list rather than a message.
        // The engine answers it with an empty list; a throw is a failure, and
        // is on record as one.
        guard !sprints.sprints.isEmpty else {
            burndown = .empty
            sprintForecast = .empty
            await loadCapacity()
            return
        }

        do {
            let target = selectedSprintID.isEmpty ? "current" : selectedSprintID
            let fresh = try await engine.burndown(sprintID: target)
            guard isCurrent(generation) else { return }
            burndown = fresh
            // Per-bead ETAs for the sprint the burndown resolved to, so
            // `current` and a named sprint read the same way.
            let forecast = await fetch(.sprintForecast) {
                try await engine.sprintForecast(sprintID: fresh.sprintID, agents: capacityAgents)
            } ?? .empty
            guard isCurrent(generation) else { return }
            sprintForecast = forecast
        } catch {
            guard isCurrent(generation) else { return }
            // The commonest case by far: sprints exist but none spans today.
            burndown = .empty
            sprintForecast = .empty
            sprintError = error.localizedDescription
        }
        await loadCapacity()
    }

    /// Re-runs the capacity simulation at the current agent count.
    public func loadCapacity() async {
        guard isLoaded else { return }
        let generation = workspaceGeneration
        let fresh = await fetch(.capacity) { try await engine.capacity(agents: capacityAgents) } ?? .empty
        guard isCurrent(generation) else { return }
        capacity = fresh
    }

    // MARK: - Recipes

    public func loadRecipes() async {
        guard isLoaded else { return }
        let generation = workspaceGeneration
        let fresh = await fetch(.recipes) { try await engine.recipes() } ?? .empty
        guard isCurrent(generation) else { return }
        recipes = fresh
    }

    /// Applies a recipe: filter, sort and view, together.
    ///
    /// The selection and its order come from the engine, so a recipe means the
    /// same thing here as it does to `bv --recipe`.
    public func applyRecipe(named name: String) async {
        guard isLoaded else { return }
        do {
            let applied = try await engine.applyRecipe(named: name)
            adopt(applied)
            // A recipe that asks for the graph gets it; the rest leave the
            // current surface alone rather than yanking the user elsewhere.
            if applied.recipe.view.impliedSurface == "graph" { surface = .graph }
            // A recipe changes what is on screen, so a selection pointing
            // outside its results would leave the inspector showing a bead the
            // list no longer contains.
            let surviving = selection.intersection(applied.issueIDs)
            if surviving.isEmpty {
                selection = applied.issueIDs.first.map { [$0] } ?? []
            } else {
                selection = surviving
            }
        } catch {
            operationError = error.localizedDescription
            clearRecipe()
        }
    }

    /// Re-runs the active recipe against the beads just reloaded.
    ///
    /// The engine evaluates a recipe once, into a list of ids, so without this
    /// the list keeps the ids it selected at the time: a bead closed by `br`
    /// stays in an "actionable" list until the recipe is clicked again. The
    /// surface and the selection are left alone — a reload is not the user
    /// choosing the recipe again. A recipe that no longer applies (removed
    /// from the workspace's recipe file) is cleared and the reason reported.
    func reapplyActiveRecipe() async {
        guard let name = activeRecipe?.name else { return }
        do {
            adopt(try await engine.applyRecipe(named: name))
        } catch {
            operationError = error.localizedDescription
            clearRecipe()
        }
    }

    private func adopt(_ applied: AppliedRecipe) {
        activeRecipe = applied.recipe
        recipeIDs = applied.issueIDs
        recipeTruncated = applied.truncated
    }

    /// Drops every filter that named something in the previous workspace.
    ///
    /// Labels, assignees, repository names and a recipe's ids are all
    /// workspace-specific strings, so carried across a switch they typically
    /// match nothing: the list comes up empty with no visible cause, and an
    /// empty table reads as "this workspace has no beads" rather than "you are
    /// still looking through the last workspace's filter".
    ///
    /// The same rule already governs the navigation history and the selection
    /// in ``open(path:)`` — a label is workspace-specific in exactly the way a
    /// recorded position or a selected id is.
    ///
    /// ``surface`` is deliberately left alone. Which view you are on is not a
    /// filter, it names nothing inside the workspace, and carrying it across is
    /// what someone comparing two workspaces in the same view would want.
    func resetWorkspaceFilters() {
        query = IssueQuery()
        repoFilter = []
        clearRecipe()
        alertSeverityFilter = nil
        alertTypeFilter = nil
        alertLabelFilter = nil
    }

    /// Puts everything a workspace owns that is not a bead, a filter or the
    /// history report back to what a fresh store holds, by replacing
    /// ``WorkspaceScope`` wholesale — so a field added to it is covered
    /// without being named here (vbx-2k3f). A running site preview is stopped
    /// first: it serves the previous workspace's bundle.
    func replaceWorkspaceScope() {
        if scope.sitePreview.isRunning {
            let path = scope.sitePreview.bundlePath
            Task { [engine] in try? await engine.stopPreview(bundlePath: path) }
        }
        scope = WorkspaceScope()
    }

    /// Whether an answer awaited under `generation` still belongs to the
    /// workspace on screen. Every loader that awaits the engine takes
    /// ``workspaceGeneration`` before it starts and publishes only if this
    /// holds.
    func isCurrent(_ generation: Int) -> Bool { generation == workspaceGeneration }

    /// Whether beads can be edited right now.
    ///
    /// Two reasons they cannot. `br` may not be installed, which is a normal
    /// state — vbx stays a viewer and the affordance says why. And while time
    /// travelling the list shows a *past* revision, so an edit would write
    /// today's data from a view of last week's; refusing is the honest answer.
    public var canEditBeads: Bool {
        writer.isAvailable && isLoaded && !isTimeTravelling && trackerUnavailableReason == nil
    }

    /// The workspace `br` can be pinned to for writing `id`, or nil where none
    /// can.
    ///
    /// In a multi-repository workspace that is the directory of the member
    /// owning the bead (``RepoList/repo(owning:)``, by id prefix), so a write
    /// reaches that member's tracker and no other; nil when no member owns it,
    /// or the engine named no directory for it.
    ///
    /// For a single workspace, only a source that sits in a `.beads` directory
    /// names a tracker (`<workspace>/.beads/issues.jsonl`); a data file opened directly does
    /// not, and guessing "two levels up" would aim `br` at an unrelated
    /// directory. Every write is pinned to `<workspace>/.beads/beads.db`
    /// (``BeadWriter/childEnvironment(_:workspace:)``), so a linked worktree
    /// edits its own export rather than the main checkout's.
    func writeWorkspace(for id: Issue.ID) -> String? {
        guard trackerUnavailableReason == nil else { return nil }
        guard repos.isWorkspace else { return workspaceDirectory }
        guard let repo = repos.repo(owning: id), !repo.path.isEmpty else { return nil }
        return repo.path
    }

    /// Why this bead's tracker cannot be found, or nil when it can.
    ///
    /// Only a multi-repository workspace has the question: a bead whose id
    /// matches no member's prefix, or whose member the engine could not place,
    /// stays read-only rather than have a write sent to a guess.
    func trackerUnavailableReason(forBead id: Issue.ID) -> String? {
        guard repos.isWorkspace else { return nil }
        guard let repo = repos.repo(owning: id) else {
            return "\(id) matches no repository in this workspace, so there is no tracker to write."
        }
        if repo.path.isEmpty {
            return "\(id) belongs to \(repo.name), whose tracker directory is unknown."
        }
        return nil
    }

    /// Why no tracker can be pinned for writing, or nil when one can.
    ///
    /// A multi-repository workspace is judged per bead instead
    /// (``trackerUnavailableReason(forBead:)``): each member has its own
    /// tracker, and the engine reports where.
    var trackerUnavailableReason: String? {
        guard let source = info?.source else { return nil }
        if repos.isWorkspace { return nil }
        if BeadWriter.workspace(forSource: source) == nil {
            return "Editing needs a .beads workspace; this was opened as a data file."
        }
        return nil
    }

    /// Why editing is unavailable, for the disabled control to explain itself.
    public var editingUnavailableReason: String? {
        if !writer.isAvailable {
            return "Install br to edit beads from vbx."
        }
        if isTimeTravelling {
            return "Editing is unavailable while viewing a past revision."
        }
        return trackerUnavailableReason
    }

    /// Why these beads cannot be edited, or nil when they can.
    ///
    /// The whole-app reasons first — no `br`, or time travel — because they
    /// apply whatever is selected. Then the per-bead one: a closed bead is a
    /// record of what happened (see ``Issue/Status/isImmutable``).
    ///
    /// **A mixed selection refuses outright** rather than applying to the open
    /// beads and skipping the closed ones. Partial success is the kind of thing
    /// noticed a week later, when the beads that did not change look like beads
    /// nobody got to; refusing is one rule to hold in your head, and the
    /// selection is the user's to narrow. The reason says how many stood in the
    /// way, so the refusal is never mysterious.
    ///
    /// Ids that are not in the workspace are ignored rather than treated as
    /// immutable: a stale selection is a reason to write nothing for that id,
    /// not to refuse the ones that are real.
    public func editingUnavailableReason(for ids: Set<Issue.ID>) -> String? {
        if let global = editingUnavailableReason { return global }
        for id in ids.sorted() {
            if let reason = trackerUnavailableReason(forBead: id) { return reason }
        }
        let byID = issuesByID
        let immutable = ids.filter { byID[$0]?.status.isImmutable == true }
        guard !immutable.isEmpty else { return nil }
        let present = ids.filter { byID[$0] != nil }
        if immutable.count == present.count {
            return immutable.count == 1
                ? "A closed bead is a record of what happened. Reopen it to edit."
                : "All \(immutable.count) selected beads are closed. Reopen them to edit."
        }
        return "\(immutable.count) of \(present.count) selected beads are closed. "
            + "Reopen them, or narrow the selection."
    }

    /// Whether these beads can be edited at all.
    public func canEdit(_ ids: Set<Issue.ID>) -> Bool {
        editingUnavailableReason(for: ids) == nil
    }

    // MARK: - Uncommitted beads

    /// Which beads differ from the last commit.
    ///
    /// ``BeadDirtyState/unknown`` until it has been computed, and again
    /// whenever there is nothing to compare against — a workspace with no git
    /// repository, or one with no commits yet. That is not the same as clean,
    /// and the UI must not render it as such.
    @Published public private(set) var dirtyBeads: BeadDirtyState = .unknown

    /// Recomputes the dirty state against `HEAD`.
    ///
    /// The committed bead set comes from the engine's `snapshot_at`, which
    /// reads the git object store directly — the same path time travel uses,
    /// and the reason this works in a sandbox where shelling out to `git` would
    /// not (ADR-006).
    ///
    /// A failure means there is nothing to compare against rather than that
    /// something went wrong: an unopened workspace, a directory that is not a
    /// repository, a repository with no commits. None of those is an error
    /// worth showing, and all of them are "unknown" rather than "clean".
    public func refreshDirtyState() async {
        guard isLoaded, !isTimeTravelling else {
            dirtyBeads = .unknown
            return
        }
        do {
            let head = try await engine.snapshot(at: "HEAD")
            // In a multi-repository workspace each member is compared against
            // its own HEAD; one with no history to compare against reports its
            // beads as unknown, and they are left unmarked rather than shown
            // as added (vbx-d1c).
            let working =
                head.unknownIDs.isEmpty ? issues : issues.filter { !head.unknownIDs.contains($0.id) }
            dirtyBeads = BeadDirtyState.compare(working: working, committed: head.issues)
        } catch {
            dirtyBeads = .unknown
        }
    }

    /// Whether this bead has changes that are not committed.
    public func isDirty(_ id: Issue.ID) -> Bool { dirtyBeads.isDirty(id) }

    /// Sets a bead's priority, through `br`.
    ///
    /// Reloads afterwards rather than patching the in-memory bead: `br` owns
    /// the database and the export, so the file on disk is what is true and
    /// the copy in memory is stale the moment the command returns.
    ///
    /// Guarded by the displayed record's `updated_at` (``displayedStamp(of:)``),
    /// so a bead another writer changed meanwhile is not overwritten.
    @discardableResult
    public func setPriority(_ priority: Int, for id: Issue.ID) async -> Bool {
        await performEdit(on: [id], grouping: .perBead) { ids, workspace in
            try await self.writer.setPriority(
                priority, for: ids[0], in: workspace,
                ifUnchangedSince: self.displayedStamp(of: ids[0]))
        }.isEmpty
    }

    /// How an edit's beads are split into `br` invocations.
    enum EditGrouping {
        /// One command per bead, each guarded by that bead's own stamp.
        case perBead
        /// One command per tracker, for commands that take several ids.
        case perWorkspace
    }

    /// The one path every bead edit goes through.
    ///
    /// Carries the rules each edit would otherwise restate and let drift:
    /// `canEditBeads`, the refusal for an immutable bead
    /// (``editingUnavailableReason(for:)``), resolving the tracker to write
    /// (``writeWorkspace(for:)``), reporting through ``operationError``, and
    /// the reload that follows. `write` receives the ids of one `br` command
    /// and the workspace to run it in; the stamp, the retry and the
    /// changed-since-read check live in ``BeadWriter``.
    ///
    /// Sequential, because `br` owns the database and concurrent writers are
    /// how a sqlite lock error becomes a half-applied change. One reload at
    /// the end, and only when something was written or a bead moved on — a
    /// partial failure still reloads, since what did change is on disk.
    ///
    /// Returns the ids it could not write; empty is complete success. A new
    /// editable field calls this and gets all of the above.
    func performEdit(
        on ids: Set<Issue.ID>, grouping: EditGrouping,
        _ write: ([Issue.ID], String) async throws -> Void
    ) async -> Set<Issue.ID> {
        guard canEditBeads else { return ids }
        // Refused here as well as hidden in the UI. The affordance is gated on
        // the same rule, so reaching this with a closed bead means the view was
        // stale — and a stale view must not be able to rewrite a record.
        if let reason = editingUnavailableReason(for: ids) {
            operationError = reason
            return ids
        }

        var failed: Set<Issue.ID> = []
        var lastError: String?
        var groups: [(ids: [Issue.ID], workspace: String)] = []
        switch grouping {
        case .perBead:
            for id in ids.sorted() {
                guard let workspace = writeWorkspace(for: id) else {
                    failed.insert(id)
                    lastError = trackerUnavailableReason(forBead: id)
                    continue
                }
                groups.append(([id], workspace))
            }
        case .perWorkspace:
            // A multi-repository selection spans several trackers. Resolve
            // them all first, so one that cannot be written stops the edit
            // before any tracker has been changed.
            var byWorkspace: [String: [Issue.ID]] = [:]
            for id in ids.sorted() {
                guard let workspace = writeWorkspace(for: id) else {
                    operationError = trackerUnavailableReason(forBead: id)
                    return ids
                }
                byWorkspace[workspace, default: []].append(id)
            }
            groups = byWorkspace.keys.sorted().map { (byWorkspace[$0] ?? [], $0) }
        }

        var wrote = false
        var movedOn = false
        for group in groups {
            do {
                try await write(group.ids, group.workspace)
                wrote = true
            } catch {
                failed.formUnion(group.ids)
                lastError = error.localizedDescription
                if case BeadWriter.WriteError.changedSinceRead = error { movedOn = true }
            }
        }
        // A bead that moved on is reloaded so the newer record is what the user
        // is looking at while they read the message.
        if wrote || movedOn { await reload(force: true) }
        if let lastError {
            operationError = failed.count <= 1
                ? lastError
                : "\(failed.count) of \(ids.count) beads could not be updated: \(lastError)"
        }
        return failed
    }

    /// The `updated_at` of the record vbx is showing for `id`, verbatim.
    ///
    /// What a single-bead edit passes to `br update --if-unchanged`: the edit
    /// was decided against *this* version of the record, so it should land
    /// only on this version.
    func displayedStamp(of id: Issue.ID) -> String? {
        issuesByID[id]?.updatedAtStamp
    }

    /// Dismisses the banner drawn for ``operationError``.
    public func dismissOperationError() { operationError = nil }

    /// Sets the priority of every bead in `ids`, through `br`.
    ///
    /// Sequential rather than concurrent: `br` owns the database, and several
    /// processes writing it at once is how a sqlite lock error becomes a
    /// half-applied change. One reload at the end rather than one per bead,
    /// because reloading is the expensive part and the intermediate states are
    /// not worth rendering.
    ///
    /// Returns the ids it could not write. An empty set is complete success;
    /// a partial failure still reloads, because the beads that did change are
    /// on disk and the list must not keep showing their old values.
    @discardableResult
    public func setPriority(_ priority: Int, for ids: Set<Issue.ID>) async -> Set<Issue.ID> {
        // One `br update` per bead, so each is guarded by its own displayed
        // `updated_at` — unlike a label change, which is one command for many.
        await performEdit(on: ids, grouping: .perBead) { ids, workspace in
            try await self.writer.setPriority(
                priority, for: ids[0], in: workspace,
                ifUnchangedSince: self.displayedStamp(of: ids[0]))
        }
    }

    /// Adds or removes a label across a selection, through `br`.
    ///
    /// One `br` invocation per tracker rather than one per bead:
    /// `br label add` accepts several issues, so a single-repository
    /// selection has no half-applied state to report. Returns whether it wrote.
    ///
    /// Gated by the same rule as every other edit, so a closed bead refuses
    /// here as it does for title and priority — ADR-017.
    @discardableResult
    public func setLabel(
        _ label: String, on ids: Set<Issue.ID>, present: Bool
    ) async -> Bool {
        let trimmed = label.trimmingCharacters(in: .whitespacesAndNewlines)
        guard canEditBeads else { return false }
        guard !trimmed.isEmpty, !ids.isEmpty else { return false }
        return await performEdit(on: ids, grouping: .perWorkspace) { group, workspace in
            if present {
                try await self.writer.addLabel(trimmed, to: group, in: workspace)
            } else {
                try await self.writer.removeLabel(trimmed, from: group, in: workspace)
            }
        }.isEmpty
    }

    /// How much of `ids` already carries `label`.
    ///
    /// Three answers, not two: across a selection a label may be on some beads
    /// and not others, and a checkmark that rounded that to on or off would
    /// misreport what a click is about to do.
    public func labelPresence(_ label: String, on ids: Set<Issue.ID>) -> LabelPresence {
        let byID = issuesByID
        let present = ids.filter { byID[$0]?.labels.contains(label) == true }
        if present.isEmpty { return .none }
        return present.count == ids.count ? .all : .some
    }

    public enum LabelPresence: Sendable, Equatable {
        case none, some, all
    }

    /// Renames a bead, through `br`.
    ///
    /// An unchanged or empty title is refused rather than written. Empty
    /// because a bead with no title is unusable in every list that shows one,
    /// and unchanged because committing a field editor the user only clicked
    /// into should not produce a write, a reload and a history entry.
    @discardableResult
    public func setTitle(_ title: String, for id: Issue.ID) async -> Bool {
        let trimmed = title.trimmingCharacters(in: .whitespacesAndNewlines)
        guard canEditBeads, !trimmed.isEmpty else { return false }
        guard trimmed != issues.first(where: { $0.id == id })?.title else { return false }
        return await performEdit(on: [id], grouping: .perBead) { ids, workspace in
            try await self.writer.setTitle(
                trimmed, for: ids[0], in: workspace,
                ifUnchangedSince: self.displayedStamp(of: ids[0]))
        }.isEmpty
    }

    /// The engine's verdict on making `id` depend on `target`, or on dropping
    /// that dependency (`remove`), before anything is written.
    ///
    /// Nil when the engine could not answer, with the reason under
    /// ``EngineReport/dependencyCheck`` — which a caller must show as an
    /// unavailable check and never read as "safe". No cycle or readiness
    /// verdict is computed here (ADR-001).
    public func checkDependency(
        _ id: Issue.ID, dependsOn target: Issue.ID, remove: Bool
    ) async -> DependencyCheck? {
        let edge = (remove ? "remove:" : "") + "\(id):\(target)"
        guard let report = await fetch(.dependencyCheck, { try await engine.checkDependency(edge) }),
            let verdict = report.results.first
        else {
            if unavailable[.dependencyCheck] == nil {
                unavailable[.dependencyCheck] = "The engine returned no verdict for \(edge)."
            }
            return nil
        }
        return verdict
    }

    /// The engine's what-if for completing `ids` together, or nil when it
    /// could not answer — with the reason under ``EngineReport/whatIf``, which
    /// a caller must show as unavailable and never as "unblocks nothing".
    /// Needs two or more beads: one is the inspector's own unblocks. Nothing
    /// is computed here (ADR-001).
    public func whatIf(_ ids: [Issue.ID]) async -> WhatIfBatch? {
        guard ids.count > 1 else { return nil }
        return await fetch(.whatIf) { try await engine.whatIfBatch(ids) }
    }

    /// The engine's what-if for completing one or more beads, for the graph's
    /// what-if mode — the same engine call as ``whatIf(_:)``, which needs two
    /// or more. One id gets bv's single result, whose `delta` has the shape
    /// the batch result's does, so ``WhatIfBatch`` decodes both. Nil when the
    /// engine could not answer, with the reason under ``EngineReport/whatIf``.
    public func simulateCompleting(_ ids: [Issue.ID]) async -> WhatIfBatch? {
        guard !ids.isEmpty else { return nil }
        return await fetch(.whatIf) { try await engine.whatIfBatch(ids) }
    }

    /// Writes the dependency edit a ``DependencyCheck`` approved, through `br`.
    ///
    /// Refuses a verdict the engine did not allow, so the write can only follow
    /// a check that said yes. Returns whether it wrote.
    @discardableResult
    public func applyDependency(_ check: DependencyCheck) async -> Bool {
        guard canEditBeads, check.isAllowed, !check.wouldCycle, check.missingIDs.isEmpty
        else { return false }
        let from = check.fromID
        let target = check.toID
        return await performEdit(on: [from], grouping: .perBead) { ids, workspace in
            if check.isRemoval {
                try await self.writer.removeDependency(ids[0], dependsOn: target, in: workspace)
            } else {
                try await self.writer.addDependency(ids[0], dependsOn: target, in: workspace)
            }
        }.isEmpty
    }

    /// The directory `br` should run in — the workspace, not the data file.
    var workspaceDirectory: String? {
        guard let source = info?.source else { return nil }
        // `<workspace>/.beads/issues.jsonl` → `<workspace>`.
        return BeadWriter.workspace(forSource: source)
            ?? URL(fileURLWithPath: source)
                .deletingLastPathComponent()
                .deletingLastPathComponent()
                .path
    }

    /// Adds a label to the filter, or removes it if it is already there.
    ///
    /// One gesture in both directions, so the pill reads as a toggle rather
    /// than two different commands depending on state.
    ///
    /// An active recipe is cleared, by `query`'s observer — as for every
    /// other hand edit of the filter.
    public func toggleLabelFilter(_ label: String) {
        if query.labels.contains(label) {
            query.labels.remove(label)
        } else {
            query.labels.insert(label)
        }
    }

    /// Returns to the ordinary filter and sort.
    public func clearRecipe() {
        activeRecipe = nil
        recipeIDs = nil
        recipeTruncated = false
    }

    public func saveRecipe(_ recipe: Recipe) async {
        do {
            try await engine.saveRecipe(recipe)
            await loadRecipes()
            // Re-apply so the edit is visible immediately rather than after
            // the next click.
            if activeRecipe?.name == recipe.name {
                await applyRecipe(named: recipe.name)
            }
        } catch {
            operationError = error.localizedDescription
        }
    }

    public func deleteRecipe(named name: String) async {
        do {
            try await engine.deleteRecipe(named: name)
            if activeRecipe?.name == name { clearRecipe() }
            await loadRecipes()
        } catch {
            operationError = error.localizedDescription
        }
    }

    // MARK: - Triage feedback

    /// Publishes a triage, with the feedback summary the panel shows beside it.
    ///
    /// Triage carries bv's `feedback` block only once a verdict exists. With
    /// none, the engine's `triage_feedback` answers instead, so the panel can
    /// still say how many verdicts the weights wait for — a number that is
    /// bv's, not one written down here.
    ///
    /// A failed triage (nil) clears the last one rather than keeping it: after
    /// Phase 2 lands, the old ranking was scored without the metrics it now
    /// needs, so it is as wrong as an empty one — and the panels say the
    /// ranking is unavailable instead of "Nothing is actionable right now".
    private func publishTriage(_ fresh: Triage?, generation: Int) async {
        guard isCurrent(generation) else { return }
        triage = fresh ?? .empty
        if let block = fresh?.feedback {
            triageFeedbackState = block
            unavailable[.triageFeedback] = nil
        } else if fresh == nil {
            // No triage, so no feedback block to describe it either; the
            // triage's own failure is the one on record.
            triageFeedbackState = nil
            unavailable[.triageFeedback] = nil
        } else {
            let state = await fetch(.triageFeedback) { try await engine.triageFeedback() }?.feedback
            guard isCurrent(generation) else { return }
            triageFeedbackState = state
        }
    }

    /// Records a verdict on a triage recommendation, then reloads.
    ///
    /// The engine writes `.beads/feedback.json` in-process, through bv's own
    /// functions; the score it records is the engine's. It deliberately leaves
    /// the session's copy of the feedback alone, so the reload sees the file
    /// changed and re-ranks — the same path a `bv --feedback-accept` from a
    /// terminal takes through the watch. Reloading here rather than waiting
    /// for the watch makes the panel answer the click at once; the watch's own
    /// reload then finds nothing changed and costs nothing.
    ///
    /// A write the process is not allowed to make — the App Store build holds
    /// the workspace read-only (ADR-025) — lands in ``triageFeedbackError``
    /// and changes nothing else.
    public func recordTriageFeedback(_ verdict: TriageVerdict, for id: String) async {
        guard isLoaded else { return }
        let generation = workspaceGeneration
        do {
            try await engine.recordTriageFeedback(id: id, verdict: verdict)
        } catch {
            guard isCurrent(generation) else { return }
            triageFeedbackError = error.localizedDescription
            return
        }
        guard isCurrent(generation) else { return }
        triageFeedbackError = nil
        triageVerdicts[id] = verdict
        await reload()
    }

    /// Drops every triage verdict, as `bv --feedback-reset` does, then
    /// reloads so the ranking returns to the default weights.
    public func resetTriageFeedback() async {
        guard isLoaded else { return }
        let generation = workspaceGeneration
        do {
            try await engine.resetTriageFeedback()
        } catch {
            guard isCurrent(generation) else { return }
            triageFeedbackError = error.localizedDescription
            return
        }
        guard isCurrent(generation) else { return }
        triageFeedbackError = nil
        triageVerdicts = [:]
        await reload()
    }

    // MARK: - Alerts

    /// Answers an alert read in place of the engine: the seam a test uses to
    /// give the demo, which has no critical alert, some.
    var alertSource: ((AlertSeverity?, String?, String?) async throws -> AlertReport)?

    private func readAlerts(
        severity: AlertSeverity?, type: String?, alertLabel: String?
    ) async throws -> AlertReport {
        if let alertSource { return try await alertSource(severity, type, alertLabel) }
        return try await engine.alerts(severity: severity, type: type, alertLabel: alertLabel)
    }

    /// True when any of the three alert filters is set.
    public var alertFiltersActive: Bool {
        alertSeverityFilter != nil || alertTypeFilter != nil || alertLabelFilter != nil
    }

    /// Re-runs the drift check with the current filters.
    ///
    /// Filtering happens in the engine, so what is displayed (`alerts`) is a
    /// subset. Everything *derived* from the report — the picker menus, the
    /// "nothing is wrong" verdict and the set of criticals already announced —
    /// reads `unfilteredAlerts` instead, which is fetched beside it (and is the
    /// same read when no filter is set).
    public func refreshAlerts() async {
        guard isLoaded else { return }
        let generation = workspaceGeneration

        let filtered = await fetch(.alerts) {
            try await readAlerts(
                severity: alertSeverityFilter,
                type: alertTypeFilter,
                alertLabel: alertLabelFilter)
        }
        // A second read only when a filter makes the first a subset. A failure
        // of either is a failure of the report: `fetch` has recorded it.
        var unfiltered = filtered
        if filtered != nil, alertFiltersActive {
            unfiltered = await fetch(.alerts) {
                try await readAlerts(severity: nil, type: nil, alertLabel: nil)
            }
        }
        let freshBaseline = await fetch(.baseline) { try await engine.baselineInfo() } ?? .empty
        guard isCurrent(generation) else { return }
        alerts = filtered ?? .empty
        unfilteredAlerts = unfiltered ?? .empty
        baseline = freshBaseline

        // A failed read tells nothing about which alerts exist, so it leaves
        // the announced set alone: otherwise the next good read would announce
        // every standing critical again.
        guard let unfiltered else { return }
        let criticals = unfiltered.alerts.filter { $0.severity == .critical }
        let seen = announcedCriticalIDs
        announcedCriticalIDs = Set(criticals.map(\.id))

        // Only alerts that were not there a moment ago are announced. Without
        // this every reload would re-notify about the same standing problem,
        // and the notifications would quickly be ignored. The first read of a
        // workspace announces what is standing, as it always did.
        let fresh = criticals.filter { !(seen ?? []).contains($0.id) }
        if notifyOnCriticalAlerts, !fresh.isEmpty {
            if let alertDelivery {
                await alertDelivery(fresh)
            } else {
                await notifier.deliver(fresh) { [weak self] id in
                    Task { @MainActor in
                        self?.select(id: id)
                        self?.surface = .list
                    }
                }
            }
        }
    }

    /// Records the current graph as the point drift is measured from.
    public func saveBaseline(description: String) async {
        guard isLoaded else { return }
        let generation = workspaceGeneration
        do {
            let saved = try await engine.saveBaseline(description: description)
            guard isCurrent(generation) else { return }
            baseline = saved
            // A new baseline changes every delta, so the alerts are recomputed
            // rather than left describing the previous one.
            await refreshAlerts()
        } catch {
            operationError = error.localizedDescription
        }
    }

    // MARK: - Time travel

    /// True when a revision is selected and the list is showing diff badges.
    public var isTimeTravelling: Bool { !timeTravel.resolvedRevision.isEmpty }

    /// Loads the revisions the scrubber can jump to.
    public func loadRevisions() async {
        guard isLoaded, revisions.revisions.isEmpty else { return }
        // No repository, or a workspace of several, is a normal state with no
        // revisions in it, not a failed read: the engine throws for both, and
        // showing that as "Revisions unavailable" would report a fault that is
        // not there. The scrubber says why instead.
        guard timeTravelUnavailableReason == nil else {
            revisions = .empty
            unavailable[.revisions] = nil
            return
        }
        let generation = workspaceGeneration
        let fresh = await fetch(.revisions) { try await engine.revisions() } ?? .empty
        guard isCurrent(generation) else { return }
        revisions = fresh
    }

    /// Compares the current bead set against `revision`.
    ///
    /// Any expression git accepts works; what gets displayed afterwards is the
    /// *resolved* commit, because `HEAD~3` names a different commit tomorrow.
    public func travel(to revision: String) async {
        guard isLoaded, !timeTravelLoading, timeTravelUnavailableReason == nil else { return }
        timeTravelLoading = true
        defer { timeTravelLoading = false }
        timeTravelError = nil

        do {
            timeTravel = try await engine.diff(since: revision)
            let snapshot = try await engine.snapshot(at: revision)
            pastIssues = Dictionary(
                snapshot.issues.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        } catch {
            await returnToNow()
            timeTravelError = error.localizedDescription
        }
    }

    /// Leaves time travel, and recomputes the uncommitted marks.
    ///
    /// `refreshDirtyState()` sets the marks to unknown while time travelling, so
    /// anything that changed meanwhile left the gutter empty; nothing else
    /// would redraw it until the next reload or commit (vbx-dma).
    public func returnToNow() async {
        clearTimeTravel()
        await refreshDirtyState()
    }

    private func clearTimeTravel() {
        timeTravel = .empty
        pastIssues = [:]
        timeTravelError = nil
    }

    /// The badge a bead earned between the chosen revision and now.
    public func badge(for id: Issue.ID) -> DiffBadge? {
        timeTravel.badges[id]
    }

    /// The bead as it was at the chosen revision, if it existed then.
    public func pastIssue(_ id: Issue.ID) -> Issue? {
        pastIssues[id]
    }

    // MARK: - Correlation

    /// How many commits the engine attributed to each bead, or nil when that
    /// is not known yet.
    ///
    /// **Nil is not empty.** A workspace whose walk has not finished, and one
    /// with no repository at all, have no counts — which is a different fact
    /// from a bead the walk found no commits for. Anything rendering this has
    /// to keep them apart, or it tells the user their work is uncorrelated when
    /// nothing has been read.
    ///
    /// `.count` of what the engine attributed, and nothing more: which commits
    /// belong to a bead is the engine's judgement — explicit reference,
    /// co-commit pattern, file overlap, temporal proximity — and re-deriving
    /// any part of that here is the drift ADR-001 exists to prevent.
    public var commitCounts: [String: Int]? {
        guard historyLoaded else { return nil }
        if let cached = derived.commitCounts { return cached }
        let counts = history.histories.mapValues { $0.commits.count }
        derived.commitCounts = .some(counts)
        return counts
    }

    /// The commit count for one bead, or nil when the report is not loaded.
    ///
    /// A bead the report has no entry for is zero, not nil: the walk ran and
    /// attributed nothing to it.
    public func commitCount(for id: Issue.ID) -> Int? {
        guard historyLoaded else { return nil }
        return history.histories[id]?.commits.count ?? 0
    }

    /// Forgets the correlation report and everything read alongside it.
    ///
    /// Called when the workspace changes, for the same reason the filters and
    /// the navigation history are: all of it describes the workspace being
    /// left. Cancelling the walk is not enough on its own — a workspace with no
    /// repository starts no walk, so there would be nothing to overwrite what
    /// the previous one published.
    private func resetHistory() {
        history = .empty
        orphans = .empty
        hotspots = .empty
        clusters = .empty
        feedback = .empty
        forgetHistoryFailures()
        historyLoaded = false
        historyError = nil
    }

    /// Drops the failures of the reports read alongside the walk: they
    /// describe a history that is no longer the one on offer.
    private func forgetHistoryFailures() {
        for report in EngineReport.allCases where report.isHistory {
            unavailable[report] = nil
        }
    }

    /// Starts the correlation walk in the background, for the workspace that
    /// is open now.
    ///
    /// Called on open and whenever `HEAD` moves, so the report is there before
    /// anything asks for it and does not describe a repository that has since
    /// moved on. **Off the critical path**: the walk is the expensive thing
    /// this app does, and an open that waited for it would be an open that
    /// waits for git.
    ///
    /// A workspace with no repository is left alone — not loaded, and **not an
    /// error**. There is nothing to walk, which is a normal state; recording a
    /// failure would make it look like something went wrong.
    func startHistoryWalk(refresh: Bool = false) {
        historyTask?.cancel()
        guard isLoaded, hasGitRepository, loadsHistoryEagerly else {
            historyTask = nil
            return
        }
        let generation = historyGeneration
        historyTask = Task { @MainActor [weak self] in
            await self?.loadHistory(refresh: refresh, generation: generation)
        }
    }

    /// Loads the git correlation report, once.
    ///
    /// Idempotent, so a view can call it from `.task` on every appearance
    /// without paying for a second walk. Pass `refresh` to force one.
    ///
    /// **Returns only once the report is there.** A walk the open started in
    /// the background is awaited rather than skipped: the `historyLoading`
    /// guard below drops a second caller, and a caller that returned with the
    /// report still empty read `historyLoaded == false` — which is how two
    /// tests failed under `--filter` and passed in the full suite, where the
    /// timing happened to let the background walk finish first (vbx-8vr9).
    public func loadHistory(refresh: Bool = false) async {
        if historyLoading, !refresh, let task = historyTask { await task.value }
        await loadHistory(refresh: refresh, generation: historyGeneration)
    }

    /// The walk itself, tagged with the generation that asked for it.
    ///
    /// **Nothing is published if the workspace changed while git was being
    /// read.** The engine is re-opened by `open(path:)`, so a walk in flight
    /// returns whatever the engine holds *now* — without this guard, opening a
    /// second workspace during the first one's walk publishes a report into a
    /// store that has moved on, and the user sees another project's commits.
    private func loadHistory(refresh: Bool, generation: Int) async {
        guard isLoaded else { return }
        guard !historyLoading else {
            if refresh { historyRefreshPending = true }
            return
        }
        guard refresh || !historyLoaded else { return }

        historyLoading = true
        defer { historyLoading = false }

        var refresh = refresh
        repeat {
            historyRefreshPending = false
            await walkHistory(refresh: refresh, generation: generation)
            // Only for the workspace that asked: a newer open starts its own.
            refresh = true
        } while historyRefreshPending && generation == historyGeneration && isLoaded
        historyRefreshPending = false
    }

    private func walkHistory(refresh: Bool, generation: Int) async {
        historyError = nil
        do {
            let report: HistoryReport
            if let historyOverride {
                report = try await historyOverride(refresh)
            } else {
                report = try await engine.history(refresh: refresh)
            }
            guard generation == historyGeneration else { return }
            history = report
            // These read the same cached report, so they are cheap once the
            // walk is done.
            //
            // A failure clears the report rather than keeping the last one:
            // after a refresh the old list describes a history that has moved
            // on, so it is as wrong as an empty one.
            orphans = await fetch(.orphans) { try await engine.orphanCommits() } ?? .empty
            hotspots = await fetch(.hotspots) { try await engine.fileHotspots() } ?? .empty
            clusters = await fetch(.clusters) { try await engine.beadClusters() } ?? .empty
            feedback =
                await fetch(.correlationFeedback) { try await engine.correlationFeedback() }
                ?? .empty
            guard generation == historyGeneration else { return }
            historyLoaded = true
        } catch {
            // A workspace outside a git repository is a normal state, not a
            // failure of the app — the History view says so rather than the
            // whole window showing an error.
            historyError = error.localizedDescription
            historyLoaded = false
            history = .empty
            orphans = .empty
            hotspots = .empty
            clusters = .empty
            feedback = .empty
            // The whole history is unavailable, and `historyError` says so
            // once; a failure per report under it would say it six times.
            forgetHistoryFailures()
        }
    }

    /// The commits linked to one bead, newest first.
    public func commits(for id: Issue.ID) -> [CorrelatedCommit] {
        history.histories[id]?.commits ?? []
    }

    /// One bead's causal chain, fetched on demand.
    ///
    /// Nil when the engine could not build it, with the reason under
    /// ``EngineReport/causality``.
    public func causality(for id: Issue.ID) async -> CausalityResult? {
        await fetch(.causality) { try await engine.causality(id) }
    }

    /// Which beads touched `path`; nil when the engine could not say, with
    /// the reason under ``EngineReport/fileLookup``.
    public func beads(touching path: String) async -> FileBeadLookup? {
        await fetch(.fileLookup) { try await engine.beads(touching: path) }
    }

    /// One commit's diff; nil when the engine could not produce it, with the
    /// reason under ``EngineReport/patch``.
    public func patch(sha: String, path: String? = nil) async -> CommitPatch? {
        await fetch(.patch) { try await engine.commitPatch(sha: sha, path: path) }
    }

    /// Records a verdict on one commit-to-bead link and republishes the report.
    ///
    /// The report is re-read rather than patched locally: rejecting a link
    /// also rebuilds the commit index and the orphan list, and reproducing
    /// that here would be a second implementation of the same rule.
    public func recordCorrelation(
        _ action: CorrelationAction, sha: String, beadID: String, reason: String = ""
    ) async {
        do {
            try await engine.recordCorrelation(action, sha: sha, beadID: beadID, reason: reason)
            history = try await engine.history()
            orphans = await fetch(.orphans) { try await engine.orphanCommits() } ?? .empty
            feedback =
                await fetch(.correlationFeedback) { try await engine.correlationFeedback() }
                ?? .empty
        } catch {
            historyError = error.localizedDescription
        }
    }

    // MARK: - Export

    /// The report's default title: bv's heading is a fixed "Beads Export",
    /// which says nothing about which workspace a saved file came from.
    public var reportTitle: String? {
        info.map { "\($0.displayName) — Bead Report" }
    }

    /// Renders a report — bv's `--export` — without saving it.
    ///
    /// Errors are recorded in ``reportError`` and the result is nil, so the
    /// sheet can say what was wrong with the options it was given.
    public func renderReport(_ request: ReportRequest) async -> ReportExport? {
        guard isLoaded else { return nil }
        var request = request
        if request.title == nil { request.title = reportTitle }
        do {
            let report = try await engine.exportReport(request)
            reportError = nil
            return report
        } catch {
            reportError = error.localizedDescription
            return nil
        }
    }

    /// Renders a report and asks the user where to save it. Returns whether a
    /// file was written.
    ///
    /// The engine returns the content and this writes it, rather than letting
    /// the engine write directly, so the save panel's grant is what authorises
    /// the write — which is what keeps it working under the App Sandbox.
    @discardableResult
    public func exportReport(_ request: ReportRequest) async -> Bool {
        guard let info, let report = await renderReport(request) else { return false }
        // Cancelled while the engine rendered: the user has left the sheet,
        // and a save panel arriving afterwards would be a surprise.
        guard !Task.isCancelled else { return false }
        let format = ReportFormat(rawValue: report.format) ?? .markdown
        let name = "\(info.displayName)-beads.\(format.fileExtension)"
        let destination = reportDestinationOverride ?? Self.askForReportDestination
        guard let url = destination(name, format) else { return false }
        return saveReport(report, to: url)
    }

    /// Answers the save panel in place of the user, so a test can see whether
    /// the export reached it — the panel itself cannot run headlessly.
    var reportDestinationOverride: (@MainActor (String, ReportFormat) -> URL?)?

    private static func askForReportDestination(_ name: String, _ format: ReportFormat) -> URL? {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = name
        panel.allowedContentTypes = [.init(filenameExtension: format.fileExtension) ?? .plainText]
        panel.message = "Save the \(format.displayName) report"
        guard panel.runModal() == .OK else { return nil }
        return panel.url
    }

    /// Renders bv's priority brief and asks the user where to save it. Returns
    /// whether a file was written. Like a report, it is the save panel's URL
    /// that authorises the write.
    @discardableResult
    public func exportPriorityBrief() async -> Bool {
        guard isLoaded, let info else { return false }
        do {
            let brief = try await engine.priorityBrief()
            reportError = nil
            guard !Task.isCancelled else { return false }
            let destination = briefDestinationOverride ?? Self.askForBriefDestination
            guard let url = destination("\(info.displayName)-priority-brief.md") else { return false }
            try Data(brief.content.utf8).write(to: url, options: .atomic)
            lastExportPath = url.path
            return true
        } catch {
            reportError = error.localizedDescription
            return false
        }
    }

    /// Answers the save panel in place of the user, for a test.
    var briefDestinationOverride: (@MainActor (String) -> URL?)?

    private static func askForBriefDestination(_ name: String) -> URL? {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = name
        panel.allowedContentTypes = [.init(filenameExtension: "md") ?? .plainText]
        panel.message = "Save the priority brief"
        guard panel.runModal() == .OK else { return nil }
        return panel.url
    }

    /// Renders bv's interactive graph page and asks the user where to save it.
    /// Returns whether a file was written.
    @discardableResult
    public func exportGraph() async -> Bool {
        guard isLoaded, let info else { return false }
        do {
            let graph = try await engine.exportGraph()
            reportError = nil
            guard !Task.isCancelled else { return false }
            let destination = graphDestinationOverride ?? Self.askForGraphDestination
            guard let url = destination("\(info.displayName)-graph.html") else { return false }
            try Data(graph.content.utf8).write(to: url, options: .atomic)
            lastExportPath = url.path
            return true
        } catch {
            reportError = error.localizedDescription
            return false
        }
    }

    /// Answers the save panel in place of the user, for a test.
    var graphDestinationOverride: (@MainActor (String) -> URL?)?

    private static func askForGraphDestination(_ name: String) -> URL? {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = name
        panel.allowedContentTypes = [.html]
        panel.message = "Save the interactive graph"
        guard panel.runModal() == .OK else { return nil }
        return panel.url
    }

    /// Renders bv's shell script of the top ready beads and asks the user
    /// where to save it; the file is written executable. Returns whether a
    /// file was written.
    @discardableResult
    public func exportReadyScript(format: String = "bash") async -> Bool {
        guard isLoaded, let info else { return false }
        do {
            let script = try await engine.emitScript(format: format)
            reportError = nil
            guard !Task.isCancelled else { return false }
            let destination = scriptDestinationOverride ?? Self.askForScriptDestination
            guard let url = destination("\(info.displayName)-ready.sh") else { return false }
            try Data(script.script.utf8).write(to: url, options: .atomic)
            try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: url.path)
            lastExportPath = url.path
            return true
        } catch {
            reportError = error.localizedDescription
            return false
        }
    }

    /// Answers the save panel in place of the user, for a test.
    var scriptDestinationOverride: (@MainActor (String) -> URL?)?

    private static func askForScriptDestination(_ name: String) -> URL? {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = name
        panel.allowedContentTypes = [.init(filenameExtension: "sh") ?? .plainText]
        panel.message = "Save the ready-work script"
        guard panel.runModal() == .OK else { return nil }
        return panel.url
    }

    /// Puts bv's AGENTS.md blurb on the pasteboard, ready to paste into an
    /// agent instruction file. Returns the text, nil when the engine failed.
    @discardableResult
    public func copyAgentsBlurb() async -> String? {
        do {
            let blurb = try await engine.agentsBlurb()
            reportError = nil
            pasteboardWriter(blurb.content)
            return blurb.content
        } catch {
            reportError = error.localizedDescription
            return nil
        }
    }

    /// Where the blurb goes; a test replaces it rather than touch the
    /// user's pasteboard.
    var pasteboardWriter: @MainActor (String) -> Void = { text in
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
    }

    /// Writes a rendered report, recording the path or the failure.
    @discardableResult
    public func saveReport(_ report: ReportExport, to url: URL) -> Bool {
        do {
            try Data(report.content.utf8).write(to: url, options: .atomic)
            lastExportPath = url.path
            reportError = nil
            return true
        } catch {
            reportError = error.localizedDescription
            return false
        }
    }

    /// Asks for a Markdown template. The open panel's grant is what lets the
    /// engine, in this process, read it under the App Sandbox.
    public func chooseReportTemplate() -> URL? {
        let panel = NSOpenPanel()
        panel.canChooseFiles = true
        panel.canChooseDirectories = false
        panel.allowsMultipleSelection = false
        panel.message = "Choose a Go text/template for the Markdown report."
        panel.prompt = "Use Template"
        guard panel.runModal() == .OK else { return nil }
        return panel.url
    }

    // MARK: - Static site export

    /// Asks where to put the bundle, then builds it.
    ///
    /// The directory comes from an open panel because that grant is what
    /// authorises writing outside the app's container.
    public func chooseBundleDirectory() -> URL? {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.canCreateDirectories = true
        panel.message = "Choose a folder for the static site bundle."
        panel.prompt = "Export Here"
        guard panel.runModal() == .OK else { return nil }
        return panel.url
    }

    public func buildSite(
        into directory: URL, title: String,
        interactiveGraph: Bool, githubWorkflow: Bool
    ) async {
        guard isLoaded, !siteBusy else { return }
        siteBusy = true
        siteError = nil
        defer { siteBusy = false }

        let generation = workspaceGeneration
        do {
            let bundle = try await engine.exportSite(
                outputDir: directory.path, title: title,
                interactiveGraph: interactiveGraph, githubWorkflow: githubWorkflow)
            guard isCurrent(generation) else { return }
            siteBundle = bundle
            // A new bundle invalidates any previous deployment result.
            siteDeployment = .empty
        } catch {
            guard isCurrent(generation) else { return }
            siteError = error.localizedDescription
            siteBundle = .empty
        }
    }

    /// Starts the local preview server for the built bundle.
    public func previewSite() async {
        guard siteBundle.isBuilt, !siteBusy else { return }
        siteBusy = true
        defer { siteBusy = false }
        let generation = workspaceGeneration
        do {
            let preview = try await engine.previewSite(bundlePath: siteBundle.outputDir)
            guard isCurrent(generation) else { return }
            sitePreview = preview
        } catch {
            guard isCurrent(generation) else { return }
            siteError = error.localizedDescription
            sitePreview = .empty
        }
    }

    /// Stops the local preview server, if one is running.
    public func stopSitePreview() async {
        let path = sitePreview.bundlePath
        guard sitePreview.isRunning, !path.isEmpty else { return }
        sitePreview = .empty
        do {
            try await engine.stopPreview(bundlePath: path)
        } catch {
            siteError = error.localizedDescription
        }
    }

    /// Publishes the bundle to GitHub Pages using the stored token.
    public func deploySite(repo: String, isPrivate: Bool) async {
        guard siteBundle.isBuilt, !siteBusy else { return }
        guard let token = Keychain.read(.githubToken) else {
            siteError = "No GitHub token is stored. Add one in Settings first."
            return
        }

        siteBusy = true
        siteError = nil
        defer { siteBusy = false }

        let generation = workspaceGeneration
        do {
            let deployment = try await engine.deployToGitHub(
                bundlePath: siteBundle.outputDir, repo: repo,
                token: token, isPrivate: isPrivate)
            guard isCurrent(generation) else { return }
            siteDeployment = deployment
        } catch {
            guard isCurrent(generation) else { return }
            siteError = error.localizedDescription
            siteDeployment = .empty
        }
    }

    /// What to run for a Cloudflare deployment, which needs `wrangler`.
    public func cloudflareInstructions(project: String) async -> DeployInstructions {
        guard siteBundle.isBuilt else { return .empty }
        return await fetch(.cloudflareInstructions) {
            try await engine.cloudflareInstructions(
                bundlePath: siteBundle.outputDir, project: project)
        } ?? .empty
    }

    /// Clears the wizard's state so a second run starts fresh.
    public func resetSiteExport() {
        siteBundle = .empty
        if sitePreview.isRunning {
            let path = sitePreview.bundlePath
            Task { [engine] in try? await engine.stopPreview(bundlePath: path) }
        }
        sitePreview = .empty
        siteDeployment = .empty
        siteError = nil
    }

    // MARK: - Derived data

    /// Ids that closing `id` would make actionable.
    ///
    /// Answers from the cache when the plan or triage already reported it,
    /// falling back to the engine for beads neither covers.
    ///
    /// Nil when the engine could not say, and nothing is cached: an empty
    /// list is "closing this unblocks nothing", which the failed call never
    /// established, and caching it would show that zero for the session.
    public func unblocks(_ id: String) async -> [String]? {
        if let cached = unblocksCache[id] { return cached }
        guard let fetched = await fetch(.unblocks, { try await engine.unblocks(id) }) else {
            return nil
        }
        unblocksCache[id] = fetched
        return fetched
    }

    /// The engine's ETA forecast for one bead, for the Inspector.
    ///
    /// Nil when the engine has none for it, or the read failed — the failure is
    /// in ``unavailable`` under ``EngineReport/beadForecast``, so the view can
    /// tell "no forecast" from "could not read one".
    public func beadForecast(_ id: String) async -> BeadForecast? {
        guard isLoaded else { return nil }
        let agents = capacityAgents
        return await fetch(.beadForecast) {
            try await engine.beadForecast(id: id, agents: agents)
        } ?? nil
    }

    /// Synchronous lookup for views that must render without awaiting.
    /// Returns nil when the value is not yet known, which the UI shows as
    /// "—" rather than as a misleading zero.
    public func knownUnblocks(_ id: String) -> [String]? { unblocksCache[id] }

    private func rebuildUnblocksCache() {
        var cache: [String: [String]] = [:]
        for track in plan.tracks {
            for item in track.items { cache[item.id] = item.unblocks }
        }
        for rec in triage.recommendations where cache[rec.id] == nil {
            cache[rec.id] = rec.unblocksIDs
        }
        for win in triage.quickWins where cache[win.id] == nil {
            cache[win.id] = win.unblocksIDs
        }
        for blocker in triage.blockersToClear where cache[blocker.id] == nil {
            cache[blocker.id] = blocker.unblocksIDs
        }
        unblocksCache = cache
    }

    public var labelCounts: [(label: String, count: Int)] { issues.labelCounts }

    /// Dependencies of `issue` paired with the issue they point at.
    public func blockers(of issue: Issue) -> [(Dependency, Issue?)] {
        let byID = issuesByID
        return issue.dependencies.map { ($0, byID[$0.dependsOnID]) }
    }

    /// Issues that list `issue` as a dependency.
    public func dependents(of issue: Issue) -> [Issue] {
        dependentsIndex[issue.id] ?? []
    }

    /// A one-line health report used by the headless self-check and the
    /// status bar, so both describe the workspace the same way.
    public func summaryLine() -> String {
        guard let info else { return "no workspace" }
        return "\(info.displayName): \(issues.count) beads, \(actionable.count) ready, "
            + "\(metrics.nodeCount) nodes / \(metrics.edgeCount) edges, "
            + "phase2=\(metrics.phase2Ready)"
    }
}
